package finam

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (c *Client) GetAsset(ctx context.Context, accountID, symbol string) (domain.Asset, error) {
	symbol = strings.TrimSpace(symbol)
	if strings.TrimSpace(accountID) == "" || symbol == "" {
		return domain.Asset{}, errors.New("GetAsset: account ID and symbol are required")
	}
	ctx, cancel, err := c.authorize(ctx, accountID, readRequest)
	if err != nil {
		return domain.Asset{}, err
	}
	defer cancel()
	resp, err := c.assets.GetAsset(ctx, &assets.GetAssetRequest{AccountId: accountID, Symbol: symbol})
	if err != nil {
		return domain.Asset{}, rpcError("GetAsset", err)
	}
	return mapAsset(resp, symbol)
}

func (c *Client) GetAssetParams(ctx context.Context, accountID, symbol string) (domain.AssetParams, error) {
	symbol = strings.TrimSpace(symbol)
	if strings.TrimSpace(accountID) == "" || symbol == "" {
		return domain.AssetParams{}, errors.New("GetAssetParams: account ID and symbol are required")
	}
	ctx, cancel, err := c.authorize(ctx, accountID, readRequest)
	if err != nil {
		return domain.AssetParams{}, err
	}
	defer cancel()
	resp, err := c.assets.GetAssetParams(ctx, &assets.GetAssetParamsRequest{AccountId: accountID, Symbol: symbol})
	if err != nil {
		return domain.AssetParams{}, rpcError("GetAssetParams", err)
	}
	return mapAssetParams(resp, accountID, symbol)
}

func mapAsset(src *assets.GetAssetResponse, symbol string) (domain.Asset, error) {
	if src == nil || src.Ticker == "" || src.Mic == "" || src.Decimals < 0 || src.MinStep < 0 {
		return domain.Asset{}, errors.New("GetAsset: invalid instrument")
	}
	if symbol != src.Ticker && symbol != src.Ticker+"@"+src.Mic {
		return domain.Asset{}, errors.New("GetAsset: mismatched symbol")
	}
	if math.IsNaN(src.PriceCost) || math.IsInf(src.PriceCost, 0) {
		return domain.Asset{}, errors.New("GetAsset: invalid price_cost")
	}
	var invalid error
	amount := func(field string, v *decimal.Decimal) *domain.Decimal {
		n, err := number(v)
		if err != nil && invalid == nil {
			invalid = fmt.Errorf("GetAsset: invalid %s", field)
		}
		return n
	}
	expiry := func(v *timestamppb.Timestamp) *time.Time {
		if v == nil {
			return nil
		}
		if !v.IsValid() && invalid == nil {
			invalid = errors.New("GetAsset: invalid expiration_date")
		}
		t := v.AsTime()
		return &t
	}
	out := domain.Asset{
		Symbol: symbol, Board: src.Board, ID: src.Id, Ticker: src.Ticker,
		MIC: src.Mic, ISIN: src.Isin, Type: src.Type, Name: src.Name,
		QuoteCurrency: src.QuoteCurrency, Decimals: src.Decimals, MinStep: src.MinStep,
		LotSize: amount("lot_size", src.LotSize),
		// The wire field is a double. Preserve its shortest round-trip decimal.
		PriceCost: domain.Decimal(strconv.FormatFloat(src.PriceCost, 'f', -1, 64)),
	}
	if p := src.PriceStep; p != nil {
		out.PriceStep = &domain.PriceStep{
			Step:              amount("step", p.Step),
			ThresholdPrice:    amount("threshold_price", p.ThresholdPrice),
			StepFromThreshold: amount("step_from_threshold", p.StepFromThreshold),
		}
	}
	if f := src.GetFutureDetails(); f != nil {
		out.Future = &domain.FutureDetails{
			ExpirationDate: expiry(f.ExpirationDate),
			ContractSize:   amount("contract_size", f.ContractSize),
		}
	}
	if o := src.GetOptionDetails(); o != nil {
		out.Option = &domain.OptionDetails{
			ExpirationDate: expiry(o.ExpirationDate),
			ContractSize:   amount("contract_size", o.ContractSize),
			Strike:         amount("strike", o.Strike),
		}
	}
	if b := src.GetBondDetails(); b != nil {
		out.Bond = &domain.BondDetails{
			FaceValue: amount("bond_face_value", b.BondFaceValue), Currency: b.Currency,
		}
	}
	if invalid != nil {
		return domain.Asset{}, invalid
	}
	return out, nil
}

func mapAssetParams(src *assets.GetAssetParamsResponse, accountID, symbol string) (domain.AssetParams, error) {
	if src == nil || src.AccountId != accountID || src.Symbol != symbol || src.TradeLotSize < 0 {
		return domain.AssetParams{}, errors.New("GetAssetParams: invalid or mismatched response")
	}
	out := domain.AssetParams{
		AccountID: accountID, Symbol: symbol, PriceType: src.PriceType.String(),
		TradeLotSize: src.TradeLotSize,
	}
	// Deprecated tradeable cannot distinguish false from a missing value.
	if src.IsTradable != nil {
		v := src.IsTradable.Value
		out.IsTradable = &v
	}
	if v := src.Longable; v != nil {
		out.Longable = &domain.TradeAvailability{Status: v.Value.String(), HaltedDays: v.HaltedDays}
	}
	if v := src.Shortable; v != nil {
		out.Shortable = &domain.TradeAvailability{Status: v.Value.String(), HaltedDays: v.HaltedDays}
	}
	var err error
	if out.LongRiskRate, err = number(src.LongRiskRate); err != nil {
		return domain.AssetParams{}, errors.New("GetAssetParams: invalid long_risk_rate")
	}
	if out.ShortRiskRate, err = number(src.ShortRiskRate); err != nil {
		return domain.AssetParams{}, errors.New("GetAssetParams: invalid short_risk_rate")
	}
	if out.LongInitialMargin, err = mapMoney(src.LongInitialMargin); err != nil {
		return domain.AssetParams{}, errors.New("GetAssetParams: invalid long_initial_margin")
	}
	if out.ShortInitialMargin, err = mapMoney(src.ShortInitialMargin); err != nil {
		return domain.AssetParams{}, errors.New("GetAssetParams: invalid short_initial_margin")
	}
	return out, nil
}
