package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

func testDepth() domain.Depth {
	return domain.Depth{Symbol: "ABC@MISX",
		Bids: []domain.DepthLevel{{Price: "42.15", Size: "13"}, {Price: "42.10", Size: "1200"}},
		Asks: []domain.DepthLevel{{Price: "42.20", Size: "21"}, {Price: "42.25", Size: "30"}},
	}
}

func TestDepthAnchorsPriceAndSide(t *testing.T) {
	m := ticketModel()
	now := time.Now()
	press(t, &m, Down, None, Instrument)
	d := &m.Depth
	d.SetData(testDepth(), now, true)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Up, None, Instrument)
	if d.Focus != -2 {
		t.Fatal("did not cross spread")
	}
	data := testDepth()
	data.Asks = []domain.DepthLevel{{Price: "42.16", Size: "20"}, {Price: "42.20", Size: "58"}, {Price: "42.2500", Size: "8"}}
	d.SetData(data, now, true)
	if d.Focus != -3 {
		t.Fatal("selection followed rank instead of price")
	}
	data.Asks = nil
	data.Bids = []domain.DepthLevel{{Price: "42.25", Size: "50"}}
	d.SetData(data, now, true)
	d.SetData(testDepth(), now, true)
	if d.Focus != 0 || d.Notice == "" {
		t.Fatal("missing level must disarm selection")
	}
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, ActionY, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	if d.Focus != 1 || d.Notice != "" {
		t.Fatal("did not recenter")
	}
	press(t, &m, Back, None, Instrument)
	if d.Active || d.Data.Symbol != "" || m.Period != 1 {
		t.Fatal("depth changed chart or leaked quotes")
	}
}

func TestDepthFreezesOnlyTheLimit(t *testing.T) {
	for key, side := range map[Key]order.Side{Toggle: order.Buy, ActionY: order.Sell} {
		m := ticketModel()
		now := time.Now()
		press(t, &m, Down, None, Instrument)
		m.Depth.SetData(testDepth(), now, true)
		press(t, &m, Down, None, Instrument)
		press(t, &m, key, FetchOrder, Instrument)
		if !m.Ticket.Loading() || m.Hold.Armed {
			t.Fatal("unexpected confirmation")
		}
		m.Ticket.Block("temporary error")
		press(t, &m, Toggle, FetchOrder, Instrument)
		m.Depth = Depth{Active: true}
		m.Ticket.SetSnapshot(m.Current(), order.Funds{}, now)
		d := m.Ticket.Draft
		if m.Ticket.Stage != EditOrder || d.Kind != order.Limit || d.Side != side || d.LimitPrice != "42.10" || d.Lots != 1 || m.Ticket.UseMargin {
			t.Fatalf("changed selected terms: %+v", d)
		}
		press(t, &m, Back, None, Instrument)
		press(t, &m, key, None, Instrument)
		if !m.Depth.Active || m.Ticket.Active() {
			t.Fatal("reused old depth while refreshing")
		}
	}
}

func TestDepthCannotBypassAccessOrFreshness(t *testing.T) {
	now := time.Now()
	for name, change := range map[string]func(*Model){
		"stale":        func(m *Model) { m.Depth.Updated = now.Add(-16 * time.Second) },
		"clock jumped": func(m *Model) { m.Depth.Updated = now.Add(time.Minute) },
		"wrong venue":  func(m *Model) { m.Depth.Data.Symbol = "ABC@OTHER" },
		"read only":    func(m *Model) { m.ViewOnly = true },
		"not approved": func(m *Model) { m.Portfolio.Rows[0].Params.Longable = nil },
		"denied":       func(m *Model) { m.Portfolio.Rows[0].Params.IsTradable = new(false) },
		"empty":        func(m *Model) { m.Depth.SetData(domain.Depth{Symbol: m.Selected()}, now, true) },
		"offline":      func(m *Model) { m.Depth.SetProblem("offline") },
	} {
		t.Run(name, func(t *testing.T) {
			m := ticketModel()
			m.Depth.Active = true
			m.Depth.SetData(testDepth(), now, true)
			change(&m)
			if m.HandleAt(Toggle, now) != None || m.Ticket.Active() {
				t.Fatal("opened unsafe order")
			}
		})
	}
	m := ticketModel()
	m.Depth.Active = true
	m.Depth.SetData(testDepth(), now, true)
	m.Portfolio.Rows[0].Position.Quantity = nil
	press(t, &m, ActionY, None, Instrument)
	m.Depth.Data.Bids[0].Price = "42.13"
	press(t, &m, Toggle, FetchOrder, Instrument)
	m.Ticket.SetSnapshot(m.Current(), order.Funds{}, now)
	if m.Ticket.Stage != OrderBlocked {
		t.Fatal("silently rounded or replaced an invalid limit")
	}
}
