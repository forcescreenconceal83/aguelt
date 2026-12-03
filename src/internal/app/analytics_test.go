// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/analytics"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func TestAnalysisEntryAndReturn(t *testing.T) {
	m := Model{
		Page: Holdings, ViewOnly: true, Account: 1, Index: 4, Offset: 1, CashIndex: 1, Total: true,
		Portfolio: samplePortfolio("a", "b", "c", "d", "e"), Updated: time.Unix(100, 0),
	}
	press(t, &m, Prev, None, Cash)
	press(t, &m, Next, None, Holdings)
	press(t, &m, Next, FetchAnalysis, Analytics)
	a := &m.Analysis
	if a.Tab != 0 || a.Metric != 1 || a.Days != 7 || !a.Loading || !a.LoadingAssets ||
		!a.At.Equal(m.Updated) || !reflect.DeepEqual(a.Snapshot, m.Portfolio) {
		t.Fatal("expected seven days of income for the current snapshot")
	}
	// A live update can move the selected holding while analysis is open.
	m.SetPortfolio(samplePortfolio("a", "e", "b", "c", "d", "f"))
	m.Updated = time.Unix(200, 0)
	if len(a.Snapshot.Rows) != 5 || !a.At.Equal(time.Unix(100, 0)) {
		t.Fatal("live portfolio replaced the analytics snapshot")
	}
	press(t, &m, Back, None, Holdings)
	if m.Account != 1 || m.Selected() != "e" || m.Index != 1 || m.Offset != 1 || m.CashIndex != 1 || !m.Total {
		t.Fatal("leaving analysis lost the account, selected instrument or portfolio preferences")
	}
	if !reflect.DeepEqual(m.Analysis, Analysis{}) {
		t.Fatal("leaving during loading retained analytics state")
	}
	press(t, &m, Next, FetchAnalysis, Analytics)
	if !m.Analysis.At.Equal(m.Updated) || len(m.Analysis.Snapshot.Rows) != 6 {
		t.Fatal("reopening reused the previous snapshot")
	}
	m.Analysis.InitialMargin = new(domain.Decimal("123"))
	m.Analysis.Result.Points = make([]analytics.Point, 2)
	m.Clear()
	if !reflect.DeepEqual(m.Analysis, Analysis{}) {
		t.Fatal("account reset retained analytics data")
	}
}

func TestAnalysisIncludesBothDates(t *testing.T) {
	a := Analysis{Metric: 1, Days: 7}
	for i := range 32 {
		a.Result.Points = append(a.Result.Points, analytics.Point{
			Value: new(domain.Decimal(strconv.Itoa(i + 10))), Change: new(domain.Decimal("1")),
		})
	}
	for _, days := range []int{7, 30} {
		a.Days = days
		points := a.Series()
		if len(points) != days+1 || *points[0].Change != "1" || *points[0].Value != "1" || string(*points[days].Value) != strconv.Itoa(days+1) {
			t.Fatal("expected historical daily bars plus today, based on the prior close")
		}
	}
}

func TestAnalysisHistoryControls(t *testing.T) {
	m := Model{Page: Holdings}
	press(t, &m, Next, FetchAnalysis, Analytics)
	a := &m.Analysis
	press(t, &m, Left, None, Analytics)
	if a.Day != 0 {
		t.Fatal("selected a day in an empty chart")
	}
	a.Loading = false
	a.Result.Points = make([]analytics.Point, 31)
	for range 10 {
		press(t, &m, Left, None, Analytics)
	}
	if a.Day != 7 {
		t.Fatal("cursor escaped the seven-day window")
	}
	for _, metric := range []int{2, 0, 1} {
		press(t, &m, Toggle, None, Analytics)
		if a.Metric != metric || a.Day != 7 {
			t.Fatal("switching metrics lost the selected date")
		}
		if metric == 0 && len(a.Series()) != 8 {
			t.Fatal("expected seven complete days and today")
		}
	}
	press(t, &m, Down, None, Analytics)
	if a.Days != 30 || a.Day != 0 {
		t.Fatal("period change should return to the latest date")
	}
	a.Result.Points = a.Result.Points[:3]
	for range 4 {
		press(t, &m, Left, None, Analytics)
	}
	if a.Day != 1 {
		t.Fatal("cursor escaped the available history")
	}
	for range 4 {
		press(t, &m, Right, None, Analytics)
	}
	if a.Day != 0 {
		t.Fatal("cursor moved beyond today")
	}
	press(t, &m, Up, None, Analytics)
	if a.Day != 0 || a.Days != 7 {
		t.Fatal("failed to return to the current day and week")
	}
}

func TestAnalysisAllocationAndParameterControls(t *testing.T) {
	m := Model{Page: Analytics}
	a := &m.Analysis
	a.Allocation.Groups[0] = make([]analytics.Slice, 3)
	press(t, &m, Next, None, Analytics)
	for range 5 {
		press(t, &m, Down, None, Analytics)
	}
	if a.Tab != 1 || a.Index != 2 {
		t.Fatal("selection must stop at the last instrument")
	}
	press(t, &m, Up, None, Analytics)
	press(t, &m, Next, None, Analytics)
	for range 7 {
		press(t, &m, Down, None, Analytics)
	}
	if a.Tab != 2 || a.Field != 4 || a.Index != 1 {
		t.Fatal("parameter selection escaped its tab or changed the selected instrument")
	}
	for range 7 {
		press(t, &m, Up, None, Analytics)
	}
	press(t, &m, Next, None, Analytics)
	if a.Field != 0 || a.Tab != 0 {
		t.Fatal("expected the first field and wraparound to history")
	}
	press(t, &m, Prev, None, Analytics)
	press(t, &m, Prev, None, Analytics)
	for _, group := range []int{1, 2, 0} {
		press(t, &m, Toggle, None, Analytics)
		if a.Tab != 1 || a.Group != group || a.Index != 0 {
			t.Fatal("changing grouping must reset the cursor, including for empty lists")
		}
		press(t, &m, Up, None, Analytics)
		if a.Index != 0 {
			t.Fatal("allocation cursor moved above the first item")
		}
	}
}

func TestAnalysisRefreshLifecycle(t *testing.T) {
	for _, key := range []Key{Refresh, ActionY} {
		m := Model{Page: Analytics, Analysis: Analysis{
			Tab: 1, Metric: 2, Days: 30, Day: 3, Group: 1, Index: 2, Field: 3,
			Result:     analytics.Result{Points: make([]analytics.Point, 5), Total: new(domain.Decimal("1"))},
			Allocation: analytics.Allocation{Problem: "old error"},
		}}
		a := &m.Analysis
		a.Loading = true
		press(t, &m, key, None, Analytics)
		a.Loading, a.LoadingAssets = false, true
		press(t, &m, key, None, Analytics)
		if a.Index != 2 || a.Day != 3 || a.Result.Total == nil {
			t.Fatal("refresh interrupted an in-flight load")
		}
		a.LoadingAssets = false
		press(t, &m, key, FetchAnalysis, Analytics)
		press(t, &m, key, None, Analytics)
		if !a.Loading || !a.LoadingAssets || a.Index != 0 || a.Day != 0 ||
			!reflect.DeepEqual(a.Result, analytics.Result{}) || !reflect.DeepEqual(a.Allocation, analytics.Allocation{}) {
			t.Fatal("refresh kept stale results or did not request both loads")
		}
		if a.Tab != 1 || a.Group != 1 || a.Field != 3 || a.Metric != 2 || a.Days != 30 {
			t.Fatal("refresh lost view preferences")
		}
	}
}

func TestAnalysisHelpAndOrderKeys(t *testing.T) {
	m := Model{Page: Holdings, Portfolio: samplePortfolio("A@MISX")}
	press(t, &m, Next, FetchAnalysis, Analytics)
	m.Analysis.Loading, m.Analysis.LoadingAssets = false, false
	for tab, dismiss := range []Key{Back, Help, Accept} {
		before := m.Analysis
		press(t, &m, Help, None, Analytics)
		press(t, &m, Toggle, None, Analytics)
		for _, k := range []Key{Prev, Next, Down, Toggle, Refresh, ActionY, OrdersKey} {
			press(t, &m, k, None, Analytics)
		}
		if !m.Help || !reflect.DeepEqual(m.Analysis, before) {
			t.Fatalf("tab %d: help leaked navigation", tab)
		}
		press(t, &m, dismiss, None, Analytics)
		for _, k := range []Key{OrdersKey, Right, Accept, ReleaseAccept, Toggle} {
			press(t, &m, k, None, Analytics)
		}
		if m.Help || m.Book.Mode != 0 || m.Ticket.Active() || m.Hold.Armed || m.Total {
			t.Fatalf("tab %d: analytics input reached trading or portfolio controls", tab)
		}
		press(t, &m, Next, None, Analytics)
	}
}
