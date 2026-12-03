// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package domain

import "time"

// Quote is the assembled state of one instrument. Missing prices and sizes
// remain nil. An explicit zero bid or ask means that side has no active order.
// IsDataSnapshot describes the last source message, not the assembled state.
type Quote struct {
	Symbol                                       string
	Timestamp, AskTime, BidTime                  time.Time // zero if omitted
	Ask, AskSize, Bid, BidSize                   *Decimal
	Last, LastSize, Volume, Turnover             *Decimal
	Open, High, Low, Close, Change, OpenInterest *Decimal
	Option                                       *OptionQuote
	IsDataSnapshot                               bool
}

// HasPrice excludes a zero bid or ask, which means that side was removed.
func (q Quote) HasPrice() bool {
	return q.Last != nil || (q.Bid != nil && !q.Bid.IsZero()) || (q.Ask != nil && !q.Ask.IsZero())
}

type OptionQuote struct {
	OpenInterest, ImpliedVolatility, TheoreticalPrice *Decimal
	Delta, Gamma, Theta, Vega, Rho                    *Decimal
}

// Candle belongs to the symbol and timeframe of the enclosing Bars request.
type Candle struct {
	Timestamp                      time.Time
	Open, High, Low, Close, Volume *Decimal
	IsDataSnapshot                 bool
}
