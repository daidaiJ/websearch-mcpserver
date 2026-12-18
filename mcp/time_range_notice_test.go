package mcpserver

import (
	"context"
	"strings"
	"testing"

	"websearch/pkg/i18n"
	"websearch/pkg/search"
)

func TestTimeRangeNotAppliedNotice(t *testing.T) {
	if got := timeRangeNotAppliedNotice(true, 90, "mcphub", 3, false); !strings.Contains(got, "mcphub") || !strings.Contains(got, "3") {
		t.Fatalf("unsupported explicit range should produce a notice, got %q", got)
	}
	for _, tc := range []struct {
		name     string
		explicit bool
		lookback int
		applied  bool
	}{
		{"default range omitted", false, 90, false},
		{"backend applied", true, 90, true},
		{"unlimited", true, 0, false},
	} {
		if got := timeRangeNotAppliedNotice(tc.explicit, tc.lookback, "mcphub", 3, tc.applied); got != "" {
			t.Errorf("%s: got %q, want empty", tc.name, got)
		}
	}
}

type reporterSearch struct {
	name     string
	engine   string
	results  []search.SearchResult
	lookback int
}

func (r *reporterSearch) Name() string { return r.name }
func (r *reporterSearch) Search(string) (string, error) {
	return "", nil
}
func (r *reporterSearch) SearchRaw(string) ([]search.SearchResult, error) {
	return r.results, nil
}
func (r *reporterSearch) SearchRawWithTimeRangeContext(_ context.Context, _ string, lookbackDays int) ([]search.SearchResult, error) {
	r.lookback = lookbackDays
	return r.results, nil
}
func (r *reporterSearch) MergeContent(string, []search.SearchResult) (string, error) {
	return "", nil
}
func (r *reporterSearch) TimeRangeAppliedFor(resultEngine string, lookbackDays int) bool {
	return lookbackDays > 0 && resultEngine == r.engine
}

type staticTimeSearch struct{}

func (s *staticTimeSearch) Name() string                                    { return "mcphub" }
func (s *staticTimeSearch) Search(string) (string, error)                   { return "", nil }
func (s *staticTimeSearch) SearchRaw(string) ([]search.SearchResult, error) { return nil, nil }
func (s *staticTimeSearch) SearchRawWithTimeRange(string, int) ([]search.SearchResult, error) {
	return nil, nil
}
func (s *staticTimeSearch) MergeContent(string, []search.SearchResult) (string, error) {
	return "", nil
}

func TestTimeRangeAppliedByResults(t *testing.T) {
	results := []search.SearchResult{{Engine: "firecrawl_mcp"}}
	rep := &reporterSearch{name: "mcphub", engine: "firecrawl_mcp"}
	if !timeRangeAppliedByResults(rep, results, 90) {
		t.Fatal("matching reporter engine should report applied")
	}
	if timeRangeAppliedByResults(rep, []search.SearchResult{{Engine: "parallel_mcp"}}, 90) {
		t.Fatal("non-matching reporter engine should report not applied")
	}
	if timeRangeAppliedByResults(rep, nil, 90) || timeRangeAppliedByResults(rep, results, 0) {
		t.Fatal("empty results or unlimited lookback cannot apply a filter")
	}
	static := &staticTimeSearch{}
	if !timeRangeAppliedByResults(static, nil, 90) {
		t.Fatal("static capability should ignore result labels")
	}
	mock := &mockSearch{name: "engine"}
	if timeRangeAppliedByResults(mock, results, 90) {
		t.Fatal("searcher without time range must report not applied")
	}
}

func TestDoWebSearchTimeRangeNoticeFollowsResultEngine(t *testing.T) {
	initTestLogger()
	restoreGlobals(t)
	cacheInst, summarizerInst, academicSearcher, fallbackSearch = nil, nil, nil, nil
	oldHistory := historyInst
	historyInst = nil
	t.Cleanup(func() { historyInst = oldHistory })
	zero := 0

	notice := i18n.T("tool.search.time_range_not_applied", "Mode", "mcphub", "Months", 3)
	rep := &reporterSearch{
		name:    "mcphub",
		engine:  "firecrawl_mcp",
		results: []search.SearchResult{{Title: "t", Url: "https://example.com", Engine: "firecrawl_mcp"}},
	}
	searchapi = rep
	res, _, err := doWebSearch(context.Background(), nil, "q", "", 3, &zero, withTimeRangeExplicit(true))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(callToolText(res), notice) {
		t.Fatalf("firecrawl result should suppress the not-applied notice: %s", callToolText(res))
	}
	if rep.lookback != 90 {
		t.Fatalf("time range was not forwarded: lookback=%d", rep.lookback)
	}

	rep.results = []search.SearchResult{{Title: "t", Url: "https://example.com", Engine: "parallel_mcp"}}
	res, _, err = doWebSearch(context.Background(), nil, "q", "", 3, &zero, withTimeRangeExplicit(true))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(callToolText(res), notice) {
		t.Fatalf("parallel result should include the not-applied notice: %s", callToolText(res))
	}

	// Explicit default time_range omitted: no notice even when the backend ignores it.
	res, _, err = doWebSearch(context.Background(), nil, "q", "", 3, &zero)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(callToolText(res), notice) {
		t.Fatalf("implicit default time range must not warn: %s", callToolText(res))
	}
}
