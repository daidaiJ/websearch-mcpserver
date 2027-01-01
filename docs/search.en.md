# Search Modes, Engines & MCP Tools

[English](search.en.md) | [中文](search.md)

## Contents

- [Search Modes](#search-modes)
- [Engine Reference](#engine-reference)
- [Relevance Scoring](#relevance-scoring)
  - [General Search Scoring (Wigolo)](#general-search-scoring-wigolo)
  - [MMR Diversity Re-ranking](#mmr-diversity-re-ranking)
  - [Academic Search Scoring](#academic-search-scoring)
- [Response Behavior & Reliability](#response-behavior--reliability)
- [SmartSearch Advanced Config](#smartsearch-advanced-config)
- [Apipool Config](#apipool-config)
- [MCP Tools](#mcp-tools)
  - [`smartsearch` — General Web Search](#smartsearch--general-web-search)
  - [`academicsearch` — Academic Paper Search](#academicsearch--academic-paper-search)
  - [`cleanfetch` — Web Content Fetch](#cleanfetch--web-content-fetch)
  - [`pdf_parser` — PDF Parsing](#pdf_parser--pdf-parsing)
  - [`file_search` — Local File Quick Search](#file_search--local-file-quick-search)
- [Academic Search Tips](#academic-search-tips)

---

## Search Modes

| Mode | Description | Key Required |
|------|-------------|--------------|
| `engine` | Baidu web search + Bing + so360 / Sogou / Mojeek (if enabled) concurrently (DuckDuckGo / Wikipedia / Google News join when a proxy is available, Google when enabled, GitHub when `github.enabled`) | **None** |
| `baidu` | Baidu Qianfan search (`enable_ai_search` controls endpoint), falls back to Baidu web search; uses Baidu web search directly when no SK | `BAIDU_SK` (optional) |
| `apipool` | API key pool rotation: one provider per request, auto-switch on failure; supports `round-robin` / `priority` / `weighted` strategies; web-engine fallback | All optional |
| `tavily` | Tavily Search API ([get key](https://app.tavily.com/home)) | `TAVILY_SK` |
| `exa` | Exa Web Search API ([get key](https://dashboard.exa.ai/api-keys)) | `EXA_API_KEY` |
| `anysearch` | AnySearch API ([get key](https://www.anysearch.com/console/api-keys)); anonymous tier (no auth header, IP-rate-limited) when keyless | `ANYSEARCH_API_KEY` (optional) |
| `doubao` | Doubao Search Global / Custom ([get key](https://console.volcengine.com/search-infinity/api-key)) | `DOUBAO_SEARCH_API_KEY` |
| `yuanbao` | Tencent Yuanbao Search (API KEY mode; [docs](https://cloud.tencent.com/document/product/1806/130615)) | `TENCENTCLOUD_WSA_APIKEY` |
| `firecrawl` | Firecrawl Search ([docs](https://docs.firecrawl.dev)); keyless tier (1,000 credits per egress IP per month) when no key | `FIRECRAWL_API_KEY` (optional) |
| `youcom` | You.com Search ([docs](https://you.com/docs)); free MCP tier (100 queries per egress IP per day) when no key; a proxy is usually required from mainland networks | `YDC_API_KEY` (optional) |
| `hybrid` | Full mix (Anysearch + Baidu AI + Baidu web + so360 + Sogou + Mojeek + Wikipedia + Google News + GitHub if enabled + Tavily + Exa + Doubao if keyed + Yuanbao if keyed + TinyFish if keyed + Keenable if keyed or explicitly enabled + Firecrawl if keyed or explicitly enabled + You.com if keyed or explicitly enabled + Bing + DuckDuckGo + Google) | All optional |
| `mcphub` | Keyless hosted-MCP cascade: parallel → anysearch → exa → firecrawl, cool down and switch on failure; optional per-server key | **None** (optional key) |

> All modes auto-fallback on primary engine failure. Single-provider modes that require a key auto-degrade to `engine`; AnySearch / Firecrawl / You.com have keyless tiers and are exempt. When You.com relies on a proxy, also enable `proxy.api_providers: true`; otherwise it fails fast as if no proxy were available. `baidu`/`tavily`/`exa`/`anysearch`/`doubao`/`yuanbao`/`firecrawl`/`youcom` all support `sk_list` multi-key rotation (duplicate keys within one provider are deduplicated automatically); `sk_list` falls back to `api_key` as a single-element list when empty.
>
> **Recommended**: use **`mcphub` for zero-key deployments** (hosted-MCP cascade with cooldown and local-engine/Bing degradation) and **`apipool` when API keys are available** (multi-provider key rotation with automatic failover and web-engine fallback). `engine` remains the choice when only local web engines are needed and MCP is not desired.

**Mode → engine mapping** (from `pkg/search/factory.go`):

| Mode | Engines |
|------|---------|
| `engine` | Baidu web + Bing + so360 (if enabled) + Sogou (if enabled) + Mojeek (if enabled) + Google (if enabled) + DuckDuckGo / Wikipedia / Google News (if proxy available) + GitHub (if enabled), concurrent |
| `baidu` | Baidu Qianfan (`enable_ai_search` controls endpoint) → falls back to Baidu web search |
| `tavily` | Tavily; falls back to Bing when no key |
| `exa` | Exa; falls back to Bing when no key |
| `anysearch` | AnySearch; key-pool rotation with keys, anonymous tier (no auth header, IP-rate-limited) when keyless |
| `doubao` | Doubao Search Global/Custom (`doubao.version`); falls back to Bing when no key |
| `yuanbao` | Tencent Yuanbao Search (API KEY mode); once the local monthly cap is hit the source is treated as unavailable and falls back to Bing |
| `firecrawl` | Firecrawl Search; keyless tier without a key, Bearer tier with one; falls back to Bing when unavailable |
| `youcom` | You.com Search; free MCP tier without a key, REST with one; fails fast without a proxy and falls back to Bing |
| `apipool` | Rotates anysearch / baidu / tavily / exa in configured order (`doubao` / `yuanbao` / `tinyfish` / `keenable` / `firecrawl` / `youcom` must be listed in `apipool.engines`), Baidu web search always last |
| `hybrid` | Anysearch + Baidu AI + Baidu web + so360 + Sogou + Mojeek + Wikipedia + Google News + GitHub (if enabled) + Tavily + Exa + Doubao (if keyed) + Yuanbao (if keyed) + TinyFish (if keyed) + Keenable (if keyed or explicitly enabled) + Firecrawl (if keyed or explicitly enabled) + You.com (if keyed or explicitly enabled) + Bing + Google + DuckDuckGo, concurrent |
| `mcphub` | Cascades hosted MCP servers in `mcp_hub.servers` order (default parallel → anysearch → exa → firecrawl), one per request; cools down and switches on failure, falls back to Bing when all fail |

---

## Engine Reference

**General-purpose engines**:

| Config Name | Engine | Returns Score | Needs Proxy |
|-------------|--------|---------------|-------------|
| `baidu` | Baidu web search (built-in, `tn=json`) | ❌ | No |
| `bing` | Bing (built-in) | ❌ | No |
| `duckduckgo` | DuckDuckGo | ❌ | Yes (auto-detected) |
| `google` | Google (disabled by default, anti-bot blocked) | ❌ | Yes |
| `tavily_api` | Tavily Search API | ✅ | No |
| `exa` | Exa Web Search API | ❌ | No |
| `anysearch` | AnySearch API (built-in local blacklist filtering) | ❌ | No |
| `doubao` | Doubao Search Global/Custom API (local blacklist; Custom returns score) | ✅ | No |
| `yuanbao` | Tencent Yuanbao Search API KEY mode (local blacklist; returns a 0-1 relevance score) | ✅ | No |
| `firecrawl` | Firecrawl Search API (keyless or Bearer tier; optional news source) | ❌ | No (keyless tier is directly reachable from mainland networks) |
| `youcom` | You.com Search API (REST with a key, free MCP without; structured `page_age` dates) | ❌ | Yes (the free tier requires a proxy by default) |
| `baidu_api` | Baidu Qianfan search (`enable_ai_search` controls endpoint) | ❌ | No |
| `so360` | 360 Search (HTML, second Chinese index; disabled by default, enable via `so360.enabled`) | ❌ | No |
| `sogou` | Sogou Search (HTML, third Chinese index; disabled by default, enable via `sogou.enabled`; antispider blocks surface as that engine's failure) | ❌ | No |
| `mojeek` | Mojeek (HTML, independent English index; disabled by default, enable via `mojeek.enabled`; altcha PoW challenges are solved in-process) | ❌ | No |
| `wikipedia` | Wikipedia MediaWiki API (reference source; disabled by default, enable via `wikipedia.enabled`, `lang` picks the edition) | ❌ | Yes (auto-detected) |
| `google_news` | Google News RSS (redirect links resolved to publisher URLs, structured publish dates; disabled by default, enable via `google_news.enabled`, `edition` picks the locale) | ❌ | Yes (auto-detected) |
| `github` | GitHub REST API repository search (zero-key anonymous tier 10 searches/min; PAT raises it to 30/min; structured creation dates with ★/language metadata; disabled by default, enable via `github.enabled`, PAT via `github.api_key`/`token_list`; on API failure or zero results it automatically falls back to Bing with `site:github.com`) | No (PAT optional) | No |

**Academic engines** (no keys required):

| Engine | Description | Needs Proxy |
|--------|-------------|-------------|
| `arxiv` | Preprints (CS/AI/physics) | No |
| `crossref` | All-discipline DOI metadata | No |
| `openalex` | All-discipline open scholarly graph | No |
| `pubmed` | Biomedical literature | No |
| `europepmc` | Europe PMC (biomedical / PubMed supplement, full text) | No |
| `dblp` | DBLP (CS conference/journal index) | No |
| `doaj` | DOAJ (open-access journals directory) | No |
| `semantic_scholar` | Semantic scholar (disabled by default) | Yes (auto-detected) |
| `google_scholar` | All-discipline academic search (disabled by default) | Yes (auto-detected) |

> **Network availability**: Google / DuckDuckGo / Crossref / Google Scholar are unstable under `network: china` without a proxy (may time out or be blocked by anti-bot measures); Bing web scraping may also time out. Failed engines are auto-skipped/fallback and do not affect other engines' results; partial academic-engine failures append a "some engines failed this run" note to results.

---

## Relevance Scoring

### General Search Scoring (Wigolo)

Multi-engine results go through the following pipeline (fully heuristic, no AI model):

1. **RRF fusion ranking** (Reciprocal Rank Fusion, K=60) — fuses multi-engine results by rank
2. **Lexical alignment** — word-level matching between query and result title/content
3. **Rare-term / phrase contiguity** — rare terms and contiguous phrase hits weighted higher
4. **Domain-quality penalty** — down-weights brand / e-commerce / dictionary mismatches
5. **Consensus / authority / recency boosts** — multi-engine consensus, authority sites (data/statistics intents additionally favor official primary sources; disable with `smartsearch.primary_source_boost: false`), recency
6. **Global low-score threshold** — results with `final_score < relevance_threshold` (default 0.05) are dropped, keeping only Top-1 (and at least 2 results)

Config: `smartsearch.enhance` (default true), `smartsearch.primary_source_boost` (default true), `smartsearch.relevance_threshold` (default 0.05).

**Benchmark and tuning**: `bench/tuning` is inspired by the public benchmark in the open-source [`dsh-web-search`](https://github.com/fangchenghao/dsh-web-search) project. It replays that project's MIT-licensed corpus (20 bilingual queries with real engine snapshots) through this scoring pipeline, sweeps RRF K, boost scales, threshold, MMR and engine weights, and reports P@8 / R@8 / MRR@8 with paired-bootstrap 95% CIs and per-query wins/losses. The defaults are the most stable configuration; the only significant effect is that disabling the authority boost clearly hurts. Full results, limitations and the design for tuning on your own history are in [search-quality.en.md](search-quality.en.md).

### MMR Diversity Re-ranking

Runs after score filtering and before `max_size` truncation — greedy MMR re-ranking (Token Jaccard similarity) breaks up highly similar same-topic results (mirror / repost / same-source blogs), with Top-1 protection.

```yaml
smartsearch:
  mmr:
    enabled: true      # Master switch (default true)
    lambda: 0.7        # Relevance weight [0,1]; higher = more relevance, lower = more diversity (default 0.7)
    target_count: 0    # Target count after MMR; 0 = follow max_size (capped at max_size by default; no extra truncation when max_size is unlimited)
```

### Academic Search Scoring

Nine academic engines are fused via RRF ranking with academic-specific signals:

- **Citation count** (log-compressed, clamped [1.0, 1.7])
- **High-impact journal / conference** boost
- **PDF full-text availability**
- **Recency factor** (×1.15 for the last year on time-sensitive queries)

Low-score papers are auto-filtered (Top-1 + per-engine floor). Config: `academic.enhance` (default true), `academic.threshold` (default 0.02), independent of smartsearch.

---

## Response Behavior & Reliability

Response behaviors introduced in phases 1-3, shared by `smartsearch` and `academicsearch` (equally effective on the HTTP MCP endpoint):

**Failure list (empty results are explainable)**: main-engine failures no longer fall back silently — the response ends with a structured failure list carrying engine name, failure kind (`timeout` / `rate_limit` (with remaining cooldown seconds) / `challenge` / `off_topic` / `error`) and a short reason; gated/benched engines include the cause and expected recovery time. The failure list is never written to cache and is exempt from any budget or dump trimming, aligned with the academic search per-engine error reporting.

**Request cancellation and per-engine soft timeout**: the MCP request context flows through the search orchestration into every engine's HTTP request, so a client disconnect or request deadline stops the wait instead of letting a background slow engine hold the call. `smartsearch.engine_timeout_sec` (default 10s) is a per-engine soft timeout: a timed-out engine is reported as `timeout` in the failure list while other engines still return results. Legacy engine implementations get the same protection — the orchestrator stops waiting and keeps the request path unblocked.

**Filter diagnostics (filter_diagnostics)**: when filtered results are ≤3, the response lists each filter's drop counts (global threshold / MMR / per-engine score, etc.) with relaxation hints, separating "nothing found" from "filtered away".

**Off-topic whole-bucket guard (`smartsearch.off_topic_guard`)**: when a whole engine bucket shows almost no lexical echo of the query (the HTTP-200 decoy-page signature), it is reported as `off_topic` in the failure list. Three states: `shadow` (default — record only, keep the bucket, accumulating calibration data) / `enforce` (actually drop) / `off`.

**Result date provenance**: each result date carries a `date_source` state — `structured` (from the engine API) / `snippet` (parsed from snippet text, weak) / `undated`; academic results use the same scheme. Response headers carry `retrieved_at` (search time; on cache hits the original search time) and `cache_age_seconds`, plus a fixed `usage_note`: snippet dates only locate sources — verify dates, amounts and versions on the page itself before citing.

**Oversize response dump**: when the rendered result exceeds `smartsearch.inline_max_chars` (default 32768, negative = disabled), the full text is written to `fetchdata/search-*.md` (zero loss; stale files lazily cleaned after 7 days). The inline response keeps bodies by rank: leading results keep their full text, tail entries keep title/URL/source/excerpt and carry a "body omitted" marker. The response also retains provenance, counts, the file path and a `result_ref`; read the complete body through `cleanfetch`; failures remain in the initial response. If the fixed skeleton alone exceeds the limit (for example, results carry no bodies), it falls back to the whole-response preview. Live and ordinary cache-hit paths share this flow, with fresh references on cache hits. Saved enriched results are identified by structured state and are not persisted; file-path wording in ordinary content does not affect caching. Web keys use `web:v3:`: older web entries are not reused and expire under their existing TTL, so the first request may be a cold-cache lookup. Academic caching is unchanged.

**Unified tool response budget**: single-query smartsearch keeps the ranked inline dump above; all other tools (cleanfetch single/batch, academicsearch, pdf_parser, file_search, search_history, and the combined smartsearch batch response) share a ~32 KiB (32,768-character) text ceiling. Oversized output writes the complete text to the same `search-*.md` temp file and returns a `result_ref`, keeping only a head/tail preview inline (trailing failure lists/diagnostics survive) that can be read in chunks through `cleanfetch`; if persistence fails the response falls back to inline text so content is never lost.

**Freshness-aware cache TTL**: smartsearch `time_range` ≤1 month → 24h, otherwise the default 6h; academic `time_range` buckets day → 1h / week → 6h (default) / month → 24h. Time-sensitive queries no longer hit stale cache.

**Web cache isolation**: smartsearch partitions cached results by query, effective `time_range`, and `fetch_top_n`. Page enrichment and summaries retain the same time window. Omitted or null means 3 months; explicit `0` omits the time filter. Request-specific time settings do not mutate shared providers; ordinary SearchRaw retains constructor defaults. Legacy web entries without a time window are not reused and remain subject to existing cleanup. Precision depends on each source: some providers use discrete ranges, while some web engines and Bing fallback have no time parameter. Omitting filters does not guarantee the absence of upstream defaults or accurate dates on every result. When the caller explicitly passes `time_range` (>0) and the backend that actually served the results did not apply a time filter, the response header explicitly notes that the mode did not apply the time filter, so unfiltered results are not mistaken for satisfying a freshness constraint. In `mcphub`, only Firecrawl's `firecrawl_search` currently accepts `tbs`: the lookback is converted to a custom date range (`cdr:1,cd_min:M/D/YYYY,cd_max:M/D/YYYY`) and applied upstream. Parallel / AnySearch / Exa MCP tools have no time field and ignore the filter, so results from them (or degraded local engines / Bing without time parameters) still carry the not-applied notice.

**Persisted circuit-breaker state**: engine cooldown/rate-limit state lives in a unified registry persisted to `engine_health.json` (next to the cache DB, 24h memory window, advisory semantics); after a restart, unexpired cooldowns are adopted automatically so dead engines are not re-hit. Currently covers DuckDuckGo / arXiv.

**Status Resources**: `search://capabilities` (version / engine list / capabilities) and `search://health` (engine health / circuit breaking / cache hits) are exposed as read-only MCP Resources — no tool slots consumed, no secrets in responses; `mcp_resources: false` disables them entirely (enabled by default).

**Off-topic calibration replay**: guard decisions in `shadow` mode are recorded as `guard` telemetry events (mode, reference echo ratio, and each engine bucket's echo ratio/count — no URLs or page text). `go run ./tools/guardreplay -db <dashboard.db>` replays them against candidate thresholds such as 0.15/0.25/0.35/0.5 and reports which buckets enforce would drop, how many queries are affected, and samples; `-json` emits machine-readable output.

**Prometheus observability**: `GET /metrics` exposes in-process metrics (in-flight requests, uptime, goroutines, heap allocation) plus tool/provider request, success/failure, cache-hit counts and latency buckets aggregated by in-process counters in standard text format (read-only, privacy-preserving, no SQLite read-back on scrape). See [docs/api.en.md](api.en.md#observability-endpoint).

---

## SmartSearch Advanced Config

The `smartsearch` section controls result filtering, truncation, and output format:

```yaml
smartsearch:
  max_size: 10           # Global max results (truncated by score), 0 = unlimited
  fetch_top_n: 0         # Server-side default body-fetch count (applies when the agent omits fetch_top_n), default 0 = no fetch (same as before);
                         # set 1-5 to fetch full text by default too (API engines use the fast path, web engines fetch internally)
  show_meta: true        # Show engine source and relevance score in output (default true)
  enhance: true          # Local scoring enhancement (RRF fusion + lexical alignment + domain quality + boosts + threshold), default true
  relevance_threshold: 0.05  # Relevance threshold after enhancement; below this is filtered (Top-1 protected), default 0.05
  inline_max_chars: 32768    # Inline render limit; over the limit the result is dumped to a file (0=default, negative=disable)
  off_topic_guard: shadow    # Off-topic bucket guard: shadow (default, record only) / enforce / off
  engine_timeout_sec: 10     # Per-engine soft timeout (seconds); a timed-out engine is reported as timeout; negative = request deadline only
  mmr:                       # MMR diversity re-ranking (breaks up same-topic similar results)
    enabled: true            # Master switch (default true)
    lambda: 0.7              # Relevance weight [0,1]; higher = more relevance, lower = more diversity (default 0.7)
    target_count: 0          # Target count after MMR; 0 = follow max_size (capped at max_size by default; no extra truncation when max_size is unlimited)
  engines:
    tavily_api:        # Tavily API (returns score, supports min_score)
      min_score: 0.5   # Minimum relevance score threshold, 0 = no filter
      max_size: 6      # Per-engine max results (default 4)
      weight: 1.0      # Engine weight, affects RRF fusion score (when enhance=true), 0 = default 1.0
    bing:              # Bing (no score, min_score ignored)
      max_size: 4
    baidu_api:         # Baidu Qianfan Search (no score, enable_ai_search controls endpoint)
      max_size: 5
    baidu:             # Baidu web search (no score)
      max_size: 5
    google:            # Google (disabled by default, anti-bot blocked)
      max_size: 4
    duckduckgo:        # DuckDuckGo (no score, needs proxy)
      max_size: 4
    anysearch:         # AnySearch (no score)
      max_size: 4
    doubao:            # Doubao Search (Custom returns score; Global does not)
      min_score: 0
      max_size: 4
    yuanbao:           # Tencent Yuanbao Search (returns a 0-1 relevance score)
      min_score: 0
      max_size: 4
```

**Score filtering logic**:
- Engine returns score: filter by `min_score`, keep `max_size` results
- Engine returns no score: ignore `min_score`, take `min(max_size, ⌈global_max_size / engine_count⌉)`
- Global `max_size`: with scores → sort by score and truncate; without scores → round-robin distribution across engines

---

## Apipool Config

The `apipool` section controls provider selection strategy, priority order and weights for `mode: apipool`:

```yaml
apipool:
  strategy: weighted      # round-robin (default) / priority / weighted
  engines:                # Provider priority order (default [anysearch, baidu, tavily, exa])
    - anysearch
    - baidu
    - tavily
    - exa
    # - doubao            # not in the default list; add explicitly when you have a key
    # - yuanbao           # not in the default list; add explicitly when you have a key
  weights:                # weighted strategy weights (per-key; defaults below)
    anysearch: 30000
    baidu: 1500
    tavily: 1200
    exa: 1200
    doubao: 500           # free-tier 500 credits/month
    yuanbao: 0            # Pay-as-you-go source stays out of weighted starts unless given a positive weight
```

**Strategy details**:
- **`round-robin`** (default): rotates the starting provider across requests; within a single request, exhausts all available SKs in the current provider before falling back to the next
- **`priority`**: always starts from the first provider; exhausts all SKs → switches to next provider → web-engine fallback
- **`weighted`**: weighted-random selection of the starting provider, which naturally spreads request bursts across providers. A provider's effective weight = **configured weight × currently available SK count** (auto-shrinks when SKs cool down, self-healing); providers absent from the weight table count as 1; an explicit `0` excludes a provider from weighted starting selection (it stays in the failure-switch chain); when all weights are 0 it degrades to round-robin. The web-engine fallback has no key pool and a fixed weight of 1

**Default weights** (overridable via `apipool.weights`): `anysearch=30000`, `baidu=1500`, `tavily=1200`, `exa=1200`, `doubao=500` (free-tier monthly credits), `tinyfish=1200` (12,000 free searches/day), `keenable=800` (keyless public tier, per-IP rate limit), `firecrawl=800` (keyless tier, 1,000 credits/month), `youcom=500` (free tier, 100 queries/day)

**Workflow**: select provider → `pool.Next()` → call API → success / mark key cooldown 30 min → retry next SK in same provider → all exhausted → next provider → all failed → web-engine fallback

---

## Keyless MCP Hub Cascade

`mode: mcphub` needs no API key: it calls hosted MCP servers in `mcp_hub.servers` order, one per request. A failed server cools down (60s by default) and the hub cascades to the next. After the whole rotation pool fails, the hub degrades through `fallback_engines` and finally the existing `smartsearch` Bing fallback (`bing.enabled=true`). This is routing/failover, not result merging across providers.

Outbound calls forward the inbound MCP request's `User-Agent` (the agent host's real UA); stdio, background work, or an invalid UA falls back to the built-in desktop UA.

| Server | MCP endpoint | Keyless | Proxy | Search / fetch tool | Optional key |
|--------|--------------|---------|------------------|---------------------|--------------|
| `parallel` | `https://search.parallel.ai/mcp` | ✅ | ❌ (direct) | `web_search` / `web_fetch` | https://platform.parallel.ai/ |
| `anysearch` | `https://api.anysearch.com/mcp` | ✅ (IP-rate-limited) | ❌ (direct, China-friendly) | `search` / `extract` | https://www.anysearch.com/console/api-keys |
| `exa` | `https://mcp.exa.ai/mcp` | ✅ (low anonymous limit) | proxied when available | `web_search_exa` / `web_fetch_exa` | https://dashboard.exa.ai/api-keys |
| `firecrawl` | `https://mcp.firecrawl.dev/v2/mcp` | ✅ (per-IP daily cap) | proxied when available | `firecrawl_search` / `firecrawl_scrape` | https://www.firecrawl.dev/app/api-keys |

- **The proxy is a reachability optimization, not an admission requirement**: `exa` and `firecrawl` use the proxy when one is detected and connect directly otherwise, so a missing proxy no longer drops them from the rotation. Override per server with `requires_proxy` (`true` = hard requirement, skipped without a proxy; `false` = always direct); `parallel` and `anysearch` always connect directly. A proxy that appears or disappears at runtime takes effect on the next request, with no restart.
- **Keys are optional**: leave `api_key`/`sk_list` empty for the anonymous keyless tier; when configured, the hub sends the provider-specific auth header and rotates multiple keys. An auth failure (401/403/unauthorized/forbidden/invalid api key) marks only that key invalid for 30 minutes and tries the next; the server cools down and cascades only after the key pool is exhausted. Connection/timeout errors cool down that server and cascade, leaving the remaining keys available. Keys stay in local config and never appear in logs or responses.
- **Mainland China direct-connect check (2026-10-20, Anhui Unicom)**: all four endpoints were reachable without a proxy; AnySearch returned the most consistent Chinese-language results, Parallel had the lowest latency, Exa hit its anonymous limit after roughly 7 rapid calls (recovered in ~60s), and Firecrawl's keyless allowance is per egress IP. The proxy flags reflect China-friendliness by default (`exa`/`firecrawl` use a proxy when available and connect directly otherwise) and can be overridden per server for your own egress.
- **Strategy**: `priority` (default, stability first) always starts from the first healthy server; `round-robin` rotates the starting server across requests.
- **Local-engine load rotation**: `rotation_engines` appends local engines (`so360`, `bing`, `baidu_web`, …) to the main rotation pool after the MCP servers. For example `[so360]` sends roughly 1/5 of requests to so360, reducing MCP anonymous-limit pressure; reduce the `servers` list (e.g. parallel + so360) to give engines a larger share.
- **Degradation chain**: after the whole rotation pool (MCP → `rotation_engines`) fails, the hub tries `fallback_engines` in order; default `[bing, so360]` (unavailable engines are skipped — so360 is off by default, so a default install usually degrades through Bing only), explicit `[]` disables local degradation. If those fail too, the existing `smartsearch` fallback still switches to Bing, matching the other modes.
- **Cooldown**: connection/rate-limit errors cool down that backend; auth errors first try the next key within that server and cool down/cascade only when the key pool is exhausted. A site-level "unsupported page" only skips the current URL. When every backend is cooling down the hub fails fast so the caller can fall back to Bing.
- **Upstream sources**: `servers[].name` accepts built-in presets (`parallel` / `anysearch` / `exa` / `firecrawl`) or custom upstreams registered from Go extension packages via `mcphub.RegisterUpstream` (example: `youcom` from `examples/youcom-hub`; see [extending.en.md](extending.en.md)). Request arguments and response parsing are fixed by each upstream descriptor, so arbitrary MCP tools cannot be wired through config alone; adding a built-in upstream requires a new preset and parser in `pkg/search/provider/mcphub`.
- **Time range**: in `mcphub` mode, `smartsearch.time_range` (>0) applies only to Firecrawl: `firecrawl_search` accepts `tbs`, converted from the lookback to the custom date range `cdr:1,cd_min:M/D/YYYY,cd_max:M/D/YYYY` (`0` = unlimited, not sent). Parallel / AnySearch / Exa MCP tool schemas have no time field, so they ignore the filter and participate as normal search backends. An explicit `time_range` whose result backend did not apply the filter gets a response-header notice. Use `engine`/`apipool` native engines or read the source page when another source needs precise time filtering.

```yaml
mode: mcphub
mcp_hub:
  enabled: true
  strategy: priority        # priority (default) / round-robin
  timeout_sec: 20
  fetch_timeout_sec: 45     # one hub fetch across backends
  cooldown_sec: 60
  max_results: 10
  max_fetch_chars: 200000
  fetch_mode: off           # off (default) / fallback / prefer
  rotation_engines: []      # local engines in the main rotation, e.g. [so360]
  fallback_engines: [bing, so360]  # after rotation; [] disables local fallback (Bing still applies)
  servers:                  # omit for the default four
    - name: parallel
    - name: anysearch
    - name: exa
    - name: firecrawl
```

### `mcp_hub.fetch_mode` — route cleanfetch through hosted MCP too

| Value | Behavior |
|-------|----------|
| `off` (default) | Keep the existing cleanfetch path: webfetch → Jina Reader |
| `fallback` | Run webfetch → Jina first; only if both fail, try the remote chain (hosted MCP → provider fetch APIs) |
| `prefer` | Try the remote chain first (hosted MCP → provider fetch APIs); on failure degrade to webfetch → Jina |

Degradation and safety:

- **Both layers fail** → aggregate error keeps both causes for diagnosis.
- **PDF stays local**: URLs ending in `.pdf` always use the local PDF/MinerU pipeline, preserving page ranges and OCR.
- **Preflight still runs**: `validateURLSecurity` (private IP/DNS rebinding) and `headCheck` (size cap) execute before any MCP fetch.
- **Output cap**: at most `mcp_hub.max_fetch_chars` characters per page; truncation reports the original length.
- **Remote chain order**: hosted MCP (server-side rendering, so it gets the body of JS pages) → provider fetch APIs (TinyFish/Keenable/AnySearch extract, plain HTTP fetching) → local webfetch/Jina; the first success returns. Hosted MCP comes first because provider fetch APIs only return the app shell for client-rendered pages (TinyFish returns a 56-character shell for a plain SPA in our test), so putting them first would shut the renderers out.
- **Overlap with apipool providers**: the hosted MCP `exa` / `anysearch` and the same-named apipool / hybrid providers point at different entrances of the same upstream (the former usually the anonymous per-egress-IP tier, the latter your configured key). Allowances are accounted separately but share the egress IP, so preferring hosted MCP consumes the anonymous tier first.
- **Separate cooldowns**: search and fetch track failures independently, so a site-level fetch error does not cool down search. When `mode=mcphub` and `fetch_mode` is not off, cleanfetch reuses the search hub, sharing its key pool and cooldown tables.
- **Requires `cleanfetch.enabled=true`**; `fetch_mode` only affects URL fetching, not `result_ref` reads.

---

## MCP Tools

> Tool registration conditions: `smartsearch` needs `bing.enabled=true`; `academicsearch` needs `academic.enabled=true`; `cleanfetch` is always registered; `cleanfetch.enabled` only gates URL fetching; `pdf_parser` needs `pdf_parser.enabled=true`; `file_search` has no switch — it is registered when the lazy probe of the Everything HTTP Server at first MCP client connection succeeds, and stays hidden otherwise.

### `smartsearch` — General Web Search

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `query` | string | ❌ | Search keyword; provide exactly one of `query` or `queries` |
| `queries` | string[] | ❌ | Batch queries (up to 5), mutually exclusive with `query`; each runs independently and results are returned in per-query sections, so one failure does not hide the others |
| `intent` | string | ❌ | Search intent (only effective when LLM is enabled; auto-removed to save context when disabled) |
| `time_range` | int | ❌ | Search time range in months, default 3. `1`=last month, `6`=last 6 months, `12`=last year, `0`=unlimited. Doubao Custom maps this to `OneDay`/`OneWeek`/`OneMonth`/`OneYear`; Yuanbao maps it to `dN`/`mN`/`yN`; Doubao Global has no time-filter API and ignores it; `mcphub` applies it only through Firecrawl `tbs` (custom date range), while other upstreams ignore it and may trigger the not-applied notice |
| `depth` | string | ❌ | Depth preset: `fast` (no body fetch) / `balanced` (default, follows `fetch_top_n`) / `deep` (fetches the top 3 bodies and enables a 24,000-character budget by default); explicit `fetch_top_n` / `max_chars` win. Shapes web result bodies only |
| `sources` | string[] | ❌ | Source types: `web` (default) / `academic`; both may be requested, and `academic` requires `academic.enabled=true` |
| `max_chars` | int | ❌ | Total web-body character budget for this call, shared across web results; omit or `0` for no extra trimming. When exceeded, the budget is allocated in result order: leading results keep their bodies first, each entry retains at least 200 characters (a tiny budget starts from the first entry), and the tail is truncated with a hint to read the full text via `cleanfetch`. Affects web sources only |
| `fetch_top_n` | int | ❌ | Body-fetch mode: when omitted, behaves as before — only engine/provider-provided content is returned (server config `smartsearch.fetch_top_n` can change the default, default `0` = no fetch); `0` means title+snippet+URL only; `1-5` obtains page-original text for the top N results — API engines that support full-text params (Tavily/Exa/Doubao) use the fast path directly, web engines fetch internally (no `cleanfetch.enabled` needed, webfetch lazily initializes); results already carrying sufficient body text are skipped; anti-bot blocks (JS challenge/WAF) are explicitly annotated on the result; redirected pages gain a final-URL line before the body; batch `queries` share one body-fetch budget |
| `include_domains` | string[] | ❌ | Keep only web results from these domains (subdomains included), up to 20 entries; `example.com`, `www.example.com`, `*.example.com` and full URLs are normalized to a host. Omit to leave the whitelist unset; exclusions win when both lists match. Filtering runs before body fetching and result truncation |
| `exclude_domains` | string[] | ❌ | Drop web results from these domains (subdomains included), up to 20 entries; same input forms as `include_domains`. Takes precedence over the whitelist, and dropped results are not fetched by `fetch_top_n`. Applies to web sources only |

Web and academic sources run concurrently when both are selected. Results appear in web-then-academic order. If one source fails, the response includes the available results and the failure reason. If both fail, the query returns an error. When some academic engines fail, available papers are still returned; partial results use a 10-minute short cache, and the next identical query retries only the failed engines before merging fresh hits. Academic keyword queries with zero hits return a successful empty result instead of a source failure; exact DOI / arXiv lookup misses still count as failed lookups.

`depth`, `max_chars` and `fetch_top_n` shape the web section's bodies only. An academic-only request (`sources: ["academic"]`) that passes any of them explicitly returns an error instead of silently ignoring the parameter; in a mixed request the academic section follows its own defaults. `include_domains` / `exclude_domains` likewise apply to web sources only and are rejected on an academic-only request.

**Domain filter semantics**: matching is a host suffix check on each result URL — `example.com` covers all of its subdomains, and the `www.` prefix and letter case are ignored; `exclude_domains` wins over the whitelist. Filtering runs after engine results are merged and before per-engine `max_size` truncation and `fetch_top_n` fetching: the hybrid orchestrator filters by request context before per-engine maxsize, so a whitelisted result with a lower rank is not truncated away first, and excluded URLs do not consume fetch budget. The cache key contains both normalized lists, so distinct filter conditions never share entries; list order does not affect the key or matching.

Results include engine source and relevance score by default (for engines that support scores like Tavily / Doubao Custom). Disable via `smartsearch.show_meta: false`.

**LLM summarization**: with the `llm` section configured, `smartsearch` accepts `intent` and generates a structured summary; the summary stage pushes tokens in real time via MCP progress notifications, auto-cancels on client disconnect, and falls back to non-streaming summary on failure.

**Scope boundary**: current facts, web leads and documentation lookups; for systematic literature reviews or academic questions needing citation data, use `academicsearch`.

### `search_history` — Local Search History (experimental, disabled by default)

> **Experimental (idea)**: utility not yet confirmed — off by default for evaluation; it becomes a formal tool once real-world use proves its value.

Registered when `search_history.enabled: true`. FTS5 full-text search over the history this server itself recorded: every successful `smartsearch` writes the query + a result snapshot (title/URL/truncated snippet, up to 20 per search), letting the model reuse already-fetched results instead of re-searching.

| Parameter | Type | Required | Description |
|------|------|------|------|
| `query` | string | ❌ | History lookup keywords (FTS5 matches queries and result titles/snippets); omit or empty = most recent history (newest first) |
| `limit` | int | ❌ | Max entries returned (default 10, hard cap 50) |
| `offset` | int | ❌ | Pagination offset (default 0) |

Data stays in local SQLite (`search_history.storage_path`, default `history/search-history.db` next to the exe), never leaves the machine and never contains keys; retention defaults to 30 days (`search_history.retention_days`), expired rows are cleaned hourly. Snapshots are truncated snippets — use `cleanfetch` on the URL for full content.

### `academicsearch` — Academic Paper Search

Use `academicsearch(query="10.2221/jcsj.43.543", save_pdf=true)` to store a checked PDF under `cleanfetch.file_output_dir` (default: a `fetchdata/` directory beside the exe) in `academic/<SHA256>.pdf`; saved archives are independent of temporary fetch files and are not removed by TTL cleanup. DOI discovery also checks title, first author and year. For a work without a DOI, pass the exact title as query, `author` (first surname), `year` (four-digit string), and either `fulltext=true` or `save_pdf=true` to search OSTI and OpenAIRE by title. Discovery may send public titles to these services. Before downloading, the service checks the local verification tools; missing qpdf or pdftotext returns `verifier_unavailable`. Saving then tries up to three HTTPS candidates and deduplicates the first verified file by hash. It does not import into a library. The normal fetch limit applies with an additional PDF allowance up to 32 MiB when a remote PDF provider is enabled. Scans also require pdftoppm and Tesseract, with `ocr_unavailable` returned when they are missing. Version unknown indicates insufficient evidence. Only explicit `mineru_pages="1,3-4"` sends selected pages to configured MinerU after verification (maximum 20). Resume pending tasks using their reference.

HTTP 429 and 503 trigger per-source Retry-After or exponential cooldown; a server-provided Retry-After is capped at 5 minutes, and Unpaywall uses the same cooldown gate. When OpenAlex is throttled, a selected Crossref source can promote or retrieve exact first-page title matches; an existing exact-title match is returned without additional requests.

For one DOI, use `academicsearch(query="10.2221/jcsj.43.543", fulltext=true)` without `engines`. This sends the DOI to OpenAIRE, OSTI, Semantic Scholar, the publisher and matching Chinese journal or ChinaXiv routes. It can inspect one repository page and probe up to three HTTPS PDF or text candidates. Only `pdf_header` indicates a PDF signature. A `landing` link is a record, `tdm` is a text-mining endpoint, and `unchecked` means no probe. Verify identity with `pdf_parser`. Normal queries show existing metadata candidates only.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `query` | string | ✅ | Search keyword; a DOI or arXiv id can also be passed directly for single-paper lookup (see below) |
| `engines` | []string | ❌ | Engine subset: `arxiv` `crossref` `openalex` `pubmed` `europepmc` `dblp` `doaj` `semantic_scholar` `google_scholar` |
| `time_range` | string | ❌ | `year` / `month` / `week` / `day` |
| `page` | int | ❌ | Page number, default 1 |
| `fulltext` | bool | ❌ | Single DOI without `engines` only: query additional public repositories and probe candidate PDF headers |
| `save_pdf` | bool | ❌ | Single DOI only: download and verify a public original, saving it under `cleanfetch.file_output_dir` as `academic/<SHA256>.pdf` with content-hash deduplication |
| `mineru_pages` | string | ❌ | Requires `save_pdf=true`; after verification, send only the selected pages (e.g. `1,3-4`, up to 20) to configured MinerU; omit to skip upload |
| `author` | string | ❌ | First author surname for DOI-free exact-title discovery; requires `year` |
| `year` | string | ❌ | Four-digit publication year for DOI-free exact-title discovery; requires `author`, while title lookup also needs `fulltext=true` or `save_pdf=true` |

With `time_range`, each academic engine uses its official syntax (aligned in v3.4.0 so Crossref / DOAJ / arXiv no longer fail upstream):

| Engine | Syntax |
|--------|--------|
| Crossref | `filter=from-pub-date:YYYY-MM-DD` |
| DOAJ | `bibjson.year:[startYear TO current UTC year]` (no `*`; `day`/`week`/`month` collapse to year granularity) |
| arXiv | `submittedDate:[YYYYMMDDHHMM TO YYYYMMDDHHMM]` (UTC/GMT) |

**Single-paper lookup (DOI / arXiv id short-circuit)**: when you already have a DOI or arXiv id, pass it directly as `query`, e.g. `10.1038/s41586-020-2649-2`, `doi:10.1038/s41586-020-2649-2`, `https://doi.org/10.1038/s41586-020-2649-2`, or `2401.04085`, `arXiv:2401.04085`, `https://arxiv.org/abs/2401.04085`. This triggers a single-paper lookup that ignores `time_range` / `page` but respects enabled sources and requested `engines`; once you have the `pdf_url` from the result, pass that URL as the `path` parameter of the `pdf_parser` tool to parse the full text instead of searching by title.

Results are ranked by the academic scoring enhancement (enabled by default): RRF fusion ranking + citation / journal authority / PDF availability / recency signals, with low-score papers auto-filtered (Top-1 + per-engine floor). Config: `academic.enhance` (default true), `academic.threshold` (default 0.02).

When no usable results remain and engines have failed, the error retains each engine's reason rather than implying an ordinary empty search. Recognized DBLP Anubis HTML challenge pages report human verification; other malformed responses retain their parse errors. This does not bypass verification or change enabled sources.

**Scope boundary**: papers, preprints and DOI-level academic lookup; for news, product docs and other general web information, use `smartsearch`.

### `cleanfetch` — Web Content Fetch

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `url` | string | URL mode: one of `url`/`urls` | Web page URL; mutually exclusive with `result_ref` |
| `urls` | string[] | URL mode: one of `url`/`urls` | Batch fetch; merged with `url`, deduplicated, up to 5 |
| `result_ref` | string | required in reference mode | Returned reference; mutually exclusive with `url`/`urls` |
| `offset` | integer | no | Reference mode only: Unicode offset, default 0 |
| `limit` | integer | no | Reference mode only: default/0 = 4096, maximum 8192 |

URL fetching requires `cleanfetch.enabled: true`; saved-body reads do not. Based on go-webfetch, no proxy needed; built-in DNS rebinding protection and HEAD pre-check for large files (`max_fetch_size_mb` controls threshold, default 10MB; every redirect hop is re-checked against private-network/metadata rules, up to 5 hops); falls back to Jina Reader on failure (requires `jina.api_key`, proxy auto-detected).

**Site-specific handling**: `github.com` pages are JS-rendered and yield no body via regular fetching; matching URLs are routed to the GitHub REST API first (no HEAD pre-check) — repo roots return metadata (description/★/language/license/last push) plus the raw README; `blob` pages fetch source files through the contents API (`Accept: application/vnd.github.raw`, bypassing the raw.githubusercontent CDN that is unreachable from mainland networks); `issues`/`pull` pages are out of scope. On API failure (rate limit/403/unhandled path) it falls back to the regular webfetch → Jina Reader chain. The API anonymous tier allows 60 requests/hour; configure `github.api_key` (or `token_list`) to raise it to 5000/hour, sharing the same tokens as the GitHub search engine.

StackExchange, Wikipedia and arXiv use the same routing: StackExchange question pages go through API v2.3 (Markdown bodies, accepted answer first, at most 5 answers and 30 comments); Wikipedia `/wiki/` articles use the MediaWiki extract API (plain-text prose); arXiv `/abs/` and `/html/` pages use the export API (title, authors, abstract, categories, DOI). Any specialist API failure falls back to the regular webfetch → Jina Reader chain; `/pdf/` URLs stay on the PDF parsing branch.

In batch mode (`urls`), each URL is pre-checked and fetched independently; one failure does not affect the others, and results are returned grouped by URL. With only `url`, output is identical to previous versions.

**Scope boundary**: fetching body text of known URLs; to discover new sources, run `smartsearch` first (this tool does not search).

### `pdf_parser` — PDF Parsing

**Local precise archival**: with a MinerU token, local PDFs are uploaded through the Standard API, with table/formula recognition and layout processing. Omitting `pages` targets the entire document; each call remains bounded by `mineru_page_budget`. Completed pages and pending tasks are reused. Results persist beside the PDF in `<name>.mineru/`, including Markdown, image assets, original ZIPs and source/page/task metadata. Call again with the PDF or package directory to continue or reread. `output_dir` optionally selects an explicit writable package directory; an unwritable default fails before upload. This parameter cannot be combined with `task_ref` or a package directory passed as `path`. When the source changes, new results replace registered generated files only after successful saving; additional user files remain. Agents first inspect existing Markdown and may reuse it when sufficient; brief reading can use host tools. Local archival does not silently fall back to text extraction.

| Parameter | Type | Required | Description |
|-----------|------|----------|-------------|
| `path` | string | New task | Service-visible local PDF, existing package directory, or remote PDF URL; omit for `task_ref` |
| `pages` | string | No | Original pages, e.g. `1-10`, `1,3,5-7`. Local precise archival defaults to the whole document; remote/text extraction retains `max_pages`. A single explicit range is capped at 1000 pages. |
| `task_ref` | string | ❌ | Retrieve an existing MinerU job: `standard:<task_id>`, `batch:<batch_id>` or `agent:<task_id>`. Omit `path/pages/output_dir`; the original selection is preserved |
| `wait_seconds` | integer | ❌ | 0-1800 seconds per MinerU job; defaults to 300 for new tasks, 0 (query once) for resumption |
| `output_dir` | string | No | Explicit local package directory; defaults to a same-name `.mineru/` beside the PDF. Omit with `task_ref` or a package directory passed as `path`. |

Requires `pdf_parser.enabled: true`. Large documents auto-stored to temp files. Remote URLs use the same SSRF and HEAD pre-checks as `cleanfetch` (including per-hop redirect re-checks) and are not prefixed with `file://`. For remote PDFs entering cloud OCR, the service first sends `Range: bytes=0-1023` and checks the 1 KiB header for `%PDF-` instead of downloading the whole file up front; it downloads the original only when a local crop upload or text fallback is needed. Responses whose header is not a PDF (for example an HTML login page) stop before parsing; locally extracted text with excessive garbled characters reports an OCR hint.

**MinerU waiting and resumption**: polling backs off from 2 to at most 30 seconds. A supplied progress token receives state changes and known page progress. Exhausting the wait budget is not an upstream parsing failure. Text fallback retains the last state and `task_ref`. Use `{"task_ref":"standard:<returned-task-id>"}` to query the original job; pending responses are status, not document content, and completed results are retrieved without resubmitting the PDF. Set `wait_seconds:900` when a longer wait is appropriate. Resuming an uploaded batch returns only that batch, with cropped page numbering; request remaining batches separately by original page numbers. Unknown page counts are not estimated.

For remote PDFs or local text extraction without a token, omitting `pages` requests the first `pdf_parser.max_pages` (default 20) pages. Local PDF text extraction reports the known total and truncation; MinerU may not return the original page count. Remote MinerU Standard API first uses `page_ranges` (per-task page limit defaults to 600 per MinerU official docs, tunable via `pdf_parser.mineru_page_limit`); MinerU rejects the task outright when the source file exceeds its page limit or the source URL is not fetchable; in that case the service downloads it, uses qpdf to select the requested pages, and uploads the smaller PDF. Explicitly requesting pages beyond the per-task limit (requires raising `pdf_parser.max_pages`; the default 20 rejects wide requests first) takes the same path (original download cap 200 MB; the uploaded file must still meet MinerU's 200 MB / 600-page limits). With `pdf_parser.mineru_page_batch_size` (10-200, 0 = no batching) set, pages beyond the per-task limit are split into batches submitted serially, bounded by the `pdf_parser.mineru_page_budget` page budget per call; on exhaustion the parsed part is returned with a continuation hint. Per-batch progress (source download, each batch start/completion) is streamed via MCP progress notifications, so agents do not block blind through the whole run. The result states the original page count and renumbering and includes a complete ZIP URL. Relative `images/` references in Markdown require the images in that ZIP. Scanned OCR also crops before upload, with at most 20 pages per request and a 10 MB cropped-file limit. Agent returns Markdown only and does not guarantee downloadable relative image assets. Standalone binaries require qpdf and poppler-utils (`pdftotext`) on the host, and project Docker images include them; scan OCR also requires Tesseract.

**LlamaParse provider**: with `pdf_parser.llamaparse.token` configured, local scans and remote PDFs join the order in `pdf_parser.ocr_providers`. The default is `mineru → llamaparse`; put `llamaparse` first to prefer the CE tier (3 credits/page by default, 10,000 free credits/month). Users set their own monthly limit with `llamaparse.monthly_credits` (0 or negative = unlimited); the ledger is per UTC calendar month, and exhausted providers are skipped before any request. To get a key: sign in at https://cloud.llamaindex.ai/ → API Key in the left sidebar → Generate New Key → name it and click Create new key. Errors distinguish upstream 402 quota, 429 rate limit (with Retry-After), 413 file size, upload timeout/connection reset, and accepted-job processing timeout; 429/5xx/timeouts trigger a 30–60 second cooldown, during which the next provider is tried.

**Parsing strategy**: local PDFs with a token use precise archival. Without a token, local PDFs prefer text extraction and may fall back to cloud OCR when `mineru_ocr` is enabled or LlamaParse is configured. Disabling `mineru_ocr` does not disable token-based precise uploads, nor a configured LlamaParse.
- `mineru_ocr: true`: OCR fallback for scanned / image-based PDFs (Agent Lightweight API, ≤10 MB and at most 20 pages per request)
- `mineru_token`: Standard API for remote URLs (≤200MB/600 pages); can also be used with OCR fallback
- Get Token: https://mineru.net/apiManage
- Environment variable: `MINERU_TOKEN`

**Scope boundary**: PDF parsing only; for web page body text use `cleanfetch`.

---

#### cleanfetch Saved Result Reading

Always registered; accepts only this service's `result_ref`. Start with `cleanfetch(result_ref, offset=0, limit=4096)` and continue with `next_offset` until `eof=true`; each page returns up to 8192 Unicode code points in `content`. The response also reports `total_chars`, `truncated`, `content_type` (`markdown` or `pdf`), and source metadata `source_url` (final URL), `status_code` (errors only), `fetched_at`, and `parse_engine` (PDF only). Each result in a batch is stored independently, so same-second, same-title fetches cannot overwrite one another. The response carries a single JSON text body and no longer duplicates it in `structuredContent`. No Docker or host file access is needed, and the source is not requested again. Existing `/mcp` authentication applies. References survive MCP session changes but not restart, expiry, cleanup or detected identity/size/modification-time changes. See the [API contract](api.en.md#reading-long-results).

### `file_search` — Local File Quick Search

Filename/path search over the index of [Everything (voidtools)](https://www.voidtools.com/) HTTP Server on Windows (millisecond results, read-only, never reads file contents). Windows only; **not recommended on any Linux distribution unless WSL** (set `everything.url` explicitly to the Windows host — on non-Windows platforms without an explicit url there is no probe and the tool stays hidden). For version-specific enable/hardening guidance (1.4 built-in vs 1.5a plugin, ini pitfalls, curl verification, hardening checklist) see [skills/everything-http-server](../skills/everything-http-server/SKILL.md).

| Parameter | Type | Required | Description |
|------|------|------|------|
| `query` | string | ✅ | Search text with Everything syntax: `factory`, `*.go`, `ext:pdf report`, `dm:lastweek`, `size:>1mb`; use `match_regex` for regular expressions |
| `folder` | string | ❌ | Scope the search to a directory; accepts Windows (`D:\CODEi`) or Git Bash (`/d/code/ai`) style paths. When a whitelist is configured the folder must fall inside it; when omitted, all whitelisted directories are searched |
| `match_case` | bool | ❌ | Case-sensitive match (Everything `i` flag) |
| `whole_word` | bool | ❌ | Whole-word match (`w` flag) |
| `match_regex` | bool | ❌ | Regex search (spliced as a `regex:` function so directory scoping is unaffected) |
| `match_diacritics` | bool | ❌ | Match diacritics (`m` flag) |
| `exclude` | []string | ❌ | Exclusion terms, each appended as an Everything NOT term (space-containing terms are auto-quoted): `["\obj\", "
ode_modules\"]`; wrap path fragments with leading/trailing backslashes to avoid false hits on filenames |
| `min_alignment` | number | ❌ | Lexical alignment threshold (0-1) overriding `everything.min_alignment`; start at 0.3 when results overflow, 0 = re-rank only |
| `max_results` | int | ❌ | Results per page (default 10, server-side `everything.max_results` changes the default; hard cap 20 — larger values converge to 20 and the response says so) |
| `page` | int | ❌ | Page number (default 1, cap 100); page size comes from `max_results`. Paging slices the post-filter result set continuously — no duplicates, no skipped entries |
| `sort` | string | ❌ | `name` (default) / `date_modified` / `size` / `path` |
| `descending` | bool | ❌ | Descending order (with `sort`) |
| `time_format` | string | ❌ | `datetime` (default, `2026-01-02 15:04:05`) / `iso` (ISO 8601 UTC) / `filetime` (raw FILETIME) |

**Registration (automatic probe, no enabled switch)**: when the first MCP client connects, the server lazily probes `everything.url` (this avoids the autostart race between websearch and Everything hiding the tool for the whole process lifetime); the tool is registered only when the server is reachable and authentication passes. If Everything is not running, its HTTP Server is disabled, or authentication fails, the tool stays hidden without affecting anything else.

**Restraint constraints**: with `everything.roots` (directory whitelist) configured, every search is forcibly scoped to the whitelist and out-of-scope folders fail with an error. **Second-stage filtering (agent cost optimization)**: the server over-fetches 3x candidates (hard cap 600), when `sort` is not explicitly set, re-ranks them locally by lexical alignment of the query against filename/path (reusing the smartsearch scoring pipeline tokenizer and stop words; an explicit `sort` is respected and only the threshold filter applies), demotes results under noise directories such as `node_modules`/`.git`/`target` (`everything.noise_dirs` overrides), and `everything.min_alignment` drops weak matches — one line per result, weak hits never reach the context. **Pagination protects the context**: results per page are capped at 20 (default 10; `max_results` can lower it, raising it has no effect) and more results come from `page`. Paging deepens the candidate over-fetch with the page number (`page × page size × 3`, hard cap 600) and slices the post-filter result set continuously; once the candidate pool hits the cap the response says so and suggests narrowing the query.

---

## Academic Search Tips

- Medicine/Biology → `pubmed` + `europepmc`; CS/AI → `arxiv` + `semantic_scholar` + `dblp`; Open access → `doaj`; All fields → `crossref` + `openalex`
- Keep `network: china` for domestic access; overseas engines auto-skipped (Europe PMC / DBLP / DOAJ are directly reachable)
- Semantic Scholar / Google Scholar disabled by default; set `disable_semantic_scholar: false` / `disable_google_scholar: false` to enable; proxy auto-detected
