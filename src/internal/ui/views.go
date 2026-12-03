// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func (p *Renderer) Draw(m *app.Model) *image.RGBA {
	p.box(0, 0, 640, 480, base)
	// Never composite a lock over a portfolio, login QR or exit dialog.
	if m.Security.Screen != app.SecurityNone {
		p.security(&m.Security, m.Spinner)
		return p.img
	}
	switch {
	case m.Menu.Open:
		p.navigation(m)
	case m.Book.Mode != 0:
		p.orderBook(m)
	case m.Page == app.Operations:
		if m.Help {
			p.operationsHelp()
		} else {
			p.operations(m)
		}
	case m.Page == app.Market:
		if m.Help {
			p.marketHelp(m)
		} else {
			p.market(m)
		}
	case m.Page == app.Analytics:
		if m.Help {
			p.analyticsHelp(m)
		} else {
			p.analytics(m)
		}
	case m.Interactive && (m.Page == app.Welcome || m.Page == app.EnterKey || m.Page == app.PairPhone):
		p.deviceLogin(m)
	case m.Help && m.Page == app.Welcome:
		p.connectHelp()
	case m.Ticket.Active() && m.Help:
		p.orderHelp()
	case m.Ticket.Active():
		p.orderTicket(m)
	case m.Page == app.Instrument && m.Depth.Active:
		if m.Help {
			p.depthHelp()
		} else {
			p.depth(m)
		}
	case m.Page == app.Instrument && m.Info:
		if m.Help {
			p.infoHelp()
		} else {
			p.instrumentInfo(m)
		}
	case m.Help:
		p.help(m)
	case m.Page == app.Welcome:
		p.welcome(m)
	case m.Page == app.Accounts:
		p.accounts(m)
	case m.Busy || m.Error != "":
		p.brand(true)
		msg := "Загружаем портфель…"
		if m.Error != "" {
			msg = m.Error
		}
		p.label(30, 228, -24, 580, ink, msg)
		if m.Busy {
			p.progress(30, 264, 460, m.Spinner)
			p.footer(p.key("Esc", "B"), "Отмена")
		} else {
			p.footer(p.key("R", "Y"), "Обновить", p.key("Esc", "B"), "К счетам")
		}
	case m.Page == app.Instrument && m.Selected() != "":
		p.instrument(m)
	case m.Page == app.Cash:
		p.cash(m)
	default:
		p.holdings(m)
	}
	if m.ConfirmLogout {
		if m.CanResume && m.Page == app.Accounts {
			p.exitMenu(m)
		} else {
			p.logoutDialog(m.ExitChoice == 1, m.Interactive, m.ExitError)
		}
	}
	return p.img
}

func (p *Renderer) logoutDialog(leave, interactive bool, problem string) {
	shade := image.NewUniform(color.RGBA{A: 176})
	draw.Draw(p.img, p.img.Bounds(), shade, image.Point{}, draw.Over)
	p.round(90, 112, 460, 214, 15, edge)
	p.round(91, 113, 458, 212, 14, surface)
	p.text(118, 159, -27, ink, "Выйти из Финама?")
	p.text(118, 196, 18, muted, "Вы вернётесь на экран входа.")
	note := "Ключ останется на устройстве."
	if interactive {
		note = "Для нового входа понадобится ключ."
	}
	if problem != "" {
		p.label(118, 221, 16, 405, chartDown, problem)
	} else {
		p.text(118, 221, 18, muted, note)
	}
	p.button(118, 250, 194, "Остаться", !leave)
	p.button(328, 250, 194, "Выйти", leave)
	p.footer("← →", "Выбор", p.key("Enter", "A"), "Подтвердить", p.key("Esc", "B"), "Отмена")
}

// Animate only placeholders visible on the current screen.
func Animating(m *app.Model) bool {
	if m.Security.Screen != app.SecurityNone {
		return m.Security.Busy
	}
	if m.Help || m.Menu.Open || m.ConfirmLogout {
		return false
	}
	if m.Book.Mode != 0 {
		return m.Book.Loading
	}
	if m.Ticket.Active() {
		return m.Ticket.Loading()
	}
	if m.Busy {
		return true
	}
	if m.Error != "" {
		return false
	}
	switch m.Page {
	case app.Market:
		if m.Market.Loading {
			return true
		}
		if !m.Market.Searching {
			for _, v := range m.Market.Visible() {
				if _, ok := m.History[app.Series{Symbol: v.Symbol, Period: "M5"}]; !ok {
					return true
				}
			}
		}
	case app.Operations:
		return m.Ops.Loading
	case app.Analytics:
		return m.Analysis.Loading || m.Analysis.LoadingAssets
	case app.Accounts:
		for _, card := range m.Accounts {
			if card.Loading {
				return true
			}
		}
	case app.Holdings:
		for i := m.Offset; i < min(m.Offset+app.PageSize, len(m.Portfolio.Rows)); i++ {
			s := m.Portfolio.Rows[i].Position.Symbol
			if _, ready := m.History[app.Series{Symbol: s, Period: "M5"}]; s != "" && !ready {
				return true
			}
		}
	case app.Instrument:
		if m.Depth.Active {
			return m.Depth.Problem == "" && m.Depth.Updated.IsZero()
		}
		if m.Info {
			return m.TradePricesLoading
		}
		if s := m.Selected(); s != "" {
			_, ready := m.History[app.Series{Symbol: s, Period: app.Periods[m.Period]}]
			return !ready || !m.Enlarged && m.TradePricesLoading && showsTradeButtons(m.Current())
		}
	}
	return false
}

func (p *Renderer) loadingDots(x, y, step int, accent color.RGBA) {
	for i := range 3 {
		// Two pulses per 16-frame cycle, spaced one quarter cycle apart.
		wave := (1 + math.Cos(float64(step-2*i)*math.Pi/4)) / 2
		brightness := 0.48 + 0.52*wave
		tint := func(v uint8) uint8 { return uint8(float64(v) * brightness) }
		c := color.RGBA{R: tint(accent.R), G: tint(accent.G), B: tint(accent.B), A: 255}
		r := 3 + int(math.Round(wave))
		p.round(x+(i-1)*13-r, y-r-int(math.Round(3*wave)), 2*r, 2*r, r, c)
	}
}

// Indeterminate progress. The server does not report a percentage.
func (p *Renderer) progress(x, y, width, step int) {
	p.round(x, y, width, 6, 3, edge)
	at := int((1 - math.Cos(math.Pi*float64(step)/8)) * 0.5 * float64(width-68))
	p.round(x+at, y, 68, 6, 3, gold)
}

func (p *Renderer) welcome(m *app.Model) {
	p.brand(m.ConfirmFull)
	// A custom motif of stacked candlesticks, separate from the data views.
	for i, h := range []int{56, 76, 45, 91, 64, 108, 76, 112} {
		x, y := 399+i*30, 238-i*13
		c := rgb(0x5c4226)
		if i%3 != 1 {
			c = rgb(0x9a6523)
		}
		if m.Busy {
			d := float64(m.Spinner-i*2) * math.Pi / 8
			h += int(12 * math.Cos(d))
			if math.Cos(d) > 0.65 {
				c = gold
			}
		} else if i == 7 {
			c = gold
		}
		p.box(x+8, y-h/2-24, 2, h+48, c)
		p.round(x, y-h/2, 18, h, 4, c)
	}
	p.text(26, 114, -16, gold, "ПОРТФЕЛЬ   /   ТОРГОВЛЯ")
	title := "Ваши инвестиции"
	a, b := "Позиции, цены и графики", "на одном экране."
	button := "Подключить Финам"
	switch {
	case m.Busy:
		title = "Входим в Финам"
		a = "Проверяем ключ из файла"
		b = "и доступ к счетам…"
	case m.ConfirmFull:
		title = "Вы подключены"
		a = "Финам принял ключ из файла."
		b = "Можно открыть список счетов."
		button = "К счетам"
	case m.Error != "":
		title = "Нет подключения"
		a = "Проверьте сеть и файл ключа."
		b = ""
		button = "Повторить"
	}
	p.text(24, 166, -36, ink, title)
	p.text(26, 209, 19, muted, a)
	p.text(26, 237, 19, muted, b)
	if m.Busy {
		p.progress(26, 302, 304, m.Spinner)
		p.text(26, 362, 17, muted, "После входа вы сможете выбрать счёт.")
		p.footer(p.key("Esc", "B"), "Отменить вход", p.key("F1", "Start"), "Помощь")
		return
	}
	p.button(26, 294, 302, p.key("Enter", "A")+"    "+button, true)
	extra := "Для входа используем ключ Финама из файла на устройстве."
	if m.Error != "" {
		extra = m.Error
	}
	if m.ConfirmFull {
		extra = "Ключ разрешает торговлю. Перед отправкой проверьте заявку."
	}
	p.label(26, 385, 17, 590, muted, extra)
	back := "Выход"
	if m.ConfirmFull {
		back = "Выйти…"
	}
	p.footer(p.key("Enter", "A"), "Дальше", p.key("Esc", "B"), back, p.key("F1", "Start"), "Помощь")
}

func accountAmount(card app.AccountCard) string {
	amount := portfolio.Format(card.Equity, 2, 2, false)
	if amount != "—" && card.EquityCurrency == "RUB" {
		return amount + " ₽"
	}
	return amount
}

// Show the number only once when it doubles as the account name.
func accountLabels(card app.AccountCard) (name, number string) {
	alias := strings.TrimSpace(card.Alias)
	if alias == "" || alias == card.Number {
		return card.Number, ""
	}
	return alias, card.Number
}

func (p *Renderer) accounts(m *app.Model) {
	p.brand(true)
	p.text(23, 102, -29, ink, "Выберите счёт")
	p.right(614, 100, 17, muted, fmt.Sprintf("%d / %d", m.Account+1, len(m.Accounts)))
	start := max(0, m.Account-2)
	for i := start; i < min(start+3, len(m.Accounts)); i++ {
		y := 126 + (i-start)*90
		active := i == m.Account
		card := m.Accounts[i]
		p.selection(y, 81, active)
		c := ink
		if active {
			c = gold
		}
		name, detail := accountLabels(card)
		if card.Kind != "" && detail != "" {
			detail = card.Kind + " · " + detail
		} else if detail == "" {
			detail = card.Kind
		}
		baseline := y + 49
		if detail != "" {
			baseline = y + 34
			p.number(35, y+61, 17, 306, false, muted, detail)
		}
		if name == card.Number {
			p.number(35, baseline, -23, 306, false, c, name)
		} else {
			p.label(35, baseline, -23, 306, c, name)
		}
		switch {
		case card.Loading:
			p.progress(449, y+38, 152, m.Spinner)
		case card.Failed:
			p.right(601, y+47, 17, gold, "Не удалось обновить")
		default:
			p.number(601, y+49, -23, 248, true, ink, accountAmount(card))
		}
	}
	note := "Оценка включает деньги и стоимость открытых позиций."
	if m.LabelsFailed {
		note = "Не удалось прочитать подписи из accounts.json."
	}
	p.label(23, 412, 17, 600, muted, note)
	exit := "Выйти…"
	if m.CanResume {
		exit = "Выход…"
	}
	p.footer("↑ ↓", "Выбор", p.key("Enter", "A"), "Портфель", p.key("R", "Y"), "Обновить", p.key("F1", "Start"), "Меню", p.key("Esc", "B"), exit)
}

func (p *Renderer) selection(y, h int, active bool) {
	if active {
		p.round(16, y, 608, h, 9, gold)
		p.round(18, y+2, 604, h-4, 7, focus)
	} else {
		p.round(16, y, 608, h, 9, surface)
	}
}

func (p *Renderer) head(m *app.Model, title string) {
	p.logo(19, 10)
	stamp := "Снимок " + m.Updated.Format("15:04:05")
	status, tone := "", gold
	accountFailed := m.AccountOffline && !m.AccountRetrying
	quotesFailed := m.QuotesOffline && !m.QuotesRetrying
	switch {
	case accountFailed || quotesFailed:
		status, tone = sources(accountFailed, quotesFailed)+" · нет обновлений", chartDown
	case m.AccountRetrying || m.QuotesRetrying:
		status = "Обновляем " + strings.ToLower(sources(m.AccountRetrying, m.QuotesRetrying)) + "…"
	case m.AccountPolling || m.QuotesPolling:
		status = sources(m.AccountPolling, m.QuotesPolling) + " · раз в 15 с"
	case m.AccountStreaming && m.QuotesStreaming:
		status, tone = "Счёт и цены · поток", chartUp
		stamp = "Счёт " + m.Updated.Format("15:04:05")
	}
	end := 605 - p.width(16, stamp)
	if status == "" {
		p.right(621, 33, 16, muted, stamp)
	} else {
		end = 605 - max(p.width(14, stamp), p.width(-14, status))
		p.right(621, 21, 14, muted, stamp)
		p.right(621, 41, -14, tone, status)
	}
	var name string
	if m.Account >= 0 && m.Account < len(m.Accounts) {
		name, _ = accountLabels(m.Accounts[m.Account])
	}
	if m.Page == app.Holdings {
		end -= 104
		p.round(end+10, 12, 90, 30, 7, focus)
		p.round(end+15, 16, 22, 22, 5, gold)
		p.text(end+21, 32, -14, base, "Y")
		p.text(end+42, 33, -15, gold, "Рынок")
	}
	x := 56 + min(242, p.width(-24, title)) + 18
	if name != "" && x+p.width(-16, name) > end {
		p.label(56, 23, -20, end-56, ink, title)
		p.label(56, 43, -15, end-56, muted, name)
		return
	}
	p.label(56, 35, -24, min(242, end-56), ink, title)
	p.text(x, 33, -16, muted, name)
}

func sources(account, quotes bool) string {
	if account && quotes {
		return "Счёт и цены"
	}
	if account {
		return "Счёт"
	}
	return "Цены"
}

func (p *Renderer) connectHelp() {
	p.brand(false)
	p.text(24, 101, -26, ink, "Как подключиться")
	lines := []string{
		"1. Откройте api.finam.ru/tokens на компьютере.",
		"2. Выберите счета и права доступа для ключа.",
		"3. Сохраните ключ одной строкой в файле finam.txt.",
		"Папка в Windows",
		"%LOCALAPPDATA%\\Finambernic\\private",
		"4. Вернитесь назад и нажмите Enter. Выберите счёт.",
	}
	if !p.pc {
		lines[0] = "1. Откройте api.finam.ru/tokens на телефоне."
		lines[2] = "3. Введите ключ с помощью экранной клавиатуры"
		lines[3] = "или передайте его с телефона по QR-коду."
		lines[4] = "Подходит и ключ с полным доступом."
		lines[5] = "4. Нажмите A и выберите счёт."
	}
	for i, s := range lines {
		c := ink
		if i == 4 {
			c = gold
		}
		p.label(24, 148+i*40, 19, 590, c, s)
	}
	p.text(24, 407, 16, muted, "В файле ключ хранится открытым текстом. Ограничьте доступ.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}

func (p *Renderer) help(m *app.Model) {
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "Управление")
	if m.Page == app.Accounts {
		for i, row := range [][2]string{
			{"↑ ↓", "Выбрать счёт"},
			{p.key("Enter", "A"), "Открыть портфель"},
			{p.key("R", "Y"), "Обновить оценку счетов"},
			{p.key("F1", "Start"), "Открыть меню"},
			{p.key("F1, Q", "Start, L1"), "Настройки безопасности и звука"},
			{p.key("Esc", "B"), "Выйти или закрыть приложение"},
		} {
			p.text(24, 91+42*i, -18, gold, row[0])
			p.text(140, 91+42*i, 18, ink, row[1])
		}
		p.text(24, 382, 17, muted, "Остальные разделы станут доступны после выбора счёта.")
		p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
		return
	}
	lines := [][2]string{
		{"↑ ↓", "Выбор строки"},
		{"← →", "Листать портфель по четыре строки"},
		{p.key("Enter", "A"), "Открыть карточку бумаги"},
		{"X", "За день / За всё время"},
		{p.key("Q / E", "L1 / R1"), "Из портфеля — деньги / аналитика"},
		{p.key("R", "Y"), "Заново загрузить портфель и котировки"},
		{p.key("O", "Select"), "Открыть список заявок"},
		{p.key("Esc", "B"), "Назад · в списке счетов — запрос на выход"},
	}
	if m.Page == app.Holdings {
		lines[5] = [2]string{"Y", "Открыть рынок, поиск и избранное"}
		lines[7] = [2]string{p.key("R", "Start, Y"), "Обновить портфель и котировки"}
	}
	if m.Page == app.Instrument {
		lines[0] = [2]string{"← →", "Переключить период графика"}
		if m.Enlarged {
			lines = [][2]string{
				lines[0],
				{p.key("X", "L1"), "Линия или свечи"},
				{p.key("Enter / Esc", "X / B"), "Вернуться к деталям бумаги"},
				lines[6],
				{p.key("F1", "Start"), "Открыть меню"},
			}
		} else {
			lines[1] = [2]string{"↓", "Биржевой стакан выбранной бумаги"}
			lines[2] = [2]string{p.key("Enter", "X"), "Увеличить график"}
			lines[3] = [2]string{p.key("Q", "L1"), "Линия или свечи"}
			lines[4] = [2]string{p.key("E", "R1"), "Информация о бумаге и добавление в избранное"}
			lines[5] = [2]string{p.key("X / Y", "Y / A"), "Открыть форму покупки / продажи"}
			lines[7] = [2]string{p.key("Esc", "B"), "Вернуться к списку бумаг"}
		}
	}
	for i, pair := range lines {
		y := 69 + i*32
		p.text(24, y, -17, gold, pair[0])
		p.label(118, y, 17, 495, ink, pair[1])
	}
	if m.Page == app.Instrument && !m.Enlarged {
		p.marketLock(32, 315)
		p.text(52, 321, 16, ink, "Операция недоступна на этом счёте. Подробности в «Инфо».")
		p.text(24, 344, 16, muted, "Без подтверждения Финама кнопка остаётся неактивной.")
	} else if m.Page == app.Instrument {
		p.text(24, 321, 16, muted, "Чтобы открыть стакан, сверните график и нажмите ↓.")
	} else {
		p.text(24, 321, 16, muted, "Доход учитывает только открытые позиции.")
		p.text(24, 344, 16, muted, "«За всё время» — с начала каждой текущей позиции.")
	}
	if m.AccountReason != "" || m.QuotesReason != "" {
		for i, s := range []struct {
			name, reason string
			polling      bool
		}{{"Счёт", m.AccountReason, m.AccountPolling}, {"Цены", m.QuotesReason, m.QuotesPolling}} {
			if s.reason == "" {
				continue
			}
			msg := "данные могут устареть"
			if s.polling {
				msg = "резервное обновление каждые ~15 с"
			}
			p.label(24, 381+i*25, 16, 592, gold, s.name+" · "+s.reason+" · "+msg)
		}
	} else {
		p.text(24, 378, 16, muted, "Под ценой — время котировки (МСК) или источник «счёт».")
		p.text(24, 403, 16, muted, "Прочерк — нет данных или нельзя надёжно оценить позицию.")
	}
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}

func (p *Renderer) operationsHelp() {
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "История операций")
	for i, row := range [][2]string{
		{p.key("Q / E", "L1 / R1"), "Сегодня, 7, 30 или 90 дней, включая сегодня"},
		{"↑ ↓", "Выбрать операцию или поле фильтра"},
		{"← →", "Листать по четыре строки или изменить фильтр"},
		{p.key("Enter", "A"), "Детали операции · в фильтрах вернуться к списку"},
		{"X", "Фильтры · в деталях показать операции по бумаге"},
		{p.key("R", "Y"), "Обновить список · в фильтрах сбросить выбор"},
		{p.key("Esc", "B"), "Назад"},
	} {
		p.text(24, 83+i*35, -17, gold, row[0])
		p.label(114, 83+i*35, 18, 503, ink, row[1])
	}
	p.text(24, 337, 16, muted, "Даты и время указаны по Москве. Сверху — свежие операции.")
	p.text(24, 365, 16, muted, "Комиссия в деталях сделки может входить в отдельное")
	p.text(24, 387, 16, muted, "списание по счёту. Не складывайте их повторно.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}

func (p *Renderer) orderHelp() {
	p.logo(19, 10)
	p.text(56, 35, -24, ink, "Как подать заявку")
	for i, item := range [][2]string{
		{p.key("Q / E", "L1 / R1"), "Выбрать тип заявки. Срок действия — день"},
		{"↑ ↓", "Выбрать поле. При покупке ↑ от лотов ведёт к займу"},
		{"← →", "Изменить значение или выбрать действие"},
		{p.key("Enter", "A"), "Ввод по цифрам или смена режима займа"},
		{"X", "Далее → обновить данные и перейти к подтверждению"},
		{p.key("Esc", "B"), "Отменить ввод или вернуться назад"},
	} {
		p.text(24, 84+i*37, -17, gold, item[0])
		p.text(120, 84+i*37, 17, ink, item[1])
	}
	p.round(16, 300, 608, 122, 10, surface)
	p.text(31, 332, -18, gold, "Проверьте счёт, сторону, количество и цену.")
	p.text(31, 364, 16, ink, "Выберите «Отправить» кнопкой →. Удерживайте "+p.key("Enter", "A")+" 1 с.")
	p.text(31, 393, 16, muted, "Если отпустить кнопку раньше, заявка не уйдёт.")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
