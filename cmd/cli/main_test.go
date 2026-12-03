package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"websearch/pkg/config"
	"websearch/pkg/doctor"
)

func TestRunInit_WritesExample(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "config.yaml")
	if err := runInit(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(config.ExampleConfig) {
		t.Fatalf("wrote %d bytes, example is %d", len(data), len(config.ExampleConfig))
	}
	if !strings.Contains(string(data), "mode:") {
		t.Error("example config should contain mode")
	}
}

func TestRunInit_DoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("keep-me"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := runInit(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep-me" {
		t.Fatalf("overwrote existing config: %q", data)
	}
}

func TestRunInit_DefaultPath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := runInit(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.yaml")); err != nil {
		t.Fatal(err)
	}
}

func TestRunCheck_InvalidConfigStillEmitsReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken.yaml")
	if err := os.WriteFile(path, []byte(":\n  - broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := runCheck(&out, "validate", path, doctor.Options{}, false)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "config.load") {
		t.Fatalf("load error missing from report:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "cli.summary") && !strings.Contains(out.String(), "检查完成") && !strings.Contains(out.String(), "Checks finished") {
		t.Fatalf("summary missing from report:\n%s", out.String())
	}
}

func TestRunCheck_JSONOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	raw := "mode: engine\nbing:\n  enabled: true\nduckduckgo:\n  enabled: false\nacademic:\n  enabled: false\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := runCheck(&out, "validate", path, doctor.Options{}, true)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output: %s", code, out.String())
	}
	var report doctor.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if report.Command != "validate" || len(report.Results) == 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
}
