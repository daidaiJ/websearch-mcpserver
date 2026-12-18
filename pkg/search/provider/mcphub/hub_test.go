package mcphub

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"websearch/pkg/config"
	"websearch/pkg/search/core"
	"websearch/pkg/trace"
)

type fakeCall struct {
	server string
	tool   string
	key    string
	args   map[string]any
}

type fakeCaller struct {
	mu      sync.Mutex
	calls   []fakeCall
	results map[string]toolResult
	errs    map[string]error
	keyErrs map[string]error
}

func (f *fakeCaller) Call(_ context.Context, s *server, tool string, args map[string]any, _ time.Duration, key string) (toolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{server: s.name, tool: tool, key: key, args: args})
	f.mu.Unlock()
	if err := f.keyErrs[key]; err != nil {
		return toolResult{}, err
	}
	if err := f.errs[s.name+"/"+tool]; err != nil {
		return toolResult{}, err
	}
	if err := f.errs[s.name]; err != nil {
		return toolResult{}, err
	}
	if res, ok := f.results[s.name+"/"+tool]; ok {
		return res, nil
	}
	return f.results[s.name], nil
}

func (f *fakeCaller) snapshot() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

func testProxy() string { return "http://127.0.0.1:7897" }

func testConfig(servers ...string) config.MCPHubConfig {
	cfg := config.MCPHubConfig{CooldownSec: 1}
	for _, name := range servers {
		cfg.Servers = append(cfg.Servers, config.MCPHubServerConfig{Name: name})
	}
	return cfg
}

func parallelToolResult(url, title string) toolResult {
	return toolResult{Structured: map[string]any{"results": []any{
		map[string]any{"url": url, "title": title, "excerpts": []any{"body"}},
	}}}
}

func exaResult(title, url string) toolResult {
	return toolResult{Text: fmt.Sprintf("Title: %s\nURL: %s\nPublished: N/A\nAuthor: N/A\nHighlights:\nbody", title, url)}
}

func TestHubFallsBackAndCoolsFailedServer(t *testing.T) {
	fake := &fakeCaller{
		errs: map[string]error{"parallel": errors.New("connection refused")},
		results: map[string]toolResult{
			"exa": exaResult("Exa", "https://example.com/exa"),
		},
	}
	h, err := newHub(testConfig("parallel", "exa"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.SearchRaw("q")
	if err != nil || len(got) != 1 || got[0].Engine != "exa_mcp" {
		t.Fatalf("results=%+v err=%v", got, err)
	}
	got, err = h.SearchRaw("q")
	if err != nil || len(got) != 1 {
		t.Fatalf("second results=%+v err=%v", got, err)
	}
	calls := fake.snapshot()
	if len(calls) != 3 || calls[0].server != "parallel" || calls[1].server != "exa" || calls[2].server != "exa" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestHubRoundRobin(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel": parallelToolResult("https://example.com/p", "P"),
		"exa":      exaResult("E", "https://example.com/e"),
	}}
	cfg := testConfig("parallel", "exa")
	cfg.Strategy = "round-robin"
	h, err := newHub(cfg, testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].server != "parallel" || calls[1].server != "exa" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestHubAllCooledFailsFast(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{
		"parallel": errors.New("connection refused"),
		"exa":      errors.New("timeout"),
	}}
	h, err := newHub(testConfig("parallel", "exa"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected first failure")
	}
	before := len(fake.snapshot())
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected cooled failure")
	}
	if after := len(fake.snapshot()); after != before {
		t.Fatalf("cooled hub should not call servers again: before=%d after=%d", before, after)
	}
}

func TestHubFetchFallback(t *testing.T) {
	fake := &fakeCaller{
		errs: map[string]error{"parallel/web_fetch": errors.New("connection reset")},
		results: map[string]toolResult{
			"exa/web_fetch_exa": {Text: "# Ex\nURL: https://example.com\n\nbody"},
		},
	}
	h, err := newHub(testConfig("parallel", "exa"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	text, err := h.Fetch(context.Background(), "https://example.com")
	if err != nil || text == "" || text == "body" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].tool != "web_fetch" || calls[1].tool != "web_fetch_exa" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestHubSiteErrorDoesNotCoolServer(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{
		"firecrawl/firecrawl_scrape": errors.New("we do not support this site"),
	}}
	h, err := newHub(testConfig("firecrawl"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = h.Fetch(context.Background(), "https://example.com")
	_, _ = h.Fetch(context.Background(), "https://example.com")
	if calls := fake.snapshot(); len(calls) != 2 {
		t.Fatalf("site-level error should not cool the server: calls=%+v", calls)
	}
}

func TestHubUsesConfiguredKey(t *testing.T) {
	cfg := testConfig("parallel")
	cfg.Servers[0].APIKey = "test-key"
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel": parallelToolResult("https://example.com", "P"),
	}}
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 1 || calls[0].key != "test-key" {
		t.Fatalf("calls = %+v", calls)
	}
}

func TestHubRetriesNextKeyOnAuthError(t *testing.T) {
	cfg := testConfig("parallel")
	cfg.Servers[0].SKList = []string{"bad-key", "good-key"}
	fake := &fakeCaller{
		keyErrs: map[string]error{"bad-key": errors.New("401 unauthorized")},
		results: map[string]toolResult{
			"parallel": parallelToolResult("https://example.com", "P"),
		},
	}
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].key != "bad-key" || calls[1].key != "good-key" {
		t.Fatalf("calls = %+v", calls)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls = fake.snapshot()
	if len(calls) != 3 || calls[2].key != "good-key" {
		t.Fatalf("server must stay available after intra-server retry: calls = %+v", calls)
	}
	if h.rotation[0].cooled(false, time.Now()) {
		t.Fatal("successful retry must not cool the whole server")
	}
}

func TestHubConnectionErrorDoesNotRetryKeys(t *testing.T) {
	cfg := testConfig("parallel", "exa")
	cfg.Servers[0].SKList = []string{"k1", "k2"}
	fake := &fakeCaller{
		errs: map[string]error{"parallel": errors.New("connection refused")},
		results: map[string]toolResult{
			"exa": exaResult("Exa", "https://example.com/exa"),
		},
	}
	h, err := newHub(cfg, testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.SearchRaw("q")
	if err != nil || len(got) != 1 || got[0].Engine != "exa_mcp" {
		t.Fatalf("results=%+v err=%v", got, err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].server != "parallel" || calls[1].server != "exa" {
		t.Fatalf("calls = %+v", calls)
	}
	if !h.rotation[0].cooled(false, time.Now()) {
		t.Fatal("connection errors must still cool the failed server")
	}
}

func TestIsAuthError(t *testing.T) {
	tests := []struct {
		msg  string
		want bool
	}{
		{"401 Unauthorized", true},
		{"unauthorized", true},
		{"invalid api key", true},
		{"api key has no remaining quota", false},
	}
	for _, tc := range tests {
		if got := isAuthError(errors.New(tc.msg)); got != tc.want {
			t.Fatalf("isAuthError(%q) = %v, want %v", tc.msg, got, tc.want)
		}
	}
	if isAuthError(nil) {
		t.Fatal("nil error is not an auth error")
	}
}

func TestHubSkipsTypedNilFallbackEngine(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{"parallel": errors.New("connection refused")}}
	cfg := testConfig("parallel")
	cfg.FallbackEngines = []string{"so360"}
	var nilEng *fakeEngine
	h, err := newHub(cfg, nil, fake, map[string]core.SearchInf{"so360": nilEng})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected all backends to fail")
	}
	if calls := fake.snapshot(); len(calls) != 1 {
		t.Fatalf("typed-nil engine must be skipped: calls = %+v", calls)
	}
	if names := h.FallbackNames(); len(names) != 0 {
		t.Fatalf("FallbackNames = %v, want empty", names)
	}
}

type fakeEngine struct {
	name    string
	results []core.SearchResult
	err     error
	calls   int
}

func (f *fakeEngine) Name() string { return f.name }
func (f *fakeEngine) Search(string) (string, error) {
	return "", errors.New("not used")
}
func (f *fakeEngine) SearchRaw(string) ([]core.SearchResult, error) {
	f.calls++
	return f.results, f.err
}
func (f *fakeEngine) MergeContent(string, []core.SearchResult) (string, error) {
	return "", errors.New("not used")
}

func TestHubFallbackEngine(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{
		"parallel": errors.New("connection refused"),
	}}
	eng := &fakeEngine{name: "so360", results: []core.SearchResult{{Title: "S", Url: "https://example.cn"}}}
	cfg := testConfig("parallel")
	cfg.FallbackEngines = []string{"so360"}
	h, err := newHub(cfg, nil, fake, map[string]core.SearchInf{"so360": eng})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.SearchRaw("q")
	if err != nil || len(got) != 1 || got[0].Engine != "so360" {
		t.Fatalf("results=%+v err=%v", got, err)
	}
	if eng.calls != 1 {
		t.Fatalf("engine calls = %d", eng.calls)
	}
}

func TestHubRotationEngine(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel": parallelToolResult("https://example.com/p", "P"),
	}}
	eng := &fakeEngine{name: "so360", results: []core.SearchResult{{Title: "S", Url: "https://example.cn"}}}
	cfg := testConfig("parallel")
	cfg.Strategy = "round-robin"
	cfg.RotationEngines = []string{"so360"}
	h, err := newHub(cfg, nil, fake, map[string]core.SearchInf{"so360": eng})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	if eng.calls != 1 {
		t.Fatalf("engine calls = %d, want 1 (second round-robin slot)", eng.calls)
	}
}

func TestBuildServerRejectsUnknownPreset(t *testing.T) {
	if _, err := buildServer(config.MCPHubServerConfig{Name: "custom"}); err == nil {
		t.Fatal("unknown server names must be rejected; request/response schemas are preset-specific")
	}
}

func TestBuildServerProxyDefaults(t *testing.T) {
	s, err := buildServer(config.MCPHubServerConfig{Name: "exa"})
	if err != nil || s.proxy != ProxyPrefer {
		t.Fatalf("exa preset should prefer proxy (use it when available, direct otherwise): %+v err=%v", s, err)
	}
	if !s.Available() {
		t.Fatal("proxy-preferred server must stay available without a proxy")
	}
	required := true
	s, err = buildServer(config.MCPHubServerConfig{Name: "exa", RequiresProxy: &required})
	if err != nil || s.proxy != ProxyRequire {
		t.Fatalf("explicit true should hard-require a proxy: %+v err=%v", s, err)
	}
	disabled := false
	s, err = buildServer(config.MCPHubServerConfig{Name: "exa", RequiresProxy: &disabled})
	if err != nil || s.proxy != ProxyDirect {
		t.Fatalf("explicit override should win: %+v err=%v", s, err)
	}
}

func TestHubFetchTruncatesRunes(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel/web_fetch": {Structured: map[string]any{"results": []any{
			map[string]any{"url": "https://example.com", "full_content": "你好世界"},
		}}},
	}}
	cfg := testConfig("parallel")
	cfg.MaxFetchChars = 3
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	text, err := h.Fetch(context.Background(), "https://example.com")
	if err != nil || !strings.HasPrefix(text, "你好世") || strings.Contains(text, "界") {
		t.Fatalf("text=%q err=%v", text, err)
	}
}

func TestHubProxyGating(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel": parallelToolResult("https://example.com/p", "P"),
		"exa":      exaResult("E", "https://example.com/e"),
	}}
	cfg := testConfig("parallel", "exa")
	cfg.Strategy = "round-robin"
	h, err := newHub(cfg, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !h.rotation[1].backend.Available() {
		t.Fatal("proxy-preferred server must stay available without a proxy")
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].server != "parallel" || calls[1].server != "exa" {
		t.Fatalf("proxy-preferred server must take part in rotation without a proxy: %+v", calls)
	}

	// 显式 requires_proxy: true 时恢复旧行为：无代理则跳过，代理出现后自动恢复。
	required := true
	cfgHard := testConfig("parallel")
	cfgHard.Servers = append(cfgHard.Servers, config.MCPHubServerConfig{Name: "exa", RequiresProxy: &required})
	cfgHard.Strategy = "round-robin"
	h, err = newHub(cfgHard, nil, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.rotation[1].backend.Available() {
		t.Fatal("hard proxy requirement must be unavailable without a proxy")
	}
	proxyOn := ""
	resolver := func() string { return proxyOn }
	h, err = newHub(cfgHard, resolver, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if h.rotation[1].backend.Available() {
		t.Fatal("hard proxy requirement should start unavailable")
	}
	proxyOn = "http://127.0.0.1:7897"
	if !h.rotation[1].backend.Available() {
		t.Fatal("hard proxy requirement should become available when the resolver reports a proxy")
	}
}

func TestHubFetchSkipsEngines(t *testing.T) {
	disabled := false
	cfg := config.MCPHubConfig{
		Servers:         []config.MCPHubServerConfig{{Name: "parallel", Enabled: &disabled}},
		RotationEngines: []string{"so360"},
	}
	eng := &fakeEngine{name: "so360", results: []core.SearchResult{{Title: "S", Url: "https://example.cn"}}}
	h, err := newHub(cfg, nil, &fakeCaller{}, map[string]core.SearchInf{"so360": eng})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Fetch(context.Background(), "https://example.com"); err == nil {
		t.Fatal("engine backends must not serve fetch")
	}
	if eng.calls != 0 {
		t.Fatalf("engine calls = %d", eng.calls)
	}
}

// ── B11：空结果（200 + 零结果）算失败，必须与其他失败同等待遇触发冷却 ────────

// TestMCPHubEmptyResultsCooldown 上游 200 + 零结果：第一次失败后 server 必须进入
// 冷却，第二次搜索不得再打上游（旧实现进失败清单但不冷却，语义不对称）。
func TestMCPHubEmptyResultsCooldown(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel": {Structured: map[string]any{"results": []any{}}},
	}}
	h, err := newHub(testConfig("parallel"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("空结果必须报告为失败")
	}
	if !h.rotation[0].cooled(false, time.Now()) {
		t.Fatal("空结果必须触发冷却（B11：与其他失败同等待遇）")
	}
	before := len(fake.snapshot())
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("冷却期内的第二次搜索也应失败")
	}
	if after := len(fake.snapshot()); after != before {
		t.Fatalf("冷却中的 server 不得再被调用: before=%d after=%d", before, after)
	}
}

// TestMCPHubFetchEmptyBodyCooldown 抓取路径同理：空正文触发冷却。
func TestMCPHubFetchEmptyBodyCooldown(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel/web_fetch": {Structured: map[string]any{"results": []any{
			map[string]any{"url": "https://example.com", "full_content": "   "},
		}}},
	}}
	h, err := newHub(testConfig("parallel"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Fetch(context.Background(), "https://example.com"); err == nil {
		t.Fatal("空正文必须报告为失败")
	}
	if !h.rotation[0].cooled(true, time.Now()) {
		t.Fatal("抓取空正文必须触发冷却")
	}
	before := len(fake.snapshot())
	if _, err := h.Fetch(context.Background(), "https://example.com"); err == nil {
		t.Fatal("冷却期内的第二次抓取也应失败")
	}
	if after := len(fake.snapshot()); after != before {
		t.Fatalf("冷却中的 server 不得再被抓取: before=%d after=%d", before, after)
	}
}

// TestShouldCooldownEmptyResultsSentinel 冷却判定走 ErrEmptyResults 哨兵：
// 包裹与否、文案如何改写都不影响判定；无哨兵的纯文本错误不因含「空」字误判。
func TestShouldCooldownEmptyResultsSentinel(t *testing.T) {
	if !shouldCooldown(fmt.Errorf("wrapped: %w", ErrEmptyResults)) {
		t.Fatal("包裹后的 ErrEmptyResults 仍应触发冷却")
	}
	if !shouldCooldown(emptyResultsError()) {
		t.Fatal("emptyResultsError 必须携带哨兵")
	}
	if shouldCooldown(errors.New("provider.mcphub.empty_results")) {
		t.Fatal("纯文本同名错误不应靠关键词触发冷却")
	}
}

// TestHubAllKeysCoolingSkipsUpstream 全部 key 冷却中时不再下发已知失效 key
// （B8 语义）：清掉 server 级冷却模拟「server 冷却已过、key 仍在 30min 冷却」
// 的窗口，此时 callWithKeys 应返回 NoKeyError 并级联下一个 server，而不是
// 拿着已知失效的 key 再打一次上游。
func TestHubAllKeysCoolingSkipsUpstream(t *testing.T) {
	cfg := testConfig("parallel", "exa")
	cfg.Servers[0].SKList = []string{"k1", "k2"}
	fake := &fakeCaller{
		keyErrs: map[string]error{"k1": errors.New("401 unauthorized"), "k2": errors.New("401 unauthorized")},
		results: map[string]toolResult{
			"exa": exaResult("Exa", "https://example.com/exa"),
		},
	}
	h, err := newHub(cfg, testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 第一次：两个 key 都因鉴权失败被标冷却（401 同时冷却 server 1s），级联到 exa 成功
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	// server 冷却（1s）先于 key 冷却（30min）过期：直接清零 server 冷却原子。
	h.rotation[0].searchCooldown.Store(0)
	before := len(fake.snapshot())
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	for _, c := range fake.snapshot()[before:] {
		if c.server == "parallel" {
			t.Fatalf("全部 key 冷却中的 server 不得再打上游（旧 Next() 会下发失效 key）: %+v", fake.snapshot()[before:])
		}
	}
}

type blockingCaller struct {
	mu    sync.Mutex
	calls int
}

func (b *blockingCaller) Call(ctx context.Context, _ *server, _ string, _ map[string]any, _ time.Duration, _ string) (toolResult, error) {
	b.mu.Lock()
	b.calls++
	b.mu.Unlock()
	<-ctx.Done()
	return toolResult{}, ctx.Err()
}

// TestHubFetchTotalTimeout 锁定 fetch_timeout_sec 的语义：它是一次 fetch 的总
// 预算，不是每个后端各给一份。旧实现按后端计时，三个候选串起来可把 10s 放大
// 到 30s 以上。
func TestHubFetchTotalTimeout(t *testing.T) {
	cfg := testConfig("parallel", "exa")
	cfg.FetchTimeoutSec = 1
	caller := &blockingCaller{}
	h, err := newHub(cfg, nil, caller, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, tr := trace.With(context.Background(), "cleanfetch")
	start := time.Now()
	if _, err := h.Fetch(ctx, "https://example.com"); err == nil {
		t.Fatal("expected the fetch to hit its budget")
	}
	elapsed := time.Since(start)
	if elapsed > 1500*time.Millisecond {
		t.Fatalf("hub fetch exceeded its 1s budget: %v", elapsed)
	}
	if caller.calls != 1 {
		t.Fatalf("budget must stop the chain after the first backend, calls=%d", caller.calls)
	}
	if got := tr.Snapshot(10); !strings.Contains(got, "mcphub:mcp_hub_parallel(") {
		t.Fatalf("backend span missing: %q", got)
	}
}

func TestFetchFanout(t *testing.T) {
	for _, tc := range []struct {
		n, want int
	}{
		{0, 0}, {1, 1}, {2, 1}, {3, 2}, {4, 2}, {5, 3},
	} {
		if got := fetchFanout(tc.n); got != tc.want {
			t.Fatalf("fetchFanout(%d) = %d, want %d", tc.n, got, tc.want)
		}
	}
}

type fanoutCaller struct {
	mu    sync.Mutex
	calls []string
}

func (f *fanoutCaller) Call(ctx context.Context, s *server, _ string, _ map[string]any, _ time.Duration, _ string) (toolResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, s.name)
	f.mu.Unlock()
	switch s.name {
	case "parallel":
		<-ctx.Done()
		return toolResult{}, ctx.Err()
	case "exa":
		time.Sleep(20 * time.Millisecond)
		return exaResult("E", "https://example.com/e"), nil
	case "firecrawl":
		time.Sleep(20 * time.Millisecond)
		return toolResult{Structured: map[string]any{"markdown": "body"}}, nil
	default:
		return toolResult{}, errors.New("fan-out should not reach this backend")
	}
}

// TestHubFetchFansOutHalfTheProviders 三个候选扇出两路：parallel 卡住时 exa
// 并发启动并先返回，firecrawl 不必再发；旧串行实现会等 parallel 吃满预算。
func TestHubFetchFansOutHalfTheProviders(t *testing.T) {
	caller := &fanoutCaller{}
	h, err := newHub(testConfig("parallel", "exa", "firecrawl"), testProxy, caller, nil)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	text, err := h.Fetch(context.Background(), "https://example.com")
	elapsed := time.Since(started)
	if err != nil || text == "" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("slow primary held the fetch for %v", elapsed)
	}
	caller.mu.Lock()
	defer caller.mu.Unlock()
	if len(caller.calls) != 2 {
		t.Fatalf("calls = %+v, want parallel+exa only", caller.calls)
	}
	seen := map[string]bool{}
	for _, name := range caller.calls {
		seen[name] = true
	}
	if !seen["parallel"] || !seen["exa"] || seen["firecrawl"] {
		t.Fatalf("calls = %+v, want parallel+exa only", caller.calls)
	}
}

// TestHubFetchFanoutUsesConfiguredProviders 冷却中的供应商会减少候选，但不应
// 把扇出宽度降回串行：3 家配置里 exa 冷却时，parallel 与 firecrawl 仍应并发。
func TestHubFetchFanoutUsesConfiguredProviders(t *testing.T) {
	caller := &fanoutCaller{}
	h, err := newHub(testConfig("parallel", "exa", "firecrawl"), testProxy, caller, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.rotation[1].markCooldown(true, time.Minute)

	started := time.Now()
	text, err := h.Fetch(context.Background(), "https://example.com")
	if err != nil || text == "" {
		t.Fatalf("text=%q err=%v", text, err)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("slow primary held the fetch for %v after a cooldown shrank the candidate list", elapsed)
	}
	caller.mu.Lock()
	defer caller.mu.Unlock()
	seen := map[string]bool{}
	for _, name := range caller.calls {
		seen[name] = true
	}
	if !seen["parallel"] || !seen["firecrawl"] || seen["exa"] {
		t.Fatalf("calls = %+v, want parallel+firecrawl only", caller.calls)
	}
}

func anysearchToolResult() toolResult {
	return toolResult{Text: "### AnySearch\n- **URL**: https://example.com/any\n\nbody"}
}

// TestHubQuotaErrorRotatesKey 402 配额耗尽应换同 server 的下一个 Key，而不是直接级联。
func TestHubQuotaErrorRotatesKey(t *testing.T) {
	cfg := config.MCPHubConfig{
		CooldownSec: 1,
		Servers: []config.MCPHubServerConfig{{
			Name:   "anysearch",
			SKList: []string{"k1", "k2"},
		}},
	}
	fake := &fakeCaller{
		keyErrs: map[string]error{"k1": errors.New("402 payment required: quota exhausted")},
		results: map[string]toolResult{"anysearch/search": anysearchToolResult()},
	}
	h, err := newHub(cfg, testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 2 || calls[0].key != "k1" || calls[1].key != "k2" {
		t.Fatalf("quota error should rotate k1 -> k2, calls = %+v", calls)
	}
}

// TestHubQuotaErrorCoolsServer 全部 Key 配额耗尽后，server 进入冷却，后续请求不再打上游。
func TestHubQuotaErrorCoolsServer(t *testing.T) {
	fake := &fakeCaller{errs: map[string]error{
		"anysearch/search": errors.New("402 payment required: quota exhausted"),
	}}
	h, err := newHub(testConfig("anysearch"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected quota failure")
	}
	before := len(fake.snapshot())
	if _, err := h.SearchRaw("q"); err == nil {
		t.Fatal("expected cooled failure")
	}
	if after := len(fake.snapshot()); after != before {
		t.Fatalf("quota-cooled server should not be called again: before=%d after=%d", before, after)
	}
}

func TestFirecrawlTBS(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	if got := firecrawlTBS(90, now); got != "cdr:1,cd_min:9/19/2026,cd_max:12/18/2026" {
		t.Fatalf("firecrawlTBS(90) = %q", got)
	}
	if got := firecrawlTBS(1, now); got != "cdr:1,cd_min:12/17/2026,cd_max:12/18/2026" {
		t.Fatalf("firecrawlTBS(1) = %q", got)
	}
	if got := firecrawlTBS(0, now); got != "" {
		t.Fatalf("unlimited lookback must omit tbs, got %q", got)
	}
}

func firecrawlToolResult(url string) toolResult {
	return toolResult{Structured: map[string]any{"success": true, "data": map[string]any{
		"web": []any{map[string]any{"url": url, "title": "F", "description": "body"}},
	}}}
}

func TestHubFirecrawlTimeRangeArgs(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"firecrawl": firecrawlToolResult("https://example.com/f"),
	}}
	h, err := newHub(testConfig("firecrawl"), testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.SearchRawWithTimeRange("q", 90)
	if err != nil || len(got) != 1 || got[0].Engine != "firecrawl_mcp" {
		t.Fatalf("results=%+v err=%v", got, err)
	}
	call := fake.snapshot()[0]
	tbs, _ := call.args["tbs"].(string)
	if !strings.HasPrefix(tbs, "cdr:1,cd_min:") || !strings.Contains(tbs, ",cd_max:") || strings.Count(tbs, ",") != 2 {
		t.Fatalf("firecrawl time search must inject custom tbs range, args=%v", call.args)
	}
	if !h.TimeRangeAppliedFor("firecrawl_mcp", 90) {
		t.Fatal("firecrawl results should report the time filter as applied")
	}

	// Ordinary searches and explicit unlimited lookback must not send tbs.
	if _, err := h.SearchRaw("q"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.SearchRawWithTimeRange("q", 0); err != nil {
		t.Fatal(err)
	}
	calls := fake.snapshot()
	if len(calls) != 3 {
		t.Fatalf("calls = %+v", calls)
	}
	for i := 1; i < 3; i++ {
		if _, ok := calls[i].args["tbs"]; ok {
			t.Fatalf("call %d should not carry tbs: %v", i, calls[i].args)
		}
	}
}

func TestHubNonTimeBackendIgnoresTimeRange(t *testing.T) {
	fake := &fakeCaller{results: map[string]toolResult{
		"parallel": parallelToolResult("https://example.com/p", "P"),
	}}
	cfg := testConfig("parallel", "firecrawl")
	cfg.Strategy = "round-robin"
	h, err := newHub(cfg, testProxy, fake, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.SearchRawWithTimeRange("q", 30)
	if err != nil || len(got) != 1 || got[0].Engine != "parallel_mcp" {
		t.Fatalf("results=%+v err=%v", got, err)
	}
	if _, ok := fake.snapshot()[0].args["tbs"]; ok {
		t.Fatal("parallel MCP has no time field and must not receive guessed args")
	}
	if h.TimeRangeAppliedFor("parallel_mcp", 30) {
		t.Fatal("parallel results must report time filter as not applied")
	}
	if !h.TimeRangeAppliedFor("firecrawl_mcp", 30) {
		t.Fatal("firecrawl backend is capable when configured")
	}
	if h.TimeRangeAppliedFor("parallel_mcp", 0) || h.TimeRangeAppliedFor("unknown", 30) {
		t.Fatal("unlimited/unmatched engines must not report applied")
	}
}

type timeRangeEngine struct {
	fakeEngine
	lookbackSeen int
	timeCalls    int
}

func (f *timeRangeEngine) SearchRawWithTimeRange(_ string, lookbackDays int) ([]core.SearchResult, error) {
	f.timeCalls++
	f.lookbackSeen = lookbackDays
	return f.results, f.err
}

func TestHubEngineRotationTimeRangeAndLabelMapping(t *testing.T) {
	eng := &timeRangeEngine{fakeEngine: fakeEngine{
		name:    "baidu",
		results: []core.SearchResult{{Title: "B", Url: "https://example.cn", Engine: "baidu"}},
	}}
	cfg := config.MCPHubConfig{RotationEngines: []string{"baidu_web"}}
	h, err := newHub(cfg, nil, &fakeCaller{}, map[string]core.SearchInf{"baidu_web": eng})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.SearchRawWithTimeRange("q", 7)
	if err != nil || len(got) != 1 || got[0].Engine != "baidu" {
		t.Fatalf("results=%+v err=%v", got, err)
	}
	if eng.timeCalls != 1 || eng.lookbackSeen != 7 {
		t.Fatalf("engine time calls=%d lookback=%d, want 1/7", eng.timeCalls, eng.lookbackSeen)
	}
	if !h.TimeRangeAppliedFor("baidu", 7) {
		t.Fatal("engine result label must map back to rotation backend")
	}
}
