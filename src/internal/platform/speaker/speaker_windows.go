// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package speaker

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Device owns the process's WinMM PlaySound channel. The native player
// retains the memory pointer asynchronously until a stop or replacement.
type Device struct {
	play    func(*byte) bool
	buffer  runtime.Pinner
	playing bool
}

func Open() (*Device, error) {
	lib := windows.NewLazySystemDLL("winmm.dll")
	count := lib.NewProc("waveOutGetNumDevs")
	play := lib.NewProc("PlaySoundW")
	if err := play.Find(); err != nil {
		return nil, fmt.Errorf("speaker: PlaySoundW: %w", err)
	}
	if err := count.Find(); err != nil {
		return nil, fmt.Errorf("speaker: waveOutGetNumDevs: %w", err)
	}
	if n, _, _ := count.Call(); n == 0 {
		return nil, errors.New("speaker: no Windows playback device")
	}
	return &Device{play: func(wav *byte) bool {
		var flags uintptr
		if wav != nil {
			flags = 0x0001 | 0x0002 | 0x0004 // SND_ASYNC | SND_NODEFAULT | SND_MEMORY
		}
		ok, _, _ := play.Call(uintptr(unsafe.Pointer(wav)), 0, flags)
		return ok != 0
	}}, nil
}

func (d *Device) Play(pcm []int16) error {
	if d == nil || d.play == nil {
		return errClosed
	}
	if err := validate(pcm); err != nil {
		return err
	}
	// PlaySoundW expects an in-memory WAV file, including its RIFF header.
	wav := make([]byte, 44+len(pcm)*2)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1) // PCM
	binary.LittleEndian.PutUint16(wav[22:], 1) // mono
	binary.LittleEndian.PutUint32(wav[24:], sampleRate)
	binary.LittleEndian.PutUint32(wav[28:], sampleRate*2)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(wav)-44))
	copy(wav[44:], unsafe.Slice((*byte)(unsafe.Pointer(&pcm[0])), len(pcm)*2))

	d.Stop()
	d.buffer.Pin(&wav[0])
	if !d.play(&wav[0]) {
		d.buffer.Unpin()
		return errors.New("speaker: Windows playback failed")
	}
	d.playing = true
	return nil
}

func (d *Device) Stop() {
	if d != nil && d.playing {
		d.play(nil)
		d.playing = false
		d.buffer.Unpin()
	}
}

func (d *Device) Close() {
	if d != nil {
		d.Stop()
		d.play = nil
	}
}
