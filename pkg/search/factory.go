// Package search 搜索编排组合根：SearchGroup 装配与类型契约别名。
// 各搜索模式的构建逻辑见子包 mode；多引擎并发编排见子包 hybrid。
package search

import (
	"websearch/pkg/config"
	"websearch/pkg/log"
	"websearch/pkg/quota"
	"websearch/pkg/search/adapter"
	"websearch/pkg/search/core"
	"websearch/pkg/search/mode"
	"websearch/pkg/search/provider"
)

// SearchGroup 搜索引擎组，包含主引擎、兜底引擎和学术引擎。
type SearchGroup struct {
	Primary  core.SearchInf             // 主搜索引擎
	Fallback *adapter.BingSearchAdapter // Bing 兜底引擎（可为 nil）
	Academic core.AcademicSearcher      // 学术搜索引擎（可为 nil）
	conf     config.Config              // 保存配置，用于代理变更时重建引擎
}

// NewFromConfig 根据配置初始化搜索引擎组（组合根：只做装配，模式构建在子包 mode）。
func NewFromConfig(conf config.Config) (*SearchGroup, error) {
	return NewFromConfigWithQuota(conf, quota.New(conf, nil))
}

// NewFromConfigWithQuota shares the hard-limit service with the owning runtime.
func NewFromConfigWithQuota(conf config.Config, quotaService *quota.Service) (*SearchGroup, error) {
	g := &SearchGroup{conf: conf}
	if quotaService == nil {
		quotaService = quota.New(conf, nil)
	}

	core.SetShowMeta(conf.SmartSearch.ShowMeta)

	// ── 初始化 Bing 引擎（兜底） ──
	g.Fallback = mode.InitBingEngine(conf)

	// ── 初始化百度网页搜索引擎（无需 API Key，SK 失败时回退） ──
	baiduWebAdapter := mode.InitBaiduWebEngine(conf)

	// ── 初始化 360 搜索引擎（无需 API Key，国内直连可用） ──
	so360Adapter := mode.InitSo360Engine(conf)

	// ── 初始化搜狗/Mojeek 搜索引擎（无需 API Key） ──
	sogouAdapter := mode.InitSogouEngine(conf)
	mojeekAdapter := mode.InitMojeekEngine(conf)

	// ── 初始化 Wikipedia 引擎（无需 API Key，需代理） ──
	wikiAdapter := mode.InitWikipediaEngine(conf)

	// ── 初始化 Google News 引擎（无需 API Key，需代理） ──
	gnewsAdapter := mode.InitGoogleNewsEngine(conf)

	// ── 初始化 GitHub 引擎（REST API，零 Key 默认启用，直连可达；API 失败回退 Bing 站点限定检索） ──
	githubAdapter := mode.InitGithubEngine(conf, g.Fallback)

	// ── 初始化 Google 引擎（需代理，由 resolver 动态解析） ──
	googleAdapter := mode.InitGoogleEngine(conf)

	// ── 初始化 DuckDuckGo 引擎（需代理，由 resolver 动态解析） ──
	ddgAdapter := mode.InitDuckDuckGoEngine(conf)

	// engine/hybrid 模式的通用引擎适配器集合
	ads := mode.EngineAdapters{
		BaiduWeb:  baiduWebAdapter,
		So360:     so360Adapter,
		Sogou:     sogouAdapter,
		Mojeek:    mojeekAdapter,
		Wikipedia: wikiAdapter,
		GNews:     gnewsAdapter,
		GitHub:    githubAdapter,
		Google:    googleAdapter,
		DDG:       ddgAdapter,
	}

	// ── 构建 provider.KeyPool ──
	baiduPool := newKeyPoolFromList(conf.Baidu.EffectiveSKList(), "baidu", quotaService)
	tavilyPool := newKeyPoolFromList(conf.Tavily.EffectiveSKList(), "tavily", quotaService)
	exaPool := newKeyPoolFromList(conf.Exa.EffectiveSKList(), "exa", quotaService)
	anysearchPool := newKeyPoolFromList(conf.Anysearch.EffectiveSKList(), "anysearch", quotaService)
	doubaoPool := newKeyPoolFromList(conf.Doubao.EffectiveSKList(), "doubao", quotaService)
	yuanbaoPool := newKeyPoolFromList(conf.Yuanbao.EffectiveSKList(), "yuanbao", quotaService)
	tinyfishPool := newKeyPoolFromList(conf.TinyFish.EffectiveSKList(), "tinyfish", quotaService)
	keenablePool := newKeyPoolFromList(conf.Keenable.EffectiveSKList(), "keenable", quotaService)
	firecrawlPool := newKeyPoolFromList(conf.Firecrawl.EffectiveSKList(), "firecrawl", quotaService)
	youcomPool := newKeyPoolFromList(conf.YouCom.EffectiveSKList(), "youcom", quotaService)
	pools := mode.ProviderPools{
		Anysearch: anysearchPool,
		Baidu:     baiduPool,
		Tavily:    tavilyPool,
		Exa:       exaPool,
		Doubao:    doubaoPool,
		Yuanbao:   yuanbaoPool,
		Tinyfish:  tinyfishPool,
		Keenable:  keenablePool,
		Firecrawl: firecrawlPool,
		YouCom:    youcomPool,
	}

	// ── 按模式选择主引擎 ──
	switch conf.GetMode() {
	case config.ModeEngine:
		g.Primary = mode.BuildEngineMode(conf, g.Fallback, ads)
		log.InfoT("log.search.search_mode_engine_no_api_key")

	case config.ModeTavily:
		g.Primary = mode.BuildTavilyMode(conf, tavilyPool, g.Fallback)

	case config.ModeExa:
		g.Primary = mode.BuildExaMode(conf, exaPool, g.Fallback)

	case config.ModeAnysearch:
		g.Primary = mode.BuildAnysearchMode(conf, anysearchPool, g.Fallback)

	case config.ModeDoubao:
		g.Primary = mode.BuildDoubaoMode(conf, doubaoPool, g.Fallback)

	case config.ModeYuanbao:
		g.Primary = mode.BuildYuanbaoMode(conf, yuanbaoPool, g.Fallback)

	case config.ModeFirecrawl:
		g.Primary = mode.BuildFirecrawlMode(conf, firecrawlPool, g.Fallback)

	case config.ModeYoucom:
		g.Primary = mode.BuildYouComMode(conf, youcomPool, g.Fallback)

	case config.ModeApipool:
		g.Primary = mode.BuildApipoolMode(conf, pools, baiduWebAdapter)
		log.InfoT("log.search.search_mode_apipool_api_key_pool")

	case config.ModeHybrid:
		g.Primary = mode.BuildHybridMode(conf, pools, ads, g.Fallback)

	case config.ModeMCPHub:
		g.Primary = mode.BuildMCPHubMode(conf, ads, g.Fallback)
		if g.Primary != nil {
			log.InfoT("log.search.search_mode_mcphub_no_api_key")
		}

	default: // baidu → 百度千帆 web_search
		g.Primary = mode.BuildBaiduMode(conf, baiduPool, baiduWebAdapter, g.Fallback)
	}
	if g.Primary == nil && g.Fallback != nil {
		g.Primary = g.Fallback
	}

	log.InfoT("log.search.search_mode", "mode", conf.GetMode())

	// ── 学术搜索引擎（独立于主引擎） ──
	g.Academic = mode.InitAcademicEngine(conf)

	return g, nil
}

// newKeyPoolFromList 从 key 列表创建 provider.KeyPool，列表为空时返回 nil。
func newKeyPoolFromList(keys []string, name string, quotaService *quota.Service) *provider.KeyPool {
	if len(keys) == 0 {
		return nil
	}
	pool, err := provider.NewKeyPool(keys)
	if err != nil {
		log.ErrorT("log.search.failed_to_create_provider_keypool", "name", name, "err", err)
		return nil
	}
	pool.SetSearchQuota(name, quotaService)
	if pool.Len() > 1 {
		log.InfoT("log.search.provider_keypool_keys_rotating", "name", name, "len", pool.Len())
	}
	return pool
}
