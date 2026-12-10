package mcpserver

import (
	"context"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/log"
	"websearch/pkg/trace"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// toolTraceMiddleware wraps every tools/call in a trace.Trace. Handlers add
// stages with trace.Begin(ctx, name); the middleware owns the request-to-response
// total, the periodic in-flight snapshots and the final line. The trace package
// stays independent of MCP so other request-scoped workflows can reuse it.
func toolTraceMiddleware() mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			ctx, tr := trace.With(ctx, toolName(req))
			go watchToolTrace(tr)
			result, err := next(ctx, method, req)
			tr.Close()
			finishToolTrace(tr, result, err)
			return result, err
		}
	}
}

func watchToolTrace(tr *trace.Trace) {
	for _, after := range []time.Duration{10 * time.Second, 30 * time.Second, 60 * time.Second} {
		timer := time.NewTimer(after)
		select {
		case <-tr.Done():
			timer.Stop()
			return
		case <-timer.C:
			elapsed := time.Since(tr.Started())
			log.WarnT("log.mcp.tool_trace_still_running", "tool", tr.Tool(),
				"elapsed", elapsed.Round(time.Millisecond), "trace", tr.Snapshot(30))
			tr.Dump("running", elapsed, "")
		}
	}
}

func finishToolTrace(tr *trace.Trace, result mcp.Result, err error) {
	total := time.Since(tr.Started())
	isErr := err != nil
	if !isErr {
		if r, ok := result.(*mcp.CallToolResult); ok && r != nil && r.IsError {
			isErr = true
		}
	}
	if isErr {
		msg := errText(err, result)
		log.WarnT("log.mcp.tool_trace_finished", "tool", tr.Tool(), "total", total.Round(time.Millisecond),
			"err", msg, "trace", tr.SnapshotWithTail(30))
		tr.Dump("finished", total, msg)
		return
	}
	if total >= 10*time.Second {
		log.InfoT("log.mcp.tool_trace_finished", "tool", tr.Tool(), "total", total.Round(time.Millisecond),
			"err", "", "trace", tr.SnapshotWithTail(30))
	}
	// The dump is opt-in; when enabled, record every call, not only slow ones.
	tr.Dump("finished", total, "")
}

func errText(err error, result mcp.Result) string {
	if err != nil {
		return err.Error()
	}
	if r, ok := result.(*mcp.CallToolResult); ok && r != nil && r.IsError {
		return "tool returned isError"
	}
	return ""
}

// initTraceDump maps the service config onto the independent trace package.
func initTraceDump(cfg config.TraceDumpConfig) error {
	return trace.ConfigureDump(trace.DumpConfig{
		Enabled:    cfg.Enabled,
		Dir:        cfg.Dir,
		FileName:   cfg.FileName,
		MaxSizeMB:  cfg.MaxSizeMB,
		MaxBackups: cfg.MaxBackups,
		MaxAgeDays: cfg.MaxAgeDays,
	})
}

func closeTraceDump() { trace.CloseDump() }
