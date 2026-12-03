// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package run

import (
	"context"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type operationsLoad struct {
	account, days int
	cancel        context.CancelFunc
	reply         <-chan operationsResult
}

type operationsResult struct {
	from, to                         time.Time
	trades                           []domain.Trade
	tx                               []domain.Transaction
	tradeProblem, txProblem, failure string
}

// Each visit or refresh owns a single reply. A slow previous request must
// never supply rows for a new period, even if the user switches back.
func (f *Feed) LoadOperations(m *app.Model) {
	if f == nil {
		m.Ops.Fail("Счёт недоступен.")
		return
	}
	if f.operations != nil {
		f.operations.cancel()
		f.operations = nil
	}
	if m.Page != app.Operations {
		return
	}
	src, ok := f.src.(analysisSource)
	days := m.Ops.Days
	if !ok || f.ctx.Err() != nil || days < 1 || days > 90 {
		m.Ops.Fail("История операций недоступна.")
		return
	}
	ctx, cancel := context.WithTimeout(f.ctx, 30*time.Second)
	reply := make(chan operationsResult, 1)
	f.operations = &operationsLoad{account: m.Account, days: days, cancel: cancel, reply: reply}
	m.Ops.Loading = true
	go func() {
		defer cancel()
		reply <- f.readOperations(ctx, src, days)
	}()
}

func (f *Feed) pollOperations(m *app.Model) bool {
	load := f.operations
	if load == nil {
		return false
	}
	if m.Page != app.Operations || m.Account != load.account || m.Ops.Days != load.days || !m.Ops.Loading {
		load.cancel()
		f.operations = nil
		return false
	}
	select {
	case r := <-load.reply:
		f.operations = nil
		if r.failure != "" {
			m.Ops.Fail(r.failure)
		} else {
			r.checkCoverage(f.account)
			m.Ops.Apply(r.from, r.to, r.trades, r.tx, r.tradeProblem, r.txProblem)
		}
		return true
	default:
		return false
	}
}

// A successful reply can start too late. Keep the records we did receive
// and flag a gap only if the known first event falls inside this interval.
// Both endpoints return rows oldest first.
func (r *operationsResult) checkCoverage(account domain.Account) {
	inPeriod := func(first *time.Time) bool {
		return first != nil && !first.Before(r.from) && first.Before(r.to)
	}
	if first := account.FirstTradeDate; r.tradeProblem == "" && inPeriod(first) && (len(r.trades) == 0 || first.Before(r.trades[0].At)) {
		r.tradeProblem = "Сделки · неполная история"
	}
	if first := account.FirstNonTradeDate; r.txProblem == "" && inPeriod(first) && (len(r.tx) == 0 || first.Before(r.tx[0].At)) {
		r.txProblem = "Операции · неполная история"
	}
}

func (f *Feed) readOperations(ctx context.Context, src analysisSource, days int) operationsResult {
	var r operationsResult
	var clockErr error
	f.batch(ctx, 1, func(int) { r.to, clockErr = src.Clock(ctx) })
	if clockErr != nil || r.to.IsZero() || ctx.Err() != nil {
		r.failure = "Не удалось получить время Финама."
		return r
	}
	// Calendar days include today. The device's timezone and local clock
	// must not affect the interval supplied to either history endpoint.
	at := r.to.In(time.FixedZone("MSK", 3*3600))
	r.from = time.Date(at.Year(), at.Month(), at.Day()+1-days, 0, 0, 0, 0, at.Location())
	if r.from.Equal(r.to) {
		return r // Today at exactly midnight is still empty.
	}

	// A batch may expire before a slot is available. Preserve a completed
	// sibling and never represent a skipped request as an empty history.
	tradeErr, txErr := context.DeadlineExceeded, context.DeadlineExceeded
	f.batch(ctx, 2, func(i int) {
		if i == 0 {
			r.trades, tradeErr = src.Trades(ctx, f.id, r.from, r.to)
		} else {
			r.tx, txErr = src.Transactions(ctx, f.id, r.from, r.to)
		}
	})
	if tradeErr != nil {
		r.trades, r.tradeProblem = nil, operationsProblem("Сделки", tradeErr)
	}
	if txErr != nil {
		r.tx, r.txProblem = nil, operationsProblem("Операции", txErr)
	}
	if tradeErr != nil && txErr != nil {
		r.failure = r.tradeProblem + "  /  " + r.txProblem
	}
	return r
}

func operationsProblem(source string, err error) string {
	switch status.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied:
		return source + " · нет доступа"
	case codes.ResourceExhausted:
		return source + " · лимит API"
	}
	reason, _ := classify(err)
	return source + " · " + reason
}
