// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package order

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestPurchaseNeedsExplicitApproval(t *testing.T) {
	for _, tc := range []struct {
		name            string
		trading         *bool
		long            *domain.TradeAvailability
		canBuy, canSell bool
	}{
		{"allowed", new(true), &domain.TradeAvailability{Status: "AVAILABLE"}, true, true},
		{"account", new(true), &domain.TradeAvailability{Status: "ACCOUNT_NOT_APPROVED"}, false, true},
		{"instrument", new(true), &domain.TradeAvailability{Status: "NOT_AVAILABLE"}, false, true},
		{"missing status", new(true), nil, false, true},
		{"unknown status", new(true), &domain.TradeAvailability{Status: "FUTURE_VALUE"}, false, true},
		{"halt", new(true), &domain.TradeAvailability{Status: "AVAILABLE", HaltedDays: 1}, false, true},
		{"no trading", new(false), &domain.TradeAvailability{Status: "AVAILABLE"}, false, false},
		{"unknown trading", nil, &domain.TradeAvailability{Status: "AVAILABLE"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := share()
			r.Params.IsTradable, r.Params.Longable = tc.trading, tc.long
			for side, allowed := range map[Side]bool{Buy: tc.canBuy, Sell: tc.canSell} {
				if _, err := New(r, side); (err == nil) != allowed {
					t.Errorf("side %v allowed=%t, err=%v", side, allowed, err)
				}
			}
		})
	}
}

func TestAccessUsesExactListing(t *testing.T) {
	r := share()
	r.Params.Symbol = "TEST@OTHER"
	if BuyAccess(r) != AccessUnknown || TradeAccess(r, Sell) != AccessUnknown {
		t.Fatal("used permission from another venue")
	}
	r = share()
	r.Asset.Type = "BONDS"
	if BuyAccess(r) != AccessUnsupported {
		t.Fatal("broker approval should not enable unsupported orders")
	}
	r.Params.Longable.Status = "ACCOUNT_NOT_APPROVED"
	if BuyAccess(r) != AccessDenied {
		t.Fatal("a known broker restriction should remain visible")
	}
}
