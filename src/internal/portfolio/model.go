// Package portfolio combines broker snapshots with instrument data for display.
package portfolio

import (
	"math/big"
	"slices"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type Instrument struct {
	Asset  domain.Asset
	Params domain.AssetParams
	Quote  domain.Quote
}

type Portfolio struct {
	Equity, UnrealizedProfit *domain.Decimal
	AvailableCash            *domain.Decimal // MC free collateral, including margin
	Currency                 string
	Cash                     []domain.Money
	Rows                     []Row
}

// PositionResult covers the open portfolio, not the history of the account.
// GetAccount gives an aggregate unrealized_profit but only per-position
// daily_pnl. Never present a partial or mixed-currency sum as today's result.
func (p Portfolio) PositionResult(allTime bool) (*domain.Decimal, string) {
	if allTime {
		return p.UnrealizedProfit, p.Currency
	}
	if len(p.Rows) == 0 {
		return nil, ""
	}
	sum := new(big.Rat)
	currency := p.Rows[0].Currency
	for _, row := range p.Rows {
		if currency == "" || row.Currency != currency {
			return nil, ""
		}
		change := Rational(row.Position.DailyPnL)
		if change == nil {
			return nil, ""
		}
		sum.Add(sum, change)
	}
	return ExactDecimal(sum), currency
}

type Row struct {
	Position            domain.Position
	Asset               domain.Asset
	Params              domain.AssetParams
	Quote               domain.Quote
	Ticker, Venue, Name string
	Lots, Price         *domain.Decimal
	Currency            string
	FromQuote           bool
	// Value is an indicative signed market value in Currency. Neither
	// market prices nor position sums override the broker's equity or PnL.
	Value *domain.Decimal
}

// Build preserves all positions, including theoretical and zero-quantity
// entries, in broker order. Treat shared decimal and detail pointers as immutable.
func Build(account domain.Account, instruments map[string]Instrument) Portfolio {
	out := Portfolio{
		Equity: account.Equity, UnrealizedProfit: account.UnrealizedProfit,
		Cash: slices.Clone(account.Cash),
		Rows: make([]Row, len(account.Positions)),
	}
	if account.Portfolio != nil && account.Portfolio.Kind == "MC" {
		out.Currency, out.AvailableCash = "RUB", account.Portfolio.AvailableCash
	}
	for i, position := range account.Positions {
		out.Rows[i] = buildRow(account.ID, position, instruments[position.Symbol])
	}
	return out
}

func buildRow(accountID string, p domain.Position, data Instrument) Row {
	ticker, venue := domain.SplitSymbol(p.Symbol)
	row := Row{
		Position: p, Ticker: ticker, Venue: venue,
		Price: p.CurrentPrice, Currency: p.CurrentPriceCurrency,
	}
	if p.Symbol == "" {
		return row
	}
	a := data.Asset
	if a.Symbol == p.Symbol && (a.Ticker == "" || a.Ticker == ticker) &&
		(a.MIC == "" || venue == "" || a.MIC == venue) {
		row.Asset = a
		row.Name = a.Name
		if row.Venue == "" {
			row.Venue = a.MIC
		}
	}
	if accountID != "" && data.Params.AccountID == accountID && data.Params.Symbol == p.Symbol {
		row.Params = data.Params
	}
	if data.Quote.Symbol == p.Symbol {
		row.Quote = data.Quote
	}
	qty := Rational(p.Quantity)
	if qty != nil {
		size := lotSize(row)
		if size != nil && size.Sign() > 0 {
			row.Lots = ExactDecimal(new(big.Rat).Quo(qty, size))
		}
	}
	if !OrdinaryPrice(row.Asset) || (row.Currency != "" && row.Currency != row.Asset.QuoteCurrency) {
		return row
	}
	row.Currency = row.Asset.QuoteCurrency
	if row.Quote.Last != nil {
		row.Price = row.Quote.Last
		row.FromQuote = true
	}
	if price := Rational(row.Price); price != nil && price.Sign() >= 0 && qty != nil {
		row.Value = ExactDecimal(new(big.Rat).Mul(qty, price))
	}
	return row
}

func lotSize(row Row) *big.Rat {
	if row.Params.TradeLotSize != 0 {
		return new(big.Rat).SetInt64(row.Params.TradeLotSize)
	}
	return Rational(row.Asset.LotSize)
}

// OrdinaryPrice identifies shares and funds quoted in money per unit.
func OrdinaryPrice(a domain.Asset) bool {
	if a.Future != nil || a.Option != nil || a.Bond != nil || a.QuoteCurrency == "" {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(a.Type)) {
	case "EQUITIES", "FUNDS", "ETF", "STOCK", "SHARE", "EQUITY", "АКЦИЯ", "АКЦИИ":
		cost := Rational(&a.PriceCost)
		if cost == nil {
			return false
		}
		// Finam supplies price_cost as a binary64, e.g. 1.0000000000000004
		// for a unit-priced fund. Allow two binary64 steps above 1 only
		// for this scale check. Never multiply a holding by that noise.
		delta := cost.Sub(cost, big.NewRat(1, 1))
		return delta.Abs(delta).Cmp(big.NewRat(1, 1<<51)) <= 0
	default:
		return false
	}
}
