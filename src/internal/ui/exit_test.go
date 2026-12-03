package ui

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func TestExitScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		save := func(name string) {
			t.Helper()
			dir := os.Getenv("FINAMBERNIC_TEST_FRAMES")
			if dir == "" {
				return
			}
			if pc {
				name += "-pc"
			}
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, p.img); err != nil {
				t.Fatal(err)
			}
		}
		m := app.Model{Page: app.Accounts, Interactive: true, CanResume: true, Accounts: []app.AccountCard{
			{Alias: "Основной", Number: "КлФ-1234567890"}, {Alias: "Накопления", Number: "КлФ-9876543210"},
		}}
		p.Draw(&m)
		before := p.img.RGBAAt(20, 162)
		m.ConfirmLogout = true
		for i, name := range []string{"exit-stay", "exit-menu", "exit-forget"} {
			m.ExitChoice = i
			p.Draw(&m)
			if p.img.RGBAAt(20, 162).R >= before.R {
				t.Fatal("background was not dimmed")
			}
			for j, y := range []int{120, 205, 296} {
				if got := p.img.RGBAAt(50, y) == gold; got != (i == j) {
					t.Fatalf("incorrect exit focus: choice=%d row=%d", i, j)
				}
			}
			save(name)
		}
		m.ExitError = "Не удалось забыть ключ. Повторите попытку."
		p.Draw(&m)
		save("exit-error")

		m = app.Model{Interactive: true, Restoring: true, Busy: true, Spinner: 4}
		p.Draw(&m)
		save("resume-login")
		start := bytes.Clone(p.img.Pix)
		m.Spinner++
		p.Draw(&m)
		if bytes.Equal(start, p.img.Pix) {
			t.Fatal("resume progress did not advance")
		}
		m.Busy = false
		m.Error = "Финам не ответил. Проверьте время и повторите вход."
		p.Draw(&m)
		save("resume-error")
	}
}
