package mcpserver

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"websearch/pkg/config"
	"websearch/pkg/search"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestBudgetToolResponseTextKeepsHeadTailAndFullDump(t *testing.T) {
	dir := t.TempDir()
	setDumpTestEnv(t, dir, config.SmartSearchConfig{})
	full := "HEAD_MARKER " + strings.Repeat("正文内容", 400) + " TAIL_FAILURE_LIST"
	limit := 1200
	got := budgetToolResponseText(full, limit)
	if n := utf8.RuneCountInString(got); n > limit {
		t.Fatalf("budgeted response = %d runes, want <= %d: %s", n, limit, got)
	}
	for _, want := range []string{"HEAD_MARKER", "TAIL_FAILURE_LIST", "result_ref", "**文件路径**"} {
		if !strings.Contains(got, want) {
			t.Fatalf("budgeted response missing %q: %s", want, got)
		}
	}
	_, rest, _ := strings.Cut(got, "**文件路径**: `")
	path, _, _ := strings.Cut(rest, "`")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("dump file unreadable: %v", err)
	}
	if string(data) != full {
		t.Fatal("saved dump must match the original text byte for byte")
	}
	ref := resultRefFromNotice(t, got)
	_, page, err := readSavedResult(context.Background(), nil, &ReadResultParams{Ref: ref, Limit: 256})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalChars != int64(utf8.RuneCountInString(full)) {
		t.Fatalf("total chars = %d, want %d", page.TotalChars, utf8.RuneCountInString(full))
	}
	if !strings.Contains(got, "中间内容已省略") {
		t.Fatalf("preview should carry the omitted marker: %s", got)
	}
}

func TestBudgetToolResponseTextUnderLimitAndTinyLimit(t *testing.T) {
	setDumpTestEnv(t, t.TempDir(), config.SmartSearchConfig{})
	if got := budgetToolResponseText("short", 100); got != "short" {
		t.Fatalf("under-limit text must pass through unchanged, got %q", got)
	}
	got := budgetToolResponseText(strings.Repeat("x", 5000), 100)
	if !strings.Contains(got, "result_ref") {
		t.Fatalf("tiny limit still returns the persisted notice: %q", got)
	}
}

func TestCapToolResponseTextSingleAndMultipleContents(t *testing.T) {
	setDumpTestEnv(t, t.TempDir(), config.SmartSearchConfig{})
	body := strings.Repeat("y", toolResponseBudgetChars+100)
	single := &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: body}},
		IsError: true,
		Meta:    mcp.Meta{"k": "v"},
	}
	capToolResponseText(single)
	text := single.Content[0].(*mcp.TextContent).Text
	if utf8.RuneCountInString(text) > toolResponseBudgetChars {
		t.Fatalf("single content not budgeted: %d", utf8.RuneCountInString(text))
	}
	if !single.IsError || single.Meta == nil {
		t.Fatal("result metadata must be preserved")
	}

	multi := &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: strings.Repeat("a", 20000)},
		&mcp.TextContent{Text: strings.Repeat("b", 20000)},
	}}
	capToolResponseText(multi)
	if len(multi.Content) != 1 {
		t.Fatalf("multiple oversized text contents should collapse to one budgeted text, got %d", len(multi.Content))
	}
	if got := utf8.RuneCountInString(multi.Content[0].(*mcp.TextContent).Text); got > toolResponseBudgetChars {
		t.Fatalf("combined content = %d runes, want <= %d", got, toolResponseBudgetChars)
	}
}

func TestAddToolWrapperBudgetsOversizedResponse(t *testing.T) {
	initTestLogger()
	dir := t.TempDir()
	setDumpTestEnv(t, dir, config.SmartSearchConfig{})
	const marker = "TAIL_DIAGNOSTIC_FAILURES"
	full := "START " + strings.Repeat("z", 40000) + " " + marker
	srv := mcp.NewServer(&mcp.Implementation{Name: "budget-test", Version: "1"}, nil)
	addTool(srv, &mcp.Tool{Name: "huge", Description: "synthetic huge output"}, func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, any, error) {
		return textResult(full), nil, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t1, t2 := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, t1, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil).Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "huge", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	text := callToolResultText(res)
	if n := utf8.RuneCountInString(text); n > toolResponseBudgetChars+512 {
		t.Fatalf("wrapped response too large: %d runes", n)
	}
	for _, want := range []string{"START", marker, "result_ref"} {
		if !strings.Contains(text, want) {
			t.Fatalf("wrapped response missing %q", want)
		}
	}
	ref := resultRefFromNotice(t, text)
	_, page, err := readSavedResult(ctx, nil, &ReadResultParams{Ref: ref, Limit: 128})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalChars != int64(utf8.RuneCountInString(full)) {
		t.Fatalf("saved total chars = %d, want %d", page.TotalChars, utf8.RuneCountInString(full))
	}
	if !strings.HasPrefix(page.Content, "START ") {
		t.Fatalf("saved content does not start at original head: %q", page.Content[:16])
	}
}

func TestBatchSmartsearchSharesSingleResponseBudget(t *testing.T) {
	initTestLogger()
	restoreGlobals(t)
	setDumpTestEnv(t, t.TempDir(), config.SmartSearchConfig{InlineMaxChars: -1})
	cacheInst, summarizerInst, academicSearcher, fallbackSearch = nil, nil, nil, nil
	oldHistory := historyInst
	historyInst = nil
	t.Cleanup(func() { historyInst = oldHistory })
	body := strings.Repeat("batch-body-", 2500) // 27,500 chars per query
	searchapi = &mockSearch{
		name:    "bing",
		results: []search.SearchResult{{Title: "t", Url: "https://example.com", Content: body}},
		merged:  body,
	}
	zero := 0
	res, _, err := doSmartSearch(context.Background(), nil, smartSearchRequest{
		Queries:   []string{"first query", "second query"},
		FetchTopN: &zero,
	})
	if err != nil {
		t.Fatal(err)
	}
	text := callToolText(res)
	if n := utf8.RuneCountInString(text); n > toolResponseBudgetChars {
		t.Fatalf("batch response = %d runes, want <= %d", n, toolResponseBudgetChars)
	}
	if !strings.Contains(text, "result_ref") {
		t.Fatalf("combined batch overflow must produce a result_ref: %s", text)
	}
	ref := resultRefFromNotice(t, text)
	_, page, err := readSavedResult(context.Background(), nil, &ReadResultParams{Ref: ref, Limit: 32})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalChars < 55000 {
		t.Fatalf("batch dump lost content: total=%d", page.TotalChars)
	}
}

func callToolResultText(res *mcp.CallToolResult) string {
	if res == nil {
		return ""
	}
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			return tc.Text
		}
	}
	return ""
}
