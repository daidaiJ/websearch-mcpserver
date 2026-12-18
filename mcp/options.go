package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"websearch/pkg/antirobot"
	"websearch/pkg/cache"
	"websearch/pkg/config"
	"websearch/pkg/fetch/jina"
	"websearch/pkg/fetch/sitefetch"
	"websearch/pkg/fetch/webfetch"
	"websearch/pkg/history"
	"websearch/pkg/i18n"
	"websearch/pkg/llm"
	"websearch/pkg/log"
	"websearch/pkg/quota"
	"websearch/pkg/search"
	"websearch/pkg/search/provider"
	"websearch/pkg/search/provider/mcphub"
	"websearch/pkg/telemetry"
)

// ServerOption 服务器组件初始化选项。
type ServerOption func() error

// WithSearchEngine 初始化搜索引擎（Bing 引擎 + 按模式选择主引擎）。
func WithSearchEngine(conf config.Config) ServerOption {
	return WithSearchEngineQuota(conf, nil)
}

// WithSearchEngineQuota initializes search with the runtime's shared quota budget.
func WithSearchEngineQuota(conf config.Config, service *quota.Service) ServerOption {
	return func() error { return applySearchEngine(conf, service) }
}

// CustomSearchProviderFactory 构造自定义主搜索引擎（实现 core.SearchInf）。
type CustomSearchProviderFactory func(conf config.Config) (search.SearchInf, error)

// WithCustomSearchProvider 用外部 provider 覆盖主搜索引擎，是第三方搜索源的
// 扩展点。建议放在 WithSearchEngine / WithSearchEngineQuota 之后：保留 Bing
// 兜底与学术配置，只替换主搜索实例。示例见 examples/brave-provider。
func WithCustomSearchProvider(conf config.Config, factory CustomSearchProviderFactory) ServerOption {
	return func() error {
		if factory == nil {
			return errors.New(i18n.T("tool.init.custom_search_provider_failed"))
		}
		engine, err := factory(conf)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.T("tool.init.custom_search_provider_failed"), err)
		}
		if engine == nil {
			return errors.New(i18n.T("tool.init.custom_search_provider_empty"))
		}
		searchapi = engine
		if searchGroup != nil {
			searchGroup.Primary = engine
		}
		log.InfoT("log.mcp.custom_search_provider_enabled", "name", engine.Name())
		return nil
	}
}

// WithSummarizer 在 LLM 配置就绪时初始化摘要器。
func WithSummarizer(conf config.Config) ServerOption {
	return func() error { return applySummarizer(conf) }
}

// WithCache 在缓存配置就绪时初始化缓存。
func WithCache(conf config.Config) ServerOption {
	return func() error { return applyCache(conf) }
}

// WithJinaReader 在 Jina API Key 配置就绪时初始化 Jina Reader。
func WithJinaReader(conf config.Config) ServerOption {
	return func() error { return applyJinaReader(conf) }
}

// WithWebFetch 在 CleanFetch 启用时初始化 go-webfetch 引擎；
// 未启用时保留配置，供 fetch_top_n 惰性初始化。
func WithWebFetch(conf config.Config) ServerOption {
	return func() error { return applyWebFetch(conf) }
}

// WithMCPHubFetch 在 mcp_hub.fetch_mode 非 off 时初始化托管 MCP 抓取增强。
func WithMCPHubFetch(conf config.Config) ServerOption {
	return func() error { return applyMCPHubFetch(conf) }
}

// WithSearchHistory 在 search_history.enabled=true 时初始化本地搜索历史（FTS5）。
// 默认关闭：不建库、不注册工具。
func WithSearchHistory(conf config.Config) ServerOption {
	return func() error { return applySearchHistory(conf) }
}

func applySearchHistory(conf config.Config) error {
	if !conf.SearchHistoryEnabled() {
		log.InfoT("log.mcp.search_history_disabled_by_default_set")
		return nil
	}
	retentionDays := conf.SearchHistory.RetentionDays
	if retentionDays <= 0 {
		retentionDays = history.DefaultRetentionDays
	}
	h, err := history.NewWithMaxOpenConns(conf.GetSearchHistoryStoragePath(), retentionDays, conf.SearchHistory.GetMaxOpenConns())
	if err != nil {
		log.ErrorT("log.mcp.search_history_initialization_failed_search_history", "err", err)
		return nil
	}
	historyInst = h
	log.InfoT("log.mcp.search_history_enabled_retained_for_days", "searchHistoryStoragePath", conf.GetSearchHistoryStoragePath(), "retentionDays", retentionDays)
	return nil
}

// WithEverything 保存 Everything HTTP Server 配置；探测延迟到首个 MCP
// 客户端接入时（ensureEverything）——websearch 与 Everything 均为自启动，
// 启动期探测会因时序竞争在 Everything 未就绪时误判不可用，导致
// file_search 工具整个进程周期缺失。
func WithEverything(conf config.Config) ServerOption {
	return func() error { return applyEverything(conf) }
}

// ── 内部 apply 函数 ──────────────────────────────────────────────────────────

func applySearchEngine(conf config.Config, service *quota.Service) error {
	// 引擎冷却落盘（P1-5）：与缓存数据库同目录的 engine_health.json，
	// 跨进程复用冷却状态；须在引擎构造（收养落盘状态）之前设置
	antirobot.SetHealthStore(filepath.Join(filepath.Dir(conf.GetCacheStoragePath()), "engine_health.json"))
	g, err := search.NewFromConfigWithQuota(conf, service)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("tool.init.search_engine_failed"), err)
	}
	searchGroup = g
	searchapi = g.Primary
	fallbackSearch = g.Fallback
	academicSearcher = g.Academic
	smartSearchConf = conf.SmartSearch
	// smartsearch 超限落盘目录沿用 cleanfetch file_output_dir 约定（search_dump.go 未配置时回退 exe 同目录 fetchdata/）
	searchDumpDir = conf.CleanFetch.FileOutputDir
	return nil
}

func applySummarizer(conf config.Config) error {
	if !conf.LLMEnabled() {
		return nil
	}
	summarizerInst = llm.NewSummarizerWithTimeout(conf.LLM.BaseURL, conf.LLM.APIKey, conf.LLM.ModelId, conf.LLM.GetTimeout())
	summaryProgressInterval = conf.LLM.GetSummaryProgressInterval()
	log.InfoT("log.mcp.llm_summary_enabled")
	return nil
}

func applyCache(conf config.Config) error {
	if !conf.CacheEnabled() {
		return nil
	}
	namespace, err := searchCacheNamespace(conf)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("tool.init.cache_namespace_failed"), err)
	}
	c, err := cache.NewWithMaxOpenConns(conf.GetCacheStoragePath(), conf.Cache.GetMaxOpenConns())
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("tool.init.cache_failed"), err)
	}
	cacheInst = c
	cacheNamespace = namespace
	return nil
}

func applyJinaReader(conf config.Config) error {
	jinaInst = jina.NewFromConfig(conf.Jina, conf.Proxy)
	if jinaInst != nil {
		log.InfoT("log.mcp.jina_reader_enabled")
	}
	return nil
}

// applyEverything 保存 Everything 配置供惰性探测，不在启动期发请求。
// 未配置 url 且非 Windows 时不保存（file_search 永不启用）。
func applyEverything(conf config.Config) error {
	if conf.Everything.URL == "" {
		log.InfoT("log.mcp.everything_url_not_configured_and_platform")
		return nil
	}
	if runtime.GOOS != "windows" {
		log.WarnT("log.mcp.current_platform_is_everything_only_supports", "gOOS", runtime.GOOS, "uRL", conf.Everything.URL)
	}
	everythingLazyCfg = &conf.Everything
	setEverythingConnectivity("")
	return nil
}

func applyWebFetch(conf config.Config) error {
	cleanFetchTotalBudget = conf.CleanFetch.TotalTimeout()
	cleanFetchURLBudget = conf.CleanFetch.URLTimeout()
	siteFetchGitHub = sitefetch.NewGitHubFetcher(conf.GitHub.EffectiveTokenList())
	if err := sitefetch.Configure(
		config.ResolvePath(conf.SiteFetch.BlocklistFile),
		conf.SiteFetch.NoProxyHosts,
		time.Duration(conf.SiteFetch.FailureTTLMin)*time.Minute,
		func() string { return conf.Proxy.GetProxyEndpoint() },
	); err != nil {
		log.WarnT("log.mcp.sitefetch_blocklist_load_failed", "err", err)
	}
	webfetchLazyCfg = &conf
	if !conf.CleanFetch.Enabled && !conf.PDFParser.Enabled {
		return nil
	}
	ensureWebFetch()
	return nil
}

// nativeFetchProxy 返回原生 cleanfetch 使用的代理端点。
// cleanfetch.auto_proxy 关闭时强制直连（同时禁用 go-webfetch 的环境变量回退），
// 让原生抓取与 API 供应商的 proxy.api_providers 开关互不影响。
func nativeFetchProxy(conf config.Config) string {
	if !conf.CleanFetch.AutoProxyEnabled() {
		return ""
	}
	return conf.Proxy.GetProxyEndpoint()
}

// providerFetchAdapter 把 provider 的 3 参 Fetch（带 maxChars）适配为
// mcpHubFetcher 的 2 参接口；字符上限沿用 mcp_hub.max_fetch_chars。
type providerFetchAdapter struct {
	name  string
	inner interface {
		Fetch(ctx context.Context, rawURL string, maxChars int) (string, error)
	}
	maxChars int
}

func (a providerFetchAdapter) Fetch(ctx context.Context, rawURL string) (string, error) {
	started := time.Now()
	text, err := a.inner.Fetch(ctx, rawURL, a.maxChars)
	telemetry.RecordEventContext(ctx, telemetry.Event{
		Kind: "provider", Provider: a.name, Query: rawURL,
		Success: err == nil, Duration: time.Since(started), ResultCount: 1, Error: err,
	})
	return text, err
}

// applyMCPHubFetch 初始化 cleanfetch 的托管 MCP 增强层。
// 默认 off，不改变既有抓取顺序；失败时仅记录并退回本地 webfetch/Jina。
// 远端抓取链顺序：供应商 fetch API（按 URL 计数的免费额度优先）→ mcphub 托管 MCP。
func applyMCPHubFetch(conf config.Config) error {
	mcpHubFetchMode = conf.MCPHub.GetFetchMode()
	if mcpHubFetchMode == config.MCPHubFetchOff {
		return nil
	}
	if !conf.CleanFetch.Enabled {
		log.InfoT("log.mcp.cleanfetch_enabled_false_mcp_fetch_enhancement")
		mcpHubFetchMode = config.MCPHubFetchOff
		return nil
	}
	providerFetchers = nil
	if conf.APISourceEnabled("tinyfish") && len(conf.TinyFish.EffectiveSKList()) > 0 {
		if pool, err := provider.NewKeyPool(conf.TinyFish.EffectiveSKList()); err == nil {
			providerFetchers = append(providerFetchers, providerFetchAdapter{
				name:     "tinyfish",
				inner:    provider.NewTinyFishSearch(pool),
				maxChars: conf.MCPHub.MaxFetchChars,
			})
		}
	}
	if conf.APISourceEnabled("keenable") {
		var pool *provider.KeyPool
		if keys := conf.Keenable.EffectiveSKList(); len(keys) > 0 {
			if p, err := provider.NewKeyPool(keys); err == nil {
				pool = p
			}
		}
		providerFetchers = append(providerFetchers, providerFetchAdapter{
			name:     "keenable",
			inner:    provider.NewKeenableSearch(pool, conf.Keenable.IsLive(), 0),
			maxChars: conf.MCPHub.MaxFetchChars,
		})
	}
	if conf.APISourceEnabled("anysearch") {
		var pool *provider.KeyPool
		if keys := conf.Anysearch.EffectiveSKList(); len(keys) > 0 {
			if p, err := provider.NewKeyPool(keys); err == nil {
				pool = p
			}
		}
		providerFetchers = append(providerFetchers, providerFetchAdapter{
			name: "anysearch",
			inner: provider.NewAnysearchSearchWithOptions(pool, 0, nil, provider.AnysearchOptions{
				Zone:     conf.Anysearch.Zone,
				Language: conf.Anysearch.Language,
			}),
			maxChars: conf.MCPHub.MaxFetchChars,
		})
	}
	if hub, ok := searchapi.(*mcphub.Hub); ok {
		mcpHubFetchInst = hub
		log.InfoT("log.mcp.mcp_fetch_enhancement_reuses_the_search", "mcpHubFetchMode", mcpHubFetchMode)
		return nil
	}
	hub, err := mcphub.New(conf.MCPHub, conf.Proxy.ProxyResolver(), nil)
	if err != nil {
		if len(providerFetchers) > 0 {
			log.InfoT("log.mcp.mcp_hub_unavailable_cleanfetch_remote_fetching", "err", err)
			return nil
		}
		log.ErrorT("log.mcp.mcp_fetch_enhancement_not_enabled", "err", err)
		mcpHubFetchMode = config.MCPHubFetchOff
		return nil
	}
	mcpHubFetchInst = hub
	log.InfoT("log.mcp.mcp_fetch_enhancement_enabled_fetch_mode", "mcpHubFetchMode", mcpHubFetchMode, "len", len(providerFetchers), "rotationNames", hub.RotationNames())
	return nil
}

// ensureWebFetch 确保 webfetch 可用：cleanfetch/pdf_parser 已启用时在 Init 阶段
// 就初始化；两者均关闭时由 fetch_top_n 首次使用触发（F1），避免默认部署上
// fetch_top_n 静默退化为不抓取。返回 false 表示初始化失败或无配置，调用方应报错。
func ensureWebFetch() bool {
	webfetchMu.Lock()
	defer webfetchMu.Unlock()
	if webfetchInst != nil {
		return true
	}
	if webfetchLazyCfg == nil {
		return false
	}
	cleanCfg := webfetchLazyCfg.CleanFetch
	proxyURL := nativeFetchProxy(*webfetchLazyCfg)
	if !cleanCfg.AutoProxyEnabled() {
		cleanCfg.UseSystemProxy = false
	}
	f, err := webfetch.NewFromConfig(cleanCfg, webfetchLazyCfg.PDFParser, proxyURL)
	if err != nil {
		log.ErrorT("log.mcp.webfetch_initialization_failed", "err", err)
		return false
	}
	webfetchInst = f
	cleanFetchMaxSizeMB = webfetchLazyCfg.CleanFetch.MaxFetchSizeMB
	cleanFetchTotalBudget = webfetchLazyCfg.CleanFetch.TotalTimeout()
	cleanFetchURLBudget = webfetchLazyCfg.CleanFetch.URLTimeout()
	pdfMaxPages = webfetchLazyCfg.PDFParser.GetMaxPages()
	pdfMineruPageLimit = webfetchLazyCfg.PDFParser.GetMinerUPageLimit()
	pdfMineruPageBatch = webfetchLazyCfg.PDFParser.GetMinerUPageBatchSize()
	pdfMineruPageBudget = webfetchLazyCfg.PDFParser.GetMinerUPageBudget()
	log.InfoT("log.mcp.webfetch_initialized_on_demand_fetch_top")
	return true
}
