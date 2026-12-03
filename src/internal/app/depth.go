// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Focus is signed distance from the spread. A price stays on the same
// side even if orders at better prices arrive or disappear.
type Depth struct {
	Active, Streaming, OwnKnown bool
	Data                        domain.Depth
	Updated                     time.Time
	Problem, Notice             string
	Own                         []order.State
	Focus                       int
}

// Suspend may pause the monotonic clock on the console. Both clocks must
// agree that this is a recent snapshot.
const DepthExpiry = 15 * time.Second

func (d *Depth) Selected() (domain.DepthLevel, bool) {
	if d.Focus > 0 && d.Focus <= len(d.Data.Bids) {
		return d.Data.Bids[d.Focus-1], true
	}
	if d.Focus < 0 && d.Focus >= -len(d.Data.Asks) {
		return d.Data.Asks[-d.Focus-1], true
	}
	return domain.DepthLevel{}, false
}

func (d *Depth) center() {
	d.Focus, d.Notice = 0, ""
	if len(d.Data.Bids) > 0 {
		d.Focus = 1
	} else if len(d.Data.Asks) > 0 {
		d.Focus = -1
	}
}

func (d *Depth) SetData(data domain.Depth, now time.Time, streaming bool) {
	old, selected := d.Selected()
	reset := d.Data.Symbol != data.Symbol || d.Updated.IsZero()
	d.Data, d.Updated, d.Streaming, d.Problem = data, now, streaming, ""
	if reset {
		d.center()
		return
	}
	if !selected {
		if d.Notice == "" {
			d.center()
		}
		return
	}
	levels, sign := data.Bids, 1
	if d.Focus < 0 {
		levels, sign = data.Asks, -1
	}
	if v, ok := d.Selected(); ok && v.Price == old.Price {
		return
	}
	for i, v := range levels {
		if v.Price == old.Price {
			d.Focus = sign * (i + 1)
			return
		}
	}
	// Different decimal encodings of the exact same price are possible.
	if p := portfolio.Rational(&old.Price); p != nil {
		for i, v := range levels {
			if q := portfolio.Rational(&v.Price); q != nil && p.Cmp(q) == 0 {
				d.Focus = sign * (i + 1)
				return
			}
		}
	}
	d.Focus, d.Notice = 0, "Уровень исчез. Выберите цену заново."
}

func (d *Depth) SetProblem(reason string) {
	*d = Depth{Active: true, Problem: reason, Own: d.Own, OwnKnown: d.OwnKnown}
}

func (d *Depth) move(delta int) {
	if d.Focus == 0 {
		d.center()
		return
	}
	next := d.Focus + delta
	if next == 0 {
		next += delta
	}
	if next >= -len(d.Data.Asks) && next <= len(d.Data.Bids) {
		d.Focus, d.Notice = next, ""
	}
}

func (m *Model) CanDepthOrder(side order.Side) bool {
	d := &m.Depth
	v, ok := d.Selected()
	if !ok || !d.Active || d.Problem != "" || d.Updated.IsZero() || d.Data.Symbol != m.Selected() || m.ViewOnly || m.Error != "" || m.Busy {
		return false
	}
	r := m.Current()
	if r.Position.Symbol != d.Data.Symbol || order.TradeAccess(r, side) != order.AccessAllowed {
		return false
	}
	if side == order.Sell {
		if q := portfolio.Rational(r.Position.Quantity); q == nil || q.Sign() <= 0 {
			return false
		}
	}
	p := portfolio.Rational(&v.Price)
	return p != nil && p.Sign() > 0
}

func (m *Model) depthInput(k Key, now time.Time) Effect {
	d := &m.Depth
	switch k {
	case Back, Left:
		m.Depth = Depth{}
	case Accept:
		d.center()
	case Up:
		d.move(-1)
	case Down:
		d.move(1)
	case Toggle, ActionY:
		side := order.Buy
		if k == ActionY {
			side = order.Sell
		}
		if !m.CanDepthOrder(side) {
			return None
		}
		wall := now.Round(0).Sub(d.Updated.Round(0))
		if age := now.Sub(d.Updated); age < 0 || age > DepthExpiry || wall > DepthExpiry || wall < 0 {
			d.SetProblem("Данные устарели. Ждём обновления.")
			return None
		}
		level, _ := d.Selected()
		if m.openTicket(side) == FetchOrder {
			m.Ticket.DepthPrice = level.Price
			return FetchOrder
		}
	}
	return None
}
