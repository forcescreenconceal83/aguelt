// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func TestKeyboardScreen(t *testing.T) {
	for _, pc := range []bool{false, true} {
		r, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		var k app.Keyboard
		render := func(name, problem string) {
			t.Helper()
			r.box(0, 0, 640, 480, base)
			r.keyboard(&k, problem)
			if dir := os.Getenv("FINAMBERNIC_TEST_FRAMES"); dir != "" {
				if pc {
					name += "-pc"
				}
				f, err := os.Create(filepath.Join(dir, "keyboard-"+name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := png.Encode(f, r.img); err != nil {
					t.Fatal(err)
				}
			}
		}
		k.Reset()
		render("start", "")
		for range 32 {
			k.Handle(app.Accept)
		}
		render("ready", "")
		first := bytes.Clone(r.img.Pix)
		k.Reset()
		k.Handle(app.Left)
		for range 32 {
			k.Handle(app.Accept)
		}
		k.Handle(app.Right)
		r.box(0, 0, 640, 480, base)
		r.keyboard(&k, "")
		if !bytes.Equal(first, r.img.Pix) {
			t.Fatal("pixels revealed token characters at the same cursor and length")
		}
		k.Handle(app.Refresh)
		render("upper", "Финам отклонил ключ. Проверьте срок действия.")
		k.Handle(app.Next)
		for range 4096 {
			k.Handle(app.Accept)
		}
		render("symbols", "")
		if 37+r.width(-20, k.Masked())+12+r.width(16, "Знаков  4096") > 606 {
			t.Fatal("masked field overlaps length")
		}
	}
}
