// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func waitForLogin(t *testing.T, term *terminal) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for term.model.Busy && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		term.frame(nil)
	}
	if term.model.Busy {
		t.Fatal("login did not complete")
	}
}

func resumableDevice(t *testing.T, stored *string, dir string) *terminal {
	t.Helper()
	term := testDevice(t)
	term.file = filepath.Join(dir, "unused.txt")
	term.model.CanResume = true
	term.memory = loginMemory{
		load:   func() (string, error) { return *stored, nil },
		save:   func(key string) error { *stored = key; return nil },
		forget: func() error { *stored = ""; return nil },
	}
	term.auth = func(_ context.Context, key string) connection {
		if key != app.KeyPrefix+"a" {
			return connection{err: errors.New("invalid test key")}
		}
		return connection{session: domain.Session{AccountIDs: []string{"00123456"}}}
	}
	return term
}

func TestResumeAfterExplicitClose(t *testing.T) {
	dir := t.TempDir()
	data, err := json.Marshal(labels{accountKey("00123456"): {Name: "Основной", Kind: "brokerage"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	checkAccount := func(term *terminal) {
		t.Helper()
		m := &term.model
		if m.Page != app.Accounts || !m.CanResume || m.Restoring || len(m.Accounts) != 1 || m.LabelsFailed ||
			m.Accounts[0].Alias != "Основной" || m.Accounts[0].Number != "КлФ-00123456" || m.Accounts[0].Kind != "Брокерский" {
			t.Fatal("interactive login lost the alias or full number")
		}
	}
	var stored string
	first := resumableDevice(t, &stored, dir)
	first.restore()
	if first.model.Page != app.Welcome || first.model.Restoring || first.model.Busy {
		t.Fatal("empty storage must show normal welcome")
	}
	first.frame([]app.Key{app.Accept, app.Accept, app.Help})
	waitForLogin(t, first)
	checkAccount(first)
	if _, done := first.frame([]app.Key{app.Back, app.Down, app.Back, app.Back, app.Accept}); done || stored != "" || first.model.ConfirmLogout {
		t.Fatal("cancel or stay closed the app or remembered the key")
	}
	if _, done := first.frame([]app.Key{app.Back, app.Down, app.Accept}); !done || stored != app.KeyPrefix+"a" {
		t.Fatal("close did not save the key and stop the app")
	}
	first.logout()
	second := resumableDevice(t, &stored, dir)
	// Rights may change while the process is stopped.
	auth := second.auth
	second.auth = func(ctx context.Context, key string) connection {
		conn := auth(ctx, key)
		conn.session.ReadOnly = true
		return conn
	}
	second.restore()
	waitForLogin(t, second)
	checkAccount(second)
	if !second.current.session.ReadOnly || second.model.Keyboard.Len() != 0 {
		t.Fatal("restore did not obtain fresh permissions")
	}
	if _, done := second.frame([]app.Key{app.Back, app.Down, app.Down, app.Accept}); done || stored != "" ||
		second.model.Page != app.Welcome || !second.model.CanResume || len(second.model.Accounts) > 0 || second.current.remember != nil ||
		len(second.current.session.AccountIDs) > 0 {
		t.Fatal("explicit sign-out should clear login and return to welcome")
	}
	second.restore()
	if second.model.Busy || second.model.Restoring {
		t.Fatal("restored a forgotten login")
	}
}

func TestResumeStorageFailureKeepsSession(t *testing.T) {
	stored := app.KeyPrefix + "a"
	term := resumableDevice(t, &stored, t.TempDir())
	failure := errors.New("private store details")
	term.memory.save = func(string) error { return failure }
	term.memory.forget = func() error { return failure }
	term.restore()
	waitForLogin(t, term)
	for _, keys := range [][]app.Key{{app.Back, app.Down, app.Accept}, {app.Down, app.Accept}} {
		_, done := term.frame(keys)
		m := &term.model
		if done || !m.ConfirmLogout || m.ExitError == "" || strings.Contains(m.ExitError, "private") || m.Page != app.Accounts || !term.current.session.CanView("00123456") {
			t.Fatal("storage failure leaked details, closed the app or lost the active session")
		}
	}
	term.frame([]app.Key{app.Back})
	if term.model.ExitError != "" || term.model.ConfirmLogout {
		t.Fatal("dismissed modal still has error")
	}
}

func TestResumeRetryAndForget(t *testing.T) {
	stored := app.KeyPrefix + "a"
	term := resumableDevice(t, &stored, t.TempDir())
	auth := term.auth
	term.auth = func(context.Context, string) connection { return connection{err: errors.New("offline")} }
	term.restore()
	waitForLogin(t, term)
	if !term.model.Restoring || term.model.Error == "" || stored == "" {
		t.Fatal("temporary outage discarded the stored key")
	}
	term.auth = auth
	term.frame([]app.Key{app.Accept})
	waitForLogin(t, term)
	if term.model.Page != app.Accounts || term.model.Error != "" || term.model.Restoring {
		t.Fatal("failed to retry login")
	}
	term.logout()
	term = resumableDevice(t, &stored, t.TempDir())
	term.auth = func(ctx context.Context, _ string) connection {
		<-ctx.Done()
		return connection{err: ctx.Err()}
	}
	term.restore()
	term.frame([]app.Key{app.Back, app.Toggle, app.Back})
	if stored == "" || !term.model.Restoring || term.model.Busy || term.connect != nil {
		t.Fatal("cancelled login or dismissing confirmation should preserve the key")
	}
	term.frame([]app.Key{app.Toggle, app.Right, app.Accept})
	if stored != "" || term.model.Restoring || term.model.Page != app.Welcome {
		t.Fatal("explicit forget must work offline")
	}
}
