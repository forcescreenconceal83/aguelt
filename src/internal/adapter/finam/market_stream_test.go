// free signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	md "github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type quoteStreamServer struct {
	md.UnimplementedMarketDataServiceServer
	symbols []string
	batches []*md.SubscribeQuoteResponse
	stopped chan struct{}
}

func (s *quoteStreamServer) register(g *grpc.Server) {
	md.RegisterMarketDataServiceServer(g, s)
}

func (s *quoteStreamServer) SubscribeQuote(req *md.SubscribeQuoteRequest, stream grpc.ServerStreamingServer[md.SubscribeQuoteResponse]) error {
	if !slices.Equal(req.Symbols, s.symbols) {
		return status.Error(codes.InvalidArgument, "unexpected symbols")
	}
	if len(metadata.ValueFromIncomingContext(stream.Context(), "authorization")) != 1 {
		return status.Error(codes.Unauthenticated, "expected one authorization header")
	}
	for _, batch := range s.batches {
		if err := stream.Send(batch); err != nil {
			return err
		}
	}
	if s.stopped != nil {
		<-stream.Context().Done()
		close(s.stopped)
	}
	return nil
}

func (s *quoteStreamServer) LastQuote(ctx context.Context, req *md.QuoteRequest) (*md.QuoteResponse, error) {
	if req.Symbol != "AFLT@MISX" || len(metadata.ValueFromIncomingContext(ctx, "authorization")) != 1 {
		return nil, status.Error(codes.InvalidArgument, "unexpected baseline request")
	}
	return &md.QuoteResponse{Symbol: req.Symbol, Quote: &md.Quote{Last: marketDecimal("31.8100")}}, nil
}

func TestSubscribeQuoteAssemblesPerSymbolAndCancels(t *testing.T) {
	const a, b = "AFLT@MISX", "SBER@MISX"
	server := &quoteStreamServer{
		symbols: []string{a, b},
		batches: []*md.SubscribeQuoteResponse{
			{Quote: []*md.Quote{
				{Symbol: a, IsDataSnapshot: true, Timestamp: &timestamppb.Timestamp{Seconds: 100}, Last: marketDecimal("31.80"), Bid: marketDecimal("31.79")},
				{Symbol: a, Timestamp: &timestamppb.Timestamp{Seconds: 99}, Bid: marketDecimal("22")},
				{Symbol: a, IsDataSnapshot: true, Timestamp: &timestamppb.Timestamp{Seconds: 99}, Last: marketDecimal("22")},
				{Symbol: b, IsDataSnapshot: true, Last: marketDecimal("300")},
			}},
			{Quote: []*md.Quote{
				{Symbol: a, Bid: marketDecimal("0")},
				{Symbol: b, Last: marketDecimal("301")},
			}},
		},
		stopped: make(chan struct{}),
	}
	client := testClient(t, server.register)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var got []domain.Quote
	err := client.SubscribeQuote(ctx, []string{a, b, a}, func(q domain.Quote) error {
		got = append(got, q)
		if len(got) == 3 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(got) != 3 {
		t.Fatalf("got %d updates, error %v", len(got), err)
	}
	if got[0].Symbol != a || *got[0].Bid != "31.79" || got[1].Symbol != b || *got[1].Last != "300" ||
		got[2].Symbol != a || got[2].IsDataSnapshot || *got[2].Bid != "0" || *got[2].Last != "31.80" {
		t.Fatalf("unexpected stream values: %+v", got)
	}
	select {
	case <-server.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not reach server")
	}
}

func TestSubscribeQuoteFirstDeltaGetsBaselineAndCallbackStops(t *testing.T) {
	const symbol = "AFLT@MISX"
	server := &quoteStreamServer{
		symbols: []string{symbol},
		batches: []*md.SubscribeQuoteResponse{{Quote: []*md.Quote{{Symbol: symbol, Bid: marketDecimal("31.8")}}}},
	}
	client := testClient(t, server.register)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	stop := errors.New("stop")
	err := client.SubscribeQuote(ctx, server.symbols, func(q domain.Quote) error {
		if q.Symbol != symbol || q.Last == nil || *q.Last != "31.8100" || q.Bid == nil || *q.Bid != "31.8" {
			t.Fatalf("missing baseline or delta: %+v", q)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatalf("callback error did not propagate: %v", err)
	}
}

func TestSubscribeQuoteRedactsStreamError(t *testing.T) {
	server := &quoteStreamServer{
		symbols: []string{"AFLT@MISX"},
		batches: []*md.SubscribeQuoteResponse{{Error: &md.StreamError{Code: 123, Description: "private detail"}}},
	}
	client := testClient(t, server.register)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	err := client.SubscribeQuote(ctx, server.symbols, func(domain.Quote) error { return errors.New("unexpected callback") })
	if err == nil || !strings.Contains(err.Error(), "123") || strings.Contains(err.Error(), "private") {
		t.Fatalf("unexpected stream error: %v", err)
	}
}
