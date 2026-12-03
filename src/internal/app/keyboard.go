// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"bytes"
	"strings"
)

const (
	KeyPrefix   = "tapi_sk_"
	KeyColumns  = 10
	maxKeyBytes = 4096

	lowerKeys = "1234567890" +
		"abcdefghij" +
		"klmnopqrst" +
		"uvwxyz-_.+"
	upperKeys = "1234567890" +
		"ABCDEFGHIJ" +
		"KLMNOPQRST" +
		"UVWXYZ-_.+"
	symbolKeys = "1234567890" +
		"!@#$%^&*()" +
		"-_=~:;,?/\"" +
		"'[]{}<>|`\\"
)

// Keyboard is a controller-operated ASCII editor for the Finam secret.
// The only unmasked characters are the public prefix supplied by Reset.
type Keyboard struct {
	raw            []byte
	prefilled      int
	selected       int
	upper, symbols bool
}

func (k *Keyboard) Reset() {
	k.Clear()
	// Reserve the full capacity once so appending never leaves stale copies.
	k.raw = make([]byte, len(KeyPrefix), maxKeyBytes)
	k.prefilled = copy(k.raw, KeyPrefix)
	k.selected = KeyColumns
}

func (k *Keyboard) Clear() {
	clear(k.raw)
	*k = Keyboard{}
}

func (k Keyboard) String() string   { return "[masked]" }
func (k Keyboard) GoString() string { return k.String() }

// Secret is for the authentication adapter only. Use Masked for rendering.
func (k *Keyboard) Secret() string { return string(k.raw) }
func (k *Keyboard) Len() int       { return len(k.raw) }
func (k *Keyboard) Full() bool     { return k.Len() >= maxKeyBytes }
func (k *Keyboard) Selected() int  { return k.selected }
func (k *Keyboard) Symbols() bool  { return k.symbols }

func (k *Keyboard) Keys() string {
	if k.symbols {
		return symbolKeys
	}
	if k.upper {
		return upperKeys
	}
	return lowerKeys
}

func (k *Keyboard) Masked() string {
	var s strings.Builder
	s.WriteString(KeyPrefix[:k.prefilled])
	n := len(k.raw) - k.prefilled
	const visible = 32
	if n > visible {
		s.WriteString("…")
		n = visible
	}
	for i := 0; i < n; i++ {
		if i%4 == 0 && i > 0 {
			s.WriteByte(' ')
		}
		s.WriteRune('•')
	}
	return s.String()
}

func (k *Keyboard) Handle(key Key) Effect {
	switch key {
	case Back:
		k.Clear()
		return Logout
	case Close:
		k.Clear()
		return Quit
	case Help:
		if k.Len() > k.prefilled && !bytes.Equal(k.raw, []byte(KeyPrefix)) {
			return Login
		}
	case Left, Right:
		row := k.selected / KeyColumns * KeyColumns
		step := 1
		if key == Left {
			step = -1
		}
		k.selected = row + (k.selected+step+KeyColumns)%KeyColumns
	case Up:
		k.selected = (k.selected + len(lowerKeys) - KeyColumns) % len(lowerKeys)
	case Down:
		k.selected = (k.selected + KeyColumns) % len(lowerKeys)
	case Refresh:
		k.upper = !k.upper
		k.symbols = false
	case Prev, Next:
		k.symbols = !k.symbols
	case Toggle:
		if n := k.Len(); n > 0 {
			k.raw[n-1] = 0
			k.raw = k.raw[:n-1]
			k.prefilled = min(k.prefilled, n-1)
		}
	case Accept:
		if !k.Full() {
			if k.raw == nil {
				k.raw = make([]byte, 0, maxKeyBytes)
			}
			k.raw = append(k.raw, k.Keys()[k.selected])
		}
	}
	return None
}
