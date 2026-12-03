// 📡 Trading signals: https://194-242-56-10.sslip.io/m/gh
package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
)

func sampleOperations(m *Model) {
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	filled := domain.Trade{
		At: from.Add(time.Hour), Symbol: "A@ONE", Side: "BUY", Price: new(domain.Decimal("31.80")),
		Quantity: new(domain.Decimal("10")), Commission: &domain.Money{Currency: "RUB", Nanos: 150_000_000},
	}
	sold := domain.Trade{At: from.Add(3 * time.Hour), Symbol: "A@TWO", Side: "SELL"}
	tx := []domain.Transaction{
		{At: from, Category: "DEPOSIT"},
		{At: from.Add(2 * time.Hour), Category: "INCOME", Name: "ДИВИДЕНДЫ", Symbols: []string{"A@ONE", "B@ONE"}},
		{At: from.Add(4 * time.Hour), Category: "COMMISSION"},
	}
	// The same partial fill can occur twice with no ID. A single
	// transaction can reference multiple instruments.
	m.Ops.Apply(from, from.AddDate(0, 0, 30), []domain.Trade{filled, filled, sold}, tx, "", "")
}

func TestOperationsMenuAndDetailNavigation(t *testing.T) {
	m := Model{Page: Holdings, ViewOnly: true}
	press(t, &m, Help, None, Holdings)
	press(t, &m, Up, None, Holdings)
	press(t, &m, Right, None, Holdings)
	press(t, &m, Accept, FetchOperations, Operations)
	o := &m.Ops
	if !o.Loading || o.Days != 30 || o.Filtered() {
		t.Fatal("expected 30 days of account history")
	}
	press(t, &m, Refresh, None, Operations)
	press(t, &m, Accept, None, Operations)
	sampleOperations(&m)
	if len(o.Rows) != 6 || !slices.Equal(o.Symbols, []string{"", "A@ONE", "A@TWO", "B@ONE"}) {
		t.Fatal("lost partial fills or repeated a multi-symbol cash flow")
	}
	for i, title := range []string{"Комиссия", "Продажа", "Дивиденды", "Покупка", "Покупка", "Пополнение"} {
		if o.Rows[i].Title != title {
			t.Fatalf("unexpected operation at %d: %s", i, o.Rows[i].Title)
		}
	}
	press(t, &m, Right, None, Operations)
	press(t, &m, Accept, None, Operations)
	if !o.Detail || o.Index != 4 || o.Rows[o.Index].Trade.Commission.Nanos != 150_000_000 {
		t.Fatal("expected fill details with reported fee")
	}
	press(t, &m, Up, None, Operations)
	press(t, &m, Back, None, Operations)
	if o.Detail || o.Index != 3 {
		t.Fatal("return lost selection")
	}
	press(t, &m, Accept, None, Operations)
	press(t, &m, Toggle, None, Operations)
	if o.Detail || o.Symbol != "A@ONE" || len(o.Rows) != 3 || o.Rows[0].Tx == nil {
		t.Fatal("instrument shortcut did not include both fills and the dividend")
	}
	press(t, &m, Accept, None, Operations)
	press(t, &m, Toggle, None, Operations)
	if !o.Detail {
		t.Fatal("automatically chose one symbol from a grouped transaction")
	}
	press(t, &m, Back, None, Operations)
	press(t, &m, Back, None, Holdings)
	if len(o.all) != 0 || o.Filtered() || m.Ticket.Active() || m.Book.Mode != 0 {
		t.Fatal("history retained operations or entered trading")
	}
}

func TestOperationsFiltersAndPeriodChanges(t *testing.T) {
	m := Model{Page: Cash}
	press(t, &m, Toggle, FetchOperations, Operations)
	sampleOperations(&m)
	o := &m.Ops
	press(t, &m, Toggle, None, Operations)
	press(t, &m, Right, None, Operations)
	if !o.Filtering || o.TypeLabel() != "Покупки" || len(o.Rows) != 2 {
		t.Fatal("filter must update locally")
	}
	press(t, &m, Down, None, Operations)
	press(t, &m, Left, None, Operations)
	press(t, &m, Accept, None, Operations)
	press(t, &m, Accept, None, Operations)
	if o.Filtering || o.Detail || o.Symbol != "B@ONE" || len(o.Rows) != 0 {
		t.Fatal("combined filters did not produce an empty, non-actionable list")
	}
	for _, days := range []int{90, 1, 7, 30} {
		press(t, &m, Next, FetchOperations, Operations)
		if !o.Loading || o.Days != days || o.Symbol != "B@ONE" || o.group != purchases || len(o.all) != 0 {
			t.Fatal("period change lost filters or retained stale data")
		}
	}
	press(t, &m, Prev, FetchOperations, Operations)
	o.Fail("Нет связи")
	press(t, &m, ActionY, FetchOperations, Operations)
	if o.Days != 7 || o.Problem != "" || !o.Loading {
		t.Fatal("refresh did not retry the chosen period")
	}
	sampleOperations(&m)
	press(t, &m, Toggle, None, Operations)
	press(t, &m, ActionY, None, Operations)
	if !o.Filtering || o.Filtered() || len(o.Rows) != 6 {
		t.Fatal("filter reset should restore every operation without a network call")
	}
	press(t, &m, Back, None, Operations)
	press(t, &m, Back, None, Cash)
}

func TestOperationsFromInstrumentAndAccountChange(t *testing.T) {
	m := ticketModel()
	m.Depth.Active = true
	symbol := m.Selected()
	if m.navigate(NavOperations) != FetchOperations || m.Ops.Symbol != symbol || m.Depth.Active {
		t.Fatal("history was not scoped to the current instrument")
	}
	sampleOperations(&m)
	if !slices.Contains(m.Ops.Symbols, symbol) || len(m.Ops.Rows) != 0 {
		t.Fatal("missing symbol silently cleared the instrument filter")
	}
	press(t, &m, Back, None, Instrument)
	if !m.Depth.Active || m.Selected() != symbol || !m.Depth.Updated.IsZero() {
		t.Fatal("expected same instrument and a fresh depth load")
	}
	m.navigate(NavOperations)
	m.Portfolio.Rows = nil
	press(t, &m, Back, None, Holdings)
	m.navigate(NavOperations)
	sampleOperations(&m)
	if m.navigate(NavAccounts) != LeaveAccount || len(m.Ops.Rows) != 0 || len(m.Ops.all) != 0 || len(m.Ops.Symbols) != 0 {
		t.Fatal("history leaked across accounts")
	}
}

func TestOperationsIncomeRequiresBrokerDescription(t *testing.T) {
	for _, tc := range []struct{ category, name, want string }{
		{"INCOME", "Выплата купона", "Купон"},
		{"INCOME", "", "Доход"},
		{"TAX", "Налог на дивиденды", "Налог"},
		{"WITHDRAW", "", "Вывод средств"},
		{"UNRECOGNIZED", "", "Прочее"},
	} {
		_, title := movementLabel(&domain.Transaction{Category: tc.category, Name: tc.name})
		if title != tc.want {
			t.Errorf("%s returned %s", tc.category, title)
		}
	}
}
