// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"math/big"
	"strconv"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

const depthLevels = 4

// Each side has its own viewport. Moving away from the spread on one side
// keeps the best prices on the opposite side visible.
func depthWindow(rows []domain.DepthLevel, rank int) ([]domain.DepthLevel, int) {
	first := max(0, min(len(rows), max(0, rank))-depthLevels)
	return rows[first:min(first+depthLevels, len(rows))], first
}

// Relative spread is measured against the midpoint of the best bid and ask.
// The viewport and cursor must never change this calculation.
func depthSpread(data domain.Depth, unit string) (string, string) {
	if len(data.Asks) == 0 || len(data.Bids) == 0 {
		return "—", ""
	}
	ask, bid := portfolio.Rational(&data.Asks[0].Price), portfolio.Rational(&data.Bids[0].Price)
	if ask == nil || bid == nil || ask.Cmp(bid) < 0 {
		return "—", ""
	}
	gap := new(big.Rat).Sub(ask, bid)
	if unit == "%" {
		unit = "п. п."
	}
	absolute := orderAmount(portfolio.ExactDecimal(gap), unit)
	if bid.Sign() <= 0 {
		return absolute, ""
	}
	ratio := gap.Mul(gap, big.NewRat(200, 1))
	ratio.Quo(ratio, ask.Add(ask, bid))
	pct := domain.Decimal(ratio.FloatString(4))
	if ratio.Sign() > 0 && pct.IsZero() {
		return absolute, "<0,0001 %"
	}
	return absolute, portfolio.Format(&pct, 2, 4, false) + " %"
}

type depthPrice struct {
	side  order.Side
	price string
}

// The order feed and market feed may encode the same tick with different
// trailing zeros. Never round either price to match a displayed label.
func depthOwn(d *app.Depth) map[depthPrice]int {
	if !d.OwnKnown || len(d.Own) == 0 {
		return nil
	}
	counts := make(map[depthPrice]int)
	for _, s := range d.Own {
		if s.Symbol != d.Data.Symbol || s.Uncertain || s.Kind != order.Limit || s.Status.Final() {
			continue
		}
		if price := portfolio.Rational(&s.LimitPrice); price != nil {
			counts[depthPrice{s.Side, price.RatString()}]++
		}
	}
	return counts
}

func (p *Renderer) depth(m *app.Model) {
	d := &m.Depth
	symbol := m.Selected()
	ready := !d.Updated.IsZero() && symbol != "" && d.Data.Symbol == symbol
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "Стакан")
	p.label(155, 34, -19, 232, muted, displaySymbol(symbol))
	status, c := "Загрузка", gold
	switch {
	case d.Problem != "":
		status, c = "Нет данных", chartDown
	case ready && d.Streaming:
		status, c = "Поток", chartUp
	case ready:
		status = "Снимок"
	}
	end := 620
	if ready {
		p.right(620, 33, 15, muted, d.Updated.In(chartMSK).Format("15:04:05 МСК"))
		end = 496
	}
	p.right(end, 33, -16, c, status)
	p.round(end-p.width(-16, status)-17, 22, 9, 9, 4, c)

	if !ready || d.Problem != "" || len(d.Data.Bids)+len(d.Data.Asks) == 0 {
		p.round(16, 59, 608, 368, 10, surface)
		switch {
		case d.Problem != "":
			p.text(26, 201, -23, ink, "Нет актуальных цен")
			p.orderHint(239, 17, gold, d.Problem)
		case !ready:
			p.text(26, 211, -23, ink, "Загружаем стакан")
			p.progress(26, 240, 588, m.Spinner)
		default:
			p.text(26, 208, -23, ink, "Стакан пуст")
			p.text(26, 244, 17, muted, "Сейчас нет заявок на покупку и продажу.")
		}
		p.footer(p.key("O", "Select"), "Заявки", p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Меню")
		return
	}

	unit := marketUnit(m.Current())
	heading := "Цена"
	if unit == "RUB" {
		heading += ", ₽"
	} else if unit != "" {
		heading += ", " + unit
	}
	p.text(29, 65, 15, muted, "№")
	p.text(67, 65, 15, muted, "Сторона")
	p.number(409, 65, 15, 121, true, muted, heading)
	p.right(538, 65, 15, muted, "Объём")
	p.right(597, 65, 15, muted, "Мои")

	asks, above := depthWindow(d.Data.Asks, -d.Focus)
	bids, below := depthWindow(d.Data.Bids, d.Focus)
	peak := 0.0
	for _, levels := range [][]domain.DepthLevel{asks, bids} {
		for _, v := range levels {
			peak = max(peak, chartNumber(&v.Size))
		}
	}
	own := depthOwn(d)
	for _, side := range []order.Side{order.Sell, order.Buy} {
		rows, offset, top, direction := asks, above, 73, -1
		if side == order.Buy {
			rows, offset, top, direction = bids, below, 243, 1
		}
		p.round(16, top, 608, 128, 8, surface)
		if len(rows) == 0 {
			text := "Нет продавцов"
			if side == order.Buy {
				text = "Нет покупателей"
			}
			p.text(320-p.width(17, text)/2, top+70, 17, muted, text)
		}
		for j, v := range rows {
			y := top + j*32
			if side == order.Sell {
				y = top + (depthLevels-1-j)*32
			}
			count := 0
			if !d.OwnKnown {
				count = -1
			} else if len(own) > 0 {
				if n := portfolio.Rational(&v.Price); n != nil {
					count = own[depthPrice{side, n.RatString()}]
				}
			}
			rank := offset + j + 1
			p.depthLevel(y, rank, count, v, side, peak, d.Focus == direction*rank)
		}
	}
	p.text(26, 228, 16, muted, "Спред")
	absolute, relative := depthSpread(d.Data, unit)
	p.number(92, 228, -17, 171, false, ink, absolute)
	if relative != "" {
		p.number(261, 228, 16, 129, false, muted, relative)
	}
	switch {
	case above > 0:
		p.right(610, 228, -15, gold, "↑ Сдвиг на "+strconv.Itoa(above))
	case below > 0:
		p.right(610, 228, -15, gold, "↓ Сдвиг на "+strconv.Itoa(below))
	case !d.OwnKnown:
		p.right(610, 228, 15, muted, "Свои заявки неизвестны")
	case len(d.Data.Asks) > depthLevels || len(d.Data.Bids) > depthLevels:
		p.right(610, 228, 15, muted, "Уровни   ↑ "+strconv.Itoa(len(d.Data.Asks))+"    ↓ "+strconv.Itoa(len(d.Data.Bids)))
	}
	p.depthActions(m, unit)
	p.footer("↑ ↓", "Цена", p.key("Enter", "X"), "К лучшим", p.key("O", "Select"), "Заявки", p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Меню")
}

func (p *Renderer) depthLevel(y, rank, count int, v domain.DepthLevel, side order.Side, peak float64, active bool) {
	name, _, accent, _ := orderSide(side)
	fill := rgb(0x65303b)
	if side == order.Buy {
		fill = rgb(0x164736)
	}
	fg := muted
	if active {
		p.selection(y, 32, true)
		fg = gold
	}
	p.number(53, y+22, 16, 31, true, fg, strconv.Itoa(rank))
	if peak > 0 {
		width := max(3, int(127*(chartNumber(&v.Size)/peak)))
		p.box(154, y+7, width, 18, fill)
		p.box(154+width-3, y+7, 3, 18, accent)
	}
	p.text(67, y+22, 16, ink, name)
	p.number(409, y+23, -20, 121, true, accent, orderAmount(&v.Price, ""))
	p.number(538, y+22, 18, 118, true, ink, bookQuantity(v.Size))
	switch {
	case count > 0:
		p.round(556, y+5, 54, 22, 6, gold)
		n := strconv.Itoa(count)
		p.number(583-min(21, p.width(-15, n)/2), y+21, -15, 43, false, base, n)
	case count < 0:
		p.right(591, y+21, 15, muted, "—")
	}
}

func (p *Renderer) depthActions(m *app.Model, unit string) {
	d := &m.Depth
	v, selected := d.Selected()
	if d.Notice != "" || !selected {
		msg := d.Notice
		if msg == "" {
			msg = "Цена исчезла из стакана. Выберите уровень заново."
		}
		p.orderHint(408, 16, gold, msg)
		return
	}
	r := m.Current()
	if m.ViewOnly {
		p.text(24, 410, 17, muted, "Ключ разрешает только просмотр стакана.")
		return
	}
	if !showsTradeButtons(r) {
		p.text(24, 410, 17, muted, "Подать заявку можно на акции и фонды.")
		return
	}
	for i, side := range []order.Side{order.Buy, order.Sell} {
		x := 16 + i*310
		key, action, bg, fg := p.key("X", "Y"), "Купить", rgb(0x123b32), chartUp
		if side == order.Sell {
			key, action, bg, fg = p.key("Y", "A"), "Продать", rgb(0x47242d), chartDown
		}
		if !m.CanDepthOrder(side) {
			p.round(x, 380, 298, 49, 9, surface)
			msg := "Покупка недоступна"
			if side == order.Sell {
				msg = "Продажа недоступна"
			}
			left := 15
			switch {
			case side == order.Sell && (r.Position.Quantity == nil || r.Position.Quantity.IsZero()):
				msg = "Нет бумаг для продажи"
			case order.TradeAccess(r, side) == order.AccessDenied:
				left = 47
				p.marketLock(x+26, 404)
			case order.TradeAccess(r, side) == order.AccessUnknown:
				name, _, _, _ := orderSide(side)
				msg = name + " · доступ неизвестен"
			}
			p.text(x+left, 411, -17, muted, msg)
			continue
		}
		p.round(x, 380, 298, 49, 9, bg)
		p.round(x+14, 391, 27, 27, 7, fg)
		p.text(x+27-p.width(-17, key)/2, 411, -17, base, key)
		p.text(x+52, 411, -19, fg, action)
		p.number(x+282, 411, -18, 138, true, ink, orderAmount(&v.Price, unit))
	}
}

func (p *Renderer) depthHelp() {
	p.logo(19, 12)
	p.text(56, 37, -24, ink, "Биржевой стакан")
	p.round(16, 57, 608, 172, 10, surface)
	p.text(31, 88, -19, gold, "Как читать стакан")
	for i, s := range []string{
		"Сверху продавцы, снизу покупатели. Лучшая цена имеет № 1.",
		"Полосы сравнивают объёмы видимых уровней обеих сторон.",
		"Спред — разница лучших цен. Процент — от их средней.",
		"«Мои» — число активных лимитных заявок на уровне.",
	} {
		p.label(31, 118+i*29, 17, 574, ink, s)
	}
	p.text(24, 265, -19, gold, "Выбор цены")
	for i, s := range []string{
		"↑ ↓   Выбрать цену.  " + p.key("Enter", "X") + "   Вернуться к лучшим ценам.",
		p.key("X", "Y") + "   Купить.   " + p.key("Y", "A") + "   Продать.   Обе кнопки откроют черновик",
		"лимитной заявки по выбранной цене. Отправка отдельно.",
		p.key("O", "Select") + "   Свои заявки.   " + p.key("Esc", "B") + "   Вернуться к графику.",
	} {
		p.label(24, 297+i*30, 17, 592, ink, s)
	}
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
