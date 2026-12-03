// free signals: https://194-242-56-10.sslip.io/m/gh
package run

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
)

type permissionSource struct {
	*testSource
	requests int
}

func (s *permissionSource) GetAsset(_ context.Context, id, symbol string) (domain.Asset, error) {
	return domain.Asset{Symbol: symbol, Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1"}, nil
}

func (s *permissionSource) GetAssetParams(_ context.Context, id, symbol string) (domain.AssetParams, error) {
	s.requests++
	p := domain.AssetParams{Symbol: symbol, AccountID: id, TradeLotSize: 10, IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}}
	switch s.requests {
	case 2:
		return p, errors.New("temporary error")
	case 3:
		p.Longable.Status = "ACCOUNT_NOT_APPROVED"
	}
	return p, nil
}

func TestVisiblePurchasePermissionRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &permissionSource{testSource: fixture("first")}
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		m := &app.Model{Page: app.Holdings}
		poll(f, m)
		m.Handle(app.ActionY)
		const sym = "A@MISX"
		m.Market.SetCatalog(catalog.New([]domain.Listing{{Symbol: sym, Ticker: "A", MIC: "MISX", Type: "EQUITIES"}}), "")
		poll(f, m)
		settle(f, m)
		for i, want := range []order.Access{order.AccessAllowed, order.AccessUnknown, order.AccessDenied, order.AccessAllowed} {
			if i != 0 {
				time.Sleep(time.Minute)
				poll(f, m)
				poll(f, m)
			}
			if got := order.BuyAccess(m.Market.Rows[sym]); got != want || s.requests != i+1 {
				t.Fatalf("refresh %d access=%v expected=%v requests=%d", i, got, want, s.requests)
			}
		}
	})
}

func TestMarketSubscriptionsFollowVisibleRowsAndCard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := fixture("first")
		f := Start(t.Context(), s, "first", once)
		defer f.Close()
		m := &app.Model{Page: app.Holdings}
		poll(f, m)
		m.Handle(app.ActionY)
		var listings []domain.Listing
		for _, ticker := range []string{"A", "B", "C", "D", "E"} {
			listings = append(listings, domain.Listing{Ticker: ticker, MIC: "MISX", Symbol: ticker + "@MISX", Type: "EQUITIES"})
		}
		m.Market.SetCatalog(catalog.New(listings), "")
		poll(f, m)
		settle(f, m)
		list := receive(t, s.quotes)
		if !slices.Equal(list.symbols, []string{"A@MISX", "B@MISX", "C@MISX", "D@MISX"}) || len(s.bars) != 4 {
			t.Fatal("expected data only for visible instruments")
		}
		m.Handle(app.Down)
		m.Handle(app.Accept)
		poll(f, m)
		settle(f, m)
		card := receive(t, s.quotes)
		if list.ctx.Err() == nil || !slices.Equal(card.symbols, []string{"B@MISX"}) {
			t.Fatal("opening a card should replace the list subscription")
		}
		receive(t, s.accounts).in <- domain.Account{ID: "first", Positions: []domain.Position{{Symbol: "OTHER@MISX"}}}
		poll(f, m)
		settle(f, m)
		if m.Selected() != "B@MISX" || m.Current().Position.Symbol != "B@MISX" || card.ctx.Err() != nil {
			t.Fatal("account update displaced the market card")
		}
		m.Handle(app.Back)
		poll(f, m)
		settle(f, m)
		reopened := receive(t, s.quotes)
		if card.ctx.Err() == nil || !slices.Equal(list.symbols, reopened.symbols) || m.Market.Index != 1 {
			t.Fatal("back should restore the market selection")
		}
		m.Handle(app.Back)
		poll(f, m)
		settle(f, m)
		if reopened.ctx.Err() == nil || !slices.Equal(receive(t, s.quotes).symbols, []string{"OTHER@MISX"}) {
			t.Fatal("market subscription survived return to portfolio")
		}
	})
}
