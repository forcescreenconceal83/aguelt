package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

type testSpeaker struct {
	last                 []int16
	calls, stops, closes int
	fail                 bool
}

func (s *testSpeaker) Play(samples []int16) error {
	s.calls++
	if s.fail {
		return errors.New("device lost")
	}
	s.last = samples
	return nil
}

func (s *testSpeaker) Stop()  { s.stops++ }
func (s *testSpeaker) Close() { s.closes++ }

func soundDevice(t *testing.T) (*terminal, *testSpeaker) {
	t.Helper()
	term := testDevice(t)
	out := &testSpeaker{}
	term.model.Sound.Settings = sound.DefaultSettings()
	term.model.Page = app.Holdings
	term.audio = feedback{path: filepath.Join(t.TempDir(), "sound.json"), output: out}
	t.Cleanup(term.closeSound)
	return term, out
}

func TestSoundControls(t *testing.T) {
	term, out := soundDevice(t)
	m := &term.model
	term.frame([]app.Key{app.Help, app.Prev, app.Next, app.Left, app.Up})
	if !m.Sound.Open || m.Sound.Field != app.SoundPreview || m.Sound.Settings.Volume != 40 {
		t.Fatal("could not adjust volume")
	}
	for c := sound.Tick; c <= sound.Cancelled; c++ {
		m.Sound.Preview = c
		term.frame([]app.Key{app.Accept, app.ReleaseAccept})
		if !slices.Equal(out.last, m.Sound.Settings.Samples(c)) || term.audio.last != c ||
			m.Hold.Active() || m.Hold.Armed || m.Book.Mode != 0 || m.Ticket.Active() || term.operation.reply != nil {
			t.Fatalf("preview %d missed or affected trading", c)
		}
	}
	term.frame([]app.Key{app.Back})
	got, err := sound.Load(term.audio.path)
	if err != nil || got != m.Sound.Settings || !m.Menu.Open || m.Sound.Open {
		t.Fatal("back should save sound settings and return to menu", err)
	}
	term.frame([]app.Key{app.Prev, app.Next, app.Left, app.Left, app.Left, app.Left})
	calls := out.calls
	term.frame([]app.Key{app.Accept, app.Down, app.Down, app.Back})
	if calls != out.calls || out.stops == 0 {
		t.Fatal("muted playback")
	}
	got, err = sound.Load(term.audio.path)
	if err != nil || got.Volume != 0 {
		t.Fatal("mute lost after reopening", err)
	}
}

func TestSoundCloseAndDeviceFailure(t *testing.T) {
	term, out := soundDevice(t)
	out.fail = true
	_, quit := term.frame([]app.Key{app.Help, app.Prev, app.Next, app.Right})
	if quit || !term.model.Sound.Unavailable || term.audio.output != nil || out.closes != 1 || out.calls != 1 {
		t.Fatal("audio failure should disable playback and keep the app usable")
	}
	term.closeSound()
	got, err := sound.Load(term.audio.path)
	if err != nil || got.Volume != 60 {
		t.Fatal("lost changes on window close", err)
	}
}

func TestSoundHoldReleaseAndFocusLoss(t *testing.T) {
	term, out := soundDevice(t)
	m := &term.model
	m.Book.Mode = app.ReviewCancel
	term.frame([]app.Key{app.Right, app.Accept})
	if term.audio.last != sound.Hold || !m.Hold.Active() || !slices.Equal(out.last, m.Sound.Settings.Samples(sound.Hold)) {
		t.Fatal("armed hold did not start the cue")
	}
	term.audio.played = time.Now().Add(-400 * time.Millisecond)
	term.frame([]app.Key{app.ReleaseAccept})
	if m.Hold.Active() || !m.Hold.Armed || len(out.last) != 600 || m.Book.Mode != app.ReviewCancel {
		t.Fatal("early release did not fade or left hold active")
	}
	term.frame([]app.Key{app.Accept})
	stops := out.stops
	term.frame([]app.Key{app.CancelHold})
	if m.Hold.Active() || m.Hold.Armed || out.stops != stops+1 || term.audio.last != sound.Silent || term.operation.reply != nil {
		t.Fatal("focus loss left confirmation or audio active")
	}
}

func TestSoundConnection(t *testing.T) {
	var c connectionSounds
	start := time.Unix(100, 0)
	m := app.Model{AccountOffline: true}
	check := func(seconds int, want sound.Cue) {
		t.Helper()
		if got := c.observe(&m, start.Add(time.Duration(seconds)*time.Second)); got != want {
			t.Fatalf("second %d got %d want %d", seconds, got, want)
		}
	}
	check(0, sound.Silent)
	m.Updated = start
	check(10, sound.Silent)
	m.AccountOffline = false
	check(12, sound.Silent)
	m.QuotesOffline = true
	check(13, sound.Silent)
	check(17, sound.Silent)
	check(18, sound.Offline)
	check(25, sound.Silent)
	m.QuotesOffline = false
	check(26, sound.Online)
	check(27, sound.Silent)
	m.AccountOffline = true
	check(30, sound.Silent)
	check(37, sound.Offline)
	m = app.Model{}
	check(38, sound.Silent)
}

func TestSoundDummyStartup(t *testing.T) {
	if desktop || os.Getenv("SDL_AUDIODRIVER") != "dummy" {
		t.Skip("requires explicit SDL dummy audio")
	}
	term, _ := soundDevice(t)
	term.audio.output, term.audio.start = nil, true
	term.frame(nil)
	if term.audio.last != sound.Startup || term.audio.output == nil {
		t.Fatal("no SDL startup sound")
	}
	term.frame([]app.Key{app.Help, app.Prev, app.Next, app.Up})
	for c := sound.Tick; c <= sound.Cancelled; c++ {
		term.model.Sound.Preview = c
		term.frame([]app.Key{app.Accept, app.ReleaseAccept})
		if term.model.Sound.Unavailable || term.audio.last != c {
			t.Fatalf("SDL preview %d failed", c)
		}
	}
}
