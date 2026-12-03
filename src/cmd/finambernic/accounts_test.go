// free signals: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/ui"
)

func TestAccountCards(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "finam.txt")
	if l, err := readLabels(path); err != nil || len(l) != 0 {
		t.Fatal("local labels must be optional")
	}
	// The two accounts even share their final four digits.
	const a, b = "10001234", "20001234"
	data, err := json.Marshal(labels{
		accountKey(a): {Name: "  Тест  А ", Kind: "brokerage"},
		accountKey(b): {Name: "Тест Б", Kind: "iis"},
	})
	if err != nil {
		t.Fatal(err)
	}
	names := filepath.Join(dir, "accounts.json")
	if err := os.WriteFile(names, data, 0600); err != nil {
		t.Fatal(err)
	}
	l, err := readLabels(path)
	if err != nil {
		t.Fatal(err)
	}
	cards := l.cards([]string{b, a, "unlisted-XYZ1"})
	if cards[0].Alias != "Тест Б" || cards[0].Kind != "ИИС" || cards[1].Alias != "Тест А" || cards[1].Kind != "Брокерский" {
		t.Fatal("account labels depended on account order or last digits")
	}
	if cards[0].Number != "КлФ-"+b || cards[1].Number != "КлФ-"+a || cards[2].Alias != "" || cards[2].Kind != "" || cards[2].Number != "unlisted-XYZ1" {
		t.Fatal("account numbers must be complete and missing aliases must stay empty")
	}
	for _, invalid := range []string{"{", "[]", strings.Repeat(" ", 65536) + "{}"} {
		if err := os.WriteFile(names, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readLabels(path); err == nil {
			t.Fatal("invalid labels accepted")
		}
	}
}

type previewReader func(context.Context, string) (domain.Account, error)

func (f previewReader) GetAccount(ctx context.Context, id string) (domain.Account, error) {
	return f(ctx, id)
}

func TestIndependentPreviews(t *testing.T) {
	ids := []string{"failed", "mismatch", "zero", "unknown", "other-market"}
	value := new(domain.Decimal("0"))
	src := previewReader(func(_ context.Context, id string) (domain.Account, error) {
		switch id {
		case "failed":
			return domain.Account{}, errors.New("unavailable")
		case "mismatch":
			return domain.Account{ID: "other", Equity: value}, nil
		case "zero":
			return domain.Account{ID: id, Equity: value, Portfolio: &domain.Portfolio{Kind: "MC"}}, nil
		case "other-market":
			return domain.Account{ID: id, Equity: value, Portfolio: &domain.Portfolio{Kind: "MCT"}}, nil
		default:
			return domain.Account{ID: id}, nil
		}
	})
	term := terminal{previews: make(chan preview, len(ids))}
	term.model.Accounts = labels(nil).cards(ids)
	readPreviews(t.Context(), src, ids, term.previews)
	term.updatePreviews()
	cards := term.model.Accounts
	if !term.dirty || !cards[0].Failed || !cards[1].Failed || cards[1].Equity != nil || cards[2].Equity != value || cards[3].Failed || cards[3].Equity != nil {
		t.Fatal("wrong account, error, zero or absent equity conflated")
	}
	if cards[2].EquityCurrency != "RUB" || cards[3].EquityCurrency != "" || cards[4].EquityCurrency != "" {
		t.Fatal("ruble display should be limited to MOEX account previews")
	}
	ctx, cancel := context.WithCancel(t.Context())
	out := term.previews
	term.stopPreview = cancel
	term.stopPreviews()
	readPreviews(ctx, src, ids, out)
	if len(out) != 0 || term.previews != nil || ctx.Err() == nil {
		t.Fatal("old preview still running")
	}
}

func TestLoginAnimation(t *testing.T) {
	r, err := ui.New(desktop)
	if err != nil {
		t.Fatal(err)
	}
	term := terminal{renderer: r, model: app.Model{Busy: true}}
	first, _ := term.frame(nil)
	if first == nil {
		t.Fatal("no initial frame")
	}
	initial := bytes.Clone(first.Pix)
	term.nextFrame = time.Time{}
	next, _ := term.frame(nil)
	if next == nil || bytes.Equal(initial, next.Pix) {
		t.Fatal("waiting indicator did not move")
	}
	term.frame([]app.Key{app.Back})
	term.nextFrame = time.Time{}
	if frame, _ := term.frame(nil); frame != nil || term.model.Busy {
		t.Fatal("animation still running after cancel")
	}
}
