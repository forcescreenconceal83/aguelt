// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func depthExample() app.Model {
	const symbol = "DEMO@MISX"
	row := portfolio.Row{
		Position: domain.Position{Symbol: symbol, Quantity: new(domain.Decimal("100"))},
		Asset:    domain.Asset{Symbol: symbol, Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1"},
		Params:   domain.AssetParams{Symbol: symbol, AccountID: "example", IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}, TradeLotSize: 10},
	}
	m := app.Model{Page: app.Instrument, Portfolio: portfolio.Portfolio{Rows: []portfolio.Row{row}}}
	m.Depth.Active, m.Depth.OwnKnown = true, true
	m.Depth.Own = []order.State{
		{Symbol: symbol, Side: order.Buy, Kind: order.Limit, LimitPrice: "276.5700", Status: order.Partial},
		{Symbol: symbol, Side: order.Sell, Kind: order.Limit, LimitPrice: "276.620", Status: order.StatusNew},
	}
	d := domain.Depth{Symbol: symbol, Asks: []domain.DepthLevel{
		{Price: "276.60", Size: "310"}, {Price: "276.61", Size: "970"}, {Price: "276.62", Size: "640"}, {Price: "276.63", Size: "1240"},
		{Price: "276.64", Size: "820"}, {Price: "276.65", Size: "260"},
	}, Bids: []domain.DepthLevel{
		{Price: "276.58", Size: "520"}, {Price: "276.57", Size: "1320"}, {Price: "276.56", Size: "680"}, {Price: "276.55", Size: "410"},
		{Price: "276.54", Size: "370"}, {Price: "276.53", Size: "1400"},
	}}
	m.Depth.SetData(d, time.Date(2026, 1, 1, 12, 30, 7, 0, time.UTC), true)
	return m
}

func TestDepthNumbers(t *testing.T) {
	m := depthExample()
	d := &m.Depth
	if abs, pct := depthSpread(d.Data, "RUB"); abs != "0,02 ₽" || pct != "0,0072 %" {
		t.Fatal(abs, pct)
	}
	if abs, _ := depthSpread(d.Data, "%"); abs != "0,02 п. п." {
		t.Fatal(abs)
	}
	off, first := depthWindow(d.Data.Asks, 6)
	if len(off) != 4 || first != 2 || off[3].Price != "276.65" {
		t.Fatal("wrong scrolled window")
	}
	d.Own = append(d.Own, order.State{Symbol: "DEMO@OTHER", Side: order.Buy, Kind: order.Limit, LimitPrice: "276.57", Status: order.StatusNew})
	own := depthOwn(d)
	p := portfolio.Rational(&d.Data.Bids[1].Price)
	if len(own) != 2 || own[depthPrice{order.Buy, p.RatString()}] != 1 {
		t.Fatal("own order must match exact price and listing")
	}
	d.OwnKnown = false
	if len(depthOwn(d)) != 0 {
		t.Fatal("unknown own orders must not show stale badges")
	}
	d.Data.Asks = nil
	if abs, pct := depthSpread(d.Data, "RUB"); abs != "—" || pct != "" {
		t.Fatal("missing side has no spread")
	}
}

func TestDepthScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := depthExample()
		d := &m.Depth
		render := func(name string) { t.Helper(); tradeFrame(t, p, &m, "depth-"+name) }
		render("stream")
		if p.img.RGBAAt(539, 243) != gold || p.img.RGBAAt(564, 284) != gold {
			t.Fatal("best bid focus or own order is missing")
		}
		m.Help = true
		render("help")
		m.Help = false
		d.Focus, d.Streaming, d.OwnKnown = -6, false, false
		render("scrolled")
		if p.img.RGBAAt(539, 73) != gold || p.img.RGBAAt(564, 284) == gold {
			t.Fatal("scrolled ask focus or unknown orders rendered incorrectly")
		}
		d.Data.Bids = nil
		d.Focus = -1
		m.Portfolio.Rows[0].Params.Longable = nil
		render("asks")
		if p.img.RGBAAt(23, 399) != surface || p.img.RGBAAt(335, 399) != rgb(0x47242d) {
			t.Fatal("blocked buy, allowed sale expected")
		}
		d.Focus = 0
		d.Notice = "Уровень исчез. Выберите цену заново."
		render("lost")
		if p.img.RGBAAt(335, 399) == rgb(0x47242d) {
			t.Fatal("missing level must disable orders")
		}
		d.Data.Asks = nil
		render("empty")
		d.SetProblem("Данные устарели. Ждём обновления.")
		render("unavailable")
		d.Problem = ""
		render("loading")
	}
}
