// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func signed(n *domain.Decimal) string { return portfolio.Format(n, 2, 2, true) }

func periodLabel(allTime bool) string {
	if allTime {
		return "За всё время"
	}
	return "За день"
}

func incomeLabel(r portfolio.Row, allTime bool) string {
	amount := signed(r.Income(allTime))
	if pct := r.IncomePercent(allTime); pct != nil {
		return amount + "  (" + signed(pct) + "%)"
	}
	return amount
}

func (p *Renderer) rowIncome(x, y, width, size int, r portfolio.Row, allTime bool) {
	n := r.Income(allTime)
	label := incomeLabel(r, allTime)
	if p.width(14, label) > width {
		label = signed(n)
	}
	p.number(x, y, size, width, true, tone(n), label)
}

func tone(n *domain.Decimal) color.RGBA {
	s := signed(n)
	if strings.HasPrefix(s, "−") {
		return chartDown
	}
	if strings.HasPrefix(s, "+") {
		return chartUp
	}
	return muted
}
func volume(r portfolio.Row) string {
	if r.Lots != nil {
		return portfolio.Format(r.Lots, 0, 6, false) + " лот."
	}
	if r.Position.Quantity == nil {
		return "—"
	}
	return portfolio.Format(r.Position.Quantity, 0, 6, false) + " шт."
}

func isBond(r portfolio.Row) bool {
	return r.Asset.Bond != nil || strings.EqualFold(r.Asset.Type, "BONDS")
}

// Pending metadata for an ISIN must not turn a bond quote into a ruble amount.
func pendingCode(r portfolio.Row) bool {
	return r.Asset.Type == "" && len(r.Ticker) == 12
}

// Quote currency alone cannot determine a bond's display unit. On MOEX
// bond prices are quoted in percent of par. Keep unknown scales unlabeled.
func priceUnit(r portfolio.Row, currency string) string {
	if isBond(r) {
		if r.Venue == "MISX" {
			return "%"
		}
		return ""
	}
	if pendingCode(r) {
		return ""
	}
	return currency
}

func price(n *domain.Decimal, unit string) string {
	s := portfolio.Format(n, 2, 6, false)
	if unit != "" && s != "—" {
		return s + " " + unit
	}
	return s
}

const positionLabelWidth = 162

// A symbol echoed by the broker isn't a second, useful label.
func instrumentName(r portfolio.Row) string {
	name := strings.Join(strings.Fields(r.Name), " ")
	if strings.EqualFold(name, r.Ticker) || strings.EqualFold(name, r.Position.Symbol) || strings.EqualFold(name, r.Asset.ISIN) {
		return ""
	}
	return name
}

// Free space for the issuer's name on a small display without maintaining
// a ticker-to-company dictionary. Only remove a leading legal form.
func compactIssuer(name string) string {
	lower := strings.ToLower(name)
	for _, prefix := range []string{
		"международная компания публичное акционерное общество ",
		"публичное акционерное общество ", "открытое акционерное общество ",
		"закрытое акционерное общество ", "непубличное акционерное общество ",
		"акционерное общество ", "общество с ограниченной ответственностью ",
		"мкпао ", "пао ", "оао ", "зао ", "ао ", "ооо ",
	} {
		if strings.HasPrefix(lower, prefix) {
			name = strings.TrimSpace(name[len(prefix):])
			break
		}
	}
	if strings.HasPrefix(name, "«") && strings.HasSuffix(name, "»") {
		return strings.TrimSuffix(strings.TrimPrefix(name, "«"), "»")
	}
	if len(name) > 2 && strings.HasPrefix(name, `"`) && strings.HasSuffix(name, `"`) {
		return name[1 : len(name)-1]
	}
	return name
}

func positionName(r portfolio.Row) string {
	if name := compactIssuer(instrumentName(r)); name != "" && !strings.EqualFold(name, r.Ticker) {
		return name
	}
	return r.Ticker
}

func (p *Renderer) rowName(r portfolio.Row) (string, int) {
	name := positionName(r)
	for _, size := range []int{-20, -18, -16} {
		if p.width(size, name) <= positionLabelWidth {
			return name, size
		}
	}
	// Issue numbers and the distinguishing part of a long code often come last.
	chars := []rune(name)
	ending := "…"
	if isBond(r) || name == r.Ticker {
		if p.width(-14, name) <= positionLabelWidth {
			return name, -14
		}
		ending += string(chars[max(0, len(chars)-5):])
	}
	for i := min(24, len(chars)-1); i > 0; i-- {
		short := strings.TrimSpace(string(chars[:i])) + ending
		if p.width(-16, short) <= positionLabelWidth {
			return short, -16
		}
	}
	return ending, -16
}

func (p *Renderer) rowDetail(r portfolio.Row) (string, int) {
	qty := volume(r)
	if r.Ticker == "" || positionName(r) == r.Ticker {
		return qty, 16
	}
	line := r.Ticker + " · " + qty
	for _, size := range []int{16, 15, 14} {
		if p.width(size, line) <= positionLabelWidth {
			return line, size
		}
	}
	// Never lose the quantity to a long ISIN. The full code is on the card.
	if ticker := []rune(r.Ticker); len(ticker) > 6 {
		short := "…" + string(ticker[len(ticker)-6:]) + " · " + qty
		if p.width(14, short) <= positionLabelWidth {
			return short, 14
		}
	}
	return qty, 16
}

func cardLabels(r portfolio.Row) (title, detail string) {
	code := r.Ticker
	if isBond(r) && r.Asset.ISIN != "" {
		code = r.Asset.ISIN
	}
	if r.Venue != "" {
		code += " · " + r.Venue
	}
	name := instrumentName(r)
	if isBond(r) || pendingCode(r) {
		if name != "" {
			return compactIssuer(name), code
		}
		if isBond(r) {
			return "Облигация", code
		}
		return "Инструмент", code
	}
	return code, name
}

func (p *Renderer) holdings(m *app.Model) {
	p.head(m, "Портфель")
	p.round(16, 54, 608, 83, 11, surface)
	p.box(310, 68, 1, 55, edge)
	p.text(31, 76, 16, muted, "Оценка счёта")
	currency := m.Portfolio.Currency
	equity := portfolio.Format(m.Portfolio.Equity, 2, 2, false)
	n, unit := m.Portfolio.PositionResult(m.Total)
	result := signed(n)
	if equity != "—" && currency == "RUB" {
		equity += " ₽"
	}
	if result != "—" && unit == "RUB" {
		result += " ₽"
	} else if result != "—" && unit != "" {
		result += " " + unit
	}
	p.number(30, 105, -27, 266, false, ink, equity)
	if v := m.Portfolio.AvailableCash; v != nil && currency == "RUB" {
		p.number(31, 127, 15, 266, false, muted, "Свободно  "+portfolio.Format(v, 2, 2, false)+" ₽")
	}
	period := periodLabel(m.Total)
	p.text(330, 76, 16, muted, "Доход")
	p.right(607, 76, -16, gold, period)
	p.number(330, 105, -26, 278, false, tone(n), result)
	if pct := m.Portfolio.EquityShare(n, unit); pct != nil {
		p.number(330, 127, 15, 278, false, tone(n), signed(pct)+" % от оценки")
	}
	rows := m.Portfolio.Rows
	if len(rows) == 0 {
		p.text(30, 244, -24, ink, "Открытых позиций нет")
		p.text(30, 278, 18, muted, p.key("Q", "L1")+" откроет остатки по валютам")
	} else {
		index := fmt.Sprintf("%d / %d", m.Index+1, len(rows))
		p.label(29, 162, 15, positionLabelWidth, muted, "Актив   "+index)
		p.text(198, 162, 15, muted, "График · 5 мин")
		p.right(422, 162, 15, muted, "Цена")
		p.right(607, 162, 15, muted, "Оценка / "+period)
		for i := m.Offset; i < min(m.Offset+app.PageSize, len(rows)); i++ {
			r := rows[i]
			y := 171 + 66*(i-m.Offset)
			p.selection(y, 62, i == m.Index)
			c := ink
			if i == m.Index {
				c = gold
			}
			name, size := p.rowName(r)
			p.label(30, y+26, size, positionLabelWidth, c, name)
			detail, detailSize := p.rowDetail(r)
			p.number(30, y+49, detailSize, positionLabelWidth, false, muted, detail)
			h, ok := m.History[app.Series{Symbol: r.Position.Symbol, Period: "M5"}]
			if len(h.Bars) > 0 {
				spark(p.img, image.Rect(196, y+8, 302, y+54), h.Bars)
			} else if !ok && r.Position.Symbol != "" {
				p.loadingDots(249, y+33, m.Spinner, gold)
			} else {
				p.text(241, y+36, 16, muted, "—")
			}
			unit := priceUnit(r, r.Currency)
			listUnit := ""
			if unit == "%" {
				listUnit = unit
			}
			p.number(422, y+26, -19, 113, true, ink, price(r.Price, listUnit))
			source := "счёт"
			if r.FromQuote {
				source = "рынок"
				if !r.Quote.Timestamp.IsZero() {
					source = r.Quote.Timestamp.In(chartMSK).Format("15:04")
				}
			}
			if unit != "" && unit != "%" {
				source = unit + " · " + source
			}
			p.number(422, y+49, 14, 115, true, muted, source)
			p.number(607, y+26, -19, 175, true, ink, portfolio.Format(r.Value, 2, 2, false))
			p.rowIncome(607, y+49, 175, 17, r, m.Total)
		}
	}
	p.footer(p.key("Enter", "A"), "График", "X", "Период", p.key("Q", "L1"), "Деньги", p.key("E", "R1"), "Аналитика", p.key("F1", "Start"), "Меню", p.key("Esc", "B"), "Счета")
}

func (p *Renderer) cash(m *app.Model) {
	p.head(m, "Деньги")
	p.text(24, 87, -23, ink, "Собственные средства")
	p.text(25, 114, 17, muted, "Доступно для торговли без заёмных средств")
	entries := m.Portfolio.Cash
	if len(entries) == 0 {
		p.text(25, 208, 20, muted, "Финам не вернул остатки по валютам")
	}
	start := max(0, m.CashIndex-4)
	for i := start; i < min(start+5, len(entries)); i++ {
		y := 139 + (i-start)*58
		p.selection(y, 53, m.CashIndex == i)
		v := entries[i]
		p.text(35, y+34, -20, gold, v.Currency)
		p.number(601, y+34, -22, 405, true, ink, portfolio.Format(portfolio.CashAmount(v), 2, 9, false))
	}
	p.footer("↑ ↓", "Валюты", "X", "История", p.key("R", "Y"), "Обновить", p.key("O", "Select"), "Заявки", p.key("Esc", "B"), "Назад")
}

func (p *Renderer) instrument(m *app.Model) {
	r := m.Current()
	title, detail := cardLabels(r)
	codeInDetail := isBond(r) || pendingCode(r)
	if !codeInDetail && p.width(-24, title) > 242 {
		title, detail = compactIssuer(detail), title
		if title == "" {
			title = "Инструмент"
		}
		codeInDetail = true
	}
	p.head(m, title)
	unit := priceUnit(r, r.Currency)
	if m.MarketCard() {
		unit = marketUnit(r)
	}
	p.number(20, 88, -30, 266, false, ink, marketAmount(r.Price, unit, false))
	if codeInDetail {
		p.number(618, 84, 18, 321, true, muted, detail)
	} else {
		if p.width(18, detail) > 321 {
			detail = compactIssuer(detail)
		}
		p.label(296, 84, 18, 321, muted, detail)
	}
	for i, s := range []string{"5 мин", "1 час", "1 день"} {
		x := 18 + i*79
		c := muted
		if i == m.Period {
			p.round(x, 102, 73, 28, 6, gold)
			c = base
		}
		p.text(x+(73-p.width(-15, s))/2, 122, -15, c, s)
	}
	at := "Цена из снимка счёта · график МСК"
	if unit == "%" {
		at = "Снимок счёта · % от номинала · график МСК"
	}
	if r.Price == nil {
		at = "Нет котировки · график МСК"
	}
	if r.FromQuote {
		at = "Последняя сделка · график МСК"
	}
	if r.FromQuote && !r.Quote.Timestamp.IsZero() {
		at = "Котировка " + r.Quote.Timestamp.In(chartMSK).Format("02.01 15:04:05") + " МСК"
	}
	p.right(618, 122, 15, muted, at)
	y2 := 308
	if m.Enlarged {
		y2 = 429
	}
	p.round(16, 139, 608, y2-139, 9, surface)
	key := app.Series{Symbol: r.Position.Symbol, Period: app.Periods[m.Period]}
	h, ok := m.History[key]
	if !ok {
		y := (139 + y2) / 2
		p.text(37, y, 18, muted, "Загружаем свечи")
		p.loadingDots(37+p.width(18, "Загружаем свечи")+29, y-4, m.Spinner, gold)
	} else if h.Failed {
		p.text(37, (139+y2)/2, 18, muted, "История недоступна · попробуйте позже")
	} else {
		bars := h.Bars[max(0, len(h.Bars)-56):]
		chart(p.img, image.Rect(23, 145, 618, y2-6), bars, m.Line, func(x, y int, s string) { p.label(x, y, 14, 622-x, muted, s) })
	}
	if !m.Enlarged && m.MarketCard() && r.Position.Quantity == nil {
		p.quoteSummary(r)
		p.tradeButtons(m, r)
	} else if !m.Enlarged {
		avg := price(r.Position.AveragePrice, priceUnit(r, r.Position.AveragePriceCurrency))
		for i, d := range []struct {
			name, value string
			c           color.RGBA
		}{
			{"Позиция", volume(r), ink}, {"Средняя цена", avg, ink},
		} {
			x := 20 + i*154
			p.text(x, 333, 16, muted, d.name)
			p.number(x, 359, -18, 145, false, d.c, d.value)
		}
		for i, total := range []bool{false, true} {
			x := 328 + i*154
			p.right(x+145, 333, 16, muted, periodLabel(total))
			p.rowIncome(x+145, 359, 145, -18, r, total)
		}
		p.tradeButtons(m, r)
	}
	mode, expand := "Линия", "Крупнее"
	if m.Line {
		mode = "Свечи"
	}
	if m.Enlarged {
		expand = "Детали"
		p.footer("← →", "Период", p.key("X", "L1"), mode, p.key("Enter", "X"), expand, p.key("Esc", "B"), "Назад")
		return
	}
	p.footer("← →", "Период", "↓", "Стакан", p.key("Q", "L1"), mode, p.key("E", "R1"), "Инфо", p.key("Enter", "X"), expand, p.key("Esc", "B"), "Назад")
}

func showsTradeButtons(r portfolio.Row) bool {
	if r.Asset.Symbol == "" && r.Asset.Type != "" {
		switch r.Asset.Type {
		case "EQUITIES", "FUNDS", "ETF":
			return true
		}
	}
	return r.Asset.Type == "" && r.Asset.Option == nil && r.Asset.Future == nil && r.Asset.Bond == nil || portfolio.OrdinaryPrice(r.Asset)
}

func (p *Renderer) tradeButtons(m *app.Model, r portfolio.Row) {
	if !showsTradeButtons(r) {
		p.round(16, 378, 608, 47, 9, surface)
		p.text(32, 408, 17, muted, "Подать заявку можно на акции и фонды.")
		return
	}
	for i, b := range []struct {
		side        order.Side
		key, action string
		price       *domain.Decimal
		fg, bg      color.RGBA
	}{
		{order.Buy, p.key("X", "Y"), "Купить", r.Quote.Ask, chartUp, rgb(0x123b32)},
		{order.Sell, p.key("Y", "A"), "Продать", r.Quote.Bid, chartDown, rgb(0x47242d)},
	} {
		x := 16 + i*310
		if i == 1 && m.MarketCard() && (r.Position.Quantity == nil || r.Position.Quantity.IsZero()) {
			p.round(x, 376, 298, 49, 9, surface)
			p.text(x+18, 407, 17, muted, "Нет бумаг для продажи")
			continue
		}
		if access := order.TradeAccess(r, b.side); access != order.AccessAllowed {
			p.round(x, 376, 298, 49, 9, surface)
			side := "Покупка"
			if b.side == order.Sell {
				side = "Продажа"
			}
			switch {
			case access == order.AccessDenied:
				p.marketLock(x+26, 400)
				p.text(x+47, 407, -17, muted, side+" недоступна")
			case m.TradePricesLoading && (r.Asset.Symbol == "" || r.Params.Symbol == ""):
				p.text(x+15, 407, 16, muted, side+" · проверка доступа")
				p.loadingDots(x+260, 402, m.Spinner, gold)
			default:
				p.text(x+15, 407, 16, muted, side+" · доступ неизвестен")
			}
			continue
		}
		p.round(x, 376, 298, 49, 9, b.bg)
		p.round(x+14, 387, 27, 27, 7, b.fg)
		p.text(x+27-p.width(-17, b.key)/2, 407, -17, base, b.key)
		p.text(x+52, 408, -20, b.fg, b.action)
		switch {
		case m.QuotesOffline:
			p.right(x+282, 407, 16, muted, "Недоступно")
		case b.price != nil && !b.price.IsZero() && portfolio.OrdinaryPrice(r.Asset):
			p.number(x+282, 407, -18, 136, true, ink, orderAmount(b.price, r.Asset.QuoteCurrency))
		case m.TradePricesLoading:
			p.loadingDots(x+260, 402, m.Spinner, b.fg)
		default:
			p.right(x+282, 407, 16, muted, "Нет цены")
		}
	}
}
