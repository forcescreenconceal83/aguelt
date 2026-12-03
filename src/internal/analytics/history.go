// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package analytics

import (
	"math/big"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

var moscow = time.FixedZone("MSK", 3*3600)

const (
	incomplete   = "Неполная история операций."
	noPrices     = "Не хватает цен закрытия."
	unknownUnits = "Не удалось оценить все инструменты в рублях."
)

func day(at time.Time) time.Time {
	local := at.In(moscow)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, moscow)
}

// Start is the baseline close preceding 30 full Moscow days and today.
func Start(a domain.Account, at time.Time) time.Time {
	start := day(at).AddDate(0, 0, -31)
	if a.OpenAccountDate != nil && start.Before(day(*a.OpenAccountDate)) {
		start = day(*a.OpenAccountDate)
	}
	return start
}

// A signed external movement affects account value but is excluded from
// pre-tax performance. Income and commissions already affect account equity.
func movement(op domain.Transaction) (amount *big.Rat, external bool) {
	if op.At.IsZero() || op.Change == nil || op.Change.Currency != "RUB" || op.TransferQty != nil && !op.TransferQty.IsZero() {
		return nil, false
	}
	n := portfolio.Rational(portfolio.CashAmount(*op.Change))
	if n == nil {
		return nil, false
	}
	switch op.Category {
	case "DEPOSIT":
		if n.Sign() < 0 {
			return nil, false
		}
	case "WITHDRAW":
		if n.Sign() > 0 {
			return nil, false
		}
	case "TAX", "TRANSFER":
		// The API reports a withheld tax with a negative sign.
	case "INCOME", "COMMISSION", "OUTCOMES", "FINE":
		return n, false
	default:
		return nil, false
	}
	return n, true
}

// Lifetime is a cash-flow estimate, not the broker's unrealized_profit.
// Check the first non-trade timestamp: history can start at the first trade
// and omit a deposit preceding it. A transfer of securities is not cash.
func Lifetime(a domain.Account, tx []domain.Transaction) (*domain.Decimal, string) {
	equity := portfolio.Rational(a.Equity)
	if a.Portfolio == nil || a.Portfolio.Kind != "MC" || equity == nil {
		return nil, unknownUnits
	}
	if a.FirstNonTradeDate == nil || len(tx) == 0 {
		return nil, incomplete
	}
	first := tx[0].At
	for _, op := range tx {
		if op.At.Before(first) {
			first = op.At
		}
		n, external := movement(op)
		if n == nil {
			return nil, "Не все операции можно учесть."
		}
		if external {
			equity.Sub(equity, n)
		}
	}
	if !first.Equal(*a.FirstNonTradeDate) {
		return nil, incomplete
	}
	if d := portfolio.ExactDecimal(equity); d != nil {
		return d, ""
	}
	return nil, incomplete
}

type closingPrices map[string]map[time.Time]*big.Rat

func (p closingPrices) close(symbol string, at time.Time) *big.Rat {
	// No candle on a non-trading day. Never fill backwards from a future
	// price or carry an old quote indefinitely across a suspension.
	for i := 0; i <= 12; i++ {
		if v := p[symbol][at.AddDate(0, 0, -i)]; v != nil {
			return v
		}
	}
	return nil
}

// Reconstruct walks back from the broker's equity. Undo each execution's
// cash and securities legs together, then revalue the remaining units at
// the preceding close. The residual includes accrued interest at snapshot
// time; historical changes in accrued interest are not available here.
func Reconstruct(a domain.Account, at time.Time, tx []domain.Transaction, trades []domain.Trade, assets map[string]domain.Asset, bars map[string][]domain.Candle) ([]Point, string) {
	equity := portfolio.Rational(a.Equity)
	if at.IsZero() || a.Portfolio == nil || a.Portfolio.Kind != "MC" || equity == nil {
		return nil, unknownUnits
	}
	start, end := Start(a, at), day(at)
	if !start.Before(end) {
		return nil, "Пока нет двух дней для сравнения."
	}
	for _, v := range a.Cash {
		if v.Currency != "RUB" && (v.Units != 0 || v.Nanos != 0) {
			return nil, unknownUnits
		}
	}
	from := start.AddDate(0, 0, 1)
	flows := map[time.Time][]domain.Transaction{}
	for _, op := range tx {
		if op.At.IsZero() || op.At.After(at) {
			return nil, incomplete
		}
		if !op.At.Before(from) {
			k := day(op.At)
			flows[k] = append(flows[k], op)
		}
	}
	fills := map[time.Time][]domain.Trade{}
	for _, t := range trades {
		if t.At.IsZero() || t.At.After(at) {
			return nil, incomplete
		}
		if !t.At.Before(from) {
			k := day(t.At)
			fills[k] = append(fills[k], t)
		}
	}
	prices := closingPrices{}
	factors := map[string]*big.Rat{}
	for symbol, asset := range assets {
		if asset.QuoteCurrency != "RUB" || asset.Symbol != symbol || symbol == "" {
			continue
		}
		factors[symbol] = PriceFactor(asset)
		series := map[time.Time]*big.Rat{}
		for _, c := range bars[symbol] {
			if v := portfolio.Rational(c.Close); v != nil && v.Sign() > 0 {
				series[day(c.Timestamp)] = v
			}
		}
		prices[symbol] = series
	}
	units := map[string]*big.Rat{}
	cash := new(big.Rat).Set(equity)
	for _, p := range a.Positions {
		q := portfolio.Rational(p.Quantity)
		if q == nil {
			return nil, unknownUnits
		}
		if q.Sign() == 0 {
			continue
		}
		s := p.Symbol
		value, factor := portfolio.Rational(p.CurrentPrice), factors[s]
		if units[s] != nil || q.Sign() < 0 || p.CurrentPriceCurrency != "RUB" || value == nil || value.Sign() <= 0 || factor == nil {
			return nil, unknownUnits
		}
		units[s] = q
		cash.Sub(cash, value.Mul(value, q).Mul(value, factor))
	}
	points := make([]Point, int(end.Sub(start)/(24*time.Hour))+1)
	for i := len(points) - 1; i >= 0; i-- {
		date := start.AddDate(0, 0, i)
		points[i] = Point{At: date, Value: portfolio.ExactDecimal(equity)}
		if points[i].Value == nil {
			return nil, incomplete
		}
		if i == 0 {
			break
		}
		net, added := new(big.Rat), new(big.Rat)
		for _, op := range flows[date] {
			v, external := movement(op)
			if v == nil {
				return nil, "Есть операции без рублёвой оценки."
			}
			cash.Sub(cash, v)
			if external {
				net.Add(net, v)
				if v.Sign() > 0 {
					added.Add(added, v)
				}
			}
		}
		for _, t := range fills[date] {
			s := t.Symbol
			price, q := portfolio.Rational(t.Price), portfolio.Rational(t.Quantity)
			if t.Currency != "RUB" || factors[s] == nil || price == nil || price.Sign() <= 0 || q == nil || q.Sign() <= 0 {
				return nil, unknownUnits
			}
			switch t.Side {
			case "SELL":
				q.Neg(q)
			case "BUY":
			default:
				return nil, incomplete
			}
			if units[s] == nil {
				units[s] = new(big.Rat)
			}
			units[s].Sub(units[s], q)
			// Commission is already a transaction. Do not subtract the
			// execution's commission a second time.
			cash.Add(cash, price.Mul(price, q).Mul(price, factors[s]))
		}
		previous := new(big.Rat).Set(cash)
		for s, q := range units {
			if q.Sign() == 0 {
				continue
			}
			if q.Sign() < 0 {
				return nil, "Не удалось восстановить количество бумаг."
			}
			price := prices.close(s, date.AddDate(0, 0, -1))
			if price == nil {
				return nil, noPrices
			}
			value := new(big.Rat).Mul(q, price)
			previous.Add(previous, value.Mul(value, factors[s]))
		}
		change := new(big.Rat).Sub(equity, previous)
		points[i].Change = portfolio.ExactDecimal(change.Sub(change, net))
		points[i].Added = portfolio.ExactDecimal(added)
		if points[i].Change == nil || points[i].Added == nil {
			return nil, incomplete
		}
		equity = previous
	}
	return points, ""
}
