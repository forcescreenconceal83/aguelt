package main

import (
	"context"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

// Only exact, unique matches are definitive. A missing row is not evidence
// that the broker rejected a command, even when the session has ended.
func matchIntent(want order.State, rows []order.State) int {
	// Older journals omitted validity. This terminal has only placed day
	// orders, but a cancellation may refer to an order from another client.
	if want.ID == "" && want.Uncertain && want.Validity == (order.Validity{}) {
		want.Validity = order.DayValidity(want.Kind)
	}
	index := -1
	for i, s := range rows {
		if want.ID != "" && s.ID != want.ID || want.ID == "" && (want.ClientID == "" || want.ClientID != s.ClientID) {
			continue
		}
		if !sameOrder(want, s) || s.Uncertain || index >= 0 || s.Status == 0 {
			return -1
		}
		if want.ID != "" && want.ClientID != "" && s.ClientID != want.ClientID {
			return -1
		}
		index = i
	}
	return index
}

func resolved(want, s order.State) bool {
	if want.ID == "" {
		return true
	}
	return s.Status.Final() || s.Status == order.PendingCancel
}

type bookReply struct {
	tradeResult
	rows   []order.State
	failed bool
}

func readList(ctx context.Context, src orderReader, j journal, account string) bookReply {
	pending, err := j.pending(account)
	if err != nil {
		return bookReply{failed: true, tradeResult: rejected(errJournal.Error())}
	}
	rows, err := src.GetOrders(ctx, account)
	if err != nil {
		return bookReply{failed: true, rows: pending, tradeResult: rejected("Нет обновлений. Проверьте сеть и повторите запрос.")}
	}
	for _, s := range rows {
		if s.AccountID != account {
			return bookReply{failed: true, tradeResult: rejected("Не удалось сверить счёт. Обновите список.")}
		}
	}
	for _, p := range pending {
		i := matchIntent(p, rows)
		if i >= 0 {
			if resolved(p, rows[i]) && j.clear(p) == nil {
				continue
			}
			rows[i] = p
		} else {
			rows = append(rows, p)
		}
	}
	return bookReply{rows: rows}
}

func readDetail(ctx context.Context, src orderReader, j journal, account string, s order.State) bookReply {
	failure := bookReply{failed: true, tradeResult: rejected("Не удалось обновить заявку. Проверьте статус у брокера.")}
	if s.AccountID != account {
		return failure
	}
	var r order.State
	if s.ID != "" {
		got, err := src.GetOrder(ctx, account, s.ID)
		if err != nil || got.AccountID != account || got.ID != s.ID {
			return failure
		}
		if s.Uncertain && matchIntent(s, []order.State{got}) != 0 {
			return failure
		}
		r = got
	} else {
		rows, err := src.GetOrders(ctx, account)
		if err != nil {
			return failure
		}
		i := matchIntent(s, rows)
		if i < 0 {
			return failure
		}
		r = rows[i]
	}
	if s.Uncertain {
		if !resolved(s, r) || j.clear(s) != nil {
			return failure
		}
	}
	return bookReply{tradeResult: tradeResult{state: r}}
}

type bookOperation struct {
	mode    app.BookMode
	account string
	cancel  context.CancelFunc
	reply   <-chan bookReply
}

func (t *terminal) stopBook() {
	if t.operation.cancel != nil {
		t.operation.cancel()
	}
	t.operation = bookOperation{}
	t.nextBook = time.Time{}
}

func (t *terminal) selectedAccount() string {
	i := t.model.Account
	if i < 0 || i >= len(t.current.session.AccountIDs) {
		return ""
	}
	return t.current.session.AccountIDs[i]
}

// Every command has its own mailbox. A result from a closed screen or
// previous login cannot affect a new screen, even for the same instrument.
func (t *terminal) runBook(account string, work func(context.Context) bookReply) {
	t.stopBook()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	ch := make(chan bookReply, 1)
	t.operation = bookOperation{mode: t.model.Book.Mode, account: account, cancel: cancel, reply: ch}
	t.model.Book.Loading = true
	t.dirty = true
	go func() { defer cancel(); ch <- work(ctx) }()
}

func (t *terminal) fetchBook() {
	b := &t.model.Book
	if b.Mode != app.OrderList && b.Mode != app.OrderDetail {
		return
	}
	account, src, j := t.selectedAccount(), t.current.broker, t.journal
	if src == nil || account == "" {
		b.Message = "Счёт недоступен."
		return
	}
	mode, s := b.Mode, b.Current
	t.runBook(account, func(ctx context.Context) bookReply {
		if mode == app.OrderList {
			return readList(ctx, src, j, account)
		}
		return readDetail(ctx, src, j, account, s)
	})
}

func (t *terminal) confirmTrade(action app.Effect) {
	m := &t.model
	b := &m.Book
	account, src, j := t.selectedAccount(), t.current.broker, t.journal
	if b.Writing() || t.operation.reply != nil {
		return
	}
	if account == "" || src == nil {
		if m.Ticket.Active() {
			m.Ticket.Block("Счёт недоступен.")
		} else {
			b.Mode, b.Message = app.OrderDetail, "Счёт недоступен."
		}
		return
	}
	switch action {
	case app.PlaceTrade:
		ticket := m.Ticket
		if b.Mode != 0 || ticket.Stage != app.ReviewOrder {
			return
		}
		if ticket.Row.Params.AccountID != account || m.Selected() != ticket.Draft.Symbol || m.Error != "" || m.Busy {
			m.Ticket.Block("Проверьте счёт и инструмент заново.")
			return
		}
		if expired(ticket.CheckedAt, time.Now()) {
			m.Ticket.ReturnToEdit("Проверка устарела. Нажмите X для новой проверки.")
			return
		}
		*b = app.Book{Mode: app.Placing, Current: order.State{Symbol: ticket.Draft.Symbol}}
		t.runBook(account, func(ctx context.Context) bookReply {
			return bookReply{tradeResult: submit(ctx, src, j, account, ticket)}
		})
	case app.CancelTrade:
		s := b.Current
		if b.Mode != app.ReviewCancel || b.Unknown || s.AccountID != account || !s.CanCancel() {
			return
		}
		b.Mode = app.Cancelling
		t.runBook(account, func(ctx context.Context) bookReply {
			return bookReply{tradeResult: cancelTrade(ctx, src, j, account, s)}
		})
	case app.ResolveTrade:
		s := b.Current
		if b.Mode != app.ReviewResolve || !s.Uncertain || s.AccountID != account {
			return
		}
		if err := j.clear(s); err != nil {
			b.Mode, b.Message = app.OrderDetail, errJournal.Error()
			return
		}
		*b = app.Book{Mode: app.OrderList, All: true}
		t.fetchBook()
	}
}

func (t *terminal) applyBook(r bookReply, now time.Time) {
	m := &t.model
	b := &m.Book
	b.Loading = false
	t.stopBook()
	t.dirty = true
	t.nextBook = now.Add(4 * time.Second)
	if r.failed {
		if b.Mode == app.OrderList && len(b.Rows) == 0 && len(r.rows) > 0 {
			b.List(r.rows, time.Time{})
		}
		b.Message = r.message
		t.nextBook = now.Add(15 * time.Second)
		return
	}
	switch b.Mode {
	case app.OrderList:
		b.List(r.rows, now)
	case app.OrderDetail:
		b.Show(r.state)
		b.Updated = now
	case app.Placing, app.Cancelling:
		if r.notSent {
			if b.Mode == app.Placing {
				*b = app.Book{}
				if m.Ticket.Stage == app.ReviewOrder {
					m.Ticket.ReturnToEdit(r.message)
				} else {
					*b = app.Book{Mode: app.OrderList, Message: r.message}
				}
			} else {
				if r.state.ID != "" {
					b.Current = r.state
				}
				b.Mode, b.Message = app.OrderDetail, r.message
			}
			return
		}
		if b.Mode == app.Placing {
			m.Ticket = app.Ticket{}
			m.Page, m.Enlarged, m.Info = app.Holdings, false, false
			m.Market.Card = domain.Listing{}
			m.Depth = app.Depth{}
		}
		b.Show(r.state)
		b.Updated = now
		if r.message != "" {
			b.Message = r.message
		}
		t.nextBook = now.Add(2 * time.Second)
	}
}

func (t *terminal) pollBook(now time.Time) {
	m := &t.model
	b := &m.Book
	if t.operation.reply != nil {
		if t.operation.mode != b.Mode || t.selectedAccount() != t.operation.account {
			t.stopBook()
			b.Loading = false
		} else {
			select {
			case r := <-t.operation.reply:
				cue := t.tradeSounds.reply(t.operation.account, b, r)
				t.applyBook(r, now)
				if cue != sound.Silent {
					t.play(cue)
				}
			default:
			}
		}
	} else if !t.nextBook.IsZero() && !now.Before(t.nextBook) && (b.Mode == app.OrderList || b.Mode == app.OrderDetail && (b.Unknown || !b.Current.Status.Final())) {
		t.fetchBook()
	}
	if m.ExpireReviewQuote(now) {
		t.dirty = true
	}
	before := m.Hold.Progress
	if action := m.AdvanceHold(now); action != app.None {
		t.confirmTrade(action)
		t.dirty = true
	}
	if before != m.Hold.Progress {
		t.dirty = true
	}
}
