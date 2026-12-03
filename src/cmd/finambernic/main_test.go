// free signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/ui"
)

func TestConnections(t *testing.T) {
	term := terminal{}
	term.connected(connection{err: finam.ErrAccountDenied})
	if term.model.Error == "" || term.model.ConfirmFull {
		t.Fatal("login error treated as a successful connection")
	}
	term = terminal{}
	term.connected(connection{session: domain.Session{AccountIDs: []string{"private-id-1234", "1"}}})
	if !term.model.ConfirmFull || term.model.Page != app.Welcome || term.previews != nil {
		t.Fatal("expected confirmation before reading accounts")
	}
	if term.model.Handle(app.Accept) != app.ConfirmSession {
		t.Fatal("confirmation should reuse the existing session")
	}
	term.showAccounts()
	if term.model.Page != app.Accounts || len(term.model.Accounts) != 2 || term.model.Accounts[0].Number != "private-id-1234" || term.model.Accounts[1].Number != "КлФ-1" {
		t.Fatal("incorrect account number")
	}
	r, err := ui.New(desktop)
	if err != nil {
		t.Fatal(err)
	}
	term.renderer = r
	term.frame([]app.Key{app.Down, app.Back, app.Back, app.Back, app.Back})
	if term.model.Page != app.Accounts || term.model.Account != 1 || term.model.ConfirmLogout || len(term.current.session.AccountIDs) != 2 {
		t.Fatal("repeated back presses lost the session or account selection")
	}
	term.frame([]app.Key{app.Back})
	term.frame([]app.Key{app.Right})
	term.frame([]app.Key{app.Accept})
	if term.model.Page != app.Welcome || len(term.model.Accounts) != 0 || len(term.current.session.AccountIDs) != 0 {
		t.Fatal("session or account previews retained after confirmed logout")
	}
	term.connected(connection{session: domain.Session{ReadOnly: true, AccountIDs: []string{"test"}}})
	if term.model.Page != app.Accounts || term.model.ConfirmFull {
		t.Fatal("read-only key should go straight to accounts")
	}
}

func TestCancelLogin(t *testing.T) {
	r, err := ui.New(desktop)
	if err != nil {
		t.Fatal(err)
	}
	term := terminal{renderer: r}
	defer term.logout()
	term.frame([]app.Key{app.Accept, app.Back})
	if term.connect != nil || term.model.Busy || term.model.Page != app.Welcome {
		t.Fatal("canceled login still active")
	}
}

// Opt in explicitly on a trusted PC. No account IDs, prices, balances or
// screenshots leave this test. Never run this as part of normal builds.
func TestLiveViews(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_LIVE_KEY_FILE")
	if file == "" {
		t.Skip("live account test disabled")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	conn := login(ctx, file)
	if conn.err != nil {
		t.Fatal(conn.err)
	}
	r, err := ui.New(desktop)
	if err != nil {
		conn.client.Close()
		t.Fatal(err)
	}
	term := terminal{renderer: r}
	conn.broker = readOnlyTestBroker{conn.client}
	term.connected(conn)
	defer term.logout()
	m := &term.model
	if m.ConfirmFull {
		if term.previews != nil {
			t.Fatal("account data requested before confirmation")
		}
		term.frame([]app.Key{app.Accept})
		if term.current.client != conn.client || term.connect != nil {
			t.Fatal("confirmation triggered another login")
		}
	}
	if m.Page != app.Accounts || len(m.Accounts) == 0 {
		t.Fatal("account selection missing")
	}
	for i := range m.Accounts {
		for m.Accounts[i].Loading && ctx.Err() == nil {
			time.Sleep(40 * time.Millisecond)
			term.frame(nil)
		}
		if m.Accounts[i].Equity == nil {
			t.Fatal("missing account preview equity")
		}
	}
	matched := !m.LabelsFailed
	for i, id := range conn.session.AccountIDs {
		err := conn.client.CheckTradeAccess(ctx, id)
		if conn.session.ReadOnly && !errors.Is(err, finam.ErrTradingDenied) || !conn.session.ReadOnly && err != nil {
			t.Fatal("account permission check disagrees with TokenDetails")
		}
		matched = matched && conn.labels[accountKey(id)].Name != "" && m.Accounts[i].Kind != ""
	}
	t.Log("verified trading permissions without sending orders, readonly:", conn.session.ReadOnly)
	t.Log("account picker loaded, local names and types matched all accounts:", matched)
	for i := range m.Accounts {
		if i != 0 {
			term.frame([]app.Key{app.Down})
		}
		term.frame([]app.Key{app.Accept})
		if m.Account != i || m.Page != app.Holdings {
			t.Fatal("selected wrong account")
		}
		await := func(condition func() bool) {
			t.Helper()
			deadline := time.Now().Add(75 * time.Second)
			for !condition() {
				if m.Error != "" || ctx.Err() != nil || time.Now().After(deadline) {
					t.Fatalf("incomplete view: error=%t, offline=%t, quotes interrupted=%t", m.Error != "", m.AccountOffline, m.QuotesOffline)
				}
				time.Sleep(40 * time.Millisecond)
				term.frame(nil)
			}
		}
		await(func() bool { return !m.Busy })
		if m.Error != "" {
			t.Fatal("account load failed")
		}
		if len(m.Portfolio.Rows) > 0 {
			await(func() bool {
				for _, row := range m.Portfolio.Rows[:min(app.PageSize, len(m.Portfolio.Rows))] {
					if _, ok := m.History[app.Series{Symbol: row.Position.Symbol, Period: "M5"}]; !ok {
						return false
					}
					if row.Asset.Symbol == "" || row.Params.Symbol == "" {
						return false
					}
				}
				return true
			})
			for _, row := range m.Portfolio.Rows[:min(app.PageSize, len(m.Portfolio.Rows))] {
				if row.Params.AccountID != conn.session.AccountIDs[i] {
					t.Fatal("mismatched account metadata")
				}
				if row.Asset.Bond != nil || strings.EqualFold(row.Asset.Type, "BONDS") {
					t.Log("bond with a distinct name:", row.Name != "" && row.Name != row.Ticker)
				}
				if len(m.History[app.Series{Symbol: row.Position.Symbol, Period: "M5"}].Bars) == 0 {
					t.Error("some visible history unavailable")
				}
			}
			await(func() bool {
				for _, row := range m.Portfolio.Rows[:min(app.PageSize, len(m.Portfolio.Rows))] {
					if row.Quote.HasPrice() {
						return true
					}
				}
				return false
			})
			t.Log("subscriptions receiving data (account / market):", m.AccountStreaming, m.QuotesStreaming)
			t.Log("snapshot refresh (account / market):", m.AccountPolling, m.QuotesPolling)
			for _, allTime := range []bool{false, true} {
				income, currency := m.Portfolio.PositionResult(allTime)
				t.Log("open positions, all time:", allTime, "income / share available:", income != nil, m.Portfolio.EquityShare(income, currency) != nil)
			}
			term.frame([]app.Key{app.Accept})
			if m.Page != app.Instrument {
				t.Fatal("instrument view not opened")
			}
			for _, period := range []string{"H1", "D"} {
				term.frame([]app.Key{app.Up})
				key := app.Series{Symbol: m.Selected(), Period: period}
				await(func() bool { _, ok := m.History[key]; return ok })
				if len(m.History[key].Bars) == 0 {
					t.Errorf("%s history unavailable", period)
				}
			}
			term.frame([]app.Key{app.Prev, app.Accept})
			term.frame([]app.Key{app.Back, app.Back})
		}
		term.frame([]app.Key{app.Next})
		if m.Page != app.Analytics {
			t.Fatal("analytics not opened")
		}
		await(func() bool { return !m.Analysis.Loading && !m.Analysis.LoadingAssets })
		a := &m.Analysis
		t.Log("analytics points, slices, lifetime available:", len(a.Result.Points), len(a.Allocation.Groups[0]), a.Result.Total != nil)
		t.Log("analytics notices:", a.Result.ChartProblem, a.Allocation.Problem, a.Result.TotalProblem)
		if a.Snapshot.Equity == nil || a.At.IsZero() {
			t.Error("analytics snapshot unavailable")
		}
		for _, k := range []app.Key{app.Up, app.Left, app.Toggle, app.Toggle, app.Next, app.Down, app.Toggle, app.Next, app.Help, app.Back, app.Back} {
			term.frame([]app.Key{k})
		}
		if m.Page != app.Holdings || m.Analysis.Snapshot.Equity != nil {
			t.Fatal("analytics not closed")
		}
		term.frame([]app.Key{app.Prev})
		if m.Page != app.Cash {
			t.Fatal("cash view not opened")
		}
		term.frame([]app.Key{app.Back, app.Back})
		if m.Page != app.Accounts || term.feed != nil || len(m.Portfolio.Rows) > 0 || len(m.History) > 0 {
			t.Fatal("old data retained")
		}
		t.Log("cash, period selection and account switch checked")
	}
}
