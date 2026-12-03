// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/pin"
)

var firstCode = []app.Key{app.Accept, app.Back, app.Toggle, app.ActionY, app.Left, app.Down}
var otherCode = []app.Key{app.Up, app.Up, app.Left, app.Right, app.Accept, app.Back}

func waitForCode(t *testing.T, term *terminal) {
	t.Helper()
	until := time.Now().Add(15 * time.Second)
	for term.model.Security.Busy && time.Now().Before(until) {
		time.Sleep(2 * time.Millisecond)
		term.frame(nil)
	}
	if term.model.Security.Busy || term.guard.check != nil {
		t.Fatal("PIN check did not finish")
	}
}

func expectScreen(t *testing.T, term *terminal, screen app.SecurityScreen) {
	t.Helper()
	if got := term.model.Security.Screen; got != screen {
		t.Fatalf("got security screen %d, want %d", got, screen)
	}
}

func createCode(t *testing.T, term *terminal, buttons []app.Key) {
	t.Helper()
	expectScreen(t, term, app.SecurityCreate)
	term.frame(buttons)
	expectScreen(t, term, app.SecurityRepeat)
	term.frame(buttons)
	waitForCode(t, term)
	if !term.model.Security.Enabled {
		t.Fatal("code was not saved")
	}
}

func TestPINOfferProtectsRememberedLogin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "security.json")
	stored := app.KeyPrefix + "a"
	first := resumableDevice(t, &stored, dir)
	first.initSecurity(path, time.Now())
	waitForLogin(t, first)
	expectScreen(t, first, app.SecurityOffer)
	first.frame([]app.Key{app.Accept, app.Accept})
	if first.model.Security.Count != 0 {
		t.Fatal("opening button leaked into entry")
	}
	first.frame([]app.Key{app.Up, app.Up, app.Prev})
	if first.model.Security.Count != 1 {
		t.Fatal("erase failed")
	}
	first.frame([]app.Key{app.Help})
	expectScreen(t, first, app.SecurityOffer)
	first.frame([]app.Key{app.Accept})
	first.frame(firstCode)
	first.frame(otherCode)
	expectScreen(t, first, app.SecurityCreate)
	if first.model.Security.Message == "" || first.guard.first != (pin.Code{}) {
		t.Fatal("bad confirmation accepted or retained")
	}
	createCode(t, first, firstCode)
	expectScreen(t, first, app.SecurityNone)
	if first.model.Page != app.Accounts || !pin.IsSealed(stored) {
		t.Fatal("did not protect pre-existing remembered login")
	}
	if _, done := first.frame([]app.Key{app.Back, app.Down, app.Accept}); !done || !pin.IsSealed(stored) {
		t.Fatal("close did not keep login sealed")
	}
	first.logout()
	second := resumableDevice(t, &stored, dir)
	load := second.memory.load
	loads := 0
	second.memory.load = func() (string, error) { loads++; return load() }
	second.initSecurity(path, time.Now())
	second.restore()
	expectScreen(t, second, app.SecurityLocked)
	second.frame([]app.Key{app.Help})
	expectScreen(t, second, app.SecurityReset)
	second.frame([]app.Key{app.Back})
	second.frame(otherCode)
	waitForCode(t, second)
	expectScreen(t, second, app.SecurityLocked)
	if loads != 0 || second.connect != nil || len(second.model.Accounts) != 0 {
		t.Fatal("locked terminal tried to log in")
	}
	second.frame(firstCode)
	waitForCode(t, second)
	waitForLogin(t, second)
	expectScreen(t, second, app.SecurityNone)
	if loads != 1 || second.model.Page != app.Accounts || second.guard.record.Failures != 0 {
		t.Fatal("unlock did not restore a fresh authenticated session")
	}
}

func TestPINSkipSettingsAndChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "security.json")
	stored := app.KeyPrefix + "a"
	term := resumableDevice(t, &stored, dir)
	term.initSecurity(path, time.Now())
	waitForLogin(t, term)
	term.frame([]app.Key{app.Back})
	r, err := pin.Load(path)
	if err != nil || !r.Skipped || term.model.Page != app.Accounts {
		t.Fatal("skip did not persist")
	}
	term.logout()
	term = resumableDevice(t, &stored, dir)
	term.initSecurity(path, time.Now())
	waitForLogin(t, term)
	expectScreen(t, term, app.SecurityNone)
	term.frame([]app.Key{app.Help, app.Prev, app.Accept})
	createCode(t, term, firstCode)
	expectScreen(t, term, app.SecuritySettings)
	oldWrapped := stored
	term.frame([]app.Key{app.Down, app.Down, app.Left, app.Down, app.Right, app.Right})
	r, err = pin.Load(path)
	if err != nil || r.Settings.Sleep || r.Settings.IdleMinutes != 5 {
		t.Fatal("lost lock preferences")
	}
	term.frame([]app.Key{app.Up, app.Up, app.Accept})
	expectScreen(t, term, app.SecurityChange)
	term.frame(otherCode)
	waitForCode(t, term)
	expectScreen(t, term, app.SecurityChange)
	if stored != oldWrapped {
		t.Fatal("wrong code modified saved credentials")
	}
	term.frame(firstCode)
	waitForCode(t, term)
	createCode(t, term, otherCode)
	r, err = pin.Load(path)
	if err != nil || r.Settings.Sleep || r.Settings.IdleMinutes != 5 || stored == oldWrapped || !pin.IsSealed(stored) {
		t.Fatal("change did not preserve preferences and rewrap the credential")
	}
	term.frame([]app.Key{app.Accept})
	expectScreen(t, term, app.SecurityDisable)
	term.frame(firstCode)
	waitForCode(t, term)
	expectScreen(t, term, app.SecurityDisable)
	term.frame(otherCode)
	waitForCode(t, term)
	expectScreen(t, term, app.SecuritySettings)
	if term.model.Security.Enabled || stored != app.KeyPrefix+"a" {
		t.Fatal("failed to disable with the new code")
	}
}

func TestPINLockDisarmsConfirmationAndBlocksInput(t *testing.T) {
	dir := t.TempDir()
	term := testDevice(t)
	term.initSecurity(filepath.Join(dir, "security.json"), time.Now())
	m := &term.model
	m.Page = app.Holdings
	term.frame([]app.Key{app.Help, app.Prev, app.Accept})
	createCode(t, term, firstCode)
	term.frame([]app.Key{app.Back, app.Back})
	m.Book.Mode = app.ReviewCancel
	term.frame([]app.Key{app.Right, app.Accept})
	if !m.Hold.Active() {
		t.Fatal("test requires a pending confirmation")
	}
	term.frame([]app.Key{app.Accept, app.LockEvent, app.CancelHold, app.Accept})
	expectScreen(t, term, app.SecurityLocked)
	if m.Hold.Active() || m.Hold.Armed || m.Book.Mode != app.OrderDetail || term.operation.reply != nil || m.Security.Count != 0 || term.guard.key != (pin.Key{}) {
		t.Fatal("sleep did not clear the pending confirmation or queued buttons")
	}
	term.frame(firstCode)
	term.frame([]app.Key{app.LockEvent, app.CancelHold})
	waitForCode(t, term)
	expectScreen(t, term, app.SecurityLocked)
	term.frame(firstCode)
	waitForCode(t, term)
	expectScreen(t, term, app.SecurityNone)
	if m.Hold.Armed || m.Book.Mode != app.OrderDetail || term.operation.reply != nil {
		t.Fatal("code input reached trading")
	}
	term.guard.record.Settings = pin.Settings{IdleMinutes: 1}
	now := time.Now()
	term.guard.lastInput = now
	term.securityFrame([]app.Key{app.LockEvent, app.CancelHold}, now.Add(30*time.Second))
	term.securityFrame([]app.Key{app.ReleaseAccept}, now.Add(time.Minute-time.Nanosecond))
	expectScreen(t, term, app.SecurityNone)
	term.securityFrame([]app.Key{app.Accept}, now.Add(time.Minute))
	expectScreen(t, term, app.SecurityLocked)
	if m.Security.Count != 0 {
		t.Fatal("idle wake key consumed as first digit")
	}
}

func TestPINCooldownAndReset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "security.json")
	stored := app.KeyPrefix + "a"
	term := resumableDevice(t, &stored, dir)
	term.initSecurity(path, time.Now())
	waitForLogin(t, term)
	term.frame([]app.Key{app.Accept})
	createCode(t, term, firstCode)
	term.frame([]app.Key{app.LockEvent})
	term.frame(otherCode)
	term.frame([]app.Key{app.LockEvent})
	waitForCode(t, term)
	if term.guard.record.Failures != 1 {
		t.Fatal("interruption skipped failed attempt")
	}
	for range 4 {
		term.frame(otherCode)
		waitForCode(t, term)
	}
	term.logout()
	second := resumableDevice(t, &stored, dir)
	second.initSecurity(path, time.Now())
	second.frame(firstCode)
	if second.model.Security.Wait == 0 || second.guard.check != nil || second.model.Security.Count != 0 {
		t.Fatal("restart skipped cooldown")
	}
	second.updateWait(second.guard.record.BlockedUntil)
	if second.model.Security.Wait != 0 {
		t.Fatal("cooldown did not expire")
	}
	second.frame([]app.Key{app.Help})
	second.frame([]app.Key{app.LockEvent, app.ActionY})
	expectScreen(t, second, app.SecurityLocked)
	second.frame([]app.Key{app.Help})
	forget := second.memory.forget
	second.memory.forget = func() error { return errors.New("unavailable") }
	second.frame([]app.Key{app.ActionY})
	expectScreen(t, second, app.SecurityReset)
	if !second.guard.record.Enabled() || !pin.IsSealed(stored) {
		t.Fatal("reset released access without clearing login")
	}
	second.memory.forget = forget
	second.frame([]app.Key{app.ActionY})
	r, err := pin.Load(path)
	if err != nil || !r.Skipped || stored != "" || second.model.Page != app.Welcome || second.connect != nil {
		t.Fatal("reset should require fresh login")
	}
}

func TestPINSettingsSaveFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "security.json")
	stored := app.KeyPrefix + "a"
	term := resumableDevice(t, &stored, dir)
	term.initSecurity(path, time.Now())
	waitForLogin(t, term)
	term.frame([]app.Key{app.Accept})
	createCode(t, term, firstCode)
	original, key := term.guard.record, term.guard.key
	// A directory cannot be replaced with a file, even as root.
	term.guard.path = dir
	term.frame([]app.Key{app.Help, app.Prev, app.Down, app.Down, app.Left})
	if !term.model.Security.Sleep || term.model.Security.Message == "" || term.guard.record != original {
		t.Fatal("unsaved setting applied")
	}
	term.frame([]app.Key{app.Up, app.Up, app.Accept})
	term.frame(firstCode)
	waitForCode(t, term)
	expectScreen(t, term, app.SecuritySettings)
	record, err := pin.Load(path)
	if err != nil || record != original || term.guard.record != original || term.guard.key != key || term.model.Security.Message == "" {
		t.Fatal("write error should preserve the existing code")
	}
	if _, done := term.frame([]app.Key{app.Back, app.Back, app.Back, app.Down, app.Accept}); !done || !pin.IsSealed(stored) {
		t.Fatal("close after a failed change saved an unprotected login")
	}
}

func TestPINRestoreRequiresMatchingProtection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "security.json")
	stored := app.KeyPrefix + "a"
	term := resumableDevice(t, &stored, dir)
	term.initSecurity(path, time.Now())
	waitForLogin(t, term)
	term.frame([]app.Key{app.Accept})
	createCode(t, term, firstCode)
	term.logout()

	// Missing lock metadata must not cause ciphertext to reach the broker.
	missing := resumableDevice(t, &stored, dir)
	missing.initSecurity(filepath.Join(dir, "missing.json"), time.Now())
	if missing.connect != nil || !missing.model.Restoring || missing.model.Error == "" {
		t.Fatal("protected login accepted without lock metadata")
	}

	// A configured lock also rejects an unexpected plaintext login.
	stored = app.KeyPrefix + "a"
	plain := resumableDevice(t, &stored, dir)
	plain.initSecurity(path, time.Now())
	plain.frame(firstCode)
	waitForCode(t, plain)
	if plain.connect != nil || !plain.model.Restoring || plain.model.Error == "" {
		t.Fatal("unprotected login accepted for a locked device")
	}
}

func TestPINCorruptionAndFileLogin(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "security.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	term := testDevice(t)
	term.model.Interactive = false
	term.initSecurity(path, time.Now())
	term.frame([]app.Key{app.Help, app.ActionY, app.Accept, app.Refresh})
	expectScreen(t, term, app.SecurityBroken)
	if term.model.Security.CanReset || term.connect != nil {
		t.Fatal("key file bypassed broken lock")
	}
	if _, done := term.frame([]app.Key{app.OrdersKey}); !done {
		t.Fatal("Select did not quit")
	}
}
