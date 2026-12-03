// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"strings"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestDigitsExactValue(t *testing.T) {
	for _, tt := range []struct {
		input domain.Decimal
		scale int
		text  string
		want  domain.Decimal
	}{
		{"0", 0, "000000000", "0"},
		{"0010.000", 0, "000000010", "10"},
		{"0", 3, "000000000,000", "0.000"},
		{"12.30", 2, "000000012,30", "12.30"},
		{".50", 2, "000000000,50", "0.50"},
		{"25.", 2, "000000025,00", "25.00"},
		{"+9.023e+2", 1, "000000902,3", "902.3"},
		{"3120E-2", 3, "000000031,200", "31.200"},
		{"1e-9", 9, "000000000,000000001", "0.000000001"},
		{"1.000000000004", 12, "000000001,000000000004", "1.000000000004"},
		{"999999999.9999999990", 9, "999999999,999999999", "999999999.999999999"},
	} {
		d, err := NewDigits(tt.input, tt.scale)
		if err != nil {
			t.Fatalf("%q: %v", tt.input, err)
		}
		text, cursor := d.Text()
		if text != tt.text || cursor != len(text)-1 || d.Value() != tt.want {
			t.Errorf("%q: text %q, cursor %d, value %q", tt.input, text, cursor, d.Value())
		}
	}
}

func TestDigitsRejectsInvalidOrLossyInput(t *testing.T) {
	for _, s := range []domain.Decimal{
		"", ".", "-1", "-0", "++1", "+", " 1", "1.2.3", "1,23", "1/2", "0x0",
		"1e", "1E+1e2", "1e++3", "e2", "1e1000000000", "1e-3", "0.001", "0.129",
		"1000000000", "1e9", "NaN", "∞", domain.Decimal(strings.Repeat("0", 257)),
	} {
		if _, err := NewDigits(s, 2); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, scale := range []int{-1, fractionDigits + 1} {
		if _, err := NewDigits("1", scale); err == nil {
			t.Errorf("accepted scale %d", scale)
		}
	}
}

func TestDigitsController(t *testing.T) {
	original, err := NewDigits("19.09", 2)
	if err != nil {
		t.Fatal(err)
	}
	d := original
	for _, tt := range []struct {
		key    Key
		cursor int
		want   domain.Decimal
	}{
		{Right, 11, "19.09"}, {Next, 11, "19.09"},
		{Up, 11, "19.00"}, {Down, 11, "19.09"},
		{Left, 10, "19.09"}, {Left, 8, "19.09"}, {Up, 8, "10.09"},
		{Right, 10, "10.09"}, {Down, 10, "10.99"},
		{Prev, 6, "10.99"}, {Prev, 3, "10.99"}, {Prev, 0, "10.99"},
		{Left, 0, "10.99"}, {Prev, 0, "10.99"}, {Up, 0, "100000010.99"},
		{Next, 3, "100000010.99"}, {Next, 6, "100000010.99"}, {Next, 10, "100000010.99"},
		{Accept, 10, "100000010.99"}, {Back, 10, "100000010.99"},
	} {
		d.Handle(tt.key)
		_, cursor := d.Text()
		if cursor != tt.cursor || d.Value() != tt.want {
			t.Fatalf("key %d: cursor %d, value %s, want %d %s", tt.key, cursor, d.Value(), tt.cursor, tt.want)
		}
	}
	if original.Value() != "19.09" {
		t.Fatal("editing copy changed original")
	}
}
