package run

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Each stream gets a new channel so a test can break or resume one stream
// independently. All asynchronous work runs on the synctest clock.
type stream[T any] struct {
	ctx     context.Context
	symbols []string
	in      chan T
}

func (s stream[T]) serve(emit func(T) error) error {
	for {
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case v, ok := <-s.in:
			if !ok {
				return io.EOF
			}
			if err := emit(v); err != nil {
				return err
			}
		}
	}
}

type testSource struct {
	account  domain.Account
	err      error
	accounts chan stream[domain.Account]
	quotes   chan stream[domain.Quote]
	bars     chan app.Series
}

func fixture(id string, symbols ...string) *testSource {
	s := &testSource{
		account:  domain.Account{ID: id},
		accounts: make(chan stream[domain.Account], 4),
		quotes:   make(chan stream[domain.Quote], 4),
		bars:     make(chan app.Series, 64),
	}
	for _, symbol := range symbols {
		s.account.Positions = append(s.account.Positions, domain.Position{Symbol: symbol})
	}
	return s
}

func (s *testSource) GetAccount(context.Context, string) (domain.Account, error) {
	return s.account, s.err
}
func (s *testSource) LastQuote(_ context.Context, symbol string) (domain.Quote, error) {
	return domain.Quote{Symbol: symbol, Timestamp: time.Now(), Last: new(domain.Decimal("12"))}, nil
}
func (s *testSource) SubscribeAccount(ctx context.Context, id string, emit func(domain.Account) error) error {
	if s.account.ID != id {
		return errors.New("wrong account")
	}
	feed := stream[domain.Account]{ctx: ctx, in: make(chan domain.Account, 1)}
	s.accounts <- feed
	return feed.serve(emit)
}
func (s *testSource) SubscribeQuote(ctx context.Context, symbols []string, emit func(domain.Quote) error) error {
	feed := stream[domain.Quote]{ctx: ctx, symbols: slices.Clone(symbols), in: make(chan domain.Quote, 1)}
	s.quotes <- feed
	return feed.serve(emit)
}
func (s *testSource) GetAsset(_ context.Context, id, symbol string) (domain.Asset, error) {
	return domain.Asset{Symbol: symbol, Name: symbol + " name"}, nil
}
func (s *testSource) GetAssetParams(_ context.Context, id, symbol string) (domain.AssetParams, error) {
	return domain.AssetParams{Symbol: symbol, AccountID: id, TradeLotSize: 10}, nil
}
func (s *testSource) Bars(_ context.Context, symbol, period string, from, to time.Time) ([]domain.Candle, error) {
	s.bars <- app.Series{Symbol: symbol, Period: period}
	n := 70
	step := 5 * time.Minute
	if period == "H1" {
		step = time.Hour
	}
	bars := make([]domain.Candle, n)
	for i := range bars {
		bars[i].Timestamp = to.Add(-time.Duration(n-i) * step)
	}
	return bars, nil
}

func once(ctx context.Context, open func(context.Context) error, _ func(int, time.Duration, error)) error {
	return open(ctx)
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	default:
		t.Fatal("expected worker request")
		panic("unreachable")
	}
}

func poll(f *Feed, m *app.Model) {
	synctest.Wait()
	f.Poll(m, time.Now())
}

func settle(f *Feed, m *app.Model) {
	time.Sleep(200 * time.Millisecond)
	poll(f, m)
	poll(f, m)
}

func TestFeedRejectsFailedOrWrongSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, id := range []string{"expected", "other"} {
			s := fixture(id, "secret")
			if id == "expected" {
				s.err = errors.New("private account details")
			}
			m := app.Model{Page: app.Holdings, Busy: true}
			f := Start(t.Context(), s, "expected", once)
			poll(f, &m)
			f.Close()
			if m.Busy || m.Error == "" || strings.Contains(m.Error, "private") || len(m.Portfolio.Rows) > 0 || !m.Updated.IsZero() || len(s.accounts) > 0 {
				t.Fatal("account error should stop loading, hide the raw error and suppress subscriptions")
			}
		}
	})
}

func TestFeedSwitchDiscardsQueuedEventsAndCancelsWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := app.Model{Page: app.Holdings, Busy: true}
		old := fixture("first", "a")
		f := Start(t.Context(), old, "first", once)
		defer f.Close()
		poll(f, &m)
		settle(f, &m)
		account := receive(t, old.accounts)
		quote := receive(t, old.quotes)
		account.in <- domain.Account{ID: "first", Equity: new(domain.Decimal("123"))}
		quote.in <- domain.Quote{Symbol: "a", Last: new(domain.Decimal("99"))}
		synctest.Wait()
		if len(f.events) == 0 {
			t.Fatal("expected pending events before cancellation")
		}
		f.Close()
		m.Clear()
		next := fixture("second", "b")
		g := Start(t.Context(), next, "second", once)
		defer g.Close()
		poll(g, &m)
		settle(g, &m)
		if account.ctx.Err() == nil || quote.ctx.Err() == nil {
			t.Fatal("account or quote subscription still active")
		}
		if f.Poll(&m, time.Now()) || m.Selected() != "b" || m.Portfolio.Equity != nil || m.Portfolio.Rows[0].Params.AccountID != "second" {
			t.Fatal("old data appeared in new account")
		}
		if _, ok := m.History[app.Series{Symbol: "a", Period: "M5"}]; ok {
			t.Fatal("old history leaked into new account")
		}
	})
}

func TestFeedVisibleSymbolsAndHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := fixture("first", "a", "b", "c", "d", "e")
		m := app.Model{Page: app.Holdings, Busy: true}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		poll(f, &m)
		if m.Busy || m.Updated.IsZero() || m.Selected() != "a" {
			t.Fatal("initial account not ready")
		}
		time.Sleep(50 * time.Millisecond)
		poll(f, &m)
		synctest.Wait()
		if len(s.quotes) != 0 || len(s.bars) != 0 {
			t.Fatal("started requests before scrolling settled")
		}
		settle(f, &m)
		first := receive(t, s.quotes)
		if !slices.Equal(first.symbols, []string{"a", "b", "c", "d"}) || len(m.History) != 4 || len(s.bars) != 4 {
			t.Fatal("initial subscriptions or histories outside visible page")
		}
		for _, symbol := range first.symbols {
			h := m.History[app.Series{Symbol: symbol, Period: "M5"}]
			if h.Failed || len(h.Bars) != 64 || !h.Bars[63].Timestamp.Equal(time.Now().Add(-5*time.Minute)) {
				t.Fatal("missing or incorrectly trimmed recent M5 history")
			}
		}
		m.Handle(app.Accept)
		m.Handle(app.Up)
		poll(f, &m)
		poll(f, &m)
		h := m.History[app.Series{Symbol: "a", Period: "H1"}]
		if h.Failed || len(h.Bars) != 64 || h.Bars[1].Timestamp.Sub(h.Bars[0].Timestamp) != time.Hour || len(s.bars) != 5 {
			t.Fatal("hourly history missing, overwritten, or fetched more than once")
		}
		m.Handle(app.Back)
		epoch := f.epoch // the last active subscription, before the next page cancels it
		m.Handle(app.Right)
		poll(f, &m)
		if first.ctx.Err() == nil {
			t.Fatal("old subscription still running during debounce")
		}
		settle(f, &m)
		second := receive(t, s.quotes)
		if !slices.Equal(second.symbols, []string{"b", "c", "d", "e"}) || len(s.bars) != 6 || first.ctx.Err() == nil {
			t.Fatal("pagination should cancel the old stream and reuse cached histories")
		}
		f.events <- update{epoch: epoch, quote: &domain.Quote{Symbol: "b", Last: new(domain.Decimal("7"))}}
		f.events <- update{epoch: epoch, quoteDown: true}
		f.events <- update{epoch: epoch, polledQuotes: []domain.Quote{{Symbol: "b", Last: new(domain.Decimal("3"))}}, polled: true, reason: "сеть"}
		poll(f, &m)
		if m.QuotesOffline || m.QuotesPolling || m.QuotesReason != "" || m.Portfolio.Rows[1].Quote.Last != nil {
			t.Fatal("accepted a late event from the previous subscription")
		}
	})
}

func TestTradePricesWaitForSelectedSymbolOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := fixture("first", "a", "b")
		m := app.Model{Page: app.Holdings}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		poll(f, &m)
		m.Handle(app.Accept)
		settle(f, &m)
		q := receive(t, s.quotes)
		q.in <- domain.Quote{Symbol: "b", Last: new(domain.Decimal("11"))}
		poll(f, &m)
		if !m.TradePricesLoading {
			t.Fatal("a different instrument must not clear the loading indicator")
		}
		time.Sleep(13 * time.Second)
		if !f.Poll(&m, time.Now()) || m.TradePricesLoading {
			t.Fatal("silent instrument must stop animating and repaint")
		}
		q.in <- domain.Quote{Symbol: "a", Ask: new(domain.Decimal("10"))}
		poll(f, &m)
		if m.TradePricesLoading || m.Portfolio.Rows[0].Quote.Ask == nil {
			t.Fatal("late one-sided price was not shown")
		}
	})
}

func TestFeedSubscriptionInterruptionAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := fixture("first", "a")
		m := app.Model{Page: app.Holdings}
		reopen := func(ctx context.Context, open func(context.Context) error, retry func(int, time.Duration, error)) error {
			if err := open(ctx); err != io.EOF {
				return err
			}
			retry(1, 0, io.EOF)
			return open(ctx)
		}
		f := Start(t.Context(), s, "first", reopen)
		defer f.Close()
		poll(f, &m)
		settle(f, &m)
		if m.AccountStreaming || m.QuotesStreaming {
			t.Fatal("opening a subscription does not guarantee streaming data")
		}
		m.Handle(app.Accept)
		poll(f, &m)
		if !m.TradePricesLoading {
			t.Fatal("expected loading state before the first response")
		}
		close(receive(t, s.accounts).in)
		close(receive(t, s.quotes).in)
		poll(f, &m)
		if !m.AccountOffline || !m.QuotesOffline || m.TradePricesLoading || m.Selected() != "a" || m.Portfolio.Rows[0].Quote.Last != nil {
			t.Fatal("expected stale account and quotes while awaiting replacement snapshots")
		}
		account := receive(t, s.accounts)
		quotes := receive(t, s.quotes)
		account.in <- s.account
		quotes.in <- domain.Quote{Symbol: "a", Timestamp: time.Now(), Last: new(domain.Decimal("11"))}
		poll(f, &m)
		if m.AccountOffline || m.QuotesOffline || !m.AccountStreaming || !m.QuotesStreaming || m.Portfolio.Rows[0].Quote.Last == nil {
			t.Fatal("fresh snapshots did not restore streams")
		}
		quotes.in <- domain.Quote{Symbol: "a", Timestamp: time.Now().Add(-time.Hour), Last: new(domain.Decimal("9"))}
		poll(f, &m)
		if *m.Portfolio.Rows[0].Quote.Last != "11" {
			t.Fatal("out-of-order quote replaced latest price")
		}
		account.in <- domain.Account{ID: "other"}
		close(quotes.in)
		poll(f, &m)
		if !m.AccountOffline || !m.QuotesOffline || m.AccountStreaming || m.QuotesStreaming || m.Selected() != "a" {
			t.Fatal("wrong-account event or exhausted retry budget not handled")
		}
	})
}

type outageSource struct {
	*testSource
	quoteErr, streamErr error
	block               chan context.Context
	mu                  sync.Mutex
	calls               outageCalls
}

type outageCalls struct {
	accounts int
	reads    []string
	attempts []time.Time
}

func (s *outageSource) snapshot() outageCalls {
	s.mu.Lock()
	defer s.mu.Unlock()
	return outageCalls{accounts: s.calls.accounts, reads: slices.Clone(s.calls.reads), attempts: slices.Clone(s.calls.attempts)}
}

func (s *outageSource) GetAccount(ctx context.Context, id string) (domain.Account, error) {
	s.mu.Lock()
	s.calls.accounts++
	repeated := s.calls.accounts > 1
	s.mu.Unlock()
	a, err := s.testSource.GetAccount(ctx, id)
	if repeated {
		a.Equity = new(domain.Decimal("17.00"))
	}
	return a, err
}

func (s *outageSource) SubscribeQuote(ctx context.Context, symbols []string, emit func(domain.Quote) error) error {
	s.mu.Lock()
	s.calls.attempts = append(s.calls.attempts, time.Now())
	s.mu.Unlock()
	if s.streamErr != nil {
		return s.streamErr
	}
	return s.testSource.SubscribeQuote(ctx, symbols, emit)
}

func (s *outageSource) LastQuote(ctx context.Context, symbol string) (domain.Quote, error) {
	s.mu.Lock()
	s.calls.reads = append(s.calls.reads, symbol)
	s.mu.Unlock()
	if s.quoteErr != nil {
		return domain.Quote{}, s.quoteErr
	}
	if s.block != nil {
		s.block <- ctx
		<-ctx.Done()
		// Deliberately return stale data even after cancellation.
	}
	return s.testSource.LastQuote(ctx, symbol)
}

func TestPollingStopsOnlyAfterFreshSubscriptionData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &outageSource{testSource: fixture("first", "a", "b", "c", "d", "e")}
		m := app.Model{Page: app.Holdings}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		poll(f, &m)
		settle(f, &m)
		close(receive(t, s.accounts).in)
		close(receive(t, s.quotes).in)
		poll(f, &m)
		if !m.AccountOffline || !m.QuotesOffline || !m.AccountRetrying || !m.QuotesRetrying || m.AccountReason != "обрыв" || m.QuotesReason != "обрыв" {
			t.Fatal("expected a safe reason on each stream")
		}
		time.Sleep(3 * time.Second)
		poll(f, &m)
		if calls := s.snapshot(); calls.accounts != 1 || len(calls.reads) != 0 {
			t.Fatal("polled during rapid reconnect window")
		}
		time.Sleep(time.Second)
		poll(f, &m)
		if m.AccountOffline || m.QuotesOffline || !m.AccountPolling || !m.QuotesPolling || m.AccountStreaming || m.QuotesStreaming {
			t.Fatal("missing polling indicator")
		}
		if m.Portfolio.Equity == nil || *m.Portfolio.Equity != "17.00" || !slices.Equal(s.snapshot().reads, []string{"a", "b", "c", "d"}) {
			t.Fatal("wrong fallback snapshot or viewport")
		}
		if m.Portfolio.Rows[0].Quote.Last == nil || m.Portfolio.Rows[4].Quote.Last != nil {
			t.Fatal("visible quotes were not isolated")
		}

		time.Sleep(15 * time.Second)
		poll(f, &m)
		account, quotes := receive(t, s.accounts), receive(t, s.quotes)
		if calls := s.snapshot(); calls.accounts != 3 || len(calls.reads) != 8 || !m.AccountPolling || !m.QuotesPolling {
			t.Fatal("stopped polling before fresh data arrived")
		}
		account.in <- s.account
		poll(f, &m)
		if !m.AccountStreaming || m.QuotesStreaming || m.AccountPolling || m.AccountRetrying || m.QuotesRetrying || m.AccountReason != "" || !m.QuotesPolling || m.QuotesReason == "" {
			t.Fatal("account recovery changed unrelated quote state")
		}
		lastB := m.Portfolio.Rows[1].Quote.Timestamp
		quotes.in <- domain.Quote{Symbol: "a", Timestamp: time.Now().Add(-time.Hour), Last: new(domain.Decimal("9"))}
		poll(f, &m)
		if m.QuotesPolling || !m.QuotesStreaming || *m.Portfolio.Rows[0].Quote.Last != "12" {
			t.Fatal("older subscription snapshot must clear polling without rolling back price")
		}
		quotes.in <- domain.Quote{Symbol: "a", Timestamp: time.Now(), Last: new(domain.Decimal("20"))}
		poll(f, &m)
		time.Sleep(45 * time.Second)
		poll(f, &m)
		if calls := s.snapshot(); !m.QuotesStreaming || m.QuotesPolling || m.QuotesReason != "" || calls.accounts != 3 || len(calls.reads) != 8 {
			t.Fatal("polling persisted after valid updates")
		}
		if *m.Portfolio.Rows[0].Quote.Last != "20" || m.Portfolio.Rows[1].Quote.Last != nil {
			t.Fatal("old polling values marked as live")
		}

		// The first message for a different symbol can also trail its poll.
		quotes.in <- domain.Quote{Symbol: "b", Timestamp: lastB.Add(-time.Minute), Last: new(domain.Decimal("9"))}
		poll(f, &m)
		if m.Portfolio.Rows[1].Quote.Last != nil {
			t.Fatal("recovery regressed to a stale quote for the second symbol")
		}
		for _, at := range []time.Time{lastB, time.Now()} {
			quotes.in <- domain.Quote{Symbol: "b", Timestamp: at, Last: new(domain.Decimal("21"))}
			poll(f, &m)
			if q := m.Portfolio.Rows[1].Quote; q.Last == nil || *q.Last != "21" || !q.Timestamp.Equal(at) {
				t.Fatal("dropped a valid quote for the second symbol")
			}
		}

		// A new viewport starts a new subscription, even for overlapping symbols.
		m.Handle(app.Right)
		poll(f, &m)
		settle(f, &m)
		receive(t, s.quotes).in <- domain.Quote{Symbol: "b", Timestamp: lastB, Last: new(domain.Decimal("22"))}
		poll(f, &m)
		if q := m.Portfolio.Rows[1].Quote; q.Last == nil || *q.Last != "22" {
			t.Fatal("new subscription inherited the old timestamp")
		}
	})
}

func TestSlowRetryBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &outageSource{testSource: fixture("first", "a"), streamErr: status.Error(codes.Unavailable, "private")}
		m := app.Model{Page: app.Holdings}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		poll(f, &m)
		settle(f, &m)
		time.Sleep(105 * time.Second)
		poll(f, &m)
		calls := s.snapshot()
		if len(calls.attempts) != 4 || len(calls.reads) != 7 || calls.accounts != 1 || !m.QuotesPolling || m.QuotesReason != "сеть" {
			t.Fatal("unbounded retries or unexpected polling rate")
		}
		for i := 1; i < len(calls.attempts); i++ {
			delay := 15 * time.Second << (i - 1)
			d := calls.attempts[i].Sub(calls.attempts[i-1])
			if d < delay*3/4 || d > delay {
				t.Errorf("retry %d: unexpected delay %s", i, d)
			}
		}
		f.Close()
		time.Sleep(5 * time.Minute)
		poll(f, &m)
		if calls := s.snapshot(); len(calls.attempts) != 4 || len(calls.reads) != 7 {
			t.Fatal("worker retained after close")
		}
	})
}

func TestPollingStopsWhenLeavingViewport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &outageSource{testSource: fixture("first", "a", "b", "c", "d", "e"), streamErr: status.Error(codes.Unavailable, "SubscribeQuote (upstream reset)"), block: make(chan context.Context, 1)}
		m := app.Model{Page: app.Holdings}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		poll(f, &m)
		settle(f, &m)
		time.Sleep(4 * time.Second)
		poll(f, &m)
		active := receive(t, s.block)
		if m.QuotesReason != "сервер" || !m.QuotesOffline {
			t.Fatal("server error not classified")
		}
		m.Handle(app.Right)
		poll(f, &m)
		synctest.Wait()
		if active.Err() != context.Canceled || len(s.snapshot().reads) != 1 || m.QuotesOffline || m.QuotesPolling || m.QuotesReason != "" {
			t.Fatal("old polling worker or status survived viewport change")
		}
	})
}

func TestFatalStreamErrorsAreNotRetried(t *testing.T) {
	for _, tt := range []struct {
		code     codes.Code
		reason   string
		fallback bool
	}{
		{codes.PermissionDenied, "доступ", false},
		{codes.Unauthenticated, "доступ", false},
		{codes.ResourceExhausted, "лимит", false},
		{codes.InvalidArgument, "ответ API", false},
		{codes.PermissionDenied, "доступ", true},
	} {
		synctest.Test(t, func(t *testing.T) {
			s := &outageSource{testSource: fixture("first", "a"), streamErr: status.Error(tt.code, "private")}
			expectedReads := 0
			if tt.fallback {
				expectedReads = 1
				s.quoteErr = s.streamErr
				s.streamErr = context.DeadlineExceeded
			}
			m := app.Model{Page: app.Holdings}
			f := Start(t.Context(), s, "first", once)
			defer f.Close()
			poll(f, &m)
			settle(f, &m)
			time.Sleep(3 * time.Minute)
			poll(f, &m)
			if calls := s.snapshot(); len(calls.attempts) != 1 || len(calls.reads) != expectedReads || m.QuotesReason != tt.reason || !m.QuotesOffline || m.QuotesPolling || m.QuotesRetrying {
				t.Fatalf("unexpected retries or stale data for %s", tt.code)
			}
		})
	}
}

func TestLateSnapshotsNeverReplaceLiveData(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &outageSource{testSource: fixture("first", "a"), block: make(chan context.Context, 1)}
		m := app.Model{Page: app.Holdings}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		poll(f, &m)
		settle(f, &m)
		close(receive(t, s.quotes).in)
		synctest.Wait()
		time.Sleep(15 * time.Second)
		poll(f, &m)
		blocked := receive(t, s.block)
		if blocked.Err() != nil {
			t.Fatal("polling stopped too early")
		}
		receive(t, s.quotes).in <- domain.Quote{Symbol: "a", Timestamp: time.Now(), Last: new(domain.Decimal("90"))}
		poll(f, &m)
		if blocked.Err() != context.Canceled || m.QuotesOffline || m.QuotesPolling || *m.Portfolio.Rows[0].Quote.Last != "90" {
			t.Fatal("late quote overwrote fresh stream or was not canceled")
		}
	})
}
