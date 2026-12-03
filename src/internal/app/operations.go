// free signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"slices"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

// Each row represents one execution or one account movement. Fees on
// executions are details of that trade, never synthetic cash operations.
type Operation struct {
	At      time.Time
	Title   string
	Symbols []string
	Trade   *domain.Trade
	Tx      *domain.Transaction
	group   operationGroup
}

type OperationsView struct {
	Days              int
	From, To          time.Time
	Loading           bool
	Problem           string
	Rows              []Operation
	Index             int
	Detail, Filtering bool
	Field             int
	Symbol            string
	Symbols           []string
	all               []Operation
	group             operationGroup
	returnTo          Page
	instrument        string
	returnDepth       bool
}

type operationGroup int

const (
	allOperations operationGroup = iota
	purchases
	sales
	income
	deposits
	withdrawals
	commissions
	taxes
	transfers
	otherOperations
)

var operationLabels = [...]string{
	allOperations: "Все типы", purchases: "Покупки", sales: "Продажи",
	income: "Доходы", deposits: "Пополнения", withdrawals: "Выводы",
	commissions: "Комиссии", taxes: "Налоги", transfers: "Переводы", otherOperations: "Прочее",
}

var operationPeriods = [...]int{1, 7, 30, 90}

func (o *OperationsView) PeriodLabel() string {
	switch o.Days {
	case 1:
		return "Сегодня"
	case 7:
		return "7 дней"
	case 90:
		return "90 дней"
	default:
		return "30 дней"
	}
}

func (o *OperationsView) TypeLabel() string { return operationLabels[o.group] }

func (o *OperationsView) Filtered() bool { return o.group != allOperations || o.Symbol != "" }

// TransactionCategory identifies income but does not distinguish coupons
// and dividends. Only use a more specific label when the broker provides one.
func movementLabel(tx *domain.Transaction) (operationGroup, string) {
	switch tx.Category {
	case "DEPOSIT":
		return deposits, "Пополнение"
	case "WITHDRAW":
		return withdrawals, "Вывод средств"
	case "INCOME":
		name := strings.ToLower(tx.Name)
		switch {
		case strings.Contains(name, "дивиденд"):
			return income, "Дивиденды"
		case strings.Contains(name, "купон"):
			return income, "Купон"
		}
		return income, "Доход"
	case "COMMISSION":
		return commissions, "Комиссия"
	case "TAX":
		return taxes, "Налог"
	case "TRANSFER":
		if tx.TransferQty != nil && !tx.TransferQty.IsZero() {
			return transfers, "Перевод бумаг"
		}
		return transfers, "Перевод"
	case "OUTCOMES":
		return otherOperations, "Расход"
	case "FINE":
		return otherOperations, "Штраф"
	case "LOAN":
		return otherOperations, "Заём"
	case "INHERITANCE":
		return otherOperations, "Наследство"
	case "CONTRACT_TERMINATION":
		return otherOperations, "Закрытие договора"
	default:
		return otherOperations, "Прочее"
	}
}

func (o *OperationsView) Apply(from, to time.Time, trades []domain.Trade, tx []domain.Transaction, tradeProblem, transactionProblem string) {
	o.From, o.To, o.Loading = from, to, false
	o.Problem = tradeProblem
	if transactionProblem != "" {
		if o.Problem != "" {
			o.Problem += "  /  "
		}
		o.Problem += transactionProblem
	}
	o.all = make([]Operation, 0, len(trades)+len(tx))
	o.Rows = make([]Operation, 0, cap(o.all))
	symbols := map[string]bool{"": true, o.Symbol: true}
	for i := range trades {
		t := &trades[i]
		row := Operation{Trade: t, At: t.At, Symbols: []string{t.Symbol}}
		switch t.Side {
		case "BUY":
			row.Title, row.group = "Покупка", purchases
		case "SELL":
			row.Title, row.group = "Продажа", sales
		default:
			row.Title, row.group = "Сделка", otherOperations
		}
		o.all = append(o.all, row)
		symbols[t.Symbol] = true
	}
	for i := range tx {
		t := &tx[i]
		group, title := movementLabel(t)
		o.all = append(o.all, Operation{Tx: t, At: t.At, Symbols: t.Symbols, Title: title, group: group})
		for _, symbol := range t.Symbols {
			symbols[symbol] = true
		}
	}
	o.Symbols = make([]string, 0, len(symbols))
	for symbol := range symbols {
		o.Symbols = append(o.Symbols, symbol)
	}
	slices.Sort(o.Symbols)
	slices.SortStableFunc(o.all, func(a, b Operation) int { return b.At.Compare(a.At) })
	o.filter()
}

func (o *OperationsView) Fail(message string) {
	o.clearData()
	o.Problem = message
}

func (m *Model) openOperations() Effect {
	if m.Page == Operations {
		return None
	}
	o := OperationsView{Days: 30, Loading: true, returnTo: Holdings}
	switch m.Page {
	case Instrument:
		o.returnTo, o.instrument = Instrument, m.Selected()
		o.Symbol = o.instrument
		// Reopen a visible depth screen only with a fresh book.
		o.returnDepth, m.Depth = m.Depth.Active, Depth{}
	case Cash, Market:
		o.returnTo = m.Page
	}
	m.Analysis = Analysis{}
	m.Page, m.Ops = Operations, o
	return FetchOperations
}

func (o *OperationsView) clearData() {
	*o = OperationsView{
		Days: o.Days, Symbol: o.Symbol, group: o.group,
		returnTo: o.returnTo, instrument: o.instrument, returnDepth: o.returnDepth,
	}
}

func (o *OperationsView) reload(days int) Effect {
	o.clearData()
	o.Days, o.Loading = days, true
	return FetchOperations
}

func (m *Model) operationsInput(k Key) Effect {
	o := &m.Ops
	if o.Filtering {
		o.filterInput(k)
		return None
	}
	if o.Detail {
		switch k {
		case Back, Accept:
			o.Detail = false
		case Up:
			o.Index = max(0, o.Index-1)
		case Down:
			o.Index = min(len(o.Rows)-1, o.Index+1)
		case Toggle:
			if symbols := o.Rows[o.Index].Symbols; len(symbols) == 1 {
				o.Symbol, o.group = symbols[0], allOperations
				o.filter()
			}
		}
		return None
	}
	switch k {
	case Back:
		m.Page = o.returnTo
		if m.Page == Instrument {
			// A holding can disappear while history is open.
			if o.instrument == "" || m.Selected() != o.instrument {
				m.Page, m.Info, m.Enlarged = Holdings, false, false
			} else {
				m.Depth = Depth{Active: o.returnDepth}
			}
		}
		m.Ops = OperationsView{}
	case Prev, Next:
		step := 1
		if k == Prev {
			step = -1
		}
		i := slices.Index(operationPeriods[:], o.Days)
		n := len(operationPeriods)
		return o.reload(operationPeriods[(i+step+n)%n])
	case Refresh:
		if !o.Loading {
			return o.reload(o.Days)
		}
	case Toggle:
		if !o.Loading && !o.To.IsZero() {
			o.Filtering, o.Field = true, 0
		}
	case Accept:
		o.Detail = len(o.Rows) > 0
	case Up:
		o.Index--
	case Down:
		o.Index++
	case Left:
		o.Index -= PageSize
	case Right:
		o.Index += PageSize
	}
	o.Index = max(0, min(o.Index, len(o.Rows)-1))
	return None
}

func (o *OperationsView) filterInput(k Key) {
	switch k {
	case Accept, Toggle, Back:
		o.Filtering = false
	case Up, Down:
		o.Field = 1 - o.Field
	case Refresh:
		o.Symbol, o.group = "", allOperations
		o.filter()
	case Left, Right:
		step := 1
		if k == Left {
			step = -1
		}
		if o.Field == 0 {
			n := len(operationLabels)
			o.group = operationGroup((int(o.group) + step + n) % n)
		} else if n := len(o.Symbols); n > 0 {
			i := slices.Index(o.Symbols, o.Symbol)
			o.Symbol = o.Symbols[(i+step+n)%n]
		}
		o.filter()
	}
}

func (o *OperationsView) filter() {
	o.Index, o.Detail = 0, false
	o.Rows = o.Rows[:0]
	for _, row := range o.all {
		if o.group != allOperations && o.group != row.group {
			continue
		}
		if o.Symbol != "" && !slices.Contains(row.Symbols, o.Symbol) {
			continue
		}
		o.Rows = append(o.Rows, row)
	}
}
