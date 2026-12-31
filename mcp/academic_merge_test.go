package mcpserver

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"websearch/pkg/cache"
	"websearch/pkg/search"
)

func TestAcademicDOIPartialRetryPreservesMetadata(t *testing.T) {
	setupAcademicCacheTest(t)
	const query = "10.2221/JCSJ.43.543"
	publisher := search.SearchResult{Engine: "crossref", Title: "Publisher title", DOI: query, Journal: "Journal"}
	index := search.SearchResult{Engine: "openalex", Title: "Index title", DOI: "https://doi.org/10.2221/jcsj.43.543", PDFURL: "https://example.org/paper.pdf", Content: "abstract", Authors: "A. Author", CitedBy: 4}
	combine := func(old, fresh search.SearchResult) search.SearchResult {
		t.Helper()
		academicSearcher = &attemptedAcademic{registered: []string{"crossref", "openalex"}, result: search.AcademicSearchResult{Results: []search.SearchResult{fresh}, AttemptedEngines: []string{fresh.Engine}}}
		cached := []search.SearchResult{old}
		got := retryPartialAcademic(context.Background(), query, search.AcademicSearchOptions{}, cached, academicCacheMeta{EngineErrors: map[string]string{fresh.Engine: "timeout"}})
		if len(got.Results) != 1 || len(got.EngineErrors) != 0 || !reflect.DeepEqual(cached[0], old) {
			t.Fatalf("retry=%+v cached=%+v", got, cached)
		}
		return got.Results[0]
	}
	got, reversed := combine(publisher, index), combine(index, publisher)
	if !reflect.DeepEqual(got, reversed) || !reflect.DeepEqual(got.Engines, []string{"crossref", "openalex"}) || got.Title != publisher.Title || got.Journal != publisher.Journal || got.Authors != index.Authors || got.PDFURL != index.PDFURL || got.Content != index.Content || got.CitedBy != index.CitedBy {
		t.Fatalf("forward=%+v reversed=%+v", got, reversed)
	}
}

func TestAcademicDOICacheSkipsPreMergeVersion(t *testing.T) {
	setupAcademicCacheTest(t)
	const query = "10.2221/JCSJ.43.543"
	view, err := cacheInst.ForRequest(cacheNamespace)
	if err != nil {
		t.Fatal(err)
	}
	if err := view.Store(query+"|||page=1|partial=v2", "", true, []search.SearchResult{{Title: "legacy cached paper"}}, "", cache.DefaultTTL); err != nil {
		t.Fatal(err)
	}
	searcher := &attemptedAcademic{registered: []string{"crossref"}, result: search.AcademicSearchResult{Results: []search.SearchResult{{Title: "Fresh paper", DOI: query, Engine: "crossref"}}}}
	academicSearcher = searcher
	for range 2 {
		res, _, err := doAcademicSearch(context.Background(), query, nil, "", 1)
		if err != nil {
			t.Fatal(err)
		}
		if searcher.calls != 1 || !strings.Contains(callToolText(res), "Fresh paper") {
			t.Fatalf("calls=%d text=%s", searcher.calls, callToolText(res))
		}
	}
}
