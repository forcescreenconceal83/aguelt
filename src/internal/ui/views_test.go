// free signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"github.com/skip2/go-qrcode"
)

func TestAccountAmount(t *testing.T) {
	card := app.AccountCard{EquityCurrency: "RUB"}
	if accountAmount(card) != "—" {
		t.Fatal("absent equity must have no currency suffix")
	}
	card.Equity = new(domain.Decimal("0"))
	if accountAmount(card) != "0,00 ₽" {
		t.Fatal("missing ruble sign on zero equity")
	}
	card.EquityCurrency = ""
	if accountAmount(card) != "0,00" {
		t.Fatal("unidentified equity currency labeled as rubles")
	}
}

func TestAccountLabels(t *testing.T) {
	for _, tt := range []struct {
		alias, number, name, extra string
	}{
		{"Основной", "КлФ-1234567890", "Основной", "КлФ-1234567890"},
		{"", "КлФ-1234567890", "КлФ-1234567890", ""},
		{"   ", "DEMO1234", "DEMO1234", ""},
		{"DEMO1234", "DEMO1234", "DEMO1234", ""},
	} {
		name, extra := accountLabels(app.AccountCard{Alias: tt.alias, Number: tt.number})
		if name != tt.name || extra != tt.extra {
			t.Errorf("alias %q: got %q / %q, want %q / %q", tt.alias, name, extra, tt.name, tt.extra)
		}
	}
}

// UI test data is never linked into the executable.
func TestScreens(t *testing.T) {
	r, err := New(true)
	if err != nil {
		t.Fatal(err)
	}
	m := app.Model{Accounts: []app.AccountCard{
		{Number: "КлФ-1234567890", Alias: "Основной", Kind: "Брокерский", Equity: new(domain.Decimal("123456.78")), EquityCurrency: "RUB"},
		{Number: "КлФ-9876543210", Alias: "Накопления", Kind: "ИИС", Equity: new(domain.Decimal("37654.12")), EquityCurrency: "RUB"},
	}}
	render := func(name string) {
		t.Helper()
		im := r.Draw(&m)
		if im.Bounds() != image.Rect(0, 0, 640, 480) {
			t.Fatal("unexpected dimensions")
		}
		if dir := os.Getenv("FINAMBERNIC_TEST_FRAMES"); dir != "" {
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, im); err != nil {
				t.Fatal(err)
			}
		}
	}
	render("welcome")
	m.Busy = true
	render("loading")
	m.Busy = false
	m.ConfirmFull = true
	render("confirmation")
	m.ConfirmFull = false
	m.Page = app.Accounts
	render("accounts")
	first, second := m.Accounts[0], m.Accounts[1]
	m.Accounts[0].Alias = ""
	m.Accounts[1].Alias, m.Accounts[1].Kind, m.Accounts[1].Number = "", "", "DEMO1234"
	render("accounts-number")
	m.Accounts[0], m.Accounts[1] = first, second
	m.Handle(app.Back)
	render("logout")
	m.Handle(app.Right)
	render("logout-selected")
	m.Handle(app.Back)
	m.Page = app.Holdings
	m.Updated = time.Date(2026, 1, 1, 12, 30, 0, 0, time.UTC)
	m.History = map[app.Series]app.History{}
	m.Portfolio = portfolio.Portfolio{Currency: "RUB", AvailableCash: new(domain.Decimal("22450")), Equity: new(domain.Decimal("123456.78")), UnrealizedProfit: new(domain.Decimal("-1088.64")), Cash: []domain.Money{{Currency: "RUB", Units: 15636, Nanos: 10000000}}}
	render("empty")
	for i, name := range []string{"SBER", "GAZP", "LKOH", "AFLT"} {
		sym := name + "@MISX"
		issuer := []string{"Сбербанк России", "Публичное акционерное общество «Газпром»", "ЛУКОЙЛ", "Аэрофлот"}[i]
		n := new(domain.Decimal([]string{"310.1", "127.337", "6231", "46.38"}[i]))
		pnl := new(domain.Decimal([]string{"41.22", "-64.15", "126", "-54.5"}[i]))
		m.Portfolio.Rows = append(m.Portfolio.Rows, portfolio.Row{
			Ticker: name, Venue: "MISX", Name: issuer, Currency: "RUB", Price: n, Lots: new(domain.Decimal("2")), Value: new(domain.Decimal([]string{"6202", "2546.74", "12462", "927.6"}[i])),
			Asset:    domain.Asset{Symbol: sym, Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1"},
			Params:   domain.AssetParams{Symbol: sym, AccountID: "one", IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}},
			Position: domain.Position{Symbol: sym, Quantity: new(domain.Decimal([]string{"20", "20", "2", "20"}[i])), CurrentPrice: n, CurrentPriceCurrency: "RUB", AveragePrice: new(domain.Decimal([]string{"300.13", "132.337", "6611", "67.782"}[i])), AveragePriceCurrency: "RUB", DailyPnL: pnl, UnrealizedPnL: new(domain.Decimal([]string{"199.40", "-100", "-760", "-428.04"}[i]))},
		})
		var bars []domain.Candle
		dec := func(f float64) *domain.Decimal { return new(domain.Decimal(strconv.FormatFloat(f, 'f', 2, 64))) }
		for j := 0; j < 64; j++ {
			v := float64(j)
			mid := 305 + float64(1-2*(i%2))*v/14 + math.Sin(float64(i)+v/5) + math.Sin(v*2)*0.4
			bars = append(bars, domain.Candle{Timestamp: m.Updated.Add(time.Duration(j-64) * 5 * time.Minute), Open: dec(mid), High: dec(mid + 0.9), Low: dec(mid - 0.8), Close: dec(mid + math.Sin(v)*0.6), Volume: dec(100 + math.Cos(v)*80)})
		}
		m.History[app.Series{Symbol: sym, Period: "M5"}] = app.History{Bars: bars}
	}
	render("portfolio")
	r.pc = false
	m.AccountStreaming, m.QuotesStreaming = true, true
	render("portfolio-console")
	m.Handle(app.Toggle)
	render("total-console")
	m.Handle(app.Toggle)
	m.AccountStreaming, m.QuotesStreaming = false, false
	r.pc = true
	m.AccountOffline, m.QuotesOffline = true, true
	m.AccountRetrying, m.QuotesRetrying = true, true
	render("reconnecting")
	m.AccountRetrying, m.QuotesRetrying = false, false
	render("offline")
	m.Accounts[0].Alias = ""
	render("portfolio-number")
	m.Accounts[0].Alias = "Счёт с длинным названием для проверки"
	render("portfolio-long-name")
	m.Accounts[0] = first
	m.AccountOffline, m.QuotesOffline = false, false
	m.AccountPolling, m.QuotesPolling = true, true
	render("polling")
	m.AccountPolling, m.QuotesPolling = false, false
	m.Handle(app.Toggle)
	render("total")
	m.Handle(app.Accept)
	m.Portfolio.Rows[0].Asset = domain.Asset{Symbol: "SBER@MISX", Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1"}
	r.pc, m.TradePricesLoading, m.Spinner = false, true, 2
	render("card-loading")
	r.pc, m.TradePricesLoading = true, false
	m.Portfolio.Rows[0].Quote = domain.Quote{Symbol: "SBER@MISX", Timestamp: m.Updated, Bid: new(domain.Decimal("310.09")), Ask: new(domain.Decimal("310.10"))}
	m.Portfolio.Rows[0].FromQuote = true
	render("card")
	r, err = New(false)
	if err != nil {
		t.Fatal(err)
	}
	render("card-console")
	m.Handle(app.Toggle)
	m.Handle(app.Help)
	render("order-help")
	m.Handle(app.Back)
	m.Handle(app.Back)
	r, err = New(true)
	if err != nil {
		t.Fatal(err)
	}
	m.Handle(app.Accept)
	m.Handle(app.Toggle)
	render("line")
	m.Handle(app.Next)
	render("cash")
	m.Handle(app.Help)
	m.Handle(app.Toggle)
	render("help")
	r, err = New(false)
	if err != nil {
		t.Fatal(err)
	}
	m = app.Model{Interactive: true}
	render("login-choices")
	m.Handle(app.Help)
	render("login-help")
	m.Handle(app.Back)
	m.Handle(app.Accept)
	render("login-manual")
	m.Handle(app.Back)
	m.Handle(app.Down)
	m.Handle(app.Accept)
	qr, err := qrcode.New("https://192.0.2.1:49152/#exampleOnlyZeroNetworkAccess1234", qrcode.Medium)
	if err != nil {
		t.Fatal(err)
	}
	m.Pair = app.Pairing{Matrix: qr.Bitmap(), Fingerprint: "404FF0E230EF7AA45327A286B71B91F83D275CB1EB53EF582E4444AAA4449E73", Seconds: 299}
	render("login-qr")
	m.Pair.Step = app.VerifyPhone
	m.Pair.Code = "106830"
	render("login-check")
	m.Pair.Step = app.SendKey
	render("login-send")
	m.Busy = true
	render("login-wait")
}
