// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

// Only the security directory is common to the entire login. No account
// data, search results or watchlists are shared between accounts.
type marketSession struct {
	index   *catalog.Index
	pending <-chan *catalog.Index
	cancel  context.CancelFunc
	path    string
}

func (s *marketSession) close() {
	if s.cancel != nil {
		s.cancel()
	}
	*s = marketSession{}
}

func marketPath(keyFile, id string) string {
	if id == "" {
		return ""
	}
	if keyFile == "" {
		exe, err := os.Executable()
		if err != nil {
			return ""
		}
		keyFile = exe
	}
	return filepath.Join(filepath.Dir(keyFile), "watchlists", accountKey(id)+".json")
}

func (t *terminal) openMarketAccount(id string) {
	path := marketPath(t.file, id)
	p, err := catalog.Load(path)
	if err != nil {
		path = ""
	} // Do not replace an unreadable or damaged file.
	t.market.path = path
	w := &t.model.Market
	*w = app.Browser{Preferences: p, SaveFailed: err != nil}
	w.SetCatalog(t.market.index, "")
}

func (t *terminal) saveMarket() {
	w := &t.model.Market
	path := t.market.path
	w.SaveFailed = path == "" || path != marketPath(t.file, t.selectedAccount()) || catalog.Save(path, w.Preferences) != nil
}

type catalogSource interface {
	Catalog(context.Context) ([]domain.Listing, error)
}

func (t *terminal) fetchMarket() {
	if t.current.client == nil {
		t.model.Market.SetCatalog(nil, "Войдите в Финам заново.")
		return
	}
	t.market.fetch(t.current.client)
}

func (s *marketSession) fetch(src catalogSource) {
	if s.pending != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	result := make(chan *catalog.Index, 1)
	s.pending, s.cancel = result, cancel
	go func() {
		defer cancel()
		rows, err := src.Catalog(ctx)
		if err != nil || len(rows) == 0 || ctx.Err() != nil {
			result <- nil
			return
		}
		result <- catalog.New(rows)
	}()
}

func (t *terminal) pollMarket() {
	s := &t.market
	select {
	case next := <-s.pending:
		s.cancel()
		s.cancel, s.pending = nil, nil
		var problem string
		if next != nil {
			s.index = next
		} else {
			problem = "Не удалось обновить каталог"
		}
		if t.feed != nil {
			t.model.Market.SetCatalog(next, problem)
			t.dirty = true
		}
	default:
	}
}
