// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func marketFixture() app.Model {
	m := app.Model{Page: app.Market, QuotesStreaming: true, History: make(map[app.Series]app.History)}
	w := &m.Market
	w.Rows = make(map[string]portfolio.Row)
	var list []domain.Listing
	now := time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC)
	for i, item := range []struct{ ticker, name, kind, last, prev, change string }{
		{"SBER", "ПАО «Сбербанк»", "EQUITIES", "276.58", "275.14", "1.44"},
		{"GAZP", "Газпром", "EQUITIES", "92.07", "92.37", "-0.30"},
		{"LKOH", "Лукойл", "EQUITIES", "5244", "5264", "-20"},
		{"VTBR", "ВТБ", "EQUITIES", "52.295", "51.765", "0.53"},
		{"SBERP", "Сбербанк прив.", "EQUITIES", "267.15", "269.08", "-1.93"},
		{"RU000A100000", "ОФЗ 26254", "BONDS", "98.78", "98.66", "0.12"},
		{"SBFX", "Сбербанк · фонд ликвидности", "FUNDS", "114.52", "114.52", "0"},
	} {
		symbol := item.ticker + "@MISX"
		v := domain.Listing{Symbol: symbol, Ticker: item.ticker, MIC: "MISX", Type: item.kind, Name: item.name}
		list = append(list, v)
		q := domain.Quote{Symbol: symbol, Timestamp: now, Last: new(domain.Decimal(item.last)), Close: new(domain.Decimal(item.prev)), Change: new(domain.Decimal(item.change))}
		a := domain.Asset{Symbol: symbol, Name: v.Name, Type: item.kind, QuoteCurrency: "RUB", PriceCost: "1"}
		w.Rows[symbol] = portfolio.MarketRow(domain.Account{}, v, portfolio.Instrument{Asset: a, Quote: q})
		last, _ := strconv.ParseFloat(item.last, 64)
		change, _ := strconv.ParseFloat(item.change, 64)
		h := app.History{}
		for j := range 44 {
			k := float64(j)
			price := last - change*(1-k/43) + last*0.001*(math.Cos(k*0.5+float64(i))+math.Sin(k*1.7))
			h.Bars = append(h.Bars, chartTestBar(strconv.FormatFloat(price, 'f', 4, 64)))
		}
		m.History[app.Series{Symbol: symbol, Period: "M5"}] = h
	}
	w.SetCatalog(catalog.New(list), "")
	w.Favorites = []string{"SBER@MISX", "VTBR@MISX"}
	return m
}

func TestMarketScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := marketFixture()
		w := &m.Market
		render := func(name string) {
			t.Helper()
			tradeFrame(t, p, &m, "market-"+name)
		}
		render("list")
		if p.img.RGBAAt(39, 201) != gold || p.img.RGBAAt(39, 267) != surface {
			t.Fatal("favorite fill must distinguish saved instruments")
		}
		w.Index = 2
		render("selected")
		w.Tab, w.Index, w.Results = 1, 0, []domain.Listing{w.Results[0], w.Results[3]}
		render("favorites")
		w.Tab, w.Results = 2, nil
		render("recent-empty")
		w.Tab, w.Group, w.Results = 0, 2, w.Catalog.Search("", 2)
		render("bonds")
		w.SaveFailed = true
		render("save-error")
		w.Notice = "Избранное заполнено. Уберите одну бумагу."
		render("limit")
		w.SaveFailed, w.Notice = false, ""
		w.Group, w.Query = 0, "СБЕР"
		w.Results = w.Catalog.Search(w.Query, 0)
		render("results")
		m.QuotesOffline = true
		w.Rows = nil
		m.History = nil
		render("offline")
		m.Help = true
		render("help")
		m.Help = false
		w.Searching = true
		for i, s := range []string{"", "СБЕР", strings.Repeat("Ш", 40)} {
			w.Layout, w.Input, w.KeyRow, w.KeyCol = i, s, i+2, i
			w.Matches = w.Catalog.Search(s, 0)
			render([]string{"search", "ru", "numbers"}[i])
		}
		*w = app.Browser{Loading: true}
		render("loading")
		before := bytes.Clone(p.img.Pix)
		m.Spinner = 6
		if bytes.Equal(p.Draw(&m).Pix, before) {
			t.Fatal("catalog progress is static")
		}
		w.Loading, w.Error = false, "Проверьте соединение и повторите загрузку."
		render("error")
	}
}

func TestMarketPurchaseLock(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	m := marketFixture()
	w := &m.Market
	w.Results = w.Catalog.Search("SBER@MISX", 0)
	w.Matches = w.Results
	if len(w.Results) != 1 || !w.Starred(w.Results[0].Symbol) {
		t.Fatal("expected a single starred listing")
	}
	symbol := w.Results[0].Symbol
	r := w.Rows[symbol]
	for _, tt := range []struct {
		name     string
		tradable *bool
		long     string
		locked   bool
	}{
		{"pending", nil, "", false},
		{"tradable-only", new(true), "", false},
		{"trading-denied", new(false), "", true},
		{"buy-denied", new(true), "ACCOUNT_NOT_APPROVED", true},
		{"allowed", new(true), "AVAILABLE", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r.Params = domain.AssetParams{Symbol: symbol, AccountID: "example", TradeLotSize: 10, IsTradable: tt.tradable}
			if tt.long != "" {
				r.Params.Longable = &domain.TradeAvailability{Status: tt.long}
			}
			w.Rows[symbol] = r
			w.Searching = false
			for tab, name := range []string{"market", "favorites", "recent"} {
				w.Tab = tab
				p.Draw(&m)
				if got := p.img.RGBAAt(275, 194) == chartDown; got != tt.locked || p.img.RGBAAt(39, 201) != gold {
					t.Errorf("%s lock=%t, want %t with favorite visible", name, got, tt.locked)
				}
			}
			w.Searching = true
			p.Draw(&m)
			if got := p.img.RGBAAt(575, 203) == chartDown; got != tt.locked || p.img.RGBAAt(600, 198) != gold {
				t.Errorf("search lock=%t, want %t with favorite visible", got, tt.locked)
			}
		})
	}
}

func TestMarketQuoteUnits(t *testing.T) {
	for _, tt := range []struct{ kind, venue, unit string }{
		{"EQUITIES", "MISX", "RUB"}, {"BONDS", "MISX", "%"}, {"BOND", "MISX", "%"},
		{"BONDS", "EX", ""}, {"FUTURES", "MISX", ""}, {"INDICES", "MISX", ""}, {"", "MISX", ""},
	} {
		r := portfolio.Row{Asset: domain.Asset{Type: tt.kind}, Currency: "RUB", Venue: tt.venue}
		if got := marketUnit(r); got != tt.unit {
			t.Errorf("%s on %s: %q, want %q", tt.kind, tt.venue, got, tt.unit)
		}
	}
	if marketAmount(nil, "RUB", false) != "—" || marketAmount(new(domain.Decimal("-0.015")), "%", true) != "−0,015 п. п." {
		t.Fatal("missing or bond units")
	}
	q := domain.Quote{Last: new(domain.Decimal("102.5")), Close: new(domain.Decimal("100")), Change: new(domain.Decimal("2.50"))}
	if got := marketPercent(q); got != "+2,50%" {
		t.Fatal(got)
	}
	for _, invalid := range []*domain.Decimal{nil, new(domain.Decimal("0")), new(domain.Decimal("101"))} {
		q.Close = invalid
		if marketPercent(q) != "" {
			t.Fatal("unreliable daily percentage")
		}
	}
}

func TestMarketLabels(t *testing.T) {
	v := domain.Listing{Symbol: "SBER@MISX", Name: "ПАО «Сбербанк»"}
	if a, b := marketLabels(v); a != "Сбербанк" || b != "SBER · MISX" {
		t.Fatal(a, b)
	}
	v.Name = "SBER"
	if a, b := marketLabels(v); a != "SBER" || b != "MISX" {
		t.Fatal(a, b)
	}
}
