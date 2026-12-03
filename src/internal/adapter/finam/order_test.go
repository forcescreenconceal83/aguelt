package finam

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	v1 "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/auth"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/orders"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type orderTestServer struct {
	orders.UnimplementedOrdersServiceServer
	calls  atomic.Int32
	list   []*orders.OrderState
	reply  *orders.OrderState
	err    error
	placed chan *orders.Order
}

func (s *orderTestServer) check(ctx context.Context, account string) error {
	s.calls.Add(1)
	if _, ok := ctx.Deadline(); !ok || account != "account1" ||
		!slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"}) {
		return status.Error(codes.PermissionDenied, "bad authorization")
	}
	return s.err
}

func (s *orderTestServer) GetOrders(ctx context.Context, r *orders.OrdersRequest) (*orders.OrdersResponse, error) {
	return &orders.OrdersResponse{Orders: s.list}, s.check(ctx, r.AccountId)
}

func (s *orderTestServer) GetOrder(ctx context.Context, r *orders.GetOrderRequest) (*orders.OrderState, error) {
	if r.OrderId != "ord1" {
		return nil, status.Error(codes.InvalidArgument, "bad id")
	}
	return s.reply, s.check(ctx, r.AccountId)
}

func (s *orderTestServer) PlaceOrder(ctx context.Context, r *orders.Order) (*orders.OrderState, error) {
	if err := s.check(ctx, r.AccountId); err != nil {
		return nil, err
	}
	if s.placed != nil {
		s.placed <- r
		// Equivalent amount with a different scale in the broker's reply.
		echo := proto.CloneOf(r)
		echo.Quantity.Value += ".00"
		return &orders.OrderState{OrderId: "ord1", Order: echo, Status: orders.OrderStatus_ORDER_STATUS_NEW}, nil
	}
	return s.reply, nil
}

func (s *orderTestServer) CancelOrder(ctx context.Context, r *orders.CancelOrderRequest) (*orders.OrderState, error) {
	if r.OrderId != "ord1" {
		return nil, status.Error(codes.InvalidArgument, "bad id")
	}
	return s.reply, s.check(ctx, r.AccountId)
}

func orderClient(t *testing.T, server *orderTestServer, readOnly bool) *Client {
	t.Helper()
	c := testClient(t, func(s *grpc.Server) { orders.RegisterOrdersServiceServer(s, server) })
	c.access.session.ReadOnly = readOnly
	return c
}

func wireOrder() *orders.OrderState {
	return &orders.OrderState{
		OrderId: "ord1", Status: orders.OrderStatus_ORDER_STATUS_PARTIALLY_FILLED,
		Order: &orders.Order{
			AccountId: "account1", ClientOrderId: "client1", Symbol: "TEST@MISX",
			Type: orders.OrderType_ORDER_TYPE_LIMIT, Side: v1.Side_SIDE_BUY,
			Quantity: &decimal.Decimal{Value: "20"}, LimitPrice: &decimal.Decimal{Value: "101.123456789"},
		},
		TransactAt:       timestamppb.New(time.Unix(100, 11)),
		ExecutedQuantity: &decimal.Decimal{Value: "10"}, RemainingQuantity: &decimal.Decimal{Value: "10"},
	}
}

func orderCommand() order.Command {
	return order.Command{AccountID: "account1", ClientID: "client1", Symbol: "TEST@MISX",
		Kind: order.Limit, Side: order.Buy, Units: 20, LimitPrice: "101.123456789"}
}

func TestOrderReadOnlySnapshots(t *testing.T) {
	item := wireOrder()
	protect := &orders.OrderState{OrderId: "sl1", TriggeredOrderId: "ord2", Status: orders.OrderStatus_ORDER_STATUS_SL_EXECUTED,
		SltpOrder: &orders.SLTPOrder{AccountId: "account1", Symbol: "TEST@MISX", Side: v1.Side_SIDE_SELL,
			QuantitySl: &decimal.Decimal{Value: "50"}, SlQtyMeasure: orders.SLTPQtyMeasure_SLTP_QTY_MEASURE_PERCENT}}
	multi := wireOrder()
	multi.Order.Type = orders.OrderType_ORDER_TYPE_MULTI_LEG
	multi.OrderId = "multi"
	otc := wireOrder()
	otc.OrderId = ""
	otc.Status = 1001
	otc.Order.Type = 1001
	server := &orderTestServer{list: []*orders.OrderState{item, protect, multi, otc}, reply: item}
	c := orderClient(t, server, true)
	results, err := c.GetOrders(t.Context(), "account1")
	if err != nil || len(results) != 4 {
		t.Fatal("snapshot", err)
	}
	want := order.State{AccountID: "account1", ID: "ord1", ClientID: "client1", Symbol: "TEST@MISX", Side: order.Buy, Kind: order.Limit,
		At: time.Unix(100, 11).UTC(), Quantity: "20", Executed: "10", Remaining: "10", LimitPrice: "101.123456789", Status: order.Partial}
	if results[0] != want || results[1].Kind != order.Protection || results[1].Side != order.Sell ||
		results[1].TriggeredID != "ord2" || results[1].Quantity != "" || results[2].Kind != order.MultiLeg ||
		results[3].Kind != 0 || results[3].Status != 1001 || results[3].ID != "" {
		t.Fatal("state mapping lost order details")
	}
	got, err := c.GetOrder(t.Context(), "account1", "ord1")
	if err != nil || got != want {
		t.Fatal("order details", err)
	}
}

func TestPlaceDayOrder(t *testing.T) {
	for _, tc := range []struct {
		kind     order.Kind
		typ      orders.OrderType
		cond     order.Condition
		wireCond orders.StopCondition
	}{
		{order.Limit, orders.OrderType_ORDER_TYPE_LIMIT, 0, 0},
		{order.Market, orders.OrderType_ORDER_TYPE_MARKET, 0, 0},
		{order.Stop, orders.OrderType_ORDER_TYPE_STOP, order.LastDown, orders.StopCondition_STOP_CONDITION_LAST_DOWN},
		{order.StopLimit, orders.OrderType_ORDER_TYPE_STOP_LIMIT, order.LastUp, orders.StopCondition_STOP_CONDITION_LAST_UP},
	} {
		t.Run(tc.typ.String(), func(t *testing.T) {
			server := &orderTestServer{placed: make(chan *orders.Order, 1)}
			c := orderClient(t, server, false)
			cmd := orderCommand()
			cmd.Kind = tc.kind
			want := wireOrder().Order
			want.Type, want.TimeInForce = tc.typ, orders.TimeInForce_TIME_IN_FORCE_DAY
			if tc.typ == orders.OrderType_ORDER_TYPE_MARKET || tc.typ == orders.OrderType_ORDER_TYPE_STOP {
				cmd.LimitPrice = ""
				want.LimitPrice = nil
			}
			if tc.cond != 0 {
				cmd.Condition, cmd.StopPrice, cmd.Side = tc.cond, "100.010", order.Sell
				want.Side = v1.Side_SIDE_SELL
				want.StopCondition, want.StopPrice = tc.wireCond, &decimal.Decimal{Value: "100.010"}
				want.ValidBefore = orders.ValidBefore_VALID_BEFORE_END_OF_DAY
			}
			ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "old-token")
			got, err := c.PlaceOrder(ctx, cmd)
			if err != nil || got.Kind != cmd.Kind || got.Side != cmd.Side || got.Condition != tc.cond ||
				got.ID != "ord1" || got.ClientID != "client1" || got.Quantity != "20.00" || got.Status != order.StatusNew ||
				got.Validity != order.DayValidity(cmd.Kind) || !proto.Equal(<-server.placed, want) || server.calls.Load() != 1 {
				t.Fatal("unexpected day order request or reply", err)
			}
		})
	}
}

func TestPlaceConflictingValidityIsUnknown(t *testing.T) {
	for _, stop := range []bool{false, true} {
		r, cmd := wireOrder(), orderCommand()
		if stop {
			cmd.Kind, cmd.Condition, cmd.StopPrice = order.StopLimit, order.LastUp, cmd.LimitPrice
			r.Order.Type = orders.OrderType_ORDER_TYPE_STOP_LIMIT
			r.Order.StopPrice, r.Order.StopCondition = r.Order.LimitPrice, orders.StopCondition_STOP_CONDITION_LAST_UP
			r.Order.TimeInForce = orders.TimeInForce_TIME_IN_FORCE_DAY
			r.Order.ValidBefore = orders.ValidBefore_VALID_BEFORE_GOOD_TILL_CANCEL
		} else {
			r.Order.TimeInForce = orders.TimeInForce_TIME_IN_FORCE_GOOD_TILL_CANCEL
		}
		server := &orderTestServer{reply: r}
		c := orderClient(t, server, false)
		if _, err := c.PlaceOrder(t.Context(), cmd); !errors.Is(err, ErrOrderUnknown) || server.calls.Load() != 1 {
			t.Fatalf("stop=%t accepted different validity: %v", stop, err)
		}
	}
}

func TestPlaceQuoteExpiresDuringAuthorization(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Hold the credential gate like an in-flight token refresh. No RPC
		// client is installed, so a write would fail the test immediately.
		c := &Client{secret: "test", gate: make(chan struct{}, 1)}
		c.access.session.AccountIDs = []string{"account1"}
		c.access.session.ExpiresAt = time.Now().Add(time.Hour)
		cmd := orderCommand()
		cmd.SendBy = time.Now().Add(time.Second)
		c.gate <- struct{}{}
		go func() {
			time.Sleep(2 * time.Second)
			<-c.gate
		}()
		if _, err := c.PlaceOrder(t.Context(), cmd); !errors.Is(err, ErrOrderExpired) || errors.Is(err, ErrOrderUnknown) {
			t.Fatalf("expired before broker write: %v", err)
		}
	})
}

func TestPlaceAuthorizationTimeoutIsBeforeWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Client{gate: make(chan struct{}, 1)}
		c.gate <- struct{}{}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := c.PlaceOrder(ctx, orderCommand()); !errors.Is(err, ErrOrderExpired) {
			t.Fatalf("authorization timeout must leave no ambiguous write: %v", err)
		}
	})
}

func TestCancelPreservesBrokerStatusAndExecution(t *testing.T) {
	for _, st := range []orders.OrderStatus{orders.OrderStatus_ORDER_STATUS_PENDING_CANCEL, orders.OrderStatus_ORDER_STATUS_CANCELED, orders.OrderStatus_ORDER_STATUS_FILLED} {
		reply := wireOrder()
		reply.Status = st
		if st == orders.OrderStatus_ORDER_STATUS_FILLED {
			reply.ExecutedQuantity.Value, reply.RemainingQuantity.Value = "20", "0"
		}
		server := &orderTestServer{reply: reply}
		c := orderClient(t, server, false)
		got, err := c.CancelOrder(t.Context(), "account1", "ord1")
		if err != nil || got.ID != "ord1" || int32(got.Status) != int32(st) || string(got.Executed) != reply.ExecutedQuantity.Value || server.calls.Load() != 1 {
			t.Fatal("cancel response", err)
		}
	}
}

func TestOrderWriteAccess(t *testing.T) {
	server := &orderTestServer{}
	c := orderClient(t, server, true)
	ctx := t.Context()
	if _, err := c.PlaceOrder(ctx, orderCommand()); !errors.Is(err, ErrTradingDenied) {
		t.Fatal(err)
	}
	if _, err := c.CancelOrder(ctx, "account1", "ord1"); !errors.Is(err, ErrTradingDenied) {
		t.Fatal(err)
	}
	c.access.session.ReadOnly = false
	cmd := orderCommand()
	cmd.AccountID = "other"
	if _, err := c.PlaceOrder(ctx, cmd); !errors.Is(err, ErrAccountDenied) {
		t.Fatal(err)
	}
	if _, err := c.CancelOrder(ctx, "other", "ord1"); !errors.Is(err, ErrAccountDenied) {
		t.Fatal(err)
	}
	if _, err := c.GetOrders(ctx, "other"); !errors.Is(err, ErrAccountDenied) {
		t.Fatal(err)
	}
	if _, err := c.GetOrder(ctx, "other", "ord1"); !errors.Is(err, ErrAccountDenied) {
		t.Fatal(err)
	}

	// Authorization alone cannot be reused for a different action.
	ctx, cancel, err := c.authorize(ctx, "account1", tradeRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	req := wireOrder().Order
	if _, err := c.orders.PlaceOrder(ctx, req); status.Code(err) != codes.PermissionDenied {
		t.Fatal("write without grant")
	}
	if _, err := c.orders.CancelOrder(ctx, &orders.CancelOrderRequest{AccountId: "account1", OrderId: "ord1"}); status.Code(err) != codes.PermissionDenied {
		t.Fatal("cancel without grant")
	}
	ctx = context.WithValue(ctx, tradeGrantKey{}, tradeGrant{orders.OrdersService_PlaceOrder_FullMethodName, req})
	if _, err := c.orders.PlaceOrder(ctx, proto.CloneOf(req)); status.Code(err) != codes.PermissionDenied {
		t.Fatal("different request")
	}
	if _, err := c.orders.CancelOrder(ctx, &orders.CancelOrderRequest{AccountId: "account1", OrderId: "ord1"}); status.Code(err) != codes.PermissionDenied {
		t.Fatal("different method")
	}
	if _, err := c.orders.PlaceSLTPOrder(ctx, &orders.SLTPOrder{}); status.Code(err) != codes.PermissionDenied {
		t.Fatal("unsupported write")
	}
	if server.calls.Load() != 0 {
		t.Fatal("unauthorized RPC reached server")
	}
}

func TestWriteRefreshDowngradedRights(t *testing.T) {
	server := &orderTestServer{}
	session := &authTestServer{readOnly: true, expires: timestamppb.New(time.Now().Add(time.Hour))}
	c := testClient(t, func(s *grpc.Server) {
		auth.RegisterAuthServiceServer(s, session)
		orders.RegisterOrdersServiceServer(s, server)
	})
	c.access.session.ReadOnly = false
	c.access.session.ExpiresAt = time.Now()
	if _, err := c.PlaceOrder(t.Context(), orderCommand()); !errors.Is(err, ErrTradingDenied) || server.calls.Load() != 0 || session.calls.Load() != 1 {
		t.Fatal("write used stale permissions")
	}
}

func TestOrderValidationBeforeAuthorization(t *testing.T) {
	c := new(Client)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, edit := range []func(*order.Command){
		func(r *order.Command) { r.AccountID = " " }, func(r *order.Command) { r.ClientID = "" },
		func(r *order.Command) { r.ClientID = strings.Repeat("x", 21) }, func(r *order.Command) { r.Symbol = "" },
		func(r *order.Command) { r.Side = 0 }, func(r *order.Command) { r.Units = 0 },
		func(r *order.Command) { r.Kind = order.Market }, func(r *order.Command) { r.Kind = order.MultiLeg },
		func(r *order.Command) { r.Kind = order.Protection }, func(r *order.Command) { r.LimitPrice = "1/2" },
		func(r *order.Command) { r.Kind = order.StopLimit; r.StopPrice = "20" },
	} {
		cmd := orderCommand()
		edit(&cmd)
		if _, err := c.PlaceOrder(ctx, cmd); err == nil || errors.Is(err, ErrOrderUnknown) || errors.Is(err, context.Canceled) {
			t.Fatal("invalid command")
		}
	}
	if _, err := c.GetOrders(ctx, ""); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal("missing account")
	}
	if _, err := c.GetOrder(ctx, "account1", ""); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal("missing order id")
	}
	if _, err := c.CancelOrder(ctx, "account1", " "); err == nil || errors.Is(err, context.Canceled) {
		t.Fatal("missing cancel id")
	}
}

func TestOrderWritesNotReplayedWithRetryPolicy(t *testing.T) {
	// Deliberately enable retries on the test connection. Unlike a read,
	// a write must remain single-shot even under a service retry policy.
	const config = `{"methodConfig":[{"name":[{"service":"grpc.tradeapi.v1.orders.OrdersService"}],
		"retryPolicy":{"maxAttempts":3,"initialBackoff":"0.001s","maxBackoff":"0.01s",
		"backoffMultiplier":2,"retryableStatusCodes":["UNAVAILABLE"]}}]}`
	server := &orderTestServer{err: status.Error(codes.Unavailable, "lost")}
	c := testClient(t, func(s *grpc.Server) {
		orders.RegisterOrdersServiceServer(s, server)
	}, grpc.WithDefaultServiceConfig(config))
	c.access.session.ReadOnly = false
	if _, err := c.GetOrder(t.Context(), "account1", "ord1"); status.Code(err) != codes.Unavailable || server.calls.Load() != 3 {
		t.Fatal("test retry policy inactive")
	}
	if _, err := c.PlaceOrder(t.Context(), orderCommand()); !errors.Is(err, ErrOrderUnknown) || server.calls.Load() != 4 {
		t.Fatal("place replayed")
	}
	if _, err := c.CancelOrder(t.Context(), "account1", "ord1"); !errors.Is(err, ErrOrderUnknown) || server.calls.Load() != 5 {
		t.Fatal("cancel replayed")
	}
}

func TestOrderRejectsMismatchedOrMalformedReplies(t *testing.T) {
	for _, edit := range []func(*orders.OrderState){
		func(r *orders.OrderState) { r.Order.AccountId = "other" },
		func(r *orders.OrderState) { r.TriggeredOrderId = "\n" },
		func(r *orders.OrderState) { r.TransactAt.Nanos = -1 },
		func(r *orders.OrderState) { r.RemainingQuantity.Value = "not a number" },
		func(r *orders.OrderState) { r.ExecutedQuantity.Value = "-1" },
		func(r *orders.OrderState) { r.Order = nil },
		func(r *orders.OrderState) { r.Order.Symbol = " " },
		func(r *orders.OrderState) { r.SltpOrder = &orders.SLTPOrder{AccountId: "other", Symbol: "TEST@MISX"} },
	} {
		bad := wireOrder()
		edit(bad)
		c := orderClient(t, &orderTestServer{list: []*orders.OrderState{wireOrder(), bad}}, true)
		if results, err := c.GetOrders(t.Context(), "account1"); err == nil || results != nil {
			t.Fatal("invalid snapshot accepted")
		}
	}
	bad := wireOrder()
	bad.OrderId = "different"
	c := orderClient(t, &orderTestServer{reply: bad}, false)
	if _, err := c.GetOrder(t.Context(), "account1", "ord1"); err == nil {
		t.Fatal("unexpected id")
	}
	if _, err := c.CancelOrder(t.Context(), "account1", "ord1"); !errors.Is(err, ErrOrderUnknown) {
		t.Fatal("wrong cancel id", err)
	}
	for _, edit := range []func(*orders.OrderState){
		func(r *orders.OrderState) { r.Order.ClientOrderId = "other" },
		func(r *orders.OrderState) { r.Order.AccountId = "other" },
		func(r *orders.OrderState) { r.Order.Quantity.Value = "30" },
		func(r *orders.OrderState) { r.Order.LimitPrice.Value = "50" },
		func(r *orders.OrderState) { r.Order.Side = v1.Side_SIDE_SELL },
		func(r *orders.OrderState) { r.Status = 0 },
	} {
		reply := wireOrder()
		edit(reply)
		c := orderClient(t, &orderTestServer{reply: reply}, false)
		if _, err := c.PlaceOrder(t.Context(), orderCommand()); !errors.Is(err, ErrOrderUnknown) {
			t.Fatal("unrelated response accepted", err)
		}
	}
}

func TestOrderLostReplyNeverRetriedOrDisclosed(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Canceled, codes.Internal, codes.AlreadyExists, codes.InvalidArgument} {
		server := &orderTestServer{err: status.Error(code, "private test-token account1")}
		c := orderClient(t, server, false)
		_, placeErr := c.PlaceOrder(t.Context(), orderCommand())
		_, cancelErr := c.CancelOrder(t.Context(), "account1", "ord1")
		_, readErr := c.GetOrder(t.Context(), "account1", "ord1")
		for i, err := range []error{placeErr, cancelErr, readErr} {
			wantUnknown := i != 2 && code != codes.InvalidArgument
			if err == nil || errors.Is(err, ErrOrderUnknown) != wantUnknown || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "test-token") || strings.Contains(err.Error(), "account1") {
				t.Fatal("incorrect error classification or redaction", code)
			}
		}
		if server.calls.Load() != 3 {
			t.Fatal("RPC repeated unexpectedly")
		}
	}
}
