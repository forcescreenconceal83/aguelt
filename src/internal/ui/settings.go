// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image/color"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func (p *Renderer) settingsHeader(security bool) {
	p.logo(19, 13)
	p.text(56, 38, -25, ink, "Настройки")
	p.marketBadge(506, 14, 43, p.key("Esc", "B"))
	p.text(558, 34, 16, ink, "К меню")

	left, right, line := muted, gold, 325
	if security {
		left, right, line = gold, muted, 16
	}
	p.smallLock(74, 76, left, base)
	p.text(96, 83, -20, left, "Безопасность")
	p.speakerIcon(423, 76, right, false)
	p.text(459, 83, -20, right, "Звук")
	p.box(16, 99, 299, 3, edge)
	p.box(325, 99, 299, 3, edge)
	p.box(line, 99, 299, 3, gold)
}

func (p *Renderer) securitySettings(s *app.Security, spinner int) {
	p.settingsHeader(true)
	options := [...]struct{ title, value, hint string }{
		{"Код при запуске", "Задать код →", "Задайте комбинацию из шести нажатий."},
		{"Сменить код", "→", "Для смены кода введите текущую комбинацию."},
		{"Запрашивать после сна", "Выкл.", "Запрашивать код после пробуждения консоли."},
		{"Автоблокировка", "Выкл.", "Блокировать терминал, если вы не нажимаете кнопки."},
	}
	action := "Задать код"
	if s.Enabled {
		options[0].value, options[0].hint = "Вкл.", "Для отключения защиты введите текущий код."
		action = "Отключить"
		if s.Sleep {
			options[2].value = "Вкл."
		}
		if s.IdleMinutes > 0 {
			options[3].value = fmt.Sprintf("%d мин", s.IdleMinutes)
		}
	}
	field := min(max(0, s.Field), len(options)-1)
	if !s.Enabled {
		field = 0
	}
	for i, row := range options {
		y := 118 + i*68
		bg, fg, v := surface, ink, muted
		if row.value == "Вкл." {
			v = chartUp
		}
		if i == field {
			bg, fg, v = focus, gold, gold
		} else if !s.Enabled {
			fg, row.value = muted, "—"
		}
		p.selection(y, 59, i == field)
		p.settingsIcon(i, 46, y+29, fg, bg)
		p.text(73, y+36, -20, fg, row.title)
		p.right(602, y+36, -18, v, row.value)
	}
	if s.Busy || s.Wait > 0 || s.Message != "" {
		p.securityNotice(s, spinner, 418)
	} else {
		p.text(22, 418, 17, muted, options[field].hint)
	}
	keys := []string{p.key("E", "R1"), "Звук", "↑ ↓", "Выбор"}
	if field > 0 {
		action = "Изменить"
	}
	if field >= 2 {
		keys = append(keys, "← →", "Значение")
	}
	p.footer(append(keys, p.key("Enter", "A"), action)...)
}

func (p *Renderer) smallLock(x, y int, fg, bg color.RGBA) {
	p.round(x-7, y-12, 14, 17, 7, fg)
	p.round(x-5, y-10, 10, 14, 5, bg)
	p.round(x-10, y-3, 20, 15, 3, fg)
	p.round(x-8, y-1, 16, 11, 2, bg)
	p.round(x-2, y+1, 4, 4, 2, fg)
	p.box(x-1, y+4, 2, 4, fg)
}

func (p *Renderer) settingsIcon(field, x, y int, fg, bg color.RGBA) {
	switch field {
	case 0:
		p.smallLock(x, y, fg, bg)
	case 1:
		p.round(x-2, y-11, 14, 14, 7, fg)
		p.round(x, y-9, 10, 10, 5, bg)
		p.round(x+5, y-7, 3, 3, 1, fg)
		for i := range 11 {
			p.box(x-i, y+i-1, 3, 3, fg)
		}
		p.box(x-10, y+9, 6, 3, fg)
		p.box(x-6, y+5, 5, 2, fg)
	case 2:
		p.round(x-11, y-11, 22, 22, 11, fg)
		p.round(x-9, y-9, 18, 18, 9, bg)
		p.round(x-3, y-14, 18, 18, 9, fg)
		p.round(x-1, y-16, 18, 18, 9, bg)
	case 3:
		p.round(x-11, y-11, 22, 22, 11, fg)
		p.round(x-9, y-9, 18, 18, 9, bg)
		p.box(x-1, y-6, 2, 7, fg)
		for i := range 5 {
			p.box(x+i, y+i/2-1, 2, 2, fg)
		}
	}
}
