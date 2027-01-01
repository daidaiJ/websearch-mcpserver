package mcpserver

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"websearch/pkg/academic"
	"websearch/pkg/antirobot"
)

func TestDiscoveryGuards(t *testing.T) {
	for _, p := range []AcademicSearchParams{{Fulltext: true, Query: "private title"}, {Fulltext: true, Query: "10.1000/test", Engines: []string{"crossref"}}} {
		if _, _, err := AcademicSearchHandler(context.Background(), nil, &p); err == nil {
			t.Fatal("accepted non-DOI or scoped query")
		}
	}
	for _, raw := range []string{"http://host.org", "https://user:pw@host.org", "https://127.0.0.1", "https://foo.org:4321"} {
		u, _ := url.Parse(raw)
		if allowedDiscoveryURL(u) {
			t.Fatal("unsafe probe", raw)
		}
	}
	for _, tc := range []struct {
		n    int
		s, w string
	}{{206, "%PDF-1.4", "pdf_header"}, {200, "<html>%PDF-", "non_pdf"}, {403, "%PDF-", "http_403"}} {
		if v := classifyHeader(tc.n, strings.NewReader(tc.s)); v != tc.w {
			t.Fatal(v)
		}
	}
}
func TestLandingIdentity(t *testing.T) {
	base, _ := url.Parse("https://journal.edu/record")
	html := "<head><meta name='citation_doi' content='10.1234/ABC'><meta name='citation_pdf_url' content='/file.pdf'></head>"
	l, state := parseLanding(strings.NewReader(html), base, "10.1234/abc", "publisher")
	if state != "hit" || l.URL != "https://journal.edu/file.pdf" {
		t.Fatal(l, state)
	}
	if _, state = parseLanding(strings.NewReader(html), base, "10.1234/other", "publisher"); state != "unconfirmed" {
		t.Fatal(state)
	}
}

func TestArchiveFallback(t *testing.T) {
	links := []antirobot.FulltextLink{{Source: "blocked", URL: "https://example.org/a"}, {Source: "repository", URL: "https://example.org/b"}, {Source: "later", URL: "https://example.org/c"}}
	calls := 0
	s := acquireVerified(t.Context(), "10.1000/test", academic.Citation{}, links, func(ctx context.Context, raw, doi, title, authors, year string) (archiveResult, error) {
		calls++
		if calls == 1 {
			return archiveResult{}, errors.New("http_403")
		}
		return archiveResult{Path: "saved.pdf", Pages: 3, Identity: "doi", Reused: true}, nil
	})
	if calls != 2 || !strings.Contains(s, "http_403") || !strings.Contains(s, "source=repository") || !strings.Contains(s, "reused=true") || strings.Contains(s, "mineru=") {
		t.Fatal(s)
	}
}
func TestArchiveQueryGuards(t *testing.T) {
	for _, p := range []AcademicSearchParams{
		{SavePDF: true, Query: "A title"},
		{SavePDF: true, Query: "10.1234/test", Engines: []string{"openalex"}},
		{SavePDF: true, Query: "A title", Author: "Nobody", Year: "0"},
		{Query: "10.1234/test", MinerUPages: "1"},
		{SavePDF: true, Query: "10.1234/test", MinerUPages: "1-21"},
	} {
		if _, _, err := AcademicSearchHandler(t.Context(), nil, &p); err == nil {
			t.Fatalf("unexpectedly allowed %+v", p)
		}
	}
}
