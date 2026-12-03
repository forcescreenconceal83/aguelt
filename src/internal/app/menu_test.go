// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"testing"
	"time"
)

func TestMenuNavigationAndShortcuts(t *testing.T) {
	m := ticketModel()
	m.Page = Holdings
	press(t, &m, Help, None, Holdings)
	press(t, &m, Up, None, Holdings)
	if !m.Menu.Open || m.Menu.Item != NavCash {
		t.Fatal("menu did not wrap")
	}
	press(t, &m, Accept, None, Cash)
	press(t, &m, Help, None, Cash)
	press(t, &m, Up, None, Cash)
	press(t, &m, Accept, FetchAnalysis, Analytics)
	press(t, &m, Help, None, Analytics)
	press(t, &m, Left, None, Analytics)
	press(t, &m, Accept, FetchBook, Analytics)
	if m.Book.Mode != OrderList || m.Menu.Open {
		t.Fatal("order overlay not opened")
	}
	press(t, &m, Back, None, Analytics)
	press(t, &m, Help, None, Analytics)
	press(t, &m, Up, None, Analytics)
	press(t, &m, Left, None, Analytics)
	press(t, &m, Accept, FetchMarket, Market)
	if m.Market.Tab != 1 || !m.Market.Loading || m.Analysis.Loading {
		t.Fatal("favorites did not replace analysis")
	}
	press(t, &m, Help, None, Market)
	press(t, &m, Right, None, Market)
	press(t, &m, Accept, None, Holdings)
	press(t, &m, Help, None, Holdings)
	press(t, &m, ActionY, OpenAccount, Holdings)
	if !m.Busy || m.Menu.Open {
		t.Fatal("refresh shortcut lost")
	}
}

func TestMenuDepthFromMarketAndPortfolio(t *testing.T) {
	m := ticketModel()
	m.Page = Holdings
	first := m.Selected()
	press(t, &m, Help, None, Holdings)
	press(t, &m, Down, None, Holdings)
	press(t, &m, Right, None, Holdings)
	if m.MenuSymbol() != first {
		t.Fatal("wrong selected holding")
	}
	press(t, &m, Accept, None, Instrument)
	if !m.Depth.Active || m.Menu.Open || m.Selected() != first {
		t.Fatal("wrong holding book")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Back, None, Holdings)
	w := openTestMarket(t, &m)
	press(t, &m, Down, None, Market)
	want := w.selected().Symbol
	press(t, &m, Help, None, Market)
	press(t, &m, Down, None, Market)
	if m.MenuSymbol() != want || want == first {
		t.Fatal("market menu targeted a holding")
	}
	press(t, &m, Accept, None, Instrument)
	if !m.Depth.Active || !m.MarketCard() || m.Selected() != want {
		t.Fatal("wrong market book")
	}
	press(t, &m, Help, None, Instrument)
	press(t, &m, Toggle, None, Instrument)
	if !m.Help || m.Ticket.Active() {
		t.Fatal("menu X leaked into a ticket")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Left, None, Instrument)
	press(t, &m, Back, None, Market)
	if w.Index != 1 {
		t.Fatal("lost market selection")
	}
	press(t, &m, Back, None, Holdings)
	if m.Selected() != first {
		t.Fatal("lost holding selection")
	}
	press(t, &m, Help, None, Holdings)
	press(t, &m, Up, None, Holdings)
	press(t, &m, Left, None, Holdings)
	press(t, &m, Accept, LeaveAccount, Accounts)
	if m.Depth.Active || m.Menu.Open || m.Selected() != "" || m.Market.Catalog != nil {
		t.Fatal("leaked account state")
	}
}

func TestMenuDepthWithoutHoldingAndModalIsolation(t *testing.T) {
	m := Model{Page: Holdings}
	w := openTestMarket(t, &m)
	press(t, &m, Back, None, Holdings)
	press(t, &m, Help, None, Holdings)
	press(t, &m, Right, None, Holdings)
	press(t, &m, Down, None, Holdings)
	press(t, &m, Accept, None, Market)
	if !w.PickDepth {
		t.Fatal("missing instrument picker")
	}
	press(t, &m, Accept, None, Instrument)
	if w.PickDepth || !m.Depth.Active || m.Selected() == "" {
		t.Fatal("picker did not open the selected book")
	}
	m = ticketModel()
	press(t, &m, Toggle, FetchOrder, Instrument)
	press(t, &m, Help, None, Instrument)
	if !m.Help || m.Menu.Open {
		t.Fatal("menu over draft")
	}
	press(t, &m, Back, None, Instrument)
	m.Ticket.Stage = ReviewOrder
	now := time.Now()
	m.HandleAt(Right, now)
	m.HandleAt(Accept, now)
	m.HandleAt(Help, now)
	if m.Hold.Armed || m.Menu.Open || !m.Help {
		t.Fatal("confirmation not disarmed")
	}
}
