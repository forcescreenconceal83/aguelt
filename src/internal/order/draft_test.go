// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package order

import (
	"math"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func dec(s string) *domain.Decimal { return new(domain.Decimal(s)) }

func share() portfolio.Row {
	const symbol = "TEST@EX"
	return portfolio.Row{
		Position: domain.Position{Symbol: symbol, Quantity: dec("20"), CurrentPrice: dec("30")},
		Asset: domain.Asset{Symbol: symbol, Type: "EQUITIES", QuoteCurrency: "RUB",
			PriceCost: "1.0000000000000002", MinStep: 5, Decimals: 2, LotSize: dec("100")},
		Params: domain.AssetParams{Symbol: symbol, AccountID: "test", TradeLotSize: 10, PriceType: "POSITIVE",
			IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}},
		Quote: domain.Quote{Symbol: symbol, Bid: dec("32.35"), Ask: dec("32.45"), Last: dec("32.4")},
		Price: dec("32.4"), Currency: "RUB",
	}
}

func TestDraftAndEstimate(t *testing.T) {
	for _, tt := range []struct {
		side                                   Side
		price, total, marketPrice, marketTotal domain.Decimal
	}{
		{Buy, "32.45", "649", "32.50", "650"},
		{Sell, "32.35", "647", "32.25", "645"},
	} {
		row := share()
		d, err := New(row, tt.side)
		if err != nil || d.Kind != Limit || d.Lots != 1 || d.LimitPrice != tt.price {
			t.Fatalf("new draft %+v, error %v", d, err)
		}
		d.Lots = 2
		row.Quote.Ask, row.Quote.Bid = dec("32.50"), dec("32.25")
		if got, err := d.Estimate(row); err != nil || got != (Estimate{20, tt.price, tt.total}) {
			t.Fatalf("limit changed with quote or used reference lot: %+v, %v", got, err)
		}
		d.Kind = Market
		if got, err := d.Estimate(row); err != nil || got != (Estimate{20, tt.marketPrice, tt.marketTotal}) {
			t.Fatalf("market used stale limit or wrong side: %+v, %v", got, err)
		}
		if _, err := d.AdjustPrice(row, 1); err == nil {
			t.Fatal("edited market price")
		}
	}
}

func TestMissingOppositePrice(t *testing.T) {
	for _, side := range []Side{Buy, Sell} {
		row := share()
		if side == Buy {
			row.Quote.Ask = nil
		} else {
			row.Quote.Bid = dec("0")
		}
		row.Price = dec("31.95")
		d, err := New(row, side)
		if err != nil || d.LimitPrice != "32.4" {
			t.Fatal("missing last price fallback")
		}
		d.Kind = Market
		if _, err := d.Estimate(row); err == nil {
			t.Fatal("market used a fallback without an opposing quote")
		}
		row.Quote = domain.Quote{}
		d, err = New(row, side)
		if err != nil || d.LimitPrice != "31.95" {
			t.Fatal("missing snapshot fallback")
		}
		row.Price, row.Position.CurrentPrice = nil, nil
		if _, err := New(row, side); err == nil {
			t.Fatal("fabricated a price")
		}
	}
}

func TestExactAmounts(t *testing.T) {
	row := share()
	row.Asset.Type, row.Asset.PriceCost = "FUNDS", "1.0000000000000004"
	row.Asset.MinStep, row.Asset.Decimals = 1, 5
	row.Params.TradeLotSize = 1
	row.Position.Quantity = dec("9007199254740993")
	d := Draft{Symbol: row.Asset.Symbol, Side: Sell, Kind: Limit, Lots: 9007199254740993, LimitPrice: "1.00001"}
	got, err := d.Estimate(row)
	if err != nil || got.Total != "9007289326733540.40993" {
		t.Fatalf("unexpected precision loss: %+v, %v", got, err)
	}
	d.Lots++
	if _, err := d.Estimate(row); err == nil {
		t.Fatal("accepted a sale larger than the position")
	}
}

func TestRejectInvalidOrder(t *testing.T) {
	for name, edit := range map[string]func(*portfolio.Row, *Draft){
		"no trading":       func(r *portfolio.Row, d *Draft) { r.Params.IsTradable = new(false) },
		"no lot":           func(r *portfolio.Row, d *Draft) { r.Params.TradeLotSize = 0 },
		"empty quantity":   func(r *portfolio.Row, d *Draft) { d.Lots = 0 },
		"overflow":         func(r *portfolio.Row, d *Draft) { d.Lots = math.MaxInt64 },
		"bad side":         func(r *portfolio.Row, d *Draft) { d.Side = 0 },
		"bad kind":         func(r *portfolio.Row, d *Draft) { d.Kind = 0 },
		"wrong row":        func(r *portfolio.Row, d *Draft) { d.Symbol = "OTHER@EX" },
		"wrong quote":      func(r *portfolio.Row, d *Draft) { r.Quote.Symbol = "TEST@OTHER" },
		"unbound quote":    func(r *portfolio.Row, d *Draft) { r.Quote.Symbol = "" },
		"wrong instrument": func(r *portfolio.Row, d *Draft) { r.Asset.Symbol = "" },
		"wrong parameters": func(r *portfolio.Row, d *Draft) { r.Params.Symbol = "" },
		"wrong currency":   func(r *portfolio.Row, d *Draft) { r.Currency = "EUR" },
		"bond":             func(r *portfolio.Row, d *Draft) { r.Asset.Type = "BONDS" },
		"derivative":       func(r *portfolio.Row, d *Draft) { r.Asset.Option = &domain.OptionDetails{} },
		"non-unit scale":   func(r *portfolio.Row, d *Draft) { r.Asset.PriceCost = "100" },
		"invalid step":     func(r *portfolio.Row, d *Draft) { r.Asset.MinStep = 0 },
		"huge scale":       func(r *portfolio.Row, d *Draft) { r.Asset.Decimals = math.MaxInt32 },
		"off grid":         func(r *portfolio.Row, d *Draft) { d.LimitPrice = "32.44" },
		"negative":         func(r *portfolio.Row, d *Draft) { d.LimitPrice = "-32.45" },
		"zero":             func(r *portfolio.Row, d *Draft) { d.LimitPrice = "0" },
		"fraction":         func(r *portfolio.Row, d *Draft) { d.LimitPrice = "1/2" },
		"large exponent":   func(r *portfolio.Row, d *Draft) { d.LimitPrice = "1e9999" },
		"short sale":       func(r *portfolio.Row, d *Draft) { d.Side = Sell; r.Position.Quantity = dec("9.99") },
		"missing position": func(r *portfolio.Row, d *Draft) { d.Side = Sell; r.Position.Quantity = nil },
	} {
		t.Run(name, func(t *testing.T) {
			row := share()
			d, err := New(row, Buy)
			if err != nil {
				t.Fatal(err)
			}
			edit(&row, &d)
			if _, err := d.Estimate(row); err == nil {
				t.Fatal("accepted invalid estimate")
			}
		})
	}
}

func TestPriceGrid(t *testing.T) {
	row := share()
	d, err := New(row, Buy)
	if err != nil {
		t.Fatal(err)
	}
	if tick, err := Step(row, d.LimitPrice); err != nil || tick != "0.05" {
		t.Fatalf("step %s, %v", tick, err)
	}
	if p, err := d.AdjustPrice(row, -10); err != nil || p != "31.95" {
		t.Fatalf("adjust %s, %v", p, err)
	}
	if _, err := d.AdjustPrice(row, -649); err == nil {
		t.Fatal("accepted zero price")
	}
	row.Asset.MinStep = 0
	row.Asset.PriceStep = &domain.PriceStep{Step: dec("0.01"), ThresholdPrice: dec("10"), StepFromThreshold: dec("0.05")}
	if step, err := Step(row, "10"); err != nil || step != "0.05" {
		t.Fatalf("threshold step %s, %v", step, err)
	}
	for _, tc := range []struct {
		old, next domain.Decimal
		ticks     int64
	}{
		{"9.99", "10", 1}, {"9.99", "10.45", 10}, {"10.45", "9.99", -10}, {"10", "9.99", -1},
	} {
		d.LimitPrice = tc.old
		if got, err := d.AdjustPrice(row, tc.ticks); err != nil || got != tc.next {
			t.Fatalf("%s + %d ticks: got %s, %v", tc.old, tc.ticks, got, err)
		}
	}
	row.Asset.PriceStep.ThresholdPrice = dec("10.023")
	d.LimitPrice = "10.05"
	if got, err := d.AdjustPrice(row, -1); err != nil || got != "10.02" {
		t.Fatalf("step across misaligned threshold %s, %v", got, err)
	}
	row.Asset.PriceStep.Step = nil
	if _, err := d.AdjustPrice(row, -1); err == nil {
		t.Fatal("accepted incomplete variable grid")
	}
}
