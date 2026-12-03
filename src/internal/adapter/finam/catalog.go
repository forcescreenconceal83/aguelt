// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc"
)

const (
	// Scope the increased gRPC receive limit to the catalog.
	catalogMaxBytes = 8 << 20
	indexPages      = 4
	indexTimeout    = 2 * time.Second
)

// Catalog returns active listings from Assets plus a best-effort selection
// of indices. Inclusion does not grant trading rights on a particular account.
func (c *Client) Catalog(ctx context.Context) ([]domain.Listing, error) {
	call, cancel, err := c.authorize(ctx, "", readRequest)
	if err != nil {
		return nil, err
	}
	defer cancel()
	rows, err := loadCatalog(call, c.assets)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return rows, err
}

func loadCatalog(ctx context.Context, service assets.AssetsServiceClient) ([]domain.Listing, error) {
	res, err := service.Assets(ctx, &assets.AssetsRequest{}, grpc.MaxCallRecvMsgSize(catalogMaxBytes))
	if err != nil {
		return nil, rpcError("Assets", err)
	}
	n := len(res.GetAssets())
	// Leave room for index listings without copying the entire directory.
	rows := make([]domain.Listing, 0, n+min(512, n))
	seen := make(map[string]bool, cap(rows))
	add := func(v *assets.Asset) {
		if v == nil || v.IsArchived || seen[v.Symbol] {
			return
		}
		// Finam tickers can themselves contain '@'. Only the final
		// separator identifies the venue.
		ticker, venue := domain.SplitSymbol(v.Symbol)
		if ticker == "" || venue == "" || ticker != v.Ticker || venue != v.Mic ||
			strings.TrimSpace(v.Symbol) != v.Symbol || strings.ContainsAny(v.Symbol, "\t\r\n\x00") {
			return
		}
		seen[v.Symbol] = true
		rows = append(rows, domain.Listing{Symbol: v.Symbol, Ticker: ticker, MIC: venue, Name: v.Name, ISIN: v.Isin, Type: v.Type})
	}
	for _, v := range res.GetAssets() {
		add(v)
	}
	if len(rows) == 0 {
		return nil, errors.New("Assets: empty catalog")
	}
	addIndices(ctx, service, add)
	return rows, nil
}

// AllAssets includes non-tradable indices, but has no type filter. Walking
// the whole directory is too costly on a handheld. Keep successful pages
// even if a later page fails. Never infer an index from a guessed ticker.
func addIndices(ctx context.Context, service assets.AssetsServiceClient, add func(*assets.Asset)) {
	ctx, cancel := context.WithTimeout(ctx, indexTimeout)
	defer cancel()
	var cursor int64
	var next time.Time
	for range indexPages {
		if wait := time.Until(next); wait > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		if ctx.Err() != nil {
			return
		}
		next = time.Now().Add(time.Minute / 200)
		res, err := service.AllAssets(ctx, &assets.AllAssetsRequest{OnlyActive: true, Cursor: cursor}, grpc.MaxCallRecvMsgSize(catalogMaxBytes))
		if err != nil || ctx.Err() != nil {
			return
		}
		for _, v := range res.GetAssets() {
			if v.GetType() == "INDICES" {
				add(v)
			}
		}
		if res.GetNextCursor() <= cursor {
			return
		}
		cursor = res.GetNextCursor()
	}
}
