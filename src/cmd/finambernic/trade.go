package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/adapter/finam"
	"github.com/Fooxboy/Finambernic/src/internal/app"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"github.com/Fooxboy/Finambernic/src/internal/order"
	"github.com/Fooxboy/Finambernic/src/internal/portfolio"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type orderReader interface {
	GetOrders(context.Context, string) ([]order.State, error)
	GetOrder(context.Context, string, string) (order.State, error)
}

type tradeReader interface {
	orderReader
	orderSource
	Clock(context.Context) (time.Time, error)
	Scheduled(context.Context, string, time.Time) (bool, error)
}

type trader interface {
	tradeReader
	PlaceOrder(context.Context, order.Command) (order.State, error)
	CancelOrder(context.Context, string, string) (order.State, error)
}

type tradeResult struct {
	state   order.State
	message string
	// No command was sent or the broker definitively refused it. Never
	// restore an editable ticket after an ambiguous response.
	notSent bool
	// Only a definitive rejection from PlaceOrder, not a local check or cancel.
	placementRejected bool
}

func rejected(msg string) tradeResult { return tradeResult{notSent: true, message: msg} }

func commandFor(s app.Ticket, account string) (order.Command, error) {
	d := s.Draft
	if s.Stage != app.ReviewOrder || s.Row.Params.AccountID != account || !strings.Contains(d.Symbol, "@") {
		return order.Command{}, errors.New("Счёт или инструмент изменился. Проверьте заявку заново.")
	}
	e, err := d.Estimate(s.Row)
	if err != nil {
		return order.Command{}, err
	}
	if d.Side == order.Buy {
		if err := s.Funds.CheckBuy(s.Row, d, s.UseMargin); err != nil {
			return order.Command{}, err
		}
	}
	var id [10]byte
	rand.Read(id[:])
	c := order.Command{AccountID: account, ClientID: hex.EncodeToString(id[:]), Symbol: d.Symbol, Side: d.Side, Kind: d.Kind, Units: e.Units, LimitPrice: d.LimitPrice, StopPrice: d.StopPrice, Condition: d.Condition}
	return c, c.Validate()
}

func intent(c order.Command, now time.Time) order.State {
	return order.State{AccountID: c.AccountID, ClientID: c.ClientID, At: now, Symbol: c.Symbol, Kind: c.Kind, Side: c.Side,
		Quantity: domain.Decimal(strconv.FormatInt(c.Units, 10)), LimitPrice: c.LimitPrice, StopPrice: c.StopPrice,
		Condition: c.Condition, Validity: order.DayValidity(c.Kind)}
}

func sameValue(a, b domain.Decimal) bool {
	if a == b {
		return true
	}
	x, y := portfolio.Rational(&a), portfolio.Rational(&b)
	return x != nil && y != nil && x.Cmp(y) == 0
}

func sameOrder(a, b order.State) bool {
	return a.AccountID == b.AccountID && a.Symbol == b.Symbol && a.Kind == b.Kind && a.Side == b.Side && a.Condition == b.Condition &&
		a.Validity.Compatible(b.Validity) && sameValue(a.Quantity, b.Quantity) && sameValue(a.LimitPrice, b.LimitPrice) && sameValue(a.StopPrice, b.StopPrice)
}

func checkSaleOrders(ctx context.Context, src orderReader, c order.Command, row portfolio.Row) string {
	rows, err := src.GetOrders(ctx, c.AccountID)
	if err != nil {
		return "Не удалось проверить активные заявки."
	}
	return saleCheck(c, row, rows)
}

func saleCheck(c order.Command, row portfolio.Row, states []order.State) string {
	qty := portfolio.Rational(row.Position.Quantity)
	if qty == nil {
		return "Не удалось проверить позицию."
	}
	for _, s := range states {
		if s.AccountID != c.AccountID {
			return "Счёт в списке заявок изменился."
		}
		if s.Symbol != c.Symbol || s.Status.Final() {
			continue
		}
		// Broker snapshots may include theoretical positions. A pending buy
		// cannot provide coverage. SL/TP and combination quantities are ambiguous.
		if s.Side != order.Sell || s.Kind == order.Protection || s.Kind == order.MultiLeg || s.Kind == 0 {
			return "По бумаге есть другие поручения. Сначала сверьте позицию и заявки."
		}
		left := s.Remaining
		if left == "" && s.Status != order.Partial {
			left = s.Quantity
		}
		n := portfolio.Rational(&left)
		if n == nil || n.Sign() <= 0 {
			return "Не удалось определить остаток активной заявки."
		}
		qty.Sub(qty, n)
	}
	if qty.Cmp(big.NewRat(c.Units, 1)) < 0 {
		return "Не хватает бумаг с учётом активных заявок."
	}
	return ""
}

func checkStop(c order.Command, q domain.Quote) string {
	last, trigger := portfolio.Rational(q.Last), portfolio.Rational(&c.StopPrice)
	if last == nil || last.Sign() <= 0 || trigger == nil {
		return "Нет цены последней сделки для проверки стопа."
	}
	if c.Condition == order.LastUp && last.Cmp(trigger) >= 0 || c.Condition == order.LastDown && last.Cmp(trigger) <= 0 {
		return "Условие уже выполнено. Измените цену или направление стопа."
	}
	return ""
}

func checkPurchase(t app.Ticket, row portfolio.Row, e order.Estimate, funds order.Funds) string {
	if err := funds.CheckBuy(row, t.Draft, t.UseMargin); err != nil {
		return err.Error()
	}
	if t.UseMargin {
		confirmed := portfolio.Rational(t.Borrowed())
		current := portfolio.Rational(funds.Borrowed(e))
		if confirmed == nil || current == nil || current.Cmp(confirmed) > 0 {
			return "Оценка займа изменилась. Проверьте сумму ещё раз."
		}
	}
	return ""
}

const (
	reviewLifetime  = 30 * time.Second
	positionChanged = "Позиция изменилась или недоступна. Проверьте продажу заново."
	reviewExpired   = "Проверка устарела. Проверьте заявку ещё раз."
)

// preflight is read-only. Return the last safe start time for this write.
// A changed position, tick or lot must never silently rewrite the command.
func preflight(ctx context.Context, src tradeReader, t app.Ticket, c order.Command) (time.Time, string) {
	if c.Validate() != nil || t.Row.Params.AccountID != c.AccountID || c.Side != t.Draft.Side || c.Symbol != t.Draft.Symbol {
		return time.Time{}, "Некорректная заявка."
	}
	snap := readOrderData(ctx, src, c.AccountID, c.Symbol, t.FromMarket && c.Side == order.Buy)
	if snap.message != "" {
		return time.Time{}, snap.message
	}
	row := snap.row
	// Use the latest account-specific permission for the command, even
	// when buying a new position with cash from the market browser.
	if err := order.CheckAccess(row, c.Side); err != nil {
		return time.Time{}, err.Error()
	}
	if row.Params.TradeLotSize != t.Row.Params.TradeLotSize || row.Asset.QuoteCurrency != t.Row.Asset.QuoteCurrency || row.Asset.ID != t.Row.Asset.ID {
		return time.Time{}, "Условия торговли изменились. Проверьте заявку заново."
	}
	e, err := t.Draft.Estimate(row)
	if err != nil {
		return time.Time{}, err.Error()
	}
	if e.Units != c.Units {
		return time.Time{}, "Изменился объём заявки."
	}
	if c.Side == order.Buy {
		if msg := checkPurchase(t, row, e, snap.funds); msg != "" {
			return time.Time{}, msg
		}
	} else {
		current, reviewed := row.Position.Quantity, t.Row.Position.Quantity
		if current == nil || reviewed == nil || !sameValue(*current, *reviewed) {
			return time.Time{}, positionChanged
		}
		if msg := checkSaleOrders(ctx, src, c, row); msg != "" {
			return time.Time{}, msg
		}
	}
	// Anchor the broker's quote age before the clock request, so network
	// latency can only shorten the remaining lifetime.
	checked := time.Now()
	now, err := src.Clock(ctx)
	if err != nil {
		return time.Time{}, "Не удалось сверить время с Финамом."
	}
	sendBy := t.CheckedAt.Add(reviewLifetime)
	if c.Kind != order.Limit {
		left, fresh := order.QuoteLifetime(row.Quote, c.Kind, c.Side, now)
		if !fresh {
			return time.Time{}, "Нет свежей котировки. Повторите проверку позже."
		}
		if until := checked.Add(left); until.Before(sendBy) {
			sendBy = until
		}
	}
	if c.Kind.HasStop() {
		if msg := checkStop(c, row.Quote); msg != "" {
			return time.Time{}, msg
		}
	}
	ok, err := src.Scheduled(ctx, c.Symbol, now)
	if err != nil {
		return time.Time{}, "Не удалось проверить расписание торгов."
	}
	if !ok {
		return time.Time{}, "Сейчас нет торговой сессии по этой бумаге."
	}
	// Other orders can consume cash or collateral during the preceding reads.
	if c.Side == order.Buy {
		a, err := src.GetAccount(ctx, c.AccountID)
		if err != nil || a.ID != c.AccountID {
			return time.Time{}, "Не удалось повторно проверить доступные средства."
		}
		return sendBy, checkPurchase(t, row, e, order.FundsFor(a, row))
	}
	// A new stop can reserve units without changing the reported position.
	if msg := checkSaleOrders(ctx, src, c, row); msg != "" {
		return time.Time{}, msg
	}
	// GetAccount can include theoretical positions. A buy might have been
	// cancelled or an earlier sell filled while we checked active orders.
	if !unchangedPosition(ctx, src, c, t.Row.Position.Quantity) {
		return time.Time{}, positionChanged
	}
	return sendBy, ""
}

func unchangedPosition(ctx context.Context, src accountReader, c order.Command, expected *domain.Decimal) bool {
	a, err := src.GetAccount(ctx, c.AccountID)
	if err != nil || a.ID != c.AccountID || expected == nil {
		return false
	}
	for _, p := range a.Positions {
		if p.Symbol == c.Symbol {
			return p.Quantity != nil && sameValue(*p.Quantity, *expected)
		}
	}
	return false
}

// Suspend can stop the monotonic clock on Linux. Check both clocks and
// reject sudden wall-time jumps, including a suspend during the final reads.
func expired(start, now time.Time) bool {
	elapsed := now.Sub(start)
	wall := now.Round(0).Sub(start.Round(0))
	return start.IsZero() || elapsed < 0 || elapsed > reviewLifetime || wall < 0 || wall > reviewLifetime || wall-elapsed > time.Second || elapsed-wall > time.Second
}

func submit(ctx context.Context, src trader, j journal, account string, t app.Ticket) tradeResult {
	if expired(t.CheckedAt, time.Now()) {
		return rejected(reviewExpired)
	}
	c, err := commandFor(t, account)
	if err != nil {
		return rejected(err.Error())
	}
	sendBy, msg := preflight(ctx, src, t, c)
	if msg != "" {
		return rejected(msg)
	}
	c.SendBy = sendBy
	if now := time.Now(); ctx.Err() != nil || expired(t.CheckedAt, now) || c.Expired(now) {
		return rejected(reviewExpired)
	}
	s := intent(c, time.Now().UTC())
	if err := j.record(s); err != nil {
		return rejected(err.Error())
	}
	if now := time.Now(); ctx.Err() != nil || expired(t.CheckedAt, now) || c.Expired(now) {
		return finishTrade(j, s, order.State{}, finam.ErrOrderExpired)
	}
	r, err := src.PlaceOrder(ctx, c)
	if err == nil && (!sameOrder(s, r) || r.ClientID != s.ClientID || r.Status == 0) {
		err = finam.ErrOrderUnknown
	}
	result := finishTrade(j, s, r, err)
	if result.notSent {
		switch status.Code(err) {
		case codes.InvalidArgument, codes.FailedPrecondition:
			result.placementRejected = true
		}
	}
	return result
}

func cancelTrade(ctx context.Context, src trader, j journal, account string, s order.State) tradeResult {
	start := time.Now()
	if s.AccountID != account || !s.CanCancel() {
		return rejected("Снятие заявки недоступно. Обновите список.")
	}
	if err := src.CheckTradeAccess(ctx, account); err != nil {
		return rejected(tradeFailure(err))
	}
	r, err := src.GetOrder(ctx, account, s.ID)
	if err != nil || r.ID != s.ID || !sameOrder(s, r) || r.ClientID != s.ClientID {
		return rejected("Не удалось сверить заявку. Обновите список.")
	}
	if !r.CanCancel() || r.Status != s.Status || !sameValue(r.Remaining, s.Remaining) || !sameValue(r.Executed, s.Executed) {
		return tradeResult{notSent: true, state: r, message: "Состояние изменилось. Отмена не отправлена."}
	}
	if ctx.Err() != nil {
		return rejected("Обновите заявку и повторите проверку.")
	}
	r.At = time.Now().UTC()
	if err := j.record(r); err != nil {
		return rejected(err.Error())
	}
	if ctx.Err() != nil || expired(start, time.Now()) {
		j.clear(r)
		return rejected("Отмена прервана. Обновите заявку.")
	}
	reply, err := src.CancelOrder(ctx, account, r.ID)
	if err == nil && (reply.ID != r.ID || reply.ClientID != r.ClientID || !sameOrder(r, reply) || !reply.Status.Final() && reply.Status != order.PendingCancel) {
		err = finam.ErrOrderUnknown
	}
	return finishTrade(j, r, reply, err)
}

func finishTrade(j journal, original, reply order.State, err error) tradeResult {
	if errors.Is(err, finam.ErrOrderUnknown) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		original.Uncertain = true
		return tradeResult{state: original}
	}
	if j.clear(original) != nil {
		original.Uncertain = true
		return tradeResult{state: original, message: "Не удалось обновить журнал. Сверьте статус у брокера."}
	}
	if err != nil {
		return rejected(tradeFailure(err))
	}
	return tradeResult{state: reply}
}

func tradeFailure(err error) string {
	if errors.Is(err, finam.ErrOrderExpired) {
		return reviewExpired
	}
	if errors.Is(err, finam.ErrTradingDenied) {
		return "Ключ разрешает только просмотр. Нужен доступ к торговле."
	}
	if errors.Is(err, finam.ErrAccountDenied) {
		return "Этот счёт недоступен для текущего ключа."
	}
	switch status.Code(err) {
	case codes.PermissionDenied, codes.Unauthenticated:
		return "Проверьте права ключа и доступ к счёту."
	case codes.InvalidArgument, codes.FailedPrecondition:
		return "Финам отклонил запрос. Проверьте параметры и состояние заявки."
	}
	return "Не удалось выполнить операцию. Проверьте связь и права ключа."
}
