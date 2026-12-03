// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func TestStopTicketFieldsAndPrices(t *testing.T) {
	m := ticketModel()
	f := &m.Ticket
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(m.Portfolio.Rows[0], order.Funds{Cash: new(domain.Decimal("5000"))}, time.Unix(401, 0))
	keys := func(ks ...Key) {
		t.Helper()
		for _, k := range ks {
			press(t, &m, k, None, Instrument)
		}
	}
	check := func(kind order.Kind, limit, stop domain.Decimal, cond order.Condition) {
		t.Helper()
		want := order.Draft{Symbol: m.Selected(), Side: order.Buy, Kind: kind, Lots: 2,
			LimitPrice: limit, StopPrice: stop, Condition: cond}
		if f.Stage != EditOrder || f.Draft != want || f.CheckStop || f.CheckPrice || f.CheckCondition || f.CheckMargin {
			t.Fatalf("got %+v, want %+v with focus on quantity", f.Draft, want)
		}
		if _, err := f.Preview(); err != nil {
			t.Fatal(err)
		}
	}
	keys(Right, Next)
	check(order.Market, "", "", 0)
	keys(Next)
	check(order.Stop, "", "42.20", order.LastUp)
	keys(Down, Accept)
	if !f.CheckCondition || f.Draft.Condition != order.LastDown || f.Stage != EditOrder {
		t.Fatal("condition should toggle without opening the digits editor")
	}
	keys(Down, Left)
	if !f.CheckStop || f.Draft.StopPrice != "42.15" || f.Step() != "0.05" {
		t.Fatal("wrong stop tick")
	}
	keys(Accept, Up, Accept)
	if f.Stage != EditDigits || f.Message == "" || f.Draft.StopPrice != "42.15" {
		t.Fatal("off-grid activation price committed")
	}
	keys(Back, Next)
	check(order.StopLimit, "42.20", "42.15", order.LastDown)
	keys(Up, Up, Right, Up, Left)
	if f.Draft.LimitPrice != "42.25" || f.Draft.StopPrice != "42.1" {
		t.Fatal("stop and execution prices should change independently")
	}
	keys(Next)
	check(order.Limit, "42.25", "", 0)
	keys(Prev)
	check(order.StopLimit, "42.25", "42.1", order.LastDown)
	keys(Prev)
	check(order.Stop, "", "42.1", order.LastDown)
	keys(Prev)
	check(order.Market, "", "", 0)
	keys(Prev)
	check(order.Limit, "42.25", "", 0)
	keys(Back)
	press(t, &m, ActionY, FetchOrder, Instrument)
	f.SetSnapshot(m.Portfolio.Rows[0], order.Funds{}, time.Unix(402, 0))
	keys(Prev)
	if f.Draft.Condition != order.LastDown || f.Draft.StopPrice != "42.15" || f.Draft.LimitPrice != "42.15" || f.Draft.Lots != 1 {
		t.Fatal("new sell ticket retained previous buy fields")
	}
}

func TestBookFilterSortSelectionAndDetail(t *testing.T) {
	now := time.Unix(600, 0)
	active := order.State{ID: "active", Status: order.StatusNew, At: now.Add(-time.Minute)}
	partial := order.State{ID: "partial", Status: order.Partial, At: now}
	done := order.State{ID: "done", Status: order.Filled, At: now.Add(time.Second)}
	unknown := order.State{ClientID: "intent", Uncertain: true, At: now.Add(-time.Hour)}
	states := []order.State{active, done, partial, unknown}
	m := Model{Page: Holdings}
	press(t, &m, OrdersKey, FetchBook, Holdings)
	b := &m.Book
	b.Loading, b.Message = true, "previous problem"
	b.List(states, now)
	if b.All || b.Mode != OrderList || b.Loading || b.Message != "" || b.Updated != now ||
		!slices.Equal(b.Rows, []order.State{unknown, partial, active}) || states[0] != active {
		t.Fatal("wrong active filter, priority, sort or load state")
	}
	// Match a local intent by client ID when a broker ID first appears.
	resolved := order.State{ID: "ack", ClientID: unknown.ClientID, Status: order.StatusNew, At: unknown.At}
	b.List([]order.State{resolved, active, partial}, now)
	if b.Index != 2 || b.Rows[b.Index] != resolved {
		t.Fatal("lost selected local intent")
	}
	press(t, &m, Up, None, Holdings)
	b.List([]order.State{resolved, active}, now)
	if b.Index != 0 || b.Rows[0] != active {
		t.Fatal("lost selected order after refresh")
	}
	press(t, &m, Next, FetchBook, Holdings)
	b.List(states, now)
	if !b.All || !slices.Equal(b.Rows, []order.State{unknown, done, partial, active}) {
		t.Fatal("all filter omitted completed orders")
	}
	press(t, &m, Right, None, Holdings)
	press(t, &m, Accept, FetchBook, Holdings)
	if b.Mode != OrderDetail || b.Current != active {
		t.Fatal("opened wrong order")
	}
	press(t, &m, Refresh, FetchBook, Holdings)
	press(t, &m, Back, FetchBook, Holdings)
	if b.Mode != OrderList || !b.All {
		t.Fatal("lost list filter on return")
	}
	press(t, &m, Prev, FetchBook, Holdings)
	b.List(nil, now)
	press(t, &m, Accept, None, Holdings)
	if b.Index != 0 || b.Mode != OrderList || b.All {
		t.Fatal("empty list should have no selectable order")
	}
	press(t, &m, OrdersKey, None, Holdings)
	if b.Mode != 0 {
		t.Fatal("order overlay remained open")
	}
}

func TestBookCancellationAndUnknownResult(t *testing.T) {
	m := Model{Page: Holdings}
	b := &m.Book
	s := order.State{AccountID: "test", ID: "parent", Symbol: "TEST@EX", Kind: order.Limit, Side: order.Buy,
		Status: order.Partial, Quantity: "20", Executed: "10", Remaining: "10"}
	b.Show(s)
	b.Loading = true
	press(t, &m, Accept, None, Holdings)
	if b.Mode != OrderDetail {
		t.Fatal("cancel allowed during detail refresh")
	}
	b.Loading = false
	press(t, &m, Accept, None, Holdings)
	if b.Mode != ReviewCancel || b.Current != s || m.Hold.Armed {
		t.Fatal("cancellation must review the selected remainder with a safe default")
	}
	press(t, &m, Accept, FetchBook, Holdings)
	if b.Mode != OrderDetail {
		t.Fatal("default action should return to details")
	}
	s.Status = order.PendingCancel
	b.Show(s)
	press(t, &m, Accept, None, Holdings)
	if b.Mode != OrderDetail {
		t.Fatal("cancellation attempted twice")
	}
	s.TriggeredID = "child"
	b.Show(s)
	press(t, &m, Toggle, FetchBook, Holdings)
	if b.Current.ID != "child" || b.Current.AccountID != s.AccountID || b.Current.CanCancel() {
		t.Fatal("followed the wrong triggered order or reused parent data")
	}
	s.Uncertain = true
	b.Show(s)
	press(t, &m, Accept, None, Holdings)
	if !b.Unknown || b.Message == "" || b.Mode != OrderDetail {
		t.Fatal("uncertain order treated as settled")
	}
	press(t, &m, Toggle, None, Holdings)
	if b.Mode != ReviewResolve || m.Hold.Armed {
		t.Fatal("uncertain result must require explicit resolution")
	}
	press(t, &m, Back, FetchBook, Holdings)
	for _, mode := range []BookMode{Placing, Cancelling} {
		b.Mode = mode
		for _, k := range []Key{Back, Help, Accept, Refresh, Toggle, OrdersKey, Right} {
			press(t, &m, k, None, Holdings)
			if b.Mode != mode || m.Help || m.Hold.Armed {
				t.Fatal("input leaked during an outstanding write")
			}
		}
	}
}

func TestReviewHoldRequiresNewPressAndOneContinuousSecond(t *testing.T) {
	start := time.Unix(800, 0)
	for _, tc := range []struct {
		name   string
		mode   BookMode
		effect Effect
	}{
		{"place", 0, PlaceTrade}, {"cancel", ReviewCancel, CancelTrade}, {"resolve", ReviewResolve, ResolveTrade},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{Page: Instrument, Book: Book{Mode: tc.mode}}
			if tc.mode == 0 {
				m.Ticket.Stage = ReviewOrder
				m.Ticket.Draft.Kind = order.Limit
			}
			if m.Hold.Armed || m.HandleAt(Right, start) != None || !m.Hold.Armed {
				t.Fatal("unsafe default action")
			}
			if m.AdvanceHold(start.Add(2*time.Second)) != None {
				t.Fatal("selecting confirmation started a hold")
			}
			down := start.Add(3 * time.Second)
			if m.HandleAt(Accept, down) != None ||
				m.AdvanceHold(down.Add(500*time.Millisecond)) != None || m.Hold.Progress != 50 ||
				m.AdvanceHold(down.Add(999*time.Millisecond)) != None {
				t.Fatal("hold triggered too soon")
			}
			// A release in the very frame that reaches 100% wins over the timer.
			at := down.Add(time.Second)
			if m.HandleAt(ReleaseAccept, at) != None || m.AdvanceHold(at) != None || m.Hold.Progress != 0 {
				t.Fatal("release at threshold still dispatched")
			}
			m.HandleAt(Right, at)
			m.HandleAt(Accept, at)
			if m.AdvanceHold(at.Add(500*time.Millisecond)) != None || m.Hold.Progress != 50 {
				t.Fatal("new press inherited previous progress")
			}
			if got := m.AdvanceHold(at.Add(time.Second)); got != tc.effect {
				t.Fatalf("got %d, want %d", got, tc.effect)
			}
			if m.Hold != (Hold{}) || m.AdvanceHold(at.Add(1100*time.Millisecond)) != None {
				t.Fatal("hold dispatched twice")
			}
		})
	}
}

func TestInterruptedHoldNeverDispatches(t *testing.T) {
	start := time.Unix(900, 0)
	at := start.Add(400 * time.Millisecond)
	for name, interrupt := range map[string]func(*Model){
		"focus lost":    func(m *Model) { m.HandleAt(CancelHold, at) },
		"back":          func(m *Model) { m.HandleAt(Back, at) },
		"edit":          func(m *Model) { m.HandleAt(Left, at) },
		"help":          func(m *Model) { m.HandleAt(Help, at) },
		"closed":        func(m *Model) { m.HandleAt(Close, at) },
		"position lost": func(m *Model) { m.SetPortfolio(samplePortfolio("OTHER@EX")) },
		"session reset": func(m *Model) { m.Clear() },
		"lost review":   func(m *Model) { m.Ticket.Stage = EditOrder },
	} {
		t.Run(name, func(t *testing.T) {
			m := ticketModel()
			m.Ticket.Stage = ReviewOrder
			m.HandleAt(Right, start)
			m.HandleAt(Accept, start)
			if m.AdvanceHold(at) != None || m.Hold.Progress != 40 {
				t.Fatal("hold did not start")
			}
			interrupt(&m)
			if m.AdvanceHold(start.Add(800*time.Millisecond)) != None || m.AdvanceHold(start.Add(time.Second)) != None || m.Hold != (Hold{}) {
				t.Fatal("interruption left a pending confirmation")
			}
		})
	}
}

func TestHoldResetsOnClockDiscontinuity(t *testing.T) {
	start := time.Unix(900, 0)
	for _, gap := range []time.Duration{-time.Millisecond, 501 * time.Millisecond, time.Minute} {
		m := Model{Page: Holdings, Book: Book{Mode: ReviewCancel}}
		m.HandleAt(Right, start)
		m.HandleAt(Accept, start)
		at := start.Add(500 * time.Millisecond)
		if m.AdvanceHold(at) != None || m.Hold.Progress != 50 {
			t.Fatal("hold did not start")
		}
		if m.AdvanceHold(at.Add(gap)) != None || m.Hold != (Hold{}) {
			t.Fatalf("hold survived clock gap %v", gap)
		}
	}
}
