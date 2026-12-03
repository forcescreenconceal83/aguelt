// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package window

import (
	"slices"
	"testing"
	"time"
)

func TestFrameClockCancelsInterruptedHold(t *testing.T) {
	var clock frameClock
	now := time.Now()
	for _, step := range []struct {
		after      time.Duration
		keys, want []Key
	}{
		{0, []Key{Accept}, []Key{Accept}},
		{30 * time.Millisecond, nil, nil},
		{time.Second, nil, []Key{CancelHold}},
		{25 * time.Millisecond, []Key{ReleaseAccept}, []Key{ReleaseAccept}},
		{time.Minute, []Key{Accept}, []Key{Accept, CancelHold}},
		{-time.Second, nil, []Key{CancelHold}},
	} {
		now = now.Add(step.after)
		if got := clock.check(step.keys, now); !slices.Equal(got, step.want) {
			t.Errorf("after %v: got %v, want %v", step.after, got, step.want)
		}
	}
}

func TestFrameClockLockBarrier(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		name       string
		gap        time.Duration
		keys, want []Key
	}{
		{"normal", time.Millisecond, []Key{Up}, []Key{Up}},
		{"slow frame", 2*time.Second - time.Nanosecond, nil, []Key{CancelHold}},
		{"sleep", 2 * time.Second, []Key{Accept, Back}, []Key{LockEvent, CancelHold}},
		{"clock reversed", -time.Second, nil, []Key{LockEvent, CancelHold}},
		{"resume", time.Millisecond, []Key{Accept, LockEvent, CancelHold, Up}, []Key{LockEvent, CancelHold}},
		{"close", time.Minute, []Key{Close, LockEvent, Right, LockEvent}, []Key{LockEvent, CancelHold, Close}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			clock := frameClock{last: now, watchSleep: true}
			if got := clock.check(tt.keys, now.Add(tt.gap)); !slices.Equal(got, tt.want) {
				t.Fatalf("got %v want %v", got, tt.want)
			}
		})
	}
}
