package app

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type Section int

const (
	NavHoldings Section = iota
	NavMarket
	NavFavorites
	NavAnalysis
	NavDepth
	NavOrders
	NavCash
	NavOperations
	NavAccounts
	navCount
)

const MenuColumns = 3

type Menu struct {
	Open bool
	Item Section
}

func (m *Model) canOpenMenu() bool {
	if m.Busy || m.Error != "" || m.Ticket.Active() || m.Book.Mode != 0 || m.Market.Searching {
		return false
	}
	switch m.Page {
	case Accounts, Holdings, Market, Analytics, Cash, Instrument, Operations:
		return true
	}
	return false
}

func (m *Model) currentSection() Section {
	switch m.Page {
	case Accounts:
		return NavAccounts
	case Market:
		if m.Market.Tab == 1 {
			return NavFavorites
		}
		return NavMarket
	case Analytics:
		return NavAnalysis
	case Cash:
		return NavCash
	case Operations:
		return NavOperations
	case Instrument:
		if m.Depth.Active {
			return NavDepth
		}
		if m.MarketCard() {
			return NavMarket
		}
	}
	return NavHoldings
}

// The menu uses the instrument visible on the screen. It must not open
// a book for an unrelated holding at the same row number.
func (m *Model) MenuSymbol() string {
	switch m.Page {
	case Market:
		if !m.Market.Loading {
			return m.Market.selected().Symbol
		}
	case Instrument, Holdings:
		return m.Selected()
	}
	return ""
}

func (m *Model) menuInput(k Key, now time.Time) Effect {
	if m.Sound.Open {
		effect := m.Sound.input(k)
		if k == Prev {
			m.Security.open()
		}
		return effect
	}
	if m.Security.Screen == SecuritySettings {
		return m.securitySettingsInput(k)
	}
	if m.Page == Accounts {
		// No account feed exists yet. Only device settings and help are available.
		switch k {
		case Accept, Back, Help:
			m.Menu.Open = false
		case Toggle:
			m.Menu.Open, m.Help = false, true
		case Prev:
			m.Security.open()
		}
		return None
	}
	menu := &m.Menu
	switch k {
	case Help, Back:
		menu.Open = false
	case Prev:
		m.Security.open()
	case Toggle:
		menu.Open, m.Help = false, true
	case ActionY:
		if m.Page == Holdings {
			menu.Open = false
			return m.HandleAt(Refresh, now)
		}
	case Up:
		menu.Item = (menu.Item + navCount - MenuColumns) % navCount
	case Down:
		menu.Item = (menu.Item + MenuColumns) % navCount
	case Left, Right:
		step := Section(1)
		if k == Left {
			step = -1
		}
		col := menu.Item % MenuColumns
		menu.Item = menu.Item - col + (col+step+MenuColumns)%MenuColumns
	case Accept:
		return m.navigate(menu.Item)
	}
	return None
}

func (m *Model) navigate(item Section) Effect {
	m.Menu.Open = false
	pickDepth := item == NavDepth && m.MenuSymbol() == ""
	if pickDepth {
		item = NavMarket
	}
	switch item {
	case NavOperations:
		return m.openOperations()
	case NavOrders:
		// Orders are an overlay. Back returns to the exact previous screen.
		m.Book = Book{Mode: OrderList}
		return FetchBook
	case NavAccounts:
		m.Clear()
		m.Page = Accounts
		return LeaveAccount
	case NavDepth:
		if m.Depth.Active {
			return None
		}
		var effect Effect
		if m.Page == Market {
			effect = m.marketInput(Accept)
		} else if m.Page == Holdings {
			m.Page, m.Period = Instrument, 0
		}
		m.Enlarged, m.Info = false, false
		m.Depth = Depth{Active: true}
		return effect
	}
	m.Ops = OperationsView{}
	m.Depth = Depth{}
	m.Enlarged, m.Info = false, false
	m.Market.Card = domain.Listing{}
	m.Market.PickDepth = pickDepth
	if m.Page == Analytics && item == NavAnalysis {
		return None
	}
	m.Analysis = Analysis{}
	switch item {
	case NavMarket, NavFavorites:
		m.Page = Market
		w := &m.Market
		tab := 0
		if item == NavFavorites {
			tab = 1
		}
		if pickDepth {
			w.Group, w.Query = 0, ""
		}
		if w.Tab != tab || pickDepth {
			w.Tab = tab
			w.resetList()
		}
		w.Notice = ""
		if w.Catalog == nil && !w.Loading {
			w.Loading, w.Error = true, ""
			return FetchMarket
		}
	case NavAnalysis:
		return m.openAnalysis()
	case NavCash:
		m.Page = Cash
	case NavHoldings:
		m.Page = Holdings
	}
	return None
}
