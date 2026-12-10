// Package trace records the span chain of one request so slow or cancelled
// calls can show what had already run. It is deliberately independent of the
// MCP layer: any request-scoped workflow can attach a Trace to its context and
// add spans with Begin.
package trace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Trace is a concurrency-safe span recorder for one request.
type Trace struct {
	mu      sync.Mutex
	tool    string
	started time.Time
	spans   []*Span
	done    chan struct{}
	once    sync.Once
}

// Span is one named stage inside a Trace.
type Span struct {
	name  string
	start time.Time
	end   time.Time
	err   error
	done  bool
}

type traceKey struct{}

// New creates a trace for a named request. Prefer With when the request has a
// context that downstream helpers will receive.
func New(tool string) *Trace {
	return &Trace{tool: tool, started: time.Now(), done: make(chan struct{})}
}

// With attaches a new Trace to ctx.
func With(ctx context.Context, tool string) (context.Context, *Trace) {
	t := New(tool)
	return context.WithValue(ctx, traceKey{}, t), t
}

// From returns the Trace attached to ctx, or nil.
func From(ctx context.Context) *Trace {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

// Begin starts a span and returns its end callback. It is a no-op when ctx has
// no trace, so shared helpers stay usable in tests and outside a traced call.
// The callback is safe to call more than once; the first call wins.
func Begin(ctx context.Context, name string) func(error) {
	t := From(ctx)
	if t == nil {
		return func(error) {}
	}
	s := &Span{name: name, start: time.Now()}
	t.mu.Lock()
	t.spans = append(t.spans, s)
	t.mu.Unlock()
	var once sync.Once
	return func(err error) {
		once.Do(func() {
			t.mu.Lock()
			s.end, s.err, s.done = time.Now(), err, true
			t.mu.Unlock()
		})
	}
}

// Tool returns the request/tool name.
func (t *Trace) Tool() string { return t.tool }

// Started returns when the trace was created.
func (t *Trace) Started() time.Time { return t.started }

// Done is closed by Close to stop watchers.
func (t *Trace) Done() <-chan struct{} { return t.done }

// Close stops any watcher. It is idempotent.
func (t *Trace) Close() { t.once.Do(func() { close(t.done) }) }

// Snapshot renders the spans in start order. In-flight spans are marked
// /running; finished spans carry /timeout, /canceled or /err on failure.
func (t *Trace) Snapshot(limit int) string {
	if t == nil {
		return ""
	}
	if limit <= 0 {
		limit = 50
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	parts := make([]string, 0, len(t.spans))
	for _, span := range t.spans {
		if len(parts) >= limit {
			parts = append(parts, "…")
			break
		}
		end := span.end
		if !span.done {
			end = time.Now()
		}
		elapsed := end.Sub(span.start)
		// Unmatched probes and other zero-cost checks are noise.
		if span.done && elapsed < time.Millisecond && span.err == nil {
			continue
		}
		part := fmt.Sprintf("%s(%dms", span.name, elapsed.Milliseconds())
		switch {
		case !span.done:
			part += "/running)"
		case span.err != nil:
			part += "/" + ErrKind(span.err) + ")"
		default:
			part += ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "→")
}

// ErrKind classifies an error for compact span output.
func ErrKind(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "err"
	}
}
