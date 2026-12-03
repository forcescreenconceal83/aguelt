// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func TestRestrictedInstrumentScreens(t *testing.T) {
	m := marketFixture()
	w := &m.Market
	demo := domain.Listing{Symbol: "DEMO@MISX", Ticker: "DEMO", MIC: "MISX", Name: "Демо-фонд", Type: "FUNDS"}
	w.SetCatalog(catalog.New([]domain.Listing{demo}), "")
	r := w.Rows["SBER@MISX"]
	r.Asset.Symbol, r.Asset.Type, r.Asset.Ticker, r.Asset.Name = demo.Symbol, demo.Type, demo.Ticker, demo.Name
	r.Position = domain.Position{Symbol: demo.Symbol, Quantity: new(domain.Decimal("10"))}
	r.Name, r.Ticker, r.Venue, r.Quote.Symbol = demo.Name, demo.Ticker, demo.MIC, demo.Symbol
	r.Quote.Ask, r.Quote.Bid = new(domain.Decimal("276.58")), new(domain.Decimal("276.57"))
	r.Asset.MinStep, r.Asset.Decimals = 1, 2
	r.Lots = new(domain.Decimal("1"))
	r.Params = domain.AssetParams{Symbol: demo.Symbol, AccountID: "one", IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "ACCOUNT_NOT_APPROVED"}, TradeLotSize: 10}
	w.Rows[demo.Symbol] = r
	m.History[app.Series{Symbol: demo.Symbol, Period: "M5"}] = m.History[app.Series{Symbol: "SBER@MISX", Period: "M5"}]
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	tradeFrame(t, p, &m, "access-list")
	m.Handle(app.Accept)
	tradeFrame(t, p, &m, "access-card")
	if p.img.RGBAAt(47, 405) != chartDown || p.img.RGBAAt(335, 400) != rgb(0x47242d) {
		t.Fatal("expected locked purchase and active sale")
	}
	m.Handle(app.Next)
	tradeFrame(t, p, &m, "access-info")
	if f := instrumentFields(r); f[6].value != "Недоступна" {
		t.Fatal("showed trading availability as purchase approval")
	}
	m.Handle(app.Back)
	r.Params.Longable = nil
	w.Rows[demo.Symbol] = r
	tradeFrame(t, p, &m, "access-unknown")
	if p.img.RGBAAt(23, 400) != surface || p.img.RGBAAt(47, 405) == chartDown {
		t.Fatal("unknown purchase permission is neither a grant nor an explicit denial")
	}
	r.Params.IsTradable = new(false)
	w.Rows[demo.Symbol] = r
	tradeFrame(t, p, &m, "access-denied")
	if p.img.RGBAAt(47, 405) != chartDown || p.img.RGBAAt(357, 405) != chartDown {
		t.Fatal("trading denial must lock both sides")
	}
}

func TestInfoScreens(t *testing.T) {
	m := marketFixture()
	m.Handle(app.Accept)
	if !m.MarketCard() {
		t.Fatal("missing card")
	}
	m.Accounts = []app.AccountCard{{Alias: "Основной"}}
	m.AccountStreaming = true
	r := m.Current()
	val := func(n string) *domain.Decimal { return new(domain.Decimal(n)) }
	r.Asset.ISIN, r.Asset.Board, r.Asset.MinStep, r.Asset.Decimals = "RU0009029540", "TQBR", 1, 2
	r.Params = domain.AssetParams{AccountID: "one", Symbol: m.Selected(), TradeLotSize: 10, IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}}
	r.Quote.Ask, r.Quote.Bid = val("276.58"), val("276.57")
	r.Quote.Open, r.Quote.High, r.Quote.Low = val("275.29"), val("278.90"), val("272.32")
	r.Quote.Volume, r.Quote.Turnover = val("15467325"), val("4215604100")
	m.Market.Rows[m.Selected()] = r
	if f := instrumentFields(r); f[5].value != "0,01" || f[7].value != "2 765,80 ₽" {
		t.Fatal("tick or lot valuation", f)
	}
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		suffix := ""
		if pc {
			suffix = "-pc"
		}
		tradeFrame(t, p, &m, "info-card"+suffix)
		m.Handle(app.Next)
		tradeFrame(t, p, &m, "info-data"+suffix)
		m.Handle(app.Next)
		tradeFrame(t, p, &m, "info-session"+suffix)
		m.Handle(app.Help)
		m.Handle(app.Toggle)
		tradeFrame(t, p, &m, "info-help"+suffix)
		m.Handle(app.Back)
		m.Handle(app.Back)
	}
	r.Asset.Type = "BONDS"
	r.Asset.Bond = &domain.BondDetails{FaceValue: val("1000")}
	if f := instrumentFields(r); f[7].name != "Номинал" || f[7].value != "1 000" {
		t.Fatal("quoted percentage used as a ruble amount")
	}
	if f := instrumentFields(portfolio.Row{}); f[5].value != "—" || f[6].value != "—" {
		t.Fatal("unknown data displayed as zero or permission")
	}
}
