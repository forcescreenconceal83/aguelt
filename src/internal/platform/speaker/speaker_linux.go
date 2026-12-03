package speaker

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"

	"github.com/ebitengine/purego"
)

const initAudio = 0x10 // SDL_INIT_AUDIO

// SDL_AudioSpec, with a nil callback to select queued playback.
type audioSpec struct {
	frequency          int32
	format             uint16
	channels, silence  uint8
	samples, padding   uint16
	size               uint32
	callback, userdata uintptr
}

type sdl struct {
	InitSubSystem    func(uint32) int32
	QuitSubSystem    func(uint32)
	WasInit          func(uint32) uint32
	OpenAudioDevice  func(uintptr, int32, *audioSpec, *audioSpec, int32) uint32
	CloseAudioDevice func(uint32)
	PauseAudioDevice func(uint32, int32)
	QueueAudio       func(uint32, *int16, uint32) int32
	ClearQueuedAudio func(uint32)
}

func (s *sdl) bind(lib uintptr) error {
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		name := "SDL_" + v.Type().Field(i).Name
		sym, err := purego.Dlsym(lib, name)
		if err != nil {
			return fmt.Errorf("speaker: missing %s: %w", name, err)
		}
		purego.RegisterFunc(v.Field(i).Addr().Interface(), sym)
	}
	return nil
}

// Device holds its own SDL library reference independently of the window.
type Device struct {
	lib uintptr
	id  uint32
	s   sdl
}

func Open() (*Device, error) {
	lib, err := purego.Dlopen("libSDL2-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("speaker: load SDL2: %w", err)
	}
	d := &Device{lib: lib}
	if err := d.s.bind(lib); err != nil {
		purego.Dlclose(lib)
		return nil, err
	}
	if d.s.InitSubSystem(initAudio) != 0 {
		purego.Dlclose(lib)
		return nil, errors.New("speaker: SDL audio unavailable")
	}
	// With allowed_changes=0 SDL converts to the hardware rate and
	// channel count internally, even on stereo-only devices.
	spec := audioSpec{frequency: sampleRate, format: 0x8010, channels: 1, samples: 256}
	d.id = d.s.OpenAudioDevice(0, 0, &spec, nil, 0)
	if d.id == 0 {
		d.s.QuitSubSystem(initAudio)
		purego.Dlclose(lib)
		return nil, errors.New("speaker: no SDL playback device")
	}
	d.s.PauseAudioDevice(d.id, 0)
	return d, nil
}

func (d *Device) active() bool {
	return d != nil && d.id != 0 && d.s.WasInit(initAudio) != 0
}

func (d *Device) Play(pcm []int16) error {
	if !d.active() {
		return errClosed
	}
	if err := validate(pcm); err != nil {
		return err
	}
	d.s.ClearQueuedAudio(d.id)
	code := d.s.QueueAudio(d.id, &pcm[0], uint32(len(pcm)*2))
	runtime.KeepAlive(pcm)
	if code != 0 {
		return errors.New("speaker: SDL queue failed")
	}
	return nil
}

func (d *Device) Stop() {
	if d.active() {
		d.s.ClearQueuedAudio(d.id)
	}
}

func (d *Device) Close() {
	if d == nil || d.lib == 0 {
		return
	}
	// window.Run can return through SDL_Quit before our caller's defer.
	// In that case SDL already stopped the device and released the subsystem.
	if d.active() {
		d.s.CloseAudioDevice(d.id)
		d.s.QuitSubSystem(initAudio)
	}
	purego.Dlclose(d.lib)
	*d = Device{}
}
