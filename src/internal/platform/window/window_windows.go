package window

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"time"
	"unsafe"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	defWindowProc    = user32.NewProc("DefWindowProcW")
	getMessage       = user32.NewProc("GetMessageW")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	invalidateRect   = user32.NewProc("InvalidateRect")
	getClientRect    = user32.NewProc("GetClientRect")
	beginPaint       = user32.NewProc("BeginPaint")
	endPaint         = user32.NewProc("EndPaint")
	stretchDIBits    = gdi32.NewProc("StretchDIBits")
	setStretchMode   = gdi32.NewProc("SetStretchBltMode")
	setBrushOrigin   = gdi32.NewProc("SetBrushOrgEx")
)

// Native WNDCLASSW, MSG, PAINTSTRUCT and BITMAPINFOHEADER layouts.
type windowClass struct {
	style                    uint32
	proc                     uintptr
	classExtra, windowExtra  int32
	instance                 windows.Handle
	icon, cursor, background uintptr
	menu, name               *uint16
}

type message struct {
	hwnd           uintptr
	id             uint32
	wparam, lparam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type paintStruct struct {
	dc              uintptr
	erase           int32
	rect            windows.Rect
	restore, update int32
	reserved        [32]byte
}

type bitmapHeader struct {
	size                   uint32
	width, height          int32
	planes, bits           uint16
	compression, imageSize uint32
	xppm, yppm             int32
	used, important        uint32
}

const (
	frameWidth  = 640
	frameHeight = 480
	windowStyle = 0x00cf0000 // WS_OVERLAPPEDWINDOW
)

var virtualKeys = map[uintptr]Key{
	0x26: Up, 0x28: Down, 0x25: Left, 0x27: Right,
	0x0d: Accept, 0x1b: Back, 0x08: Back, 0x70: Help,
	'X': Toggle, 'Y': ActionY, 'Q': Prev, 'E': Next, 'R': Refresh, 'O': OrdersKey,
}

// Treat the labelled keys as data only on PIN screens. In particular,
// Escape is not a B press and Enter is not an A press.
var pinKeys = map[uintptr]Key{
	0x26: Up, 0x28: Down, 0x25: Left, 0x27: Right,
	'A': Accept, 'B': Back, 'X': Toggle, 'Y': ActionY,
	0x08: Prev, 'Q': Prev, 0x70: Help, 'O': OrdersKey,
}

type desktop struct {
	keys   []Key
	pixels []byte
	search func() bool
	pin    func() bool
}

// While typing a query, X/Y/Q/E/O/R are text, never trading shortcuts.
var searchKeys = map[uintptr]Key{
	0x26: Up, 0x28: Down, 0x25: Left, 0x27: Right,
	0x0d: ActionY, 0x1b: Back, 0x08: Toggle, 0x09: Accept,
	0x70: Help, 0x71: Prev, 0x72: Next,
}

func (d *desktop) enteringPIN() bool { return d.pin != nil && d.pin() }
func (d *desktop) typing() bool      { return !d.enteringPIN() && d.search != nil && d.search() }

func (d *desktop) interrupt() {
	if d.pin != nil {
		d.keys = append(d.keys, LockEvent)
	}
	d.keys = append(d.keys, CancelHold)
}

func (d *desktop) proc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case 0x0010: // WM_CLOSE, including Alt+F4
		d.keys = append(d.keys, Close)
		return 0
	case 0x0100: // WM_KEYDOWN, bit 30 marks repeats
		if d.enteringPIN() {
			if key := pinKeys[wp]; key != 0 && lp&(1<<30) == 0 {
				d.keys = append(d.keys, key)
			}
			return 0
		}
		keys := virtualKeys
		if d.typing() {
			keys = searchKeys
		}
		key, ok := keys[wp]
		if ok && (lp&(1<<30) == 0 || key == Up || key == Down || key == Left || key == Right) {
			d.keys = append(d.keys, key)
		}
		return 0
	case 0x0102: // WM_CHAR, translated only for the public instrument search.
		if d.typing() && wp >= 32 && wp <= 0xffff {
			d.keys = append(d.keys, app.TextStart+Key(wp))
		}
		return 0
	case 0x0101, 0x0105: // WM_KEYUP, WM_SYSKEYUP (Alt pressed after Enter)
		if d.enteringPIN() {
			return 0
		}
		if virtualKeys[wp] == Accept {
			d.keys = append(d.keys, ReleaseAccept)
			return 0
		}
	case 0x0008: // WM_KILLFOCUS
		d.interrupt()
		return 0
	case 0x0211, 0x0231: // WM_ENTERMENULOOP, WM_ENTERSIZEMOVE
		d.keys = append(d.keys, CancelHold)
		return 0
	case 0x0218: // WM_POWERBROADCAST
		switch wp {
		case 4, 6, 7, 18: // suspend, resume critical, resume, resume automatic
			d.interrupt()
			return 1
		}
	case 0x000f: // WM_PAINT
		d.paint(hwnd)
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, msg, wp, lp)
	return result
}

// Keep the last top-down BGRX bitmap for expose and resize events. The Go
// renderer may reuse its RGBA buffer as soon as the current frame returns.
func (d *desktop) update(img *image.RGBA) error {
	if img.Rect.Size() != image.Pt(frameWidth, frameHeight) {
		return errors.New("window: expected a 640x480 frame")
	}
	for y := 0; y < frameHeight; y++ {
		src := img.Pix[y*img.Stride:][:frameWidth*4]
		dst := d.pixels[y*frameWidth*4:][:frameWidth*4]
		for i := 0; i < len(src); i += 4 {
			dst[i], dst[i+1], dst[i+2] = src[i+2], src[i+1], src[i]
		}
	}
	return nil
}

func (d *desktop) paint(hwnd uintptr) {
	var ps paintStruct
	dc, _, _ := beginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer endPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var bounds windows.Rect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
	w, h := bounds.Right, bounds.Bottom
	dw, dh := min(w, h*4/3), min(h, w*3/4)
	if dw <= 0 || dh <= 0 || dc == 0 {
		return
	}
	if dw%frameWidth != 0 {
		setStretchMode.Call(dc, 4) // HALFTONE for fractional scaling
		setBrushOrigin.Call(dc, 0, 0, 0)
	}
	bmi := bitmapHeader{size: 40, width: frameWidth, height: -frameHeight, planes: 1, bits: 32}
	stretchDIBits.Call(dc, uintptr((w-dw)/2), uintptr((h-dh)/2), uintptr(dw), uintptr(dh),
		0, 0, frameWidth, frameHeight, uintptr(unsafe.Pointer(&d.pixels[0])), uintptr(unsafe.Pointer(&bmi)), 0, 0x00cc0020) // SRCCOPY
}

// Size the client area on the primary display, reserving room for both the
// title bar and taskbar. Old Windows versions use system DPI virtualization.
func initialBounds() windows.Rect {
	var area windows.Rect
	if ok, _, _ := user32.NewProc("SystemParametersInfoW").Call(0x0030, 0, uintptr(unsafe.Pointer(&area)), 0); ok == 0 {
		area = windows.Rect{Right: 1024, Bottom: 768}
	}
	var border windows.Rect
	user32.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&border)), windowStyle, 0)
	bw, bh := border.Right-border.Left, border.Bottom-border.Top
	w, h := area.Right-area.Left, area.Bottom-area.Top
	scale := int32(240) // 960x720 at 1.5x
	dpi := user32.NewProc("GetDpiForSystem")
	if dpi.Find() == nil {
		value, _, _ := dpi.Call()
		if value >= 120 || h >= 1152 {
			scale = 320
		}
	}
	scale = max(1, min(scale, (w-bw-16)/4, (h-bh-16)/3))
	outerW, outerH := scale*4+bw, scale*3+bh
	left, top := area.Left+(w-outerW)/2, area.Top+(h-outerH)/2
	return windows.Rect{Left: left, Top: top, Right: left + outerW, Bottom: top + outerH}
}

// Run owns a single Win32 thread and drives frame from a 30ms timer. A nil
// image keeps the current pixels. Returning true ends the message loop.
func Run(frame func([]Key) (*image.RGBA, bool), search func() bool, pin ...func() bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	aware := user32.NewProc("SetThreadDpiAwarenessContext")
	if aware.Find() == nil {
		if before, _, _ := aware.Call(^uintptr(3)); before != 0 { // PER_MONITOR_AWARE_V2
			defer aware.Call(before)
		}
	}
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &instance); err != nil {
		return err
	}
	d := &desktop{pixels: make([]byte, frameWidth*frameHeight*4), search: search, pin: pinInput(pin)}
	// NewCallback retains the receiver for the lifetime of the process.
	defer func() { clear(d.pixels); *d = desktop{} }()
	title, _ := windows.UTF16PtrFromString("Finambernic")
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	black, _, _ := gdi32.NewProc("GetStockObject").Call(4)
	cl := windowClass{style: 3, proc: windows.NewCallback(d.proc), instance: instance, cursor: cursor, background: black, name: title}
	if atom, _, err := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&cl))); atom == 0 {
		return fmt.Errorf("RegisterClassW: %w", err)
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(title)), uintptr(instance))
	rect := initialBounds()
	hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(title)), uintptr(unsafe.Pointer(title)), windowStyle,
		uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right-rect.Left), uintptr(rect.Bottom-rect.Top), 0, 0, uintptr(instance), 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %w", err)
	}
	defer user32.NewProc("DestroyWindow").Call(hwnd)
	timer, _, err := user32.NewProc("SetTimer").Call(hwnd, 1, 30, 0)
	if timer == 0 {
		return fmt.Errorf("SetTimer: %w", err)
	}
	defer user32.NewProc("KillTimer").Call(hwnd, 1)
	user32.NewProc("ShowWindow").Call(hwnd, 1)
	var msg message
	clock := frameClock{watchSleep: d.pin != nil}
	for {
		r, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(r) {
		case -1:
			return fmt.Errorf("GetMessageW: %w", err)
		case 0:
			return nil
		}
		if msg.hwnd != hwnd || msg.id != 0x0113 || msg.wparam != 1 { // WM_TIMER
			if msg.hwnd == hwnd && msg.id == 0x0100 && d.typing() {
				translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
			continue
		}
		img, stop := frame(clock.check(d.keys, time.Now()))
		clear(d.keys)
		d.keys = d.keys[:0]
		if stop {
			return nil
		}
		if img != nil {
			if err := d.update(img); err != nil {
				return err
			}
			invalidateRect.Call(hwnd, 0, 0)
		}
	}
}
