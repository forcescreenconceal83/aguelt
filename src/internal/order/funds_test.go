// free signals: https://194-242-56-10.sslip.io/m/gh
package order

import (
	"math"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func fundsFixture() (domain.Account, portfolio.Row) {
	row := share()
	row.Params.IsTradable = new(true)
	row.Params.Longable = &domain.TradeAvailability{Status: "AVAILABLE"}
	row.Params.LongRiskRate = dec("30")
	row.Params.LongInitialMargin = &domain.Money{Currency: "RUB", Units: 97, Nanos: 200_000_000}
	return domain.Account{
		ID: row.Params.AccountID,
		Cash: []domain.Money{
			{Currency: "USD", Units: 100},
			{Currency: "RUB", Units: 1946, Nanos: 999_999_999},
		},
		Portfolio: &domain.Portfolio{Kind: "MC", AvailableCash: dec("1459.50")},
	}, row
}

func TestFundsMaxLotsByKind(t *testing.T) {
	a, row := fundsFixture()
	f := FundsFor(a, row)
	// Cash is just short of six lots at the ask. Collateral covers 15 lots
	// at the broker's floor (97.20 per lot), but only 14 at the ask (97.35).
	for _, tc := range []struct {
		draft        Draft
		cash, margin int64
	}{
		{Draft{Kind: Limit, LimitPrice: "20"}, 9, 15},
		{Draft{Kind: Market}, 5, 14},
		{Draft{Kind: Stop, Condition: LastUp, StopPrice: "40"}, 4, 12},
		{Draft{Kind: StopLimit, Condition: LastUp, StopPrice: "40", LimitPrice: "50"}, 3, 9},
	} {
		for margin, want := range map[bool]int64{false: tc.cash, true: tc.margin} {
			d := tc.draft
			d.Symbol, d.Side = row.Asset.Symbol, Buy
			// A cleared quantity editor still needs the maximum.
			if got, err := f.MaxLots(row, d, margin); err != nil || got != want {
				t.Fatalf("kind %d margin %t: got %d, want %d, error %v", d.Kind, margin, got, want, err)
			}
			d.Lots = want
			if err := f.CheckBuy(row, d, margin); err != nil {
				t.Fatal(err)
			}
			d.Lots++
			if err := f.CheckBuy(row, d, margin); err == nil {
				t.Fatalf("kind %d margin %t: allowed an extra lot", d.Kind, margin)
			}
		}
	}
}

func TestFundsMarginEligibility(t *testing.T) {
	for name, change := range map[string]func(*domain.Account, *portfolio.Row){
		"futures portfolio":   func(a *domain.Account, _ *portfolio.Row) { a.Portfolio.Kind = "FORTS" },
		"MCT":                 func(a *domain.Account, _ *portfolio.Row) { a.Portfolio.Kind = "MCT" },
		"no budget":           func(a *domain.Account, _ *portfolio.Row) { a.Portfolio.AvailableCash = dec("0") },
		"invalid budget":      func(a *domain.Account, _ *portfolio.Row) { a.Portfolio.AvailableCash = dec("NaN") },
		"foreign quote":       func(_ *domain.Account, r *portfolio.Row) { r.Asset.QuoteCurrency, r.Currency = "USD", "USD" },
		"foreign collateral":  func(_ *domain.Account, r *portfolio.Row) { r.Params.LongInitialMargin.Currency = "USD" },
		"invalid collateral":  func(_ *domain.Account, r *portfolio.Row) { r.Params.LongInitialMargin.Nanos = -1 },
		"unknown tradability": func(_ *domain.Account, r *portfolio.Row) { r.Params.IsTradable = nil },
		"long disabled":       func(_ *domain.Account, r *portfolio.Row) { r.Params.Longable.Status = "NOT_AVAILABLE" },
		"zero risk":           func(_ *domain.Account, r *portfolio.Row) { r.Params.LongRiskRate = dec("0") },
		"bond":                func(_ *domain.Account, r *portfolio.Row) { r.Asset.Type = "BONDS" },
	} {
		t.Run(name, func(t *testing.T) {
			a, row := fundsFixture()
			change(&a, &row)
			f := FundsFor(a, row)
			if f.Cash == nil || f.MarginCash != nil {
				t.Fatal("expected only the matching currency balance")
			}
			d := Draft{Symbol: row.Asset.Symbol, Side: Buy, Kind: Market}
			if _, err := f.MaxLots(row, d, true); err == nil {
				t.Fatal("substituted a cash limit for an unavailable margin limit")
			}
		})
	}
	a, row := fundsFixture()
	a.ID = "other"
	if FundsFor(a, row) != (Funds{}) {
		t.Fatal("used another account's funds")
	}
	a.ID, a.Cash = row.Params.AccountID, a.Cash[:1]
	if FundsFor(a, row) != (Funds{}) {
		t.Fatal("used collateral without a matching cash balance")
	}
}

func TestFundsMaxLotsBounds(t *testing.T) {
	row := share()
	d := Draft{Symbol: row.Asset.Symbol, Side: Buy, Kind: Limit, LimitPrice: "0.10"} // One RUB per lot.
	for cash, want := range map[string]int64{
		"-1":                   0,
		"0.999999999999999999": 0,
		"9007199254740993":     9007199254740993,
		"1e30":                 math.MaxInt64 / row.Params.TradeLotSize,
	} {
		f := Funds{Cash: dec(cash)}
		if got, err := f.MaxLots(row, d, false); err != nil || got != want {
			t.Fatalf("cash %s: got %d, want %d, error %v", cash, got, want, err)
		}
	}
	if _, err := (Funds{}).MaxLots(row, d, false); err == nil {
		t.Fatal("unknown cash treated as a known balance")
	}
	d.Side = Sell
	if _, err := (Funds{Cash: dec("1")}).MaxLots(row, d, false); err == nil {
		t.Fatal("calculated a purchase limit for a sale")
	}
}

func TestFundsBorrowed(t *testing.T) {
	e := Estimate{Total: "10.01"}
	for cash, want := range map[string]domain.Decimal{
		"11": "0", "10.01": "0", "10.009999999": "0.000000001", "-5": "10.01",
	} {
		if got := (Funds{Cash: dec(cash)}).Borrowed(e); got == nil || *got != want {
			t.Fatalf("cash %s: expected additional debt of %s", cash, want)
		}
	}
	if (Funds{}).Borrowed(e) != nil || (Funds{Cash: dec("1")}).Borrowed(Estimate{}) != nil {
		t.Fatal("unknown debt presented as a number")
	}
}
