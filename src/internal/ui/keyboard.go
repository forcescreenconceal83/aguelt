// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

// problem must be a local, user-facing message, never a raw backend error.
func (p *Renderer) keyboard(k *app.Keyboard, problem string) {
	p.logo(19, 13)
	p.text(57, 38, -25, ink, "Секретный ключ")
	p.right(620, 36, 17, gold, "api.finam.ru/tokens")

	p.round(18, 59, 604, 53, 9, surface)
	masked := k.Masked()
	p.text(33, 93, -20, ink, masked)
	p.box(35+p.width(-20, masked), 74, 2, 23, gold)
	p.right(606, 92, 16, muted, fmt.Sprintf("Знаков  %d", k.Len()))
	hint := "Введите секретный ключ Финама с учётом регистра."
	tone := muted
	switch {
	case problem != "":
		hint, tone = problem, chartDown
	case k.Full():
		hint, tone = "Достигнута максимальная длина ключа.", chartDown
	case masked == app.KeyPrefix:
		hint = "Начало уже введено. Наберите знаки после " + app.KeyPrefix
	case strings.HasPrefix(masked, app.KeyPrefix):
		hint = "Учитывайте регистр букв. Для входа нажмите " + p.key("F1", "Start") + "."
	}
	p.label(20, 140, 17, 600, tone, hint)

	const cellWidth, cellHeight = 55, 50
	for i, ch := range k.Keys() {
		x, y := 18+i%app.KeyColumns*61, 158+i/app.KeyColumns*56
		bg, fg := surface, ink
		if i == k.Selected() {
			bg, fg = gold, base
		}
		p.round(x, y, cellWidth, cellHeight, 8, bg)
		label := string(ch)
		p.text(x+(cellWidth-p.width(-24, label))/2, y+33, -24, fg, label)
	}

	switchTo := "Символы"
	if k.Symbols() {
		switchTo = "Буквы"
	}
	p.text(20, 412, 17, muted, p.key("Стрелки", "Крестовина")+"  ·  Выбор знака")
	p.right(620, 412, 17, muted, p.key("Q / E", "L1 / R1")+"  ·  "+switchTo)
	p.footer(p.key("Enter", "A"), "Ввод", "X", "Стереть", p.key("R", "Y"), "Регистр", p.key("F1", "Start"), "Войти", p.key("Esc", "B"), "Назад")
}
