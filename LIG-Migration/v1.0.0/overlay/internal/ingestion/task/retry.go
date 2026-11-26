package task

import (
	"context"
	"sync/atomic"
	"time"
)

type retryKey struct{}
type retryState struct{ delay atomic.Int64 }

// WithRetryState binds a delivery-local retry request. It is not serialized in
// the user-controlled pipeline DSL and cannot be shared between deliveries.
func WithRetryState(ctx context.Context) context.Context {
	return context.WithValue(ctx, retryKey{}, &retryState{})
}

func RequestRetry(ctx context.Context, delay time.Duration) {
	if state, ok := ctx.Value(retryKey{}).(*retryState); ok {
		state.delay.Store(int64(delay))
	}
}

func RetryDelay(ctx context.Context) time.Duration {
	if state, ok := ctx.Value(retryKey{}).(*retryState); ok {
		return time.Duration(state.delay.Load())
	}
	return 0
}
