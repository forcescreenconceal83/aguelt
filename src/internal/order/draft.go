// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
// Package order calculates local estimates. It has no broker connection.
package order

import (
	"errors"
	"math"
	"math/big"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type Side uint8

const (
	Buy Side = iota + 1
	Sell
)

type Kind uint8

const (
	Limit Kind = iota + 1
	Market
	Stop
	StopLimit
	MultiLeg
	Protection
)

type Draft struct {
	Symbol     string
	Side       Side
	Kind       Kind
	Lots       int64
	LimitPrice domain.Decimal
	StopPrice  domain.Decimal
	Condition  Condition
}

// Estimate is in quote currency before commissions. A market estimate uses
// the best opposing price only and makes no assumption about available depth.
type Estimate struct {
	Units        int64
	Price, Total domain.Decimal
}

func (d Draft) opposite(q domain.Quote) *domain.Decimal {
	if d.Side == Sell {
		return q.Bid
	}
	return q.Ask
}

// New seeds the limit once. A later quote never changes a user's limit.
func New(row portfolio.Row, side Side) (Draft, error) {
	d := Draft{Symbol: row.Position.Symbol, Side: side, Kind: Limit, Lots: 1}
	for _, p := range []*domain.Decimal{d.opposite(row.Quote), row.Quote.Last, row.Price, row.Position.CurrentPrice} {
		if positive(p) != nil {
			d.LimitPrice = *p
			break
		}
	}
	if _, err := d.Estimate(row); err != nil {
		return Draft{}, err
	}
	return d, nil
}

func (d Draft) validate(row portfolio.Row) error {
	if d.Symbol == "" || d.Symbol != row.Position.Symbol || d.Symbol != row.Asset.Symbol ||
		d.Symbol != row.Params.Symbol || row.Params.AccountID == "" ||
		((row.Quote.Symbol != "" || row.Quote.HasPrice()) && d.Symbol != row.Quote.Symbol) {
		return errors.New("Проверьте данные инструмента и счёта.")
	}
	if d.Side != Buy && d.Side != Sell || d.Kind < Limit || d.Kind > StopLimit {
		return errors.New("Проверьте сторону и тип заявки.")
	}
	if err := CheckAccess(row, d.Side); err != nil {
		return err
	}
	if row.Currency != "" && row.Currency != row.Asset.QuoteCurrency {
		return errors.New("Валюты цены и инструмента различаются.")
	}
	if row.Params.TradeLotSize <= 0 {
		return errors.New("Финам не указал размер торгового лота.")
	}
	return nil
}

func (d Draft) Estimate(row portfolio.Row) (Estimate, error) {
	if err := d.validate(row); err != nil {
		return Estimate{}, err
	}
	if d.Lots <= 0 {
		return Estimate{}, errors.New("Укажите хотя бы один лот.")
	}
	if d.Lots > math.MaxInt64/row.Params.TradeLotSize {
		return Estimate{}, errors.New("Слишком большой объём заявки.")
	}
	units := d.Lots * row.Params.TradeLotSize
	qty := new(big.Rat).SetInt64(units)
	if d.Side == Sell {
		position := positive(row.Position.Quantity)
		if position == nil || position.Cmp(qty) < 0 {
			return Estimate{}, errors.New("Для продажи недостаточно бумаг в позиции.")
		}
	}
	price := &d.LimitPrice
	if d.Kind == Market {
		if d.Condition != 0 || d.StopPrice != "" {
			return Estimate{}, errors.New("Уберите условие активации рыночной заявки.")
		}
		price = d.opposite(row.Quote)
	} else if d.Kind == Stop {
		price = &d.StopPrice
	}
	p := positive(price)
	if p == nil {
		if d.Kind == Market {
			if d.Side == Buy {
				return Estimate{}, errors.New("Нет цены предложения для покупки.")
			}
			return Estimate{}, errors.New("Нет цены спроса для продажи.")
		}
		return Estimate{}, errPrice
	}
	if d.Kind.HasLimit() || d.Kind.HasStop() {
		g, err := priceGrid(row.Asset)
		if err != nil {
			return Estimate{}, err
		}
		if err := checkPrices(d.Kind, d.LimitPrice, d.StopPrice, d.Condition); err != nil {
			return Estimate{}, err
		}
		if d.Kind.HasStop() {
			if _, err := g.ticks(positive(&d.StopPrice)); err != nil {
				return Estimate{}, err
			}
		}
		if _, err := g.ticks(p); err != nil {
			return Estimate{}, err
		}
	}
	total := portfolio.ExactDecimal(qty.Mul(qty, p))
	if total == nil {
		return Estimate{}, errors.New("Сумма заявки слишком велика.")
	}
	return Estimate{Units: units, Price: *price, Total: *total}, nil
}
