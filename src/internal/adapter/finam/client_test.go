package finam

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/Fooxboy/Finambernic/src/internal/domain"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

func testServer(t *testing.T, register func(*grpc.Server), options ...grpc.DialOption) *grpc.ClientConn {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	register(srv)
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(srv.Stop)
	options = append(options,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(readOnlyUnary),
		grpc.WithStreamInterceptor(readOnlyStream),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	conn, err := grpc.NewClient("passthrough:///test", options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func testClient(t *testing.T, register func(*grpc.Server), options ...grpc.DialOption) *Client {
	t.Helper()
	c := newClient(testServer(t, register, options...), "test-secret")
	c.access = access{token: "test-token", session: domain.Session{AccountIDs: []string{"account1"}, ReadOnly: true, ExpiresAt: time.Now().Add(time.Hour)}}
	return c
}
