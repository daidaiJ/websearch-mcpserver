package webfetch

import (
	"context"
	"testing"

	webfetch "github.com/daidaiJ/go-webfetch"
)

func TestFetchNonPDFLeavesParseEngineEmpty(t *testing.T) {
	f := &Fetcher{engine: &stubEngine{result: &webfetch.FetchResult{
		Title:       "releases",
		Mode:        "inline",
		Markdown:    "# releases\n\nbody text here",
		ContentType: "application/json",
	}}}

	result, err := f.Fetch(context.Background(), "https://api.example.com/releases")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.ParseEngine != "" {
		t.Fatalf("ParseEngine = %q, want empty for non-PDF", result.ParseEngine)
	}
}

func TestFetchPDFKeepsPDFParseEngine(t *testing.T) {
	f := &Fetcher{engine: &stubEngine{result: &webfetch.FetchResult{
		Title:     "paper",
		Mode:      "inline",
		Markdown:  "# paper\n\nbody text here",
		PageCount: 3,
		Pages:     []int{1, 2, 3},
	}}}

	result, err := f.Fetch(context.Background(), "https://example.com/paper.pdf")
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if result.ParseEngine != "pdf-lib" {
		t.Fatalf("ParseEngine = %q, want pdf-lib", result.ParseEngine)
	}
}
