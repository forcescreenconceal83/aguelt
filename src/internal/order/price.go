package order

import (
	"errors"
	"math/big"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

var (
	errPrice = errors.New("Укажите цену больше нуля.")
	errStep  = errors.New("Не удалось определить шаг цены.")
)

// For cash-priced shares and funds require a positive price, even when
// the account's PriceType would also allow a zero or negative value.
func positive(d *domain.Decimal) *big.Rat {
	r := portfolio.Rational(d)
	if r == nil || r.Sign() <= 0 {
		return nil
	}
	return r
}

type grid struct {
	low, threshold, high *big.Rat
}

func priceGrid(asset domain.Asset) (grid, error) {
	// Bound 10^decimals before allocating. At most 254 fractional digits
	// fit in a portfolio decimal after the leading "0.".
	if asset.MinStep > 0 && asset.Decimals >= 0 && asset.Decimals <= 254 {
		scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(asset.Decimals)), nil)
		return grid{low: new(big.Rat).SetFrac(big.NewInt(asset.MinStep), scale)}, nil
	}
	if p := asset.PriceStep; asset.MinStep == 0 && p != nil {
		g := grid{positive(p.Step), positive(p.ThresholdPrice), positive(p.StepFromThreshold)}
		if g.low != nil && g.threshold != nil && g.high != nil {
			return g, nil
		}
	}
	return grid{}, errStep
}

func (g grid) at(price *big.Rat) *big.Rat {
	if g.threshold != nil && price.Cmp(g.threshold) >= 0 {
		return g.high
	}
	return g.low
}

func (g grid) ticks(price *big.Rat) (*big.Int, error) {
	ticks := new(big.Rat).Quo(price, g.at(price))
	if !ticks.IsInt() {
		return nil, errors.New("Цена должна быть кратна шагу.")
	}
	return ticks.Num(), nil
}

// Step reports the tick at this price, even while editing an off-grid limit.
func Step(row portfolio.Row, price domain.Decimal) (domain.Decimal, error) {
	p := positive(&price)
	if p == nil {
		return "", errPrice
	}
	g, err := priceGrid(row.Asset)
	if err != nil {
		return "", err
	}
	step := portfolio.ExactDecimal(g.at(p))
	if step == nil {
		return "", errStep
	}
	return *step, nil
}

// firstTick returns the index of the first multiple of step at or above
// threshold. The threshold may fall between ticks on either price grid.
func firstTick(threshold, step *big.Rat) *big.Int {
	r := new(big.Rat).Quo(threshold, step)
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !r.IsInt() {
		n.Add(n, big.NewInt(1))
	}
	return n
}

// AdjustPrice counts actual ticks in either direction across a step change.
func (d Draft) AdjustPrice(row portfolio.Row, delta int64) (domain.Decimal, error) {
	if err := d.validate(row); err != nil {
		return "", err
	}
	if !d.Kind.HasLimit() {
		return "", errors.New("Цена задаётся только для лимитной заявки.")
	}
	return adjust(row, d.LimitPrice, delta)
}

func (d Draft) AdjustStop(row portfolio.Row, delta int64) (domain.Decimal, error) {
	if err := d.validate(row); err != nil {
		return "", err
	}
	if !d.Kind.HasStop() {
		return "", errPrice
	}
	return adjust(row, d.StopPrice, delta)
}

func adjust(row portfolio.Row, price domain.Decimal, delta int64) (domain.Decimal, error) {
	p := positive(&price)
	if p == nil {
		return "", errPrice
	}
	g, err := priceGrid(row.Asset)
	if err != nil {
		return "", err
	}
	index, err := g.ticks(p)
	if err != nil {
		return "", err
	}
	index.Add(index, big.NewInt(delta))
	step := g.at(p)
	if g.threshold != nil {
		// Make index 0 the first high tick, and -1 the last low tick.
		index.Sub(index, firstTick(g.threshold, step))
		step = g.low
		if index.Sign() >= 0 {
			step = g.high
		}
		index.Add(index, firstTick(g.threshold, step))
	}
	if index.Sign() <= 0 {
		return "", errPrice
	}
	next := portfolio.ExactDecimal(new(big.Rat).Mul(new(big.Rat).SetInt(index), step))
	if next == nil {
		return "", errors.New("Цена вне допустимого диапазона.")
	}
	return *next, nil
}
