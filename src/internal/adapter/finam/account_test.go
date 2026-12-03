// free signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/genproto/googleapis/type/money"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestAccountRequiresInputBeforeAuthorization(t *testing.T) {
	c := new(Client)
	if _, err := c.GetAccount(t.Context(), " "); err == nil {
		t.Fatal("GetAccount accepted an empty account ID")
	}
	if err := c.SubscribeAccount(t.Context(), "test", nil); err == nil {
		t.Fatal("SubscribeAccount accepted a nil callback")
	}
	if err := c.SubscribeAccount(t.Context(), "", func(domain.Account) error { return nil }); err == nil {
		t.Fatal("SubscribeAccount accepted an empty account ID")
	}
}

func TestMapAccountSnapshot(t *testing.T) {
	value := func(s string) *decimal.Decimal { return &decimal.Decimal{Value: s} }
	opened := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	src := &accounts.GetAccountResponse{
		AccountId: "test", Type: "example", Status: "active",
		Equity:           value("132456789012345678.000000001"),
		UnrealizedProfit: value("0"),
		OpenAccountDate:  timestamppb.New(opened),
		Cash: []*money.Money{
			{CurrencyCode: "RUB", Units: 100, Nanos: 1},
			{CurrencyCode: "USD", Nanos: -120000001},
		},
		Positions: []*accounts.Position{
			{Symbol: "A@B", Quantity: value("-10"), DailyPnl: value("0"),
				UnrealizedPnl: value("-2.21"), CurrentPrice: value("1.234567890"),
				AveragePrice: value("1.01"), CurrentPriceCurrency: "USD", AveragePriceCurrency: "RUB"},
			{Symbol: "C@D", Quantity: value("0")},
		},
		Portfolio: &accounts.GetAccountResponse_PortfolioMc{PortfolioMc: &accounts.MC{
			AvailableCash: value("250"), InitialMargin: value("11"), MaintenanceMargin: value("9"),
		}},
	}
	got, err := mapAccount(src, "test")
	if err != nil {
		t.Fatal(err)
	}
	// Mutating the wire response must not change a snapshot after delivery.
	src.Cash[0].Units = 0
	src.Positions[0].Quantity.Value = "0"
	check := func(n *domain.Decimal, want string) {
		t.Helper()
		if n == nil {
			t.Errorf("missing decimal, want %s", want)
		} else if string(*n) != want {
			t.Errorf("decimal %s, want %s", *n, want)
		}
	}
	if got.ID != "test" || got.Type != "example" || got.Status != "active" ||
		got.OpenAccountDate == nil || !got.OpenAccountDate.Equal(opened) ||
		got.FirstTradeDate != nil || got.FirstNonTradeDate != nil {
		t.Fatal("account identity or dates changed")
	}
	check(got.Equity, "132456789012345678.000000001")
	check(got.UnrealizedProfit, "0")
	if !reflect.DeepEqual(got.Cash, []domain.Money{
		{Currency: "RUB", Units: 100, Nanos: 1},
		{Currency: "USD", Nanos: -120000001},
	}) {
		t.Fatalf("cash changed: %+v", got.Cash)
	}
	if len(got.Positions) != 2 || got.Positions[0].Symbol != "A@B" || got.Positions[1].Symbol != "C@D" {
		t.Fatal("positions lost or reordered")
	}
	p := got.Positions[0]
	if p.CurrentPriceCurrency != "USD" || p.AveragePriceCurrency != "RUB" {
		t.Fatal("price currencies should be independent")
	}
	check(p.Quantity, "-10")
	check(p.CurrentPrice, "1.234567890")
	check(p.AveragePrice, "1.01")
	check(p.DailyPnL, "0")
	check(p.UnrealizedPnL, "-2.21")
	check(got.Positions[1].Quantity, "0")
	if got.Positions[1].DailyPnL != nil || got.Portfolio == nil || got.Portfolio.Kind != "MC" {
		t.Fatal("unexpected position or portfolio")
	}
	check(got.Portfolio.AvailableCash, "250")
	check(got.Portfolio.InitialMargin, "11")
	check(got.Portfolio.MaintenanceMargin, "9")
}

func TestMapAccountPortfolioVariants(t *testing.T) {
	src := &accounts.GetAccountResponse{AccountId: "test"}
	got, err := mapAccount(src, "test")
	if err != nil || got.Equity != nil || got.Portfolio != nil || len(got.Positions) != 0 {
		t.Fatal("an empty account must not invent balances or a market")
	}
	src.Portfolio = &accounts.GetAccountResponse_PortfolioMct{PortfolioMct: &accounts.MCT{}}
	got, err = mapAccount(src, "test")
	if err != nil || got.Portfolio == nil || got.Portfolio.Kind != "MCT" || got.Portfolio.AvailableCash != nil {
		t.Fatal("expected MCT")
	}
	src.Portfolio = &accounts.GetAccountResponse_PortfolioForts{PortfolioForts: &accounts.FORTS{
		MoneyReserved: &decimal.Decimal{Value: "100"},
	}}
	src.Positions = []*accounts.Position{{Symbol: "F@TEST", MaintenanceMargin: &decimal.Decimal{Value: "42"}}}
	got, err = mapAccount(src, "test")
	if err != nil || got.Portfolio == nil || got.Portfolio.Kind != "FORTS" || got.Portfolio.MoneyReserved == nil ||
		*got.Portfolio.MoneyReserved != "100" || len(got.Positions) != 1 {
		t.Fatal("expected FORTS")
	}
	p := got.Positions[0]
	if p.MaintenanceMargin == nil || *p.MaintenanceMargin != "42" || p.AveragePrice != nil || p.DailyPnL != nil {
		t.Fatal("FORTS optional fields changed")
	}
}

func TestMapAccountRejectsInvalidSnapshot(t *testing.T) {
	const id = "private-id"
	for name, msg := range map[string]*accounts.GetAccountResponse{
		"missing":          nil,
		"other account":    {AccountId: "private-other"},
		"invalid number":   {AccountId: id, Positions: []*accounts.Position{{Symbol: "A", CurrentPrice: &decimal.Decimal{Value: "private-invalid"}}}},
		"invalid date":     {AccountId: id, FirstTradeDate: &timestamppb.Timestamp{Nanos: -1}},
		"invalid nanos":    {AccountId: id, Cash: []*money.Money{{Nanos: 1_000_000_000}}},
		"invalid sign":     {AccountId: id, Cash: []*money.Money{{Units: 1, Nanos: -1}}},
		"missing balance":  {AccountId: id, Cash: []*money.Money{nil}},
		"missing position": {AccountId: id, Positions: []*accounts.Position{nil}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := mapAccount(msg, id)
			if err == nil || strings.Contains(err.Error(), "private") || !reflect.DeepEqual(got, domain.Account{}) {
				t.Fatal("expected sanitized error and no partial result")
			}
		})
	}
}
