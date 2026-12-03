package ui

import (
	"fmt"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/skip2/go-qrcode"
)

func (p *Renderer) deviceLogin(m *app.Model) {
	switch {
	case m.Restoring:
		p.resumeLogin(m)
	case m.Busy:
		p.brand(false)
		p.text(25, 175, -30, ink, "Входим в Финам")
		p.text(26, 220, 20, muted, "Проверяем ключ и доступ к счетам…")
		p.progress(26, 269, 488, m.Spinner)
		p.footer(p.key("Esc", "B"), "Отменить вход")
	case m.Page == app.EnterKey:
		p.keyboard(&m.Keyboard, m.Error)
	case m.Page == app.PairPhone:
		p.phoneLogin(m.Pair)
	case m.Help:
		p.tokenHelp()
	default:
		p.loginMethods(m)
	}
}

func (p *Renderer) loginMethods(m *app.Model) {
	p.brand(false)
	p.text(23, 105, -30, ink, "Подключить Финам")
	p.text(24, 138, 18, muted, "Подойдёт ключ с правом просмотра или с полным доступом.")
	for i, item := range [][2]string{
		{"Ввести токен вручную", "Экранная клавиатура и крестовина"},
		{"Подключить с телефона", "QR-код · телефон и консоль в одной сети Wi-Fi"},
	} {
		y := 166 + i*99
		active := m.PhoneSelected == (i == 1)
		p.selection(y, 89, active)
		c := ink
		if active {
			c = gold
		}
		if i == 0 {
			p.round(34, y+29, 45, 33, 5, c)
			p.round(36, y+31, 41, 29, 3, base)
			for j := range 10 {
				p.box(40+j%5*7, y+35+j/5*7, 5, 4, c)
			}
			p.box(46, y+51, 21, 4, c)
		} else {
			for j := range 3 {
				x, top := 36+j%2*22, y+25+j/2*22
				p.box(x, top, 17, 17, c)
				p.box(x+3, top+3, 11, 11, base)
				p.box(x+6, top+6, 5, 5, c)
			}
			p.box(58, y+47, 5, 11, c)
			p.box(65, y+47, 10, 5, c)
			p.box(66, y+55, 4, 9, c)
			p.box(71, y+60, 4, 4, c)
		}
		p.text(97, y+37, -22, c, item[0])
		p.text(97, y+66, 17, muted, item[1])
		if active {
			p.right(602, y+52, -22, gold, "→")
		}
	}
	note, c := "Полный доступ позволяет отправлять и снимать заявки.", muted
	if m.Error != "" {
		note, c = m.Error, chartDown
	}
	p.label(23, 389, 17, 598, c, note)
	p.text(23, 417, 16, muted, "Перед входом отключите SSH с заводским паролем.")
	p.footer("↑ ↓", "Выбор", p.key("Enter", "A"), "Открыть", p.key("F1", "Start"), "Где взять ключ", p.key("Esc", "B"), "Выход")
}

func (p *Renderer) tokenHelp() {
	p.logo(19, 13)
	p.text(58, 38, -24, ink, "Где взять ключ")
	p.text(23, 105, -23, gold, "api.finam.ru/tokens/")
	p.text(23, 151, 18, ink, "Если ключа ещё нет, откройте")
	p.text(23, 184, 18, ink, "«Токены» и выберите счета.")
	p.text(23, 217, 18, ink, "Создайте и сохраните ключ.")
	p.text(23, 260, 17, muted, "Финам покажет его только один раз.")
	p.text(23, 286, 17, muted, "Для входа нужен ключ tapi_sk_…")
	if qr, err := qrcode.New("https://api.finam.ru/tokens/", qrcode.Medium); err == nil {
		p.qr(385, 78, 228, qr.Bitmap())
	}
	p.text(23, 355, 17, ink, "Перед входом отключите SSH с заводским паролем.")
	p.text(23, 384, 17, muted, "Ключ с экрана входа не записывается на карту памяти.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("Enter", "A"), "Выбрать способ входа")
}

// Draw whole modules without interpolation and retain the QR quiet zone.
func (p *Renderer) qr(x, y, size int, data [][]bool) {
	if len(data) == 0 || len(data) > size {
		return
	}
	cell := size / len(data)
	offset := (size - cell*len(data)) / 2
	p.round(x, y, size, size, 9, rgb(0xffffff))
	for j, row := range data {
		for i, black := range row {
			if black {
				p.box(x+offset+i*cell, y+offset+j*cell, cell, cell, rgb(0x000000))
			}
		}
	}
}

func (p *Renderer) fingerprint(s string) {
	if len(s) != 64 {
		return
	}
	p.text(24, 313, 16, muted, "SHA-256 сертификата консоли")
	p.round(20, 325, 600, 92, 9, surface)
	for i := range 2 {
		var groups []string
		for j := range 8 {
			k := 32*i + 4*j
			groups = append(groups, s[k:k+4])
		}
		line := strings.Join(groups, "  ")
		p.text((640-p.width(-18, line))/2, 360+i*34, -18, ink, line)
	}
}

func (p *Renderer) phoneLogin(v app.Pairing) {
	p.logo(19, 12)
	p.text(57, 37, -24, ink, "Вход с телефона")
	p.right(616, 36, -18, gold, fmt.Sprintf("Осталось %d:%02d", v.Seconds/60, v.Seconds%60))
	back := p.key("Esc", "B")
	switch v.Step {
	case app.ScanQR:
		p.qr(19, 59, 228, v.Matrix)
		p.text(267, 92, -21, gold, "Сканируйте QR-код")
		for i, line := range []string{"Подключитесь к той же сети Wi-Fi.", "Сверьте отпечаток в сведениях", "о сертификате браузера.", "Если проверить его нельзя,", "нажмите X для ручного ввода."} {
			p.text(267, 130+i*32, 17, ink, line)
		}
		p.fingerprint(v.Fingerprint)
	case app.VerifyPhone:
		p.text(23, 98, -26, ink, "Проверьте телефон")
		p.round(23, 118, 260, 72, 8, focus)
		p.text(40, 167, -37, gold, strings.Join(strings.Split(v.Code, ""), " "))
		p.text(303, 148, 18, ink, "Сравните этот код")
		p.text(303, 174, 18, ink, "с кодом на телефоне.")
		p.text(24, 232, 18, muted, "Сверьте SHA-256 в сертификате браузера.")
		p.text(24, 261, 18, muted, "Подтвердите, только если совпали и код, и отпечаток.")
		p.fingerprint(v.Fingerprint)
		p.footer(p.key("Enter", "A"), "Всё совпало", "X", "Ввести вручную", back, "Отмена")
		return
	case app.SendKey:
		p.text(23, 127, -28, ink, "Ждём ключ с телефона")
		p.text(24, 176, 19, muted, "Скопируйте секретный ключ Финама целиком.")
		p.text(24, 212, 19, muted, "Вставьте его на странице подключения.")
		p.text(24, 248, 19, muted, "Нажмите «Передать на консоль» на телефоне.")
		p.text(24, 339, 18, gold, "После получения ключа соединение закроется.")
	}
	p.footer("X", "Ввести вручную", back, "Отмена")
}
