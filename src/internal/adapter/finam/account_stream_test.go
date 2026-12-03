package finam

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/genproto/googleapis/type/decimal"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type accountTestServer struct {
	accounts.UnimplementedAccountsServiceServer
	responseID string
	stopped    chan struct{}
}

func checkAccountRequest(ctx context.Context, req *accounts.GetAccountRequest) error {
	if req.AccountId != "account1" {
		return status.Error(codes.InvalidArgument, "unexpected account ID")
	}
	if len(metadata.ValueFromIncomingContext(ctx, "authorization")) != 1 {
		return status.Error(codes.Unauthenticated, "expected one authorization header")
	}
	return nil
}

func (s *accountTestServer) GetAccount(ctx context.Context, req *accounts.GetAccountRequest) (*accounts.GetAccountResponse, error) {
	if err := checkAccountRequest(ctx, req); err != nil {
		return nil, err
	}
	return &accounts.GetAccountResponse{
		AccountId: s.responseID,
		Equity:    &decimal.Decimal{Value: "100.0100"},
	}, nil
}

func (s *accountTestServer) SubscribeAccount(req *accounts.GetAccountRequest, stream grpc.ServerStreamingServer[accounts.GetAccountResponse]) error {
	defer close(s.stopped)
	if err := checkAccountRequest(stream.Context(), req); err != nil {
		return err
	}
	for _, amount := range []string{"100.0100", "0"} {
		if err := stream.Send(&accounts.GetAccountResponse{
			AccountId: s.responseID,
			Equity:    &decimal.Decimal{Value: amount},
		}); err != nil {
			return err
		}
	}
	<-stream.Context().Done()
	return stream.Context().Err()
}

func accountTestClient(t *testing.T, responseID string) (*Client, <-chan struct{}) {
	t.Helper()
	srv := &accountTestServer{responseID: responseID, stopped: make(chan struct{})}
	client := testClient(t, func(s *grpc.Server) {
		accounts.RegisterAccountsServiceServer(s, srv)
	})
	return client, srv.stopped
}

func TestGetAccountRPC(t *testing.T) {
	client, _ := accountTestClient(t, "account1")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := client.GetAccount(ctx, "account1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "account1" || got.Equity == nil || *got.Equity != "100.0100" || got.UnrealizedProfit != nil {
		t.Fatal("account snapshot did not survive the gRPC round trip")
	}
}

func TestSubscribeAccountStop(t *testing.T) {
	stop := errors.New("stop consuming")
	for _, tc := range []struct {
		name string
		want error
	}{
		{"callback error", stop},
		{"context cancellation", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, stopped := accountTestClient(t, "account1")
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			want := []domain.Decimal{"100.0100", "0"}
			n := 0
			err := client.SubscribeAccount(ctx, "account1", func(got domain.Account) error {
				if got.ID != "account1" || n >= len(want) || got.Equity == nil || *got.Equity != want[n] {
					return errors.New("unexpected account update")
				}
				n++
				if n == len(want) {
					if tc.want == stop {
						return stop
					}
					cancel()
				}
				return nil
			})
			if !errors.Is(err, tc.want) || n != len(want) {
				t.Fatalf("got %d updates and error %v, want %d and %v", n, err, len(want), tc.want)
			}
			select {
			case <-stopped:
			case <-time.After(2 * time.Second):
				t.Fatal("gRPC server still waiting after stream cancellation")
			}
		})
	}
}

func TestAccountRPCRejectsMismatchedID(t *testing.T) {
	const otherID = "private-other-account"
	client, _ := accountTestClient(t, otherID)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := client.GetAccount(ctx, "account1")
	if err == nil || got.ID != "" || strings.Contains(err.Error(), otherID) {
		t.Fatal("GetAccount exposed another account")
	}
	called := false
	err = client.SubscribeAccount(ctx, "account1", func(domain.Account) error {
		called = true
		return errors.New("unexpected callback")
	})
	if err == nil || called || strings.Contains(err.Error(), otherID) {
		t.Fatal("SubscribeAccount exposed another account")
	}
}
