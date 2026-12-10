package trace

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestWithinReturnsAtBudget proves the budget is a wall-clock cutoff even when
// the work keeps running after its context is canceled.
func TestWithinReturnsAtBudget(t *testing.T) {
	ctx, tr := With(context.Background(), "cleanfetch")
	started := time.Now()
	value, err := Within(ctx, 20*time.Millisecond, func(context.Context) (string, error) {
		time.Sleep(500 * time.Millisecond)
		return "late", nil
	})
	elapsed := time.Since(started)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
	if value != "" {
		t.Fatalf("abandoned value = %q", value)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("Within waited for unwinding: %v", elapsed)
	}
	got := tr.Snapshot(10)
	if !strings.Contains(got, "budget_20ms(") || !strings.Contains(got, "/timeout)") {
		t.Fatalf("budget boundary marker missing: %q", got)
	}
}

func TestWithinReturnsWorkThatFits(t *testing.T) {
	ctx, tr := With(context.Background(), "cleanfetch")
	value, err := Within(ctx, time.Second, func(context.Context) (string, error) {
		return "ok", nil
	})
	if err != nil || value != "ok" {
		t.Fatalf("value = %q, err = %v", value, err)
	}
	if got := tr.Snapshot(10); strings.Contains(got, "budget_") {
		t.Fatalf("unexpected cutoff marker: %q", got)
	}
}
