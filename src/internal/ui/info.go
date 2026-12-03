// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"image/color"
	"math/big"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/catalog"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func infoValue(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func quoteSide(v *domain.Decimal, unit string) string {
	if v == nil || v.IsZero() {
		return "—"
	}
	return marketAmount(v, unit, false)
}

func (p *Renderer) quoteSummary(r portfolio.Row) {
	unit, q := marketUnit(r), r.Quote
	for i, field := range []struct {
		name, value string
		c           color.RGBA
	}{
		{"Открытие", marketAmount(q.Open, unit, false), ink},
		{"Минимум", marketAmount(q.Low, unit, false), ink},
		{"Максимум", marketAmount(q.High, unit, false), ink},
		{"За день", marketAmount(q.Change, unit, true), tone(q.Change)},
	} {
		x := 20 + i*154
		p.text(x, 333, 16, muted, field.name)
		p.number(x, 359, -18, 145, false, field.c, field.value)
	}
}

type infoCell struct{ name, value string }

func instrumentFields(r portfolio.Row) [8]infoCell {
	a := r.Asset
	kind := catalog.Kind(a.Type)
	if a.Type == "" {
		kind = "—"
	}
	lot := portfolio.Format(a.LotSize, 0, 6, false)
	if r.Params.TradeLotSize > 0 {
		lot = orderCount(r.Params.TradeLotSize, "шт.")
	} else if lot != "—" {
		lot += " шт."
	}
	step := "—"
	// A fixed tick is defined even when the last trade is absent.
	if r.Price != nil || a.MinStep > 0 {
		at := domain.Decimal("1")
		if a.MinStep == 0 {
			at = *r.Price
		}
		if v, err := order.Step(r, at); err == nil {
			step = portfolio.Format(&v, 0, 9, false)
		}
	} else if a.PriceStep != nil {
		step = "Переменный"
	}
	access := "—"
	if r.Params.IsTradable != nil {
		access = "Нет"
		if *r.Params.IsTradable {
			access = "Да"
		}
	}
	fields := [8]infoCell{
		{"Тип инструмента", kind}, {"ISIN", a.ISIN},
		{"Режим торгов", a.Board}, {"Валюта котировки", a.QuoteCurrency},
		{"Лот", lot}, {"Шаг цены", step},
		{"Торги на счёте", access}, {"В портфеле", volume(r)},
	}
	expiry := func(at *time.Time) string {
		if at == nil {
			return "—"
		}
		return at.In(chartMSK).Format("02.01.2006")
	}
	switch {
	case a.Bond != nil:
		fields[7] = infoCell{"Номинал", portfolio.Format(a.Bond.FaceValue, 0, 6, false)}
	case a.Option != nil:
		fields[6] = infoCell{"Экспирация", expiry(a.Option.ExpirationDate)}
		fields[7] = infoCell{"Страйк", portfolio.Format(a.Option.Strike, 0, 9, false)}
	case a.Future != nil:
		fields[6] = infoCell{"Экспирация", expiry(a.Future.ExpirationDate)}
		fields[7] = infoCell{"Размер контракта", portfolio.Format(a.Future.ContractSize, 0, 6, false)}
	case portfolio.OrdinaryPrice(a) && r.Params.TradeLotSize > 0:
		if price := portfolio.Rational(r.Price); price != nil && price.Sign() > 0 {
			amount := portfolio.ExactDecimal(price.Mul(price, big.NewRat(r.Params.TradeLotSize, 1)))
			fields[7] = infoCell{"Стоимость лота", marketAmount(amount, a.QuoteCurrency, false)}
		}
	}
	if portfolio.OrdinaryPrice(a) {
		buy := "Нет подтверждения"
		switch order.BuyAccess(r) {
		case order.AccessAllowed:
			buy = "Доступна"
		case order.AccessDenied:
			buy = "Недоступна"
		}
		fields[6] = infoCell{"Покупка на счёте", buy}
	}
	return fields
}

func (p *Renderer) instrumentInfo(m *app.Model) {
	r := m.Current()
	q, unit := r.Quote, marketUnit(r)
	w := &m.Market
	p.logo(19, 12)
	p.label(56, 36, -23, 375, ink, r.Ticker+" · "+r.Venue)
	star := w.Starred(r.Position.Symbol)
	p.marketStar(467, 26, star)
	status := "В избранное"
	if star {
		status = "В избранном"
	}
	p.text(490, 32, -17, gold, status)
	p.label(19, 67, 17, 600, muted, infoValue(instrumentName(r)))
	p.number(18, 107, -28, 300, false, ink, marketAmount(r.Price, unit, false))
	change := marketAmount(q.Change, unit, true)
	end := 620
	if pct := marketPercent(q); pct != "" && unit != "%" {
		pct = "(" + pct + ")"
		p.right(end, 105, -19, tone(q.Change), pct)
		end -= p.width(-19, pct) + 10
	}
	p.number(end, 105, -19, end-330, true, tone(q.Change), change)
	p.marketBadge(16, 123, 32, p.key("Q", "L1"))
	p.marketBadge(592, 123, 32, p.key("E", "R1"))
	for i, title := range []string{"О бумаге", "Торги"} {
		x, c, size := 56+i*266, muted, 17
		if i == m.InfoTab {
			c, size = ink, -17
			p.round(x, 117, 260, 37, 8, surface)
			p.box(x+37, 151, 186, 3, gold)
		}
		p.text(x+130-p.width(size, title)/2, 141, size, c, title)
	}
	fields := instrumentFields(r)
	if m.InfoTab == 1 {
		fields = [8]infoCell{
			{"Спрос", quoteSide(q.Bid, unit)}, {"Предложение", quoteSide(q.Ask, unit)},
			{"Открытие", marketAmount(q.Open, unit, false)}, {"Пред. закрытие", marketAmount(q.Close, unit, false)},
			{"Минимум", marketAmount(q.Low, unit, false)}, {"Максимум", marketAmount(q.High, unit, false)},
			{"Объём", portfolio.Format(q.Volume, 0, 4, false)}, {"Оборот", portfolio.Format(q.Turnover, 0, 2, false)},
		}
	}
	for i, v := range fields {
		x, y := 16+(i%2)*308, 164+(i/2)*58
		p.round(x, y, 300, 54, 8, surface)
		p.text(x+13, y+20, 15, muted, v.name)
		fg := ink
		if m.InfoTab == 0 && i == 6 && portfolio.OrdinaryPrice(r.Asset) {
			switch order.BuyAccess(r) {
			case order.AccessDenied:
				fg = chartDown
				p.marketLock(x+273, y+28)
			case order.AccessUnknown:
				fg = gold
			}
		}
		if m.InfoTab == 1 && v.value != "—" {
			if i == 0 {
				fg = chartUp
			} else if i == 1 {
				fg = chartDown
			}
		}
		p.number(x+13, y+44, -18, 274, false, fg, infoValue(v.value))
	}
	msg, c := "Время котировки неизвестно", muted
	if !q.Timestamp.IsZero() {
		msg = "Котировка " + q.Timestamp.In(chartMSK).Format("02.01.2006 · 15:04:05") + " МСК"
	} else if r.Price != nil && !r.FromQuote {
		msg = "Цена из снимка счёта"
	}
	buyErr := order.CheckAccess(r, order.Buy)
	switch {
	case w.Notice != "":
		msg, c = w.Notice, gold
	case w.SaveFailed:
		msg, c = "Не удалось сохранить списки на устройстве", chartDown
	case m.InfoTab == 0 && buyErr != nil && (portfolio.OrdinaryPrice(r.Asset) || order.BuyAccess(r) == order.AccessDenied):
		msg, c = buyErr.Error(), gold
	case m.TradePricesLoading:
		msg = "Загружаем данные"
		p.loadingDots(202, 414, m.Spinner, gold)
	case m.InfoTab == 0 && r.Asset.Symbol == "":
		msg, c = "Финам не вернул подробные данные по инструменту", gold
	case m.QuotesOffline:
		msg, c = "Котировки не обновляются", chartDown
	}
	p.label(19, 420, 16, 600, c, msg)
	action := "В избранное"
	if star {
		action = "Убрать"
	}
	p.footer("← →", "Вкладки", "X", action, p.key("Esc", "B"), "График", p.key("F1", "Start"), "Меню")
}

func (p *Renderer) infoHelp() {
	p.logo(19, 12)
	p.text(56, 37, -24, ink, "Об инструменте")
	p.round(16, 61, 608, 175, 10, surface)
	p.text(31, 92, -19, gold, "О бумаге")
	for i, line := range []string{
		"Тикер и площадка вместе определяют инструмент.",
		"Запрет покупки сам по себе не мешает продать свои бумаги.",
		"Стоимость лота указана без комиссии. Переменный шаг",
		"показан для текущей цены. Прочерк означает отсутствие данных.",
	} {
		p.label(31, 122+i*28, 17, 574, ink, line)
	}
	p.text(23, 270, -19, gold, "Торги")
	for i, line := range []string{
		"Спрос и предложение — лучшие цены покупателей и продавцов.",
		"Время котировки указано по Москве.",
		"Для облигаций Мосбиржи цены указаны в процентах",
		"от номинала, изменение — в процентных пунктах.",
	} {
		p.label(23, 302+i*29, 17, 594, ink, line)
	}
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
