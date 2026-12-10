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
	budget  time.Duration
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
type labelKey struct{}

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

// WithLabel tags every span started from ctx with a short prefix. Batch
// fetches use it so interleaved per-URL spans stay attributable.
func WithLabel(ctx context.Context, label string) context.Context {
	label = strings.TrimSpace(label)
	if label == "" {
		return ctx
	}
	return context.WithValue(ctx, labelKey{}, label)
}

func spanName(ctx context.Context, name string) string {
	if ctx == nil {
		return name
	}
	if label, _ := ctx.Value(labelKey{}).(string); label != "" {
		return label + ":" + name
	}
	return name
}

// SetBudget records the wall-clock budget the caller intends this request to
// fit in. Dump turns it into budget_ms/over_ms so a breach is explicit rather
// than inferred from a total that includes cleanup.
func SetBudget(ctx context.Context, budget time.Duration) {
	if t := From(ctx); t != nil {
		t.mu.Lock()
		t.budget = budget
		t.mu.Unlock()
	}
}

// Budget returns the recorded budget, or zero when unset.
func (t *Trace) Budget() time.Duration {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.budget
}

// Overrun reports how far total exceeds the recorded budget; zero when the
// request fit or no budget was set.
func (t *Trace) Overrun(total time.Duration) time.Duration {
	budget := t.Budget()
	if budget <= 0 || total <= budget {
		return 0
	}
	return total - budget
}

// Begin starts a span and returns its end callback. It is a no-op when ctx has
// no trace, so shared helpers stay usable in tests and outside a traced call.
// The callback is safe to call more than once; the first call wins.
func Begin(ctx context.Context, name string) func(error) {
	t := From(ctx)
	if t == nil {
		return func(error) {}
	}
	s := &Span{name: spanName(ctx, name), start: time.Now()}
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

// Tail is the time spent after the last finished span. It is where deferred
// cleanup lands; without it the gap between the span sum and the total is
// invisible and an overrun looks unexplained.
func (t *Trace) Tail() time.Duration {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var last time.Time
	for _, span := range t.spans {
		if span.done && span.end.After(last) {
			last = span.end
		}
	}
	if last.IsZero() {
		return 0
	}
	return time.Since(last)
}

// SnapshotWithTail appends the post-span cleanup stage when it is measurable.
func (t *Trace) SnapshotWithTail(limit int) string {
	s := t.Snapshot(limit)
	tail := t.Tail()
	if tail < time.Millisecond {
		return s
	}
	stage := fmt.Sprintf("cleanup(%dms)", tail.Milliseconds())
	if s == "" {
		return stage
	}
	return s + "→" + stage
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
