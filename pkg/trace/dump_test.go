package trace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDumpRotatesFiles(t *testing.T) {
	dir := t.TempDir()
	if err := ConfigureDump(DumpConfig{
		Enabled: true, Dir: dir, FileName: "trace.log",
		MaxSizeMB: 1, MaxBackups: 2, MaxAgeDays: 1,
	}); err != nil {
		t.Fatal(err)
	}
	defer CloseDump()

	tr := New("probe")
	end := Begin(context.Background(), "stage")
	end(nil)
	payload := strings.Repeat("x", 4096)
	for i := 0; i < 400; i++ {
		tr.Dump("test", time.Second, payload)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected a rotated backup, got %d file(s): %v", len(entries), entries)
	}
}

func TestDumpRecordsBudgetOverrun(t *testing.T) {
	dir := t.TempDir()
	if err := ConfigureDump(DumpConfig{
		Enabled: true, Dir: dir, FileName: "trace.log",
		MaxSizeMB: 1, MaxBackups: 1, MaxAgeDays: 1,
	}); err != nil {
		t.Fatal(err)
	}
	defer CloseDump()

	ctx, tr := With(context.Background(), "cleanfetch")
	SetBudget(ctx, 10*time.Millisecond)
	tr.Dump("finished", 17*time.Millisecond, "")
	CloseDump()

	raw, err := os.ReadFile(filepath.Join(dir, "trace.log"))
	if err != nil {
		t.Fatal(err)
	}
	line := string(raw)
	if !strings.Contains(line, `"budget_ms":10`) || !strings.Contains(line, `"over_ms":7`) {
		t.Fatalf("budget fields missing: %s", line)
	}
}
