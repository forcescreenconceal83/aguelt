package ui

import (
	"bytes"
	"strconv"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/analytics"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

func analyticsFixture() app.Model {
	m := app.Model{Page: app.Analytics, Accounts: []app.AccountCard{{Alias: "Основной"}}}
	a := &m.Analysis
	a.At = time.Date(2026, 12, 24, 12, 30, 0, 0, time.UTC)
	a.Snapshot = portfolio.Portfolio{
		Currency: "RUB", Equity: new(domain.Decimal("254380")),
		AvailableCash: new(domain.Decimal("229980")), UnrealizedProfit: new(domain.Decimal("-620")),
		Rows: []portfolio.Row{{
			Name: "ПАО «Сбербанк»", Ticker: "SBER", Currency: "RUB",
			Position: domain.Position{DailyPnL: new(domain.Decimal("-85"))},
		}},
	}
	a.InitialMargin, a.MaintenanceMargin = new(domain.Decimal("24400")), new(domain.Decimal("12200"))
	a.Days, a.Metric = 7, 1
	a.Result.Total = new(domain.Decimal("4380"))
	balance := 254590
	for i, change := range []int{0, -60, -120, -130, 35, -385, 240, 295, -85} {
		balance += change
		pt := analytics.Point{
			At: a.At.AddDate(0, 0, i-8), Value: new(domain.Decimal(strconv.Itoa(balance))), Added: new(domain.Decimal("0")),
		}
		if i > 0 {
			pt.Change = new(domain.Decimal(strconv.Itoa(change)))
		}
		a.Result.Points = append(a.Result.Points, pt)
	}
	a.Allocation.Groups[0] = []analytics.Slice{
		{Name: "Рубли", Value: "110000", Percent: "43.24"},
		{Name: "Фонд ликвидности", Value: "58000", Percent: "22.80"},
		{Name: "SBER", Value: "32000", Percent: "12.58"},
		{Name: "ОФЗ 26254", Value: "25000", Percent: "9.83"},
		{Name: "Роснефть", Value: "17600", Percent: "6.92"},
		{Name: "Аэрофлот", Value: "11780", Percent: "4.63"},
	}
	a.Allocation.Groups[2] = []analytics.Slice{{Name: "RUB", Value: "254380", Percent: "100"}}
	return m
}

func TestAnalyticsScreens(t *testing.T) {
	for _, pc := range []bool{false, true} {
		p, err := New(pc)
		if err != nil {
			t.Fatal(err)
		}
		m := analyticsFixture()
		a := &m.Analysis
		render := func(name string) {
			t.Helper()
			tradeFrame(t, p, &m, "analytics-"+name)
			if !m.Help && p.img.RGBAAt(75+181*a.Tab, 95) != gold {
				t.Fatal(name, "missing tab indicator")
			}
		}
		render("income")
		a.Metric, a.Day = 2, 3
		render("return")
		a.Metric, a.Day = 0, 0
		render("value")
		a.Tab = 1
		render("structure")
		if p.img.RGBAAt(225, 255) != allocationPalette[0] {
			t.Fatal("first sector should cover a quarter turn")
		}
		a.Index, a.Allocation.Approx = 2, true
		render("asset")
		a.Group = 2
		render("currency")
		a.Tab = 2
		render("parameters")
		snapshot := bytes.Clone(p.img.Pix)
		m.Portfolio.Equity = new(domain.Decimal("123"))
		if !bytes.Equal(snapshot, p.Draw(&m).Pix) {
			t.Fatal("live feed must not change the analysis snapshot")
		}
		m.Help = true
		render("help")
		m.Help = false
		a.Field, a.MaintenanceMargin = 4, nil
		a.Result = analytics.Result{TotalProblem: "Нет данных об операциях с момента открытия счёта."}
		render("incomplete")
		a.Tab, a.Loading, a.LoadingAssets = 0, true, true
		render("loading")
		snapshot = bytes.Clone(p.img.Pix)
		m.Spinner += 3
		if bytes.Equal(snapshot, p.Draw(&m).Pix) {
			t.Fatal("static progress indicator")
		}
		a.Loading, a.LoadingAssets = false, false
		render("empty")
	}
}

func TestAnalyticsLabels(t *testing.T) {
	if v := analyticsValue(new(domain.Decimal("-210")), "RUB", true, true); v != "≈ −210,00 ₽" {
		t.Fatal(v)
	}
	if v := analyticsValue(new(domain.Decimal("0.39")), "%", true, true); v != "≈ +0,39%" {
		t.Fatal(v)
	}
	if v := analyticsValue(nil, "RUB", true, true); v != "—" {
		t.Fatal(v)
	}
	m := analyticsFixture()
	a := &m.Analysis
	if name, detail := allocationLabel(a, "SBER"); name != "Сбербанк" || detail != "Сбербанк · SBER" {
		t.Fatal(name, detail)
	}
	a.Snapshot.Rows = append(a.Snapshot.Rows, portfolio.Row{Ticker: "SBER", Name: "Другой эмитент"})
	if name, _ := allocationLabel(a, "SBER"); name != "SBER" {
		t.Fatal("ambiguous ticker replaced", name)
	}
	rows := a.Allocation.Groups[0]
	if allocationBounds(rows[:5]) != nil {
		t.Fatal("an incomplete allocation was drawn as a full circle")
	}
	rows[0].Value = ""
	if allocationBounds(rows) != nil {
		t.Fatal("missing values should invalidate the allocation")
	}
}

func TestAnalyticsHistoryAndAllocationEdges(t *testing.T) {
	first := time.Date(2026, 12, 31, 0, 0, 0, 0, chartMSK)
	if !nextAnalyticsDay(first, first.Add(47*time.Hour)) || nextAnalyticsDay(first, first.Add(48*time.Hour)) {
		t.Fatal("only adjacent Moscow calendar days may be joined")
	}
	p, err := New(false)
	if err != nil {
		t.Fatal(err)
	}
	m := analyticsFixture()
	a := &m.Analysis
	a.Day, a.Days, a.Metric = 8, 30, 0
	a.Result.Points = nil
	for i := range 32 {
		v := new(domain.Decimal(strconv.Itoa(254380 - (31-i)*10)))
		a.Result.Points = append(a.Result.Points, analytics.Point{
			At: a.At.AddDate(0, 0, i-31), Value: v, Change: new(domain.Decimal("10")),
		})
	}
	a.Result.Points[0].Change = nil
	tradeFrame(t, p, &m, "analytics-month")
	// A missing point must break both the line and its fill near the centre.
	if p.img.RGBAAt(295, 301) == surface {
		t.Fatal("missing fill on continuous graph")
	}
	a.Result.Points[16].Value = nil
	tradeFrame(t, p, &m, "analytics-gap")
	if p.img.RGBAAt(295, 301) != surface {
		t.Fatal("fill across missing value")
	}
	a.Metric = 2
	tradeFrame(t, p, &m, "analytics-no-return")
	a.Tab, a.Index, a.Group = 1, 200, 1
	for range 10 {
		a.Allocation.Groups[1] = append(a.Allocation.Groups[1], analytics.Slice{
			Name: "Название для проверки переноса длинного текста", Value: "25438", Percent: "10",
		})
	}
	tradeFrame(t, p, &m, "analytics-scroll")
	if p.img.RGBAAt(300, 325) != gold {
		t.Fatal("last row should be visible when index exceeds group size")
	}
}
