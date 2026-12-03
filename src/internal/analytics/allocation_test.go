package analytics

import (
	"math/big"
	"slices"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func allocationSample() portfolio.Portfolio {
	a := domain.Account{
		Portfolio: &domain.Portfolio{Kind: "MC", AvailableCash: new(domain.Decimal("99999"))},
		Equity:    new(domain.Decimal("10000")),
		Cash:      []domain.Money{{Currency: "RUB", Units: 1000}, {Currency: "USD"}},
	}
	instruments := make(map[string]portfolio.Instrument)
	for _, v := range []struct {
		ticker, kind    string
		price, quantity domain.Decimal
	}{
		{"A", "EQUITIES", "200", "10"},
		{"B", "STOCK", "100", "10"},
		{"F", "FUNDS", "100", "11"},
		{"RU01", "BONDS", "98", "5"},
	} {
		symbol := v.ticker + "@MISX"
		a.Positions = append(a.Positions, domain.Position{
			Symbol: symbol, CurrentPriceCurrency: "RUB", CurrentPrice: &v.price, Quantity: &v.quantity,
		})
		asset := domain.Asset{Symbol: symbol, MIC: "MISX", Type: v.kind, QuoteCurrency: "RUB", PriceCost: "1"}
		if v.kind == "BONDS" {
			asset.Name, asset.PriceCost = "Выпуск 01", "10.000000000000004"
			asset.Bond = &domain.BondDetails{Currency: "%", FaceValue: new(domain.Decimal("1000"))}
		}
		instruments[symbol] = portfolio.Instrument{
			Asset: asset, Quote: domain.Quote{Symbol: symbol, Last: new(domain.Decimal("999"))},
		}
	}
	a.Positions = append(a.Positions, domain.Position{Symbol: "EMPTY", Quantity: new(domain.Decimal("0"))})
	return portfolio.Build(a, instruments)
}

func TestAllocateUsesOneAccountSnapshot(t *testing.T) {
	p := allocationSample()
	if !p.Rows[0].FromQuote {
		t.Fatal("expected a newer price in the portfolio view")
	}
	got := Allocate(p)
	if got.Problem != "" || got.Approx {
		t.Fatalf("unexpected allocation warning: %+v", got)
	}
	want := [3][]Slice{
		{{"Выпуск 01", "4900", "49.00"}, {"A", "2000", "20.00"}, {"F", "1100", "11.00"}, {"Деньги", "1000", "10.00"}, {"B", "1000", "10.00"}},
		{{"Облигации", "4900", "49.00"}, {"Акции", "3000", "30.00"}, {"Фонды", "1100", "11.00"}, {"Деньги", "1000", "10.00"}},
		{{"RUB", "10000", "100.00"}},
	}
	for i, group := range got.Groups {
		if !slices.Equal(group, want[i]) {
			t.Errorf("group %d: got %+v, want %+v", i, group, want[i])
		}
	}
}

func TestAllocateReconciliation(t *testing.T) {
	p := allocationSample()
	p.Cash[0].Units = 900 // 1% short, e.g. accrued interest absent from clean prices.
	got := Allocate(p)
	if !got.Approx || got.Problem != "" || got.Groups[2][0].Value != "9900" || got.Groups[1][3].Value != "900" {
		t.Fatalf("difference must not be added to cash: %+v", got)
	}
	p.Cash[0].Units--
	if got := Allocate(p); got.Problem == "" {
		t.Fatalf("large missing value should block all groups: %+v", got)
	}
}

func TestAllocateCashOnly(t *testing.T) {
	p := portfolio.Portfolio{
		Currency: "RUB", Equity: new(domain.Decimal("123.000000001")),
		Cash:          []domain.Money{{Currency: "RUB", Units: 123, Nanos: 1}},
		AvailableCash: new(domain.Decimal("456")),
	}
	got := Allocate(p)
	want := []Slice{{"Деньги", "123.000000001", "100.00"}}
	if got.Problem != "" || got.Approx || !slices.Equal(got.Groups[0], want) {
		t.Fatalf("expected the exact cash balance: %+v", got)
	}
	p.Cash = nil
	if got := Allocate(p); got.Problem == "" {
		t.Fatal("used free collateral to replace missing cash")
	}
}

func TestAllocateRoundsCompleteCircleAndKeepsListingsDistinct(t *testing.T) {
	p := allocationSample()
	p.Rows = p.Rows[:2]
	p.Rows[0].Position.CurrentPrice = new(domain.Decimal("100"))
	p.Rows[1].Position.Symbol, p.Rows[1].Asset.Symbol = "A@OTHER", "A@OTHER"
	p.Rows[1].Asset.MIC, p.Rows[1].Venue, p.Rows[1].Ticker = "OTHER", "OTHER", "A"
	p.Equity = new(domain.Decimal("3000"))
	got := Allocate(p)
	want := []Slice{{"Деньги", "1000", "33.33"}, {"A@MISX", "1000", "33.34"}, {"A@OTHER", "1000", "33.33"}}
	if !slices.Equal(got.Groups[0], want) {
		t.Fatalf("expected three separate holdings adding to 100%%: %+v", got)
	}
}

func TestAllocateRejectsIncompleteOrSignedValues(t *testing.T) {
	for name, change := range map[string]func(*portfolio.Portfolio){
		"non MC":                func(p *portfolio.Portfolio) { p.Currency = "" },
		"no equity":             func(p *portfolio.Portfolio) { p.Equity = nil },
		"short":                 func(p *portfolio.Portfolio) { p.Rows[0].Position.Quantity = new(domain.Decimal("-1")) },
		"debt":                  func(p *portfolio.Portfolio) { p.Cash[1] = domain.Money{Currency: "RUB", Nanos: -1} },
		"other balance":         func(p *portfolio.Portfolio) { p.Cash[1].Units = 1 },
		"other quote currency":  func(p *portfolio.Portfolio) { p.Rows[0].Asset.QuoteCurrency = "USD" },
		"other price currency":  func(p *portfolio.Portfolio) { p.Rows[0].Position.CurrentPriceCurrency = "USD" },
		"missing metadata":      func(p *portfolio.Portfolio) { p.Rows[0].Asset = domain.Asset{} },
		"missing account price": func(p *portfolio.Portfolio) { p.Rows[0].Position.CurrentPrice = nil },
		"unknown quantity":      func(p *portfolio.Portfolio) { p.Rows[0].Position.Quantity = nil },
		"unknown bond units":    func(p *portfolio.Portfolio) { p.Rows[3].Asset.Bond.Currency = "RUB" },
		"wrong nominal":         func(p *portfolio.Portfolio) { p.Rows[3].Asset.PriceCost = "1" },
	} {
		t.Run(name, func(t *testing.T) {
			p := allocationSample()
			change(&p)
			got := Allocate(p)
			if got.Problem == "" || len(got.Groups[0])+len(got.Groups[1])+len(got.Groups[2]) != 0 {
				t.Fatal("expected an explanation without a partial chart")
			}
		})
	}
}

func TestPriceFactorUsesVerifiedNominal(t *testing.T) {
	bond := allocationSample().Rows[3].Asset
	bond.Bond.FaceValue, bond.PriceCost = new(domain.Decimal("725")), "7.25"
	if factor := PriceFactor(bond); factor == nil || factor.Cmp(big.NewRat(29, 4)) != 0 {
		t.Fatal("expected a nominal other than 1000")
	}
	bond.Symbol, bond.MIC = "RU01@OTHER", "OTHER"
	if PriceFactor(bond) != nil {
		t.Fatal("unsupported bond venue")
	}
}
