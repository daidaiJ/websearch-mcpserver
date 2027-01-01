package enhance

import (
	"testing"

	"websearch/pkg/antirobot"
	"websearch/pkg/search/core"
)

func BenchmarkMergePaper(b *testing.B) {
	a := core.SearchResult{
		Title:    "Thermoacoustic engines and refrigerators",
		Url:      "https://example.org/openalex",
		Content:  "abstract",
		Engine:   "openalex",
		Engines:  []string{"openalex"},
		DOI:      "10.1121/1.396617",
		Fulltext: []antirobot.FulltextLink{{URL: "https://example.org/a.pdf", Source: "openalex", Kind: "pdf"}},
	}
	other := core.SearchResult{
		Title:    "Thermoacoustic engines and refrigerators",
		Url:      "https://example.org/crossref",
		Engine:   "crossref",
		Engines:  []string{"crossref"},
		DOI:      "10.1121/1.396617",
		Fulltext: []antirobot.FulltextLink{{URL: "https://example.org/b.pdf", Source: "crossref", Kind: "pdf"}},
	}
	for b.Loop() {
		_ = MergePaper(a, other)
	}
}
