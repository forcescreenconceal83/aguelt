// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package domain

import "strings"

// Decimal preserves precision and trailing zeros from the wire. Optional
// amounts are *Decimal: a missing value is distinct from an explicit zero.
type Decimal string

// IsZero checks the significand without converting to floating point.
func (d Decimal) IsZero() bool {
	s := string(d)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		s = s[:i]
	}
	return s != "" && !strings.ContainsAny(s, "123456789")
}
