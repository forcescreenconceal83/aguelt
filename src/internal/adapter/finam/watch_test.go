// free signals: https://194-242-56-10.sslip.io/m/gh
package finam

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestWatchReopensOnTransientBreak(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls, retries := 0, 0
		stop := errors.New("callback stopped")
		start := time.Now()
		err := Watch(t.Context(), func(ctx context.Context) error {
			calls++
			switch calls {
			case 1:
				return rpcError("SubscribeQuote", status.Error(codes.Unavailable, "private"))
			case 2:
				return io.EOF
			default:
				return stop
			}
		}, func(n int, delay time.Duration, err error) {
			retries++
			limit := time.Second << (n - 1)
			if n != retries || delay < limit/2 || delay >= limit {
				t.Fatalf("invalid backoff %d %v", n, delay)
			}
		})
		if !errors.Is(err, stop) || calls != 3 || retries != 2 || time.Since(start) < 1500*time.Millisecond {
			t.Fatalf("calls=%d retries=%d err=%v", calls, retries, err)
		}
	})
}

func TestWatchRetryBudgetAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		drop := func(context.Context) error { calls++; return io.EOF }
		if err := Watch(t.Context(), drop, nil); !errors.Is(err, io.EOF) || calls != 3 {
			t.Fatal("unbounded retry or wrong final error")
		}
		calls = 0
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if err := Watch(ctx, drop, nil); !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
			t.Fatal("retried after cancellation")
		}
	})
}

func TestWatchDoesNotRetryPermissionOrApplicationErrors(t *testing.T) {
	for _, fail := range []error{context.Canceled, ErrAccountDenied, status.Error(codes.PermissionDenied, "denied"), status.Error(codes.ResourceExhausted, "quota"), errMarketResponse} {
		calls := 0
		err := Watch(t.Context(), func(ctx context.Context) error { calls++; return fail }, nil)
		if !errors.Is(err, fail) || calls != 1 {
			t.Fatalf("unexpected retry for %v", fail)
		}
	}
}
