package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

var (
	chartUp   = color.RGBA{0x34, 0xd3, 0xa0, 255}
	chartDown = color.RGBA{0xff, 0x68, 0x75, 255}
	chartFlat = color.RGBA{0xa6, 0xab, 0xbc, 255}
	chartGrid = color.RGBA{0x36, 0x38, 0x43, 255}
	chartMSK  = time.FixedZone("MSK", 3*60*60)
)

func chartColor(first, last float64) color.RGBA {
	if last > first {
		return chartUp
	}
	if last < first {
		return chartDown
	}
	return chartFlat
}

// Floating point is only for screen coordinates. Missing prices keep their
// horizontal slot, so a series with a gap never becomes a continuous line.
func chartNumber(value *domain.Decimal) float64 {
	if value != nil {
		f, err := strconv.ParseFloat(string(*value), 64)
		if err == nil && !math.IsInf(f, 0) {
			return f
		}
	}
	return math.NaN()
}

type chartBar struct {
	open, high, low, close, volume float64
	t                              time.Time
}

type chartSeries struct {
	bars                 []chartBar
	low, high, maxVolume float64
	first, last          int
	step                 time.Duration
}

func chartRead(bars []domain.Candle, line bool) chartSeries {
	s := chartSeries{bars: make([]chartBar, len(bars)), first: -1, last: -1}
	for i, raw := range bars {
		b := &s.bars[i]
		b.t = raw.Timestamp
		if i > 0 && !b.t.IsZero() && !bars[i-1].Timestamp.IsZero() {
			d := b.t.Sub(bars[i-1].Timestamp)
			if d > 0 && (s.step == 0 || d < s.step) {
				s.step = d
			}
		}
		b.close = chartNumber(raw.Close)
		if math.IsNaN(b.close) {
			continue
		}
		b.open, b.high, b.low = b.close, b.close, b.close
		if !line {
			b.open, b.high, b.low = chartNumber(raw.Open), chartNumber(raw.High), chartNumber(raw.Low)
			if !(b.low <= min(b.open, b.close) && b.high >= max(b.open, b.close)) {
				b.close = math.NaN()
				continue
			}
		}
		if volume := chartNumber(raw.Volume); volume > 0 {
			b.volume = volume
			s.maxVolume = max(s.maxVolume, volume)
		}
		if s.first < 0 {
			s.first = i
			s.low, s.high = b.low, b.high
		}
		s.last = i
		s.low, s.high = min(s.low, b.low), max(s.high, b.high)
	}
	return s
}

func (s chartSeries) y(r image.Rectangle, price float64) float64 {
	ratio := 0.5
	if s.high != s.low {
		if math.IsInf(s.high-s.low, 0) {
			ratio = (s.high/2 - price/2) / (s.high/2 - s.low/2)
		} else {
			ratio = (s.high - price) / (s.high - s.low)
		}
	}
	return float64(r.Min.Y) + ratio*float64(r.Dy()-1)
}

func chartX(r image.Rectangle, i, n int) float64 {
	return float64(r.Min.X) + (float64(i)+0.5)*float64(r.Dx()-1)/float64(n)
}

func spark(img *image.RGBA, r image.Rectangle, bars []domain.Candle) {
	r = r.Intersect(img.Bounds())
	if r.Dx() < 10 || r.Dy() < 10 {
		return
	}
	s := chartRead(bars[max(0, len(bars)-64):], true)
	s.step = 5 * time.Minute
	if s.first >= 0 {
		s.line(img.SubImage(r).(*image.RGBA), r.Inset(4))
	}
}

func (s chartSeries) line(img *image.RGBA, r image.Rectangle) {
	c := chartColor(s.bars[s.first].close, s.bars[s.last].close)
	var px, py float64
	for i := s.first; i <= s.last; i++ {
		b := s.bars[i]
		if math.IsNaN(b.close) {
			continue
		}
		x, y := chartX(r, i, len(s.bars)), s.y(r, b.close)
		join := i > s.first && !math.IsNaN(s.bars[i-1].close)
		if join && s.step > 0 && !b.t.IsZero() && !s.bars[i-1].t.IsZero() {
			d := b.t.Sub(s.bars[i-1].t)
			join = d > 0 && d <= s.step+s.step/2
		}
		if join {
			for col := int(math.Ceil(px)); float64(col) < x; col++ {
				top := py + (float64(col)-px)*(y-py)/(x-px)
				for row := int(math.Ceil(top)); row < r.Max.Y; row++ {
					chartBlend(img, col, row, c, 64*(r.Max.Y-row)/r.Dy())
				}
			}
			chartStroke(img, px, py, x, y, 0.95, c)
		} else {
			chartStroke(img, x, y, x, y, 1, c)
		}
		px, py = x, y
	}
	chartStroke(img, px, py, px, py, 2.7, c)
}

// Anti-aliased round caps, also used for isolated samples and the end marker.
func chartStroke(img *image.RGBA, x0, y0, x1, y1, radius float64, c color.RGBA) {
	dx, dy := x1-x0, y1-y0
	length2 := dx*dx + dy*dy
	pad := int(math.Ceil(radius + 0.5))
	area := image.Rect(int(x0)-pad, int(min(y0, y1))-pad, int(x1)+pad+1, int(max(y0, y1))+pad+1).Intersect(img.Bounds())
	for x := area.Min.X; x < area.Max.X; x++ {
		for y := area.Min.Y; y < area.Max.Y; y++ {
			ox, oy := float64(x)-x0, float64(y)-y0
			if length2 > 0 {
				t := max(0, min(1, (ox*dx+oy*dy)/length2))
				ox, oy = ox-t*dx, oy-t*dy
			}
			alpha := radius + 0.5 - math.Sqrt(ox*ox+oy*oy)
			if alpha > 0 {
				chartBlend(img, x, y, c, int(255*min(1, alpha)))
			}
		}
	}
}

func chartBlend(img *image.RGBA, x, y int, c color.RGBA, a int) {
	p := img.Pix[img.PixOffset(x, y):][:4]
	inv := 255 - a
	p[0] = uint8((int(c.R)*a + int(p[0])*inv + 127) / 255)
	p[1] = uint8((int(c.G)*a + int(p[1])*inv + 127) / 255)
	p[2] = uint8((int(c.B)*a + int(p[2])*inv + 127) / 255)
	p[3] = uint8(a + (int(p[3])*inv+127)/255)
}

func chartFill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
}

func chart(img *image.RGBA, r image.Rectangle, bars []domain.Candle, lineMode bool, label func(int, int, string)) {
	r = r.Intersect(img.Bounds())
	if r.Dx() < 160 || r.Dy() < 95 {
		return
	}
	if label == nil {
		label = func(int, int, string) {}
	}
	s := chartRead(bars, lineMode)
	if s.first < 0 {
		label(r.Min.X+12, r.Min.Y+r.Dy()/2+5, "Нет данных")
		return
	}
	canvas := img.SubImage(r).(*image.RGBA)
	bottom := r.Max.Y - 24
	plot := image.Rect(r.Min.X+4, r.Min.Y+10, r.Max.X-88, bottom-5)
	if s.maxVolume > 0 {
		plot.Max.Y -= r.Dy()/6 + 6
	}
	s.axes(canvas, plot, bottom, label)
	if lineMode {
		s.line(canvas, plot)
	}

	half := min(7, max(0, (plot.Dx()/len(s.bars)-3)/2))
	for i, b := range s.bars {
		if math.IsNaN(b.close) {
			continue
		}
		x := int(math.Round(chartX(plot, i, len(s.bars))))
		c := chartColor(b.open, b.close)
		if !lineMode {
			y := func(v float64) int { return int(math.Round(s.y(plot, v))) }
			chartFill(canvas, image.Rect(x, y(b.high), x+1, y(b.low)+1), c)
			chartFill(canvas, image.Rect(x-half, y(max(b.open, b.close)), x+half+1, y(min(b.open, b.close))+1), c)
		}
		if b.volume > 0 {
			height := max(1, int(math.Round(b.volume/s.maxVolume*float64(r.Dy()/6))))
			chartFill(canvas, image.Rect(x-half, bottom-height, x+half+1, bottom), color.RGBA{0x50, 0x57, 0x72, 255})
		}
	}
}

func (s chartSeries) axes(img *image.RGBA, r image.Rectangle, bottom int, label func(int, int, string)) {
	ticks := min(4, max(2, r.Dy()/32))
	if s.high == s.low {
		ticks = 1
	}
	for i := range ticks {
		price := s.high
		if ticks > 1 {
			t := float64(i) / float64(ticks-1)
			price = s.high*(1-t) + s.low*t
		}
		y := int(math.Round(s.y(r, price)))
		chartFill(img, image.Rect(r.Min.X, y, r.Max.X, y+1), chartGrid)
		label(r.Max.X+7, y+5, chartPrice(price, s.high-s.low))
	}
	format := "15:04"
	from, to := s.bars[s.first].t.In(chartMSK), s.bars[s.last].t.In(chartMSK)
	if s.step >= 24*time.Hour {
		format = "02.01.06"
	} else if from.Year() != to.Year() || from.YearDay() != to.YearDay() {
		format = "02.01 15:04"
	}
	n := min(4, len(s.bars), max(1, r.Dx()/98))
	for i := range n {
		index := i * (len(s.bars) - 1) / max(1, n-1)
		stamp := s.bars[index].t
		if stamp.IsZero() {
			continue
		}
		x := int(math.Round(chartX(r, index, len(s.bars))))
		chartFill(img, image.Rect(x, r.Min.Y, x+1, bottom), chartGrid)
		label(max(r.Min.X, x-len(format)*4), bottom+18, stamp.In(chartMSK).Format(format))
	}
}

func chartPrice(price, span float64) string {
	digits := 2
	if span == 0 {
		digits = 8
	} else if span < 1 {
		digits = min(8, 1+int(math.Ceil(-math.Log10(span))))
	}
	s := strconv.FormatFloat(price, 'f', digits, 64)
	// Fit the axis by trimming fractional precision before falling back to
	// scientific notation. A single price needs no extra padding.
	if span == 0 {
		for digits > 2 && strings.HasSuffix(s, "0") {
			digits--
			s = s[:len(s)-1]
		}
	}
	if len(s) > 9 && digits > 0 {
		digits = max(0, digits-(len(s)-9))
		s = strconv.FormatFloat(price, 'f', digits, 64)
	}
	if len(s) > 9 || price != 0 && math.Abs(price) < 0.5*math.Pow10(-digits) {
		s = strconv.FormatFloat(price, 'g', 3, 64)
	}
	return strings.Replace(s, ".", ",", 1)
}
