package main

import (
	"crypto/subtle"
	"slices"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/pin"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

// Only the frame loop owns the lock and can release it. A worker computes
// one candidate at a time, never performs I/O and cannot change the session.
type accessLock struct {
	path        string
	record      pin.Record
	key         pin.Key
	entered     pin.Code
	first       pin.Code
	lastInput   time.Time
	restore     bool
	broken      bool
	check       <-chan pinResult
	interrupted bool
}

type pinResult struct {
	record pin.Record
	key    pin.Key
	valid  bool
}

func (g *accessLock) clear() {
	g.entered, g.first, g.key = pin.Code{}, pin.Code{}, pin.Key{}
	// A pending computation can finish even after the window closes.
	g.check = nil
}

func (t *terminal) initSecurity(path string, now time.Time) {
	record, err := pin.Load(path)
	t.guard = accessLock{path: path, record: record, lastInput: now, broken: err != nil, restore: t.model.CanResume}
	switch {
	case err != nil:
		t.securityScreen(app.SecurityBroken)
	case record.Enabled():
		t.securityScreen(app.SecurityLocked)
		t.updateWait(now)
	default:
		t.unlock(now)
	}
}

func (t *terminal) securityScreen(screen app.SecurityScreen) {
	g := &t.guard
	g.entered = pin.Code{}
	if screen != app.SecurityRepeat {
		g.first = pin.Code{}
	}
	t.model.Security = app.Security{
		Screen: screen, Enabled: g.record.Enabled(), CanReset: t.model.Interactive,
		Sleep: g.record.Settings.Sleep, IdleMinutes: g.record.Settings.IdleMinutes,
	}
	t.nextFrame = time.Time{}
	t.dirty = true
}

func (t *terminal) unlock(now time.Time) {
	t.securityScreen(app.SecurityNone)
	t.guard.lastInput = now
	if t.guard.restore {
		t.guard.restore = false
		t.restore()
	}
}

func (t *terminal) afterLogin() {
	g := &t.guard
	if g.path != "" && !g.record.Enabled() && !g.record.Skipped {
		t.securityScreen(app.SecurityOffer)
		return
	}
	t.showAccounts()
}

func (t *terminal) lockScreen() {
	m, g := &t.model, &t.guard
	if m.Sound.Open {
		t.saveSound()
		m.Sound.Open = false
	}
	if m.Book.Writing() && t.operation.cancel != nil {
		t.operation.cancel()
	}
	// Interrupt any review before accepting a single PIN key. In particular
	// never advance an armed submission while it is hidden by the lock.
	if m.HandleAt(app.CancelHold, time.Now()) == app.FetchBook {
		t.nextBook = time.Now()
	}
	m.Hold = app.Hold{}
	t.stopSound()
	t.audio.holding = false
	m.Menu = app.Menu{}
	m.ConfirmLogout = false
	if m.Page == app.PairPhone || m.Page == app.EnterKey {
		t.closeSession()
		m.ResetLogin()
	}
	g.key = pin.Key{}
	t.securityScreen(app.SecurityLocked)
}

func (t *terminal) updateWait(now time.Time) {
	s := &t.model.Security
	wait := 0
	switch s.Screen {
	case app.SecurityLocked, app.SecurityChange, app.SecurityDisable:
		wait = secondsLeft(t.guard.record.BlockedUntil, now)
	}
	if wait != s.Wait {
		s.Wait = wait
		t.dirty = true
	}
}

// Check the deadline before the current batch can refresh lastInput. Market
// updates and controller releases are never activity. Sleep can stop the
// monotonic clock, so also take the elapsed wall time into account.
func (t *terminal) securityFrame(keys []app.Key, now time.Time) (handled, quit bool) {
	g, s := &t.guard, &t.model.Security
	if slices.Contains(keys, app.Close) && (g.path != "" || s.Modal()) {
		return true, true
	}
	wake := slices.Contains(keys, app.LockEvent)
	idle := time.Duration(g.record.Settings.IdleMinutes) * time.Minute
	elapsed := max(now.Sub(g.lastInput), now.Round(0).Sub(g.lastInput.Round(0)))
	needsLock := wake && g.record.Settings.Sleep || idle > 0 && elapsed >= idle
	if g.record.Enabled() && g.key != (pin.Key{}) && needsLock {
		t.lockScreen()
		g.interrupted = g.check != nil
		s.Busy = g.interrupted
		t.updateWait(now)
		return true, false
	}
	if wake && s.Modal() {
		g.entered, s.Count = pin.Code{}, 0
		switch s.Screen {
		case app.SecurityReset:
			t.cancelReset(now)
		case app.SecurityRepeat:
			t.securityScreen(app.SecurityCreate)
		}
		g.interrupted = g.check != nil
		s.Busy = g.interrupted
		t.dirty = true
		return true, false
	}
	for _, k := range keys {
		if k != app.CancelHold && k != app.LockEvent && k != app.ReleaseAccept && k != 0 {
			g.lastInput = now
			break
		}
	}
	if !s.Modal() {
		return false, false
	}
	if g.check != nil {
		select {
		case result := <-g.check:
			g.check, s.Busy = nil, false
			t.finishCheck(result, now)
		default:
		}
		return true, false
	}
	t.updateWait(now)
	for _, k := range keys {
		before := s.Screen
		if t.securityKey(k, now) {
			return true, true
		}
		if s.Screen != before || s.Busy {
			break
		}
	}
	return true, false
}

// These numbers are part of the persisted format, independent of SDL's
// mapping and of the actions assigned to the buttons on trading screens.
func codeButton(k app.Key) byte {
	switch k {
	case app.Up:
		return 1
	case app.Right:
		return 2
	case app.Down:
		return 3
	case app.Left:
		return 4
	case app.Accept:
		return 5
	case app.Back:
		return 6
	case app.Toggle:
		return 7
	case app.ActionY:
		return 8
	}
	return 0
}

func (t *terminal) securityKey(k app.Key, now time.Time) bool {
	g, s := &t.guard, &t.model.Security
	t.dirty = true
	switch s.Screen {
	case app.SecurityOffer:
		switch k {
		case app.Accept:
			t.securityScreen(app.SecurityCreate)
			t.play(sound.Open)
		case app.Back:
			r := pin.Record{Skipped: true}
			if err := pin.Save(g.path, r); err != nil && s.Message == "" {
				s.Message = "Выбор не сохранён. Нажмите ещё раз, чтобы пропустить."
				return false
			}
			g.record = r
			t.securityScreen(app.SecurityNone)
			t.showAccounts()
		}
		return false
	case app.SecurityReset:
		switch k {
		case app.Back, app.Help:
			t.cancelReset(now)
		case app.ActionY:
			t.resetLock()
		}
		return false
	case app.SecurityLocked, app.SecurityBroken:
		if k == app.OrdersKey {
			return true
		}
		if k == app.Help && s.CanReset {
			t.securityScreen(app.SecurityReset)
			return false
		}
	default:
		if k == app.Help {
			t.cancelSetup()
			t.play(sound.Back)
			return false
		}
	}
	if !s.Entering() || s.Wait > 0 {
		return false
	}
	if k == app.Prev && s.Count > 0 {
		s.Count--
		g.entered[s.Count] = 0
		t.play(sound.Back)
		return false
	}
	button := codeButton(k)
	if button == 0 {
		return false
	}
	s.Message = ""
	g.entered[s.Count] = button
	s.Count++
	t.play(sound.Key)
	if s.Count < len(g.entered) {
		return false
	}
	switch s.Screen {
	case app.SecurityCreate:
		g.first = g.entered
		t.securityScreen(app.SecurityRepeat)
	case app.SecurityRepeat:
		if subtle.ConstantTimeCompare(g.first[:], g.entered[:]) != 1 {
			t.securityScreen(app.SecurityCreate)
			s.Message = "Коды не совпали. Начните заново."
			t.play(sound.Error)
		} else {
			t.startCheck(true)
		}
	default:
		t.startCheck(false)
	}
	return false
}

func (t *terminal) cancelSetup() {
	if t.model.Menu.Open {
		t.securityScreen(app.SecuritySettings)
	} else {
		t.securityScreen(app.SecurityOffer)
	}
}

func (t *terminal) cancelReset(now time.Time) {
	if t.guard.broken {
		t.securityScreen(app.SecurityBroken)
		return
	}
	t.securityScreen(app.SecurityLocked)
	t.updateWait(now)
}

func (t *terminal) startCheck(create bool) {
	g := &t.guard
	ch := make(chan pinResult, 1)
	g.check = ch
	g.interrupted = false
	t.model.Security.Busy = true
	go func(r pin.Record, c pin.Code) {
		defer clear(c[:])
		if create {
			settings := r.Settings
			if !r.Enabled() {
				settings.Sleep = true
			}
			next, key, err := pin.New(c, settings)
			ch <- pinResult{record: next, key: key, valid: err == nil}
			return
		}
		key, ok := r.Unlock(c)
		ch <- pinResult{key: key, valid: ok}
	}(g.record, g.entered)
	g.first, g.entered = pin.Code{}, pin.Code{}
}
