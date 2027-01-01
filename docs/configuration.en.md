# Configuration Reference

[English](configuration.en.md) | [中文](configuration.md)

## Contents

- [Config File Path](#config-file-path)
- [stdio CLI Configuration Notes](#stdio-cli-configuration-notes)
- [Full Configuration](#full-configuration)
- [Search Sources and Mode Routing](#search-sources-and-mode-routing)
- [Environment Variable Overrides](#environment-variable-overrides)
- [Default Values Quick Reference](#default-values-quick-reference)

---

## Config File Path

Priority (high to low):
1. Environment variable `WEBSEARCH_CONFIG`
2. CLI flag `-c / --config`
3. Current directory `config.yaml`

> For local integration tests, put API keys in gitignored `config.test.yaml` at the repo root and load it via `WEBSEARCH_CONFIG`. **Do not commit that file.**

> HTTP daemon: with `-c`, the PID file and log file are written under the config file's directory.
> stdio CLI: no PID file; logs go to `websearch.log` in the config directory (console logs on **stderr** so they do not corrupt JSON-RPC on stdout).

The HTTP daemon (`websearch-mcpserver start`) and the stdio CLI (`websearch-mcp-cli`) share the **same YAML schema**; search/tool fields mean the same thing. Differences are below.

---

## stdio CLI Configuration Notes

The stdio binary uses the same config schema as the HTTP service (`config.example.yaml` / what `websearch-mcp-cli init` writes). You do **not** need a separate CLI-only config file.

| Item | HTTP daemon | stdio CLI (`websearch-mcp-cli`) |
|------|-------------|-------------------------------|
| Config required? | `start` **must** load a config file | **Optional**: if no file is found, in-memory defaults apply (`mode: mcphub`, zero-key hosted cascade with Bing/academic on) |
| `-c` / `WEBSEARCH_CONFIG` points to a missing file | Error and exit | Error and exit (does not silently fall back to defaults) |
| `port` | Listen port (default 8338); admin / console depend on it | **Ignored** (no HTTP listener) |
| `host` | Listen address (default `127.0.0.1`, loopback only) | **Ignored** (no HTTP listener) |
| `auth_token` | Bearer token for business endpoints (empty = no auth) | **Ignored** (stdio has no HTTP surface) |
| Console logs | stdout | **stderr** (file log remains `websearch.log`) |
| Process management | `start`/`stop`/`kill`, refcount, PID, Windows `install` | None; the MCP client starts/stops the process |

**Recommended minimal config (stdio, zero keys):**

```yaml
mode: mcphub
# port may be omitted; it has no effect for stdio
```

Key env vars work the same as HTTP: `BAIDU_SK`, `TAVILY_SK`, `EXA_API_KEY`, `ANYSEARCH_API_KEY`, `DOUBAO_SEARCH_API_KEY` (also `ASK_ECHO_SEARCH_INFINITY_API_KEY`), `LLM_BASE_URL`, `LLM_API_KEY`, `MINERU_TOKEN`, etc. When running with in-memory defaults (no config file), those key-related env vars are still applied; full field defaults still follow the "load file + Viper" path when a file is present.

Write an example file:

```bash
./websearch-mcp-cli init
./websearch-mcp-cli init --preset cn-free     # zero-key default (mcphub)
./websearch-mcp-cli init --preset local       # local-only engine
./websearch-mcp-cli init --preset academic    # mcphub + international academic sources
./websearch-mcp-cli init --preset apipool     # with API keys
./websearch-mcp-cli -c ~/.config/websearch/config.yaml init
```

### Config self-check: `validate` and `doctor`

`validate` runs offline checks and makes no network calls; `doctor` adds proxy, Everything and local service-port probes. Both support `--json`; `doctor` also supports `--offline` to skip network checks and `--timeout` for the per-check network timeout. Exit codes: `0` = no errors (warnings allowed), `1` = errors.

```bash
./websearch-mcp-cli validate -c ~/.config/websearch/config.yaml
./websearch-mcp-cli validate -c ~/.config/websearch/config.yaml --json
./websearch-mcp-cli doctor -c ~/.config/websearch/config.yaml --timeout 3s
```

Checks cover: config file readability and YAML parsing, unknown keys, `mode` spelling, port/listen address, credentials and fallback sources for the active mode, proxy endpoint, web/academic sources, apipool sources and weights, dashboard networks and admin password, cache/history/dashboard/LlamaParse ledger path writability, PDF OCR order, PDFium library, and (for `doctor`) Everything and the service port.

A config load failure is emitted as a `config.load` error; the command still prints the summary and exits nonzero. `doctor` skips checks that need a valid config, so a broken YAML or missing file never prevents the command from running. Output never includes credential values.

### No-proxy blocklist: `sitefetch`

When `fetch_top_n` hits a blocklisted host it keeps the search snippet and skips the deep fetch; an explicit `cleanfetch` still attempts the request. Entries match by proxy state: `direct` entries apply only without a proxy and stop matching after the proxy state changes; `failure_ttl_min` applies only to transient network failures when a proxy is available.

```bash
./websearch-mcp-cli sitefetch list -c ~/.config/websearch/config.yaml
./websearch-mcp-cli sitefetch add example.org "TLS handshake timeout" -c ~/.config/websearch/config.yaml
./websearch-mcp-cli sitefetch import no-proxy-hosts.txt -c ~/.config/websearch/config.yaml
./websearch-mcp-cli sitefetch remove example.org -c ~/.config/websearch/config.yaml
```

`import` accepts one host per line (optionally followed by a reason; lines starting with `#` are comments) or a `{"version":1,"hosts":[...]}` JSON file. `-c` may appear before or after `sitefetch`.

---

## Full Configuration

```yaml
port: 8338                  # MCP HTTP port (ignored by stdio CLI)
host: "127.0.0.1"           # Listen address (default 127.0.0.1, loopback only; 0.0.0.0 opens all interfaces, pair with auth_token)
auth_token: ""              # Bearer token for business endpoints (empty = no auth; env WEBSEARCH_TOKEN)
mcp_stateless: false        # Stateless MCP HTTP mode (default false = stateful): each POST is handled
                            # independently, no initialize handshake or Mcp-Session-Id session — easier
                            # horizontal scaling behind proxies/LBs; GET SSE returns 405. All tools are
                            # request-response, so stateless mode loses nothing
mcp_resources: true         # MCP Resource observability (default true): search://capabilities and
                            # search://health — read-only, secret-free, no tool slot; false to disable
mcp_project_param: true     # Whether MCP tool input schemas expose the internal project parameter (default true);
                            # false hides it from all tool schemas while attribution still reads X-WebSearch-Project
log_level: info             # debug / info / warn / error
language: auto              # auto / zh / en; auto follows the system language (Windows user
                            # default locale, POSIX LC_ALL/LC_MESSAGES/LANG on Unix) and falls back
                            # to en when neither Chinese nor English matches; env WEBCRAWLER_LANGUAGE
mode: mcphub                # zero-key default; baidu / apipool / tavily / exa / anysearch / doubao / yuanbao / firecrawl / youcom / hybrid / engine / mcphub
network: china              # Academic adapter region; not web-source selection or Doubao site scope

# Global rate limit (applies to all search engines)
rate_limit:
  per_sec: 3                # Requests per second (default 3)
  per_min: 60               # Requests per minute (default 60)

# In-process admission control (enabled by default; bounds concurrency only)
# When full, calls queue for queue_wait_ms and then fail with "server busy",
# so a burst cannot pile goroutines, sockets and page buffers into the process.
limits:
  max_inflight: 4           # concurrent tools/call calls (default 4); 0 = default, negative = unlimited
  max_outbound: 12          # concurrent outbound search/fetch requests (default 12); 0 = default, negative = unlimited
  queue_wait_ms: 2000       # queue budget when full (default 2000); 0 = default, negative = fail fast

# Memory reclamation policy (default off: Go runtime defaults, unchanged)
# balanced: GOGC=75, FreeOSMemory after 60s idle with heap >16MB
# aggressive: GOGC=40, FreeOSMemory after 10s idle with heap >4MB; limit_mb also sets a soft limit
memory:
  mode: off                 # off / balanced / aggressive
  limit_mb: 0               # >0 sets a Go soft memory limit (GOMEMLIMIT semantics)

# Blocked sites (applies to all search engines)
black_list_host:
  - "csdn.net"
  - "baidu.com"

# Baidu Qianfan (required for mode=baidu/apipool/hybrid)
baidu:
  enabled: true             # Qianfan API source; false keeps keys and does not affect web_enabled
  web_enabled: false        # Baidu web search engine (tn=json scraping) disabled by default: CAPTCHA-blocked
                            # in testing; deployments with clean egress IPs may enable it explicitly
  api_key: ""               # Env: BAIDU_SK (falls back to single-element sk_list when empty)
  sk_list: []               # Multi-key rotation list (priority over api_key)
  enable_ai_search: true    # true=AI search chat/completions (default), false=web search web_search
  model: ""                 # AI search model, empty=free Baidu search (no LLM cost), set name=LLM intelligent search
  search_source: "baidu_search_v2" # Search engine version
  enable_reasoning: false   # Deep reasoning
  enable_deep_search: false # Deep search
  search_mode: "auto"       # auto / required / disabled

# Tavily (required for mode=tavily/apipool/hybrid)
# Get API key: https://app.tavily.com/home
tavily:
  enabled: true             # API source switch; false keeps api_key/sk_list
  api_key: ""               # Env: TAVILY_SK (falls back to single-element sk_list when empty)
  sk_list: []               # Multi-key rotation list (priority over api_key)

# Exa (required for mode=exa/apipool/hybrid)
# Get API key: https://dashboard.exa.ai/api-keys
exa:
  enabled: true             # API source switch; false keeps api_key/sk_list
  api_key: ""               # Env: EXA_API_KEY (falls back to single-element sk_list when empty)
  sk_list: []               # Multi-key rotation list (priority over api_key)
  num_results: 5            # Results per search (default 5)
  lookback_days: 90         # Search time range (days), default 90

# AnySearch (required for mode=anysearch/apipool/hybrid; also usable keyless via the anonymous tier)
# Get API key: https://www.anysearch.com/console/api-keys
anysearch:
  enabled: true             # API source switch; false keeps api_key/sk_list and disables the anonymous tier
  api_key: ""               # Env: ANYSEARCH_API_KEY (falls back to single-element sk_list when empty)
  sk_list: []               # Multi-key rotation list (priority over api_key; duplicate keys are deduplicated)
  num_results: 10           # Results per search (default 10, upstream cap 10)
  zone: ""                  # Search zone preference: cn / intl (omitted = upstream automatic)
  language: ""              # Result language preference (BCP 47, e.g. zh / en; omitted = upstream automatic)
  # With no keys configured the anonymous tier is used automatically (no auth header, IP-rate-limited upstream,
  # 20 calls/day resetting at 00:00 UTC; conservative local clamp 1/s·20/min); failures hand over to the next
  # source in the orchestration layer.
  # The /v1/extract endpoint joins the cleanfetch remote-fetch chain when mcp_hub.fetch_mode is not off

# Doubao Search Global / Custom (mode=doubao/hybrid; add to apipool.engines explicitly)
# Activate: https://console.volcengine.com/search-infinity/web-search
# Get API key: https://console.volcengine.com/search-infinity/api-key
# Free tier: 500 credits/month; apipool.weights.doubao defaults to 500
doubao:
  enabled: true             # API source switch; false keeps api_key/sk_list
  api_key: ""               # Env: DOUBAO_SEARCH_API_KEY (also ASK_ECHO_SEARCH_INFINITY_API_KEY)
  sk_list: []               # Multi-key rotation list (priority over api_key; duplicates are deduplicated)
  version: global           # global (default) / custom
  num_results: 10           # Global max 20; Custom max 50
  max_snippet_length: 500   # Global: max tokens per snippet, maximum 3000
  max_image_count_per_doc: 0 # Global: images per document, default 0
  icp_host_only: false      # Global: restrict search to ICP-filed China sites
  time_range: ""            # Custom default; MCP request-level time_range wins (mapped to OneDay/OneWeek/OneMonth/OneYear; Global ignores it)
  auth_level: 0             # Custom: 0=default, 1=highly authoritative sources only
  query_rewrite: false      # Custom: enable query rewriting
  need_content: false       # Custom: request full page content

# Tencent Yuanbao Search (API KEY mode; mode=yuanbao/hybrid; add to apipool.engines explicitly)
# Docs: https://cloud.tencent.com/document/product/1806/130615
# Console: https://console.cloud.tencent.com/wsapi/index
# 2,000 free calls per month; usage beyond that is billed pay-as-you-go (about CNY 20 per 1,000 calls,
# subject to official pricing). The local monthly cap stops calls at 2,000 by default to avoid surprise bills.
yuanbao:
  enabled: true             # API source switch; false keeps api_key/sk_list
  api_key: ""               # Env: TENCENTCLOUD_WSA_APIKEY (single key is used as sk_list when sk_list is empty)
  sk_list: []               # Multi-key rotation list (priority over api_key; duplicates are deduplicated)
  num_results: 0            # 0=omit Cnt (upstream default 10); other values clamp to 10/20/30/40/50
  mode: 0                   # 0=public web / 1=authoritative vertical sources / 2=mixed; 0 is omitted (lite-compatible)
  site: ""                  # One site (qq.com) or exclusion (exclude:qq.com|sohu.com, up to 5)
  industry: ""              # gov / news / acad / finance
  freshness: ""             # Default dN/mN/yN/date; MCP request-level time_range wins
  monthly_limit: 2000       # Local monthly cap; 0=unlimited (accepts pay-as-you-go risk); positive=custom cap
  state_path: ""            # Counter file; empty = data/yuanbao-quota.json beside the executable

# TinyFish Search/Fetch API (mode=apipool requires explicit engines entry; hybrid auto-joins when keyed)
# Free allowance: search 12,000/day (30 req/min), fetch 1,000 URLs/day (150 URLs/min,
# counted per successfully fetched URL), reset at 00:00 UTC. Keyed tier only, no anonymous tier.
# Its fetch capability joins the cleanfetch remote-fetch chain as a fallback behind hosted MCP (per-URL counting).
tinyfish:
  enabled: true             # API source switch; false keeps api_key/sk_list stored
  api_key: ""               # TinyFish API key (https://docs.tinyfish.ai)
  sk_list: []               # multi-key rotation list (takes precedence over api_key)

# Keenable Search/Fetch API (mode=apipool requires explicit engines entry)
# Free 10 req/s; the keyed endpoint bills credits, while without a key the keyless public endpoint
# is used automatically (per-IP rate limit, no credits); the public tier does not auto-join hybrid — set enabled: true explicitly.
# Fetch covers indexed URLs only (live: true forces a live crawl); also joins the cleanfetch remote-fetch chain.
keenable:
  enabled: false            # API source switch; the keyless public tier needs explicit true to join hybrid
  api_key: ""               # Keenable API key (keen_ prefix, https://docs.keenable.ai)
  sk_list: []               # multi-key rotation list (takes precedence over api_key)
  live: false               # force live crawl on fetch (true can fetch unindexed URLs)

# Firecrawl Search API (mode=firecrawl/apipool/hybrid; the keyless tier is directly reachable from mainland networks)
# Keyless: POST /v2/search without auth, 1,000 credits per egress IP per month (about 500 searches);
# with a key it uses Bearer auth. The keyless tier does not auto-join hybrid — set enabled: true
# or list it in apipool.engines. Result limit is capped at 20, default 5.
firecrawl:
  enabled: false            # API source switch; the keyless tier needs explicit true to join hybrid
  api_key: ""               # env: FIRECRAWL_API_KEY (fc- prefix)
  sk_list: []               # multi-key rotation list (takes precedence over api_key)
  num_results: 5            # results per search (default 5, max 20)
  include_news: false       # also request the news source (web only by default)

# You.com Search API (mode=youcom/apipool/hybrid)
# With a key it uses REST (X-API-Key); without a key it uses the free MCP endpoint
# (https://api.you.com/mcp/free, 100 queries per egress IP per day). Direct access from
# mainland networks usually times out; proxy_required defaults to true and fails fast when
# no proxy resolves. Set false on international egress to allow direct access.
# When relying on a proxy, also set proxy.api_providers: true (it defaults to false, forcing
# API providers to connect directly).
# The free tier does not auto-join hybrid — set enabled: true or list it in apipool.engines.
# The free tier caps queries at 50 words / 400 characters; longer queries are shortened at word
# boundaries before submission. The keyed REST path is not truncated.
youcom:
  enabled: false            # API source switch; the free MCP tier needs explicit true to join hybrid
  api_key: ""               # env: YDC_API_KEY (YOU_API_KEY also accepted)
  sk_list: []               # multi-key rotation list (takes precedence over api_key)
  num_results: 10           # results per search (default 10, max 50)
  proxy_required: true      # fail fast without a usable proxy; set false for direct international access

# Bing engine (fallback + engine mode primary, no key needed)
bing:
  enabled: true             # Master switch
  blocked: []               # Bing-specific blocked domains (merged with black_list_host)

# 360 engine (so.com, second Chinese index, no key, no proxy needed; verified reachable from a CN egress on 2026-10-06)
so360:
  enabled: false            # Master switch (default false)
  blocked: []               # 360-specific blocked domains (merged with black_list_host)
  # per_sec: 3              # Rate limit per second (default 3)
  # per_min: 60             # Rate limit per minute (default 60)
  # safe_search: 0          # Safe search: 0=off, 1/2=on (sends secure=1)

# Sogou engine (sogou.com, third Chinese index, no key, no proxy needed; verified reachable from a CN egress on 2026-11-20)
sogou:
  enabled: false            # Master switch (default false)
  blocked: []               # Sogou-specific blocked domains (merged with black_list_host)
  # per_sec: 2              # Rate limit per second (default 2)
  # per_min: 30             # Rate limit per minute (default 30)

# Mojeek engine (mojeek.com, independent English index, no key; altcha PoW solved in-process)
mojeek:
  enabled: false            # Master switch (default false)
  blocked: []               # Mojeek-specific blocked domains (merged with black_list_host)
  # per_sec: 1              # Rate limit per second (default 1)
  # per_min: 20             # Rate limit per minute (default 20)
  # safe_search: 0          # Safe search: 0=off, 1/2=on (sends safe=1)

# Wikipedia engine (MediaWiki API, keyless, reference-type source; needs proxy)
wikipedia:
  enabled: false            # Master switch (default false)
  # lang: zh                # Language edition (default zh)
  # num_results: 10         # Results per search (default 10, max 50)
  # per_sec: 1              # Rate limit per second (default 1, conservative per MediaWiki etiquette)
  # per_min: 30             # Rate limit per minute (default 30)

# Google News RSS engine (keyless, independent news index with structured dates; needs proxy)
google_news:
  enabled: false            # Master switch (default false)
  # edition: zh-CN          # News edition (default zh-CN; zh-CN/zh-TW/en-US/en-GB/ja-JP/ko-KR)
  # num_results: 10         # Results per search (default 10)
  # per_sec: 1              # Rate limit per second (default 1)
  # per_min: 30             # Rate limit per minute (default 30)

# GitHub engine (REST API, zero-key anonymous tier, direct connection from CN — no proxy needed)
# Anonymous search 10/min; a PAT raises it to 30/min (core 60/h → 5000/h);
# cleanfetch's github.com repo/blob special-casing shares the same tokens
github:
  enabled: false            # Master switch (default false)
  # api_key: ""             # PAT (github_pat_/ghp_ prefix); env GITHUB_TOKEN
  # token_list:             # Multi-PAT rotation list (takes priority over api_key)
  #   - "github_pat_xxxx"
  # num_results: 10         # Results per search (default 10, cap 50)
  # per_min: 30             # Search rate limit per minute (default 10/30 depending on PAT)

# DuckDuckGo engine (needs proxy, no key needed)
duckduckgo:
  enabled: true             # Master switch (auto-joins search when proxy is available)
  blocked: []               # DuckDuckGo-specific blocked domains (merged with black_list_host)

# Google engine (disabled by default, anti-bot blocked)
google:
  enabled: false            # Explicit true may work but can return security challenge pages
  blocked: []               # Google-specific blocked domains (merged with black_list_host)

# Academic engines (no key needed)
academic:
  enabled: true             # Master switch, registers academicsearch tool
  bing_fallback: true       # Compatibility key; academicsearch currently does not call Bing
  enhance: true             # Academic scoring enhancement (RRF fusion + citation/journal/PDF/recency), default true
  threshold: 0.02           # Academic result threshold (more lenient than general search), default 0.02
  disable_arxiv: false
  disable_crossref: false
  disable_openalex: false
  disable_pubmed: false
  disable_semantic_scholar: true    # Disabled by default (auto-proxied when enabled)
  disable_google_scholar: true      # Disabled by default (auto-proxied when enabled)
  # Optional Semantic Scholar API key (degrades to anonymous after consecutive 429s)
  # semantic_scholar_api_key: ""   # env: SEMANTIC_SCHOLAR_API_KEY
  # openalex_api_key: ""          # env: OPENALEX_API_KEY
  # Unpaywall email: completes OA full-text links when a result has a DOI but no PDF; empty = skip silently
  # unpaywall_email: "you@example.com"   # env: UNPAYWALL_EMAIL
  disable_europepmc: false  # Europe PMC biomedical supplement (direct from China)
  disable_dblp: false       # DBLP CS conference/journal index (direct from China)
  disable_doaj: false       # DOAJ open-access journals (direct from China)

# Proxy (auto-detects system proxy by default, no manual config needed)
proxy:
  enabled: false          # Empty → auto-detect; true → use endpoint; false → disable
  endpoint: "http://127.0.0.1:7897"  # Only effective when enabled: true
  # Whether upstream API-provider requests (Baidu Qianfan / Tavily / Exa / AnySearch /
  # Doubao / Yuanbao / Firecrawl / You.com / LLM) go through the proxy. Default false = forced direct connection:
  # HTTP_PROXY/HTTPS_PROXY env vars can never silently hijack provider requests.
  # When true, the same enabled/endpoint/auto-detect resolution as engines applies.
  api_providers: false
  # Note: niche providers like AnySearch can hit broken DNS (the vendor's GTM once
  # returned a single overseas IP). Direct connections use system DNS; if it resolves
  # to an unreachable address, pin the correct IP in hosts or enable api_providers
  # to bypass local DNS pollution.

# LLM summary (optional)
llm:
  base_url: "https://api.openai.com/v1"   # Env: LLM_BASE_URL
  api_key: ""                               # Env: LLM_API_KEY
  model_id: "gpt-4o-mini"
  summary_progress_interval: 1              # Min interval (seconds) between summary progress notifications, default 1
  timeout_sec: 60                           # Overall timeout (seconds) per LLM call including the whole stream, default 60;
                                            # on timeout the summary fails and search falls back to raw results

# Cache (disabled by default)
cache:
  # enabled: true            # Unset → disabled by default (since v3.5.0); set true to enable
  # storage_path: ""         # Unset → exe sibling dir cache/websearch-cache.db
  cleanup_interval: 30      # Cleanup interval (minutes), max 360
  max_open_conns: 2         # SQLite pool cap (default 2, hard ceiling 32); each connection keeps its own ~2 MB page cache

# Search history (disabled by default; FTS5 full-text over "what you already searched")
# When enabled, every successful smartsearch writes the query + result snapshot
# (title/URL/truncated snippet, up to 20 per search) and registers the search_history MCP tool;
# data stays in local SQLite, never leaves the machine, and never contains keys.
# search_history:
#   enabled: true             # explicit true to enable; when off no DB is created and the tool is not registered
#   storage_path: ""          # Unset → exe sibling dir history/search-history.db
#   retention_days: 30        # retention days, default 30; expired rows are cleaned hourly
#   max_open_conns: 1         # SQLite pool cap (default 1, hard ceiling 32)

# Local control center (off by default; passive real-call telemetry only, no active probes,
# raw queries/URLs are never stored). Prefer a separate dashboard.yaml next to the main config
# (see dashboard.example.yaml): it overrides the dashboard: block field-by-field, and deleting
# it plus a restart is a clean rollback. Keep the admin password / allowed networks / quotas /
# branding only in dashboard.yaml — the WebUI cannot read or modify them.
# For the full reference (shortcut placement, brand.footer, every key's default) see docs/dashboard.en.md.
# dashboard:
#   enabled: false
#   storage_path: "./data/dashboard.db"
#   retention_days: 30       # Detail retention; daily aggregates are retained
#   max_open_conns: 1        # telemetry SQLite pool cap (default 1, hard ceiling 32)
#   secrets_path: "./data/dashboard-secrets.json" # Private overlay; keys are never returned
#   config_path: ""          # Overlay file path; empty = dashboard.yaml next to the main config
#   ui:
#     enabled: true          # false = API only; /dashboard/ is not mounted
#     dir: ""                # External UI directory (contains index.html); empty = embedded React UI
#   admin_password: ""       # Admin password (plaintext); or use the SHA-256 form
#   admin_password_sha256: "" # Admin password (lowercase hex SHA-256)
#   allowed_networks: []     # Read-only CIDR/IP allowlist; empty = loopback only
#   write_allowed_networks: [] # Independent operation allowlist; empty/invalid = loopback only
#   quotas:
#     reset: monthly         # monthly / weekly / daily / none (manual reset only)
#     reset_day: 1           # Day of month for the monthly reset (1-28)
#     limits: {}             # Per-provider call cap per period; default 1000
#   brand:
#     title: ""              # Console title; default "WebSearch 控制中心"
#     logo: ""               # http(s) URL or local image path; empty = built-in mark
#     theme: ""              # green (default) / blue / mono
#     accent: ""             # Custom accent color #RRGGBB, overrides the theme
#     icon: ""               # Custom shortcut icon (.ico path); empty = built-in per theme

# Jina Reader (optional, fallback for cleanfetch)
jina:
  api_key: ""               # Empty → Jina fallback disabled
  base_url: ""              # Default https://r.jina.ai

# Enhanced web fetch (disabled by default)
cleanfetch:
  enabled: false            # Only enables URL fetching; cleanfetch is always registered, saved-result reads and fetch_top_n are not gated
  file_output_dir: ""       # Default: exe sibling dir fetchdata/
  file_ttl_hours: 24        # Temp file retention (hours)
  max_inline_lines: 100     # Lines above this threshold stored to file
  max_inline_chars: 0       # Chars above this threshold stored to file, 0=unlimited
  timeout_sec: 30           # Budget for one URL's whole fetch chain (seconds), default 30; 1s reserved for cleanup
  total_timeout_sec: 20     # Total budget for one cleanfetch call (seconds), default 20; covers every URL in a batch
  max_fetch_size_mb: 10     # HEAD pre-check max file size (MB), reject above (default 10); also the per-result byte cap for fetch_top_n
  use_system_proxy: false   # Auto-use system proxy (env vars + Windows registry), default false
  auto_proxy: true          # Native cleanfetch/PDF fetches follow the global proxy (including system-proxy detection), default true; false = force direct
  max_retries: 1            # Max retries (upstream retries 429/502/503 and transport errors), default 1

Web/PDF files under `file_output_dir` are created exclusively by go-webfetch, with the timestamp, title and URL hash in the filename. Concurrent same-second batches with the same title get distinct files and independent `result_ref`s.

# No-proxy blocklist for site-specific fetches (empty by default; hits keep the search snippet)
sitefetch:
  blocklist_file: data/sitefetch_no_proxy.json  # JSON file; relative paths resolve against the config dir
  no_proxy_hosts: []        # Applies in direct mode; supports example.com / *.example.com
  failure_ttl_min: 30       # TTL for transient failures when a proxy is available; direct failures persist

# PDF parser (disabled by default, independent of cleanfetch)
# MinerU AI enhancement (optional): with Token uses Standard API (remote URL, ≤200MB/600 pages), without Token uses Agent API (local file, ≤10MB/20 pages)
# Get Token: https://mineru.net/apiManage | Env: MINERU_TOKEN
pdf_parser:
  # max_pages: 20            # Max pages parsed per call when pages is omitted (default 20)
  enabled: false            # Must be explicitly true to enable
  # mineru_token: ""        # JWT Token; enables Standard API when set
  # mineru_model: "pipeline" # pipeline (default) / vlm (recommended)
  # mineru_ocr: false        # OCR fallback for scanned PDFs (when local library finds no text)
  # mineru_formula: true     # Formula recognition (default true)
  # mineru_table: true       # Table recognition (default true)
  # mineru_lang: "ch"        # Document language (default ch)
  # mineru_page_limit: 600   # Standard API per-task page limit (default 600, per MinerU official docs)
  # mineru_page_batch_size: 0 # Auto batch size for local crop fallback: 0=no batching (over-limit rejected); 10-200=pages per batch, submitted serially
  # mineru_page_budget: 0    # MinerU page budget per call (0=same as mineru_page_limit); on exhaustion returns parsed part with continuation hint
  # Experimental: optional PDFium dynamic-library text backend
  # Put pdfium.dll (Windows) or libpdfium.so (Linux) next to the executable;
  # the library is loaded lazily and the built-in Go parser is used when it is missing or fails to load.
  # pdfium:
  #   enabled: true           # tri-state: omitted=auto-detect (fallback when the library exists); true=force; false=off
  #   path: ""                # relative paths search exe / exe/third_party/pdfium/<arch> / config / config/third_party/pdfium/<arch> in order; empty=platform default
  #   mode: fallback          # fallback=try once after the built-in parser fails; primary=PDFium first (experimental)

# Search result filtering and output format (optional)
# smartsearch:
#   max_size: 10          # Global max results (truncated by score), 0 = unlimited
#   fetch_top_n: 0        # Server-side default body-fetch count (applies when the agent omits fetch_top_n), 0 = no fetch, 1-5 = fetch top N
#   fetch_top_n_timeout_sec: 20 # Total body-fetch budget in seconds (default 20); shared by batch queries, keeps snippets on timeout, always capped by the parent ctx
#   show_meta: true       # Show engine source and relevance score in output (default true)
#   enhance: true         # Local scoring enhancement (RRF fusion + lexical alignment + domain quality + boosts + threshold), default true
#   primary_source_boost: true # Official primary-source boost for data/statistics intents (FirstData-style authority tiers), default true
#   relevance_threshold: 0.05  # Relevance threshold after enhancement; below this is filtered (Top-1 protected), default 0.05
#   inline_max_chars: 32768    # smartsearch rendered-response inline char limit; over the limit the whole result is dumped to a
#                              # temp file (search-*.md under cleanfetch.file_output_dir, kept 7 days). The response keeps
#                              # the provenance header / stats / file path / read hint / failure list. 0 = default 32768,
#                              # negative = disable smartsearch dumping (always inline); other tools share a fixed 32768-char
#                              # ceiling (oversized text is dumped with a result_ref and head/tail preview)
#   off_topic_guard: shadow    # Off-topic bucket guard: shadow (default, suspected decoy buckets are only logged to the
#                              # failure list, results kept) / enforce (whole bucket dropped and reported) / off
#   engine_timeout_sec: 10     # Per-engine soft timeout (seconds): a timed-out engine is reported as timeout in the
#                              # failure list while other engines still return results. 0 = default 10s, negative = rely
#                              # on the request ctx deadline only
#   success_grace_sec: 4       # Grace wait (seconds) after the first non-empty success: other engines returning within
#                              # the window are merged, stragglers are reported as timeout; 0 = default 4s, negative = off
#   content_dedup: true        # Near-duplicate body filter: 8-char shingles without URLs, >=80% containment drops the
#                              # duplicate (short texts exempt); default true
#   mmr:                       # MMR diversity re-ranking (breaks up same-topic similar results)
#     enabled: true            # Master switch (default true)
#     lambda: 0.7              # Relevance-diversity tradeoff [0,1], higher = more relevance (default 0.7)
#     target_count: 0          # Target count after MMR, 0 = follow max_size (capped at max_size by default; no extra truncation when max_size is unlimited)
#   engines:              # Per-engine config (names: tavily_api, exa, baidu_api, baidu, so360, bing, google, duckduckgo, anysearch, doubao, yuanbao)
#     tavily_api:
#       min_score: 0.5    # Tavily API minimum relevance score threshold (0 = no filter)
#       max_size: 6       # Tavily API per-engine max results (default 4)
#       weight: 1.0       # Engine weight, affects RRF fusion score (when enhance=true), 0 = default 1.0
#     exa:
#       min_score: 0      # Exa doesn't return score, this field is ignored
#       max_size: 4       # Exa per-engine max results
#       weight: 1.0
#     baidu_api:
#       min_score: 0      # Baidu Qianfan doesn't return score (enable_ai_search controls endpoint)
#       max_size: 5       # Baidu Qianfan per-engine max results
#       weight: 1.0
#     baidu:
#       min_score: 0      # Baidu web search doesn't return score
#       max_size: 5       # Baidu web search per-engine max results
#       weight: 1.0
#     bing:
#       min_score: 0      # Bing doesn't return score, this field is ignored
#       max_size: 4       # Bing per-engine max results
#       weight: 1.0
#     google:
#       min_score: 0      # Google doesn't return score, this field is ignored
#       max_size: 4       # Google per-engine max results
#       weight: 1.0
#     duckduckgo:
#       min_score: 0      # DuckDuckGo doesn't return score, this field is ignored
#       max_size: 4       # DuckDuckGo per-engine max results
#       weight: 1.0
#     anysearch:
#       min_score: 0      # AnySearch doesn't return score, this field is ignored
#       max_size: 4
#       weight: 1.0
#     doubao:
#       min_score: 0      # Custom returns score; Global does not
#       max_size: 4
#       weight: 1.0
#     yuanbao:
#       min_score: 0      # Upstream returns a 0-1 relevance score
#       max_size: 4
#       weight: 1.0

# Keyless MCP Hub cascade (optional; search engine when mode=mcphub)
# When fetch_mode is not off, the cleanfetch remote-fetch chain tries the MCP servers first
# (they render JS), then provider fetch APIs (tinyfish/keenable/anysearch extract, plain HTTP fetching)
# (requires cleanfetch.enabled=true; in mode=mcphub it reuses the search hub)
# Note: the hosted MCP exa/anysearch and the same-named apipool providers point at different
# entrances of the same upstream (the former usually the anonymous per-egress-IP tier, the
# latter your configured key); allowances are separate but share the egress IP.
# Outbound calls forward the inbound MCP request's User-Agent (the agent host's real UA);
# stdio, background work, or an invalid UA falls back to the built-in desktop UA.
# Time filtering: only firecrawl's firecrawl_search accepts tbs (custom date range from smartsearch.time_range);
# parallel / anysearch / exa MCP tools have no time field and ignore the filter; an explicit time_range whose
# result backend did not apply it gets a response-header notice.
# Custom MCP upstreams can be registered by Go extension packages (mcphub.RegisterUpstream; see docs/extending.en.md);
# the config-only upstream DSL draft lives in docs/mcphub-custom-upstream-design.md (not implemented yet).
# mcp_hub:
#   enabled: true
#   strategy: priority      # priority (default, stability first) / round-robin
#   timeout_sec: 20
#   fetch_timeout_sec: 45   # one hub fetch across backends
#   cooldown_sec: 60        # skip a failed server for this long (seconds); keyless servers cool search/fetch
#                           # capabilities independently; keyed servers cool keys first (auth/quota 30 min, rate limit
#                           # per Retry-After capped at 10 min) and only cool the server after the pool is exhausted
#   max_results: 10
#   max_fetch_chars: 200000 # truncate a single page beyond this many characters
#   fetch_mode: off         # off (default) / fallback / prefer
#   fetch_fanout: 0         # hub fetch concurrency: 0 = half the configured providers rounded up (default), 1 = serial, N = at most N
#   rotation_engines: []    # local engines in the main rotation (after MCP), e.g. [so360]
#   fallback_engines: [bing, so360]  # after rotation (unavailable engines are skipped); [] disables local fallback (Bing still applies)
#   servers:                # omit for parallel → anysearch → exa → firecrawl
#                           # empty api_key/sk_list uses the anonymous tier; key auth/quota/rate-limit failures try the next key, connection/timeout cools down and cascades
#     - name: parallel      # optional key: https://platform.parallel.ai/
#     - name: anysearch     # optional key: https://www.anysearch.com/console/api-keys
#     - name: exa           # proxy by default; optional key: https://dashboard.exa.ai/api-keys
#     - name: firecrawl     # proxy by default; optional key: https://www.firecrawl.dev/app/api-keys

# Apipool mode config (optional, effective when mode=apipool)
# apipool:
#   strategy: weighted    # round-robin (default): rotate starting provider across requests
#                         # priority: always start from first provider
#                         # weighted: weighted-random starting provider (see weights)
#   engines:              # Provider priority order (default [anysearch, baidu, tavily, exa], web-engine fallback always last)
#                         # Doubao/Yuanbao are not in the default list; add them explicitly when you have a key
#     - anysearch
#     - baidu
#     - tavily
#     - exa
#     # - doubao
#     # - yuanbao
#   weights:              # weighted strategy weights (per-key, accumulated by available key count)
#     anysearch: 30000    # defaults: anysearch=30000, baidu=1500, tavily=1200, exa=1200, doubao=500, yuanbao=0
#     baidu: 1500
#     tavily: 1200
#     exa: 1200
#     doubao: 500
#     yuanbao: 0          # Pay-as-you-go source stays out of weighted starts unless given a positive weight
#   mcphub_fallback: true # use the mcp_hub hosted-MCP cascade as a backup source (default false):
#                         # appended after configured providers and before baidu_web; keyless extra capacity
#   mcphub_dedupe: true   # skip hosted servers already covered by an apipool provider (default true),
#                         # e.g. anysearch/exa already in apipool, so the same egress IP is not double-counted

# Log rotation

# Everything local file search (file_search tool, optional; Windows + Everything HTTP Server only)
# Note: not recommended on any Linux distribution unless running under WSL with everything.url explicitly pointing at the Windows host; on non-Windows platforms without an explicit url there is no probe and the tool stays hidden.
# No enabled switch: the server lazily probes everything.url when the first MCP client connects
# (avoiding the autostart race between websearch and Everything) and registers file_search
# only when the HTTP Server is reachable and authentication passes; otherwise the tool
# stays hidden without affecting anything else.
# everything:
#   url: "http://127.0.0.1:4180"   # HTTP Server address (Everything Tools -> Options -> HTTP Server)
#   username: ""                   # Basic username/password when the server has auth enabled
#   password: ""
#   roots: []                      # Directory whitelist (absolute paths): when set, searches are forcibly scoped to it
#   max_results: 10                # Results per page (default 10, hard cap 20; use page for more)
#   timeout_sec: 5                 # Per-request timeout in seconds
#   noise_dirs: ~                  # Noise-directory demotion: nil = built-in defaults (node_modules/.git/target...); [] = disable
#   min_alignment: 0               # Lexical alignment threshold (0-1): weak results below it are dropped; 0 = re-rank only

log:
  max_size: 1               # Max file size (MB)
  max_age: 1                # Retention (days)
```

---

## Search Sources and Mode Routing

`baidu.enabled`, `tavily.enabled`, `exa.enabled`, `anysearch.enabled`, `doubao.enabled`, `yuanbao.enabled`, `tinyfish.enabled`, `keenable.enabled`, `firecrawl.enabled`, and `youcom.enabled` independently control the API sources. Omitted switches mean `true`, preserving existing configurations. Disabling a source removes it from routing without deleting `api_key`, `sk_list`, or secret-overlay keys. AnySearch uses the same switch for keyed and anonymous access; Keenable falls back to its keyless public tier but does not join hybrid by default — set `enabled: true` or list it in `apipool.engines`. Firecrawl's keyless tier and You.com's free MCP tier follow the same opt-in rule; You.com fails fast according to `youcom.proxy_required` when no proxy is available. TinyFish has no anonymous tier and stays out when keyless. `baidu.web_enabled` independently controls the Baidu web source. Yuanbao's `yuanbao.monthly_limit` is enforced locally before each request; once the cap is reached the source is treated as unavailable and other sources take over.

Source switches permit or deny a source; `mode` selects among permitted sources:

| Mode | Routing |
|------|---------|
| `engine` | Enabled web sources only; enabling an API does not add it to this mode |
| `baidu` | Enabled, keyed Qianfan API, optionally falling back to independently enabled Baidu web; enabled Bing if no primary source is usable |
| `tavily` / `exa` / `doubao` / `yuanbao` | The enabled, keyed API; enabled Bing when that source is unavailable |
| `firecrawl` | Firecrawl Search; keyless tier without a key, Bearer tier with one; enabled Bing when unavailable |
| `youcom` | You.com Search; free MCP tier without a key, REST with one; fails fast without a proxy; enabled Bing when unavailable |
| `anysearch` | Enabled AnySearch with key rotation or the anonymous tier; disabled AnySearch can only fall back to enabled Bing |
| `apipool` | Filter disabled/unusable APIs from `apipool.engines`, then rotate and fail over; enabled web engines serve as the final fallback; enabled Bing can be used if the pool is empty |
| `hybrid` | Combine enabled, usable APIs and web sources concurrently; disabled sources, including anonymous AnySearch, are excluded |
| `mcphub` | Cascade hosted MCP servers in `mcp_hub.servers` order; a failed server cools down and the hub switches to the next, degrading through `fallback_engines` (unavailable engines are skipped) and finally enabled Bing when all fail; per-server `api_key`/`sk_list` are optional, with key auth/quota/rate-limit failures rotating to the next key and only cooling the server after the pool is exhausted |

**Layered failure cooldowns**: an API key pool cools only at the key layer (auth/quota failures for 30 minutes; 429 honors `Retry-After`, falling back to 5 minutes and capped at 10 minutes), retries the same provider with the next key, and reports `all_keys_failed` with the earliest recovery time only after the pool is exhausted. Keyless per-egress-IP providers (AnySearch anonymous, Firecrawl zero-key, You.com free MCP, Keenable public) keep a separate provider-level cooldown instead of pretending a key failed. In `mcphub`, keyless servers cool search and fetch capabilities independently (401/403 and quota for 30 minutes; 429 honors `Retry-After` clamped to [1s, 10m], falling back to `mcp_hub.cooldown_sec`; transport/empty results use `mcp_hub.cooldown_sec`); keyed servers rotate keys under the key-layer rules first and cool the server only after the pool is exhausted. Local engines and `mcphub` already cool themselves, so `apipool` adds no provider cooldown on top.

> **Recommended**: use `mcphub` for zero-key deployments (hosted-MCP cascade with local-engine/Bing degradation) and `apipool` when API keys are available (multi-provider key rotation). `mcphub.rotation_engines` can share load with local engines, and `exa`/`firecrawl` are enabled/skipped automatically based on proxy availability.

`bing.enabled` controls only the Bing source and its fallback, not the `smartsearch` tool itself. With Bing disabled, another usable route in the configured mode keeps `smartsearch` available. The tool is not registered only when that mode has no usable primary or fallback.

The console offers `hybrid`, `engine`, `apipool` and a single-provider entry; the latter selects the six existing providers while preserving the ten persisted `mode` values. Mode and selected-provider descriptions support hover, focus or click. The pool's first provider also depends on `apipool.strategy` and weights, so list-order dispatch is not guaranteed. Provider preference can still use an enabled Bing fallback; it is not an exclusive-provider promise.

`network` currently feeds only the independent academic adapter: China region excludes Semantic Scholar / Google Scholar, while international region still requires each source switch and proxy prerequisites. It is not a global domestic/international web toggle or an automatic proxy switch. The console places it under advanced academic connection settings. Doubao scope is separate: Global `doubao.icp_host_only: true` restricts results to China ICP-filed sites; `false` means unrestricted, not foreign-only. Custom does not consume this field. Version and scope live under provider startup parameters, take effect after save/restart, and invalidate previous search caches. [Official Global API](https://docs.volcengine.com/docs/Networkedsearch/doubao-search-global-edition?lang=zh)

Academic search filters registered sources using request-level `engines` before exact lookup. A DOI lookup uses only Crossref/OpenAlex in that selected set; an arXiv ID lookup uses only selected arXiv. When no selected source supports that exact lookup, ordinary search uses only the selected usable sources. An entirely unavailable selection returns an error; exact lookup never bypasses disabled sources.

`academic.bing_fallback` is retained for configuration compatibility but is not consumed by the current academic path, which never calls Bing. Web sources do not keep `academicsearch` registered when all academic sources are unavailable.

---

## Control Center Security & Branding (dashboard)

### Access and write model

| Scenario | Rule |
|----------|------|
| Reads (pages + read-only APIs) | Loopback only by default; networks explicitly listed in `dashboard.allowed_networks` get read-only access |
| Password-free runtime operations | Release one or all routing cooldowns, refresh official Tavily / TinyFish usage, clear the search cache, clear search history, clean expired or all eligible temporary fetch files, recheck Everything, check proxy connectivity, test one search source, and test one fetch URL. Direct calls to password-free POST endpoints require only the operation source check. Loopback-only by default, with explicit peers allowed by `dashboard.write_allowed_networks`. |
| Authenticated administration | Save settings, restore backups, manage keys, restart, reset or adjust quota, and view the full Everything index scope. Requests must pass both the page/API access gate and the operation source check. Send the correct `X-Admin-Password` and `X-Admin-User` when configured. |
| Admin password | Configured only in `dashboard.yaml` (`admin_password` plaintext or `admin_password_sha256` hex). The WebUI cannot read or change it. An unset password disables authenticated operations. |

- Both allowlists accept CIDRs or bare IPs. An invalid entry makes its entire list fall back to loopback. The actual connection peer determines access. Using the console in a browser requires both allowlists. Peers on the operation allowlist alone can directly call the nine password-free POST endpoints. Password-free endpoints reject cross-origin browser requests. Native requests without an `Origin` header still use the `RemoteAddr` check. Diagnostics that may consume provider quota require confirmation.
- Docker: keep the host publication fixed to loopback, for example `-p 127.0.0.1:8338:8338`. Host-browser connections may appear as a bridge gateway inside the container. Use the request source IP actually observed by the server; the gateway from `docker inspect` is only a cross-check, not proof of the request source. For host writes, put only that observed address as a `/32` in both allowlists, never the whole bridge subnet.

```yaml
# dashboard.yaml; illustrative address only, replace with the observed host-request source
dashboard:
  allowed_networks: ["172.17.0.1/32"]
  write_allowed_networks: ["172.17.0.1/32"]
  admin_password: "replace-with-a-private-admin-password"
```

- Keep `write_allowed_networks: []` until the source is verified; do not copy the illustrative IP unchanged. An explicit `[]` in the independent overlay clears a write allowlist inherited from the main config.
- The remote link is plain HTTP; only allow trusted LANs. Use an SSH tunnel or a TLS reverse proxy for anything else.
- Password comparison is constant-time; prefer `admin_password_sha256` (lowercase hex of `sha256sum`) so no plaintext stays on disk.

### Quota management

- Local usage = real successful calls from telemetry (per provider, per period); providers without official endpoints are never probed. Tavily / TinyFish official usage takes priority when the official endpoint is available (TinyFish reads today's call counts from the official `/usage` endpoints; free tier 12,000 searches/day and 1,000 fetch URLs/day).
- Providers without a configured `quotas.limits` entry default to **1000 calls/period**; `reset` supports monthly / weekly / daily / none (manual only).
- WebUI "Settings → Quota management" offers manual reset (recount from now) and usage adjustment (real records untouched); both use the same source-allowlist and admin-password rules.

### Branding & themes

- `brand.theme`: `green` (default, office green) / `blue` (blue-white tech) / `mono` (greyscale, layered); `brand.accent` (`#RRGGBB`) overrides the theme accent.
- `brand.title` / `brand.logo` customize the title and logo (http(s) URL or local image path); the WebUI also offers a browser-local appearance picker.
- `dashboard.ui.dir` points at a directory containing `index.html` to replace the whole dashboard frontend; see [dashboard-api.en.md](dashboard-api.en.md) for the API and a minimal example.
- The desktop shortcut icon follows `brand.theme`: every startup does a lightweight check and rebuilds the shortcut when the theme changes (one .ico per theme, avoiding the Windows icon cache).

### Client usage grouping

- Identity sources: `clientInfo.name` from the initialize handshake (spec-mandated, authoritative) + User-Agent keyword normalization (fallback); unknown when neither is available.
- Display grouping only (last 7 days of tool-level calls); no active probing, never affects search. The frontend hides the panel entirely when no client data exists.

### Presets & default-enabled

- Fresh deployments (no control-center config anywhere) auto-generate `dashboard.yaml` on first `start` / `install`: enabled by default with a random local admin password (0600).
- Deployments that explicitly configured the control center are never silently modified; turning it off = `enabled: false` or deleting the file, with zero telemetry overhead at runtime.

### Migration & rollback

- Old configs without a `dashboard:` block stay fully compatible: the console stays off, upstream behavior unchanged.
- A `dashboard.db` created by earlier preview builds gains the `quota_state` table automatically; older binaries ignore it.
- Remove the desktop shortcut before rolling back to an older build (older binaries do not know the `open` subcommand).

---

## Environment Variable Overrides

| Env Var | Overrides | Notes |
|---------|-----------|-------|
| `WEBSEARCH_CONFIG` | Config file path | Highest priority |
| `WEBSEARCH_DASHBOARD_CONFIG` | Control-center overlay file path | See [dashboard.example.yaml](../dashboard.example.yaml) |
| `BAIDU_SK` | `baidu.api_key` | |
| `TAVILY_SK` | `tavily.api_key` | Tavily API Key ([get key](https://app.tavily.com/home)) |
| `EXA_API_KEY` | `exa.api_key` | Exa Web Search API Key ([get key](https://dashboard.exa.ai/api-keys)) |
| `ANYSEARCH_API_KEY` | `anysearch.api_key` | AnySearch API Key ([get key](https://www.anysearch.com/console/api-keys)) |
| `DOUBAO_SEARCH_API_KEY` | `doubao.api_key` | Doubao Search API Key ([console](https://console.volcengine.com/search-infinity/api-key)) |
| `ASK_ECHO_SEARCH_INFINITY_API_KEY` | `doubao.api_key` | Official Volcengine MCP-compatible variable name |
| `TENCENTCLOUD_WSA_APIKEY` | `yuanbao.api_key` | Tencent Yuanbao Search service API KEY ([console](https://console.cloud.tencent.com/wsapi/index)) |
| `FIRECRAWL_API_KEY` | `firecrawl.api_key` | Firecrawl API Key ([console](https://www.firecrawl.dev/app/api-keys)); keyless tier when omitted |
| `YDC_API_KEY` / `YOU_API_KEY` | `youcom.api_key` | You.com API Key ([console](https://you.com/platform)); free MCP tier when omitted |
| `LLM_BASE_URL` | `llm.base_url` | |
| `LLM_API_KEY` | `llm.api_key` | |
| `LLM_SUMMARY_PROGRESS_INTERVAL` | `llm.summary_progress_interval` | |
| `MINERU_TOKEN` | `pdf_parser.mineru_token` | MinerU Standard API Token |
| `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN` | `pdf_parser.llamaparse.token` | LlamaParse (LlamaCloud) key; the former takes precedence |

> Viper's `AutomaticEnv()` also supports `APP_` prefix for overriding any config field.

---

## Default Values Quick Reference

| Field | Default | Notes |
|-------|---------|-------|
| `port` | 8338 | stop/kill/status also use this port when no config |
| `mode` | mcphub | Zero-key hosted MCP cascade by default; selects permitted sources, only enabled fallbacks can be used, while keyless AnySearch can use its anonymous tier |
| `baidu.enabled` / `tavily.enabled` / `exa.enabled` / `anysearch.enabled` / `doubao.enabled` / `yuanbao.enabled` / `tinyfish.enabled` / `keenable.enabled` / `firecrawl.enabled` / `youcom.enabled` | true (omitted) | Independent API source switches; false keeps keys and applies to every mode, including anonymous AnySearch; Firecrawl/You.com keyless tiers do not auto-join hybrid |
| `dashboard.write_allowed_networks` | [] | Independent source allowlist for runtime and authenticated operations. Loopback-only by default. An invalid entry makes the entire list fall back to loopback. |
| `mcp_resources` | true | MCP Resource observability toggle: `search://capabilities` and `search://health`, read-only, secret-free, no tool slot |
| `mcp_project_param` | true | Internal `project` parameter in MCP tool input schemas; false hides it from all tool schemas while attribution still reads the `X-WebSearch-Project` header |
| `mcp_stateless` | false | Stateless MCP HTTP mode: each POST handled independently, no session handshake, easier horizontal scaling; GET SSE returns 405 |
| `baidu.web_enabled` | false | Baidu web search engine disabled by default (CAPTCHA-blocked in testing); may be enabled explicitly with clean egress IPs |
| `network` | china | Academic adapter region, not web-source selection, proxy control or Doubao site filtering |
| `doubao.icp_host_only` | false | Global only: true restricts to China ICP-filed sites; false is unrestricted; unused by Custom |
| `rate_limit.per_sec` | 3 | Global rate limit |
| `rate_limit.per_min` | 60 | Global rate limit |
| `limits.max_inflight` | 4 | Concurrent `tools/call` cap; 0 = default, negative = unlimited |
| `limits.max_outbound` | 12 | Concurrent outbound search/fetch cap; 0 = default, negative = unlimited |
| `limits.queue_wait_ms` | 2000 | Queue budget when full; 0 = default, negative = fail fast |
| `memory.mode` | off | `off` keeps Go defaults / `balanced` GOGC=75, reclaim after 60s idle / `aggressive` GOGC=40, reclaim after 10s idle (recommended for 2C2G) |
| `memory.limit_mb` | 0 | >0 sets a Go soft memory limit; 0 = unset |
| `apipool.strategy` | round-robin | `round-robin` rotates provider across requests / `priority` fixed order / `weighted` weighted-random |
| `apipool.engines` | [anysearch, baidu, tavily, exa] | Provider priority order, web-engine fallback always last; `doubao`/`yuanbao`/`tinyfish`/`keenable`/`firecrawl`/`youcom` are not in the default list — add them explicitly when you have a key (keenable/firecrawl/youcom may also run keyless) |
| `apipool.weights` | anysearch=30000, baidu=1500, tavily=1200, exa=1200, doubao=500, yuanbao=0, tinyfish=1200, keenable=800, firecrawl=800, youcom=500 | weighted per-key weights, accumulated by available key count; doubao 500 matches the free-tier monthly credits; yuanbao defaults to 0 (pay-as-you-go source stays out of weighted starts unless configured); tinyfish 1200 matches its 12,000 searches/day free tier, keenable 800 its keyless public tier, firecrawl 800 its 1,000 monthly credits, and youcom 500 its 100 daily free queries |
| `apipool.mcphub_fallback` | false | Use the mcp_hub hosted-MCP cascade as a backup provider, appended after configured providers and before baidu_web |
| `apipool.mcphub_dedupe` | true | Skip hosted servers already covered by an apipool provider (anysearch/exa) so the same egress IP is not double-counted |
| `doubao.version` | global | Global / Custom; concurrent both goes through hybrid, not inside the adapter |
| `doubao.num_results` | 10 | Global max 20; Custom max 50 |
| `doubao.time_range` | "" | Custom default; MCP request-level `time_range` wins (mapped to OneDay/OneWeek/OneMonth/OneYear) |
| `doubao.need_content` | true | Custom requests full page content (API fast path); explicit false falls back to summaries |
| `yuanbao.monthly_limit` | 2000 | Local monthly call cap; once reached, requests stop and other sources take over; 0=unlimited (incurs pay-as-you-go charges) |
| `yuanbao.num_results` | 0 | 0=omit Cnt (upstream default 10); other values clamp to 10/20/30/40/50 |
| `yuanbao.mode` | 0 | 0=public web / 1=authoritative vertical sources / 2=mixed; 0 is omitted (lite-compatible) |
| `yuanbao.freshness` | "" | Default dN/mN/yN/date; MCP request-level `time_range` wins |
| `yuanbao.state_path` | `data/yuanbao-quota.json` beside the executable | Counter file; the cap survives restarts |
| `anysearch.num_results` | 10 | Results per search; upstream cap 10, larger values are clamped |
| `anysearch.zone` | "" | Search zone preference: `cn` / `intl`; omitted = upstream automatic |
| `anysearch.language` | "" | Result language preference (e.g. `zh` / `en`); omitted = upstream automatic |
| `anysearch` anonymous tier | 20 calls/day (resets 00:00 UTC) | Per-egress-IP limit when keyless; HTTP 402 means the daily quota is exhausted and a key restores access |
| `tinyfish.enabled` | true (omitted) | TinyFish source switch; keyless TinyFish never participates (keyed tier only) |
| `keenable.enabled` | true (omitted) | Keenable source switch; keyless use of the public tier still needs an explicit `true` to join hybrid |
| `keenable.live` | false | Force a live crawl on fetch (true can fetch unindexed URLs instead of the index copy) |
| `firecrawl.enabled` | true (omitted) | Firecrawl source switch; the keyless tier needs explicit `true` to join hybrid |
| `firecrawl.num_results` | 5 | Results per search (max 20); the keyless quota is billed per result, so the default is conservative |
| `firecrawl.include_news` | false | Also request the news source; web only by default |
| `youcom.enabled` | true (omitted) | You.com source switch; the free MCP tier needs explicit `true` to join hybrid |
| `youcom.num_results` | 10 | Results per search (max 50) |
| `youcom.proxy_required` | true | Fail fast without a usable proxy; set false for direct international access |
| `tavily.include_raw_content` | true | Tavily requests raw page content (raw_content, fast path); explicit false falls back to excerpts |
| `exa.include_text` | true | Exa requests page body text (contents.text) |
| `exa.text_max_characters` | 3000 | Max characters of Exa body text |
| `baidu.enable_ai_search` | true | true=AI search chat/completions, false=web search web_search; no LLM cost when model is empty |
| `bing.enabled` | true | Controls only the Bing source and fallback, not the smartsearch tool |
| `duckduckgo.enabled` | true | Needs proxy; auto-joins when proxy is available |
| `google.enabled` | false | Anti-bot blocked, must be explicitly enabled |
| `academic.enabled` | true | |
| `academic.bing_fallback` | true | Compatibility key; academicsearch currently does not use Bing |
| `academic.enhance` | true | Academic scoring enhancement |
| `academic.threshold` | 0.02 | Academic result threshold |
| `academic.disable_semantic_scholar` | true | Disabled by default, auto-proxied when enabled |
| `academic.disable_google_scholar` | true | Disabled by default, auto-proxied when enabled |
| `academic.semantic_scholar_api_key` | "" | Optional API key; auto-degrades to anonymous after consecutive 429s (env `SEMANTIC_SCHOLAR_API_KEY`) |
| `academic.openalex_api_key` | "" | Optional OpenAlex key shared by keyword search and exact DOI lookup; empty uses the outgoing IP's shared anonymous daily budget (env `OPENALEX_API_KEY`) |
| `academic.unpaywall_email` | "" | Unpaywall email for OA link completion (when a result has a DOI but no PDF); empty = skip silently (env `UNPAYWALL_EMAIL`) |
| `academic.disable_europepmc` | false | Europe PMC biomedical supplement, reachable from China |
| `academic.disable_dblp` | false | DBLP CS conference/journal index, reachable from China |
| `academic.disable_doaj` | false | DOAJ open-access journals, reachable from China |
| `proxy.enabled` | unset | Auto-detects system proxy when not set; explicit false disables; explicit true uses endpoint |
| `proxy.endpoint` | `http://127.0.0.1:7897` | Only effective when `enabled: true` |
| `proxy.api_providers` | false | Whether upstream API-provider requests (Qianfan/Tavily/Exa/AnySearch/Doubao/Yuanbao/Firecrawl/You.com/LLM) use the proxy; false forces direct connections immune to proxy env vars |
| `cleanfetch.enabled` | false | Only gates URL fetching; cleanfetch is always registered, result_ref reads and `fetch_top_n` are not gated |
| `cleanfetch.file_ttl_hours` | 24 | |
| `cleanfetch.max_inline_lines` | 100 | |
| `cleanfetch.timeout_sec` | 30 | Budget for one URL's whole fetch chain: HEAD precheck, local webfetch/Jina and every remote fallback share one deadline; 1 second is reserved for cleanup |
| `cleanfetch.total_timeout_sec` | 20 | Total budget for one cleanfetch call; each URL has its own budget and runs concurrently, so the batch wall clock is set by the slowest URL |
| `trace_dump.enabled` | false | Write a per-tool-call span chain file; rotated by `max_size_mb` / `max_backups` / `max_age_days` |
| `trace_dump.dir` | `<cache dir>/traces` | Trace output directory |
| `trace_dump.file_name` | trace.log | Trace file name |
| `trace_dump.max_size_mb` | 20 | Max size per file (MB) |
| `trace_dump.max_backups` | 5 | Number of rotated files to keep |
| `trace_dump.max_age_days` | 7 | Retention days for rotated files |

Each JSONL line carries `total_ms` and `trace`; when the call declares a budget it also has `budget_ms`, and `over_ms` is written when the total exceeds it. A trailing `cleanup(Nms)` in `trace` is the time after the last span (session close, telemetry, trace write); batch fetches prefix spans with the host so concurrent chains stay distinguishable.
| `cleanfetch.max_fetch_size_mb` | 10 | HEAD pre-check threshold; also the per-result byte cap for `fetch_top_n` |
| `cleanfetch.use_system_proxy` | false | Auto-use system proxy (env vars + Windows registry) |
| `cleanfetch.auto_proxy` | true | Native cleanfetch/PDF fetches follow the global proxy; false = force direct (independent of the API-provider `proxy.api_providers` switch) |
| `cleanfetch.max_retries` | 1 | Upstream retries for 429/502/503 and transport errors; a failed page enters the fallback chain after about 2s |
| `sitefetch.blocklist_file` | `data/sitefetch_no_proxy.json` | No-proxy host blocklist JSON; relative paths resolve against the config directory |
| `sitefetch.no_proxy_hosts` | `[]` | Initial hosts active at startup, supporting `example.com` / `*.example.com`; matches `direct` mode only |
| `sitefetch.failure_ttl_min` | 30 | TTL (minutes) for transient negative cache entries when a proxy is available; `direct` failures persist without time-based expiry |
| `pdf_parser.enabled` | false | Independent of cleanfetch |
| `pdf_parser.max_pages` | 20 | Max pages parsed per call when pages is omitted; a single pages range is capped at 1000 pages wide |
| `pdf_parser.mineru_model` | pipeline | pipeline / vlm |
| `pdf_parser.mineru_formula` | true | Formula recognition |
| `pdf_parser.mineru_table` | true | Table recognition |
| `pdf_parser.mineru_lang` | ch | Document language |
| `pdf_parser.mineru_page_limit` | 600 | Standard API per-task page limit; requests beyond it trigger the local qpdf crop fallback |
| `pdf_parser.mineru_page_batch_size` | 0 | Auto batch size for crop fallback: 0=no batching; 10-200=pages per batch (1-9 treated as 0, >200 clamped to 200) |
| `pdf_parser.mineru_page_budget` | 0 | MinerU page budget per call (0=same as page_limit); on exhaustion returns the parsed part and suggests continuation pages |
| `pdf_parser.ocr_providers` | [] | Cloud OCR priority (`mineru` / `llamaparse`); omitted = MinerU → LlamaParse, only configured providers participate; exhausted providers are skipped before any request |
| `pdf_parser.llamaparse.token` | "" | LlamaParse key; also `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN` |
| `pdf_parser.llamaparse.tier` | cost_effective | fast(1 credit/page) / cost_effective(3/page) / agentic(10/page) / agentic_plus(25/page) |
| `pdf_parser.llamaparse.version` | latest | Parse version; pin a dated version in production |
| `pdf_parser.llamaparse.monthly_credits` | 10000 | **User-set** monthly credit limit; 0 or negative = unlimited (real overage charges apply) |
| `pdf_parser.llamaparse.reserve_credits` | 0 | Extra safety reserve kept per request |
| `pdf_parser.llamaparse.state_path` | data/llamaparse-quota.json | Monthly ledger path; shared in-process and reused across restarts |
| `pdf_parser.llamaparse.remote_pdf` | true | Send remote PDF URLs through `source_url` |
| `pdf_parser.llamaparse.disable_cache` | false | Disable the LlamaParse 48h result cache |
| `pdf_parser.llamaparse.timeout_sec` | 180 | Per-HTTP-request timeout (upload/create/poll), used to separate upload-path failures from slow upstream processing |
| `pdf_parser.llamaparse.max_wait_sec` | 600 | Maximum job wait; an accepted job that exceeds it is attributed to slow server-side processing |
| `pdf_parser.pdfium.enabled` | auto | Tri-state: omitted=auto-detect (fallback when the library exists); true=force; false=off |
| `pdf_parser.pdfium.path` | platform default | `pdfium.dll` / `libpdfium.so`; relative paths search the exe dir, exe/third_party/pdfium/&lt;arch&gt;, the config dir, then config/third_party/pdfium/&lt;arch&gt; |
| `pdf_parser.pdfium.mode` | fallback | fallback=try PDFium once after the built-in parser fails; primary=PDFium first (experimental), then the built-in parser |
| `smartsearch.show_meta` | true | Show engine source and relevance score in output |
| `smartsearch.fetch_top_n` | 0 | Server-side default body-fetch count (applies when the agent omits `fetch_top_n`); default 0 = no fetch (same as before), 1-5 = one search returns full text (API engines use the fast path, web engines fetch internally) |
| `smartsearch.fetch_top_n_timeout_sec` | 20 | Total body-fetch budget in seconds for `fetch_top_n`; batch queries share one budget, snippets are kept on timeout and the parent ctx always caps it. Lower = faster return, higher = more time for slow sites |
| `smartsearch.enhance` | true | Local scoring enhancement |
| `smartsearch.primary_source_boost` | true | Official primary-source boost for data/statistics intents (FirstData-style authority tiers: `.gov`/`.gov.cn`, World Bank, IMF, etc.); false disables this branch |
| `smartsearch.relevance_threshold` | 0.05 | Relevance threshold after enhancement |
| `smartsearch.inline_max_chars` | 32768 | smartsearch rendered-response inline char limit; over the limit the whole result is dumped to a temp file (search-*.md under fetchdata/, kept 7 days; the response keeps path and failure list). 0 = default, negative = disable smartsearch dumping; other tools share a fixed 32768-char ceiling (dump + `result_ref` with head/tail preview) |
| `smartsearch.off_topic_guard` | shadow | Off-topic bucket guard mode: shadow logs without dropping / enforce drops the whole bucket and reports / off disables |
| `smartsearch.engine_timeout_sec` | 10 | Per-engine soft timeout (seconds): a timed-out engine is reported as `timeout` in the failure list while other engines still return results; negative = rely on the request ctx deadline only |
| `smartsearch.success_grace_sec` | 4 | Grace wait (seconds) after the first non-empty success: other engines returning within the window are merged, stragglers are reported as `timeout`; 0 = default 4s, negative = off |
| `smartsearch.content_dedup` | true | Near-duplicate body filter: after stripping URLs, compares 8-character shingles; drops a result when the shorter text has ≥100 shingles and ≥80% are covered by another result; short texts exempt; false disables it |
| `so360.enabled` | false | 360 search engine (so.com, second Chinese index, keyless, direct-connect reachable from CN; verified 2026-10-06) |
| `so360.blocked` | [] | 360-specific blocked domains (merged with black_list_host) |
| `sogou.enabled` | false | Sogou search engine (sogou.com, third Chinese index, keyless, direct-connect reachable from CN; verified 2026-11-20; antispider blocks surface as that engine's failure) |
| `sogou.blocked` | [] | Sogou-specific blocked domains (merged with black_list_host) |
| `mojeek.enabled` | false | Mojeek search engine (mojeek.com, independent English index, keyless; altcha PoW challenges are solved in-process and `chllg` is cached) |
| `mojeek.blocked` | [] | Mojeek-specific blocked domains (merged with black_list_host) |
| `wikipedia.enabled` | false | Wikipedia engine (MediaWiki API, keyless, reference-type source; needs proxy, verified 2026-10-06) |
| `wikipedia.lang` | zh | Language edition |
| `google_news.enabled` | false | Google News RSS engine (keyless news index with structured dates; needs proxy, verified 2026-10-06; redirect links are resolved to publisher URLs) |
| `google_news.edition` | zh-CN | News edition (zh-CN/zh-TW/en-US/en-GB/ja-JP/ko-KR) |
| `github.enabled` | false | GitHub engine (REST API repository search, zero-key anonymous tier 10 searches/min; direct connection from CN, verified 2026-10-24) |
| `github.api_key` | "" | PAT (github_pat_/ghp_ prefix); raises search to 30/min and core to 5000/h; shared with cleanfetch repo/blob special-casing; env `GITHUB_TOKEN` |
| `github.token_list` | [] | Multi-PAT rotation list (takes priority over api_key) |
| `github.num_results` | 10 | Results per search (cap 50) |
| `github.per_min` | 10/30 | Search rate limit per minute (default 10/30 depending on PAT) |
| `smartsearch.mmr.enabled` | true | MMR diversity re-ranking |
| `smartsearch.mmr.lambda` | 0.7 | Relevance-diversity tradeoff |
| `cache.enabled` | false | Unset → disabled by default (since v3.5.0); set true to enable (storage_path defaults to exe sibling dir cache/websearch-cache.db) |
| `cache.cleanup_interval` | 30 (min) | Max 360 |
| `cache.max_open_conns` | 2 | SQLite pool cap; <=0 uses the default, hard ceiling 32. Each connection keeps its own page cache (SQLite default 2 MB) |
| Cache expiry | 6 hours | Based on last hit time, hardcoded |
| `log.max_size` | 1 (MB) | |
| `log.max_age` | 1 (day) | |

PDFium is an experimental optional backend: platform archives ship a standard library under `third_party/pdfium/<arch>/`; it is loaded lazily and calls are serialized in-process, while the main program stays pure Go / CGO-free / MIT. When `enabled` is omitted, the library is auto-detected and fallback activates when it exists. `fallback` runs ledongthuc first and tries PDFium once on failure before the guard/MinerU chain; `primary` runs PDFium first and falls back to ledongthuc. The switch affects the local PDF text path in both `cleanfetch` and `pdf_parser`. Auto-detection stays silent when the library is missing; an explicit `enabled: true` logs one warning on a missing library or load failure. PDFium C-level crashes cannot be recovered by Go; production deployments should put the library in a separate worker. The current integration is in-process and experimental.

With a MinerU token, local `pdf_parser` calls default to whole-document precise archival beside the PDF. `max_pages` continues to limit remote/text-extraction requests; `mineru_page_budget` limits new local pages per call and `mineru_page_batch_size: 0` uses the task page limit for local batches. Disabling remote PDF mode or OCR fallback does not disable local precise uploads.

`pdf_parser.ocr_providers` controls the cloud OCR attempt order. For local scans without a text layer, or remote PDFs parsed in the cloud, unconfigured and locally exhausted providers are skipped in order. When MinerU is first, local PDFs still use whole-document precise archival; putting `llamaparse` first prefers LlamaParse. `llamaparse.monthly_credits` is the user-set local monthly credit limit. The ledger persists per UTC calendar month at `state_path` and continues across restarts. Once exhausted, that provider is skipped before any request instead of consuming upstream quota first. The default 10000 matches the free plan; 0 or a negative value explicitly disables the local limit (the upstream account limit still applies). After buying credits or upgrading the plan, stop the service and delete the ledger at `state_path` to recover within the same month; otherwise it clears at the next UTC month.

LlamaParse errors are attributed by stage: an upload request timeout or connection reset reports the file size and per-request timeout; HTTP 413 means the file size was rejected; 402 or a task failure containing credit/quota means insufficient credits and marks the local ledger exhausted; 429 includes `Retry-After`; a job accepted but still queued/parsing past `max_wait_sec` is attributed to slow server-side processing. Pathological PDFs (for example oversized embedded fonts) are passed through without a local compression gate, so the upstream decides and the errors above separate “oversized body/upload path” from “slow server”.

Getting a LlamaParse key:

1. Open [LlamaCloud](https://cloud.llamaindex.ai/) and sign in with your preferred method.
2. Click **API Key** in the left sidebar.
3. Click **Generate New Key**.
4. Enter a descriptive name and click **Create new key**.
5. Put the key in `pdf_parser.llamaparse.token`, or set `LLAMA_CLOUD_API_KEY`.

Multi-provider routing uses “configured priority + capability/quota filtering + short circuit breaking”: 429 cools down for 60 seconds, 5xx/poll network errors/job timeouts for 30 seconds; a 401 disables that client until the configuration changes or the service restarts. During cooldown the provider is skipped and the next one is tried. The default `["mineru","llamaparse"]` favors cost; use `["llamaparse","mineru"]` for scan-heavy quality; put LlamaParse first for files over 200MB. See [`pdf-parser-providers.md`](pdf-parser-providers.md) for the full evaluation.

---

## Minimal Config

```yaml
port: 8338
mode: mcphub
```

Runs with zero API keys: the default mcphub mode cascades through hosted MCP servers (parallel → anysearch → exa → firecrawl), degrades through fallback_engines and finally Bing, with academic search engines enabled.
