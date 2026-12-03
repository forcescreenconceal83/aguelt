package app

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/analytics"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

// Keep a single valuation time across the three tabs. The live feed may
// continue to change the portfolio behind this view.
type Analysis struct {
	Tab, Metric, Days, Day, Group, Index, Field int
	Loading, LoadingAssets                      bool
	At                                          time.Time
	Snapshot                                    portfolio.Portfolio
	Allocation                                  analytics.Allocation
	Result                                      analytics.Result
	InitialMargin, MaintenanceMargin            *domain.Decimal
}

// Include today and both endpoints of the date range. The previous day's
// close is necessary for the first bar, but lies outside the selection.
func (a *Analysis) Series() []analytics.Point {
	points := a.Result.Series(a.Days+1, a.Metric)
	if len(points) < 2 {
		return nil
	}
	return points[1:]
}

func (m *Model) openAnalysis() Effect {
	m.Page = Analytics
	m.Analysis = Analysis{Metric: 1, Days: 7, Loading: true, LoadingAssets: true, Snapshot: m.Portfolio, At: m.Updated}
	return FetchAnalysis
}

func (m *Model) analysisInput(k Key) Effect {
	a := &m.Analysis
	switch k {
	case Back:
		m.Analysis = Analysis{}
		m.Page = Holdings
	case Refresh:
		if !a.Loading && !a.LoadingAssets {
			a.Loading, a.LoadingAssets = true, true
			a.Day, a.Index = 0, 0
			a.Result = analytics.Result{}
			a.Allocation = analytics.Allocation{}
			return FetchAnalysis
		}
	case Prev:
		a.Tab = (a.Tab + 2) % 3
	case Next:
		a.Tab = (a.Tab + 1) % 3
	case Toggle:
		switch a.Tab {
		case 0:
			a.Metric = (a.Metric + 1) % 3
		case 1:
			a.Group, a.Index = (a.Group+1)%3, 0
		}
	case Up, Down:
		delta := 1
		if k == Up {
			delta = -1
		}
		switch a.Tab {
		case 0:
			if a.Days == 7 {
				a.Days = 30
			} else {
				a.Days = 7
			}
			a.Day = 0
		case 1:
			a.Index = max(0, min(a.Index+delta, len(a.Allocation.Groups[a.Group])-1))
		case 2:
			a.Field = max(0, min(a.Field+delta, 4))
		}
	case Left, Right:
		if a.Tab == 0 {
			if k == Left {
				a.Day++
			} else {
				a.Day--
			}
			a.Day = max(0, min(a.Day, a.Days, len(a.Result.Points)-2))
		}
	}
	return None
}
