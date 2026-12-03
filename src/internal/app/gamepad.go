// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package app

import "time"

// Gamepad translates physical face buttons before dispatch. The desktop
// keyboard and the order editor keep their original bindings.
type Gamepad struct {
	lastA time.Time
}

func (g *Gamepad) Key(m *Model, key Key, now time.Time) Key {
	if m.Security.Modal() {
		return key
	}
	last := g.lastA
	if key == Accept {
		g.lastA = now
	}
	if m.Page != Instrument || m.Menu.Open || m.Help || m.Info || m.Ticket.Active() || m.Book.Mode != 0 || m.ConfirmLogout {
		return key
	}
	if m.Enlarged {
		switch key {
		case Toggle:
			return Accept // X restores the normal chart
		case Prev:
			return Toggle // L1 toggles candles on both chart sizes
		case Accept, ActionY:
			return 0 // no trade buttons on the enlarged chart
		}
		return key
	}
	switch key {
	case Toggle:
		return Accept // X enlarges the chart or centers the book
	case ActionY, Accept:
		if m.Busy || m.Error != "" || m.Selected() == "" {
			return 0
		}
		if key == ActionY {
			return Toggle // green Y opens a buy draft
		}
		// SDL filters held buttons. Also ignore a second tap immediately
		// after A opened the instrument or selected the book in the menu.
		if !last.IsZero() && now.Sub(last) < 300*time.Millisecond {
			return 0
		}
		return ActionY // red A opens a sell draft
	}
	return key
}
