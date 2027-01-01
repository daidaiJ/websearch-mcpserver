package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"websearch/pkg/proxy"
	"websearch/pkg/search/core"
)

type firecrawlCapture struct {
	path string
	auth string
	body firecrawlSearchReq
}

func newFirecrawlTestServer(t *testing.T, status int, resp string, cap *firecrawlCapture) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.path = r.URL.Path
		cap.auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&cap.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFirecrawlSearchKeyless(t *testing.T) {
	cap := &firecrawlCapture{}
	srv := newFirecrawlTestServer(t, http.StatusOK, `{"success":true,"data":{"web":[
		{"title":"Go","url":"https://go.dev/","description":"docs","date":"2026-10-01T00:00:00Z"},
		{"title":"Duplicate","url":"https://go.dev/"},
		{"title":"News","url":"https://example.com/news","snippet":"daily","date":"1 day ago"}
	],"news":[]}}`, cap)

	f := NewFirecrawlSearch(nil, 0, false, nil)
	f.baseURL = srv.URL
	results, err := f.SearchRawContext(context.Background(), "go generics")
	if err != nil {
		t.Fatal(err)
	}
	if cap.path != "/search" || cap.auth != "" {
		t.Fatalf("path=%q auth=%q", cap.path, cap.auth)
	}
	if cap.body.Query != "go generics" || cap.body.Limit != 5 || len(cap.body.Sources) != 0 || cap.body.TBS != "" {
		t.Fatalf("body = %+v", cap.body)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want dedupe to 2: %+v", len(results), results)
	}
	if results[0].PublishDate != "2026-10-01" || results[0].DateSource != core.DateSourceStructured {
		t.Fatalf("structured date missing: %+v", results[0])
	}
	if results[1].PublishDate != "" || results[1].Content != "daily" {
		t.Fatalf("relative date must be dropped, snippet kept: %+v", results[1])
	}
}

func TestFirecrawlSearchKeyedTimeRangeAndNews(t *testing.T) {
	cap := &firecrawlCapture{}
	srv := newFirecrawlTestServer(t, http.StatusOK, `{"success":true,"data":{"web":[
		{"title":"Allowed","url":"https://go.dev/","snippet":"ok"},
		{"title":"Blocked","url":"https://blocked.example/page"}
	]}}`, cap)

	pool := newTestKeyPool(t, "fc-1")
	f := NewFirecrawlSearch(pool, 99, true, []string{"blocked.example"})
	f.baseURL = srv.URL
	results, err := f.SearchRawWithTimeRangeContext(context.Background(), "rust", 7)
	if err != nil {
		t.Fatal(err)
	}
	if cap.auth != "Bearer fc-1" {
		t.Fatalf("auth = %q", cap.auth)
	}
	if cap.body.Limit != 20 || cap.body.TBS != "qdr:w" || strings.Join(cap.body.Sources, ",") != "web,news" {
		t.Fatalf("body = %+v", cap.body)
	}
	if len(results) != 1 || results[0].Url != "https://go.dev/" {
		t.Fatalf("blocked host must be filtered: %+v", results)
	}
}

func TestFirecrawlSearchErrorKinds(t *testing.T) {
	cases := []struct {
		status int
		kind   KeyErrorKind
	}{
		{http.StatusUnauthorized, KeyErrorAuth},
		{http.StatusPaymentRequired, KeyErrorQuota},
		{http.StatusTooManyRequests, KeyErrorRateLimit},
	}
	for _, tc := range cases {
		cap := &firecrawlCapture{}
		srv := newFirecrawlTestServer(t, tc.status, `{"success":false}`, cap)
		f := NewFirecrawlSearch(newTestKeyPool(t, "fc-1"), 5, false, nil)
		f.baseURL = srv.URL
		_, err := f.SearchRaw("q")
		var ke *KeyError
		if !asKeyError(err, &ke) || ke.Kind != tc.kind || ke.Key != "fc-1" {
			t.Fatalf("status %d: err = %v, want %v", tc.status, err, tc.kind)
		}
	}

	cap := &firecrawlCapture{}
	srv := newFirecrawlTestServer(t, http.StatusPaymentRequired, `{}`, cap)
	f := NewFirecrawlSearch(nil, 5, false, nil)
	f.baseURL = srv.URL
	if _, err := f.SearchRaw("q"); err == nil || !strings.Contains(err.Error(), "零 Key 档额度已耗尽") {
		t.Fatalf("keyless 402 err = %v", err)
	}

	cap = &firecrawlCapture{}
	srv = newFirecrawlTestServer(t, http.StatusOK, `{"success":true,"data":{"web":[]}}`, cap)
	f = NewFirecrawlSearch(nil, 5, false, nil)
	f.baseURL = srv.URL
	if _, err := f.SearchRaw("q"); err == nil || !strings.Contains(err.Error(), "结果为空") {
		t.Fatalf("empty err = %v", err)
	}
}

type youComCapture struct {
	apiKey string
	body   youComSearchReq
	hits   atomic.Int32
}

func newYouComRESTServer(t *testing.T, status int, resp string, cap *youComCapture) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cap.hits.Add(1)
		cap.apiKey = r.Header.Get("X-API-Key")
		_ = json.NewDecoder(r.Body).Decode(&cap.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestYouComSearchKeyedREST(t *testing.T) {
	cap := &youComCapture{}
	srv := newYouComRESTServer(t, http.StatusOK, `{"results":{"web":[
		{"url":"https://go.dev/","title":"Go","description":"docs","page_age":"2026-10-01T00:00:00Z"},
		{"url":"https://blocked.example/x","title":"Blocked","snippets":["nope"]}
	],"news":[
		{"url":"https://example.com/news","title":"News","snippets":["a","b"]}
	]}}`, cap)

	pool := newTestKeyPool(t, "ydc-1")
	y := NewYouComSearch(pool, 10, []string{"blocked.example"}, YouComOptions{
		RESTEndpoint:  srv.URL,
		ProxyRequired: false,
	})
	results, err := y.SearchRawWithTimeRangeContext(context.Background(), "go generics", 7)
	if err != nil {
		t.Fatal(err)
	}
	if cap.apiKey != "ydc-1" || cap.body.Query != "go generics" || cap.body.Count != 10 || cap.body.Freshness != "week" {
		t.Fatalf("request = key:%q body:%+v", cap.apiKey, cap.body)
	}
	if cap.body.Extraction == nil || cap.body.Extraction.Mode != "highlights" {
		t.Fatalf("extraction = %+v", cap.body.Extraction)
	}
	if len(cap.body.ExcludeDomains) != 1 || cap.body.ExcludeDomains[0] != "blocked.example" {
		t.Fatalf("exclude = %+v", cap.body.ExcludeDomains)
	}
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].PublishDate != "2026-10-01" || results[0].DateSource != core.DateSourceStructured {
		t.Fatalf("page_age must become structured date: %+v", results[0])
	}
	if results[1].Content != "a\n\nb" {
		t.Fatalf("snippet join = %q", results[1].Content)
	}
}

func TestYouComSearchKeyedError(t *testing.T) {
	cap := &youComCapture{}
	srv := newYouComRESTServer(t, http.StatusUnauthorized, `{}`, cap)
	y := NewYouComSearch(newTestKeyPool(t, "ydc-1"), 10, nil, YouComOptions{RESTEndpoint: srv.URL, ProxyRequired: false})
	_, err := y.SearchRaw("q")
	var ke *KeyError
	if !asKeyError(err, &ke) || ke.Kind != KeyErrorAuth || ke.Key != "ydc-1" {
		t.Fatalf("err = %v, want KeyErrorAuth", err)
	}
}

type youComFreeArgs struct {
	Query          string   `json:"query"`
	Count          int      `json:"count,omitempty"`
	Extraction     string   `json:"extraction,omitempty"`
	Freshness      string   `json:"freshness,omitempty"`
	ExcludeDomains []string `json:"exclude_domains,omitempty"`
}

func TestYouComSearchFreeMCP(t *testing.T) {
	var got youComFreeArgs
	server := mcp.NewServer(&mcp.Implementation{Name: "youcom-free-test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: youComFreeMCPTool}, func(_ context.Context, _ *mcp.CallToolRequest, args youComFreeArgs) (*mcp.CallToolResult, any, error) {
		got = args
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"results":{"web":[
			{"url":"https://go.dev/","title":"Go","description":"docs"},
			{"url":"https://example.com/n","title":"News","contents":{"highlights":["h1","h2"]}}
		]}}`}}}, nil, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(srv.Close)

	y := NewYouComSearch(nil, 3, []string{"blocked.example"}, YouComOptions{
		FreeEndpoint:  srv.URL,
		ProxyRequired: false,
	})
	results, err := y.SearchRawWithTimeRangeContext(context.Background(), "go generics", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Query != "go generics" || got.Count != 3 || got.Extraction != "highlights" || got.Freshness != "day" {
		t.Fatalf("args = %+v", got)
	}
	if len(got.ExcludeDomains) != 1 || got.ExcludeDomains[0] != "blocked.example" {
		t.Fatalf("exclude = %+v", got.ExcludeDomains)
	}
	if len(results) != 2 || results[1].Content != "h1\n\nh2" {
		t.Fatalf("results = %+v", results)
	}
}

func TestShortenYouComFreeQuery(t *testing.T) {
	if got := shortenYouComFreeQuery("go generics"); got != "go generics" {
		t.Fatalf("short query changed: %q", got)
	}

	words := make([]string, 60)
	for i := range words {
		words[i] = fmt.Sprintf("w%02d", i)
	}
	got := shortenYouComFreeQuery(strings.Join(words, " "))
	if n := len(strings.Fields(got)); n != youComFreeMaxWords {
		t.Fatalf("word cap = %d words, want %d", n, youComFreeMaxWords)
	}

	// 超过 400 字符且尾部空格在 40 字符内：回到词边界，不保留半个词。
	spaced := strings.Repeat("a", 380) + " " + strings.Repeat("b", 60)
	if got := shortenYouComFreeQuery(spaced); got != strings.Repeat("a", 380) {
		t.Fatalf("word-boundary cut = %q (len %d)", got, len(got))
	}

	// 尾部 40 字符内没有空格：直接按字符上限截断。
	tail := strings.Repeat("x", 100) + " " + strings.Repeat("y", 350)
	if got := shortenYouComFreeQuery(tail); utf8.RuneCountInString(got) != youComFreeMaxChars {
		t.Fatalf("hard cut runes = %d, want %d", utf8.RuneCountInString(got), youComFreeMaxChars)
	}

	// 上限按字符（rune）而不是字节计。
	cn := strings.Repeat("搜", 450)
	if got := shortenYouComFreeQuery(cn); utf8.RuneCountInString(got) != youComFreeMaxChars {
		t.Fatalf("CJK cut runes = %d, want %d", utf8.RuneCountInString(got), youComFreeMaxChars)
	}
}

func TestYouComSearchFreeMCPShortensLongQuery(t *testing.T) {
	var got youComFreeArgs
	server := mcp.NewServer(&mcp.Implementation{Name: "youcom-free-test", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: youComFreeMCPTool}, func(_ context.Context, _ *mcp.CallToolRequest, args youComFreeArgs) (*mcp.CallToolResult, any, error) {
		got = args
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"results":{"web":[
			{"url":"https://go.dev/","title":"Go","description":"docs"}
		]}}`}}}, nil, nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil))
	t.Cleanup(srv.Close)

	words := make([]string, 60)
	for i := range words {
		words[i] = fmt.Sprintf("term%02d", i)
	}
	y := NewYouComSearch(nil, 3, nil, YouComOptions{FreeEndpoint: srv.URL, ProxyRequired: false})
	if _, err := y.SearchRaw(strings.Join(words, " ")); err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Fields(got.Query)); n != youComFreeMaxWords {
		t.Fatalf("free MCP query words = %d, want %d", n, youComFreeMaxWords)
	}
}

func TestYouComSearchProxyRequiredFailsFast(t *testing.T) {
	cap := &youComCapture{}
	srv := newYouComRESTServer(t, http.StatusOK, `{}`, cap)
	resolver := proxy.ProxyResolver(func() string { return "" })
	y := NewYouComSearch(nil, 10, nil, YouComOptions{
		RESTEndpoint:  srv.URL,
		ProxyRequired: true,
		ProxyResolver: resolver,
		Timeout:       time.Second,
	})
	_, err := y.SearchRaw("q")
	if err == nil || !strings.Contains(err.Error(), "需要可用代理") {
		t.Fatalf("err = %v", err)
	}
	if cap.hits.Load() != 0 {
		t.Fatalf("proxy-required failure must not hit the network, hits = %d", cap.hits.Load())
	}
}
