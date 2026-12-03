// free signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func (p *Renderer) navigation(m *app.Model) {
	if m.Sound.Open {
		p.soundMenu(&m.Sound)
		return
	}
	p.logo(19, 15)
	p.text(56, 40, -25, ink, "Меню")
	p.label(149, 38, 16, 102, muted, p.Version)
	if m.Sound.SaveError {
		p.text(248, 37, 15, chartDown, "Звук не сохранён")
	} else if m.Account >= 0 && m.Account < len(m.Accounts) {
		name, _ := accountLabels(m.Accounts[m.Account])
		p.label(255, 37, 17, 175, muted, name)
	}
	p.marketBadge(448, 16, 34, p.key("Q", "L1"))
	p.gear(504, 29)
	p.text(526, 36, -17, ink, "Настройки")
	depth := "Выбрать бумагу"
	if symbol := m.MenuSymbol(); symbol != "" {
		depth = displaySymbol(symbol)
	}
	history := "Сделки и выплаты"
	if m.Page == app.Instrument && m.Selected() != "" {
		history = "По " + displaySymbol(m.Selected())
	}
	items := [...]struct{ title, detail string }{
		app.NavHoldings:   {"Портфель", fmt.Sprintf("Позиций  ·  %d", len(m.Portfolio.Rows))},
		app.NavMarket:     {"Рынок", "Поиск инструментов"},
		app.NavFavorites:  {"Избранное", fmt.Sprintf("В списке  ·  %d", len(m.Market.Favorites))},
		app.NavDepth:      {"Стакан", depth},
		app.NavAnalysis:   {"Аналитика", "Доход и структура"},
		app.NavOrders:     {"Заявки", "Активные и все"},
		app.NavCash:       {"Деньги", "Остатки по валютам"},
		app.NavOperations: {"История", history},
		app.NavAccounts:   {"Счета", "Выбрать счёт"},
	}
	if m.Page == app.Accounts {
		items[app.NavHoldings].detail = "Позиции"
		items[app.NavFavorites].detail = "Мой список"
	}
	for i, it := range items {
		x, y := 16+(i%app.MenuColumns)*206, 61+(i/app.MenuColumns)*125
		key := app.Section(i)
		fg, bg := ink, surface
		if key == m.Menu.Item {
			fg, bg = gold, focus
			p.round(x, y, 196, 115, 11, gold)
		}
		p.round(x+2, y+2, 192, 111, 9, bg)
		p.round(x+76, y+10, 44, 44, 12, base)
		p.menuIcon(key, x+98, y+32)
		p.text(x+98-p.width(-20, it.title)/2, y+77, -20, fg, it.title)
		p.label(x+98-min(88, p.width(16, it.detail)/2), y+99, 16, 176, muted, it.detail)
		if m.Page == app.Accounts && key != app.NavAccounts {
			shade := image.NewUniform(color.RGBA{R: 8, G: 9, B: 12, A: 138})
			draw.Draw(p.img, image.Rect(x+2, y+2, x+194, y+113), shade, image.Point{}, draw.Over)
		}
	}
	if m.Page == app.Accounts {
		p.footer(p.key("Q", "L1"), "Настройки", "X", "Помощь", p.key("Esc", "B"), "К счетам")
		return
	}
	keys := []string{"↑↓ ←→", "Выбор", p.key("Enter", "A"), "Открыть", "X", "Помощь"}
	if m.Page == app.Holdings {
		keys = append(keys, "Y", "Обновить")
	}
	p.footer(append(keys, p.key("Esc", "B"), "Назад")...)
}

func (p *Renderer) gear(x, y int) {
	for _, d := range []image.Point{{0, -10}, {7, -7}, {10, 0}, {7, 7}, {0, 10}, {-7, 7}, {-10, 0}, {-7, -7}} {
		p.round(x+d.X-2, y+d.Y-2, 5, 5, 1, gold)
	}
	p.round(x-9, y-9, 19, 19, 9, gold)
	p.round(x-6, y-6, 13, 13, 6, base)
	p.round(x-3, y-3, 7, 7, 3, gold)
}

// Each glyph is drawn at the console's native scale. The built-in typeface
// does not contain gamepad or finance symbols.
func (p *Renderer) menuIcon(section app.Section, x, y int) {
	frame := func(dx, dy, w, h, r int, c color.RGBA) {
		p.round(x+dx, y+dy, w, h, r, c)
		p.round(x+dx+2, y+dy+2, w-4, h-4, r-2, base)
	}
	switch section {
	case app.NavHoldings:
		frame(-7, -12, 14, 9, 3, gold)
		frame(-15, -7, 30, 20, 4, gold)
		p.box(x-13, y+1, 26, 2, gold)
		p.round(x-3, y, 6, 6, 2, gold)
	case app.NavMarket:
		for i, v := range []struct {
			top, h int
			c      color.RGBA
		}{{1, 9, chartUp}, {-5, 10, chartDown}, {-11, 13, chartUp}} {
			cx := x - 10 + 10*i
			p.box(cx-1, y+v.top-4, 2, v.h+8, v.c)
			p.round(cx-3, y+v.top, 6, v.h, 1, v.c)
		}
	case app.NavFavorites:
		p.marketStar(x, y, true)
	case app.NavDepth:
		for i, w := range []int{14, 23, 29, 21, 12, 25} {
			c := chartDown
			if i > 2 {
				c = chartUp
			}
			p.round(x-14, y-14+i*5, w, 3, 1, c)
		}
	case app.NavAnalysis:
		p.round(x-14, y-14, 28, 28, 14, gold)
		p.box(x-1, y-14, 15, 15, base)
		p.round(x+1, y-15, 14, 14, 7, chartUp)
		p.box(x+1, y-8, 14, 7, chartUp)
		p.box(x+1, y-15, 7, 14, chartUp)
		p.round(x-8, y-8, 16, 16, 8, base)
	case app.NavOrders:
		frame(-12, -14, 24, 29, 4, gold)
		p.round(x-6, y-16, 12, 6, 2, gold)
		for i, w := range []int{13, 13, 8} {
			p.box(x-6, y-5+i*6, w, 2, gold)
		}
	case app.NavCash:
		frame(-15, -10, 30, 21, 4, chartUp)
		p.round(x-5, y-5, 10, 11, 5, chartUp)
		p.box(x-11, y-1, 3, 3, chartUp)
		p.box(x+8, y-1, 3, 3, chartUp)
	case app.NavOperations:
		frame(-15, -15, 30, 30, 15, gold)
		p.round(x-1, y-9, 3, 11, 1, gold)
		for i := range 7 {
			p.box(x+i, y+i/2, 2, 3, gold)
		}
	case app.NavAccounts:
		frame(-7, -14, 14, 14, 7, gold)
		frame(-13, 3, 26, 12, 6, gold)
	}
}
