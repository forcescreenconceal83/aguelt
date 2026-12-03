// free signals: https://194-242-56-10.sslip.io/m/gh
package domain

import "time"

// Account holds a single broker snapshot. Equity is not a currency balance.
type Account struct {
	ID, Type, Status         string
	Equity, UnrealizedProfit *Decimal
	// Positions can include theoretical positions from pending orders.
	Positions []Position
	// Cash excludes margin funds. Preserve each currency independently.
	Cash                                               []Money
	Portfolio                                          *Portfolio
	OpenAccountDate, FirstTradeDate, FirstNonTradeDate *time.Time
}

// Money preserves the original units and signed billionths of one currency unit.
type Money struct {
	Currency string
	Units    int64
	Nanos    int32
}

// Portfolio contains the fields specific to the account's market.
// AvailableCash may include margin funds. MCT has no additional fields.
type Portfolio struct {
	Kind                             string // MC, MCT or FORTS
	AvailableCash                    *Decimal
	InitialMargin, MaintenanceMargin *Decimal // MC
	MoneyReserved                    *Decimal // FORTS
}

type Position struct {
	Symbol                                     string
	Quantity                                   *Decimal // Signed units, not lots.
	AveragePrice, CurrentPrice                 *Decimal
	AveragePriceCurrency, CurrentPriceCurrency string
	MaintenanceMargin                          *Decimal
	DailyPnL, UnrealizedPnL                    *Decimal
}
