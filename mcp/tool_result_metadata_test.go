package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"websearch/pkg/fetch/webfetch"
)

func TestReadSavedResultReportsTotalCharsAndTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.md")
	const content = "BEGIN中文 END"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	fetchedAt := time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC)
	notice, err := registerResultFile(path, time.Hour, false, resultMeta{
		contentType: "pdf",
		sourceURL:   "https://example.com/final.pdf",
		statusCode:  403,
		fetchedAt:   fetchedAt,
		parseEngine: "mineru-remote",
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := resultRefFromNotice(t, notice)

	_, first, err := readSavedResult(context.Background(), nil, &ReadResultParams{Ref: ref, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if first.Content != "BEGIN" || first.TotalChars != 11 || !first.Truncated || first.EOF {
		t.Fatalf("first page metadata wrong: %+v", first)
	}
	if first.ContentType != "pdf" || first.SourceURL != "https://example.com/final.pdf" ||
		first.StatusCode != 403 || first.FetchedAt != "2026-12-03T10:30:00Z" || first.ParseEngine != "mineru-remote" {
		t.Fatalf("result metadata wrong: %+v", first)
	}

	_, second, err := readSavedResult(context.Background(), nil, &ReadResultParams{Ref: ref, Offset: 5, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if second.Content != "中文 END" || second.TotalChars != 11 || second.Truncated || !second.EOF {
		t.Fatalf("second page metadata wrong: %+v", second)
	}
}

func TestSavedResultReadNoticePlainTextIsMarkdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "json.md")
	if err := os.WriteFile(path, []byte("{\"ok\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	notice := savedResultReadNotice(&webfetch.Result{FilePath: path, TotalChars: 12})
	_, out, err := readSavedResult(context.Background(), nil, &ReadResultParams{
		Ref: resultRefFromNotice(t, notice),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.ContentType != "markdown" {
		t.Fatalf("ContentType = %q, want markdown", out.ContentType)
	}
	if out.ParseEngine != "" {
		t.Fatalf("ParseEngine = %q, want empty", out.ParseEngine)
	}
}

func TestReadSavedResultOmitsSuccessStatusAndEmptyMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(path, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	notice, err := registerResultFile(path, time.Hour, false, resultMeta{contentType: "markdown"})
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := readSavedResult(context.Background(), nil, &ReadResultParams{Ref: resultRefFromNotice(t, notice)})
	if err != nil {
		t.Fatal(err)
	}
	if out.StatusCode != 0 || out.FetchedAt != "" || out.ParseEngine != "" || out.SourceURL != "" {
		t.Fatalf("zero-value metadata should stay omitted: %+v", out)
	}
}
