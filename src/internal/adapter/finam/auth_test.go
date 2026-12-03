// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type authTestServer struct {
	auth.UnimplementedAuthServiceServer
	calls    atomic.Int32
	readOnly bool
	expires  *timestamppb.Timestamp
}

func (s *authTestServer) Auth(ctx context.Context, r *auth.AuthRequest) (*auth.AuthResponse, error) {
	s.calls.Add(1)
	if len(metadata.ValueFromIncomingContext(ctx, "authorization")) != 0 || r.Secret != "test-secret" {
		return nil, status.Error(codes.Unauthenticated, "private-data:"+r.Secret)
	}
	return &auth.AuthResponse{Token: "test-access"}, nil
}

func (s *authTestServer) TokenDetails(ctx context.Context, r *auth.TokenDetailsRequest) (*auth.TokenDetailsResponse, error) {
	if r.Token != "test-access" {
		return nil, status.Error(codes.Unauthenticated, "bad token")
	}
	return &auth.TokenDetailsResponse{AccountIds: []string{"account1"}, Readonly: s.readOnly, ExpiresAt: s.expires,
		MdPermissions: []*auth.MDPermission{{Condition: &auth.MDPermission_Mic{Mic: "MISX"}, DelayMinutes: 15}}}, nil
}

func loginClient(t *testing.T, s *authTestServer) *Client {
	t.Helper()
	return newClient(testServer(t, func(g *grpc.Server) {
		auth.RegisterAuthServiceServer(g, s)
		accounts.RegisterAccountsServiceServer(g, &accountTestServer{responseID: "account1"})
	}), "test-secret")
}

func TestSessionRefreshAndIsolation(t *testing.T) {
	server := &authTestServer{readOnly: true, expires: timestamppb.New(time.Now().Add(time.Hour))}
	c := loginClient(t, server)
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "stale")
	session, err := c.Session(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !session.ReadOnly || len(session.Permissions) != 1 || session.Permissions[0].MIC != "MISX" || session.Permissions[0].DelayMinutes != 15 {
		t.Fatal("missing account permissions")
	}
	if !session.CanView("account1") || session.CanTrade("account1") {
		t.Fatal("incorrect view-only access")
	}
	session.AccountIDs[0] = "unlisted"
	session.Permissions[0].DelayMinutes = 0
	if _, err := c.GetAccount(ctx, "unlisted"); !errors.Is(err, ErrAccountDenied) {
		t.Fatalf("unlisted account: %v", err)
	}
	if _, err := c.GetAccount(ctx, "account1"); err != nil {
		t.Fatal(err)
	}
	credCtx, cancel, err := c.authorize(ctx, "account1", readRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	md, _ := metadata.FromOutgoingContext(credCtx)
	if !slices.Equal(md.Get("authorization"), []string{"Bearer test-access"}) {
		t.Fatal("missing or duplicate authorization")
	}
	cached, err := c.Session(ctx)
	if err != nil || cached.Permissions[0].DelayMinutes != 15 {
		t.Fatal("session mutation leaked")
	}
	c.access.session.ExpiresAt = time.Now().Add(time.Second)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, err := c.Session(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if server.calls.Load() != 2 {
		t.Fatalf("want exactly two login calls, got %d", server.calls.Load())
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if c.access.token != "" || c.secret != "" {
		t.Fatal("credentials retained after close")
	}
	if _, err := c.Session(ctx); err == nil {
		t.Fatal("closed session was reopened")
	}
}

func TestSessionPermissionExpiryAndRedaction(t *testing.T) {
	future := timestamppb.New(time.Now().Add(time.Hour))
	t.Run("full key opens and renews the session", func(t *testing.T) {
		server := &authTestServer{expires: future}
		c := loginClient(t, server)
		for i := range 2 {
			s, err := c.Session(t.Context())
			if err != nil || s.ReadOnly || !s.CanView("account1") || !s.CanTrade("account1") || server.calls.Load() != int32(i+1) {
				t.Fatalf("full key login %d: readonly=%t, err=%v", i, s.ReadOnly, err)
			}
			if _, err := c.GetAccount(t.Context(), "account1"); err != nil {
				t.Fatal(err)
			}
			if _, err := c.GetAccount(t.Context(), "unlisted"); !errors.Is(err, ErrAccountDenied) {
				t.Fatal("full key bypassed account restrictions")
			}
			c.access.session.ExpiresAt = time.Now().Add(time.Second)
		}
	})
	t.Run("refresh reflects downgraded access", func(t *testing.T) {
		server := &authTestServer{expires: future}
		c := loginClient(t, server)
		if err := c.CheckTradeAccess(t.Context(), "account1"); err != nil {
			t.Fatal(err)
		}
		server.readOnly = true
		c.access.session.ExpiresAt = time.Now().Add(time.Second)
		if ctx, cancel, err := c.authorize(t.Context(), "account1", tradeRequest); !errors.Is(err, ErrTradingDenied) || ctx != nil || cancel != nil {
			t.Fatal("issued trading credentials after key was downgraded")
		}
		current, err := c.Session(t.Context())
		if err != nil || current.CanTrade("account1") || !current.CanView("account1") {
			t.Fatal("renewal must drop trading rights without blocking access to data")
		}
	})
	t.Run("expired", func(t *testing.T) {
		c := loginClient(t, &authTestServer{readOnly: true, expires: timestamppb.New(time.Now().Add(-time.Minute))})
		if _, err := c.Session(t.Context()); !errors.Is(err, ErrInvalidSession) {
			t.Fatal(err)
		}
	})
	t.Run("redaction", func(t *testing.T) {
		c := loginClient(t, &authTestServer{})
		c.secret = "sensitive"
		_, err := c.Session(t.Context())
		if status.Code(err) != codes.Unauthenticated || strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "private-data") {
			t.Fatal("error not sanitized")
		}
	})
	t.Run("cancel while waiting for refresh", func(t *testing.T) {
		c := loginClient(t, &authTestServer{})
		c.gate <- struct{}{}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := c.Session(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		<-c.gate
	})
}

func TestTradeAccessDoesNotGrantExtraAccounts(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		c := loginClient(t, &authTestServer{readOnly: readOnly, expires: timestamppb.New(time.Now().Add(time.Hour))})
		for _, id := range []string{"", "unknown"} {
			if err := c.CheckTradeAccess(t.Context(), id); !errors.Is(err, ErrAccountDenied) {
				t.Fatal("missing or unavailable account must be rejected for either key")
			}
		}
		err := c.CheckTradeAccess(t.Context(), "account1")
		if readOnly && !errors.Is(err, ErrTradingDenied) || !readOnly && err != nil {
			t.Fatalf("unexpected trade permission for readonly=%t: %v", readOnly, err)
		}
		if _, err := c.GetAccount(t.Context(), "account1"); err != nil {
			t.Fatal("checking trading rights blocked reading")
		}
		if _, err := c.accessFor(t.Context(), "account1", 0); err == nil {
			t.Fatal("unknown operation was authorized")
		}
	}
}

func TestRPCAllowlistRejectsUnlistedMethodsLocally(t *testing.T) {
	c := loginClient(t, &authTestServer{expires: timestamppb.New(time.Now().Add(time.Hour))})
	if _, err := c.Session(t.Context()); err != nil {
		t.Fatal(err)
	}
	const forbidden = "/test.Disabled/Write"
	if err := c.conn.Invoke(t.Context(), forbidden, nil, nil); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unlisted RPC: %v", err)
	}
	if _, err := c.conn.NewStream(t.Context(), &grpc.StreamDesc{}, forbidden); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("unlisted stream: %v", err)
	}
}

func TestRPCErrorPreservesContext(t *testing.T) {
	for code, want := range map[codes.Code]error{codes.DeadlineExceeded: context.DeadlineExceeded, codes.Canceled: context.Canceled} {
		err := rpcError("test", status.Error(code, "private"))
		if !errors.Is(err, want) || strings.Contains(err.Error(), "private") {
			t.Fatal("incorrect context error")
		}
	}
}
