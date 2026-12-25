package youcomhub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/search/provider/mcphub"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRegisteredOnImport(t *testing.T) {
	if !mcphub.KnownServer(UpstreamName) {
		t.Fatalf("package init must register %q", UpstreamName)
	}
	if err := mcphub.RegisterUpstream(UpstreamName, NewUpstream("")); err == nil {
		t.Fatal("duplicate registration must fail")
	}
}

func TestNewUpstreamArgs(t *testing.T) {
	u := NewUpstream("https://example.test/mcp")
	if u.URL != "https://example.test/mcp" || u.SearchTool != toolName || u.ResultEngine != ResultEngine {
		t.Fatalf("upstream = %+v", u)
	}
	if u.Proxy != nil || u.FetchTool != "" || u.ParseFetch != nil || u.ParseSearch == nil {
		t.Fatalf("unexpected optional fields: %+v", u)
	}
	if got := NewUpstream("").URL; got != DefaultEndpoint {
		t.Fatalf("empty endpoint should use default, got %q", got)
	}
	if got := u.SearchArgs("go", 0); got["count"] != defaultCount || got["query"] != "go" || got["extraction"] != "highlights" {
		t.Fatalf("default count args = %+v", got)
	}
	if got := u.SearchArgs("go", 99); got["count"] != maxResults {
		t.Fatalf("count clamp = %+v", got)
	}
	if got := u.SearchArgs("go", 5); got["count"] != 5 {
		t.Fatalf("count passthrough = %+v", got)
	}

	if got := u.SearchTimeArgs("go", 5, 0); got["freshness"] != nil {
		t.Fatalf("unlimited range must not send freshness: %+v", got)
	}
	if got := u.SearchTimeArgs("go", 5, 7); got["freshness"] != "week" || got["count"] != 5 {
		t.Fatalf("weekly time args = %+v", got)
	}
	for _, tc := range []struct {
		days int
		want string
	}{
		{0, ""}, {1, "day"}, {3, "week"}, {7, "week"}, {30, "month"}, {90, "year"}, {365, "year"}, {400, ""},
	} {
		if got := freshnessFor(tc.days); got != tc.want {
			t.Errorf("freshnessFor(%d) = %q, want %q", tc.days, got, tc.want)
		}
	}
}

func TestParseSearch(t *testing.T) {
	text := `{"results":{"web":[
		{"url":"https://go.dev/","title":"Go","description":"docs","page_age":"2026-01-02T03:04:05Z"},
		{"url":"https://example.com/n","title":"News","contents":{"highlights":["h1","h2"]}},
		{"url":"https://go.dev/","title":"Dup","description":"dup"},
		{"url":"","title":"No URL"}
	],"news":[{"url":"https://example.com/news","title":"N","snippets":["s1","s2"]}]}}`
	got, err := ParseSearch(mcphub.ToolResult{Text: text}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("results = %+v", got)
	}
	if got[0].Url != "https://go.dev/" || got[0].PublishDate != "2026-01-02" || got[0].DateSource != "structured" || got[0].Engine != ResultEngine {
		t.Fatalf("first result = %+v", got[0])
	}
	if got[1].Content != "h1\n\nh2" || got[2].Content != "s1\n\ns2" {
		t.Fatalf("snippet fallback = %+v / %+v", got[1], got[2])
	}

	limited, err := ParseSearch(mcphub.ToolResult{Text: text}, 1)
	if err != nil || len(limited) != 1 {
		t.Fatalf("max limit results=%+v err=%v", limited, err)
	}

	structured := map[string]any{"results": map[string]any{"web": []any{
		map[string]any{"url": "https://example.org/", "title": "Structured", "description": "ok"},
	}}}
	got, err = ParseSearch(mcphub.ToolResult{Structured: structured}, 5)
	if err != nil || len(got) != 1 || got[0].Url != "https://example.org/" {
		t.Fatalf("structured results=%+v err=%v", got, err)
	}

	if _, err := ParseSearch(mcphub.ToolResult{Text: "not json"}, 5); err == nil {
		t.Fatal("invalid JSON must fail")
	}
	if _, err := ParseSearch(mcphub.ToolResult{Text: `{"results":{"web":[]}}`}, 5); !errors.Is(err, mcphub.ErrEmptyResults) {
		t.Fatalf("empty payload must wrap ErrEmptyResults, got %v", err)
	}
}

type youSearchArgs struct {
	Query      string `json:"query"`
	Count      int    `json:"count,omitempty"`
	Extraction string `json:"extraction,omitempty"`
	Freshness  string `json:"freshness,omitempty"`
}

func TestHubEndToEnd(t *testing.T) {
	var (
		mu    sync.Mutex
		calls []youSearchArgs
	)
	mock := mcp.NewServer(&mcp.Implementation{Name: "youcom-hub-test", Version: "1"}, nil)
	mcp.AddTool(mock, &mcp.Tool{Name: toolName}, func(_ context.Context, _ *mcp.CallToolRequest, args youSearchArgs) (*mcp.CallToolResult, any, error) {
		mu.Lock()
		calls = append(calls, args)
		mu.Unlock()
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"results":{"web":[
			{"url":"https://go.dev/","title":"Go","description":"docs","contents":{"highlights":["h1"]}},
			{"url":"https://example.com/news","title":"News","snippets":["s1","s2"]}
		]}}`}}}, nil, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mock }, nil))
	t.Cleanup(srv.Close)

	const testName = "youcom_test"
	if err := mcphub.RegisterUpstream(testName, NewUpstream(srv.URL)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mcphub.UnregisterUpstream(testName) })

	hub, err := mcphub.New(config.MCPHubConfig{
		Servers: []config.MCPHubServerConfig{{Name: testName}},
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, err := hub.SearchRawWithTimeRangeContext(ctx, "go generics", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Engine != ResultEngine || results[0].Content != "docs" || results[1].Content != "s1\n\ns2" {
		t.Fatalf("results = %+v", results)
	}
	if !hub.TimeRangeAppliedFor(ResultEngine, 1) || hub.TimeRangeAppliedFor(ResultEngine, 0) {
		t.Fatal("registered upstream must report time range support")
	}
	mu.Lock()
	first := calls[0]
	mu.Unlock()
	if first.Query != "go generics" || first.Count != 10 || first.Extraction != "highlights" || first.Freshness != "day" {
		t.Fatalf("first call args = %+v", first)
	}

	if _, err := hub.SearchRawContext(ctx, "plain"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	second := calls[1]
	mu.Unlock()
	if second.Query != "plain" || second.Freshness != "" {
		t.Fatalf("second call args = %+v", second)
	}

	if !strings.Contains(hub.RotationNames()[0], testName) {
		t.Fatalf("rotation names = %v", hub.RotationNames())
	}
}
