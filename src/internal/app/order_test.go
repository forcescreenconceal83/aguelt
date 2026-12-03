// free signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func ticketModel() Model {
	const sym = "ABC@MISX"
	row := portfolio.Row{
		Position: domain.Position{Symbol: sym, Quantity: new(domain.Decimal("40"))},
		Quote:    domain.Quote{Symbol: sym, Timestamp: time.Unix(400, 0), Bid: new(domain.Decimal("42.15")), Ask: new(domain.Decimal("42.20"))},
		Asset:    domain.Asset{Symbol: sym, Type: "EQUITIES", PriceCost: "1", QuoteCurrency: "RUB", Decimals: 2, MinStep: 5},
		Params:   domain.AssetParams{Symbol: sym, AccountID: "one", IsTradable: new(true), TradeLotSize: 10, Longable: &domain.TradeAvailability{Status: "AVAILABLE"}},
	}
	return Model{Page: Instrument, Period: 1, Portfolio: portfolio.Portfolio{Rows: []portfolio.Row{row}}}
}

func TestReviewChecksQuoteAgeForEachOrderType(t *testing.T) {
	now := time.Unix(500, 0)
	for _, tc := range []struct {
		name string
		side order.Side
		kind order.Kind
	}{
		{"ask", order.Buy, order.Market},
		{"bid", order.Sell, order.Market},
		{"stop", order.Buy, order.Stop},
		{"stop-limit", order.Buy, order.StopLimit},
		{"limit", order.Buy, order.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := ticketModel()
			row := m.Current()
			funds := order.Funds{Cash: new(domain.Decimal("1000"))}
			v := &m.Ticket
			*v = Ticket{Stage: LoadingOrder, Draft: order.Draft{Symbol: m.Selected(), Side: tc.side}}
			v.SetSnapshot(row, funds, now)
			for kind := order.Limit; kind < tc.kind; kind++ {
				v.handle(Next)
			}
			draft := v.Draft
			q := &row.Quote
			q.Timestamp, q.AskTime, q.BidTime = now, now, now
			stamp := &q.Timestamp
			if tc.kind == order.Market {
				stamp = &q.AskTime
				if tc.side == order.Sell {
					stamp = &q.BidTime
				}
			}
			check := func(at time.Time) {
				t.Helper()
				*stamp = at
				press(t, &m, Toggle, FetchOrder, Instrument)
				v.SetSnapshot(row, funds, now)
			}
			check(now.Add(-time.Minute - time.Second))
			if tc.kind == order.Limit {
				if v.Stage != ReviewOrder || m.ExpireReviewQuote(now.Add(time.Hour)) {
					t.Fatal("plain limit depends on quote age")
				}
				return
			}
			if v.Stage != EditOrder || v.Message == "" || v.Draft != draft {
				t.Fatal("stale quote did not return to the same draft with an explanation")
			}
			check(now.Add(-time.Minute + 500*time.Millisecond))
			if v.Stage != ReviewOrder || m.ExpireReviewQuote(now.Add(-time.Millisecond)) {
				t.Fatalf("fresh quote rejected: %s", v.Message)
			}
			m.HandleAt(Right, now)
			m.HandleAt(Accept, now)
			half := now.Add(500 * time.Millisecond)
			if m.AdvanceHold(half) != None || m.Hold.Progress != 50 || m.ExpireReviewQuote(half) {
				t.Fatal("review should be valid through the one-minute boundary")
			}
			if tc.kind == order.Market && !m.ExpireReviewQuote(half.Add(time.Millisecond)) {
				t.Fatal("idle review did not expire")
			}
			if m.AdvanceHold(now.Add(time.Second)) != None || v.Stage != EditOrder ||
				v.Message == "" || m.Hold != (Hold{}) || v.Draft != draft {
				t.Fatal("expired review left an armed hold or lost the draft")
			}
		})
	}
}

func TestDraftHonorsQuoteRemovalWithoutNewTrade(t *testing.T) {
	m := ticketModel()
	row := m.Current()
	now := row.Quote.Timestamp
	funds := order.Funds{Cash: new(domain.Decimal("1000"))}
	v := &m.Ticket
	press(t, &m, Toggle, FetchOrder, Instrument)
	v.SetSnapshot(row, funds, now)
	press(t, &m, Next, None, Instrument)
	update := func(at time.Time, ask domain.Decimal) {
		row.Quote.Timestamp, row.Quote.Ask = at, &ask
		m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{row}})
	}
	checkRemoved := func() {
		t.Helper()
		if _, err := v.Preview(); err == nil {
			t.Fatal("removed ask still used in draft")
		}
		if _, ok := v.MaxLots(); ok || v.Borrowed() != nil {
			t.Fatal("removed ask still used in buying power")
		}
	}
	update(now, "0")
	checkRemoved()
	update(now.Add(-time.Second), "41")
	checkRemoved()
	update(now, "43")
	press(t, &m, Toggle, FetchOrder, Instrument)
	v.SetSnapshot(row, funds, now)
	update(now, "0")
	if e, err := v.Preview(); v.Stage != ReviewOrder || err != nil || e.Price != "43" {
		t.Fatal("a live update changed the confirmed amounts")
	}
	press(t, &m, Back, None, Instrument)
	checkRemoved()
}

func TestReviewRejectsPricesTooWideForConfirmation(t *testing.T) {
	m := ticketModel()
	row := m.Current()
	row.Asset.Decimals, row.Asset.MinStep = 13, 1
	now := row.Quote.Timestamp
	funds := order.Funds{Cash: new(domain.Decimal("1000"))}
	v := &m.Ticket
	press(t, &m, Toggle, FetchOrder, Instrument)
	v.SetSnapshot(row, funds, now)
	press(t, &m, Prev, None, Instrument)
	for _, price := range []*domain.Decimal{&v.Draft.LimitPrice, &v.Draft.StopPrice} {
		old := *price
		*price = "1.0000000000001"
		press(t, &m, Toggle, FetchOrder, Instrument)
		v.SetSnapshot(row, funds, now)
		if v.Stage != EditOrder || v.Message == "" {
			t.Fatal("an unrepresentable price reached confirmation")
		}
		*price = old
	}
}

func TestCardBlocksUnconfirmedPurchase(t *testing.T) {
	for _, path := range []string{"portfolio", "market"} {
		t.Run(path, func(t *testing.T) {
			for _, long := range []*domain.TradeAvailability{nil, {Status: "ACCOUNT_NOT_APPROVED"}, {Status: "NOT_AVAILABLE"}, {Status: "UNKNOWN"}} {
				m := ticketModel()
				r := m.Current()
				r.Params.Longable = long
				if path == "market" {
					m.Market.Card = domain.Listing{Symbol: r.Position.Symbol}
					m.Market.Rows = map[string]portfolio.Row{r.Position.Symbol: r}
				} else {
					m.Portfolio.Rows[0] = r
				}
				press(t, &m, Toggle, None, Instrument)
				if m.Ticket.Active() {
					t.Fatal("blocked X created a ticket")
				}
				press(t, &m, Next, None, Instrument)
				press(t, &m, Toggle, SaveMarket, Instrument)
				if !m.Market.Starred(r.Position.Symbol) {
					t.Fatal("blocked instrument cannot be starred")
				}
				press(t, &m, Back, None, Instrument)
				press(t, &m, ActionY, FetchOrder, Instrument)
				m.Ticket.SetSnapshot(r, order.Funds{}, time.Now())
				if m.Ticket.Stage != EditOrder || m.Ticket.Draft.Side != order.Sell {
					t.Fatal("long restriction prevented sale")
				}
			}
		})
	}
	m := ticketModel()
	m.Portfolio.Rows[0].Params.IsTradable = nil
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, ActionY, None, Instrument)
	m.Portfolio.Rows[0].Params.IsTradable = new(false)
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, ActionY, None, Instrument)
	if m.Ticket.Active() {
		t.Fatal("unconfirmed trading created a ticket")
	}
}

func TestPermissionChangeWhileConfirming(t *testing.T) {
	m := ticketModel()
	r := m.Current()
	funds := order.Funds{Cash: new(domain.Decimal("1000"))}
	now := time.Now()
	press(t, &m, Toggle, FetchOrder, Instrument)
	m.Ticket.SetSnapshot(r, funds, now)
	press(t, &m, Toggle, FetchOrder, Instrument)
	revoked := r
	revoked.Params.Longable = nil
	m.Ticket.SetSnapshot(revoked, funds, now)
	if m.Ticket.Stage != OrderBlocked {
		t.Fatal("new snapshot allowed review without approval")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Toggle, FetchOrder, Instrument)
	m.Ticket.SetSnapshot(r, funds, now)
	press(t, &m, Toggle, FetchOrder, Instrument)
	m.Ticket.SetSnapshot(r, funds, now)
	m.HandleAt(Right, now)
	m.HandleAt(Accept, now)
	if !m.Hold.Armed || m.Ticket.Stage != ReviewOrder {
		t.Fatal("hold not started")
	}
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{revoked}})
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{r}})
	if m.Hold != (Hold{}) || m.Ticket.Stage != OrderBlocked || m.Ticket.Message == "" {
		t.Fatal("access change left the review armed")
	}
}

func TestDraftFlow(t *testing.T) {
	m := ticketModel()
	f := &m.Ticket
	row := m.Portfolio.Rows[0]
	press(t, &m, Toggle, FetchOrder, Instrument)
	press(t, &m, Toggle, None, Instrument)
	if !f.Loading() || f.Draft.Side != order.Buy {
		t.Fatal("not loading buy")
	}
	f.SetSnapshot(row, order.Funds{Cash: new(domain.Decimal("500"))}, time.Unix(401, 0))
	if f.Stage != EditOrder || f.Draft.Lots != 1 || f.Warning() != "" {
		t.Fatal("invalid default ticket")
	}
	press(t, &m, Right, None, Instrument)
	if f.Warning() == "" {
		t.Fatal("missing cash warning")
	}
	press(t, &m, Down, None, Instrument)
	press(t, &m, Right, None, Instrument)
	if f.Draft.LimitPrice != "42.25" || f.Draft.Lots != 2 {
		t.Fatal("wrong step or quantity")
	}
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	if f.Stage != EditDigits || f.Message == "" || f.Draft.LimitPrice != "42.25" {
		t.Fatal("off-grid input accepted")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Next, None, Instrument)
	if f.Draft.Kind != order.Market || f.Draft.LimitPrice != "" || f.CheckPrice {
		t.Fatal("limit leaked into market")
	}
	row.Quote.Timestamp = time.Unix(404, 0)
	row.Quote.Ask = new(domain.Decimal("42.50"))
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{row}})
	if e, err := f.Preview(); err != nil || e.Total != "850" {
		t.Fatal("missing quote change")
	}
	press(t, &m, Prev, None, Instrument)
	if f.Draft.LimitPrice != "42.25" {
		t.Fatal("user's limit overwritten by live data")
	}
	original := f.Draft
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(row, order.Funds{Cash: new(domain.Decimal("1000"))}, time.Unix(405, 0))
	if f.Stage != ReviewOrder || f.Draft != original {
		t.Fatal("invalid review")
	}
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, Right, None, Instrument)
	row.Quote.Timestamp = time.Unix(410, 0)
	row.Quote.Ask = new(domain.Decimal("43"))
	m.SetPortfolio(portfolio.Portfolio{Rows: []portfolio.Row{row}})
	if *f.Row.Quote.Ask != "42.50" || f.Draft != original {
		t.Fatal("review changed")
	}
	press(t, &m, Back, None, Instrument)
	if f.Stage != EditOrder || f.Draft != original {
		t.Fatal("draft lost after review")
	}
	press(t, &m, Back, None, Instrument)
	if f.Active() || m.Period != 1 {
		t.Fatal("did not return to same chart")
	}
}

func TestDraftAccountAndInstrument(t *testing.T) {
	m := ticketModel()
	row := m.Portfolio.Rows[0]
	press(t, &m, ActionY, FetchOrder, Instrument)
	f := &m.Ticket
	f.SetSnapshot(row, order.Funds{}, time.Now())
	if f.Draft.Side != order.Sell || f.Draft.LimitPrice != "42.15" {
		t.Fatal("sell must use bid")
	}
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	if f.Draft.Lots != 2 {
		t.Fatal("quantity not applied")
	}
	press(t, &m, Help, None, Instrument)
	press(t, &m, Toggle, None, Instrument)
	press(t, &m, Back, None, Instrument)
	if f.Stage != EditOrder {
		t.Fatal("help leaked input")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	row.Params.AccountID = "two"
	f.SetSnapshot(row, order.Funds{}, time.Now())
	if f.Stage != OrderBlocked || f.Message == "" {
		t.Fatal("account changed while reviewing")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	m.SetPortfolio(samplePortfolio("XYZ@MISX"))
	if m.Page != Holdings || f.Active() {
		t.Fatal("draft survived missing position")
	}
}

func TestDraftCancellationAndChangedLot(t *testing.T) {
	m := ticketModel()
	row := m.Portfolio.Rows[0]
	press(t, &m, Toggle, FetchOrder, Instrument)
	f := &m.Ticket
	f.SetSnapshot(row, order.Funds{}, time.Now())
	press(t, &m, Toggle, FetchOrder, Instrument)
	press(t, &m, Back, None, Instrument)
	f.SetSnapshot(row, order.Funds{}, time.Now())
	if f.Stage != EditOrder {
		t.Fatal("late review")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	row.Params.TradeLotSize = 100
	f.SetSnapshot(row, order.Funds{}, time.Now())
	if f.Stage != OrderBlocked {
		t.Fatal("lot silently changed")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, ActionY, FetchOrder, Instrument)
	press(t, &m, Back, None, Instrument)
	if f.Active() {
		t.Fatal("loading not canceled")
	}
}

func TestMarginSelectionAndUpdates(t *testing.T) {
	m := ticketModel()
	row := m.Portfolio.Rows[0]
	row.Params.Longable = &domain.TradeAvailability{Status: "AVAILABLE"}
	row.Params.LongRiskRate = new(domain.Decimal("50"))
	row.Params.LongInitialMargin = &domain.Money{Currency: "RUB", Units: 211}
	a := domain.Account{ID: "one", Cash: []domain.Money{{Currency: "RUB", Units: 500}},
		Portfolio: &domain.Portfolio{Kind: "MC", AvailableCash: new(domain.Decimal("900"))}}
	f := &m.Ticket
	check := func(margin bool, lots int64) {
		t.Helper()
		if n, ok := f.MaxLots(); !ok || n != lots || f.UseMargin != margin {
			t.Fatalf("got max %d (%v), useMargin %t, want %d (%t)", n, ok, f.UseMargin, lots, margin)
		}
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(row, order.FundsFor(a, row), row.Quote.Timestamp)
	check(false, 1)
	press(t, &m, Right, None, Instrument)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Right, None, Instrument)
	press(t, &m, Right, None, Instrument)
	check(true, 4)
	if amount := f.Borrowed(); amount == nil || *amount != "344" {
		t.Fatal("wrong additional loan")
	}
	press(t, &m, Next, None, Instrument)
	if f.CheckMargin || f.Draft.Lots != 2 || f.Draft.Kind != order.Market {
		t.Fatal("changing kind must only reset focus")
	}
	q := row.Quote
	q.Timestamp, q.Ask = q.Timestamp.Add(time.Second), new(domain.Decimal("50"))
	f.updateQuote(q)
	check(true, 3)
	f.UpdateFunds(domain.Account{ID: "two"})
	check(true, 3)
	a.Portfolio.AvailableCash = new(domain.Decimal("500"))
	f.UpdateFunds(a)
	check(true, 2)
	press(t, &m, Toggle, FetchOrder, Instrument)
	row.Quote = q
	f.SetSnapshot(row, order.FundsFor(a, row), row.Quote.Timestamp)
	if f.Stage != ReviewOrder {
		t.Fatal(f.Message)
	}
	a.Portfolio = nil
	f.UpdateFunds(a)
	check(true, 2)
	press(t, &m, Back, None, Instrument)
	check(false, 1)
	if f.Message == "" {
		t.Fatal("lost collateral during review must be visible on return")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(row, order.FundsFor(a, row), row.Quote.Timestamp)
	if f.Stage != EditOrder || f.UseMargin || f.Message == "" || f.Draft.Lots != 2 {
		t.Fatal("lost collateral should return to editing without changing quantity")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(row, order.FundsFor(a, row), row.Quote.Timestamp)
	if f.Stage != EditOrder || f.Message == "" {
		t.Fatal("review offered despite insufficient own funds")
	}
	a.Portfolio = &domain.Portfolio{Kind: "MC", AvailableCash: new(domain.Decimal("900"))}
	f.UpdateFunds(a)
	check(false, 1)
	press(t, &m, Up, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	check(true, 3)
	press(t, &m, Toggle, FetchOrder, Instrument)
	unavailable := row
	unavailable.Quote.Ask = nil
	f.SetSnapshot(unavailable, order.Funds{Cash: f.Cash}, row.Quote.Timestamp)
	if f.Stage != EditOrder || f.UseMargin || f.Message == "" {
		t.Fatal("missing ask must not leave the margin switch enabled after collateral was lost")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Toggle, FetchOrder, Instrument)
	f.SetSnapshot(row, order.FundsFor(a, row), row.Quote.Timestamp)
	check(false, 1)
	press(t, &m, Back, None, Instrument)
	press(t, &m, ActionY, FetchOrder, Instrument)
	f.SetSnapshot(row, order.FundsFor(a, row), row.Quote.Timestamp)
	press(t, &m, Up, None, Instrument)
	if f.CheckMargin || f.UseMargin || !f.CheckPrice {
		t.Fatal("borrowing leaked into a sale")
	}
}
