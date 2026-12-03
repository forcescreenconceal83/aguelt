// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func (p *Renderer) exitMenu(m *app.Model) {
	shade := image.NewUniform(color.RGBA{A: 185})
	draw.Draw(p.img, p.img.Bounds(), shade, image.Point{}, draw.Over)
	top := 30
	if m.ExitError != "" {
		top = 16
	}
	p.round(32, top, 576, 438-2*top, 16, edge)
	p.round(33, top+1, 574, 436-2*top, 15, base)
	p.logo(54, top+19)
	p.text(94, top+44, -26, ink, "Завершить работу?")
	y := top + 65
	for i, choice := range []struct {
		title string
		lines []string
	}{
		{"Остаться", nil},
		{"Закрыть приложение", []string{
			"Вход сохранится до перезагрузки консоли.",
			"Любой, кто возьмёт консоль, получит доступ к счетам.",
		}},
		{"Выйти из Финама", []string{
			"Консоль забудет ключ и покажет экран входа.",
		}},
	} {
		h := 54 + 23*len(choice.lines)
		fg := ink
		if i == m.ExitChoice {
			p.round(50, y, 540, h, 10, gold)
			p.round(52, y+2, 536, h-4, 8, focus)
			fg = gold
			p.right(570, y+h/2+7, -21, gold, "→")
		} else {
			p.round(50, y, 540, h, 10, surface)
		}
		p.text(69, y+33, -21, fg, choice.title)
		for j, line := range choice.lines {
			p.text(69, y+57+j*23, 17, muted, line)
		}
		y += h + 9
	}
	p.text(54, y+29, 16, gold, "Перед сохранением отключите SSH с заводским паролем.")
	if m.ExitError != "" {
		p.label(54, y+56, 16, 532, chartDown, m.ExitError)
	}
	p.footer("↑ ↓", "Выбор", p.key("Enter", "A"), "Подтвердить", p.key("Esc", "B"), "Отмена")
}

func (p *Renderer) resumeLogin(m *app.Model) {
	p.brand(false)
	back := p.key("Esc", "B")
	if m.Busy {
		p.text(25, 175, -30, ink, "Восстанавливаем вход")
		p.text(26, 220, 20, muted, "Проверяем сохранённый ключ и доступ к счетам…")
		p.progress(26, 269, 488, m.Spinner)
		p.footer(back, "Отменить вход")
		return
	}
	title := "Вход приостановлен"
	if m.Error != "" {
		title = "Не удалось войти"
	}
	p.text(25, 151, -30, ink, title)
	p.label(26, 194, 18, 587, chartDown, m.Error)
	accept := p.key("Enter", "A")
	p.button(26, 248, 298, accept+"    Повторить вход", true)
	p.text(26, 352, 17, muted, "Чтобы ввести другой ключ, нажмите X.")
	p.text(26, 378, 17, muted, "Консоль забудет сохранённый ключ.")
	p.footer(accept, "Повторить вход", "X", "Забыть ключ", back, "Закрыть")
}
