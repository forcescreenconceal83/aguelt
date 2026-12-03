// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
)

// Scheduled checks the broker's intervals. An open interval is not a
// guarantee of execution (auctions, halts and account restrictions still apply).
func (c *Client) Scheduled(ctx context.Context, symbol string, now time.Time) (bool, error) {
	if symbol == "" || now.IsZero() {
		return false, errors.New("Schedule: invalid request")
	}
	ctx, cancel, err := c.authorize(ctx, "", readRequest)
	if err != nil {
		return false, err
	}
	defer cancel()
	r, err := c.assets.Schedule(ctx, &assets.ScheduleRequest{Symbol: symbol})
	if err != nil {
		return false, rpcError("Schedule", err)
	}
	if r.GetSymbol() != symbol || len(r.GetSessions()) == 0 {
		return false, errors.New("Schedule: missing or mismatched sessions")
	}
	for _, s := range r.Sessions {
		i := s.GetInterval()
		if !i.GetStartTime().IsValid() || !i.GetEndTime().IsValid() {
			return false, errors.New("Schedule: invalid interval")
		}
		if !now.Before(i.StartTime.AsTime()) && now.Before(i.EndTime.AsTime()) {
			return true, nil
		}
	}
	return false, nil
}
