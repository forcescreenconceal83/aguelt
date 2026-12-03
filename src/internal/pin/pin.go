// Package pin stores a local button verifier and protects saved logins.
package pin

import (
	"crypto/hkdf"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"time"
)

// Code holds six button IDs. Zero denotes an unfilled slot.
type Code [6]byte

func (Code) Format(s fmt.State, _ rune) { _, _ = s.Write([]byte("[masked]")) }

func (Code) MarshalJSON() ([]byte, error) {
	return nil, errors.New("button codes cannot be serialized")
}

func (c Code) valid() bool {
	for _, k := range c {
		if k < 1 || k > 8 {
			return false
		}
	}
	return true
}

type Settings struct {
	Sleep       bool `json:"sleep"`
	IdleMinutes int  `json:"idle_minutes"`
}

func (s Settings) valid() bool {
	switch s.IdleMinutes {
	case 0, 1, 5, 15:
		return true
	}
	return false
}

// Record is zero before the first prompt. Skipped is an explicit choice
// to continue without a lock, and is never set for an enabled lock.
type Record struct {
	Settings     Settings
	Skipped      bool
	Failures     int
	BlockedUntil time.Time

	salt     [16]byte
	verifier [sha256.Size]byte
}

func (Record) Format(s fmt.State, _ rune) { _, _ = s.Write([]byte("[private]")) }

func (r Record) Enabled() bool {
	return r.verifier != [sha256.Size]byte{}
}

func (r Record) valid() bool {
	if r.Skipped {
		return r == (Record{Skipped: true})
	}
	return r.Enabled() && r.salt != [16]byte{} && r.Settings.valid() &&
		r.Failures >= 0 && r.Failures < 5
}

// Version 1 fixes the derivation parameters. Use distinct HKDF contexts so
// the verifier saved on the card is never the key used to seal a login.
func (r Record) derive(c Code) ([]byte, Key, error) {
	master, err := pbkdf2.Key(sha256.New, string(c[:]), r.salt[:], 600_000, sha256.Size)
	if err != nil {
		return nil, Key{}, err
	}
	defer clear(master)
	verify, err := hkdf.Key(sha256.New, master, r.salt[:], "finambernic/pin/verifier/v1", sha256.Size)
	if err != nil {
		return nil, Key{}, err
	}
	secret, err := hkdf.Key(sha256.New, master, r.salt[:], "finambernic/pin/login/v1", sha256.Size)
	if err != nil {
		clear(verify)
		return nil, Key{}, err
	}
	defer clear(secret)
	return verify, Key{secret: [sha256.Size]byte(secret)}, nil
}

func New(c Code, s Settings) (Record, Key, error) {
	if !c.valid() || !s.valid() {
		return Record{}, Key{}, errors.New("invalid button code or lock settings")
	}
	r := Record{Settings: s}
	rand.Read(r.salt[:])
	verify, key, err := r.derive(c)
	if err != nil {
		return Record{}, Key{}, fmt.Errorf("creating button verifier: %w", err)
	}
	copy(r.verifier[:], verify)
	clear(verify)
	return r, key, nil
}

// Unlock only checks the submitted code. The caller manages the retry timer.
func (r Record) Unlock(c Code) (Key, bool) {
	if !r.Enabled() || !r.valid() || !c.valid() {
		return Key{}, false
	}
	verify, key, err := r.derive(c)
	if err != nil {
		return Key{}, false
	}
	defer clear(verify)
	if subtle.ConstantTimeCompare(verify, r.verifier[:]) != 1 {
		clear(key.secret[:])
		return Key{}, false
	}
	return key, true
}
