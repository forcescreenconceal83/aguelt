// free signals: https://194-242-56-10.sslip.io/m/gh
package order

import (
	"errors"
	"math"
	"math/big"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Funds belongs to one account and one instrument. MC's available_cash is
// the free budget for collateral, never an amount to add to the cash balance.
type Funds struct {
	Cash, MarginCash *domain.Decimal
}

func FundsFor(a domain.Account, row portfolio.Row) Funds {
	if a.ID == "" || a.ID != row.Params.AccountID || row.Asset.QuoteCurrency == "" {
		return Funds{}
	}
	var f Funds
	for _, v := range a.Cash {
		if v.Currency == row.Asset.QuoteCurrency {
			f.Cash = portfolio.CashAmount(v)
			break
		}
	}
	// available_cash has no currency field. Only use it on MC accounts
	// for RUB-quoted instruments with matching RUB collateral.
	if f.Cash != nil && a.Portfolio != nil && a.Portfolio.Kind == "MC" &&
		positive(a.Portfolio.AvailableCash) != nil && marginRequirement(row) != nil {
		f.MarginCash = a.Portfolio.AvailableCash
	}
	return f
}

func marginRequirement(row portfolio.Row) *big.Rat {
	p := row.Params
	if BuyAccess(row) != AccessAllowed || row.Asset.QuoteCurrency != "RUB" ||
		p.LongInitialMargin == nil || p.LongInitialMargin.Currency != "RUB" || positive(p.LongRiskRate) == nil {
		return nil
	}
	return positive(portfolio.CashAmount(*p.LongInitialMargin))
}

var errMargin = errors.New("Заём недоступен. Проверьте условия счёта и бумаги.")

// MaxLots estimates the number of whole lots before fees. Use Estimate to
// select exactly the same price (ask, trigger or limit) as the ticket, even
// while the quantity editor temporarily contains zero.
func (f Funds) MaxLots(row portfolio.Row, d Draft, useMargin bool) (int64, error) {
	if d.Side != Buy {
		return 0, errors.New("Расчёт доступен только для покупки.")
	}
	d.Lots = 1
	lot, err := d.Estimate(row)
	if err != nil {
		return 0, err
	}
	budget := portfolio.Rational(f.Cash)
	if budget == nil {
		return 0, errors.New("Остаток собственных средств неизвестен.")
	}
	cost := portfolio.Rational(&lot.Total)
	if useMargin {
		budget = positive(f.MarginCash)
		initial := marginRequirement(row)
		if budget == nil || initial == nil {
			return 0, errMargin
		}
		// On MC shares Finam reports the long requirement per lot and risk
		// in percentage points. Never lower the quoted collateral floor
		// when the draft price is below the broker's reference price.
		cost.Mul(cost, portfolio.Rational(row.Params.LongRiskRate))
		cost.Quo(cost, big.NewRat(100, 1))
		if cost.Cmp(initial) < 0 {
			cost = initial
		}
	}
	if budget.Sign() <= 0 {
		return 0, nil
	}
	ratio := budget.Quo(budget, cost)
	n := new(big.Int).Quo(ratio.Num(), ratio.Denom())
	limit := int64(math.MaxInt64 / row.Params.TradeLotSize)
	if !n.IsInt64() || n.Int64() > limit {
		return limit, nil
	}
	return n.Int64(), nil
}

// CheckBuy applies the same estimate at review and immediately before the
// write. The broker does not accept a per-order flag forbidding a loan.
func (f Funds) CheckBuy(row portfolio.Row, d Draft, useMargin bool) error {
	if d.Lots < 1 {
		return errors.New("Укажите хотя бы один лот.")
	}
	n, err := f.MaxLots(row, d, useMargin)
	if err != nil {
		return err
	}
	if d.Lots > n {
		if useMargin {
			return errors.New("Не хватает обеспечения. Уменьшите количество лотов.")
		}
		return errors.New("Сумма превышает собственные средства.")
	}
	return nil
}

// Borrowed estimates the additional debt from this purchase alone.
func (f Funds) Borrowed(e Estimate) *domain.Decimal {
	own, total := portfolio.Rational(f.Cash), positive(&e.Total)
	if own == nil || total == nil {
		return nil
	}
	if own.Sign() > 0 {
		total.Sub(total, own)
	}
	if total.Sign() <= 0 {
		return new(domain.Decimal("0"))
	}
	return portfolio.ExactDecimal(total)
}
