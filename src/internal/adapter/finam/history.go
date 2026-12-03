// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	v1 "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/genproto/googleapis/type/interval"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const historyLimit = 1000

var ErrHistoryIncomplete = errors.New("не удалось получить полную историю за период")

// Each history method has a separate quota of 200/minute and 10/second.
type historyPacer struct {
	mu   sync.Mutex
	next time.Time
}

func (p *historyPacer) wait(ctx context.Context) error {
	for {
		p.mu.Lock()
		delay := time.Until(p.next)
		if delay <= 0 {
			p.next = time.Now().Add(time.Minute / 200)
			p.mu.Unlock()
			return ctx.Err()
		}
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

// Transactions returns the broker's operations in [from, to), oldest first.
// The API can truncate history before the first trade. A caller reporting
// lifetime results must also reconcile the first dates in GetAccount.
func (c *Client) Transactions(ctx context.Context, id string, from, to time.Time) ([]domain.Transaction, error) {
	rows, err := readHistory(ctx, c, id, from, to, "Transactions", &c.transactionsPace, (*accounts.Transaction).GetId,
		func(ctx context.Context, span *interval.Interval) ([]*accounts.Transaction, error) {
			r, err := c.accounts.Transactions(ctx, &accounts.TransactionsRequest{AccountId: id, Limit: historyLimit, Interval: span})
			return r.GetTransactions(), err
		})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Transaction, len(rows))
	for i, r := range rows {
		change, err := mapMoney(r.Change)
		if err != nil || change != nil && change.Currency != "RUB" {
			return nil, ErrHistoryIncomplete
		}
		original, err := mapMoney(r.ChangeOriginal)
		if err != nil {
			return nil, ErrHistoryIncomplete
		}
		qty, err := number(r.ChangeQty)
		if err != nil {
			return nil, ErrHistoryIncomplete
		}
		out[i] = domain.Transaction{
			ID: r.Id, At: r.Timestamp.AsTime(), Category: r.TransactionCategory.String(),
			Name: strings.TrimSpace(r.TransactionName), Symbols: transactionSymbols(r),
			Change: change, Original: original, TransferQty: qty,
		}
	}
	return out, nil
}

// Symbols is the complete list. Older responses only have Symbol. Preserve
// the broker's order and venue, without repeating a multi-symbol cash flow.
func transactionSymbols(r *accounts.Transaction) []string {
	var out []string
	seen := make(map[string]bool, len(r.Symbols))
	for _, raw := range r.Symbols {
		symbol := strings.TrimSpace(raw)
		if !validID(symbol) || seen[symbol] {
			continue
		}
		seen[symbol] = true
		out = append(out, symbol)
	}
	if symbol := strings.TrimSpace(r.Symbol); len(out) == 0 && validID(symbol) {
		out = append(out, symbol)
	}
	return out
}

// Trades returns executions in [from, to), oldest first. Some executions
// have no broker ID. Keep each occurrence, including identical fills.
func (c *Client) Trades(ctx context.Context, id string, from, to time.Time) ([]domain.Trade, error) {
	rows, err := readHistory(ctx, c, id, from, to, "Trades", &c.tradesPace, (*v1.AccountTrade).GetTradeId,
		func(ctx context.Context, span *interval.Interval) ([]*v1.AccountTrade, error) {
			r, err := c.accounts.Trades(ctx, &accounts.TradesRequest{AccountId: id, Limit: historyLimit, Interval: span})
			return r.GetTrades(), err
		})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Trade, len(rows))
	for i, r := range rows {
		if r.AccountId != id || strings.TrimSpace(r.Symbol) == "" || (r.Side != v1.Side_SIDE_BUY && r.Side != v1.Side_SIDE_SELL) {
			return nil, ErrHistoryIncomplete
		}
		qty, err := number(r.Size)
		if err != nil || qty == nil || qty.IsZero() {
			return nil, ErrHistoryIncomplete
		}
		*qty = domain.Decimal(strings.TrimLeft(string(*qty), "+-"))
		price, err := number(r.Price)
		if err != nil || price == nil {
			return nil, ErrHistoryIncomplete
		}
		fee, err := tradeCommission(r.Commission)
		if err != nil {
			return nil, err
		}
		out[i] = domain.Trade{
			ID: r.TradeId, OrderID: r.OrderId, At: r.Timestamp.AsTime(), Symbol: r.Symbol,
			Side: strings.TrimPrefix(r.Side.String(), "SIDE_"), Quantity: qty, Price: price, Currency: r.Currency, Commission: fee,
		}
	}
	return out, nil
}

// Commission uses a Decimal on the wire. Reject amounts which cannot be
// represented exactly as signed units and billionths without rounding.
func tradeCommission(src *v1.AccountTrade_Commission) (*domain.Money, error) {
	if src.GetValue() == nil {
		return nil, nil
	}
	d, err := number(src.Value)
	if err != nil {
		return nil, ErrHistoryIncomplete
	}
	value := portfolio.Rational(d)
	if value == nil || !value.Mul(value, big.NewRat(1_000_000_000, 1)).IsInt() {
		return nil, ErrHistoryIncomplete
	}
	var units, nanos big.Int
	units.QuoRem(value.Num(), big.NewInt(1_000_000_000), &nanos)
	if !units.IsInt64() {
		return nil, ErrHistoryIncomplete
	}
	return &domain.Money{Currency: src.Currency, Units: units.Int64(), Nanos: int32(nanos.Int64())}, nil
}

type historyRow interface {
	proto.Message
	GetTimestamp() *timestamppb.Timestamp
}

// A broker ID always has occurrence zero. For trades without one, compare
// the complete wire record and its multiplicity within each page. This only
// reconciles overlapping responses and never changes the reported trade ID.
type historyKey struct {
	value      string
	occurrence int
}

func pageKey(row historyRow, id string, counts map[string]int) (historyKey, error) {
	if strings.TrimSpace(id) != "" {
		return historyKey{value: id}, nil
	}
	if _, ok := row.(*v1.AccountTrade); !ok || id != "" {
		return historyKey{}, ErrHistoryIncomplete
	}
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(row)
	if err != nil {
		return historyKey{}, ErrHistoryIncomplete
	}
	value := string(data)
	counts[value]++
	return historyKey{value: value, occurrence: counts[value]}, nil
}

// Neither RPC supplies a cursor or total. Split saturated intervals without
// assuming a sort order and require every observed row to reappear on a
// non-saturated page. Failure of either half invalidates the whole result.
func readHistory[T historyRow](ctx context.Context, c *Client, id string, from, to time.Time,
	method string, pace *historyPacer, key func(T) string, fetch func(context.Context, *interval.Interval) ([]T, error),
) ([]T, error) {
	if strings.TrimSpace(id) == "" || from.IsZero() || !from.Before(to) ||
		!timestamppb.New(from).IsValid() || !timestamppb.New(to).IsValid() {
		return nil, errors.New("history: invalid account or interval")
	}
	seen := make(map[historyKey]T)
	pending := make(map[historyKey]bool)
	var confirmed []T
	var load func(time.Time, time.Time) error
	load = func(lo, hi time.Time) error {
		if err := pace.wait(ctx); err != nil {
			return err
		}
		call, cancel, err := c.authorize(ctx, id, readRequest)
		if err != nil {
			return err
		}
		rows, err := fetch(call, &interval.Interval{StartTime: timestamppb.New(lo), EndTime: timestamppb.New(hi)})
		cancel()
		if err != nil {
			return rpcError(method, err)
		}
		full := len(rows) >= historyLimit
		first, last := hi, lo
		counts := make(map[string]int)
		for _, row := range rows {
			k, err := pageKey(row, key(row), counts)
			if err != nil || !row.GetTimestamp().IsValid() {
				return ErrHistoryIncomplete
			}
			at := row.GetTimestamp().AsTime()
			if at.Before(lo) || at.After(hi) {
				return ErrHistoryIncomplete
			}
			if at.Equal(to) {
				continue
			}
			prev, exists := seen[k]
			if exists && !proto.Equal(prev, row) {
				return ErrHistoryIncomplete
			}
			seen[k] = row
			if full || at.Equal(hi) {
				pending[k] = true
			} else if !exists || pending[k] {
				confirmed = append(confirmed, row)
				delete(pending, k)
			}
			if at.Before(first) {
				first = at
			}
			if at.After(last) {
				last = at
			}
		}
		if !full {
			return nil
		}
		if !first.Before(last) {
			// A full page at a single timestamp cannot be paged by time.
			return ErrHistoryIncomplete
		}
		mid := first.Add(max(time.Nanosecond, last.Sub(first)/2))
		if !mid.Before(hi) {
			return ErrHistoryIncomplete
		}
		if err := load(lo, mid); err != nil {
			return err
		}
		return load(mid, hi)
	}
	if err := load(from, to); err != nil {
		return nil, err
	}
	if len(pending) > 0 {
		return nil, ErrHistoryIncomplete
	}
	slices.SortStableFunc(confirmed, func(a, b T) int {
		if v := a.GetTimestamp().AsTime().Compare(b.GetTimestamp().AsTime()); v != 0 {
			return v
		}
		return strings.Compare(key(a), key(b))
	})
	return confirmed, nil
}
