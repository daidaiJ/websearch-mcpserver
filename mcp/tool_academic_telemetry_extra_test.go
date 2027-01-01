package mcpserver

import (
	"context"
	"path/filepath"
	"testing"

	"websearch/pkg/telemetry"
)

func TestAcademicTitleDiscoveryRecordsTelemetry(t *testing.T) {
	initTestLogger()
	store, err := telemetry.Open(filepath.Join(t.TempDir(), "telemetry.db"), 30)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	previous := telemetry.Default()
	telemetry.SetDefault(store)
	t.Cleanup(func() { telemetry.SetDefault(previous) })

	result, _, err := AcademicSearchHandler(context.Background(), nil, &AcademicSearchParams{
		Query: "abc", Author: "Li", Year: "2024", Fulltext: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected a tool result")
	}
	rows, err := store.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		if row.Kind == "tool" && row.Tool == "academicsearch" && row.QueryChars == 3 && row.QueryHash != "" {
			found = true
			if !row.Success || row.RequestID == "" {
				t.Fatalf("title discovery event incomplete: %+v", row)
			}
		}
	}
	if !found {
		t.Fatalf("title discovery telemetry missing: %+v", rows)
	}
}
