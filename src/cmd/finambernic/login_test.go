// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/ui"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func testDevice(t *testing.T) *terminal {
	t.Helper()
	r, err := ui.New(false)
	if err != nil {
		t.Fatal(err)
	}
	term := &terminal{renderer: r, pad: &app.Gamepad{}, model: app.Model{Interactive: true}}
	t.Cleanup(term.logout)
	return term
}

func TestDeviceLogin(t *testing.T) {
	term := testDevice(t)
	m := &term.model
	requests := make(chan string, 2)
	term.auth = func(ctx context.Context, key string) connection {
		requests <- key
		if key != app.KeyPrefix+"b" {
			return connection{err: status.Error(codes.Unauthenticated, "private diagnostic")}
		}
		return connection{session: domain.Session{AccountIDs: []string{"test-id"}, ReadOnly: true}}
	}
	press := func(keys ...app.Key) {
		t.Helper()
		term.frame(keys)
		until := time.Now().Add(time.Second)
		for m.Busy && time.Now().Before(until) {
			time.Sleep(time.Millisecond)
			term.frame(nil)
		}
		if m.Busy {
			t.Fatal("login did not complete")
		}
	}
	press(app.Help, app.Back, app.Accept, app.Accept, app.Help)
	if m.Page != app.EnterKey || len(requests) != 1 || <-requests != app.KeyPrefix+"a" || m.Error == "" || m.Keyboard.Len() == 0 {
		t.Fatal("rejected token should be editable")
	}
	press(app.Toggle, app.Right, app.Accept, app.Help)
	if len(requests) != 1 || <-requests != app.KeyPrefix+"b" || m.Page != app.Accounts || len(m.Accounts) != 1 || m.Keyboard.Len() != 0 || m.Error != "" || term.phone.server != nil {
		t.Fatal("corrected token did not open accounts or retained raw input")
	}
	press(app.Back, app.Right, app.Accept)
	if m.Page != app.Welcome || !m.Interactive || len(m.Accounts) != 0 {
		t.Fatal("logout should return to device sign in")
	}
	press(app.Accept, app.Accept, app.Back)
	if m.Page != app.Welcome || m.Keyboard.Len() != 0 || len(requests) != 0 {
		t.Fatal("editing cancellation retained or submitted input")
	}
}

func TestInteractiveLoginAcceptsBothKeyTypes(t *testing.T) {
	for _, page := range []app.Page{app.PairPhone, app.EnterKey} {
		for _, readOnly := range []bool{false, true} {
			term := testDevice(t)
			m := &term.model
			term.auth = func(_ context.Context, key string) connection {
				if key != app.KeyPrefix+"a" {
					return connection{err: status.Error(codes.Unauthenticated, "bad input")}
				}
				return connection{session: domain.Session{AccountIDs: []string{"example"}, ReadOnly: readOnly}}
			}
			if page == app.EnterKey {
				term.frame([]app.Key{app.Accept, app.Accept, app.Help})
			} else {
				m.Page, m.Busy = app.PairPhone, true
				term.begin(app.KeyPrefix + "a")
			}
			deadline := time.Now().Add(2 * time.Second)
			for m.Busy && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
				term.frame(nil)
			}
			if m.Page != app.Accounts || m.Error != "" || m.ConfirmFull || len(m.Accounts) != 1 || m.Keyboard.Len() != 0 {
				t.Fatalf("login must open accounts directly: page=%d, readonly=%t", page, readOnly)
			}
			s := term.current.session
			if !s.CanView("example") || s.CanTrade("example") == readOnly {
				t.Fatal("login lost key permissions")
			}
			term.frame([]app.Key{app.Back, app.Right, app.Accept})
			if m.Page != app.Welcome || term.current.session.CanView("example") || term.current.session.CanTrade("example") {
				t.Fatal("logout retained access")
			}
		}
	}
}

func TestDeviceLoginCancel(t *testing.T) {
	term := testDevice(t)
	stopped := make(chan struct{})
	term.auth = func(ctx context.Context, key string) connection {
		<-ctx.Done()
		close(stopped)
		return connection{err: ctx.Err()}
	}
	term.frame([]app.Key{app.Accept, app.Accept, app.Help, app.Back})
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("login worker survived cancellation")
	}
	if term.connect != nil || term.model.Busy || term.model.Keyboard.Len() != 0 || !term.model.Interactive {
		t.Fatal("pending login state survived cancellation")
	}
}
