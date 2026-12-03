// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package portfolio

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestPositionResultsAreCompleteAndPeriodScoped(t *testing.T) {
	p := Portfolio{Currency: "RUB", UnrealizedProfit: dec("-51.13")}
	for _, s := range []string{"100", "0", "0.001", "-0.012", "-90"} {
		p.Rows = append(p.Rows, Row{Currency: "RUB", Position: domain.Position{DailyPnL: dec(s)}})
	}
	if n, c := p.PositionResult(false); n == nil || *n != "9.989" || c != "RUB" {
		t.Fatal("daily sum must include off-screen positions before rounding")
	}
	p.Rows[4].Currency = "USD"
	if n, _ := p.PositionResult(false); n != nil {
		t.Fatal("mixed currencies were added")
	}
	p.Rows[4].Currency = "RUB"
	p.Rows[4].Position.DailyPnL = nil
	if n, _ := p.PositionResult(false); n != nil {
		t.Fatal("incomplete daily sum")
	}
	if n, c := p.PositionResult(true); n != p.UnrealizedProfit || c != "RUB" {
		t.Fatal("all-time result must use the broker's aggregate")
	}
}

func position() (domain.Account, Instrument) {
	const symbol = "TEST@EX"
	account := domain.Account{
		ID: "one", Equity: dec("700.04"), UnrealizedProfit: dec("-0.42"),
		Cash: []domain.Money{{Currency: "RUB", Units: 543}, {Currency: "EUR", Units: 12}},
		Positions: []domain.Position{{
			Symbol: symbol, Quantity: dec("-25"), CurrentPrice: dec("15.80"), CurrentPriceCurrency: "RUB",
			DailyPnL: dec("1.11"), UnrealizedPnL: dec("-0.42"),
		}},
	}
	instrument := Instrument{
		Asset: domain.Asset{
			Symbol: symbol, Ticker: "TEST", MIC: "EX", Name: "Test", Type: "STOCK",
			QuoteCurrency: "RUB", PriceCost: "1.00", LotSize: dec("100"),
		},
		Params: domain.AssetParams{Symbol: symbol, AccountID: account.ID, TradeLotSize: 10},
		Quote:  domain.Quote{Symbol: symbol, Last: dec("15.999")},
	}
	return account, instrument
}

func TestBuildKeepsBrokerOrderAndResults(t *testing.T) {
	a, i := position()
	a.Positions = append(a.Positions,
		domain.Position{Symbol: "TEST@OTHER", Quantity: dec("0")},
		domain.Position{Symbol: "TEST@EX", Quantity: nil},
		domain.Position{},
	)
	b := Build(a, map[string]Instrument{"TEST@EX": i})
	if b.Equity != a.Equity || b.UnrealizedProfit != a.UnrealizedProfit || len(b.Cash) != 2 || b.Cash[1].Currency != "EUR" {
		t.Fatal("broker summary or currency missing")
	}
	if len(b.Rows) != len(a.Positions) {
		t.Fatal("dropped positions")
	}
	for n, r := range b.Rows {
		if r.Position != a.Positions[n] {
			t.Fatal("changed position or PnL")
		}
	}
	row := b.Rows[0]
	if row.Ticker != "TEST" || row.Venue != "EX" || row.Name != "Test" || row.Currency != "RUB" || row.Price != i.Quote.Last {
		t.Fatal("wrong instrument metadata")
	}
	if row.Lots == nil || *row.Lots != "-2.5" || row.Value == nil || *row.Value != "-399.975" {
		t.Fatal("wrong lot or value conversion")
	}
	if b.Rows[1].Venue != "OTHER" || b.Rows[1].Name != "" || b.Rows[1].Lots != nil || b.Rows[1].Price != nil {
		t.Fatal("mixed venues")
	}
	if b.Rows[2].Lots != nil || b.Rows[2].Value != nil {
		t.Fatal("missing quantity treated as zero")
	}
	b.Cash[0].Units = 0
	if a.Cash[0].Units == 0 {
		t.Fatal("summary aliases original cash slice")
	}
}

func TestBuildRejectsMismatchedData(t *testing.T) {
	a, i := position()
	i.Asset.Symbol = "TEST@OTHER"
	i.Params.AccountID = "two"
	i.Quote.Symbol = "OTHER@EX"
	r := Build(a, map[string]Instrument{"TEST@EX": i}).Rows[0]
	if r.Asset.Symbol != "" || r.Params.AccountID != "" || r.Quote.Symbol != "" || r.Price != a.Positions[0].CurrentPrice ||
		r.Name != "" || r.Value != nil || r.Lots != nil {
		t.Fatal("merged mismatched metadata")
	}
}

func TestBuildUnknownLotSizeAndPartialLots(t *testing.T) {
	a, i := position()
	i.Params.TradeLotSize = 0
	r := buildRow(a.ID, a.Positions[0], i)
	if r.Lots == nil || *r.Lots != "-0.25" {
		t.Fatal("expected reference lot size")
	}
	for _, size := range []*domain.Decimal{nil, dec("0"), dec("-1"), dec("3")} {
		i.Asset.LotSize = size
		if buildRow(a.ID, a.Positions[0], i).Lots != nil {
			t.Fatal("fabricated or rounded lot count")
		}
	}
	i.Params.TradeLotSize = 10
	a.Positions[0].Quantity = dec("0")
	if zero := buildRow(a.ID, a.Positions[0], i); zero.Lots == nil || !zero.Lots.IsZero() || zero.Value == nil || !zero.Value.IsZero() {
		t.Fatal("lost explicit zero")
	}
}

func TestBuildOmitsUncertainValuations(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*domain.Asset)
	}{
		{"bond", func(a *domain.Asset) { a.Bond = &domain.BondDetails{} }},
		{"future", func(a *domain.Asset) { a.Future = &domain.FutureDetails{} }},
		{"option", func(a *domain.Asset) { a.Option = &domain.OptionDetails{} }},
		{"unknown class", func(a *domain.Asset) { a.Type = "?" }},
		{"multiplier", func(a *domain.Asset) { a.PriceCost = "100" }},
		{"unknown currency", func(a *domain.Asset) { a.QuoteCurrency = "" }},
		{"different currency", func(a *domain.Asset) { a.QuoteCurrency = "USD" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, i := position()
			tt.edit(&i.Asset)
			r := buildRow(a.ID, a.Positions[0], i)
			if r.Value != nil || r.Currency != "RUB" || r.Price != a.Positions[0].CurrentPrice {
				t.Fatal("assigned potentially invalid quote price or value")
			}
		})
	}
}

func TestBuildUsesExactPositionPriceWithoutLastTrade(t *testing.T) {
	a, i := position()
	i.Asset.Type = "ETF"
	i.Quote = domain.Quote{Symbol: i.Asset.Symbol, Bid: dec("14")}
	a.Positions[0].Quantity = dec("9007199254740993")
	a.Positions[0].CurrentPrice = dec("1.01")
	r := buildRow(a.ID, a.Positions[0], i)
	if r.Value == nil || *r.Value != "9097271247288402.93" || r.Price != a.Positions[0].CurrentPrice {
		t.Fatal("lost precision or used bid instead of broker price")
	}
}

func TestBuildFinamInstrumentScales(t *testing.T) {
	for _, tt := range []struct {
		symbol, kind string
		cost         domain.Decimal
		valued       bool
	}{
		{"SBER@MISX", "EQUITIES", "1.0000000000000002", true},
		{"LQDT@MISX", "FUNDS", "1.0000000000000004", true},
		{"SU26254RMFS1@MISX", "BONDS", "10.000000000000004", false},
		{"BOND@MISX", "BONDS", "1", false},
		{"TEST@MISX", "EQUITIES", "1.000000000000001", false},
		{"TEST@MISX", "FUNDS", "0.99999999999999", false},
		{"TEST@MISX", "EQUITIES", "", false},
	} {
		t.Run(tt.symbol, func(t *testing.T) {
			i := Instrument{
				Asset: domain.Asset{Symbol: tt.symbol, Type: tt.kind, QuoteCurrency: "RUB", PriceCost: tt.cost},
				Quote: domain.Quote{Symbol: tt.symbol, Last: dec("10.03")},
			}
			p := domain.Position{Symbol: tt.symbol, Quantity: dec("100000"), CurrentPrice: dec("9.40"), CurrentPriceCurrency: "RUB"}
			r := buildRow("one", p, i)
			if (r.Value != nil) != tt.valued {
				t.Fatalf("incorrect price scale for %s", tt.kind)
			}
			if tt.valued && (*r.Value != "1003000" || r.Price != i.Quote.Last) {
				t.Fatal("price-cost noise changed position value")
			}
			if !tt.valued && r.Price != p.CurrentPrice {
				t.Fatal("unclear quote replaced broker price")
			}
		})
	}
}
