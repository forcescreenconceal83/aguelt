package main

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

// Expose only read RPCs in live UI tests. Even if the UI changes, no
// simulated key sequence can place an order or cancel an existing one.
type readOnlyTestBroker struct{ tradeReader }

func (readOnlyTestBroker) PlaceOrder(context.Context, order.Command) (order.State, error) {
	return order.State{}, errors.New("writes disabled in live tests")
}
func (readOnlyTestBroker) CancelOrder(context.Context, string, string) (order.State, error) {
	return order.State{}, errors.New("writes disabled in live tests")
}

// Opt-in, read-only broker integration. No account data, screenshots or
// order details are printed. The flow ends before any submission.
func TestLiveOrderPreview(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_LIVE_KEY_FILE")
	if file == "" {
		t.Skip("live account test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	conn := login(ctx, file)
	if conn.err != nil {
		t.Fatal(conn.err)
	}
	term := testDevice(t)
	conn.broker = readOnlyTestBroker{conn.client}
	term.connected(conn)
	m := &term.model
	await := func(done func() bool) {
		t.Helper()
		until := time.Now().Add(22 * time.Second)
		for !done() {
			if ctx.Err() != nil || time.Now().After(until) || m.Error != "" {
				t.Fatal("order flow timed out or account read failed")
			}
			time.Sleep(35 * time.Millisecond)
			term.frame(nil)
		}
	}
	for i := range m.Accounts {
		if i > 0 {
			term.frame([]app.Key{app.Down})
		}
		term.frame([]app.Key{app.Accept})
		await(func() bool { return !m.Busy })
		found := false
		for j := range m.Portfolio.Rows {
			if j > 0 {
				term.frame([]app.Key{app.Down})
			}
			await(func() bool { return m.Selected() != "" && m.Portfolio.Rows[m.Index].Asset.Symbol == m.Selected() })
			r := m.Portfolio.Rows[m.Index]
			if r.Asset.Type == "EQUITIES" && r.Position.Quantity != nil && !r.Position.Quantity.IsZero() {
				found = true
				break
			}
		}
		if !found {
			t.Log("no suitable share on this account")
			term.frame([]app.Key{app.Back})
			continue
		}
		term.frame([]app.Key{app.Accept})
		for _, side := range []app.Key{app.ActionY, app.Accept} {
			direction := order.Buy
			if side == app.Accept {
				direction = order.Sell
				// Allow the chart's double-tap protection to elapse.
				time.Sleep(310 * time.Millisecond)
			}
			access := order.TradeAccess(m.Current(), direction)
			term.frame([]app.Key{side})
			if access != order.AccessAllowed {
				if m.Ticket.Active() || term.pending.result != nil {
					t.Fatal("portfolio opened a draft without confirmed access")
				}
				t.Log("operation unavailable before opening draft, buy:", direction == order.Buy)
				continue
			}
			await(func() bool { return !m.Ticket.Loading() })
			if conn.session.ReadOnly {
				if m.Ticket.Stage != app.OrderBlocked {
					t.Fatal("expected view-only key denial")
				}
				term.frame([]app.Key{app.Back})
				continue
			}
			if m.Ticket.Stage != app.EditOrder || m.Ticket.Draft.Side != direction {
				t.Fatalf("opening draft: %s", m.Ticket.Message)
			}
			if direction == order.Buy {
				if m.Ticket.UseMargin {
					t.Fatal("borrowing enabled on entry")
				}
				cashMax, cashOK := m.Ticket.MaxLots()
				if m.Ticket.MarginCash != nil {
					term.frame([]app.Key{app.Up, app.Right})
					marginMax, ok := m.Ticket.MaxLots()
					if !m.Ticket.UseMargin || !ok || !cashOK {
						t.Fatal("margin switch failed")
					}
					t.Log("margin estimate available, changes maximum:", marginMax != cashMax)
					term.frame([]app.Key{app.Left})
					if m.Ticket.UseMargin {
						t.Fatal("could not disable borrowing")
					}
					if marginMax > 0 {
						term.frame([]app.Key{app.Right})
					}
					term.frame([]app.Key{app.Down})
				}
				maximum, ok := m.Ticket.MaxLots()
				if !ok || maximum < 1 {
					t.Log("insufficient funds for a one-lot preview")
					term.frame([]app.Key{app.Back})
					continue
				}
				term.frame([]app.Key{app.Down, app.Accept, app.Back})
			} else {
				term.frame([]app.Key{app.Next})
				if _, err := m.Ticket.Preview(); err != nil {
					t.Log("market estimate unavailable, reviewing limit instead")
					term.frame([]app.Key{app.Prev})
				}
			}
			d, margin := m.Ticket.Draft, m.Ticket.UseMargin
			term.frame([]app.Key{app.Toggle})
			await(func() bool { return !m.Ticket.Loading() })
			if m.Ticket.Stage != app.ReviewOrder || m.Ticket.Draft != d || m.Ticket.UseMargin != margin {
				t.Fatalf("review: %s", m.Ticket.Message)
			}
			e, err := m.Ticket.Preview()
			if err != nil || e.Units < 1 || e.Total.IsZero() || d.Kind == order.Limit && e.Price != d.LimitPrice {
				t.Fatal("invalid estimate")
			}
			if os.Getenv("FINAMBERNIC_TEST_PREFLIGHT") == "1" {
				c, err := commandFor(m.Ticket, conn.session.AccountIDs[i])
				if err != nil {
					t.Fatal("invalid order mapping")
				}
				_, msg := preflight(ctx, conn.broker, m.Ticket, c)
				if msg != "" {
					t.Log("preflight warning:", msg)
				} else {
					t.Log("read-only preflight passed")
				}
			}
			term.frame([]app.Key{app.Back})
			if m.Ticket.Stage != app.EditOrder || m.Ticket.Draft != d {
				t.Fatal("back lost draft")
			}
			term.frame([]app.Key{app.Back})
			t.Log("local review passed, buy:", direction == order.Buy, "market:", d.Kind == order.Market)
		}
		term.frame([]app.Key{app.Back, app.Back})
		if m.Page != app.Accounts || m.Ticket.Active() || term.pending.result != nil {
			t.Fatal("draft retained after changing account")
		}
	}
}
