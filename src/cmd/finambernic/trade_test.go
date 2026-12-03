package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// All state is local. No broker client, credentials or network are needed.
type fakeTrader struct {
	testOrderSource
	now                     time.Time
	open                    bool
	rows                    []order.State
	current                 order.State
	listErr, getErr         error
	clockErr, scheduleErr   error
	placeErr, cancelErr     error
	placeReply, cancelReply *order.State
	onWrite                 func()
	placed                  []order.Command
	canceled                []string
}

func sampleState() order.State {
	return order.State{AccountID: "first", ID: "ord1", ClientID: "client1", Symbol: "S@X",
		At: time.Now().UTC().Add(-time.Minute), Kind: order.Limit, Side: order.Buy, LimitPrice: "22.15",
		Quantity: "20", Remaining: "20", Executed: "0", Status: order.StatusNew}
}

func sampleTrader() *fakeTrader {
	s := &fakeTrader{testOrderSource: sampleOrderSource(), now: time.Now().UTC(), open: true, current: sampleState()}
	s.quote.Timestamp, s.quote.AskTime, s.quote.BidTime = s.now, s.now, s.now
	s.quote.Last = new(domain.Decimal("22.12"))
	return s
}

func (s *fakeTrader) Clock(context.Context) (time.Time, error) { return s.now, s.clockErr }
func (s *fakeTrader) Scheduled(context.Context, string, time.Time) (bool, error) {
	return s.open, s.scheduleErr
}
func (s *fakeTrader) GetOrders(context.Context, string) ([]order.State, error) {
	return slices.Clone(s.rows), s.listErr
}
func (s *fakeTrader) GetOrder(context.Context, string, string) (order.State, error) {
	return s.current, s.getErr
}

func (s *fakeTrader) PlaceOrder(_ context.Context, cmd order.Command) (order.State, error) {
	s.placed = append(s.placed, cmd)
	if s.onWrite != nil {
		s.onWrite()
	}
	if s.placeReply != nil {
		return *s.placeReply, s.placeErr
	}
	if s.placeErr != nil {
		return order.State{}, s.placeErr
	}
	r := intent(cmd, s.now)
	r.ID, r.Status, r.Remaining, r.Executed = "ord1", order.StatusNew, r.Quantity, "0"
	if r.Kind.HasStop() {
		r.Status = order.Watching
	}
	return r, nil
}

func (s *fakeTrader) CancelOrder(_ context.Context, account, id string) (order.State, error) {
	s.canceled = append(s.canceled, id)
	if s.onWrite != nil {
		s.onWrite()
	}
	if s.cancelReply != nil {
		return *s.cancelReply, s.cancelErr
	}
	if s.cancelErr != nil {
		return order.State{}, s.cancelErr
	}
	r := s.current
	r.AccountID, r.ID, r.Status = account, id, order.Canceled
	return r, nil
}

func reviewTicket(t *testing.T, src *fakeTrader) app.Ticket {
	t.Helper()
	return reviewSide(t, src, order.Buy, false)
}

func reviewSide(t *testing.T, src *fakeTrader, side order.Side, fromMarket bool) app.Ticket {
	t.Helper()
	snap := readOrderData(t.Context(), src, "first", "S@X", fromMarket && side == order.Buy)
	if snap.message != "" {
		t.Fatal(snap.message)
	}
	ticket := app.Ticket{Stage: app.LoadingOrder, FromMarket: fromMarket, Draft: order.Draft{Symbol: "S@X", Side: side}}
	ticket.SetSnapshot(snap.row, snap.funds, time.Now())
	if ticket.Stage != app.EditOrder {
		t.Fatal(ticket.Message)
	}
	ticket.Draft.Lots = 2
	ticket.Stage = app.CheckingOrder
	ticket.SetSnapshot(snap.row, snap.funds, time.Now())
	if ticket.Stage != app.ReviewOrder {
		t.Fatal(ticket.Message)
	}
	return ticket
}

func TestSubmitRechecksAccessAfterReview(t *testing.T) {
	available := &domain.TradeAvailability{Status: "AVAILABLE"}
	denied := &domain.TradeAvailability{Status: "ACCOUNT_NOT_APPROVED"}
	for _, tc := range []struct {
		name     string
		side     order.Side
		tradable *bool
		longable *domain.TradeAvailability
		allow    bool
	}{
		{"missing purchase permission", order.Buy, new(true), nil, false},
		{"purchase denied on account", order.Buy, new(true), denied, false},
		{"purchase disabled", order.Buy, new(true), &domain.TradeAvailability{Status: "NOT_AVAILABLE"}, false},
		{"purchase temporarily disabled", order.Buy, new(true), &domain.TradeAvailability{Status: "AVAILABLE", HaltedDays: 1}, false},
		{"unknown purchase status", order.Buy, new(true), &domain.TradeAvailability{Status: "UNKNOWN"}, false},
		{"purchase with trading disabled", order.Buy, new(false), available, false},
		{"purchase with trading unknown", order.Buy, nil, available, false},
		{"sale with trading disabled", order.Sell, new(false), available, false},
		{"sale with trading unknown", order.Sell, nil, available, false},
		{"sale with purchases denied", order.Sell, new(true), denied, true},
		{"sale with purchases unknown", order.Sell, new(true), nil, true},
		{"approved purchase", order.Buy, new(true), available, true},
	} {
		for _, path := range []string{"portfolio", "market"} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				src, j := sampleTrader(), testJournal(t)
				if path == "market" && tc.side == order.Buy {
					src.account.Positions = nil
				}
				ticket := reviewSide(t, src, tc.side, path == "market")
				// Replace the broker's reply without touching the previously approved snapshot.
				src.params.IsTradable, src.params.Longable = tc.tradable, tc.longable
				result := submit(t.Context(), src, j, "first", ticket)
				if tc.allow {
					if result.notSent || result.message != "" || len(src.placed) != 1 || src.placed[0].Side != tc.side {
						t.Fatalf("expected one permitted order, writes=%d: %s", len(src.placed), result.message)
					}
				} else if !result.notSent || result.message == "" || len(src.placed) != 0 {
					t.Fatalf("expected rejection before PlaceOrder, writes=%d", len(src.placed))
				}
				journalEntries(t, j, "first", 0)
			})
		}
	}
}

func TestSubmitReviewedTerms(t *testing.T) {
	for _, draft := range []order.Draft{
		{Symbol: "S@X", Side: order.Buy, Kind: order.Limit, Lots: 2, LimitPrice: "22.15"},
		{Symbol: "S@X", Side: order.Sell, Kind: order.Market, Lots: 3},
		{Symbol: "S@X", Side: order.Sell, Kind: order.Stop, Lots: 4, Condition: order.LastDown, StopPrice: "21.80"},
		{Symbol: "S@X", Side: order.Buy, Kind: order.StopLimit, Lots: 2, Condition: order.LastUp, StopPrice: "23.05", LimitPrice: "23.10"},
	} {
		src, j := sampleTrader(), testJournal(t)
		ticket := reviewTicket(t, src)
		ticket.Draft = draft
		src.onWrite = func() {
			p := journalEntries(t, j, "first", 1)[0]
			if p.ID != "" || !p.Uncertain || p.ClientID != src.placed[0].ClientID || !sameOrder(p, intent(src.placed[0], p.At)) {
				t.Fatal("reviewed intent was not durable before submission")
			}
		}
		r := submit(t.Context(), src, j, "first", ticket)
		if r.notSent || r.message != "" || r.state.Uncertain || r.state.ID != "ord1" || len(src.placed) != 1 {
			t.Fatalf("kind %d failed: %s", draft.Kind, r.message)
		}
		cmd := src.placed[0]
		want := order.Command{AccountID: "first", ClientID: r.state.ClientID, Symbol: "S@X", Units: 10 * draft.Lots, Kind: draft.Kind, Side: draft.Side,
			LimitPrice: draft.LimitPrice, StopPrice: draft.StopPrice, Condition: draft.Condition, SendBy: ticket.CheckedAt.Add(30 * time.Second)}
		if cmd != want || len(cmd.ClientID) != 20 || cmd.Validate() != nil {
			t.Fatal("wrong quantity, ID or price fields")
		}
		journalEntries(t, j, "first", 0)
	}
}

func TestSubmitRechecksBeforeWrite(t *testing.T) {
	private := errors.New("private")
	for _, tc := range []struct {
		name   string
		change func(*fakeTrader, *app.Ticket)
	}{
		{"editing", func(_ *fakeTrader, s *app.Ticket) { s.Stage = app.EditOrder }},
		{"expired review", func(_ *fakeTrader, s *app.Ticket) { s.CheckedAt = time.Now().Add(-31 * time.Second) }},
		{"future review", func(_ *fakeTrader, s *app.Ticket) { s.CheckedAt = time.Now().Add(time.Minute) }},
		{"unavailable key", func(f *fakeTrader, _ *app.Ticket) { f.permission = finam.ErrTradingDenied }},
		{"account", func(f *fakeTrader, _ *app.Ticket) { f.params.AccountID = "second" }},
		{"lot", func(f *fakeTrader, _ *app.Ticket) { f.params.TradeLotSize = 5 }},
		{"tick", func(f *fakeTrader, _ *app.Ticket) { f.asset.MinStep = 10 }},
		{"tradability unknown", func(f *fakeTrader, _ *app.Ticket) { f.params.IsTradable = nil }},
		{"long disabled", func(f *fakeTrader, _ *app.Ticket) {
			f.params.Longable = &domain.TradeAvailability{Status: "NOT_AVAILABLE"}
		}},
		{"market price moved above cash", func(f *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.LimitPrice = order.Market, ""
			f.quote.Ask = new(domain.Decimal("55.01"))
		}},
		{"cash short by one billionth", func(f *fakeTrader, _ *app.Ticket) { f.account.Cash[1].Units = 442; f.account.Cash[1].Nanos = 999999999 }},
		{"no matching currency", func(f *fakeTrader, _ *app.Ticket) { f.account.Cash = f.account.Cash[:1] }},
		{"schedule unavailable", func(f *fakeTrader, _ *app.Ticket) { f.scheduleErr = private }},
		{"market closed", func(f *fakeTrader, _ *app.Ticket) { f.open = false }},
		{"clock unavailable", func(f *fakeTrader, _ *app.Ticket) { f.clockErr = private }},
		{"stale ask", func(f *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.LimitPrice = order.Market, ""
			f.quote.AskTime = f.now.Add(-61 * time.Second)
		}},
		{"future bid", func(f *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.LimitPrice, s.Draft.Side = order.Market, "", order.Sell
			f.quote.BidTime = f.now.Add(6 * time.Second)
		}},
		{"stale last", func(f *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.StopPrice, s.Draft.Condition = order.StopLimit, "23", order.LastUp
			f.quote.Timestamp = f.now.Add(-2 * time.Minute)
		}},
		{"missing last", func(f *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.StopPrice, s.Draft.Condition = order.StopLimit, "23", order.LastUp
			f.quote.Last = nil
		}},
		{"trigger crossed", func(_ *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.StopPrice, s.Draft.Condition = order.StopLimit, "22", order.LastUp
		}},
		{"trigger touched", func(_ *fakeTrader, s *app.Ticket) {
			s.Draft.Kind, s.Draft.StopPrice, s.Draft.Condition = order.StopLimit, "22.12", order.LastDown
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, j := sampleTrader(), testJournal(t)
			ticket := reviewTicket(t, src)
			tc.change(src, &ticket)
			r := submit(t.Context(), src, j, "first", ticket)
			if !r.notSent || r.message == "" || strings.Contains(r.message, "private") || len(src.placed) != 0 {
				t.Fatal("expected a safe rejection before PlaceOrder")
			}
			journalEntries(t, j, "first", 0)
		})
	}
}

func TestCancelTradeRefusesIneligibleOrders(t *testing.T) {
	for _, edit := range []func(*order.State){
		func(s *order.State) { s.AccountID = "second" },
		func(s *order.State) { s.ID = "" },
		func(s *order.State) { s.Status = order.Canceled },
		func(s *order.State) { s.Status = order.Filled },
		func(s *order.State) { s.Kind = order.MultiLeg },
		func(s *order.State) { s.Kind = order.Protection },
		func(s *order.State) { s.Uncertain = true },
	} {
		src, j := sampleTrader(), testJournal(t)
		edit(&src.current)
		r := cancelTrade(t.Context(), src, j, "first", src.current)
		if !r.notSent || r.message == "" || len(src.canceled) != 0 {
			t.Fatal("sent a cancellation for an ineligible order")
		}
		journalEntries(t, j, "first", 0)
	}
}

func TestTradeCanceledBeforeWrite(t *testing.T) {
	src, j := sampleTrader(), testJournal(t)
	ticket := reviewTicket(t, src)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !submit(ctx, src, j, "first", ticket).notSent || !cancelTrade(ctx, src, j, "first", src.current).notSent ||
		len(src.placed) != 0 || len(src.canceled) != 0 {
		t.Fatal("canceled context reached a write")
	}
	journalEntries(t, j, "first", 0)
}

func TestSubmitSaleReservesOpenOrders(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*fakeTrader, *order.State)
		allowed bool
	}{
		{"exact cover", func(_ *fakeTrader, s *order.State) { s.Remaining = "80" }, true},
		{"insufficient cover", func(_ *fakeTrader, s *order.State) { s.Remaining = "81" }, false},
		{"missing partial balance", func(_ *fakeTrader, s *order.State) { s.Remaining = "" }, false},
		{"position changed", func(f *fakeTrader, _ *order.State) { f.account.Positions[0].Quantity = new(domain.Decimal("19")) }, false},
		{"pending buy", func(_ *fakeTrader, s *order.State) { s.Side = order.Buy }, false},
		{"protective order", func(_ *fakeTrader, s *order.State) { s.Kind = order.Protection }, false},
		{"closed order", func(_ *fakeTrader, s *order.State) { s.Status = order.Canceled }, true},
		{"second symbol", func(_ *fakeTrader, s *order.State) { s.Symbol = "T@X" }, true},
		{"second account", func(_ *fakeTrader, s *order.State) { s.AccountID = "second" }, false},
		{"no list", func(f *fakeTrader, _ *order.State) { f.listErr = errors.New("private") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, j := sampleTrader(), testJournal(t)
			ticket := reviewTicket(t, f)
			ticket.Draft.Side = order.Sell
			s := sampleState()
			s.Status, s.Side, s.Quantity, s.Remaining = order.Partial, order.Sell, "100", "90"
			tc.change(f, &s)
			f.rows = []order.State{s}
			r := submit(t.Context(), f, j, "first", ticket)
			if r.notSent == tc.allowed || (len(f.placed) == 1) != tc.allowed || strings.Contains(r.message, "private") {
				t.Fatal("unexpected sale decision", r.message)
			}
			journalEntries(t, j, "first", 0)
		})
	}
}

func TestSaleRechecksReviewedQuantityAndReservations(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		before, after, reserved domain.Decimal
		listError, allowed      bool
	}{
		{"entire remaining position", "20", "20", "", false, false},
		{"increased position", "110", "110", "", false, false},
		{"late change", "100", "20", "", false, false},
		{"same units", "100.00", "100.0", "", false, true},
		{"late stop leaves enough", "100", "100", "80", false, true},
		{"late stop reserves too much", "100", "100", "90", false, false},
		{"second order list unavailable", "100", "100", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, j := sampleTrader(), testJournal(t)
			ticket := reviewSide(t, f, order.Sell, false)
			f.account.Positions[0].Quantity = &tc.before
			broker := accountChangedDuringCheck{f, func(f *fakeTrader) {
				f.account.Positions[0].Quantity = &tc.after
				if tc.listError {
					f.listErr = errors.New("list offline")
				}
				if tc.reserved != "" {
					stop := sampleState()
					stop.Side, stop.Kind, stop.Status = order.Sell, order.Stop, order.Watching
					stop.Quantity, stop.Remaining = tc.reserved, tc.reserved
					stop.LimitPrice, stop.StopPrice, stop.Condition = "", "20", order.LastDown
					f.rows = []order.State{stop}
				}
			}}
			r := submit(t.Context(), broker, j, "first", ticket)
			if r.notSent == tc.allowed || (len(f.placed) == 1) != tc.allowed || len(f.placed) > 1 {
				t.Fatalf("unexpected sale decision, writes=%d: %s", len(f.placed), r.message)
			}
			journalEntries(t, j, "first", 0)
		})
	}
}

func TestSubmitQuoteLifetimeIncludesSchedule(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    order.Kind
		side    order.Side
		age     time.Duration
		allowed bool
	}{
		{"stale ask", order.Market, order.Buy, 59 * time.Second, false},
		{"stale bid", order.Market, order.Sell, 59 * time.Second, false},
		{"stale last trade", order.StopLimit, order.Buy, 59 * time.Second, false},
		{"fresh ask", order.Market, order.Buy, 55 * time.Second, true},
		{"plain limit", order.Limit, order.Buy, 2 * time.Minute, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f, j := sampleTrader(), testJournal(t)
				ticket := reviewSide(t, f, tc.side, false)
				ticket.Draft.Kind = tc.kind
				stamp := f.now.Add(-tc.age)
				switch tc.kind {
				case order.Market:
					ticket.Draft.LimitPrice = ""
					if tc.side == order.Buy {
						f.quote.AskTime = stamp
					} else {
						f.quote.BidTime = stamp
					}
				case order.StopLimit:
					ticket.Draft.StopPrice, ticket.Draft.Condition = "23", order.LastUp
					f.quote.Timestamp = stamp
				case order.Limit:
					f.quote.AskTime, f.quote.Timestamp = stamp, stamp
				}
				broker := accountChangedDuringCheck{f, func(f *fakeTrader) {
					time.Sleep(3 * time.Second)
					f.now = time.Now().UTC()
				}}
				r := submit(t.Context(), broker, j, "first", ticket)
				if r.notSent == tc.allowed || (len(f.placed) == 1) != tc.allowed || len(f.placed) > 1 {
					t.Fatalf("unexpected expiry decision, writes=%d: %s", len(f.placed), r.message)
				}
				if tc.allowed && tc.kind == order.Market && !f.placed[0].SendBy.Equal(stamp.Add(time.Minute)) {
					t.Fatal("quote deadline did not reach adapter")
				}
				journalEntries(t, j, "first", 0)
			})
		})
	}
}

func TestSubmitExpiredBeforeRPCReleasesIntent(t *testing.T) {
	f, j := sampleTrader(), testJournal(t)
	f.placeErr = finam.ErrOrderExpired
	r := submit(t.Context(), f, j, "first", reviewTicket(t, f))
	if !r.notSent || r.state.Uncertain || r.message == "" {
		t.Fatal("expiry before gRPC should allow a new review")
	}
	journalEntries(t, j, "first", 0)
}

func TestCancelTradeRechecksState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*fakeTrader)
	}{
		{"permission", func(f *fakeTrader) { f.permission = finam.ErrTradingDenied }},
		{"lookup", func(f *fakeTrader) { f.getErr = errors.New("private") }},
		{"broker ID", func(f *fakeTrader) { f.current.ID = "ord2" }},
		{"client ID", func(f *fakeTrader) { f.current.ClientID = "changed" }},
		{"price", func(f *fakeTrader) { f.current.LimitPrice = "22.10" }},
		{"status", func(f *fakeTrader) { f.current.Status = order.PendingCancel }},
		{"remaining", func(f *fakeTrader) { f.current.Remaining = "10" }},
		{"executed", func(f *fakeTrader) { f.current.Executed = "10" }},
		{"triggered", func(f *fakeTrader) { f.current.TriggeredID = "child" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, j := sampleTrader(), testJournal(t)
			s := src.current
			tc.change(src)
			r := cancelTrade(t.Context(), src, j, "first", s)
			if !r.notSent || len(src.canceled) != 0 || r.message == "" || strings.Contains(r.message, "private") {
				t.Fatal("changed order must not be canceled")
			}
			if (tc.name == "status" || tc.name == "remaining" || tc.name == "executed") && r.state != src.current {
				t.Fatal("new broker state not surfaced")
			}
			journalEntries(t, j, "first", 0)
		})
	}
}

func TestCancelTradeReportsBrokerState(t *testing.T) {
	for _, st := range []order.Status{order.Canceled, order.PendingCancel, order.Filled} {
		f, j := sampleTrader(), testJournal(t)
		selected := f.current
		f.current.Remaining = "20.00"
		reply := f.current
		reply.Status = st
		if st == order.Filled {
			reply.Executed, reply.Remaining = "20", "0"
		}
		f.cancelReply = &reply
		f.onWrite = func() {
			p := journalEntries(t, j, "first", 1)[0]
			if p.ID != selected.ID || p.ClientID != selected.ClientID || !p.Uncertain {
				t.Fatal("cancel intent not durable")
			}
		}
		r := cancelTrade(t.Context(), f, j, "first", selected)
		if r.notSent || r.state != reply || !slices.Equal(f.canceled, []string{selected.ID}) {
			t.Fatal("broker state replaced with assumed cancel result")
		}
		journalEntries(t, j, "first", 0)
	}
}

func TestTradeUnknownReplyPreventsDuplicate(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"missing reply", finam.ErrOrderUnknown},
		{"deadline", context.DeadlineExceeded},
		{"canceled", context.Canceled},
		{"unrelated reply", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, j := sampleTrader(), testJournal(t)
			src.placeErr, src.cancelErr = tc.err, tc.err
			if tc.err == nil {
				bad := sampleState()
				bad.ClientID, bad.Status = "other", order.Canceled
				src.placeReply, src.cancelReply = &bad, &bad
			}
			ticket := reviewTicket(t, src)
			placed := submit(t.Context(), src, j, "first", ticket)
			if placed.notSent || !placed.state.Uncertain || placed.state.ClientID != src.placed[0].ClientID || placed.state.ID != "" {
				t.Fatal("lost placement result not tracked")
			}
			if r := submit(t.Context(), src, j, "first", ticket); !r.notSent || len(src.placed) != 1 {
				t.Fatal("duplicate placement")
			}
			canceled := cancelTrade(t.Context(), src, j, "first", src.current)
			if canceled.notSent || !canceled.state.Uncertain || canceled.state.ID != src.current.ID {
				t.Fatal("lost cancellation result not tracked")
			}
			if r := cancelTrade(t.Context(), src, j, "first", src.current); !r.notSent || len(src.canceled) != 1 {
				t.Fatal("duplicate cancellation")
			}
			p := journalEntries(t, j, "first", 2)
			if !slices.Contains(p, placed.state) || !slices.Contains(p, canceled.state) {
				t.Fatal("pending journal differs from visible state")
			}
		})
	}
}

func TestTradeKnownRejectionAndJournalFailure(t *testing.T) {
	src, j := sampleTrader(), testJournal(t)
	ticket := reviewTicket(t, src)
	src.placeErr = status.Error(codes.InvalidArgument, "private")
	src.cancelErr = status.Error(codes.PermissionDenied, "private")
	for _, r := range []tradeResult{submit(t.Context(), src, j, "first", ticket), cancelTrade(t.Context(), src, j, "first", src.current)} {
		if !r.notSent || r.state.Uncertain || r.message == "" || strings.Contains(r.message, "private") {
			t.Fatal("known rejection not sanitized")
		}
	}
	journalEntries(t, j, "first", 0)
	if r := submit(t.Context(), src, "", "first", ticket); !r.notSent || len(src.placed) != 1 {
		t.Fatal("placement without journal")
	}
	if r := cancelTrade(t.Context(), src, "", "first", src.current); !r.notSent || len(src.canceled) != 1 {
		t.Fatal("cancel without journal")
	}
}
