// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package order

import (
	"strings"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestCommandPriceFields(t *testing.T) {
	for _, tt := range []struct {
		name        string
		kind        Kind
		limit, stop domain.Decimal
		condition   Condition
	}{
		{"market", Market, "", "", 0},
		{"limit", Limit, "32.45", "", 0},
		{"stop", Stop, "", "32.50", LastDown},
		{"stop limit", StopLimit, "32.45", "32.50", LastUp},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.kind.HasLimit() != (tt.limit != "") || tt.kind.HasStop() != (tt.stop != "") {
				t.Fatal("wrong field set for order kind")
			}
			cmd := Command{AccountID: "test", ClientID: strings.Repeat("a", 20), Symbol: "TEST@EX",
				Side: Buy, Kind: tt.kind, Units: 20, LimitPrice: tt.limit, StopPrice: tt.stop, Condition: tt.condition}
			for _, side := range []Side{Buy, Sell} {
				cmd.Side = side
				if err := cmd.Validate(); err != nil {
					t.Fatal(err)
				}
			}
			invalid := func(c Command) {
				t.Helper()
				if c.Validate() == nil {
					t.Fatalf("accepted malformed command %+v", c)
				}
			}
			badPrices := func(required bool) []domain.Decimal {
				if required {
					return []domain.Decimal{"", "0", "-1", "1/2", "1e9999", "NaN"}
				}
				return []domain.Decimal{"0", "12"}
			}
			for _, price := range badPrices(tt.kind.HasLimit()) {
				c := cmd
				c.LimitPrice = price
				invalid(c)
			}
			for _, price := range badPrices(tt.kind.HasStop()) {
				c := cmd
				c.StopPrice = price
				invalid(c)
			}
			for _, cond := range []Condition{0, LastUp, LastDown, 99} {
				c := cmd
				c.Condition = cond
				want := tt.kind.HasStop() && (cond == LastUp || cond == LastDown) || !tt.kind.HasStop() && cond == 0
				if (c.Validate() == nil) != want {
					t.Fatalf("unexpected result for condition %d", cond)
				}
			}
		})
	}
}

func TestCommandRequiresIdentityVolumeAndSupportedType(t *testing.T) {
	valid := Command{AccountID: "test", ClientID: "unique", Symbol: "TEST@EX", Side: Buy, Kind: Market, Units: 1}
	for _, edit := range []func(*Command){
		func(c *Command) { c.AccountID = " " },
		func(c *Command) { c.ClientID = "" },
		func(c *Command) { c.ClientID = strings.Repeat("a", 21) },
		func(c *Command) { c.Symbol = " " },
		func(c *Command) { c.Units = 0 },
		func(c *Command) { c.Units = -1 },
		func(c *Command) { c.Side = 0 },
		func(c *Command) { c.Side = 99 },
		func(c *Command) { c.Kind = 0 },
		func(c *Command) { c.Kind = MultiLeg },
		func(c *Command) { c.Kind = Protection },
	} {
		c := valid
		edit(&c)
		if c.Validate() == nil {
			t.Fatalf("accepted malformed command %+v", c)
		}
	}
}

func TestStopPricesUseIndependentTicksAndEstimates(t *testing.T) {
	row := share()
	row.Asset.MinStep = 0
	row.Asset.PriceStep = &domain.PriceStep{Step: dec("0.01"), ThresholdPrice: dec("32"), StepFromThreshold: dec("0.05")}
	row.Quote.Bid, row.Quote.Ask = nil, nil
	d := Draft{Symbol: row.Position.Symbol, Side: Sell, Lots: 2, Kind: Stop, StopPrice: "31.99", Condition: LastDown}
	if got, err := d.Estimate(row); err != nil || got != (Estimate{20, "31.99", "639.8"}) {
		t.Fatalf("stop estimate %+v, %v", got, err)
	}
	if _, err := d.AdjustPrice(row, 1); err == nil {
		t.Fatal("market stop accepted limit edits")
	}
	d.Kind, d.LimitPrice = StopLimit, "32.05"
	if got, err := d.Estimate(row); err != nil || got != (Estimate{20, "32.05", "641"}) {
		t.Fatalf("stop limit estimate %+v, %v", got, err)
	}
	if next, err := d.AdjustStop(row, 2); err != nil || next != "32.05" {
		t.Fatalf("stop crossing up: %s, %v", next, err)
	}
	if next, err := d.AdjustPrice(row, -2); err != nil || next != "31.99" {
		t.Fatalf("limit crossing down: %s, %v", next, err)
	}
	row.Quote.Bid = dec("32.35")
	for _, edit := range []func(*Draft){
		func(v *Draft) { v.LimitPrice = "32.01" },
		func(v *Draft) { v.StopPrice = "32.01" },
		func(v *Draft) { v.StopPrice = "" },
		func(v *Draft) { v.Condition = 0 },
		func(v *Draft) { v.Kind = Stop },
		func(v *Draft) { v.Kind = Limit },
		func(v *Draft) { v.Kind = Market; v.LimitPrice = "" },
	} {
		invalid := d
		edit(&invalid)
		if _, err := invalid.Estimate(row); err == nil {
			t.Fatalf("accepted invalid stop fields %+v", invalid)
		}
	}
	d.Kind, d.StopPrice, d.Condition = Limit, "", 0
	if _, err := d.AdjustStop(row, 1); err == nil {
		t.Fatal("ordinary limit accepted stop edits")
	}
}

func TestStatusAndCancellation(t *testing.T) {
	base := State{ID: "one", AccountID: "test", Symbol: "TEST@EX", Side: Sell, Kind: Limit,
		Quantity: "20", Executed: "10", Remaining: "10", Status: Partial}
	for _, tt := range []struct {
		status        Status
		final, cancel bool
	}{
		{StatusNew, false, true}, {Partial, false, true}, {Watching, false, true},
		{PendingCancel, false, false}, {Filled, true, false}, {Canceled, true, false},
		{Rejected, true, false}, {22, true, false}, {0, false, false}, {999, false, false},
	} {
		s := base
		s.Status = tt.status
		if s.Status == Watching {
			s.Kind = StopLimit
		}
		if s.Status.Final() != tt.final || s.CanCancel() != tt.cancel || s.Status.String() == "" {
			t.Fatalf("status %d: final=%v cancel=%v", tt.status, s.Status.Final(), s.CanCancel())
		}
	}
	if Status(999).String() != Status(0).String() || Canceled.String() == PendingCancel.String() {
		t.Fatal("ambiguous status labels")
	}
	for _, edit := range []func(*State){
		func(s *State) { s.ID = "" },
		func(s *State) { s.AccountID = "" },
		func(s *State) { s.Symbol = "" },
		func(s *State) { s.TriggeredID = "child" },
		func(s *State) { s.Uncertain = true },
		func(s *State) { s.Remaining = "" },
		func(s *State) { s.Remaining = "0.00" },
		func(s *State) { s.Remaining = "-2" },
		func(s *State) { s.Remaining = "invalid" },
		func(s *State) { s.Side = 0 },
		func(s *State) { s.Kind = Protection },
	} {
		s := base
		edit(&s)
		if s.CanCancel() {
			t.Fatalf("unsafe cancellation %+v", s)
		}
	}
	base.Status, base.Executed, base.Remaining = StatusNew, "", ""
	if !base.CanCancel() {
		t.Fatal("new order with known quantity cannot be canceled")
	}
}
