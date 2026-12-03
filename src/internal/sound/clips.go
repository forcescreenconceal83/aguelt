// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package sound

import (
	"embed"
	"encoding/binary"
	"time"
)

const sampleRate = 24000

// Original Sound effects, trimmed and levelled for a small speaker. The WAVs
// have a canonical 44-byte PCM header, mono signed 16-bit samples at 24 kHz.
// The asset test checks the format so the player needs no general WAV decoder.
//
//go:embed clips/*.wav
var clips embed.FS

var filenames = [...]string{
	Tick: "tick", Open: "open", Back: "back", Tab: "tab", Favorite: "favorite",
	Key: "key", Blocked: "blocked", Startup: "startup", Login: "login",
	Offline: "offline", Online: "online", Error: "error", Lot: "lot",
	Review: "review", Hold: "hold", Accepted: "accepted", Filled: "filled",
	Rejected: "rejected", Cancelled: "cancelled",
}

// Samples applies application gain without changing the system mixer.
func (s Settings) Samples(c Cue) []int16 {
	return s.samples(c, 0, sampleRate)
}

// Release trims the original hold effect to a short fade at the release
// point. The button handler never waits for the sound to finish.
func (s Settings) Release(elapsed time.Duration) []int16 {
	if elapsed <= 0 || elapsed >= time.Second {
		return nil
	}
	pcm := s.samples(Hold, int(elapsed*sampleRate/time.Second), sampleRate/40) // 25 ms
	for i := range pcm {
		pcm[i] = int16(int(pcm[i]) * (len(pcm) - 1 - i) / len(pcm))
	}
	return pcm
}

func (s Settings) samples(c Cue, start, count int) []int16 {
	if !s.Enabled(c) {
		return nil
	}
	wav, err := clips.ReadFile("clips/" + filenames[c] + ".wav")
	if err != nil || len(wav) <= 44+2*start {
		return nil
	}
	data := wav[44+2*start:]
	pcm := make([]int16, min(len(data)/2, count))
	gain := min(s.Volume, 100)
	for i := range pcm {
		v := int16(binary.LittleEndian.Uint16(data[i*2:]))
		pcm[i] = int16(int(v) * gain / 100)
	}
	return pcm
}
