// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package order

import (
	"errors"

	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Access describes the selected account and listing, not the investor's
// qualification or the API key's permission to place an order.
type Access uint8

const (
	AccessUnknown Access = iota
	AccessAllowed
	AccessDenied
	AccessUnsupported
)

func BuyAccess(row portfolio.Row) Access { return TradeAccess(row, Buy) }

// TradeAccess never treats missing data as approval. A restriction on
// opening a long position does not itself prevent selling owned units.
func TradeAccess(row portfolio.Row, side Side) Access {
	symbol, p := row.Position.Symbol, row.Params
	if symbol == "" || (side != Buy && side != Sell) ||
		(row.Asset.Symbol != "" && row.Asset.Symbol != symbol) {
		return AccessUnknown
	}
	if p.AccountID == "" || p.Symbol != symbol {
		return AccessUnknown
	}
	if p.IsTradable != nil && !*p.IsTradable {
		return AccessDenied
	}
	// Still show a known account restriction in the catalog even if
	// this version of the terminal cannot trade the instrument type.
	long := p.Longable
	if side == Buy && long != nil && (long.Status == "ACCOUNT_NOT_APPROVED" || long.Status == "NOT_AVAILABLE" || long.HaltedDays > 0) {
		return AccessDenied
	}
	if row.Asset.Symbol != "" && !portfolio.OrdinaryPrice(row.Asset) {
		return AccessUnsupported
	}
	if side == Buy && (long == nil || long.Status != "AVAILABLE" || long.HaltedDays != 0) {
		return AccessUnknown
	}
	if p.IsTradable == nil || row.Asset.Symbol == "" {
		return AccessUnknown
	}
	return AccessAllowed
}

func CheckAccess(row portfolio.Row, side Side) error {
	switch TradeAccess(row, side) {
	case AccessAllowed:
		return nil
	case AccessUnsupported:
		return errors.New("Поддерживаются только акции и фонды с ценой за штуку.")
	case AccessDenied:
		p := row.Params
		switch {
		case p.IsTradable != nil && !*p.IsTradable:
			return errors.New("Торги этой бумагой недоступны на этом счёте.")
		case p.Longable != nil && p.Longable.HaltedDays > 0:
			return errors.New("Финам временно ограничил покупку этой бумаги.")
		case p.Longable != nil && p.Longable.Status == "ACCOUNT_NOT_APPROVED":
			return errors.New("Финам не разрешил покупку на этом счёте.")
		default:
			return errors.New("Финам ограничил покупку этой бумаги.")
		}
	default:
		if side == Buy {
			return errors.New("Финам не подтвердил доступность покупки на этом счёте.")
		}
		return errors.New("Финам не подтвердил доступность торгов на этом счёте.")
	}
}
