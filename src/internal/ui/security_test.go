// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"bytes"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func TestSecurityMasksOtherScreens(t *testing.T) {
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, screen := range []app.SecurityScreen{app.SecurityLocked, app.SecurityBroken, app.SecurityReset} {
		m := app.Model{Security: app.Security{Screen: screen, CanReset: true}}
		want := bytes.Clone(p.Draw(&m).Pix)
		m.Page, m.Busy = app.Accounts, true
		m.Accounts = []app.AccountCard{{Alias: "Не показывать"}}
		m.Menu.Open, m.Help, m.ConfirmLogout = true, true, true
		m.Book.Mode, m.Book.Loading = app.OrderDetail, true
		m.Error, m.ExitError = "Скрытая ошибка", "Не показывать"
		if !bytes.Equal(want, p.Draw(&m).Pix) || Animating(&m) {
			t.Fatalf("screen %v leaked information behind the lock", screen)
		}
	}
}

func TestSecurityScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := app.Model{Page: app.Accounts, Accounts: []app.AccountCard{{Alias: "Основной", Kind: "Брокерский"}}}
		p.Version = "dev"
		tradeFrame(t, p, &m, "pin-accounts")
		m.Handle(app.Help)
		tradeFrame(t, p, &m, "pin-menu")
		m.Handle(app.Prev)
		tradeFrame(t, p, &m, "pin-settings")
		if m.Security.Screen != app.SecuritySettings || p.img.RGBAAt(30, 118) != gold {
			t.Fatal("account menu should open the security tab")
		}
		m.Security.Enabled, m.Security.Sleep, m.Security.IdleMinutes = true, true, 5
		m.Handle(app.Up)
		tradeFrame(t, p, &m, "pin-security")
		if p.img.RGBAAt(30, 322) != gold {
			t.Fatal("idle timer should have focus")
		}
		for _, tc := range []struct {
			name string
			s    app.Security
		}{
			{"offer", app.Security{Screen: app.SecurityOffer}},
			{"create", app.Security{Screen: app.SecurityCreate}},
			{"repeat", app.Security{Screen: app.SecurityRepeat, Count: 3}},
			{"change", app.Security{Screen: app.SecurityChange}},
			{"disable", app.Security{Screen: app.SecurityDisable}},
			{"locked", app.Security{Screen: app.SecurityLocked, CanReset: true, Count: 2}},
			{"busy", app.Security{Screen: app.SecurityLocked, CanReset: true, Busy: true, Count: 6}},
			{"wait", app.Security{Screen: app.SecurityLocked, CanReset: true, Wait: 30}},
			{"error", app.Security{Screen: app.SecurityLocked, Message: "Неверный код. Попробуйте ещё раз."}},
			{"reset", app.Security{Screen: app.SecurityReset}},
			{"broken", app.Security{Screen: app.SecurityBroken, CanReset: true}},
			{"broken-file", app.Security{Screen: app.SecurityBroken}},
		} {
			m.Security = tc.s
			tradeFrame(t, p, &m, "pin-"+tc.name)
			if Animating(&m) != tc.s.Busy {
				t.Fatal("incorrect animation state", tc.name)
			}
			if tc.s.Entering() {
				for i := range 6 {
					if (p.img.RGBAAt(152+67*i, 332) == gold) != (i < tc.s.Count) {
						t.Fatalf("wrong number of masked presses for %s", tc.name)
					}
				}
			}
		}
	}
}
