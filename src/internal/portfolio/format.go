package portfolio

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

// Keep display work bounded even for small wire values with huge exponents.
const precisionLimit = 256

// Rational parses a broker decimal into a mutable exact value. Missing,
// malformed and excessively large inputs return nil.
func Rational(n *domain.Decimal) *big.Rat {
	if n == nil || len(*n) > precisionLimit {
		return nil
	}
	s := string(*n)
	// SetString also accepts fractions and non-decimal bases.
	if strings.TrimLeft(s, "+-0123456789.eE") != "" {
		return nil
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		exp, err := strconv.Atoi(s[i+1:])
		if err != nil || exp < -precisionLimit || exp > precisionLimit {
			return nil
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil
	}
	return r
}

// ExactDecimal returns nil for non-terminating or excessively large values,
// keeping display rounding out of order calculations.
func ExactDecimal(r *big.Rat) *domain.Decimal {
	if r == nil {
		return nil
	}
	digits, exact := r.FloatPrec()
	if !exact || digits > precisionLimit {
		return nil
	}
	s := r.FloatString(digits)
	if len(s) > precisionLimit {
		return nil
	}
	return new(domain.Decimal(s))
}

// CashAmount converts signed units and billionths without scaling an int64.
func CashAmount(m domain.Money) *domain.Decimal {
	if m.Nanos <= -1_000_000_000 || m.Nanos >= 1_000_000_000 ||
		(m.Units < 0 && m.Nanos > 0) || (m.Units > 0 && m.Nanos < 0) {
		return nil
	}
	amount := new(big.Rat).SetInt64(m.Units)
	return ExactDecimal(amount.Add(amount, big.NewRat(int64(m.Nanos), 1_000_000_000)))
}

// Format rounds the displayed amount to maxDigits (ties away from zero)
// and pads it to minDigits. Zero after rounding carries no sign.
func Format(n *domain.Decimal, minDigits, maxDigits int, signed bool) string {
	r := Rational(n)
	if r == nil {
		return "—"
	}
	maxDigits = min(max(maxDigits, 0), precisionLimit)
	minDigits = min(max(minDigits, 0), maxDigits)
	sign := r.Sign()
	s := r.Abs(r).FloatString(maxDigits)
	whole, frac, _ := strings.Cut(s, ".")
	frac = frac[:max(minDigits, len(strings.TrimRight(frac, "0")))]
	var out strings.Builder
	out.Grow(len(s) + len(whole)/3 + 3)
	if whole != "0" || strings.Trim(frac, "0") != "" {
		if sign < 0 {
			out.WriteString("−")
		} else if signed {
			out.WriteByte('+')
		}
	}
	for i := range len(whole) {
		if i > 0 && (len(whole)-i)%3 == 0 {
			out.WriteByte(' ')
		}
		out.WriteByte(whole[i])
	}
	if frac != "" {
		out.WriteByte(',')
		out.WriteString(frac)
	}
	return out.String()
}
