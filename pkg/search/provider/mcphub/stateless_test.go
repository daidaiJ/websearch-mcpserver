package mcphub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"websearch/pkg/search/provider"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newStatelessServer(url string) *server {
	p := builtinPresets["parallel"]
	return &server{
		name:       "parallel",
		url:        url,
		searchTool: p.searchTool,
		fetchTool:  p.fetchTool,
		authHeader: p.authHeader,
		authPrefix: p.authPrefix,
		preset:     p,
	}
}

func TestMCPCallerStatelessJSONCall(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []map[string]any
		accepts  []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		mu.Lock()
		requests = append(requests, req)
		accepts = append(accepts, r.Header.Get("Accept"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"structuredContent": map[string]any{"results": []any{
					map[string]any{"url": "https://example.com/a", "title": "A", "excerpts": []any{"body"}},
				}},
				"content": []any{map[string]any{"type": "text", "text": "fallback text"}},
			},
		})
	}))
	defer srv.Close()

	caller := &mcpCaller{base: http.DefaultTransport}
	res, err := caller.Call(context.Background(), newStatelessServer(srv.URL), "web_search",
		map[string]any{"objective": "q", "search_queries": []string{"q"}}, 5*time.Second, "")
	if err != nil {
		t.Fatalf("stateless call failed: %v", err)
	}
	if res.Structured == nil || res.Structured["results"] == nil {
		t.Fatalf("structured results missing: %+v", res)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("stateless path must issue exactly one request, got %d", len(requests))
	}
	req := requests[0]
	if req["method"] != "tools/call" || req["jsonrpc"] != "2.0" {
		t.Fatalf("unexpected JSON-RPC request: %+v", req)
	}
	params, _ := req["params"].(map[string]any)
	if params["name"] != "web_search" {
		t.Fatalf("tool name missing: %+v", params)
	}
	if !strings.Contains(accepts[0], "application/json") || !strings.Contains(accepts[0], "text/event-stream") {
		t.Fatalf("Accept header must include both MCP media types, got %q", accepts[0])
	}
}

func TestMCPCallerStatelessSSEStopsAtMatchingResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{}}\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		payload := map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"content": []any{map[string]any{"type": "text", "text": `{"results":[{"url":"https://example.com/sse","title":"SSE"}]}`}},
			},
		}
		b, _ := json.Marshal(payload)
		_, _ = io.WriteString(w, "event: message\ndata: "+string(b)+"\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		// Keep the stream open; the client must stop at the matching response.
		<-r.Context().Done()
	}))
	defer srv.Close()

	caller := &mcpCaller{base: http.DefaultTransport}
	started := time.Now()
	res, err := caller.Call(context.Background(), newStatelessServer(srv.URL), "web_search",
		map[string]any{"objective": "q"}, 2*time.Second, "")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("SSE stateless call failed: %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("SSE client waited for the stream to close: %v", elapsed)
	}
	if res.Structured == nil || res.Structured["results"] == nil {
		t.Fatalf("SSE text JSON was not unwrapped: %+v", res)
	}
}

func TestMCPCallerStatelessFallsBackToSession(t *testing.T) {
	type searchArgs struct {
		Objective string `json:"objective"`
	}
	mcpSrv := mcp.NewServer(&mcp.Implementation{Name: "fallback", Version: "1"}, nil)
	mcp.AddTool(mcpSrv, &mcp.Tool{Name: "web_search", Description: "test"}, func(context.Context, *mcp.CallToolRequest, searchArgs) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: `{"results":[]}`}},
			StructuredContent: map[string]any{"results": []any{map[string]any{"url": "https://example.com/fb", "title": "FB"}}},
		}, nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return mcpSrv }, nil)

	var (
		mu      sync.Mutex
		methods []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var probe struct {
			Method string `json:"method"`
		}
		_ = json.Unmarshal(body, &probe)
		if probe.Method != "" {
			mu.Lock()
			methods = append(methods, probe.Method)
			mu.Unlock()
		}
		if probe.Method == "tools/call" && r.Header.Get("Mcp-Session-Id") == "" {
			http.Error(w, "session required", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	caller := &mcpCaller{base: http.DefaultTransport}
	res, err := caller.Call(context.Background(), newStatelessServer(srv.URL), "web_search",
		map[string]any{"objective": "q"}, 5*time.Second, "")
	if err != nil {
		t.Fatalf("fallback session call failed: %v", err)
	}
	if res.Structured == nil || res.Structured["results"] == nil {
		t.Fatalf("fallback result missing: %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(methods) < 3 || methods[0] != "tools/call" {
		t.Fatalf("expected direct tools/call probe then session flow, got %v", methods)
	}
	var sawInit, sawSessionCall bool
	for _, m := range methods[1:] {
		switch m {
		case "initialize":
			sawInit = true
		case "tools/call":
			sawSessionCall = true
		}
	}
	if !sawInit || !sawSessionCall {
		t.Fatalf("session fallback missing initialize or tools/call: %v", methods)
	}
}

func TestMCPCallerStatelessStatusErrorsTypedAndNoFallback(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		retryAfter string
		wantKind   provider.KeyErrorKind
		wantRetry  time.Duration
	}{
		{"auth", http.StatusUnauthorized, "", provider.KeyErrorAuth, 0},
		{"forbidden", http.StatusForbidden, "", provider.KeyErrorAuth, 0},
		{"quota", http.StatusPaymentRequired, "", provider.KeyErrorQuota, 0},
		{"quota432", 432, "", provider.KeyErrorQuota, 0},
		{"rate limit", http.StatusTooManyRequests, "120", provider.KeyErrorRateLimit, 120 * time.Second},
		{"server error", http.StatusBadGateway, "", provider.KeyErrorTransport, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if tc.retryAfter != "" {
					w.Header().Set("Retry-After", tc.retryAfter)
				}
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()

			caller := &mcpCaller{base: http.DefaultTransport}
			_, err := caller.Call(context.Background(), newStatelessServer(srv.URL), "web_search",
				map[string]any{"objective": "q"}, 5*time.Second, "")
			if err == nil {
				t.Fatal("expected error")
			}
			var cf *callFailure
			if !errors.As(err, &cf) {
				t.Fatalf("error must be typed callFailure: %v", err)
			}
			if cf.Kind != tc.wantKind || cf.Status != tc.status || cf.RetryAfter != tc.wantRetry {
				t.Fatalf("failure = %+v, want kind=%s status=%d retry=%v", cf, tc.wantKind, tc.status, tc.wantRetry)
			}
			if hits.Load() != 1 {
				t.Fatalf("status %d must not fall back to session flow: hits=%d", tc.status, hits.Load())
			}
		})
	}
}

func TestMCPCallerStatelessDoesNotFollowRedirects(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	var redirectHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectHits.Add(1)
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer srv.Close()

	caller := &mcpCaller{base: http.DefaultTransport}
	_, err := caller.Call(context.Background(), newStatelessServer(srv.URL), "web_search",
		map[string]any{"objective": "q"}, 5*time.Second, "")
	if err == nil {
		t.Fatal("redirect response should fail, not be followed")
	}
	if redirectHits.Load() != 1 {
		t.Fatalf("redirect origin hits = %d, want 1", redirectHits.Load())
	}
	if targetHits.Load() != 0 {
		t.Fatalf("redirect target must not be contacted, hits=%d", targetHits.Load())
	}
}

func TestMCPCallerStatelessUnwrapsDoubleEncodedJSON(t *testing.T) {
	encoded, _ := json.Marshal(map[string]any{"results": []any{
		map[string]any{"url": "https://example.com/double", "title": "D"},
	}})
	quoted := string(encoded) // a JSON document
	quotedAgain, _ := json.Marshal(quoted)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"structuredContent": string(quotedAgain),
				"content": []any{
					map[string]any{"type": "text", "text": string(quotedAgain)},
				},
			},
		})
	}))
	defer srv.Close()

	caller := &mcpCaller{base: http.DefaultTransport}
	res, err := caller.Call(context.Background(), newStatelessServer(srv.URL), "web_search",
		map[string]any{"objective": "q"}, 5*time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Structured == nil || res.Structured["results"] == nil {
		t.Fatalf("double-encoded structuredContent not unwrapped: %+v", res)
	}

	// Text-only double-encoded payload is promoted to Structured by normalizeToolResult.
	normalized := normalizeToolResult(toolResult{Text: string(quotedAgain)})
	if normalized.Structured == nil || normalized.Structured["results"] == nil {
		t.Fatalf("double-encoded text payload not unwrapped: %+v", normalized)
	}
}

func TestLimitReadCloser(t *testing.T) {
	data := []byte("abcdef")
	ok := &limitReadCloser{r: bytes.NewReader(data[:4]), c: io.NopCloser(strings.NewReader("")), remaining: 4}
	got, err := io.ReadAll(ok)
	if err != nil || string(got) != "abcd" {
		t.Fatalf("exact limit read = %q err=%v", got, err)
	}
	over := &limitReadCloser{r: bytes.NewReader(data), c: io.NopCloser(strings.NewReader("")), remaining: 4}
	got, err = io.ReadAll(over)
	if !errors.Is(err, errResponseTooLarge) {
		t.Fatalf("over-limit read err = %v, want errResponseTooLarge", err)
	}
	if string(got) != "abcd" {
		t.Fatalf("over-limit read bytes = %q", got)
	}
}
