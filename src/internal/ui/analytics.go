// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/analytics"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func analyticsValue(v *domain.Decimal, unit string, signed, estimate bool) string {
	s := portfolio.Format(v, 2, 2, signed)
	if s == "—" {
		return s
	}
	if estimate {
		s = "≈ " + s
	}
	switch unit {
	case "":
		return s
	case "%":
		return s + "%"
	case "RUB":
		unit = "₽"
	}
	return s + " " + unit
}

func analyticsDate(at time.Time) string {
	if at.IsZero() {
		return "—"
	}
	at = at.In(chartMSK)
	month := [...]string{"янв", "фев", "мар", "апр", "май", "июн", "июл", "авг", "сен", "окт", "ноя", "дек"}
	return strconv.Itoa(at.Day()) + " " + month[at.Month()-1]
}

// Today's point can be an intraday snapshot while older points use midnight.
func nextAnalyticsDay(previous, current time.Time) bool {
	want := previous.In(chartMSK).AddDate(0, 0, 1)
	got := current.In(chartMSK)
	return want.Year() == got.Year() && want.YearDay() == got.YearDay()
}

func (p *Renderer) analytics(m *app.Model) {
	a := &m.Analysis
	p.logo(19, 13)
	p.text(56, 38, -24, ink, "Аналитика")
	if m.Account >= 0 && m.Account < len(m.Accounts) {
		name, _ := accountLabels(m.Accounts[m.Account])
		p.label(205, 34, 16, 185, muted, name)
	}
	if !a.At.IsZero() {
		p.right(478, 34, 15, muted, a.At.In(chartMSK).Format("15:04 МСК"))
	}
	help := p.key("F1", "Start")
	p.round(499, 14, 53, 26, 5, edge)
	p.text(525-p.width(-14, help)/2, 32, -14, gold, help)
	p.text(560, 33, 15, ink, "Меню")

	tab := min(2, max(0, a.Tab))
	p.box(0, 97, 640, 1, edge)
	for i, key := range []string{p.key("Q", "L1"), p.key("E", "R1")} {
		x := 16 + i*577
		p.round(x, 63, 31, 26, 5, edge)
		p.text(x+(31-p.width(-14, key))/2, 81, -14, gold, key)
	}
	for i, name := range []string{"Динамика", "Структура", "Параметры"} {
		x, c, size := 51+i*181, muted, 18
		if i == tab {
			p.box(x, 55, 174, 42, surface)
			p.box(x+17, 94, 140, 4, gold)
			c, size = ink, -18
		}
		p.text(x+(174-p.width(size, name))/2, 83, size, c, name)
	}
	keys := []string{"↑ ↓", "Параметр"}
	switch tab {
	case 0:
		p.analyticsHistory(m)
		keys = []string{"← →", "День", "↑ ↓", "Период", "X", "Показатель"}
	case 1:
		p.analyticsAllocation(m)
		keys = []string{"↑ ↓", "Выбор", "X", "Группировка"}
	case 2:
		p.analyticsParameters(m)
	}
	if !a.Loading && !a.LoadingAssets {
		keys = append(keys, p.key("R", "Y"), "Обновить")
	}
	p.footer(append(keys, p.key("Esc", "B"), "Назад")...)
}

func (p *Renderer) analyticsOptions(names []string, selected int) {
	x := 16
	for i, name := range names {
		size, bg, fg := 16, surface, muted
		if i == selected {
			size, bg, fg = -16, gold, base
		}
		w := p.width(-16, name) + 21
		p.round(x, 107, w, 34, 7, bg)
		p.text(x+(w-p.width(size, name))/2, 130, size, fg, name)
		x += w + 5
	}
}

func (p *Renderer) analyticsNotice(title, detail string, loading bool, spinner int) {
	p.round(16, 156, 608, 273, 12, surface)
	p.label(24, 253, -23, 592, ink, title)
	if loading {
		p.progress(24, 282, 592, spinner)
	} else {
		p.orderHint(295, 17, muted, detail)
	}
}

func (p *Renderer) analyticsHistory(m *app.Model) {
	a := &m.Analysis
	p.analyticsOptions([]string{"Оценка", "Доход", "Доходность"}, a.Metric)
	period := "7 дней + сегодня"
	if a.Days == 30 {
		period = "30 дней + сегодня"
	}
	p.round(421, 107, 203, 34, 7, surface)
	p.text(432, 130, -16, ink, period)
	p.right(614, 130, -15, gold, "↑↓")
	if a.Loading {
		p.analyticsNotice("Восстанавливаем историю счёта", "", true, m.Spinner)
		return
	}
	points := a.Series()
	if len(points) == 0 || a.Result.ChartProblem != "" {
		problem := a.Result.ChartProblem
		if problem == "" && a.Metric == 2 && len(a.Result.Points) > 1 {
			problem = "Не хватает данных для расчёта доходности."
		}
		if problem == "" {
			problem = "За выбранный период не хватает данных."
		}
		p.analyticsNotice("Динамика недоступна", problem, false, 0)
		return
	}
	index := len(points) - 1 - min(len(points)-1, max(0, a.Day))
	selected := points[index]
	unit, c := "RUB", ink
	if a.Metric != 0 {
		c = tone(selected.Value)
	}
	if a.Metric == 2 {
		unit = "%"
	}
	dates := analyticsDate(selected.At)
	if index != 0 && a.Metric != 0 {
		dates = analyticsDate(points[0].At) + " – " + dates
	}
	p.text(17, 165, 16, muted, dates)
	p.number(17, 198, -27, 351, false, c, analyticsValue(selected.Value, unit, a.Metric != 0, true))
	p.right(624, 168, 15, muted, analyticsDate(selected.At)+" · за день")
	p.number(624, 194, -18, 245, true, tone(selected.Change), analyticsValue(selected.Change, "RUB", true, true))
	p.analyticsGraph(points, index)
}

func (p *Renderer) analyticsGraph(points []analytics.Point, selected int) {
	p.round(16, 211, 608, 218, 11, surface)
	scale := chartSeries{first: -1}
	maxChange := 0.0
	for i, pt := range points {
		if v := chartNumber(pt.Value); !math.IsNaN(v) {
			if scale.first < 0 {
				scale.first, scale.high, scale.low = i, v, v
			}
			scale.high, scale.low = max(scale.high, v), min(scale.low, v)
		}
		if v := chartNumber(pt.Change); !math.IsNaN(v) {
			maxChange = max(maxChange, math.Abs(v))
		}
	}
	if scale.first < 0 {
		p.text(34, 316, 18, muted, "Нет значений для графика")
		return
	}
	selected = max(0, min(len(points)-1, selected))
	ticks := []float64{scale.high}
	if scale.high != scale.low {
		ticks = append(ticks, scale.low/2+scale.high/2, scale.low)
	}
	plot := image.Rect(36, 228, 559, 316)
	for _, v := range ticks {
		label := chartPrice(v, scale.high-scale.low)
		if scale.high-scale.low >= 100 && math.Abs(v) < 1e9 {
			label = strconv.FormatFloat(v, 'f', 0, 64)
		}
		y := int(math.Round(scale.y(plot, v)))
		p.number(615, y+5, 14, 88, true, muted, label)
		plot.Max.X = min(plot.Max.X, 601-p.width(14, label))
	}
	for _, v := range ticks {
		y := int(math.Round(scale.y(plot, v)))
		for x := plot.Min.X; x < plot.Max.X; x += 7 {
			p.box(x, y, 3, 1, chartGrid)
		}
	}
	p.number(34, 335, 14, 200, false, muted, "За день, ₽")
	const baseline = 375
	p.box(30, baseline, plot.Max.X-10, 1, rgb(0x454954))
	n := len(points)
	step := float64(plot.Dx()) / float64(max(1, n-1))
	xAt := func(i int) int {
		if n == 1 {
			return plot.Min.X + plot.Dx()/2
		}
		return plot.Min.X + int(math.Round(float64(i)*step))
	}
	pointer := xAt(selected)
	for y := 223; y <= 402; y += 7 {
		if pointer >= 31 && pointer < 114 && y >= 317 && y < 339 {
			continue
		}
		p.box(pointer, y, 1, 4, rgb(0xc39538))
	}
	curve := rgb(0x65aaff)
	lastX, lastY := 0, 0.0
	previous := false
	for i, pt := range points {
		x := xAt(i)
		v := chartNumber(pt.Value)
		valid := !math.IsNaN(v)
		if valid {
			y := scale.y(plot, v)
			// A gap in daily history must break the line and its area fill.
			if previous && x > lastX && nextAnalyticsDay(points[i-1].At, pt.At) {
				for col := lastX; col < x; col++ {
					top := lastY + float64(col-lastX)*(y-lastY)/float64(x-lastX)
					for row := int(math.Ceil(top)); row < plot.Max.Y; row++ {
						chartBlend(p.img, col, row, curve, 62*(plot.Max.Y-row)/plot.Dy())
					}
				}
				chartStroke(p.img, float64(lastX), lastY, float64(x), y, 1, curve)
			} else {
				chartStroke(p.img, float64(x), y, float64(x), y, 1.5, curve)
			}
			lastX, lastY = x, y
		}
		previous = valid
		change := chartNumber(pt.Change)
		if math.IsNaN(change) {
			continue
		}
		half := min(19, max(1, int(step/4)))
		if change == 0 {
			p.box(x-half, baseline, 2*half+1, 1, muted)
			continue
		}
		h := max(1, int(math.Round(math.Abs(change)/maxChange*25)))
		y, c := baseline-h, chartUp
		if change < 0 {
			y, c = baseline+1, chartDown
		}
		if i != selected {
			c = rgb(0x30a98b)
			if change < 0 {
				c = rgb(0xce606f)
			}
		}
		p.round(x-half, y, 2*half+1, h, min(2, h/2, half), c)
	}
	if v := chartNumber(points[selected].Value); !math.IsNaN(v) {
		x, y := float64(pointer), scale.y(plot, v)
		chartStroke(p.img, x, y, x, y, 5, surface)
		chartStroke(p.img, x, y, x, y, 3.5, gold)
	}
	for i := range min(n, 5) {
		at := int(math.Round(float64(i*(n-1)) / float64(max(1, min(4, n-1)))))
		name := analyticsDate(points[at].At)
		x := max(33, min(xAt(at)-p.width(14, name)/2, plot.Max.X+14-p.width(14, name)))
		p.text(x, 423, 14, muted, name)
	}
}

var allocationPalette = [...]color.RGBA{
	rgb(0x9574e9), rgb(0x82bcf5), rgb(0x31c5b6), rgb(0xffba52),
	rgb(0xf17e91), rgb(0xc0cf72), rgb(0xa6a7ef), rgb(0x78d0a6),
}

func allocationPercent(s analytics.Slice) string {
	pct := portfolio.Format(&s.Percent, 1, 2, false)
	if pct == "—" {
		return pct
	}
	if pct == "0,0" && chartNumber(&s.Value) > 0 {
		return "<0,01%"
	}
	return pct + "%"
}

// Each listing keeps its own segment, even when two venues share a ticker.
func allocationLabel(a *app.Analysis, name string) (short, full string) {
	if a.Group == 0 && name != "" {
		for _, row := range a.Snapshot.Rows {
			if row.Ticker == name {
				if short != "" {
					return name, name
				}
				short = positionName(row)
			}
		}
		if short != "" && short != name {
			return short, short + " · " + name
		}
	}
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		name = "—"
	}
	return compactIssuer(name), name
}

// Angles are drawing coordinates only. Do not rescale an incomplete set
// of holdings into a full circle or substitute zero for missing weights.
func allocationBounds(rows []analytics.Slice) []float64 {
	ends := make([]float64, len(rows))
	total := 0.0
	for i := range rows {
		share := chartNumber(&rows[i].Percent)
		value := chartNumber(&rows[i].Value)
		if math.IsNaN(share) || share < 0 || share > 100 || math.IsNaN(value) || value <= 0 {
			return nil
		}
		total += share
		ends[i] = total / 100
	}
	if math.Abs(total-100) > 0.00001 {
		return nil
	}
	return ends
}

func (p *Renderer) allocationRing(ends []float64, index int) {
	const cx, cy = 135, 255
	for dy := -105; dy <= 105; dy++ {
		for dx := -105; dx <= 105; dx++ {
			dist := dx*dx + dy*dy
			if dist < 78*78 || dist > 106*106 {
				continue
			}
			frac := math.Atan2(float64(dx), -float64(dy)) / (2 * math.Pi)
			if frac < 0 {
				frac++
			}
			i := sort.Search(len(ends), func(i int) bool { return ends[i] > frac })
			if i == len(ends) {
				continue
			}
			inner := 81.0
			if i == index {
				inner = 79
			}
			r := math.Sqrt(float64(dist))
			alpha := min(1.0, 105.5-r, r-inner+0.5)
			if alpha > 0 {
				chartBlend(p.img, cx+dx, cy+dy, allocationPalette[i%len(allocationPalette)], int(alpha*255))
			}
		}
	}
}

func (p *Renderer) analyticsAllocation(m *app.Model) {
	a := &m.Analysis
	group := min(2, max(0, a.Group))
	p.analyticsOptions([]string{"Инструмент", "Тип", "Валюта"}, group)
	if a.LoadingAssets {
		p.analyticsNotice("Получаем данные о бумагах", "", true, m.Spinner)
		return
	}
	rows := a.Allocation.Groups[group]
	bounds := allocationBounds(rows)
	if problem := a.Allocation.Problem; problem != "" || len(bounds) == 0 {
		if problem == "" {
			problem = "Не хватает данных для расчёта всех долей."
		}
		p.analyticsNotice("Структура недоступна", problem, false, 0)
		return
	}
	index := max(0, min(a.Index, len(rows)-1))
	const visible = 6
	info := analyticsDate(a.At)
	if a.Allocation.Approx {
		info = "≈ Оценка"
	}
	if len(rows) > visible {
		info += fmt.Sprintf("  ·  %d / %d", index+1, len(rows))
	}
	p.right(624, 130, 16, muted, info)
	p.allocationRing(bounds, index)
	chosen := rows[index]
	p.text(135-p.width(16, "Доля")/2, 242, 16, muted, "Доля")
	share := allocationPercent(chosen)
	p.text(135-p.width(-28, share)/2, 278, -28, allocationPalette[index%len(allocationPalette)], share)
	start := min(max(0, len(rows)-visible), max(0, index-2))
	for i := start; i < min(len(rows), start+visible); i++ {
		row := rows[i]
		y := 150 + (i-start)*35
		if index == i {
			p.round(267, y, 357, 33, 8, gold)
			p.round(268, y+1, 355, 31, 7, focus)
		} else {
			p.round(267, y, 357, 33, 8, surface)
		}
		chartStroke(p.img, 285, float64(y+16), 285, float64(y+16), 6, allocationPalette[i%len(allocationPalette)])
		label, _ := allocationLabel(a, row.Name)
		p.label(299, y+22, -16, 220, ink, label)
		p.number(611, y+22, -16, 85, true, ink, allocationPercent(row))
	}
	p.round(16, 369, 608, 60, 10, surface)
	_, label := allocationLabel(a, chosen.Name)
	p.label(31, 392, 16, 336, muted, label)
	p.number(31, 417, -18, 336, false, gold, analyticsValue(&chosen.Value, a.Snapshot.Currency, false, a.Allocation.Approx))
	p.right(610, 392, 16, muted, "Весь счёт")
	p.number(610, 417, -18, 234, true, ink, analyticsValue(a.Snapshot.Equity, a.Snapshot.Currency, false, false))
}

func (p *Renderer) analyticsParameters(m *app.Model) {
	a := &m.Analysis
	account := a.Snapshot
	unit := account.Currency
	p.round(16, 107, 608, 71, 11, surface)
	p.box(328, 115, 1, 55, edge)
	p.text(31, 131, 16, muted, "Доход за всё время")
	if a.Loading {
		p.loadingDots(71, 158, m.Spinner, gold)
	} else {
		p.number(31, 165, -25, 283, false, tone(a.Result.Total), analyticsValue(a.Result.Total, "RUB", true, true))
	}
	p.text(348, 131, 16, muted, "По открытым позициям")
	p.number(348, 165, -25, 262, false, tone(account.UnrealizedProfit), analyticsValue(account.UnrealizedProfit, unit, true, false))
	daily, currency := account.PositionResult(false)
	fields := []struct {
		name           string
		value          *domain.Decimal
		currency, hint string
	}{
		{"Оценка счёта", account.Equity, unit, "Текущая стоимость бумаг и денег на счёте."},
		{"Результат за день", daily, currency, "Доход за сегодня только по открытым позициям."},
		{"Свободно", account.AvailableCash, unit, "Свободное обеспечение с учётом маржи."},
		{"Начальная маржа", a.InitialMargin, unit, "Обеспечение, необходимое для открытия позиций."},
		{"Минимальная маржа", a.MaintenanceMargin, unit, "Минимальное обеспечение для удержания позиций."},
	}
	selected := min(len(fields)-1, max(0, a.Field))
	for i, field := range fields {
		y := 189 + i*41
		p.selection(y, 38, i == selected)
		fg, c := ink, ink
		if i == selected {
			fg = gold
		}
		if i == 1 {
			c = tone(field.value)
		}
		p.text(29, y+25, -17, fg, field.name)
		p.number(611, y+25, -17, 337, true, c, analyticsValue(field.value, field.currency, i == 1, false))
	}
	if a.Result.TotalProblem != "" && !a.Loading {
		p.label(18, 410, 15, 604, gold, a.Result.TotalProblem)
		p.label(18, 430, 15, 604, muted, fields[selected].hint)
	} else {
		p.label(18, 423, 16, 604, muted, fields[selected].hint)
	}
}

func (p *Renderer) analyticsHelp(m *app.Model) {
	p.logo(19, 13)
	p.text(56, 38, -24, ink, "Как читать аналитику")
	p.round(16, 59, 608, 185, 10, surface)
	p.text(31, 88, -19, gold, "≈ Расчётные данные")
	for i, line := range []string{
		"От текущей оценки счёта идём назад по сделкам, операциям",
		"и дневным свечам. По облигациям нет истории накопленного",
		"купонного дохода (НКД), поэтому оценка приблизительная.",
		"Доходность за период (TWR) учитывает ввод и вывод денег.",
		"Столбцы под графиком показывают доход за день в рублях.",
	} {
		p.label(31, 119+26*i, 17, 574, ink, line)
	}
	p.text(24, 277, -19, gold, "Параметры счёта")
	p.text(24, 305, 17, ink, "Доход за всё время — оценка до удержания налога.")
	p.text(24, 332, 17, ink, "Результат за день относится к открытым позициям.")
	p.text(24, 359, 17, ink, "Прочерк означает, что для расчёта не хватает данных.")
	p.text(24, 408, 16, muted, p.key("Q / E", "L1 / R1")+"  ·  Вкладки     "+p.key("R", "Y")+"  ·  Обновить снимок и расчёты")
	p.footer(p.key("Esc", "B"), "Назад", p.key("F1", "Start"), "Закрыть подсказку")
}
