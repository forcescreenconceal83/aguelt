// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/run"
	"github.com/Fooxboy/Finambernic/src/internal/ui"
)

// Explicit opt-in. The terminal has only a read feed, no order writer.
// Never persist frames or log identifiers and transaction data here.
func TestLiveOperations(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_LIVE_KEY_FILE")
	if file == "" {
		t.Skip("live account test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	conn := login(ctx, file)
	if conn.err != nil {
		t.Fatal("login failed")
	}
	defer conn.client.Close()
	renderer, err := ui.New(false)
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range conn.session.AccountIDs {
		term := terminal{renderer: renderer, pad: &app.Gamepad{}, feed: run.Start(ctx, conn.client, id, finam.Watch)}
		m := &term.model
		m.Page, m.Account = app.Cash, i
		term.frame([]app.Key{app.Toggle})
		for m.Ops.Loading && ctx.Err() == nil {
			time.Sleep(25 * time.Millisecond)
			term.frame(nil)
		}
		term.feed.Close()
		if m.Page != app.Operations || m.Ops.Loading || m.Ops.To.IsZero() || m.Ops.Problem != "" {
			t.Errorf("account %d: incomplete history: %s", i+1, m.Ops.Problem)
			continue
		}
		previous := m.Ops.To
		for _, row := range m.Ops.Rows {
			if row.At.After(previous) || !row.At.Before(m.Ops.To) || row.At.Before(m.Ops.From) ||
				row.Title == "" || (row.Trade == nil) == (row.Tx == nil) {
				t.Fatal("invalid operation or chronological order")
			}
			previous = row.At
		}
		if len(m.Ops.Rows) > 0 {
			term.frame([]app.Key{app.Accept})
			if !m.Ops.Detail {
				t.Fatal("operation details unavailable")
			}
			term.frame([]app.Key{app.Back})
		}
		term.frame([]app.Key{app.Back})
		if m.Page != app.Cash || len(m.Ops.Rows) != 0 {
			t.Fatal("did not release operation history")
		}
		t.Logf("account %d: history read and checked", i+1)
	}
}
