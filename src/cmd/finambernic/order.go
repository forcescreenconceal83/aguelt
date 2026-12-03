// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// All calls are read-only, including the key permission check. A local
// estimate cannot reserve funds, guarantee execution or place an order.
type orderSource interface {
	CheckTradeAccess(context.Context, string) error
	GetAccount(context.Context, string) (domain.Account, error)
	GetAsset(context.Context, string, string) (domain.Asset, error)
	GetAssetParams(context.Context, string, string) (domain.AssetParams, error)
	LastQuote(context.Context, string) (domain.Quote, error)
}

type orderSnapshot struct {
	checkedAt time.Time
	row       portfolio.Row
	funds     order.Funds
	message   string
	denied    bool
}

func readOrderData(ctx context.Context, src orderSource, account, symbol string, allowNewPosition bool) orderSnapshot {
	if err := src.CheckTradeAccess(ctx, account); err != nil {
		switch {
		case errors.Is(err, finam.ErrTradingDenied):
			return orderSnapshot{message: "Ключ разрешает только просмотр. Для заявок нужен доступ к торговле.", denied: true}
		case errors.Is(err, finam.ErrAccountDenied):
			return orderSnapshot{message: "Этот счёт недоступен для текущего ключа.", denied: true}
		default:
			return orderSnapshot{message: "Не удалось проверить права ключа. Проверьте подключение."}
		}
	}
	// Limit concurrency to two reads and get a new quote close to the review.
	started := time.Now()
	var a domain.Account
	var item portfolio.Instrument
	var accountErr, assetErr, paramsErr, quoteErr error
	var wg sync.WaitGroup
	wg.Go(func() {
		a, accountErr = src.GetAccount(ctx, account)
		if accountErr == nil && ctx.Err() == nil {
			item.Quote, quoteErr = src.LastQuote(ctx, symbol)
		}
	})
	wg.Go(func() {
		item.Asset, assetErr = src.GetAsset(ctx, account, symbol)
		if assetErr == nil && ctx.Err() == nil {
			item.Params, paramsErr = src.GetAssetParams(ctx, account, symbol)
		}
	})
	wg.Wait()
	checkedAt := time.Now()
	switch {
	case ctx.Err() != nil || expired(started, checkedAt):
		return orderSnapshot{message: "Время ожидания истекло. Повторите проверку."}
	case accountErr != nil || a.ID != account:
		return orderSnapshot{message: "Не удалось обновить данные счёта."}
	case assetErr != nil || paramsErr != nil || item.Asset.Symbol != symbol || item.Params.Symbol != symbol || item.Params.AccountID != account:
		return orderSnapshot{message: "Не удалось получить параметры бумаги для этого счёта."}
	case quoteErr != nil || item.Quote.Symbol != symbol:
		return orderSnapshot{message: "Не удалось обновить котировку. Проверьте подключение."}
	}
	if !allowNewPosition {
		held := false
		for _, p := range a.Positions {
			if p.Symbol == symbol {
				held = true
				break
			}
		}
		if !held {
			return orderSnapshot{message: "В обновлённом портфеле этой позиции нет."}
		}
	}
	row := portfolio.MarketRow(a, domain.Listing{Symbol: symbol}, item)
	return orderSnapshot{checkedAt: checkedAt, row: row, funds: order.FundsFor(a, row)}
}

// Each load owns its mailbox. A late reply cannot reach another draft.
type orderLoad struct {
	account int
	symbol  string
	cancel  context.CancelFunc
	result  <-chan orderSnapshot
}

func (t *terminal) stopOrder() {
	if t.pending.cancel != nil {
		t.pending.cancel()
	}
	t.pending = orderLoad{}
}

func (t *terminal) loadOrder() {
	t.stopOrder()
	m := &t.model
	if t.current.broker == nil || m.Account < 0 || m.Account >= len(t.current.session.AccountIDs) || m.Selected() != m.Ticket.Draft.Symbol {
		m.Ticket.Block("Выберите инструмент в своём портфеле заново.")
		return
	}
	t.startOrder(t.current.broker, t.current.session.AccountIDs[m.Account])
}

func (t *terminal) startOrder(src orderSource, id string) {
	symbol := t.model.Ticket.Draft.Symbol
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	result := make(chan orderSnapshot, 1)
	t.pending = orderLoad{account: t.model.Account, symbol: symbol, cancel: cancel, result: result}
	allowNew := t.model.MarketCard() && t.model.Ticket.FromMarket && t.model.Ticket.Draft.Side == order.Buy
	go func() { result <- readOrderData(ctx, src, id, symbol, allowNew) }()
}

func (t *terminal) pollOrder(now time.Time) {
	p := t.pending
	if p.result == nil {
		return
	}
	m := &t.model
	if !m.Ticket.Loading() || m.Account != p.account || m.Selected() != p.symbol || m.Ticket.Draft.Symbol != p.symbol {
		t.stopOrder()
		return
	}
	select {
	case r := <-p.result:
		t.stopOrder()
		// A reply can arrive just after the frame sampled its clock.
		if now.Before(r.checkedAt) {
			now = time.Now()
		}
		if r.denied {
			m.Ticket.Block(r.message)
		} else if r.message != "" {
			m.Ticket.LoadFailed(r.message)
		} else if expired(r.checkedAt, now) {
			m.Ticket.LoadFailed(reviewExpired)
		} else {
			m.Ticket.SetSnapshot(r.row, r.funds, r.checkedAt)
		}
		t.dirty = true
	default:
	}
}
