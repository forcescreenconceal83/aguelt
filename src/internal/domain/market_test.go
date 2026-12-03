package domain

import "testing"

func TestQuoteHasPrice(t *testing.T) {
	for _, s := range []Decimal{"0", "-0.00", "+0e-5", "0E+3", ".000"} {
		if (Quote{Bid: &s, Ask: &s}).HasPrice() {
			t.Errorf("removed quote counted as price for %s", s)
		}
	}
	price := Decimal("0.0010")
	if !(Quote{Bid: &price}).HasPrice() || !(Quote{Ask: &price}).HasPrice() || !(Quote{Last: &price}).HasPrice() {
		t.Fatal("missing price")
	}
}
