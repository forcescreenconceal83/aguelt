package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

const (
	MaxFavorites = 512
	maxRecent    = 8
	maxFileBytes = 128 << 10
)

// Preferences contains only full listing symbols for one account. Recent is
// the list of opened results, most recent first. Search text stays in memory.
type Preferences struct {
	Favorites []string `json:"favorites"`
	Recent    []string `json:"recent"`
}

func validSymbol(symbol string) bool {
	if len(symbol) > 192 || !utf8.ValidString(symbol) {
		return false
	}
	ticker, mic := domain.SplitSymbol(symbol)
	if ticker == "" || mic == "" {
		return false
	}
	// Some broker tickers include spaces and punctuation. Preserve their
	// original spelling and case, e.g. SiH7@RTSX.
	return strings.TrimSpace(ticker) == ticker && !strings.ContainsFunc(mic, unicode.IsSpace) &&
		!strings.ContainsFunc(symbol, unicode.IsControl)
}

func (p *Preferences) Starred(symbol string) bool {
	return slices.Contains(p.Favorites, symbol)
}

func (p *Preferences) Toggle(symbol string) {
	if i := slices.Index(p.Favorites, symbol); i >= 0 {
		p.Favorites = slices.Delete(p.Favorites, i, i+1)
	} else if len(p.Favorites) < MaxFavorites && validSymbol(symbol) {
		p.Favorites = append(p.Favorites, symbol)
	}
}

func (p *Preferences) Remember(symbol string) {
	if !validSymbol(symbol) {
		return
	}
	if i := slices.Index(p.Recent, symbol); i >= 0 {
		p.Recent = slices.Delete(p.Recent, i, i+1)
	}
	p.Recent = slices.Insert(p.Recent[:min(len(p.Recent), maxRecent-1)], 0, symbol)
}

func (p Preferences) valid() bool {
	if len(p.Favorites) > MaxFavorites || len(p.Recent) > maxRecent {
		return false
	}
	for _, list := range [][]string{p.Favorites, p.Recent} {
		seen := make(map[string]bool, len(list))
		for _, symbol := range list {
			if seen[symbol] || !validSymbol(symbol) {
				return false
			}
			seen[symbol] = true
		}
	}
	return true
}

var (
	errLoad = errors.New("Не удалось прочитать избранное и историю поиска.")
	errSave = errors.New("Не удалось сохранить избранное и историю поиска.")
)

// Load treats a missing file as a first visit. A damaged file is never used
// as a partial list or silently rewritten.
func Load(path string) (Preferences, error) {
	if path == "" {
		return Preferences{}, errLoad
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Preferences{}, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return Preferences{}, errLoad
	}
	f, err := os.Open(path)
	if err != nil {
		return Preferences{}, errLoad
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil || len(data) > maxFileBytes {
		return Preferences{}, errLoad
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p *Preferences
	if dec.Decode(&p) != nil || p == nil || dec.Decode(new(any)) != io.EOF || !p.valid() {
		return Preferences{}, errLoad
	}
	return *p, nil
}

// Save stages the complete file next to its target so a failed update
// cannot truncate an earlier list on the card.
func Save(path string, p Preferences) error {
	if path == "" || !p.valid() {
		return errSave
	}
	data, err := json.Marshal(p)
	if err != nil || len(data) > maxFileBytes {
		return errSave
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return errSave
	}
	f, err := os.CreateTemp(dir, ".catalog-*")
	if err != nil {
		return errSave
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil || os.Rename(f.Name(), path) != nil {
		return errSave
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}
