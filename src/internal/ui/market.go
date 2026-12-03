package ui

import (
	"fmt"
	"image"
	"image/draw"
	"math/big"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"golang.org/x/image/vector"
)

// The embedded fonts do not provide a star. Rasterize both states once,
// winding the inner contour backwards to leave the outline transparent.
func starMask(filled bool) *image.Alpha {
	points := [...]image.Point{{13, 1}, {17, 9}, {25, 10}, {19, 16}, {21, 24}, {13, 20}, {5, 24}, {7, 16}, {1, 10}, {9, 9}}
	z := vector.NewRasterizer(26, 26)
	path := func(reverse bool, scale float32) {
		for i := range points {
			j := i
			if reverse {
				j = len(points) - 1 - i
			}
			x, y := 13+float32(points[j].X-13)*scale, 13+float32(points[j].Y-13)*scale
			if i == 0 {
				z.MoveTo(x, y)
			} else {
				z.LineTo(x, y)
			}
		}
		z.ClosePath()
	}
	path(false, 1)
	if !filled {
		path(true, 0.72)
	}
	dst := image.NewAlpha(image.Rect(0, 0, 26, 26))
	z.Draw(dst, dst.Bounds(), image.Opaque, image.Point{})
	return dst
}

var hollowStar, solidStar = starMask(false), starMask(true)

func (p *Renderer) marketStar(x, y int, filled bool) {
	mask := hollowStar
	if filled {
		mask = solidStar
	}
	draw.DrawMask(p.img, image.Rect(x-13, y-13, x+13, y+13), image.NewUniform(gold), image.Point{}, mask, image.Point{}, draw.Over)
}

func (p *Renderer) marketLock(x, y int) {
	p.round(x-6, y-10, 12, 16, 6, chartDown)
	p.round(x-3, y-7, 6, 12, 3, base)
	p.round(x-8, y-2, 16, 12, 3, chartDown)
	p.round(x-2, y, 4, 4, 2, base)
	p.box(x-1, y+3, 2, 4, base)
}

func (p *Renderer) marketBadge(x, y, width int, key string) {
	p.round(x, y, width, 26, 5, edge)
	p.text(x+(width-p.width(-14, key))/2, y+18, -14, gold, key)
}

func (p *Renderer) marketHeader(m *app.Model) {
	w := &m.Market
	p.logo(19, 13)
	if w.PickDepth {
		p.text(56, 38, -21, ink, "Выбор для стакана")
	} else {
		p.text(56, 38, -24, ink, "Инструменты")
	}
	msg, c := "", muted
	switch {
	case w.Loading || len(w.Results) == 0:
	case m.QuotesRetrying:
		msg, c = "Обновляем цены", gold
	case m.QuotesOffline:
		msg, c = "Цены не обновляются", chartDown
	case m.QuotesPolling:
		msg, c = "Цены · раз в 15 с", gold
	case m.QuotesStreaming:
		msg, c = "Цены обновляются", chartUp
	}
	// Persistent save and refresh failures must not hide the active filter.
	warning := ""
	if w.Error != "" && len(w.Results) > 0 {
		warning = "Каталог не обновлён"
	}
	if w.SaveFailed && w.Notice == "" {
		warning = "Списки не сохранены"
	}
	baseline := 34
	if warning != "" {
		if msg != "" {
			baseline = 23
			p.right(478, 43, 15, chartDown, warning)
		} else {
			msg, c = warning, chartDown
		}
	}
	if msg != "" {
		p.round(458-p.width(15, msg), baseline-10, 9, 9, 4, c)
		p.right(478, baseline, 15, c, msg)
	}
	p.marketBadge(499, 14, 53, p.key("F1", "Start"))
	p.text(560, 33, 15, ink, "Меню")
	p.box(0, 97, 640, 1, edge)
	p.marketBadge(16, 63, 31, p.key("Q", "L1"))
	p.marketBadge(593, 63, 31, p.key("E", "R1"))
	for i, name := range []string{"Рынок", "Избранное", "Недавние"} {
		x, c, size := 51+i*181, muted, 18
		if i == w.Tab {
			p.box(x, 55, 174, 42, surface)
			p.box(x+17, 94, 140, 4, gold)
			c, size = ink, -18
		}
		p.text(x+(174-p.width(size, name))/2, 83, size, c, name)
	}
}

func (p *Renderer) marketFilters(w *app.Browser) {
	if !w.Loading {
		key := p.key("O", "Select")
		width := p.width(-14, key) + 16
		p.marketBadge(535-width, 111, width, key)
		p.text(544, 130, 16, ink, "Обновить")
	}
	switch {
	case w.Notice != "":
		p.label(18, 130, 16, 458, gold, w.Notice)
	case w.Loading:
	case w.Tab == 1:
		p.text(18, 130, 16, muted, "Избранное для этого счёта")
	case w.Tab == 2:
		p.text(18, 130, 16, muted, "Открывали из поиска")
	case w.Catalog != nil || len(w.Results) > 0:
		group := catalog.Groups[max(0, min(w.Group, len(catalog.Groups)-1))]
		width := p.width(-17, group) + 22
		p.marketBadge(16, 111, 30, "←")
		p.round(52, 107, width, 34, 7, gold)
		p.text(63, 130, -17, base, group)
		p.marketBadge(58+width, 111, 30, "→")
		if w.Query != "" {
			p.label(105+width, 130, 17, 356-width, ink, "«"+w.Query+"»")
		} else {
			p.text(105+width, 130, 16, muted, "Тип инструмента")
		}
	}
}

func (p *Renderer) market(m *app.Model) {
	w := &m.Market
	if w.Searching {
		p.marketSearch(m)
		return
	}
	p.marketHeader(m)
	p.marketFilters(w)
	back := "Назад"
	if w.Tab == 0 && w.Query != "" {
		back = "Сбросить"
	}
	if w.Loading || len(w.Results) == 0 {
		p.marketEmpty(m)
		if w.Loading || w.Catalog == nil {
			p.footer(p.key("Esc", "B"), back)
		} else {
			p.footer("X", "Поиск", p.key("Esc", "B"), back)
		}
		return
	}
	index := max(0, min(w.Index, len(w.Results)-1))
	start := max(0, index-app.PageSize+1, min(w.Offset, index, len(w.Results)-app.PageSize))
	p.label(30, 162, 15, 243, muted, fmt.Sprintf("Инструмент   %d / %d", index+1, len(w.Results)))
	p.text(294, 162, 15, muted, "График · 5 мин")
	p.right(608, 162, 15, muted, "Цена / за день")
	for i := start; i < min(len(w.Results), start+app.PageSize); i++ {
		p.marketRow(m, w.Results[i], 171+(i-start)*66, i == index)
	}
	action := "В избранное"
	if w.Starred(w.Results[index].Symbol) {
		action = "Убрать"
	}
	open := "Открыть"
	if w.PickDepth {
		open = "Стакан"
	}
	p.footer("↑ ↓", "Выбор", p.key("Enter", "A"), open, "X", "Поиск", "Y", action, p.key("Esc", "B"), back)
}

func (p *Renderer) marketEmpty(m *app.Model) {
	w := &m.Market
	title, detail := "Нет инструментов", "Выберите другой тип стрелками ← →."
	switch {
	case w.Loading:
		title = "Получаем список инструментов"
	case w.Error != "":
		title, detail = "Каталог недоступен", w.Error
	case w.Tab == 1:
		title, detail = "В избранном пока пусто", "На вкладке «Рынок» выберите бумагу и нажмите Y."
	case w.Tab == 2:
		title, detail = "Пока нет недавних инструментов", "Нажмите X и откройте бумагу из результатов поиска."
	case w.Query != "":
		title, detail = "Ничего не найдено", "Нажмите X, чтобы изменить запрос, или смените тип."
	}
	p.round(16, 156, 608, 273, 12, surface)
	p.label(25, 256, -23, 585, ink, title)
	if w.Loading {
		p.progress(25, 282, 590, m.Spinner)
	} else {
		p.orderHint(294, 17, muted, detail)
	}
}

// Keep venue and ticker together, including listings that share an issuer.
func marketLabels(v domain.Listing) (string, string) {
	ticker, mic := domain.SplitSymbol(v.Symbol)
	if v.Ticker != "" {
		ticker = v.Ticker
	}
	if v.MIC != "" {
		mic = v.MIC
	}
	name := compactIssuer(strings.Join(strings.Fields(v.Name), " "))
	if name == "" || strings.EqualFold(name, ticker) || strings.EqualFold(name, v.Symbol) || strings.EqualFold(name, v.ISIN) {
		return ticker, mic
	}
	if mic != "" && ticker != "" {
		ticker += " · "
	}
	return name, ticker + mic
}

func marketUnit(r portfolio.Row) string {
	kind := strings.ToUpper(strings.TrimSpace(r.Asset.Type))
	if isBond(r) || kind == "BOND" {
		if r.Venue == "MISX" || r.Venue == "" && r.Asset.MIC == "MISX" {
			return "%"
		}
		return ""
	}
	if r.Asset.Future != nil || r.Asset.Option != nil {
		return ""
	}
	switch kind {
	case "EQUITIES", "EQUITY", "STOCK", "SHARE", "FUNDS", "FUND", "ETF", "CURRENCIES":
		if r.Asset.QuoteCurrency != "" {
			return r.Asset.QuoteCurrency
		}
		return r.Currency
	}
	return ""
}

func marketAmount(value *domain.Decimal, unit string, change bool) string {
	s := portfolio.Format(value, 2, 9, change)
	if s == "—" || unit == "" {
		return s
	}
	switch unit {
	case "RUB":
		unit = "₽"
	case "%":
		if change {
			unit = "п. п."
		}
	}
	return s + " " + unit
}

// Quote.Change is last minus daily close in quotation units. Display the
// relative move only when the received fields form a consistent snapshot.
func marketPercent(q domain.Quote) string {
	last, closePrice, change := portfolio.Rational(q.Last), portfolio.Rational(q.Close), portfolio.Rational(q.Change)
	if last == nil || closePrice == nil || closePrice.Sign() <= 0 || change == nil || last.Sub(last, closePrice).Cmp(change) != 0 {
		return ""
	}
	pct := change.Quo(change, closePrice)
	n := domain.Decimal(pct.Mul(pct, big.NewRat(100, 1)).FloatString(2))
	return signed(&n) + "%"
}

func (p *Renderer) marketPrice(r portfolio.Row, y int) {
	unit := marketUnit(r)
	q := r.Quote
	if q.Last == nil {
		if r.Price != nil && !r.FromQuote {
			p.number(608, y+26, -20, 185, true, muted, marketAmount(r.Price, unit, false))
			p.right(608, y+49, 15, muted, "Снимок счёта")
		} else {
			p.right(608, y+37, 19, muted, "—")
		}
		return
	}
	value := marketAmount(q.Last, unit, false)
	if q.Change == nil || unit == "" || value == "—" {
		p.number(608, y+38, -20, 185, true, ink, value)
		return
	}
	p.number(608, y+26, -20, 185, true, ink, value)
	c, right := muted, 608
	change := marketAmount(q.Change, unit, true)
	if strings.HasPrefix(change, "+") {
		c = chartUp
	} else if strings.HasPrefix(change, "−") {
		c = chartDown
	}
	if unit != "%" {
		if pct := marketPercent(q); pct != "" && p.width(16, change)+p.width(16, pct) < 171 {
			p.right(right, y+49, 16, c, pct)
			right -= p.width(16, pct) + 12
		}
	}
	p.number(right, y+49, 16, right-423, true, c, change)
}

func (p *Renderer) marketRow(m *app.Model, v domain.Listing, y int, selected bool) {
	w := &m.Market
	p.selection(y, 62, selected)
	p.marketStar(39, y+30, w.Starred(v.Symbol))
	r := w.Rows[v.Symbol]
	if r.Asset.Type == "" {
		r.Asset.Type = v.Type
	}
	if r.Venue == "" {
		r.Venue = v.MIC
	}
	name, detail := marketLabels(v)
	fg := ink
	if selected {
		fg = gold
	}
	// Only a confirmed account restriction gets a lock. A missing
	// decision is common while scrolling and does not indicate a ban.
	nameWidth := 219
	if order.BuyAccess(r) == order.AccessDenied {
		p.marketLock(270, y+19)
		nameWidth -= 24
	}
	size := -19
	if p.width(size, name) > nameWidth {
		size = -16
	}
	p.label(61, y+26, size, nameWidth, fg, name)
	if !r.Quote.Timestamp.IsZero() {
		stamp := r.Quote.Timestamp.In(chartMSK).Format("15:04")
		if detail == "" {
			detail = stamp
		} else if p.width(14, detail+" · "+stamp) <= 219 {
			detail += " · " + stamp
		}
	}
	size = 15
	if p.width(size, detail) > 219 {
		size = 14
	}
	p.label(61, y+49, size, 219, muted, detail)
	h, ok := m.History[app.Series{Symbol: v.Symbol, Period: "M5"}]
	switch {
	case len(h.Bars) > 0:
		spark(p.img, image.Rect(284, y+8, 416, y+54), h.Bars)
	case !ok && v.Symbol != "" && !m.QuotesOffline:
		p.loadingDots(350, y+34, m.Spinner, gold)
	default:
		p.text(342, y+36, 16, muted, "—")
	}
	p.marketPrice(r, y)
}

func (p *Renderer) marketInput(input string) {
	p.round(16, 56, 608, 55, 10, gold)
	p.round(18, 58, 604, 51, 8, surface)
	chartStroke(p.img, 40, 81, 40, 81, 9.5, muted)
	chartStroke(p.img, 40, 81, 40, 81, 7, surface)
	chartStroke(p.img, 46, 87, 53, 94, 1.5, muted)
	if input == "" {
		p.text(68, 90, 18, muted, "Название, тикер или ISIN")
	} else {
		// Keep the newest character and cursor visible on wide Cyrillic input.
		if p.width(-22, input) > 537 {
			runes := []rune(input)
			for len(runes) > 0 && p.width(-22, "…"+string(runes)) > 537 {
				runes = runes[1:]
			}
			input = "…" + string(runes)
		}
		p.text(65, 91, -22, ink, input)
	}
	p.box(65+p.width(-22, input), 71, 2, 25, gold)
}

func (p *Renderer) marketSearch(m *app.Model) {
	w := &m.Market
	p.logo(19, 13)
	p.text(56, 38, -24, ink, "Поиск инструмента")
	p.right(623, 35, 16, muted, p.key("Можно печатать с клавиатуры", "Крестовина · выбор символа"))
	p.marketInput(w.Input)
	p.marketBadge(16, 128, 34, p.key("F2", "L1"))
	p.marketBadge(330, 128, 34, p.key("F3", "R1"))
	for i, layout := range []string{"EN", "RU", "123"} {
		x := 58 + i*90
		bg, fg := surface, muted
		if w.Layout == i {
			bg, fg = focus, gold
		}
		p.round(x, 125, 83, 32, 7, bg)
		p.text(x+(83-p.width(-17, layout))/2, 147, -17, fg, layout)
	}
	for row, line := range w.Keys() {
		for col, key := range []rune(line) {
			x, y := 16+44*col, 171+51*row
			bg, fg := surface, ink
			if row == w.KeyRow && col == w.KeyCol {
				bg, fg = gold, base
			}
			p.round(x, y, 40, 46, 7, bg)
			if key == ' ' {
				p.box(x+9, y+20, 2, 8, fg)
				p.box(x+29, y+20, 2, 8, fg)
				p.box(x+11, y+26, 18, 2, fg)
			} else {
				label := string(key)
				p.text(x+(40-p.width(-20, label))/2, y+30, -20, fg, label)
			}
		}
	}
	p.text(380, 147, -17, ink, "Результаты")
	p.right(624, 147, 17, gold, fmt.Sprint(len(w.Matches)))
	if len(w.Matches) == 0 {
		p.round(380, 171, 244, 250, 10, surface)
		p.text(395, 264, -17, ink, "Ничего не найдено")
		p.text(395, 298, 16, muted, "Попробуйте тикер или")
		p.text(395, 321, 16, muted, "часть названия.")
	}
	for i, v := range w.Matches[:min(4, len(w.Matches))] {
		y := 171 + i*64
		p.round(380, y, 244, 58, 8, surface)
		name, detail := marketLabels(v)
		width := 220
		if w.Starred(v.Symbol) {
			p.marketStar(600, y+27, true)
			width = 188
		}
		if order.BuyAccess(w.Rows[v.Symbol]) == order.AccessDenied {
			p.marketLock(392+width-10, y+28)
			width -= 24
		}
		p.label(392, y+24, -17, width, ink, name)
		p.label(392, y+46, 14, width, muted, detail)
	}
	p.footer(p.key("Tab", "A"), "Символ", p.key("Backspace", "X"), "Стереть", p.key("Enter", "Y"), "К списку", p.key("Esc", "B"), "Отмена")
}

func (p *Renderer) marketHelp(m *app.Model) {
	p.logo(19, 13)
	p.text(56, 38, -24, ink, "Рынок и поиск")
	p.round(16, 57, 608, 164, 11, surface)
	p.marketStar(40, 84, true)
	p.text(63, 91, -19, gold, "Списки инструментов")
	for i, line := range []string{
		p.key("Q / E", "L1 / R1") + "  ·  Рынок, избранное и недавние.  ← →  ·  Тип на рынке.",
		"↑ ↓  ·  Выбор бумаги.  " + p.key("Enter", "A") + "  ·  Карточка.  Y  ·  В избранное или убрать.",
		"В «Недавних» остаются бумаги, открытые из поиска.",
		p.key("O", "Select") + "  ·  Обновить каталог.  " + p.key("Esc", "B") + "  ·  Сбросить запрос или вернуться.",
	} {
		p.label(30, 121+i*27, 17, 580, ink, line)
	}
	p.text(24, 253, -19, gold, "X  ·  Найти по названию, тикеру или ISIN")
	p.text(24, 281, 17, ink, p.key("Печатайте с клавиатуры или выберите символ стрелками.", "Крестовина выбирает символ. A вводит его. X стирает."))
	p.text(24, 308, 17, ink, p.key("Tab вводит символ. Backspace стирает. F2 / F3 меняют раскладку.", "L1 / R1 меняют раскладку. Y открывает список результатов."))
	p.text(24, 335, 17, ink, p.key("Enter открывает список результатов. Esc отменяет поиск.", "B отменяет поиск. В результатах A открывает карточку."))
	p.box(18, 354, 604, 1, edge)
	p.marketLock(33, 372)
	p.text(52, 378, 16, ink, "Покупка недоступна на этом счёте. Карточку можно открыть.")
	p.text(24, 402, 16, muted, "Время котировки по Москве. Изменение цены от закрытия.")
	p.text(24, 426, 16, muted, "Для облигаций на MISX цена в % от номинала, изменение в п. п.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
