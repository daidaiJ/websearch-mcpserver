package dashboard

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

	"websearch/pkg/antirobot"
	"websearch/pkg/config"
	"websearch/pkg/i18n"
	"websearch/pkg/quota"
	"websearch/pkg/search/provider/mcphub"
	"websearch/pkg/telemetry"
)

type SystemSummary struct {
	Status    string `json:"status"`
	Enabled   int    `json:"enabled"`
	Observed  int    `json:"observed"`
	Degraded  int    `json:"degraded"`
	Down      int    `json:"down"`
	Suspended int    `json:"suspended"`
}

type SourceView struct {
	ID                  string                     `json:"id"`
	Name                string                     `json:"name"`
	Group               string                     `json:"group"`
	Category            string                     `json:"category"`
	Enabled             bool                       `json:"enabled"`
	ControlPath         string                     `json:"control_path,omitempty"`
	ScoreKey            string                     `json:"score_key,omitempty"`
	Inverted            bool                       `json:"inverted"`
	Condition           string                     `json:"condition"`
	Participation       string                     `json:"participation"`
	Configured          bool                       `json:"configured"`
	Active              bool                       `json:"active"`
	Status              string                     `json:"status"`
	ObservationStatus   string                     `json:"observation_status,omitempty"`
	LastSuccessAt       string                     `json:"last_success_at,omitempty"`
	LastFailureAt       string                     `json:"last_failure_at,omitempty"`
	LastSeenAt          string                     `json:"last_seen_at,omitempty"`
	FailureRate         float64                    `json:"failure_rate"`
	SampleSize          int                        `json:"sample_size"`
	ConsecutiveFailures int                        `json:"consecutive_failures"`
	RecentOutcomes      []bool                     `json:"recent_outcomes"`
	Today               telemetry.DailyUsage       `json:"today"`
	LastError           string                     `json:"last_error,omitempty"`
	State               string                     `json:"state,omitempty"`
	Confidence          string                     `json:"confidence,omitempty"`
	Suspended           bool                       `json:"suspended"`
	SuspendedUntil      string                     `json:"suspended_until,omitempty"`
	SuspendReason       string                     `json:"suspend_reason,omitempty"`
	SuspendCountdown    int64                      `json:"suspend_countdown_sec,omitempty"`
	SuspensionScope     string                     `json:"suspension_scope"`
	ActualCooldown      *ActualCooldownView        `json:"actual_cooldown"`
	P95MS               int64                      `json:"p95_ms"`
	ErrorKinds          []telemetry.ErrorKindCount `json:"error_kinds,omitempty"`
	QuotaQueryable      bool                       `json:"quota_queryable"`
	QuotaSkipReason     string                     `json:"quota_skip_reason,omitempty"`
	aliases             []string
}

// ActualCooldownView is the routing cooldown registry, not a telemetry warning.
type ActualCooldownView struct {
	Engine           string `json:"engine"`
	Kind             string `json:"kind"`
	Reason           string `json:"reason"`
	Until            string `json:"until"`
	RemainingSeconds int64  `json:"remaining_seconds"`
	CooldownSeconds  int64  `json:"cooldown_seconds"`
	PersistEnabled   bool   `json:"persist_enabled"`
}

type dashboardOverview struct {
	telemetry.Overview
	System          SystemSummary `json:"system"`
	Runtime         runtimeView   `json:"runtime"`
	Sources         []SourceView  `json:"sources"`
	AcademicSources []SourceView  `json:"academic_sources"`
	// ConfiguredTools 是公开 MCP 工具的固定清单，不依赖是否已经产生调用。
	ConfiguredTools []MCPToolView     `json:"configured_tools"`
	Diagnostics     diagnosticOptions `json:"diagnostics"`
	// Brand 是控制台品牌呈现（标题/主题/主色/logo），允许自托管用户自定义。
	Brand map[string]any `json:"brand"`
	// Language 是本响应实际使用的语言（Accept-Language 协商结果）。
	Language string `json:"language"`
}

// buildDashboardOverview 组装总览响应；loc 决定来源名称、条件说明与工具标签的语言
// （控制中心按 Accept-Language 每请求协商）。
func buildDashboardOverview(conf config.Config, observed telemetry.Overview, loc *i18n.Localizer) dashboardOverview {
	web := joinSources(webSourceCatalog(conf, loc), observed.Providers)
	academic := joinSources(academicSourceCatalog(conf, loc), observed.Providers)
	summary := summarizeSystem(web)
	// Suspension covers both web and academic providers.
	summary.Suspended += countSuspended(academic)
	sortSources(web)
	sortSources(academic)
	return dashboardOverview{
		Overview:        observed,
		System:          summary,
		Runtime:         buildRuntimeView(conf),
		Sources:         web,
		AcademicSources: academic,
		ConfiguredTools: mcpToolCatalog(conf, loc),
		Diagnostics:     diagnosticOptionsFor(conf, slices.Concat(web, academic)),
		Brand:           brandView(conf),
		Language:        loc.Code(),
	}
}

func (h *Handler) dashboardOverview(ctx context.Context, observed telemetry.Overview) dashboardOverview {
	loc := i18n.FromContext(ctx)
	view := buildDashboardOverview(h.conf, observed, loc)
	for i := range view.Sources {
		source := &view.Sources[i]
		if source.Active {
			source.QuotaSkipReason = quota.SearchSkipMessage(loc, h.quota.SearchBlockReason(source.ID))
		}
	}
	return view
}

func joinSources(defs []SourceView, observed []telemetry.Health) []SourceView {
	cooldowns := make(map[string]antirobot.HealthEntry)
	for _, entry := range antirobot.HealthSnapshot() {
		cooldowns[entry.Engine] = entry
	}
	persistEnabled := antirobot.HealthPersistEnabled()
	byName := make(map[string]telemetry.Health, len(observed))
	for _, h := range observed {
		byName[h.Name] = h
	}
	for i := range defs {
		s := &defs[i]
		s.SuspensionScope = "observation"
		s.ActualCooldown = nil
		for _, alias := range append([]string{s.ID}, s.aliases...) {
			if entry, ok := cooldowns[alias]; ok {
				until := time.UnixMilli(int64(entry.Until * 1000))
				remaining := int64(time.Until(until).Seconds())
				if remaining < 1 {
					remaining = 1
				}
				s.ActualCooldown = &ActualCooldownView{Engine: entry.Engine, Kind: entry.Kind,
					Reason: entry.Reason, Until: until.Format(time.RFC3339Nano),
					RemainingSeconds: remaining, CooldownSeconds: int64(entry.Cooldown), PersistEnabled: persistEnabled}
				break
			}
		}
		// Preserve history even when a source is disabled or loses its key.
		var h telemetry.Health
		var ok bool
		var today telemetry.DailyUsage
		for _, alias := range s.aliases {
			candidate, found := byName[alias]
			if !found {
				continue
			}
			// One source can have different runtime names in Hybrid and API-pool
			// modes. Use the newest alias for passive health, while adding today's
			// attempts across aliases so they do not disappear from the source row.
			if !ok || candidate.LastSeenAt > h.LastSeenAt {
				h = candidate
				ok = true
			}
			if today.Day == "" {
				today.Day, today.Kind, today.Provider = candidate.Today.Day, "provider", s.ID
			}
			// Failure composition is additive across aliases: the newest alias
			// may have no failures while an older one did.
			s.ErrorKinds = mergeErrorKindCounts(s.ErrorKinds, candidate.ErrorKinds)
			today.Requests += candidate.Today.Requests
			today.Successes += candidate.Today.Successes
			today.Failures += candidate.Today.Failures
			today.CacheHits += candidate.Today.CacheHits
			today.DurationMS += candidate.Today.DurationMS
			today.ResultCount += candidate.Today.ResultCount
		}
		if !ok {
			s.Status = "unknown"
			s.State = "unknown"
			if !s.Configured {
				s.Status = "not_configured"
			} else if !s.Active {
				s.Status = "inactive"
			}
			continue
		}
		s.Status = h.Status
		s.ObservationStatus = h.Status
		s.LastSuccessAt = h.LastSuccessAt
		s.LastFailureAt = h.LastFailureAt
		s.LastSeenAt = h.LastSeenAt
		s.FailureRate = h.FailureRate
		s.SampleSize = h.SampleSize
		s.ConsecutiveFailures = h.ConsecutiveFailures
		s.RecentOutcomes = h.RecentOutcomes
		s.Today = today
		s.LastError = h.LastError
		s.State = h.State
		if h.SuspendedUntil == "" && s.State == "suspended" {
			// Suspension expired without a newer event: fall back to the
			// rolled-up status instead of showing a stale circuit breaker.
			s.State = h.Status
		}
		if s.State == "" {
			s.State = h.Status
		}
		s.Confidence = h.Confidence
		if h.SuspendedUntil != "" {
			s.Suspended = true
			s.SuspendedUntil = h.SuspendedUntil
			s.SuspendReason = h.SuspendReason
			s.SuspendCountdown = h.SuspendCountdown
		} else {
			s.Suspended = false
		}
		s.P95MS = h.P95MS
		if !s.Configured {
			s.Status = "not_configured"
		} else if !s.Active {
			s.Status = "inactive"
		}
	}
	return defs
}

// mergeErrorKindCounts combines failure compositions from multiple runtime
// aliases of the same source and keeps the newest list ordered by count.
func mergeErrorKindCounts(current, incoming []telemetry.ErrorKindCount) []telemetry.ErrorKindCount {
	if len(incoming) == 0 {
		return current
	}
	counts := make(map[string]int, len(current)+len(incoming))
	for _, item := range current {
		counts[item.Kind] += item.Count
	}
	for _, item := range incoming {
		counts[item.Kind] += item.Count
	}
	merged := make([]telemetry.ErrorKindCount, 0, len(counts))
	for kind, count := range counts {
		merged = append(merged, telemetry.ErrorKindCount{Kind: kind, Count: count})
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Count != merged[j].Count {
			return merged[i].Count > merged[j].Count
		}
		return merged[i].Kind < merged[j].Kind
	})
	return merged
}

// sortSources 把源按展示优先级分层：已启用的最前，已配置未启用的居中，
// 未配置的最后；同层内保持目录原顺序（稳定排序）。
func sortSources(sources []SourceView) {
	sort.SliceStable(sources, func(i, j int) bool {
		return sourceTier(sources[i]) < sourceTier(sources[j])
	})
}

// sourceTier 是源的展示层级：0 = 已启用，1 = 已配置未启用，2 = 未配置。
func sourceTier(s SourceView) int {
	switch {
	case s.Active:
		return 0
	case s.Configured:
		return 1
	default:
		return 2
	}
}

func summarizeSystem(sources []SourceView) SystemSummary {
	out := SystemSummary{Status: "waiting"}
	for _, s := range sources {
		if !s.Active {
			continue
		}
		out.Enabled++
		if s.Suspended || s.State == "suspended" {
			out.Suspended++
		}
		switch s.Status {
		case "down":
			out.Down++
			out.Observed++
		case "degraded":
			out.Degraded++
			out.Observed++
		case "healthy":
			out.Observed++
		}
	}
	switch {
	case out.Down > 0:
		out.Status = "down"
	case out.Degraded > 0:
		out.Status = "degraded"
	case out.Observed == 0:
		out.Status = "waiting"
	default:
		out.Status = "healthy"
	}
	return out
}

// countSuspended counts passive observation warnings; it does not affect routing.
func countSuspended(sources []SourceView) int {
	count := 0
	for _, source := range sources {
		if source.Active && source.Suspended {
			count++
		}
	}
	return count
}

func webSourceCatalog(conf config.Config, loc *i18n.Localizer) []SourceView {
	mode := conf.GetMode()
	proxyAllowed := conf.Proxy.ProxyResolver() != nil
	proxyResolved := conf.Proxy.GetProxyEndpoint() != ""
	apiConfigured := map[string]bool{
		"anysearch": true, // Anonymous mode needs no key.
		"baidu":     len(conf.Baidu.EffectiveSKList()) > 0,
		"tavily":    len(conf.Tavily.EffectiveSKList()) > 0,
		"exa":       len(conf.Exa.EffectiveSKList()) > 0,
		"doubao":    len(conf.Doubao.EffectiveSKList()) > 0,
		"yuanbao":   len(conf.Yuanbao.EffectiveSKList()) > 0,
		"tinyfish":  len(conf.TinyFish.EffectiveSKList()) > 0,
		// keenable 无 Key 可显式 enabled 开启 public 免 Key 档（anysearch 匿名档同口径按已配置呈现）；
		// apipool.engines 显式列出同样视为 opt-in（该模式下 public 档直接参与轮转）。
		"keenable": len(conf.Keenable.EffectiveSKList()) > 0 || conf.Keenable.PublicTierOptedIn() ||
			slices.Contains(conf.Apipool.GetEngines(), "keenable"),
		// firecrawl / youcom 的零 Key 档同样默认不自动参与 hybrid；显式 enabled 或
		// apipool.engines 视为 opt-in，单源模式本身即用户显式选择。
		"firecrawl": len(conf.Firecrawl.EffectiveSKList()) > 0 || conf.Firecrawl.PublicTierOptedIn() ||
			slices.Contains(conf.Apipool.GetEngines(), "firecrawl") || mode == config.ModeFirecrawl,
		"youcom": len(conf.YouCom.EffectiveSKList()) > 0 || conf.YouCom.PublicTierOptedIn() ||
			slices.Contains(conf.Apipool.GetEngines(), "youcom") || mode == config.ModeYoucom,
	}
	engineConfigured := map[string]bool{
		"baidu_web": true, "bing": true, "google": true, "duckduckgo": true,
		"so360": true, "sogou": true, "mojeek": true, "wikipedia": true, "googlenews": true, "github": true,
	}
	engineEnabled := map[string]bool{
		"baidu_web": conf.Baidu.WebEnabled, "bing": conf.Bing.Enabled,
		"google": conf.Google.Enabled, "duckduckgo": conf.DuckDuckGo.Enabled,
		"so360": conf.So360.Enabled, "sogou": conf.Sogou.Enabled, "mojeek": conf.Mojeek.Enabled,
		"wikipedia":  conf.Wikipedia.Enabled,
		"googlenews": conf.GoogleNews.Enabled, "github": conf.GitHub.Enabled,
	}
	engineReady := map[string]bool{}
	for name, enabled := range engineEnabled {
		engineReady[name] = enabled
		if name == "duckduckgo" || name == "wikipedia" || name == "googlenews" {
			engineReady[name] = enabled && proxyAllowed
		}
	}
	active := map[string]bool{}
	activateAPI := func(name string) {
		if apiConfigured[name] && conf.APISourceEnabled(name) {
			active[name] = true
		}
	}
	activateEngines := func() {
		for name, configured := range engineReady {
			if configured {
				active[name] = true
			}
		}
	}
	switch mode {
	case config.ModeHybrid:
		for name := range apiConfigured {
			activateAPI(name)
		}
		activateEngines()
	case config.ModeEngine:
		activateEngines()
	case config.ModeApipool:
		for _, name := range conf.Apipool.GetEngines() {
			activateAPI(name)
		}
		if engineReady["baidu_web"] {
			active["baidu_web"] = true
		}
	case config.ModeMCPHub:
		if conf.MCPHub.IsEnabled() && validMCPHubServers(conf.MCPHub.GetServers(), nil) {
			for _, name := range append(conf.MCPHub.GetRotationEngines(), conf.MCPHub.GetFallbackEngines()...) {
				if engineReady[name] {
					active[name] = true
				}
			}
		}
	case config.ModeBaidu:
		if apiConfigured["baidu"] && conf.APISourceEnabled("baidu") {
			active["baidu"] = true
			if engineReady["baidu_web"] {
				active["baidu_web"] = true
			}
		} else if engineReady["baidu_web"] {
			active["baidu_web"] = true
		} else if engineReady["bing"] {
			active["bing"] = true
		}
	default:
		selected := mode
		if apiConfigured[selected] && conf.APISourceEnabled(selected) {
			active[selected] = true
		} else if engineReady["bing"] {
			active["bing"] = true
		}
	}
	// The MCP handler can retry Bing after a primary failure in every mode.
	active["bing"] = engineReady["bing"]

	baiduAPIAliases := []string{"baidu_ai", "baidu_api"}
	baiduWebAliases := []string{"baidu"}
	if mode == config.ModeApipool {
		baiduAPIAliases = append(baiduAPIAliases, "baidu")
		baiduWebAliases = []string{"baidu_web"}
	}
	out := []SourceView{
		{ID: "anysearch", Name: "AnySearch", Group: "web", Configured: apiConfigured["anysearch"], Active: active["anysearch"], aliases: []string{"anysearch"}},
		{ID: "baidu", Name: loc.T("dashboard.source.baidu.name"), Group: "web", Configured: apiConfigured["baidu"], Active: active["baidu"], aliases: baiduAPIAliases},
		{ID: "tavily", Name: "Tavily", Group: "web", Configured: apiConfigured["tavily"], Active: active["tavily"], QuotaQueryable: true, aliases: []string{"tavily", "tavily_api"}},
		{ID: "exa", Name: "Exa", Group: "web", Configured: apiConfigured["exa"], Active: active["exa"], aliases: []string{"exa"}},
		{ID: "doubao", Name: loc.T("dashboard.source.doubao.name"), Group: "web", Configured: apiConfigured["doubao"], Active: active["doubao"], aliases: []string{"doubao"}},
		{ID: "yuanbao", Name: loc.T("dashboard.source.yuanbao.name"), Group: "web", Configured: apiConfigured["yuanbao"], Active: active["yuanbao"], aliases: []string{"yuanbao", "tencent_yuanbao"}},
		{ID: "tinyfish", Name: "TinyFish", Group: "web", Configured: apiConfigured["tinyfish"], Active: active["tinyfish"], QuotaQueryable: true, aliases: []string{"tinyfish", "tinyfish_api"}},
		{ID: "keenable", Name: "Keenable", Group: "web", Configured: apiConfigured["keenable"], Active: active["keenable"], aliases: []string{"keenable", "keenable_api"}},
		{ID: "firecrawl", Name: "Firecrawl", Group: "web", Configured: apiConfigured["firecrawl"], Active: active["firecrawl"], aliases: []string{"firecrawl"}},
		{ID: "youcom", Name: "You.com", Group: "web", Configured: apiConfigured["youcom"], Active: active["youcom"], aliases: []string{"youcom"}},
		{ID: "baidu_web", Name: loc.T("dashboard.source.baidu_web.name"), Group: "web", Configured: engineConfigured["baidu_web"], Active: active["baidu_web"], aliases: baiduWebAliases},
		{ID: "bing", Name: "Bing", Group: "web", Configured: engineConfigured["bing"], Active: active["bing"], aliases: []string{"bing"}},
		{ID: "google", Name: "Google", Group: "web", Configured: engineConfigured["google"], Active: active["google"], aliases: []string{"google"}},
		{ID: "duckduckgo", Name: "DuckDuckGo", Group: "web", Configured: engineConfigured["duckduckgo"], Active: active["duckduckgo"], aliases: []string{"duckduckgo"}},
		{ID: "so360", Name: loc.T("dashboard.source.so360.name"), Group: "web", Configured: true, Active: active["so360"], aliases: []string{"so360"}},
		{ID: "sogou", Name: loc.T("dashboard.source.sogou.name"), Group: "web", Configured: true, Active: active["sogou"], aliases: []string{"sogou"}},
		{ID: "mojeek", Name: loc.T("dashboard.source.mojeek.name"), Group: "web", Configured: true, Active: active["mojeek"], aliases: []string{"mojeek"}},
		{ID: "wikipedia", Name: "Wikipedia", Group: "web", Configured: true, Active: active["wikipedia"], aliases: []string{"wikipedia"}},
		{ID: "googlenews", Name: "Google News", Group: "web", Configured: true, Active: active["googlenews"], aliases: []string{"googlenews", "google_news"}},
		{ID: "github", Name: "GitHub", Group: "web", Configured: true, Active: active["github"], aliases: []string{"github", "github_api"}},
	}
	for i := range out {
		s := &out[i]
		s.SuspensionScope = "observation"
		s.ScoreKey = s.ID
		switch s.ID {
		case "baidu_web":
			s.ScoreKey = "baidu"
		case "baidu":
			s.ScoreKey = "baidu_api"
			if conf.Baidu.EnableAISearch {
				s.ScoreKey = "baidu_ai"
			}
		case "tavily", "tinyfish", "keenable":
			s.ScoreKey = s.ID + "_api"
		}
		if _, engine := engineEnabled[s.ID]; engine {
			s.Category, s.Enabled = "engine", engineEnabled[s.ID]
			s.ControlPath = s.ID + ".enabled"
			s.Condition = loc.T("dashboard.condition.engine")
			switch s.ID {
			case "baidu_web":
				s.ControlPath = "baidu.web_enabled"
				s.Condition = loc.T("dashboard.condition.baidu_web")
			case "bing":
				s.Condition = loc.T("dashboard.condition.bing")
			case "googlenews":
				s.ControlPath = "google_news.enabled"
				fallthrough
			case "duckduckgo", "wikipedia":
				s.Condition = loc.T("dashboard.condition.proxy_engine")
				if !proxyResolved {
					s.Condition += loc.T("dashboard.suffix.proxy_unresolved")
				}
			case "github":
				s.Condition = loc.T("dashboard.condition.github")
			}
		} else {
			s.Category, s.Enabled = "api", conf.APISourceEnabled(s.ID)
			s.ControlPath = s.ID + ".enabled"
			s.Condition = loc.T("dashboard.condition.api_key")
			if s.ID == "anysearch" {
				s.Condition = loc.T("dashboard.condition.anysearch")
			}
			if s.ID == "tinyfish" {
				s.Condition = loc.T("dashboard.condition.api_key_hybrid")
			}
			if s.ID == "keenable" {
				s.Condition = loc.T("dashboard.condition.keenable")
			}
			if s.ID == "firecrawl" {
				s.Condition = loc.T("dashboard.condition.firecrawl")
			}
			if s.ID == "youcom" {
				s.Condition = loc.T("dashboard.condition.youcom")
			}
			if s.ID == "doubao" {
				if conf.Doubao.GetVersion() == "custom" {
					s.Condition += loc.T("dashboard.suffix.doubao_custom")
				} else if conf.Doubao.ICPHostOnly {
					s.Condition += loc.T("dashboard.suffix.doubao_global_icp")
				} else {
					s.Condition += loc.T("dashboard.suffix.doubao_global")
				}
			}
			if s.ID == "yuanbao" {
				if limit := conf.Yuanbao.GetMonthlyLimit(); limit < 0 {
					s.Condition += loc.T("dashboard.suffix.yuanbao_no_cap")
				} else {
					s.Condition += loc.T("dashboard.suffix.yuanbao_cap", "Limit", limit)
				}
			}
		}
		switch {
		case s.Active:
			s.Participation = loc.T("dashboard.participation.active")
		case !s.Enabled:
			s.Participation = loc.T("dashboard.participation.disabled")
		case !s.Configured:
			s.Participation = loc.T("dashboard.participation.credential_missing")
		case s.Category == "engine" && !engineReady[s.ID]:
			s.Participation = loc.T("dashboard.participation.proxy_disabled")
		default:
			s.Participation = loc.T("dashboard.participation.mode", "Mode", mode)
		}
	}
	return append(out, mcpHubSourceCatalog(conf, active, proxyResolved, loc)...)
}

func mcpHubSourceCatalog(conf config.Config, active map[string]bool, proxyResolved bool, loc *i18n.Localizer) []SourceView {
	mode := conf.GetMode()
	inPool := mode == config.ModeApipool && (conf.Apipool.MCPHubFallback || slices.Contains(conf.Apipool.GetEngines(), "mcphub"))
	hubActive := conf.MCPHub.IsEnabled() && (mode == config.ModeMCPHub || inPool)
	configured := conf.MCPHub.GetServers()
	var excluded map[string]bool
	if inPool && conf.Apipool.DedupeMCPHubSources() {
		excluded = make(map[string]bool)
		for _, source := range apiPoolOptions {
			excluded[source] = active[source]
		}
	}
	hubActive = hubActive && validMCPHubServers(configured, excluded)
	out := make([]SourceView, 0, len(configured))
	index := map[string]int{}
	for _, server := range configured {
		if !mcphub.KnownServer(server.Name) {
			continue
		}
		pos, exists := index[server.Name]
		if exists && (out[pos].Enabled || !server.IsEnabled()) {
			continue
		}
		id := "mcp_hub_" + server.Name
		requiresProxy := server.RequiresProxy != nil && *server.RequiresProxy
		condition := loc.T("dashboard.condition.mcphub")
		if requiresProxy && !proxyResolved {
			condition += loc.T("dashboard.suffix.proxy_unresolved")
		}
		enabled := server.IsEnabled() && conf.MCPHub.IsEnabled()
		participating := hubActive && enabled && (!requiresProxy || proxyResolved) && !excluded[server.Name]
		participation := loc.T("dashboard.participation.mode", "Mode", mode)
		switch {
		case participating:
			participation = loc.T("dashboard.participation.active")
		case !enabled:
			participation = loc.T("dashboard.participation.disabled")
		case requiresProxy && !proxyResolved:
			participation = loc.T("dashboard.participation.network_requirements")
		}
		source := SourceView{ID: id, Name: server.Name, Group: "web", Category: "mcphub",
			Configured: true, Enabled: enabled, Active: participating, Condition: condition,
			Participation: participation, SuspensionScope: "observation", aliases: []string{id}}
		if exists {
			out[pos] = source
		} else {
			index[server.Name] = len(out)
			out = append(out, source)
		}
	}
	return out
}

// Each enabled, non-deduplicated preset must be buildable before the hub can accept traffic.
func validMCPHubServers(servers []config.MCPHubServerConfig, excluded map[string]bool) bool {
	for _, server := range servers {
		if !server.IsEnabled() || excluded[server.Name] {
			continue
		}
		keys := server.EffectiveKeys()
		if !mcphub.KnownServer(server.Name) || (len(keys) > 0 && !slices.ContainsFunc(keys, func(key string) bool {
			return strings.TrimSpace(key) != ""
		})) {
			return false
		}
	}
	return true
}

func academicSourceCatalog(conf config.Config, loc *i18n.Localizer) []SourceView {
	enabled := conf.Academic.Enabled
	proxyAllowed := conf.Proxy.ProxyResolver() != nil
	proxyResolved := conf.Proxy.GetProxyEndpoint() != ""
	defs := []struct {
		id       string
		name     string
		disabled bool
		intlOnly bool
	}{
		{"arxiv", "arXiv", conf.Academic.DisableArxiv, false},
		{"crossref", "Crossref", conf.Academic.DisableCrossref, false},
		{"openalex", "OpenAlex", conf.Academic.DisableOpenAlex, false},
		{"pubmed", "PubMed", conf.Academic.DisablePubMed, false},
		{"europepmc", "Europe PMC", conf.Academic.DisableEuropePMC, false},
		{"dblp", "DBLP", conf.Academic.DisableDBLP, false},
		{"doaj", "DOAJ", conf.Academic.DisableDOAJ, false},
		{"semantic_scholar", "Semantic Scholar", conf.Academic.DisableSemanticScholar, true},
		{"google_scholar", "Google Scholar", conf.Academic.DisableGoogleScholar, true},
	}
	out := make([]SourceView, 0, len(defs))
	for _, d := range defs {
		active := enabled && !d.disabled && (!d.intlOnly || (conf.IsInternational() && proxyAllowed))
		condition := loc.T("dashboard.condition.academic")
		if d.intlOnly {
			condition += loc.T("dashboard.suffix.academic_intl")
			if !proxyResolved {
				condition += loc.T("dashboard.suffix.proxy_unresolved")
			}
		}
		var participation string
		switch {
		case active:
			participation = loc.T("dashboard.participation.active")
		case d.disabled:
			participation = loc.T("dashboard.participation.disabled")
		case !enabled:
			participation = loc.T("dashboard.participation.academic_disabled")
		default:
			participation = loc.T("dashboard.participation.network_requirements")
		}
		out = append(out, SourceView{ID: d.id, Name: d.name, Group: "academic", Category: "academic",
			Configured: true, Enabled: !d.disabled, Active: active, ControlPath: "academic.disable_" + d.id,
			Inverted: true, Condition: condition, Participation: participation, SuspensionScope: "observation", aliases: []string{d.id}})
	}
	return out
}

// SourceCatalog returns configuration/routing conditions without health probes.
func SourceCatalog(conf config.Config, loc *i18n.Localizer) []SourceView {
	return append(webSourceCatalog(conf, loc), academicSourceCatalog(conf, loc)...)
}

func activeSourceIDs(sources []SourceView) []string {
	var out []string
	for _, source := range sources {
		if source.Active {
			out = append(out, source.ID)
		}
	}
	slices.Sort(out)
	return out
}

// brandView 返回品牌呈现视图。logo 为 http(s) URL 时原样返回；本地文件路径
// 统一经 /__admin/api/brand/logo 端点提供（与控制台同一访问边界）。
func brandView(conf config.Config) map[string]any {
	logo := ""
	if l := strings.TrimSpace(conf.Dashboard.Brand.Logo); l != "" {
		if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
			logo = l
		} else {
			logo = "/__admin/api/brand/logo"
		}
	}
	return map[string]any{
		"title":  conf.Dashboard.Brand.GetTitle(),
		"theme":  conf.Dashboard.Brand.GetTheme(),
		"accent": conf.Dashboard.Brand.GetAccent(),
		"logo":   logo,
		"footer": conf.Dashboard.Brand.GetFooter(),
	}
}
