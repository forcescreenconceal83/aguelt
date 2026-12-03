// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func TestMarketPreferencesPerAccount(t *testing.T) {
	term := testDevice(t)
	term.file = filepath.Join(t.TempDir(), "file")
	term.current.session.AccountIDs = []string{"first", "second"}
	m := &term.model
	term.openMarketAccount("first")
	m.Market.Toggle("TEST@X")
	m.Market.Remember("TEST@Y")
	term.saveMarket()
	if m.Market.SaveFailed || strings.Contains(filepath.Base(term.market.path), "first") {
		t.Fatal("failed to persist preferences safely")
	}
	m.Account = 1
	term.openMarketAccount("second")
	if len(m.Market.Favorites)+len(m.Market.Recent) > 0 {
		t.Fatal("shared preferences")
	}
	m.Account = 0
	term.openMarketAccount("first")
	if !m.Market.Starred("TEST@X") || len(m.Market.Recent) != 1 {
		t.Fatal("preferences lost")
	}
	path := term.market.path
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	term.openMarketAccount("first")
	m.Market.Toggle("A@X")
	term.saveMarket()
	data, _ := os.ReadFile(path)
	if !m.Market.SaveFailed || string(data) != "broken" {
		t.Fatal("overwrote a damaged list")
	}
}

func TestMarketNewPositionPreflight(t *testing.T) {
	src := sampleTrader()
	src.account.Positions = []domain.Position{{Symbol: "S@OTHER", Quantity: new(domain.Decimal("999"))}}
	s := readOrderData(t.Context(), src, "first", "S@X", true)
	if s.message != "" || s.row.Position.Quantity != nil || s.row.Position.Symbol != "S@X" {
		t.Fatal("borrowed a position from another venue")
	}
	if _, err := order.New(s.row, order.Sell); err == nil {
		t.Fatal("sell without a position")
	}
	ticket := app.Ticket{Stage: app.LoadingOrder, FromMarket: true, Draft: order.Draft{Symbol: "S@X", Side: order.Buy}}
	ticket.SetSnapshot(s.row, s.funds, time.Now())
	if ticket.Stage != app.EditOrder || ticket.UseMargin {
		t.Fatal(ticket.Message)
	}
	ticket.Stage = app.CheckingOrder
	ticket.SetSnapshot(s.row, s.funds, time.Now())
	if ticket.Stage != app.ReviewOrder {
		t.Fatal(ticket.Message)
	}
	c := order.Command{Symbol: "S@X", AccountID: "first", ClientID: "request", Side: order.Buy, Kind: order.Limit, Units: 10, LimitPrice: ticket.Draft.LimitPrice}
	if _, msg := preflight(t.Context(), src, ticket, c); msg != "" {
		t.Fatal(msg)
	}
	src.account.Cash = nil
	if _, msg := preflight(t.Context(), src, ticket, c); msg == "" {
		t.Fatal("ignored insufficient funds")
	}
	c.Side, ticket.Draft.Side = order.Sell, order.Sell
	if _, msg := preflight(t.Context(), src, ticket, c); msg == "" {
		t.Fatal("allowed selling without holdings")
	}
	if len(src.placed)+len(src.canceled) != 0 {
		t.Fatal("a preflight must not write")
	}
}

// Explicit opt-in. Navigation uses a temporary preferences folder and a
// read-only facade, even if the user's key has full permissions.
func TestLiveMarket(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_LIVE_KEY_FILE")
	if file == "" {
		t.Skip("live account test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	conn := login(ctx, file)
	if conn.err != nil {
		t.Fatal("login failed")
	}
	term := testDevice(t)
	term.file = filepath.Join(t.TempDir(), "file")
	conn.broker = readOnlyTestBroker{conn.client}
	term.connected(conn)
	m := &term.model
	press := func(keys ...app.Key) { term.frame(keys) }
	await := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for !done() {
			if ctx.Err() != nil || time.Now().After(deadline) || m.Error != "" {
				t.Fatal("timed out or account unavailable")
			}
			time.Sleep(45 * time.Millisecond)
			press()
		}
	}
	for i := range m.Accounts {
		if i > 0 {
			press(app.Down)
		}
		press(app.Accept)
		await(func() bool { return !m.Busy })
		initial := m.Selected()
		press(app.ActionY)
		await(func() bool { return !m.Market.Loading })
		w := &m.Market
		if m.Page != app.Market || w.Catalog == nil || len(w.Results) == 0 || len(w.Favorites) != 0 {
			t.Fatal("catalog not ready or account data leaked")
		}
		t.Log("catalog size", len(w.Results), "indices", len(w.Catalog.Search("", 5)))
		var target string
		for _, v := range w.Results {
			if v.Type != "EQUITIES" || v.MIC != "MISX" {
				continue
			}
			held := false
			for _, r := range m.Portfolio.Rows {
				if r.Position.Symbol == v.Symbol {
					held = true
					break
				}
			}
			if !held {
				target = v.Symbol
				break
			}
		}
		if target == "" {
			t.Fatal("no sample equity")
		}
		press(app.Toggle)
		for _, ch := range target {
			press(app.TextStart + app.Key(ch))
		}
		press(app.ActionY)
		if len(w.Results) == 0 || w.Results[0].Symbol != target {
			t.Fatal("wrong search result")
		}
		press(app.ActionY, app.Accept)
		if !m.MarketCard() || m.Selected() != target || !w.Starred(target) || w.SaveFailed {
			t.Fatal("listing selection")
		}
		await(func() bool {
			r := m.Current()
			return r.Asset.Symbol == target && r.Params.Symbol == target && r.Quote.HasPrice() && len(m.History[app.Series{Symbol: target, Period: "M5"}].Bars) > 0
		})
		if m.Current().Position.Quantity != nil {
			t.Fatal("invented position")
		}
		press(app.Next)
		press(app.Next)
		if !m.Info || m.InfoTab != 1 {
			t.Fatal("info not available")
		}
		press(app.Back)
		access := order.BuyAccess(m.Current())
		press(app.ActionY)
		if access != order.AccessAllowed {
			if m.Ticket.Active() || term.pending.result != nil {
				t.Fatal("market opened a purchase without confirmed access")
			}
			t.Log("purchase unavailable before opening draft")
		} else {
			await(func() bool { return !m.Ticket.Loading() })
			if m.Ticket.Draft.Symbol != target || !m.Ticket.FromMarket || m.Ticket.UseMargin {
				t.Fatal("wrong draft")
			}
			t.Log("new buy draft ready", m.Ticket.Stage == app.EditOrder)
			if m.Ticket.Stage != app.EditOrder && m.Ticket.Stage != app.OrderBlocked {
				t.Fatal("draft state")
			}
			press(app.Back)
		}
		press(app.Back, app.Next)
		if m.Page != app.Market || w.Tab != 1 || len(w.Results) != 1 || w.Results[0].Symbol != target {
			t.Fatal("favorites lost")
		}
		press(app.Next)
		if len(w.Results) != 1 || w.Results[0].Symbol != target {
			t.Fatal("recent missing")
		}
		press(app.Back)
		if m.Page != app.Holdings || m.Selected() != initial {
			t.Fatal("portfolio focus lost")
		}
		press(app.Back)
	}
}
