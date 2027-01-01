package antirobot

import (
	"strings"
	"testing"
)

func TestAddFulltextValidation(t *testing.T) {
	valid := []string{
		"https://example.org/a.pdf",
		"HTTP://EXAMPLE.ORG/x?y=1#z",
		"https://example.org/a%20b.pdf",
		"http://93.184.216.34:8080/a",
	}
	for _, raw := range valid {
		links := AddFulltext(nil, FulltextLink{URL: raw, Source: "openalex", Kind: "pdf"})
		if len(links) != 1 || links[0].URL != raw {
			t.Errorf("rejected valid URL %q: %+v", raw, links)
		}
	}
	invalid := []string{
		"",
		"ftp://example.org/a",
		"https:///a",
		"https://user@example.org/a",
		"https://example.org/a b",
		"example.org/a",
		"https://example.org/" + strings.Repeat("a", 2049),
	}
	for _, raw := range invalid {
		if links := AddFulltext(nil, FulltextLink{URL: raw, Source: "openalex", Kind: "pdf"}); len(links) != 0 {
			t.Errorf("accepted invalid URL %q: %+v", raw, links)
		}
	}
	links := []FulltextLink{{URL: "https://example.org/a", Source: "openalex", Kind: "landing"}}
	links = AddFulltext(links, FulltextLink{URL: "https://example.org/a", Source: "crossref", Kind: "pdf"})
	if len(links) != 1 || links[0].Kind != "pdf" || links[0].Source != "crossref" {
		t.Fatalf("landing → pdf upgrade failed: %+v", links)
	}
	links = AddFulltext(links, FulltextLink{URL: "https://example.org/b", Source: "crossref", Kind: "pdf"})
	if len(links) != 2 {
		t.Fatalf("expected 2 links: %+v", links)
	}
}
