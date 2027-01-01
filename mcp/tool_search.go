package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"websearch/pkg/admission"
	"websearch/pkg/cache"
	"websearch/pkg/errcode"
	fetchcontent "websearch/pkg/fetch"
	"websearch/pkg/fetch/sitefetch"
	"websearch/pkg/fetch/webfetch"
	"websearch/pkg/i18n"
	"websearch/pkg/log"
	"websearch/pkg/search"
	searchcore "websearch/pkg/search/core"
	"websearch/pkg/telemetry"
	"websearch/pkg/trace"
)

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SearchParamsWithIntent LLM 摘要启用时使用的参数（含 intent）。

// smartsearch 工具：handler、搜索编排、缓存、fetch_top_n 与单引擎过滤。
// ── WebSearch 处理函数（两个版本适配不同 Params） ─────────────────────────────

// WebSearchWithIntent LLM 启用时的 tool handler。
func WebSearchWithIntent(ctx context.Context, req *mcp.CallToolRequest, params *SearchParamsWithIntent) (*mcp.CallToolResult, any, error) {
	return doSmartSearch(ctx, req, smartSearchRequest{
		Query: params.Query, Queries: params.Queries, Intent: params.Intent,
		TimeRange: params.TimeRange, FetchTopN: params.FetchTopN,
		Depth: params.Depth, Sources: params.Sources, MaxChars: params.MaxChars,
	})
}

// WebSearchNoIntent LLM 未启用时的 tool handler。
func WebSearchNoIntent(ctx context.Context, req *mcp.CallToolRequest, params *SearchParamsNoIntent) (*mcp.CallToolResult, any, error) {
	return doSmartSearch(ctx, req, smartSearchRequest{
		Query: params.Query, Queries: params.Queries,
		TimeRange: params.TimeRange, FetchTopN: params.FetchTopN,
		Depth: params.Depth, Sources: params.Sources, MaxChars: params.MaxChars,
	})
}

func effectiveTimeRangeMonths(months *int) int {
	if months == nil {
		return 3
	}
	return *months
}

type webSearchStats struct {
	engineName  string
	cacheHit    bool
	resultCount int
}

type webSearchOptions struct {
	maxContentChars   int
	recordEvent       bool
	stats             *webSearchStats
	domainFilter      searchcore.DomainFilter
	fetchBudget       *fetchBudget
	timeRangeExplicit bool
}

type webSearchOption func(*webSearchOptions)

// withMaxContentChars caps the total Content characters returned by a search.
func withMaxContentChars(n int) webSearchOption {
	return func(o *webSearchOptions) { o.maxContentChars = n }
}

// withoutToolEvent leaves the tool event to a batch wrapper so one MCP call
// does not inflate the dashboard's tool-call count.
func withoutToolEvent() webSearchOption {
	return func(o *webSearchOptions) { o.recordEvent = false }
}

func withSearchStats(stats *webSearchStats) webSearchOption {
	return func(o *webSearchOptions) { o.stats = stats }
}

// withDomainFilter applies a per-request host filter. It is also forwarded via
// context so the hybrid orchestrator can drop non-matching results before its
// per-engine truncation; the tool layer re-applies it for non-hybrid engines.
func withDomainFilter(filter searchcore.DomainFilter) webSearchOption {
	return func(o *webSearchOptions) { o.domainFilter = filter }
}

// withFetchBudget shares one fetch_top_n deadline across the queries of a
// single tool call. Without it each batch query starts a fresh budget, so a
// five-query deep search can spend five times the configured limit.
func withFetchBudget(budget *fetchBudget) webSearchOption {
	return func(o *webSearchOptions) { o.fetchBudget = budget }
}

func withTimeRangeExplicit(explicit bool) webSearchOption {
	return func(o *webSearchOptions) { o.timeRangeExplicit = explicit }
}

// doWebSearch 通用网页搜索逻辑。
// timeRangeMonths 控制搜索时间范围（月），默认 3，0 表示不限。
// 摘要阶段优先流式推送（MCP progress notification），客户端可实时看到生成过程。
func doWebSearch(ctx context.Context, req *mcp.CallToolRequest, query, intent string, timeRangeMonths int, fetchTopN *int, options ...webSearchOption) (result *mcp.CallToolResult, extra any, err error) {
	opts := webSearchOptions{recordEvent: true}
	for _, apply := range options {
		apply(&opts)
	}
	started := time.Now()
	engineName := ""
	cacheHit := false
	resultCount := 0
	requestID := telemetry.RequestID(ctx)
	if requestID == "" {
		requestID = telemetry.NewRequestID()
		ctx = telemetry.WithRequestID(ctx, requestID)
	}
	defer func() {
		if opts.stats != nil {
			opts.stats.engineName, opts.stats.cacheHit, opts.stats.resultCount = engineName, cacheHit, resultCount
		}
		// 失败留痕：并发下上游限流会让 smartsearch 成片失败，此前只有遥测
		// （控制台可见）而日志里查不到，排障只能靠复现。
		if err != nil {
			log.ErrorT("log.mcp.smartsearch_failed", "query", query, "engine", engineName, "err", err)
		}
		if !cacheHit && errcode.CodeOf(err) != errcode.QuotaSkip && engineName != "" && engineName != "hybrid" && engineName != "apipool" {
			telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "provider", Provider: engineName, Query: query, Success: err == nil, Duration: time.Since(started), ResultCount: resultCount, Error: err, RequestID: requestID})
		}
		if opts.recordEvent {
			telemetry.RecordEventContext(ctx, telemetry.Event{Kind: "tool", Tool: "smartsearch", Provider: engineName, Query: query, Success: err == nil, Duration: time.Since(started), CacheHit: cacheHit, ResultCount: resultCount, Error: err, RequestID: requestID, AttemptChain: webAttemptChain(ctx, 12)})
		}
	}()
	if searchapi == nil {
		return nil, nil, errors.New(i18n.T("tool.search.api_not_ready"))
	}
	engineName = searchapi.Name()

	n := effectiveFetchTopN(fetchTopN)

	if timeRangeMonths < 0 || timeRangeMonths > int(^uint(0)>>1)/30 {
		return nil, nil, errors.New(i18n.T("tool.search.time_range_invalid"))
	}
	lookbackDays := timeRangeMonths * 30
	cacheQuery := webSearchCacheQuery(query, timeRangeMonths, n, opts.domainFilter)
	requestCache := requestSearchCache()
	notice := timeRangeNotAppliedNotice(opts.timeRangeExplicit, lookbackDays, engineName, timeRangeMonths, supportsTimeRange(searchapi))
	if !opts.domainFilter.Empty() {
		ctx = searchcore.WithDomainFilter(ctx, opts.domainFilter)
	}

	// ---- 缓存查询 ----
	if requestCache != nil {
		rec, hitType, err := requestCache.Lookup(cacheQuery, intent, false)
		if err != nil {
			log.ErrorT("log.mcp.cache_query_error_skipping_cache", "err", err)
		} else if rec != nil && !rec.Academic {
			cachedNotice := notice
			if parsed, parseErr := rec.GetRawResults(); parseErr == nil {
				cachedNotice = timeRangeNotAppliedNotice(opts.timeRangeExplicit, lookbackDays, engineName, timeRangeMonths, timeRangeAppliedByResults(searchapi, parsed, lookbackDays))
			}
			if result, ok := finishCachedWebSearch(req, ctx, rec, hitType, query, intent, cacheQuery, requestCache, opts.maxContentChars, cachedNotice); ok {
				cacheHit = true
				if parsed, parseErr := rec.GetRawResults(); parseErr == nil {
					resultCount = len(parsed)
				}
				return result, nil, nil
			}
		}
		if n > 0 {
			// n 专用 key 未命中时，用未抽取的缓存补抽，避免把无正文结果当成完整命中
			rec, hitType, err := requestCache.Lookup(webSearchCacheQuery(query, timeRangeMonths, 0, opts.domainFilter), intent, false)
			if err == nil && rec != nil && !rec.Academic && hitType == "query_only" {
				results, parseErr := rec.GetRawResults()
				if parseErr == nil && !hasTransientResultFiles(results) {
					cacheHit = true
					resultCount = len(results)
					results = enrichFetchedTopN(ctx, req, results, n, opts.fetchBudget)
					results = applyContentBudget(results, opts.maxContentChars)
					// 缓存命中不带诊断：失败清单不写入缓存（与学术搜索同策略）
					prov := cacheProvenance(rec.CreatedAt)
					prov.notice = timeRangeNotAppliedNotice(opts.timeRangeExplicit, lookbackDays, engineName, timeRangeMonths, timeRangeAppliedByResults(searchapi, results, lookbackDays))
					return finishWebSearch(ctx, req, query, intent, cacheQuery, results, nil, 0, prov, requestCache)
				}
			}
		}
	}

	// ---- 搜索 ----
	var results []search.SearchResult
	var diag searchcore.SearchDiagnostics
	var haveDiag bool

	// 优先使用 per-request 诊断入口（并发请求互不覆盖），并下传请求 ctx；
	// 其次 ctx 入口，最后回退旧接口
	searchEnd := trace.Begin(ctx, "search")
	usedFallback := false
	switch searcher := searchapi.(type) {
	case searchcore.ContextDiagnosticsSearcher:
		if supportsTimeRange(searchapi) {
			results, diag, err = searcher.SearchRawWithTimeRangeContextDiagnostics(ctx, query, lookbackDays)
		} else {
			results, diag, err = searcher.SearchRawContextDiagnostics(ctx, query)
		}
		haveDiag = true
	case searchcore.DiagnosticsSearcher:
		if supportsTimeRange(searchapi) {
			results, diag, err = searcher.SearchRawWithTimeRangeDiagnostics(query, lookbackDays)
		} else {
			results, diag, err = searcher.SearchRawDiagnostics(query)
		}
		haveDiag = true
	case search.ContextTimeRanger:
		results, err = searcher.SearchRawWithTimeRangeContext(ctx, query, lookbackDays)
	case search.SearchTimeRanger:
		results, err = searcher.SearchRawWithTimeRange(query, lookbackDays)
	case search.ContextSearcher:
		results, err = searcher.SearchRawContext(ctx, query)
	default:
		results, err = searchapi.SearchRaw(query)
	}
	if err != nil {
		if fallbackSearch != nil && searchapi != fallbackSearch {
			mainErr := err
			log.ErrorT("log.mcp.primary_search_engine_failed_falling_back", "err", err)
			results, err = fallbackSearch.SearchRawContext(ctx, query)
			engineName = "bing"
			usedFallback = true
			haveDiag = false // 回退改用单引擎，主编排的诊断不再归属本次响应
			// 回退也失败时，错误信息带上主引擎失败原因，保证空结果可归因
			if err != nil {
				searchEnd(err)
				return nil, nil, errcode.Message(i18n.T("tool.search.main_engine_also_failed", "Err", err, "MainErr", mainErr), errors.Join(err, mainErr))
			}
		}
		if err != nil {
			searchEnd(err)
			return nil, nil, err
		}
	}
	searchEnd(err)
	timeApplied := !usedFallback && timeRangeAppliedByResults(searchapi, results, lookbackDays)
	notice = timeRangeNotAppliedNotice(opts.timeRangeExplicit, lookbackDays, engineName, timeRangeMonths, timeApplied)

	if engineName == "baidu_api" && len(results) > 0 && results[0].Engine == "baidu_web" {
		engineName = "baidu_web"
	}

	// 域名过滤先于单引擎过滤/截断与 fetch_top_n：被排除的域名不浪费抓取预算，
	// include 命中的结果也不会被 max_size 先截掉。hybrid 已在编排层按 ctx 过滤，
	// 这里是幂等兜底（单引擎、回退引擎与历史缓存路径）。
	if !opts.domainFilter.Empty() {
		var dropped int
		results, dropped = searchcore.FilterByDomain(results, opts.domainFilter)
		if dropped > 0 {
			diag.AddFilterDrop(searchcore.FilterDropDomain, dropped)
			haveDiag = true
		}
	}

	// 单引擎模式下应用 smartsearch 过滤（HybridSearchImpl 已在 SearchRaw 内处理）
	if _, isHybrid := searchapi.(*search.HybridSearchImpl); !isHybrid {
		results = postSearchFilter(results, engineName)
	}

	// 失败透出统一契约：空结果必须可解释（失败清单 + 过滤诊断），失败不受预算裁剪
	if len(results) == 0 {
		msg := i18n.T("tool.search.no_valid_results")
		if d := responseDiagnostics(diag, haveDiag); d != nil {
			msg += d.FormatFailures() + d.FormatFilterDrops()
		}
		if notice != "" {
			msg += "\n\n" + strings.TrimSpace(notice)
		}
		return nil, nil, fmt.Errorf("%s", msg)
	}

	results = enrichFetchedTopN(ctx, req, results, n, opts.fetchBudget)
	results = applyContentBudget(results, opts.maxContentChars)
	resultCount = len(results)
	prov := provenance{retrievedAt: time.Now(), notice: notice}
	return finishWebSearch(ctx, req, query, intent, cacheQuery, results, responseDiagnostics(diag, haveDiag), cacheTTLForMonths(timeRangeMonths), prov, requestCache)
}

// supportsTimeRange reports whether the searcher exposes any time-range entry.
func supportsTimeRange(api search.SearchInf) bool {
	if _, ok := api.(search.SearchTimeRanger); ok {
		return true
	}
	_, ok := api.(search.ContextTimeRanger)
	return ok
}

// timeRangeAppliedByResults resolves the per-call answer. Conditional
// orchestrators (mcphub) implement TimeRangeResultReporter because only some
// upstreams accept a time filter; others report static capability.
func timeRangeAppliedByResults(api search.SearchInf, results []search.SearchResult, lookbackDays int) bool {
	if lookbackDays <= 0 {
		return false
	}
	if reporter, ok := api.(searchcore.TimeRangeResultReporter); ok {
		if len(results) == 0 {
			return false
		}
		return reporter.TimeRangeAppliedFor(results[0].Engine, lookbackDays)
	}
	return supportsTimeRange(api)
}

// timeRangeNotAppliedNotice returns the response notice shown when the caller
// explicitly requested a time window but the active search backend ignored it.
func timeRangeNotAppliedNotice(explicit bool, lookbackDays int, mode string, months int, applied bool) string {
	if !explicit || lookbackDays <= 0 || applied {
		return ""
	}
	return i18n.T("tool.search.time_range_not_applied", "Mode", mode, "Months", months)
}

// provenance 响应溯源头数据（P1-4 结果来源注记）：retrievedAt 为结果检索时间，
// 缓存命中时为原检索时间且 cacheAge > 0（响应头输出 cache_age_seconds）。
type provenance struct {
	retrievedAt time.Time
	cacheAge    time.Duration
	notice      string
}

// cacheProvenance 缓存命中路径的溯源头：retrieved_at 取原检索时间（缓存写入时刻）。
func cacheProvenance(createdAt time.Time) provenance {
	return provenance{retrievedAt: createdAt, cacheAge: time.Since(createdAt)}
}

// responseDiagnostics 取本次响应的失败诊断：优先用 per-request 返回值（并发请求
// 互不覆盖）；编排层未实现 DiagnosticsSearcher 时回退单槽读取。无内容时返回 nil。
func responseDiagnostics(diag searchcore.SearchDiagnostics, fromRequest bool) *searchcore.SearchDiagnostics {
	if !fromRequest {
		return searchDiagnostics()
	}
	if diag.HasFailures() || len(diag.FilterDrops) > 0 {
		return &diag
	}
	return nil
}

// searchDiagnostics 读取编排层最近一次搜索的失败诊断（非编排实现或无失败时返回 nil）。
// 诊断不写入缓存：缓存命中路径不携带上次搜索的失败信息。
// 单槽读取仅在编排层未实现 DiagnosticsSearcher 时作为兜底，并发下可能串请求。
func searchDiagnostics() *searchcore.SearchDiagnostics {
	if dp, ok := searchapi.(searchcore.DiagnosticsProvider); ok {
		d := dp.LastDiagnostics()
		if d.HasFailures() || len(d.FilterDrops) > 0 {
			return &d
		}
	}
	return nil
}

const maxFetchTopN = 5

func clampFetchTopN(n int) int {
	if n < 0 {
		return 0
	}
	if n > maxFetchTopN {
		return maxFetchTopN
	}
	return n
}

// effectiveFetchTopN 解析生效的抓取条数（优先级：agent 显式传参 > 服务端配置）：
//   - nil（agent 未传）：用 smartsearch.fetch_top_n —— 用户启用后默认一次搜索即含正文；
//   - 0（agent 明确要轻量）：只保留标题摘要，正文之后按需补抓；
//   - 1-5：并发抓取前 N 条正文（超过 5 钳制到 5）。
func effectiveFetchTopN(param *int) int {
	if param != nil {
		return clampFetchTopN(*param)
	}
	return clampFetchTopN(smartSearchConf.FetchTopN)
}

// webSearchCacheQuery 生成网页搜索结果缓存键。域名过滤参与键：不同过滤条件
// 不能互相复用结果；无过滤时键与旧版保持一致（omitempty 不新增字段）。
func webSearchCacheQuery(query string, months, n int, filters ...searchcore.DomainFilter) string {
	filter := searchcore.DomainFilter{}
	if len(filters) > 0 {
		filter = filters[0]
	}
	key, _ := json.Marshal(struct {
		Query          string
		Months         int
		FetchTopN      int
		IncludeDomains []string `json:"IncludeDomains,omitempty"`
		ExcludeDomains []string `json:"ExcludeDomains,omitempty"`
	}{
		Query: query, Months: months, FetchTopN: n,
		IncludeDomains: filter.Include, ExcludeDomains: filter.Exclude,
	})
	return "web:v3:" + string(key)
}

func finishCachedWebSearch(req *mcp.CallToolRequest, _ context.Context, rec *cache.CacheRecord, hitType, query, intent, cacheQuery string, requestCache *cache.Cache, maxContentChars int, notice string) (*mcp.CallToolResult, bool) {
	results, parseErr := rec.GetRawResults()
	if parseErr == nil && hasTransientResultFiles(results) {
		return nil, false
	}
	if parseErr == nil {
		results = applyContentBudget(results, maxContentChars)
	}
	switch hitType {
	case "exact_intent":
		if rec.Summary != "" {
			log.InfoT("log.mcp.cache_hit_exact_intent_summary_query", "query", query)
			// 缓存命中也是一次完成的搜索：写历史与工具描述
			// 「每次 smartsearch 成功后自动写入」口径一致（快照解析失败时跳过）
			if parseErr == nil {
				recordSearchHistory(query, results)
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: provenanceHeaderForRequest(req, rec.CreatedAt, time.Since(rec.CreatedAt)) + notice + rec.Summary}}}, true
		}
		fallthrough
	case "query_only":
		if parseErr != nil {
			return nil, false
		}
		log.InfoT("log.mcp.cache_hit_query_only_query", "query", query)
		recordSearchHistory(query, results)
		ret, mergeErr := formatRawResults(query, results)
		if mergeErr != nil {
			return nil, false
		}
		// 超限落盘与实时路径共用：缓存命中的大体量渲染结果同样转存临时文件
		if notice, dumped := dumpSearchResultsIfOversize(query, results, ret); dumped {
			ret = notice
		}
		if intent != "" && summarizerInst != nil && rec.Summary == "" {
			go asyncSummarize(query, cacheQuery, intent, results, requestCache)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: provenanceHeaderForRequest(req, rec.CreatedAt, time.Since(rec.CreatedAt)) + notice + ret}}}, true
	}
	return nil, false
}

func asyncSummarize(query, cacheQuery, intent string, results []search.SearchResult, requestCache *cache.Cache) {
	defer func() {
		if r := recover(); r != nil {
			log.ErrorT("log.mcp.async_summary_panic", "r", r)
		}
	}()
	output, sumErr := summarizerInst.Summarize(query, intent, results)
	if sumErr == nil && requestCache != nil {
		_ = requestCache.UpdateSummary(cacheQuery, intent, output)
		log.InfoT("log.mcp.background_async_summary_finished_query_intent", "query", query, "intent", intent)
	}
}

// finishWebSearch 组装最终响应：溯源头 → LLM 摘要（可选）→ 原始结果格式化 → 失败诊断追加。
// diag 仅在全新搜索路径非空（缓存命中不带诊断）；失败清单追加在响应末尾且不受
// 后续证据预算裁剪，过滤诊断仅在结果稀疏（≤3 条）时透出。
// ttl 为本次缓存写入的存活时长（按查询时间范围分桶，见 cacheTTLForMonths）；
// prov 为响应头溯源头（retrieved_at / cache_age_seconds / usage_note）。
func finishWebSearch(ctx context.Context, req *mcp.CallToolRequest, query, intent, cacheQuery string, results []search.SearchResult, diag *searchcore.SearchDiagnostics, ttl time.Duration, prov provenance, requestCache *cache.Cache) (*mcp.CallToolResult, any, error) {
	// File notices are transient; never persist them.
	if hasTransientResultFiles(results) {
		requestCache = nil
	}
	if intent != "" && summarizerInst != nil {
		var output string
		var sumErr error
		sumEnd := trace.Begin(ctx, "summary")
		defer func() { sumEnd(sumErr) }()
		if req != nil && req.Session != nil {
			output, sumErr = streamSummarize(ctx, req, query, intent, results)
			if sumErr != nil {
				log.ErrorT("log.mcp.llm_streaming_summary_failed_falling_back", "sumErr", sumErr)
			}
		}
		if sumErr != nil {
			output, sumErr = summarizerInst.Summarize(query, intent, results)
		}
		if sumErr == nil {
			if requestCache != nil {
				// 缓存只存干净摘要，失败诊断不落缓存
				storeCacheRecord(requestCache, cacheQuery, intent, false, results, output, ttl)
			}
			recordSearchHistory(query, results)
			for i, result := range results {
				if result.ContentSaved {
					output += "\n\n" + searchcore.FormatMD(i+1, result.Title, result.Url, result.Content)
				}
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: provenanceHeaderForRequest(req, prov.retrievedAt, prov.cacheAge) + prov.notice + appendDiagnostics(output, diag, len(results))}}}, nil, nil
		}
		log.ErrorT("log.mcp.llm_summary_failed_falling_back_to", "sumErr", sumErr)
	}

	ret, err := formatRawResults(query, results)
	if err != nil {
		return nil, nil, err
	}
	recordSearchHistory(query, results)
	// 超限时保留候选预览，完整结果转存临时文件供 MCP 分段读取；
	// 缓存仍存原始结果，缓存命中路径按同一规则再落盘
	if notice, dumped := dumpSearchResultsIfOversize(query, results, ret); dumped {
		ret = notice
	}
	if requestCache != nil {
		storeCacheRecord(requestCache, cacheQuery, intent, false, results, "", ttl)
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: provenanceHeaderForRequest(req, prov.retrievedAt, prov.cacheAge) + prov.notice + appendDiagnostics(ret, diag, len(results))}}}, nil, nil
}

// storeCacheRecord 写入缓存：代次作废（Clear 并发）是设计内竞态，静默跳过；
// 其它写入错误记日志但不影响搜索主链路。
func storeCacheRecord(requestCache *cache.Cache, key, intent string, academic bool, results []search.SearchResult, summary string, ttl time.Duration) {
	err := requestCache.Store(key, intent, academic, results, summary, ttl)
	if err == nil || errors.Is(err, cache.ErrStaleGeneration) {
		return
	}
	log.ErrorT("log.mcp.cache_write_error_ignoring", "err", err)
}

// recordSearchHistory 把一次成功的 smartsearch 写入本地历史（search_history 启用时）。
// 空结果也记录（空结果是合法结果）；写入失败只记日志，不影响搜索主链路。
// 隐私红线：只存 query 与结果快照（标题/URL/截断摘要），不含密钥、不出网。
func recordSearchHistory(query string, results []search.SearchResult) {
	if historyInst == nil {
		return
	}
	if err := historyInst.Insert(query, "web", results); err != nil {
		log.ErrorT("log.mcp.search_history_write_failed", "err", err)
	}
}

// hasTransientResultFiles 判断结果中是否含临时文件提示（不持久缓存、不进摘要附加）。
// 契约：ContentSaved 是唯一判据。任何往 result.Content 写入
// formatSavedToFileResult 输出的代码必须同步设置 ContentSaved，
// 否则临时提示会被当普通正文写进缓存并在命中时复用。
func hasTransientResultFiles(results []search.SearchResult) bool {
	for _, result := range results {
		if result.ContentSaved {
			return true
		}
	}
	return false
}

// cacheTTLForMonths 按查询时间范围分桶缓存 TTL：时间窗越小，内容时效越敏感，
// 缓存存活越短（≤1 个月 → 24h，其余保持默认 6h）。
func cacheTTLForMonths(timeRangeMonths int) time.Duration {
	if timeRangeMonths > 0 && timeRangeMonths <= 1 {
		return 24 * time.Hour
	}
	return cache.DefaultTTL
}

// appendDiagnostics 把失败清单（总是）与过滤诊断（结果稀疏时）追加到响应文本末尾。
func appendDiagnostics(text string, diag *searchcore.SearchDiagnostics, resultCount int) string {
	if diag == nil {
		return text
	}
	appended := text + diag.FormatFailures()
	if resultCount <= 3 {
		appended += diag.FormatFilterDrops()
	}
	return appended
}

type pageContent struct {
	text        string
	savedToFile bool
	sourceURL   string
}

type pageFetcher func(ctx context.Context, rawURL string) (pageContent, error)

// fetchUpdate reports one completed top-n item. The result is the final
// enriched entry, so progress consumers see the same score and body as the
// tool result.
type fetchUpdate struct {
	Index  int
	Result search.SearchResult
	OK     bool
	Err    error
}

// minContentLenForFetch 结果已有足量正文（如 Tavily raw_content / Exa text）时
// 跳过二次抓取：fetch_top_n 只补 HTML 引擎摘要条目的正文。
const minContentLenForFetch = 1000

func applyFetchOutcome(out []search.SearchResult, index int, content string, saved, changed bool) {
	if !changed {
		return
	}
	out[index].Content, out[index].ContentSaved = content, saved
}

func enrichTopN(ctx context.Context, results []search.SearchResult, n int, fetch pageFetcher, report func(fetchUpdate)) []search.SearchResult {
	if n <= 0 || fetch == nil || len(results) == 0 {
		return results
	}
	started := time.Now()
	if n > len(results) {
		n = len(results)
	}
	out := make([]search.SearchResult, len(results))
	copy(out, results)

	type fetchOutcome struct {
		index        int
		content      string
		contentSaved bool
		changed      bool
		ok           bool
		err          error
	}
	// Buffered so a goroutine can finish after the caller has already returned
	// on the budget deadline. The result is dropped, not blocked on.
	outcomes := make(chan fetchOutcome, n)
	// A fetch that unblocks because the budget expired may report its error
	// before the caller drains outcomes; keep the original snippet in that case.
	apply := func(res fetchOutcome) {
		if ctx.Err() != nil && res.err != nil {
			return
		}
		applyFetchOutcome(out, res.index, res.content, res.contentSaved, res.changed)
		if report != nil && res.changed {
			report(fetchUpdate{Index: res.index, Result: out[res.index], OK: res.ok, Err: res.err})
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		u := strings.TrimSpace(out[i].Url)
		if u == "" {
			continue
		}
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			res := fetchOutcome{index: i}
			defer func() { outcomes <- res }()
			if ctx.Err() != nil {
				return
			}
			// 已有足量正文（API raw_content/text）的条目跳过二次抓取
			if len(strings.TrimSpace(out[i].Content)) >= minContentLenForFetch {
				return
			}
			release, gateErr := admission.Acquire(ctx)
			if gateErr != nil {
				// 正文增强是可选项：超预算时保留摘要，不把整次搜索拖成失败。
				log.WarnT("log.mcp.fetch_top_n_fetch_failed", "u", u, "err", gateErr)
				return
			}
			defer release()
			body, err := fetch(ctx, u)
			if err != nil {
				if errors.Is(err, sitefetch.ErrNoProxyBlocked) {
					log.InfoT("log.mcp.fetch_top_n_skipped_no_proxy", "u", u, "err", err)
					return
				}
				log.WarnT("log.mcp.fetch_top_n_fetch_failed", "u", u, "err", err)
				if fetchcontent.IsLowQuality(err) {
					res.content = annotateLowQuality(out[i].Content)
				} else {
					res.content = annotateFetchFailure(out[i].Content, err)
				}
				res.changed, res.err = true, err
				return
			}
			if strings.TrimSpace(body.text) == "" {
				emptyErr := errors.New(i18n.T("tool.search.page_empty_maybe_antibot"))
				log.WarnT("log.mcp.fetch_top_n_fetch_returned_no", "u", u)
				res.content = annotateFetchFailure(out[i].Content, emptyErr)
				res.changed, res.err = true, emptyErr
				return
			}
			if !body.savedToFile {
				if quality := fetchcontent.AssessContent(body.text); quality.LowQuality() {
					log.WarnT("log.mcp.fetch_top_n_low_quality", "u", u, "kind", quality.Kind(), "visible_chars", quality.VisibleChars)
					res.content = annotateLowQuality(out[i].Content)
					res.changed = true
					res.err = errors.New(quality.Kind().Message())
					return
				}
			}
			text := body.text
			if !body.savedToFile && body.sourceURL != "" && body.sourceURL != u {
				text = i18n.T("tool.cleanfetch.final_url", "URL", body.sourceURL) + "\n\n" + text
			}
			res.content, res.contentSaved, res.changed = text, body.savedToFile, true
			res.ok = true
		}(i, u)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for {
		select {
		case res := <-outcomes:
			apply(res)
		case <-done:
			// Drain outcomes that completed before the closer; the buffer holds
			// at most one entry per launched goroutine.
			for {
				select {
				case res := <-outcomes:
					apply(res)
				default:
					return out
				}
			}
		case <-ctx.Done():
			for {
				select {
				case res := <-outcomes:
					apply(res)
				default:
					log.WarnT("log.mcp.fetch_top_n_budget_exhausted", "elapsed", time.Since(started).Round(time.Millisecond), "n", n)
					return out
				}
			}
		}
	}
}

// annotateLowQuality 页面只返回导航壳或验证页时保留原摘要，明确提示 agent
// 不要把它当正文；与普通抓取失败区分，避免继续等待或误判为网络故障。
func annotateLowQuality(snippet string) string {
	var sb strings.Builder
	if s := strings.TrimSpace(snippet); s != "" {
		sb.WriteString(s)
		sb.WriteString("\n\n")
	}
	sb.WriteString(i18n.T("tool.search.fetch_low_quality"))
	return sb.String()
}

// annotateFetchFailure 抓取失败时把原因显式标注在结果上，防止 agent 把
// snippet 当成正文；JS 挑战 / WAF / 验证码类防护单独点明。
func annotateFetchFailure(snippet string, err error) string {
	var sb strings.Builder
	if s := strings.TrimSpace(snippet); s != "" {
		sb.WriteString(s)
		sb.WriteString("\n\n")
	}
	if isAntiBotFailure(err) {
		sb.WriteString(i18n.T("tool.search.antibot_blocked"))
	} else {
		sb.WriteString(i18n.T("tool.search.fetch_failed", "Err", err))
	}
	return sb.String()
}

// isAntiBotFailure 判断抓取错误是否为反爬防护类。
// 优先读 webfetch 附带的稳定错误码；未附码的错误（上游原始信息）按中英关键词兜底。
func isAntiBotFailure(err error) bool {
	if err == nil {
		return false
	}
	switch errcode.CodeOf(err) {
	case errcode.Challenge:
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{"反爬", "挑战", "验证码", "waf", "captcha", "challenge", "anti-bot", "antibot"} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

// fetchPageContent fetch_top_n 的单条抓取路径：SSRF 预检 + 站点特判 +
// HEAD 体积预检 + webfetch 抓取 + 字节上限截断，与 cleanfetch 的 fetchCleanPage
// 同一套防线（F4）。github.com、StackExchange、Wikipedia、arXiv 与 cleanfetch
// 同口径走站点 API；webfetch 未就绪时惰性初始化，仍失败则报错（fail closed，F1）。
func fetchPageContent(ctx context.Context, rawURL string) (pc pageContent, err error) {
	if reason, blocked := sitefetch.Blocked(rawURL); blocked {
		return pageContent{}, fmt.Errorf("%w: %s", sitefetch.ErrNoProxyBlocked, reason)
	}
	if err := validateURLSecurity(rawURL); err != nil {
		return pageContent{}, err
	}
	defer func() {
		if err != nil {
			sitefetch.MarkFailure(rawURL, err)
		} else {
			sitefetch.ClearFailure(rawURL)
		}
	}()
	if text, matched, apiErr := fetchViaGithubAPI(ctx, rawURL); matched && apiErr == nil {
		return pageContent{text: truncateFetchContent(text)}, nil
	}
	if text, matched, apiErr := fetchViaSpecialist(ctx, rawURL); matched && apiErr == nil {
		return pageContent{text: truncateFetchContent(text)}, nil
	}
	if err := headCheck(ctx, rawURL); err != nil {
		return pageContent{}, err
	}
	if !ensureWebFetch() {
		return pageContent{}, errors.New(i18n.T("tool.search.fetch_not_initialized"))
	}
	res, err := webfetchInst.Fetch(ctx, rawURL)
	if err != nil {
		return pageContent{}, err
	}
	if res == nil {
		return pageContent{}, fmt.Errorf("empty content")
	}
	// 大正文被 webfetch 落盘（超过 max_inline_lines）：Markdown 为空但抓取成功，
	// 返回文件路径与读取提示，不能误判为抓取失败。
	if res.Mode == "saved_to_file" && res.FilePath != "" {
		return pageContent{text: formatSavedToFileResult(res), savedToFile: true}, nil
	}
	if strings.TrimSpace(res.Markdown) == "" {
		return pageContent{}, fmt.Errorf("empty content")
	}
	return pageContent{text: truncateFetchContent(res.Markdown), sourceURL: res.SourceURL}, nil
}

// formatSavedToFileResult 将 saved_to_file 模式结果格式化进搜索结果条目，
// 格式与 cleanfetch 的大文本输出一致：标题 + 统计 + 文件路径 + 读取提示。
func formatSavedToFileResult(res *webfetch.Result) string {
	var sb strings.Builder
	if res.Title != "" {
		sb.WriteString(res.Title)
		sb.WriteString("\n\n")
	}
	writeSourceURLNotice(&sb, res)
	fmt.Fprintf(&sb, "%s\n\n", i18n.T("tool.search.body_saved", "Lines", res.TotalLines, "Chars", res.TotalChars))
	sb.WriteString(i18n.T("tool.search.body_file_path", "Path", res.FilePath))
	fmt.Fprintf(&sb, "\n\n%s", savedResultReadNotice(res))
	sb.WriteString("\n")
	return sb.String()
}

// truncateFetchContent 将超长正文截断到 cleanfetch.max_fetch_size_mb（默认 10MB），
// 防止搜索引擎命中的大二进制页面把整次搜索结果撑爆。
func truncateFetchContent(body string) string {
	maxSizeMB := cleanFetchMaxSizeMB
	if maxSizeMB <= 0 {
		maxSizeMB = 10
	}
	limit := maxSizeMB * 1024 * 1024
	if len(body) <= limit {
		return body
	}
	log.WarnT("log.mcp.fetch_top_n_content_exceeds_mb", "maxSizeMB", maxSizeMB)
	return body[:limit] + "\n\n" + i18n.T("tool.search.body_truncated")
}

// fetchTopNPage is the body fetcher used by fetch_top_n; tests replace it.
var fetchTopNPage pageFetcher = fetchPageContent

// fetchBudget owns one wall-clock deadline for every fetch_top_n stage in a
// tool call. The clock starts when the first query reaches the fetch stage, so
// search time does not shrink the configured body-fetch window, and later
// batch queries reuse the remaining time instead of resetting the budget.
type fetchBudget struct {
	mu       sync.Mutex
	budget   time.Duration
	deadline time.Time
}

func newFetchBudget(budget time.Duration) *fetchBudget {
	return &fetchBudget{budget: budget}
}

func (b *fetchBudget) context(parent context.Context) (context.Context, context.CancelFunc) {
	if b == nil {
		b = newFetchBudget(smartSearchConf.FetchTopNTimeout())
	}
	if b.budget <= 0 {
		return context.WithCancel(parent)
	}
	b.mu.Lock()
	if b.deadline.IsZero() {
		b.deadline = time.Now().Add(b.budget)
	}
	deadline := b.deadline
	b.mu.Unlock()
	return context.WithDeadline(parent, deadline)
}

func enrichFetchedTopN(ctx context.Context, req *mcp.CallToolRequest, results []search.SearchResult, n int, budget *fetchBudget) []search.SearchResult {
	if n <= 0 {
		return results
	}

	limit := n
	if limit > len(results) {
		limit = len(results)
	}
	notifier := newProgressNotifier(ctx, req, limit)
	defer notifier.Close()
	// Publish the search snippets first. Enqueueing is non-blocking, so the
	// fetch budget starts after the list is queued rather than after the client
	// has received it.
	notifier.list("search", searchProgressItems(results, limit))

	fetchCtx, cancel := budget.context(ctx)
	defer cancel()
	end := trace.Begin(ctx, "fetch_top_n")
	defer func() { end(fetchCtx.Err()) }()

	return enrichTopN(fetchCtx, results, n, fetchTopNPage, func(u fetchUpdate) {
		notifier.item(fetchProgressItem(u.Index, u.Result, u.OK, u.Err))
	})
}

// HybridSearchImpl 已在 SearchRaw 内处理，此函数仅用于单引擎模式。
func postSearchFilter(results []search.SearchResult, engineName string) []search.SearchResult {
	if len(results) == 0 {
		return results
	}
	ec := smartSearchConf.Engines[engineName]

	// score 过滤
	results = searchcore.FilterByScore(results, ec.MinScore)

	// 单引擎 maxsize 截断：仅应用显式配置的 per-engine max_size。
	// 未配置（MaxSize<=0）时不再回落默认 4 —— defaultEngineMaxSize 只属于 hybrid
	// 编排层（pkg/search/hybrid.go）的 per-engine 缺省过滤；tool 层若也回落 4，
	// 会覆盖 apipool / baidu_ai 等未在 smartsearch.engines 配置的引擎在
	// factory.go 里 SetMaxSize 的全局截断。未配置时交给全局 max_size 或引擎自身截断。
	engineMax := ec.MaxSize
	if engineMax <= 0 {
		engineMax = 0
	}
	// 引擎不回传 score 时，取 min(engineMax, ceil(globalMax/1))
	if smartSearchConf.MaxSize > 0 {
		hasScore := false
		for _, r := range results {
			if r.Score > 0 {
				hasScore = true
				break
			}
		}
		if !hasScore {
			perEngineCap := smartSearchConf.MaxSize // 单引擎时 ceil(maxSize/1) = maxSize
			if perEngineCap < engineMax {
				engineMax = perEngineCap
			}
		}
	}
	if engineMax > 0 && len(results) > engineMax {
		results = results[:engineMax]
	}

	// 全局 maxsize 截断
	if smartSearchConf.MaxSize > 0 && len(results) > smartSearchConf.MaxSize {
		searchcore.SortByScore(results)
		results = results[:smartSearchConf.MaxSize]
	}

	return results
}
