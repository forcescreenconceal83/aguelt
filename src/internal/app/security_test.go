// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func TestSecurityMenuAndSoundTabs(t *testing.T) {
	for _, tt := range []struct {
		name string
		page Page
		item Section
	}{
		{"accounts", Accounts, NavAccounts},
		{"portfolio", Holdings, NavHoldings},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{Page: tt.page, Accounts: make([]AccountCard, 2), Account: 1}
			m.Sound.Settings = sound.DefaultSettings()
			expectInput(t, &m, Help, None, sound.Open)
			if !m.Menu.Open || m.Menu.Item != tt.item {
				t.Fatal("wrong menu selection")
			}
			if tt.page == Accounts {
				// Account-specific actions must not run before opening an account.
				for _, k := range []Key{Up, Down, Left, Right, ActionY, OrdersKey, Refresh} {
					expectInput(t, &m, k, None, sound.Silent)
				}
				expectInput(t, &m, Accept, None, sound.Open)
				if m.Menu.Open || m.Busy {
					t.Fatal("menu opened an account")
				}
				expectInput(t, &m, Help, None, sound.Open)
			}
			expectInput(t, &m, Prev, None, sound.Open)
			if m.Security.Screen != SecuritySettings || m.Security.Modal() || m.Sound.Open {
				t.Fatal("expected security first")
			}
			expectInput(t, &m, Next, None, sound.Tab)
			if !m.Sound.Open || m.Security.Screen != SecurityNone {
				t.Fatal("sound tab unreachable")
			}
			expectInput(t, &m, Left, None, sound.Tick)
			expectInput(t, &m, Prev, SaveSound, sound.Tab)
			if m.Sound.Open || m.Security.Screen != SecuritySettings || m.Sound.Settings.Volume != 40 {
				t.Fatal("sound changes lost on tab switch")
			}
			expectInput(t, &m, Back, None, sound.Back)
			if !m.Menu.Open || m.Menu.Item != tt.item || m.Security.Screen != SecurityNone {
				t.Fatal("did not return to menu")
			}
			expectInput(t, &m, Toggle, None, sound.Open)
			if !m.Help || m.Menu.Open {
				t.Fatal("menu help unreachable")
			}
			expectInput(t, &m, Back, None, sound.Back)
			if m.Help || m.Page != tt.page || m.Account != 1 || m.ConfirmLogout {
				t.Fatal("settings changed the underlying screen")
			}
		})
	}
}

func TestSecuritySettingsRequestPIN(t *testing.T) {
	for _, tt := range []struct {
		name    string
		enabled bool
		want    SecurityScreen
	}{
		{"create", false, SecurityCreate},
		{"change", true, SecurityChange},
		{"disable", true, SecurityDisable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{Page: Holdings, Security: Security{Enabled: tt.enabled}}
			expectInput(t, &m, Help, None, sound.Open)
			expectInput(t, &m, Prev, None, sound.Open)
			if !tt.enabled {
				for _, k := range []Key{Down, Right, Up, Left} {
					expectInput(t, &m, k, None, sound.Silent)
					if m.Security.Field != 0 {
						t.Fatal("unprotected device can edit lock timers")
					}
				}
			}
			if tt.want == SecurityChange {
				expectInput(t, &m, Down, None, sound.Tick)
			}
			expectInput(t, &m, Accept, None, sound.Open)
			if m.Security.Screen != tt.want || m.Security.Enabled != tt.enabled || !m.Security.Entering() {
				t.Fatal("protection changed before entering the code")
			}
		})
	}
}

func TestSecuritySleepAndIdle(t *testing.T) {
	m := Model{Page: Accounts, Security: Security{Enabled: true}}
	expectInput(t, &m, Help, None, sound.Open)
	expectInput(t, &m, Prev, None, sound.Open)
	expectInput(t, &m, Up, None, sound.Tick)
	for _, step := range []struct {
		k       Key
		minutes int
	}{
		{Left, 15}, {Right, 0}, {Accept, 1}, {Right, 5}, {Right, 15}, {Accept, 0}, {Left, 15}, {Left, 5},
	} {
		expectInput(t, &m, step.k, SaveSecurity, sound.Tick)
		if m.Security.IdleMinutes != step.minutes {
			t.Fatalf("got %d minutes want %d", m.Security.IdleMinutes, step.minutes)
		}
	}
	expectInput(t, &m, Up, None, sound.Tick)
	expectInput(t, &m, Left, None, sound.Silent)
	expectInput(t, &m, Right, SaveSecurity, sound.Tick)
	expectInput(t, &m, Right, None, sound.Silent)
	expectInput(t, &m, Left, SaveSecurity, sound.Tick)
	expectInput(t, &m, Accept, SaveSecurity, sound.Tick)
	expectInput(t, &m, Help, None, sound.Back)
	expectInput(t, &m, Help, None, sound.Back)
	m.Clear()
	m.ResetLogin()
	if !m.Security.Enabled || !m.Security.Sleep || m.Security.IdleMinutes != 5 || m.Security.Screen != SecurityNone {
		t.Fatal("account change or logout lost device preferences")
	}
}

func TestSecurityModalBlocksOrdinaryInput(t *testing.T) {
	for _, screen := range []SecurityScreen{SecurityOffer, SecurityCreate, SecurityRepeat, SecurityChange, SecurityDisable, SecurityLocked, SecurityReset, SecurityBroken} {
		m := ticketModel()
		m.Security.Screen = screen
		wantEntry := screen != SecurityOffer && screen != SecurityReset && screen != SecurityBroken
		if !m.Security.Modal() || m.Security.Entering() != wantEntry {
			t.Fatalf("wrong input mode for screen %d", screen)
		}
		for _, k := range []Key{Accept, Back, Toggle, ActionY, OrdersKey, Help, Prev, Next, Left, Right, Up, Down, Refresh, ReleaseAccept, CancelHold} {
			expectInput(t, &m, k, None, sound.Silent)
		}
		if m.Security.Screen != screen || m.Page != Instrument || m.Book.Mode != 0 || m.Ticket.Active() || m.Menu.Open || m.Enlarged || m.Info || m.Help {
			t.Fatalf("input reached the instrument through screen %d", screen)
		}
		expectInput(t, &m, Close, Quit, sound.Silent)
	}
}

func TestSecurityGamepadKeepsPhysicalLabels(t *testing.T) {
	m := ticketModel()
	m.Security.Screen = SecurityLocked
	var pad Gamepad
	for _, enlarged := range []bool{false, true} {
		m.Enlarged = enlarged
		for _, k := range []Key{Up, Down, Left, Right, Accept, Accept, Back, Toggle, ActionY, Prev, Help, OrdersKey} {
			if got := pad.Key(&m, k, time.Unix(400, 0)); got != k {
				t.Fatalf("PIN button %d remapped to %d", k, got)
			}
		}
	}
}

func TestSecurityInterruptsConfirmation(t *testing.T) {
	now := time.Unix(400, 0)
	for _, mode := range []BookMode{0, ReviewCancel, ReviewResolve} {
		m := Model{Page: Instrument, Book: Book{Mode: mode}}
		if mode == 0 {
			m.Ticket.Stage = ReviewOrder
			m.Ticket.Draft.Kind = order.Limit
		}
		m.HandleAt(Right, now)
		m.HandleAt(Accept, now)
		if m.AdvanceHold(now.Add(500*time.Millisecond)) != None || m.Hold.Progress != 50 {
			t.Fatal("hold did not start")
		}
		m.Security.Screen = SecurityLocked
		if got := m.AdvanceHold(now.Add(time.Second)); got != None || m.Hold != (Hold{}) {
			t.Fatalf("lock allowed held action %d for mode %d", got, mode)
		}
	}
}
