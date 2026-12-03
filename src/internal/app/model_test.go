// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func samplePortfolio(symbols ...string) portfolio.Portfolio {
	out := portfolio.Portfolio{
		Equity: new(domain.Decimal("100")), UnrealizedProfit: new(domain.Decimal("-2")),
		Cash: []domain.Money{{Currency: "RUB", Units: 12}, {Currency: "USD", Units: 3}},
	}
	for _, symbol := range symbols {
		out.Rows = append(out.Rows, portfolio.Row{Position: domain.Position{Symbol: symbol}})
	}
	return out
}

func press(t *testing.T, m *Model, key Key, want Effect, page Page) {
	t.Helper()
	if got := m.Handle(key); got != want || m.Page != page {
		t.Fatalf("key %d produced effect %d, page %d, want effect %d, page %d", key, got, m.Page, want, page)
	}
}

func TestWelcomeAndAccountSelection(t *testing.T) {
	m := Model{Error: "previous error"}
	press(t, &m, Accept, Login, Welcome)
	if !m.Busy || m.Error != "" {
		t.Fatal("login did not clear the previous error")
	}
	press(t, &m, Accept, None, Welcome)
	press(t, &m, Refresh, None, Welcome)
	press(t, &m, Back, Logout, Welcome)
	if m.Busy {
		t.Fatal("login cancellation did not release input")
	}
	press(t, &m, Refresh, Login, Welcome)
	m.Busy = false
	m.ConfirmFull = true
	press(t, &m, Refresh, None, Welcome)
	if m.Busy || !m.ConfirmFull {
		t.Fatal("refresh must not confirm full-key login")
	}
	press(t, &m, Accept, ConfirmSession, Welcome)
	if m.ConfirmFull || m.Busy {
		t.Fatal("confirmation must reuse the authenticated session")
	}
	m.ConfirmFull = true
	press(t, &m, Back, None, Welcome)
	press(t, &m, Right, None, Welcome)
	press(t, &m, Accept, Logout, Welcome)
	if m.ConfirmFull {
		t.Fatal("kept full-key confirmation after cancel")
	}
	press(t, &m, Back, Quit, Welcome)

	m = Model{Page: Accounts}
	press(t, &m, Next, None, Accounts)
	press(t, &m, Accept, None, Accounts)
	m.Accounts = []AccountCard{{Number: "first"}, {Number: "second"}}
	press(t, &m, Refresh, UpdateAccounts, Accounts)
	for _, pair := range [][2]Key{{Prev, Next}, {Left, Right}, {Up, Down}} {
		press(t, &m, pair[0], None, Accounts)
		if m.Account != 0 {
			t.Fatal("account underflow")
		}
		press(t, &m, pair[1], None, Accounts)
		press(t, &m, pair[1], None, Accounts)
		if m.Account != 1 {
			t.Fatal("account selection did not stop at last account")
		}
	}
	press(t, &m, Accept, OpenAccount, Holdings)
	if !m.Busy || m.Account != 1 {
		t.Fatal("wrong account requested")
	}
	press(t, &m, Accept, None, Holdings)
	press(t, &m, Refresh, None, Holdings)
	press(t, &m, Back, LeaveAccount, Accounts)
	if m.Busy {
		t.Fatal("could not cancel pending load")
	}
	press(t, &m, Back, None, Accounts)
	press(t, &m, Right, None, Accounts)
	press(t, &m, Accept, Logout, Welcome)
	if !reflect.DeepEqual(m, Model{}) {
		t.Fatal("logout retained session state")
	}
}

func TestLogoutRequiresExplicitSelection(t *testing.T) {
	for _, page := range []Page{Accounts, Welcome} {
		initial := Model{
			Page: page, ConfirmFull: page == Welcome, Account: 1,
			Accounts: []AccountCard{{Number: "first"}, {Number: "second"}},
		}
		m := initial
		for _, cancel := range [][]Key{{Back}, {Accept}, {Right, Back}, {Right, Left, Accept}} {
			press(t, &m, Back, None, page)
			if !m.ConfirmLogout || m.ExitChoice != 0 {
				t.Fatal("logout prompt must default to staying signed in")
			}
			for _, k := range []Key{Help, Up, Down, Prev, Next, Refresh, Toggle} {
				press(t, &m, k, None, page)
			}
			if !m.ConfirmLogout || m.ExitChoice != 0 || m.Help || m.Account != initial.Account {
				t.Fatal("logout prompt leaked input")
			}
			for _, k := range cancel {
				press(t, &m, k, None, page)
			}
			if !reflect.DeepEqual(m, initial) {
				t.Fatalf("canceling logout with %v changed the session on page %d", cancel, page)
			}
		}
		press(t, &m, Back, None, page)
		press(t, &m, Close, Quit, page)
	}
}

func TestHoldingSelectionPagingAndChart(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("a", "b", "c", "d", "e", "f", "g", "h", "i")}
	for _, step := range []struct {
		key    Key
		symbol string
		offset int
	}{
		{Up, "a", 0}, {Right, "e", 1}, {Down, "f", 2}, {Right, "i", 5},
		{Down, "i", 5}, {Left, "e", 4}, {Up, "d", 3}, {Left, "a", 0}, {Down, "b", 0},
	} {
		press(t, &m, step.key, None, Holdings)
		if m.Selected() != step.symbol || m.Offset != step.offset {
			t.Fatalf("selected %q, offset %d, want %q at offset %d", m.Selected(), m.Offset, step.symbol, step.offset)
		}
	}
	press(t, &m, Toggle, None, Holdings)
	if !m.Total {
		t.Fatal("missing total PnL toggle")
	}
	press(t, &m, Accept, None, Instrument)
	if m.Selected() != "b" || Periods[m.Period] != "M5" {
		t.Fatal("unexpected initial chart")
	}
	for _, step := range []struct {
		key    Key
		period string
	}{
		{Right, "H1"}, {Right, "D"}, {Right, "M5"}, {Left, "D"}, {Left, "H1"},
	} {
		press(t, &m, step.key, None, Instrument)
		if m.Depth.Active || Periods[m.Period] != step.period {
			t.Fatalf("expected period %s", step.period)
		}
	}
	press(t, &m, Down, None, Instrument)
	if !m.Depth.Active || Periods[m.Period] != "H1" {
		t.Fatal("down must open depth without changing the chart period")
	}
	press(t, &m, Back, None, Instrument)
	if m.Depth.Active || Periods[m.Period] != "H1" {
		t.Fatal("back from depth must restore the same chart period")
	}
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	if !m.Line || !m.Enlarged {
		t.Fatal("chart controls did not toggle")
	}
	press(t, &m, Back, None, Instrument)
	if m.Enlarged {
		t.Fatal("back left chart enlarged")
	}
	press(t, &m, Back, None, Holdings)
	if m.Selected() != "b" || !m.Total {
		t.Fatal("lost row focus or PnL preference")
	}
	press(t, &m, Accept, None, Instrument)
	if m.Period != 0 {
		t.Fatal("reopened chart did not return to first period")
	}
}

func TestCashAndEmptyPortfolio(t *testing.T) {
	m := Model{Page: Holdings}
	for _, key := range []Key{Up, Down, Right, Left, Accept} {
		press(t, &m, key, None, Holdings)
		if m.Index != 0 || m.Offset != 0 || m.Selected() != "" {
			t.Fatal("empty list has a selection")
		}
	}
	press(t, &m, Prev, None, Cash)
	press(t, &m, Down, None, Cash)
	if m.CashIndex != 0 {
		t.Fatal("empty cash list has a selection")
	}
	m.SetPortfolio(samplePortfolio("a"))
	press(t, &m, Down, None, Cash)
	press(t, &m, Down, None, Cash)
	if m.CashIndex != 1 {
		t.Fatal("cash index out of bounds")
	}
	press(t, &m, Up, None, Cash)
	if m.CashIndex != 0 {
		t.Fatal("did not move to previous currency")
	}
	press(t, &m, Next, None, Holdings)
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Next, None, Cash)
	if m.Enlarged {
		t.Fatal("cash inherited enlarged chart")
	}
	press(t, &m, Back, None, Holdings)
}

func TestHelpBlocksNavigationAndEffects(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("a", "b")}
	for _, dismiss := range []Key{Help, Back, Accept} {
		press(t, &m, Help, None, Holdings)
		press(t, &m, Toggle, None, Holdings)
		for _, blocked := range []Key{Next, Down, Toggle, Refresh} {
			press(t, &m, blocked, None, Holdings)
		}
		if !m.Help || m.Index != 0 || m.Total {
			t.Fatal("help overlay leaked input")
		}
		press(t, &m, dismiss, None, Holdings)
		if m.Help {
			t.Fatal("help did not close")
		}
	}
	press(t, &m, Help, None, Holdings)
	press(t, &m, Close, Quit, Holdings)
}

func TestAccountBoundStateCleared(t *testing.T) {
	for _, tc := range []struct {
		page   Page
		key    Key
		effect Effect
		target Page
	}{
		{Holdings, Back, LeaveAccount, Accounts},
		{Holdings, Refresh, OpenAccount, Holdings},
		{Cash, Refresh, OpenAccount, Holdings},
		{Instrument, Refresh, OpenAccount, Holdings},
	} {
		m := Model{
			Page: tc.page, Account: 1, Accounts: []AccountCard{{Number: "first"}, {Number: "second"}},
			Portfolio: samplePortfolio("a", "b", "c", "d", "e"), Updated: time.Now(),
			AccountOffline: true, QuotesOffline: true, Error: "test",
			Index: 4, Offset: 1, CashIndex: 1, Period: 1, Enlarged: true, Total: true, Line: true,
			History: map[Series]History{{"e", "H1"}: {Bars: []domain.Candle{{Close: new(domain.Decimal("123"))}}}},
		}
		press(t, &m, tc.key, tc.effect, tc.target)
		want := Model{
			Page: tc.target, Account: 1, Accounts: []AccountCard{{Number: "first"}, {Number: "second"}},
			Busy: tc.effect == OpenAccount, History: make(map[Series]History),
		}
		if !reflect.DeepEqual(m, want) {
			t.Fatalf("page %d, key %d: account state retained or session lost", tc.page, tc.key)
		}
	}
}

func TestSetPortfolioKeepsChartBySymbol(t *testing.T) {
	m := Model{Page: Instrument, Portfolio: samplePortfolio("a@X", "a@Y"), Index: 1, Period: 1, Enlarged: true}
	m.SetPortfolio(samplePortfolio("a@X", "b", "c", "d", "e", "a@Y"))
	if m.Selected() != "a@Y" || m.Offset != 2 || m.Page != Instrument || !m.Enlarged || m.Period != 1 {
		t.Fatal("selected instrument moved but chart state was lost")
	}
	m.CashIndex = 1
	next := samplePortfolio("a@X", "c")
	next.Cash = next.Cash[:1]
	m.SetPortfolio(next)
	if m.Page != Holdings || m.Enlarged || m.Selected() != "c" || m.Offset != 0 || m.CashIndex != 0 {
		t.Fatal("lost instrument should return to a clamped list")
	}
	m.SetPortfolio(portfolio.Portfolio{})
	if m.Selected() != "" || m.Index != 0 || m.Offset != 0 {
		t.Fatal("empty portfolio retained old selection")
	}
}
