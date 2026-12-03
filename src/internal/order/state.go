// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package order

import (
	"errors"
	"strings"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

type Condition uint8

const (
	LastUp Condition = iota + 1
	LastDown
)

func (k Kind) HasStop() bool  { return k == Stop || k == StopLimit }
func (k Kind) HasLimit() bool { return k == Limit || k == StopLimit }

// Command is a single reviewed day order. Units are individual securities.
// The caller creates a new ClientID for each explicitly confirmed intent.
type Command struct {
	AccountID, ClientID, Symbol string
	SendBy                      time.Time // Local deadline for starting the write, never sent to the broker.
	Side                        Side
	Kind                        Kind
	Units                       int64
	LimitPrice, StopPrice       domain.Decimal
	Condition                   Condition
}

func (c Command) Validate() error {
	if strings.TrimSpace(c.AccountID) == "" || strings.TrimSpace(c.Symbol) == "" || strings.TrimSpace(c.ClientID) == "" || len(c.ClientID) > 20 || c.Units <= 0 ||
		c.Side != Buy && c.Side != Sell || c.Kind < Limit || c.Kind > StopLimit {
		return errors.New("Некорректные параметры заявки.")
	}
	return checkPrices(c.Kind, c.LimitPrice, c.StopPrice, c.Condition)
}

func checkPrices(k Kind, limit, stop domain.Decimal, cond Condition) error {
	if k.HasLimit() && positive(&limit) == nil || !k.HasLimit() && limit != "" {
		return errors.New("Проверьте лимитную цену.")
	}
	if k.HasStop() {
		if positive(&stop) == nil || cond != LastUp && cond != LastDown {
			return errors.New("Проверьте цену и условие активации.")
		}
	} else if stop != "" || cond != 0 {
		return errors.New("Лишнее условие активации.")
	}
	return nil
}

// Validity retains Finam's enum values, including unknown future values.
// Zero means the broker omitted the field or a legacy journal lacked it.
type Validity struct {
	TimeInForce int32 `json:",omitempty"`
	ValidBefore int32 `json:",omitempty"`
}

func DayValidity(kind Kind) Validity {
	v := Validity{TimeInForce: 1} // TIME_IN_FORCE_DAY
	if kind.HasStop() {
		v.ValidBefore = 1 // VALID_BEFORE_END_OF_DAY
	}
	return v
}

func (v Validity) Compatible(other Validity) bool {
	return (v.TimeInForce == 0 || other.TimeInForce == 0 || v.TimeInForce == other.TimeInForce) &&
		(v.ValidBefore == 0 || other.ValidBefore == 0 || v.ValidBefore == other.ValidBefore)
}

// Status values match Finam's OrderStatus. Keep unfamiliar states visible
// but never infer that cancellation or execution succeeded.
type Status int32

const (
	StatusNew          Status = 1
	Partial            Status = 2
	Filled             Status = 3
	Canceled           Status = 5
	PendingCancel      Status = 7
	Rejected           Status = 9
	PendingNew         Status = 11
	Failed             Status = 16
	Forwarding         Status = 17
	Waiting            Status = 18
	DeniedByBroker     Status = 19
	RejectedByExchange Status = 20
	Watching           Status = 21
)

func (s Status) String() string {
	if name := statusNames[s]; name != "" {
		return name
	}
	return "Статус неизвестен"
}

var statusNames = map[Status]string{
	1: "Активна", 2: "Частично исполнена", 3: "Исполнена", 4: "Завершена на день", 5: "Отменена", 6: "Заменена", 7: "Ожидает отмены", 9: "Отклонена", 10: "Приостановлена", 11: "На регистрации", 13: "Истёк срок", 16: "Ошибка", 17: "Передаётся", 18: "В ожидании", 19: "Отклонена брокером", 20: "Отклонена биржей", 21: "Ждёт условия", 22: "Сработала", 23: "Отключена", 24: "Ожидает связи", 27: "Защита SL", 28: "Сработал SL", 29: "Передача SL", 30: "Защита TP", 31: "Сработал TP", 32: "Коррекция TP", 33: "Передача TP", 34: "Защита коррекции TP",
}

func (s Status) Final() bool {
	switch s {
	case Filled, 4, Canceled, 6, Rejected, 13, Failed, DeniedByBroker, RejectedByExchange, 22, 23, 28, 31:
		return true
	}
	return false
}

type State struct {
	Validity
	Uncertain                                            bool // Local intent with no definitive broker reply yet.
	AccountID, ID, ClientID, Symbol, TriggeredID         string
	At                                                   time.Time
	Side                                                 Side
	Kind                                                 Kind
	Status                                               Status
	Quantity, Executed, Remaining, LimitPrice, StopPrice domain.Decimal
	Condition                                            Condition
}

func (s State) CanCancel() bool {
	if s.Uncertain || s.ID == "" || s.AccountID == "" || s.Symbol == "" || s.TriggeredID != "" || s.Side != Buy && s.Side != Sell || s.Kind < Limit || s.Kind > StopLimit {
		return false
	}
	if s.Status != StatusNew && s.Status != Partial && s.Status != Watching {
		return false
	}
	if s.Remaining != "" {
		return positive(&s.Remaining) != nil
	}
	return s.Status != Partial && positive(&s.Quantity) != nil
}
