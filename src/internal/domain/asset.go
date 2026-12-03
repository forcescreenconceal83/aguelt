// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package domain

import "time"

// Asset describes the instrument for the requested trading venue.
type Asset struct {
	Symbol, Board, ID, Ticker, MIC, ISIN string
	Name, Type, QuoteCurrency            string
	Decimals                             int32
	MinStep                              int64 // Divide by 10^Decimals. If zero, consult PriceStep.
	PriceStep                            *PriceStep
	PriceCost                            Decimal  // Settlement value of a one-point move, per unit.
	LotSize                              *Decimal // Reference size. Use AssetParams.TradeLotSize for orders.
	Future                               *FutureDetails
	Option                               *OptionDetails
	Bond                                 *BondDetails
}

// PriceStep applies Step below ThresholdPrice and StepFromThreshold at or above it.
type PriceStep struct {
	Step, ThresholdPrice, StepFromThreshold *Decimal
}

type FutureDetails struct {
	ExpirationDate *time.Time
	ContractSize   *Decimal
}

type OptionDetails struct {
	ExpirationDate       *time.Time
	ContractSize, Strike *Decimal
}

type BondDetails struct {
	FaceValue *Decimal
	Currency  string
}

// AssetParams belongs to one account and must not be shared across accounts.
type AssetParams struct {
	AccountID, Symbol, PriceType          string
	TradeLotSize                          int64 // Zero means unknown.
	IsTradable                            *bool // nil means the broker supplied no decision.
	Longable, Shortable                   *TradeAvailability
	LongRiskRate, ShortRiskRate           *Decimal
	LongInitialMargin, ShortInitialMargin *Money
}

type TradeAvailability struct {
	Status     string
	HaltedDays int32
}
