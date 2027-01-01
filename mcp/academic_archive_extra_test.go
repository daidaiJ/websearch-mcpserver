package mcpserver

import (
	"strings"
	"testing"

	"websearch/pkg/config"
)

func TestArchiveOutputDirDefault(t *testing.T) {
	old := searchDumpDir
	t.Cleanup(func() { searchDumpDir = old })

	searchDumpDir = ""
	if got, want := archiveOutputDir(), (config.CleanFetchConfig{}).OutputDir(); got != want || got == "" {
		t.Fatalf("archiveOutputDir() = %q, want %q", got, want)
	}

	searchDumpDir = t.TempDir()
	if got := archiveOutputDir(); got != searchDumpDir {
		t.Fatalf("archiveOutputDir() = %q, want %q", got, searchDumpDir)
	}
}

func TestArchivePaperChecksVerifierBeforeDownload(t *testing.T) {
	old := searchDumpDir
	searchDumpDir = t.TempDir()
	t.Cleanup(func() { searchDumpDir = old })
	t.Setenv("PATH", t.TempDir())

	_, err := archivePaper(t.Context(), "https://example.org/paper.pdf", "10.1234/test", "A sample paper title", "Jane Doe", "2024")
	if err == nil || err.Error() != "verifier_unavailable" {
		t.Fatalf("archivePaper error = %v, want verifier_unavailable", err)
	}
}

func TestArchiveFailureTextKeepsCode(t *testing.T) {
	got := archiveFailureText(errInvalidForTest("identity_unverified"))
	if !strings.Contains(got, "identity_unverified") || got == "identity_unverified" {
		t.Fatalf("archiveFailureText = %q", got)
	}
	if got := archiveFailureText(errInvalidForTest("http_503")); got != "http_503" {
		t.Fatalf("unknown code changed: %q", got)
	}
}

type errInvalidForTest string

func (e errInvalidForTest) Error() string { return string(e) }

func BenchmarkArchiveIdentity(b *testing.B) {
	first := strings.Repeat("Thermoacoustic engines and refrigerators. G. W. Swift\n", 4)
	for b.Loop() {
		if archiveIdentity(first, "10.1121/1.396617", "Thermoacoustic engines and refrigerators", "G. W. Swift", "1988") == "" {
			b.Fatal("identity rejected")
		}
	}
}
