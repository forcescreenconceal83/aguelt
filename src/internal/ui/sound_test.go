// free signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/sound"
)

func TestSoundScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		p.Version = "dev"
		m := app.Model{Page: app.Holdings, Accounts: []app.AccountCard{{Alias: "Основной"}}}
		s := &m.Sound
		s.Settings = sound.DefaultSettings()
		m.Handle(app.Help)
		tradeFrame(t, p, &m, "sound-menu")
		m.Handle(app.Prev)
		m.Handle(app.Next)
		tradeFrame(t, p, &m, "sound")
		if !s.Open || Animating(&m) || p.img.RGBAAt(30, 112) != gold || p.img.RGBAAt(340, 137) != gold || p.img.RGBAAt(370, 137) != edge {
			t.Fatal("unexpected volume level or focus")
		}
		m.Handle(app.Down)
		m.Handle(app.Down)
		m.Handle(app.Accept)
		tradeFrame(t, p, &m, "sound-trading")
		if p.img.RGBAAt(30, 216) != gold || p.img.RGBAAt(565, 237) != muted {
			t.Fatal("disabled category indicator missing")
		}
		m.Handle(app.Right)
		m.Handle(app.Down)
		m.Handle(app.Down)
		m.Handle(app.Down)
		for c := sound.Tick; c <= sound.Cancelled; c++ {
			s.Preview = c
			if p.width(-18, s.PreviewLabel()) > 260 {
				t.Fatal("preview label overlaps its controls", c)
			}
		}
		s.Preview = sound.Filled
		tradeFrame(t, p, &m, "sound-preview")
		s.Unavailable = true
		tradeFrame(t, p, &m, "sound-offline")
		m.Handle(app.Back)
		s.SaveError = true
		tradeFrame(t, p, &m, "sound-save-error")
	}
}
