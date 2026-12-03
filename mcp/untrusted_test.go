package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"websearch/pkg/config"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSanitizeUntrustedRemovesHiddenCharacters(t *testing.T) {
	in := "\x1b[31mred\x1b[0m\u200b\u202eok\r\nline\x00invalid\xff"
	got := sanitizeUntrusted(in)
	for _, banned := range []string{"\x1b", "\u200b", "\u202e", "\x00", "\r"} {
		if strings.Contains(got, banned) {
			t.Fatalf("sanitized text still contains %q: %q", banned, got)
		}
	}
	if !strings.Contains(got, "red") || !strings.Contains(got, "ok\nline") {
		t.Fatalf("meaningful text was lost: %q", got)
	}
	if !strings.ContainsRune(got, '\uFFFD') {
		t.Fatalf("invalid UTF-8 was not replaced: %q", got)
	}
}

func newRequestWithOrigin(origin, host string) *http.Request {
	req := httptest.NewRequest("POST", "http://"+host+"/mcp", nil)
	req.Host = host
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	return req
}

func TestHardenToolResultAddsNoticeButKeepsJSON(t *testing.T) {
	res := &mcp.CallToolResult{Content: []mcp.Content{
		&mcp.TextContent{Text: "page text"},
		&mcp.TextContent{Text: `{"ref":"result:abc"}`},
	}}
	hardenToolResult(res)
	first := res.Content[0].(*mcp.TextContent).Text
	if !strings.HasPrefix(first, untrustedNotice()) || !strings.HasSuffix(first, "page text") {
		t.Fatalf("notice missing from text result: %q", first)
	}
	second := res.Content[1].(*mcp.TextContent).Text
	if !json.Valid([]byte(second)) {
		t.Fatalf("JSON result was invalidated: %q", second)
	}
}

func TestToolResultsCarryUntrustedNoticeOverMCP(t *testing.T) {
	srv := newMCPHTTPTestServer(t, config.Config{MCPStateless: true})
	client := &http.Client{Timeout: 30 * time.Second}
	code, _, msg := mcpHTTPPost(t, client, srv.URL+"/mcp",
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"smartsearch","arguments":{"query":"fixture","fetch_top_n":0}}}`)
	if code != http.StatusOK || msg["error"] != nil {
		t.Fatalf("call failed: %d %v", code, msg)
	}
	text := jsonToolText(t, msg)
	if !strings.HasPrefix(text, untrustedNotice()+"\n\n") {
		t.Fatalf("tool result is missing the untrusted notice: %q", text)
	}
}

func TestMCPEndpointRejectsCrossOrigin(t *testing.T) {
	srv := newMCPHTTPTestServer(t, config.Config{MCPStateless: true})
	client := &http.Client{Timeout: 30 * time.Second}
	code, _, _ := mcpHTTPPost(t, client, srv.URL+"/mcp",
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "Origin", "https://evil.example")
	if code != http.StatusForbidden {
		t.Fatalf("cross-origin MCP request status = %d, want 403", code)
	}
}

func TestAllowedMCPOrigin(t *testing.T) {
	for _, tc := range []struct {
		name   string
		origin string
		host   string
		want   bool
	}{
		{"native client", "", "127.0.0.1:8338", true},
		{"same origin", "http://127.0.0.1:8338", "127.0.0.1:8338", true},
		{"loopback dev ui", "http://localhost:5173", "127.0.0.1:8338", true},
		{"cross site", "https://evil.example", "127.0.0.1:8338", false},
		{"bad scheme", "file:///tmp/x", "127.0.0.1:8338", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := newRequestWithOrigin(tc.origin, tc.host)
			if got := allowedMCPOrigin(req); got != tc.want {
				t.Fatalf("origin %q host %q: got %v want %v", tc.origin, tc.host, got, tc.want)
			}
		})
	}
}

func TestReadOnlyAnnotations(t *testing.T) {
	a := readOnlyAnnotations(true, false)
	if !a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint {
		t.Fatalf("read-only annotations wrong: %+v", a)
	}
	if a.OpenWorldHint == nil || !*a.OpenWorldHint || a.IdempotentHint {
		t.Fatalf("open-world annotations wrong: %+v", a)
	}
}
