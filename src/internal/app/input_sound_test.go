// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func expectInput(t *testing.T, m *Model, key Key, want Effect, cue sound.Cue) {
	t.Helper()
	got, played := m.HandleInput(key, time.Unix(400, 0))
	if got != want || played != cue {
		t.Fatalf("page %d, key %d: effect %d, cue %d, want effect %d, cue %d", m.Page, key, got, played, want, cue)
	}
}

func TestInputSoundNavigation(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("A@MISX", "B@MISX")}
	expectInput(t, &m, Up, None, sound.Silent)
	expectInput(t, &m, Down, None, sound.Tick)
	expectInput(t, &m, Down, None, sound.Silent)
	expectInput(t, &m, Toggle, None, sound.Tab)
	expectInput(t, &m, Accept, None, sound.Open)
	expectInput(t, &m, ReleaseAccept, None, sound.Silent)
	expectInput(t, &m, Right, None, sound.Tab)
	expectInput(t, &m, Next, None, sound.Open)
	expectInput(t, &m, Left, None, sound.Tab)
	expectInput(t, &m, Back, None, sound.Back)
	expectInput(t, &m, Down, None, sound.Open)
	expectInput(t, &m, Left, None, sound.Back)
	expectInput(t, &m, Back, None, sound.Back)
	expectInput(t, &m, Next, FetchAnalysis, sound.Open)
	expectInput(t, &m, Next, None, sound.Tab)
	expectInput(t, &m, Toggle, None, sound.Tab)
	expectInput(t, &m, CancelHold, None, sound.Silent)
	expectInput(t, &m, Close, Quit, sound.Silent)
}

func TestInputSoundKeyboard(t *testing.T) {
	m := Model{Interactive: true}
	expectInput(t, &m, Down, None, sound.Tick)
	expectInput(t, &m, Up, None, sound.Tick)
	expectInput(t, &m, Accept, None, sound.Open)
	expectInput(t, &m, Right, None, sound.Tick)
	expectInput(t, &m, Accept, None, sound.Key)
	expectInput(t, &m, Toggle, None, sound.Key)
	expectInput(t, &m, Next, None, sound.Tab)
	expectInput(t, &m, ActionY, None, sound.Tab)
	expectInput(t, &m, Back, Logout, sound.Back)
}

func TestInputSoundMarket(t *testing.T) {
	m := Model{Page: Holdings}
	openTestMarket(t, &m)
	expectInput(t, &m, Down, None, sound.Tick)
	expectInput(t, &m, ActionY, SaveMarket, sound.Favorite)
	expectInput(t, &m, Next, None, sound.Tab)
	expectInput(t, &m, Right, None, sound.Silent)
	expectInput(t, &m, ActionY, SaveMarket, sound.Back)
	expectInput(t, &m, Prev, None, sound.Tab)
	expectInput(t, &m, Right, None, sound.Tab)
	expectInput(t, &m, Toggle, None, sound.Open)
	expectInput(t, &m, Toggle, None, sound.Silent)
	expectInput(t, &m, Accept, None, sound.Key)
	expectInput(t, &m, TextStart+'ё', None, sound.Key)
	expectInput(t, &m, Toggle, None, sound.Key)
	expectInput(t, &m, Prev, None, sound.Tab)
	expectInput(t, &m, Down, None, sound.Tick)
	expectInput(t, &m, Back, None, sound.Back)
}

func TestInputSoundTicket(t *testing.T) {
	m := ticketModel()
	m.Portfolio.Rows[0].Params.IsTradable = new(false)
	expectInput(t, &m, Toggle, None, sound.Blocked)
	expectInput(t, &m, ActionY, None, sound.Blocked)
	if m.Ticket.Active() {
		t.Fatal("blocked control opened a ticket")
	}
	m.Portfolio.Rows[0].Params.IsTradable = new(true)
	expectInput(t, &m, Toggle, FetchOrder, sound.Open)
	m.Ticket.SetSnapshot(m.Current(), order.Funds{}, time.Unix(400, 0))
	expectInput(t, &m, Left, None, sound.Silent)
	expectInput(t, &m, Right, None, sound.Lot)
	expectInput(t, &m, Accept, None, sound.Open)
	expectInput(t, &m, Up, None, sound.Lot)
	expectInput(t, &m, Left, None, sound.Tick)
	expectInput(t, &m, Back, None, sound.Back)
	expectInput(t, &m, Next, None, sound.Tab)
	expectInput(t, &m, Back, None, sound.Back)
}

func TestInputSoundPreviewDoesNotDispatchOrder(t *testing.T) {
	m := ticketModel()
	m.Sound.Settings = sound.DefaultSettings()
	expectInput(t, &m, Help, None, sound.Open)
	expectInput(t, &m, Down, None, sound.Tick)
	expectInput(t, &m, Prev, None, sound.Open)
	expectInput(t, &m, Next, None, sound.Tab)
	expectInput(t, &m, Right, None, sound.Tick)
	expectInput(t, &m, Up, None, sound.Tick)
	m.Sound.Preview = sound.Accepted
	expectInput(t, &m, Accept, PreviewSound, sound.Accepted)
	expectInput(t, &m, Right, None, sound.Tick)
	expectInput(t, &m, Accept, PreviewSound, sound.Filled)
	m.Sound.Settings.Trading = false
	expectInput(t, &m, Accept, None, sound.Silent)
	expectInput(t, &m, Back, SaveSound, sound.Back)
	expectInput(t, &m, Back, None, sound.Back)
	if m.Ticket.Active() || m.Book.Mode != 0 || m.Hold.Active() {
		t.Fatal("preview entered trading")
	}
}
