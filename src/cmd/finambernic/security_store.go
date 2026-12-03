package main

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/pin"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func (t *terminal) saveSecuritySettings() {
	g, s := &t.guard, &t.model.Security
	next := g.record
	next.Settings = pin.Settings{Sleep: s.Sleep, IdleMinutes: s.IdleMinutes}
	if !next.Enabled() || pin.Save(g.path, next) != nil {
		s.Sleep, s.IdleMinutes = g.record.Settings.Sleep, g.record.Settings.IdleMinutes
		s.Message = "Не удалось сохранить настройки. Проверьте карту."
		t.play(sound.Error)
		return
	}
	g.record = next
}

func (t *terminal) finishCheck(result pinResult, now time.Time) {
	g, s := &t.guard, &t.model.Security
	t.dirty = true
	s.Count = 0
	if g.interrupted {
		g.interrupted = false
		// A late success must never open the session. A wrong code still
		// counts towards the retry limit even if focus changed mid-check.
		if result.valid || !g.record.Enabled() {
			return
		}
	}
	if s.Screen == app.SecurityRepeat {
		if !result.valid {
			t.securityScreen(app.SecurityCreate)
			s.Message = "Не удалось задать код. Повторите ввод."
			return
		}
		t.replaceCode(result.record, result.key)
		return
	}
	if !result.valid {
		g.record.Failures++
		if g.record.Failures >= 5 {
			g.record.Failures = 0
			g.record.BlockedUntil = now.Add(30 * time.Second)
		}
		s.Message = "Неверный код. Попробуйте ещё раз."
		if pin.Save(g.path, g.record) != nil {
			s.Message = "Неверный код. Проверьте запись на карту."
		}
		t.updateWait(now)
		t.play(sound.Error)
		return
	}
	if g.record.Failures != 0 || !g.record.BlockedUntil.IsZero() {
		g.record.Failures, g.record.BlockedUntil = 0, time.Time{}
		if pin.Save(g.path, g.record) != nil {
			s.Message = "Не удалось обновить настройки. Проверьте карту."
			return
		}
	}
	switch s.Screen {
	case app.SecurityChange:
		t.securityScreen(app.SecurityCreate)
	case app.SecurityDisable:
		t.replaceCode(pin.Record{Skipped: true}, pin.Key{})
	case app.SecurityLocked:
		g.key = result.key
		t.unlock(now)
		t.play(sound.Open)
	}
}

// Revoke a previous remembered login before installing the new policy. A
// failed rewrap may require a new login, but never leaves an unprotected
// credential behind after enabling a code. Do not opt new users into saving.
func (t *terminal) replaceCode(next pin.Record, key pin.Key) {
	g, s := &t.guard, &t.model.Security
	inSettings := t.model.Menu.Open
	remembered := false
	if t.memory.load != nil {
		old, err := t.memory.load()
		if err != nil || old != "" && (t.memory.forget == nil || t.memory.forget() != nil) {
			t.cancelSetup()
			s.Message = "Не удалось обновить сохранённый вход."
			return
		}
		remembered = old != "" && t.model.CanResume
	}
	if pin.Save(g.path, next) != nil {
		t.cancelSetup()
		s.Message = "Код не изменён. Проверьте запись на карту."
		if remembered {
			s.Message = "Код не изменён. Сохраните вход заново при выходе."
		}
		t.play(sound.Error)
		return
	}
	g.record, g.key = next, key
	t.play(sound.Login)
	if inSettings {
		t.securityScreen(app.SecuritySettings)
		s.Success = true
		if next.Enabled() {
			s.Message = "Код задан. Вход защищён."
		} else {
			s.Message = "Код при запуске отключён."
		}
	} else {
		t.securityScreen(app.SecurityNone)
		t.showAccounts()
	}
	if remembered && (t.current.remember == nil || t.current.remember() != nil) {
		if !inSettings {
			t.model.Menu = app.Menu{Open: true, Item: app.NavAccounts}
			t.securityScreen(app.SecuritySettings)
		}
		s.Success = false
		s.Message = "Код изменён. Сохраните вход заново при выходе."
	}
}

func (t *terminal) resetLock() {
	g, m := &t.guard, &t.model
	if !m.Security.CanReset || !m.Interactive {
		return
	}
	// Clearing the verifier first would allow access to the previous session.
	if m.CanResume && (t.memory.forget == nil || t.memory.forget() != nil) {
		m.Security.Message = "Не удалось удалить сохранённый вход."
		return
	}
	t.closeSession()
	m.ResetLogin()
	g.clear()
	g.restore = false
	next := pin.Record{Skipped: true}
	if pin.Save(g.path, next) != nil {
		t.securityScreen(app.SecurityBroken)
		g.broken = true
		m.Security.Message = "Код не сброшен. Проверьте запись на карту."
		return
	}
	g.broken, g.record = false, next
	t.securityScreen(app.SecurityNone)
}
