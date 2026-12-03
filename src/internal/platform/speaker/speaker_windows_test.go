// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package speaker

import (
	"encoding/binary"
	"runtime"
	"testing"
	"unsafe"
)

func TestWinMMBuffer(t *testing.T) {
	var pointer *byte
	var stops int
	d := &Device{play: func(p *byte) bool {
		if p == nil {
			stops++
		}
		pointer = p
		return true
	}}
	defer d.Close()
	clip := []int16{0, -1, 0}
	if err := d.Play(clip); err != nil {
		t.Fatal(err)
	}
	clear(clip)
	runtime.GC()
	wav := unsafe.Slice(pointer, 50)
	if string(wav[:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " ||
		binary.LittleEndian.Uint32(wav[4:]) != 42 ||
		binary.LittleEndian.Uint16(wav[20:]) != 1 ||
		binary.LittleEndian.Uint16(wav[22:]) != 1 ||
		binary.LittleEndian.Uint32(wav[24:]) != 24000 ||
		binary.LittleEndian.Uint16(wav[34:]) != 16 ||
		string(wav[36:40]) != "data" || binary.LittleEndian.Uint32(wav[40:]) != 6 ||
		binary.LittleEndian.Uint16(wav[46:]) != 65535 {
		t.Fatal("invalid header or borrowed PCM buffer")
	}
	if d.Play(nil) == nil || stops != 0 {
		t.Fatal("empty clip interrupted playback")
	}
	if err := d.Play(clip); err != nil || stops != 1 {
		t.Fatal("replacement did not stop current clip")
	}
	d.Stop()
	d.Close()
	if stops != 2 || pointer != nil {
		t.Fatal("stop did not release playback exactly once")
	}
}

func TestWinMMFailure(t *testing.T) {
	d := &Device{play: func(*byte) bool { return false }}
	defer d.Close()
	if d.Play([]int16{0}) == nil || d.playing {
		t.Fatal("could not detect refused playback")
	}
}
