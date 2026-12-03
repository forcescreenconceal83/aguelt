// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package domain

import "strings"

// A ticker may itself contain @, for example SPB@US@RUSX.
func SplitSymbol(symbol string) (ticker, venue string) {
	if at := strings.LastIndexByte(symbol, '@'); at >= 0 {
		return symbol[:at], symbol[at+1:]
	}
	return symbol, ""
}

// Listing describes one venue's instrument. Only the complete Symbol
// identifies a listing. A ticker or ISIN can occur on multiple venues.
type Listing struct {
	Symbol, Ticker, MIC, Name, ISIN, Type string
}
