// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package speaker

import (
	"errors"
	"os"
	"runtime"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

func TestSDLAudioLayout(t *testing.T) {
	var s audioSpec
	if unsafe.Offsetof(s.samples) != 8 || unsafe.Offsetof(s.callback) != 16 ||
		unsafe.Sizeof(s) != 16+2*unsafe.Sizeof(uintptr(0)) {
		t.Fatal("SDL_AudioSpec layout mismatch")
	}
}

func TestSDLQueueFailure(t *testing.T) {
	d := &Device{id: 1, s: sdl{
		WasInit:          func(uint32) uint32 { return initAudio },
		ClearQueuedAudio: func(uint32) {},
		QueueAudio:       func(uint32, *int16, uint32) int32 { return -1 },
	}}
	if d.Play([]int16{0}) == nil {
		t.Fatal("SDL playback failure ignored")
	}
}

// Explicit opt-in only. This test never submits audio to a hardware device.
func TestSDLDummySpeaker(t *testing.T) {
	if os.Getenv("SDL_AUDIODRIVER") != "dummy" {
		t.Skip("requires SDL2 with SDL_AUDIODRIVER=dummy")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var driver func() string
	var size func(uint32) uint32
	purego.RegisterLibFunc(&driver, d.lib, "SDL_GetCurrentAudioDriver")
	purego.RegisterLibFunc(&size, d.lib, "SDL_GetQueuedAudioSize")
	if driver() != "dummy" {
		t.Fatal("unexpected SDL audio driver")
	}
	// Pause consumption so the queue can be inspected without sleeps.
	d.s.PauseAudioDevice(d.id, 1)
	if err := d.Play(make([]int16, 512)); err != nil || size(d.id) != 1024 {
		t.Fatalf("initial queue size %d, err %v", size(d.id), err)
	}
	if err := d.Play(make([]int16, 128)); err != nil || size(d.id) != 256 {
		t.Fatalf("replacement queue size %d, err %v", size(d.id), err)
	}
	if d.Play(nil) == nil || size(d.id) != 256 {
		t.Fatal("empty clip changed playback")
	}
	d.Stop()
	if size(d.id) != 0 {
		t.Fatal("stop left audio queued")
	}
	d.Close()

	// Match the application's shutdown sequence when window.Run finishes.
	d, err = Open()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var quit func()
	purego.RegisterLibFunc(&quit, d.lib, "SDL_Quit")
	quit()
	if !errors.Is(d.Play([]int16{0}), errClosed) {
		t.Fatal("device still active after SDL_Quit")
	}
	d.Stop()
	d.Close()
}
