package config

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"websearch/pkg/i18n"
	"websearch/pkg/proxy"

	"github.com/spf13/viper"
)

var configDir string
var configFile string

const (
	ModeBaidu     = "baidu"   // 百度千帆搜索（enable_ai_search 控制端点，失败自动回退网页搜索）
	ModeApipool   = "apipool" // API Key 池轮转：Anysearch + 百度 + Tavily + Exa，失败自动切换
	ModeTavily    = "tavily"
	ModeExa       = "exa"
	ModeAnysearch = "anysearch"
	ModeDoubao    = "doubao"    // 火山引擎豆包联网搜索（Global / Custom，由 doubao.version 选择）
	ModeYuanbao   = "yuanbao"   // 腾讯云元宝搜索（API KEY 方式，免费额度超出后按量后付费）
	ModeFirecrawl = "firecrawl" // Firecrawl Search（默认按出口 IP 每月 1000 credits 的零 Key 档）
	ModeYoucom    = "youcom"    // You.com Search（有 Key 走 REST，无 Key 走免费 MCP 档）
	ModeHybrid    = "hybrid"
	ModeEngine    = "engine" // 纯引擎模式，无需 API Key
	ModeMCPHub    = "mcphub" // 零 Key 托管 MCP 级联 hub（parallel → anysearch → exa → firecrawl）
)

// ── 顶层配置 ──

type Config struct {
	credentials        *credentialSnapshot
	Port               int                 `mapstructure:"port"`
	Host               string              `mapstructure:"host"`                 // 监听地址，默认 127.0.0.1；"0.0.0.0" 才对所有网卡开放
	AuthToken          string              `mapstructure:"auth_token"`           // 业务端点 Bearer token，空 = 不鉴权；环境变量 WEBSEARCH_TOKEN
	MCPStateless       bool                `mapstructure:"mcp_stateless"`        // MCP 无状态 HTTP 模式：每个 POST 独立处理，无需 initialize 握手与 Mcp-Session-Id 会话（对齐 MCP 2026-07-28 stateless-first 方向），便于水平扩展；代价是 GET SSE 长连与 sampling/elicitation 等服务端主动交互不可用（本项目未使用，见 mcp/server.go RegisterRouter）
	MCPResources       *bool               `mapstructure:"mcp_resources"`        // MCP Resource 观测开关（search://capabilities 与 search://health）：只读、结构上不含密钥、不占工具槽位；省略 = 启用，显式 false 关闭
	MCPProjectParam    *bool               `mapstructure:"mcp_project_param"`    // MCP 工具输入 Schema 是否暴露内部 project 参数：省略 = 启用（向后兼容），显式 false 隐藏；调用归属仍从 X-WebSearch-Project 请求头读取
	UpstreamTimeoutSec int                 `mapstructure:"upstream_timeout_sec"` // API 上游超时（秒），默认 30；显式 0 = 不设超时（有挂起风险）
	LogLevel           string              `mapstructure:"log_level"`
	Language           string              `mapstructure:"language"` // 语言模式：auto（默认，按系统语言适配）/ zh / en；作用于日志、MCP 工具描述与 WebUI（环境变量 WEBCRAWLER_LANGUAGE）
	Mode               string              `mapstructure:"mode"`
	Network            string              `mapstructure:"network"`         // 学术搜索适配区域: china / international，不是网页来源或豆包过滤
	BlackListHost      []string            `mapstructure:"black_list_host"` // 全局屏蔽站点
	RateLimit          RateLimitConfig     `mapstructure:"rate_limit"`      // 全局限流配置
	Limits             LimitsConfig        `mapstructure:"limits"`          // 进程内并发准入（瘦虚机/多客户端共享时的资源上限）
	Memory             MemoryConfig        `mapstructure:"memory"`          // 可选内存策略：更积极的 GC 与空闲归还 OS
	Baidu              BaiduConfig         `mapstructure:"baidu"`
	Tavily             TavilyConfig        `mapstructure:"tavily"`
	Exa                ExaConfig           `mapstructure:"exa"`
	Anysearch          AnysearchConfig     `mapstructure:"anysearch"`
	Doubao             DoubaoConfig        `mapstructure:"doubao"`
	Yuanbao            YuanbaoConfig       `mapstructure:"yuanbao"`
	TinyFish           TinyFishConfig      `mapstructure:"tinyfish"`
	Keenable           KeenableConfig      `mapstructure:"keenable"`
	Firecrawl          FirecrawlConfig     `mapstructure:"firecrawl"`
	YouCom             YouComConfig        `mapstructure:"youcom"`
	GitHub             GitHubConfig        `mapstructure:"github"`
	SearchHistory      SearchHistoryConfig `mapstructure:"search_history"`
	LLM                LLMConfig           `mapstructure:"llm"`
	Jina               JinaConfig          `mapstructure:"jina"`
	Cache              CacheConfig         `mapstructure:"cache"`
	Log                LogConfig           `mapstructure:"log"`
	Bing               BingConfig          `mapstructure:"bing"`
	So360              So360Config         `mapstructure:"so360"`
	Sogou              SogouConfig         `mapstructure:"sogou"`
	Mojeek             MojeekConfig        `mapstructure:"mojeek"`
	Wikipedia          WikipediaConfig     `mapstructure:"wikipedia"`
	GoogleNews         GoogleNewsConfig    `mapstructure:"google_news"`
	DuckDuckGo         DuckDuckGoConfig    `mapstructure:"duckduckgo"`
	Google             GoogleConfig        `mapstructure:"google"`
	Academic           AcademicConfig      `mapstructure:"academic"`
	CleanFetch         CleanFetchConfig    `mapstructure:"cleanfetch"`
	SiteFetch          SiteFetchConfig     `mapstructure:"sitefetch"`
	TraceDump          TraceDumpConfig     `mapstructure:"trace_dump"`
	PDFParser          PDFParserConfig     `mapstructure:"pdf_parser"`
	Everything         EverythingConfig    `mapstructure:"everything"`
	Proxy              ProxyConfig         `mapstructure:"proxy"`
	SmartSearch        SmartSearchConfig   `mapstructure:"smartsearch"`
	Apipool            ApipoolConfig       `mapstructure:"apipool"`
	MCPHub             MCPHubConfig        `mapstructure:"mcp_hub"`
	Dashboard          DashboardConfig     `mapstructure:"dashboard"`
}

// ── 各搜索引擎配置 ──

type BaiduConfig struct {
	Enabled *bool `mapstructure:"enabled"` // API source switch; nil preserves existing behavior.
	// 反爬现状（2026-09-03 实测，勿照抄上游）：
	// SearXNG baidu.py 用 www.baidu.com/s?tn=json JSON 接口绕开 HTML 反爬，配合
	// 302→wappass 验证码探测与 antiFlag 检查，图片分类另做 image.baidu.com cookie
	// 预热（缓存 1h）。但该接口并非免检通道：本地直连实测（curl 裸客户端，无 TLS
	// 指纹伪装）tn=json 3/3 被 302 到 wappass 图形验证码，预热 cookie 后依然被拦；
	// 本项目 pkg/baidu 的 HTML 引擎测试（TestBaiduSearch）在同一 IP 下同样被
	// CAPTCHA。识别主因疑似 IP 信誉 + 客户端 TLS 指纹，与入口选择（HTML/JSON）
	// 关系不大——SearXNG 公共实例可用是因为出口 IP 干净，不代表裸客户端可复现。

	// WebEnabled 百度网页搜索引擎（tn=json 直抓）开关，默认 false：
	// 实测被百度 CAPTCHA 识别（见上方反爬现状），失效引擎默认禁用，
	// 出口 IP 干净的部署环境可显式置 true 启用。
	WebEnabled bool `mapstructure:"web_enabled"`

	APIKey string   `mapstructure:"api_key"` // 百度千帆 AI Search API Key（单 key 时自动作为 sk_list）
	SKList []string `mapstructure:"sk_list"` // 多 Key 轮询列表（优先级高于 api_key）
	// 搜索模式配置
	EnableAISearch   bool   `mapstructure:"enable_ai_search"`   // true=智能搜索 chat/completions（默认），false=网页搜索 web_search；不传 model 不产生 LLM 费用
	Model            string `mapstructure:"model"`              // 智能搜索模型名，不传时走免费百度搜索（不产生 LLM 费用），传入模型名启用 LLM 智能搜索
	SearchSource     string `mapstructure:"search_source"`      // 搜索引擎版本，默认 baidu_search_v2
	EnableReasoning  bool   `mapstructure:"enable_reasoning"`   // 深度思考（默认 false）
	EnableDeepSearch bool   `mapstructure:"enable_deep_search"` // 深搜索（默认 false）
	SearchMode       string `mapstructure:"search_mode"`        // 搜索模式: auto/required/disabled（默认 auto）
}

// EffectiveSKList 返回合并后的 Key 列表：sk_list 非空时直接返回，否则用 api_key 构造单元素列表。
func (c BaiduConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

type TavilyConfig struct {
	Enabled *bool    `mapstructure:"enabled"`
	APIKey  string   `mapstructure:"api_key"` // Tavily Search API Key（单 key 时自动作为 sk_list）
	SKList  []string `mapstructure:"sk_list"` // 多 Key 轮转列表（优先级高于 api_key）
	// IncludeRawContent 是否请求 API 返回页面原文（raw_content），默认 true；
	// 显式 false 退回摘要片段，减小响应体与配额消耗
	IncludeRawContent *bool `mapstructure:"include_raw_content"`
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c TavilyConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

type ExaConfig struct {
	Enabled      *bool    `mapstructure:"enabled"`
	APIKey       string   `mapstructure:"api_key"`       // Exa Search API Key（单 key 时自动作为 sk_list）
	SKList       []string `mapstructure:"sk_list"`       // 多 Key 轮转列表（优先级高于 api_key）
	NumResults   int      `mapstructure:"num_results"`   // 单次搜索结果数量（默认 5）
	LookbackDays int      `mapstructure:"lookback_days"` // 搜索时间范围（天），默认 90
	// IncludeText 是否请求 API 返回页面正文（contents.text），默认 true
	IncludeText *bool `mapstructure:"include_text"`
	// TextMaxCharacters 正文最大字符数（默认 3000，<=0 时取默认）
	TextMaxCharacters int `mapstructure:"text_max_characters"`
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c ExaConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

type AnysearchConfig struct {
	Enabled    *bool    `mapstructure:"enabled"`
	APIKey     string   `mapstructure:"api_key"`     // AnySearch API Key（单 key 时自动作为 sk_list；https://www.anysearch.com/docs）
	SKList     []string `mapstructure:"sk_list"`     // 多 Key 轮询列表（优先级高于 api_key）
	NumResults int      `mapstructure:"num_results"` // 单次搜索结果数量（默认 10，上游上限 10）
	Zone       string   `mapstructure:"zone"`        // 搜索区域偏好：cn / intl（省略 = 上游自动）
	Language   string   `mapstructure:"language"`    // 结果语言偏好（BCP 47，如 zh / en；省略 = 上游自动）
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c AnysearchConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// TinyFishConfig TinyFish Search/Fetch API。
// 免费额度：搜索 12000 次/天、fetch 1000 URL/天（均 00:00 UTC 重置）；
// 默认限流搜索 30 请求/分钟、fetch 150 URL/分钟。仅 Key 档，无匿名档，
// 未配 Key 时适配器不启用。fetch 免费档供 cleanfetch 远端抓取链复用（按成功 URL 计数）。
type TinyFishConfig struct {
	Enabled *bool    `mapstructure:"enabled"`
	APIKey  string   `mapstructure:"api_key"` // TinyFish API Key（https://docs.tinyfish.ai）
	SKList  []string `mapstructure:"sk_list"` // 多 Key 轮转列表（优先级高于 api_key）
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c TinyFishConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// KeenableConfig Keenable Search/Fetch API。
// 免费 10 请求/秒；keyed 端点按 credits 计费，未配 Key 时自动走 public 免 Key 端点
// （X-Keenable-Title 标识应用名，按出口 IP 限流，不消耗 credits，与 anysearch 匿名档同模式）。
// fetch 免费档供 cleanfetch 远端抓取链复用；仅能抓已索引 URL，live=true 可抓未索引页。
type KeenableConfig struct {
	Enabled *bool    `mapstructure:"enabled"`
	APIKey  string   `mapstructure:"api_key"` // Keenable API Key（keen_ 前缀，https://docs.keenable.ai）
	SKList  []string `mapstructure:"sk_list"` // 多 Key 轮转列表（优先级高于 api_key）
	// Live fetch 时是否强制从源站实抓（true=绕过索引副本，可抓未索引 URL；默认 false）
	Live *bool `mapstructure:"live"`
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c KeenableConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// IsLive 返回 fetch 是否强制源站实抓，默认 false。
func (c KeenableConfig) IsLive() bool {
	return c.Live != nil && *c.Live
}

// PublicTierOptedIn public 免 Key 档是否被显式开启（enabled 显式 true）。
// public 档按 IP 限流且质量待长期观察，默认不自动参与 hybrid；
// 仅在配置了 Key（keyed 档）或显式 opt-in 时加入引擎组合。
func (c KeenableConfig) PublicTierOptedIn() bool {
	return c.Enabled != nil && *c.Enabled
}

// FirecrawlConfig Firecrawl Search API。
// 默认零 Key 档：POST /v2/search 不带 Authorization，按出口 IP 每月 1000 credits
// （实测 3 条结果约 2 credits，约 500 次/月），无需注册即可使用。
// 配 API Key 后走 Bearer 鉴权档，额度与计费随账号。零 Key 档默认不自动参与
// hybrid，需显式 `enabled: true` 或写入 `apipool.engines`。
type FirecrawlConfig struct {
	Enabled     *bool    `mapstructure:"enabled"`
	APIKey      string   `mapstructure:"api_key"` // Firecrawl API Key（fc- 前缀，https://docs.firecrawl.dev）
	SKList      []string `mapstructure:"sk_list"` // 多 Key 轮转列表（优先级高于 api_key）
	NumResults  int      `mapstructure:"num_results"`
	IncludeNews *bool    `mapstructure:"include_news"` // 同时请求 news 源（默认 false，仅 web）
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c FirecrawlConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// PublicTierOptedIn 零 Key 档是否被显式开启（enabled 显式 true）。
func (c FirecrawlConfig) PublicTierOptedIn() bool {
	return c.Enabled != nil && *c.Enabled
}

// NewsEnabled 是否同时请求 news 源，默认 false。
func (c FirecrawlConfig) NewsEnabled() bool {
	return c.IncludeNews != nil && *c.IncludeNews
}

// YouComConfig You.com Search API。
// 有 Key 走 REST（https://ydc-index.io/v1/search，X-API-Key）；无 Key 走免费
// MCP 端点 https://api.you.com/mcp/free（按出口 IP 每天 100 次查询）。
// 免费档默认不自动参与 hybrid，需显式 `enabled: true` 或写入 `apipool.engines`。
type YouComConfig struct {
	Enabled    *bool    `mapstructure:"enabled"`
	APIKey     string   `mapstructure:"api_key"` // You.com API Key（环境变量 YDC_API_KEY，兼容 YOU_API_KEY）
	SKList     []string `mapstructure:"sk_list"` // 多 Key 轮转列表（优先级高于 api_key）
	NumResults int      `mapstructure:"num_results"`
	// ProxyRequired 无可用代理时快速失败（默认 true）：You.com 端点从国内直连
	// 通常超时，失败前会白等一轮连接超时；国际出口可显式 false 允许直连。
	ProxyRequired *bool `mapstructure:"proxy_required"`
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c YouComConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// PublicTierOptedIn 免费 MCP 档是否被显式开启（enabled 显式 true）。
func (c YouComConfig) PublicTierOptedIn() bool {
	return c.Enabled != nil && *c.Enabled
}

// RequiresProxy 无代理时是否直接报错，默认 true。
func (c YouComConfig) RequiresProxy() bool {
	return c.ProxyRequired == nil || *c.ProxyRequired
}

// GitHubConfig GitHub 搜索/抓取（REST API，零 Key 可用，国内直连可达无需代理）。
// 匿名 search 10/min、core 60/h；配 PAT 提额 search 30/min、core 5000/h（官方 docs 核对）。
// github.com HTML 是 JS 渲染抓不到，搜索与 cleanfetch 仓库页特判均走 API；
// cleanfetch 仓库/blob 特判与引擎复用同一批 token。默认关闭（wikipedia 同口径），
// 显式 enabled: true 参与搜索；未配 Key 走匿名档。
type GitHubConfig struct {
	Enabled    bool     `mapstructure:"enabled"`     // 总开关（默认 false）
	APIKey     string   `mapstructure:"api_key"`     // PAT（github_pat_/ghp_ 前缀）；环境变量 GITHUB_TOKEN
	TokenList  []string `mapstructure:"token_list"`  // 多 PAT 轮转列表（优先级高于 api_key）
	NumResults int      `mapstructure:"num_results"` // 单次结果数（默认 10，上限 50）
	PerMin     int      `mapstructure:"per_min"`     // search 每分钟限流（默认按是否配 token 取 10/30）
}

// EffectiveTokenList 返回合并后的 PAT 列表：token_list 非空时直接返回，否则用 api_key 构造单元素列表。
func (c GitHubConfig) EffectiveTokenList() []string {
	if len(c.TokenList) > 0 {
		return c.TokenList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// HasToken 是否配置了 PAT（提额档）。
func (c GitHubConfig) HasToken() bool {
	return len(c.EffectiveTokenList()) > 0
}

// DoubaoConfig 火山引擎豆包联网搜索（Global / Custom）。
// API Key 来自「联网搜索 API」控制台，与 Ark 豆包大模型 Key 不通用。
// 免费档每月默认 500 积分；显式加入 apipool.engines 时 weighted 默认权重 500。
type DoubaoConfig struct {
	Enabled             *bool    `mapstructure:"enabled"`
	APIKey              string   `mapstructure:"api_key"`                 // 搜索 API Key；环境变量 DOUBAO_SEARCH_API_KEY
	SKList              []string `mapstructure:"sk_list"`                 // 多 Key 轮询列表（优先级高于 api_key）
	Version             string   `mapstructure:"version"`                 // global（默认）/ custom
	NumResults          int      `mapstructure:"num_results"`             // 请求条数：Global 最大 20，Custom 最大 50
	TimeRange           string   `mapstructure:"time_range"`              // Custom 默认时间范围；MCP 请求级 time_range 优先
	AuthLevel           int      `mapstructure:"auth_level"`              // Custom: 0=默认，1=仅非常权威来源
	QueryRewrite        bool     `mapstructure:"query_rewrite"`           // Custom: 是否启用查询改写
	NeedContent         bool     `mapstructure:"need_content"`            // Custom: 是否请求网页正文
	MaxSnippetLength    int      `mapstructure:"max_snippet_length"`      // Global: 单片段最大 tokens，默认 500，最大 3000
	MaxImageCountPerDoc int      `mapstructure:"max_image_count_per_doc"` // Global: 单结果图片数，默认 0
	ICPHostOnly         bool     `mapstructure:"icp_host_only"`           // Global: 仅搜索国内 ICP 备案网站
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c DoubaoConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// GetVersion 返回 global 或 custom，其他值回落 global。
func (c DoubaoConfig) GetVersion() string {
	if strings.ToLower(strings.TrimSpace(c.Version)) == "custom" {
		return "custom"
	}
	return "global"
}

// YuanbaoConfig 腾讯云元宝搜索（API KEY 方式）。
// 文档: https://cloud.tencent.com/document/product/1806/130615
// 每月免费额度 2000 次，超出后按量后付费；MonthlyLimit 在发起请求前本地拦截。
// 这是搜索服务密钥（sk-...），与腾讯云 API 3.0 SecretId/SecretKey 不通用。
type YuanbaoConfig struct {
	Enabled    *bool    `mapstructure:"enabled"`
	APIKey     string   `mapstructure:"api_key"`     // 服务 API KEY，环境变量 TENCENTCLOUD_WSA_APIKEY
	SKList     []string `mapstructure:"sk_list"`     // 多 Key 轮询列表（优先级高于 api_key）
	NumResults int      `mapstructure:"num_results"` // 0=不传 Cnt（上游默认 10）；10/20/30/40/50
	Mode       int      `mapstructure:"mode"`        // 0=公开网页 / 1=权威垂直信源 / 2=混合；0 不传（兼容极速版）
	Site       string   `mapstructure:"site"`        // 指定站点，或 exclude:a.com|b.com 过滤
	Industry   string   `mapstructure:"industry"`    // gov / news / acad / finance
	Freshness  string   `mapstructure:"freshness"`   // 默认时效 dN/mN/yN/日期；MCP time_range 优先
	// MonthlyLimit 本端每月调用上限：省略 = 2000；0 = 不限制（显式承担后付费风险）；
	// 正数 = 自定义上限。达到上限后不再请求该源，由其他来源回退。
	MonthlyLimit *int `mapstructure:"monthly_limit"`
	// StatePath 月度计数落盘路径；空 = exe 同目录 data/yuanbao-quota.json。
	StatePath string `mapstructure:"state_path"`
}

// EffectiveSKList 返回合并后的 Key 列表。
func (c YuanbaoConfig) EffectiveSKList() []string {
	if len(c.SKList) > 0 {
		return c.SKList
	}
	if c.APIKey != "" {
		return []string{c.APIKey}
	}
	return nil
}

// GetMonthlyLimit 返回本地月度调用上限。省略 = 2000；显式 0 = -1（不限制）。
func (c YuanbaoConfig) GetMonthlyLimit() int {
	if c.MonthlyLimit == nil {
		return 2000
	}
	if *c.MonthlyLimit <= 0 {
		return -1
	}
	return *c.MonthlyLimit
}

type BingConfig struct {
	Enabled bool     `mapstructure:"enabled"` // 总开关（默认 true）
	Blocked []string `mapstructure:"blocked"` // Bing 屏蔽域名
}

// So360Config 360 搜索（so.com）配置。
// 国内直连可用（2026-10-06 出口实测：直连/代理均 200 + 自然结果），无需代理；
// 解析契约与上游对齐（li.res-list + data-mdurl），验证码页按反爬拦截报错。
type So360Config struct {
	Enabled    bool     `mapstructure:"enabled"`     // 总开关（默认 false）
	Blocked    []string `mapstructure:"blocked"`     // 屏蔽域名
	PerSec     int      `mapstructure:"per_sec"`     // 每秒限流（默认 3）
	PerMin     int      `mapstructure:"per_min"`     // 每分钟限流（默认 60）
	SafeSearch int      `mapstructure:"safe_search"` // 0=关, 1/2=开（请求带 secure=1）
}

// SogouConfig 搜狗搜索（sogou.com）配置。
// 国内直连可用（2026-11-20 出口实测：200 + 自然结果），无需代理。
type SogouConfig struct {
	Enabled bool     `mapstructure:"enabled"` // 总开关（默认 false）
	Blocked []string `mapstructure:"blocked"` // 搜狗专用屏蔽域名（与 black_list_host 合并）
	PerSec  int      `mapstructure:"per_sec"` // 每秒限流（默认 2）
	PerMin  int      `mapstructure:"per_min"` // 每分钟限流（默认 30）
}

// MojeekConfig Mojeek（mojeek.com）配置。
// 独立英文索引；页面可能返回 altcha PoW 挑战，引擎内自动求解并缓存 chllg。
type MojeekConfig struct {
	Enabled    bool     `mapstructure:"enabled"`     // 总开关（默认 false）
	Blocked    []string `mapstructure:"blocked"`     // Mojeek 专用屏蔽域名
	PerSec     int      `mapstructure:"per_sec"`     // 每秒限流（默认 1）
	PerMin     int      `mapstructure:"per_min"`     // 每分钟限流（默认 20）
	SafeSearch int      `mapstructure:"safe_search"` // 0=关, 1/2=开（请求 safe=1）
}

// WikipediaConfig 维基百科引擎配置（MediaWiki API，零 Key）。
// 国内出口需代理（2026-10-06 实测直连超时、代理 200），与 DDG 同策略：
// 无可用代理解析时跳过注册。
type WikipediaConfig struct {
	Enabled    bool   `mapstructure:"enabled"`     // 总开关（默认 false）
	Lang       string `mapstructure:"lang"`        // 语言版本（默认 zh）
	NumResults int    `mapstructure:"num_results"` // 单次结果数（默认 10，上限 50）
	PerSec     int    `mapstructure:"per_sec"`     // 每秒限流（默认 1，MediaWiki 礼仪取保守值）
	PerMin     int    `mapstructure:"per_min"`     // 每分钟限流（默认 30）
}

// GoogleNewsConfig Google News RSS 引擎配置（零 Key，独立新闻索引，带结构化发布日期）。
// 国内出口需代理（2026-10-06 实测：直连超时，代理 RSS 200）；跳转链接经
// batchexecute RPC 回源发布方 URL（同日实测可回源）。
type GoogleNewsConfig struct {
	Enabled    bool   `mapstructure:"enabled"`     // 总开关（默认 false）
	Edition    string `mapstructure:"edition"`     // 新闻版本（默认 zh-CN，支持 zh-CN/zh-TW/en-US/en-GB/ja-JP/ko-KR）
	NumResults int    `mapstructure:"num_results"` // 单次结果数（默认 10）
	PerSec     int    `mapstructure:"per_sec"`     // 每秒限流（默认 1）
	PerMin     int    `mapstructure:"per_min"`     // 每分钟限流（默认 30）
}

type DuckDuckGoConfig struct {
	Enabled bool     `mapstructure:"enabled"` // 总开关（默认 true，需代理）
	Blocked []string `mapstructure:"blocked"` // DuckDuckGo 屏蔽域名
}

// GoogleConfig Google 网页搜索配置。
//
// 反爬现状（2026-08 调研，勿再尝试伪装修复）：
// Google 自 2025-01-15 起灰度上线 JS 挑战（SearchGuard），2025 上半年灰度期间仍可
// 间歇直抓（当年 4-5 月尚可用），2025 下半年起全量硬化。挑战是"凭据缺失"模型：
// HTTP 200 返回 ~91KB 空壳页面、零结果、静默失败（无 4xx/5xx 错误码），没有真实
// 浏览器 JS 执行环境就没有结果。UA 伪装（含 Nokia 功能机 UA + gbv=1 旧端点）与
// TLS 指纹伪装已全部失效（参见 SearXNG #5651/#6570）。剩余可行路径只有无头浏览器
// + 住宅/移动代理、SERP API、或聚合其他引擎（本项目现有方案），因此保持默认关闭。
//
// SearXNG wml 方案实测（2026-09-03，勿照抄上游）：
// SearXNG PR #6546（2026-08-22）改用 Nokia Symbian UA 请求 /wml/search 遗留版式，
// 作者宣称 12h/36k 请求 100% 成功。本地实测（HK 代理出口，4 连发）：首请求即 429
// 被送入 /sorry/，其余返回 200 但为 JS 挑战空壳（"Please click here..." + 混淆 JS，
// 无任何 WML/XML 内容），即 Google 并未对 Nokia UA 免除挑战。说明该方案强依赖部署
// 环境的 IP 信誉（SearXNG 公共实例多为干净住宅/机构出口），并非普适绕过；且 wml 是
// Google 遗留端点，GSA UA（2026-07-03 失效）的先例表明随时可能被清理。维持默认关闭。
type GoogleConfig struct {
	Enabled bool     `mapstructure:"enabled"` // 总开关（默认 false，JS 挑战拦截无法伪装绕过，见上）
	Blocked []string `mapstructure:"blocked"` // Google 屏蔽域名
}

// RateLimitConfig 全局搜索引擎限流配置（对所有引擎统一生效）。
type RateLimitConfig struct {
	PerSec int `mapstructure:"per_sec"` // 每秒请求数上限（默认 3）
	PerMin int `mapstructure:"per_min"` // 每分钟请求数上限（默认 60）
}

// LimitsConfig 进程内并发准入控制：用带缓冲 channel 给 MCP 工具调用与出站
// 搜索/抓取各设一道闸门，超出时在队列预算内等待，预算耗尽即快速失败。
// 限额只约束并发，不改变单次请求的行为与结果；零值取保守默认，负值显式关闭。
type LimitsConfig struct {
	MaxInflight int `mapstructure:"max_inflight"`  // 并发 tools/call 上限；0=默认 4，负数=不限制
	MaxOutbound int `mapstructure:"max_outbound"`  // 并发出站请求（搜索/抓取）上限；0=默认 12，负数=不限制
	QueueWaitMS int `mapstructure:"queue_wait_ms"` // 满额后的排队预算（毫秒）；0=默认 2000，负数=不等待
}

// MemoryConfig 可选内存回收策略。默认 off：完全沿用 Go 运行时默认值。
// balanced / aggressive 降低 GC 触发阈值，并在无工具调用、空闲达到预设窗口
// 且堆仍高于下限时调用 debug.FreeOSMemory 把空闲堆归还系统（瘦虚机适用）。
type MemoryConfig struct {
	Mode    string `mapstructure:"mode"`     // off（默认）/ balanced / aggressive
	LimitMB int    `mapstructure:"limit_mb"` // >0 时设置 Go 软内存上限（GOMEMLIMIT 语义）
}

const (
	defaultMaxInflight = 4
	defaultMaxOutbound = 12
	defaultQueueWaitMS = 2000
)

// MaxInflightOrDefault 返回 tools/call 并发上限。
func (c LimitsConfig) MaxInflightOrDefault() int {
	switch {
	case c.MaxInflight < 0:
		return 0
	case c.MaxInflight == 0:
		return defaultMaxInflight
	default:
		return c.MaxInflight
	}
}

// MaxOutboundOrDefault 返回出站请求并发上限。
func (c LimitsConfig) MaxOutboundOrDefault() int {
	switch {
	case c.MaxOutbound < 0:
		return 0
	case c.MaxOutbound == 0:
		return defaultMaxOutbound
	default:
		return c.MaxOutbound
	}
}

// QueueWait 返回满额后的排队预算；负值 = 不排队，立即失败。
func (c LimitsConfig) QueueWait() time.Duration {
	switch {
	case c.QueueWaitMS < 0:
		return 0
	case c.QueueWaitMS == 0:
		return defaultQueueWaitMS * time.Millisecond
	default:
		return time.Duration(c.QueueWaitMS) * time.Millisecond
	}
}

// ── 学术引擎配置 ──

type AcademicConfig struct {
	Enabled      bool    `mapstructure:"enabled"`       // 学术引擎总开关（默认 true）
	BingFallback bool    `mapstructure:"bing_fallback"` // 兼容保留键（默认 true）；当前学术链路不使用 Bing
	Enhance      bool    `mapstructure:"enhance"`       // 学术搜索评分增强（RRF 融合 + 引用数/期刊权威/PDF/新鲜度信号），默认 true
	Threshold    float64 `mapstructure:"threshold"`     // 学术结果阀值（比通用搜索更宽松），默认 0.02

	// Semantic Scholar 可选 API key（环境变量 SEMANTIC_SCHOLAR_API_KEY 可覆盖）。
	// 匿名配额限流严格，带 key 连续 429 时引擎自动降级为匿名模式。
	SemanticScholarAPIKey string `mapstructure:"semantic_scholar_api_key"`
	OpenAlexAPIKey        string `mapstructure:"openalex_api_key"` // Optional; OPENALEX_API_KEY overrides.

	// 各引擎独立禁用（默认 false = 启用）
	DisableArxiv           bool `mapstructure:"disable_arxiv"`
	DisableCrossref        bool `mapstructure:"disable_crossref"`
	DisableOpenAlex        bool `mapstructure:"disable_openalex"`
	DisableSemanticScholar bool `mapstructure:"disable_semantic_scholar"`
	DisablePubMed          bool `mapstructure:"disable_pubmed"`
	DisableGoogleScholar   bool `mapstructure:"disable_google_scholar"`
	DisableEuropePMC       bool `mapstructure:"disable_europepmc"`
	DisableDBLP            bool `mapstructure:"disable_dblp"`
	DisableDOAJ            bool `mapstructure:"disable_doaj"`

	// UnpaywallEmail 用于补全缺失的 OA PDF（环境变量 UNPAYWALL_EMAIL）。空则跳过 Unpaywall。
	UnpaywallEmail string `mapstructure:"unpaywall_email"`
}

// ── Everything 文件检索配置 ──

type EverythingConfig struct {
	URL        string   `mapstructure:"url"`         // Everything HTTP Server 地址（默认 http://127.0.0.1:4180）
	Username   string   `mapstructure:"username"`    // Basic 鉴权用户名（服务端启用了鉴权时必填）
	Password   string   `mapstructure:"password"`    // Basic 鉴权密码
	Roots      []string `mapstructure:"roots"`       // 目录白名单（绝对路径）：非空时检索强制限定在白名单内，空 = 不限
	MaxResults int      `mapstructure:"max_results"` // 单页返回上限（默认 10，硬上限 20）；更多结果用 file_search 的 page 翻页
	TimeoutSec int      `mapstructure:"timeout_sec"` // 单次请求超时（秒），默认 5
	// NoiseDirs 噪声目录：命中片段的结果排序减半（不剔除）。nil = 内置默认
	// （node_modules/.git/target 等）；显式空数组 = 关闭降权。
	NoiseDirs []string `mapstructure:"noise_dirs"`
	// MinAlignment 词汇对齐阈值（0~1，默认 0 = 只重排不过滤）：查询词与
	// 文件名+路径的对齐率低于该值的结果被丢弃，防止弱匹配打爆上下文。
	MinAlignment float64 `mapstructure:"min_alignment"`
}

// Everything 单页返回条数的默认值与硬上限：默认值可由 everything.max_results 调整，
// 硬上限对配置与 agent 参数一视同仁（单次响应条数封顶，防止打爆上下文），
// 需要更多结果时用 file_search 的 page 翻页而不是调大条数。
const (
	EverythingMaxResultsDefault = 10
	EverythingMaxResultsHardCap = 20
)

// ClampMaxResults 把单页返回条数收敛到 [1, EverythingMaxResultsHardCap]：
// <=0 取默认值，超过硬上限收敛到硬上限。
func ClampMaxResults(n int) int {
	if n <= 0 {
		return EverythingMaxResultsDefault
	}
	if n > EverythingMaxResultsHardCap {
		return EverythingMaxResultsHardCap
	}
	return n
}

// ── CleanFetch 配置 ──

type CleanFetchConfig struct {
	Enabled         bool   `mapstructure:"enabled"`           // URL 抓取开关（默认 false）；cleanfetch 引用读取始终可用
	FileOutputDir   string `mapstructure:"file_output_dir"`   // 大文本文件输出目录（默认 exe 同目录 fetchdata/）
	FileTTL         int    `mapstructure:"file_ttl_hours"`    // 文件保留时长（小时），默认 24
	MaxInlineLines  int    `mapstructure:"max_inline_lines"`  // 内联返回最大行数（默认 100）
	MaxInlineChars  int    `mapstructure:"max_inline_chars"`  // 内联返回最大字符数（默认 0 = 不限）
	TimeoutSec      int    `mapstructure:"timeout_sec"`       // 单个 URL 整条抓取链预算（秒），默认 30
	TotalTimeoutSec int    `mapstructure:"total_timeout_sec"` // 整个 cleanfetch 调用的总预算（秒），默认 20；每条 URL 独立预算后无需堆到 30
	MaxFetchSizeMB  int    `mapstructure:"max_fetch_size_mb"` // 最大抓取文件大小（MB），HEAD 预检用，默认 10
	UseSystemProxy  bool   `mapstructure:"use_system_proxy"`  // 自动使用系统代理（默认 false）
	AutoProxy       *bool  `mapstructure:"auto_proxy"`        // 原生抓取是否自动跟随全局代理（默认 true）
	MaxRetries      int    `mapstructure:"max_retries"`       // 最大重试次数（默认 1；上游对 429/502/503 与传输错误重试）
}

// OutputDir resolves the directory shared by cleanfetch files and smartsearch dumps.
func (c CleanFetchConfig) OutputDir() string {
	if c.FileOutputDir != "" {
		return c.FileOutputDir
	}
	return filepath.Join(ExeBaseDir(), "fetchdata")
}

// OutputTTL resolves the retention time for regular cleanfetch output files.
func (c CleanFetchConfig) OutputTTL() time.Duration {
	if ttl := time.Duration(c.FileTTL) * time.Hour; ttl > 0 {
		return ttl
	}
	return 24 * time.Hour
}

// AutoProxyEnabled 报告原生 cleanfetch 是否自动跟随全局代理，默认开启。
func (c CleanFetchConfig) AutoProxyEnabled() bool {
	return c.AutoProxy == nil || *c.AutoProxy
}

// URLTimeout 返回单个 URL 整条抓取链的预算，未配置或非正数取默认 30s。
// 这条链包括 HEAD 预检、本地 webfetch/Jina 与远端 mcphub/供应商 fallback；
// 只限制其中一段会让各段超时相加。
func (c CleanFetchConfig) URLTimeout() time.Duration {
	if c.TimeoutSec > 0 {
		return time.Duration(c.TimeoutSec) * time.Second
	}
	return 30 * time.Second
}

// TotalTimeout 返回整个 cleanfetch 调用的总预算，未配置或非正数取默认 20s。
// 每条 URL 各持一份预算并并发执行，批量调用的墙钟由最慢的一条决定；20s
// 足够覆盖 10s 单条预算加收尾，不再把总预算堆到 30s。
func (c CleanFetchConfig) TotalTimeout() time.Duration {
	if c.TotalTimeoutSec > 0 {
		return time.Duration(c.TotalTimeoutSec) * time.Second
	}
	return 20 * time.Second
}

// TraceDumpConfig controls the rotating per-tool trace log. The normal
// structured log keeps error summaries; this file keeps the full span chain
// with per-stage durations and is written only when Enabled is true.
type TraceDumpConfig struct {
	Enabled    bool   `mapstructure:"enabled"`      // 总开关（默认 false）
	Dir        string `mapstructure:"dir"`          // 输出目录，默认 <cache dir>/traces
	FileName   string `mapstructure:"file_name"`    // 文件名，默认 trace.log
	MaxSizeMB  int    `mapstructure:"max_size_mb"`  // 单文件上限（MB），默认 20
	MaxBackups int    `mapstructure:"max_backups"`  // 保留的历史文件数，默认 5
	MaxAgeDays int    `mapstructure:"max_age_days"` // 历史文件保留天数，默认 7
}

// TraceDumpEnabled reports whether the rotating trace chain log is on.
func (c TraceDumpConfig) TraceDumpEnabled() bool { return c.Enabled }

// SiteFetchConfig 站点特判抓取（Wikipedia/GitHub/StackExchange/arXiv）的
// 预算与 no-proxy 黑名单。域名级 TLS 超时只付一次代价，后续按代理状态跳过。
type SiteFetchConfig struct {
	BlocklistFile string   `mapstructure:"blocklist_file"`  // JSON 黑名单路径；缺省 data/sitefetch_no_proxy.json
	NoProxyHosts  []string `mapstructure:"no_proxy_hosts"`  // 启动即生效的初始域名（支持 *.example.com）
	FailureTTLMin int      `mapstructure:"failure_ttl_min"` // 运行时失败负缓存 TTL（分钟），默认 30
}

// ── PDF 解析配置 ──

type PDFParserConfig struct {
	Enabled         bool   `mapstructure:"enabled"`           // 总开关（默认 false）
	MaxPages        int    `mapstructure:"max_pages"`         // 远程/无 Token 文本提取的页数上限（默认 20）；本地精准归档以整本为目标
	MinerUToken     string `mapstructure:"mineru_token"`      // MinerU API Token（本地精准归档及远程精准解析需要）
	MinerUModel     string `mapstructure:"mineru_model"`      // 模型版本: pipeline(默认) / vlm
	MinerUOcr       bool   `mapstructure:"mineru_ocr"`        // OCR 识别（默认 false）
	MinerUFormula   *bool  `mapstructure:"mineru_formula"`    // 公式识别（nil=默认 true）
	MinerUTable     *bool  `mapstructure:"mineru_table"`      // 表格识别（nil=默认 true）
	MinerULang      string `mapstructure:"mineru_lang"`       // 文档语言（默认 ch）
	MinerURemotePDF bool   `mapstructure:"mineru_remote_pdf"` // 远程 PDF URL 走 MinerU 精准 API（默认 true；false 则远程不走精准 API；本地精准归档不受此开关影响）
	// MinerUPageLimit 精准 API 单任务页数上限（默认 600，对齐 MinerU 官方限制）。
	// 请求页码超出该上限时触发本地 qpdf 裁切后分批上传，而不是直接拒绝。
	MinerUPageLimit int `mapstructure:"mineru_page_limit"`
	// MinerUPageBatchSize 本地裁切后的自动分批大小：0 = 不分批（超出单任务上限即拒绝）；
	// 10-200 = 每批页数，超出上限的页码切成多个任务串行提交（MinerU 免费档每天 1,000 页最高优先级，不并发）。
	// 1-9 视为 0，超过 200 收敛到 200。
	MinerUPageBatchSize int `mapstructure:"mineru_page_batch_size"`
	// MinerUPageBudget 单次 pdf_parser 调用允许 MinerU 解析的页数预算（跨分批累计）。
	// 0 = 默认等于 mineru_page_limit（即一次调用最多消耗一个单任务的页数额度）；
	// 正数可放宽（如 1200 允许两批）或收紧。预算耗尽时返回已解析部分并提示续读页码。
	MinerUPageBudget int `mapstructure:"mineru_page_budget"`

	// OCRProviders 云端 PDF OCR 供应商优先级。空 = 按 mineru → llamaparse
	// 的旧行为顺序（仅在配置了对应 Token/OCR 时启用）。额度耗尽的供应商
	// 会在发请求前跳过，自动尝试下一个。
	OCRProviders []string `mapstructure:"ocr_providers"`

	// LlamaParse（LlamaCloud）精准解析供应商。
	LlamaParse LlamaParseConfig `mapstructure:"llamaparse"`

	// PDFium 可选动态库文本后端（实验性）。省略 enabled 时自动检测，
	// 库不存在则保持默认纯 Go 行为。
	PDFium PDFiumConfig `mapstructure:"pdfium"`
}

// LlamaParseConfig 控制 LlamaParse v2 Parse API 供应商。
// 免费档每月 10,000 credits；Cost-effective 每页 3 credits。
type LlamaParseConfig struct {
	Token   string `mapstructure:"token"`   // 或环境变量 LLAMA_CLOUD_API_KEY / LLAMAPARSE_TOKEN
	Tier    string `mapstructure:"tier"`    // fast / cost_effective(默认) / agentic / agentic_plus
	Version string `mapstructure:"version"` // 默认 latest；生产建议固定日期版本
	// MonthlyCredits 本端每月 credits 上限：省略 = 10000（免费档）；
	// 0 或负数 = 不限制（显式承担超额费用）。
	MonthlyCredits *int `mapstructure:"monthly_credits"`
	// ReserveCredits 每次请求保留的安全余量（credits），默认 0。
	ReserveCredits int `mapstructure:"reserve_credits"`
	// StatePath 月度账本落盘路径；空 = exe 同目录 data/llamaparse-quota.json。
	StatePath string `mapstructure:"state_path"`
	// RemotePDF 远程 PDF URL 走 source_url，默认 true。
	RemotePDF *bool `mapstructure:"remote_pdf"`
	// DisableCache 关闭 LlamaParse 48h 结果缓存，默认 false。
	DisableCache bool `mapstructure:"disable_cache"`
	// TimeoutSec 单次 HTTP 请求超时（上传/创建/轮询），默认 180 秒。
	// 大文件上传慢时调大；超时可与上游 413/处理超时区分归因。
	TimeoutSec int `mapstructure:"timeout_sec"`
	// MaxWaitSec 单任务最长等待时间，默认 600 秒。
	// 任务已受理但超过该时间仍在排队/解析，归因为服务端处理慢。
	MaxWaitSec int `mapstructure:"max_wait_sec"`
}

// PDFiumConfig 控制可选的 PDFium 动态库文本后端。
// 动态库按需懒加载；Win/Linux 默认在 exe 目录、配置目录查找
// pdfium.dll / libpdfium.so。
type PDFiumConfig struct {
	// Enabled 三态开关：nil=自动检测（动态库存在则启用 fallback）；
	// true=强制启用；false=关闭。
	Enabled *bool  `mapstructure:"enabled"`
	Path    string `mapstructure:"path"` // 相对路径（按搜索目录解析）或绝对路径；空=平台默认文件名
	Mode    string `mapstructure:"mode"` // fallback（默认：本地库失败后试一次）/ primary（优先 PDFium）
}

// IsEnabled 返回是否应构造 PDFium 后端。零值（nil）为自动检测：
// 构造后仍由懒加载器在首次使用时检查动态库是否存在。
func (c PDFiumConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// Explicit 报告用户是否显式设置了 enabled（用于区分「自动检测」与「强制启用」）。
func (c PDFiumConfig) Explicit() bool { return c.Enabled != nil }

// GetMode 返回归一化后的 PDFium 接入模式，未知值按 fallback 处理。
func (c PDFiumConfig) GetMode() string {
	if strings.EqualFold(strings.TrimSpace(c.Mode), "primary") {
		return "primary"
	}
	return "fallback"
}

// GetMaxPages 返回省略 pages 时一次最多解析的页数，默认 20。
func (c PDFParserConfig) GetMaxPages() int {
	if c.MaxPages > 0 {
		return c.MaxPages
	}
	return 20
}

// MinerUEnabled 返回是否需要初始化 MinerU 客户端。
// 有 Token（远程精准 API）或开启 OCR（扫描件回退）时启用。
func (c PDFParserConfig) MinerUEnabled() bool {
	return c.MinerUToken != "" || c.MinerUOcr
}

// MinerUOCREnabled 返回是否启用 MinerU OCR 回退（本地 PDF 库读不到文本时使用）。
func (c PDFParserConfig) MinerUOCREnabled() bool {
	return c.MinerUOcr
}

// GetMinerUModel 返回模型版本（默认 pipeline）。
func (c PDFParserConfig) GetMinerUModel() string {
	if c.MinerUModel != "" {
		return c.MinerUModel
	}
	return "pipeline"
}

// GetMinerULang 返回文档语言（默认 ch）。
func (c PDFParserConfig) GetMinerULang() string {
	if c.MinerULang != "" {
		return c.MinerULang
	}
	return "ch"
}

// GetMinerUFormula 返回公式识别开关（默认 true）。
func (c PDFParserConfig) GetMinerUFormula() bool {
	if c.MinerUFormula != nil {
		return *c.MinerUFormula
	}
	return true
}

// GetMinerUTable 返回表格识别开关（默认 true）。
func (c PDFParserConfig) GetMinerUTable() bool {
	if c.MinerUTable != nil {
		return *c.MinerUTable
	}
	return true
}

// GetMinerUPageLimit 返回精准 API 单任务页数上限（默认 600，对齐 MinerU 官方限制）。
func (c PDFParserConfig) GetMinerUPageLimit() int {
	if c.MinerUPageLimit > 0 {
		return c.MinerUPageLimit
	}
	return 600
}

// GetMinerUPageBatchSize 返回本地裁切后的自动分批大小；0 = 不分批。
// 1-9 视为 0，超过 200 收敛到 200（分批的意义在于控制单任务与额度节奏，
// 更大的批次没有意义，交给 mineru_page_limit 表达）。
func (c PDFParserConfig) GetMinerUPageBatchSize() int {
	switch {
	case c.MinerUPageBatchSize >= 200:
		return 200
	case c.MinerUPageBatchSize >= 10:
		return c.MinerUPageBatchSize
	default:
		return 0
	}
}

// GetMinerUPageBudget 返回单次调用的 MinerU 页数预算；0 = 等于单任务页数上限。
func (c PDFParserConfig) GetMinerUPageBudget() int {
	if c.MinerUPageBudget > 0 {
		return c.MinerUPageBudget
	}
	return c.GetMinerUPageLimit()
}

// OCRProviderOrder 返回云端 PDF OCR 供应商的尝试顺序。
// 未显式配置时保持旧行为：MinerU 在前、LlamaParse 在后；只列出已启用的供应商。
func (c PDFParserConfig) OCRProviderOrder() []string {
	if len(c.OCRProviders) > 0 {
		out := make([]string, 0, len(c.OCRProviders))
		seen := make(map[string]bool, len(c.OCRProviders))
		for _, raw := range c.OCRProviders {
			name := normalizeOCRProvider(raw)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
		return out
	}
	var out []string
	if c.MinerUEnabled() {
		out = append(out, "mineru")
	}
	if c.LlamaParse.Enabled() {
		out = append(out, "llamaparse")
	}
	return out
}

func normalizeOCRProvider(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mineru":
		return "mineru"
	case "llama", "llamaparse", "llama_parse", "llama-parse", "llama cloud", "llamacloud":
		return "llamaparse"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// Enabled 返回是否配置了 LlamaParse Token。
func (c LlamaParseConfig) Enabled() bool { return c.EffectiveToken() != "" }

// EffectiveToken 优先使用配置值，其次读取 LlamaIndex 官方环境变量。
func (c LlamaParseConfig) EffectiveToken() string {
	if v := strings.TrimSpace(c.Token); v != "" {
		return v
	}
	for _, key := range []string{"LLAMA_CLOUD_API_KEY", "LLAMAPARSE_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}

// GetTier 返回规范化档位，未知值回落 cost_effective。
func (c LlamaParseConfig) GetTier() string {
	switch strings.ToLower(strings.TrimSpace(c.Tier)) {
	case "fast":
		return "fast"
	case "agentic":
		return "agentic"
	case "agentic_plus", "agentic-plus", "agenticplus":
		return "agentic_plus"
	case "cost_effective", "cost-effective", "costeffective", "":
		return "cost_effective"
	default:
		return "cost_effective"
	}
}

// CreditsPerPage 返回当前档位的每页 credits（与 LlamaParse 定价一致）。
func (c LlamaParseConfig) CreditsPerPage() int {
	switch c.GetTier() {
	case "fast":
		return 1
	case "agentic":
		return 10
	case "agentic_plus":
		return 25
	default:
		return 3
	}
}

// GetVersion 返回解析版本，默认 latest。
func (c LlamaParseConfig) GetVersion() string {
	if v := strings.TrimSpace(c.Version); v != "" {
		return v
	}
	return "latest"
}

// GetMonthlyCredits 返回本端每月 credits 上限。
// 省略 = 10000（免费档）；0 或负数 = 不限制。
func (c LlamaParseConfig) GetMonthlyCredits() int {
	if c.MonthlyCredits == nil {
		return 10000
	}
	if *c.MonthlyCredits <= 0 {
		return -1
	}
	return *c.MonthlyCredits
}

// GetReserveCredits 返回每次请求保留的安全余量，默认 0。
func (c LlamaParseConfig) GetReserveCredits() int {
	if c.ReserveCredits > 0 {
		return c.ReserveCredits
	}
	return 0
}

// GetTimeout 返回单次 HTTP 请求超时，默认 180 秒。
func (c LlamaParseConfig) GetTimeout() time.Duration {
	if c.TimeoutSec > 0 {
		return time.Duration(c.TimeoutSec) * time.Second
	}
	return 180 * time.Second
}

// GetMaxWait 返回单任务最长等待时间，默认 600 秒。
func (c LlamaParseConfig) GetMaxWait() time.Duration {
	if c.MaxWaitSec > 0 {
		return time.Duration(c.MaxWaitSec) * time.Second
	}
	return 600 * time.Second
}

// GetStatePath 返回月度账本路径；空 = exe 同目录 data/llamaparse-quota.json。
func (c LlamaParseConfig) GetStatePath() string {
	if v := strings.TrimSpace(c.StatePath); v != "" {
		return v
	}
	return filepath.Join(ExeBaseDir(), "data", "llamaparse-quota.json")
}

// RemotePDFEnabled 返回远程 PDF URL 是否走 LlamaParse，默认 true。
func (c LlamaParseConfig) RemotePDFEnabled() bool {
	return c.RemotePDF == nil || *c.RemotePDF
}

// ── 代理配置 ──
// 默认自动检测系统代理（读取 Windows 注册表 / 环境变量）。
// Clash、V2rayN 等代理软件开启系统代理后无需手动配置即可生效。
// 显式设置 enabled: false 可关闭代理；显式设置 enabled: true 使用 endpoint。

type ProxyConfig struct {
	Enabled  bool   `mapstructure:"enabled"`  // 显式启用代理（默认 false，未设置时自动检测）
	Endpoint string `mapstructure:"endpoint"` // 代理地址（默认 http://127.0.0.1:7897")
	// APIProviders 控制 API 供应商上游请求（baidu/tavily/exa/anysearch/doubao/yuanbao/firecrawl/youcom/LLM 等）
	// 是否走代理。默认 false = 强制直连：显式置空 transport 的 Proxy，不吃
	// HTTP(S)_PROXY 等环境变量，避免本机代理环境静默劫持供应商请求。
	// true 时按 enabled/endpoint/自动检测的同一套解析走代理。
	APIProviders bool `mapstructure:"api_providers"`
	autoDisabled bool // Load() 中设置：用户显式 enabled: false 时为 true，跳过自动检测
}

// EnabledSetting returns nil for automatic detection, true for explicit proxy
// activation and false for explicit disabling.
func (c ProxyConfig) EnabledSetting() *bool {
	if c.autoDisabled {
		return new(false)
	}
	if c.Enabled {
		return new(true)
	}
	return nil
}

// SetEnabled applies the startup interpretation of the optional proxy switch.
func (c *ProxyConfig) SetEnabled(enabled *bool) {
	c.Enabled = enabled != nil && *enabled
	c.autoDisabled = enabled != nil && !*enabled
}

// UpstreamResolver 返回 API 供应商上游请求使用的代理解析器。
// api_providers 未启用时返回 nil（调用方据此强制直连）；启用时与引擎层
// 共用同一套 enabled/endpoint/自动检测解析。
func (c ProxyConfig) UpstreamResolver() proxy.ProxyResolver {
	if !c.APIProviders {
		return nil
	}
	return c.ProxyResolver()
}

// GetProxyEndpoint 返回代理端点地址。
// 显式 enabled: true 时返回配置的 endpoint；
// 显式 enabled: false 时返回空字符串（禁用代理）；
// 未显式设置时自动检测系统代理，检测到则返回代理地址，否则返回空字符串。
func (c ProxyConfig) GetProxyEndpoint() string {
	// 显式禁用
	if c.autoDisabled {
		return ""
	}
	// 显式启用，使用配置的 endpoint
	if c.Enabled {
		if c.Endpoint != "" {
			return c.Endpoint
		}
		return "http://127.0.0.1:7897"
	}
	// 未显式设置 → 自动检测系统代理
	if ep := proxy.DetectSystemProxy(); ep != "" {
		return ep
	}
	return ""
}

// ProxyResolver 返回动态代理解析函数。
// 每次请求时实时获取当前代理端点，支持运行时代理开关切换。
// 显式禁用时返回 nil；显式启用时返回固定端点；未设置时返回自动检测函数。
func (c ProxyConfig) ProxyResolver() proxy.ProxyResolver {
	// 显式禁用
	if c.autoDisabled {
		return nil
	}
	// 显式启用，返回固定端点
	if c.Enabled {
		ep := c.Endpoint
		if ep == "" {
			ep = "http://127.0.0.1:7897"
		}
		return func() string { return ep }
	}
	// 未显式设置 → 返回自动检测函数（每次请求实时解析）
	return func() string { return proxy.DetectSystemProxy() }
}

// NeedsProxy 返回是否需要初始化代理相关引擎。
// 显式 enabled: false 时不需要；其他情况始终初始化（由 resolver 在请求时决定是否走代理）。
func (c ProxyConfig) NeedsProxy() bool {
	return !c.autoDisabled
}

// ── 其他子配置 ──

type LLMConfig struct {
	BaseURL string `mapstructure:"base_url"`
	APIKey  string `mapstructure:"api_key"`
	ModelId string `mapstructure:"model_id"`
	// SummaryProgressInterval 摘要流式进度推送的最小间隔（秒），默认 1。
	SummaryProgressInterval int `mapstructure:"summary_progress_interval"`
	// TimeoutSec 单次 LLM 调用（含流式全程）的整体超时（秒），默认 60。
	// 超时按「摘要失败」处理，搜索工具回退原始结果；替代共享 HTTP 客户端的固定 30s。
	TimeoutSec int `mapstructure:"timeout_sec"`
}

// GetSummaryProgressInterval 返回摘要进度推送最小间隔；未配置或非正值默认 1s。
func (c LLMConfig) GetSummaryProgressInterval() time.Duration {
	if c.SummaryProgressInterval <= 0 {
		return time.Second
	}
	return time.Duration(c.SummaryProgressInterval) * time.Second
}

// GetTimeout 返回单次 LLM 调用的整体超时；未配置或非正值默认 60s。
func (c LLMConfig) GetTimeout() time.Duration {
	if c.TimeoutSec <= 0 {
		return 60 * time.Second
	}
	return time.Duration(c.TimeoutSec) * time.Second
}

type CacheConfig struct {
	Enabled         *bool  `mapstructure:"enabled"`          // 缓存总开关（默认 nil = 关闭；显式 true 启用并按 storage_path 或默认路径建库）
	StoragePath     string `mapstructure:"storage_path"`     // SQLite 数据库文件存储路径（空 = exe 同目录 cache/websearch-cache.db）
	CleanupInterval int    `mapstructure:"cleanup_interval"` // 清理间隔（分钟），默认30分钟，最大360分钟
	// MaxOpenConns SQLite 连接池上限，默认 2；<=0 取默认，超过 32 按 32 处理。
	// 每条连接自带一份页缓存（SQLite 默认 2 MB），调大等于放宽常驻内存。
	MaxOpenConns int `mapstructure:"max_open_conns"`
}

// GetMaxOpenConns 返回缓存库连接池上限（0/负值 = 用 cache 包内默认）。
func (c CacheConfig) GetMaxOpenConns() int { return normalizeMaxOpenConns(c.MaxOpenConns) }

// maxSQLiteOpenConns SQLite 连接池上限的硬顶。三个库（cache / search_history /
// dashboard 遥测）各按需取值，这里只防误配把文件句柄与页缓存打满；
// 正常部署远达不到，用户仍可在 1..32 内自由调整。
const maxSQLiteOpenConns = 32

// normalizeMaxOpenConns 归一化连接池上限：0/负值统一为 0（由各库按自身默认解析），
// 超过硬顶按硬顶截断，其余原样透传。
func normalizeMaxOpenConns(n int) int {
	switch {
	case n <= 0:
		return 0
	case n > maxSQLiteOpenConns:
		return maxSQLiteOpenConns
	default:
		return n
	}
}

// DashboardConfig controls the local-only observability dashboard. It does not
// enable active provider probes; all health observations come from real calls.
type DashboardConfig struct {
	overlayPath     string
	overlaySettings map[string]struct{}
	Enabled         bool   `mapstructure:"enabled"`
	StoragePath     string `mapstructure:"storage_path"`
	RetentionDays   int    `mapstructure:"retention_days"`
	// MaxOpenConns 遥测库（dashboard storage_path）连接池上限，默认 1；
	// <=0 取默认，超过 32 按 32 处理。
	MaxOpenConns int `mapstructure:"max_open_conns"`
	// ClientProjects supplies explicit project labels for clients without per-request headers.
	ClientProjects map[string]string `mapstructure:"client_projects"`
	SecretsPath    string            `mapstructure:"secrets_path"`
	// ConfigPath 指定控制中心独立配置文件（dashboard.yaml）。空 = 主配置
	// 同目录的 dashboard.yaml；也可用环境变量 WEBSEARCH_DASHBOARD_CONFIG 覆盖。
	// 独立文件按字段覆盖主配置的 dashboard: 块，删除该文件即完整回退。
	ConfigPath string `mapstructure:"config_path"`
	// AllowedNetworks 显式放行可「查看」控制台的来源网段（CIDR，如 192.168.1.0/24）。
	// 空列表 = 仅本机 loopback 可访问；不授予写权限。
	AllowedNetworks []string `mapstructure:"allowed_networks"`
	// WriteAllowedNetworks permits runtime actions and authenticated administrative writes from explicit IPs/CIDRs.
	// Empty lists or invalid entries fail closed to loopback-only writes.
	WriteAllowedNetworks []string `mapstructure:"write_allowed_networks"`
	// Shortcut 控制快捷方式落位行为（Windows）：desktop（默认，桌面）/
	// start（开始菜单，可在开始屏幕搜索并手动固定）/ both / off（不创建并
	// 删除已知位置）。start/open/install 都会按当前配置与 exe 路径校正
	// .lnk；uninstall 始终清理全部已知位置。
	Shortcut string `mapstructure:"shortcut"`
	// AdminPassword 是写操作（设置/密钥/重启/备份恢复/额度账本）的口令，必须在
	// dashboard.yaml 显式配置。出于安全考虑它不在控制台设置页的白名单里，也不能
	// 写入 secrets 覆盖文件——即 WebUI 永远无法读取或修改它。二选一：明文或
	// SHA-256 十六进制（admin_password_sha256 = sha256(明文) 的小写十六进制）。
	// AdminUsername 是可选的管理员用户名：仅当显式配置时，写请求才必须携带
	// 匹配的 X-Admin-User 头（常量时间比较）；未配置 = 不做任何用户名检查
	// （与口令-only 行为一致）。和口令一样只能配在 dashboard.yaml，
	// WebUI 无法读取或修改。
	AdminUsername       string           `mapstructure:"admin_username"`
	AdminPassword       string           `mapstructure:"admin_password"`
	AdminPasswordSHA256 string           `mapstructure:"admin_password_sha256"`
	Suspension          SuspensionConfig `mapstructure:"suspension"`
	Quotas              QuotasConfig     `mapstructure:"quotas"`
	// UI 选择控制中心前端。零值 = 使用二进制内嵌的默认前端；dir 指向
	// 外部静态目录时整体替换内置界面，供二次开发与定制。
	UI DashboardUIConfig `mapstructure:"ui"`
	// Brand 允许自托管用户自定义控制台的标题与 logo（更开放：打自己的牌子）。
	// 空值 = 内置默认品牌；旧配置文件没有该块时完全兼容。
	Brand BrandConfig `mapstructure:"brand"`
}

// DashboardUIConfig 控制控制中心前端的来源。
type DashboardUIConfig struct {
	// Enabled 控制是否挂载 /dashboard/ 前端；nil 或 true = 启用，
	// false = 只保留 /__admin/api/，不提供页面与静态资源。
	// 关闭页面不会从二进制移除已嵌入的资产；极限体积需使用 no_ui 构建标签。
	Enabled *bool `mapstructure:"enabled"`
	// Dir 是包含 index.html 的外部 UI 目录；空值 = 内嵌前端。
	// 相对路径按主 config.yaml 所在目录解析。目录内容原样按同源静态资源
	// 提供（文件变更刷新即生效，切换目录需重启）。外挂 UI 通过
	// /__admin/api/ 使用控制中心 API。
	Dir string `mapstructure:"dir"`
}

// IsEnabled 返回控制中心前端是否启用；零值按启用处理，兼容旧配置。
func (u DashboardUIConfig) IsEnabled() bool {
	return u.Enabled == nil || *u.Enabled
}

// BrandConfig 控制控制台的品牌呈现。
type BrandConfig struct {
	// Title 覆盖侧栏与浏览器标签页标题，默认 "WebSearch 控制中心"。
	Title string `mapstructure:"title"`
	// Logo 指向 logo 图片：http(s) URL 原样使用；本地文件路径经
	// /__admin/api/brand/logo 端点提供（仅限控制台同一访问边界）。
	// 空值 = 内置默认 logo。支持绝对路径或相对 config.yaml 所在目录。
	Logo string `mapstructure:"logo"`
	// Theme 内置主题预设：green（默认，绿色办公）/ blue（蓝白科技）/
	// mono（黑白灰度立体）。只影响 WebUI 与桌面快捷方式图标配色。
	Theme string `mapstructure:"theme"`
	// Accent 自定义主色（#RGB / #RRGGBB），设置后覆盖主题预设的主色。
	Accent string `mapstructure:"accent"`
	// Icon 自定义快捷方式图标（.ico 文件路径）。空 = 按主题内置图标；
	// start/open/install 会校验图标内容，变化时落盘带内容哈希的新文件名
	// 并重建快捷方式（绕开 Windows 图标缓存）。
	Icon string `mapstructure:"icon"`
	// Footer 控制页面底部的项目介绍（含 GitHub 项目链接）。nil/true =
	// 显示（默认）；false = 隐藏。零值兼容：旧配置无该字段时保持显示。
	Footer *bool `mapstructure:"footer"`
}

// GetFooter 报告是否显示页面底部项目介绍，默认启用（nil = true）。
func (b BrandConfig) GetFooter() bool {
	return b.Footer == nil || *b.Footer
}

// GetTitle 返回控制台标题，空值回退内置默认。
func (b BrandConfig) GetTitle() string {
	if t := strings.TrimSpace(b.Title); t != "" {
		return t
	}
	return "WebSearch 控制中心"
}

// GetTheme 返回主题预设名，非法值回退 green。
func (b BrandConfig) GetTheme() string {
	switch strings.ToLower(strings.TrimSpace(b.Theme)) {
	case "blue", "mono":
		return strings.ToLower(strings.TrimSpace(b.Theme))
	default:
		return "green"
	}
}

// GetAccent 返回合法的自定义主色（规范化为 #rrggbb）；未设置或非法时返回空。
func (b BrandConfig) GetAccent() string {
	s := strings.TrimSpace(b.Accent)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "#") {
		return ""
	}
	hex := strings.ToLower(s[1:])
	switch len(hex) {
	case 3: // #RGB → #rrggbb
		for _, c := range hex {
			if !isHexDigit(byte(c)) {
				return ""
			}
		}
		return "#" + string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	case 6:
		for i := 0; i < 6; i++ {
			if !isHexDigit(hex[i]) {
				return ""
			}
		}
		return "#" + hex
	default:
		return ""
	}
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f'
}

// QuotasConfig 控制 API 供应商的本地用量统计与上限。
// 用量本身来自遥测的真实调用记录（成功次数），不主动探测供应商。
type QuotasConfig struct {
	// Reset 自动重置周期：monthly（默认）/ weekly / daily / none（仅手动重置）。
	Reset string `mapstructure:"reset"`
	// ResetDay monthly 周期的每月重置日（1-28，默认 1）。
	ResetDay int `mapstructure:"reset_day"`
	// Limits 每供应商调用次数上限；未配置的供应商使用 DefaultQuotaLimit。
	Limits map[string]int `mapstructure:"limits"`
	// EnforceProviders opts named, keyed web search providers into routing hard limits.
	EnforceProviders []string `mapstructure:"enforce_providers"`
}

// QuotaSearchProviders lists the keyed search routes whose usage this process can account for.
func QuotaSearchProviders() []string {
	return []string{"anysearch", "baidu", "doubao", "exa", "keenable", "tavily", "tinyfish", "yuanbao"}
}

func (q QuotasConfig) Enforces(provider string) bool {
	for _, name := range q.EnforceProviders {
		if strings.EqualFold(strings.TrimSpace(name), provider) {
			return true
		}
	}
	return false
}

func (q QuotasConfig) HasSearchEnforcement() bool {
	for _, provider := range QuotaSearchProviders() {
		if q.Enforces(provider) {
			return true
		}
	}
	return false
}

// DefaultQuotaLimit 是未显式配置 limits 的供应商的默认上限（次/周期）。
const DefaultQuotaLimit = 1000

// GetReset 返回重置周期，空值回退 monthly；非法值也回退 monthly。
func (q QuotasConfig) GetReset() string {
	switch strings.ToLower(strings.TrimSpace(q.Reset)) {
	case "weekly", "daily", "none":
		return strings.ToLower(strings.TrimSpace(q.Reset))
	default:
		return "monthly"
	}
}

// GetResetDay 返回 monthly 周期的重置日，范围钳制到 1-28（默认 1）。
func (q QuotasConfig) GetResetDay() int {
	if q.ResetDay >= 1 && q.ResetDay <= 28 {
		return q.ResetDay
	}
	return 1
}

// GetLimit 返回供应商的上限；未配置时用 DefaultQuotaLimit。
func (q QuotasConfig) GetLimit(provider string) int {
	if v, ok := q.Limits[provider]; ok && v > 0 {
		return v
	}
	return DefaultQuotaLimit
}

// PeriodStart 返回 now 所在统计周期的起点（本地时区）；"none" 返回零值，
// 表示不做自动重置，只认手动重置。周期边界由调用方用于推进本地额度状态。
func (q QuotasConfig) PeriodStart(now time.Time) time.Time {
	y, m, d := now.Date()
	switch q.GetReset() {
	case "daily":
		return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	case "weekly":
		offset := (int(now.Weekday()) + 6) % 7 // 周一为一周起点
		return time.Date(y, m, d-offset, 0, 0, 0, 0, now.Location())
	case "none":
		return time.Time{}
	default: // monthly
		day := q.GetResetDay()
		if d >= day {
			return time.Date(y, m, day, 0, 0, 0, 0, now.Location())
		}
		return time.Date(y, m, day, 0, 0, 0, 0, now.Location()).AddDate(0, -1, 0)
	}
}

// NextReset 返回下一次自动重置时间；"none" 返回零值。
func (q QuotasConfig) NextReset(now time.Time) time.Time {
	if q.GetReset() == "none" {
		return time.Time{}
	}
	start := q.PeriodStart(now)
	switch q.GetReset() {
	case "daily":
		return start.AddDate(0, 0, 1)
	case "weekly":
		return start.AddDate(0, 0, 7)
	default: // monthly
		return start.AddDate(0, 1, 0)
	}
}

// OverlayOverridesSetting reports whether the standalone dashboard file supplied
// the effective value of an editable dashboard setting.
func (d DashboardConfig) OverlayOverridesSetting(path string) bool {
	_, present := d.overlaySettings[path]
	return present
}

// AdminPasswordConfigured 报告管理员口令是否已显式配置。
// 未配置时需管理员身份的端点禁用（返回 403），这是安全的默认。
func (d DashboardConfig) AdminPasswordConfigured() bool {
	return d.AdminPassword != "" || d.AdminPasswordSHA256 != ""
}

// GetMaxOpenConns 返回遥测库连接池上限（0/负值 = 用 telemetry 包内默认）。
func (d DashboardConfig) GetMaxOpenConns() int { return normalizeMaxOpenConns(d.MaxOpenConns) }

// GetShortcut 归一化快捷方式落位配置：desktop（默认）/ start / both / off。
// 非法值回退 desktop（向后兼容：旧配置无该字段 = 桌面快捷方式）。
func (d DashboardConfig) GetShortcut() string {
	switch strings.ToLower(strings.TrimSpace(d.Shortcut)) {
	case "start", "startmenu", "start-menu":
		return "start"
	case "both", "all":
		return "both"
	case "off", "none", "false", "disabled":
		return "off"
	default:
		return "desktop"
	}
}

// VerifyAdminPassword 以常量时间比较校验管理员口令，支持明文与 SHA-256 两种配置。
func (d DashboardConfig) VerifyAdminPassword(input string) bool {
	if input == "" {
		return false
	}
	if d.AdminPasswordSHA256 != "" {
		sum := sha256.Sum256([]byte(input))
		want := strings.ToLower(strings.TrimSpace(d.AdminPasswordSHA256))
		return subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(want)) == 1
	}
	return subtle.ConstantTimeCompare([]byte(input), []byte(d.AdminPassword)) == 1
}

// SuspensionConfig mirrors SearXNG's ban_time_on_fail / max_ban_time_on_fail /
// suspended_times knobs. Values are duration strings such as "5s", "10m",
// "1h", "24h" (or plain numbers, treated as seconds). The control center only
// reports suspension; it never skips a call.
type SuspensionConfig struct {
	BanTimeOnFail    string            `mapstructure:"ban_time_on_fail"`
	MaxBanTimeOnFail string            `mapstructure:"max_ban_time_on_fail"`
	SuspendedTimes   map[string]string `mapstructure:"suspended_times"`
}

type JinaConfig struct {
	APIKey  string `mapstructure:"api_key"`
	BaseURL string `mapstructure:"base_url"` // 默认 https://r.jina.ai
}

type LogConfig struct {
	MaxSize int `mapstructure:"max_size"` // 单个日志文件最大大小（MB），默认 1
	MaxAge  int `mapstructure:"max_age"`  // 日志保留天数，默认 1
}

// SmartSearchConfig smartsearch 工具高级配置。
type SmartSearchConfig struct {
	MaxSize            int                          `mapstructure:"max_size"`                // 全局最大结果数（按 score 排序后截断），0 = 不限
	FetchTopN          int                          `mapstructure:"fetch_top_n"`             // 服务端默认抓取正文条数（agent 未传 fetch_top_n 参数时生效），默认 0 = 与旧版一致不抓取；1-5 = 一次搜索即含正文
	ShowMeta           bool                         `mapstructure:"show_meta"`               // 输出中是否显示引擎来源和 score（默认 true）
	Enhance            *bool                        `mapstructure:"enhance"`                 // 是否启用 Wigolo 本地评分增强（RRF+词汇对齐+域名品质+多层 Boost），默认 true
	PrimarySourceBoost *bool                        `mapstructure:"primary_source_boost"`    // 数据/统计意图下的官方一手源加分（FirstData 式权威层级），默认 true
	RelevanceThreshold float64                      `mapstructure:"relevance_threshold"`     // 增强评分后的相关性阀值，低于此值丢弃（Top-1/每引擎保底），默认 0.05
	InlineMaxChars     int                          `mapstructure:"inline_max_chars"`        // 渲染响应内联字符上限，超限整体落盘临时文件（0 = 默认 32768，负数 = 禁用落盘）
	OffTopicGuard      string                       `mapstructure:"off_topic_guard"`         // off-topic 整桶守卫模式：shadow（默认，只记录不丢弃）/ enforce（拦截）/ off
	EngineTimeoutSec   int                          `mapstructure:"engine_timeout_sec"`      // 单引擎软超时（秒），默认 10；负数 = 只依赖请求 ctx 死线
	SuccessGraceSec    int                          `mapstructure:"success_grace_sec"`       // 首个非空成功结果后的宽限等待（秒），默认 4；负数 = 关闭（等全部引擎或软超时）
	FetchTopNBudgetSec int                          `mapstructure:"fetch_top_n_timeout_sec"` // fetch_top_n 正文补抓总预算（秒），默认 20；与父 ctx 取更短者
	ContentDedup       *bool                        `mapstructure:"content_dedup"`           // 正文近重复过滤（默认 true）
	MMR                MMRConfig                    `mapstructure:"mmr"`                     // MMR 多样性重排配置
	Engines            map[string]SmartSearchEngine `mapstructure:"engines"`                 // 按引擎名配置
}

// off-topic 整桶守卫三态（P1-7 回查处置，2026-10-06 用户拍板：默认 shadow）。
const (
	OffTopicGuardEnforce = "enforce" // 疑似诱饵整桶丢弃并透出失败清单（原行为，须显式开启）
	OffTopicGuardShadow  = "shadow"  // 照常计算回声率，疑似整桶只记失败清单与日志，结果保留
	OffTopicGuardOff     = "off"     // 完全关闭，不计算不记录
)

// OffTopicGuardMode 归一化 off-topic 守卫模式：省略（零值）与非法值按 shadow 处理
// （零值=安全默认：守卫阈值未实测校准前不主动丢整桶结果，shadow 记录为后续校准积累证据）。
func (c SmartSearchConfig) OffTopicGuardMode() string {
	switch c.OffTopicGuard {
	case OffTopicGuardEnforce:
		return OffTopicGuardEnforce
	case OffTopicGuardOff:
		return OffTopicGuardOff
	default:
		return OffTopicGuardShadow
	}
}

// defaultEngineTimeoutSec per-engine 软超时缺省值（秒）：
// 与 antirobot.Searcher 的默认单引擎预算一致，慢引擎不再拖住整次请求。
const defaultEngineTimeoutSec = 10

// defaultSuccessGraceSec 首个非空成功结果后的宽限等待缺省值（秒）。
const defaultSuccessGraceSec = 4

// defaultFetchTopNBudgetSec fetch_top_n 正文补抓总预算缺省值（秒）：
// 三条 sitefetch 按 6s 串行上界 18s，留 2s 余量。
const defaultFetchTopNBudgetSec = 20

// FetchTopNTimeout 返回正文补抓总预算：未配置或非正数取默认 20s。
// 始终保留上限，避免嵌套请求继承网关 120s 死线后无限等待。
func (c SmartSearchConfig) FetchTopNTimeout() time.Duration {
	if c.FetchTopNBudgetSec <= 0 {
		return defaultFetchTopNBudgetSec * time.Second
	}
	return time.Duration(c.FetchTopNBudgetSec) * time.Second
}

// EngineTimeout 返回 per-engine 软超时：未配置（零值）取默认 10s，
// 显式负数 = 关闭软超时（只依赖请求 ctx）。
func (c SmartSearchConfig) EngineTimeout() time.Duration {
	switch {
	case c.EngineTimeoutSec < 0:
		return 0
	case c.EngineTimeoutSec == 0:
		return defaultEngineTimeoutSec * time.Second
	default:
		return time.Duration(c.EngineTimeoutSec) * time.Second
	}
}

// SuccessGrace 返回首个非空成功结果后的宽限等待：未配置（零值）取默认 4s，
// 显式负数 = 关闭（等待全部引擎或各自软超时）。
func (c SmartSearchConfig) SuccessGrace() time.Duration {
	switch {
	case c.SuccessGraceSec < 0:
		return 0
	case c.SuccessGraceSec == 0:
		return defaultSuccessGraceSec * time.Second
	default:
		return time.Duration(c.SuccessGraceSec) * time.Second
	}
}

// defaultInlineMaxChars 渲染响应内联字符上限缺省值（约 32KB）。
const defaultInlineMaxChars = 32768

// InlineMaxCharsOrDefault 渲染响应的内联字符上限与落盘开关：
// 0 = 默认 32768；负数 = 禁用落盘（恒内联，旧版行为）；正数 = 自定义上限。
func (c SmartSearchConfig) InlineMaxCharsOrDefault() (limit int, enabled bool) {
	if c.InlineMaxChars < 0 {
		return 0, false
	}
	if c.InlineMaxChars == 0 {
		return defaultInlineMaxChars, true
	}
	return c.InlineMaxChars, true
}

// PrimarySourceBoostEnabled 数据/统计意图下的官方一手源加分开关，未配置时默认开启。
func (c SmartSearchConfig) PrimarySourceBoostEnabled() bool {
	return c.PrimarySourceBoost == nil || *c.PrimarySourceBoost
}

// ContentDedupEnabled 正文近重复过滤开关，未配置时默认开启。
func (c SmartSearchConfig) ContentDedupEnabled() bool {
	return c.ContentDedup == nil || *c.ContentDedup
}

// MMRConfig MMR（Maximal Marginal Relevance）多样性重排配置。
// 在评分流水线阀值过滤之后、maxSize 截断之前执行，
// 用于打散同一话题的多条高相似结果。
type MMRConfig struct {
	Enabled     bool    `mapstructure:"enabled"`      // MMR 重排开关（默认 true）
	Lambda      float64 `mapstructure:"lambda"`       // 相关性-多样性权衡系数 [0,1]，越高越偏相关性，默认 0.7
	TargetCount int     `mapstructure:"target_count"` // MMR 后的目标条数，0 = 跟随 max_size（全局 max_size > 0 时以此为上限；max_size 不限时与旧行为一致不额外截断）
}

// SmartSearchEngine 单引擎的 smartsearch 配置。
type SmartSearchEngine struct {
	MinScore float64 `mapstructure:"min_score"` // 最低相关性分数阀值，0 = 不过滤；引擎不支持 score 时忽略
	MaxSize  int     `mapstructure:"max_size"`  // 单引擎最大结果数，0 = 使用默认值 4
	Weight   float64 `mapstructure:"weight"`    // 引擎权重，影响 RRF 融合分（0 = 默认 1.0）
}

// ApipoolConfig apipool 模式配置。
type ApipoolConfig struct {
	Strategy string         `mapstructure:"strategy"` // "round-robin"(默认) / "priority" / "weighted"
	Engines  []string       `mapstructure:"engines"`  // 供应商优先级顺序（默认: anysearch, baidu, tavily, exa）
	Weights  map[string]int `mapstructure:"weights"`  // weighted 策略的供应商权重（单 Key 权重，实际权重按可用 Key 数累加）
	// MCPHubFallback 把 mcp_hub 托管 MCP 级联作为后备补充供应商：追加在已配置
	// 供应商之后、baidu_web 之前，无需 API Key，可提供额外匿名用量。
	// 显式在 engines 里写 mcphub 可自行决定其位置（默认关闭）。
	MCPHubFallback bool `mapstructure:"mcphub_fallback"`
	// MCPHubDedupe 让 mcphub 跳过于 apipool 已启用供应商同源的托管 server
	// （如 anysearch / exa），避免同一出口 IP 被重复计数触发限流。默认开启。
	MCPHubDedupe *bool `mapstructure:"mcphub_dedupe"`
}

// GetApipoolStrategy 返回 apipool 策略，默认 round-robin。
func (c ApipoolConfig) GetStrategy() string {
	switch strings.ToLower(c.Strategy) {
	case "priority":
		return "priority"
	case "weighted":
		return "weighted"
	default:
		return "round-robin"
	}
}

// GetEngines 返回供应商顺序，默认 anysearch → baidu → tavily → exa。
func (c ApipoolConfig) GetEngines() []string {
	if len(c.Engines) > 0 {
		engines := make([]string, len(c.Engines))
		for i, name := range c.Engines {
			engines[i] = strings.ToLower(strings.TrimSpace(name))
		}
		return engines
	}
	return []string{"anysearch", "baidu", "tavily", "exa"}
}

// DedupeMCPHubSources 报告是否要跳过于 apipool 同源的托管 server（默认跳过）。
func (c ApipoolConfig) DedupeMCPHubSources() bool {
	return c.MCPHubDedupe == nil || *c.MCPHubDedupe
}

// GetWeights 返回 weighted 策略的供应商权重（供应商名 → 单 Key 权重），
// 内置默认值可被配置覆盖；显式配置 0 表示该供应商不参与加权起始选择。
func (c ApipoolConfig) GetWeights() map[string]int {
	w := map[string]int{
		"anysearch": 30000,
		"baidu":     1500,
		"tavily":    1200,
		"exa":       1200,
		"doubao":    500,  // 火山免费档每月默认 500 积分
		"yuanbao":   0,    // 超出免费额度按量后付费，默认不参与加权起始选择
		"tinyfish":  1200, // 免费搜索 12000 次/天
		"keenable":  800,  // public 免 Key 档按 IP 限流，质量待长期观察
		"firecrawl": 800,  // 零 Key 档每月 1000 credits（按结果计），默认不进 hybrid
		"youcom":    500,  // 免费 MCP 档每天 100 次查询，默认不进 hybrid
	}
	maps.Copy(w, c.Weights)
	return w
}

// ── Config 方法 ──

// IsInternational 返回是否为海外网络环境。
func (c Config) IsInternational() bool {
	switch strings.ToLower(c.Network) {
	case "international", "intl":
		return true
	default:
		return false
	}
}

func (c Config) LLMEnabled() bool {
	return c.LLM.BaseURL != "" && c.LLM.APIKey != "" && c.LLM.ModelId != ""
}

func (c Config) CacheEnabled() bool {
	// 显式设置 enabled 字段时以该字段为准
	if c.Cache.Enabled != nil {
		return *c.Cache.Enabled
	}
	// 未显式设置时默认关闭（v3.5.0 起）：SQLite 缓存对轻量部署收益有限，
	// 需要缓存时在配置中显式 enabled: true（storage_path 未配置时用默认路径）
	return false
}

// ResourcesEnabled MCP Resource 观测是否启用：只读、无密钥、按需读取，
// 未显式配置时默认开启；客户端不需要观测时显式 mcp_resources: false 关闭。
func (c Config) ResourcesEnabled() bool {
	if c.MCPResources != nil {
		return *c.MCPResources
	}
	return true
}

// ProjectParamEnabled MCP 工具输入 Schema 是否暴露内部 project 参数。
// 未显式配置时默认开启（兼容既有客户端）；显式 false 时从全部工具 Schema
// 移除 project 字段，调用归属改由 X-WebSearch-Project 请求头提供。
func (c Config) ProjectParamEnabled() bool {
	if c.MCPProjectParam != nil {
		return *c.MCPProjectParam
	}
	return true
}

// GetCacheStoragePath 返回缓存 SQLite 数据库路径。
// 未配置时默认 exe 同目录的 cache 子目录（websearch-cache.db）。
func (c Config) GetCacheStoragePath() string {
	if c.Cache.StoragePath != "" {
		return c.Cache.StoragePath
	}
	return filepath.Join(ExeBaseDir(), "cache", "websearch-cache.db")
}

// GetYuanbaoStatePath 返回元宝月度调用计数的落盘路径。
// 默认放 exe 同目录 data/ 下，确保重启后仍能守住免费额度。
func (c Config) GetYuanbaoStatePath() string {
	if path := strings.TrimSpace(c.Yuanbao.StatePath); path != "" {
		return path
	}
	return filepath.Join(ExeBaseDir(), "data", "yuanbao-quota.json")
}

func (c Config) GetCleanupInterval() time.Duration {
	minutes := c.Cache.CleanupInterval
	if minutes <= 0 {
		minutes = 30
	}
	if minutes > 360 {
		minutes = 360
	}
	return time.Duration(minutes) * time.Minute
}

// SearchHistoryConfig 本地搜索历史（FTS5）。
// 默认关闭：零值不建库、不注册 search_history 工具（2026-10-24 拍板：新工具独立开关，默认关闭）。
type SearchHistoryConfig struct {
	Enabled       *bool  `mapstructure:"enabled"`        // 显式 true 启用并注册 search_history 工具
	StoragePath   string `mapstructure:"storage_path"`   // 默认 exe 同目录 history/search-history.db
	RetentionDays int    `mapstructure:"retention_days"` // 保留天数，默认 30；负值按默认处理
	// MaxOpenConns SQLite 连接池上限，默认 1；<=0 取默认，超过 32 按 32 处理。
	MaxOpenConns int `mapstructure:"max_open_conns"`
}

// GetMaxOpenConns 返回历史库连接池上限（0/负值 = 用 history 包内默认）。
func (c SearchHistoryConfig) GetMaxOpenConns() int { return normalizeMaxOpenConns(c.MaxOpenConns) }

// SearchHistoryEnabled 返回搜索历史总开关，默认关闭。
func (c Config) SearchHistoryEnabled() bool {
	return c.SearchHistory.Enabled != nil && *c.SearchHistory.Enabled
}

// GetSearchHistoryStoragePath 返回历史 SQLite 数据库路径。
// 未配置时默认 exe 同目录 history 子目录（search-history.db）。
func (c Config) GetSearchHistoryStoragePath() string {
	if c.SearchHistory.StoragePath != "" {
		return c.SearchHistory.StoragePath
	}
	return filepath.Join(ExeBaseDir(), "history", "search-history.db")
}

func (c Config) GetMode() string {
	switch strings.ToLower(c.Mode) {
	case ModeApipool:
		return ModeApipool
	case ModeTavily:
		return ModeTavily
	case ModeExa:
		return ModeExa
	case ModeAnysearch:
		return ModeAnysearch
	case ModeDoubao:
		return ModeDoubao
	case ModeYuanbao:
		return ModeYuanbao
	case ModeFirecrawl:
		return ModeFirecrawl
	case ModeYoucom:
		return ModeYoucom
	case ModeHybrid, "hybird":
		return ModeHybrid
	case ModeEngine:
		return ModeEngine
	case ModeMCPHub:
		return ModeMCPHub
	case ModeBaidu, "":
		return ModeBaidu
	default:
		return ModeBaidu
	}
}

// NeedsAPIKey 当前模式是否需要 API Key。
func (c Config) NeedsAPIKey() bool {
	switch c.GetMode() {
	case ModeEngine, ModeMCPHub, ModeFirecrawl, ModeYoucom:
		return false
	default:
		return true
	}
}

// GetRateLimitPerSec 返回每秒限流上限（默认 3）。
func (c Config) GetRateLimitPerSec() int {
	if c.RateLimit.PerSec > 0 {
		return c.RateLimit.PerSec
	}
	return 3
}

// GetRateLimitPerMin 返回每分钟限流上限（默认 60）。
func (c Config) GetRateLimitPerMin() int {
	if c.RateLimit.PerMin > 0 {
		return c.RateLimit.PerMin
	}
	return 60
}

// ── 配置加载 ──

func Load(configPath string) (*Config, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")

	// 优先使用环境变量指定的配置文件
	envConfigPath := os.Getenv("WEBSEARCH_CONFIG")
	if envConfigPath != "" {
		v.SetConfigFile(envConfigPath)
	} else if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.AddConfigPath(".")
		if exePath, err := os.Executable(); err == nil {
			if exeDir := filepath.Dir(exePath); exeDir != "" {
				v.AddConfigPath(exeDir)
			}
		}
	}

	err := v.ReadInConfig()
	if err != nil {
		return nil, fmt.Errorf("read config file failed: %w", err)
	}

	if cfgFile := v.ConfigFileUsed(); cfgFile != "" {
		configDir = filepath.Dir(cfgFile)
		configFile = cfgFile
	}

	conf, err := decodeMainConfig(v)
	if err != nil {
		return nil, err
	}
	dashboardExplicit = v.IsSet("dashboard.enabled")
	dashboardOverlayFile = ""
	conf.Dashboard.overlayPath = DashboardOverlayPath(conf)
	applyDashboardOverlay(conf, conf.Dashboard.overlayPath)
	applyDashboardSecretsAt(conf, conf.GetDashboardSecretsPath())
	return conf, nil
}

// SettingsFilePaths identifies the startup overlay and credentials file to keep during settings edits.
type SettingsFilePaths struct {
	Overlay string
	Secrets string
}

// SettingsFilePaths returns the overlay selected at startup and the credential
// file resolved by the running configuration.
func (c Config) SettingsFilePaths() SettingsFilePaths {
	return SettingsFilePaths{Overlay: c.Dashboard.overlayPath, Secrets: c.GetDashboardSecretsPath()}
}

// ErrSettingsPathsChanged reports a pending change that requires restarting before editing.
var ErrSettingsPathsChanged = errors.New("settings file paths changed")

func sameSettingsPath(a, b string) bool {
	left, leftErr := filepath.Abs(a)
	right, rightErr := filepath.Abs(b)
	return leftErr == nil && rightErr == nil && left == right
}

// DecodeSettingsCandidate evaluates configuration documents with the startup loader without
// changing the running process configuration, file selection or explicit dashboard flags.
func DecodeSettingsCandidate(main, overlay []byte, paths SettingsFilePaths) (*Config, error) {
	v := viper.New()
	v.SetConfigType("yaml")
	if err := v.ReadConfig(bytes.NewReader(main)); err != nil {
		return nil, err
	}
	conf, err := decodeMainConfig(v)
	if err != nil {
		return nil, err
	}
	if paths.Overlay != "" && !sameSettingsPath(DashboardOverlayPath(conf), paths.Overlay) {
		return nil, ErrSettingsPathsChanged
	}
	if overlay != nil {
		v := viper.New()
		v.SetConfigType("yaml")
		if err := v.ReadConfig(bytes.NewReader(overlay)); err != nil {
			return nil, err
		}
		if err := mergeDashboardOverlay(conf, v); err != nil {
			return nil, err
		}
	}
	if paths.Overlay != "" && !sameSettingsPath(conf.GetDashboardSecretsPath(), paths.Secrets) {
		return nil, ErrSettingsPathsChanged
	}
	if paths.Secrets != "" {
		applyDashboardSecretsAt(conf, paths.Secrets)
	}
	return conf, nil
}

func decodeMainConfig(v *viper.Viper) (*Config, error) {
	v.SetEnvPrefix("APP")
	v.AutomaticEnv()
	_ = v.BindEnv("baidu.api_key", "BAIDU_SK")
	_ = v.BindEnv("tavily.api_key", "TAVILY_SK")
	_ = v.BindEnv("exa.api_key", "EXA_API_KEY")
	_ = v.BindEnv("anysearch.api_key", "ANYSEARCH_API_KEY")
	_ = v.BindEnv("doubao.api_key", "DOUBAO_SEARCH_API_KEY")
	_ = v.BindEnv("yuanbao.api_key", "TENCENTCLOUD_WSA_APIKEY")
	_ = v.BindEnv("llm.base_url", "LLM_BASE_URL")
	_ = v.BindEnv("llm.api_key", "LLM_API_KEY")
	_ = v.BindEnv("pdf_parser.mineru_token", "MINERU_TOKEN")
	_ = v.BindEnv("academic.unpaywall_email", "UNPAYWALL_EMAIL")
	_ = v.BindEnv("academic.openalex_api_key", "OPENALEX_API_KEY")
	_ = v.BindEnv("language", "WEBCRAWLER_LANGUAGE")
	var conf Config
	if err := v.Unmarshal(&conf); err != nil {
		return nil, fmt.Errorf("配置解析失败,%w", err)
	}

	// ── 默认值 ──

	// 服务端口默认 8338：未配置时避免绑定到随机端口 :0，
	// 否则 daemon/CLI 与 agent 通过 http://127.0.0.1:{port}/__admin 访问端点会失败。
	if conf.Port <= 0 {
		conf.Port = 8338
	}

	// 监听地址默认只绑回环，避免局域网任意主机访问业务端点
	if conf.Host == "" {
		conf.Host = "127.0.0.1"
	}

	// API 上游超时默认 30s；显式 0 = 不设超时（有挂起风险，文档已注明）
	if !v.IsSet("upstream_timeout_sec") {
		conf.UpstreamTimeoutSec = 30
	} else if conf.UpstreamTimeoutSec < 0 {
		conf.UpstreamTimeoutSec = 30 // 负值视为无效，回退默认
	}

	if conf.Log.MaxSize <= 0 {
		conf.Log.MaxSize = 1
	}
	if conf.Log.MaxAge <= 0 {
		conf.Log.MaxAge = 1
	}

	// 语言模式：auto / zh / en，空值与未知值回退 auto（零值 = 安全默认，不要求迁移）；
	// auto 由 pkg/i18n 按系统语言适配，入口在 Load 之后调用 i18n.Configure 注入。
	conf.Language = i18n.Normalize(conf.Language)

	// Bing 默认开启
	if !v.IsSet("bing.enabled") {
		conf.Bing.Enabled = true
	}
	// DuckDuckGo 默认开启（需代理才能访问）
	if !v.IsSet("duckduckgo.enabled") {
		conf.DuckDuckGo.Enabled = true
	}
	// 学术引擎默认开启
	if !v.IsSet("academic.enabled") {
		conf.Academic.Enabled = true
	}
	if !v.IsSet("academic.bing_fallback") {
		conf.Academic.BingFallback = true
	}
	// 学术搜索评分增强默认开启，阀值比通用搜索更宽松
	if !v.IsSet("academic.enhance") {
		conf.Academic.Enhance = true
	}
	if conf.Academic.Threshold <= 0 {
		conf.Academic.Threshold = 0.02
	}
	// 网络区域默认 china
	if conf.Network == "" {
		conf.Network = "china"
	}

	// CleanFetch 默认值（Enabled 默认 false，旧配置不启用）
	if conf.CleanFetch.FileTTL <= 0 {
		conf.CleanFetch.FileTTL = 24
	}
	if conf.CleanFetch.MaxInlineLines <= 0 {
		conf.CleanFetch.MaxInlineLines = 100
	}
	if conf.CleanFetch.TimeoutSec <= 0 {
		conf.CleanFetch.TimeoutSec = 30
	}
	if conf.CleanFetch.TotalTimeoutSec <= 0 {
		conf.CleanFetch.TotalTimeoutSec = 20
	}
	if conf.CleanFetch.MaxFetchSizeMB <= 0 {
		conf.CleanFetch.MaxFetchSizeMB = 10
	}

	if conf.CleanFetch.MaxRetries <= 0 {
		conf.CleanFetch.MaxRetries = 1
	}

	if conf.TraceDump.Enabled {
		if conf.TraceDump.Dir == "" {
			conf.TraceDump.Dir = filepath.Join(filepath.Dir(conf.GetCacheStoragePath()), "traces")
		}
		if conf.TraceDump.FileName == "" {
			conf.TraceDump.FileName = "trace.log"
		}
		if conf.TraceDump.MaxSizeMB <= 0 {
			conf.TraceDump.MaxSizeMB = 20
		}
		if conf.TraceDump.MaxBackups <= 0 {
			conf.TraceDump.MaxBackups = 5
		}
		if conf.TraceDump.MaxAgeDays <= 0 {
			conf.TraceDump.MaxAgeDays = 7
		}
	}

	// 站点特判抓取的 no-proxy 黑名单：默认文件 + 30 分钟负缓存。
	if conf.SiteFetch.BlocklistFile == "" {
		conf.SiteFetch.BlocklistFile = "data/sitefetch_no_proxy.json"
	}
	if conf.SiteFetch.FailureTTLMin <= 0 {
		conf.SiteFetch.FailureTTLMin = 30
	}

	// MinerU 远程 PDF 精准解析默认开启（false 则远程 URL 一律不走 MinerU）
	if !v.IsSet("pdf_parser.mineru_remote_pdf") {
		conf.PDFParser.MinerURemotePDF = true
	}

	// Everything 文件检索默认值。无 enabled 开关：可用性完全由接入时探测决定
	// （首个 MCP 客户端接入时执行，避免与 Everything 自启动的时序竞争），
	// 探测不过则 file_search 工具不暴露。默认地址仅在 Windows 上注入——
	// Everything 是 Windows 软件，任何 Linux 发行版默认不启用（除非 WSL，
	// 用户显式配置 everything.url 指向 Windows 宿主）。
	if conf.Everything.URL == "" && runtime.GOOS == "windows" {
		conf.Everything.URL = "http://127.0.0.1:4180"
	}
	if conf.Everything.MaxResults <= 0 {
		conf.Everything.MaxResults = EverythingMaxResultsDefault
	}
	if conf.Everything.MaxResults > EverythingMaxResultsHardCap {
		conf.Everything.MaxResults = EverythingMaxResultsHardCap
	}
	if conf.Everything.TimeoutSec <= 0 {
		conf.Everything.TimeoutSec = 5
	}

	// 代理：标记用户显式禁用（enabled: false），跳过自动检测
	if v.IsSet("proxy.enabled") {
		conf.Proxy.SetEnabled(new(v.GetBool("proxy.enabled")))
	}

	// 百度 enable_ai_search 默认 true（不传 model 时走免费搜索，不产生 LLM 费用）
	if !v.IsSet("baidu.enable_ai_search") {
		conf.Baidu.EnableAISearch = true
	}

	// 豆包 Custom 版请求网页正文默认开启（API 快速路径：一次搜索即含正文）；
	// 显式写 need_content: false 才退回摘要
	if !v.IsSet("doubao.need_content") {
		conf.Doubao.NeedContent = true
	}

	// SmartSearch 默认值
	if !v.IsSet("smartsearch.show_meta") {
		conf.SmartSearch.ShowMeta = true // 默认显示引擎来源和 score
	}
	// fetch_top_n 默认 0：默认部署与旧版行为一致（不抓取正文）；
	// 用户可设 1-5 让 agent 未传参时也默认获取正文，yaml 显式 0 即纯摘要模式
	if !v.IsSet("smartsearch.fetch_top_n") {
		conf.SmartSearch.FetchTopN = 0
	}
	if conf.SmartSearch.Enhance == nil {
		enhance := true // 默认启用 Wigolo 本地评分增强
		conf.SmartSearch.Enhance = &enhance
	}
	if conf.SmartSearch.PrimarySourceBoost == nil {
		primarySourceBoost := true // 默认启用数据/统计意图的官方一手源加分
		conf.SmartSearch.PrimarySourceBoost = &primarySourceBoost
	}
	if conf.SmartSearch.ContentDedup == nil {
		contentDedup := true // 默认启用正文近重复过滤
		conf.SmartSearch.ContentDedup = &contentDedup
	}
	if conf.SmartSearch.RelevanceThreshold <= 0 {
		conf.SmartSearch.RelevanceThreshold = 0.05 // 默认相关性阀值
	}
	// MMR 多样性重排默认开启，λ=0.7
	if !v.IsSet("smartsearch.mmr.enabled") {
		conf.SmartSearch.MMR.Enabled = true
	}
	if !v.IsSet("smartsearch.mmr.lambda") {
		conf.SmartSearch.MMR.Lambda = 0.7
	}

	// 环境变量回填：精简 yaml 缺字段时（如未写 tavily.api_key），
	// viper 的 BindEnv 不会为不存在的 key 生效，这里显式覆盖。
	applyKnownEnv(&conf, v)
	conf.MCPHub.NormalizeMCPHub()

	return &conf, nil
}

// Default 返回零配置可用的内存默认值（mode=mcphub，零 Key 推荐路径；Bing/学术默认开启）。
func Default() *Config {
	enhance := true
	primarySourceBoost := true
	contentDedup := true
	conf := &Config{
		Port:               8338,
		Host:               "127.0.0.1",
		UpstreamTimeoutSec: 30,
		Mode:               ModeMCPHub,
		Network:            "china",
		Log:                LogConfig{MaxSize: 1, MaxAge: 1},
		Baidu:              BaiduConfig{EnableAISearch: true},
		Bing:               BingConfig{Enabled: true},
		DuckDuckGo:         DuckDuckGoConfig{Enabled: true},
		Academic: AcademicConfig{
			Enabled:      true,
			BingFallback: true,
			Enhance:      true,
			Threshold:    0.02,
		},
		CleanFetch: CleanFetchConfig{
			FileTTL:        24,
			MaxInlineLines: 100,
			TimeoutSec:     30,
			MaxFetchSizeMB: 10,
			MaxRetries:     1,
		},
		SiteFetch: SiteFetchConfig{
			BlocklistFile: "data/sitefetch_no_proxy.json",
			FailureTTLMin: 30,
		},
		PDFParser: PDFParserConfig{
			MinerURemotePDF: true,
		},
		SmartSearch: SmartSearchConfig{
			FetchTopN:          0,
			ShowMeta:           true,
			Enhance:            &enhance,
			PrimarySourceBoost: &primarySourceBoost,
			ContentDedup:       &contentDedup,
			RelevanceThreshold: 0.05,
			MMR: MMRConfig{
				Enabled: true,
				Lambda:  0.7,
			},
		},
	}
	applyKnownEnv(conf, nil)
	conf.MCPHub.NormalizeMCPHub()
	return conf
}

// LoadOrDefault 加载配置；未指定路径且找不到文件时返回 Default()。
// 若 -c / WEBSEARCH_CONFIG 指向的文件不存在或无法解析，返回错误。
func LoadOrDefault(configPath string) (*Config, error) {
	if explicitConfigPath(configPath) != "" {
		return Load(configPath)
	}
	conf, err := Load("")
	if err == nil {
		return conf, nil
	}
	var notFound viper.ConfigFileNotFoundError
	if errors.As(err, &notFound) {
		conf := Default()
		applyDashboardSecretsAt(conf, conf.GetDashboardSecretsPath())
		return conf, nil
	}
	return nil, err
}

func explicitConfigPath(configPath string) string {
	if env := os.Getenv("WEBSEARCH_CONFIG"); env != "" {
		return env
	}
	return configPath
}

func applyKnownEnv(conf *Config, v *viper.Viper) {
	applyCredentialEnv(conf, v)
	if v := os.Getenv("LLM_BASE_URL"); v != "" {
		conf.LLM.BaseURL = v
	}
}

// ErrUnknownConfigPreset reports an unsupported init preset name.
var ErrUnknownConfigPreset = errors.New("unknown config preset")

// ConfigPresets lists the init presets accepted by ExampleConfigForPreset.
var ConfigPresets = []string{"free", "local", "academic", "apipool"}

// ExampleConfigForPreset returns the example config adjusted for a named preset.
// The empty preset and aliases resolve to the zero-key free default.
func ExampleConfigForPreset(preset string) ([]byte, error) {
	name := strings.ToLower(strings.TrimSpace(preset))
	base := append([]byte(nil), ExampleConfig...)
	eol := "\n"
	if bytes.Contains(base, []byte("\r\n")) {
		eol = "\r\n"
	}
	replace := func(from, to string) error {
		needle := []byte(eol + from + eol)
		if !bytes.Contains(base, needle) {
			return fmt.Errorf("config preset anchor not found: %s", from)
		}
		base = bytes.Replace(base, needle, []byte(eol+to+eol), 1)
		return nil
	}
	switch name {
	case "", "free", "cn-free":
		return base, nil
	case "local", "engine":
		if err := replace("mode: mcphub", "mode: engine"); err != nil {
			return nil, err
		}
		return base, nil
	case "apipool":
		if err := replace("mode: mcphub", "mode: apipool"); err != nil {
			return nil, err
		}
		return base, nil
	case "academic":
		if err := replace("network: china", "network: international"); err != nil {
			return nil, err
		}
		if err := replace("  disable_semantic_scholar: true", "  disable_semantic_scholar: false"); err != nil {
			return nil, err
		}
		if err := replace("  disable_google_scholar: true", "  disable_google_scholar: false"); err != nil {
			return nil, err
		}
		return base, nil
	default:
		return nil, ErrUnknownConfigPreset
	}
}

// EnsureExampleFile 确保目标路径存在可编辑的预设配置文件。
// 文件不存在时写入 ExampleConfig；已存在时不覆盖（幂等）。
func EnsureExampleFile(path string) (created bool, err error) {
	return EnsurePresetFile(path, "")
}

// EnsurePresetFile writes the selected init preset when path does not exist.
func EnsurePresetFile(path, preset string) (created bool, err error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	content, err := ExampleConfigForPreset(preset)
	if err != nil {
		return false, err
	}
	if err := os.WriteFile(path, content, 0644); err != nil {
		return false, err
	}
	return true, nil
}

func GetConfigDir() string {
	if configDir != "" {
		return configDir
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return os.TempDir()
}

// ResolvePath resolves a relative path against the loaded config file directory.
// Absolute paths and empty strings are returned unchanged.
func ResolvePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(GetConfigDir(), path)
}

// GetConfigFile returns the exact file Viper loaded. The dashboard uses this
// only for validated, backed-up settings changes.
func GetConfigFile() string { return configFile }

func (c Config) GetDashboardStoragePath() string {
	if c.Dashboard.StoragePath != "" {
		return c.Dashboard.StoragePath
	}
	return filepath.Join(filepath.Dir(c.GetCacheStoragePath()), "dashboard.db")
}

func (c Config) GetDashboardSecretsPath() string {
	if c.Dashboard.SecretsPath != "" {
		return c.Dashboard.SecretsPath
	}
	return filepath.Join(filepath.Dir(c.GetDashboardStoragePath()), "dashboard-secrets.json")
}

// GetDashboardUIDir 返回外挂控制中心前端目录；空串表示使用内嵌前端。
// 相对路径按主 config.yaml 所在目录解析；未加载配置文件时保持相对当前目录。
func (c Config) GetDashboardUIDir() string {
	dir := strings.TrimSpace(c.Dashboard.UI.Dir)
	if dir == "" || filepath.IsAbs(dir) {
		return dir
	}
	if file := GetConfigFile(); file != "" {
		return filepath.Join(filepath.Dir(file), dir)
	}
	return dir
}

// ParseAllowedNetworks 解析 allowed_networks 中的 CIDR 网段；裸 IP 视为单地址
// 网段。任一条目非法即返回错误，调用方必须 fail-closed（回退为仅 loopback）。
func (d DashboardConfig) ParseAllowedNetworks() ([]*net.IPNet, error) {
	return parseAllowedNetworks(d.AllowedNetworks)
}

// ParseWriteAllowedNetworks uses the same fail-closed IP/CIDR rules as reads.
func (d DashboardConfig) ParseWriteAllowedNetworks() ([]*net.IPNet, error) {
	return parseAllowedNetworks(d.WriteAllowedNetworks)
}

func parseAllowedNetworks(entries []string) ([]*net.IPNet, error) {
	out := make([]*net.IPNet, 0, len(entries))
	for _, raw := range entries {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			_, ipnet, err := net.ParseCIDR(s)
			if err != nil {
				return nil, fmt.Errorf("条目 %q 不是合法 CIDR: %w", raw, err)
			}
			out = append(out, ipnet)
			continue
		}
		ip := net.ParseIP(s)
		if ip == nil {
			return nil, fmt.Errorf("条目 %q 不是合法 IP 或 CIDR", raw)
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return out, nil
}

var dashboardOverlayFile string

// GetDashboardOverlayFile 返回本次加载实际使用的控制中心独立配置文件路径；
// 未使用时返回空串。仅供启动日志提示，不参与业务逻辑。
func GetDashboardOverlayFile() string { return dashboardOverlayFile }

// DashboardOverlayPath 返回控制中心独立配置文件（dashboard.yaml）的路径：
// 环境变量 WEBSEARCH_DASHBOARD_CONFIG > dashboard.config_path（相对主配置
// 目录解析）> 主配置同目录的 dashboard.yaml。
func DashboardOverlayPath(conf *Config) string {
	if v := strings.TrimSpace(os.Getenv("WEBSEARCH_DASHBOARD_CONFIG")); v != "" {
		return v
	}
	base := configDir
	if base == "" {
		base = GetConfigDir()
	}
	if p := strings.TrimSpace(conf.Dashboard.ConfigPath); p != "" {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(base, p)
	}
	return filepath.Join(base, "dashboard.yaml")
}

// applyDashboardOverlay 读取控制中心独立配置文件（dashboard.yaml），按字段
// 覆盖主配置的 dashboard: 块（整键覆盖，不做深合并）。
//
// 设计动机（迁移与回退）：
//   - 升级：主 config.yaml 零改动，控制中心专属配置（管理员口令、访问网段、
//     额度、品牌）可以存放在这个文件。控制台只通过白名单编辑非安全运维项；
//   - 回退：删除该文件并重启即回到基线；旧版本二进制不读取该文件，不受影响。
//
// 文件不存在时无操作；存在但解析失败时打警告并忽略，不拖垮主服务。
func applyDashboardOverlay(conf *Config, path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: 控制中心配置 %s 无法解析，已忽略: %v\n", path, err)
		return
	}
	if err := mergeDashboardOverlay(conf, v); err != nil {
		fmt.Fprintf(os.Stderr, "warning: 控制中心配置 %s 结构异常，已忽略: %v\n", path, err)
		return
	}
	dashboardOverlayFile = path
	dashboardExplicit = true
}

func mergeDashboardOverlay(conf *Config, v *viper.Viper) error {
	var dash DashboardConfig
	if err := v.UnmarshalKey("dashboard", &dash); err != nil {
		return err
	}
	conf.Dashboard.overlaySettings = make(map[string]struct{})
	overrides := func(path string, present bool) bool {
		if present {
			conf.Dashboard.overlaySettings[path] = struct{}{}
		}
		return present
	}
	// Enabled 的零值与「未设置」无法从结构体区分，用 IsSet 判定显式配置。
	if v.IsSet("dashboard.enabled") {
		conf.Dashboard.Enabled = dash.Enabled
	}
	if dash.StoragePath != "" {
		conf.Dashboard.StoragePath = dash.StoragePath
	}
	if overrides("dashboard.retention_days", dash.RetentionDays > 0) {
		conf.Dashboard.RetentionDays = dash.RetentionDays
	}
	if overrides("dashboard.client_projects", v.IsSet("dashboard.client_projects")) {
		conf.Dashboard.ClientProjects = dash.ClientProjects
	}
	if dash.SecretsPath != "" {
		conf.Dashboard.SecretsPath = dash.SecretsPath
	}
	if dash.ConfigPath != "" {
		conf.Dashboard.ConfigPath = dash.ConfigPath
	}
	if len(dash.AllowedNetworks) > 0 {
		conf.Dashboard.AllowedNetworks = dash.AllowedNetworks
	}
	if v.IsSet("dashboard.write_allowed_networks") {
		conf.Dashboard.WriteAllowedNetworks = dash.WriteAllowedNetworks
	}
	if dash.Shortcut != "" {
		conf.Dashboard.Shortcut = dash.Shortcut
	}
	if dash.AdminUsername != "" {
		conf.Dashboard.AdminUsername = dash.AdminUsername
	}
	if dash.AdminPassword != "" {
		conf.Dashboard.AdminPassword = dash.AdminPassword
	}
	if dash.AdminPasswordSHA256 != "" {
		conf.Dashboard.AdminPasswordSHA256 = dash.AdminPasswordSHA256
	}
	if overrides("dashboard.suspension.ban_time_on_fail", dash.Suspension.BanTimeOnFail != "") {
		conf.Dashboard.Suspension.BanTimeOnFail = dash.Suspension.BanTimeOnFail
	}
	if overrides("dashboard.suspension.max_ban_time_on_fail", dash.Suspension.MaxBanTimeOnFail != "") {
		conf.Dashboard.Suspension.MaxBanTimeOnFail = dash.Suspension.MaxBanTimeOnFail
	}
	if len(dash.Suspension.SuspendedTimes) > 0 {
		conf.Dashboard.Suspension.SuspendedTimes = dash.Suspension.SuspendedTimes
	}
	if overrides("dashboard.quotas.reset", dash.Quotas.Reset != "") {
		conf.Dashboard.Quotas.Reset = dash.Quotas.Reset
	}
	if overrides("dashboard.quotas.reset_day", dash.Quotas.ResetDay > 0) {
		conf.Dashboard.Quotas.ResetDay = dash.Quotas.ResetDay
	}
	if overrides("dashboard.quotas.limits", len(dash.Quotas.Limits) > 0) {
		conf.Dashboard.Quotas.Limits = dash.Quotas.Limits
	}
	if overrides("dashboard.quotas.enforce_providers", v.IsSet("dashboard.quotas.enforce_providers")) {
		conf.Dashboard.Quotas.EnforceProviders = dash.Quotas.EnforceProviders
	}
	if overrides("dashboard.ui.enabled", dash.UI.Enabled != nil) {
		conf.Dashboard.UI.Enabled = dash.UI.Enabled
	}
	if overrides("dashboard.ui.dir", v.IsSet("dashboard.ui.dir")) {
		conf.Dashboard.UI.Dir = dash.UI.Dir
	}
	if overrides("dashboard.brand.title", dash.Brand.Title != "") {
		conf.Dashboard.Brand.Title = dash.Brand.Title
	}
	if dash.Brand.Logo != "" {
		conf.Dashboard.Brand.Logo = dash.Brand.Logo
	}
	if overrides("dashboard.brand.theme", dash.Brand.Theme != "") {
		conf.Dashboard.Brand.Theme = dash.Brand.Theme
	}
	if overrides("dashboard.brand.accent", dash.Brand.Accent != "") {
		conf.Dashboard.Brand.Accent = dash.Brand.Accent
	}
	if dash.Brand.Icon != "" {
		conf.Dashboard.Brand.Icon = dash.Brand.Icon
	}
	// Footer 用指针区分「未设置」（保持默认显示）与显式 false
	if overrides("dashboard.brand.footer", dash.Brand.Footer != nil) {
		conf.Dashboard.Brand.Footer = dash.Brand.Footer
	}
	return nil
}

// ExeBaseDir 返回可执行文件所在目录，获取失败时回退配置目录。
// 用作 cache / fetchdata 等派生数据目录的基准（exe 同目录）。
func ExeBaseDir() string {
	if exePath, err := os.Executable(); err == nil {
		if exeDir := filepath.Dir(exePath); exeDir != "" {
			return exeDir
		}
	}
	return GetConfigDir()
}
