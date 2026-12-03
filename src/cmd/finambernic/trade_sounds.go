// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package main

import (
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

// Keep only announced transitions for the selected account. A stale snapshot
// must not replay a fill or report acceptance after a final result.
type tradeSounds struct {
	played map[tradeSoundID]sound.Cue
}

type tradeSoundID struct {
	account, id string
	client      bool
}

// Called only for a reply matching the open screen and account. Inspect the
// old book before applying it, since the active list hides completed orders.
func (s *tradeSounds) reply(account string, b *app.Book, r bookReply) sound.Cue {
	if account == "" || r.failed {
		return sound.Silent
	}
	switch b.Mode {
	case app.Placing, app.Cancelling:
		if r.notSent {
			// A pre-cancel read can confirm a fill before CancelOrder runs.
			if b.Mode == app.Cancelling && b.Current.AccountID == account && r.state.Status.Final() {
				return s.transition(b.Current, r.state)
			}
			if b.Mode == app.Placing && r.placementRejected {
				return sound.Rejected
			}
			return sound.Blocked
		}
		if r.state.Uncertain || r.state.AccountID != account || r.state.Status == 0 {
			return sound.Error
		}
		return s.result(r.state, b.Mode == app.Placing)
	case app.OrderDetail:
		if b.Current.AccountID == account {
			return s.transition(b.Current, r.state)
		}
	case app.OrderList:
		if !b.Updated.IsZero() && len(b.Rows) != 0 {
			return s.list(account, b.Rows, r.rows)
		}
	}
	return sound.Silent
}

func (s *tradeSounds) list(account string, before, after []order.State) sound.Cue {
	byID := make(map[string]int, len(after))
	for i, row := range after {
		if _, duplicate := byID[row.ID]; duplicate {
			byID[row.ID] = -1
		} else {
			byID[row.ID] = i
		}
	}
	// One cue per refresh. Prefer a final outcome to an acknowledgement.
	cue := sound.Silent
	for _, prev := range before {
		if prev.Status.Final() || prev.AccountID != account {
			continue
		}
		i, ok := byID[prev.ID]
		if prev.ID == "" {
			// A pending placement may only have a client ID.
			i = matchIntent(prev, after)
		} else if !ok {
			continue
		}
		if i >= 0 {
			next := s.transition(prev, after[i])
			if cue == sound.Silent || cue == sound.Accepted && next != sound.Silent {
				cue = next
			}
		}
	}
	return cue
}

func (s *tradeSounds) transition(prev, next order.State) sound.Cue {
	if prev.Status.Final() || prev.Status == next.Status || matchIntent(prev, []order.State{next}) != 0 {
		return sound.Silent
	}
	// Partial fills and stop activations on an already active order are
	// not new acknowledgements. Only a pending placement can become accepted.
	pending := prev.Uncertain && prev.ID == ""
	switch prev.Status {
	case order.PendingNew, order.Forwarding, order.Waiting:
		pending = true
	}
	return s.result(next, pending)
}

func (s *tradeSounds) result(row order.State, accepting bool) sound.Cue {
	key := tradeSoundID{account: row.AccountID, id: row.ID}
	if key.id == "" {
		key.id, key.client = row.ClientID, true
	}
	if key.id == "" {
		return sound.Silent
	}
	var cue sound.Cue
	switch row.Status {
	case order.StatusNew, order.Watching, order.Partial:
		if !accepting {
			return sound.Silent
		}
		cue = sound.Accepted
	case order.Filled:
		cue = sound.Filled
	case order.Canceled:
		cue = sound.Cancelled
	case order.Rejected, order.DeniedByBroker, order.RejectedByExchange:
		cue = sound.Rejected
	case order.Failed:
		cue = sound.Error
	default:
		return sound.Silent
	}
	if last, ok := s.played[key]; ok && (last == cue || last != sound.Accepted) {
		return sound.Silent
	}
	if s.played == nil {
		s.played = make(map[tradeSoundID]sound.Cue)
	}
	s.played[key] = cue
	return cue
}
