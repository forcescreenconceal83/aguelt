// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package app

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func openTestMarket(t *testing.T, m *Model) *Browser {
	t.Helper()
	press(t, m, ActionY, FetchMarket, Market)
	w := &m.Market
	if !w.Loading || len(w.Visible()) != 0 {
		t.Fatal("expected an empty viewport until the first catalog arrives")
	}
	w.SetCatalog(catalog.New([]domain.Listing{
		{Symbol: "SBER@MISX", Ticker: "SBER", MIC: "MISX", Name: "Сбербанк", Type: "EQUITIES"},
		{Symbol: "SBER@RUSX", Ticker: "SBER", MIC: "RUSX", Name: "Сбербанк", Type: "EQUITIES"},
		{Symbol: "A@MISX", Ticker: "A", MIC: "MISX", Type: "EQUITIES"},
		{Symbol: "B@MISX", Ticker: "B", MIC: "MISX", Type: "EQUITIES"},
		{Symbol: "C@MISX", Ticker: "C", MIC: "MISX", Type: "BONDS"},
		{Symbol: "F@MISX", Ticker: "F", MIC: "MISX", Type: "FUNDS"},
	}), "")
	return w
}

func TestMarketViewportAndFavorites(t *testing.T) {
	m := Model{Page: Holdings, ViewOnly: true}
	w := openTestMarket(t, &m)
	for _, k := range []Key{Up, Down, Down, Down, Down, Down, Down, Down} {
		press(t, &m, k, None, Market)
		visible := w.Visible()
		if len(visible) != PageSize || w.Index < w.Offset || w.Index >= w.Offset+len(visible) || visible[w.Index-w.Offset] != w.selected() {
			t.Fatalf("invalid viewport offset %d, index %d", w.Offset, w.Index)
		}
	}
	if w.Index != 5 || w.Offset != 2 {
		t.Fatal("cursor did not stop at the last listing")
	}
	star := w.selected().Symbol
	press(t, &m, ActionY, SaveMarket, Market)
	press(t, &m, Next, None, Market)
	press(t, &m, Right, None, Market)
	if w.Tab != 1 || w.Group != 0 || w.Index != 0 || w.Offset != 0 || len(w.Visible()) != 1 || w.selected().Symbol != star {
		t.Fatal("favorites did not keep the full selected symbol")
	}
	press(t, &m, ActionY, SaveMarket, Market)
	press(t, &m, Accept, None, Market)
	press(t, &m, ActionY, None, Market)
	if w.Starred(star) || len(w.Visible()) != 0 || w.Index != 0 || w.Offset != 0 || m.Ticket.Active() {
		t.Fatal("removed favorite remained actionable")
	}
	press(t, &m, Prev, None, Market)
	press(t, &m, Left, None, Market)
	if w.Group != len(catalog.Groups)-1 || len(w.Results) != 0 {
		t.Fatal("group selection did not wrap to the empty last category")
	}
	press(t, &m, Right, None, Market)
	press(t, &m, Right, None, Market)
	if w.Group != 1 || len(w.Results) != 4 {
		t.Fatal("expected only equities")
	}
}

func TestMarketSearchKeyboard(t *testing.T) {
	m := Model{Page: Holdings}
	w := openTestMarket(t, &m)
	press(t, &m, Toggle, None, Market)
	for layout := range marketKeys {
		if w.Layout != layout || len(w.Keys()) != 5 {
			t.Fatal("unexpected keyboard layout")
		}
		for row, line := range w.Keys() {
			if utf8.RuneCountInString(line) != 8 {
				t.Fatalf("layout %d row %d does not have eight runes", layout, row)
			}
			for _, ch := range line {
				press(t, &m, Accept, None, Market)
				if w.Input != string(ch) {
					t.Fatalf("expected %q, got %q", ch, w.Input)
				}
				press(t, &m, Toggle, None, Market)
				press(t, &m, Right, None, Market)
			}
			press(t, &m, Down, None, Market)
		}
		press(t, &m, Next, None, Market)
	}
	press(t, &m, Prev, None, Market)
	press(t, &m, Left, None, Market)
	press(t, &m, Up, None, Market)
	if w.Layout != len(marketKeys)-1 || w.KeyRow != 4 || w.KeyCol != 7 {
		t.Fatal("backward keyboard wrap failed")
	}
	press(t, &m, Toggle, None, Market)
	press(t, &m, TextStart+'\n', None, Market)
	for range 41 {
		press(t, &m, TextStart+'ё', None, Market)
	}
	if w.Input != strings.Repeat("Ё", 40) {
		t.Fatal("native input did not enforce a rune limit")
	}
	press(t, &m, Back, None, Market)
	if w.Searching || w.Input != "" || w.Matches != nil || w.Query != "" || len(w.Recent) != 0 {
		t.Fatal("canceling search left a query or history entry")
	}
}

func TestMarketSearchAndBack(t *testing.T) {
	m := Model{Page: Holdings}
	w := openTestMarket(t, &m)
	press(t, &m, Toggle, None, Market)
	for _, ch := range "сбер" {
		press(t, &m, TextStart+Key(ch), None, Market)
	}
	if !w.Searching || len(w.Matches) != 2 || w.Query != "" {
		t.Fatal("search preview changed applied results")
	}
	press(t, &m, ActionY, None, Market)
	press(t, &m, Down, None, Market)
	press(t, &m, Toggle, None, Market)
	press(t, &m, Toggle, None, Market)
	press(t, &m, Back, None, Market)
	if w.Query != "СБЕР" || len(w.Results) != 2 || w.Index != 1 || len(w.Recent) != 0 {
		t.Fatal("canceling edits changed the committed search")
	}
	press(t, &m, Accept, SaveMarket, Instrument)
	if len(w.Recent) != 1 || w.Recent[0] != "SBER@RUSX" || m.Selected() != w.Recent[0] {
		t.Fatal("opening a search result lost its venue")
	}
	press(t, &m, Back, None, Market)
	if w.Index != 1 || w.Query == "" || w.Card.Symbol != "" {
		t.Fatal("back from card lost the selected search result")
	}
	press(t, &m, Back, None, Market)
	if w.Query != "" || len(w.Results) != 6 || w.Index != 0 {
		t.Fatal("back must clear search before leaving")
	}
	press(t, &m, Prev, None, Market)
	if w.Tab != 2 || len(w.Results) != 1 || w.selected().Symbol != w.Recent[0] {
		t.Fatal("missing recently opened instrument")
	}
	press(t, &m, Back, None, Holdings)
	press(t, &m, ActionY, None, Market)
	if w.Tab != 2 || w.selected().Symbol != "SBER@RUSX" {
		t.Fatal("lost recent selection when reopening the catalog")
	}
	press(t, &m, Back, None, Holdings)
	press(t, &m, Back, LeaveAccount, Accounts)
	if !reflect.DeepEqual(m.Market, Browser{}) {
		t.Fatal("market state crossed accounts")
	}
}

func TestMarketCardSurvivesPortfolioUpdates(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("SBER@MISX", "B@MISX"), Index: 1}
	w := openTestMarket(t, &m)
	press(t, &m, Accept, None, Instrument)
	const symbol = "SBER@MISX"
	m.SetPortfolio(samplePortfolio("B@MISX", "A@MISX"))
	if !m.MarketCard() || m.Selected() != symbol || m.Current().Position.Symbol != symbol || m.holding() != "B@MISX" {
		t.Fatal("a disappearing market position changed either selection")
	}
	w.Rows = map[string]portfolio.Row{symbol: {
		Position: domain.Position{Symbol: symbol}, Name: "market row",
		Asset:  domain.Asset{Symbol: symbol, Type: "EQUITIES", QuoteCurrency: "RUB", PriceCost: "1"},
		Params: domain.AssetParams{Symbol: symbol, AccountID: "one", IsTradable: new(true), Longable: &domain.TradeAvailability{Status: "AVAILABLE"}},
	}}
	m.SetPortfolio(samplePortfolio())
	if m.Current().Name != "market row" || m.Selected() != symbol {
		t.Fatal("empty holdings replaced the market card")
	}
	press(t, &m, Toggle, FetchOrder, Instrument)
	for attempt := range 2 {
		if !m.Ticket.FromMarket || m.Ticket.Draft.Symbol != symbol || m.Ticket.Draft.Side != order.Buy {
			t.Fatalf("attempt %d lost the selected market instrument", attempt+1)
		}
		if attempt == 0 {
			m.Ticket.Block("temporary failure")
			press(t, &m, Toggle, FetchOrder, Instrument)
		}
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Next, None, Instrument)
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Back, None, Instrument)
	press(t, &m, Back, None, Market)
	press(t, &m, Back, None, Holdings)
	if m.Selected() != "" || m.MarketCard() || m.Ticket.Active() || m.Enlarged {
		t.Fatal("market card left active controls in the empty portfolio")
	}
}

func TestMarketInfoAndListDoNotTrade(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("B@MISX")}
	w := openTestMarket(t, &m)
	press(t, &m, Accept, None, Instrument)
	press(t, &m, Next, None, Instrument)
	press(t, &m, Right, None, Instrument)
	press(t, &m, Toggle, SaveMarket, Instrument)
	for _, k := range []Key{OrdersKey, ActionY, Refresh} {
		press(t, &m, k, None, Instrument)
	}
	if !m.Info || m.InfoTab != 1 || !w.Starred("SBER@MISX") || m.Ticket.Active() || m.Book.Mode != 0 {
		t.Fatal("info controls affected the wrong instrument or opened an order")
	}
	press(t, &m, Back, None, Instrument)
	press(t, &m, Back, None, Market)
	press(t, &m, OrdersKey, FetchMarket, Market)
	for _, k := range []Key{Refresh, Accept, ActionY, Toggle} {
		press(t, &m, k, None, Market)
	}
	if !w.Loading || w.Searching || m.Book.Mode != 0 || m.Ticket.Active() {
		t.Fatal("input leaked during catalog reload")
	}
	press(t, &m, Back, None, Holdings)
	if m.Selected() != "B@MISX" {
		t.Fatal("market browsing lost portfolio selection")
	}
}

func TestMarketFavoriteLimit(t *testing.T) {
	m := Model{Page: Holdings}
	w := openTestMarket(t, &m)
	for i := range catalog.MaxFavorites {
		w.Favorites = append(w.Favorites, fmt.Sprintf("F%d@MISX", i))
	}
	press(t, &m, ActionY, None, Market)
	if w.Notice == "" || w.Starred(w.selected().Symbol) || len(w.Favorites) != catalog.MaxFavorites {
		t.Fatal("expected a full favorites notice without eviction")
	}
	w.Favorites[0] = w.selected().Symbol
	press(t, &m, ActionY, SaveMarket, Market)
	if len(w.Favorites) != catalog.MaxFavorites-1 || w.Notice != "" {
		t.Fatal("could not remove a favorite at capacity")
	}
}
