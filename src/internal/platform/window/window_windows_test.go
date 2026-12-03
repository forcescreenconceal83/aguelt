package window

import (
	"slices"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func TestWindowsMarketText(t *testing.T) {
	d := desktop{search: func() bool { return true }}
	for _, ch := range "QEYXOЯ9" {
		d.proc(0, 0x0100, uintptr(ch), 0)
		d.proc(0, 0x0102, uintptr(ch), 0)
	}
	d.proc(0, 0x0100, 0x08, 0)
	d.proc(0, 0x0100, 0x0d, 0)
	var want []Key
	for _, ch := range "QEYXOЯ9" {
		want = append(want, app.TextStart+Key(ch))
	}
	want = append(want, Toggle, ActionY)
	if !slices.Equal(d.keys, want) {
		t.Fatalf("text leaked shortcuts: %v", d.keys)
	}
}

func TestWindowsPINKeyboard(t *testing.T) {
	pin := true
	d := desktop{pin: func() bool { return pin }, search: func() bool { return true }}
	const keyDown, repeat, char = 0x0100, 1 << 30, 0x0102
	for _, wp := range []uintptr{'A', 'B', 'X', 'Y', 0x26, 0x28, 0x25, 0x27, 0x08, 'Q', 0x70, 'O', 0x0d, 0x1b, 'E', 'R', 0x09} {
		d.proc(0, keyDown, wp, 0)
		d.proc(0, keyDown, wp, repeat)
		d.proc(0, char, wp, 0)
		d.proc(0, 0x0101, wp, repeat)
	}
	if want := []Key{Accept, Back, Toggle, ActionY, Up, Down, Left, Right, Prev, Prev, Help, OrdersKey}; !slices.Equal(d.keys, want) || d.typing() {
		t.Fatalf("unexpected PIN mapping %v", d.keys)
	}
	d.keys = nil
	pin = false
	d.proc(0, char, 'A', 0)
	if !slices.Equal(d.keys, []Key{app.TextStart + 'A'}) {
		t.Fatal("search did not resume")
	}
}

func TestWindowsSleepAndFocus(t *testing.T) {
	for _, event := range []struct{ msg, wp uintptr }{{0x0008, 0}, {0x0218, 4}, {0x0218, 6}, {0x0218, 7}, {0x0218, 18}} {
		d := desktop{pin: func() bool { return false }}
		d.proc(0, 0x0100, 0x0d, 0)
		d.proc(0, event.msg, event.wp, 0)
		d.proc(0, 0x0100, 'Y', 0)
		var clock frameClock
		if got := clock.check(d.keys, time.Now()); !slices.Equal(got, []Key{LockEvent, CancelHold}) {
			t.Errorf("message %#x (%d): got %v", event.msg, event.wp, got)
		}
	}
}

func TestWindowsInput(t *testing.T) {
	var d desktop
	const keyDown, keyUp, sysKeyUp, repeat = 0x0100, 0x0101, 0x0105, 1 << 30
	d.proc(0, keyDown, 0x0d, 0)
	d.proc(0, keyDown, 0x0d, repeat)
	d.proc(0, keyUp, 0x0d, repeat)
	d.proc(0, keyDown, 'O', 0)
	d.proc(0, keyDown, 'O', repeat)
	d.proc(0, keyDown, 0x26, repeat)
	d.proc(0, keyDown, 0x0d, 0)
	d.proc(0, sysKeyUp, 0x0d, repeat)
	want := []Key{Accept, ReleaseAccept, OrdersKey, Up, Accept, ReleaseAccept}
	if !slices.Equal(d.keys, want) {
		t.Fatalf("got %v, want %v", d.keys, want)
	}
}

func TestWindowsCancelHold(t *testing.T) {
	for _, m := range []struct{ msg, wp uintptr }{
		{0x0008, 0},                                         // focus loss
		{0x0211, 0},                                         // menu
		{0x0231, 0},                                         // resize
		{0x0218, 4}, {0x0218, 6}, {0x0218, 7}, {0x0218, 18}, // power
	} {
		var d desktop
		d.proc(0, 0x0100, 0x0d, 0)
		d.proc(0, m.msg, m.wp, 0)
		d.proc(0, 0x0100, 0x0d, 1<<30)
		if !slices.Equal(d.keys, []Key{Accept, CancelHold}) {
			t.Errorf("message %#x (%d): got %v", m.msg, m.wp, d.keys)
		}
	}
}
