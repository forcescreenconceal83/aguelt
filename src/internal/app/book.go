// free signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"slices"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/order"
)

type BookMode uint8

const (
	OrderList BookMode = iota + 1
	OrderDetail
	ReviewCancel
	Placing
	Cancelling
	ReviewResolve
)

type Book struct {
	Mode             BookMode
	Rows             []order.State
	Index            int
	All              bool
	Current          order.State
	Loading, Unknown bool
	Updated          time.Time
	Message          string
}

func (b Book) Writing() bool { return b.Mode == Placing || b.Mode == Cancelling }

func (b *Book) Show(s order.State) {
	*b = Book{Mode: OrderDetail, Current: s, Unknown: s.Uncertain, All: b.All}
	if b.Unknown {
		b.Message = "Результат неизвестен. Сверьте заявки и сделки у брокера."
	}
}

// Keep the selection tied to an order even when a refresh reorders the list.
// The confirmation screens hold their own snapshot, independent of list updates.
func (b *Book) List(states []order.State, now time.Time) {
	var selected order.State
	if b.Index >= 0 && b.Index < len(b.Rows) {
		selected = b.Rows[b.Index]
	}
	rows := make([]order.State, 0, len(states))
	for _, s := range states {
		if b.All || s.Uncertain || !s.Status.Final() {
			rows = append(rows, s)
		}
	}
	slices.SortStableFunc(rows, func(a, c order.State) int {
		if a.Uncertain != c.Uncertain {
			if a.Uncertain {
				return -1
			}
			return 1
		}
		return c.At.Compare(a.At)
	})
	b.Rows, b.Loading, b.Message, b.Updated = rows, false, "", now
	b.Index = max(0, min(b.Index, len(rows)-1))
	for i, s := range rows {
		if selected.ID != "" && s.ID == selected.ID || selected.ID == "" && selected.ClientID != "" && s.ClientID == selected.ClientID {
			b.Index = i
			break
		}
	}
}

func (b *Book) listInput(k Key) Effect {
	switch k {
	case Back, OrdersKey:
		*b = Book{}
	case Prev, Next:
		*b = Book{Mode: OrderList, All: !b.All}
		return FetchBook
	case Up:
		b.Index--
	case Down:
		b.Index++
	case Left:
		b.Index -= PageSize
	case Right:
		b.Index += PageSize
	case Accept:
		if b.Index >= 0 && b.Index < len(b.Rows) {
			b.Show(b.Rows[b.Index])
			return FetchBook
		}
	case Refresh:
		return FetchBook
	}
	b.Index = max(0, min(b.Index, len(b.Rows)-1))
	return None
}

func (b *Book) input(k Key) Effect {
	if b.Mode == OrderList {
		return b.listInput(k)
	}
	if b.Mode != OrderDetail {
		return None
	}
	switch k {
	case Back:
		*b = Book{Mode: OrderList, All: b.All}
		return FetchBook
	case Refresh:
		return FetchBook
	case Toggle:
		if b.Loading {
			return None
		}
		if b.Unknown {
			b.Mode = ReviewResolve
		} else if b.Current.TriggeredID != "" {
			b.Show(order.State{AccountID: b.Current.AccountID, ID: b.Current.TriggeredID})
			return FetchBook
		}
	case Accept:
		if !b.Loading && !b.Unknown && b.Current.CanCancel() {
			b.Mode = ReviewCancel
			b.Message = ""
		}
	}
	return None
}

// A confirmation requires first moving off the safe default and then a
// separate button-down. Advance runs AFTER the platform's whole event batch,
// so releasing on a frame boundary cannot dispatch the action.
type Hold struct {
	Armed         bool
	Progress      int
	started, last time.Time
}

func (m *Model) reviewing() bool {
	return m.Book.Mode == ReviewCancel || m.Book.Mode == ReviewResolve || m.Book.Mode == 0 && m.Ticket.Stage == ReviewOrder
}

func (m *Model) reviewInput(k Key, now time.Time) Effect {
	h := &m.Hold
	switch k {
	case Right:
		*h = Hold{Armed: true}
	case Left:
		*h = Hold{}
	case Accept:
		if h.Armed {
			if h.started.IsZero() {
				h.started, h.last = now, now
			}
			return None
		}
		fallthrough
	case Back:
		*h = Hold{}
		if m.Book.Mode != 0 {
			m.Book.Mode = OrderDetail
			return FetchBook
		}
		m.Ticket.ReturnToEdit("")
	default:
		*h = Hold{}
	}
	return None
}

func (m *Model) AdvanceHold(now time.Time) Effect {
	h := &m.Hold
	if h.started.IsZero() {
		return None
	}
	if m.Security.Modal() || !m.reviewing() || m.Help || now.Before(h.last) || now.Sub(h.last) > 500*time.Millisecond {
		*h = Hold{}
		return None
	}
	h.last = now
	h.Progress = int(now.Sub(h.started) / (10 * time.Millisecond))
	if h.Progress < 100 {
		return None
	}
	*h = Hold{}
	switch m.Book.Mode {
	case ReviewCancel:
		return CancelTrade
	case ReviewResolve:
		return ResolveTrade
	default:
		if m.ExpireReviewQuote(now) {
			return None
		}
		return PlaceTrade
	}
}
