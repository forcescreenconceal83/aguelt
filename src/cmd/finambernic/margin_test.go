// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func marginReview(t *testing.T, kind order.Kind) (*fakeTrader, app.Ticket) {
	t.Helper()
	src := sampleTrader()
	// 20 shares at 22.15 cost 443 RUB. The review shows 143 borrowed
	// and requires 221.50 in collateral, leaving room for price changes.
	src.account.Cash[1].Units = 300
	src.account.Portfolio = &domain.Portfolio{Kind: "MC", AvailableCash: new(domain.Decimal("240"))}
	src.params.Longable = &domain.TradeAvailability{Status: "AVAILABLE"}
	src.params.LongRiskRate = new(domain.Decimal("50"))
	src.params.LongInitialMargin = &domain.Money{Currency: "RUB", Units: 110, Nanos: 600_000_000}

	snap := readOrderData(t.Context(), src, "first", "S@X", false)
	if snap.message != "" {
		t.Fatal(snap.message)
	}
	ticket := app.Ticket{Stage: app.LoadingOrder, Draft: order.Draft{Symbol: "S@X", Side: order.Buy}}
	ticket.SetSnapshot(snap.row, snap.funds, time.Now())
	if ticket.Stage != app.EditOrder || ticket.UseMargin {
		t.Fatalf("expected a cash-only draft on a margin account: %s", ticket.Message)
	}
	ticket.Draft.Lots = 2
	if kind == order.Market {
		ticket.Draft.Kind, ticket.Draft.LimitPrice = order.Market, ""
	}
	ticket.UseMargin, ticket.Stage = true, app.CheckingOrder
	ticket.SetSnapshot(snap.row, snap.funds, time.Now())
	if ticket.Stage != app.ReviewOrder || !ticket.UseMargin {
		t.Fatalf("margin purchase not reviewed: %s", ticket.Message)
	}
	if loan := ticket.Borrowed(); loan == nil || !sameValue(*loan, "143") {
		t.Fatal("expected a reviewed loan of 143 RUB")
	}
	return src, ticket
}

func TestMarginSubmitReviewedPurchase(t *testing.T) {
	for _, tc := range []struct {
		kind order.Kind
		cash int64
	}{
		{order.Limit, 300},
		{order.Market, 350}, // Borrowing less than reviewed is allowed.
	} {
		src, ticket := marginReview(t, tc.kind)
		src.account.Cash[1].Units = tc.cash
		src.account.Portfolio.AvailableCash = new(domain.Decimal("221.50"))
		j := testJournal(t)
		r := submit(t.Context(), src, j, "first", ticket)
		if r.notSent || r.message != "" || r.state.Status != order.StatusNew || len(src.placed) != 1 {
			t.Fatalf("cash %d: expected exactly one submitted purchase at the collateral limit: %s", tc.cash, r.message)
		}
		cmd := src.placed[0]
		if cmd.Side != order.Buy || cmd.Kind != tc.kind || cmd.Units != 20 || cmd.LimitPrice != ticket.Draft.LimitPrice {
			t.Fatalf("reviewed purchase changed: %+v", cmd)
		}
		journalEntries(t, j, "first", 0)
	}
}

type missingMarginParams struct{ *fakeTrader }

type accountChangedDuringCheck struct {
	*fakeTrader
	change func(*fakeTrader)
}

func (s accountChangedDuringCheck) Scheduled(context.Context, string, time.Time) (bool, error) {
	s.change(s.fakeTrader)
	return true, nil
}

func TestPurchaseRechecksFundsAfterSchedule(t *testing.T) {
	for _, change := range []func(*fakeTrader){
		func(s *fakeTrader) { s.account.Cash[1].Units-- },
		func(s *fakeTrader) { s.account.Portfolio.AvailableCash = new(domain.Decimal("220")) },
	} {
		src, ticket := marginReview(t, order.Limit)
		j := testJournal(t)
		r := submit(t.Context(), accountChangedDuringCheck{src, change}, j, "first", ticket)
		if !r.notSent || r.message == "" || len(src.placed) != 0 {
			t.Fatal("late account change did not prevent submission")
		}
		journalEntries(t, j, "first", 0)
	}
}

func (missingMarginParams) GetAssetParams(context.Context, string, string) (domain.AssetParams, error) {
	return domain.AssetParams{}, errors.New("private")
}

func TestMarginSubmitCannotReuseParamsAfterReadFailure(t *testing.T) {
	src, ticket := marginReview(t, order.Limit)
	j := testJournal(t)
	r := submit(t.Context(), missingMarginParams{src}, j, "first", ticket)
	if !r.notSent || r.message == "" || strings.Contains(r.message, "private") || len(src.placed) != 0 {
		t.Fatal("expected a safe rejection if the margin parameters cannot be refreshed")
	}
	journalEntries(t, j, "first", 0)
}

func TestMarginSubmitRechecksBeforeWrite(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   order.Kind
		change func(*fakeTrader, *app.Ticket)
	}{
		{"margin switched off", order.Limit, func(_ *fakeTrader, ticket *app.Ticket) {
			ticket.UseMargin = false
		}},
		{"missing reviewed collateral", order.Limit, func(_ *fakeTrader, ticket *app.Ticket) {
			ticket.MarginCash = nil
		}},
		{"less cash increases loan", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.account.Cash[1].Units, src.account.Cash[1].Nanos = 299, 999_999_999
		}},
		{"higher ask increases loan within collateral limit", order.Market, func(src *fakeTrader, _ *app.Ticket) {
			src.quote.Ask = new(domain.Decimal("22.16"))
		}},
		{"collateral short by one billionth", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.account.Portfolio.AvailableCash = new(domain.Decimal("221.499999999"))
		}},
		{"higher broker floor", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.params.LongInitialMargin = &domain.Money{Currency: "RUB", Units: 120, Nanos: 1}
		}},
		{"higher risk rate", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.params.LongRiskRate = new(domain.Decimal("55"))
		}},
		{"missing collateral budget", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.account.Portfolio = nil
		}},
		{"lost margin eligibility", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.params.Longable = nil
		}},
		{"missing risk rate", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.params.LongRiskRate = nil
		}},
		{"missing broker floor", order.Limit, func(src *fakeTrader, _ *app.Ticket) {
			src.params.LongInitialMargin = nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, ticket := marginReview(t, tc.kind)
			tc.change(src, &ticket)
			j := testJournal(t)
			r := submit(t.Context(), src, j, "first", ticket)
			if !r.notSent || r.message == "" || len(src.placed) != 0 {
				t.Fatalf("expected rejection before PlaceOrder, got %+v and %d writes", r, len(src.placed))
			}
			journalEntries(t, j, "first", 0)
		})
	}
}
