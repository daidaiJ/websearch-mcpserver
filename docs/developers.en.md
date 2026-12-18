# Developer Guide — Packages, Interfaces & Key Flows

> For day-to-day development and AI agent collaboration in this repo. The canonical
> package layout is also mirrored in [AGENTS.md](../AGENTS.md); this document adds
> **per-package interface responsibilities**, a **"I want to change X" lookup table**,
> and the **end-to-end flows of the four MCP tools**.
>
> 中文版：[developers.md](developers.md)

## 1. Package Map & Dependency Direction

Dependencies point strictly downward (lower layers know nothing about upper ones):

```
cmd/ ──► server/ ──► mcp/ ──► pkg/search (composition root) ──► pkg/search/{mode,hybrid,apipool}
                                        │                                │
                                        │                                ├──► provider / adapter / enhance
                                        │                                └──► core (type contracts, leaf)
                                        └──► pkg/academic ──► antirobot
mcp/ ──► pkg/fetch/{webfetch,jina,mineru,pdfium} ──► go-webfetch / MinerU / PDFium (optional dynamic library)
mcp/ ──► pkg/search (root); pkg/cache  pkg/llm ──► pkg/search/core (contract leaf only)
all packages ──► pkg/config  pkg/log  pkg/client  pkg/proxy  pkg/antirobot  pkg/daemon
```

`pkg/errcode` is a leaf package (standard library only): `core`, `telemetry`, `provider`, `webfetch` and `mcp` share one set of stable error codes, so classification no longer depends on localized text.

## 2. Package Responsibilities & Key Interfaces

### Top-level assembly

| Package | Responsibility | Key interfaces/types |
|---------|----------------|----------------------|
| `cmd/` | Entry point: config loading, platform init (Windows proxy detection etc.) | `main` |
| `server/` | HTTP lifecycle, routing, graceful shutdown | `Run`; shutdown order references `mcp.GetWebFetch/GetCache` |
| `mcp/` | MCP protocol layer: registration & schemas & handlers of the 4 tools, cache & summary orchestration | `server.go registerTools`, `tool.go` (params/wiring), `tool_search.go`, `tool_academic.go`, `tool_cleanfetch.go`, `tool_pdf.go`, `tool_summarize.go`, `security.go` (SSRF/HEAD pre-checks + per-hop redirect re-checks), `options.go` (webfetch lazily initializes for fetch_top_n; `WithCustomSearchProvider` injects custom providers) |

### pkg/search — search orchestration (7 subpackages)

| Subpackage | Responsibility | Key interfaces/types |
|------------|----------------|----------------------|
| `search` (root) | **Composition root**: `SearchGroup` assembly + public type aliases (external code keeps using `search.SearchResult` etc.) | `NewFromConfig(conf) *SearchGroup`, `SearchGroup{Primary, Fallback, Academic}` |
| `search/core` | Type-contract leaf: shared by all subpackages, **must not** import other search subpackages | `SearchInf`, `SearchResult`, `SearchTimeRanger`, `ContextSearcher`/`ContextTimeRanger`/`ContextAcademicSearcher`, `DiagnosticsSearcher`/`ContextDiagnosticsSearcher`, `AcademicSearcher`, `ScoreBucket`, `FilterByScore/SortByScore`, `NormalizeURL`, `FormatMD` result formatters |
| `search/engine` | Low-level web engines (HTTP fetching + anti-bot params), implement `antirobot.Engine` | `Engine` + `Opts` of `baidu/bing/ddg/google` |
| `search/provider` | API provider adapters (implement `SearchInf`) + key pool | `NewTavilySearch/NewExaSearchWithResults/NewAnysearchSearch/NewDoubaoSearch/NewYuanbaoSearch/NewBaiduAISearch/NewBaiduSeach`, `KeyPool` (per-provider SK rotation; `Next`/`NextUsable`, `MarkInvalid`/`MarkInvalidFor`), `KeyError` (carries a `Kind`: auth/rate_limit/transport/content) |
| `search/provider/mcphub` | Hosted-MCP cascade hub (implements `SearchInf` + `Fetch`) | `New`, `RegisterUpstream`/`UnregisterUpstream`/`KnownServer` (custom upstream registration), built-in presets (parallel/anysearch/exa/firecrawl), MCP Streamable HTTP client (inbound UA passthrough), `priority`/`round-robin`, engine backends in rotation/fallback, independent search/fetch cooldowns |
| `search/adapter` | Adapts "non-API" sources into `SearchInf` | `EngineSearchAdapter` (antirobot.Engine → SearchInf), `BingSearchAdapter`, `BaiduWithFallback`, `AcademicAdapter` |
| `search/apipool` | Cross-provider rotation strategy (sibling of hybrid) | `ApipoolSearchImpl` (round-robin/priority/weighted), `ApipoolProvider` |
| `search/hybrid` | Concurrent multi-engine strategy | `HybridSearchImpl` (concurrent calls, request-context propagation with per-engine soft timeout, dedup & merge, per-engine `EngineFilter`, failure diagnostics) |
| `search/enhance` | Advanced scoring pipeline (works on `ScoreBucket`, engine-agnostic) | `EnhanceResults/EnhanceResultsMMR` (RRF/domain quality/lexical alignment/rare-terms/consensus boost/threshold), `ApplyMMR`, `EnhanceAcademicResults` (academic signals: citations/venue/PDF/recency) |
| `search/mode` | Search-mode construction: assembles Primary per `config.mode` | `BuildEngineMode/BuildBaiduMode/BuildTavilyMode/BuildExaMode/BuildAnysearchMode/BuildDoubaoMode/BuildYuanbaoMode/BuildApipoolMode/BuildHybridMode/BuildMCPHubMode`, `InitBingEngine/InitBaiduWebEngine/InitGoogleEngine/InitDuckDuckGoEngine/InitAcademicEngine` |

### Other domain packages

| Package | Responsibility | Key interfaces |
|---------|----------------|----------------|
| `pkg/academic` | 9 academic source engines (arXiv/Crossref/OpenAlex/PubMed/S2/GS/EuropePMC/DBLP/DOAJ), DOI dedup, single-paper lookup, Unpaywall OA completion | `Engine.Search()`, `lookup.go` (DOI/arXiv id lookup) |
| `pkg/fetch/webfetch` | Enhanced fetching (SSRF/DNS-rebinding protection + PDF branch + large-text spill to file) | `Fetcher.Fetch`, `Fetcher.FetchPDFWithPages` |
| `pkg/fetch/jina` | Jina Reader fallback fetching (needs proxy) | `Reader.Fetch` |
| `pkg/fetch/mineru` | MinerU AI-enhanced PDF parsing (OCR/tables/formulas) | `Client.ParseURL/ParseFile` |
| `pkg/fetch/pdfium` | Experimental PDFium dynamic-library text backend (purego lazy load, serialized in-process; archives ship a standard library under `third_party/pdfium/<arch>/`; falls back to pure Go when missing/unloadable) | `Parser.Extract`, `ResolvePath`, `SearchDirs`, `ErrUnavailable`, `ErrNoText` |
| `pkg/llm` | LLM client + search-result summarizer | `Client.Chat/ChatStream`, `Summarizer.Summarize/SummarizeStream` |
| `pkg/antirobot` | Anti-detection common layer (**cross-domain, stays top-level**) | `Engine`, `ContextEngine` (optional ctx entry), `Searcher`, rate limiters, `TimeRange`, `NextCooldownDuration` (the single cooldown-escalation rule), `ErrLocalRateLimit` (local-limit sentinel), `LocalLimitSkipped`, `SleepCtx` |
| `pkg/cache` | SQLite cache (6h expiry, key includes intent/fetch_top_n) | `Cache.Lookup/Store/UpdateSummary`, `ErrStaleGeneration` (sentinel for generation-stale writes) |
| `pkg/client` | Shared HTTP client for API providers (timeout/retry/proxy) | `Client` |
| `pkg/config` | All config structs + Viper loading + env overrides | `Load`, each `XxxConfig` |
| `pkg/proxy` | System proxy detection (registry/WinHTTP, 10s TTL) + transport pool | `DetectSystemProxy` |
| `pkg/daemon` | Reference-counted process management | — |
| `pkg/log` | Logging setup | — |
| `pkg/errcode` | Stable cross-package error codes (timeout / rate_limit / challenge / blocked / access_denied / parse / no_result / network / off_topic) | `CodeOf`, `New`, `Wrap`, `Message` |
| `bench/quality` | Offline ranking replay: fixed English/Chinese fixtures, P@8 / R@8 / MRR@8 output and regression floors | `go test ./bench/quality/` |

## 3. "I want to change X" Lookup Table

| Task | Look at / change |
|------|------------------|
| Add a low-level web engine (e.g. Sogou) | New package under `pkg/search/engine/` (implement `antirobot.Engine`) → adapter in `pkg/search/adapter` → register in modes (`pkg/search/mode`) → config switch in `pkg/config` |
| Add an API provider (e.g. Serper) | New adapter in `pkg/search/provider/` (implement `SearchInf`, use `KeyPool`) → register in `pkg/search/mode` (single-engine mode + optionally apipool/hybrid) → `pkg/config` + docs |
| Add a hosted MCP server / adjust cascade order | Built-in presets live in `builtinPresets` in `pkg/search/provider/mcphub/hub.go` plus `config.MCPHubConfig.GetServers`; third-party upstreams use `mcphub.RegisterUpstream` (see [extending.en.md](extending.en.md)); fetch order lives in `fetchPageWithFallback` in `mcp/tool_cleanfetch.go` |
| Extend with a third-party MCP upstream / search provider (no core edits) | [extending.en.md](extending.en.md); examples `examples/youcom-hub`, `examples/brave-provider` |
| Adjust mode composition / fallback order | `pkg/search/mode/factory.go`; the mode switch lives in root `factory.go` |
| Change multi-engine dedup/merge/per-engine filtering | `pkg/search/hybrid/hybrid.go` |
| Change apipool rotation strategy / key invalidation | `pkg/search/apipool/apipool.go` (key-pool primitive in `provider/keypool.go`); provider pools are passed through the named fields of `mode.ProviderPools` |
| Change `/metrics` series | Process metrics live in `renderProcessMetrics` in `server/metrics.go`; tool/provider aggregates come from the in-process counters in `pkg/telemetry/runtime.go` (`RuntimeSnapshot`), with no SQLite read-back on scrape |
| Change scoring (RRF/boosts/threshold/MMR) | `pkg/search/enhance/` (web) and `enhance/academic_enhance.go` (academic); the ScoreBucket struct lives in `search/core`; run `bench/quality` afterwards and check P@8 / R@8 / MRR@8 |
| Change failure classification / add an error code | Add the code in `pkg/errcode`; `core.ClassifyFailure`, `telemetry.ClassifyErrorKind` and `mcp.isAntiBotFailure` read it first and fall back to English/Chinese keywords |
| Change result Markdown rendering | `pkg/search/core/format_md.go` (shared by all engines) |
| Change engine rate limits / anti-detection | `pkg/antirobot/` layer + engine Opts; **do not** re-implement rate limiting inside engine packages |
| Add/remove academic sources / DOI lookup / OA completion | `pkg/academic/`; the academic tool description is in `mcp/server.go buildAcademicToolDescription` |
| Add/modify MCP tool parameters | Matching `mcp/tool*.go` (Params struct + handler) + `mcp/server.go` (registration & description) |
| Add a config option | `pkg/config/config.go` + both `config.example.yaml` + `docs/configuration*.md` (tool params also `docs/search*.md`, `docs/api*.md`) |
| Change fetching behavior (UA/timeout/spill thresholds) | `pkg/fetch/webfetch/webfetch.go` (the underlying library is `github.com/daidaiJ/go-webfetch` v0.3.2+; custom output can inject `Config.Store` / `FetchOptions.Store`) |
| Change PDF page ranges / MinerU policy | Tool params in `mcp/tool_pdf.go` (`pages`) + `pkg/fetch/webfetch` (`FetchPDFWithPages`) + config `pdf_parser.max_pages` |
| Change the local PDF text backend / PDFium try-once / default backend | `pkg/fetch/pdfium/` (lazy load & extraction) + `parseLocalPDFWithPages` in `pkg/fetch/webfetch/webfetch.go` + config `pdf_parser.pdfium.{enabled,path,mode}` |
| Change cache semantics (key/TTL/hit types) | `pkg/cache/` + `webSearchCacheQuery` et al. in `mcp/tool_search.go` |
| Change URL security checks / size pre-checks | `mcp/security.go` (MCP-layer pre-checks) + `pkg/fetch/webfetch` (library-level BlockPrivateIP, defense in depth) |

## 4. Key Flows of the Four Tools

### smartsearch (web search)

```
mcp/server.go registerTools (registers With/NoIntent schema pair depending on LLM flag)
  └► mcp/tool_search.go WebSearchWithIntent/NoIntent ─► doWebSearch
        ├► cache lookup cacheInst.Lookup (key = query|fetch_top_n)
        ├► searchapi.SearchRaw (= SearchGroup.Primary)
        │     └► assembled by pkg/search/factory.NewFromConfig:
        │          mode.BuildXxxMode ─► hybrid.HybridSearchImpl (concurrent multi-engine)
        │                                / apipool.ApipoolSearchImpl (rotation)
        │                                / provider.* (single provider)
        │          each provider/adapter ─► pkg/search/engine/* or external APIs
        │                                  ─► pkg/antirobot (rate limit / UA rotation; TLS fingerprint only in webfetch)
        ├► postSearchFilter (single-engine score/maxsize filtering, FilterByScore from core)
        ├► enrichFetchedTopN ─► ensureWebFetch (lazily initializes when cleanfetch/pdf_parser are off)
        │                      └► pkg/fetch/webfetch (fetch_top_n body extraction, SSRF+HEAD pre-checks+byte cap)
        └► finishWebSearch ─► pkg/llm Summarizer (streamed progress, falls back to raw)
                             ─► cacheInst.Store
```

### academicsearch (academic search)

```
mcp/tool_academic.go AcademicSearchHandler ─► doAcademicSearch
      ├► cache lookup (key = query|timeRange|engines)
      ├► academicSearcher.SearchAcademicRaw
      │     └► pkg/search/adapter AcademicAdapter
      │          ├► DOI/arXiv id detection (pkg/academic/paperid.go + lookup.go)
      │          │    → single-paper lookup (OpenAlex+Crossref concurrent / arXiv only)
      │          ├► otherwise 9-source Engine.Search in parallel (pkg/academic/*) ─► antirobot
      │          ├► merge & dedup + OA completion (pkg/academic/unpaywall.go, UNPAYWALL_EMAIL)
      │          └► enhance.EnhanceAcademicResults (RRF + citations/venue/PDF/recency)
      └► formatAcademicResults (AcademicAdapter.MergeContentWithErrors, per-engine error pass-through)
```

### cleanfetch (web fetching)

```
mcp/tool_cleanfetch.go CleanFetch (url + urls batch, merged & deduped, cap 5)
  └► fetchCleanPage (independent per URL)
        ├► validateURLSecurity (DNS-rebinding pre-check) + headCheck (size pre-check)
        ├► pkg/fetch/webfetch Fetcher.Fetch (TLS fingerprint + large-text spill saved_to_file)
        └► on failure ─► pkg/fetch/jina Reader.Fetch (needs proxy)
```

### pdf_parser (PDF parsing)

```
mcp/tool_pdf.go PDFParserHandler
      ├► parsePagesSpec (pages expression validation: "1-10", "1,3,5-7")
      ├► resolvePDFPath (local path/file:// vs remote http(s); remote goes through SSRF+HEAD pre-checks)
      └► pkg/fetch/webfetch Fetcher.FetchPDFWithPages (pages + pdf_parser.max_pages)
            ├► local: go-webfetch ledongthuc per-page extraction (keeps CJK cleanup / structure heuristics; comparison: docs/pdf-parser.md)
            │        └► optional PDFium dynamic library (pkg/fetch/pdfium, experimental): archives ship a standard library under third_party/pdfium/<arch>/; fallback=try once after the local library fails; primary=PDFium first; missing/unloadable library falls back automatically, MinerU and guard chains unchanged
            ├► remote: MinerU standard API (page_ranges first; when requested pages exceed the per-task limit (mineru_page_limit, default 600) or source page/URL is rejected, the source is downloaded, cropped per mineru_page_batch_size batches with qpdf and uploaded serially under the mineru_page_budget with per-batch MCP progress notifications, returning a complete ZIP URL)
            │        or webfetch pipeline routing PDF by Content-Type
            └► on truncation Result.Preamble states total pages and how to continue with pages
```

## 5. Gating of Network Integration Tests (internal/testenv)

Real-network integration tests (9 academic sources, 4 engines, real fetching) go through
the `internal/testenv` gate and are dynamically enabled or skipped by network scenario,
so no environment-caused false failures:

```go
func TestBaiduSearch(t *testing.T) {
    testenv.Require(t, testenv.Baidu)          // connectivity probe gate
    resp, err := engine.Search(...)
    if testenv.HandleSearchError(t, err) {     // CAPTCHA/WAF/timeout → scenario handling
        return
    }
    ...                                        // real assertions
}
```

The mode is selected by the `WS_TEST_NETWORK` environment variable (default `auto`):

| Mode | Behavior |
|------|----------|
| `auto` (default) | Reachable → run; unreachable / blocked by anti-bot (CAPTCHA/WAF) → **Skip** (with reason) |
| `on` (CI/forced) | Must run; unreachable or blocked → **t.Fatalf** (a disabled special case must fail rather than skip, so skips cannot mask engine regressions) |
| `off` | Always skip |

Also: `go test -short` always skips network integration tests (takes precedence over `WS_TEST_NETWORK=on`).
Note: non-scenario errors (engine logic bugs, assertion failures) are **not** swallowed by
HandleSearchError — they keep failing as usual.

### Fuzz testing (SSRF guards)

`mcp/security_fuzz_test.go` covers the three pure functions `validateURLSecurity` / `isPublicIP` / `isPrivateHostFast`, with seeds for decimal/hex/octal loopback, IPv4-mapped IPv6, cloud metadata addresses and non-http(s) schemes. Long local run:

```bash
go test -run=^$ -fuzz=FuzzValidateURLSecurity -fuzztime=30s ./mcp/
```

CI runs a 10s window inside the `test` job (the seed corpus always runs with plain `go test`). A new crasher is written to `mcp/testdata/fuzz/`; commit that directory together with the fix.

### MCP protocol contract tests

Interface regression for the MCP service (four transports, tool schemas and annotations, the `project` switch, time-range notice, response budget and `result_ref`, HTTP auth) is covered offline by `mcp/contract_test.go` using the official go-sdk client; see [mcp-testing.en.md](mcp-testing.en.md) for the optional Inspector CLI smoke and coverage boundaries.

## 6. Where to Change What (by flow)

- Cross-cutting request logic (cache, timeouts, params) → `mcp/tool_search.go` (`doWebSearch`).
- How engine results become the final list (concurrency, dedup, filter, sort) → `pkg/search/hybrid` + `pkg/search/core`.
- How results are scored → `pkg/search/enhance`.
- How results render to Markdown → `pkg/search/core/format_md.go` (shared by search/academic), `mcp/tool_academic.go formatAcademicResults`.
- Pre-checks & fallbacks of fetching tools → `mcp/security.go` (validateURLSecurity/headCheck) + `mcp/tool_cleanfetch.go` + `pkg/fetch/webfetch`.
- LLM summaries → `mcp/tool_summarize.go streamSummarize` (streamed progress) + `pkg/llm`.
- Tool registration/schema/descriptions → `mcp/server.go`; handlers & param structs → `mcp/tool*.go`.
- Service lifecycle/routing/auth → `server/` + `mcp/server.go AuthMiddleware/RegisterRouter`.

## 7. Internationalization (i18n)

Two languages are supported, `zh` and `en`, selected by the main config `language: auto|zh|en` (`auto` follows the system language). Each surface resolves it differently:

| Surface | Language source | When it applies |
|---|---|---|
| Logs | process default (`i18n.Configure(conf.Language)`) | at startup |
| MCP tool descriptions and parameter schemas | process default | fixed at tool registration; changing it needs a restart |
| HTTP (control center) | `Accept-Language` negotiation, falling back to the process default | per request |

**Catalogs**: `pkg/i18n/locales/<domain>.<lang>.json` — flat JSON, symbolic stable keys, values in go-i18n template syntax (`{{.Name}}` placeholders, `{"one": …, "other": …}` plural forms). Adding a language means adding one file per domain and appending its tag to `supported` in `pkg/i18n/language.go`; changing wording touches JSON only, never code.

| Domain | Contents | Call-site shape |
|---|---|---|
| `log.*` | every log message | `log.InfoT("log.cache.cleanup_started", "interval", d)` |
| `mcp.*` | tool descriptions, parameter docs, Resource descriptions and bodies | `i18n.T("mcp.tool.smartsearch.desc")`; parameter docs live in `jsonschema` tags |
| `dashboard.*` | control-center HTTP response strings | `i18n.TCtx(r.Context(), "dashboard.source.baidu.name")` |
| `web.*` | control-center frontend strings | `t('web.nav.overview')`, with data inlined by `serveIndex` |
| `tool.*` | notices/warnings/errors/progress that `mcp/` itself emits into MCP tool **results** | `i18n.T("tool.pdf.batch_start", "Index", i+1, …)` |
| `fetch.*` | same, produced by `pkg/fetch/**` (fetching, Jina, MinerU, Everything, sitefetch) | `i18n.T("fetch.mineru.err_quota_exhausted")` |
| `provider.*` | same, produced by `pkg/search/provider/**` (API providers and mcphub) | `i18n.T("provider.tavily.bad_status", "Status", code)` |
| `search.*` | same, produced by `pkg/search/{core,hybrid,adapter,apipool,engine}`, `pkg/llm`, `pkg/history`, `pkg/academic` | `i18n.T("search.hybrid.no_valid_results")` |

**Scope of tool-result localization (important)**: the `tool` / `fetch` / `provider` / `search` domains hold **only text this service authors** (notices, warnings, errors, progress, section headings). **External content is not governed**: fetched page bodies, result text returned by API providers, and Chinese strings coming from upstream libraries (e.g. the `预览（` that `cleanAgentHint` parses out of go-webfetch's `AgentHint`). **Leave `pkg/search/core/format_md.go`'s result-record skeleton alone** (`## 结果` / `**标题**` / `**url**` / `**内容**`, the date annotations, the fixed `usage_note` line) — that is the output contract frozen by `contract_test.go`. `BuildUserPrompt`'s LLM prompt, `enhance`'s stop-word and intent keyword tables, and `telemetry` / `antirobot`'s classification keywords are algorithmic inputs and stay as they are.

**Before changing an error message**: three places classify errors by **keyword**, and translating the text silently breaks them — `isAntiBotFailure` in `mcp/tool_search.go`, `ClassifyFailure` in `pkg/search/core/diagnostics.go`, and the error-kind check in `pkg/telemetry/errorkind.go`. Add the English keywords alongside the Chinese ones, or switch to a sentinel error (`errors.Is` plus a wrapper that carries the localized text).

**Conventions and guardrails** (`pkg/i18n/catalog_test.go` is the single entry point; run `go test ./pkg/i18n/` after any change):

1. **Adding a string**: pick a key first, never write a bare literal. Logs use `log.*T`; Go code uses `i18n.T` / `i18n.TCtx`; MCP parameter docs use `jsonschema:"mcp.param.<tool>.<field>"`; dashboard TS/TSX uses `t()`.
2. **Audit invariants**: every domain has identical key sets in zh and en; a key's `{{.Placeholder}}` set is identical across languages; keys referenced by code and keys present in the catalogs match in both directions (no missing entries, no dead ones); no brace syntax other than `{{.}}` and no bare `%` verbs.
3. **New domain**: add `locales/<domain>.<lang>.json` and extend `keyDomains` in `catalog_test.go`.
4. **Pass-through wrappers** (where the caller supplies the key) must be listed in `dynamicKeyAllowlist` in `catalog_test.go` with a stated reason; any other non-literal key fails the audit.
5. **Separators belong to the translation data**: concatenated segments (such as the smartsearch description) carry their own leading space in the English catalog, so the code never encodes "no space in Chinese, space in English" rules.
