// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image/color"

	"github.com/Fooxboy/Finambernic/src/internal/app"
)

func (p *Renderer) speakerIcon(x, y int, c color.RGBA, off bool) {
	p.round(x, y-5, 8, 10, 2, c)
	for i := range 7 {
		p.box(x+6+i, y-4-i, 1, 8+2*i, c)
	}
	if off {
		for i := range 8 {
			p.box(x+16+i, y-4+i, 2, 2, c)
			p.box(x+16+i, y+3-i, 2, 2, c)
		}
		return
	}
	for i, w := range []int{9, 17} {
		p.round(x+16+5*i, y-w/2, 3, w, 1, c)
	}
}

func (p *Renderer) soundMenu(s *app.SoundMenu) {
	p.settingsHeader(false)
	v := s.Settings
	p.selection(112, 50, s.Field == app.SoundVolume)
	off := s.Unavailable || v.Volume == 0 || !(v.Interface || v.Trading || v.System || v.Startup)
	tint := gold
	if off {
		tint = muted
	}
	p.speakerIcon(34, 137, tint, off)
	p.text(74, 144, -20, ink, "Громкость")
	for i := range 10 {
		c := edge
		if i*10 < v.Volume {
			c = gold
		}
		p.round(218+i*30, 129, 25, 16, 4, c)
	}
	p.right(602, 145, -22, ink, fmt.Sprintf("%d %%", v.Volume))

	hint, tone := "Громкость меняется только в Finambernic.", muted
	valueKey, action := "Громкость", "Прослушать"
	for i, row := range []struct {
		field app.SoundField
		title string
		on    bool
		hint  string
	}{
		{app.SoundInterface, "Звуки интерфейса", v.Interface, "Навигация, избранное и ввод с клавиатуры."},
		{app.SoundTrading, "Заявки и сделки", v.Trading, "Подтверждение заявки, приём, исполнение, отказ и отмена."},
		{app.SoundSystem, "Системные уведомления", v.System, "Вход, ошибки, потеря и восстановление связи."},
		{app.SoundStartup, "Запуск приложения", v.Startup, "Сигнал при открытии Finambernic."},
	} {
		y := 168 + i*48
		if s.Field == row.field {
			valueKey, action, hint = "Выкл. / Вкл.", "Переключить", row.hint
		}
		p.selection(y, 42, s.Field == row.field)
		p.text(34, y+28, -19, ink, row.title)
		status, track, knob, offset := "Выкл.", edge, muted, 3
		if row.on {
			status, track, knob, offset = "Вкл.", gold, base, 27
		}
		p.right(541, y+27, 17, ink, status)
		p.round(553, y+8, 50, 26, 13, track)
		p.round(553+offset, y+11, 20, 20, 10, knob)
	}

	p.selection(360, 43, s.Field == app.SoundPreview)
	p.text(34, 388, -19, ink, "Пример")
	p.marketBadge(255, 368, 35, "←")
	p.marketBadge(568, 368, 35, "→")
	label := s.PreviewLabel()
	fg := gold
	if !s.CanPreview() {
		fg = muted
	}
	p.text(429-p.width(-18, label)/2, 388, -18, fg, label)

	if s.Field == app.SoundPreview {
		valueKey, hint = "Пример", "Прослушивание не создаёт заявок."
	}
	previewBlocked := (s.Field == app.SoundPreview || s.Field == app.SoundVolume) && !s.CanPreview()
	switch {
	case s.SaveError:
		hint, tone = "Не удалось сохранить настройки. Повторим при выходе.", chartDown
	case s.Unavailable:
		hint, tone = "Аудиоустройство недоступно.", chartDown
	case v.Volume == 0:
		hint, tone = "Громкость на нуле. Все звуки отключены.", gold
	case previewBlocked:
		hint, tone = "Для этого примера отключена категория звука.", gold
	}
	p.label(22, 425, 16, 596, tone, hint)
	keys := []string{p.key("Q", "L1"), "Безопасность", "↑ ↓", "Выбор", "← →", valueKey}
	if !previewBlocked {
		keys = append(keys, p.key("Enter", "A"), action)
	}
	p.footer(keys...)
}
