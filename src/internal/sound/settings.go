// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
// Package sound maps terminal events to short, local interface sounds.
package sound

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

type Cue uint8

const (
	Silent Cue = iota
	Tick
	Open
	Back
	Tab
	Favorite
	Key
	Blocked
	Startup
	Login
	Offline
	Online
	Error
	Lot
	Review
	Hold
	Accepted
	Filled
	Rejected
	Cancelled
)

type Settings struct {
	Volume    int  `json:"volume"`
	Interface bool `json:"interface"`
	Trading   bool `json:"trading"`
	System    bool `json:"system"`
	Startup   bool `json:"startup"`
}

func DefaultSettings() Settings {
	return Settings{Volume: 50, Interface: true, Trading: true, System: true, Startup: true}
}

func (s Settings) Enabled(c Cue) bool {
	if s.Volume <= 0 {
		return false
	}
	switch c {
	case Tick, Open, Back, Tab, Favorite, Key, Blocked:
		return s.Interface
	case Startup:
		return s.Startup
	case Login, Offline, Online, Error:
		return s.System
	case Lot, Review, Hold, Accepted, Filled, Rejected, Cancelled:
		return s.Trading
	}
	return false
}

const maxSettingsSize = 4096

func Load(path string) (Settings, error) {
	s := DefaultSettings()
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return Settings{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSettingsSize+1))
	if err != nil {
		return Settings{}, err
	}
	settings := &s // JSON null must not silently restore the default volume.
	if len(data) > maxSettingsSize || json.Unmarshal(data, &settings) != nil || settings == nil || s.Volume < 0 || s.Volume > 100 {
		// Avoid unexpectedly restoring volume when a card has been damaged.
		s = DefaultSettings()
		s.Volume = 0
		return s, errors.New("invalid sound settings")
	}
	return s, nil
}

func Save(path string, s Settings) error {
	if path == "" || s.Volume < 0 || s.Volume > 100 {
		return errors.New("invalid sound settings")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".sound-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(s)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
