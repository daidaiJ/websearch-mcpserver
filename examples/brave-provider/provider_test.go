package brave

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"websearch/pkg/search/core"
	"websearch/pkg/search/provider"
)

const oneResultJSON = `{"web":{"results":[{"title":"Go","url":"https://go.dev/","description":"docs"}]}}`

func TestNewRequiresKeys(t *testing.T) {
	if _, err := New(Options{}); err == nil {
		t.Fatal("empty APIKeys must fail")
	}
	if _, err := New(Options{APIKeys: []string{"  "}}); err == nil {
		t.Fatal("blank APIKeys must fail")
	}
}

func TestSearchRequestAndParse(t *testing.T) {
	var (
		mu      sync.Mutex
		seenReq []*http.Request
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenReq = append(seenReq, r.Clone(context.Background()))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"web":{"results":[
			{"title":"Go","url":"https://go.dev/","description":"docs","page_age":"2026-01-02T03:04:05Z"},
			{"title":"Snippets","url":"https://example.com/s","extra_snippets":["a","b"]},
			{"title":"Empty URL","url":""}
		]}}`))
	}))
	t.Cleanup(srv.Close)

	p, err := New(Options{APIKeys: []string{"k1"}, Endpoint: srv.URL, Count: 5})
	if err != nil {
		t.Fatal(err)
	}
	results, err := p.SearchRawContext(context.Background(), "go generics & more")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %+v", results)
	}
	if results[0].Engine != "brave" || results[0].Title != "Go" || results[0].Url != "https://go.dev/" ||
		results[0].Content != "docs" || results[0].PublishDate != "2026-01-02" || results[0].DateSource != "structured" {
		t.Fatalf("first result = %+v", results[0])
	}
	if results[1].Content != "a\n\nb" {
		t.Fatalf("extra snippets fallback = %+v", results[1])
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenReq) != 1 {
		t.Fatalf("requests = %d", len(seenReq))
	}
	req := seenReq[0]
	if req.Method != http.MethodGet || req.Header.Get("X-Subscription-Token") != "k1" || req.Header.Get("Accept") != "application/json" {
		t.Fatalf("request method/headers = %s %v", req.Method, req.Header)
	}
	q := req.URL.Query()
	if q.Get("q") != "go generics & more" || q.Get("count") != "5" || q.Has("freshness") {
		t.Fatalf("query params = %v", q)
	}
}

func TestSearchTimeRange(t *testing.T) {
	var (
		mu        sync.Mutex
		freshness string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		freshness = r.URL.Query().Get("freshness")
		mu.Unlock()
		_, _ = w.Write([]byte(oneResultJSON))
	}))
	t.Cleanup(srv.Close)

	p, err := New(Options{APIKeys: []string{"k1"}, Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now().UTC()
	if _, err := p.SearchRawWithTimeRangeContext(context.Background(), "go", 7); err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC()

	mu.Lock()
	got := freshness
	mu.Unlock()
	re := regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})to(\d{4}-\d{2}-\d{2})$`)
	m := re.FindStringSubmatch(got)
	if m == nil {
		t.Fatalf("freshness = %q, want YYYY-MM-DDtoYYYY-MM-DD", got)
	}
	from, err1 := time.Parse("2006-01-02", m[1])
	to, err2 := time.Parse("2006-01-02", m[2])
	if err1 != nil || err2 != nil {
		t.Fatalf("freshness dates %q: %v %v", got, err1, err2)
	}
	if to.Sub(from) != 7*24*time.Hour {
		t.Fatalf("freshness span = %v, want 7 days (%s)", to.Sub(from), got)
	}
	if end := m[2]; end != before.Format("2006-01-02") && end != after.Format("2006-01-02") {
		t.Fatalf("freshness end = %s, want today's UTC date", end)
	}

	if got := freshnessRange(0, time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC)); got != "" {
		t.Fatalf("unlimited freshness = %q", got)
	}
	if got := freshnessRange(7, time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC)); got != "2026-01-09to2026-01-16" {
		t.Fatalf("freshnessRange = %q", got)
	}
}

func TestSearchRotatesAuthFailureToNextKey(t *testing.T) {
	var (
		mu   sync.Mutex
		used []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Subscription-Token")
		mu.Lock()
		used = append(used, token)
		mu.Unlock()
		if token == "k1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(oneResultJSON))
	}))
	t.Cleanup(srv.Close)

	p, err := New(Options{APIKeys: []string{"k1", "k2"}, Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	results, err := p.SearchRaw("go")
	if err != nil || len(results) != 1 {
		t.Fatalf("results=%+v err=%v", results, err)
	}
	mu.Lock()
	gotUsed := append([]string(nil), used...)
	mu.Unlock()
	if len(gotUsed) != 2 || gotUsed[0] != "k1" || gotUsed[1] != "k2" {
		t.Fatalf("keys used = %v", gotUsed)
	}
	if p.keys.Available() != 1 {
		t.Fatalf("available keys = %d, want 1 after k1 cooldown", p.keys.Available())
	}
}

func TestSearchAllKeysAuthFailureReturnsKeyError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)

	p, err := New(Options{APIKeys: []string{"a", "b"}, Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.SearchRaw("go")
	var ke *provider.KeyError
	if !errors.As(err, &ke) || ke.Kind != provider.KeyErrorAuth {
		t.Fatalf("err = %v, want KeyErrorAuth", err)
	}
	if p.keys.Available() != 0 {
		t.Fatalf("available keys = %d, want 0", p.keys.Available())
	}
}

func TestSearchTransportFailureDoesNotRotate(t *testing.T) {
	var (
		mu    sync.Mutex
		calls int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	p, err := New(Options{APIKeys: []string{"k1", "k2"}, Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.SearchRaw("go")
	var ke *provider.KeyError
	if !errors.As(err, &ke) || ke.Kind != provider.KeyErrorTransport {
		t.Fatalf("err = %v, want KeyErrorTransport", err)
	}
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("server calls = %d, transport failures must not rotate keys", gotCalls)
	}
	if p.keys.Available() != 2 {
		t.Fatalf("available keys = %d, want 2", p.keys.Available())
	}
}

func TestMergeContent(t *testing.T) {
	p, err := New(Options{APIKeys: []string{"k1"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.MergeContent("q", nil); err == nil {
		t.Fatal("empty results must fail")
	}
	out, err := p.MergeContent("q", []core.SearchResult{{Title: "Go", Url: "https://go.dev/", Content: "docs", Engine: "brave"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"查询: q", "Go", "https://go.dev/", "brave"} {
		if !strings.Contains(out, want) {
			t.Fatalf("merged output missing %q: %s", want, out)
		}
	}
}

func TestEmptyResultsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"web":{"results":[]}}`))
	}))
	t.Cleanup(srv.Close)
	p, err := New(Options{APIKeys: []string{"k1"}, Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SearchRaw("q"); err == nil || !strings.Contains(err.Error(), "brave") {
		t.Fatalf("empty results err = %v", err)
	}
	// 确保非 JSON 响应会被判为解析失败，而不是静默为空。
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`not json`))
	}))
	t.Cleanup(srvBad.Close)
	pBad, err := New(Options{APIKeys: []string{"k1"}, Endpoint: srvBad.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pBad.SearchRaw("q"); err == nil {
		t.Fatal("invalid JSON must fail")
	}
}

func TestEndpointQueryPreserved(t *testing.T) {
	var (
		mu   sync.Mutex
		gotQ url.Values
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotQ = r.URL.Query()
		mu.Unlock()
		_, _ = w.Write([]byte(oneResultJSON))
	}))
	t.Cleanup(srv.Close)
	p, err := New(Options{APIKeys: []string{"k1"}, Endpoint: srv.URL + "?safesearch=strict"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotQ.Get("safesearch") != "strict" || gotQ.Get("q") != "q" {
		t.Fatalf("query params = %v", gotQ)
	}
}
