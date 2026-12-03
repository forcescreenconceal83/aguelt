// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/genproto/googleapis/type/money"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestAssetRequestsRequireAnAccountAndSymbol(t *testing.T) {
	var client Client
	for _, args := range [][2]string{{"", "T@EX"}, {"a", " "}} {
		if _, err := client.GetAsset(t.Context(), args[0], args[1]); err == nil {
			t.Error("GetAsset accepted incomplete input")
		}
		if _, err := client.GetAssetParams(t.Context(), args[0], args[1]); err == nil {
			t.Error("GetAssetParams accepted incomplete input")
		}
	}
}

func TestMapAsset(t *testing.T) {
	value := func(s string) *decimal.Decimal { return &decimal.Decimal{Value: s} }
	src := &assets.GetAssetResponse{
		Board: "B", Ticker: "T", Mic: "EX", Id: "1", Isin: "i", Type: "bond", Name: "name",
		Decimals: 5, MinStep: 2, LotSize: value("1.00"), PriceCost: 0.00000001, QuoteCurrency: "RUB",
		AssetDetails: &assets.GetAssetResponse_BondDetails_{BondDetails: &assets.GetAssetResponse_BondDetails{
			BondFaceValue: value("123456789012345678.01"), Currency: "USD",
		}},
	}
	got, err := mapAsset(src, "T@EX")
	want := domain.Asset{
		Symbol: "T@EX", Board: "B", Ticker: "T", MIC: "EX", ID: "1", ISIN: "i", Type: "bond", Name: "name",
		Decimals: 5, MinStep: 2, LotSize: new(domain.Decimal("1.00")), PriceCost: "0.00000001", QuoteCurrency: "RUB",
		Bond: &domain.BondDetails{FaceValue: new(domain.Decimal("123456789012345678.01")), Currency: "USD"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("fixed step asset: %+v, %v", got, err)
	}
	src.MinStep = 0
	src.PriceStep = &assets.GetAssetResponse_PriceStep{
		Step: value("0.001"), ThresholdPrice: value("100"), StepFromThreshold: value("0.05"),
	}
	expires := time.Date(2026, 1, 1, 0, 0, 0, 2, time.UTC)
	src.AssetDetails = &assets.GetAssetResponse_OptionDetails_{OptionDetails: &assets.GetAssetResponse_OptionDetails{
		ExpirationDate: timestamppb.New(expires), ContractSize: value("10"), Strike: value("0"),
	}}
	got, err = mapAsset(src, "T@EX")
	want.MinStep, want.Bond = 0, nil
	want.PriceStep = &domain.PriceStep{
		Step: new(domain.Decimal("0.001")), ThresholdPrice: new(domain.Decimal("100")), StepFromThreshold: new(domain.Decimal("0.05")),
	}
	want.Option = &domain.OptionDetails{ExpirationDate: &expires, ContractSize: new(domain.Decimal("10")), Strike: new(domain.Decimal("0"))}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("variable step asset: %+v, %v", got, err)
	}
	src.AssetDetails = &assets.GetAssetResponse_FutureDetails_{FutureDetails: &assets.GetAssetResponse_FutureDetails{
		ExpirationDate: timestamppb.New(expires),
	}}
	got, err = mapAsset(src, "T@EX")
	want.Option, want.Future = nil, &domain.FutureDetails{ExpirationDate: &expires}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("future: %+v, %v", got, err)
	}
}

func TestMapAssetParams(t *testing.T) {
	src := &assets.GetAssetParamsResponse{AccountId: "account", Symbol: "T@EX", Tradeable: true}
	got, err := mapAssetParams(src, "account", "T@EX")
	if err != nil || got.IsTradable != nil || got.TradeLotSize != 0 || got.Longable != nil || got.LongRiskRate != nil || got.ShortInitialMargin != nil {
		t.Fatalf("missing fields: %+v, %v", got, err)
	}
	src.IsTradable = wrapperspb.Bool(false)
	src.TradeLotSize = 10
	src.PriceType = assets.PriceType_NON_NEGATIVE
	src.Longable = &assets.Longable{Value: assets.Longable_AVAILABLE}
	src.Shortable = &assets.Shortable{Value: assets.Shortable_HTB, HaltedDays: 2}
	src.LongRiskRate = &decimal.Decimal{Value: "0"}
	src.ShortRiskRate = &decimal.Decimal{Value: "0.123456789012345678"}
	src.LongInitialMargin = &money.Money{CurrencyCode: "RUB", Units: 3, Nanos: 1}
	src.ShortInitialMargin = &money.Money{CurrencyCode: "USD", Units: 4, Nanos: 2}
	got, err = mapAssetParams(src, "account", "T@EX")
	src.IsTradable.Value = true
	want := domain.AssetParams{
		AccountID: "account", Symbol: "T@EX", IsTradable: new(false), TradeLotSize: 10, PriceType: "NON_NEGATIVE",
		Longable:     &domain.TradeAvailability{Status: "AVAILABLE"},
		Shortable:    &domain.TradeAvailability{Status: "HTB", HaltedDays: 2},
		LongRiskRate: new(domain.Decimal("0")), ShortRiskRate: new(domain.Decimal("0.123456789012345678")),
		LongInitialMargin:  &domain.Money{Currency: "RUB", Units: 3, Nanos: 1},
		ShortInitialMargin: &domain.Money{Currency: "USD", Units: 4, Nanos: 2},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("trading parameters: %+v, %v", got, err)
	}
}

func TestMapAssetRejectsBadResponses(t *testing.T) {
	for _, src := range []*assets.GetAssetResponse{
		nil, {}, {Ticker: "T", Mic: "other"}, {Ticker: "T", Mic: "EX", PriceCost: math.NaN()},
		{Ticker: "T", Mic: "EX", PriceStep: &assets.GetAssetResponse_PriceStep{Step: &decimal.Decimal{Value: "secret"}}},
		{Ticker: "T", Mic: "EX", AssetDetails: &assets.GetAssetResponse_FutureDetails_{FutureDetails: &assets.GetAssetResponse_FutureDetails{ExpirationDate: &timestamppb.Timestamp{Nanos: -1}}}},
	} {
		got, err := mapAsset(src, "T@EX")
		if err == nil || strings.Contains(err.Error(), "secret") || got != (domain.Asset{}) {
			t.Errorf("unsafe asset result: %+v, %v", got, err)
		}
	}
	for _, src := range []*assets.GetAssetParamsResponse{
		nil, {AccountId: "secret", Symbol: "T@EX"}, {AccountId: "a", Symbol: "secret"},
		{AccountId: "a", Symbol: "T@EX", TradeLotSize: -1},
		{AccountId: "a", Symbol: "T@EX", LongRiskRate: &decimal.Decimal{Value: "secret"}},
		{AccountId: "a", Symbol: "T@EX", ShortInitialMargin: &money.Money{Units: 1, Nanos: -1}},
	} {
		got, err := mapAssetParams(src, "a", "T@EX")
		if err == nil || strings.Contains(err.Error(), "secret") || got != (domain.AssetParams{}) {
			t.Errorf("unsafe trading parameters: %+v, %v", got, err)
		}
	}
}
