package app

import (
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func TestSoundMenuVolumeAndReturn(t *testing.T) {
	m := ticketModel()
	m.Sound.Settings = sound.DefaultSettings()
	m.Depth.Active = true
	symbol := m.Selected()
	press(t, &m, Help, None, Instrument)
	press(t, &m, Right, None, Instrument)
	section := m.Menu.Item
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Next, None, Instrument)
	s := &m.Sound
	if !s.Open || !m.Menu.Open || s.Field != SoundVolume || s.Settings.Volume != 50 {
		t.Fatal("expected the volume control to be focused at 50%")
	}
	for range 6 {
		press(t, &m, Left, None, Instrument)
	}
	if s.Settings.Volume != 0 || s.CanPreview() {
		t.Fatal("volume did not clamp at mute")
	}
	press(t, &m, Accept, None, Instrument)
	for range 11 {
		press(t, &m, Right, None, Instrument)
	}
	if s.Settings.Volume != 100 {
		t.Fatal("volume did not clamp at 100%")
	}
	press(t, &m, Accept, PreviewSound, Instrument)
	press(t, &m, Back, SaveSound, Instrument)
	if s.Open || !m.Menu.Open || m.Menu.Item != section {
		t.Fatal("return lost the previous menu position")
	}
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Next, None, Instrument)
	press(t, &m, Left, None, Instrument)
	press(t, &m, Right, None, Instrument)
	press(t, &m, Help, None, Instrument)
	s.SaveError = true
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Next, None, Instrument)
	press(t, &m, Help, SaveSound, Instrument)
	press(t, &m, Help, None, Instrument)
	if s.Open || m.Menu.Open || m.Selected() != symbol || !m.Depth.Active || m.Period != 1 {
		t.Fatal("settings changed the underlying instrument")
	}
	m.Clear()
	m.ResetLogin()
	if s.Settings.Volume != 100 {
		t.Fatal("sound preferences must survive an account change and logout")
	}
}

func TestSoundMenuCategoriesAndPreview(t *testing.T) {
	m := ticketModel()
	s := &m.Sound
	s.Settings = sound.DefaultSettings()
	press(t, &m, Help, None, Instrument)
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Next, None, Instrument)
	for _, tc := range []struct {
		field SoundField
		cue   sound.Cue
	}{
		{SoundInterface, sound.Tick},
		{SoundTrading, sound.Filled},
		{SoundSystem, sound.Online},
		{SoundStartup, sound.Startup},
	} {
		press(t, &m, Down, None, Instrument)
		s.Preview = tc.cue
		if s.Field != tc.field || !s.CanPreview() {
			t.Fatal("unavailable default category", tc.field)
		}
		press(t, &m, Left, None, Instrument)
		press(t, &m, Left, None, Instrument)
		if s.CanPreview() {
			t.Fatal("left did not disable category", tc.field)
		}
		press(t, &m, Right, None, Instrument)
		if !s.CanPreview() {
			t.Fatal("right did not enable category", tc.field)
		}
		press(t, &m, Accept, None, Instrument)
		if s.CanPreview() {
			t.Fatal("accept did not toggle category", tc.field)
		}
	}
	press(t, &m, Down, None, Instrument)
	press(t, &m, Accept, None, Instrument)
	s.Settings = sound.DefaultSettings()
	s.Unavailable = true
	press(t, &m, Accept, None, Instrument)
	s.Unavailable = false
	pad := Gamepad{}
	s.Preview = sound.Tick
	for c := sound.Tick; c <= sound.Cancelled; c++ {
		if s.Preview != c || s.PreviewLabel() == "" {
			t.Fatal("missing example", c)
		}
		press(t, &m, pad.Key(&m, Accept, time.Now()), PreviewSound, Instrument)
		press(t, &m, Right, None, Instrument)
	}
	if s.Preview != sound.Tick {
		t.Fatal("did not wrap past the last preview")
	}
	press(t, &m, Left, None, Instrument)
	if s.Preview != sound.Cancelled || m.Ticket.Active() || m.Book.Mode != 0 || m.Hold.Armed {
		t.Fatal("sound preview changed trading state or lost selection")
	}
}

func TestSoundMenuSurvivesPortfolioChange(t *testing.T) {
	m := ticketModel()
	m.Sound.Settings = sound.DefaultSettings()
	press(t, &m, Help, None, Instrument)
	press(t, &m, Prev, None, Instrument)
	press(t, &m, Next, None, Instrument)
	press(t, &m, Right, None, Instrument)
	m.SetPortfolio(samplePortfolio())
	press(t, &m, Back, SaveSound, Holdings)
	press(t, &m, Back, None, Holdings)
	if m.Menu.Open || m.Sound.Open || m.Sound.Settings.Volume != 60 {
		t.Fatal("losing a position dismissed the overlay")
	}
}
