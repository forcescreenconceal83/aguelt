package app

import (
	"errors"
	"strconv"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

const (
	wholeDigits    = 9
	fractionDigits = 12
)

// Digits is a fixed-point editor. The cursor addresses digits only, so the
// separator cannot be selected. A copy can be edited without changing a draft.
type Digits struct {
	digits           [wholeDigits + fractionDigits]byte
	decimals, cursor int
}

// NewDigits places the decimal digits directly, without rounding to fit.
func NewDigits(value domain.Decimal, decimals int) (Digits, error) {
	if decimals < 0 || decimals > fractionDigits {
		return Digits{}, errors.New("Такая точность не поддерживается.")
	}
	invalid := errors.New("Некорректное значение.")
	if len(value) > 256 {
		return Digits{}, invalid
	}
	s := strings.TrimPrefix(string(value), "+")
	var exponent int
	if split := strings.IndexAny(s, "eE"); split >= 0 {
		n, err := strconv.ParseInt(s[split+1:], 10, 16)
		if err != nil {
			return Digits{}, invalid
		}
		s, exponent = s[:split], int(n)
	}
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" {
		return Digits{}, invalid
	}
	d := Digits{decimals: decimals, cursor: wholeDigits + decimals - 1}
	first := wholeDigits - len(whole) - exponent
	for i, ch := range whole + frac {
		if ch < '0' || ch > '9' {
			return Digits{}, invalid
		}
		if ch == '0' {
			continue
		}
		pos := first + i
		if pos < 0 || pos > d.cursor {
			return Digits{}, errors.New("Значение не помещается в поле.")
		}
		d.digits[pos] = byte(ch - '0')
	}
	return d, nil
}

func (d *Digits) Handle(k Key) {
	last := wholeDigits + d.decimals - 1
	switch k {
	case Left:
		d.cursor = max(0, d.cursor-1)
	case Right:
		d.cursor = min(last, d.cursor+1)
	case Prev:
		d.cursor = max(0, d.cursor-3)
	case Next:
		d.cursor = min(last, d.cursor+3)
	case Up:
		d.digits[d.cursor] = (d.digits[d.cursor] + 1) % 10
	case Down:
		d.digits[d.cursor] = (d.digits[d.cursor] + 9) % 10
	}
}

func (d Digits) format(point byte) string {
	var s strings.Builder
	s.Grow(len(d.digits) + 1)
	for i, digit := range d.digits[:wholeDigits+d.decimals] {
		if i == wholeDigits {
			s.WriteByte(point)
		}
		s.WriteByte('0' + digit)
	}
	return s.String()
}

// Text includes leading zeros and a comma. Cursor is a byte index in text.
func (d Digits) Text() (text string, cursor int) {
	cursor = d.cursor
	if cursor >= wholeDigits {
		cursor++
	}
	return d.format(','), cursor
}

func (d Digits) Value() domain.Decimal {
	s := strings.TrimLeft(d.format('.'), "0")
	if s == "" || s[0] == '.' {
		s = "0" + s
	}
	return domain.Decimal(s)
}
