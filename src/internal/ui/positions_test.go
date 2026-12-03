// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func TestTradeButtonLoadingDots(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	const sym = "DEMO@MISX"
	m := app.Model{Page: app.Instrument, TradePricesLoading: true,
		History: map[app.Series]app.History{{Symbol: sym, Period: "M5"}: {Failed: true}}}
	m.Portfolio.Rows = []portfolio.Row{{
		Position: domain.Position{Symbol: sym},
		Asset:    domain.Asset{Symbol: sym, Type: "STOCK", PriceCost: "1", QuoteCurrency: "RUB"},
		Params:   domain.AssetParams{Symbol: sym, AccountID: "one", IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}},
	}}
	if !Animating(&m) {
		t.Fatal("trade prices should animate independently of the chart")
	}
	buttons := func(step int) (buy, sell []byte) {
		m.Spinner = step
		img := p.Draw(&m)
		for y := 376; y < 425; y++ {
			buy = append(buy, img.Pix[img.PixOffset(170, y):img.PixOffset(314, y)]...)
			sell = append(sell, img.Pix[img.PixOffset(480, y):img.PixOffset(624, y)]...)
		}
		return
	}
	beforeBuy, beforeSell := buttons(0)
	nextBuy, nextSell := buttons(2)
	if bytes.Equal(beforeBuy, nextBuy) || bytes.Equal(beforeSell, nextSell) {
		t.Fatal("both trade button placeholders must move")
	}
	m.Enlarged = true
	if Animating(&m) {
		t.Fatal("hidden buttons should not trigger repaints")
	}
	m.Enlarged, m.TradePricesLoading = false, false
	m.Portfolio.Rows[0].Quote = domain.Quote{Symbol: sym, Ask: new(domain.Decimal("12.34"))}
	ask, noBid := buttons(0)
	if Animating(&m) {
		t.Fatal("completed one-sided quote must not keep animating")
	}
	m.Portfolio.Rows[0].Quote.Bid = new(domain.Decimal("12.33"))
	bothAsk, bothBid := buttons(2)
	if !bytes.Equal(ask, bothAsk) || bytes.Equal(noBid, bothBid) {
		t.Fatal("bid and ask must update independently")
	}
	m.Page, m.History = app.Holdings, nil
	if !Animating(&m) {
		t.Fatal("missing visible sparkline must animate")
	}
	spark := image.Rect(196, 179, 302, 225)
	m.Spinner = 0
	colorAt := p.Draw(&m).RGBAAt(spark.Min.X+40, spark.Min.Y+22)
	m.Spinner = 2
	if p.Draw(&m).RGBAAt(spark.Min.X+40, spark.Min.Y+22) == colorAt {
		t.Fatal("waiting sparkline did not animate")
	}
}

func TestBondQuoteLabels(t *testing.T) {
	bond := portfolio.Row{
		Asset: domain.Asset{Type: "BONDS", ISIN: "XXDEMO000001"},
		Name:  "Демо 001Р-01", Ticker: "DEMO1", Venue: "MISX", Currency: "RUB",
	}
	title, detail := cardLabels(bond)
	if title != bond.Name || detail != "XXDEMO000001 · MISX" || positionName(bond) != title {
		t.Fatal("expected issuer and full ISIN on the card")
	}
	unit := priceUnit(bond, bond.Currency)
	if unit != "%" || price(new(domain.Decimal("98.79")), unit) != "98,79 %" || price(nil, unit) != "—" {
		t.Fatal("MOEX bond quote unit must be percent of par, with no unit on missing prices")
	}
	bond.Asset.Type = ""
	bond.Asset.Bond = &domain.BondDetails{}
	bond.Asset.ISIN = ""
	bond.Name = ""
	bond.Venue = "OTHER"
	if title, code := cardLabels(bond); title != "Облигация" || code != "DEMO1 · OTHER" || priceUnit(bond, "USD") != "" {
		t.Fatal("missing or ambiguous information must not be invented")
	}
	stock := portfolio.Row{Ticker: "DEMO", Name: "Демо", Venue: "MISX", Asset: domain.Asset{Type: "EQUITIES"}}
	if title, code := cardLabels(stock); title != "DEMO · MISX" || code != "Демо" || priceUnit(stock, "RUB") != "RUB" || positionName(stock) != "Демо" {
		t.Fatal("expected issuer in the portfolio and ticker on the card")
	}
	pending := portfolio.Row{Ticker: "XXDEMO000001", Venue: "MISX"}
	if _, detail := cardLabels(pending); detail != "XXDEMO000001 · MISX" || priceUnit(pending, "RUB") != "" {
		t.Fatal("an unresolved ISIN must be readable while its quote unit is unknown")
	}
}

func TestPositionPeriodLabels(t *testing.T) {
	p, err := New(true)
	if err != nil {
		t.Fatal(err)
	}
	for total, label := range map[bool]string{false: "За день", true: "За всё время"} {
		name := periodLabel(total)
		if name != label || p.width(16, "Доход")+p.width(-16, name) > 270 ||
			p.width(15, "Оценка / "+name) > 175 {
			t.Fatalf("wrong or oversized period label %q", name)
		}
	}
}

func TestIncomeSignAndColor(t *testing.T) {
	for n, want := range map[domain.Decimal]string{"-2.34": "−2,34", "2.34": "+2,34", "0": "0,00", "-0.001": "0,00"} {
		c := muted
		if strings.HasPrefix(want, "+") {
			c = chartUp
		} else if strings.HasPrefix(want, "−") {
			c = chartDown
		}
		if signed(&n) != want || tone(&n) != c {
			t.Fatalf("wrong income format or color for %s", n)
		}
	}
}

func TestPortfolioNames(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		ticker, name, title, detail string
	}{
		{"DEMO", "  Публичное акционерное общество   «Мой банк» ", "Мой банк", "DEMO · 12 лот."},
		{"BANKP", `ПАО "Мой банк" ап`, `"Мой банк" ап`, "BANKP · 12 лот."},
		{"DEMO", "  ", "DEMO", "12 лот."},
		{"DEMO", "demo", "DEMO", "12 лот."},
		{"DEMO", "DEMO@MISX", "DEMO", "12 лот."},
		{"DEMO", "АО «DEMO»", "DEMO", "12 лот."},
	} {
		r := portfolio.Row{
			Name: tt.name, Ticker: tt.ticker, Venue: "MISX", Lots: new(domain.Decimal("12")),
			Position: domain.Position{Symbol: tt.ticker + "@MISX"},
		}
		name, size := p.rowName(r)
		detail, font := p.rowDetail(r)
		if name != tt.title || detail != tt.detail || p.width(size, name) > positionLabelWidth || p.width(font, detail) > positionLabelWidth {
			t.Errorf("%q: got %q and %q", tt.name, name, detail)
		}
	}
	r := portfolio.Row{Name: "Очень длинное название эмитента", Ticker: "XXDEMO000001", Position: domain.Position{Quantity: new(domain.Decimal("25000"))}}
	title, size := p.rowName(r)
	detail, font := p.rowDetail(r)
	if !strings.HasSuffix(title, "…") || p.width(size, title) > positionLabelWidth || !strings.HasSuffix(detail, "000001 · 25 000 шт.") || p.width(font, detail) > positionLabelWidth {
		t.Fatalf("long labels must preserve identifying digits and quantity: %q, %q", title, detail)
	}
	r.Lots = new(domain.Decimal("123456789.5"))
	if detail, _ := p.rowDetail(r); detail != "123 456 789,5 лот." {
		t.Fatalf("lost large holding %q", detail)
	}
}

func TestBondScreens(t *testing.T) {
	r, err := New(true)
	if err != nil {
		t.Fatal(err)
	}
	m := app.Model{Page: app.Holdings, Updated: time.Date(2026, 1, 1, 13, 30, 0, 0, time.UTC), History: make(map[app.Series]app.History)}
	m.Portfolio.Equity = new(domain.Decimal("104028.36"))
	m.Portfolio.UnrealizedProfit = new(domain.Decimal("518.73"))
	for i, code := range []string{"XXDEMO000001", "XXDEMO000002", "XXDEMO000003", "XXDEMO000004"} {
		name := []string{"Демо 001Р-01", "Облигация с длинным названием БО-24", "ОФЗ 00000", ""}[i]
		lots := []domain.Decimal{"3", "25000", "15", "2"}[i]
		row := portfolio.Row{
			Name: name, Ticker: code, Venue: "MISX", Currency: "RUB",
			Asset: domain.Asset{Type: "BONDS", ISIN: code}, Price: new(domain.Decimal("98.79")), Lots: &lots,
			Position: domain.Position{
				Symbol: code + "@MISX", AveragePrice: new(domain.Decimal("100")), AveragePriceCurrency: "RUB",
				DailyPnL: new(domain.Decimal("3.4")), UnrealizedPnL: new(domain.Decimal("-36.3")),
			},
		}
		s, size := r.rowName(row)
		if r.width(size, s) > positionLabelWidth || (i == 1 && !strings.HasSuffix(s, "БО-24")) || (i == 3 && s != code) {
			t.Errorf("issue not identifiable in the list: %q", s)
		}
		m.Portfolio.Rows = append(m.Portfolio.Rows, row)
		var bars []domain.Candle
		for j, v := range []domain.Decimal{"97.3", "97.51", "98", "97.9", "98.1", "98.2", "98.5", "98.3", "98.45", "98.73", "98.79"} {
			bars = append(bars, domain.Candle{Timestamp: m.Updated.Add(time.Duration(j-10) * 5 * time.Minute), Open: &v, Low: &v, High: &v, Close: &v})
		}
		m.History[app.Series{Symbol: row.Position.Symbol, Period: "M5"}] = app.History{Bars: bars}
	}
	for _, view := range []string{"bonds", "bond-card"} {
		im := r.Draw(&m)
		if dir := os.Getenv("FINAMBERNIC_TEST_FRAMES"); dir != "" {
			f, err := os.Create(filepath.Join(dir, view+".png"))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, im); err != nil {
				f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}
		m.Handle(app.Accept)
	}
}
