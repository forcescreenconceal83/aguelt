// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// This optional integration test only reads the order book and instrument
// metadata. It never simulates confirmation input or calls a trading method.
func TestLiveOrderReads(t *testing.T) {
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
	c := conn.client
	defer c.Close()
	for i, id := range conn.session.AccountIDs {
		rows, err := c.GetOrders(ctx, id)
		if err != nil {
			t.Errorf("list unavailable: %v", err)
			continue
		}
		for _, r := range rows {
			if r.AccountID != id {
				t.Fatal("different account")
			}
			if r.ID != "" {
				if _, err := c.GetOrder(ctx, id, r.ID); err != nil {
					t.Errorf("details unavailable: %v", err)
				}
				break
			}
		}
		a, err := c.GetAccount(ctx, id)
		if err != nil {
			t.Fatal("account unavailable")
		}
		for _, p := range a.Positions {
			asset, err := c.GetAsset(ctx, id, p.Symbol)
			if err != nil || !portfolio.OrdinaryPrice(asset) {
				continue
			}
			params, err := c.GetAssetParams(ctx, id, p.Symbol)
			if err != nil {
				t.Fatal("cannot read trading parameters")
			}
			quote, err := c.LastQuote(ctx, p.Symbol)
			if err != nil {
				t.Fatal("quote unavailable")
			}
			now, err := c.Clock(ctx)
			if err != nil {
				t.Errorf("broker time unavailable: %v", err)
				break
			}
			open, err := c.Scheduled(ctx, p.Symbol, now)
			if err != nil {
				t.Errorf("schedule unavailable: %v", err)
				break
			}
			t.Logf("account %d: order list OK, schedule open=%t, tradability known=%t, purchase restrictions known=%t", i+1, open, params.IsTradable != nil, params.Longable != nil)
			t.Log("broker quote age (quote / bid / ask):", now.Sub(quote.Timestamp).Round(time.Second), now.Sub(quote.BidTime).Round(time.Second), now.Sub(quote.AskTime).Round(time.Second))
			break
		}
	}
}
