// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package order

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

// Check both clocks since suspend may pause the monotonic clock.
func (c Command) Expired(now time.Time) bool {
	if c.SendBy.IsZero() {
		return false
	}
	left := c.SendBy.Sub(now)
	wall := c.SendBy.Round(0).Sub(now.Round(0))
	return left < 0 || wall < 0 || left-wall > time.Second || wall-left > time.Second
}

// QuoteLifetime uses the timestamp of the price actually needed for the
// order. Plain limits do not depend on a quote.
func QuoteLifetime(q domain.Quote, kind Kind, side Side, now time.Time) (time.Duration, bool) {
	if kind == Limit {
		return 0, true
	}
	stamp := q.Timestamp
	if kind == Market {
		if side == Buy && !q.AskTime.IsZero() {
			stamp = q.AskTime
		}
		if side == Sell && !q.BidTime.IsZero() {
			stamp = q.BidTime
		}
	}
	age := now.Sub(stamp)
	if stamp.IsZero() || age < -5*time.Second || age > time.Minute {
		return 0, false
	}
	return time.Minute - age, true
}
