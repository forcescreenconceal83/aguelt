package portfolio

import (
	"math"
	"strings"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func dec(s string) *domain.Decimal { return new(domain.Decimal(s)) }

func TestFormat(t *testing.T) {
	for _, tt := range []struct {
		value    *domain.Decimal
		min, max int
		signed   bool
		want     string
	}{
		{nil, 2, 2, true, "—"},
		{dec("0"), 2, 2, true, "0,00"},
		{dec("-0.0004"), 2, 3, true, "0,00"},
		{dec("+0.12000"), 0, 5, true, "+0,12"},
		{dec("1."), 2, 6, false, "1,00"},
		{dec(".0001"), 0, 6, false, "0,0001"},
		{dec("999.995"), 2, 2, true, "+1 000,00"},
		{dec("-12345.555"), 2, 2, false, "−12 345,56"},
		{dec("123456789012345678901.012345"), 0, 6, true, "+123 456 789 012 345 678 901,012345"},
		{dec("9.765e-2"), 2, 5, false, "0,09765"},
		{dec("-13E+7"), 0, 0, true, "−130 000 000"},
		{dec("9.5"), -1, -1, false, "10"},
		{dec("9.4"), 4, 2, false, "9,40"},
		{dec("5e-999999999"), 0, 2, false, "—"},
		{dec("5e999999999999999999999"), 0, 2, false, "—"},
		{dec(strings.Repeat("3", 10000)), 0, 2, false, "—"},
		{dec("1/2"), 0, 2, false, "—"},
		{dec("0x10"), 0, 2, false, "—"},
		{dec("1..0"), 0, 2, false, "—"},
	} {
		if got := Format(tt.value, tt.min, tt.max, tt.signed); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}

func TestCashAmount(t *testing.T) {
	for _, tt := range []struct {
		units int64
		nanos int32
		want  string
	}{
		{0, 0, "0"},
		{0, -1, "-0.000000001"},
		{-120, -503_000_000, "-120.503"},
		{math.MaxInt64, 999_999_999, "9223372036854775807.999999999"},
		{math.MinInt64, -999_999_999, "-9223372036854775808.999999999"},
		{1, -1, ""},
		{-1, 1, ""},
		{0, 1_000_000_000, ""},
	} {
		got := CashAmount(domain.Money{Currency: "RUB", Units: tt.units, Nanos: tt.nanos})
		if tt.want == "" {
			if got != nil {
				t.Error("accepted invalid units or nanos")
			}
		} else if got == nil || string(*got) != tt.want {
			t.Errorf("want %s", tt.want)
		}
	}
}
