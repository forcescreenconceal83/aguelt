// free signals: https://194-242-56-10.sslip.io/m/gh
// Package app owns navigation and the currently visible portfolio.
package app

import (
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type Key int

const (
	Up Key = iota + 1
	Down
	Left
	Right
	Accept
	Back
	Toggle
	Prev
	Next
	Refresh
	Help
	Close
	ActionY
	ReleaseAccept
	CancelHold
	OrdersKey
	LockEvent
)

type Page int

const (
	Welcome Page = iota
	Accounts
	Holdings
	Instrument
	Cash
	EnterKey
	PairPhone
	Analytics
	Market
	Operations
)

type Effect int

const (
	None Effect = iota
	Login
	ConfirmSession
	UpdateAccounts
	Logout
	OpenAccount
	LeaveAccount
	Quit
	StartPairing
	ApprovePairing
	FetchOrder
	SaveAndQuit
	RestoreLogin
	ForgetLogin
	FetchBook
	PlaceTrade
	CancelTrade
	ResolveTrade
	FetchAnalysis
	FetchMarket
	SaveMarket
	FetchOperations
	PreviewSound
	SaveSound
	SaveSecurity
)

const PageSize = 4

var Periods = [...]string{"M5", "H1", "D"}

type Series struct{ Symbol, Period string }
type History struct {
	Bars   []domain.Candle
	Failed bool
}

// AccountCard.Number is for display. Requests always use the broker's raw ID.
type AccountCard struct {
	Number, Alias, Kind string
	Equity              *domain.Decimal
	EquityCurrency      string
	Loading, Failed     bool
}

type Model struct {
	Page                                      Page
	Interactive, PhoneSelected                bool
	ViewOnly                                  bool
	Keyboard                                  Keyboard
	Pair                                      Pairing
	Ticket                                    Ticket
	Book                                      Book
	Hold                                      Hold
	Help, Enlarged, Line, Total               bool
	Busy, ConfirmFull                         bool
	ConfirmLogout, CanResume, Restoring       bool
	ExitChoice                                int
	ExitError                                 string
	Error                                     string
	Accounts                                  []AccountCard
	Spinner                                   int
	LabelsFailed                              bool
	Account, Index, Offset, CashIndex, Period int
	Portfolio                                 portfolio.Portfolio
	Analysis                                  Analysis
	Ops                                       OperationsView
	Market                                    Browser
	Depth                                     Depth
	Menu                                      Menu
	Sound                                     SoundMenu
	Security                                  Security
	Info                                      bool
	InfoTab                                   int
	Updated                                   time.Time
	AccountOffline, QuotesOffline             bool
	AccountRetrying, QuotesRetrying           bool
	AccountPolling, QuotesPolling             bool
	AccountStreaming, QuotesStreaming         bool
	TradePricesLoading                        bool
	AccountReason, QuotesReason               string
	History                                   map[Series]History
}

func (m *Model) Clear() {
	m.Ticket = Ticket{}
	m.Book, m.Hold = Book{}, Hold{}
	m.Portfolio = portfolio.Portfolio{}
	m.Analysis = Analysis{}
	m.Ops = OperationsView{}
	m.Market = Browser{}
	m.Depth = Depth{}
	m.Menu = Menu{}
	m.Sound.Open = false
	m.Info, m.InfoTab = false, 0
	m.Index, m.Offset, m.CashIndex, m.Period = 0, 0, 0, 0
	m.Enlarged, m.Line, m.Total = false, false, false
	m.Error = ""
	m.Busy = false
	m.Updated = time.Time{}
	m.AccountOffline, m.QuotesOffline = false, false
	m.AccountRetrying, m.QuotesRetrying = false, false
	m.AccountPolling, m.QuotesPolling = false, false
	m.AccountStreaming, m.QuotesStreaming = false, false
	m.TradePricesLoading = false
	m.AccountReason, m.QuotesReason = "", ""
	m.History = make(map[Series]History)
}

func (m *Model) Selected() string {
	if m.MarketCard() {
		return m.Market.Card.Symbol
	}
	return m.holding()
}

func (m *Model) holding() string {
	if m.Index >= 0 && m.Index < len(m.Portfolio.Rows) {
		return m.Portfolio.Rows[m.Index].Position.Symbol
	}
	return ""
}

func (m *Model) SetPortfolio(p portfolio.Portfolio) {
	symbol := m.holding()
	m.Portfolio = p
	if symbol != "" && m.holding() != symbol {
		for i, r := range p.Rows {
			if r.Position.Symbol == symbol {
				m.Index = i
				break
			}
		}
		if m.Page == Instrument && !m.MarketCard() && m.holding() != symbol {
			m.Ticket = Ticket{}
			m.Hold = Hold{}
			m.Help = false
			m.Page = Holdings
			m.Enlarged = false
			m.Info = false
			m.Depth = Depth{}
			// A holding can disappear while the user is editing sound settings.
			m.Menu = Menu{Open: m.Sound.Open || m.Security.Screen != SecurityNone, Item: NavHoldings}
		}
	}
	m.clamp()
	if m.Ticket.Active() && m.Selected() != "" && m.Selected() == m.Ticket.Draft.Symbol {
		row := m.Current()
		if m.Ticket.Stage == ReviewOrder && m.Book.Mode == 0 {
			// A permission refresh can arrive while A is being held. Do not
			// resume an interrupted confirmation if access returns later.
			if err := order.CheckAccess(row, m.Ticket.Draft.Side); err != nil {
				m.Hold = Hold{}
				m.Ticket.Block(err.Error())
				return
			}
		}
		m.Ticket.updateQuote(row.Quote)
	}
}

func (m *Model) clamp() {
	n := len(m.Portfolio.Rows)
	m.Index = max(0, min(m.Index, n-1))
	m.Offset = max(0, min(m.Offset, m.Index, n-PageSize), m.Index-PageSize+1)
	m.CashIndex = max(0, min(m.CashIndex, len(m.Portfolio.Cash)-1))
}

func (m *Model) Handle(k Key) Effect {
	return m.HandleAt(k, time.Now())
}

func (m *Model) HandleAt(k Key, now time.Time) Effect {
	if m.Security.Modal() {
		if k == Close {
			return Quit
		}
		return None
	}
	if k == CancelHold || k == ReleaseAccept {
		m.Hold = Hold{Armed: k == ReleaseAccept && m.Hold.Armed}
		if k == CancelHold && (m.reviewing() || m.Ticket.Stage == CheckingOrder) {
			m.Help = false
			if m.Book.Mode != 0 {
				m.Book.Mode = OrderDetail
				return FetchBook
			}
			m.Ticket.ReturnToEdit("Подтверждение прервано. Проверьте заявку заново.")
		}
		return None
	}
	if k == Close {
		m.Hold = Hold{}
		m.Keyboard.Clear()
		m.Pair = Pairing{}
		m.Ticket = Ticket{}
		return Quit
	}
	if m.Menu.Open {
		return m.menuInput(k, now)
	}
	if k == ActionY && (m.Page != Instrument && m.Page != Market && m.Page != Holdings || m.Enlarged || m.Error != "" || m.Book.Mode != 0) {
		k = Refresh
	}
	if m.ConfirmLogout {
		return m.exitInput(k)
	}
	if m.Interactive && (m.Page == Welcome || m.Page == EnterKey || m.Page == PairPhone) {
		return m.loginInput(k)
	}
	if m.Book.Writing() {
		return None
	}
	if !m.Help && m.reviewing() && (m.Book.Mode != 0 || k != Help) {
		return m.reviewInput(k, now)
	}
	if m.Book.Mode != 0 {
		if m.ViewOnly && m.Book.Mode == OrderDetail && k == Accept && m.Book.Current.CanCancel() {
			m.Book.Message = "Ключ разрешает только просмотр. Для отмены нужен доступ к торговле."
			return None
		}
		effect := m.Book.input(k)
		if m.Book.Mode == 0 && m.Depth.Active {
			m.Depth = Depth{Active: true}
		}
		return effect
	}
	if k == Help {
		m.Hold = Hold{}
		if !m.Help && m.canOpenMenu() {
			m.Menu = Menu{Open: true, Item: m.currentSection()}
			return None
		}
		m.Help = !m.Help
		return None
	}
	if m.Help {
		if m.Page == Holdings && k == ActionY {
			m.Help = false
			return m.HandleAt(Refresh, now)
		}
		if k == Back || k == Accept {
			m.Help = false
		}
		return None
	}
	if m.Ticket.Active() {
		effect := m.Ticket.handle(k)
		if !m.Ticket.Active() && m.Depth.Active {
			m.Depth = Depth{Active: true}
		}
		return effect
	}
	if m.Page == Analytics {
		return m.analysisInput(k)
	}
	if m.Page == Operations {
		return m.operationsInput(k)
	}
	if m.Page == Market {
		return m.marketInput(k)
	}
	if m.Page == Instrument && m.Info {
		m.Market.Notice = ""
		switch k {
		case Back, Accept:
			m.Info = false
		case Prev, Next, Left, Right:
			m.InfoTab = 1 - m.InfoTab
		case Toggle:
			return m.Market.toggleStar(m.Selected())
		}
		return None
	}
	if k == OrdersKey && (m.Page == Holdings || m.Page == Cash || m.Page == Instrument) {
		m.Book = Book{Mode: OrderList}
		return FetchBook
	}
	if m.Page == Instrument && m.Depth.Active {
		return m.depthInput(k, now)
	}
	if k == Back {
		if m.Page == Accounts || (m.Page == Welcome && m.ConfirmFull) {
			m.ConfirmLogout, m.ExitChoice, m.ExitError = true, 0, ""
			return None
		}
		switch m.Page {
		case Welcome:
			if m.Busy {
				*m = Model{Sound: m.Sound, Security: m.Security}
				return Logout
			}
			return Quit
		case Instrument:
			if m.Enlarged {
				m.Enlarged = false
			} else if m.MarketCard() {
				m.Market.Card = domain.Listing{}
				m.Page = Market
			} else {
				m.Page = Holdings
			}
		case Cash:
			m.Page = Holdings
		case Holdings:
			m.Clear()
			m.Page = Accounts
			return LeaveAccount
		}
		return None
	}
	if m.Busy {
		return None
	}
	switch m.Page {
	case Welcome:
		if m.ConfirmFull && k == Accept {
			m.ConfirmFull = false
			return ConfirmSession
		}
		if k == Accept || (k == Refresh && !m.ConfirmFull) {
			m.Busy = true
			m.Error = ""
			return Login
		}
	case Accounts:
		switch k {
		case Refresh:
			return UpdateAccounts
		case Up, Prev, Left:
			m.Account = max(0, m.Account-1)
		case Down, Next, Right:
			m.Account = max(0, min(len(m.Accounts)-1, m.Account+1))
		case Accept:
			if len(m.Accounts) > 0 {
				m.Clear()
				m.Page = Holdings
				m.Busy = true
				return OpenAccount
			}
		}
	case Holdings, Instrument, Cash:
		if m.Page == Instrument && !m.Enlarged && m.Selected() != "" && m.Error == "" {
			switch k {
			case Down:
				m.Depth = Depth{Active: true}
				return None
			case Toggle:
				return m.openTicket(order.Buy)
			case ActionY:
				if m.MarketCard() {
					q := m.Current().Position.Quantity
					if q == nil || q.IsZero() {
						return None
					}
				}
				return m.openTicket(order.Sell)
			case Prev:
				m.Line = !m.Line
				return None
			case Next:
				m.Info, m.InfoTab = true, 0
				m.Market.Notice = ""
				return None
			}
		}
		if m.MarketCard() && (k == Refresh || m.Enlarged && (k == Next || k == Prev)) {
			return None
		}
		if m.Page == Holdings && k == ActionY && m.Error == "" {
			m.Page = Market
			w := &m.Market
			w.Notice = ""
			if w.Catalog == nil && !w.Loading {
				w.Loading, w.Error = true, ""
				return FetchMarket
			}
			return None
		}
		if k == Refresh {
			m.Clear()
			m.Page = Holdings
			m.Busy = true
			return OpenAccount
		}
		if m.Page == Holdings && k == Next && m.Error == "" {
			return m.openAnalysis()
		}
		if k == Next || k == Prev {
			if m.Page == Cash {
				m.Page = Holdings
			} else {
				m.Page = Cash
			}
			m.Enlarged = false
			return None
		}
		switch m.Page {
		case Holdings:
			switch k {
			case Up:
				m.Index--
			case Down:
				m.Index++
			case Left:
				m.Index -= PageSize
			case Right:
				m.Index += PageSize
			case Toggle:
				m.Total = !m.Total
			case Accept:
				if m.Selected() != "" {
					m.Page = Instrument
					m.Period = 0
					m.Enlarged = false
				}
			}
		case Instrument:
			switch k {
			case Accept:
				m.Enlarged = !m.Enlarged
			case Toggle:
				m.Line = !m.Line
			case Up, Right:
				m.Period = (m.Period + 1) % len(Periods)
			case Down, Left:
				m.Period = (m.Period + len(Periods) - 1) % len(Periods)
			}
		case Cash:
			switch k {
			case Toggle:
				return m.openOperations()
			case Up:
				m.CashIndex--
			case Down:
				m.CashIndex++
			}
		}
		m.clamp()
	}
	return None
}
