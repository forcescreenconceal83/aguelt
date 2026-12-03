// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
// Package analytics builds account-scoped estimates from read-only snapshots.
package analytics

import (
	"math/big"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type Result struct {
	Total                      *domain.Decimal
	TotalProblem, ChartProblem string
	Points                     []Point
}

// Points run from the initial balance to the current snapshot. Change
// excludes external flows and withheld tax. Added is money paid in that day.
type Point struct {
	At                   time.Time
	Value, Change, Added *domain.Decimal
}

// Series rebases the selected window, without accumulating pre-window gains
// or treating deposits as earnings. Time-weighted returns assume deposits at
// the start and withdrawals at the end of each Moscow calendar day.
func (r Result) Series(days, metric int) []Point {
	if days < 1 || len(r.Points) < 2 {
		return nil
	}
	data := r.Points[max(0, len(r.Points)-days-1):]
	if metric == 0 {
		out := append([]Point(nil), data...)
		out[0].Change = nil
		return out
	}
	out := make([]Point, len(data))
	profit, growth := new(big.Rat), big.NewRat(1, 1)
	for i, pt := range data {
		out[i] = pt
		if i == 0 {
			out[i].Value = new(domain.Decimal("0"))
			out[i].Change = nil
			continue
		}
		change := portfolio.Rational(pt.Change)
		if change == nil {
			return nil
		}
		if metric == 1 {
			out[i].Value = portfolio.ExactDecimal(profit.Add(profit, change))
			continue
		}
		base := portfolio.Rational(data[i-1].Value)
		added := portfolio.Rational(pt.Added)
		if base == nil || added == nil || base.Add(base, added).Sign() <= 0 {
			return nil
		}
		factor := new(big.Rat).Add(big.NewRat(1, 1), change.Quo(change, base))
		if factor.Sign() < 0 {
			return nil
		}
		growth.Mul(growth, factor)
		n := new(big.Rat).Sub(growth, big.NewRat(1, 1))
		out[i].Value = new(domain.Decimal(n.Mul(n, big.NewRat(100, 1)).FloatString(8)))
	}
	return out
}
