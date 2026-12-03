package finam

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Watch reopens a read-only subscription after a transient break. Each open
// must start with fresh state. The caller owns the overall deadline and must
// mark cached data as stale on retry. Do not use for commands or order writes.
func Watch(ctx context.Context, open func(context.Context) error, onRetry func(int, time.Duration, error)) error {
	const maxRetries = 2
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := open(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if attempt >= maxRetries || !retryableStreamError(err) {
			return err
		}
		// Jitter prevents devices reconnecting in lockstep after an outage.
		limit := time.Second << attempt
		delay := limit/2 + rand.N(limit/2)
		if onRetry != nil {
			onRetry(attempt+1, delay, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func retryableStreamError(err error) bool {
	// An inner deadline can be the access token's expiry. The next RPC
	// rechecks the credentials and permissions before reopening the stream.
	return errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.Unavailable
}
