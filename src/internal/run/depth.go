// free signals: https://194-242-56-10.sslip.io/m/gh
package run

import (
	"context"
	"sync"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type depthSource interface {
	OrderBook(context.Context, string) (domain.Depth, error)
	SubscribeOrderBook(context.Context, string, func(domain.Depth) error) error
}

type ownOrdersSource interface {
	GetOrders(context.Context, string) ([]order.State, error)
}

const (
	depthInterval = 4 * time.Second
	depthExpiry   = app.DepthExpiry
)

type depthSnapshot struct {
	data      domain.Depth
	at        time.Time
	streaming bool
	problem   string
}

type ownLimits struct {
	rows []order.State
	at   time.Time
	ok   bool
}

// Each visit owns a fresh mailbox. Only assembled, immutable snapshots can
// replace one another here; the adapter applies every incremental update.
type depthLoad struct {
	symbol string
	cancel context.CancelFunc
	ownAt  time.Time // render thread only

	mu       sync.Mutex
	revision uint64
	lastLive time.Time
	latest   *depthSnapshot
	own      *ownLimits
}

func (f *Feed) pollDepth(m *app.Model, now time.Time) bool {
	symbol := m.Selected()
	show := m.Page == app.Instrument && m.Depth.Active && symbol != "" && m.Book.Mode == 0 && !m.Ticket.Active()
	if f.depth != nil && (!show || symbol != f.depth.symbol) {
		f.depth.cancel()
		f.depth = nil
		// In particular, do not allow a second X/Y in the same frame
		// as closing the order editor to use a frozen book.
		m.Depth = app.Depth{Active: m.Depth.Active && m.Page == app.Instrument}
	}
	if !show {
		return false
	}
	if f.depth == nil {
		ctx, cancel := context.WithCancel(f.ctx)
		d := &depthLoad{symbol: symbol, cancel: cancel}
		f.depth = d
		m.Depth = app.Depth{Active: true}
		src, ok := f.src.(depthSource)
		if !ok {
			m.Depth.SetProblem("Стакан недоступен")
			return true
		}
		go d.stream(ctx, src)
		go f.depthSnapshots(ctx, d, src)
		if own, ok := f.src.(ownOrdersSource); ok {
			go f.ownLimits(ctx, d, own)
		}
		return true
	}
	d := f.depth
	d.mu.Lock()
	snap, own := d.latest, d.own
	d.latest, d.own = nil, nil
	d.mu.Unlock()
	changed := snap != nil || own != nil
	if snap != nil {
		if snap.problem != "" {
			m.Depth.SetProblem(snap.problem)
		} else {
			m.Depth.SetData(snap.data, snap.at, snap.streaming)
		}
	}
	if m.Depth.Problem == "" && depthExpired(now, m.Depth.Updated) {
		m.Depth.SetProblem("Данные стакана устарели")
		changed = true
	}
	if own != nil {
		m.Depth.Own, m.Depth.OwnKnown = own.rows, own.ok
		d.ownAt = own.at
	}
	if m.Depth.OwnKnown && depthExpired(now, d.ownAt) {
		m.Depth.Own, m.Depth.OwnKnown = nil, false
		changed = true
	}
	return changed
}

func depthExpired(now, at time.Time) bool {
	if at.IsZero() {
		return false
	}
	// Linux's monotonic clock can stop during suspend. A worker can
	// publish just after the current frame started, so allow a small skew.
	wall := now.Round(0).Sub(at.Round(0))
	return now.Sub(at) > depthExpiry || wall > depthExpiry || wall < -time.Second
}

// A permanent failure disables only the affected endpoint for this visit.
// For example, the account can retain snapshot access without live depth.
func stopDepthReads(err error) bool {
	switch status.Code(err) {
	case codes.Unauthenticated, codes.PermissionDenied, codes.ResourceExhausted, codes.InvalidArgument, codes.Unimplemented:
		return true
	}
	return false
}

func (d *depthLoad) stream(ctx context.Context, src depthSource) {
	delay := depthInterval
	for ctx.Err() == nil {
		err := src.SubscribeOrderBook(ctx, d.symbol, func(book domain.Depth) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if book.Symbol != d.symbol {
				return errUnexpectedSnapshot
			}
			d.mu.Lock()
			d.revision++
			d.lastLive = time.Now()
			d.latest = &depthSnapshot{data: book, at: d.lastLive, streaming: true}
			d.mu.Unlock()
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		d.mu.Lock()
		if !d.lastLive.IsZero() {
			d.lastLive = time.Time{}
			d.latest = &depthSnapshot{problem: "Поток прерван. Обновляем стакан…"}
			delay = depthInterval
		}
		d.mu.Unlock()
		if stopDepthReads(err) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = min(2*delay, time.Minute)
		}
	}
}

// One bounded reader per resource. Keep the existing feed-wide concurrency
// limit and space calls from completion so slow RPCs cannot create bursts.
func (f *Feed) depthReads(ctx context.Context, read func(context.Context) error) {
	for ctx.Err() == nil {
		call, cancel := context.WithTimeout(ctx, 6*time.Second)
		var err error
		f.batch(call, 1, func(int) { err = read(call) })
		cancel()
		if stopDepthReads(err) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(depthInterval):
		}
	}
}

func (f *Feed) depthSnapshots(ctx context.Context, d *depthLoad, src depthSource) {
	f.depthReads(ctx, func(call context.Context) error {
		d.mu.Lock()
		rev, last := d.revision, d.lastLive
		d.mu.Unlock()
		if !last.IsZero() && time.Since(last) < depthInterval && !depthExpired(time.Now(), last) {
			return nil
		}
		book, err := src.OrderBook(call, d.symbol)
		if err == nil {
			err = call.Err()
		}
		snap := &depthSnapshot{data: book, at: time.Now()}
		if err != nil || book.Symbol != d.symbol {
			reason, _ := classify(err)
			snap.problem = "Стакан недоступен · " + reason
		}
		d.mu.Lock()
		if rev == d.revision {
			// A live update received during the unary request always wins.
			d.latest = snap
			d.lastLive = time.Time{}
		}
		d.mu.Unlock()
		return err
	})
}

func (f *Feed) ownLimits(ctx context.Context, d *depthLoad, src ownOrdersSource) {
	f.depthReads(ctx, func(call context.Context) error {
		rows, err := src.GetOrders(call, f.id)
		l := &ownLimits{at: time.Now(), ok: err == nil && call.Err() == nil}
		if l.ok {
			seen := make(map[string]bool)
			for _, r := range rows {
				if r.AccountID != f.id || r.Symbol != d.symbol || r.Kind != order.Limit ||
					(r.Status != order.StatusNew && r.Status != order.Partial) ||
					!r.CanCancel() || seen[r.ID] || portfolio.Rational(&r.LimitPrice) == nil {
					continue
				}
				seen[r.ID] = true
				l.rows = append(l.rows, r)
			}
		}
		d.mu.Lock()
		d.own = l
		d.mu.Unlock()
		return err
	})
}
