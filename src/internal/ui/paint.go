// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
// Package ui renders a controller-first interface into a reusable 640x480 image.
package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func rgb(n int) color.RGBA {
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: 255}
}

var (
	base    = rgb(0x15161c)
	surface = rgb(0x22232b)
	edge    = rgb(0x343640)
	ink     = rgb(0xf6f7fb)
	muted   = rgb(0xafb3c2)
	gold    = rgb(0xffba30)
	focus   = rgb(0x342d22)
)

type Renderer struct {
	Version       string
	img           *image.RGBA
	regular, bold *opentype.Font
	faces         map[int]font.Face
	pc            bool
}

func New(pc bool) (*Renderer, error) {
	r, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	b, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, err
	}
	return &Renderer{img: image.NewRGBA(image.Rect(0, 0, 640, 480)), regular: r, bold: b, faces: make(map[int]font.Face), pc: pc}, nil
}

// Negative sizes select the bold face.
func (p *Renderer) face(size int) font.Face {
	if f := p.faces[size]; f != nil {
		return f
	}
	px, src := size, p.regular
	if size < 0 {
		px, src = -size, p.bold
	}
	f, err := opentype.NewFace(src, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	p.faces[size] = f
	return f
}
func (p *Renderer) width(size int, s string) int { return font.MeasureString(p.face(size), s).Ceil() }
func (p *Renderer) text(x, y, size int, c color.RGBA, s string) {
	d := font.Drawer{Dst: p.img, Src: image.NewUniform(c), Face: p.face(size), Dot: fixed.P(x, y)}
	d.DrawString(s)
}
func (p *Renderer) right(x, y, size int, c color.RGBA, s string) {
	p.text(x-p.width(size, s), y, size, c, s)
}
func (p *Renderer) label(x, y, size, w int, c color.RGBA, s string) {
	s = strings.Join(strings.Fields(s), " ")
	if p.width(size, s) > w {
		runes := []rune(s)
		for len(runes) > 0 && p.width(size, string(runes)+"…") > w {
			runes = runes[:len(runes)-1]
		}
		s = string(runes) + "…"
	}
	p.text(x, y, size, c, s)
}

// Do not truncate digits when a monetary value is wider than its cell.
func (p *Renderer) number(x, y, size, w int, right bool, c color.RGBA, s string) {
	// The embedded Go fonts lack U+20BD. Measure the Cyrillic Р at the
	// final font size and draw its two horizontal ruble strokes below.
	rubles := strings.HasSuffix(s, " ₽")
	if rubles {
		s = strings.TrimSuffix(s, "₽") + "Р"
	}
	for p.width(size, s) > w {
		if size >= -13 && size <= 13 {
			s = "—"
			rubles = false
			break
		}
		if size > 0 {
			size--
		} else {
			size++
		}
	}
	if right {
		x -= p.width(size, s)
	}
	p.text(x, y, size, c, s)
	if rubles {
		left := x + p.width(size, strings.TrimSuffix(s, "Р")) - 1
		width := p.width(size, "Р")
		stroke := max(1, width/7)
		p.box(left, y-(width+1)/2, width/2, stroke, c)
		p.box(left, y-(width+2)/4, width*3/4, stroke, c)
	}
}
func (p *Renderer) box(x, y, w, h int, c color.RGBA) {
	draw.Draw(p.img, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
}
func (p *Renderer) round(x, y, w, h, r int, c color.RGBA) {
	p.box(x, y+r, w, h-2*r, c)
	for i := range r {
		d := float64(r-i) - 0.5
		trim := r - int(math.Round(math.Sqrt(float64(r*r)-d*d)))
		p.box(x+trim, y+i, w-2*trim, 1, c)
		p.box(x+trim, y+h-1-i, w-2*trim, 1, c)
	}
}
func (p *Renderer) logo(x, y int) {
	for i, h := range []int{12, 23, 17, 29} {
		c := gold
		if i%2 == 0 {
			c = rgb(0xff8a26)
		}
		p.round(x+i*7, y+29-h, 5, h, 2, c)
	}
}
func (p *Renderer) key(pc, pad string) string {
	if p.pc {
		return pc
	}
	return pad
}
func (p *Renderer) footer(items ...string) {
	p.box(0, 438, 640, 42, surface)
	p.box(0, 438, 640, 1, edge)
	x := 18
	size, padding, gap := 16, 7, 21
	if len(items) >= 12 {
		size, padding, gap = 15, 5, 11
	}
	for i := 0; i+1 < len(items); i += 2 {
		w := max(24, p.width(-14, items[i])+13)
		p.round(x, 447, w, 24, 5, rgb(0x3a3b46))
		p.text(x+(w-p.width(-14, items[i]))/2, 464, -14, gold, items[i])
		x += w + padding
		p.text(x, 465, size, ink, items[i+1])
		x += p.width(size, items[i+1]) + gap
	}
}
func (p *Renderer) brand(connected bool) {
	p.logo(23, 16)
	p.text(61, 41, -26, ink, "Finambernic")
	if connected {
		p.round(466, 29, 10, 10, 5, chartUp)
		p.right(614, 39, -14, chartUp, "ВХОД ВЫПОЛНЕН")
	} else {
		p.right(614, 39, -14, gold, "FINAM TRADE")
	}
}
func (p *Renderer) button(x, y, w int, s string, selected bool) {
	bg, fg := edge, ink
	if selected {
		bg, fg = gold, base
	}
	p.round(x, y, w, 49, 10, bg)
	p.text(x+(w-p.width(-19, s))/2, y+31, -19, fg, s)
}
