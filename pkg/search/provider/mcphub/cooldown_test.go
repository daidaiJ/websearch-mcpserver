package mcphub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/search/provider"
)

func TestHubKeyedRateLimitRotatesKeyAndKeepsServerUsable(t *testing.T) {
	cfg := testConfig("parallel")
	cfg.Servers[0].SKList = []string{"k1", "k2"}
	fake := &fakeCaller{
		keyErrs: map[string]error{
			"k1": newCallFailure(provider.KeyErrorRateLimit, 429, 30*time.Second, errors.New("429 too many requests")),
		},
		results: map[string]toolResult{"parallel": parallelToolResult("https://example.com/p", "P")},
	}
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatalf("rate-limited key should rotate to k2: %v", err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].key != "k1" || calls[1].key != "k2" {
		t.Fatalf("calls = %+v", calls)
	}
	if h.rotation[0].cooled(false, time.Now()) {
		t.Fatal("successful key retry must not cool the server")
	}
	srv := h.rotation[0].backend.(*server)
	if srv.keys.Available() != 1 {
		t.Fatalf("only the rate-limited key should cool: available=%d", srv.keys.Available())
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	if len(calls) != 3 || calls[2].key != "k2" {
		t.Fatalf("second search should reuse the healthy key: calls = %+v", calls)
	}
}

func TestHubKeyedAllKeysRateLimitedCoolsServerAsFallback(t *testing.T) {
	cfg := testConfig("parallel")
	cfg.Servers[0].SKList = []string{"k1"}
	fake := &fakeCaller{
		keyErrs: map[string]error{
			"k1": newCallFailure(provider.KeyErrorRateLimit, 429, 90*time.Second, errors.New("429 too many requests")),
		},
	}
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected failure")
	}
	if !h.rotation[0].cooled(false, time.Now()) {
		t.Fatal("exhausted key pool should fall back to server cooldown")
	}
	left := time.Until(h.rotation[0].cooldownUntil(false))
	if left < 30*time.Second {
		t.Fatalf("server cooldown should honour Retry-After, remaining=%v", left)
	}
	before := len(fake.snapshot())
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected cooled failure")
	}
	if len(fake.snapshot()) != before {
		t.Fatal("server in cooldown must not hit upstream")
	}
}

func TestHubKeylessRateLimitUsesRetryAfterAndKeepsFetchCapability(t *testing.T) {
	cfg := testConfig("parallel")
	cfg.CooldownSec = 1
	fake := &fakeCaller{
		errs: map[string]error{
			"parallel/web_search": newCallFailure(provider.KeyErrorRateLimit, 429, 90*time.Second, errors.New("429 too many requests")),
		},
		results: map[string]toolResult{
			"parallel/web_fetch": {Structured: map[string]any{"results": []any{
				map[string]any{"url": "https://example.com", "full_content": "fetched body"},
			}}},
		},
	}
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected rate limit failure")
	}
	if !h.rotation[0].cooled(false, time.Now()) {
		t.Fatal("keyless server search should cool down on 429")
	}
	if left := time.Until(h.rotation[0].cooldownUntil(false)); left < time.Minute {
		t.Fatalf("keyless 429 should honour Retry-After, remaining=%v", left)
	}
	if h.rotation[0].cooled(true, time.Now()) {
		t.Fatal("search failure must not cool the fetch capability")
	}
	text, err := h.Fetch(context.Background(), "https://example.com")
	if err != nil || text != "fetched body" {
		t.Fatalf("fetch capability should stay usable: text=%q err=%v", text, err)
	}
}

func TestHubCooldownForFailureByKind(t *testing.T) {
	auth := newCallFailure(provider.KeyErrorAuth, 401, 0, errors.New("401 unauthorized"))
	quota := newCallFailure(provider.KeyErrorQuota, 432, 0, errors.New("HTTP 432"))
	rate := newCallFailure(provider.KeyErrorRateLimit, 429, 90*time.Second, errors.New("429 too many requests"))
	rateNoHeader := newCallFailure(provider.KeyErrorRateLimit, 429, 0, errors.New("429 too many requests"))
	serverErr := newCallFailure(provider.KeyErrorTransport, 503, 0, errors.New("HTTP 503"))
	content := newCallFailure(provider.KeyErrorContent, 400, 0, errors.New("bad request"))

	h := &Hub{cooldown: time.Second}
	cases := []struct {
		name  string
		err   error
		check func(time.Duration) bool
	}{
		{"auth", auth, func(d time.Duration) bool { return d == provider.KeyAuthCooldown }},
		{"quota", quota, func(d time.Duration) bool { return d == provider.KeyQuotaCooldown }},
		{"rate limit retry-after", rate, func(d time.Duration) bool { return d == 90*time.Second }},
		{"rate limit fallback cooldown", rateNoHeader, func(d time.Duration) bool { return d == h.cooldown }},
		{"server error", serverErr, func(d time.Duration) bool { return d == h.cooldown }},
		{"empty results sentinel", emptyResultsError(), func(d time.Duration) bool { return d == h.cooldown }},
		{"content error", content, func(d time.Duration) bool { return d == 0 }},
		{"string auth legacy", errors.New("401 unauthorized"), func(d time.Duration) bool { return d == provider.KeyAuthCooldown }},
		{"string quota legacy", errors.New("server said 433 quota exceeded"), func(d time.Duration) bool { return d == provider.KeyQuotaCooldown }},
		{"string transport legacy", errors.New("connection refused"), func(d time.Duration) bool { return d == h.cooldown }},
		{"site error no cool", errors.New("we do not support this site"), func(d time.Duration) bool { return d == 0 }},
		{"canceled no cool", fmt.Errorf("wrapped: %w", context.Canceled), func(d time.Duration) bool { return d == 0 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := h.cooldownForFailure(tc.err); !tc.check(got) {
				t.Fatalf("cooldownForFailure(%v) = %v", tc.err, got)
			}
		})
	}
}

func TestHubKeyedAuthFailureMarksKeyAndSkipsNextCall(t *testing.T) {
	cfg := config.MCPHubConfig{
		CooldownSec: 1,
		Servers: []config.MCPHubServerConfig{{
			Name:   "parallel",
			SKList: []string{"k1"},
		}},
	}
	fake := &fakeCaller{
		keyErrs: map[string]error{"k1": newCallFailure(provider.KeyErrorAuth, 401, 0, errors.New("401 unauthorized"))},
	}
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected auth failure")
	}
	srv := h.rotation[0].backend.(*server)
	if srv.keys.Available() != 0 {
		t.Fatalf("auth failure must cool the key, available=%d", srv.keys.Available())
	}
	// Server cooldown expired before the key cooldown: the next call should report
	// all keys cooling without touching upstream.
	h.rotation[0].searchCooldown.Store(0)
	before := len(fake.snapshot())
	_, err = h.SearchRaw("q")
	if err == nil {
		t.Fatal("expected key-pool failure")
	}
	if len(fake.snapshot()) != before {
		t.Fatal("cooling key pool must not hit upstream")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "api key") {
		t.Fatalf("diagnostic should name the cooling key pool: %v", err)
	}
}
