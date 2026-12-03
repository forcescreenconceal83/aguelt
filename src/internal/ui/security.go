// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image/color"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

// Draw from display state alone. No code, session or portfolio data is needed.
func (p *Renderer) security(s *app.Security, spinner int) {
	if s.Screen == app.SecuritySettings {
		p.securitySettings(s, spinner)
		return
	}
	if s.Screen == app.SecurityOffer {
		p.brand(true)
	} else {
		p.logo(23, 16)
		p.text(61, 41, -26, ink, "Finambernic")
		tag := "ЗАЩИТА ВХОДА"
		switch s.Screen {
		case app.SecurityCreate:
			tag = "ШАГ 1 ИЗ 2"
		case app.SecurityRepeat:
			tag = "ШАГ 2 ИЗ 2"
		case app.SecurityLocked, app.SecurityBroken:
			tag = "БЛОКИРОВКА"
		case app.SecurityReset:
			tag = "СБРОС КОДА"
		}
		p.right(614, 39, -15, gold, tag)
	}
	tone := gold
	if s.Screen == app.SecurityBroken || s.Wait > 0 || s.Message != "" && !s.Success {
		tone = chartDown
	}
	p.lockArt(tone)
	switch s.Screen {
	case app.SecurityOffer:
		p.centered(245, -33, ink, "Защитить вход кодом?")
		p.centered(283, 21, muted, "Задайте комбинацию из шести нажатий.")
		p.centered(312, 21, muted, "Она понадобится при каждом запуске.")
		p.button(113, 343, 218, p.key("Enter", "A")+"   Задать код", true)
		p.button(349, 343, 178, p.key("Esc", "B")+"   Позже", false)
		p.footer()
		p.centered(465, 17, muted, "Можно включить позже  ·  Настройки → Безопасность")
	case app.SecurityReset:
		p.centered(245, -32, ink, "Сбросить код?")
		p.centered(283, 20, muted, "Сохранённый вход в Финам будет удалён.")
		p.centered(312, 20, muted, "Для нового входа понадобится ключ.")
		p.button(102, 343, 186, p.key("Esc", "B")+"   Назад", true)
		p.button(306, 343, 232, "Y   Выйти и сбросить", false)
		p.footer()
		p.centered(465, 16, muted, "Сброс кода не отменяет заявки у брокера.")
	case app.SecurityBroken:
		p.centered(246, -30, ink, "Вход заблокирован")
		p.centered(288, 20, muted, "Не удалось прочитать настройки защиты.")
		if s.CanReset {
			p.centered(328, 18, ink, "Можно сбросить код и войти с ключом заново.")
		}
		p.lockFooter(s)
	default:
		p.enterCode(s)
	}
	p.securityNotice(s, spinner, 422)
}

func (p *Renderer) centered(y, size int, c color.RGBA, text string) {
	p.text(320-p.width(size, text)/2, y, size, c, text)
}

func (p *Renderer) enterCode(s *app.Security) {
	title, hint := "Введите код", ""
	switch s.Screen {
	case app.SecurityCreate:
		title, hint = "Придумайте код", "Кнопки можно повторять."
	case app.SecurityRepeat:
		title = "Повторите код"
	case app.SecurityChange:
		title, hint = "Введите текущий код", "Для смены кода"
	case app.SecurityDisable:
		title, hint = "Введите текущий код", "Для отключения защиты"
	}
	p.centered(239, -32, ink, title)
	p.centered(274, 19, muted, "6 нажатий · "+p.key("Стрелки и клавиши", "Крестовина и кнопки")+" A, B, X, Y")
	for i := range 6 {
		x := 125 + 67*i
		bg, dot, r := surface, rgb(0x51525e), 6
		if i < s.Count {
			dot, r = gold, 10
		} else if i == s.Count && s.Wait == 0 && !s.Busy {
			p.round(x-2, 298, 59, 68, 11, gold)
			bg = focus
		}
		p.round(x, 300, 55, 64, 9, bg)
		p.round(x+27-r, 332-r, 2*r, 2*r, r, dot)
	}
	if s.Busy {
		p.footer()
	} else if s.Screen == app.SecurityLocked {
		p.lockFooter(s)
	} else {
		if s.Wait == 0 && s.Message == "" {
			p.centered(404, 18, muted, hint)
		}
		if s.Wait > 0 {
			p.footer(p.key("F1", "Start"), "Отмена")
		} else {
			p.footer(p.key("Backspace", "L1"), "Стереть", p.key("F1", "Start"), "Отмена")
		}
	}
}

func (p *Renderer) lockFooter(s *app.Security) {
	var keys []string
	if s.Screen == app.SecurityLocked && s.Wait == 0 {
		keys = append(keys, p.key("Backspace", "L1"), "Стереть")
	}
	if s.CanReset {
		label := "Забыли код?"
		if s.Screen == app.SecurityBroken {
			label = "Сбросить код"
		}
		keys = append(keys, p.key("F1", "Start"), label)
	} else {
		p.centered(390, 16, muted, "Для сброса уберите файл ключа и перезапустите.")
	}
	p.footer(append(keys, p.key("O", "Select"), "Закрыть")...)
}

func (p *Renderer) securityNotice(s *app.Security, spinner, y int) {
	switch {
	case s.Busy:
		label := "Сохраняем"
		if s.Screen == app.SecurityLocked || s.Screen == app.SecurityChange || s.Screen == app.SecurityDisable {
			label = "Проверяем код"
		}
		p.centered(y, 17, gold, label)
		p.loadingDots(348+p.width(17, label)/2, y-3, spinner, gold)
	case s.Wait > 0:
		p.centered(y, 17, chartDown, fmt.Sprintf("Следующая попытка через %d с", s.Wait))
	case s.Message != "":
		tone := chartDown
		if s.Success {
			tone = chartUp
		}
		p.label(320-min(300, p.width(17, s.Message)/2), y, 17, 600, tone, s.Message)
	}
}

func (p *Renderer) lockArt(c color.RGBA) {
	const y = 138
	for i, h := range []int{20, 34, 24, 39, 27, 38, 29, 19} {
		x := 96 + 43*i
		if i >= 4 {
			x += 147
		}
		top, tint := y-h/2, rgb(0x433425)
		if i%2 == 1 {
			top -= 10
		} else {
			top += 10
		}
		if i >= 2 && i <= 5 {
			tint = rgb(0x735324)
		}
		p.box(x-1, top-13, 2, h+26, tint)
		p.round(x-7, top, 14, h, 3, tint)
	}
	bg := rgb(0x28221d)
	p.round(260, y-60, 120, 120, 60, bg)
	p.round(270, y-50, 100, 100, 50, rgb(0x5c4324))
	p.round(271, y-49, 98, 98, 49, bg)
	p.round(300, y-34, 40, 48, 20, c)
	p.round(306, y-28, 28, 42, 14, bg)
	p.round(293, y-9, 54, 42, 8, c)
	p.round(314, y+1, 12, 12, 6, base)
	p.round(317, y+9, 6, 12, 3, base)
}
