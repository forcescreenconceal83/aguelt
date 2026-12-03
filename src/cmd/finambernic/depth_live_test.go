package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Explicit opt-in. Read public order book data only, without invoking
// the order entry interface or printing the session or account details.
func TestLiveDepth(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_LIVE_KEY_FILE")
	if file == "" {
		t.Skip("live account test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	conn := login(ctx, file)
	if conn.err != nil {
		t.Fatal("login failed")
	}
	defer conn.client.Close()
	const symbol = "SBER@MISX"
	check := func(d domain.Depth) error {
		if d.Symbol != symbol {
			return errors.New("wrong symbol")
		}
		for side, levels := range [][]domain.DepthLevel{d.Bids, d.Asks} {
			for i, l := range levels {
				size, price := portfolio.Rational(&l.Size), portfolio.Rational(&l.Price)
				if size == nil || size.Sign() <= 0 || price == nil {
					return errors.New("invalid depth")
				}
				if i > 0 && price.Cmp(portfolio.Rational(&levels[i-1].Price)) != 2*side-1 {
					return errors.New("unsorted depth")
				}
			}
		}
		return nil
	}
	d, err := conn.client.OrderBook(ctx, symbol)
	if err != nil {
		t.Fatal("order book snapshot:", err)
	}
	if err = check(d); err != nil {
		t.Fatal(err)
	}
	t.Log("snapshot levels", len(d.Bids), len(d.Asks))
	stream, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	done := errors.New("done")
	n := 0
	err = conn.client.SubscribeOrderBook(stream, symbol, func(next domain.Depth) error {
		if err := check(next); err != nil {
			return err
		}
		n++
		if n == 1 {
			t.Log("stream levels", len(next.Bids), len(next.Asks))
		}
		if n >= 20 {
			return done
		}
		return nil
	})
	t.Log("stream frames", n)
	if !errors.Is(err, done) && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stream: %v", err)
	}
}

// Navigate a real account through the controller, with a broker which
// cannot submit or cancel. Stop at the initial editor, before review.
func TestLiveDepthNavigation(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_LIVE_KEY_FILE")
	if file == "" {
		t.Skip("live account test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	conn := login(ctx, file)
	if conn.err != nil {
		t.Fatal("login failed")
	}
	conn.broker = readOnlyTestBroker{conn.client}
	term := testDevice(t)
	term.file = filepath.Join(t.TempDir(), "file")
	term.connected(conn)
	m := &term.model
	press := func(keys ...app.Key) { term.frame(keys) }
	await := func(done func() bool) {
		t.Helper()
		until := time.Now().Add(25 * time.Second)
		for !done() {
			if time.Now().After(until) || ctx.Err() != nil || m.Error != "" {
				t.Fatal("read timed out or account unavailable")
			}
			time.Sleep(40 * time.Millisecond)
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
		press(app.Help, app.Right, app.Accept)
		await(func() bool { return m.Page == app.Market && !m.Market.Loading })
		if m.Market.Catalog == nil {
			t.Fatal("catalog unavailable")
		}
		press(app.Toggle)
		const symbol = "SBER@MISX"
		for _, c := range symbol {
			press(app.TextStart + app.Key(c))
		}
		press(app.ActionY, app.Accept, app.Down)
		if !m.Depth.Active || m.Selected() != symbol {
			t.Fatal("depth not opened from market search")
		}
		await(func() bool {
			return m.Depth.Data.Symbol == symbol && m.Current().Params.Symbol == symbol && m.Depth.OwnKnown
		})
		t.Log("account", i+1, "levels", len(m.Depth.Data.Bids), len(m.Depth.Data.Asks), "stream", m.Depth.Streaming)
		if len(m.Depth.Data.Bids) >= 2 && !m.ViewOnly && order.BuyAccess(m.Current()) == order.AccessAllowed {
			press(app.Toggle, app.Down)
			if level, ok := m.Depth.Selected(); ok {
				press(app.ActionY)
				await(func() bool { return !m.Ticket.Loading() })
				if m.Ticket.Stage != app.EditOrder || m.Ticket.Draft.Side != order.Buy || m.Ticket.Draft.Kind != order.Limit || m.Ticket.Draft.Symbol != symbol || m.Ticket.Draft.LimitPrice != level.Price || m.Ticket.Draft.Lots != 1 || m.Ticket.UseMargin {
					t.Fatal("wrong level or order terms")
				}
				t.Log("selected limit reached editor")
				press(app.Back)
			}
		}
		press(app.Back, app.Back, app.Back, app.Back)
		if m.Page != app.Holdings || m.Selected() != initial || m.Depth.Active || m.Ticket.Active() {
			t.Fatal("return lost original portfolio position")
		}
		press(app.Back)
	}
}
