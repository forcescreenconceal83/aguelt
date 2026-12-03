package portfolio

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestEquityShare(t *testing.T) {
	p := Portfolio{Currency: "RUB", Equity: dec("2000")}
	if n := p.EquityShare(dec("-50"), "RUB"); n == nil || *n != "-2.50" {
		t.Fatal("expected a signed share of current equity")
	}
	if p.EquityShare(nil, "RUB") != nil || p.EquityShare(dec("1"), "USD") != nil {
		t.Fatal("missing or mixed-currency income")
	}
	for _, v := range []*domain.Decimal{nil, dec("0"), dec("-1")} {
		p.Equity = v
		if p.EquityShare(dec("10"), "RUB") != nil {
			t.Fatal("unusable equity base")
		}
	}
}

func TestIncomePercentUsesSnapshot(t *testing.T) {
	a, i := position()
	p := &a.Positions[0]
	p.Quantity, p.CurrentPrice, p.AveragePrice = dec("70"), dec("31.81"), dec("33.32")
	p.AveragePriceCurrency = "RUB"
	p.DailyPnL, p.UnrealizedPnL = dec("11.90"), dec("-105.50")
	r := buildRow(a.ID, *p, i)
	if !r.FromQuote || r.Price == p.CurrentPrice {
		t.Fatal("expected an independent live quote")
	}
	if n := r.IncomePercent(false); n == nil || *n != "0.54" {
		t.Fatal("expected daily change from snapshot price")
	}
	if n := r.IncomePercent(true); n == nil || *n != "-4.52" {
		t.Fatal("expected open result relative to cost")
	}
	r.Position.AveragePriceCurrency = "EUR"
	if r.IncomePercent(true) != nil || r.IncomePercent(false) == nil {
		t.Fatal("currency checks should be specific to the selected period")
	}
	r.Position.DailyPnL = dec("2226.70")
	if r.IncomePercent(false) != nil {
		t.Fatal("expected missing result for a zero daily base")
	}
	r.Position.Quantity, r.Position.DailyPnL = dec("-70"), dec("1")
	if r.IncomePercent(false) != nil {
		t.Fatal("unsupported short position")
	}
}

func TestIncomePercentBondRequiresVerifiedScale(t *testing.T) {
	r := Row{
		Venue: "MISX", Currency: "RUB",
		Asset: domain.Asset{Type: "BOND", QuoteCurrency: "RUB", PriceCost: "10.000000000000004",
			Bond: &domain.BondDetails{Currency: "%", FaceValue: dec("1000")}},
		Position: domain.Position{
			Quantity: dec("10"), CurrentPrice: dec("97.76"), CurrentPriceCurrency: "RUB",
			AveragePrice: dec("100"), AveragePriceCurrency: "RUB",
			DailyPnL: dec("-20"), UnrealizedPnL: dec("-224"),
		},
	}
	if n := r.IncomePercent(false); n == nil || *n != "-0.20" {
		t.Fatal("daily change must use the nominal scale")
	}
	if n := r.IncomePercent(true); n == nil || *n != "-2.24" {
		t.Fatal("expected average price as a percentage of par")
	}
	r.Asset.PriceCost = "1"
	if r.IncomePercent(false) != nil || r.IncomePercent(true) != nil {
		t.Fatal("inconsistent bond price multiplier")
	}
}
