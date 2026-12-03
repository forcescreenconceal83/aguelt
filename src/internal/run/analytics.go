// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package run

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/analytics"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type analysisSource interface {
	Source
	Clock(context.Context) (time.Time, error)
	Transactions(context.Context, string, time.Time, time.Time) ([]domain.Transaction, error)
	Trades(context.Context, string, time.Time, time.Time) ([]domain.Trade, error)
}

// Each visit gets a fresh mailbox. Only Poll applies the three immutable
// updates (account, allocation, history), leaving the user's selection intact.
type analysisUpdate func(*app.Analysis)
type analysisLoad struct {
	cancel  context.CancelFunc
	updates <-chan analysisUpdate
}

func unavailable(a *app.Analysis) {
	const reason = "Не удалось обновить счёт. Повторите загрузку."
	a.Loading, a.LoadingAssets = false, false
	a.Allocation = analytics.Allocation{Problem: reason}
	a.Result = analytics.Result{ChartProblem: reason, TotalProblem: reason}
}

func (f *Feed) Analyze(m *app.Model) {
	if f == nil {
		unavailable(&m.Analysis)
		return
	}
	if f.analysis != nil {
		f.analysis.cancel()
		f.analysis = nil
	}
	src, ok := f.src.(analysisSource)
	if !ok {
		unavailable(&m.Analysis)
		return
	}
	known := map[string]domain.Asset{}
	for symbol, item := range f.items {
		if item.Asset.Symbol == symbol {
			known[symbol] = item.Asset
		}
	}
	ctx, cancel := context.WithTimeout(f.ctx, 90*time.Second)
	updates := make(chan analysisUpdate, 3)
	f.analysis = &analysisLoad{cancel, updates}
	go func() {
		defer cancel()
		defer close(updates)
		f.readAnalysis(ctx, src, known, updates)
	}()
}

func (f *Feed) pollAnalysis(m *app.Model) bool {
	if f.analysis == nil {
		return false
	}
	if m.Page != app.Analytics {
		f.analysis.cancel()
		f.analysis = nil
		return false
	}
	changed := false
	for {
		select {
		case apply, ok := <-f.analysis.updates:
			if !ok {
				f.analysis = nil
				return changed
			}
			apply(&m.Analysis)
			changed = true
		default:
			return changed
		}
	}
}

// Share the feed's two slots with regular quotes and account refreshes.
// A batch writes to disjoint result slots and joins before publishing.
func (f *Feed) batch(ctx context.Context, n int, work func(int)) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for i := range n {
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case f.slots <- struct{}{}:
		}
		wg.Go(func() {
			defer func() { <-f.slots }()
			work(i)
		})
	}
}

func (f *Feed) readAnalysis(ctx context.Context, src analysisSource, known map[string]domain.Asset, updates chan<- analysisUpdate) {
	var account domain.Account
	var at time.Time
	var accountErr, clockErr error
	f.batch(ctx, 2, func(i int) {
		if i == 0 {
			account, accountErr = src.GetAccount(ctx, f.id)
		} else {
			at, clockErr = src.Clock(ctx)
		}
	})
	if accountErr != nil || account.ID != f.id || ctx.Err() != nil {
		updates <- unavailable
		return
	}
	if clockErr != nil {
		at = time.Time{}
	}
	updates <- func(a *app.Analysis) {
		a.Snapshot, a.At = portfolio.Build(account, nil), at
		a.InitialMargin, a.MaintenanceMargin = nil, nil
		if p := account.Portfolio; p != nil && p.Kind == "MC" {
			a.InitialMargin, a.MaintenanceMargin = p.InitialMargin, p.MaintenanceMargin
		}
	}
	// Get metadata even for holdings the user hasn't scrolled to yet.
	symbols := map[string]bool{}
	for _, p := range account.Positions {
		if p.Symbol != "" && (p.Quantity == nil || !p.Quantity.IsZero()) {
			symbols[p.Symbol] = true
		}
	}
	f.analysisAssets(ctx, symbols, known)
	items := make(map[string]portfolio.Instrument, len(known))
	for symbol, v := range known {
		items[symbol] = portfolio.Instrument{Asset: v}
	}
	snapshot := portfolio.Build(account, items)
	allocation := analytics.Allocate(snapshot)
	updates <- func(a *app.Analysis) {
		a.Snapshot, a.Allocation = snapshot, allocation
		a.LoadingAssets = false
	}
	result := f.readHistory(ctx, src, account, at, symbols, known)
	updates <- func(a *app.Analysis) { a.Result = result; a.Loading = false }
}

func (f *Feed) analysisAssets(ctx context.Context, symbols map[string]bool, known map[string]domain.Asset) {
	var missing []string
	for s := range symbols {
		if _, ok := known[s]; !ok {
			missing = append(missing, s)
		}
	}
	assets := make([]domain.Asset, len(missing))
	f.batch(ctx, len(missing), func(i int) {
		if v, err := f.src.GetAsset(ctx, f.id, missing[i]); err == nil && v.Symbol == missing[i] {
			assets[i] = v
		}
	})
	for i, v := range assets {
		known[missing[i]] = v
	}
}

func (f *Feed) readHistory(ctx context.Context, src analysisSource, account domain.Account, at time.Time, symbols map[string]bool, assets map[string]domain.Asset) (result analytics.Result) {
	failed := func(reason string) analytics.Result {
		return analytics.Result{ChartProblem: reason, TotalProblem: reason}
	}
	if at.IsZero() {
		return failed("Не удалось получить время сервера.")
	}
	if account.Portfolio == nil || account.Portfolio.Kind != "MC" {
		return failed("Расчёт доступен для рублёвого счёта MC.")
	}
	base := analytics.Start(account, at)
	from := base.AddDate(0, 0, 1)
	begin := from
	for _, d := range []*time.Time{account.OpenAccountDate, account.FirstNonTradeDate} {
		if d != nil && !d.IsZero() && d.Before(begin) {
			begin = *d
		}
	}
	var tx []domain.Transaction
	var trades []domain.Trade
	var txErr, tradeErr error
	f.batch(ctx, 2, func(i int) {
		if i == 0 && begin.Before(at) {
			tx, txErr = src.Transactions(ctx, f.id, begin, at)
		}
		if i == 1 && from.Before(at) {
			trades, tradeErr = src.Trades(ctx, f.id, from, at)
		}
	})
	if txErr != nil || ctx.Err() != nil {
		return failed("Не удалось загрузить операции по счёту.")
	}
	result.Total, result.TotalProblem = analytics.Lifetime(account, tx)
	if tradeErr != nil {
		result.ChartProblem = "Не удалось загрузить историю сделок."
		return result
	}
	// If the broker truncated history, we need evidence that its coverage
	// starts at or before the chart. Both lists are sorted by the adapter.
	if first := account.FirstTradeDate; first != nil && !first.Before(from) && (len(trades) == 0 || !trades[0].At.Equal(*first)) {
		result.ChartProblem = "Неполная история сделок."
		return result
	}
	if first := account.FirstNonTradeDate; first != nil && (len(tx) == 0 || !tx[0].At.Equal(*first) && !tx[0].At.Before(from)) {
		result.ChartProblem = "Неполная история операций."
		return result
	}
	for _, trade := range trades {
		symbols[trade.Symbol] = true
	}
	f.analysisAssets(ctx, symbols, assets) // includes instruments sold in full during the period
	names := slices.Sorted(maps.Keys(symbols))
	series := make([][]domain.Candle, len(names))
	f.batch(ctx, len(names), func(i int) {
		if v, err := src.Bars(ctx, names[i], "D", base.AddDate(0, 0, -12), at); err == nil {
			series[i] = v
		}
	})
	bars := map[string][]domain.Candle{}
	for i, name := range names {
		bars[name] = series[i]
	}
	result.Points, result.ChartProblem = analytics.Reconstruct(account, at, tx, trades, assets, bars)
	return result
}
