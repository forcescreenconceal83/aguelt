package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func (p *Renderer) operations(m *app.Model) {
	o := &m.Ops
	title := "История операций"
	if o.Filtering {
		title = "Фильтры истории"
	}
	p.logo(19, 10)
	p.text(56, 35, -24, ink, title)
	p.orderAccount(m)
	if o.Filtering {
		p.operationFilters(o)
		return
	}
	if o.Detail && o.Index >= 0 && o.Index < len(o.Rows) {
		p.operationDetail(m, o.Rows[o.Index])
		return
	}

	p.marketBadge(16, 59, 36, p.key("Q", "L1"))
	p.marketBadge(588, 59, 36, p.key("E", "R1"))
	for i, label := range []string{"Сегодня", "7 дней", "30 дней", "90 дней"} {
		x, bg, fg := 60+i*132, surface, muted
		if label == o.PeriodLabel() {
			bg, fg = gold, base
		}
		p.round(x, 54, 124, 36, 8, bg)
		p.text(x+(124-p.width(-17, label))/2, 78, -17, fg, label)
	}
	filter := muted
	if o.Filtered() {
		filter = gold
	}
	for i := range 3 {
		p.round(23+3*i, 105+5*i, 18-6*i, 2, 1, filter)
	}
	p.label(52, 117, 16, 426, filter, o.TypeLabel()+"  ·  "+operationSymbol(o))
	n := len(o.Rows)
	back, refresh := p.key("Esc", "B"), p.key("R", "Y")
	switch {
	case o.Loading:
		p.loadingDots(318, 223, m.Spinner, gold)
		p.text(318-p.width(-21, "Загружаем историю")/2, 267, -21, ink, "Загружаем историю")
		p.footer(back, "Назад")
		return
	case n == 0:
		title, hint := "Операций за этот период нет", "Выберите другой период."
		switch {
		case o.Problem != "" && o.To.IsZero():
			p.analyticsNotice("История недоступна", o.Problem, false, 0)
			p.footer(refresh, "Обновить", back, "Назад")
			return
		case o.Problem != "":
			title, hint = "Получена только часть истории", o.Problem
		case o.Filtered():
			title, hint = "Нет совпадений", "Измените фильтры или период."
		}
		p.analyticsNotice(title, hint, false, 0)
		p.footer("X", "Фильтры", refresh, "Обновить", back, "Назад")
		return
	}
	index := max(0, min(o.Index, n-1))
	p.right(616, 117, 16, muted, fmt.Sprintf("%d / %d", index+1, n))
	start := index / app.PageSize * app.PageSize
	for i := start; i < min(n, start+app.PageSize); i++ {
		p.operationRow(m, o.Rows[i], 128+(i-start)*68, i == index)
	}
	if o.Problem != "" {
		p.label(22, 422, -16, 595, gold, o.Problem)
	} else if !o.To.IsZero() {
		p.text(23, 422, 15, muted, o.From.In(chartMSK).Format("02.01.2006")+" — "+o.To.In(chartMSK).Format("02.01.2006"))
		p.right(617, 422, 15, muted, "Данные на "+o.To.In(chartMSK).Format("15:04:05 МСК"))
	}
	p.footer("↑ ↓", "Выбор", "← →", "Стр.", p.key("Enter", "A"), "Детали", "X", "Фильтры", refresh, "Обновить", back, "Назад")
}

func operationSymbol(o *app.OperationsView) string {
	if o.Symbol != "" {
		return operationText(displaySymbol(o.Symbol))
	}
	return "Все инструменты"
}

// Labels are fitted by measuring successively shorter strings. Bound work
// on broker-provided fields before fitting even the two-line description.
func operationText(s string) string {
	for i := range s {
		if i >= 256 {
			return s[:i] + "…"
		}
	}
	return s
}

func (p *Renderer) operationFilters(o *app.OperationsView) {
	p.text(24, 93, -20, ink, o.PeriodLabel())
	p.right(614, 93, -18, gold, fmt.Sprintf("Найдено операций · %d", len(o.Rows)))
	for i, value := range []string{o.TypeLabel(), operationSymbol(o)} {
		y, fg := 120+i*105, ink
		if i == o.Field {
			fg = gold
		}
		p.selection(y, 93, i == o.Field)
		label := "Тип операции"
		if i == 1 {
			label = "Инструмент"
		}
		p.text(33, y+31, 17, muted, label)
		p.label(33, y+68, -23, 480, fg, value)
		if i == o.Field && (i == 0 || len(o.Symbols) > 1) {
			p.marketBadge(528, y+46, 34, "←")
			p.marketBadge(574, y+46, 34, "→")
		}
	}
	if o.Problem != "" {
		p.orderHint(366, 17, gold, o.Problem)
	} else {
		p.orderHint(366, 17, muted, "Фильтры применяются сразу и сохраняются при смене периода.")
	}
	p.footer("↑ ↓", "Поле", "← →", "Выбор", p.key("Enter", "A"), "К списку", p.key("R", "Y"), "Сбросить", p.key("Esc", "B"), "Назад")
}

// Keep the sign of a cash movement separate from the direction of a trade.
// The commission in the trade is reported independently in its own currency.
func operationMoney(v *domain.Money, signed bool) string {
	if v == nil {
		return "—"
	}
	amount := portfolio.CashAmount(*v)
	label := orderAmount(amount, v.Currency)
	if signed && (v.Units > 0 || v.Nanos > 0) && amount != nil {
		return "+" + label
	}
	return label
}

func operationQuantity(q *domain.Decimal, signed bool) string {
	n := portfolio.ExactDecimal(portfolio.Rational(q))
	if n == nil {
		return "—"
	}
	_, fraction, _ := strings.Cut(string(*n), ".")
	return portfolio.Format(n, 0, len(fraction), signed) + " шт."
}

// A closed position can lack asset metadata. Its price currency alone does
// not tell us whether the price was quoted as a percentage of par.
func operationPrice(m *app.Model, tr *domain.Trade) (string, string) {
	row := m.Market.Rows[tr.Symbol]
	for _, held := range m.Portfolio.Rows {
		if held.Position.Symbol == tr.Symbol && (held.Asset.Type != "" || isBond(held)) {
			row = held
			break
		}
	}
	unit := ""
	if row.Asset.Type != "" || isBond(row) {
		unit = priceUnit(row, tr.Currency)
	}
	return orderAmount(tr.Price, unit), unit
}

func operationValue(m *app.Model, op app.Operation) (value, label string, fg color.RGBA) {
	if tr := op.Trade; tr != nil {
		price, _ := operationPrice(m, tr)
		return price, "Цена сделки", ink
	}
	tx := op.Tx
	if tx == nil {
		return "—", "", muted
	}
	if tx.TransferQty != nil && !tx.TransferQty.IsZero() {
		value = operationQuantity(tx.TransferQty, true)
	} else if tx.Change != nil {
		value = operationMoney(tx.Change, true)
	} else {
		value = operationMoney(tx.Original, true)
	}
	fg = ink
	if strings.HasPrefix(value, "+") {
		fg = chartUp
	} else if strings.HasPrefix(value, "−") {
		fg = chartDown
	}
	if len(op.Symbols) > 1 {
		label = "Всего по группе"
	}
	return value, label, fg
}

func (p *Renderer) operationIcon(x, y int, op app.Operation) {
	glyph, fg, bg := "·", muted, edge
	switch {
	case op.Trade != nil:
		if op.Trade.Side == "BUY" {
			glyph, fg, bg = "↑", chartUp, rgb(0x133933)
		} else if op.Trade.Side == "SELL" {
			glyph, fg, bg = "↓", chartDown, rgb(0x48232e)
		}
	case op.Tx != nil:
		switch op.Tx.Category {
		case "COMMISSION", "TAX", "FINE":
			glyph, fg, bg = "%", rgb(0xc0adff), rgb(0x372c56)
		case "TRANSFER":
			glyph, fg, bg = "→", rgb(0x91c7ff), rgb(0x213451)
		case "DEPOSIT", "WITHDRAW":
			glyph, fg, bg = "+", rgb(0x91c7ff), rgb(0x213451)
			if op.Tx.Category == "WITHDRAW" {
				glyph = "−"
			}
		case "INCOME":
			glyph, fg, bg = "", gold, rgb(0x48351b)
		}
	}
	p.round(x-21, y-21, 42, 42, 13, bg)
	if glyph == "" {
		for i := range 3 {
			p.round(x-10, y-9+i*6, 20, 4, 2, fg)
		}
	} else {
		p.text(x-p.width(-24, glyph)/2, y+9, -24, fg, glyph)
	}
}

func (p *Renderer) operationRow(m *app.Model, op app.Operation, y int, selected bool) {
	p.selection(y, 63, selected)
	p.operationIcon(51, y+31, op)
	fg := ink
	if selected {
		fg = gold
	}
	p.label(86, y+26, -18, 188, fg, op.Title)
	p.text(86, y+49, 16, muted, analyticsDate(op.At)+"  ·  "+op.At.In(chartMSK).Format("15:04"))
	if len(op.Symbols) > 0 {
		first := op.Symbols[0]
		if m.Ops.Symbol != "" && slices.Contains(op.Symbols, m.Ops.Symbol) {
			first = m.Ops.Symbol
		}
		symbol, venue := domain.SplitSymbol(first)
		p.label(283, y+26, -18, 145, ink, operationText(symbol))
		switch {
		case op.Trade != nil:
			p.number(283, y+49, 16, 145, false, muted, operationQuantity(op.Trade.Quantity, false))
		case len(op.Symbols) > 1:
			p.text(283, y+49, 16, muted, fmt.Sprintf("и ещё %d", len(op.Symbols)-1))
		default:
			p.label(283, y+49, 16, 145, muted, operationText(venue))
		}
	}
	amount, caption, c := operationValue(m, op)
	cy := y + 39
	if caption != "" {
		cy = y + 26
		p.right(607, y+49, 16, muted, caption)
	}
	p.number(607, cy, -20, 175, true, c, amount)
}

func (p *Renderer) operationDetail(m *app.Model, op app.Operation) {
	o := &m.Ops
	p.round(16, 58, 608, 84, 11, surface)
	p.operationIcon(52, 100, op)
	p.label(88, 94, -21, 250, ink, op.Title)
	p.text(88, 120, 16, muted, op.At.In(chartMSK).Format("02.01.2006   15:04:05 МСК"))
	value, caption, fg := operationValue(m, op)
	baseline := 108
	if caption != "" {
		p.right(606, 119, 16, muted, caption)
		baseline = 95
	}
	p.number(606, baseline, -25, 264, true, fg, value)
	y := 177
	line := func(label, value string) {
		if value == "" {
			value = "—"
		}
		p.text(27, y, 17, muted, label)
		p.number(612, y, -18, 391, true, ink, value)
		p.box(27, y+13, 585, 1, edge)
		y += 41
	}
	// Long broker IDs are identifiers, not monetary values. Ellipses
	// distinguish an abbreviated ID from a missing one.
	id := func(label, value string) {
		value = operationText(value)
		if p.width(-13, value) <= 391 {
			line(label, value)
			return
		}
		p.text(27, y, 17, muted, label)
		p.label(221, y, 15, 391, ink, value)
		p.box(27, y+13, 585, 1, edge)
		y += 41
	}
	if n := len(op.Symbols); n > 0 {
		if n == 1 {
			id("Инструмент", displaySymbol(op.Symbols[0]))
		} else {
			symbols := strings.Join(op.Symbols[:min(n, 4)], ", ")
			if n > 4 {
				symbols += "…"
			}
			p.label(27, y, 17, 580, ink, fmt.Sprintf("Инструменты (%d)   %s", n, operationText(symbols)))
			y += 41
		}
	}
	if tr := op.Trade; tr != nil {
		_, unit := operationPrice(m, tr)
		if unit != tr.Currency || unit == "" {
			line("Валюта сделки", tr.Currency)
		}
		line("Количество", operationQuantity(tr.Quantity, false))
		line("Комиссия", operationMoney(tr.Commission, false))
		id("Номер заявки", tr.OrderID)
		id("Номер сделки", tr.ID)
	} else if tx := op.Tx; tx != nil {
		transfer := tx.TransferQty != nil && !tx.TransferQty.IsZero()
		if transfer && tx.Change != nil {
			line("Изменение денег", operationMoney(tx.Change, true))
		}
		if tx.Original != nil && (tx.Change != nil && *tx.Original != *tx.Change || transfer && tx.Change == nil) {
			line("В валюте операции", operationMoney(tx.Original, true))
		}
		id("Номер операции", tx.ID)
		if tx.Name != "" {
			p.orderHint(y+5, 17, muted, operationText(tx.Name))
		}
	}
	if o.Problem != "" {
		p.label(26, 422, 15, 456, gold, o.Problem)
	}
	p.right(612, 422, 16, muted, fmt.Sprintf("%d / %d", o.Index+1, len(o.Rows)))
	keys := []string{"↑ ↓", "Операция"}
	if len(op.Symbols) == 1 {
		keys = append(keys, "X", "По этой бумаге")
	}
	p.footer(append(keys, p.key("Esc", "B"), "К списку")...)
}
