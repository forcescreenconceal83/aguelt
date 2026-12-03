package finam

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/auth"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/keyfile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type catalogServer struct {
	assets.UnimplementedAssetsServiceServer
	resp *assets.AssetsResponse
	err  error
}

func (s *catalogServer) client(t *testing.T) *Client {
	return testClient(t, func(g *grpc.Server) {
		assets.RegisterAssetsServiceServer(g, s)
	}, grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(1)))
}

func catalogRequest(ctx context.Context, timeout time.Duration) bool {
	d, ok := ctx.Deadline()
	return ok && time.Until(d) <= timeout+time.Second &&
		slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"})
}

func (s *catalogServer) Assets(ctx context.Context, _ *assets.AssetsRequest) (*assets.AssetsResponse, error) {
	if !catalogRequest(ctx, requestTimeout) {
		return nil, status.Error(codes.Unauthenticated, "missing credentials or deadline")
	}
	return s.resp, s.err
}

func (s *catalogServer) AllAssets(ctx context.Context, r *assets.AllAssetsRequest) (*assets.AllAssetsResponse, error) {
	if !catalogRequest(ctx, indexTimeout) || !r.OnlyActive || r.OnlyDisabled || r.Cursor != 0 {
		return nil, status.Error(codes.InvalidArgument, "unexpected index request")
	}
	return &assets.AllAssetsResponse{Assets: []*assets.Asset{
		{Symbol: "I@B", Ticker: "I", Mic: "B", Type: "INDICES", Name: "Index"},
		{Symbol: "I@B", Ticker: "I", Mic: "B", Type: "INDICES"},
		{Symbol: "II@B", Ticker: "II", Mic: "B", Type: "INDICES", IsArchived: true},
		{Symbol: "X@B", Ticker: "X", Mic: "B", Type: "EQUITIES"},
	}}, nil
}

func TestCatalogExactSymbolsAndVenues(t *testing.T) {
	s := &catalogServer{resp: &assets.AssetsResponse{Assets: []*assets.Asset{
		{Symbol: "T@A", Ticker: "T", Mic: "A", Name: "Company", Isin: "ISIN", Type: "EQUITIES"},
		{Symbol: "T@A", Ticker: "T", Mic: "A"},
		{Symbol: "T@B", Ticker: "T", Mic: "B", Name: "Company", Isin: "ISIN", Type: "EQUITIES"},
		{Symbol: "BMW@DE@RUSX", Ticker: "BMW@DE", Mic: "RUSX"},
		{Symbol: "xy A@_B", Ticker: "xy A", Mic: "_B"},
		{Symbol: "OLD@A", Ticker: "OLD", Mic: "A", IsArchived: true},
		{Symbol: "BAD@A", Ticker: "BAD", Mic: "B"},
		{Symbol: "T@C", Ticker: "Y", Mic: "C"},
		{Symbol: "@A", Mic: "A"}, {Symbol: "T@", Ticker: "T"}, {},
	}}}
	c := s.client(t)
	c.access.session.AccountIDs = nil
	rows, err := c.Catalog(t.Context())
	want := []domain.Listing{
		{Symbol: "T@A", Ticker: "T", MIC: "A", Name: "Company", ISIN: "ISIN", Type: "EQUITIES"},
		{Symbol: "T@B", Ticker: "T", MIC: "B", Name: "Company", ISIN: "ISIN", Type: "EQUITIES"},
		{Symbol: "BMW@DE@RUSX", Ticker: "BMW@DE", MIC: "RUSX"},
		{Symbol: "xy A@_B", Ticker: "xy A", MIC: "_B"},
		{Symbol: "I@B", Ticker: "I", MIC: "B", Name: "Index", Type: "INDICES"},
	}
	if err != nil || !slices.Equal(rows, want) {
		t.Fatalf("unexpected catalog: %+v, %v", rows, err)
	}
}

func TestCatalogSanitizesPrimaryErrors(t *testing.T) {
	for _, s := range []*catalogServer{
		{resp: &assets.AssetsResponse{}},
		{err: status.Error(codes.Unavailable, "private data")},
	} {
		rows, err := s.client(t).Catalog(t.Context())
		if rows != nil || err == nil || strings.Contains(err.Error(), "private") || s.err != nil && status.Code(err) != codes.Unavailable {
			t.Fatal("empty or failed catalog was not handled safely")
		}
	}
}

type indexPagesClient struct {
	assets.AssetsServiceClient
	mode  string
	calls int
}

func (s *indexPagesClient) Assets(context.Context, *assets.AssetsRequest, ...grpc.CallOption) (*assets.AssetsResponse, error) {
	return &assets.AssetsResponse{Assets: []*assets.Asset{{Symbol: "T@A", Ticker: "T", Mic: "A"}}}, nil
}

func (s *indexPagesClient) AllAssets(ctx context.Context, r *assets.AllAssetsRequest, _ ...grpc.CallOption) (*assets.AllAssetsResponse, error) {
	s.calls++
	if r.Cursor != int64(s.calls-1)*100 {
		return nil, errors.New("wrong cursor")
	}
	if s.calls == 2 {
		switch s.mode {
		case "slow":
			<-ctx.Done()
			return nil, ctx.Err()
		case "error":
			return nil, status.Error(codes.Unavailable, "private")
		}
	}
	next := r.Cursor + 100
	if s.mode == "stuck" && s.calls == 2 {
		next = r.Cursor
	}
	return &assets.AllAssetsResponse{Assets: []*assets.Asset{
		{Symbol: "I@A", Ticker: "I", Mic: "A", Type: "INDICES"},
	}, NextCursor: next}, nil
}

func TestCatalogIndexBudgetAndFallback(t *testing.T) {
	for _, mode := range []string{"many", "slow", "error", "stuck", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newClient(nil, "test")
				c.access = access{token: "test-token", session: domain.Session{ReadOnly: true, ExpiresAt: time.Now().Add(time.Hour)}}
				s := &indexPagesClient{mode: mode}
				c.assets = s
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if mode == "cancel" {
					time.AfterFunc(100*time.Millisecond, cancel)
				}
				started := time.Now()
				rows, err := c.Catalog(ctx)
				if mode == "cancel" {
					if !errors.Is(err, context.Canceled) || rows != nil || s.calls != 1 {
						t.Fatal("did not stop after cancellation")
					}
					return
				}
				want := 2
				if mode == "many" {
					want = 4
				}
				if err != nil || s.calls != want || len(rows) != 2 || rows[0].Symbol != "T@A" || rows[1].Symbol != "I@A" || time.Since(started) > 2*time.Second {
					t.Fatalf("index enrichment lost listings or exceeded budget: calls=%d, elapsed=%v, error=%v", s.calls, time.Since(started), err)
				}
			})
		})
	}
}

type catalogProbe struct {
	assets.AssetsServiceClient
	rows, pages, bytes int
	elapsed            time.Duration
}

func (s *catalogProbe) Assets(ctx context.Context, req *assets.AssetsRequest, opts ...grpc.CallOption) (*assets.AssetsResponse, error) {
	started := time.Now()
	r, err := s.AssetsServiceClient.Assets(ctx, req, opts...)
	s.elapsed, s.rows, s.bytes = time.Since(started), len(r.GetAssets()), proto.Size(r)
	return r, err
}

func (s *catalogProbe) AllAssets(ctx context.Context, req *assets.AllAssetsRequest, opts ...grpc.CallOption) (*assets.AllAssetsResponse, error) {
	r, err := s.AssetsServiceClient.AllAssets(ctx, req, opts...)
	s.pages++
	s.bytes += proto.Size(r)
	return r, err
}

// Opt in by setting FINAMBERNIC_TEST_CATALOG_KEY_FILE to a local key file.
// Only Auth and public catalog requests are made. Log aggregate statistics
// without printing tokens, request metadata, identifiers or raw errors.
func TestCatalogLive(t *testing.T) {
	file := os.Getenv("FINAMBERNIC_TEST_CATALOG_KEY_FILE")
	if file == "" {
		t.Skip("live catalog test disabled")
	}
	key, err := keyfile.Read(file)
	if err != nil {
		t.Fatal("catalog test key unavailable")
	}
	conn, err := connect()
	if err != nil {
		t.Fatal("connection failed")
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(t.Context(), requestTimeout)
	token, err := auth.NewAuthServiceClient(conn).Auth(ctx, &auth.AuthRequest{Secret: key})
	cancel()
	if err != nil || token.GetToken() == "" {
		t.Fatal("authorization failed", status.Code(err))
	}
	probe := &catalogProbe{AssetsServiceClient: assets.NewAssetsServiceClient(conn)}
	ctx, cancel = context.WithTimeout(t.Context(), requestTimeout)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token.GetToken())
	runtime.GC()
	var before, loaded, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	rows, err := loadCatalog(ctx, probe)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal("catalog failed", status.Code(err))
	}
	runtime.ReadMemStats(&loaded)
	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&after)
	types := map[string]int{}
	for _, row := range rows {
		types[row.Type]++
	}
	t.Logf("Assets=%d in %v, index pages=%d, protobuf=%d B, total=%v, listings=%d, types=%v",
		probe.rows, probe.elapsed, probe.pages, probe.bytes, elapsed, len(rows), types)
	t.Logf("heap deltas after load=%d B, retained=%d B, allocated=%d B",
		int64(loaded.HeapAlloc)-int64(before.HeapAlloc), int64(after.HeapAlloc)-int64(before.HeapAlloc), loaded.TotalAlloc-before.TotalAlloc)
}
