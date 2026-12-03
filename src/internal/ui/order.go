// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Keep the full tick precision on the ticket, including sub-kopeck quotes.
func orderAmount(value *domain.Decimal, currency string) string {
	if value == nil {
		return "—"
	}
	if strings.ContainsAny(string(*value), "eE") {
		value = portfolio.ExactDecimal(portfolio.Rational(value))
		if value == nil {
			return "—"
		}
	}
	_, fraction, _ := strings.Cut(string(*value), ".")
	s := portfolio.Format(value, 2, max(2, len(fraction)), false)
	if s == "—" || currency == "" {
		return s
	}
	if currency == "RUB" {
		currency = "₽"
	}
	return s + " " + currency
}

func orderCount(n int64, unit string) string {
	d := domain.Decimal(strconv.FormatInt(n, 10))
	return portfolio.Format(&d, 0, 0, false) + " " + unit
}

func orderLots(n int64) string {
	unit := "лотов"
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			unit = "лот"
		case 2, 3, 4:
			unit = "лота"
		}
	}
	return orderCount(n, unit)
}

func orderType(k order.Kind) string {
	switch k {
	case order.Limit:
		return "Лимитная"
	case order.Market:
		return "Рыночная"
	case order.Stop:
		return "Стоп"
	case order.StopLimit:
		return "Стоп-лимит"
	case order.MultiLeg:
		return "Стратегия"
	case order.Protection:
		return "Защита"
	}
	return "—"
}

func orderTrigger(c order.Condition) string {
	switch c {
	case order.LastUp:
		return "↑ Снизу"
	case order.LastDown:
		return "↓ Сверху"
	}
	return "—"
}

func orderSide(s order.Side) (name, arrow string, accent, bg color.RGBA) {
	switch s {
	case order.Buy:
		return "Покупка", "↑", chartUp, rgb(0x102a25)
	case order.Sell:
		return "Продажа", "↓", chartDown, rgb(0x341e25)
	}
	return "Заявка", "·", ink, surface
}

func (p *Renderer) orderTicket(m *app.Model) {
	t := &m.Ticket
	back, accept := p.key("Esc", "B"), p.key("Enter", "A")
	accent := p.orderHeader(m)
	switch t.Stage {
	case app.LoadingOrder, app.CheckingOrder:
		msg := "Готовим форму заявки"
		if t.Stage == app.CheckingOrder {
			msg = "Проверяем условия"
		}
		p.text(24, 218, -28, ink, msg)
		p.progress(24, 246, 592, m.Spinner)
		p.text(24, 289, 18, muted, "Уточняем права ключа и данные по инструменту…")
		p.footer(back, "Назад")
		return
	case app.OrderBlocked:
		p.text(24, 194, -28, ink, "Заявка недоступна")
		p.orderHint(239, 20, chartDown, t.Message)
		p.text(24, 370, 17, muted, "Можно повторить проверку или вернуться к графику.")
		p.footer("X", "Повторить", back, "Назад")
		return
	}
	e, err := t.Preview()
	switch t.Stage {
	case app.ReviewOrder:
		p.orderReview(m, e, accent)
		return
	case app.EditDigits:
		p.orderDigits(t, e)
		p.footer("← →", "Разряд", "↑ ↓", "Цифра", accept, "Применить", back, "Отмена")
	default:
		p.orderFields(t, e)
		move, action := "Шаг", "Цифры"
		if t.CheckCondition {
			move, action = "Выбор", "Сменить"
		} else if t.CheckMargin {
			move, action = "Выкл/вкл", "Смена"
		}
		const next = "Далее →"
		if t.CheckMargin && t.MarginCash == nil {
			p.footer("↑ ↓", "Поле", accept, "Почему недоступно", "X", next, back, "Назад")
		} else {
			p.footer("↑ ↓", "Поле", "← →", move, accept, action, "X", next, back, "Назад")
		}
	}

	label, note := "Сумма по лимиту", "Лимит покупки задаёт максимальную цену за штуку."
	if t.Draft.Side == order.Sell {
		note = "Лимит продажи задаёт минимальную цену за штуку."
	}
	total := orderAmount(&e.Total, t.Row.Asset.QuoteCurrency)
	switch t.Draft.Kind {
	case order.Market:
		label, note = "Оценка по рынку", "Цена исполнения может отличаться от текущей котировки."
		total = "≈ " + total
	case order.Stop:
		label, note = "По цене стопа", "При срабатывании будет выставлена рыночная заявка."
		total = "≈ " + total
	case order.StopLimit:
		note = "После активации лимитная заявка может не исполниться."
	}
	if err != nil {
		total, accent = "—", muted
	}
	if t.Draft.Side == order.Buy {
		p.buyEstimate(t, label, total, accent)
		if t.CheckMargin {
			note = "Максимум рассчитан по своим средствам без комиссии."
			if t.UseMargin {
				note = "Максимум зависит от обеспечения и ставки риска по бумаге."
			}
		}
	} else {
		p.round(16, 317, 608, 62, 10, surface)
		p.text(33, 343, -18, ink, label)
		p.text(33, 365, 15, muted, "На день · без комиссии")
		p.number(605, 358, -28, 382, true, accent, total)
	}
	c := muted
	switch {
	case t.Message != "":
		note, c = t.Message, chartDown
	case err != nil:
		note, c = err.Error(), chartDown
	default:
		if warning := t.Warning(); warning != "" {
			note, c = warning, gold
		}
	}
	p.orderHint(403, 16, c, note)
	// A fresh local check does not imply a fresh quote at the exchange.
	q := t.Row.Quote
	stamp := q.Timestamp
	if t.Draft.Kind == order.Market {
		if t.Draft.Side == order.Buy && !q.AskTime.IsZero() {
			stamp = q.AskTime
		}
		if t.Draft.Side == order.Sell && !q.BidTime.IsZero() {
			stamp = q.BidTime
		}
	}
	if p.width(16, note) <= 592 {
		if !stamp.IsZero() {
			p.text(24, 425, 15, muted, "Котировка "+stamp.In(chartMSK).Format("02.01 15:04:05 МСК"))
		}
		if t.Draft.Side == order.Buy {
			p.right(616, 425, 15, muted, "Срок до конца дня")
		}
	}
}

func buyCapacity(t *app.Ticket) (maximum, funds string) {
	maximum = "Макс. —"
	if n, ok := t.MaxLots(); ok {
		maximum = "Макс. ≈ " + orderLots(n)
	}
	label, amount := "Свои средства", t.Cash
	if t.UseMargin {
		label, amount = "Под обеспечение", t.MarginCash
	}
	return maximum, label + "  " + orderAmount(amount, t.Row.Asset.QuoteCurrency)
}

func borrowEstimate(t *app.Ticket) string {
	amount := t.Borrowed()
	if amount == nil {
		return "Нет оценки займа"
	}
	return "Заём ≈ " + orderAmount(amount, t.Row.Asset.QuoteCurrency)
}

func (p *Renderer) buyEstimate(t *app.Ticket, label, total string, accent color.RGBA) {
	maximum, funds := buyCapacity(t)
	p.round(16, 322, 608, 62, 10, surface)
	p.text(32, 347, -17, ink, label)
	p.text(44+p.width(-17, label), 347, 15, muted, "без комиссии")
	p.number(605, 347, -23, 308, true, accent, total)
	p.number(32, 373, -16, 241, false, ink, maximum)
	p.number(605, 373, 16, 320, true, muted, funds)
}

func marginMode(t *app.Ticket) string {
	switch {
	case t.UseMargin:
		return "Вкл."
	case t.MarginCash == nil && t.Stage != app.ReviewOrder:
		return "Недоступны"
	default:
		return "Выкл."
	}
}

func (p *Renderer) marginField(t *app.Ticket, y, h int) {
	p.selection(y, h, t.CheckMargin)
	cy := y + h/2
	title, status, track := ink, muted, rgb(0x51566a)
	if t.CheckMargin {
		title = gold
	}
	x := 570
	if t.UseMargin {
		x, track, status = 594, gold, gold
	} else if t.MarginCash == nil {
		track = edge
	}
	p.text(33, cy+6, -17, title, "Заёмные средства")
	if t.UseMargin {
		p.number(225, cy+6, 16, 255, false, ink, borrowEstimate(t))
	}
	p.right(548, cy+6, -16, status, marginMode(t))
	p.round(560, cy-10, 44, 20, 10, track)
	p.round(x-7, cy-7, 14, 14, 7, ink)
}

// Wrap a local validation message before resorting to truncation.
func (p *Renderer) orderHint(y, size int, c color.RGBA, message string) {
	words := strings.Fields(message)
	for i := 1; i < len(words); i++ {
		if p.width(size, strings.Join(words[:i+1], " ")) > 592 {
			p.label(24, y, size, 592, c, strings.Join(words[:i], " "))
			p.label(24, y+size+5, size, 592, c, strings.Join(words[i:], " "))
			return
		}
	}
	p.label(24, y, size, 592, c, message)
}

func displaySymbol(s string) string {
	ticker, venue := domain.SplitSymbol(s)
	if venue == "" {
		return ticker
	}
	return ticker + " · " + venue
}

func (p *Renderer) orderHeader(m *app.Model) color.RGBA {
	t := &m.Ticket
	heading, arrow, accent, bg := orderSide(t.Draft.Side)
	p.box(0, 0, 640, 111, bg)
	p.round(20, 13, 27, 27, 7, accent)
	p.text(33-p.width(-20, arrow)/2, 33, -20, bg, arrow)
	p.text(56, 35, -24, accent, heading)
	symbol := displaySymbol(t.Draft.Symbol)
	p.number(186, 34, -20, 187, false, ink, symbol)
	p.orderAccount(m)
	p.box(20, 50, 600, 1, edge)
	q := t.Row.Quote
	currency := priceUnit(t.Row, t.Row.Asset.QuoteCurrency)
	quote := func(v *domain.Decimal) string {
		if v == nil || v.IsZero() {
			return "—"
		}
		return orderAmount(v, currency)
	}
	for i, col := range []struct {
		name, value string
		color       color.RGBA
	}{
		{"Последняя", quote(q.Last), ink},
		{"Спрос", quote(q.Bid), chartUp},
		{"Предложение", quote(q.Ask), chartDown},
		{"Позиция", volume(t.Row), ink},
	} {
		x := 21 + i*153
		p.text(x, 72, 15, muted, col.name)
		p.number(x, 97, -19, 144, false, col.color, col.value)
	}
	return accent
}

func (p *Renderer) orderAccount(m *app.Model) {
	if m.Account < 0 || m.Account >= len(m.Accounts) {
		return
	}
	name, number := accountLabels(m.Accounts[m.Account])
	if number == "" {
		p.number(620, 33, -17, 240, true, ink, name)
	} else {
		p.label(max(380, 620-p.width(-16, name)), 21, -16, 240, ink, name)
		p.number(620, 41, 15, 240, true, muted, number)
	}
}

func (p *Renderer) orderFields(t *app.Ticket, e order.Estimate) {
	d := t.Draft
	for i, kind := range []order.Kind{order.Limit, order.Market, order.Stop, order.StopLimit} {
		x, bg, fg := 60+i*131, surface, muted
		if d.Kind == kind {
			bg, fg = gold, base
		}
		name := orderType(kind)
		p.round(x, 121, 125, 36, 8, bg)
		p.text(x+(125-p.width(-17, name))/2, 145, -17, fg, name)
	}
	for i, key := range []string{p.key("Q", "L1"), p.key("E", "R1")} {
		x := 17 + i*570
		p.round(x, 125, 36, 27, 6, edge)
		p.text(x+(36-p.width(-15, key))/2, 144, -15, gold, key)
	}
	y, h, gap := 169, 65, 9
	if d.Kind.HasStop() {
		y, h, gap = 164, 45, 5
		if d.Kind.HasLimit() {
			h, gap = 34, 3
		}
	}
	// Buy forms reserve a focusable row for the borrowing limit. Even the
	// five-field stop-limit stays visible above the shared estimate.
	if d.Side == order.Buy {
		y, h, gap = 164, 48, 4
		switch d.Kind {
		case order.Stop:
			h = 35
		case order.StopLimit:
			h, gap = 28, 3
		}
	}
	field := func(title, caption, value string, focused bool) {
		p.selection(y, h, focused)
		fg := ink
		cy := y + h/2 + 7
		x, size := 319, -23
		text := strings.Replace(value, "₽", "Р", 1)
		if h < 60 {
			// Give long, exact prices room before shrinking their step caption.
			x, size = max(319, min(365, 575-23-p.width(-13, text))), -19
		}
		if focused {
			fg = gold
			left, right := "−", "+"
			if t.CheckCondition {
				left, right = "←", "→"
			}
			p.text(x, cy, -20, gold, left)
			p.text(586, cy, -20, gold, right)
		}
		if h < 60 {
			p.text(33, cy-1, -17, fg, title)
			p.number(x-15, cy-1, 15, x-220, true, muted, caption)
		} else {
			p.text(33, y+27, -18, fg, title)
			p.number(33, y+49, 16, 269, false, muted, caption)
		}
		w := min(575-x-23, p.width(size, text))
		p.number((x+23+575-w)/2, cy, size, w, false, ink, value)
		y += h + gap
	}
	size := orderCount(t.Row.Params.TradeLotSize, "шт.") + " в лоте"
	if e.Units > 0 {
		if d.Kind.HasStop() || d.Side == order.Buy {
			size = orderCount(e.Units, "шт.")
		} else {
			size = orderCount(e.Units, "шт.") + "  ·  " + size
		}
	}
	field("Количество", size, orderLots(d.Lots), !t.CheckPrice && !t.CheckStop && !t.CheckCondition && !t.CheckMargin)
	currency := t.Row.Asset.QuoteCurrency
	if d.Kind.HasStop() {
		step, _ := order.Step(t.Row, d.StopPrice)
		field("Условие", "Последняя цена", orderTrigger(d.Condition), t.CheckCondition)
		field("Цена активации", "Шаг "+orderAmount(&step, currency), orderAmount(&d.StopPrice, currency), t.CheckStop)
	}
	if d.Kind.HasLimit() {
		step, _ := order.Step(t.Row, d.LimitPrice)
		field("Лимит за штуку", "Шаг "+orderAmount(&step, currency), orderAmount(&d.LimitPrice, currency), t.CheckPrice)
	} else if d.Kind == order.Market {
		side := "Лучшее предложение"
		if d.Side == order.Sell {
			side = "Лучший спрос"
		}
		field("Ориентир за штуку", side, orderAmount(&e.Price, currency), false)
	}
	if d.Side == order.Buy {
		p.marginField(t, y, h)
	}
}

func (p *Renderer) orderDigits(t *app.Ticket, e order.Estimate) {
	p.round(16, 125, 608, 182, 10, surface)
	title := "Количество лотов"
	caption := orderCount(t.Row.Params.TradeLotSize, "шт.") + " в лоте"
	if t.CheckPrice || t.CheckStop {
		title = "Лимит за штуку"
		if t.CheckStop {
			title = "Цена активации"
		}
		step := t.Step()
		caption = "Шаг " + orderAmount(&step, t.Row.Asset.QuoteCurrency)
	}
	p.text(32, 159, -21, ink, title)
	p.number(605, 158, 17, 290, true, muted, caption)
	text, cursor := t.Digits.Text()
	width := min(42, 572/len(text))
	x := (640 - len(text)*width) / 2
	leading := true
	for i, digit := range text {
		fg, bg := ink, edge
		if digit != '0' || i+1 == len(text) || text[i+1] == ',' {
			leading = false
		}
		if leading {
			fg = muted
		}
		if i == cursor {
			fg, bg = base, gold
		}
		if digit != ',' {
			p.round(x+1, 182, width-3, 54, 6, bg)
		}
		p.text(x+(width-p.width(-27, string(digit)))/2, 219, -27, fg, string(digit))
		x += width
	}
	y := 278
	if t.Draft.Side == order.Buy && t.UseMargin {
		y = 264
		p.number(605, 292, -16, 572, true, gold, borrowEstimate(t))
	}
	p.text(33, y, 16, muted, p.key("Q / E", "L1 / R1")+"  ·  На три разряда")
	if e.Units > 0 {
		p.number(605, y, -18, 295, true, ink, orderCount(e.Units, "шт."))
	}
}

func (p *Renderer) orderReview(m *app.Model, e order.Estimate, accent color.RGBA) {
	t := &m.Ticket
	d, currency := t.Draft, t.Row.Asset.QuoteCurrency
	p.text(21, 140, -20, gold, "Подтвердите заявку")
	if !t.CheckedAt.IsZero() {
		p.right(618, 140, 16, muted, "Проверка "+t.CheckedAt.In(chartMSK).Format("15:04:05 МСК"))
	}
	amount := orderAmount(&e.Total, currency)
	pairs := [][2]string{
		{"Тип и срок", orderType(d.Kind) + "  ·  До конца дня"},
		{"Количество", orderLots(d.Lots) + "  ·  " + orderCount(e.Units, "шт.")},
	}
	if d.Kind.HasStop() {
		pairs = append(pairs, [2]string{"Активация", orderTrigger(d.Condition) + "  ·  " + orderAmount(&d.StopPrice, currency)})
	}
	note := "Проверьте счёт, количество и цену."
	if d.Kind.HasLimit() {
		title := "Максимум за штуку"
		if d.Side == order.Sell {
			title = "Минимум за штуку"
		}
		pairs = append(pairs, [2]string{title, orderAmount(&d.LimitPrice, currency)})
		if d.Kind.HasStop() {
			note = "После активации лимитная заявка может не исполниться."
		}
	} else {
		if d.Kind == order.Market {
			pairs = append(pairs, [2]string{"Ориентир за штуку", orderAmount(&e.Price, currency)})
		} else {
			pairs = append(pairs, [2]string{"После активации", "По рынку"})
		}
		amount = "≈ " + amount
		note = "Цена исполнения может отличаться от расчётной."
	}
	if d.Side == order.Buy {
		pairs = append(pairs, [2]string{"Заёмные средства", marginMode(t) + "  ·  " + borrowEstimate(t)})
	}
	pairs = append(pairs, [2]string{"Сумма без комиссии", amount})
	p.round(16, 151, 608, 159, 10, surface)
	h := 159 / len(pairs)
	for i, pair := range pairs {
		y := 151 + i*h
		if i > 0 {
			p.box(33, y, 572, 1, edge)
		}
		fg := ink
		if i == len(pairs)-1 {
			fg = accent
		} else if i == len(pairs)-2 && t.UseMargin && d.Side == order.Buy {
			fg = gold
		}
		p.text(33, y+h/2+7, 17, muted, pair[0])
		p.number(605, y+h/2+7, -18, 369, true, fg, pair[1])
	}
	if t.Message != "" {
		note = t.Message
	} else if warning := t.Warning(); warning != "" {
		note = warning
	}
	if d.Side == order.Buy {
		risk := "Даже при «Выкл.» из-за цены или комиссии возможен заём."
		if t.UseMargin {
			risk = "Размер займа может измениться из-за цены и комиссии."
		}
		p.label(24, 332, 16, 592, gold, note)
		p.text(24, 354, 16, muted, risk)
	} else {
		p.orderHint(334, 16, gold, note)
	}
	p.orderConfirm(m.Hold, "Править", "Отправить", accent)
}

// The controller alone advances the hold. Rendering a frame never sends a command.
func (p *Renderer) orderConfirm(hold app.Hold, back, action string, accent color.RGBA) {
	p.button(16, 368, 236, back, !hold.Armed)
	accept := p.key("Enter", "A")
	hint := "Удерживайте " + accept + " 1 с"
	bg, fg, sub := edge, ink, muted
	if hold.Armed {
		bg, fg, sub = gold, base, base
	}
	p.round(264, 368, 360, 49, 10, bg)
	p.text(264+(360-p.width(-19, action))/2, 389, -19, fg, action)
	p.text(264+(360-p.width(15, hint))/2, 409, 15, sub, hint)
	if !hold.Armed {
		p.footer("← →", "Выбор", accept, back, p.key("Esc", "B"), "Назад")
		return
	}
	p.round(268, 422, 352, 7, 3, edge)
	if w := min(100, hold.Progress) * 352 / 100; w > 0 {
		p.round(268, 422, w, 7, min(3, w/2), accent)
	}
	p.footer("← →", "Выбор", accept, "Удерживать 1 с", p.key("Esc", "B"), "Назад")
}
