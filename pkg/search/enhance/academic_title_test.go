package enhance

import (
	"testing"
	"websearch/pkg/search/core"
)

func TestExactTitlePreservesDistinctDOIs(t *testing.T) {
	a := core.ScoreBucket{Name: "crossref", Results: []core.SearchResult{
		{Title: "A broad match", DOI: "10.1234/broad"},
		{Title: "Same article title", DOI: "10.1234/first"},
		{Title: "Same Article Title", DOI: "10.1234/second"},
	}}
	r := EnhanceAcademicResults("Same article title", []core.ScoreBucket{a}, 0.02, 0)
	if len(r) < 2 || r[0].DOI != "10.1234/first" || r[1].DOI != "10.1234/second" {
		t.Fatal(r)
	}
}
