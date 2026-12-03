// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package sound

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClips(t *testing.T) {
	s := DefaultSettings()
	s.Volume = 100
	for c := Tick; c <= Cancelled; c++ {
		t.Run(filenames[c], func(t *testing.T) {
			raw, err := clips.ReadFile("clips/" + filenames[c] + ".wav")
			if err != nil {
				t.Fatal(err)
			}
			le := binary.LittleEndian
			if len(raw) <= 44 || len(raw)%2 != 0 || string(raw[:4]) != "RIFF" ||
				int(le.Uint32(raw[4:])) != len(raw)-8 || string(raw[8:16]) != "WAVEfmt " ||
				le.Uint32(raw[16:]) != 16 || le.Uint16(raw[20:]) != 1 || le.Uint16(raw[22:]) != 1 ||
				le.Uint32(raw[24:]) != sampleRate || le.Uint32(raw[28:]) != sampleRate*2 ||
				le.Uint16(raw[32:]) != 2 || le.Uint16(raw[34:]) != 16 || string(raw[36:40]) != "data" ||
				int(le.Uint32(raw[40:])) != len(raw)-44 {
				t.Fatal("expected mono PCM16 WAV")
			}
			full, half := s.Samples(c), DefaultSettings().Samples(c)
			if len(full) != (len(raw)-44)/2 || len(half) != len(full) || full[0] != 0 ||
				full[len(full)-1] != 0 || slices.Max(full) <= 0 || slices.Min(full) >= 0 {
				t.Fatal("truncated, silent or nonzero endpoints")
			}
			for i, v := range full {
				if half[i] != v/2 {
					t.Fatal("incorrect gain")
				}
			}
		})
	}
	if slices.Equal(s.Samples(Accepted), s.Samples(Filled)) {
		t.Fatal("acceptance and execution must be distinguishable")
	}
}

func TestRelease(t *testing.T) {
	s := DefaultSettings()
	full := s.Samples(Hold)
	tail := s.Release(time.Second / 2)
	if len(full) != sampleRate || len(tail) != sampleRate/40 || tail[len(tail)-1] != 0 {
		t.Fatal("wrong hold length or fade")
	}
	for i, v := range tail {
		if int(v) != int(full[sampleRate/2+i])*(len(tail)-i-1)/len(tail) {
			t.Fatal("fade does not match the hold effect")
		}
	}
	if len(s.Release(999*time.Millisecond)) != 24 || s.Release(time.Second) != nil || s.Release(-1) != nil {
		t.Fatal("release outside clip")
	}
	s.Trading = false
	if s.Release(time.Millisecond) != nil {
		t.Fatal("muted trade still played a tail")
	}
}

func TestCategories(t *testing.T) {
	for _, row := range []struct {
		settings Settings
		from, to Cue
	}{
		{Settings{Volume: 50, Interface: true}, Tick, Blocked},
		{Settings{Volume: 50, Trading: true}, Lot, Cancelled},
		{Settings{Volume: 50, Startup: true}, Startup, Startup},
		{Settings{Volume: 50, System: true}, Login, Error},
	} {
		for c := Silent; c <= Cancelled+1; c++ {
			if row.settings.Enabled(c) != (c >= row.from && c <= row.to) {
				t.Errorf("unexpected group for %d", c)
			}
		}
	}
	s := DefaultSettings()
	s.Volume = 0
	for c := Silent; c <= Cancelled+1; c++ {
		if s.Samples(c) != nil {
			t.Fatal("master mute ignored")
		}
	}
}

func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "finambernic", "sound.json")
	s, err := Load(path)
	if err != nil || s != DefaultSettings() || s.Volume != 50 {
		t.Fatal("missing preferences should start at half volume", err)
	}
	s.Interface, s.Trading = false, false
	for _, v := range []int{100, 0} {
		s.Volume = v
		if err := Save(path, s); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(path); err != nil || got != s {
			t.Fatal("lost saved preferences", err)
		}
	}
	for _, input := range []string{"{", "null", `{"volume":-1}`, `{"volume":101}`, "{}" + strings.Repeat(" ", maxSettingsSize)} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(path); err == nil || got.Volume != 0 {
			t.Fatal("corrupt settings should mute playback")
		}
	}
	if Save("", s) == nil || Save(path, Settings{Volume: 101}) == nil || Save(filepath.Join(path, "child"), s) == nil {
		t.Fatal("invalid preferences or file path silently accepted")
	}
}
