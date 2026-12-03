// 📡 Signals → https://194-242-56-10.sslip.io/m/gh
// Package finam wraps a restricted subset of the official Finam Trade gRPC API.
package finam

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/accounts"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/assets"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/auth"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/marketdata"
	"github.com/FinamWeb/finam-trade-api/go/grpc/tradeapi/v1/orders"
	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	endpoint       = "api.finam.ru:443"
	requestTimeout = 12 * time.Second
	refreshWindow  = 30 * time.Second
)

var (
	ErrAccountDenied  = errors.New("счёт недоступен для этого ключа")
	ErrTradingDenied  = errors.New("ключ не разрешает торговлю")
	ErrInvalidSession = errors.New("некорректный ответ авторизации или истёк срок сессии")
)

type Client struct {
	conn     *grpc.ClientConn
	wsURL    string
	auth     auth.AuthServiceClient
	accounts accounts.AccountsServiceClient
	market   marketdata.MarketDataServiceClient
	assets   assets.AssetsServiceClient
	orders   orders.OrdersServiceClient

	tradesPace, transactionsPace historyPacer

	// Only one caller refreshes credentials. Others can cancel while waiting.
	gate   chan struct{}
	secret string
	access access
}

type access struct {
	token   string
	session domain.Session
}

func connect() (*grpc.ClientConn, error) {
	return grpc.NewClient(endpoint,
		grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})),
		grpc.WithDisableRetry(),
		grpc.WithUnaryInterceptor(readOnlyUnary),
		grpc.WithStreamInterceptor(readOnlyStream))
}

// Keep both lists closed by default, including for future generated methods.
func readOnlyUnary(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	switch method {
	case auth.AuthService_Auth_FullMethodName, auth.AuthService_TokenDetails_FullMethodName,
		accounts.AccountsService_GetAccount_FullMethodName,
		accounts.AccountsService_Transactions_FullMethodName, accounts.AccountsService_Trades_FullMethodName,
		orders.OrdersService_GetOrders_FullMethodName, orders.OrdersService_GetOrder_FullMethodName,
		assets.AssetsService_Clock_FullMethodName, assets.AssetsService_Assets_FullMethodName,
		assets.AssetsService_GetAsset_FullMethodName, assets.AssetsService_AllAssets_FullMethodName,
		assets.AssetsService_GetAssetParams_FullMethodName, assets.AssetsService_Schedule_FullMethodName,
		marketdata.MarketDataService_LastQuote_FullMethodName, marketdata.MarketDataService_Bars_FullMethodName,
		marketdata.MarketDataService_OrderBook_FullMethodName:
		return invoke(ctx, method, req, reply, cc, opts...)
	case orders.OrdersService_PlaceOrder_FullMethodName, orders.OrdersService_CancelOrder_FullMethodName:
		// Only the specific RPC and request authorized for this write can pass.
		grant, ok := ctx.Value(tradeGrantKey{}).(tradeGrant)
		if ok && grant.method == method && grant.request == req {
			return invoke(ctx, method, req, reply, cc, append(opts, grpc.MaxRetryRPCBufferSize(0))...)
		}
	}
	return status.Error(codes.PermissionDenied, "RPC disabled locally")
}

func readOnlyStream(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, open grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
	switch method {
	case accounts.AccountsService_SubscribeAccount_FullMethodName, marketdata.MarketDataService_SubscribeQuote_FullMethodName,
		marketdata.MarketDataService_SubscribeOrderBook_FullMethodName:
		return open(ctx, desc, cc, method, opts...)
	default:
		return nil, status.Error(codes.PermissionDenied, "RPC disabled locally")
	}
}

// Probe calls Clock without credentials. A protected endpoint can return
// Unauthenticated even when TLS and HTTP/2 both work.
func Probe(ctx context.Context) (time.Time, error) {
	conn, err := connect()
	if err != nil {
		return time.Time{}, rpcError("connect", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return clock(ctx, assets.NewAssetsServiceClient(conn))
}

// Clock returns the broker's UTC time. It never sets the local system clock.
func (c *Client) Clock(ctx context.Context) (time.Time, error) {
	ctx, cancel, err := c.authorize(ctx, "", readRequest)
	if err != nil {
		return time.Time{}, err
	}
	defer cancel()
	return clock(ctx, c.assets)
}

func clock(ctx context.Context, client assets.AssetsServiceClient) (time.Time, error) {
	r, err := client.Clock(ctx, &assets.ClockRequest{})
	if err != nil {
		return time.Time{}, rpcError("Clock", err)
	}
	if !r.GetTimestamp().IsValid() {
		return time.Time{}, errors.New("Clock: invalid timestamp")
	}
	return r.Timestamp.AsTime(), nil
}

// Open authenticates both kinds of key. Session.ReadOnly describes the key,
// while the RPC allowlists determine what this client can actually do.
func Open(ctx context.Context, secret string) (*Client, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("пустой ключ")
	}
	conn, err := connect()
	if err != nil {
		return nil, rpcError("connect", err)
	}
	c := newClient(conn, secret)
	c.wsURL = "wss://api.finam.ru/ws"
	if _, err = c.Session(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func newClient(conn *grpc.ClientConn, secret string) *Client {
	return &Client{
		conn:     conn,
		auth:     auth.NewAuthServiceClient(conn),
		accounts: accounts.NewAccountsServiceClient(conn),
		market:   marketdata.NewMarketDataServiceClient(conn),
		assets:   assets.NewAssetsServiceClient(conn),
		orders:   orders.NewOrdersServiceClient(conn),
		gate:     make(chan struct{}, 1),
		secret:   secret,
	}
}

func (c *Client) Close() error {
	err := c.conn.Close()
	c.gate <- struct{}{}
	c.secret = ""
	c.access = access{}
	<-c.gate
	return err
}

// Session returns a detached copy so callers cannot change the account allowlist.
// Request a fresh snapshot before checking permissions for a new action.
func (c *Client) Session(ctx context.Context) (domain.Session, error) {
	a, err := c.credentials(ctx)
	if err != nil {
		return domain.Session{}, err
	}
	s := a.session
	s.AccountIDs = slices.Clone(s.AccountIDs)
	s.Permissions = slices.Clone(s.Permissions)
	return s, nil
}

func (c *Client) credentials(ctx context.Context) (access, error) {
	select {
	case c.gate <- struct{}{}:
		defer func() { <-c.gate }()
	case <-ctx.Done():
		return access{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return access{}, err
	}
	if c.secret == "" {
		return access{}, errors.New("client closed")
	}
	if time.Until(c.access.session.ExpiresAt) > refreshWindow {
		return c.access, nil
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	// Do not forward a previous call's bearer metadata on authentication.
	ctx = metadata.NewOutgoingContext(ctx, metadata.MD{})
	token, err := c.auth.Auth(ctx, &auth.AuthRequest{Secret: c.secret})
	if err != nil {
		return access{}, rpcError("Auth", err)
	}
	if token.GetToken() == "" {
		return access{}, ErrInvalidSession
	}
	details, err := c.auth.TokenDetails(ctx, &auth.TokenDetailsRequest{Token: token.Token})
	if err != nil {
		return access{}, rpcError("TokenDetails", err)
	}
	if !details.GetExpiresAt().IsValid() || time.Until(details.ExpiresAt.AsTime()) <= refreshWindow {
		return access{}, ErrInvalidSession
	}
	s := domain.Session{AccountIDs: slices.Clone(details.AccountIds), ReadOnly: details.Readonly, ExpiresAt: details.ExpiresAt.AsTime()}
	for _, id := range s.AccountIDs {
		if strings.TrimSpace(id) == "" {
			return access{}, ErrInvalidSession
		}
	}
	for _, p := range details.MdPermissions {
		if p == nil {
			continue
		}
		s.Permissions = append(s.Permissions, domain.MarketPermission{MIC: p.GetMic(), Country: p.GetCountry(), Continent: p.GetContinent(),
			Worldwide: p.GetWorldwide(), QuoteLevel: p.GetQuoteLevel().String(), DelayMinutes: p.GetDelayMinutes()})
	}
	c.access = access{token: token.Token, session: s}
	return c.access, nil
}

type requestKind uint8

const (
	readRequest requestKind = iota + 1
	readStream
	tradeRequest
)

// CheckTradeAccess can be used before opening an order form. It never submits
// an order. Writes also use authorize with tradeRequest so
// that permissions are checked against the exact token sent to the broker.
func (c *Client) CheckTradeAccess(ctx context.Context, accountID string) error {
	_, err := c.accessFor(ctx, accountID, tradeRequest)
	return err
}

func (c *Client) accessFor(ctx context.Context, accountID string, kind requestKind) (access, error) {
	a, err := c.credentials(ctx)
	if err != nil {
		return access{}, err
	}
	switch kind {
	case readRequest, readStream:
		// Clock and market data do not require a brokerage account.
		if accountID != "" && !a.session.CanView(accountID) {
			return access{}, ErrAccountDenied
		}
	case tradeRequest:
		if !a.session.CanView(accountID) {
			return access{}, ErrAccountDenied
		}
		if !a.session.CanTrade(accountID) {
			return access{}, ErrTradingDenied
		}
	default:
		return access{}, errors.New("unknown request kind")
	}
	return a, nil
}

func (c *Client) authorize(ctx context.Context, accountID string, kind requestKind) (context.Context, context.CancelFunc, error) {
	a, err := c.accessFor(ctx, accountID, kind)
	if err != nil {
		return nil, nil, err
	}
	md, _ := metadata.FromOutgoingContext(ctx)
	if md == nil {
		md = metadata.MD{}
	}
	md.Set("authorization", "Bearer "+a.token)
	ctx = metadata.NewOutgoingContext(ctx, md)
	deadline := a.session.ExpiresAt
	if kind != readStream {
		deadline = time.Now().Add(requestTimeout)
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	return ctx, cancel, nil
}

// Never expose server messages, metadata or request payloads to logs and UI.
func rpcError(method string, err error) error {
	code := status.Code(err)
	switch {
	case code == codes.Unavailable:
		// Classify a few common failures without logging the original message.
		msg := strings.ToLower(status.Convert(err).Message())
		if strings.Contains(msg, "upstream connect error") || strings.Contains(msg, "disconnect/reset before headers") {
			return status.Error(code, method+" (upstream reset)")
		}
		for _, hint := range []string{"goaway", "rst_stream", "refused_stream", "connection reset", "connection refused", "closing", "eof", "timeout", "http status code 503", "unavailable", "broken pipe", "no healthy upstream", "transport", "dns"} {
			if strings.Contains(msg, hint) {
				return status.Error(code, method+" ("+hint+")")
			}
		}
		return status.Error(code, method)
	case code == codes.Canceled || errors.Is(err, context.Canceled):
		return fmt.Errorf("%s: %w", method, context.Canceled)
	case code == codes.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", method, context.DeadlineExceeded)
	default:
		return status.Error(code, method)
	}
}
