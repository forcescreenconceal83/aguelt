// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package run

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type depthTestSource struct {
	*testSource
	streams   chan stream[domain.Depth]
	snapshots chan stream[domain.Depth]
	own       chan stream[[]order.State]
}

func depthFixture() *depthTestSource {
	return &depthTestSource{
		testSource: fixture("first", "A@EX", "A@OTHER"),
		streams:    make(chan stream[domain.Depth], 8),
		snapshots:  make(chan stream[domain.Depth], 8),
		own:        make(chan stream[[]order.State], 8),
	}
}

func (s *depthTestSource) SubscribeOrderBook(ctx context.Context, symbol string, emit func(domain.Depth) error) error {
	st := stream[domain.Depth]{ctx: ctx, symbols: []string{symbol}, in: make(chan domain.Depth, 128)}
	s.streams <- st
	return st.serve(emit)
}

func (s *depthTestSource) OrderBook(ctx context.Context, symbol string) (domain.Depth, error) {
	st := stream[domain.Depth]{ctx: ctx, symbols: []string{symbol}, in: make(chan domain.Depth, 1)}
	s.snapshots <- st
	select {
	case <-ctx.Done():
		return domain.Depth{}, ctx.Err()
	case book, ok := <-st.in:
		if !ok {
			return domain.Depth{}, errors.New("private upstream error")
		}
		return book, nil
	}
}

func (s *depthTestSource) GetOrders(ctx context.Context, id string) ([]order.State, error) {
	st := stream[[]order.State]{ctx: ctx, symbols: []string{id}, in: make(chan []order.State, 1)}
	s.own <- st
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case orders, ok := <-st.in:
		if !ok {
			return nil, errors.New("private orders")
		}
		return orders, nil
	}
}

func (s *depthTestSource) open(t *testing.T) (*Feed, *app.Model) {
	t.Helper()
	f := Start(t.Context(), s, "first", once)
	m := &app.Model{Page: app.Holdings}
	poll(f, m)
	m.Page, m.Depth.Active = app.Instrument, true
	poll(f, m)
	synctest.Wait()
	return f, m
}

func bid(symbol string, price domain.Decimal) domain.Depth {
	return domain.Depth{Symbol: symbol, Bids: []domain.DepthLevel{{Price: price, Size: "13"}}}
}

type depthFailures struct {
	*testSource
	streamErr, snapshotErr, ordersErr error
	streams, snapshots, orders        int
}

func (s *depthFailures) SubscribeOrderBook(context.Context, string, func(domain.Depth) error) error {
	s.streams++
	return s.streamErr
}

func (s *depthFailures) OrderBook(_ context.Context, symbol string) (domain.Depth, error) {
	s.snapshots++
	return bid(symbol, "11"), s.snapshotErr
}

func (s *depthFailures) GetOrders(context.Context, string) ([]order.State, error) {
	s.orders++
	return nil, s.ordersErr
}

func TestDepthPermanentErrorsAreScopedToOneVisit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &depthFailures{
			testSource:  fixture("first", "A@EX"),
			streamErr:   status.Error(codes.ResourceExhausted, "private"),
			snapshotErr: status.Error(codes.Unauthenticated, "private"),
			ordersErr:   status.Error(codes.PermissionDenied, "private"),
		}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		m := &app.Model{Page: app.Holdings}
		poll(f, m)
		for visit := 1; visit <= 2; visit++ {
			m.Page, m.Depth.Active = app.Instrument, true
			poll(f, m)
			synctest.Wait()
			time.Sleep(time.Minute)
			poll(f, m)
			if s.streams != visit || s.snapshots != visit || s.orders != visit {
				t.Fatalf("visit %d: stream=%d snapshot=%d orders=%d", visit, s.streams, s.snapshots, s.orders)
			}
			if m.Depth.OwnKnown || !strings.Contains(m.Depth.Problem, "доступ") || strings.Contains(m.Depth.Problem, "private") {
				t.Fatal("expected unavailable book and own orders, without raw server errors")
			}
			m.Handle(app.Back)
			poll(f, m)
		}
	})
}

func TestDepthQuotaDoesNotDisableOtherSources(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &depthFailures{
			testSource: fixture("first", "A@EX"),
			streamErr:  status.Error(codes.ResourceExhausted, "private"),
			ordersErr:  status.Error(codes.Unavailable, "private"),
		}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		m := &app.Model{Page: app.Holdings}
		poll(f, m)
		m.Page, m.Depth.Active = app.Instrument, true
		poll(f, m)
		synctest.Wait()
		time.Sleep(2 * depthInterval)
		poll(f, m)
		if s.streams != 1 || s.snapshots != 3 || s.orders != 3 {
			t.Fatalf("stream=%d snapshot=%d orders=%d", s.streams, s.snapshots, s.orders)
		}
		if _, ok := m.Depth.Selected(); !ok || m.Depth.Streaming || m.Depth.OwnKnown {
			t.Fatal("independent snapshot fallback failed")
		}
	})
}

func TestDepthStreamPriorityAndReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := depthFixture()
		f, m := s.open(t)
		defer f.Close()
		live, initial := receive(t, s.streams), receive(t, s.snapshots)
		if live.symbols[0] != "A@EX" || initial.symbols[0] != "A@EX" {
			t.Fatal("wrong listing")
		}
		for i := range 120 {
			price := domain.Decimal("10")
			if i == 119 {
				price = "11"
			}
			live.in <- bid("A@EX", price)
		}
		synctest.Wait()
		initial.in <- bid("A@EX", "9")
		poll(f, m)
		if v, ok := m.Depth.Selected(); !ok || v.Price != "11" || !m.Depth.Streaming {
			t.Fatal("late snapshot or backlog displaced live data")
		}
		// A market that goes quiet must not show unverified prices forever.
		time.Sleep(depthInterval)
		synctest.Wait()
		receive(t, s.snapshots).in <- bid("A@EX", "11")
		poll(f, m)
		if m.Depth.Streaming || m.Depth.Problem != "" || len(m.Depth.Data.Bids) != 1 {
			t.Fatal("silent stream not covered by polling")
		}
		live.in <- bid("A@EX", "11")
		poll(f, m)
		close(live.in)
		poll(f, m)
		if _, ok := m.Depth.Selected(); ok || m.Depth.Problem == "" || m.Depth.Streaming {
			t.Fatal("disconnected book still usable")
		}
		time.Sleep(depthInterval)
		synctest.Wait()
		reopened := receive(t, s.streams)
		reopened.in <- bid("A@EX", "12")
		poll(f, m)
		if v, ok := m.Depth.Selected(); !ok || v.Price != "12" || !m.Depth.Streaming || m.Depth.Problem != "" {
			t.Fatal("reconnection failed")
		}
	})
}

func TestDepthEmptyErrorsAndExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := depthFixture()
		f, m := s.open(t)
		defer f.Close()
		receive(t, s.snapshots).in <- domain.Depth{Symbol: "A@EX"}
		poll(f, m)
		if m.Depth.Updated.IsZero() || m.Depth.Problem != "" || m.Depth.Streaming {
			t.Fatal("empty snapshot treated as error")
		}
		time.Sleep(depthInterval)
		synctest.Wait()
		close(receive(t, s.snapshots).in)
		poll(f, m)
		if m.Depth.Problem == "" || strings.Contains(m.Depth.Problem, "private") {
			t.Fatal("expected a safe read error")
		}
		live := receive(t, s.streams)
		live.in <- bid("A@EX", "14")
		poll(f, m)
		if _, ok := m.Depth.Selected(); !ok {
			t.Fatal("missing recovery")
		}
		if !f.Poll(m, time.Now().Add(depthExpiry+time.Second)) || m.Depth.Problem == "" || m.Depth.Data.Symbol != "" {
			t.Fatal("kept executable prices after suspension")
		}
		time.Sleep(depthInterval)
		synctest.Wait()
		receive(t, s.snapshots).in <- bid("A@OTHER", "110")
		poll(f, m)
		if m.Depth.Problem == "" || m.Depth.Data.Symbol != "" {
			t.Fatal("other venue passed snapshot validation")
		}
	})
}

func TestDepthOwnOrderIsolation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := depthFixture()
		f, m := s.open(t)
		defer f.Close()
		own := receive(t, s.own)
		if own.symbols[0] != "first" {
			t.Fatal("wrong account")
		}
		active := order.State{ID: "first", AccountID: "first", Symbol: "A@EX", Status: order.StatusNew, Side: order.Buy, Kind: order.Limit, LimitPrice: "11", Quantity: "10"}
		partial := active
		partial.ID, partial.Side, partial.Status, partial.Remaining = "partial", order.Sell, order.Partial, "3"
		rows := []order.State{active, partial, active}
		for id, alter := range map[string]func(*order.State){
			"other account": func(s *order.State) { s.AccountID = "second" },
			"other listing": func(s *order.State) { s.Symbol = "A@OTHER" },
			"stop":          func(s *order.State) { s.Kind = order.StopLimit },
			"filled":        func(s *order.State) { s.Status = order.Filled },
			"cancelled":     func(s *order.State) { s.Status = order.Canceled },
			"uncertain":     func(s *order.State) { s.Uncertain = true },
			"empty":         func(s *order.State) { s.Remaining = "0" },
		} {
			row := active
			row.ID = id
			alter(&row)
			rows = append(rows, row)
		}
		own.in <- rows
		poll(f, m)
		if !m.Depth.OwnKnown || len(m.Depth.Own) != 2 || m.Depth.Own[0] != active || m.Depth.Own[1] != partial {
			t.Fatal("invalid active orders")
		}
		time.Sleep(depthInterval)
		synctest.Wait()
		close(receive(t, s.own).in)
		poll(f, m)
		if m.Depth.OwnKnown || len(m.Depth.Own) != 0 {
			t.Fatal("own orders error left stale markers")
		}
		time.Sleep(depthInterval)
		synctest.Wait()
		receive(t, s.own).in <- nil
		poll(f, m)
		if !m.Depth.OwnKnown || len(m.Depth.Own) != 0 {
			t.Fatal("empty orders treated as error")
		}
	})
}

func TestDepthCancelsAbandonedViews(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := depthFixture()
		f, m := s.open(t)
		defer f.Close()
		for _, action := range []string{"change listing", "ticket", "orders", "leave", "account"} {
			stream, snapshot, own := receive(t, s.streams), receive(t, s.snapshots), receive(t, s.own)
			if stream.symbols[0] != m.Selected() {
				t.Fatal("wrong subscription")
			}
			stream.in <- bid(m.Selected(), "100")
			synctest.Wait() // Queue a result from the visit about to end.
			switch action {
			case "change listing":
				m.Index = 1
			case "ticket":
				m.Ticket.Stage = app.LoadingOrder
			case "orders":
				m.Book.Mode = app.OrderList
			case "leave":
				m.Depth = app.Depth{}
			case "account":
				f.Close()
			}
			poll(f, m)
			synctest.Wait()
			if stream.ctx.Err() == nil || snapshot.ctx.Err() == nil || own.ctx.Err() == nil {
				t.Fatalf("%s left reads in flight", action)
			}
			if m.Depth.Data.Symbol != "" || m.Depth.OwnKnown {
				t.Fatalf("%s replayed queued data", action)
			}
			m.Depth.Active, m.Book.Mode, m.Ticket.Stage = true, 0, 0
			poll(f, m)
			synctest.Wait()
		}
	})
}
