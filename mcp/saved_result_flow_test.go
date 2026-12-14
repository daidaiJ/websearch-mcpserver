package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"websearch/pkg/fetch/webfetch"
)

func TestCleanfetchSavedJSONResultIsMarkdown(t *testing.T) {
	path := writeSavedBody(t, "releases.md", "{\"tag_name\":\"v3.11.8\"}\n")
	notice := formatWebFetchResult(&webfetch.Result{
		Title:       "Releases",
		Mode:        "saved_to_file",
		FilePath:    path,
		TotalChars:  23,
		ContentType: "application/json",
	})

	out := readSavedBody(t, notice)
	if out.ContentType != "markdown" || out.ParseEngine != "" {
		t.Fatalf("content_type = %q, parse_engine = %q; want markdown and empty", out.ContentType, out.ParseEngine)
	}
}

func TestCleanfetchSavedPDFResultStaysPDF(t *testing.T) {
	path := writeSavedBody(t, "paper.md", "# paper\n")
	notice := formatWebFetchResult(&webfetch.Result{
		Title:       "Paper",
		Mode:        "saved_to_file",
		FilePath:    path,
		TotalChars:  8,
		ParseEngine: "pdf-lib",
		PageCount:   3,
	})

	out := readSavedBody(t, notice)
	if out.ContentType != "pdf" || out.ParseEngine != "pdf-lib" {
		t.Fatalf("content_type = %q, parse_engine = %q; want pdf and pdf-lib", out.ContentType, out.ParseEngine)
	}
}

func TestSmartsearchSavedJSONResultIsMarkdown(t *testing.T) {
	path := writeSavedBody(t, "releases.md", "{\"tag_name\":\"v3.11.8\"}\n")
	notice := formatSavedToFileResult(&webfetch.Result{
		Title:       "Releases",
		Mode:        "saved_to_file",
		FilePath:    path,
		TotalChars:  23,
		ContentType: "application/json",
	})

	out := readSavedBody(t, notice)
	if out.ContentType != "markdown" || out.ParseEngine != "" {
		t.Fatalf("content_type = %q, parse_engine = %q; want markdown and empty", out.ContentType, out.ParseEngine)
	}
}

func writeSavedBody(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readSavedBody(t *testing.T, notice string) *ReadResultOutput {
	t.Helper()
	_, out, err := readSavedResult(context.Background(), nil, &ReadResultParams{
		Ref: resultRefFromNotice(t, notice),
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
