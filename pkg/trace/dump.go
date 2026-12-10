package trace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gopkg.in/natefinch/lumberjack.v2"
)

// DumpConfig controls the opt-in rotating span-chain file. The rendered chain
// is appended as one JSON line per event so it can be grepped or parsed without
// touching the normal structured log.
type DumpConfig struct {
	Enabled    bool
	Dir        string
	FileName   string
	MaxSizeMB  int
	MaxBackups int
	MaxAgeDays int
}

var (
	dumpMu     sync.Mutex
	dumpWriter *lumberjack.Logger
)

// ConfigureDump opens the rotating trace log. It is a no-op when disabled.
func ConfigureDump(cfg DumpConfig) error {
	if !cfg.Enabled {
		return nil
	}
	if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
		return err
	}
	w := &lumberjack.Logger{
		Filename:   filepath.Join(cfg.Dir, cfg.FileName),
		MaxSize:    cfg.MaxSizeMB,
		MaxBackups: cfg.MaxBackups,
		MaxAge:     cfg.MaxAgeDays,
		Compress:   true,
		LocalTime:  true,
	}
	dumpMu.Lock()
	old := dumpWriter
	dumpWriter = w
	dumpMu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	// Force a create/permission check now instead of on the first slow call.
	if _, err := w.Write(nil); err != nil {
		dumpMu.Lock()
		if dumpWriter == w {
			dumpWriter = nil
		}
		dumpMu.Unlock()
		return err
	}
	return nil
}

// CloseDump flushes and closes the rotating trace log.
func CloseDump() {
	dumpMu.Lock()
	w := dumpWriter
	dumpWriter = nil
	dumpMu.Unlock()
	if w != nil {
		_ = w.Close()
	}
}

// Dump writes one event for this trace. total is the elapsed time for the
// event (normally time.Since(Started)).
func (t *Trace) Dump(event string, total time.Duration, errMsg string) {
	if t == nil {
		return
	}
	dumpMu.Lock()
	w := dumpWriter
	dumpMu.Unlock()
	if w == nil {
		return
	}
	fields := map[string]any{
		"time":     time.Now().Format(time.RFC3339Nano),
		"event":    event,
		"tool":     t.tool,
		"total_ms": total.Milliseconds(),
		"error":    errMsg,
		"trace":    t.SnapshotWithTail(50),
	}
	if budget := t.Budget(); budget > 0 {
		fields["budget_ms"] = budget.Milliseconds()
		if over := t.Overrun(total); over > 0 {
			fields["over_ms"] = over.Milliseconds()
		}
	}
	line, err := json.Marshal(fields)
	if err != nil {
		return
	}
	line = append(line, '\n')
	_, _ = w.Write(line)
}
