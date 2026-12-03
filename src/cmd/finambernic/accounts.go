// free signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type label struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type labels map[string]label

func accountKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

// The stock launcher has no key file. Keep its aliases beside the executable,
// regardless of the launcher's working directory.
func readLabels(keyPath string) (labels, error) {
	if keyPath == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		keyPath = exe
	}
	f, err := os.Open(filepath.Join(filepath.Dir(keyPath), "accounts.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("invalid accounts file")
	}
	var l labels
	if err = json.Unmarshal(data, &l); err != nil {
		return nil, errors.New("malformed accounts file")
	}
	return l, nil
}

func (l labels) cards(ids []string) []app.AccountCard {
	cards := make([]app.AccountCard, len(ids))
	for i, id := range ids {
		item := l[accountKey(id)]
		number := id
		if id != "" && strings.Trim(id, "0123456789") == "" {
			number = "КлФ-" + id
		}
		name := strings.Join(strings.Fields(item.Name), " ")
		if len([]rune(name)) > 50 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			name = ""
		}
		kind := ""
		switch item.Kind {
		case "brokerage":
			kind = "Брокерский"
		case "iis":
			kind = "ИИС"
		}
		cards[i] = app.AccountCard{Number: number, Alias: name, Kind: kind}
	}
	return cards
}

type accountReader interface {
	GetAccount(context.Context, string) (domain.Account, error)
}

type preview struct {
	index    int
	equity   *domain.Decimal
	currency string
	failed   bool
}

func readPreviews(ctx context.Context, src accountReader, ids []string, out chan<- preview) {
	// Read sequentially to avoid a burst of GetAccount calls for multi-account keys.
	for i, id := range ids {
		if ctx.Err() != nil {
			return
		}
		snapshot, err := src.GetAccount(ctx, id)
		v := preview{index: i, failed: err != nil || snapshot.ID != id}
		if !v.failed {
			v.equity = snapshot.Equity
			// GetAccount provides no currency for equity. Use the ruble
			// convention for MOEX accounts only, independent of cash balances.
			if snapshot.Portfolio != nil && snapshot.Portfolio.Kind == "MC" {
				v.currency = "RUB"
			}
		}
		select {
		case <-ctx.Done():
			return
		case out <- v:
		}
	}
}

func (t *terminal) stopPreviews() {
	if t.stopPreview != nil {
		t.stopPreview()
		t.stopPreview = nil
	}
	t.previews = nil
}

func (t *terminal) showAccounts() {
	t.model.Page = app.Accounts
	t.model.ConfirmFull = false
	t.stopPreviews()
	if t.current.client == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.stopPreview = cancel
	t.previews = make(chan preview, len(t.model.Accounts))
	for i := range t.model.Accounts {
		card := &t.model.Accounts[i]
		card.Loading = true
		card.Failed = false
		card.Equity = nil
		card.EquityCurrency = ""
	}
	go readPreviews(ctx, t.current.client, t.current.session.AccountIDs, t.previews)
}

func (t *terminal) updatePreviews() {
	for range len(t.previews) {
		result := <-t.previews
		card := &t.model.Accounts[result.index]
		card.Loading = false
		card.Failed = result.failed
		card.Equity = result.equity
		card.EquityCurrency = result.currency
		t.dirty = true
	}
}
