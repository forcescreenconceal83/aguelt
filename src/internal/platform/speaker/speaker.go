// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
// Package speaker plays one short UI effect at a time. The UI thread owns
// the device from Open through Close. Play copies the samples before returning.
package speaker

import (
	"errors"
	"math"
)

const sampleRate = 24000

var errClosed = errors.New("speaker: device closed")

func validate(pcm []int16) error {
	// Both native APIs use 32-bit byte counts. Include the Windows WAV
	// header and also require the size to fit in a Go slice.
	if len(pcm) == 0 || len(pcm) > (min(math.MaxInt, math.MaxUint32)-44)/2 {
		return errors.New("speaker: invalid PCM length")
	}
	return nil
}
