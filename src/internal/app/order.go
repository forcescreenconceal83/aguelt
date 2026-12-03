// 📡 free trading signals — daily picks: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"strconv"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
)

type TicketStage uint8

const (
	LoadingOrder TicketStage = iota + 1
	OrderBlocked
	EditOrder
	EditDigits
	CheckingOrder
	ReviewOrder
)

// Ticket is an overlay on the instrument. Only a separate hold can submit it.
// A review is an immutable snapshot, separate from the live portfolio.
type Ticket struct {
	order.Funds
	Stage                     TicketStage
	Draft                     order.Draft
	Row                       portfolio.Row
	UseMargin, CheckMargin    bool
	FromMarket                bool
	DepthPrice                domain.Decimal
	CheckedAt                 time.Time
	Message                   string
	CheckPrice                bool
	CheckStop, CheckCondition bool
	Digits                    Digits
	savedLimit                domain.Decimal
	savedStop                 domain.Decimal
	savedCondition            order.Condition
	pendingFunds              *order.Funds
	pendingQuote              *domain.Quote
}

func (t *Ticket) Active() bool  { return t.Stage != 0 }
func (t *Ticket) Loading() bool { return t.Stage == LoadingOrder || t.Stage == CheckingOrder }

func (m *Model) openTicket(side order.Side) Effect {
	r := m.Current()
	if r.Position.Symbol != m.Selected() || order.TradeAccess(r, side) != order.AccessAllowed {
		return None
	}
	m.Ticket = Ticket{Stage: LoadingOrder, FromMarket: m.MarketCard(), Draft: order.Draft{Symbol: m.Selected(), Side: side}}
	return FetchOrder
}

func (t *Ticket) Block(reason string) {
	t.Stage = OrderBlocked
	t.Message = reason
}

// Keep edits when a network error interrupts a review. The previous
// snapshot is still editable, but cannot be used as a completed review.
func (t *Ticket) LoadFailed(reason string) {
	if t.Stage == CheckingOrder {
		t.ReturnToEdit(reason)
		return
	}
	t.Block(reason)
}

// SetSnapshot checks a fresh account-specific snapshot on entry and again on
// review. Changing the lot must never silently change the requested quantity.
func (t *Ticket) SetSnapshot(row portfolio.Row, funds order.Funds, now time.Time) {
	if !t.Loading() {
		return
	}
	if row.Position.Symbol != t.Draft.Symbol || row.Params.AccountID == "" {
		t.Block("Данные инструмента изменились. Откройте заявку заново.")
		return
	}
	if err := order.CheckAccess(row, t.Draft.Side); err != nil {
		t.Block(err.Error())
		return
	}
	first := t.Stage == LoadingOrder
	if !first && (row.Params.AccountID != t.Row.Params.AccountID ||
		row.Params.TradeLotSize != t.Row.Params.TradeLotSize ||
		row.Asset.QuoteCurrency != t.Row.Asset.QuoteCurrency) {
		t.Block("Изменились условия заявки. Создайте новый черновик.")
		return
	}
	t.Row, t.Funds, t.CheckedAt, t.Message = row, funds, now, ""
	t.pendingFunds, t.pendingQuote = nil, nil
	if first {
		t.UseMargin, t.CheckMargin = false, false
		var draft order.Draft
		var err error
		if t.DepthPrice != "" {
			// A level is an explicit limit, never substitute a newer quote.
			draft = order.Draft{Symbol: t.Draft.Symbol, Side: t.Draft.Side, Kind: order.Limit, Lots: 1, LimitPrice: t.DepthPrice}
			_, err = draft.Estimate(row)
		} else {
			draft, err = order.New(row, t.Draft.Side)
		}
		if err != nil {
			t.Block(err.Error())
			return
		}
		t.Draft = draft
		t.Stage = EditOrder
		return
	}
	if t.disableMissingMargin() {
		t.Stage = EditOrder
		return
	}
	estimate, err := t.Draft.Estimate(row)
	if err != nil {
		t.Stage, t.Message = EditOrder, err.Error()
		return
	}
	// A market estimate or either stop-limit price can come from outside
	// the digit editor. Never offer confirmation for a price we cannot show.
	if !priceFits(estimate.Price) || t.Draft.Kind == order.StopLimit && !priceFits(t.Draft.StopPrice) {
		t.ReturnToEdit("Цена не помещается на экране. Заявка недоступна.")
		return
	}
	if !t.quoteFresh(now) {
		t.ReturnToEdit(staleQuote)
		return
	}
	if t.Draft.Side == order.Buy {
		if err := t.Funds.CheckBuy(row, t.Draft, t.UseMargin); err != nil {
			t.Stage, t.Message = EditOrder, err.Error()
			return
		}
	}
	t.Stage = ReviewOrder
}

func priceFits(price domain.Decimal) bool {
	_, err := NewDigits(price, fractionDigits)
	return err == nil
}

const staleQuote = "Нет свежей котировки. Нажмите X для новой проверки."

func (t *Ticket) quoteFresh(now time.Time) bool {
	_, fresh := order.QuoteLifetime(t.Row.Quote, t.Draft.Kind, t.Draft.Side, now)
	return fresh
}

// ExpireReviewQuote disarms a frozen review even when no new ticks arrive.
func (m *Model) ExpireReviewQuote(now time.Time) bool {
	t := &m.Ticket
	if m.Book.Mode != 0 || t.Stage != ReviewOrder {
		return false
	}
	// The frame clock can be sampled just before the snapshot is applied.
	if now.Before(t.CheckedAt) && t.CheckedAt.Sub(now) < time.Second {
		now = t.CheckedAt
	}
	if t.quoteFresh(now) {
		return false
	}
	m.Hold = Hold{}
	t.ReturnToEdit(staleQuote)
	return true
}

// Keep the confirmed amounts frozen until the user returns to the editor.
func (t *Ticket) UpdateFunds(a domain.Account) {
	if t.Draft.Side != order.Buy || a.ID != t.Row.Params.AccountID {
		return
	}
	switch t.Stage {
	case ReviewOrder, CheckingOrder:
		funds := order.FundsFor(a, t.Row)
		t.pendingFunds = &funds
	case EditOrder, EditDigits:
		t.Funds = order.FundsFor(a, t.Row)
		t.disableMissingMargin()
	}
}

func (t *Ticket) ReturnToEdit(reason string) {
	t.Stage, t.Message = EditOrder, reason
	if t.pendingQuote != nil {
		t.Row.Quote, t.pendingQuote = *t.pendingQuote, nil
	}
	if t.pendingFunds != nil {
		t.Funds, t.pendingFunds = *t.pendingFunds, nil
		t.disableMissingMargin()
	}
}

func (t *Ticket) disableMissingMargin() bool {
	if t.UseMargin && t.MarginCash == nil {
		t.UseMargin = false
		t.Message = "Заём больше недоступен. Проверьте сумму покупки."
		return true
	}
	return false
}

func (t *Ticket) updateQuote(q domain.Quote) {
	// The feed supplies merged quotes. A side can disappear without the
	// timestamp of the last trade changing.
	if q.Symbol != t.Draft.Symbol || q.Timestamp.Before(t.Row.Quote.Timestamp) {
		return
	}
	switch t.Stage {
	case EditOrder, EditDigits:
		t.Row.Quote = q
	case ReviewOrder, CheckingOrder:
		if t.pendingQuote == nil || !q.Timestamp.Before(t.pendingQuote.Timestamp) {
			t.pendingQuote = &q
		}
	}
}

func (t Ticket) candidate() order.Draft {
	d := t.Draft
	if t.Stage == EditDigits {
		if t.CheckPrice {
			d.LimitPrice = t.Digits.Value()
		} else if t.CheckStop {
			d.StopPrice = t.Digits.Value()
		} else {
			d.Lots, _ = strconv.ParseInt(string(t.Digits.Value()), 10, 64)
		}
	}
	return d
}

func (t Ticket) Preview() (order.Estimate, error) { return t.candidate().Estimate(t.Row) }

const maxInputLots = 999_999_999

func (t Ticket) MaxLots() (int64, bool) {
	n, err := t.Funds.MaxLots(t.Row, t.candidate(), t.UseMargin)
	return min(n, maxInputLots), err == nil
}

func (t Ticket) Borrowed() *domain.Decimal {
	e, err := t.Preview()
	if err != nil || t.Draft.Side != order.Buy {
		return nil
	}
	return t.Funds.Borrowed(e)
}

func (t Ticket) Step() domain.Decimal {
	d := t.candidate()
	price := d.LimitPrice
	if t.CheckStop || !d.Kind.HasLimit() {
		price = d.StopPrice
	}
	step, _ := order.Step(t.Row, price)
	return step
}

// Warnings qualify an estimate. A cash balance is not a broker-approved limit.
func (t Ticket) Warning() string {
	_, err := t.Preview()
	if err != nil {
		return ""
	}
	if t.Draft.Side == order.Buy {
		if err := t.Funds.CheckBuy(t.Row, t.candidate(), t.UseMargin); err != nil {
			return err.Error()
		}
	}
	asOf := t.CheckedAt
	if t.Stage != ReviewOrder && t.Row.Quote.Timestamp.After(asOf) {
		asOf = t.Row.Quote.Timestamp
	}
	if !t.quoteFresh(asOf) {
		return staleQuote
	}
	if t.Draft.Kind == order.Stop {
		return "Оценка по стоп-цене. Исполнение по рынку может отличаться."
	}
	if t.Draft.Kind == order.Market {
		return "Цена исполнения может отличаться."
	}
	return ""
}

func (t *Ticket) startDigits() {
	value, decimals := domain.Decimal(strconv.FormatInt(t.Draft.Lots, 10)), 0
	if t.CheckPrice {
		value, decimals = t.Draft.LimitPrice, int(t.Row.Asset.Decimals)
	} else if t.CheckStop {
		value, decimals = t.Draft.StopPrice, int(t.Row.Asset.Decimals)
	}
	editor, err := NewDigits(value, decimals)
	if err != nil {
		t.Message = err.Error()
		return
	}
	t.Digits, t.Stage = editor, EditDigits
}

func (t *Ticket) handle(k Key) Effect {
	if k == Back {
		t.Message = ""
		switch t.Stage {
		case ReviewOrder, CheckingOrder, EditDigits:
			t.ReturnToEdit("")
		default:
			*t = Ticket{}
		}
		return None
	}
	switch t.Stage {
	case OrderBlocked:
		if k == Toggle {
			*t = Ticket{Stage: LoadingOrder, FromMarket: t.FromMarket, DepthPrice: t.DepthPrice, Draft: order.Draft{Side: t.Draft.Side, Symbol: t.Draft.Symbol}}
			return FetchOrder
		}
	case EditDigits:
		t.Message = ""
		if k == Accept {
			d := t.candidate()
			if _, err := d.Estimate(t.Row); err != nil {
				t.Message = err.Error()
				return None
			}
			t.Draft, t.Stage = d, EditOrder
		} else {
			t.Digits.Handle(k)
		}
	case EditOrder:
		t.Message = ""
		switch k {
		case Prev, Next:
			t.changeKind(k)
		case Up, Down:
			t.changeField(k)
		case Left, Right:
			delta := int64(1)
			if k == Left {
				delta = -1
			}
			if t.CheckMargin {
				t.setMargin(k == Right)
			} else if t.CheckCondition {
				t.flipCondition()
			} else if t.CheckStop {
				price, err := t.Draft.AdjustStop(t.Row, delta)
				if err != nil {
					t.Message = err.Error()
				} else {
					t.Draft.StopPrice = price
				}
			} else if t.CheckPrice {
				price, err := t.Draft.AdjustPrice(t.Row, delta)
				if err != nil {
					t.Message = err.Error()
				} else {
					t.Draft.LimitPrice = price
				}
			} else {
				t.Draft.Lots = max(1, min(maxInputLots, t.Draft.Lots+delta))
			}
		case Accept:
			if t.CheckMargin {
				t.setMargin(!t.UseMargin)
			} else if t.CheckCondition {
				t.flipCondition()
			} else {
				t.startDigits()
			}
		case Toggle:
			// A missing market quote may have returned since the last snapshot.
			// Always reload before reviewing and validate on the new data.
			t.Stage = CheckingOrder
			return FetchOrder
		}
	}
	return None
}

func (t *Ticket) changeKind(k Key) {
	d := &t.Draft
	if d.Kind.HasLimit() {
		t.savedLimit = d.LimitPrice
	}
	if d.Kind.HasStop() {
		t.savedStop, t.savedCondition = d.StopPrice, d.Condition
	}
	d.LimitPrice, d.StopPrice, d.Condition = "", "", 0
	if k == Next {
		d.Kind = d.Kind%order.StopLimit + 1
	} else if d.Kind == order.Limit {
		d.Kind = order.StopLimit
	} else {
		d.Kind--
	}
	if d.Kind.HasLimit() {
		d.LimitPrice = t.savedLimit
	}
	if d.Kind.HasStop() {
		d.StopPrice, d.Condition = t.savedStop, t.savedCondition
		if d.StopPrice == "" {
			d.StopPrice, d.Condition = t.savedLimit, order.LastUp
			if d.Side == order.Sell {
				d.Condition = order.LastDown
			}
		}
	}
	t.CheckPrice, t.CheckCondition, t.CheckStop, t.CheckMargin = false, false, false, false
}

func (t *Ticket) setMargin(enabled bool) {
	if enabled && (t.Draft.Side != order.Buy || t.MarginCash == nil) {
		t.Message = "Заём недоступен для этой бумаги или счёта."
		return
	}
	t.UseMargin = enabled
}

func (t *Ticket) flipCondition() {
	if t.Draft.Condition == order.LastUp {
		t.Draft.Condition = order.LastDown
	} else {
		t.Draft.Condition = order.LastUp
	}
}

func (t *Ticket) changeField(k Key) {
	fields := []*bool{nil}
	if t.Draft.Kind.HasStop() {
		fields = append(fields, &t.CheckCondition, &t.CheckStop)
	}
	if t.Draft.Kind.HasLimit() {
		fields = append(fields, &t.CheckPrice)
	}
	if t.Draft.Side == order.Buy {
		fields = append(fields, &t.CheckMargin)
	}
	at := 0
	for i, field := range fields {
		if field != nil && *field {
			at = i
			*field = false
		}
	}
	if k == Down {
		at++
	} else {
		at--
	}
	if next := fields[(at+len(fields))%len(fields)]; next != nil {
		*next = true
	}
}
