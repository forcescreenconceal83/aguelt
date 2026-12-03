package analytics

import (
	"maps"
	"math/big"
	"slices"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type Allocation struct {
	Groups  [3][]Slice // instrument, asset class, currency
	Approx  bool
	Problem string
}

type Slice struct {
	Name           string
	Value, Percent domain.Decimal
}

// PriceFactor converts a quoted price into money per security. For MOEX
// bonds, confirm the percentage-of-par scale against the broker's price_cost.
func PriceFactor(a domain.Asset) *big.Rat {
	if portfolio.OrdinaryPrice(a) {
		return big.NewRat(1, 1)
	}
	_, venue := domain.SplitSymbol(a.Symbol)
	if a.MIC != "" {
		if venue != "" && venue != a.MIC {
			return nil
		}
		venue = a.MIC
	}
	if a.Bond == nil || a.Future != nil || a.Option != nil ||
		venue != "MISX" || a.QuoteCurrency != "RUB" || a.Bond.Currency != "%" {
		return nil
	}
	face, cost := portfolio.Rational(a.Bond.FaceValue), portfolio.Rational(&a.PriceCost)
	if face == nil || face.Sign() <= 0 || cost == nil || cost.Sign() <= 0 {
		return nil
	}
	scale := face.Quo(face, big.NewRat(100, 1))
	// Match portfolio.Row.IncomePercent's tolerance for binary64 price_cost.
	delta := cost.Quo(cost, scale)
	delta.Sub(delta, big.NewRat(1, 1))
	if delta.Abs(delta).Cmp(big.NewRat(1, 1<<50)) > 0 {
		return nil
	}
	return scale
}

type allocationGroup map[string]*big.Rat

func (g allocationGroup) add(key string, value *big.Rat) {
	if g[key] == nil {
		g[key] = new(big.Rat)
	}
	g[key].Add(g[key], value)
}

func (g allocationGroup) slices(total *big.Rat) []Slice {
	keys := slices.Sorted(maps.Keys(g))
	slices.SortStableFunc(keys, func(a, b string) int { return g[b].Cmp(g[a]) })
	out := make([]Slice, 0, len(keys))
	// Round cumulative boundaries to basis points, so even thirds close
	// the circle exactly. Keep the underlying amounts unrounded.
	sum, last := new(big.Rat), int64(0)
	for _, key := range keys {
		value := portfolio.ExactDecimal(g[key])
		if value == nil {
			return nil
		}
		sum.Add(sum, g[key])
		bp := new(big.Rat).Mul(sum, big.NewRat(10_000, 1))
		bp.Quo(bp, total).Add(bp, big.NewRat(1, 2))
		next := new(big.Int).Quo(bp.Num(), bp.Denom()).Int64()
		pct := big.NewRat(next-last, 100).FloatString(2)
		out = append(out, Slice{Name: key, Value: *value, Percent: domain.Decimal(pct)})
		last = next
	}
	return out
}

// Allocate values all holdings at GetAccount prices. A partial set of
// securities or an unconverted currency would distort every sector.
func Allocate(p portfolio.Portfolio) Allocation {
	if p.Currency != "RUB" {
		return Allocation{Problem: "Структура доступна для рублёвого счёта MC."}
	}
	equity := portfolio.Rational(p.Equity)
	if equity == nil || equity.Sign() <= 0 {
		return Allocation{Problem: "Нет положительной оценки счёта."}
	}
	groups := [3]allocationGroup{{}, {}, {}}
	total := new(big.Rat)
	labels := map[string]string{"": "Деньги"}
	add := func(symbol, kind string, amount *big.Rat) {
		groups[0].add(symbol, amount)
		groups[1].add(kind, amount)
		groups[2].add("RUB", amount)
		total.Add(total, amount)
	}
	for _, cash := range p.Cash {
		v := portfolio.Rational(portfolio.CashAmount(cash))
		if v == nil {
			return Allocation{Problem: "Не удалось оценить остаток денег."}
		}
		if v.Sign() == 0 {
			continue
		}
		if v.Sign() < 0 {
			return Allocation{Problem: "На счёте отрицательный остаток денег."}
		}
		if cash.Currency != "RUB" {
			return Allocation{Problem: "Не все остатки указаны в рублях."}
		}
		add("", "Деньги", v)
	}
	for _, row := range p.Rows {
		pos, asset := row.Position, row.Asset
		qty := portfolio.Rational(pos.Quantity)
		if qty == nil {
			return Allocation{Problem: "Неизвестно количество бумаг в позиции."}
		}
		if qty.Sign() == 0 {
			continue
		}
		if qty.Sign() < 0 {
			return Allocation{Problem: "На счёте есть короткие позиции."}
		}
		if pos.Symbol == "" || asset.Symbol != pos.Symbol {
			return Allocation{Problem: "Не для всех бумаг получены данные."}
		}
		if pos.CurrentPriceCurrency != "RUB" || asset.QuoteCurrency != "RUB" {
			return Allocation{Problem: "Не все цены указаны в рублях."}
		}
		price, factor := portfolio.Rational(pos.CurrentPrice), PriceFactor(asset)
		if price == nil || price.Sign() <= 0 || factor == nil {
			return Allocation{Problem: "Не удалось оценить все бумаги."}
		}
		name, _ := domain.SplitSymbol(pos.Symbol)
		kind := "Акции"
		if asset.Bond != nil {
			kind = "Облигации"
			if title := strings.TrimSpace(asset.Name); title != "" {
				name = title
			}
		} else if t := strings.ToUpper(strings.TrimSpace(asset.Type)); t == "FUNDS" || t == "ETF" {
			kind = "Фонды"
		}
		labels[pos.Symbol] = name
		value := price.Mul(price, qty)
		add(pos.Symbol, kind, value.Mul(value, factor))
	}
	if total.Sign() == 0 {
		return Allocation{Problem: "Нет данных о составе счёта."}
	}
	// Clean bond prices can omit accrued interest. Accept a difference of
	// at most 1% of equity, without inventing a balancing cash position.
	difference := new(big.Rat).Sub(total, equity)
	tolerance := new(big.Rat).Quo(equity, big.NewRat(100, 1))
	if difference.Abs(difference).Cmp(tolerance) > 0 {
		return Allocation{Problem: "Сумма активов расходится с оценкой счёта."}
	}
	out := Allocation{Approx: difference.Sign() != 0}
	for i, g := range groups {
		out.Groups[i] = g.slices(total)
		if out.Groups[i] == nil {
			return Allocation{Problem: "Сумма активов выходит за пределы расчёта."}
		}
	}
	// Keep distinct listings separate even when their tickers coincide.
	counts := make(map[string]int)
	for _, s := range out.Groups[0] {
		counts[labels[s.Name]]++
	}
	for i, s := range out.Groups[0] {
		if name := labels[s.Name]; s.Name == "" || counts[name] == 1 {
			out.Groups[0][i].Name = name
		}
	}
	return out
}
