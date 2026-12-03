// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package main

import "github.com/Fooxboy/Finambernic/src/internal/pin"

// Only interactive logins can save a key between launches. A file-based
// login may revoke an older saved key when the device code changes.
type loginMemory struct {
	load   func() (string, error)
	save   func(string) error
	forget func() error
}

// Called only by the UI thread, using the current key even when the code
// has been changed since authentication.
func (t *terminal) rememberLogin(secret string, save func(string) error) error {
	if t.guard.record.Enabled() {
		wrapped, err := t.guard.key.Seal(secret)
		if err != nil {
			return err
		}
		return save(wrapped)
	}
	return save(secret)
}

func (t *terminal) restore() {
	m := &t.model
	if m.Security.Modal() || t.guard.record.Enabled() && t.guard.key == (pin.Key{}) {
		return
	}
	t.dirty = true
	key, err := t.memory.load()
	if err == nil && key != "" && (t.guard.record.Enabled() || pin.IsSealed(key)) {
		// Never send a wrapper to the broker or accept a plaintext fallback
		// with a configured lock.
		key, err = t.guard.key.Open(key)
	}
	if err != nil {
		m.Restoring, m.Busy = true, false
		m.Error = "Не удалось прочитать сохранённый ключ."
		return
	}
	if key == "" {
		m.ResetLogin()
		return
	}
	m.Restoring, m.Busy, m.Error = true, true, ""
	// Always authenticate again, including TokenDetails, account list and
	// permissions. A temporary transport failure must not discard the key.
	t.begin(key)
}
