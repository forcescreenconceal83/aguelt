package domain

import "time"

// Transaction preserves a broker operation. Change is the signed RUB amount,
// Original is the amount in the instrument's currency, when available.
// TransferQty is in securities and carries no valuation. A single operation
// can refer to several symbols, without a separate amount per symbol.
type Transaction struct {
	ID, Category, Name string
	At                 time.Time
	Symbols            []string
	Change, Original   *Money
	TransferQty        *Decimal
}

// Trade is an execution. Quantity is unsigned and measured in units, not lots.
// Side is BUY or SELL. The commission may use a different currency from Price.
type Trade struct {
	ID, OrderID, Symbol, Side string
	At                        time.Time
	Quantity, Price           *Decimal
	Currency                  string
	Commission                *Money
}
