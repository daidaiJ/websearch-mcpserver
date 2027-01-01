// Package mcphub 零 Key 托管 MCP 级联 hub。
//
// 按配置顺序轮转 Parallel / AnySearch / Exa / Firecrawl 等托管 MCP server：
// 单次请求命中一个后端，失败进入冷却并级联到下一个。可把本地网页引擎
// （baidu_web / so360 / …）加入同一轮转池分摊匿名限流；全部轮转后端失败后
// 再走 fallback_engines，最后由 smartsearch 统一回退 Bing。
// cleanfetch 可通过 mcp_hub.fetch_mode 复用同一批 MCP server。
package mcphub

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"time"

	"websearch/pkg/admission"
	"websearch/pkg/config"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
	"websearch/pkg/proxy"
	"websearch/pkg/search/core"
	"websearch/pkg/search/provider"
	"websearch/pkg/telemetry"
	"websearch/pkg/trace"
)

// preset 托管 server 的端点、工具与鉴权约定（内置或注册的自定义上游）。
type preset struct {
	url          string
	searchTool   string
	fetchTool    string
	resultEngine string // SearchResult.Engine 标签，用于按后端判断时间过滤是否应用
	authHeader   string
	authPrefix   string
	proxy        ProxyMode
	// statelessToolCall 为 true 时，免 Key 调用直接 POST tools/call 跳过握手，
	// 上游要求会话时回退 go-sdk；仅对实测支持无状态调用的上游开启。
	statelessToolCall bool
	searchArgs        func(query string, max int) map[string]any
	// searchTimeArgs 非空表示该上游支持请求级时间过滤；lookbackDays=0 表示不限。
	// 当前内置仅 Firecrawl 的 firecrawl_search 暴露 tbs 日期区间，其余三家 MCP 工具
	// schema 没有时间字段，不能靠猜参数强行发送。
	searchTimeArgs func(query string, max, lookbackDays int) map[string]any
	fetchArgs      func(rawURL string) map[string]any
	parseSearch    func(res ToolResult, max int) ([]core.SearchResult, error)
	parseFetch     func(res ToolResult) (string, error)
}

var builtinPresets = map[string]preset{
	"parallel": {
		url:               "https://search.parallel.ai/mcp",
		searchTool:        "web_search",
		fetchTool:         "web_fetch",
		resultEngine:      "parallel_mcp",
		authHeader:        "Authorization",
		authPrefix:        "Bearer ",
		statelessToolCall: true,
		searchArgs: func(query string, _ int) map[string]any {
			return map[string]any{"objective": query, "search_queries": []string{query}}
		},
		fetchArgs: func(rawURL string) map[string]any {
			return map[string]any{"urls": []string{rawURL}, "full_content": true}
		},
		parseSearch: parseParallelSearch,
		parseFetch:  parseParallelFetch,
	},
	"exa": {
		url:          "https://mcp.exa.ai/mcp",
		searchTool:   "web_search_exa",
		fetchTool:    "web_fetch_exa",
		resultEngine: "exa_mcp",
		authHeader:   "x-api-key",
		proxy:        ProxyPrefer,
		searchArgs: func(query string, max int) map[string]any {
			return map[string]any{"query": query, "numResults": max}
		},
		fetchArgs: func(rawURL string) map[string]any {
			return map[string]any{"urls": []string{rawURL}}
		},
		parseSearch: func(res ToolResult, max int) ([]core.SearchResult, error) {
			return parseExaSearch(res.Text, max)
		},
		parseFetch: func(res ToolResult) (string, error) {
			return parseExaFetch(res.Text)
		},
	},
	"anysearch": {
		url:          "https://api.anysearch.com/mcp",
		searchTool:   "search",
		fetchTool:    "extract",
		resultEngine: "anysearch_mcp",
		authHeader:   "Authorization",
		authPrefix:   "Bearer ",
		searchArgs: func(query string, max int) map[string]any {
			if max <= 0 || max > 10 {
				max = 10
			}
			return map[string]any{"query": query, "max_results": max}
		},
		fetchArgs: func(rawURL string) map[string]any {
			return map[string]any{"url": rawURL}
		},
		parseSearch: func(res ToolResult, max int) ([]core.SearchResult, error) {
			return parseAnysearchSearch(res.Text, max)
		},
		parseFetch: parseAnysearchFetch,
	},
	"firecrawl": {
		url:          "https://mcp.firecrawl.dev/v2/mcp",
		searchTool:   "firecrawl_search",
		fetchTool:    "firecrawl_scrape",
		resultEngine: "firecrawl_mcp",
		authHeader:   "Authorization",
		authPrefix:   "Bearer ",
		proxy:        ProxyPrefer,
		searchArgs: func(query string, max int) map[string]any {
			return map[string]any{"query": query, "limit": max}
		},
		searchTimeArgs: func(query string, max, lookbackDays int) map[string]any {
			args := map[string]any{"query": query, "limit": max}
			if tbs := firecrawlTBS(lookbackDays, time.Now()); tbs != "" {
				args["tbs"] = tbs
			}
			return args
		},
		fetchArgs: func(rawURL string) map[string]any {
			return map[string]any{"url": rawURL, "formats": []string{"markdown"}}
		},
		parseSearch: parseFirecrawlSearch,
		parseFetch:  parseFirecrawlFetch,
	},
}

// firecrawlTBS converts a lookback window to Firecrawl's Google-style custom
// date range (cdr:1,cd_min:M/D/YYYY,cd_max:M/D/YYYY). qdr:* buckets only cover
// hour/day/week/month/year, so custom ranges keep time_range months exact.
func firecrawlTBS(lookbackDays int, now time.Time) string {
	if lookbackDays <= 0 {
		return ""
	}
	from := now.AddDate(0, 0, -lookbackDays)
	return "cdr:1,cd_min:" + from.Format("1/2/2006") + ",cd_max:" + now.Format("1/2/2006")
}

// KnownServer reports whether name is a built-in preset or a registered upstream.
func KnownServer(name string) bool {
	_, ok := lookupPreset(name)
	return ok
}

// backend 轮转池中的搜索/抓取后端。engineBackend 只支持搜索。
type backend interface {
	Name() string
	ResultEngineName() string
	// MatchesResultEngine reports whether results tagged with resultEngine came from this backend.
	MatchesResultEngine(resultEngine string) bool
	Search(ctx context.Context, query string, max int) ([]core.SearchResult, error)
	SearchWithTimeRange(ctx context.Context, query string, max, lookbackDays int) ([]core.SearchResult, error)
	SupportsTimeRange() bool
	Fetch(ctx context.Context, rawURL string, maxChars int) (string, error)
	SupportsFetch() bool
	Available() bool
}

type server struct {
	name       string
	url        string
	searchTool string
	fetchTool  string
	authHeader string
	authPrefix string
	keys       *provider.KeyPool
	// preset 是构造时冻结的端点/参数/解析描述：注销自定义上游不会影响
	// 已创建的 Hub，并发注册也不会在请求路径上读到半更新状态。
	preset preset

	caller       toolCaller
	timeout      time.Duration
	fetchTimeout time.Duration

	proxy         ProxyMode
	proxyResolver proxy.ProxyResolver
}

func (s *server) Name() string             { return "mcp_hub_" + s.name }
func (s *server) ResultEngineName() string { return s.preset.resultEngine }
func (s *server) MatchesResultEngine(resultEngine string) bool {
	return resultEngine != "" && resultEngine == s.preset.resultEngine
}
func (s *server) SupportsFetch() bool { return s.fetchTool != "" }
func (s *server) SupportsTimeRange() bool {
	return s.preset.searchTimeArgs != nil
}

// Available 只在硬性要求代理（ProxyRequire）且当前解析不到代理时为 false；
// 代理稍后才可用时，下一次请求即可自动恢复，无需重启。
func (s *server) Available() bool {
	if s.proxy != ProxyRequire {
		return true
	}
	return s.proxyResolver != nil && s.proxyResolver() != ""
}

func (s *server) Search(ctx context.Context, query string, max int) ([]core.SearchResult, error) {
	return s.searchWithArgs(ctx, query, max, s.searchArgs(query, max))
}

func (s *server) SearchWithTimeRange(ctx context.Context, query string, max, lookbackDays int) ([]core.SearchResult, error) {
	p := s.preset
	args := p.searchArgs(query, max)
	if lookbackDays > 0 && p.searchTimeArgs != nil {
		args = p.searchTimeArgs(query, max, lookbackDays)
	}
	return s.searchWithArgs(ctx, query, max, args)
}

func (s *server) searchWithArgs(ctx context.Context, query string, max int, args map[string]any) ([]core.SearchResult, error) {
	res, err := s.callWithKeys(ctx, s.searchTool, args, s.timeout)
	if err != nil {
		return nil, err
	}
	results, err := s.preset.parseSearch(res, max)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.name, err)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("%s: %w", s.name, emptyResultsError())
	}
	if max > 0 && len(results) > max {
		results = results[:max]
	}
	for i := range results {
		if results[i].Engine == "" {
			results[i].Engine = s.preset.resultEngine
		}
	}
	return results, nil
}

func (s *server) Fetch(ctx context.Context, rawURL string, maxChars int) (string, error) {
	res, err := s.callWithKeys(ctx, s.fetchTool, s.fetchArgs(rawURL), s.fetchTimeout)
	if err != nil {
		return "", err
	}
	text, err := s.preset.parseFetch(res)
	if err != nil {
		return "", fmt.Errorf("%s: %w", s.name, err)
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%s: %w", s.name, emptyFetchError())
	}
	if maxChars > 0 {
		runes := []rune(text)
		if len(runes) > maxChars {
			text = string(runes[:maxChars]) + i18n.T("provider.mcphub.fetch_truncated", "Chars", len(runes))
		}
	}
	return text, nil
}

// emptyResultsError 本地化的空结果错误，包裹 ErrEmptyResults 哨兵供 shouldCooldown 判定。
func emptyResultsError() error {
	return fmt.Errorf("%w: %s", ErrEmptyResults, i18n.T("provider.mcphub.empty_results"))
}

// emptyFetchError 同 emptyResultsError，抓取路径的文案。
func emptyFetchError() error {
	return fmt.Errorf("%w: %s", ErrEmptyResults, i18n.T("provider.mcphub.fetch_empty"))
}

// callWithKeys 单 server 内按 Key 重试：鉴权/配额/限流失败按类冷却该 Key 后换下一把，
// 全部 Key 不可用才返回错误交由 hub 冷却 server；传输/内容错误与 Key 无关，直接上交。
func (s *server) callWithKeys(ctx context.Context, tool string, args map[string]any, timeout time.Duration) (toolResult, error) {
	if s.keys == nil {
		return s.caller.Call(ctx, s, tool, args, timeout, "")
	}
	var lastErr error
	for range s.keys.Len() {
		if err := ctx.Err(); err != nil {
			return toolResult{}, err
		}
		key, ok := s.keys.NextUsable()
		if !ok {
			// 全部 Key 冷却中：不再向已失效的 Key 打上游（B8 语义），立即放弃本 server。
			if lastErr == nil {
				lastErr = s.keys.NoKeyError(s.name)
			}
			return toolResult{}, lastErr
		}
		res, err := s.caller.Call(ctx, s, tool, args, timeout, key)
		if err == nil {
			return res, nil
		}
		if admission.IsDiagnostic(ctx) {
			return toolResult{}, err
		}
		kind, retryAfter := classifyCallError(err)
		switch kind {
		case provider.KeyErrorAuth:
			s.keys.MarkInvalidFor(key, provider.KeyAuthCooldown)
		case provider.KeyErrorQuota:
			s.keys.MarkInvalidFor(key, provider.KeyQuotaCooldown)
		case provider.KeyErrorRateLimit:
			s.keys.MarkInvalidFor(key, provider.RetryAfterCooldown(retryAfter, provider.KeyRateLimitCooldown))
		default:
			return toolResult{}, err
		}
		lastErr = err
		if s.keys.Available() == 0 {
			return toolResult{}, lastErr
		}
		log.InfoT("log.search.provider.mcphub.mcp_hub_current_key_auth_failed", "name", s.name)
	}
	return toolResult{}, lastErr
}

func (s *server) searchArgs(query string, max int) map[string]any {
	return s.preset.searchArgs(query, max)
}

func (s *server) fetchArgs(rawURL string) map[string]any {
	return s.preset.fetchArgs(rawURL)
}

// engineBackend 把本地网页引擎接入同一轮转池，用于分摊 MCP 匿名限流。
type engineBackend struct {
	name   string
	engine core.SearchInf
}

func (e *engineBackend) Name() string             { return e.name }
func (e *engineBackend) ResultEngineName() string { return e.engine.Name() }
func (e *engineBackend) MatchesResultEngine(resultEngine string) bool {
	if resultEngine == "" {
		return false
	}
	return resultEngine == e.name || resultEngine == e.engine.Name()
}
func (e *engineBackend) SupportsFetch() bool { return false }
func (e *engineBackend) Available() bool     { return true }
func (e *engineBackend) SupportsTimeRange() bool {
	if _, ok := e.engine.(core.ContextTimeRanger); ok {
		return true
	}
	_, ok := e.engine.(core.SearchTimeRanger)
	return ok
}

func (e *engineBackend) Search(ctx context.Context, query string, max int) ([]core.SearchResult, error) {
	var results []core.SearchResult
	var err error
	if cs, ok := e.engine.(core.ContextSearcher); ok {
		results, err = cs.SearchRawContext(ctx, query)
	} else {
		results, err = e.engine.SearchRaw(query)
	}
	return e.finish(results, err, max)
}

func (e *engineBackend) SearchWithTimeRange(ctx context.Context, query string, max, lookbackDays int) ([]core.SearchResult, error) {
	if lookbackDays <= 0 || !e.SupportsTimeRange() {
		return e.Search(ctx, query, max)
	}
	var results []core.SearchResult
	var err error
	if tr, ok := e.engine.(core.ContextTimeRanger); ok {
		results, err = tr.SearchRawWithTimeRangeContext(ctx, query, lookbackDays)
	} else if tr, ok := e.engine.(core.SearchTimeRanger); ok {
		results, err = tr.SearchRawWithTimeRange(query, lookbackDays)
	}
	return e.finish(results, err, max)
}

func (e *engineBackend) finish(results []core.SearchResult, err error, max int) ([]core.SearchResult, error) {
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.name, err)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("%s: %w", e.name, emptyResultsError())
	}
	if max > 0 && len(results) > max {
		results = results[:max]
	}
	for i := range results {
		if results[i].Engine == "" {
			results[i].Engine = e.name
		}
	}
	return results, nil
}

func (e *engineBackend) Fetch(context.Context, string, int) (string, error) {
	return "", fmt.Errorf("%s: %s", e.name, i18n.T("provider.mcphub.fetch_unsupported"))
}

type backendState struct {
	backend        backend
	searchCooldown atomic.Int64
	fetchCooldown  atomic.Int64
}

func (s *backendState) cooled(fetch bool, now time.Time) bool {
	until := s.searchCooldown.Load()
	if fetch {
		until = s.fetchCooldown.Load()
	}
	return until > now.UnixNano()
}

func (s *backendState) cooldownUntil(fetch bool) time.Time {
	if fetch {
		return time.Unix(0, s.fetchCooldown.Load())
	}
	return time.Unix(0, s.searchCooldown.Load())
}

func (s *backendState) markCooldown(fetch bool, d time.Duration) {
	until := time.Now().Add(d).UnixNano()
	target := &s.searchCooldown
	if fetch {
		target = &s.fetchCooldown
	}
	for {
		cur := target.Load()
		if cur >= until || target.CompareAndSwap(cur, until) {
			return
		}
	}
}

func (s *backendState) clearCooldown(fetch bool) {
	if fetch {
		s.fetchCooldown.Store(0)
	} else {
		s.searchCooldown.Store(0)
	}
}

// Hub 实现 core.SearchInf；Fetch 供 cleanfetch 增强路径使用。
type Hub struct {
	rotation []*backendState
	fallback []*backendState
	strategy string

	timeout      time.Duration
	fetchTimeout time.Duration
	fetchFanout  int
	cooldown     time.Duration
	maxResults   int
	maxFetch     int

	searchIdx atomic.Uint64
	fetchIdx  atomic.Uint64
}

// New 创建级联 hub。engines 为可加入轮转/降级的本地网页引擎；
// resolver 为 nil 时直连（不会读取环境变量代理）。fetch-only 场景可传 nil engines。
func New(cfg config.MCPHubConfig, resolver proxy.ProxyResolver, engines map[string]core.SearchInf) (*Hub, error) {
	return newHub(cfg, resolver, nil, engines)
}

func newHub(cfg config.MCPHubConfig, resolver proxy.ProxyResolver, caller toolCaller, engines map[string]core.SearchInf) (*Hub, error) {
	cfg.NormalizeMCPHub()
	if !cfg.IsEnabled() {
		return nil, errors.New(i18n.T("provider.mcphub.disabled"))
	}
	directBase := proxy.NewUpstreamTransport(nil)
	proxyBase := proxy.NewUpstreamTransport(resolver)
	h := &Hub{
		strategy:     cfg.GetStrategy(),
		timeout:      cfg.GetTimeout(),
		fetchTimeout: cfg.GetFetchTimeout(),
		fetchFanout:  cfg.GetFetchFanout(),
		cooldown:     cfg.GetCooldown(),
		maxResults:   cfg.MaxResults,
		maxFetch:     cfg.MaxFetchChars,
	}
	seen := map[string]bool{}
	for _, sc := range cfg.GetServers() {
		if !sc.IsEnabled() {
			continue
		}
		s, err := buildServer(sc)
		if err != nil {
			return nil, err
		}
		if seen[s.name] {
			log.InfoT("log.search.provider.mcphub.mcp_hub_server_configured_more_than", "name", s.name)
			continue
		}
		if caller != nil {
			s.caller = caller
		} else if s.proxy == ProxyDirect {
			s.caller = &mcpCaller{base: directBase}
		} else {
			// ProxyPrefer / ProxyRequire 都走动态代理 transport：
			// 解析到代理就用代理，解析不到就直连（ProxyRequire 由 Available 先挡住）。
			s.caller = &mcpCaller{base: proxyBase}
		}
		s.proxyResolver = resolver
		s.timeout = h.timeout
		s.fetchTimeout = h.fetchTimeout
		if s.proxy == ProxyRequire && !s.Available() {
			log.InfoT("log.search.provider.mcphub.mcp_hub_marked_proxy_required_but", "name", s.name)
		}
		h.rotation = append(h.rotation, &backendState{backend: s})
		seen[s.name] = true
	}
	if engines != nil {
		h.rotation = append(h.rotation, buildEngineStates(cfg.GetRotationEngines(), engines, seen)...)
		h.fallback = buildEngineStates(cfg.GetFallbackEngines(), engines, seen)
	}
	if len(h.rotation) == 0 && len(h.fallback) == 0 {
		return nil, errors.New(i18n.T("provider.mcphub.no_backends"))
	}
	return h, nil
}

func buildEngineStates(names []string, engines map[string]core.SearchInf, seen map[string]bool) []*backendState {
	out := make([]*backendState, 0, len(names))
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		eng, ok := engines[name]
		if !ok || eng == nil || isNilSearchInf(eng) {
			log.InfoT("log.search.provider.mcphub.mcp_hub_engine_unavailable_not_enabled", "name", name)
			continue
		}
		seen[name] = true
		out = append(out, &backendState{backend: &engineBackend{name: name, engine: eng}})
	}
	return out
}

// isNilSearchInf 识别接口内的 typed-nil（如未启用的 *EngineSearchAdapter）。
func isNilSearchInf(eng core.SearchInf) bool {
	v := reflect.ValueOf(eng)
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

func buildServer(sc config.MCPHubServerConfig) (*server, error) {
	p, ok := lookupPreset(sc.Name)
	if !ok {
		return nil, errors.New(i18n.T("provider.mcphub.unknown_server", "Name", sc.Name))
	}
	s := &server{
		name:       strings.ToLower(strings.TrimSpace(sc.Name)),
		url:        p.url,
		searchTool: p.searchTool,
		fetchTool:  p.fetchTool,
		authHeader: p.authHeader,
		authPrefix: p.authPrefix,
		proxy:      p.proxy,
		preset:     p,
	}
	// requires_proxy 是显式覆盖：true = 硬性要求代理（无代理则跳过），false = 强制直连。
	if sc.RequiresProxy != nil {
		if *sc.RequiresProxy {
			s.proxy = ProxyRequire
		} else {
			s.proxy = ProxyDirect
		}
	}
	if strings.TrimSpace(s.url) == "" {
		return nil, errors.New(i18n.T("provider.mcphub.server_missing_url", "Name", sc.Name))
	}
	u, err := url.Parse(s.url)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New(i18n.T("provider.mcphub.server_bad_url", "Name", sc.Name, "URL", s.url))
	}
	if s.searchTool == "" {
		return nil, errors.New(i18n.T("provider.mcphub.server_missing_tool", "Name", sc.Name))
	}
	if keys := sc.EffectiveKeys(); len(keys) > 0 {
		pool, err := provider.NewKeyPool(keys)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("provider.mcphub.server_bad_keys", "Name", sc.Name), err)
		}
		s.keys = pool
	}
	return s, nil
}

func (h *Hub) Name() string { return "mcphub" }

// RotationNames 返回主轮转池顺序，供启动日志使用。
func (h *Hub) RotationNames() []string {
	out := make([]string, 0, len(h.rotation))
	for _, st := range h.rotation {
		out = append(out, st.backend.Name())
	}
	return out
}

// FallbackNames 返回轮转池全部失败后的降级顺序。
func (h *Hub) FallbackNames() []string {
	out := make([]string, 0, len(h.fallback))
	for _, st := range h.fallback {
		out = append(out, st.backend.Name())
	}
	return out
}

func (h *Hub) Search(query string) (string, error) {
	results, err := h.SearchRaw(query)
	if err != nil {
		return "", err
	}
	return h.MergeContent(query, results)
}

func (h *Hub) SearchRaw(query string) ([]core.SearchResult, error) {
	return h.SearchRawContext(context.Background(), query)
}

// SearchRawContext 实现 core.ContextSearcher：ctx 贯穿轮转、降级与冷却。
func (h *Hub) SearchRawContext(ctx context.Context, query string) ([]core.SearchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return h.searchRawContext(ctx, query, false, 0)
}

// SearchRawWithTimeRange 实现 core.SearchTimeRanger。
func (h *Hub) SearchRawWithTimeRange(query string, lookbackDays int) ([]core.SearchResult, error) {
	return h.SearchRawWithTimeRangeContext(context.Background(), query, lookbackDays)
}

// SearchRawWithTimeRangeContext 实现 core.ContextTimeRanger：把 lookbackDays
// 透传给支持时间过滤的后端（当前托管 MCP 仅 Firecrawl 的 tbs；本地引擎按其
// 可选接口）；其余后端忽略过滤并按普通搜索参与级联。
func (h *Hub) SearchRawWithTimeRangeContext(ctx context.Context, query string, lookbackDays int) ([]core.SearchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if lookbackDays <= 0 {
		return h.SearchRawContext(ctx, query)
	}
	return h.searchRawContext(ctx, query, true, lookbackDays)
}

// TimeRangeAppliedFor 实现 core.TimeRangeResultReporter：按本次结果的 Engine
// 标签判断实际命中的后端是否支持时间过滤，供工具层决定是否显示未应用提示。
func (h *Hub) TimeRangeAppliedFor(resultEngine string, lookbackDays int) bool {
	if lookbackDays <= 0 || resultEngine == "" {
		return false
	}
	for _, states := range [][]*backendState{h.rotation, h.fallback} {
		for _, st := range states {
			if st.backend.MatchesResultEngine(resultEngine) {
				return st.backend.SupportsTimeRange()
			}
		}
	}
	return false
}

func (h *Hub) searchRawContext(ctx context.Context, query string, withTimeRange bool, lookbackDays int) ([]core.SearchResult, error) {
	start := h.startIndex(false)
	var errs []string
	if results, ok := h.trySearch(ctx, h.rotation, start, query, withTimeRange, lookbackDays, &errs); ok {
		return results, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(h.fallback) > 0 {
		if results, ok := h.trySearch(ctx, h.fallback, start, query, withTimeRange, lookbackDays, &errs); ok {
			return results, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(errs) == 0 {
		errs = append(errs, i18n.T("provider.mcphub.no_backend_available"))
	}
	return nil, errors.New(i18n.T("provider.mcphub.all_search_failed", "Errors", strings.Join(errs, "; ")))
}

func (h *Hub) trySearch(ctx context.Context, states []*backendState, start int, query string, withTimeRange bool, lookbackDays int, errs *[]string) ([]core.SearchResult, bool) {
	candidates, err := h.candidates(states, false, start)
	if err != nil {
		*errs = append(*errs, err.Error())
		return nil, false
	}
	for _, st := range candidates {
		if ctx.Err() != nil {
			return nil, false
		}
		started := time.Now()
		var results []core.SearchResult
		var err error
		if withTimeRange {
			results, err = st.backend.SearchWithTimeRange(ctx, query, h.maxResults, lookbackDays)
		} else {
			results, err = st.backend.Search(ctx, query, h.maxResults)
		}
		if err == nil && len(results) > 0 {
			st.clearCooldown(false)
			telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "provider", Provider: st.backend.Name(),
				Query: query, Success: true, Duration: time.Since(started), ResultCount: len(results)})
			return results, true
		}
		if err == nil {
			err = emptyResultsError()
		}
		if ctx.Err() != nil {
			return nil, false
		}
		h.handleFailure(st, false, err)
		telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "provider", Provider: st.backend.Name(),
			Query: query, Success: false, Duration: time.Since(started), Error: err})
		*errs = append(*errs, fmt.Sprintf("%s: %v", st.backend.Name(), err))
	}
	return nil, false
}

// DiagnosticSearch calls exactly one configured backend, without rotation,
// fallback, cooldown changes, or operational telemetry.
func (h *Hub) DiagnosticSearch(ctx context.Context, name, query string) ([]core.SearchResult, error) {
	for _, st := range h.rotation {
		if st.backend.Name() == "mcp_hub_"+name && st.backend.Available() {
			return st.backend.Search(ctx, query, min(h.maxResults, 5))
		}
	}
	return nil, errors.New(i18n.T("provider.mcphub.no_backends"))
}

// DiagnosticFetch performs one fetch tool call on the first available backend.
func (h *Hub) DiagnosticFetch(ctx context.Context, rawURL string) (string, string, error) {
	states, err := h.candidates(h.rotation, true, 0)
	if err != nil {
		return "", "", err
	}
	st := states[0]
	body, err := st.backend.Fetch(ctx, rawURL, h.maxFetch)
	return body, st.backend.Name(), err
}

// fetchFanout is how many fetch candidates run at once: half the configured
// provider count, rounded up. Serial cascade let one slow provider hold the
// whole URL budget while faster providers waited for a turn; three or four
// providers now race two at a time, and a free slot is refilled as soon as an
// attempt fails. The width uses the configured count, not the currently
// available candidates: one provider in cooldown must not collapse the
// remaining providers back to serial.
func fetchFanout(n int) int {
	if n <= 1 {
		return n
	}
	return (n + 1) / 2
}

// fetchProviderCount counts configured MCP servers that support fetching.
// Local engine backends share the rotation for search but cannot fetch.
func (h *Hub) fetchProviderCount() int {
	n := 0
	for _, st := range h.rotation {
		if st.backend.SupportsFetch() {
			n++
		}
	}
	return n
}

// Fetch 通过托管 MCP 抓取网页正文；本地引擎不参与抓取。
// The fan-out stays inside the single admission slot held by the caller, so a
// request issues at most fetchFanout(len(candidates)) upstream calls at once
// and cannot bypass the outbound gate.
func (h *Hub) Fetch(ctx context.Context, rawURL string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// fetchTimeout bounds one fetch, not one backend attempt: the fallback
	// candidates share this deadline instead of each getting a fresh timeout.
	if h.fetchTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, h.fetchTimeout)
		defer cancel()
	}
	start := h.startIndex(true)
	candidates, err := h.candidates(h.rotation, true, start)
	if err != nil {
		return "", err
	}

	type fetchOutcome struct {
		state   *backendState
		text    string
		err     error
		elapsed time.Duration
	}
	width := h.fetchFanout
	if width <= 0 {
		width = fetchFanout(h.fetchProviderCount())
	}
	if width > len(candidates) {
		width = len(candidates)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	outcomes := make(chan fetchOutcome, len(candidates))
	next, inFlight := 0, 0
	launch := func() bool {
		if next >= len(candidates) {
			return false
		}
		st := candidates[next]
		next++
		inFlight++
		go func() {
			started := time.Now()
			end := trace.Begin(runCtx, "mcphub:"+st.backend.Name())
			text, err := st.backend.Fetch(runCtx, rawURL, h.maxFetch)
			if err == nil && strings.TrimSpace(text) == "" {
				err = emptyResultsError()
			}
			end(err)
			outcomes <- fetchOutcome{state: st, text: text, err: err, elapsed: time.Since(started)}
		}()
		return true
	}
	for inFlight < width && launch() {
	}

	var errs []string
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case out := <-outcomes:
			inFlight--
			if out.err == nil {
				out.state.clearCooldown(true)
				telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "provider", Provider: out.state.backend.Name(),
					Query: rawURL, Success: true, Duration: out.elapsed, ResultCount: 1})
				return out.text, nil
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			h.handleFailure(out.state, true, out.err)
			telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "provider", Provider: out.state.backend.Name(),
				Query: rawURL, Success: false, Duration: out.elapsed, Error: out.err})
			errs = append(errs, fmt.Sprintf("%s: %v", out.state.backend.Name(), out.err))
			if inFlight == 0 && next >= len(candidates) {
				return "", errors.New(i18n.T("provider.mcphub.all_fetch_failed", "Errors", strings.Join(errs, "; ")))
			}
			for inFlight < width && launch() {
			}
		}
	}
}

func (h *Hub) startIndex(fetch bool) int {
	if h.strategy != "round-robin" {
		return 0
	}
	if fetch {
		return int(h.fetchIdx.Add(1) - 1)
	}
	return int(h.searchIdx.Add(1) - 1)
}

func (h *Hub) handleFailure(st *backendState, fetch bool, err error) {
	if err == nil {
		err = emptyResultsError()
	}
	d := h.cooldownForFailure(err)
	if d <= 0 {
		return
	}
	st.markCooldown(fetch, d)
	log.InfoT("log.search.provider.mcphub.mcp_hub_failed_cooling_down", "name", st.backend.Name(), "capabilityWord", capabilityWord(fetch), "cooldown", d, "err", err)
}

// cooldownForFailure 按失败类型决定 server/能力级冷却时长：429 优先 Retry-After
// （缺失回落 mcp_hub.cooldown_sec），401/403 与配额类长冷却，其余可冷却错误用配置值。
// 冷却作用域只有 server/能力；Key 级冷却已在 server.callWithKeys 内完成。
func (h *Hub) cooldownForFailure(err error) time.Duration {
	if err == nil || errors.Is(err, context.Canceled) {
		return 0
	}
	if errors.Is(err, ErrEmptyResults) || errors.Is(err, provider.ErrNoAvailableKey) {
		return h.cooldown
	}
	switch kind, retryAfter := classifyCallError(err); kind {
	case provider.KeyErrorAuth:
		return provider.KeyAuthCooldown
	case provider.KeyErrorQuota:
		return provider.KeyQuotaCooldown
	case provider.KeyErrorRateLimit:
		return provider.RetryAfterCooldown(retryAfter, h.cooldown)
	case provider.KeyErrorTransport:
		return h.cooldown
	default:
		if shouldCooldown(err) {
			return h.cooldown
		}
		return 0
	}
}

func capabilityWord(fetch bool) string {
	if fetch {
		return i18n.T("provider.mcphub.capability_fetch")
	}
	return i18n.T("provider.mcphub.capability_search")
}

// candidates 返回按策略排序且未冷却的后端；全部冷却时直接报错，让上层降级。
func (h *Hub) candidates(states []*backendState, fetch bool, start int) ([]*backendState, error) {
	n := len(states)
	if n == 0 {
		return nil, errors.New(i18n.T("provider.mcphub.no_backend_for_capability", "Capability", capabilityWord(fetch)))
	}
	now := time.Now()
	out := make([]*backendState, 0, n)
	var earliest time.Time
	for i := 0; i < n; i++ {
		st := states[(start+i)%n]
		if fetch && !st.backend.SupportsFetch() {
			continue
		}
		if !st.backend.Available() {
			continue
		}
		if st.cooled(fetch, now) {
			until := st.cooldownUntil(fetch)
			if earliest.IsZero() || until.Before(earliest) {
				earliest = until
			}
			continue
		}
		out = append(out, st)
	}
	if len(out) == 0 {
		if earliest.IsZero() {
			return nil, errors.New(i18n.T("provider.mcphub.no_backend_for_capability", "Capability", capabilityWord(fetch)))
		}
		return nil, errors.New(i18n.T("provider.mcphub.all_cooling", "Capability", capabilityWord(fetch), "Until", earliest.Format("15:04:05")))
	}
	return out, nil
}

func (h *Hub) MergeContent(query string, results []core.SearchResult) (string, error) {
	if len(results) == 0 {
		return "", errors.New(i18n.T("provider.merge.no_results"))
	}
	var b strings.Builder
	b.Grow(1024 * len(results))
	b.WriteString(core.MDSearchHeader(query, len(results)))
	for i, r := range results {
		if core.ShowMetaEnabled() {
			b.WriteString(core.FormatMDScore(i+1, r.Title, r.Url, r.Engine, core.FormatScore(r.Score), core.FormatDateSource(r.PublishDate, r.DateSource), r.Content))
		} else {
			b.WriteString(core.FormatMD(i+1, r.Title, r.Url, r.Content))
		}
	}
	return b.String(), nil
}
