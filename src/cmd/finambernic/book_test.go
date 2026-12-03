package main

import (
	"context"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

type changingPosition struct {
	*fakeTrader
	calls int
}

func (s *changingPosition) GetAccount(ctx context.Context, id string) (domain.Account, error) {
	s.calls++
	r, err := s.fakeTrader.GetAccount(ctx, id)
	if s.calls > 1 {
		r.Positions = nil
	}
	return r, err
}

func TestBookPositionDisappearsDuringConfirmation(t *testing.T) {
	src := &changingPosition{fakeTrader: sampleTrader()}
	ticket := reviewTicket(t, src.fakeTrader)
	ticket.Draft.Side = order.Sell
	result := submit(t.Context(), src, testJournal(t), "first", ticket)
	if !result.notSent || len(src.placed) > 0 || src.calls != 2 {
		t.Fatal("sale after position disappeared")
	}
}

func TestBookFocusLossAndViewOnly(t *testing.T) {
	src := sampleTrader()
	m := &app.Model{Page: app.Instrument, Ticket: reviewTicket(t, src)}
	for _, k := range []app.Key{app.Right, app.Accept, app.CancelHold} {
		m.Handle(k)
	}
	if m.Ticket.Stage != app.EditOrder || m.Hold.Armed {
		t.Fatal("lost focus retained a valid submission")
	}
	m.Ticket = app.Ticket{}
	m.ViewOnly = true
	m.Book.Show(src.current)
	m.Handle(app.Accept)
	if m.Book.Mode != app.OrderDetail || m.Book.Message == "" {
		t.Fatal("cancel offered with view-only access")
	}
}

func bookDevice(t *testing.T, src trader, j journal) *terminal {
	t.Helper()
	term := testDevice(t)
	term.current = connection{broker: src, session: domain.Session{AccountIDs: []string{"first"}}}
	term.model.Page = app.Holdings
	term.journal = j
	return term
}

func drive(t *testing.T, term *terminal, keys ...app.Key) {
	t.Helper()
	if _, done := term.frame(keys); done {
		t.Fatal("unexpected exit")
	}
	until := time.Now().Add(4 * time.Second)
	for term.operation.reply != nil || term.pending.result != nil {
		if time.Now().After(until) {
			t.Fatal("request did not finish")
		}
		time.Sleep(time.Millisecond)
		term.frame(nil)
	}
}

func confirm(t *testing.T, term *terminal) {
	t.Helper()
	drive(t, term, app.Right, app.Accept)
	// Advance a deterministic monotonic timeline; no extra key-down events.
	start := time.Now()
	for i := 1; i <= 5; i++ {
		term.pollBook(start.Add(time.Duration(i) * 200 * time.Millisecond))
	}
	drive(t, term, app.Accept, app.ReleaseAccept)
}

func TestBookTradeRoundTrip(t *testing.T) {
	src := sampleTrader()
	term := bookDevice(t, src, journal(t.TempDir()))
	m := &term.model
	m.Portfolio = src.portfolio()
	drive(t, term, app.Accept, app.ReleaseAccept, app.ActionY)
	if m.Ticket.Stage != app.EditOrder || m.Ticket.Draft.Side != order.Buy {
		t.Fatal("draft not opened")
	}
	drive(t, term, app.Right, app.Toggle)
	if m.Ticket.Stage != app.ReviewOrder {
		t.Fatal("not reviewed")
	}
	drive(t, term, app.Right, app.Accept, app.ReleaseAccept)
	term.pollBook(time.Now().Add(2 * time.Second))
	if len(src.placed) != 0 || m.Ticket.Stage != app.ReviewOrder {
		t.Fatal("short press placed order")
	}
	confirm(t, term)
	if m.Book.Mode != app.OrderDetail || m.Book.Current.Status != order.StatusNew || m.Book.Current.Quantity != "20" || len(src.placed) != 1 || m.Ticket.Active() {
		t.Fatal("missing submission result", m.Book.Message, m.Ticket.Message)
	}
	src.current = m.Book.Current
	src.current.Status = order.Partial
	src.current.Executed, src.current.Remaining = "5", "15"
	term.nextBook = time.Now().Add(-time.Second)
	drive(t, term)
	if m.Book.Current.Executed != "5" || m.Book.Current.Remaining != "15" {
		t.Fatal("did not poll partial fill")
	}
	drive(t, term, app.Accept, app.ReleaseAccept)
	if m.Book.Mode != app.ReviewCancel || m.Hold.Armed {
		t.Fatal("no safe cancellation confirmation")
	}
	confirm(t, term)
	if m.Book.Current.Status != order.Canceled || len(src.canceled) != 1 || src.canceled[0] != "ord1" || len(src.placed) != 1 {
		t.Fatal("expected exactly one cancel")
	}
	src.rows = []order.State{m.Book.Current}
	drive(t, term, app.Back)
	if m.Book.Mode != app.OrderList || len(m.Book.Rows) != 0 {
		t.Fatal("final order in active list")
	}
	drive(t, term, app.Next)
	if len(m.Book.Rows) != 1 {
		t.Fatal("missing final order")
	}
	drive(t, term, app.Back, app.OrdersKey)
	if m.Book.Mode != app.OrderList || m.Book.All {
		t.Fatal("could not reopen active list")
	}
}

func TestBookLostReplyAndRestart(t *testing.T) {
	for _, manual := range []bool{false, true} {
		src, j := sampleTrader(), journal(t.TempDir())
		src.placeErr = finam.ErrOrderUnknown
		first := bookDevice(t, src, j)
		first.model.Page = app.Instrument
		first.model.Portfolio = src.portfolio()
		first.model.Ticket = reviewTicket(t, src)
		confirm(t, first)
		if !first.model.Book.Unknown || len(src.placed) != 1 {
			t.Fatal("lost response treated as conclusive")
		}
		first.logout()
		term := bookDevice(t, src, j)
		b := &term.model.Book
		drive(t, term, app.OrdersKey)
		if len(b.Rows) != 1 || !b.Rows[0].Uncertain {
			t.Fatal("unconfirmed intent lost after exit")
		}
		drive(t, term, app.Accept)
		if !b.Unknown || b.Current.CanCancel() {
			t.Fatal("unknown result became actionable")
		}
		if manual {
			drive(t, term, app.Toggle, app.ReleaseAccept)
			if b.Mode != app.ReviewResolve {
				t.Fatal("manual reconciliation unavailable")
			}
			confirm(t, term)
			if b.Mode != app.OrderList || len(b.Rows) != 0 {
				t.Fatal("manual acknowledgement failed")
			}
		} else {
			row := sampleState()
			row.ClientID = src.placed[0].ClientID
			row.LimitPrice = "22.1500"
			row.Status = order.Filled
			src.rows = []order.State{row, row}
			drive(t, term, app.Refresh)
			if !b.Unknown {
				t.Fatal("ambiguous response considered final")
			}
			src.rows = src.rows[:1]
			drive(t, term, app.Refresh)
			if b.Unknown || b.Current.Status != order.Filled {
				t.Fatal("failed to reconcile exact client match")
			}
		}
		if p, err := j.pending("first"); err != nil || len(p) > 0 || len(src.placed) != 1 || len(src.canceled) != 0 {
			t.Fatal("unresolved journal or repeated write")
		}
	}
}

func TestBookCancellationLostReply(t *testing.T) {
	src, j := sampleTrader(), journal(t.TempDir())
	src.cancelErr = finam.ErrOrderUnknown
	src.rows = []order.State{src.current}
	term := bookDevice(t, src, j)
	drive(t, term, app.OrdersKey)
	drive(t, term, app.Accept)
	drive(t, term, app.Accept, app.ReleaseAccept)
	confirm(t, term)
	drive(t, term, app.Refresh)
	if !term.model.Book.Unknown {
		t.Fatal("active state cannot prove a cancel was rejected")
	}
	drive(t, term, app.Back)
	if len(term.model.Book.Rows) != 1 || !term.model.Book.Rows[0].Uncertain {
		t.Fatal("unresolved cancellation should override the matching row")
	}
	src.current.Status = order.Filled
	drive(t, term, app.Accept)
	if term.model.Book.Unknown || term.model.Book.Current.Status != order.Filled || len(src.canceled) != 1 {
		t.Fatal("fill racing cancellation was not shown")
	}
}

func TestBookCancelReturnsToOriginalPage(t *testing.T) {
	src := sampleTrader()
	src.rows = []order.State{src.current}
	term := bookDevice(t, src, testJournal(t))
	m := &term.model
	m.Portfolio = src.portfolio()
	drive(t, term, app.Prev)
	if m.Page != app.Cash {
		t.Fatal("cash page did not open")
	}
	drive(t, term, app.OrdersKey)
	drive(t, term, app.Accept, app.ReleaseAccept)
	drive(t, term, app.Accept, app.ReleaseAccept)
	confirm(t, term)
	if len(src.canceled) != 1 || m.Book.Current.Status != order.Canceled {
		t.Fatal("cancel failed")
	}
	drive(t, term, app.Back)
	drive(t, term, app.Back)
	if m.Book.Mode != 0 || m.Page != app.Cash {
		t.Fatal("lost original screen after cancellation")
	}
}

func TestBookConflictingValidityKeepsPendingIntent(t *testing.T) {
	for _, tc := range []struct {
		name         string
		stop, legacy bool
	}{
		{"day order", false, false},
		{"stop expiry", true, false},
		{"old journal day order", false, true},
		{"old journal stop expiry", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, j := sampleTrader(), testJournal(t)
			cmd, err := commandFor(reviewTicket(t, src), "first")
			if err != nil {
				t.Fatal(err)
			}
			if tc.stop {
				cmd.Kind, cmd.StopPrice, cmd.Condition = order.StopLimit, "23", order.LastUp
			}
			s := intent(cmd, time.Now().UTC())
			if s.Validity != order.DayValidity(cmd.Kind) {
				t.Fatal("intent missing validity")
			}
			if tc.legacy {
				s.Validity = order.Validity{}
			}
			if err := j.record(s); err != nil {
				t.Fatal(err)
			}
			p := journalEntries(t, j, "first", 1)[0]
			if p.Validity != s.Validity {
				t.Fatal("journal lost validity")
			}
			r := s
			r.ID, r.Status, r.Validity = "broker", order.StatusNew, order.DayValidity(cmd.Kind)
			if tc.stop {
				r.ValidBefore = 2
			} else {
				r.TimeInForce = 2
			}
			src.rows = []order.State{r}
			if got := readList(t.Context(), src, j, "first"); got.failed || len(got.rows) != 2 || !got.rows[1].Uncertain {
				t.Fatal("conflicting validity reconciled through order list")
			}
			if !readDetail(t.Context(), src, j, "first", p).failed {
				t.Fatal("conflicting validity reconciled through order details")
			}
			journalEntries(t, j, "first", 1)
			src.rows[0].Validity = order.DayValidity(cmd.Kind)
			if got := readList(t.Context(), src, j, "first"); got.failed || len(got.rows) != 1 || got.rows[0].Uncertain {
				t.Fatal("matching day order did not reconcile")
			}
			journalEntries(t, j, "first", 0)
		})
	}
}
