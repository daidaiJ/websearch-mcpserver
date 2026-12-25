package mcphub

import (
	"context"
	"errors"
	"testing"

	"websearch/pkg/search/core"
)

func testUpstream(url string) Upstream {
	return Upstream{
		URL:          url,
		SearchTool:   "find",
		FetchTool:    "read",
		ResultEngine: "custom_src",
		AuthHeader:   "X-Token",
		AuthPrefix:   "k-",
		SearchArgs: func(query string, max int) map[string]any {
			return map[string]any{"q": query, "limit": max}
		},
		SearchTimeArgs: func(query string, max, lookbackDays int) map[string]any {
			return map[string]any{"q": query, "limit": max, "days": lookbackDays}
		},
		FetchArgs: func(rawURL string) map[string]any {
			return map[string]any{"page": rawURL}
		},
		ParseSearch: func(res ToolResult, max int) ([]core.SearchResult, error) {
			if res.Text == "bad" {
				return nil, errors.New("bad payload")
			}
			return []core.SearchResult{{Title: res.Text, Url: "https://example.com/a"}}, nil
		},
		ParseFetch: func(res ToolResult) (string, error) {
			return "body:" + res.Text, nil
		},
	}
}

func TestRegisterUpstreamValidation(t *testing.T) {
	t.Cleanup(func() { UnregisterUpstream("custom") })
	valid := testUpstream("https://mcp.example.com/stream")

	cases := []struct {
		name string
		up   string
		u    Upstream
	}{
		{"empty name", "  ", valid},
		{"reserved builtin", "EXA", valid},
	}
	for _, tc := range cases {
		if err := RegisterUpstream(tc.up, tc.u); err == nil {
			t.Errorf("%s: expected error", tc.name)
		}
	}

	missingURL := valid
	missingURL.URL = " "
	if err := RegisterUpstream("custom", missingURL); err == nil {
		t.Error("missing URL must fail")
	}
	badURL := valid
	badURL.URL = "ftp://mcp.example.com"
	if err := RegisterUpstream("custom", badURL); err == nil {
		t.Error("non-HTTP URL must fail")
	}
	missingTool := valid
	missingTool.SearchTool = ""
	if err := RegisterUpstream("custom", missingTool); err == nil {
		t.Error("missing SearchTool must fail")
	}
	missingParser := valid
	missingParser.ParseSearch = nil
	if err := RegisterUpstream("custom", missingParser); err == nil {
		t.Error("missing ParseSearch must fail")
	}
	missingFetchParser := valid
	missingFetchParser.ParseFetch = nil
	if err := RegisterUpstream("custom", missingFetchParser); err == nil {
		t.Error("FetchTool without ParseFetch must fail")
	}

	if err := RegisterUpstream("  CUSTOM ", valid); err != nil {
		t.Fatalf("register custom: %v", err)
	}
	if !KnownServer("custom") {
		t.Fatal("KnownServer must see registered upstream")
	}
	if !KnownServer("parallel") || !KnownServer("exa") {
		t.Fatal("built-in presets must stay known")
	}
	if err := RegisterUpstream("custom", valid); err == nil {
		t.Error("duplicate registration must fail")
	}
	if !UnregisterUpstream("CUSTOM") {
		t.Error("unregister should report removal")
	}
	if UnregisterUpstream("custom") {
		t.Error("second unregister should report false")
	}
	if KnownServer("custom") {
		t.Error("unregistered upstream should no longer be known")
	}
}

func TestRegisteredUpstreamThroughHub(t *testing.T) {
	t.Cleanup(func() { UnregisterUpstream("custom") })
	if err := RegisterUpstream("custom", testUpstream("https://mcp.example.com/stream")); err != nil {
		t.Fatal(err)
	}
	fake := &fakeCaller{results: map[string]toolResult{
		"custom/find": {Text: "fresh title"},
		"custom/read": {Text: "page text"},
	}}
	h, err := newHub(testConfig("custom"), nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv, ok := h.rotation[0].backend.(*server)
	if !ok {
		t.Fatalf("backend type = %T", h.rotation[0].backend)
	}
	if srv.proxy != ProxyPrefer {
		t.Fatalf("custom upstream default proxy = %v, want ProxyPrefer", srv.proxy)
	}
	if srv.authHeader != "X-Token" || srv.authPrefix != "k-" {
		t.Fatalf("auth header = %q prefix = %q", srv.authHeader, srv.authPrefix)
	}

	results, err := h.SearchRaw("hello")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Engine != "custom_src" || results[0].Title != "fresh title" {
		t.Fatalf("results = %+v", results)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].tool != "find" || calls[0].args["q"] != "hello" || calls[0].args["limit"] != 10 {
		t.Fatalf("calls = %+v", calls)
	}

	if !h.TimeRangeAppliedFor("custom_src", 7) || h.TimeRangeAppliedFor("custom_src", 0) || h.TimeRangeAppliedFor("parallel_mcp", 7) {
		t.Fatal("time range reporter must match the registered upstream engine")
	}
	if _, err := h.SearchRawWithTimeRange("hello", 7); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	if len(calls) != 2 || calls[1].args["days"] != 7 {
		t.Fatalf("time range args = %+v", calls)
	}

	text, err := h.Fetch(context.Background(), "https://example.com/page")
	if err != nil {
		t.Fatal(err)
	}
	if text != "body:page text" {
		t.Fatalf("fetch text = %q", text)
	}
	calls = fake.snapshot()
	if len(calls) != 3 || calls[2].tool != "read" || calls[2].args["page"] != "https://example.com/page" {
		t.Fatalf("fetch calls = %+v", calls)
	}

	// Hub 在构造时冻结上游描述：注销后已建 Hub 仍可用，新 Hub 不再识别。
	if !UnregisterUpstream("custom") || KnownServer("custom") {
		t.Fatal("unregister should clear the registry entry")
	}
	if _, err := h.SearchRaw("hello"); err != nil {
		t.Fatalf("existing hub must keep its cached upstream: %v", err)
	}
	if _, err := newHub(testConfig("custom"), nil, fake, nil); err == nil {
		t.Fatal("new hub must reject an unregistered upstream")
	}
}

func TestRegisteredUpstreamDefaultsAndParseError(t *testing.T) {
	t.Cleanup(func() { UnregisterUpstream("minimal") })
	u := Upstream{
		URL:        "http://127.0.0.1:9/mcp",
		SearchTool: "search",
		ParseSearch: func(res ToolResult, max int) ([]core.SearchResult, error) {
			if res.Text == "bad" {
				return nil, errors.New("unparsable")
			}
			return []core.SearchResult{{Url: "https://example.com/x"}}, nil
		},
	}
	if err := RegisterUpstream("minimal", u); err != nil {
		t.Fatal(err)
	}
	p, ok := lookupPreset("minimal")
	if !ok {
		t.Fatal("minimal upstream not found")
	}
	if p.resultEngine != "minimal_mcp" || p.proxy != ProxyPrefer {
		t.Fatalf("defaults = engine %q proxy %v", p.resultEngine, p.proxy)
	}
	if args := p.searchArgs("q", 5); len(args) != 1 || args["query"] != "q" {
		t.Fatalf("default search args = %+v", args)
	}
	if args := p.fetchArgs("https://example.com"); len(args) != 1 || args["url"] != "https://example.com" {
		t.Fatalf("default fetch args = %+v", args)
	}

	fake := &fakeCaller{results: map[string]toolResult{"minimal/search": {Text: "ok"}}}
	h, err := newHub(testConfig("minimal"), nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	results, err := h.SearchRaw("q")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Engine != "minimal_mcp" {
		t.Fatalf("results = %+v", results)
	}
	fake.results["minimal/search"] = toolResult{Text: "bad"}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("parse error must propagate")
	}
}
