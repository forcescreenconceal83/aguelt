// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package domain

import (
	"slices"
	"time"
)

// Session describes access without exposing the secret or access token.
type Session struct {
	AccountIDs  []string
	ReadOnly    bool
	ExpiresAt   time.Time
	Permissions []MarketPermission
}

// CanView and CanTrade describe the key's rights for one account in this
// session. Trading permission does not imply that a specific order is valid.
func (s Session) CanView(accountID string) bool {
	return accountID != "" && slices.Contains(s.AccountIDs, accountID)
}

func (s Session) CanTrade(accountID string) bool {
	return !s.ReadOnly && s.CanView(accountID)
}

type MarketPermission struct {
	MIC, Country, Continent string
	Worldwide               bool
	QuoteLevel              string
	DelayMinutes            int32
}
