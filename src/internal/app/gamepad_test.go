package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func TestGamepadDraftButtons(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name  string
		depth bool
		key   Key
		side  order.Side
	}{
		{"chart Y", false, ActionY, order.Buy},
		{"chart A", false, Accept, order.Sell},
		{"depth Y", true, ActionY, order.Buy},
		{"depth A", true, Accept, order.Sell},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, pad := ticketModel(), Gamepad{}
			if tc.depth {
				m.HandleAt(pad.Key(&m, Down, now), now)
				m.Depth.SetData(testDepth(), now, true)
				m.HandleAt(pad.Key(&m, Down, now), now)
			}
			effect := m.HandleAt(pad.Key(&m, tc.key, now), now)
			if effect != FetchOrder || m.Ticket.Stage != LoadingOrder || m.Ticket.Draft.Side != tc.side || m.Hold.Armed {
				t.Fatal("expected only a draft for the selected side")
			}
			if tc.depth && m.Ticket.DepthPrice != "42.10" {
				t.Fatal("lost selected price")
			}
			for _, k := range []Key{Toggle, ActionY, Accept, ReleaseAccept, CancelHold} {
				if got := pad.Key(&m, k, now); got != k {
					t.Fatalf("changed key %d inside order editor", k)
				}
			}
		})
	}
}

func TestGamepadChartNavigation(t *testing.T) {
	now := time.Now()
	m, pad := ticketModel(), Gamepad{}
	m.Page = Holdings
	key := func(k Key) Effect {
		return m.HandleAt(pad.Key(&m, k, now), now)
	}
	key(Accept)
	key(ReleaseAccept)
	now = now.Add(100 * time.Millisecond)
	if key(Accept) != None || m.Page != Instrument || m.Enlarged || m.Ticket.Active() {
		t.Fatal("double tap on a holding opened a sale or zoomed the chart")
	}
	key(ReleaseAccept)
	key(Right)
	key(Toggle)
	if !m.Enlarged || Periods[m.Period] != "H1" {
		t.Fatal("X must enlarge the chosen period")
	}
	key(Prev)
	key(Left)
	key(Toggle)
	if m.Enlarged || !m.Line || Periods[m.Period] != "M5" {
		t.Fatal("enlarged chart lost L1, period or X")
	}
	key(Down)
	m.Depth.SetData(testDepth(), now, true)
	key(Down)
	key(Toggle)
	if !m.Depth.Active || m.Depth.Focus != 1 || m.Ticket.Active() {
		t.Fatal("X must center the order book")
	}
	key(Help)
	key(Toggle)
	if !m.Help || m.Menu.Open || m.Ticket.Active() {
		t.Fatal("X must still open help inside the menu")
	}
	key(Back)
	key(Back)
	now = now.Add(time.Second)
	if key(Accept) != FetchOrder || m.Ticket.Draft.Side != order.Sell {
		t.Fatal("a separate A press must open a sale")
	}
}
