package domain

// Depth is an assembled order book for a single listing. Both sides start
// at the best price. Sizes use the units supplied by the market data feed.
type Depth struct {
	Symbol     string
	Bids, Asks []DepthLevel
}

type DepthLevel struct {
	Price, Size Decimal
}
