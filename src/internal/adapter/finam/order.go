// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	v1 "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/orders"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	// ErrOrderUnknown means a write may have reached the broker. Reconcile
	// with GetOrder/GetOrders and executions before considering a new command.
	ErrOrderUnknown = errors.New("результат торговой операции неизвестен")
	// ErrOrderExpired is only returned before starting a broker write.
	ErrOrderExpired = errors.New("срок проверки заявки истёк")
	errInvalidOrder = errors.New("некорректный ответ о заявке")
)

type tradeGrantKey struct{}
type tradeGrant struct {
	method  string
	request any
}

func validID(s string) bool {
	return s != "" && utf8.ValidString(s) && s == strings.TrimSpace(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func (c *Client) GetOrders(ctx context.Context, accountID string) ([]order.State, error) {
	if !validID(accountID) {
		return nil, ErrAccountDenied
	}
	ctx, cancel, err := c.authorize(ctx, accountID, readRequest)
	if err != nil {
		return nil, err
	}
	defer cancel()
	resp, err := c.orders.GetOrders(ctx, &orders.OrdersRequest{AccountId: accountID})
	if err != nil {
		return nil, rpcError("GetOrders", err)
	}
	if resp == nil {
		return nil, errInvalidOrder
	}
	out := make([]order.State, len(resp.Orders))
	for i, item := range resp.Orders {
		out[i], err = mapOrder(item, accountID, "")
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *Client) GetOrder(ctx context.Context, accountID, id string) (order.State, error) {
	if !validID(accountID) || !validID(id) {
		return order.State{}, errors.New("GetOrder: invalid account or order ID")
	}
	ctx, cancel, err := c.authorize(ctx, accountID, readRequest)
	if err != nil {
		return order.State{}, err
	}
	defer cancel()
	resp, err := c.orders.GetOrder(ctx, &orders.GetOrderRequest{AccountId: accountID, OrderId: id})
	if err != nil {
		return order.State{}, rpcError("GetOrder", err)
	}
	return mapOrder(resp, accountID, id)
}

func (c *Client) PlaceOrder(ctx context.Context, cmd order.Command) (order.State, error) {
	if err := cmd.Validate(); err != nil {
		return order.State{}, err
	}
	if !validID(cmd.AccountID) || !validID(cmd.ClientID) || !validID(cmd.Symbol) {
		return order.State{}, errors.New("PlaceOrder: invalid account, client ID or symbol")
	}
	validity := order.DayValidity(cmd.Kind)
	req := &orders.Order{
		AccountId: cmd.AccountID, ClientOrderId: cmd.ClientID, Symbol: cmd.Symbol,
		Quantity:    &decimal.Decimal{Value: strconv.FormatInt(cmd.Units, 10)},
		TimeInForce: orders.TimeInForce(validity.TimeInForce),
		ValidBefore: orders.ValidBefore(validity.ValidBefore),
	}
	switch cmd.Side {
	case order.Buy:
		req.Side = v1.Side_SIDE_BUY
	case order.Sell:
		req.Side = v1.Side_SIDE_SELL
	}
	switch cmd.Kind {
	case order.Market:
		req.Type = orders.OrderType_ORDER_TYPE_MARKET
	case order.Limit:
		req.Type = orders.OrderType_ORDER_TYPE_LIMIT
	case order.Stop:
		req.Type = orders.OrderType_ORDER_TYPE_STOP
	case order.StopLimit:
		req.Type = orders.OrderType_ORDER_TYPE_STOP_LIMIT
	default:
		return order.State{}, errors.New("PlaceOrder: unsupported order type")
	}
	if cmd.Kind.HasLimit() {
		req.LimitPrice = &decimal.Decimal{Value: string(cmd.LimitPrice)}
	}
	if cmd.Kind.HasStop() {
		req.StopPrice = &decimal.Decimal{Value: string(cmd.StopPrice)}
		switch cmd.Condition {
		case order.LastUp:
			req.StopCondition = orders.StopCondition_STOP_CONDITION_LAST_UP
		case order.LastDown:
			req.StopCondition = orders.StopCondition_STOP_CONDITION_LAST_DOWN
		}
	}

	ctx, cancel, err := c.authorize(ctx, cmd.AccountID, tradeRequest)
	if err != nil {
		// A timeout waiting for credentials cannot be a lost order reply.
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return order.State{}, ErrOrderExpired
		}
		return order.State{}, err
	}
	defer cancel()
	// Authorization may have refreshed the session. Do not shorten the
	// response timeout once the write has actually started.
	if ctx.Err() != nil || cmd.Expired(time.Now()) {
		return order.State{}, ErrOrderExpired
	}
	ctx = context.WithValue(ctx, tradeGrantKey{}, tradeGrant{orders.OrdersService_PlaceOrder_FullMethodName, req})
	resp, err := c.orders.PlaceOrder(ctx, req)
	if err != nil {
		return order.State{}, writeError("PlaceOrder", err)
	}
	s, err := mapOrder(resp, cmd.AccountID, "")
	if err != nil || s.Status == 0 || s.ClientID != cmd.ClientID || s.Symbol != cmd.Symbol ||
		s.Side != cmd.Side || s.Kind != cmd.Kind || s.Condition != cmd.Condition || !validity.Compatible(s.Validity) ||
		!equalAmount(s.Quantity, domain.Decimal(req.Quantity.Value)) ||
		!equalAmount(s.StopPrice, cmd.StopPrice) || !equalAmount(s.LimitPrice, cmd.LimitPrice) {
		return order.State{}, ErrOrderUnknown
	}
	return s, nil
}

func (c *Client) CancelOrder(ctx context.Context, accountID, id string) (order.State, error) {
	if !validID(accountID) || !validID(id) {
		return order.State{}, errors.New("CancelOrder: invalid account or order ID")
	}
	ctx, cancel, err := c.authorize(ctx, accountID, tradeRequest)
	if err != nil {
		return order.State{}, err
	}
	defer cancel()
	req := &orders.CancelOrderRequest{AccountId: accountID, OrderId: id}
	ctx = context.WithValue(ctx, tradeGrantKey{}, tradeGrant{orders.OrdersService_CancelOrder_FullMethodName, req})
	resp, err := c.orders.CancelOrder(ctx, req)
	if err != nil {
		return order.State{}, writeError("CancelOrder", err)
	}
	s, err := mapOrder(resp, accountID, id)
	if err != nil || s.Status == 0 {
		return order.State{}, ErrOrderUnknown
	}
	return s, nil
}

func writeError(method string, err error) error {
	safe := rpcError(method, err)
	switch status.Code(err) {
	case codes.InvalidArgument, codes.PermissionDenied, codes.Unauthenticated, codes.FailedPrecondition, codes.Unimplemented:
		return safe
	default:
		return fmt.Errorf("%w: %w", ErrOrderUnknown, safe)
	}
}

func equalAmount(a, b domain.Decimal) bool {
	if a == "" || b == "" {
		return a == b
	}
	x, y := portfolio.Rational(&a), portfolio.Rational(&b)
	return x != nil && y != nil && x.Cmp(y) == 0
}

func mapOrder(src *orders.OrderState, accountID, id string) (order.State, error) {
	// Pending and OTC orders may have no exchange ID. Such entries are
	// display-only. An ID supplied to GetOrder/CancelOrder must match exactly.
	if src == nil || id != "" && src.OrderId != id || src.OrderId != "" && !validID(src.OrderId) ||
		src.TriggeredOrderId != "" && !validID(src.TriggeredOrderId) {
		return order.State{}, errInvalidOrder
	}
	out := order.State{ID: src.OrderId, TriggeredID: src.TriggeredOrderId, Status: order.Status(src.Status)}
	at := src.TransactAt
	if at == nil {
		at = src.AcceptAt
	}
	if at != nil {
		if !at.IsValid() {
			return order.State{}, errInvalidOrder
		}
		out.At = at.AsTime()
	}
	var invalid bool
	amount := func(v *decimal.Decimal, quantity bool) domain.Decimal {
		if v == nil {
			return ""
		}
		n, err := number(v)
		r := portfolio.Rational(n)
		if err != nil || r == nil || quantity && r.Sign() < 0 {
			invalid = true
			return ""
		}
		return *n
	}
	out.Executed = amount(src.ExecutedQuantity, true)
	out.Remaining = amount(src.RemainingQuantity, true)
	var side v1.Side
	switch {
	case src.SltpOrder != nil:
		// SL and TP can use different quantities or percentages. Neither
		// represents the quantity of a single ordinary order.
		p := src.SltpOrder
		out.AccountID, out.ClientID, out.Symbol, side = p.AccountId, p.ClientOrderId, p.Symbol, p.Side
		out.Kind = order.Protection
		if src.Order != nil && src.Order.AccountId != accountID {
			return order.State{}, errInvalidOrder
		}
	case src.Order != nil:
		p := src.Order
		out.TimeInForce, out.ValidBefore = int32(p.TimeInForce), int32(p.ValidBefore)
		out.AccountID, out.ClientID, out.Symbol, side = p.AccountId, p.ClientOrderId, p.Symbol, p.Side
		out.Quantity = amount(p.Quantity, true)
		if out.Quantity == "" {
			out.Quantity = amount(src.InitialQuantity, true)
		}
		out.LimitPrice, out.StopPrice = amount(p.LimitPrice, false), amount(p.StopPrice, false)
		switch p.Type {
		case orders.OrderType_ORDER_TYPE_MARKET:
			out.Kind = order.Market
		case orders.OrderType_ORDER_TYPE_LIMIT:
			out.Kind = order.Limit
		case orders.OrderType_ORDER_TYPE_STOP:
			out.Kind = order.Stop
		case orders.OrderType_ORDER_TYPE_STOP_LIMIT:
			out.Kind = order.StopLimit
		case orders.OrderType_ORDER_TYPE_MULTI_LEG:
			out.Kind = order.MultiLeg
		}
		switch p.StopCondition {
		case orders.StopCondition_STOP_CONDITION_LAST_UP:
			out.Condition = order.LastUp
		case orders.StopCondition_STOP_CONDITION_LAST_DOWN:
			out.Condition = order.LastDown
		}
	default:
		return order.State{}, errInvalidOrder
	}
	switch side {
	case v1.Side_SIDE_BUY:
		out.Side = order.Buy
	case v1.Side_SIDE_SELL:
		out.Side = order.Sell
	}
	if invalid || out.AccountID != accountID || !validID(out.Symbol) {
		return order.State{}, errInvalidOrder
	}
	return out, nil
}
