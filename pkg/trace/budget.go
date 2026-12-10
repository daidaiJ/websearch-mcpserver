package trace

import (
	"context"
	"fmt"
	"time"
)

// Mark records a zero-duration span. Use it for instantaneous boundaries such
// as a budget cutoff, so the chain shows where the deadline fired even when the
// stage that was running has not returned yet.
func Mark(ctx context.Context, name string, err error) {
	if From(ctx) == nil {
		return
	}
	end := Begin(ctx, name)
	end(err)
}

// Within runs fn under a child context with the given budget and returns when
// the budget expires, independent of how long fn needs to unwind. An MCP client
// sends a cancellation notification synchronously after the deadline and waits
// for it (the SDK allows up to 5s), so joining fn would let the wall clock
// exceed the budget the caller promised. The result of an abandoned fn is
// dropped; its goroutine still unwinds under the transport's cancellation
// timeout.
func Within[T any](ctx context.Context, budget time.Duration, fn func(context.Context) (T, error)) (T, error) {
	if budget <= 0 {
		return fn(ctx)
	}
	runCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	type outcome struct {
		value T
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		value, err := fn(runCtx)
		done <- outcome{value: value, err: err}
	}()

	select {
	case out := <-done:
		return out.value, out.err
	case <-runCtx.Done():
		Mark(ctx, fmt.Sprintf("budget_%s", budget), runCtx.Err())
		var zero T
		return zero, runCtx.Err()
	}
}
