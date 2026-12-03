// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func tradeFrame(t *testing.T, p *Renderer, m *app.Model, name string) {
	t.Helper()
	im := p.Draw(m)
	if im.Bounds() != image.Rect(0, 0, 640, 480) {
		t.Fatal("wrong controller frame dimensions")
	}
	dir := os.Getenv("FINAMBERNIC_TEST_FRAMES")
	if dir == "" {
		return
	}
	if p.pc {
		name += "-pc"
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, im); err != nil {
		t.Fatal(err)
	}
}

func TestOrderAmount(t *testing.T) {
	for _, tc := range []struct {
		value          *domain.Decimal
		currency, want string
	}{
		{nil, "RUB", "—"},
		{new(domain.Decimal("32")), "RUB", "32,00 ₽"},
		{new(domain.Decimal("1234.56789")), "USD", "1 234,56789 USD"},
		{new(domain.Decimal("0.000000001")), "RUB", "0,000000001 ₽"},
		{new(domain.Decimal("1.0000000004")), "RUB", "1,0000000004 ₽"},
		{new(domain.Decimal("4e-12")), "RUB", "0,000000000004 ₽"},
	} {
		if got := orderAmount(tc.value, tc.currency); got != tc.want {
			t.Errorf("amount %q, want %q", got, tc.want)
		}
	}
}

func TestReviewShowsAdjacentTicksInBothStopLimitFields(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	const symbol = "TEST@X"
	now := time.Unix(400, 0)
	row := portfolio.Row{
		Asset:    domain.Asset{Symbol: symbol, QuoteCurrency: "USD", Type: "EQUITIES", PriceCost: "1", Decimals: 12, MinStep: 1},
		Params:   domain.AssetParams{Symbol: symbol, AccountID: "example", IsTradable: new(true), TradeLotSize: 1},
		Position: domain.Position{Symbol: symbol, Quantity: new(domain.Decimal("10"))},
		Quote:    domain.Quote{Symbol: symbol, Timestamp: now, Last: new(domain.Decimal("999999999.99"))},
	}
	render := func(limit, stop domain.Decimal) []byte {
		t.Helper()
		m := app.Model{Page: app.Instrument}
		v := &m.Ticket
		v.Stage, v.DepthPrice = app.LoadingOrder, limit
		v.Draft = order.Draft{Side: order.Sell, Symbol: symbol}
		v.SetSnapshot(row, order.Funds{}, now)
		if v.Stage != app.EditOrder {
			t.Fatal(v.Message)
		}
		v.Stage = app.CheckingOrder
		v.Draft.Kind, v.Draft.Condition, v.Draft.StopPrice = order.StopLimit, order.LastUp, stop
		v.SetSnapshot(row, order.Funds{}, now)
		if v.Stage != app.ReviewOrder {
			t.Fatal(v.Message)
		}
		frame := p.Draw(&m)
		// Compare only the condition and limit rows, excluding the total.
		return bytes.Clone(frame.Pix[215*frame.Stride : 275*frame.Stride])
	}
	const limit, stop = "999999999.999999999991", "999999999.999999999995"
	base := render(limit, stop)
	if bytes.Equal(base, render("999999999.999999999992", stop)) ||
		bytes.Equal(base, render(limit, "999999999.999999999996")) {
		t.Fatal("two different stop-limit prices have the same visible confirmation")
	}
}

func TestOrderScreens(t *testing.T) {
	const symbol = "AFLT@MISX"
	now := time.Date(2026, 1, 1, 12, 30, 7, 0, time.UTC)
	row := portfolio.Row{
		Asset:    domain.Asset{Symbol: symbol, QuoteCurrency: "RUB", Type: "EQUITIES", PriceCost: "1", Decimals: 2, MinStep: 1},
		Params:   domain.AssetParams{Symbol: symbol, AccountID: "example", IsTradable: new(true), TradeLotSize: 10, Longable: &domain.TradeAvailability{Status: "AVAILABLE"}},
		Position: domain.Position{Symbol: symbol, Quantity: new(domain.Decimal("70"))},
		Quote:    domain.Quote{Symbol: symbol, Timestamp: now, Bid: new(domain.Decimal("32.44")), Ask: new(domain.Decimal("32.45")), Last: new(domain.Decimal("32.45"))},
		Lots:     new(domain.Decimal("7")),
	}
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := app.Model{Page: app.Instrument, Accounts: []app.AccountCard{{Alias: "Основной", Number: "КлФ-1234567890"}}}
		v := &m.Ticket
		render := func(name string) {
			t.Helper()
			tradeFrame(t, p, &m, "order-"+name)
		}
		m.Portfolio.Rows = []portfolio.Row{row}
		render("chart")
		m.Enlarged = true
		render("chart-large")
		m.Enlarged = false
		*v = app.Ticket{Stage: app.LoadingOrder, Draft: order.Draft{Symbol: symbol, Side: order.Buy}}
		render("loading")
		funds := order.Funds{Cash: new(domain.Decimal("25000"))}
		v.SetSnapshot(row, funds, now)
		if v.Stage != app.EditOrder {
			t.Fatal(v.Message)
		}
		v.Draft.Lots = 2
		render("buy")
		if p.img.RGBAAt(16, 190) != gold || p.img.RGBAAt(16, 237) == gold {
			t.Fatal("expected quantity field focus")
		}
		v.CheckPrice = true
		render("price")
		if p.img.RGBAAt(16, 190) == gold || p.img.RGBAAt(16, 237) != gold {
			t.Fatal("expected price field focus")
		}
		v.Digits, err = app.NewDigits(v.Draft.LimitPrice, int(row.Asset.Decimals))
		if err != nil {
			t.Fatal(err)
		}
		v.Stage = app.EditDigits
		render("digits")
		v.Stage = app.CheckingOrder
		v.SetSnapshot(row, funds, now)
		if v.Stage != app.ReviewOrder {
			t.Fatal(v.Message)
		}
		checkHint := func() {
			t.Helper()
			// The instruction must stay inside the action button below its
			// title, independent of the focus, footer and progress indicator.
			bg := p.img.RGBAAt(280, 400)
			for y := 396; y < 413; y++ {
				for x := 300; x < 590; x++ {
					if p.img.RGBAAt(x, y) != bg {
						return
					}
				}
			}
			t.Fatal("missing hold hint on the confirmation button")
		}
		render("review")
		checkHint()
		if p.img.RGBAAt(30, 375) != gold || p.img.RGBAAt(280, 375) == gold {
			t.Fatal("review must initially focus editing")
		}
		m.Handle(app.Right)
		render("review-selected")
		checkHint()
		if !m.Hold.Armed || m.Hold.Progress != 0 {
			t.Fatal("moving to send must not start a hold")
		}
		m.Hold.Progress = 52
		render("hold")
		checkHint()
		if p.img.RGBAAt(280, 375) != gold || p.img.RGBAAt(320, 425) != chartUp || p.img.RGBAAt(600, 425) != edge {
			t.Fatal("buy confirmation does not show the hold progress")
		}
		m.Hold = app.Hold{}
		testMarginScreens(t, p, m)
		v.Draft = order.Draft{Symbol: symbol, Side: order.Sell, Kind: order.Market, Lots: 3}
		v.CheckPrice = false
		v.Stage = app.EditOrder
		render("sell")
		if p.img.RGBAAt(30, 14) != chartDown {
			t.Fatal("missing sale indicator")
		}
		m.Accounts[0].Alias = ""
		render("number")
		m.Accounts[0].Alias = "Основной"
		v.Stage = app.ReviewOrder
		render("market-review")
		checkHint()
		v.Stage, v.CheckCondition = app.EditOrder, true
		v.Draft.Kind, v.Draft.StopPrice, v.Draft.Condition = order.Stop, "31.87", order.LastDown
		render("stop")
		if p.img.RGBAAt(16, 227) != gold {
			t.Fatal("condition row not focused")
		}
		v.CheckCondition, v.CheckStop = false, true
		v.Draft.Kind, v.Draft.LimitPrice = order.StopLimit, "31.76"
		render("stop-limit")
		if p.img.RGBAAt(16, 252) != gold {
			t.Fatal("stop price row not focused")
		}
		v.Digits, err = app.NewDigits(v.Draft.StopPrice, int(row.Asset.Decimals))
		if err != nil {
			t.Fatal(err)
		}
		v.Stage = app.EditDigits
		render("stop-digits")
		v.CheckStop, v.Stage = false, app.ReviewOrder
		m.Hold = app.Hold{Armed: true, Progress: 68}
		render("stop-review")
		m.Hold = app.Hold{}
		v.Block("Ключ разрешает только просмотр. Для торговли нужен полный доступ.")
		render("denied")
		v.Stage, v.Message = app.EditDigits, ""
		v.CheckPrice = true
		v.Draft = order.Draft{Symbol: symbol, Side: order.Buy, Kind: order.Limit, LimitPrice: "999999999.999999999", Lots: 888888888}
		v.Row.Asset.Decimals = 9
		v.Digits, err = app.NewDigits(v.Draft.LimitPrice, 9)
		if err != nil {
			t.Fatal(err)
		}
		m.Accounts[0].Alias = "Счёт с длинным названием для проверки"
		render("wide")
	}
}

func testMarginScreens(t *testing.T, p *Renderer, m app.Model) {
	t.Helper()
	v := &m.Ticket
	render := func(name string) {
		t.Helper()
		tradeFrame(t, p, &m, "order-"+name)
	}
	m.Handle(app.Back)
	m.Handle(app.Down)
	if !v.CheckMargin || marginMode(v) != "Недоступны" {
		t.Fatal("unknown margin limit must not appear usable")
	}
	render("margin-unavailable")
	m.Handle(app.Accept)
	if v.Message == "" || v.UseMargin {
		t.Fatal("missing margin parameters must explain why borrowing cannot be enabled")
	}
	render("margin-error")
	v.Message = ""
	v.MarginCash = new(domain.Decimal("48000"))
	v.Row.Params.LongRiskRate = new(domain.Decimal("30"))
	v.Row.Params.LongInitialMargin = &domain.Money{Currency: "RUB", Units: 97, Nanos: 350000000}
	v.Row.Params.Longable = &domain.TradeAvailability{Status: "AVAILABLE"}
	if maximum, funds := buyCapacity(v); maximum != "Макс. ≈ 77 лотов" || funds != "Свои средства  25 000,00 ₽" || marginMode(v) != "Выкл." {
		t.Fatalf("unexpected own funds: %q, %q, %q", maximum, funds, marginMode(v))
	}
	render("margin-off")
	if p.img.RGBAAt(16, 290) != gold || p.img.RGBAAt(16, 190) == gold || p.img.RGBAAt(570, 292) != ink {
		t.Fatal("expected a single focused, off switch")
	}
	m.Handle(app.Right)
	v.Draft.Lots = 100
	render("margin-on")
	if maximum, funds := buyCapacity(v); maximum != "Макс. ≈ 493 лота" || funds != "Под обеспечение  48 000,00 ₽" || marginMode(v) != "Вкл." {
		t.Fatalf("unexpected buying power: %q, %q, %q", maximum, funds, marginMode(v))
	}
	if p.img.RGBAAt(594, 292) != ink || p.img.RGBAAt(570, 292) != gold || borrowEstimate(v) != "Заём ≈ 7 450,00 ₽" {
		t.Fatal("enabled switch or expected borrowing does not match the ticket")
	}
	review := func() {
		t.Helper()
		if m.Handle(app.Toggle) != app.FetchOrder {
			t.Fatal("expected a fresh check")
		}
		v.SetSnapshot(v.Row, v.Funds, v.CheckedAt)
		if v.Stage != app.ReviewOrder || !v.UseMargin {
			t.Fatalf("missing margin review: %q", v.Message)
		}
	}
	review()
	render("margin-review")
	m.Handle(app.Back)
	m.Handle(app.Up)
	m.Handle(app.Accept)
	if v.Stage != app.EditDigits || !v.CheckPrice {
		t.Fatal("expected limit editor above the margin switch")
	}
	digits, err := app.NewDigits("40", int(v.Row.Asset.Decimals))
	if err != nil {
		t.Fatal(err)
	}
	v.Digits = digits
	render("margin-digits")
	if maximum, _ := buyCapacity(v); maximum != "Макс. ≈ 400 лотов" || borrowEstimate(v) != "Заём ≈ 15 000,00 ₽" {
		t.Fatalf("digit edits not reflected: %q, %q", maximum, borrowEstimate(v))
	}
	m.Handle(app.Back)
	m.Handle(app.Down)
	v.Draft.Kind, v.Draft.LimitPrice = order.Market, ""
	render("margin-market")
	v.Draft.Kind, v.Draft.StopPrice, v.Draft.Condition = order.Stop, "33", order.LastUp
	render("margin-stop")
	v.Draft.Kind, v.Draft.LimitPrice = order.StopLimit, "33.16"
	render("margin-stop-limit")
	if p.img.RGBAAt(16, 300) != gold {
		t.Fatal("expected switch at end of stop-limit fields")
	}
	review()
	render("margin-stop-review")
	m.Handle(app.Back)
	m.Handle(app.Left)
	if v.UseMargin || v.Warning() == "" {
		t.Fatal("returning to own funds must flag an order over the estimate")
	}
	render("margin-exceeded")
}
