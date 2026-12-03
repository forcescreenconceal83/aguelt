package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func operationsFixture() app.Model {
	m := app.Model{Page: app.Operations, Accounts: []app.AccountCard{{Alias: "Основной", Number: "КлФ-1234567"}}}
	m.Portfolio.Rows = []portfolio.Row{
		{Position: domain.Position{Symbol: "SBER@MISX"}, Asset: domain.Asset{Type: "EQUITIES"}},
		{Position: domain.Position{Symbol: "GAZP@MISX"}, Asset: domain.Asset{Type: "EQUITIES"}},
	}
	to := time.Date(2026, 12, 24, 13, 30, 0, 0, time.UTC)
	trades := []domain.Trade{
		{ID: "23456789", OrderID: "1234567890", At: to.Add(-35 * time.Minute), Symbol: "SBER@MISX", Side: "BUY",
			Quantity: new(domain.Decimal("20")), Price: new(domain.Decimal("312.45")), Currency: "RUB",
			Commission: &domain.Money{Currency: "RUB", Units: 3, Nanos: 150000000}},
		{At: to.Add(-time.Hour), Symbol: "GAZP@MISX", Side: "SELL",
			Quantity: new(domain.Decimal("50")), Price: new(domain.Decimal("146.3")), Currency: "RUB"},
	}
	tx := []domain.Transaction{
		{ID: "trans-01", Category: "INCOME", Name: "Выплата дивидендов по акциям", At: to.Add(-24 * time.Hour), Symbols: []string{"LKOH@MISX"},
			Change: &domain.Money{Currency: "RUB", Units: 870}},
		{ID: "trans-02", Category: "COMMISSION", At: to.Add(-48 * time.Hour), Change: &domain.Money{Currency: "RUB", Units: -12, Nanos: -500000000}},
		{ID: "trans-03", Category: "DEPOSIT", At: to.Add(-72 * time.Hour), Change: &domain.Money{Currency: "RUB", Units: 50000}},
	}
	m.Ops.Days = 30
	m.Ops.Apply(to.AddDate(0, 0, -29), to, trades, tx, "", "")
	return m
}

func TestOperationScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := operationsFixture()
		view := &m.Ops
		render := func(name string) { t.Helper(); tradeFrame(t, p, &m, "operations-"+name) }
		render("list")
		if p.img.RGBAAt(30, 128) != gold || Animating(&m) {
			t.Fatal("missing focus or unexpected activity")
		}
		m.Handle(app.Right)
		render("page")
		if p.img.RGBAAt(30, 128) != gold || view.Index != 4 {
			t.Fatal("selection did not follow page")
		}
		m.Handle(app.Left)
		m.Handle(app.Accept)
		render("trade")
		m.Handle(app.Down)
		render("missing-commission")
		m.Handle(app.Down)
		render("dividend")
		m.Handle(app.Toggle)
		m.Handle(app.Toggle)
		m.Handle(app.Down)
		render("filter")
		if !view.Filtering || p.img.RGBAAt(30, 225) != gold {
			t.Fatal("instrument filter not focused")
		}
		m.Handle(app.Back)
		view.Problem = "Сделки · лимит API"
		render("partial")
		view.Rows = nil
		render("partial-empty")
		partial := bytes.Clone(p.img.Pix)
		view.Problem = ""
		render("empty")
		if bytes.Equal(partial, p.img.Pix) {
			t.Fatal("an incomplete history looks empty")
		}
		m.Handle(app.Refresh)
		render("loading")
		loading := bytes.Clone(p.img.Pix)
		m.Spinner += 3
		if !Animating(&m) || bytes.Equal(loading, p.Draw(&m).Pix) {
			t.Fatal("static progress indicator")
		}
		view.Fail("Сделки · лимит API  /  Операции · нет доступа")
		render("failed")
	}
}

func TestOperationTransferDetails(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	m := operationsFixture()
	o := &m.Ops
	movements := []domain.Transaction{{
		At: o.To.Add(-time.Hour), ID: strings.Repeat("1234567890", 6), Category: "TRANSFER",
		Name:    "Перевод ценных бумаг с другого счёта. Указана общая сумма по всем бумагам.",
		Symbols: []string{"SBER@MISX", "GAZP@MISX", "LKOH@MISX"},
		Change:  &domain.Money{Currency: "RUB", Units: 1200}, Original: &domain.Money{Currency: "USD", Units: 12},
		TransferQty: new(domain.Decimal("2.50")),
	}}
	o.Apply(o.From, o.To, nil, movements, "Сделки · лимит API", "")
	if value, caption, _ := operationValue(&m, o.Rows[0]); value != "+2,5 шт." || caption == "" {
		t.Fatal("transfer treated as a single instrument's cash flow")
	}
	m.Handle(app.Accept)
	tradeFrame(t, p, &m, "operations-transfer")
	frame := bytes.Clone(p.img.Pix)
	movements[0].Original = nil
	o.Apply(o.From, o.To, nil, movements, "Сделки · лимит API", "")
	m.Handle(app.Accept)
	if bytes.Equal(frame, p.Draw(&m).Pix) {
		t.Fatal("missing original amount")
	}
}

func TestOperationUnits(t *testing.T) {
	m := operationsFixture()
	for _, tc := range []struct {
		v      *domain.Money
		signed bool
		want   string
	}{
		{nil, false, "—"},
		{&domain.Money{Currency: "RUB"}, false, "0,00 ₽"},
		{&domain.Money{Currency: "RUB", Nanos: -1}, true, "−0,000000001 ₽"},
		{&domain.Money{Currency: "USD", Units: 3000}, true, "+3 000,00 USD"},
		{&domain.Money{Currency: "USD", Nanos: 200000000}, false, "0,20 USD"},
	} {
		if got := operationMoney(tc.v, tc.signed); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
	security := domain.Trade{Symbol: "RU000A123456@MISX", Price: new(domain.Decimal("98.7654321012")), Currency: "RUB"}
	if s, _ := operationPrice(&m, &security); s != "98,7654321012" {
		t.Fatalf("assumed unit for unknown asset: %s", s)
	}
	m.Portfolio.Rows = append(m.Portfolio.Rows, portfolio.Row{Position: domain.Position{Symbol: security.Symbol}, Venue: "MISX", Asset: domain.Asset{Type: "BONDS"}})
	if s, _ := operationPrice(&m, &security); s != "98,7654321012 %" {
		t.Fatalf("unexpected bond price: %s", s)
	}
	if s := operationQuantity(new(domain.Decimal("-0.015")), true); s != "−0,015 шт." {
		t.Fatal(s)
	}
}
