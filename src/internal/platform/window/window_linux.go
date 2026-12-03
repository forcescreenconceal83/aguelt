// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package window

import (
	"encoding/binary"
	"fmt"
	"image"
	"reflect"
	"runtime"
	"time"

	"github.com/ebitengine/purego"
)

// Keep to SDL 2.0.12, the version loaded by the Stock OS app launcher.
// The dynamic loader chooses the firmware's SDL and its matching video driver.
type sdl struct {
	Init                 func(uint32) int32
	Quit                 func()
	CreateWindow         func(string, int32, int32, int32, int32, uint32) uintptr
	DestroyWindow        func(uintptr)
	ShowCursor           func(int32) int32
	CreateRenderer       func(uintptr, int32, uint32) uintptr
	DestroyRenderer      func(uintptr)
	RenderSetLogicalSize func(uintptr, int32, int32) int32
	CreateTexture        func(uintptr, uint32, int32, int32, int32) uintptr
	DestroyTexture       func(uintptr)
	UpdateTexture        func(uintptr, uintptr, []byte, int32) int32
	RenderClear          func(uintptr) int32
	RenderCopy           func(uintptr, uintptr, uintptr, uintptr) int32
	RenderPresent        func(uintptr)
	PollEvent            func(*sdlEvent) int32
	NumJoysticks         func() int32
	JoystickNameForIndex func(int32) string
	JoystickOpen         func(int32) uintptr
	JoystickClose        func(uintptr)
	IsGameController     func(int32) int32
	GameControllerOpen   func(int32) uintptr
	GameControllerClose  func(uintptr)
}

func (s *sdl) bind(lib uintptr) error {
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		name := "SDL_" + v.Type().Field(i).Name
		sym, err := purego.Dlsym(lib, name)
		if err != nil {
			return fmt.Errorf("SDL2: missing %s", name)
		}
		purego.RegisterFunc(v.Field(i).Addr().Interface(), sym)
	}
	return nil
}

// SDL_Event is a 56-byte union. SDL_WindowEvent.event, button index and
// keyboard state share offset 12. Offset 13 is "repeat" for keyboard events.
type sdlEvent struct {
	kind          uint32
	_             uint32
	_             uint32 // windowID or joystick instance ID
	button, state uint8
	_             uint16
	scan          int32
	_             [4]byte
	_             [4]uint64
}

const (
	sdlQuit               = 0x100
	sdlTerminating        = 0x101
	sdlWillBackground     = 0x103
	sdlDidBackground      = 0x104
	sdlWillForeground     = 0x105
	sdlDidForeground      = 0x106
	sdlWindow             = 0x200
	sdlKeyDown            = 0x300
	sdlKeyUp              = 0x301
	sdlJoyHat             = 0x602
	sdlJoyDown            = 0x603
	sdlJoyUp              = 0x604
	sdlJoyRemoved         = 0x606
	sdlControllerDown     = 0x651
	sdlControllerUp       = 0x652
	sdlControllerRemoved  = 0x654
	sdlControllerRemapped = 0x655
	sdlRendererReset      = 0x2001
)

// Use physical labels on the Anbernic pad. The generic SDL mapping on some
// firmware versions swaps both A/B and X/Y to match Xbox button positions.
var anbernicButtons = [...]Key{Accept, Back, ActionY, Toggle, Prev, Next, OrdersKey, Help}
var controllerButtons = [...]Key{Accept, Back, Toggle, ActionY, OrdersKey, 0, Help, 0, 0, Prev, Next, Up, Down, Left, Right}
var keyboard = [...]Key{
	8: Next, 18: OrdersKey, 20: Prev, 21: Refresh, 27: Toggle, 28: ActionY, // E O Q R X Y
	40: Accept, 41: Back, 42: Back, 58: Help, // Enter Esc Backspace F1
	79: Right, 80: Left, 81: Down, 82: Up, 88: Accept, // arrows, keypad Enter
}
var pinKeyboard = [...]Key{
	4: Accept, 5: Back, 27: Toggle, 28: ActionY, // A B X Y
	18: OrdersKey, 20: Prev, 42: Prev, 58: Help, // O Q Backspace F1
	79: Right, 80: Left, 81: Down, 82: Up,
}

func (e sdlEvent) lockEvent() bool {
	switch e.kind {
	case sdlWillBackground, sdlDidBackground, sdlWillForeground, sdlDidForeground:
		return true
	case sdlWindow:
		return e.button == 2 || e.button == 7 || e.button == 13 // hidden, minimized, focus lost
	}
	return false
}

func buttonKey(k Key, released bool) Key {
	if !released {
		return k
	}
	if k == Accept {
		return ReleaseAccept
	}
	return 0
}

func (e sdlEvent) key(rawPad bool) Key {
	switch e.kind {
	case sdlQuit, sdlTerminating:
		return Close
	case sdlWillBackground, sdlDidBackground, sdlWillForeground, sdlDidForeground,
		sdlJoyRemoved, sdlControllerRemoved, sdlControllerRemapped, sdlRendererReset:
		return CancelHold
	case sdlWindow:
		switch e.button {
		case 2, 7, 13: // hidden, minimized, focus lost
			return CancelHold
		case 14: // SDL_WINDOWEVENT_CLOSE
			return Close
		}
	case sdlKeyDown, sdlKeyUp:
		if e.scan >= 0 && int(e.scan) < len(keyboard) {
			k := keyboard[e.scan]
			if e.kind == sdlKeyUp || e.state == 0 || k == Up || k == Down || k == Left || k == Right {
				return buttonKey(k, e.kind == sdlKeyUp)
			}
		}
	case sdlControllerDown, sdlControllerUp:
		if !rawPad && int(e.button) < len(controllerButtons) {
			return buttonKey(controllerButtons[e.button], e.kind == sdlControllerUp)
		}
	case sdlJoyDown, sdlJoyUp:
		if rawPad && int(e.button) < len(anbernicButtons) {
			return buttonKey(anbernicButtons[e.button], e.kind == sdlJoyUp)
		}
	case sdlJoyHat:
		if rawPad && e.button == 0 {
			switch e.state {
			case 1:
				return Up
			case 2:
				return Right
			case 4:
				return Down
			case 8:
				return Left
			}
		}
	}
	return 0
}

// Controller events can continue while another window has focus.
type sdlInput struct {
	background, hidden, minimized, unfocused, held bool
	pin                                            func() bool
	buttons                                        uint32
	hat                                            uint8
}

// Remember the physical state across a change of screens. A duplicate
// button event or holding a direction through a diagonal is not a new press.
func (in *sdlInput) repeated(e sdlEvent, rawPad bool) bool {
	if rawPad && e.kind == sdlJoyHat && e.button == 0 {
		old := in.hat
		in.hat = e.state
		return e.state&^old == 0
	}
	if e.kind == sdlJoyDown || e.kind == sdlJoyUp {
		if !rawPad {
			return false
		}
	} else if rawPad || e.kind != sdlControllerDown && e.kind != sdlControllerUp {
		return false
	}
	mask := uint32(1) << e.button
	if e.kind == sdlJoyUp || e.kind == sdlControllerUp {
		in.buttons &^= mask
		return false
	}
	down := in.buttons&mask != 0
	in.buttons |= mask
	return down
}

func (in *sdlInput) key(e sdlEvent, rawPad bool) Key {
	switch e.kind {
	case sdlWillBackground, sdlDidBackground, sdlWillForeground:
		in.background = true
	case sdlDidForeground:
		in.background = false
	case sdlWindow:
		switch e.button {
		case 1, 2: // shown, hidden
			in.hidden = e.button == 2
		case 7, 8, 9: // minimized, maximized, restored
			in.minimized = e.button == 7
		case 12, 13: // focus gained, lost
			in.unfocused = e.button == 13
		}
	}
	k := e.key(rawPad)
	entering := in.pin != nil && in.pin()
	if in.repeated(e, rawPad) && entering {
		return 0
	}
	if entering && e.kind == sdlKeyDown {
		if e.state != 0 || e.scan < 0 || int(e.scan) >= len(pinKeyboard) {
			return 0
		}
		k = pinKeyboard[e.scan]
	}
	switch k {
	case CancelHold, Close:
		in.buttons, in.hat, in.held = 0, 0, false
	case ReleaseAccept:
		in.held = false
		if entering && e.kind == sdlKeyUp {
			return 0
		}
	default:
		if in.background || in.hidden || in.minimized || in.unfocused {
			return 0
		}
		if k == Accept && !(entering && e.kind == sdlKeyDown) {
			if in.held {
				return 0
			}
			in.held = true
		}
	}
	return k
}

func (s *sdl) openPad() (raw bool, closePad func()) {
	n := s.NumJoysticks()
	for i := int32(0); i < n; i++ {
		if s.JoystickNameForIndex(i) == "ANBERNIC-keys" {
			if pad := s.JoystickOpen(i); pad != 0 {
				return true, func() { s.JoystickClose(pad) }
			}
		}
	}
	for i := int32(0); i < n; i++ {
		if s.IsGameController(i) != 0 {
			if pad := s.GameControllerOpen(i); pad != 0 {
				return false, func() { s.GameControllerClose(pad) }
			}
		}
	}
	return false, func() {}
}

// Run presents an opaque 640×480 RGBA buffer. SDL owns its copy of the
// pixels after UpdateTexture, so idle frames do not require a redraw.
func Run(frame func([]Key) (*image.RGBA, bool), _ func() bool, pin ...func() bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := purego.Dlopen("libSDL2-2.0.so.0", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("SDL2: cannot load libSDL2-2.0.so.0")
	}
	defer purego.Dlclose(lib)
	var s sdl
	if err := s.bind(lib); err != nil {
		return err
	}
	const videoAndGameController = 0x20 | 0x2000
	if s.Init(videoAndGameController) != 0 {
		return fmt.Errorf("SDL2: initialization failed")
	}
	defer s.Quit()
	const fullscreenDesktop = 0x1001
	const w, h = 640, 480
	win := s.CreateWindow("Finambernic", 0, 0, w, h, fullscreenDesktop)
	if win == 0 {
		return fmt.Errorf("SDL2: cannot create window")
	}
	defer s.DestroyWindow(win)
	s.ShowCursor(0)
	raw, closePad := s.openPad()
	defer closePad()
	// No acceleration requirement. SDL can select its software renderer.
	renderer := s.CreateRenderer(win, -1, 0)
	if renderer == 0 {
		return fmt.Errorf("SDL2: cannot create renderer")
	}
	defer s.DestroyRenderer(renderer)
	if s.RenderSetLogicalSize(renderer, w, h) != 0 {
		return fmt.Errorf("SDL2: cannot set logical size")
	}
	// SDL_PIXELFORMAT_RGBA32 is ABGR8888 on little-endian Linux.
	pixels := uint32(0x16762004)
	if binary.NativeEndian.Uint16([]byte{1, 0}) != 1 {
		pixels = 0x16462004
	}
	const streaming = 1
	texture := s.CreateTexture(renderer, pixels, streaming, w, h)
	if texture == 0 {
		return fmt.Errorf("SDL2: cannot create texture")
	}
	defer func() { s.DestroyTexture(texture) }()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var event sdlEvent
	input := sdlInput{pin: pinInput(pin)}
	clock := frameClock{watchSleep: input.pin != nil}
	var last *image.RGBA
	keys := make([]Key, 0, 8)
	for {
		keys = keys[:0]
		redraw, reset := false, false
		const maxEvents = 128
		for i := 0; i < maxEvents && s.PollEvent(&event) != 0; i++ {
			// SDL can emit a hide/show pair while creating the window.
			if input.pin != nil && last != nil && event.lockEvent() {
				keys = append(keys, LockEvent)
			}
			if k := input.key(event, raw); k != 0 {
				keys = append(keys, k)
			}
			if i == maxEvents-1 {
				// There may still be a release waiting in the queue.
				keys = append(keys, CancelHold)
			}
			if event.kind == sdlWindow {
				redraw = true
			}
			if event.kind == sdlRendererReset {
				reset = true
			}
		}
		img, done := frame(clock.check(keys, time.Now()))
		clear(keys)
		if done {
			return nil
		}
		if reset {
			s.DestroyTexture(texture)
			texture = s.CreateTexture(renderer, pixels, streaming, w, h)
			if texture == 0 {
				return fmt.Errorf("SDL2: cannot restore texture")
			}
			if img == nil {
				img = last
			}
		}
		if img != nil {
			if img.Rect.Dx() != w || img.Rect.Dy() != h || img.Stride < w*4 || img.Stride > (len(img.Pix)-w*4)/(h-1) {
				return fmt.Errorf("SDL2: invalid framebuffer")
			}
			if s.UpdateTexture(texture, 0, img.Pix, int32(img.Stride)) != 0 {
				return fmt.Errorf("SDL2: texture upload failed")
			}
			last, redraw = img, true
		}
		if redraw && last != nil {
			if s.RenderClear(renderer) != 0 || s.RenderCopy(renderer, texture, 0, 0) != 0 {
				return fmt.Errorf("SDL2: render failed")
			}
			s.RenderPresent(renderer)
		}
		<-ticker.C
	}
}
