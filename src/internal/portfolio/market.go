// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package portfolio

import "github.com/Fooxboy/Finambernic/src/internal/domain"

// MarketRow is a view of one listing, never a new portfolio position.
// Only an exact venue match supplies holdings or account-specific prices.
func MarketRow(a domain.Account, v domain.Listing, item Instrument) Row {
	position := domain.Position{Symbol: v.Symbol}
	for _, p := range a.Positions {
		if p.Symbol == v.Symbol {
			position = p
			break
		}
	}
	r := buildRow(a.ID, position, item)
	if r.Name == "" {
		r.Name = v.Name
	}
	if r.Asset.Symbol == "" {
		// Directory metadata is enough for labelling. Never claim these
		// are full trading parameters or infer a price step from the list.
		r.Asset = domain.Asset{Ticker: v.Ticker, Name: v.Name, Type: v.Type, MIC: v.MIC, ISIN: v.ISIN}
	}
	if r.Currency == "" {
		r.Currency = r.Asset.QuoteCurrency
	}
	// Non-equity instruments have their own quote scale. Show the raw
	// price without using it to value a position or to size an order.
	if r.Quote.Last != nil && !r.FromQuote {
		r.Price, r.FromQuote = r.Quote.Last, true
	}
	return r
}
