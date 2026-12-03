package finam

import (
	"context"
	"errors"
	"net"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	md "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"golang.org/x/net/websocket"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The gRPC handler accepts the request but fails before its first response.
type brokenStreams struct {
	accounts.UnimplementedAccountsServiceServer
	md.UnimplementedMarketDataServiceServer
	code  codes.Code
	calls atomic.Int32
}

func (s *brokenStreams) SubscribeQuote(*md.SubscribeQuoteRequest, grpc.ServerStreamingServer[md.SubscribeQuoteResponse]) error {
	s.calls.Add(1)
	return status.Error(s.code, "upstream connect error: private")
}
func (s *brokenStreams) SubscribeOrderBook(*md.SubscribeOrderBookRequest, grpc.ServerStreamingServer[md.SubscribeOrderBookResponse]) error {
	s.calls.Add(1)
	return status.Error(s.code, "upstream connect error: private")
}
func (s *brokenStreams) SubscribeAccount(*accounts.GetAccountRequest, grpc.ServerStreamingServer[accounts.GetAccountResponse]) error {
	s.calls.Add(1)
	return status.Error(s.code, "upstream connect error: private")
}

func fallbackClient(t *testing.T, code codes.Code, want string, serve func(*websocket.Conn)) *Client {
	t.Helper()
	g := &brokenStreams{code: code}
	c := testClient(t, func(s *grpc.Server) {
		accounts.RegisterAccountsServiceServer(s, g)
		md.RegisterMarketDataServiceServer(s, g)
	})
	var subscribed atomic.Bool
	srv := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		ws.SetDeadline(time.Now().Add(4 * time.Second))
		if serve == nil || g.calls.Load() == 0 {
			t.Error("unexpected WebSocket connection")
			return
		}
		h := ws.Request().Header
		if h.Get("Authorization") != "test-token" || strings.TrimSuffix(h.Get("Origin"), "/") != "https://api.finam.ru" {
			t.Error("incorrect WebSocket handshake headers")
			return
		}
		var cmd struct {
			Action, Type, Token string
			Data                struct {
				Account string `json:"account_id"`
				Symbol  string
				Symbols []string
			}
		}
		if websocket.Message.Send(ws, `{"type":"EVENT","event_info":{"event":"HANDSHAKE_SUCCESS"}}`) != nil ||
			websocket.JSON.Receive(ws, &cmd) != nil || cmd.Action != "SUBSCRIBE" || cmd.Type != want || cmd.Token != "test-token" ||
			want == "ACCOUNT" && cmd.Data.Account != "account1" || want == "QUOTES" && !slices.Equal(cmd.Data.Symbols, []string{"AFLT@MISX"}) ||
			want == "ORDER_BOOK" && (cmd.Data.Symbol != "AFLT@MISX" || len(cmd.Data.Symbols) != 0 || cmd.Data.Account != "") {
			t.Error("incorrect subscription command")
			return
		}
		subscribed.Store(true)
		serve(ws)
	}))
	t.Cleanup(func() {
		srv.Close()
		if serve != nil && !subscribed.Load() {
			t.Error("fallback subscription missing")
		}
	})
	c.wsURL = "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	return c
}

func TestWebSocketQuoteFallback(t *testing.T) {
	c := fallbackClient(t, codes.Unavailable, "QUOTES", func(ws *websocket.Conn) {
		// Native protobuf JSON in a string, followed by a documented object delta.
		websocket.JSON.Send(ws, map[string]any{"type": "DATA", "subscription_type": "QUOTES",
			"payload": `{"quote":[{"symbol":"AFLT@MISX","timestamp":"2026-01-02T03:04:05Z","isDataSnapshot":true,"last":{"value":"31.8100"},"bid":{"value":"31.79"}}]}`})
		websocket.Message.Send(ws, `{"type":"DATA","subscription_type":"QUOTES","payload":{"quote":[{"symbol":"AFLT@MISX","timestamp":"2026-01-02T03:04:06Z","ask_time":"2026-01-02T03:04:06Z","ask":"31.83","bid":"0"}]}}`)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stop := errors.New("stop")
	var got []domain.Quote
	err := c.SubscribeQuote(ctx, []string{"AFLT@MISX"}, func(q domain.Quote) error {
		got = append(got, q)
		if len(got) == 2 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || len(got) != 2 {
		t.Fatalf("received %d quotes: %v", len(got), err)
	}
	a, b := got[0], got[1]
	if !a.IsDataSnapshot || a.Bid == nil || *a.Bid != "31.79" || b.IsDataSnapshot || b.Symbol != "AFLT@MISX" ||
		b.Last == nil || *b.Last != "31.8100" || b.Bid == nil || *b.Bid != "0" || b.Ask == nil || *b.Ask != "31.83" ||
		!b.Timestamp.After(a.Timestamp) || !b.AskTime.Equal(b.Timestamp) {
		t.Fatal("snapshot or partial update lost")
	}
}

func TestWebSocketAccountFallback(t *testing.T) {
	c := fallbackClient(t, codes.Unavailable, "ACCOUNT", func(ws *websocket.Conn) {
		websocket.JSON.Send(ws, map[string]any{"type": "DATA", "subscription_type": "ACCOUNT",
			"payload": `{"accountId":"account1","equity":{"value":"150.75"},"positions":[{"symbol":"AFLT@MISX","quantity":{"value":"10"}}],"cash":[{"currencyCode":"RUB","units":"100","nanos":15}],"portfolioMc":{"availableCash":{"value":"300.25"}}}`})
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stop := errors.New("stop")
	var a domain.Account
	err := c.SubscribeAccount(ctx, "account1", func(got domain.Account) error { a = got; return stop })
	if !errors.Is(err, stop) || a.ID != "account1" || a.Equity == nil || *a.Equity != "150.75" ||
		len(a.Positions) != 1 || a.Positions[0].Quantity == nil || *a.Positions[0].Quantity != "10" ||
		len(a.Cash) != 1 || a.Cash[0] != (domain.Money{Currency: "RUB", Units: 100, Nanos: 15}) ||
		a.Portfolio == nil || a.Portfolio.Kind != "MC" || a.Portfolio.AvailableCash == nil || *a.Portfolio.AvailableCash != "300.25" {
		t.Fatal("account snapshot lost in fallback", err)
	}
}

func TestWebSocketCancelIdleRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	closed := make(chan error, 1)
	c := fallbackClient(t, codes.Unavailable, "ACCOUNT", func(ws *websocket.Conn) {
		cancel()
		var msg string
		closed <- websocket.Message.Receive(ws, &msg)
	})
	err := c.SubscribeAccount(ctx, "account1", func(domain.Account) error { return errors.New("unexpected account") })
	if !errors.Is(err, context.Canceled) {
		t.Fatal("blocked read was not canceled", err)
	}
	select {
	case err := <-closed:
		var timeout net.Error
		if err == nil || errors.As(err, &timeout) && timeout.Timeout() {
			t.Fatal("cancel did not close the socket")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("socket still open")
	}
}

func TestWebSocketNoFallbackAfterDenial(t *testing.T) {
	c := fallbackClient(t, codes.PermissionDenied, "", nil)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, err := range []error{
		c.SubscribeAccount(ctx, "account1", func(domain.Account) error { return nil }),
		c.SubscribeQuote(ctx, []string{"AFLT@MISX"}, func(domain.Quote) error { return nil }),
		c.SubscribeOrderBook(ctx, "AFLT@MISX", func(domain.Depth) error { return nil }),
	} {
		if status.Code(err) != codes.PermissionDenied || strings.Contains(err.Error(), "private") {
			t.Fatal("denial hidden or exposed")
		}
	}
}

func TestWebSocketErrorsRedacted(t *testing.T) {
	for _, tc := range []struct {
		msg  string
		code codes.Code
	}{
		{`{"type":"ERROR","error_info":{"type":"UNAUTHENTICATED","message":"private test-token"}}`, codes.PermissionDenied},
		{`{"type":"ERROR","error_info":{"code":4029,"message":"private test-token"}}`, codes.ResourceExhausted},
		{`{"type":"ERROR","error_info":{"code":4030,"message":"private test-token"}}`, codes.ResourceExhausted},
		{`{"type":"DATA","subscription_type":"QUOTES","payload":{"error":{"code":123,"description":"private test-token"}}}`, codes.Unknown},
	} {
		c := fallbackClient(t, codes.Unavailable, "QUOTES", func(ws *websocket.Conn) { websocket.Message.Send(ws, tc.msg) })
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		err := c.SubscribeQuote(ctx, []string{"AFLT@MISX"}, func(domain.Quote) error { t.Error("quote emitted on error"); return nil })
		cancel()
		if status.Code(err) != tc.code || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "test-token") {
			t.Fatal("unsafe subscription error")
		}
	}
}
