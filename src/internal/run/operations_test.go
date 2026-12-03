// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package run

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type operationsRequest struct {
	ctx      context.Context
	account  string
	from, to time.Time
	done     chan error
}

type operationsTestSource struct {
	*testSource
	at         time.Time
	clockErr   error
	trades, tx chan operationsRequest
}

func operationsFixture(t *testing.T) (*operationsTestSource, *Feed, *app.Model) {
	t.Helper()
	s := &operationsTestSource{
		testSource: fixture("second"),
		at:         time.Date(2026, 12, 31, 21, 5, 0, 0, time.UTC),
		trades:     make(chan operationsRequest, 4), tx: make(chan operationsRequest, 4),
	}
	f := Start(t.Context(), s, "second", once)
	t.Cleanup(f.Close)
	m := &app.Model{Page: app.Operations, Account: 1, Ops: app.OperationsView{Days: 7}}
	poll(f, m)
	return s, f, m
}

func (s *operationsTestSource) Clock(context.Context) (time.Time, error) {
	return s.at, s.clockErr
}

func awaitOperations(ctx context.Context, calls chan<- operationsRequest, id string, from, to time.Time) error {
	reply := make(chan error, 1)
	calls <- operationsRequest{ctx: ctx, account: id, from: from, to: to, done: reply}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-reply:
		return err
	}
}

func (s *operationsTestSource) Trades(ctx context.Context, id string, from, to time.Time) ([]domain.Trade, error) {
	err := awaitOperations(ctx, s.trades, id, from, to)
	return []domain.Trade{{At: from, Symbol: "SOLD@MISX", ID: "trade", Side: "BUY", Quantity: new(domain.Decimal("2")), Price: new(domain.Decimal("40")), Currency: "RUB"}}, err
}

func (s *operationsTestSource) Transactions(ctx context.Context, id string, from, to time.Time) ([]domain.Transaction, error) {
	err := awaitOperations(ctx, s.tx, id, from, to)
	return []domain.Transaction{{At: from, ID: "credit", Category: "DEPOSIT", Change: &domain.Money{Currency: "RUB", Units: 100}}}, err
}

func TestOperationsPeriodAndAccount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := operationsFixture(t)
		// 31 Dec 21:05 UTC is 1 Jan 00:05 in Moscow.
		for _, days := range []int{1, 7, 30, 90} {
			m.Ops = app.OperationsView{Days: days}
			f.LoadOperations(m)
			synctest.Wait()
			start := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC).AddDate(0, 0, 1-days)
			for _, req := range []operationsRequest{receive(t, s.trades), receive(t, s.tx)} {
				if req.account != "second" || !req.from.Equal(start) || !req.to.Equal(s.at) {
					t.Fatal("account or Moscow calendar interval mismatch")
				}
				req.done <- nil
			}
			synctest.Wait()
			if !m.Ops.Loading || len(m.Ops.Rows) != 0 {
				t.Fatal("worker modified the model before Poll")
			}
			if !f.Poll(m, time.Now()) || m.Ops.Loading || m.Ops.Problem != "" || len(m.Ops.Rows) != 2 ||
				!m.Ops.From.Equal(start) || !m.Ops.To.Equal(s.at) {
				t.Fatal("operation history not applied")
			}
		}
		time.Sleep(2 * time.Minute)
		poll(f, m)
		synctest.Wait()
		if len(s.tx)+len(s.trades) != 0 {
			t.Fatal("history unexpectedly polled in the background")
		}
	})
}

func TestOperationsPartialAndFailedSources(t *testing.T) {
	denied := status.Error(codes.PermissionDenied, "private")
	quota := status.Error(codes.ResourceExhausted, "private")
	for _, tt := range []struct {
		name       string
		trades, tx error
		rows       int
		reason     string
	}{
		{"transactions only", denied, nil, 1, "доступ"},
		{"trades only", nil, quota, 1, "лимит"},
		{"neither", denied, quota, 0, "доступ"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, f, m := operationsFixture(t)
				f.LoadOperations(m)
				synctest.Wait()
				receive(t, s.trades).done <- tt.trades
				receive(t, s.tx).done <- tt.tx
				poll(f, m)
				if m.Ops.Loading || len(m.Ops.Rows) != tt.rows || !strings.Contains(m.Ops.Problem, tt.reason) || strings.Contains(m.Ops.Problem, "private") {
					t.Fatal("failed source lost independent data or exposed a raw error")
				}
			})
		})
	}
}

func TestOperationsClockAndMidnight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := operationsFixture(t)
		s.clockErr = errors.New("private time failure")
		f.LoadOperations(m)
		poll(f, m)
		if m.Ops.Loading || m.Ops.Problem == "" || strings.Contains(m.Ops.Problem, "private") || len(s.tx)+len(s.trades) != 0 {
			t.Fatal("invalid clock reached history endpoints")
		}
		s.clockErr = nil
		s.at = time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
		m.Ops = app.OperationsView{Days: 1}
		f.LoadOperations(m)
		poll(f, m)
		if m.Ops.Loading || m.Ops.Problem != "" || len(m.Ops.Rows) != 0 || len(s.tx)+len(s.trades) != 0 {
			t.Fatal("midnight must not send an empty interval")
		}
	})
}

func TestOperationsRefreshTimeoutAndExit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := operationsFixture(t)
		f.LoadOperations(m)
		synctest.Wait()
		oldTrade, oldTx := receive(t, s.trades), receive(t, s.tx)
		f.LoadOperations(m)
		synctest.Wait()
		if oldTrade.ctx.Err() != context.Canceled || oldTx.ctx.Err() != context.Canceled {
			t.Fatal("refresh kept the previous read alive")
		}
		receive(t, s.tx).done <- nil
		slow := receive(t, s.trades)
		time.Sleep(time.Minute)
		poll(f, m)
		if slow.ctx.Err() != context.DeadlineExceeded || m.Ops.Loading || len(m.Ops.Rows) != 1 || m.Ops.Problem == "" {
			t.Fatal("timeout discarded the completed source")
		}
		f.LoadOperations(m)
		synctest.Wait()
		active := receive(t, s.tx)
		m.Page = app.Holdings
		poll(f, m)
		if active.ctx.Err() != context.Canceled || f.operations != nil {
			t.Fatal("leaving the page kept reading history")
		}
	})
}

func TestOperationsDiscardQueuedReplyOnAccountChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := operationsFixture(t)
		f.LoadOperations(m)
		synctest.Wait()
		receive(t, s.tx).done <- nil
		receive(t, s.trades).done <- nil
		synctest.Wait()
		m.Account = 0
		poll(f, m)
		if len(m.Ops.Rows) != 0 || f.operations != nil {
			t.Fatal("old account rows applied to another account")
		}
	})
}

func TestOperationsFeedCloseCancelsRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := operationsFixture(t)
		f.LoadOperations(m)
		synctest.Wait()
		trade, tx := receive(t, s.trades), receive(t, s.tx)
		f.Close()
		synctest.Wait()
		if trade.ctx.Err() != context.Canceled || tx.ctx.Err() != context.Canceled || len(f.slots) != 0 || f.Poll(m, time.Now()) {
			t.Fatal("account close retained a history read or applied a stale reply")
		}
	})
}

func TestOperationsTruncatedHistory(t *testing.T) {
	from := time.Unix(100, 0)
	to := from.Add(24 * time.Hour)
	later := from.Add(time.Hour)
	r := operationsResult{from: from, to: to, tx: []domain.Transaction{{At: later}}}
	r.checkCoverage(domain.Account{FirstTradeDate: &to, FirstNonTradeDate: new(from.Add(-time.Hour))})
	if r.tradeProblem != "" || r.txProblem != "" {
		t.Fatal("account dates outside the interval raised a warning")
	}
	r.checkCoverage(domain.Account{FirstTradeDate: &from, FirstNonTradeDate: &from})
	if r.tradeProblem == "" || r.txProblem == "" || len(r.tx) != 1 {
		t.Fatal("truncation lost available history or gave no warning")
	}
}
