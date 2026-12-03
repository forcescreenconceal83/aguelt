// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	md "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"golang.org/x/net/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const depthSymbol = "AFLT@MISX"

type depthServer struct {
	md.UnimplementedMarketDataServiceServer
	reply   *md.OrderBookResponse
	stream  []*md.StreamOrderBook
	stopped chan struct{}
}

func (s *depthServer) register(g *grpc.Server) {
	md.RegisterMarketDataServiceServer(g, s)
}

func (s *depthServer) OrderBook(ctx context.Context, req *md.OrderBookRequest) (*md.OrderBookResponse, error) {
	if req.Symbol != depthSymbol || len(metadata.ValueFromIncomingContext(ctx, "authorization")) != 1 {
		return nil, status.Error(codes.InvalidArgument, "unexpected book request")
	}
	return s.reply, nil
}

func (s *depthServer) SubscribeOrderBook(req *md.SubscribeOrderBookRequest, stream grpc.ServerStreamingServer[md.SubscribeOrderBookResponse]) error {
	if req.Symbol != depthSymbol || len(metadata.ValueFromIncomingContext(stream.Context(), "authorization")) != 1 {
		return status.Error(codes.InvalidArgument, "unexpected stream request")
	}
	if err := stream.Send(&md.SubscribeOrderBookResponse{OrderBook: s.stream}); err != nil {
		return err
	}
	if s.stopped != nil {
		<-stream.Context().Done()
		close(s.stopped)
	}
	return nil
}

func TestOrderBookSnapshot(t *testing.T) {
	bid := func(price, size string) *md.OrderBook_Row {
		return &md.OrderBook_Row{Price: marketDecimal(price), Side: &md.OrderBook_Row_BuySize{BuySize: marketDecimal(size)}}
	}
	ask := func(price, size string) *md.OrderBook_Row {
		return &md.OrderBook_Row{Price: marketDecimal(price), Side: &md.OrderBook_Row_SellSize{SellSize: marketDecimal(size)}}
	}
	s := &depthServer{reply: &md.OrderBookResponse{Symbol: depthSymbol, Orderbook: &md.OrderBook{Rows: []*md.OrderBook_Row{
		ask("100", "15"), bid("9", "8"), ask("11", "1"), bid("10", "9007199254740993"), bid("10.00000000000000001", "1.0001"),
	}}}}
	c := testClient(t, s.register)
	result, err := c.OrderBook(t.Context(), depthSymbol)
	if err != nil || result.Symbol != depthSymbol ||
		!slices.Equal(result.Bids, []domain.DepthLevel{{Price: "10.00000000000000001", Size: "1.0001"}, {Price: "10", Size: "9007199254740993"}, {Price: "9", Size: "8"}}) ||
		!slices.Equal(result.Asks, []domain.DepthLevel{{Price: "11", Size: "1"}, {Price: "100", Size: "15"}}) {
		t.Fatalf("snapshot: %+v %v", result, err)
	}
	for _, invalid := range []*md.OrderBookResponse{
		{Symbol: "AFLT@OTHER", Orderbook: s.reply.Orderbook},
		{Symbol: depthSymbol},
		{Symbol: depthSymbol, Orderbook: &md.OrderBook{Rows: []*md.OrderBook_Row{bid("9", "1"), ask("bad", "1")}}},
	} {
		c := testClient(t, (&depthServer{reply: invalid}).register)
		if got, err := c.OrderBook(t.Context(), depthSymbol); !errors.Is(err, errMarketResponse) || len(got.Bids) > 0 {
			t.Fatal("invalid snapshot leaked partial result")
		}
	}
}

func depthBid(price, size, id string, action md.StreamOrderBook_Row_Action) *md.StreamOrderBook_Row {
	return &md.StreamOrderBook_Row{Price: marketDecimal(price), Side: &md.StreamOrderBook_Row_BuySize{BuySize: marketDecimal(size)}, Mpid: id, Action: action}
}

func TestSubscribeOrderBookUpdatesAndResets(t *testing.T) {
	s := &depthServer{stream: []*md.StreamOrderBook{
		{Symbol: depthSymbol, IsDataSnapshot: true, Rows: []*md.StreamOrderBook_Row{
			depthBid("10", "0.1", "A", 0), depthBid("10.0", "0.2", "B", md.StreamOrderBook_Row_ACTION_ADD),
			{Price: marketDecimal("11"), Side: &md.StreamOrderBook_Row_SellSize{SellSize: marketDecimal("4")}},
		}},
		{Symbol: depthSymbol, Rows: []*md.StreamOrderBook_Row{
			depthBid("1e1", "1.21", "A", md.StreamOrderBook_Row_ACTION_UPDATE),
			depthBid("9", "2", "A", md.StreamOrderBook_Row_ACTION_ADD),
			depthBid("9", "2", "A", md.StreamOrderBook_Row_ACTION_ADD),
		}},
		{Symbol: depthSymbol, Rows: []*md.StreamOrderBook_Row{depthBid("10", "0", "B", md.StreamOrderBook_Row_ACTION_REMOVE)}},
		{Symbol: depthSymbol, Rows: []*md.StreamOrderBook_Row{depthBid("10.00", "0", "A", md.StreamOrderBook_Row_ACTION_UPDATE)}},
		{Symbol: depthSymbol, IsDataSnapshot: true},
	}}
	client := testClient(t, s.register)
	var got []domain.Depth
	err := client.SubscribeOrderBook(t.Context(), depthSymbol, func(d domain.Depth) error {
		got = append(got, d)
		return nil
	})
	if !errors.Is(err, io.EOF) || len(got) != 5 {
		t.Fatalf("received %d books: %v", len(got), err)
	}
	for i, want := range [][]domain.DepthLevel{
		{{Price: "10", Size: "0.3"}},
		{{Price: "10", Size: "1.41"}, {Price: "9", Size: "2"}},
		{{Price: "10", Size: "1.21"}, {Price: "9", Size: "2"}},
		{{Price: "9", Size: "2"}},
		nil,
	} {
		if !slices.Equal(got[i].Bids, want) || (i < 4 && !slices.Equal(got[i].Asks, []domain.DepthLevel{{Price: "11", Size: "4"}})) || (i == 4 && len(got[i].Asks) != 0) {
			t.Fatalf("stale or mutated snapshot %d: %+v", i, got[i])
		}
	}
}

func TestOrderBookInvalidUpdate(t *testing.T) {
	for name, msg := range map[string]*md.StreamOrderBook{
		"wrong venue":    {Symbol: "AFLT@OTHER", IsDataSnapshot: true},
		"initial delta":  {Symbol: depthSymbol, Rows: []*md.StreamOrderBook_Row{depthBid("10", "1", "", md.StreamOrderBook_Row_ACTION_ADD)}},
		"bad price":      {Symbol: depthSymbol, IsDataSnapshot: true, Rows: []*md.StreamOrderBook_Row{depthBid("1e9999", "1", "", 0)}},
		"missing side":   {Symbol: depthSymbol, IsDataSnapshot: true, Rows: []*md.StreamOrderBook_Row{{Price: marketDecimal("40")}}},
		"negative size":  {Symbol: depthSymbol, IsDataSnapshot: true, Rows: []*md.StreamOrderBook_Row{depthBid("10", "-1", "", 0)}},
		"unknown action": {Symbol: depthSymbol, IsDataSnapshot: true, Rows: []*md.StreamOrderBook_Row{depthBid("10", "6", "", 0), depthBid("9", "1", "", 1234)}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &depthServer{stream: []*md.StreamOrderBook{msg}}
			c := testClient(t, s.register)
			err := c.SubscribeOrderBook(t.Context(), depthSymbol, func(domain.Depth) error { t.Fatal("partial order book"); return nil })
			if !errors.Is(err, errMarketResponse) {
				t.Fatalf("error: %v", err)
			}
		})
	}
}

func TestSubscribeOrderBookCancellation(t *testing.T) {
	s := &depthServer{stream: []*md.StreamOrderBook{{Symbol: depthSymbol, IsDataSnapshot: true}, {Symbol: depthSymbol, IsDataSnapshot: true}}, stopped: make(chan struct{})}
	c := testClient(t, s.register)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	n := 0
	err := c.SubscribeOrderBook(ctx, depthSymbol, func(domain.Depth) error { n++; cancel(); return nil })
	if !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatalf("got %d updates: %v", n, err)
	}
	select {
	case <-s.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestWebSocketOrderBookFallback(t *testing.T) {
	c := fallbackClient(t, codes.Unavailable, "ORDER_BOOK", func(ws *websocket.Conn) {
		websocket.JSON.Send(ws, map[string]any{"type": "DATA", "subscription_type": "ORDER_BOOK",
			"payload": `{"orderBook":[{"symbol":"AFLT@MISX","isDataSnapshot":true,"rows":[{"price":{"value":"32.0"},"buySize":{"value":"3"}}]}]}`})
		websocket.Message.Send(ws, `{"type":"DATA","subscription_type":"ORDER_BOOK","payload":{"order_book":[{"symbol":"AFLT@MISX","rows":[{"price":"32","buy_size":"6","action":"ACTION_UPDATE"},{"price":"33","sell_size":"21","action":"ACTION_ADD"}]}]}}`)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stop := errors.New("stop")
	var got []domain.Depth
	err := c.SubscribeOrderBook(ctx, depthSymbol, func(d domain.Depth) error {
		got = append(got, d)
		if len(got) == 2 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || len(got) != 2 || !slices.Equal(got[0].Bids, []domain.DepthLevel{{Price: "32.0", Size: "3"}}) ||
		!slices.Equal(got[1].Bids, []domain.DepthLevel{{Price: "32.0", Size: "6"}}) || !slices.Equal(got[1].Asks, []domain.DepthLevel{{Price: "33", Size: "21"}}) {
		t.Fatalf("WS updates: %+v: %v", got, err)
	}
}
