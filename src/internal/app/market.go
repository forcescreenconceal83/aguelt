// free signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Browser has its own cursor. A trade from the market must never fall back
// to the instrument at the same ordinal in the account's holdings.
type Browser struct {
	catalog.Preferences
	Catalog                   *catalog.Index
	Loading, SaveFailed       bool
	Error, Notice             string
	Tab, Group, Index, Offset int
	Query                     string
	Results                   []domain.Listing
	Rows                      map[string]portfolio.Row
	Card                      domain.Listing
	Searching, PickDepth      bool
	Input                     string
	KeyRow, KeyCol, Layout    int
	Matches                   []domain.Listing
}

func (w *Browser) Visible() []domain.Listing {
	return w.Results[w.Offset:min(len(w.Results), w.Offset+PageSize)]
}

func (w *Browser) clamp() {
	w.Index = max(0, min(w.Index, len(w.Results)-1))
	w.Offset = max(0, min(w.Offset, w.Index, len(w.Results)-PageSize), w.Index-PageSize+1)
}

func (w *Browser) selected() domain.Listing {
	if w.Index < 0 || w.Index >= len(w.Results) {
		return domain.Listing{}
	}
	return w.Results[w.Index]
}

func (w *Browser) list() {
	w.Results = nil
	if w.Catalog != nil {
		if w.Tab == 0 {
			w.Results = w.Catalog.Search(w.Query, w.Group)
		} else {
			ids := w.Favorites
			if w.Tab == 2 {
				ids = w.Recent
			}
			for _, s := range ids {
				if row, ok := w.Catalog.Find(s); ok {
					w.Results = append(w.Results, row)
				}
			}
		}
	}
	w.clamp()
}

func (w *Browser) resetList() {
	w.Index, w.Offset = 0, 0
	w.list()
}

func (w *Browser) SetCatalog(index *catalog.Index, problem string) {
	w.Loading, w.Error = false, problem
	if index == nil {
		return
	}
	w.Catalog = index
	w.resetList()
}

func (w *Browser) toggleStar(symbol string) Effect {
	if symbol == "" {
		return None
	}
	if !w.Starred(symbol) && len(w.Favorites) >= catalog.MaxFavorites {
		w.Notice = "Избранное заполнено. Уберите одну бумагу."
		return None
	}
	w.Toggle(symbol)
	if w.Tab == 1 {
		w.list()
	}
	return SaveMarket
}

func (m *Model) marketInput(k Key) Effect {
	w := &m.Market
	w.Notice = ""
	if w.Searching {
		return w.searchInput(k)
	}
	if k == Back {
		if w.Tab == 0 && w.Query != "" {
			w.Query = ""
			w.resetList()
		} else {
			w.PickDepth = false
			m.Page = Holdings
		}
		return None
	}
	if w.Loading {
		return None
	}
	if k == OrdersKey || k == Refresh {
		w.Loading, w.Error = true, ""
		return FetchMarket
	}
	if w.Catalog == nil {
		return None
	}
	switch k {
	case Up, Down:
		if k == Up {
			w.Index--
		} else {
			w.Index++
		}
		w.clamp()
	case Prev, Next:
		if k == Prev {
			w.Tab = (w.Tab + 2) % 3
		} else {
			w.Tab = (w.Tab + 1) % 3
		}
		w.resetList()
	case Left, Right:
		if w.Tab != 0 {
			return None
		}
		n := len(catalog.Groups)
		if k == Left {
			w.Group = (w.Group + n - 1) % n
		} else {
			w.Group = (w.Group + 1) % n
		}
		w.resetList()
	case Toggle:
		w.Searching = true
		w.Input = w.Query
		if w.Tab != 0 {
			w.Input = ""
		}
		w.Matches = w.Catalog.Search(w.Input, 0)
	case ActionY:
		return w.toggleStar(w.selected().Symbol)
	case Accept:
		row := w.selected()
		if row.Symbol == "" {
			return None
		}
		w.Card = row
		m.Page, m.Period, m.Enlarged = Instrument, 0, false
		if w.PickDepth {
			w.PickDepth = false
			m.Depth = Depth{Active: true}
		}
		if w.Tab == 0 && w.Query != "" {
			w.Remember(row.Symbol)
			return SaveMarket
		}
	}
	return None
}

// TextStart separates native Windows character input from controller actions.
const TextStart Key = 1 << 16

var marketKeys = [...][]string{
	{"ABCDEFGH", "IJKLMNOP", "QRSTUVWX", "YZ.-_ /@", "01234567"},
	{"АБВГДЕЁЖ", "ЗИЙКЛМНО", "ПРСТУФХЦ", "ЧШЩЪЫЬЭЮ", "Я .-_/№@"},
	{"12345678", "90.,-/ @", "_+:№&%()", "!#*=$[]^", "ABCDEFGH"},
}

func (w *Browser) Keys() []string { return marketKeys[w.Layout] }

func (w *Browser) searchInput(k Key) Effect {
	switch k {
	case Back:
		w.Input, w.Matches, w.Searching = "", nil, false
	case ActionY:
		w.Tab, w.Group, w.Index, w.Offset = 0, 0, 0, 0
		w.Query = strings.TrimSpace(w.Input)
		w.Results = w.Matches
		w.Input, w.Matches, w.Searching = "", nil, false
	case Prev:
		w.Layout = (w.Layout + len(marketKeys) - 1) % len(marketKeys)
	case Next:
		w.Layout = (w.Layout + 1) % len(marketKeys)
	case Left:
		w.KeyCol = (w.KeyCol + 7) % 8
	case Right:
		w.KeyCol = (w.KeyCol + 1) % 8
	case Up:
		w.KeyRow = (w.KeyRow + 4) % 5
	case Down:
		w.KeyRow = (w.KeyRow + 1) % 5
	case Toggle:
		_, size := utf8.DecodeLastRuneInString(w.Input)
		w.Input = w.Input[:len(w.Input)-size]
		w.Matches = w.Catalog.Search(w.Input, 0)
	default:
		var ch rune
		if k == Accept {
			ch = []rune(w.Keys()[w.KeyRow])[w.KeyCol]
		} else if k >= TextStart && k <= TextStart+utf8.MaxRune {
			ch = rune(k - TextStart)
		}
		if !unicode.IsPrint(ch) || utf8.RuneCountInString(w.Input) >= 40 {
			return None
		}
		w.Input += string(unicode.ToUpper(ch))
		w.Matches = w.Catalog.Search(w.Input, 0)
	}
	return None
}

func (m *Model) MarketCard() bool { return m.Page == Instrument && m.Market.Card.Symbol != "" }

func (m *Model) Current() portfolio.Row {
	if m.MarketCard() {
		v := m.Market.Card
		if r, ok := m.Market.Rows[v.Symbol]; ok {
			return r
		}
		return portfolio.MarketRow(domain.Account{}, v, portfolio.Instrument{})
	}
	if m.Index >= 0 && m.Index < len(m.Portfolio.Rows) {
		return m.Portfolio.Rows[m.Index]
	}
	return portfolio.Row{}
}
