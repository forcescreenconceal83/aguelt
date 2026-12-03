// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	v1 "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/genproto/googleapis/type/interval"
	"google.golang.org/genproto/googleapis/type/money"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type historyServer struct {
	accounts.UnimplementedAccountsServiceServer
	tx func(*interval.Interval) ([]*accounts.Transaction, error)
	tr func(*interval.Interval) ([]*v1.AccountTrade, error)
}

func (s *historyServer) client(t *testing.T) *Client {
	return testClient(t, func(g *grpc.Server) { accounts.RegisterAccountsServiceServer(g, s) })
}

func validHistoryRequest(ctx context.Context, id string, limit int32, span *interval.Interval) bool {
	return slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"}) &&
		id == "account1" && limit == 1000 && span.GetStartTime().IsValid() && span.GetEndTime().IsValid()
}

func (s *historyServer) Transactions(ctx context.Context, req *accounts.TransactionsRequest) (*accounts.TransactionsResponse, error) {
	if s.tx == nil || !validHistoryRequest(ctx, req.AccountId, req.Limit, req.Interval) {
		return nil, status.Error(codes.InvalidArgument, "unexpected request")
	}
	rows, err := s.tx(req.Interval)
	return &accounts.TransactionsResponse{Transactions: rows}, err
}

func (s *historyServer) Trades(ctx context.Context, req *accounts.TradesRequest) (*accounts.TradesResponse, error) {
	if s.tr == nil || !validHistoryRequest(ctx, req.AccountId, req.Limit, req.Interval) {
		return nil, status.Error(codes.InvalidArgument, "unexpected request")
	}
	rows, err := s.tr(req.Interval)
	return &accounts.TradesResponse{Trades: rows}, err
}

func TestHistoryReadOnlyRPC(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 123, time.FixedZone("MSK", 3*3600))
	to := from.Add(3 * time.Hour)
	check := func(span *interval.Interval) {
		if !span.StartTime.AsTime().Equal(from) || !span.EndTime.AsTime().Equal(to) {
			t.Error("changed interval")
		}
	}
	s := &historyServer{
		tx: func(span *interval.Interval) ([]*accounts.Transaction, error) {
			check(span)
			return []*accounts.Transaction{
				{Id: "end", Timestamp: span.EndTime},
				{Id: "b", Timestamp: span.StartTime, TransactionCategory: accounts.Transaction_TRANSFER, ChangeQty: &decimal.Decimal{Value: "-1.50"}},
				{Id: "a", Timestamp: span.StartTime, TransactionCategory: accounts.Transaction_WITHDRAW, Category: "legacy",
					Change: &money.Money{CurrencyCode: "RUB", Units: -10, Nanos: -17}, ChangeOriginal: &money.Money{CurrencyCode: "USD", Units: -1}},
			}, nil
		},
		tr: func(span *interval.Interval) ([]*v1.AccountTrade, error) {
			check(span)
			sell := &v1.AccountTrade{TradeId: "a", OrderId: "order123", AccountId: "account1", Symbol: "TEST@MISX", Timestamp: timestamppb.New(to.Add(-1)),
				Side: v1.Side_SIDE_SELL, Price: &decimal.Decimal{Value: "120.1200"}, Size: &decimal.Decimal{Value: "-17.5"}, Currency: "USD",
				Commission: &v1.AccountTrade_Commission{Currency: "RUB", Value: &decimal.Decimal{Value: "-1.000000003"}}}
			buy := &v1.AccountTrade{TradeId: "b", AccountId: "account1", Symbol: "TEST@MISX", Timestamp: span.StartTime,
				Side: v1.Side_SIDE_BUY, Price: sell.Price, Size: &decimal.Decimal{Value: "7"}, Currency: "USD"}
			return []*v1.AccountTrade{sell, buy, buy}, nil
		},
	}
	c := s.client(t)
	tx, err := c.Transactions(t.Context(), "account1", from, to)
	if err != nil || len(tx) != 2 || tx[0].ID != "a" || !tx[0].At.Equal(from) || tx[0].Category != "WITHDRAW" ||
		tx[0].Change == nil || *tx[0].Change != (domain.Money{Currency: "RUB", Units: -10, Nanos: -17}) || tx[0].TransferQty != nil ||
		tx[0].Original == nil || *tx[0].Original != (domain.Money{Currency: "USD", Units: -1}) || tx[1].Original != nil ||
		tx[1].Category != "TRANSFER" || tx[1].Change != nil || tx[1].TransferQty == nil || *tx[1].TransferQty != "-1.50" {
		t.Fatalf("unexpected transactions: %v", err)
	}
	tr, err := c.Trades(t.Context(), "account1", from, to)
	if err != nil || len(tr) != 2 || tr[0].ID != "b" || tr[0].Side != "BUY" || tr[0].Commission != nil ||
		tr[0].OrderID != "" || tr[1].OrderID != "order123" ||
		tr[1].Symbol != "TEST@MISX" || tr[1].Side != "SELL" || tr[1].Currency != "USD" || !tr[1].At.Equal(to.Add(-1)) ||
		tr[1].Quantity == nil || *tr[1].Quantity != "17.5" || tr[1].Price == nil || *tr[1].Price != "120.1200" ||
		tr[1].Commission == nil || *tr[1].Commission != (domain.Money{Currency: "RUB", Units: -1, Nanos: -3}) {
		t.Fatalf("unexpected executions: %v", err)
	}
}

func TestHistoryTransactionDetails(t *testing.T) {
	from := time.Unix(1_750_000_000, 0)
	s := &historyServer{tx: func(span *interval.Interval) ([]*accounts.Transaction, error) {
		return []*accounts.Transaction{
			{Id: "a", Timestamp: span.StartTime, TransactionCategory: accounts.Transaction_INCOME,
				TransactionName: "  Выплата купона  ", Symbol: "TEST@MISX", Change: &money.Money{CurrencyCode: "RUB", Units: 100},
				Symbols: []string{" TEST@MISX ", "", "ALT@MISX", "TEST@MISX", "TEST@OTHER"}},
			{Id: "b", Timestamp: span.StartTime, Symbol: " LEGACY@MISX ", Symbols: []string{"  "}},
			{Id: "c", Timestamp: span.StartTime, TransactionCategory: accounts.Transaction_DEPOSIT},
		}, nil
	}}
	rows, err := s.client(t).Transactions(t.Context(), "account1", from, from.Add(time.Hour))
	if err != nil || len(rows) != 3 {
		t.Fatalf("operation count=%d, error=%v", len(rows), err)
	}
	if rows[0].Name != "Выплата купона" || rows[0].Category != "INCOME" ||
		!slices.Equal(rows[0].Symbols, []string{"TEST@MISX", "ALT@MISX", "TEST@OTHER"}) ||
		rows[0].Change == nil || rows[0].Change.Units != 100 {
		t.Fatal("lost transaction name, amount, venue or symbol order")
	}
	if !slices.Equal(rows[1].Symbols, []string{"LEGACY@MISX"}) || len(rows[2].Symbols) != 0 || rows[2].Name != "" {
		t.Fatal("legacy symbol fallback or empty transaction metadata")
	}
}

func TestHistorySplitsAndChecksSaturatedPages(t *testing.T) {
	from := time.Unix(1_750_000_000, 321)
	at := func(i int) time.Time { return from.Add(time.Duration(i) * time.Second) }
	for _, mode := range []string{"complete", "missing row", "RPC error", "same time"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var calls atomic.Int32
			s := &historyServer{tx: func(span *interval.Interval) ([]*accounts.Transaction, error) {
				calls.Add(1)
				lo, hi := span.StartTime.AsTime(), span.EndTime.AsTime()
				full := lo.Equal(from) && hi.Equal(at(1001))
				if mode == "RPC error" && !lo.Equal(from) {
					return nil, status.Error(codes.Unavailable, "private-data")
				}
				var rows []*accounts.Transaction
				for i := 1000; i >= 0; i-- {
					// The initial reply omitted an arbitrary record. The two
					// smaller replies overlap at the boundary.
					if full && i == 1 || !full && mode == "missing row" && i == 777 || at(i).Before(lo) || at(i).After(hi) {
						continue
					}
					stamp := at(i)
					if mode == "same time" {
						stamp = from
					}
					rows = append(rows, &accounts.Transaction{Id: fmt.Sprint(i), Timestamp: timestamppb.New(stamp)})
				}
				return rows, nil
			}}
			rows, err := s.client(t).Transactions(t.Context(), "account1", from, at(1001))
			if mode == "complete" {
				if err != nil || calls.Load() != 3 || len(rows) != 1001 {
					t.Fatalf("got %d rows in %d calls: %v", len(rows), calls.Load(), err)
				}
				for i, row := range rows {
					if row.ID != fmt.Sprint(i) || !row.At.Equal(at(i)) {
						t.Fatalf("gap or duplicate at row %d", i)
					}
				}
			} else if rows != nil || err == nil || strings.Contains(err.Error(), "private") ||
				(mode == "RPC error" && status.Code(err) != codes.Unavailable) ||
				(mode != "RPC error" && !errors.Is(err, ErrHistoryIncomplete)) {
				t.Fatal("partial history returned or error not sanitized")
			}
		})
	}
}

func TestHistoryTradesWithoutIDs(t *testing.T) {
	from := time.Unix(1_750_000_000, 321)
	mid, last, to := from.Add(time.Hour), from.Add(2*time.Hour), from.Add(3*time.Hour)
	fill := func(id string, at time.Time) *v1.AccountTrade {
		return &v1.AccountTrade{TradeId: id, AccountId: "account1", Symbol: "TEST@MISX", Timestamp: timestamppb.New(at),
			Side: v1.Side_SIDE_BUY, Price: &decimal.Decimal{Value: "120"}, Size: &decimal.Decimal{Value: "3"}, Currency: "RUB"}
	}
	t.Run("single page", func(t *testing.T) {
		s := &historyServer{tr: func(*interval.Interval) ([]*v1.AccountTrade, error) {
			return []*v1.AccountTrade{fill("", to), fill("", mid), fill("x", last), fill("x", last), fill("", mid)}, nil
		}}
		rows, err := s.client(t).Trades(t.Context(), "account1", from, to)
		if err != nil || len(rows) != 3 || rows[0].ID != "" || rows[1].ID != "" || rows[2].ID != "x" ||
			!rows[0].At.Equal(mid) || !rows[1].At.Equal(mid) {
			t.Fatalf("lost an anonymous fill or changed IDs: %v", err)
		}
	})
	for _, mode := range []string{"complete", "missing copy", "changed fill", "extra copy"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			s := &historyServer{tr: func(span *interval.Interval) ([]*v1.AccountTrade, error) {
				lo, hi := span.StartTime.AsTime(), span.EndTime.AsTime()
				// Full page and both halves include the mid-point. Only the
				// right half supplies the final rows at that timestamp.
				rows := []*v1.AccountTrade{fill("", mid), fill("", mid)}
				if lo.Equal(mid) {
					switch mode {
					case "missing copy":
						rows = rows[:1]
					case "changed fill":
						rows[1].Size.Value = "4"
					case "extra copy":
						rows = append(rows, fill("", mid))
					}
				}
				for i := range 499 {
					if lo.Equal(from) {
						rows = append(rows, fill(fmt.Sprintf("a%d", i), from))
					}
					if hi.Equal(to) {
						rows = append(rows, fill(fmt.Sprintf("b%d", i), last))
					}
				}
				return rows, nil
			}}
			rows, err := s.client(t).Trades(t.Context(), "account1", from, to)
			if mode == "missing copy" || mode == "changed fill" {
				if rows != nil || !errors.Is(err, ErrHistoryIncomplete) {
					t.Fatal("inconsistent anonymous fill accepted")
				}
				return
			}
			want := 1000
			if mode == "extra copy" {
				want++
			}
			if err != nil || len(rows) != want {
				t.Fatalf("got %d fills, want %d: %v", len(rows), want, err)
			}
			for _, row := range rows[499 : want-499] {
				if row.ID != "" || !row.At.Equal(mid) {
					t.Fatal("unexpected broker ID or timestamp")
				}
			}
		})
	}
}

func TestHistoryRejectsMalformedResponses(t *testing.T) {
	from := time.Unix(1_750_000_000, 0)
	stamp := timestamppb.New(from)
	for _, bad := range []*accounts.Transaction{
		{Timestamp: stamp},
		{Id: "private"},
		{Id: "private", Timestamp: timestamppb.New(from.Add(-time.Second))},
		{Id: "private", Timestamp: stamp, Change: &money.Money{CurrencyCode: "USD"}},
		{Id: "private", Timestamp: stamp, Change: &money.Money{CurrencyCode: "RUB", Nanos: 1_000_000_000}},
		{Id: "private", Timestamp: stamp, ChangeOriginal: &money.Money{CurrencyCode: "USD", Units: 1, Nanos: -1}},
		{Id: "private", Timestamp: stamp, ChangeQty: &decimal.Decimal{Value: "private"}},
		{Id: "ok", Timestamp: stamp, TransactionCategory: accounts.Transaction_INCOME},
	} {
		s := &historyServer{tx: func(*interval.Interval) ([]*accounts.Transaction, error) {
			return []*accounts.Transaction{{Id: "ok", Timestamp: stamp}, bad}, nil
		}}
		rows, err := s.client(t).Transactions(t.Context(), "account1", from, from.Add(time.Hour))
		if rows != nil || !errors.Is(err, ErrHistoryIncomplete) || strings.Contains(err.Error(), "private") {
			t.Fatal("accepted invalid transaction or exposed private data")
		}
	}
	for _, corrupt := range []func(*v1.AccountTrade){
		func(r *v1.AccountTrade) { r.AccountId = "private" },
		func(r *v1.AccountTrade) { r.Side = v1.Side_SIDE_UNSPECIFIED },
		func(r *v1.AccountTrade) { r.Size = &decimal.Decimal{Value: "0"} },
		func(r *v1.AccountTrade) { r.Price = &decimal.Decimal{Value: "private"} },
		func(r *v1.AccountTrade) {
			r.Commission = &v1.AccountTrade_Commission{Value: &decimal.Decimal{Value: "1e-10"}}
		},
		func(r *v1.AccountTrade) {
			r.Commission = &v1.AccountTrade_Commission{Value: &decimal.Decimal{Value: "1e20"}}
		},
	} {
		s := &historyServer{tr: func(*interval.Interval) ([]*v1.AccountTrade, error) {
			r := &v1.AccountTrade{TradeId: "private", AccountId: "account1", Symbol: "X", Timestamp: stamp, Side: v1.Side_SIDE_BUY,
				Price: &decimal.Decimal{Value: "1"}, Size: &decimal.Decimal{Value: "10"}}
			corrupt(r)
			return []*v1.AccountTrade{r}, nil
		}}
		rows, err := s.client(t).Trades(t.Context(), "account1", from, from.Add(time.Hour))
		if rows != nil || !errors.Is(err, ErrHistoryIncomplete) || strings.Contains(err.Error(), "private") {
			t.Fatal("accepted invalid execution or exposed private data")
		}
	}
}

func TestHistoryAccessAndCancellation(t *testing.T) {
	now := time.Now()
	if _, err := new(Client).Trades(t.Context(), "", now, now.Add(time.Hour)); err == nil {
		t.Fatal("accepted empty account")
	}
	if _, err := new(Client).Transactions(t.Context(), "account1", now, now); err == nil {
		t.Fatal("accepted invalid interval")
	}
	c := (&historyServer{}).client(t)
	if _, err := c.Trades(t.Context(), "other", now, now.Add(time.Hour)); !errors.Is(err, ErrAccountDenied) {
		t.Fatal("unlisted account reached server")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Trades(ctx, "account1", now, now.Add(time.Hour)); !errors.Is(err, context.Canceled) {
		t.Fatal("lost cancellation during pacing")
	}
}
