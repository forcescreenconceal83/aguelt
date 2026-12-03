// free signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"google.golang.org/genproto/googleapis/type/decimal"
	"testing"
)

func TestDecimalPrecisionAndPresence(t *testing.T) {
	if n, err := number(nil); n != nil || err != nil {
		t.Fatal("missing decimal converted to zero")
	}
	for _, s := range []string{"0", "-0.00", "+1", "-.5", "1.", "1.0e-8", "9E+22", "123456789012345678901.00000000000100"} {
		n, err := number(&decimal.Decimal{Value: s})
		if err != nil || n == nil || string(*n) != s {
			t.Errorf("precision lost for %q", s)
		}
	}
	for _, s := range []string{"", ".", "1,5", "1 0", "1e", "NaN", "-Inf", "--1", "\n10"} {
		if _, err := number(&decimal.Decimal{Value: s}); err == nil {
			t.Errorf("invalid decimal accepted: %q", s)
		}
	}
}
