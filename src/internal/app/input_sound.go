package app

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func (h Hold) Active() bool { return !h.started.IsZero() }

// HandleInput compares only the selections changed by this key, before any
// feed updates. Cursor clamps, price ticks and background redraws stay quiet.
func (m *Model) HandleInput(k Key, now time.Time) (Effect, sound.Cue) {
	before := *m
	effect := m.HandleAt(k, now)
	return effect, m.inputCue(&before, k, effect)
}

func (m *Model) inputCue(prev *Model, k Key, effect Effect) sound.Cue {
	switch {
	case prev.Security.Modal() || k == ReleaseAccept || k == CancelHold || k == Close || effect == Quit || effect == SaveAndQuit:
		return sound.Silent
	case effect == PreviewSound:
		return m.Sound.Preview
	case m.Security.Screen != prev.Security.Screen:
		if m.Sound.Open || prev.Sound.Open {
			return sound.Tab
		}
		if m.Security.Screen == SecurityNone {
			return sound.Back
		}
		return sound.Open
	case m.Security.Screen == SecuritySettings:
		if m.Security.Field != prev.Security.Field || effect == SaveSecurity {
			return sound.Tick
		}
		return sound.Silent
	case m.Sound.Open != prev.Sound.Open:
		if m.Sound.Open {
			return sound.Open
		}
		return sound.Back
	case m.Sound.Open:
		if m.Sound.Field != prev.Sound.Field || m.Sound.Preview != prev.Sound.Preview || m.Sound.Settings != prev.Sound.Settings {
			return sound.Tick
		}
		return sound.Silent
	case m.Help != prev.Help || m.Menu.Open != prev.Menu.Open || m.ConfirmLogout != prev.ConfirmLogout:
		if k == Back || k == Help && !m.Help && !m.Menu.Open {
			return sound.Back
		}
		return sound.Open
	case m.Menu.Item != prev.Menu.Item || m.ExitChoice != prev.ExitChoice:
		return sound.Tick
	case m.Menu.Open || m.Help || m.ConfirmLogout || prev.Book.Writing():
		return sound.Silent
	case m.Page != prev.Page || m.Info != prev.Info || m.Enlarged != prev.Enlarged ||
		m.Depth.Active != prev.Depth.Active || m.Market.Searching != prev.Market.Searching ||
		m.Ops.Detail != prev.Ops.Detail || m.Ops.Filtering != prev.Ops.Filtering:
		if k == Back || prev.Depth.Active && !m.Depth.Active || prev.Enlarged && !m.Enlarged {
			return sound.Back
		}
		return sound.Open
	case m.Book.Message != "" && m.Book.Message != prev.Book.Message ||
		m.Ticket.Message != "" && m.Ticket.Message != prev.Ticket.Message ||
		m.Market.Notice != "" && m.Market.Notice != prev.Market.Notice:
		return sound.Blocked
	case m.Book.Mode != prev.Book.Mode || m.Ticket.Stage != prev.Ticket.Stage:
		if m.Book.Mode == ReviewCancel || m.Book.Mode == ReviewResolve {
			return sound.Review
		}
		if k == Back || prev.Ticket.Stage == ReviewOrder {
			return sound.Back
		}
		return sound.Open
	case m.Hold.Armed != prev.Hold.Armed:
		return sound.Tick
	case m.Ticket.Active():
		return m.Ticket.inputCue(&prev.Ticket)
	case len(m.Market.Favorites) > len(prev.Market.Favorites):
		return sound.Favorite
	case len(m.Market.Favorites) < len(prev.Market.Favorites):
		return sound.Back
	case m.Keyboard.Len() != prev.Keyboard.Len() || m.Market.Input != prev.Market.Input:
		return sound.Key
	case m.Page == Instrument && !m.Enlarged && !m.Info && m.Book.Mode == 0 && (k == Toggle || k == ActionY):
		// If a trade button did not open a draft, it was unavailable.
		return sound.Blocked
	case m.tabChanged(prev):
		return sound.Tab
	case m.cursorMoved(prev):
		return sound.Tick
	case effect != None:
		return sound.Open
	}
	return sound.Silent
}

func (m *Model) tabChanged(prev *Model) bool {
	if m.Book.Mode != 0 {
		return m.Book.All != prev.Book.All
	}
	switch m.Page {
	case Instrument:
		return m.Period != prev.Period || m.InfoTab != prev.InfoTab || m.Line != prev.Line
	case Analytics:
		a, b := &m.Analysis, &prev.Analysis
		return a.Tab != b.Tab || a.Metric != b.Metric || a.Group != b.Group || a.Days != b.Days
	case Market:
		a, b := &m.Market, &prev.Market
		return a.Tab != b.Tab || a.Group != b.Group || a.Layout != b.Layout
	case Operations:
		return m.Ops.Days != prev.Ops.Days
	case EnterKey:
		return m.Keyboard.Keys() != prev.Keyboard.Keys()
	}
	return m.Total != prev.Total
}

func (m *Model) cursorMoved(prev *Model) bool {
	if m.Book.Mode != 0 {
		return m.Book.Index != prev.Book.Index
	}
	switch m.Page {
	case Operations:
		a, b := &m.Ops, &prev.Ops
		return a.Index != b.Index || a.Field != b.Field || a.group != b.group || a.Symbol != b.Symbol
	case Analytics:
		a, b := &m.Analysis, &prev.Analysis
		return a.Index != b.Index || a.Day != b.Day || a.Field != b.Field
	case Market:
		a, b := &m.Market, &prev.Market
		return a.Index != b.Index || a.KeyRow != b.KeyRow || a.KeyCol != b.KeyCol
	case EnterKey:
		return m.Keyboard.Selected() != prev.Keyboard.Selected()
	case Welcome:
		return m.PhoneSelected != prev.PhoneSelected
	}
	return m.Account != prev.Account || m.Index != prev.Index ||
		m.CashIndex != prev.CashIndex || m.Depth.Focus != prev.Depth.Focus
}

func (t *Ticket) inputCue(prev *Ticket) sound.Cue {
	switch {
	case t.Draft.Kind != prev.Draft.Kind:
		return sound.Tab
	case t.Draft.Lots != prev.Draft.Lots || t.Stage == EditDigits && !t.CheckPrice && !t.CheckStop && t.Digits.digits != prev.Digits.digits:
		return sound.Lot
	case t.Draft != prev.Draft || t.Digits != prev.Digits || t.UseMargin != prev.UseMargin ||
		t.CheckPrice != prev.CheckPrice || t.CheckStop != prev.CheckStop || t.CheckCondition != prev.CheckCondition || t.CheckMargin != prev.CheckMargin:
		return sound.Tick
	}
	return sound.Silent
}
