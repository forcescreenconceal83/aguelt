// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image/color"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func bookStatus(s order.State) (string, color.RGBA) {
	if s.Uncertain {
		if s.ID != "" {
			return "Сверьте отмену", gold
		}
		return "Нужна сверка", gold
	}
	c := muted
	switch s.Status {
	case order.StatusNew, order.Filled:
		c = chartUp
	case order.Rejected, 16, 19, 20:
		c = chartDown
	case order.PendingCancel, order.Partial, order.Watching:
		c = gold
	}
	return s.Status.String(), c
}

// Order states give quantities in units. A missing quantity is not a zero.
func bookQuantity(q domain.Decimal) string {
	return portfolio.Format(&q, 0, 9, false)
}

func (p *Renderer) orderBook(m *app.Model) {
	b := &m.Book
	title := "Заявка"
	switch b.Mode {
	case app.OrderList:
		title = "Заявки"
	case app.ReviewCancel:
		title = "Отменить заявку?"
	case app.ReviewResolve:
		title = "Подтвердите сверку"
	}
	p.logo(19, 10)
	p.text(56, 35, -24, ink, title)
	p.orderAccount(m)
	if b.Mode == app.OrderList {
		p.orderList(m)
		return
	}
	s := b.Current
	if b.Writing() {
		msg := "Отправляем заявку"
		if b.Mode == app.Cancelling {
			msg = "Запрашиваем отмену"
		}
		p.text(24, 199, -29, ink, msg)
		p.progress(24, 227, 592, m.Spinner)
		p.text(24, 272, 18, muted, "Ждём ответ Финама. Оставьте приложение открытым.")
		p.label(24, 322, -18, 592, gold, displaySymbol(s.Symbol))
		return
	}
	if b.Unknown {
		s.Uncertain = true
	}
	p.orderDetail(s)
	switch b.Mode {
	case app.ReviewCancel:
		p.text(24, 343, 17, gold, "Отмена касается только неисполненного остатка заявки.")
		p.orderConfirm(m.Hold, "Вернуться", "Отменить заявку", chartDown)
	case app.ReviewResolve:
		p.text(24, 330, -17, gold, "Сверили заявку и сделки у брокера?")
		p.text(24, 353, 16, ink, "Снимется только предупреждение. Заявка не изменится.")
		p.orderConfirm(m.Hold, "Вернуться", "Я проверил", gold)
	default:
		p.orderActions(m)
	}
}

func (p *Renderer) orderList(m *app.Model) {
	b := &m.Book
	back, refresh := p.key("Esc", "B"), p.key("R", "Y")
	backTo := "Назад"
	if m.Page == app.Holdings {
		backTo = "Портфель"
	}
	for i, name := range []string{"Активные", "Все за сессию"} {
		x, bg, fg := 64+i*260, surface, muted
		if (i == 1) == b.All {
			bg, fg = gold, base
		}
		p.round(x, 57, 252, 37, 8, bg)
		p.text(x+(252-p.width(-18, name))/2, 82, -18, fg, name)
	}
	for i, key := range []string{p.key("Q", "L1"), p.key("E", "R1")} {
		x := 17 + i*570
		p.round(x, 62, 36, 27, 6, edge)
		p.text(x+(36-p.width(-15, key))/2, 81, -15, gold, key)
	}
	if b.Loading {
		p.progress(374, 111, 240, m.Spinner)
	} else if !b.Updated.IsZero() {
		p.right(614, 121, 15, muted, "Обновлено "+b.Updated.In(chartMSK).Format("15:04:05 МСК"))
	}
	n := len(b.Rows)
	if n == 0 {
		msg := "Нет активных заявок"
		switch {
		case b.Loading:
			msg = "Загружаем заявки…"
		case b.Message != "":
			msg = "Не удалось получить заявки"
		case b.All:
			msg = "За сессию заявок нет"
		}
		p.text(26, 236, -23, ink, msg)
		p.orderHint(276, 17, gold, b.Message)
		p.footer(refresh, "Обновить", back, backTo)
		return
	}
	p.text(25, 121, 15, muted, fmt.Sprintf("Заявка %d / %d  ·  Исполнено / всего", b.Index+1, n))
	start := b.Index / app.PageSize * app.PageSize
	for i := start; i < min(n, start+app.PageSize); i++ {
		s, y := b.Rows[i], 130+66*(i-start)
		p.selection(y, 61, i == b.Index)
		ticker, _ := domain.SplitSymbol(s.Symbol)
		side, arrow, accent, _ := orderSide(s.Side)
		p.label(30, y+25, -19, 131, ink, ticker)
		if !s.At.IsZero() {
			p.text(30, y+48, 15, muted, s.At.In(chartMSK).Format("15:04:05 МСК"))
		}
		p.text(167, y+25, -16, accent, arrow+" "+side)
		p.text(167, y+48, 15, muted, orderType(s.Kind))
		price := "—"
		switch {
		case s.Kind.HasLimit():
			price = orderAmount(&s.LimitPrice, "")
		case s.Kind.HasStop():
			price = orderAmount(&s.StopPrice, "")
		case s.Kind == order.Market:
			price = "По рынку"
		}
		p.number(402, y+25, -17, 127, true, ink, price)
		p.number(402, y+48, 15, 127, true, muted, bookQuantity(s.Executed)+" из "+bookQuantity(s.Quantity))
		status, fg := bookStatus(s)
		p.number(607, y+25, -16, 194, true, fg, status)
		p.number(607, y+48, 15, 194, true, muted, "Остаток "+bookQuantity(s.Remaining))
	}
	if b.Message != "" {
		p.orderHint(406, 15, gold, b.Message)
	} else {
		p.text(25, 420, 15, muted, "Заявки обновляются автоматически.")
	}
	p.footer("↑ ↓", "Выбор", "← →", "Стр.", p.key("Enter", "A"), "Детали", refresh, "Обновить", back, backTo)
}

func (p *Renderer) orderDetail(s order.State) {
	side, arrow, accent, bg := orderSide(s.Side)
	p.round(16, 55, 608, 65, 10, bg)
	p.text(32, 82, -19, accent, arrow+" "+side)
	p.number(167, 82, -19, 217, false, ink, displaySymbol(s.Symbol))
	status, fg := bookStatus(s)
	p.number(607, 82, -17, 208, true, fg, status)
	p.text(32, 106, 16, muted, orderType(s.Kind))
	if !s.At.IsZero() {
		p.right(607, 106, 16, muted, s.At.In(chartMSK).Format("02.01.2006  15:04:05 МСК"))
	}
	p.round(16, 128, 608, 68, 10, surface)
	quantity := "Всего, шт."
	if s.Kind == order.MultiLeg || s.Kind == order.Protection {
		quantity = "Всего"
	}
	for i, pair := range [][2]string{
		{quantity, bookQuantity(s.Quantity)},
		{"Исполнено", bookQuantity(s.Executed)},
		{"Остаток", bookQuantity(s.Remaining)},
	} {
		x := 32 + i*202
		if i > 0 {
			p.box(x-15, 140, 1, 44, edge)
		}
		p.text(x, 153, 16, muted, pair[0])
		p.number(x, 182, -22, 172, false, ink, pair[1])
	}
	y := 221
	line := func(label, value string) {
		p.text(27, y, 16, muted, label)
		p.number(613, y, -16, 376, true, ink, value)
		y += 22
	}
	if s.Kind.HasStop() {
		line("Активация", orderTrigger(s.Condition)+"  ·  "+orderAmount(&s.StopPrice, ""))
	}
	if s.Kind.HasLimit() {
		line("Лимитная цена", orderAmount(&s.LimitPrice, ""))
	} else if s.Kind == order.Market || s.Kind == order.Stop {
		line("Исполнение", "По рынку")
	}
	if s.ID != "" {
		line("Номер заявки", s.ID)
	}
	if s.ClientID != "" {
		line("Код заявки клиента", s.ClientID)
	}
	if s.TriggeredID != "" {
		line("Заявка после активации", s.TriggeredID)
	}
}

func (p *Renderer) orderActions(m *app.Model) {
	b := &m.Book
	s := b.Current
	refresh, back := p.key("R", "Y"), p.key("Esc", "B")
	if b.Loading {
		p.progress(24, 318, 592, m.Spinner)
	}
	if b.Unknown || s.Uncertain {
		msgTitle := "Результат неизвестен"
		if s.ID != "" {
			msgTitle = "Результат отмены неизвестен"
		}
		p.text(24, 353, -20, gold, msgTitle)
		msg := strings.TrimPrefix(b.Message, "Результат неизвестен. ")
		if msg == "" {
			msg = "Сверьте заявки и сделки у брокера."
		}
		p.orderHint(381, 16, ink, msg)
		p.text(24, 425, 15, gold, "До сверки не повторяйте команду.")
		if b.Loading {
			p.footer(back, "Список")
		} else {
			p.footer(refresh, "Сверить", "X", "Я проверил", back, "Список")
		}
		return
	}
	if b.Message != "" {
		p.orderHint(355, 16, gold, b.Message)
	}
	var keys []string
	switch {
	case b.Loading:
		p.footer(back, "Список")
		return
	case s.CanCancel() && m.ViewOnly:
		if b.Message == "" {
			p.orderHint(355, 16, gold, "Для отмены нужен ключ с доступом к торговле.")
		}
	case s.CanCancel():
		keys = append(keys, p.key("Enter", "A"), "Отменить…")
	case s.TriggeredID != "":
		keys = append(keys, "X", "К созданной заявке")
	case s.Status == order.PendingCancel:
		p.text(24, 413, 16, gold, "Финам ещё не подтвердил отмену.")
	}
	p.footer(append(keys, refresh, "Обновить", back, "Список")...)
}
