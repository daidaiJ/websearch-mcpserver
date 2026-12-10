package trace

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSnapshotIncludesFinishedAndRunningSpans(t *testing.T) {
	ctx, tr := With(context.Background(), "cleanfetch")
	end := Begin(ctx, "webfetch")
	time.Sleep(2 * time.Millisecond)
	end(errors.New("boom"))
	stop := Begin(ctx, "jina")
	defer stop(nil)

	got := tr.Snapshot(10)
	if !strings.Contains(got, "webfetch(") || !strings.Contains(got, "/err)") {
		t.Fatalf("finished failure span missing: %q", got)
	}
	if !strings.Contains(got, "jina(") || !strings.Contains(got, "/running)") {
		t.Fatalf("in-flight span missing: %q", got)
	}
}

func TestBeginWithoutTraceIsNoop(t *testing.T) {
	end := Begin(context.Background(), "stage")
	end(nil)
}

func TestLabelPrefixesSpans(t *testing.T) {
	ctx, tr := With(context.Background(), "cleanfetch")
	ctx = WithLabel(ctx, "12pb.com")
	end := Begin(ctx, "head_check")
	time.Sleep(2 * time.Millisecond)
	end(nil)
	got := tr.Snapshot(10)
	if !strings.Contains(got, "12pb.com:head_check(") {
		t.Fatalf("label missing from span: %q", got)
	}
}

func TestBudgetOverrunAndCleanupTail(t *testing.T) {
	ctx, tr := With(context.Background(), "cleanfetch")
	SetBudget(ctx, 10*time.Millisecond)
	end := Begin(ctx, "stage")
	time.Sleep(2 * time.Millisecond)
	end(nil)
	time.Sleep(3 * time.Millisecond)

	if got := tr.Budget(); got != 10*time.Millisecond {
		t.Fatalf("Budget = %v", got)
	}
	if got := tr.Overrun(17 * time.Millisecond); got != 7*time.Millisecond {
		t.Fatalf("Overrun = %v", got)
	}
	got := tr.SnapshotWithTail(10)
	if !strings.Contains(got, "stage(") || !strings.Contains(got, "→cleanup(") {
		t.Fatalf("cleanup tail missing: %q", got)
	}
}

func TestCloseStopsWatcherChannel(t *testing.T) {
	tr := New("probe")
	select {
	case <-tr.Done():
		t.Fatal("done closed before Close")
	default:
	}
	tr.Close()
	select {
	case <-tr.Done():
	case <-time.After(time.Second):
		t.Fatal("done not closed")
	}
}
