package sitefetch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testBlocklist(t *testing.T, proxyState *string) *blocklistState {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blocklist.json")
	b := newBlocklist()
	if err := b.configure(path, nil, time.Minute, func() string {
		if proxyState == nil {
			return ""
		}
		return *proxyState
	}); err != nil {
		t.Fatalf("configure: %v", err)
	}
	b.now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	return b
}

func TestBlocklistDirectFailurePersistsAndIgnoresProxyState(t *testing.T) {
	proxy := ""
	b := testBlocklist(t, &proxy)
	const rawURL = "https://zh.wikipedia.org/wiki/Go"

	if _, blocked := b.blocked(rawURL); blocked {
		t.Fatal("host should not be blocked before a failure")
	}
	if !b.markFailure(rawURL, errors.New("net/http: TLS handshake timeout")) {
		t.Fatal("TLS handshake timeout should mark the host")
	}
	if _, blocked := b.blocked(rawURL); !blocked {
		t.Fatal("host should be blocked after a direct failure")
	}

	data, err := os.ReadFile(b.path)
	if err != nil {
		t.Fatalf("blocklist was not persisted: %v", err)
	}
	if !strings.Contains(string(data), `"proxy_state": "direct"`) {
		t.Fatalf("persisted entry missing direct proxy state: %s", data)
	}

	proxy = "http://127.0.0.1:7890"
	if _, blocked := b.blocked(rawURL); blocked {
		t.Fatal("direct entry must not match a proxy-enabled state")
	}

	proxy = ""
	if _, blocked := b.blocked(rawURL); !blocked {
		t.Fatal("direct entry should match again when the proxy is gone")
	}
}

func TestBlocklistProxiedFailureUsesTTL(t *testing.T) {
	proxy := "http://127.0.0.1:7890"
	b := testBlocklist(t, &proxy)
	const rawURL = "https://example.com/page"
	base := time.Unix(1_800_000_000, 0)
	b.now = func() time.Time { return base }

	if !b.markFailure(rawURL, errors.New("i/o timeout")) {
		t.Fatal("proxied timeout should mark the host")
	}
	if _, blocked := b.blocked(rawURL); !blocked {
		t.Fatal("host should be blocked inside the TTL")
	}
	b.now = func() time.Time { return base.Add(2 * time.Minute) }
	if _, blocked := b.blocked(rawURL); blocked {
		t.Fatal("proxied failure should expire after the TTL")
	}
}

func TestBlocklistIgnoresHTTPErrors(t *testing.T) {
	b := testBlocklist(t, nil)
	if b.markFailure("https://example.com/403", errors.New("HTTP 403")) {
		t.Fatal("HTTP 403 must not enter the no-proxy blocklist")
	}
	if b.markFailure("https://example.com/quality", errors.New("low quality content: bot_check")) {
		t.Fatal("content-quality errors must not enter the no-proxy blocklist")
	}
}

func TestBlocklistManualEntryDefaultsToDirect(t *testing.T) {
	proxy := ""
	b := testBlocklist(t, &proxy)
	if err := b.add("wikipedia.org", "manual"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, blocked := b.blocked("https://en.wikipedia.org/wiki/Go"); !blocked {
		t.Fatal("manual entry should match the direct state")
	}
	proxy = "http://127.0.0.1:7890"
	if _, blocked := b.blocked("https://en.wikipedia.org/wiki/Go"); blocked {
		t.Fatal("direct-only entry must not match a proxy state")
	}

	if err := b.addWithState("example.org", "always", "any"); err != nil {
		t.Fatalf("addWithState: %v", err)
	}
	for _, state := range []string{"", "http://127.0.0.1:7890"} {
		proxy = state
		if _, blocked := b.blocked("https://example.org/a"); !blocked {
			t.Fatalf("any entry should match proxy state %q", state)
		}
	}
}

func TestBlocklistImportLinesAndJSON(t *testing.T) {
	b := testBlocklist(t, nil)
	n, err := b.importEntries(strings.NewReader("# comment\nwikipedia.org direct TLS\n*.wikimedia.org\n"))
	if err != nil {
		t.Fatalf("import lines: %v", err)
	}
	if n != 2 {
		t.Fatalf("imported %d entries, want 2", n)
	}
	if _, blocked := b.blocked("https://commons.wikimedia.org/wiki/File"); !blocked {
		t.Fatal("wildcard entry should match subdomains")
	}

	n, err = b.importEntries(strings.NewReader(`{"version":1,"hosts":[{"host":"example.org","reason":"json"}]}`))
	if err != nil || n != 1 {
		t.Fatalf("import json: n=%d err=%v", n, err)
	}
	if _, blocked := b.blocked("https://example.org/a"); !blocked {
		t.Fatal("JSON entry should match")
	}
}

func TestBlocklistClearFailure(t *testing.T) {
	proxy := "http://127.0.0.1:7890"
	b := testBlocklist(t, &proxy)
	const rawURL = "https://example.com/page"
	b.markFailure(rawURL, errors.New("connection reset by peer"))
	b.clearFailure(rawURL)
	if _, blocked := b.blocked(rawURL); blocked {
		t.Fatal("successful fetch should clear the runtime entry")
	}
}
