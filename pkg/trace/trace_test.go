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
