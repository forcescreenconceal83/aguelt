// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
// Package run coordinates network workers. Only Poll changes the UI model.
package run

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Source interface {
	GetAccount(context.Context, string) (domain.Account, error)
	LastQuote(context.Context, string) (domain.Quote, error)
	SubscribeAccount(context.Context, string, func(domain.Account) error) error
	SubscribeQuote(context.Context, []string, func(domain.Quote) error) error
	GetAsset(context.Context, string, string) (domain.Asset, error)
	GetAssetParams(context.Context, string, string) (domain.AssetParams, error)
	Bars(context.Context, string, string, time.Time, time.Time) ([]domain.Candle, error)
}

type Watch func(context.Context, func(context.Context) error, func(int, time.Duration, error)) error

type update struct {
	account                        *domain.Account
	quote                          *domain.Quote
	polledQuotes                   []domain.Quote
	polled, retrying, streamed     bool
	reason                         string
	epoch                          int
	asset                          *portfolio.Instrument
	symbol                         string
	key                            app.Series
	history                        app.History
	accountDown, quoteDown, failed bool
}

// A feed and its mailbox belong to exactly one account. Changing the account
// discards the entire mailbox, including responses already in flight.
type Feed struct {
	ctx              context.Context
	stop             context.CancelFunc
	id               string
	src              Source
	watch            Watch
	events           chan update
	slots            chan struct{}
	account          domain.Account
	items            map[string]portfolio.Instrument
	quoteAt          map[string]time.Time
	requested        map[string]time.Time
	pendingJobs      int
	historyAt        map[app.Series]time.Time
	visible, pending []string
	settle           time.Time
	epoch            int
	stopQuotes       context.CancelFunc
	browsing         bool
	analysis         *analysisLoad
	operations       *operationsLoad
	depth            *depthLoad
}

func Start(parent context.Context, src Source, id string, watch Watch) *Feed {
	ctx, cancel := context.WithCancel(parent)
	f := &Feed{ctx: ctx, stop: cancel, id: id, src: src, watch: watch, events: make(chan update, 64), slots: make(chan struct{}, 2),
		items: make(map[string]portfolio.Instrument), quoteAt: make(map[string]time.Time),
		requested: make(map[string]time.Time), historyAt: make(map[app.Series]time.Time)}
	go f.listenAccount()
	return f
}
func (f *Feed) Close() { f.stop() }

func (f *Feed) send(ctx context.Context, u update) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case f.events <- u:
		return nil
	}
}

func (f *Feed) listenAccount() {
	ctx := f.ctx
	first, err := f.src.GetAccount(ctx, f.id)
	if err != nil || first.ID != f.id {
		f.send(ctx, update{failed: true})
		return
	}
	if f.send(ctx, update{account: &first}) != nil {
		return
	}
	listen := func(ctx context.Context, emit func(update) error) error {
		return f.src.SubscribeAccount(ctx, f.id, func(a domain.Account) error {
			if a.ID != f.id {
				return errUnexpectedSnapshot
			}
			return emit(update{account: &a, streamed: true})
		})
	}
	f.observe(ctx, update{accountDown: true}, listen, func(ctx context.Context) (update, error) {
		a, err := f.src.GetAccount(ctx, f.id)
		if err == nil && a.ID != f.id {
			return update{}, errUnexpectedSnapshot
		}
		return update{account: &a}, err
	})
}

func (f *Feed) listenQuotes(ctx context.Context, symbols []string, epoch int) {
	listen := func(ctx context.Context, emit func(update) error) error {
		return f.src.SubscribeQuote(ctx, symbols, func(q domain.Quote) error {
			if !slices.Contains(symbols, q.Symbol) {
				return errUnexpectedSnapshot
			}
			return emit(update{quote: &q, epoch: epoch})
		})
	}
	f.observe(ctx, update{quoteDown: true, epoch: epoch}, listen, func(ctx context.Context) (update, error) {
		// At most one sequential batch per interval and only for this viewport.
		quotes := make([]domain.Quote, 0, len(symbols))
		for _, s := range symbols {
			if err := ctx.Err(); err != nil {
				return update{}, err
			}
			q, err := f.src.LastQuote(ctx, s)
			if err != nil {
				return update{}, err
			}
			if q.Symbol != s {
				return update{}, errUnexpectedSnapshot
			}
			quotes = append(quotes, q)
		}
		return update{polledQuotes: quotes, epoch: epoch}, nil
	})
}

var errUnexpectedSnapshot = errors.New("unexpected snapshot")

// Expose only fixed status categories. Never forward a server message to the UI.
func classify(err error) (reason string, temporary bool) {
	switch status.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied:
		return "доступ", false
	case codes.ResourceExhausted:
		return "лимит", false
	case codes.Unavailable:
		if strings.HasSuffix(status.Convert(err).Message(), " (upstream reset)") {
			return "сервер", true
		}
		return "сеть", true
	case codes.DeadlineExceeded:
		return "таймаут", true
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "таймаут", true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "обрыв", true
	}
	return "ответ API", false
}

// Watch handles brief interruptions. A prolonged outage needs fresh snapshots
// while the server is accepting requests but failing the streaming endpoint.
// Each observer owns exactly one fallback loop. A successful stream open alone
// does not prove recovery: wait for data before stopping the snapshot requests.
func (f *Feed) observe(parent context.Context, down update,
	listen func(context.Context, func(update) error) error,
	snapshot func(context.Context) (update, error)) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var stopPoll func()
	stop := func() {
		if stopPoll != nil {
			stopPoll()
			stopPoll = nil
		}
	}
	defer stop()
	offline := func(err error) bool {
		reason, temporary := classify(err)
		if temporary && stopPoll != nil {
			return true
		}
		stop()
		down.reason = reason
		down.retrying = temporary
		if f.send(ctx, down) != nil || !temporary {
			return false
		}
		pollCtx, stopWorker := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			f.pollSnapshots(pollCtx, down, snapshot, cancel)
		}()
		stopPoll = func() {
			stopWorker()
			// A snapshot must never arrive after the first live message.
			<-done
		}
		return true
	}
	var healthySince time.Time
	open := func(ctx context.Context) error {
		healthySince = time.Time{}
		return listen(ctx, func(u update) error {
			stop()
			if healthySince.IsZero() {
				healthySince = time.Now()
			}
			return f.send(ctx, u)
		})
	}
	err := f.watch(ctx, open, func(_ int, _ time.Duration, err error) { offline(err) })
	// Slow retries are single attempts, not repeated bursts of Watch retries.
	const initial = 15 * time.Second
	delay := initial
	for ctx.Err() == nil && err != nil && offline(err) {
		if !healthySince.IsZero() && time.Since(healthySince) >= time.Minute {
			delay = initial
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay - rand.N(delay/4)):
		}
		delay = min(delay*2, 2*time.Minute)
		err = open(ctx)
	}
}

func (f *Feed) pollSnapshots(ctx context.Context, down update, snapshot func(context.Context) (update, error), halt context.CancelFunc) {
	// Let fast retries finish first. Space polls from completion so a slow
	// response never starts a burst of queued requests.
	for interval := 4 * time.Second; ; interval = 15 * time.Second {
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		select {
		case <-ctx.Done():
			return
		case f.slots <- struct{}{}:
		}
		batch, cancel := context.WithTimeout(ctx, 12*time.Second)
		u, err := snapshot(batch)
		cancel()
		<-f.slots
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			reason, temporary := classify(err)
			failed := down
			failed.reason = reason
			failed.retrying = false
			if f.send(ctx, failed) != nil {
				return
			}
			if !temporary {
				halt()
				return
			}
			continue
		}
		u.polled = true
		u.reason = down.reason
		if f.send(ctx, u) != nil {
			return
		}
	}
}

// Keep the number of concurrent unary requests small on a handheld.
func (f *Feed) job(work func(context.Context) update) {
	f.pendingJobs++
	go func() {
		select {
		case <-f.ctx.Done():
			return
		case f.slots <- struct{}{}:
		}
		defer func() { <-f.slots }()
		if f.ctx.Err() == nil {
			f.send(f.ctx, work(f.ctx))
		}
	}()
}

func (f *Feed) requestInstrument(symbol string, now time.Time) {
	if f.pendingJobs >= 12 {
		return
	}
	if retryAt, ok := f.requested[symbol]; ok && (retryAt.IsZero() || now.Before(retryAt)) {
		return
	}
	f.requested[symbol] = time.Time{}
	// The instrument description is stable for the session. Permissions
	// belong to this particular account and can change during the session.
	a := f.items[symbol].Asset
	f.job(func(ctx context.Context) update {
		if a.Symbol != symbol {
			asset, err := f.src.GetAsset(ctx, f.id, symbol)
			if err == nil && asset.Symbol == symbol {
				a = asset
			}
		}
		p, err := f.src.GetAssetParams(ctx, f.id, symbol)
		if err != nil || p.AccountID != f.id || p.Symbol != symbol {
			p = domain.AssetParams{}
		}
		return update{symbol: symbol, asset: &portfolio.Instrument{Asset: a, Params: p}}
	})
}

func (f *Feed) requestHistory(m *app.Model, key app.Series, now time.Time) {
	if key.Symbol == "" || f.pendingJobs >= 12 {
		return
	}
	last, known := f.historyAt[key]
	if known && (last.IsZero() || now.Sub(last) < time.Minute) {
		return
	}
	// Keep the most recent 32 completed histories, not the whole symbol list.
	if !known && len(f.historyAt) >= 32 {
		var oldest app.Series
		for k, at := range f.historyAt {
			if at.IsZero() || slices.Contains(f.visible, k.Symbol) {
				continue
			}
			if oldest.Symbol == "" || at.Before(f.historyAt[oldest]) {
				oldest = k
			}
		}
		if oldest.Symbol == "" {
			return
		}
		delete(f.historyAt, oldest)
		delete(m.History, oldest)
	}
	f.historyAt[key] = time.Time{}
	f.job(func(ctx context.Context) update {
		span := 96 * time.Hour
		switch key.Period {
		case "H1":
			span = 10 * 24 * time.Hour
		case "D":
			span = 120 * 24 * time.Hour
		}
		end := time.Now().UTC()
		bars, err := f.src.Bars(ctx, key.Symbol, key.Period, end.Add(-span), end)
		if len(bars) > 64 {
			bars = slices.Clone(bars[len(bars)-64:])
		}
		return update{key: key, history: app.History{Bars: bars, Failed: err != nil}}
	})
}

func (f *Feed) reconcile(m *app.Model, now time.Time) {
	var want []string
	browsing := m.Page == app.Market || m.MarketCard()
	if m.MarketCard() {
		want = []string{m.Selected()}
	} else if m.Page == app.Market {
		for _, v := range m.Market.Visible() {
			want = append(want, v.Symbol)
		}
	} else {
		rows := m.Portfolio.Rows
		for _, row := range rows[m.Offset:min(m.Offset+app.PageSize, len(rows))] {
			if s := row.Position.Symbol; s != "" && !slices.Contains(want, s) {
				want = append(want, s)
			}
		}
	}
	changed := !slices.Equal(want, f.pending)
	if changed {
		f.pending = want
		f.settle = now.Add(160 * time.Millisecond)
		if f.stopQuotes != nil {
			f.stopQuotes()
			f.stopQuotes = nil
		}
		f.epoch++
		clear(f.quoteAt)
		f.visible = nil
		f.trimMarket(want)
		m.QuotesOffline, m.QuotesRetrying, m.QuotesPolling, m.QuotesReason = false, false, false, ""
		m.QuotesStreaming = false
		f.clearQuotes(m, "")
	}
	if browsing && (changed || !f.browsing) {
		f.marketRows(m)
	}
	f.browsing = browsing
	if now.Before(f.settle) {
		return
	}
	if m.Page == app.Market && (m.Market.Searching || m.Market.Loading) {
		return
	}
	if !slices.Equal(want, f.visible) {
		f.visible = want
		if len(want) > 0 {
			ctx, cancel := context.WithCancel(f.ctx)
			f.stopQuotes = cancel
			go f.listenQuotes(ctx, want, f.epoch)
		}
	}
	if m.Page == app.Instrument {
		f.requestHistory(m, app.Series{Symbol: m.Selected(), Period: app.Periods[m.Period]}, now)
	}
	for _, symbol := range want {
		f.requestInstrument(symbol, now)
		f.requestHistory(m, app.Series{Symbol: symbol, Period: "M5"}, now)
	}
}

// A long session can visit thousands of instruments. Keep account assets,
// the viewport and any pending jobs, but bound off-screen metadata.
func (f *Feed) trimMarket(want []string) {
	if len(f.items) < 64+len(f.account.Positions) {
		return
	}
	for symbol := range f.items {
		if at, ok := f.requested[symbol]; ok && at.IsZero() {
			continue // Never start a second request while the first one is in flight.
		}
		if slices.Contains(want, symbol) || slices.ContainsFunc(f.account.Positions, func(p domain.Position) bool { return p.Symbol == symbol }) {
			continue
		}
		delete(f.items, symbol)
		delete(f.requested, symbol)
	}
}

func (f *Feed) marketRows(m *app.Model) {
	if m.Page != app.Market && !m.MarketCard() {
		return
	}
	rows := m.Market.Rows
	if rows == nil {
		rows = make(map[string]portfolio.Row, app.PageSize)
		m.Market.Rows = rows
	}
	clear(rows)
	if m.MarketCard() {
		v := m.Market.Card
		rows[v.Symbol] = portfolio.MarketRow(f.account, v, f.items[v.Symbol])
		return
	}
	for _, v := range m.Market.Visible() {
		rows[v.Symbol] = portfolio.MarketRow(f.account, v, f.items[v.Symbol])
	}
}

// A disconnect hides prices but must not erase the last timestamp per symbol.
// Only switching the subscription resets that boundary. Deltas can share a timestamp.
func (f *Feed) applyQuote(q domain.Quote) bool {
	if q.Timestamp.Before(f.quoteAt[q.Symbol]) {
		return false
	}
	f.quoteAt[q.Symbol] = q.Timestamp
	i := f.items[q.Symbol]
	i.Quote = q
	f.items[q.Symbol] = i
	return true
}

// Keep only the first symbol to recover, until others receive live data.
func (f *Feed) clearQuotes(m *app.Model, keep string) {
	changed := false
	for s, i := range f.items {
		if s != keep && i.Quote.Symbol != "" {
			i.Quote = domain.Quote{}
			f.items[s] = i
			changed = true
		}
	}
	if changed {
		f.marketRows(m)
		m.SetPortfolio(portfolio.Build(f.account, f.items))
	}
}

// Poll runs on the render thread, draining a bounded batch per frame.
func (f *Feed) Poll(m *app.Model, now time.Time) bool {
	if f.ctx.Err() != nil {
		return false
	}
	changed, rebuild := f.pollAnalysis(m), false
	if f.pollOperations(m) {
		changed = true
	}
	for range len(f.events) {
		u := <-f.events
		if u.epoch != 0 && u.epoch != f.epoch {
			continue
		}
		changed = true
		switch {
		case u.failed:
			m.Hold = app.Hold{}
			m.Busy = false
			m.Error = "Не удалось загрузить счёт"
		case u.account != nil:
			f.account = *u.account
			m.Ticket.UpdateFunds(f.account)
			m.Busy = false
			m.AccountOffline, m.AccountRetrying = false, false
			m.AccountPolling, m.AccountReason = u.polled, u.reason
			m.AccountStreaming = u.streamed
			m.Updated = now
			rebuild = true
		case u.accountDown:
			// A later snapshot in this same batch must not resume a hold.
			m.Hold = app.Hold{}
			m.AccountOffline, m.AccountRetrying = true, u.retrying
			m.AccountPolling, m.AccountReason = false, u.reason
			m.AccountStreaming = false
		case u.quoteDown:
			m.Hold = app.Hold{}
			m.QuotesOffline, m.QuotesRetrying = true, u.retrying
			m.QuotesPolling, m.QuotesReason = false, u.reason
			m.QuotesStreaming = false
			f.clearQuotes(m, "")
		case u.polledQuotes != nil:
			for _, q := range u.polledQuotes {
				f.applyQuote(q)
			}
			m.QuotesOffline, m.QuotesRetrying = false, false
			m.QuotesPolling, m.QuotesReason = true, u.reason
			m.QuotesStreaming = false
			rebuild = true
		case u.quote != nil:
			if m.QuotesPolling {
				// Polling has stopped even if this first update trails its poll.
				f.clearQuotes(m, u.quote.Symbol)
			}
			if !f.applyQuote(*u.quote) && !m.QuotesPolling {
				continue
			}
			m.QuotesOffline, m.QuotesRetrying = false, false
			m.QuotesPolling, m.QuotesReason = false, ""
			m.QuotesStreaming = true
			rebuild = true
		case u.asset != nil:
			f.pendingJobs--
			i := *u.asset
			// Only visible rows are refreshed. Never fall back to a previously
			// granted permission when the broker no longer supplies a decision.
			f.requested[u.symbol] = now.Add(time.Minute)
			i.Quote = f.items[u.symbol].Quote
			f.items[u.symbol] = i
			rebuild = true
		case u.key.Symbol != "":
			f.pendingJobs--
			f.historyAt[u.key] = now
			if m.History == nil {
				m.History = make(map[app.Series]app.History)
			}
			m.History[u.key] = u.history
		}
	}
	if rebuild {
		f.marketRows(m)
		m.SetPortfolio(portfolio.Build(f.account, f.items))
	}
	if !m.Updated.IsZero() {
		f.reconcile(m, now)
	}
	if f.pollDepth(m, now) {
		changed = true
	}
	// A subscription can be silent for individual instruments. Stop showing
	// loading dots after the initial wait, even if other symbols keep ticking.
	loading := false
	if m.Page == app.Instrument && m.Selected() != "" && !m.QuotesOffline && now.Before(f.settle.Add(12*time.Second)) {
		row := m.Current()
		loading = row.Quote.Symbol == "" || row.Asset.Symbol == "" && f.requested[m.Selected()].IsZero()
	}
	if m.TradePricesLoading != loading {
		m.TradePricesLoading = loading
		changed = true
	}
	return changed
}
