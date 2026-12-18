package mcphub

import (
	"errors"
	"net/url"
	"strings"
	"sync"

	"websearch/pkg/i18n"
	"websearch/pkg/search/core"
)

// ProxyMode 决定托管 server 如何使用代理。
// 代理只是可达性优化：能直连的端点不该因为「没检测到代理」被整轮跳过。
type ProxyMode int

const (
	ProxyDirect  ProxyMode = iota // 直连，不使用代理
	ProxyPrefer                   // 有代理则走代理，无代理直连
	ProxyRequire                  // 必须走代理，无代理则本轮跳过
)

// Upstream 描述一个可由扩展包注册、参与 mcp_hub 轮转的上游 MCP server。
//
// 注册后可在 mcp_hub.servers 中用 Name 引用；它与内置 preset 共用同一套
// 检索/抓取、冷却、Key 轮换、代理与时间范围链路。注册是进程内的 Go 级扩展
// （编译期静态链接，不做运行时插件加载），通常在扩展包的 init() 中调用
// RegisterUpstream。
type Upstream struct {
	// URL 为 HTTP(S) Streamable HTTP MCP 端点。
	URL string
	// SearchTool 为搜索工具名（必填）；FetchTool 为抓取工具名（可空）。
	SearchTool string
	FetchTool  string
	// ResultEngine 是写入 SearchResult.Engine 的来源标签；空 = Name + "_mcp"。
	ResultEngine string

	// 鉴权头：为空时请求不带鉴权头；AuthPrefix 例如 "Bearer "。
	AuthHeader string
	AuthPrefix string
	// Proxy 为 nil 时默认 ProxyPrefer（有代理走代理，无代理直连）。
	Proxy *ProxyMode

	// SearchArgs 构造搜索工具参数；nil 时默认 {"query": query}。
	SearchArgs func(query string, max int) map[string]any
	// SearchTimeArgs 声明上游支持请求级时间过滤（lookbackDays > 0 时调用）；
	// nil 表示忽略时间范围，调用方会按未应用处理。
	SearchTimeArgs func(query string, max, lookbackDays int) map[string]any
	// FetchArgs 构造抓取参数；nil 时默认 {"url": rawURL}。FetchTool 非空时使用。
	FetchArgs func(rawURL string) map[string]any

	// ParseSearch 必填：把 tools/call 结果解析为搜索结果。空 Engine 的结果
	// 会补为 ResultEngine。
	ParseSearch func(res ToolResult, max int) ([]core.SearchResult, error)
	// ParseFetch 在 FetchTool 非空时必填：把 tools/call 结果解析为正文。
	ParseFetch func(res ToolResult) (string, error)
}

var (
	upstreamMu      sync.RWMutex
	customUpstreams = map[string]preset{}
)

// RegisterUpstream 注册自定义托管 MCP 上游。name 会统一为小写去空白，不能
// 与内置 preset（parallel / anysearch / exa / firecrawl）或已注册上游重名。
// 注册在 newHub 构造 server 时生效，已创建的 Hub 不受后续注销影响。
func RegisterUpstream(name string, u Upstream) error {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return errors.New(i18n.T("provider.mcphub.upstream_empty_name"))
	}
	if _, ok := builtinPresets[normalized]; ok {
		return errors.New(i18n.T("provider.mcphub.upstream_reserved_name", "Name", normalized))
	}
	p, err := presetFromUpstream(normalized, u)
	if err != nil {
		return err
	}
	upstreamMu.Lock()
	defer upstreamMu.Unlock()
	if _, ok := customUpstreams[normalized]; ok {
		return errors.New(i18n.T("provider.mcphub.upstream_duplicate_name", "Name", normalized))
	}
	customUpstreams[normalized] = p
	return nil
}

// UnregisterUpstream 注销已注册的自定义上游，返回是否存在。主要用于测试
// 清理与嵌入方按配置动态启停扩展包。
func UnregisterUpstream(name string) bool {
	normalized := strings.ToLower(strings.TrimSpace(name))
	upstreamMu.Lock()
	defer upstreamMu.Unlock()
	if _, ok := customUpstreams[normalized]; !ok {
		return false
	}
	delete(customUpstreams, normalized)
	return true
}

func presetFromUpstream(name string, u Upstream) (preset, error) {
	u.URL = strings.TrimSpace(u.URL)
	if u.URL == "" {
		return preset{}, errors.New(i18n.T("provider.mcphub.server_missing_url", "Name", name))
	}
	parsed, err := url.Parse(u.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return preset{}, errors.New(i18n.T("provider.mcphub.server_bad_url", "Name", name, "URL", u.URL))
	}
	if strings.TrimSpace(u.SearchTool) == "" {
		return preset{}, errors.New(i18n.T("provider.mcphub.upstream_missing_search_tool", "Name", name))
	}
	if u.ParseSearch == nil {
		return preset{}, errors.New(i18n.T("provider.mcphub.upstream_missing_search_parser", "Name", name))
	}
	if u.FetchTool != "" && u.ParseFetch == nil {
		return preset{}, errors.New(i18n.T("provider.mcphub.upstream_missing_fetch_parser", "Name", name))
	}

	p := preset{
		url:            u.URL,
		searchTool:     u.SearchTool,
		fetchTool:      u.FetchTool,
		resultEngine:   strings.TrimSpace(u.ResultEngine),
		authHeader:     u.AuthHeader,
		authPrefix:     u.AuthPrefix,
		proxy:          ProxyPrefer,
		searchArgs:     u.SearchArgs,
		searchTimeArgs: u.SearchTimeArgs,
		fetchArgs:      u.FetchArgs,
		parseSearch:    u.ParseSearch,
		parseFetch:     u.ParseFetch,
	}
	if p.resultEngine == "" {
		p.resultEngine = name + "_mcp"
	}
	if u.Proxy != nil {
		p.proxy = *u.Proxy
	}
	if p.searchArgs == nil {
		p.searchArgs = func(query string, _ int) map[string]any {
			return map[string]any{"query": query}
		}
	}
	if p.fetchArgs == nil {
		p.fetchArgs = func(rawURL string) map[string]any {
			return map[string]any{"url": rawURL}
		}
	}
	return p, nil
}

// lookupPreset 返回内置或已注册上游的描述；注册表是并发安全的。
func lookupPreset(name string) (preset, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if p, ok := builtinPresets[name]; ok {
		return p, true
	}
	upstreamMu.RLock()
	defer upstreamMu.RUnlock()
	p, ok := customUpstreams[name]
	return p, ok
}
