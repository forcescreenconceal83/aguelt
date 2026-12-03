package finam

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type assetServer struct {
	assets.UnimplementedAssetsServiceServer
}

func checkAssetCall(ctx context.Context, account, symbol string) error {
	if !slices.Equal(metadata.ValueFromIncomingContext(ctx, "authorization"), []string{"Bearer test-token"}) {
		return status.Error(codes.Unauthenticated, "missing or repeated authorization")
	}
	if account != "account1" || symbol != "T@EX" {
		return status.Error(codes.InvalidArgument, "private request details")
	}
	return nil
}

func (*assetServer) GetAsset(ctx context.Context, req *assets.GetAssetRequest) (*assets.GetAssetResponse, error) {
	if err := checkAssetCall(ctx, req.AccountId, req.Symbol); err != nil {
		return nil, err
	}
	return &assets.GetAssetResponse{Ticker: "T", Mic: "EX", LotSize: &decimal.Decimal{Value: "1"}}, nil
}

func (*assetServer) GetAssetParams(ctx context.Context, req *assets.GetAssetParamsRequest) (*assets.GetAssetParamsResponse, error) {
	if err := checkAssetCall(ctx, req.AccountId, req.Symbol); err != nil {
		return nil, err
	}
	return &assets.GetAssetParamsResponse{AccountId: req.AccountId, Symbol: req.Symbol, IsTradable: wrapperspb.Bool(false), TradeLotSize: 10}, nil
}

func TestAssetRPCs(t *testing.T) {
	client := testClient(t, func(s *grpc.Server) {
		assets.RegisterAssetsServiceServer(s, &assetServer{})
	})
	ctx := t.Context()
	asset, err := client.GetAsset(ctx, "account1", " T@EX ")
	if err != nil || asset.LotSize == nil || *asset.LotSize != "1" {
		t.Fatalf("GetAsset: %+v, %v", asset, err)
	}
	params, err := client.GetAssetParams(ctx, "account1", " T@EX ")
	if err != nil || params.TradeLotSize != 10 || params.IsTradable == nil || *params.IsTradable {
		t.Fatalf("GetAssetParams: %+v, %v", params, err)
	}
	_, assetErr := client.GetAsset(ctx, "other", "T@EX")
	_, paramsErr := client.GetAssetParams(ctx, "other", "T@EX")
	if !errors.Is(assetErr, ErrAccountDenied) || !errors.Is(paramsErr, ErrAccountDenied) {
		t.Errorf("unexpected access decisions: %v, %v", assetErr, paramsErr)
	}
	_, assetErr = client.GetAsset(ctx, "account1", "OTHER@EX")
	_, paramsErr = client.GetAssetParams(ctx, "account1", "OTHER@EX")
	for _, err := range []error{assetErr, paramsErr} {
		if status.Code(err) != codes.InvalidArgument || strings.Contains(err.Error(), "private") {
			t.Errorf("unexpected RPC error: %v", err)
		}
	}
}
