// free signals: https://194-242-56-10.sslip.io/m/gh
package analytics

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func checkAmount(t *testing.T, got *domain.Decimal, want domain.Decimal) {
	t.Helper()
	n := portfolio.Rational(got)
	if n == nil || n.Cmp(portfolio.Rational(&want)) != 0 {
		t.Fatalf("got %s, want %s", portfolio.Format(got, 0, 9, false), want)
	}
}

func TestSeriesRebasesAndCompounds(t *testing.T) {
	// The selected two days start at 100. Deposit 100, earn 10%,
	// then lose 10% before a withdrawal of 40. Growth is -1%, not zero.
	r := Result{Points: []Point{
		{Value: new(domain.Decimal("80"))},
		{Value: new(domain.Decimal("100")), Change: new(domain.Decimal("20")), Added: new(domain.Decimal("0"))},
		{Value: new(domain.Decimal("220")), Change: new(domain.Decimal("20")), Added: new(domain.Decimal("100"))},
		{Value: new(domain.Decimal("158")), Change: new(domain.Decimal("-22")), Added: new(domain.Decimal("0"))},
	}}
	for metric, want := range [][]domain.Decimal{
		{"100", "220", "158"}, {"0", "20", "-2"}, {"0", "10", "-1"},
	} {
		got := r.Series(2, metric)
		if len(got) != len(want) || got[0].Change != nil {
			t.Fatalf("metric %d: unexpected baseline or length", metric)
		}
		for i, v := range want {
			checkAmount(t, got[i].Value, v)
		}
	}
	full := r.Series(30, 2)
	if len(full) != 4 {
		t.Fatal("an oversized window should use all available days")
	}
	checkAmount(t, full[3].Value, "23.75")
	checkAmount(t, r.Points[1].Value, "100")
	checkAmount(t, r.Points[1].Change, "20")
}

func TestSeriesNeedsKnownInputs(t *testing.T) {
	r := Result{Points: []Point{
		{Value: new(domain.Decimal("0"))},
		{Value: new(domain.Decimal("0")), Added: new(domain.Decimal("0")), Change: new(domain.Decimal("0"))},
	}}
	if r.Series(0, 0) != nil || r.Series(1, 2) != nil || len(r.Series(1, 1)) != 2 {
		t.Fatal("a zero base rules out only percentage returns")
	}
	r.Points[1].Change = nil
	if r.Series(1, 1) != nil || r.Series(1, 2) != nil || len(r.Series(1, 0)) != 2 {
		t.Fatal("missing change must not become zero profit")
	}
}

func operation(id, category string, at time.Time, rub int64) domain.Transaction {
	return domain.Transaction{
		ID: id, Category: category, At: at, Change: &domain.Money{Currency: "RUB", Units: rub},
	}
}

func TestLifetimeSeparatesFlowsFromIncome(t *testing.T) {
	start := time.Date(2026, 11, 17, 7, 0, 0, 0, time.UTC)
	a := domain.Account{
		Portfolio: &domain.Portfolio{Kind: "MC"}, Equity: new(domain.Decimal("933")),
		OpenAccountDate: &start, FirstNonTradeDate: &start,
	}
	tx := []domain.Transaction{
		operation("1", "DEPOSIT", start, 1000),
		operation("2", "WITHDRAW", start.Add(time.Hour), -300),
		operation("3", "TRANSFER", start.Add(2*time.Hour), 200),
		operation("4", "TRANSFER", start.Add(3*time.Hour), -50),
		operation("5", "INCOME", start.Add(4*time.Hour), 100),
		operation("6", "COMMISSION", start.Add(5*time.Hour), -5),
		operation("7", "TAX", start.Add(6*time.Hour), -12),
	}
	tx[0], tx[1] = tx[1], tx[0] // Completeness depends on the earliest timestamp.
	total, problem := Lifetime(a, tx)
	if problem != "" {
		t.Fatal(problem)
	}
	checkAmount(t, total, "95") // 933 equity - 850 net paid in + 12 withheld.
}

func TestLifetimeRejectsIncompleteHistory(t *testing.T) {
	start := time.Date(2026, 11, 17, 7, 0, 0, 0, time.UTC)
	for name, change := range map[string]func(*domain.Account, *domain.Transaction){
		"unknown start":             func(a *domain.Account, _ *domain.Transaction) { a.FirstNonTradeDate = nil },
		"missing first transaction": func(a *domain.Account, _ *domain.Transaction) { a.FirstNonTradeDate = new(start.Add(-time.Hour)) },
		"unknown operation":         func(_ *domain.Account, tx *domain.Transaction) { tx.Category = "UNKNOWN" },
		"negative deposit":          func(_ *domain.Account, tx *domain.Transaction) { tx.Change.Units = -1 },
		"positive withdrawal":       func(_ *domain.Account, tx *domain.Transaction) { tx.Category = "WITHDRAW" },
		"transfer of securities": func(_ *domain.Account, tx *domain.Transaction) {
			tx.Category, tx.TransferQty = "TRANSFER", new(domain.Decimal("1"))
		},
		"foreign amount": func(_ *domain.Account, tx *domain.Transaction) { tx.Change.Currency = "USD" },
	} {
		t.Run(name, func(t *testing.T) {
			a := domain.Account{
				Portfolio: &domain.Portfolio{Kind: "MC"}, Equity: new(domain.Decimal("1000")),
				OpenAccountDate: &start, FirstNonTradeDate: &start,
			}
			tx := operation("1", "DEPOSIT", start, 1000)
			change(&a, &tx)
			if total, problem := Lifetime(a, []domain.Transaction{tx}); total != nil || problem == "" {
				t.Fatal("incomplete history presented as a lifetime result")
			}
		})
	}
}

type chartInputs struct {
	account domain.Account
	at      time.Time
	tx      []domain.Transaction
	trades  []domain.Trade
	assets  map[string]domain.Asset
	bars    map[string][]domain.Candle
}

func (c chartInputs) reconstruct() ([]Point, string) {
	return Reconstruct(c.account, c.at, c.tx, c.trades, c.assets, c.bars)
}

func twoTradingDays() chartInputs {
	const symbol = "A@MISX"
	deposit := time.Date(2026, 11, 17, 5, 0, 0, 0, time.UTC)
	open := deposit.AddDate(0, 0, -1) // Closing balance on the opening day was zero.
	buy := deposit.Add(3 * time.Hour)
	sell := buy.Add(24 * time.Hour)
	execution := func(id, side string, at time.Time, quantity, price domain.Decimal, fee int64) domain.Trade {
		return domain.Trade{
			ID: id, Symbol: symbol, Side: side, At: at, Currency: "RUB",
			Quantity: &quantity, Price: &price, Commission: &domain.Money{Currency: "RUB", Units: fee},
		}
	}
	return chartInputs{
		account: domain.Account{
			ID: "first", Portfolio: &domain.Portfolio{Kind: "MC"},
			OpenAccountDate: &open, FirstNonTradeDate: &deposit, FirstTradeDate: &buy,
			Equity: new(domain.Decimal("1101")), Cash: []domain.Money{{Currency: "RUB", Units: 951}},
			Positions: []domain.Position{{
				Symbol: symbol, Quantity: new(domain.Decimal("6")),
				CurrentPriceCurrency: "RUB", CurrentPrice: new(domain.Decimal("25")),
			}},
		},
		at: sell.Add(6 * time.Hour),
		tx: []domain.Transaction{
			operation("1", "DEPOSIT", deposit, 1000),
			operation("2", "COMMISSION", buy, -2),
			// 21:30 UTC is already 00:30 the following day in Moscow.
			operation("3", "DEPOSIT", deposit.Add(16*time.Hour+30*time.Minute), 100),
			operation("4", "COMMISSION", sell, -1),
			operation("5", "INCOME", sell.Add(time.Hour), 10),
			operation("6", "TAX", sell.Add(2*time.Hour), -2),
			operation("7", "WITHDRAW", sell.Add(3*time.Hour), -50),
		},
		trades: []domain.Trade{
			execution("buy", "BUY", buy, "10", "20", 2),
			execution("sell", "SELL", sell, "4", "24", 1),
		},
		assets: map[string]domain.Asset{
			symbol: {Symbol: symbol, MIC: "MISX", Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1", LotSize: new(domain.Decimal("10"))},
		},
		bars: map[string][]domain.Candle{
			symbol: {{Timestamp: deposit.Truncate(24 * time.Hour), Close: new(domain.Decimal("22"))}},
		},
	}
}

func TestReconstructBuySellAndCashFlows(t *testing.T) {
	input := twoTradingDays()
	points, problem := input.reconstruct()
	if problem != "" || len(points) != 3 {
		t.Fatalf("expected a baseline and two Moscow trading days, got %d: %s", len(points), problem)
	}
	// Day 1: 798 cash + 10 shares at 22. Day 2: 951 cash + 6 at 25.
	// Each commission is already booked as a transaction.
	checkAmount(t, points[0].Value, "0")
	checkAmount(t, points[1].Value, "1018")
	checkAmount(t, points[1].Added, "1000")
	checkAmount(t, points[1].Change, "18")
	checkAmount(t, points[2].Value, "1101")
	checkAmount(t, points[2].Added, "100")
	checkAmount(t, points[2].Change, "35")
	lifetime, problem := Lifetime(input.account, input.tx)
	if problem != "" {
		t.Fatal(problem)
	}
	checkAmount(t, lifetime, "53")
}

func TestReconstructCalendarWindow(t *testing.T) {
	c := twoTradingDays()
	c.account.OpenAccountDate = new(c.at.AddDate(0, 0, -60))
	bar := &c.bars["A@MISX"][0]
	bar.Timestamp = bar.Timestamp.AddDate(0, 0, -12)
	points, problem := c.reconstruct()
	if problem != "" || len(points) != 32 {
		t.Fatalf("expected 30 full days, today and the starting balance, got %d: %s", len(points), problem)
	}
	// November 18 midnight in Moscow is November 17 at 21:00 UTC.
	end := time.Date(2026, 11, 17, 21, 0, 0, 0, time.UTC)
	for i, pt := range points {
		if !pt.At.Equal(end.AddDate(0, 0, i-31)) {
			t.Fatalf("incorrect Moscow date at index %d: %v", i, pt.At)
		}
	}
	checkAmount(t, points[30].Value, "1018")
}

func TestReconstructRejectsIncompleteInputs(t *testing.T) {
	for name, change := range map[string]func(*chartInputs){
		"missing instrument":  func(c *chartInputs) { c.assets = nil },
		"foreign trade":       func(c *chartInputs) { c.trades[0].Currency = "USD" },
		"missing daily close": func(c *chartInputs) { c.bars = nil },
		"future close": func(c *chartInputs) {
			b := &c.bars["A@MISX"][0]
			b.Timestamp = b.Timestamp.AddDate(0, 0, 1)
		},
		"stale close": func(c *chartInputs) {
			b := &c.bars["A@MISX"][0]
			b.Timestamp = b.Timestamp.AddDate(0, 0, -13)
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := twoTradingDays()
			change(&c)
			if pts, problem := c.reconstruct(); len(pts) != 0 || problem == "" {
				t.Fatal("incomplete inputs produced a chart")
			}
		})
	}
}
