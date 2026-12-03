// free signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/genproto/googleapis/type/money"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (c *Client) GetAccount(ctx context.Context, accountID string) (domain.Account, error) {
	if strings.TrimSpace(accountID) == "" {
		return domain.Account{}, errors.New("GetAccount: missing account ID")
	}
	ctx, cancel, err := c.authorize(ctx, accountID, readRequest)
	if err != nil {
		return domain.Account{}, err
	}
	defer cancel()

	resp, err := c.accounts.GetAccount(ctx, &accounts.GetAccountRequest{AccountId: accountID})
	if err != nil {
		return domain.Account{}, rpcError("GetAccount", err)
	}
	return mapAccount(resp, accountID)
}

// SubscribeAccount delivers broker snapshots in stream order. Returning an
// error from emit stops the stream and passes the error back to the caller.
func (c *Client) SubscribeAccount(ctx context.Context, accountID string, emit func(domain.Account) error) error {
	if strings.TrimSpace(accountID) == "" || emit == nil {
		return errors.New("SubscribeAccount: account ID and callback are required")
	}
	ctx, cancel, err := c.authorize(ctx, accountID, readStream)
	if err != nil {
		return err
	}
	defer cancel()

	return subscribe(ctx, c, "SubscribeAccount", wsRequest{Type: "ACCOUNT", Data: wsData{AccountID: accountID}},
		func() (grpc.ServerStreamingClient[accounts.GetAccountResponse], error) {
			return c.accounts.SubscribeAccount(ctx, &accounts.GetAccountRequest{AccountId: accountID})
		}, func(resp *accounts.GetAccountResponse) error {
			snapshot, err := mapAccount(resp, accountID)
			if err != nil {
				return err
			}
			return emit(snapshot)
		})
}

func mapMoney(v *money.Money) (*domain.Money, error) {
	if v == nil {
		return nil, nil
	}
	if v.Nanos < -999_999_999 || v.Nanos > 999_999_999 ||
		(v.Units > 0 && v.Nanos < 0) || (v.Units < 0 && v.Nanos > 0) {
		return nil, errors.New("invalid money amount")
	}
	return &domain.Money{Currency: v.CurrencyCode, Units: v.Units, Nanos: v.Nanos}, nil
}

func mapAccount(src *accounts.GetAccountResponse, accountID string) (domain.Account, error) {
	if src == nil || src.AccountId == "" || src.AccountId != accountID {
		return domain.Account{}, errors.New("account: missing or mismatched account ID")
	}

	// A malformed field invalidates the entire snapshot. Keep the first field
	// name for diagnostics, without disclosing the account or its values.
	var invalid error
	amount := func(field string, v *decimal.Decimal) *domain.Decimal {
		n, err := number(v)
		if err != nil && invalid == nil {
			invalid = fmt.Errorf("account: invalid %s", field)
		}
		return n
	}
	date := func(field string, v *timestamppb.Timestamp) *time.Time {
		if v == nil {
			return nil
		}
		if v.CheckValid() != nil && invalid == nil {
			invalid = fmt.Errorf("account: invalid %s", field)
		}
		t := v.AsTime()
		return &t
	}

	out := domain.Account{
		ID: src.AccountId, Type: src.Type, Status: src.Status,
		Equity:            amount("equity", src.Equity),
		UnrealizedProfit:  amount("unrealized_profit", src.UnrealizedProfit),
		OpenAccountDate:   date("open_account_date", src.OpenAccountDate),
		FirstTradeDate:    date("first_trade_date", src.FirstTradeDate),
		FirstNonTradeDate: date("first_non_trade_date", src.FirstNonTradeDate),
	}
	if src.Cash != nil {
		out.Cash = make([]domain.Money, len(src.Cash))
	}
	for i, v := range src.Cash {
		balance, err := mapMoney(v)
		if err != nil || balance == nil {
			return domain.Account{}, errors.New("account: invalid cash balance")
		}
		out.Cash[i] = *balance
	}
	if src.Positions != nil {
		out.Positions = make([]domain.Position, len(src.Positions))
	}
	for i, v := range src.Positions {
		if v == nil {
			return domain.Account{}, errors.New("account: missing position")
		}
		out.Positions[i] = domain.Position{
			Symbol:               v.Symbol,
			Quantity:             amount("quantity", v.Quantity),
			AveragePrice:         amount("average_price", v.AveragePrice),
			CurrentPrice:         amount("current_price", v.CurrentPrice),
			AveragePriceCurrency: v.AveragePriceCurrency,
			CurrentPriceCurrency: v.CurrentPriceCurrency,
			MaintenanceMargin:    amount("maintenance_margin", v.MaintenanceMargin),
			DailyPnL:             amount("daily_pnl", v.DailyPnl),
			UnrealizedPnL:        amount("unrealized_pnl", v.UnrealizedPnl),
		}
	}
	switch p := src.Portfolio.(type) {
	case *accounts.GetAccountResponse_PortfolioMc:
		out.Portfolio = &domain.Portfolio{
			Kind:              "MC",
			AvailableCash:     amount("available_cash", p.PortfolioMc.GetAvailableCash()),
			InitialMargin:     amount("initial_margin", p.PortfolioMc.GetInitialMargin()),
			MaintenanceMargin: amount("maintenance_margin", p.PortfolioMc.GetMaintenanceMargin()),
		}
	case *accounts.GetAccountResponse_PortfolioMct:
		out.Portfolio = &domain.Portfolio{Kind: "MCT"}
	case *accounts.GetAccountResponse_PortfolioForts:
		out.Portfolio = &domain.Portfolio{
			Kind:          "FORTS",
			AvailableCash: amount("available_cash", p.PortfolioForts.GetAvailableCash()),
			MoneyReserved: amount("money_reserved", p.PortfolioForts.GetMoneyReserved()),
		}
	}
	if invalid != nil {
		return domain.Account{}, invalid
	}
	return out, nil
}
