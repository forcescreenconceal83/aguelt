// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func chartTestBar(close string) domain.Candle {
	d := new(domain.Decimal(close))
	return domain.Candle{Open: d, High: d, Low: d, Close: d}
}

func TestChartSmallSpread(t *testing.T) {
	if chartPrice(1234.125, 0.008) == chartPrice(1234.127, 0.008) {
		t.Fatal("narrow spread was rounded to the same axis price")
	}
	if chartPrice(0.00315, 0) != "0,00315" || chartPrice(19, 0) != "19,00" {
		t.Fatal("constant price lost precision")
	}
}

func TestSparkKeepsGapsAndShowsDirection(t *testing.T) {
	box := image.Rect(10, 12, 120, 56)
	for _, tt := range []struct {
		first, last string
		want        color.RGBA
	}{
		{"-4", "-1", chartUp}, {"2", "-1", chartDown}, {"0", "0", chartFlat},
	} {
		img := image.NewRGBA(image.Rect(0, 0, 130, 70))
		bars := []domain.Candle{chartTestBar(tt.first), chartTestBar("NaN"), chartTestBar(tt.last)}
		spark(img, box, bars)
		found := false
		for p := range img.Pix {
			if p%4 != 3 || img.Pix[p] == 0 {
				continue
			}
			x, y := (p/4)%img.Rect.Dx(), p/img.Stride
			if !image.Pt(x, y).In(box) || x >= 55 && x < 75 {
				t.Fatal("paint outside box or across gap")
			}
			if x > 75 && img.RGBAAt(x, y) == tt.want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing endpoint for %s → %s", tt.first, tt.last)
		}
	}
}

func TestSparkLast64AndSessionGap(t *testing.T) {
	a, b := image.NewRGBA(image.Rect(0, 0, 120, 42)), image.NewRGBA(image.Rect(0, 0, 120, 42))
	bars := make([]domain.Candle, 65)
	for i := range bars {
		bars[i] = chartTestBar("5")
	}
	bars[0] = chartTestBar("-9999")
	spark(a, a.Bounds(), bars)
	spark(b, b.Bounds(), bars[1:])
	if !slices.Equal(a.Pix, b.Pix) {
		t.Fatal("older history distorted visible range")
	}
	if a.RGBAAt(60, 20).A == 0 || a.RGBAAt(60, 26).A <= a.RGBAAt(60, 32).A {
		t.Fatal("missing line or gradient")
	}
	clear(a.Pix)
	bars[0].Timestamp = time.Unix(1, 0)
	bars[1].Timestamp = bars[0].Timestamp.Add(8 * time.Hour)
	spark(a, a.Bounds(), bars[:2])
	for y := range a.Rect.Dy() {
		if a.RGBAAt(60, y).A != 0 {
			t.Fatal("connected separate sessions")
		}
	}
}

func TestChartPricesTimeAndVolume(t *testing.T) {
	a := chartTestBar("-2")
	a.Timestamp = time.Date(2026, 1, 1, 20, 55, 0, 0, time.UTC)
	a.Open = new(domain.Decimal("-3"))
	a.Low = new(domain.Decimal("-4"))
	a.High = new(domain.Decimal("2"))
	a.Volume = new(domain.Decimal("100"))
	b := chartTestBar("-1")
	b.Timestamp = a.Timestamp.Add(5 * time.Minute)
	b.Volume = new(domain.Decimal("-1"))
	for _, line := range []bool{false, true} {
		for _, height := range []int{220, 300} {
			img := image.NewRGBA(image.Rect(0, 0, 640, 480))
			box := image.Rect(20, 25, 620, 25+height)
			var labels []string
			chart(img, box, []domain.Candle{a, b}, line, func(x, y int, s string) {
				if !image.Pt(x, y).In(box) {
					t.Fatal("label escaped chart")
				}
				labels = append(labels, s)
			})
			if !slices.Contains(labels, "01.01 23:55") || !slices.Contains(labels, "02.01 00:00") {
				t.Fatalf("missing Moscow dates: %v", labels)
			}
			wantHi, wantLo := "2,00", "-4,00"
			if line {
				wantHi, wantLo = "-1,00", "-2,00"
			}
			if !slices.Contains(labels, wantHi) || !slices.Contains(labels, wantLo) {
				t.Fatalf("wrong price range: %v", labels)
			}
			foundVolume := false
			for y := range img.Rect.Dy() {
				for x := range img.Rect.Dx() {
					c := img.RGBAAt(x, y)
					if c.A != 0 && !image.Pt(x, y).In(box) {
						t.Fatal("paint outside chart")
					}
					if y == box.Max.Y-25 && c.A != 0 && c != chartGrid {
						if x > 320 {
							t.Fatal("negative volume rendered")
						}
						foundVolume = true
					}
				}
			}
			if !foundVolume {
				t.Fatal("volume missing")
			}
		}
	}
}

func TestChartSingleEmptyAndInvalid(t *testing.T) {
	bad := chartTestBar("7")
	bad.Low = new(domain.Decimal("8"))
	for _, bars := range [][]domain.Candle{nil, {{}}, {chartTestBar("Inf"), chartTestBar("-Inf"), chartTestBar("NaN"), bad}} {
		img := image.NewRGBA(image.Rect(0, 0, 600, 220))
		var got string
		chart(img, img.Bounds(), bars, false, func(x, y int, text string) { got += text })
		if got != "Нет данных" {
			t.Fatalf("invalid OHLC not skipped: %s", got)
		}
	}
	for _, bars := range [][]domain.Candle{{chartTestBar("0")}, {chartTestBar("1e308"), chartTestBar("-1e308")}} {
		img := image.NewRGBA(image.Rect(0, 0, 600, 220))
		chart(img, img.Bounds(), bars, true, func(x, y int, s string) {
			if !image.Pt(x, y).In(img.Bounds()) || strings.Contains(s, "NaN") || strings.Contains(s, "Inf") {
				t.Fatal("non-finite projection")
			}
		})
	}
	if !math.IsNaN(chartNumber(nil)) {
		t.Fatal("missing price represented as zero")
	}
}
