// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package pin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

const maxRecordSize = 4096

var errInvalid = errors.New("invalid button lock record")

// The disk representation is separate so ordinary serialization of app
// state never includes the verifier. Only Save writes these fields.
type diskRecord struct {
	Version      int       `json:"version"`
	Settings     Settings  `json:"settings"`
	Skipped      bool      `json:"skipped"`
	Failures     int       `json:"failures"`
	BlockedUntil time.Time `json:"blocked_until"`
	Salt         []byte    `json:"salt,omitempty"`
	Verifier     []byte    `json:"verifier,omitempty"`
}

func (r Record) encode() ([]byte, error) {
	if !r.valid() {
		return nil, errInvalid
	}
	d := diskRecord{
		Version: 1, Settings: r.Settings, Skipped: r.Skipped,
		Failures: r.Failures, BlockedUntil: r.BlockedUntil.UTC(),
	}
	if r.Enabled() {
		d.Salt, d.Verifier = r.salt[:], r.verifier[:]
	}
	return json.Marshal(d)
}

// Load returns the zero record without an error only on first use. Callers
// must keep the app locked on any error, including an unreadable card.
func Load(path string) (Record, error) {
	if path == "" {
		return Record{}, errInvalid
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, nil
	}
	if err != nil {
		return Record{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxRecordSize {
		return Record{}, errInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return Record{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRecordSize+1))
	if err != nil {
		return Record{}, err
	}
	var d diskRecord
	if len(data) > maxRecordSize || json.Unmarshal(data, &d) != nil || d.Version != 1 {
		return Record{}, errInvalid
	}
	r := Record{
		Settings: d.Settings, Skipped: d.Skipped, Failures: d.Failures, BlockedUntil: d.BlockedUntil,
	}
	if !d.Skipped {
		if len(d.Salt) != len(r.salt) || len(d.Verifier) != len(r.verifier) {
			return Record{}, errInvalid
		}
		copy(r.salt[:], d.Salt)
		copy(r.verifier[:], d.Verifier)
	}
	// This private, versioned file has one canonical representation. Reject
	// duplicate, missing, null or unknown fields instead of assuming defaults.
	canonical, err := r.encode()
	if err != nil || !bytes.Equal(bytes.TrimSpace(data), canonical) {
		return Record{}, errInvalid
	}
	return r, nil
}

func Save(path string, r Record) error {
	if path == "" {
		return errInvalid
	}
	data, err := r.encode()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// CreateTemp uses 0600. Sync and close the complete record before
	// replacing the old one on the same filesystem.
	f, err := os.CreateTemp(dir, ".pin-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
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
