package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadSavedResultReportsTotalCharsAndTruncation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.md")
	const content = "BEGIN中文 END"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	notice, err := registerResultFile(path, time.Hour, false, resultMeta{contentType: "markdown"})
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
	if first.ContentType != "markdown" {
		t.Fatalf("content type = %q", first.ContentType)
	}

	_, second, err := readSavedResult(context.Background(), nil, &ReadResultParams{Ref: ref, Offset: 5, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if second.Content != "中文 END" || second.TotalChars != 11 || second.Truncated || !second.EOF {
		t.Fatalf("second page metadata wrong: %+v", second)
	}
}
