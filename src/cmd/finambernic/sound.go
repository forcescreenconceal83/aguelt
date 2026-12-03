package main

import (
	"os"
	"path/filepath"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/platform/speaker"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

type audioOutput interface {
	Play([]int16) error
	Stop()
	Close()
}

type feedback struct {
	output  audioOutput
	path    string
	start   bool
	last    sound.Cue
	played  time.Time
	holding bool
	link    connectionSounds
}

func deviceFile(name string) string {
	dir := ""
	if desktop {
		if root := os.Getenv("LOCALAPPDATA"); root != "" {
			dir = filepath.Join(root, "Finambernic")
		}
	}
	if dir == "" {
		if exe, err := os.Executable(); err == nil {
			dir = filepath.Dir(exe)
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}

func (t *terminal) initSound() {
	t.audio.path = deviceFile("sound.json")
	t.audio.start = true
	settings, err := sound.Load(t.audio.path)
	t.model.Sound.Settings = settings
	t.model.Sound.SaveError = err != nil
}

// The first frame runs inside the window event loop after SDL initialization.
// No audio device is opened by headless model tests or --version.
func (t *terminal) startSound() {
	t.audio.start = false
	out, err := speaker.Open()
	if err != nil {
		t.model.Sound.Unavailable = true
		return
	}
	t.audio.output = out
	t.play(sound.Startup)
}

func (t *terminal) saveSound() {
	t.model.Sound.SaveError = sound.Save(t.audio.path, t.model.Sound.Settings) != nil
}

func (t *terminal) closeSound() {
	if t.model.Sound.Open && t.audio.path != "" {
		t.saveSound()
	}
	if t.audio.output != nil {
		t.audio.output.Close()
		t.audio.output = nil
	}
}

func (t *terminal) stopSound() {
	if t.audio.output != nil && t.audio.last != sound.Silent {
		t.audio.output.Stop()
	}
	t.audio.last = sound.Silent
}

func (t *terminal) play(cue sound.Cue) {
	a := &t.audio
	if a.output == nil || !t.model.Sound.Settings.Enabled(cue) {
		return
	}
	now := time.Now()
	// Key repeats must not drown out an order result or stack up clicks.
	if !t.model.Sound.Open && cue >= sound.Tick && cue <= sound.Blocked {
		if a.last >= sound.Accepted && now.Sub(a.played) < 400*time.Millisecond ||
			cue == a.last && now.Sub(a.played) < 55*time.Millisecond {
			return
		}
	}
	t.playSamples(cue, t.model.Sound.Settings.Samples(cue))
}

func (t *terminal) playSamples(cue sound.Cue, samples []int16) {
	a := &t.audio
	if err := a.output.Play(samples); err != nil {
		a.output.Close()
		a.output = nil
		t.model.Sound.Unavailable = true
		t.dirty = true
		return
	}
	a.last, a.played = cue, time.Now()
}

// Only the app's confirmation state starts the charging sound. A preview of
// the same clip must not arm a hold, cancel one or dispatch an order.
func (t *terminal) holdSound() {
	a := &t.audio
	active := t.model.Hold.Active()
	if a.holding == active {
		return
	}
	a.holding = active
	if active {
		t.play(sound.Hold)
	} else if a.last == sound.Hold {
		if t.model.Hold.Armed && a.output != nil {
			// A normal button-up leaves the confirmation armed. Loss of
			// focus or expiry disarms it and must silence it immediately.
			if tail := t.model.Sound.Settings.Release(time.Since(a.played)); len(tail) != 0 {
				t.playSamples(sound.Hold, tail)
				return
			}
		}
		t.stopSound()
	}
}

type connectionSounds struct {
	lost      time.Time
	announced bool
}

// Ignore brief transitions between streams and snapshots. Opening or leaving
// an account, and a quiet market, are not connection events.
func (c *connectionSounds) observe(m *app.Model, now time.Time) sound.Cue {
	if m.Updated.IsZero() {
		*c = connectionSounds{}
		return sound.Silent
	}
	if m.AccountOffline || m.QuotesOffline {
		if c.lost.IsZero() {
			c.lost = now
		}
		if !c.announced && now.Sub(c.lost) >= 5*time.Second {
			c.announced = true
			return sound.Offline
		}
		return sound.Silent
	}
	wasDown := c.announced
	*c = connectionSounds{}
	if wasDown {
		return sound.Online
	}
	return sound.Silent
}
