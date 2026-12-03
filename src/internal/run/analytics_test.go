package run

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type analysisTestSource struct {
	*testSource
	at        time.Time
	block     chan context.Context
	daily     chan string
	txErr     error
	truncated bool
}

func analysisFixture(t *testing.T) (*analysisTestSource, *Feed, *app.Model) {
	t.Helper()
	s := &analysisTestSource{
		testSource: fixture("first", "A@MISX", "B@MISX", "C@MISX", "D@MISX", "E@MISX"),
		at:         time.Date(2026, 1, 16, 12, 0, 0, 0, time.UTC), daily: make(chan string, 64),
	}
	a := &s.account
	a.OpenAccountDate = new(s.at.AddDate(0, 0, -41))
	a.FirstNonTradeDate = new(s.at.AddDate(0, 0, -40))
	a.FirstTradeDate = new(s.at.AddDate(0, 0, -39))
	a.Equity = new(domain.Decimal("100"))
	a.Cash = []domain.Money{{Currency: "RUB", Units: 50}}
	a.Portfolio = &domain.Portfolio{Kind: "MC", InitialMargin: new(domain.Decimal("18")), MaintenanceMargin: new(domain.Decimal("9"))}
	for i := range a.Positions {
		p := &a.Positions[i]
		p.Quantity, p.CurrentPrice, p.CurrentPriceCurrency = new(domain.Decimal("1")), new(domain.Decimal("10")), "RUB"
	}
	m := &app.Model{Page: app.Holdings}
	f := Start(t.Context(), s, a.ID, once)
	t.Cleanup(f.Close)
	poll(f, m)
	settle(f, m)
	return s, f, m
}

func (s *analysisTestSource) Clock(context.Context) (time.Time, error) {
	return s.at, nil
}

func (s *analysisTestSource) GetAsset(_ context.Context, id, symbol string) (domain.Asset, error) {
	if id != s.account.ID {
		return domain.Asset{}, errors.New("wrong account")
	}
	return domain.Asset{Symbol: symbol, MIC: "MISX", QuoteCurrency: "RUB", Type: "EQUITIES", PriceCost: "1"}, nil
}

func (s *analysisTestSource) Transactions(ctx context.Context, id string, from, to time.Time) ([]domain.Transaction, error) {
	if s.block != nil {
		s.block <- ctx
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if s.txErr != nil {
		return nil, s.txErr
	}
	if id != s.account.ID || !from.Before(to) {
		return nil, errors.New("wrong transaction request")
	}
	deposit := *s.account.FirstNonTradeDate
	if s.truncated {
		deposit = s.at.AddDate(0, 0, -1)
	}
	if deposit.Before(from) || !deposit.Before(to) {
		return nil, nil
	}
	return []domain.Transaction{{ID: "cash", Category: "DEPOSIT", At: deposit, Change: &domain.Money{Currency: "RUB", Units: 90}}}, nil
}

func (s *analysisTestSource) Trades(_ context.Context, id string, from, to time.Time) ([]domain.Trade, error) {
	sale := s.at.AddDate(0, 0, -1)
	if id != s.account.ID || sale.Before(from) || !sale.Before(to) {
		return nil, errors.New("wrong trade request")
	}
	return []domain.Trade{{ID: "sale", Symbol: "SOLD@MISX", At: sale, Side: "SELL", Currency: "RUB",
		Price: new(domain.Decimal("30")), Quantity: new(domain.Decimal("1"))}}, nil
}

func (s *analysisTestSource) Bars(ctx context.Context, symbol, period string, from, to time.Time) ([]domain.Candle, error) {
	if period != "D" {
		return s.testSource.Bars(ctx, symbol, period, from, to)
	}
	s.daily <- symbol
	closePrice := domain.Decimal("10")
	if symbol == "SOLD@MISX" {
		closePrice = "20"
	}
	var bars []domain.Candle
	for at := from; at.Before(to); at = at.AddDate(0, 0, 1) {
		bars = append(bars, domain.Candle{Timestamp: at, Close: &closePrice})
	}
	return bars, nil
}

func startAnalysis(t *testing.T, f *Feed, m *app.Model, key app.Key) {
	t.Helper()
	if m.Handle(key) != app.FetchAnalysis || m.Page != app.Analytics {
		t.Fatal("expected an analysis request")
	}
	f.Analyze(m)
}

func finishAnalysis(t *testing.T, f *Feed, m *app.Model) {
	t.Helper()
	for range 200 {
		time.Sleep(100 * time.Millisecond)
		poll(f, m)
		if !m.Analysis.Loading && !m.Analysis.LoadingAssets {
			return
		}
	}
	t.Fatal("analysis worker did not finish")
}

func TestFeedAnalysisCompletePortfolioAndRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := analysisFixture(t)
		if len(m.Portfolio.Rows) != 5 || m.Portfolio.Rows[4].Asset.Symbol != "" || len(s.daily) != 0 {
			t.Fatal("expected the fifth holding to be outside the initial viewport")
		}
		startAnalysis(t, f, m, app.Next)
		synctest.Wait()
		if !m.Analysis.Loading || len(m.Analysis.Result.Points) != 0 {
			t.Fatal("worker changed the model before Poll")
		}
		finishAnalysis(t, f, m)
		var symbols []string
		for len(s.daily) != 0 {
			symbols = append(symbols, <-s.daily)
		}
		slices.Sort(symbols)
		if !slices.Equal(symbols, []string{"A@MISX", "B@MISX", "C@MISX", "D@MISX", "E@MISX", "SOLD@MISX"}) {
			t.Fatalf("unexpected daily candle requests: %v", symbols)
		}
		a := m.Analysis
		if !a.At.Equal(s.at) || a.Allocation.Problem != "" || len(a.Allocation.Groups[0]) != 6 ||
			a.InitialMargin == nil || *a.InitialMargin != "18" || a.MaintenanceMargin == nil || *a.MaintenanceMargin != "9" {
			t.Fatalf("missing allocation or snapshot details: %s", a.Allocation.Problem)
		}
		r := a.Result
		if r.Total == nil || *r.Total != "10" || len(r.Points) != 32 || r.Points[0].Value == nil || *r.Points[0].Value != "90" ||
			r.Points[31].Value == nil || *r.Points[31].Value != "100" {
			t.Fatalf("sold security or older deposit missing: %s / %s", r.TotalProblem, r.ChartProblem)
		}

		// A live account update must not change the valuation until refresh.
		s.at = s.at.Add(time.Hour)
		s.account.Equity = new(domain.Decimal("105"))
		s.account.Cash = []domain.Money{{Currency: "RUB", Units: 55}}
		receive(t, s.accounts).in <- s.account
		poll(f, m)
		if m.Portfolio.Equity == nil || *m.Portfolio.Equity != "105" || m.Analysis.Snapshot.Equity == nil || *m.Analysis.Snapshot.Equity != "100" {
			t.Fatal("live portfolio and frozen valuation were mixed")
		}
		startAnalysis(t, f, m, app.Refresh)
		finishAnalysis(t, f, m)
		if !m.Analysis.At.Equal(s.at) || m.Analysis.Snapshot.Equity == nil || *m.Analysis.Snapshot.Equity != "105" ||
			m.Analysis.Result.Total == nil || *m.Analysis.Result.Total != "15" {
			t.Fatal("refresh did not replace the complete valuation")
		}
	})
}

func TestFeedAnalysisCancelAndReopen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := analysisFixture(t)
		s.block = make(chan context.Context, 1)
		startAnalysis(t, f, m, app.Next)
		m.Handle(app.Next)
		poll(f, m)
		request := receive(t, s.block)
		if m.Analysis.Tab != 1 || m.Analysis.LoadingAssets || !m.Analysis.Loading || len(m.Analysis.Allocation.Groups[0]) != 6 {
			t.Fatal("slow history blocked allocation or reset the selected tab")
		}
		m.Handle(app.Back)
		poll(f, m)
		synctest.Wait()
		if !errors.Is(request.Err(), context.Canceled) || m.Page != app.Holdings || m.Analysis.Loading {
			t.Fatal("analysis was not canceled on leaving the page")
		}
		s.block = nil
		startAnalysis(t, f, m, app.Next)
		finishAnalysis(t, f, m)
		if m.Analysis.Result.Total == nil || *m.Analysis.Result.Total != "10" || len(m.Analysis.Result.Points) == 0 {
			t.Fatal("canceled request interfered with the next analysis")
		}
	})
}

func TestFeedAnalysisHistoryFailureStillShowsAllocation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f, m := analysisFixture(t)
		s.txErr = status.Error(codes.Unavailable, "private backend details")
		startAnalysis(t, f, m, app.Next)
		finishAnalysis(t, f, m)
		a := m.Analysis
		if a.Allocation.Problem != "" || len(a.Allocation.Groups[0]) != 6 || a.Result.Total != nil || len(a.Result.Points) > 0 ||
			a.Result.TotalProblem == "" || a.Result.ChartProblem == "" || strings.Contains(a.Result.TotalProblem+a.Result.ChartProblem+m.Error, "private") {
			t.Fatal("history failure hid the structure, exposed details or produced misleading results")
		}
		s.txErr = nil
		startAnalysis(t, f, m, app.Refresh)
		finishAnalysis(t, f, m)
		r := m.Analysis.Result
		if r.ChartProblem != "" || r.TotalProblem != "" || r.Total == nil || len(r.Points) == 0 {
			t.Fatal("history did not recover on refresh")
		}
	})
}

func TestFeedAnalysisTruncatedHistory(t *testing.T) {
	for _, cash := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			s, f, m := analysisFixture(t)
			s.truncated = cash
			if !cash {
				s.account.FirstTradeDate = new(s.at.AddDate(0, 0, -3))
			}
			startAnalysis(t, f, m, app.Next)
			finishAnalysis(t, f, m)
			r := m.Analysis.Result
			if len(r.Points) != 0 || r.ChartProblem == "" || (r.Total == nil) != cash || m.Analysis.Allocation.Problem != "" {
				t.Fatal("inconsistent start date must invalidate only dependent results")
			}
		})
	}
}
