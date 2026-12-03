// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Fooxboy/Finambernic/src/internal/order"
)

// A pending intent survives a process exit, power loss or missing reply. It
// is never an outbox: opening it can ONLY trigger read-side reconciliation.
// No account ID, balances, key or token are written to the card.
type journal string

func journalFor(file string) journal {
	if file == "" {
		exe, err := os.Executable()
		if err != nil {
			return ""
		}
		file = exe
	}
	return journal(filepath.Join(filepath.Dir(file), "pending-orders"))
}

func (j journal) folder(account string) string { return filepath.Join(string(j), accountKey(account)) }

func (j journal) path(s order.State) string {
	// Only cancellations have a broker ID before a write. Serialize unresolved
	// placements by instrument and side, cancellations by the broker order ID.
	tag := "cancel:" + s.ID
	if s.ID == "" {
		tag = fmt.Sprintf("place:%s:%d", s.Symbol, s.Side)
	}
	return filepath.Join(j.folder(s.AccountID), accountKey(tag)+".json")
}

var errJournal = errors.New("Не удалось проверить журнал заявок на устройстве.")

func (j journal) record(s order.State) error {
	if j == "" || s.AccountID == "" || s.Symbol == "" || s.At.IsZero() || s.ID == "" && s.ClientID == "" {
		return errJournal
	}
	dir, path := j.folder(s.AccountID), j.path(s)
	if os.MkdirAll(dir, 0700) != nil {
		return errJournal
	}
	// O_EXCL protects concurrent claims for the same path. A renamed or
	// unreadable intent elsewhere in this account could hide a prior write.
	if _, err := j.pending(s.AccountID); err != nil {
		return errJournal
	}
	s.AccountID = ""
	s.Uncertain = true
	data, err := json.Marshal(s)
	if err != nil || len(data) > 8192 {
		return errJournal
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("Есть неподтверждённая операция. Откройте «Заявки» и сверьте статус.")
	}
	if err != nil {
		return errJournal
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		os.Remove(path)
		return errJournal
	}
	syncFolder(dir)
	return nil
}

// Some filesystems (notably Windows) do not support syncing a directory.
// The actual record is always synced and closed before a broker write.
func syncFolder(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

func (j journal) read(account, path string) (order.State, error) {
	var s order.State
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(data) > 8192 || json.Unmarshal(data, &s) != nil || s.AccountID != "" || !s.Uncertain || s.Symbol == "" || s.At.IsZero() || s.ClientID == "" && s.ID == "" {
		return order.State{}, errJournal
	}
	s.AccountID = account
	if j.path(s) != path {
		return order.State{}, errJournal
	}
	return s, nil
}

func (j journal) pending(account string) ([]order.State, error) {
	if j == "" || account == "" {
		return nil, errJournal
	}
	dir := j.folder(account)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, errJournal
	}
	var out []order.State
	for _, e := range entries {
		// This directory contains only intents. Even a damaged extension
		// must not make an unresolved operation disappear.
		if !e.Type().IsRegular() || filepath.Ext(e.Name()) != ".json" {
			return nil, errJournal
		}
		s, err := j.read(account, filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, errJournal
		}
		out = append(out, s)
	}
	return out, nil
}

func (j journal) clear(s order.State) error {
	if j == "" || s.AccountID == "" {
		return errJournal
	}
	path := j.path(s)
	saved, err := j.read(s.AccountID, path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || saved.ID != s.ID || saved.ClientID != s.ClientID || !saved.At.Equal(s.At) {
		return errJournal
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errJournal
	}
	syncFolder(filepath.Dir(path))
	return nil
}
