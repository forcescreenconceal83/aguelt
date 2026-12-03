// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package portfolio

import (
	"math/big"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

// Percent is rounded only for display. A missing or non-positive base
// cannot be represented as a meaningful percentage.
func percent(part, base *big.Rat) *domain.Decimal {
	if part == nil || base == nil || base.Sign() <= 0 {
		return nil
	}
	ratio := new(big.Rat).Quo(part, base)
	return new(domain.Decimal(ratio.Mul(ratio, big.NewRat(100, 1)).FloatString(2)))
}

// EquityShare measures the contribution of open positions to current
// equity. It is not a time-weighted investment return.
func (p Portfolio) EquityShare(income *domain.Decimal, currency string) *domain.Decimal {
	if currency == "" || currency != p.Currency {
		return nil
	}
	return percent(Rational(income), Rational(p.Equity))
}

func (r Row) Income(allTime bool) *domain.Decimal {
	if allTime {
		return r.Position.UnrealizedPnL
	}
	return r.Position.DailyPnL
}

// IncomePercent uses only prices from the same broker snapshot as the PnL.
// The approximate daily base is the position value before today's change.
func (r Row) IncomePercent(allTime bool) *domain.Decimal {
	p := r.Position
	price, currency := p.CurrentPrice, p.CurrentPriceCurrency
	if allTime {
		price, currency = p.AveragePrice, p.AveragePriceCurrency
	}
	value, quantity, income := Rational(price), Rational(p.Quantity), Rational(r.Income(allTime))
	if income == nil || value == nil || value.Sign() <= 0 || quantity == nil || quantity.Sign() <= 0 ||
		currency == "" || currency != r.Asset.QuoteCurrency || currency != r.Currency {
		return nil
	}
	value.Mul(value, quantity)
	if !OrdinaryPrice(r.Asset) {
		// Finam quotes these bonds in percent of par. Require the price
		// multiplier to confirm the nominal scale before using it.
		bond := r.Asset.Bond
		if bond == nil || r.Venue != "MISX" || currency != "RUB" || bond.Currency != "%" {
			return nil
		}
		face, cost := Rational(bond.FaceValue), Rational(&r.Asset.PriceCost)
		if face == nil || face.Sign() <= 0 || cost == nil || cost.Sign() <= 0 {
			return nil
		}
		scale := face.Quo(face, big.NewRat(100, 1))
		delta := cost.Quo(cost, scale)
		delta.Sub(delta, big.NewRat(1, 1))
		if delta.Abs(delta).Cmp(big.NewRat(1, 1<<50)) > 0 {
			return nil
		}
		value.Mul(value, scale)
	}
	if !allTime {
		value.Sub(value, income)
	}
	return percent(income, value)
}
