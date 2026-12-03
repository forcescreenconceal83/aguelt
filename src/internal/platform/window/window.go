// Package window presents a 640x480 framebuffer and maps device input to actions.
package window

import (
	"slices"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

type Key = app.Key

const (
	Up            = app.Up
	Down          = app.Down
	Left          = app.Left
	Right         = app.Right
	Accept        = app.Accept
	Back          = app.Back
	Toggle        = app.Toggle
	Prev          = app.Prev
	Next          = app.Next
	Refresh       = app.Refresh
	Help          = app.Help
	Close         = app.Close
	ActionY       = app.ActionY
	OrdersKey     = app.OrdersKey
	ReleaseAccept = app.ReleaseAccept
	CancelHold    = app.CancelHold
	LockEvent     = app.LockEvent
)

// Run's optional PIN callback is only true while reading the six presses.
// A caller that supplies it also handles lock events outside PIN entry.
func pinInput(pin []func() bool) func() bool {
	if len(pin) == 0 {
		return nil
	}
	return pin[0]
}

// Some handhelds suspend the process without notifying SDL. Check wall time
// as well as elapsed time because the monotonic clock can stop during sleep.
type frameClock struct {
	last       time.Time
	watchSleep bool
}

func (c *frameClock) check(keys []Key, now time.Time) []Key {
	last := c.last
	c.last = now
	const maxGap = 500 * time.Millisecond
	const sleepGap = 2 * time.Second
	if slices.Contains(keys, LockEvent) {
		return interrupted(keys)
	}
	if !last.IsZero() {
		wall := now.Round(0).Sub(last.Round(0))
		elapsed := now.Sub(last)
		if c.watchSleep && (wall < 0 || wall >= sleepGap || elapsed >= sleepGap) {
			return interrupted(keys)
		}
		if wall < 0 || wall > maxGap || elapsed > maxGap {
			return append(keys, CancelHold)
		}
	}
	return keys
}

// Input queued around a suspension must neither confirm a pending action
// nor become part of a PIN. A user-requested close still takes effect.
func interrupted(keys []Key) []Key {
	closeWindow := slices.Contains(keys, Close)
	clear(keys)
	keys = append(keys[:0], LockEvent, CancelHold)
	if closeWindow {
		keys = append(keys, Close)
	}
	return keys
}
