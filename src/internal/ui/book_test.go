// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func TestOrderBookScreens(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 30, 7, 0, time.UTC)
	partial := order.State{
		AccountID: "example", ID: "101234567890", ClientID: "sample-A123456789", Symbol: "AFLT@MISX", At: now,
		Side: order.Buy, Kind: order.Limit, LimitPrice: "32.45", Status: order.Partial,
		Quantity: "60", Executed: "20", Remaining: "40",
	}
	waiting := order.State{
		AccountID: "example", ID: "101234567891", ClientID: "sample-B123456789", Symbol: "SBER@MISX", At: now.Add(-time.Minute),
		Side: order.Sell, Kind: order.StopLimit, LimitPrice: "301.5", StopPrice: "302.65", Condition: order.LastDown,
		Status: order.Watching, Quantity: "20", Executed: "0", Remaining: "20",
	}
	done := order.State{
		AccountID: "example", ID: "101234567892", Symbol: "GAZP@MISX", At: now.Add(-2 * time.Minute),
		Side: order.Buy, Kind: order.Market, Status: order.Filled, Quantity: "10", Executed: "10", Remaining: "0",
	}
	unknown := order.State{
		AccountID: "example", ClientID: "sample-C123456789", Symbol: "LKOH@MISX", At: now.Add(-3 * time.Minute),
		Side: order.Buy, Kind: order.Limit, LimitPrice: "6289.1", Quantity: "5", Uncertain: true,
	}
	if label, c := bookStatus(unknown); label != "Нужна сверка" || c != gold {
		t.Fatal("missing uncertain outcome warning")
	}
	if bookQuantity("") != "—" || bookQuantity("0") != "0" {
		t.Fatal("unknown quantity must not be reported as zero")
	}
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := app.Model{
			Page:     app.Holdings,
			Accounts: []app.AccountCard{{Alias: "Основной", Number: "КлФ-1234567890"}},
			Book:     app.Book{Mode: app.OrderList, Loading: true}, Spinner: 3,
		}
		b := &m.Book
		render := func(name string) {
			t.Helper()
			tradeFrame(t, p, &m, "book-"+name)
		}
		render("loading")
		b.List(nil, now)
		render("empty")
		b.Message = "Проверьте подключение и повторите запрос."
		render("failed")
		states := []order.State{partial, waiting, done, unknown}
		b.List(states, now)
		render("active")
		b.All = true
		b.List(states, now)
		b.Index = 1
		render("all")
		if p.img.RGBAAt(16, 210) != gold {
			t.Fatal("second order is not focused")
		}
		b.Show(partial)
		render("detail")
		b.Loading = true
		render("refreshing")
		b.Loading = false
		b.Mode = app.ReviewCancel
		render("cancel")
		if p.img.RGBAAt(30, 375) != gold || p.img.RGBAAt(280, 375) == gold {
			t.Fatal("cancel must initially focus return")
		}
		m.Hold = app.Hold{Armed: true, Progress: 65}
		render("cancel-hold")
		if p.img.RGBAAt(320, 425) != chartDown || p.img.RGBAAt(600, 425) != edge {
			t.Fatal("missing cancel hold bar")
		}
		m.Hold = app.Hold{}
		b.Mode = app.Cancelling
		render("cancelling")
		b.Mode = app.Placing
		render("placing")
		b.Show(partial)
		b.Current.Status = order.PendingCancel
		render("pending-cancel")
		b.Show(waiting)
		b.Current.TriggeredID, b.Current.Status = "101234567894", 22
		render("triggered")
		b.Show(unknown)
		render("unknown")
		b.Mode = app.ReviewResolve
		render("resolve")
		uncertainCancel := partial
		uncertainCancel.Uncertain = true
		b.Show(uncertainCancel)
		render("unknown-cancel")
	}
}
