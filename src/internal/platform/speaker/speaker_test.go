// free signals: https://194-242-56-10.sslip.io/m/gh
package speaker

import (
	"errors"
	"testing"
)

func TestClosedDevice(t *testing.T) {
	for _, d := range []*Device{nil, {}} {
		d.Stop()
		d.Close()
		d.Close()
		if !errors.Is(d.Play([]int16{0}), errClosed) {
			t.Fatal("play on unavailable device must return an error")
		}
	}
}
