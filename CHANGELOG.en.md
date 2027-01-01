# Changelog

[English](CHANGELOG.en.md) | [中文](CHANGELOG.md)

## v3.11.10 — 2027-01-01 (academic full-text discovery and verified archives)

> This release absorbs community PR [#39](https://github.com/daidaiJ/websearch-mcpserver/pull/39) by [@MattLYT](https://github.com/MattLYT), which adds academic full-text discovery, verified original-PDF archives, and exact-title recovery. On top of it, this hotfix completes the default archive directory, verification-tool preflight, remote PDF header probing with lazy download, capped rate-limit cooldowns, telemetry, and localization. No configuration migration is required; `save_pdf` stores verified originals under `fetchdata/academic/` by default, and standalone deployments need `qpdf` and `poppler-utils`.

### Added

- **Academic full-text discovery and verified archives (PR #39, @MattLYT)**: `academicsearch` gains `fulltext`, `save_pdf`, `mineru_pages`, `author`, and `year`. For a single DOI without `engines`, it queries public sources including OpenAIRE, OSTI, Semantic Scholar, publisher pages, and matching Chinese journal/ChinaXiv routes, and probes up to three candidate headers; without a DOI, it searches OSTI/OpenAIRE by exact title, first author surname and four-digit year. With `save_pdf=true`, it tries up to three HTTPS candidates, verifies PDF structure (`qpdf --check`), page count and identity (`pdftotext`, with `pdftoppm`+Tesseract for scans), then deduplicates by content SHA-256 and saves to `academic/<SHA256>.pdf` under `cleanfetch.file_output_dir`. Only an explicit `mineru_pages` sends selected pages to configured MinerU (up to 20 pages).
- **Exact-title recovery and result merging (PR #39, @MattLYT)**: page-1 academic results with an exact title match are promoted and ranked first, and when OpenAlex is throttled a selected Crossref source can promote or retrieve exact-title matches. `EnhanceAcademicResults` and `MergePaper` merge metadata and full-text candidate links for the same DOI across providers, and results list candidate full-text links.
- **Academic cooldown gate (PR #39, @MattLYT)**: Crossref/OpenAlex/arXiv and related academic requests share 429/503 Retry-After and exponential cooldown handling; `UnpaywallFulltext` uses the same gate.
- **Localization and telemetry**: archive and MinerU status strings are localized in Chinese and English; title discovery and the `metadata_missing` branch now emit tool and provider telemetry events.

### Fixed

- **`save_pdf` default directory works out of the box**: without `searchDumpDir`, it falls back to the `cleanfetch.file_output_dir` default (a `fetchdata/` directory beside the exe) instead of failing with `archive_dir_unconfigured`.
- **Verification-tool preflight**: `qpdf`/`pdftotext` are checked before downloading, returning `verifier_unavailable` when missing; missing `pdftoppm` or `tesseract` for scans returns `ocr_unavailable`, avoiding wasted downloads.
- **Lazy remote PDF download in `pdf_parser`**: remote PDFs entering cloud OCR are first probed with `Range: bytes=0-1023` for a 1 KiB PDF header before being submitted remotely, instead of always downloading the whole file; the original is downloaded only for a local crop upload or text fallback, keeping the existing size limits and HEAD/SSRF pre-checks. Non-PDF responses such as HTML login pages fail before parsing, and garbled text reports an OCR hint.
- **`Retry-After` cap**: oversized server-provided Retry-After values are capped at 5 minutes of cooldown, so a single abnormal response cannot disable a source for hours.
- **No duplicate request after an exact-title match**: an existing exact-title result is returned directly, so short titles of three words or fewer no longer trigger an extra Crossref `query.title` request.
- **Preserve snippets when the fetch budget expires**: `fetch_top_n` now ignores late failure outcomes once the fetch budget has expired, so the original snippet is not overwritten by a fetch-failure notice; `TestEnrichTopN_ReturnsOnBudgetDeadline` no longer depends on scheduling timing.
- **Academic hot-path allocation cleanup**: `AddFulltext` now validates typical links without allocating and keeps the `net/url` fallback; `MergePaper` / `EnhanceAcademicResults` preallocate merged slices; `archiveFold` reuses the author-separator replacer and adds an ASCII fast path. Local benchmarks: `BenchmarkMergePaper` about 848→359 ns/op (384→160 B/op, 5→2 allocs/op), `BenchmarkArchiveIdentity` about 10.6→6.0 µs/op (2.9→0.53 KiB/op, 23→8 allocs/op).
- **Docker image includes PDF verification dependencies**: the runtime layer now adds `poppler-utils` alongside `qpdf` (`pdftotext`/`pdftoppm`).

### Changed

- **Docs and locale entries**: Chinese and English `docs/search`, `docs/api`, `docs/configuration`, `docs/pdf-parser` and README now describe the new parameters, archive directory and verification dependencies.

### Upgrade notes

- Standalone binaries and non-official images need `qpdf` and `poppler-utils` installed to use `save_pdf`; scan verification also needs Tesseract. Official Docker images include `qpdf` and `poppler-utils`.
- Originals saved by `save_pdf=true` live under `cleanfetch.file_output_dir/academic/` (default: `fetchdata/academic/` beside the exe); they are persistent archives and are not removed by temporary fetch-file TTL cleanup.
- `fulltext` / `save_pdf` accept only a single DOI without `engines`; DOI-free title lookup requires `author`, `year`, and either `fulltext=true` or `save_pdf=true`.
- While an academic source is in cooldown (including 429/503), requests fail fast with the remaining cooldown time; this is expected.

## v3.11.9 — 2026-12-25 (zero-key mcphub default, AnySearch extract, MCP tool surface and extension points)

> This release moves the zero-key default path to the `mcphub` hosted-MCP cascade, adds a unified tool response budget and a `project` parameter switch, adopts new AnySearch fields and `/v1/extract` fetching, and opens two extension points for custom MCP upstreams and primary search providers. It also adds an official go-sdk contract suite and an Inspector smoke script; `go-webfetch` moves to v0.4.0 with defuddle noise-cleaning rules. Existing configs need no migration; see Upgrade notes for the default-mode and output-budget changes.

### Added

- **AnySearch fields and `/v1/extract`**: parse `published_at`, pass through `zone` / `language`, clamp `num_results` to the upstream limit of 10, and keep `error_code` / `request_id` on HTTP and envelope errors while still suppressing the upstream `message`. Implement `/v1/extract` with key-pool rotation and the anonymous tier, wired into the cleanfetch remote fetch chain and diagnostic fetch. New config: `anysearch.zone` and `anysearch.language`.
- **`mcp_project_param` switch**: omitted or `true` keeps the existing tool schemas; explicit `false` hides the internal `project` parameter from every tool schema while attribution still reads the `X-WebSearch-Project` header.
- **MCP extension points**: `mcphub.RegisterUpstream` registers a compile-time custom hosted MCP upstream sharing search/fetch, cooldown, key rotation, proxy and time-range paths with built-in presets; `mcp.WithCustomSearchProvider` injects a third-party primary search provider. Adds `examples/youcom-hub`, `examples/brave-provider` and [docs/extending.en.md](docs/extending.en.md).
- **CLI init presets**: `websearch-mcp-cli init --preset free|cn-free|local|engine|academic|apipool` writes the matching config and leaves an existing target untouched; unknown presets return a localized error.
- **MCP contract tests and regression cases**: `mcp/contract_test.go` uses the official go-sdk across in-memory, Streamable HTTP (stateful/stateless) and stdio transports; saved-result content-type coverage checks markdown readback without `parse_engine` and PDF `content_type=pdf` with `parse_engine=pdf-lib`; `tools/mcp-smoke.sh` plus a manual `mcp-smoke` workflow cover Inspector CLI checks (see [docs/mcp-testing.en.md](docs/mcp-testing.en.md)).

### Changed

- **Default mode is now `mcphub`**: the in-memory defaults and both `config.example.yaml` files switch `mode` from `engine` to `mcphub`, so zero-key starts use the hosted-MCP cascade directly; set `mode: engine` explicitly (or `init --preset local`) for local engines only.
- **Unified tool response budget**: smartsearch single-query keeps ranked inline rendering; every other tool (cleanfetch single/batch, academicsearch, pdf_parser, file_search, search_history and merged smartsearch batch output) shares a 32768-character text limit. Oversized output is written to `search-*.md` and returned as `result_ref` with head/tail previews; persistence failures fall back to inline text.
- **Time-range notice and Firecrawl `tbs`**: when the caller explicitly passes `time_range` (>0) and the backend that served the result did not apply it, the normal response, cache hit and empty-result error include a localized notice; under `mcphub` only Firecrawl's `firecrawl_search` applies the range through `tbs` custom date bounds, while Parallel / AnySearch / Exa report it as unapplied.
- **`mcphub` upstream descriptor refactor**: time arguments, parsers and upstream descriptors are consolidated for built-in presets and `RegisterUpstream`; groundwork for descriptor-driven custom upstreams.
- **`go-webfetch` upgraded to v0.4.0**: adopts defuddle content-cleaning rules (removing table-of-contents, related, newsletter and author noise), which changes cleanfetch body output; adds the `TestCleanFetchRemovesDefuddleNoise` regression.
- **`pdf_parser` annotations**: aligned with read-only tool annotations.
- **Docs and i18n**: README, configuration/search/installation/dashboard/developer docs, sample configs and zh/en locale entries updated.

### Fixed

- **Test logger initialization race**: initialize the test logger once per process so background fetch goroutines no longer race with logger re-creation in the next test under `-race`.

### Upgrade notes

- Zero-config and `config.example.yaml` now default to `mcphub`; deployments relying on local engines should keep `mode: engine` explicitly (or use `init --preset local`).
- Tool text output other than smartsearch single-query is capped at 32768 characters and switches to a saved file + `result_ref` + head/tail preview when over the limit; read the full body with `cleanfetch` via the reference.
- `go-webfetch v0.4.0` removes more page noise, so fetched bodies may differ from earlier releases.
- AnySearch `num_results` is capped at 10; `anysearch.zone` and `anysearch.language` are optional.
- `mcp_project_param` defaults to enabled for compatibility; strict-schema clients can set it to `false` and pass attribution via the `X-WebSearch-Project` header.
- Extension points are compile-time Go registration (`mcphub.RegisterUpstream` / `mcp.WithCustomSearchProvider`); runtime plugin loading is not supported.

## v3.11.8 — 2026-12-14 (cleanfetch batch writes and PDF labeling)

> Batch cleanfetch wrote output files without the source URL, so same-second results with the same title landed on the same filename and overwrote each other; only the last file still passed its `result_ref` integrity check. Non-PDF results also kept the `pdf-lib` parse label and were read back as PDF. This release fixes both with upstream go-webfetch v0.3.2 and exposes a custom output writer.

### Fixes

- **cleanfetch batches no longer overwrite each other**: go-webfetch creates output files with `O_EXCL` and feeds the source URL into the filename hash. Concurrent same-second fetches with the same title get distinct files and independent `result_ref`s; failed writes remove the partial file. Upstream adds a 24-writer same-name regression test. (Issue [#38](https://github.com/daidaiJ/websearch-mcpserver/issues/38))
- **Non-PDF results are no longer labeled as PDF**: only the PDF branch that returns page counts keeps `parse_engine=pdf-lib`; HTML/JSON/plain text use `content_type=markdown` and are no longer read with PDF semantics. Added `TestFetchNonPDFLeavesParseEngineEmpty` and a saved-result metadata test.

### Changed

- **Bumped go-webfetch to v0.3.2**: new `Config.Store` / `FetchOptions.Store` accept a custom `StoreWriter` for streaming large text to network endpoints or object storage, with an optional `Cleaner` interface for cleanup. The default `FileStore` keeps `cleanfetch.file_ttl` cleanup and owns filename generation and uniqueness.
- **Docs**: `docs/api`, `docs/search`, `docs/result-delivery`, `docs/configuration`, and `docs/developers` now describe the `content_type` / `parse_engine` semantics, exclusive file creation, and custom writers.

### Upgrade notes

- No configuration changes. Custom writers own naming and uniqueness; the default implementation keeps TTL cleanup and path-safety constraints.

## v3.11.7 — 2026-12-11 (progress delivery decoupled from the fetch wait path)

> Progress notifications were written to the client synchronously from `enrichTopN`'s collector and the batch `cleanfetch` goroutines. A stuck client write kept the tool call waiting in `wg.Wait()`, so the fetch budget could expire without the call returning. This release moves notification delivery off the wait path.

### Fixes

- **Async progress queue**: `progressNotifier` now uses a bounded queue of 16 items plus a single writer goroutine. `list` / `item` enqueue and return immediately; each send has a 2-second timeout, and a full queue drops notifications instead of blocking the tool call.
- **Delivery order**: `smartsearch` publishes the search list before starting `fetch_top_n`, then publishes fetched items in completion order. Batch `cleanfetch` likewise publishes the URL list first, then each body.
- **Regression test**: added `TestProgressEnqueueDoesNotBlockOnStuckWriter`, which verifies eight enqueues finish within 200ms while the writer is stuck.

### Upgrade notes

- No configuration changes. Progress notifications remain best-effort: a slow client may miss intermediate notifications, while the final result is unaffected.

## v3.11.6 — 2026-12-10 (fetch wall-clock boundary, hub fan-out and incremental delivery)

> v3.11.5 tightened each URL's fetch chain to `timeout_sec`, but a 10-second config still measured 10.70 seconds: after the context deadline the MCP SDK synchronously sends `notifications/cancelled` and waits for it (the SDK allows up to 5 seconds), so the handler returned after the deadline. This release makes the deadline a real wall-clock boundary, races the hub candidates, and delivers multi-item results incrementally.

### Fixes

- **`trace.Within` wall-clock boundary**: one URL returns the moment its budget expires; the cancellation notification and session close unwind in the background. The trace writes `host:budget_<n>s/timeout` and leaves the canceled remote span `/running`, so the boundary is explicit.
- **Hub fetch fan-out**: configured providers run `ceil(configured/2)` at a time (three providers → two lanes); the first usable body wins and the rest are canceled, with a failed lane refilled immediately. A provider in cooldown no longer collapses the width back to serial. New `mcp_hub.fetch_fanout` (0 = auto, 1 = serial, N = cap).
- **Incremental delivery**: when the client sets `_meta.progressToken`, `fetch_top_n` first publishes the search snippets and scores, and batch `cleanfetch` publishes the URL list; each completed item is delivered over `notifications/progress` (SSE) as it arrives. Progress bodies above 32KB are written to a file and the item carries `file_path` and `chars`.
- **Budget tightening**: `cleanfetch.total_timeout_sec` now defaults to 20 seconds (was 30); each URL keeps its own budget and runs concurrently, so the batch wall clock is set by the slowest URL. Production uses 12 seconds per URL (11-second work window).

### Upgrade notes

- `cleanfetch.total_timeout_sec` now defaults to 20 seconds; raise it explicitly for longer batch windows.
- Clients that want partial results must set a progress token; clients that ignore notifications still receive the complete result.
- One URL's actual fetch window is `timeout_sec - 1` seconds (production 12 → 11). Raise `timeout_sec` when a site needs more time.

## v3.11.5 — 2026-12-10 (one budget for one URL's whole fetch chain)

> v3.11.4 bounded the hub at one 10-second fetch, but the remote chain still moved on to TinyFish and other providers after the hub timed out. Two JS-heavy sites still measured 20.99 seconds: every stage had its own timeout, and the chain had no shared deadline. This release makes `cleanfetch.timeout_sec` cover one URL's whole chain (HEAD precheck + local + every remote fallback), with one budget per URL in a batch; `total_timeout_sec` remains the cap for the whole call.

### Changed

- **`cleanfetch.timeout_sec` semantics**: from "local webfetch single-request timeout" to "budget for one URL's whole fetch chain". Once a stage exhausts it, no further fallback starts, so hub 10s + provider 6s can no longer stack.
- **Independent batch timing**: each URL in `urls` gets its own budget without starving the others; the batch as a whole is still capped by `total_timeout_sec`.

### Upgrade notes

- The remote fallback window for one URL tightens to `timeout_sec` (10 seconds in the production config). Raise that value for JS-heavy sites instead of only raising `mcp_hub.fetch_timeout_sec`.
- No migration; the key is unchanged, only its scope.

## v3.11.4 — 2026-12-10 (fetch budgets that hold: hub deadline, cleanup reserve, attributable trace)

> This release fixes the two reasons a configured budget could still be exceeded. `mcp_hub.fetch_timeout_sec` was applied to each backend, so a three-backend cascade could stretch 10s to 30s. `cleanfetch.total_timeout_sec` was only a context deadline: after I/O cancellation, `session.Close()` and closing bookkeeping still ran past it, and a 30s budget measured 30.687s. The hub now shares one deadline across its backends, `cleanfetch` reserves 1s for cleanup and bounds session close at 200ms, and the trace writes `budget_ms` / `over_ms` / `cleanup` directly.

### Fixed

- **Hub-wide deadline**: `mcp_hub.fetch_timeout_sec` now bounds one hub fetch instead of each backend attempt. Parallel, exa and firecrawl share the same deadline, so 3×10s can no longer stack.
- **Cleanfetch cleanup reserve**: 1 second of `total_timeout_sec` is reserved for session close, telemetry and the trace write; `session.Close()` waits at most 200ms, so an unresponsive close handshake cannot drag the wall clock past the budget.
- **`fetch_top_n` boundary**: a budget cutoff now marks the span `/timeout` instead of looking like a normal finish.

### Changed

- **Trace budget fields**: each `trace_dump` line carries `budget_ms` and `over_ms`; the chain ends with `cleanup(Nms)`, attributing the gap between the span sum and the total.
- **Batch URL labels**: every span in a batch `cleanfetch` carries its host prefix (for example `12pb.com:head_check`), keeping concurrent chains distinguishable.
- **Per-backend spans**: each mcphub backend is traced separately, for example `12pb.com:mcphub:mcp_hub_parallel`, so the slow backend is explicit.

### Upgrade notes

- No migration. `mcp_hub.fetch_timeout_sec` now means the whole hub fetch: when the first backend is slow, fallbacks only get the remaining time. Increase it if a longer cascade window is needed.
- The time available for fetching inside `cleanfetch.total_timeout_sec` drops by 1 second (29s by default) in exchange for a wall clock that stays inside the budget.

## v3.11.3 — 2026-12-10 (cleanfetch total budget, cancellation chain logs, fetch_top_n hard cutoff)

> This release fixes `cleanfetch` having only per-request timeouts while the whole fallback chain could accumulate to minutes: `cleanfetch.total_timeout_sec` (default 30s) now caps one call across local webfetch/Jina, mcphub and provider fetch APIs. On failure, budget exhaustion or client cancellation, the log includes every completed stage with its duration. The `fetch_top_n` 20s budget is now a hard cutoff instead of waiting for unfinished fetch goroutines.

### Added

- **`cleanfetch.total_timeout_sec`**: total budget for one `cleanfetch` call (seconds), default 30; the shorter of this and the parent context wins. Registered in the dashboard settings contract.
- **Generic `pkg/trace` component**: every `tools/call` is traced from request to response; handlers add stages with `trace.Begin(ctx, name)`. Failures, timeouts and client cancellations log `tool=... trace=head_check(5004ms)→mcphub(4862ms/timeout)`. Running calls dump snapshots at 10s/30s/60s with unfinished spans marked `/running`.
- **`trace_dump` rotating file**: when `trace_dump.enabled=true`, the full span chain of each tool call is written as JSONL to a separate file, rotated by `max_size_mb` / `max_backups` / `max_age_days` with gzip backups.
- **Provider fetch events**: TinyFish / Keenable / mcphub fetch events now carry the request id and duration, so remote attempts are no longer missing from the chain.

### Changed

- All local and remote fetches inside `cleanfetch` share the same request context; Jina Reader no longer bypasses cancellation with `context.Background()`.
- `fetch_top_n` returns completed results as soon as the budget expires and keeps the snippets instead of waiting for slow fetch goroutines.

### Fixed

- A client-cancelled `cleanfetch` at 19:35 left no tool event or chain log; cancellation now records the final chain and total duration.
- `cleanfetch.timeout_sec` only bounded a single webfetch request, allowing the remote fallback chain to run past 100 seconds; the total budget now caps it at 30 seconds by default.

### Upgrade notes

- No migration; `total_timeout_sec` defaults to 30 seconds. Increase that value for slow sites instead of `timeout_sec`.
- If the gateway or client timeout is shorter, the shorter one still wins.

## v3.11.2 — 2026-12-09 (fetch_top_n budget and no-proxy fast skip)

> This release fixes `fetch_top_n` body-fetch budgets being bypassed when the parent context carries a long deadline, makes the total budget configurable through `smartsearch.fetch_top_n_timeout_sec` (default 20 seconds), and tightens site-specific fetch requests from 15 to 6 seconds. It also adds a proxy-state-aware no-proxy host blocklist, a runtime negative cache, and the `sitefetch` CLI, so domain-level TLS/dial timeouts are paid once. Existing configurations need no migration.

### Added

- **`smartsearch.fetch_top_n_timeout_sec`**: total budget in seconds for the body-fetch phase, default 20; `0` or a negative value still resolves to the default, and a cap always exists. Three sitefetch calls at 6s serialize to an 18s upper bound, leaving 2s of headroom. The field is registered in the dashboard settings contract.
- **No-proxy host blocklist**: new `sitefetch.blocklist_file`, `sitefetch.no_proxy_hosts`, and `sitefetch.failure_ttl_min`. When `fetch_top_n` hits an entry it keeps the search snippet and skips the deep fetch; an explicit `cleanfetch` still attempts the request. Entries match by `proxy_state`: `direct` records apply only without a proxy and stop matching after the proxy state changes; transient failures with a proxy available enter a TTL-based runtime negative cache.
- **`websearch-mcp-cli sitefetch`**: `list` / `add` / `remove` / `import` manage the persistent list; `import` accepts one host per line (optionally with a reason; `#` comments) or `{"version":1,"hosts":[...]}` JSON. `-c` may appear before or after `sitefetch`.

### Changed

- The `fetch_top_n` total budget defaults to 20 seconds; a shorter parent context wins, and the gateway's 120-second deadline is no longer inherited.
- The Wikipedia / GitHub / StackExchange / arXiv site-specific clients drop their per-request timeout from 15 to 6 seconds.
- Relative `sitefetch.blocklist_file` paths now resolve against the config file directory for both the HTTP service and the CLI.
- Deterministic network failures in `direct` mode persist in the list without time-based expiry; only transient failures while a proxy is available use `failure_ttl_min`.
- Blocklisted results keep their original search snippet without a fetch-failure annotation; the GitHub API site-specific path also records success and failure.

### Fixed

- When the parent context already has a deadline, `fetch_top_n` no longer bypasses its body-fetch budget; the phase is always bounded by the configured cap.
- Repeated TLS handshake timeouts for the same host no longer cost 6–15 seconds every time; after one failure the host is skipped until the proxy state changes or an operator removes it.
- Relative `blocklist_file` paths no longer resolve against the process cwd in the service and against the config directory in the CLI.

### Upgrade notes

- No migration is required. The 20-second default is a behavior change: older builds could wait up to 120 seconds under a long gateway deadline, while this release caps the body-fetch phase at 20 seconds.
- The list is empty by default and does not change existing fetches. Add hosts that are unreachable over a direct connection to `sitefetch.no_proxy_hosts`, or seed the list with `sitefetch import`.
- The CLI and the service share one config file. Run `sitefetch` as the service user so the blocklist stays writable; otherwise `direct` failures live only in memory and disappear on restart.
- The dashboard settings page can read and change the body-fetch budget; administrative writes still require `dashboard.admin_password`.

### Follow-up (v3.12.0)

- Provide a set of APIs and a dashboard page for the runtime no-proxy list: list entries, add/remove, bulk import, and show source and proxy state, so runtime changes need no manual file edits or restarts.

## v3.11.1 — 2026-12-03 (config self-check, Firecrawl/You.com, and LlamaParse)

> This release adds CLI `validate` / `doctor` configuration self-checks, Firecrawl and You.com as search sources, and LlamaParse CE as a second cloud PDF parser. It also hardens MCP result trust boundaries and fetch metadata, and merges research notes on cleanfetch local HTML, Firecrawl Local, medical MCP, nogon design, and SQLite driver evaluation. Existing configurations and startup modes remain compatible; no migration is required.

### Added

- **CLI configuration self-check `validate` / `doctor`**: `websearch-mcp-cli validate` performs offline checks; `doctor` adds proxy, Everything, and local service-port probes. Both support `--json` and `--timeout`; `doctor` also supports `--offline`. Checks cover config-file readability and YAML parsing, unknown keys, `mode` spelling, port and listen address, credentials and fallback sources for the active mode, proxy endpoint, web/academic sources, apipool sources and weights, dashboard networks/password/external UI, writability of cache/history/dashboard/LlamaParse ledger paths, PDF OCR order, the PDFium library, and the local service port. Exit codes: `0` = no errors (warnings allowed), `1` = errors. A config load failure is emitted as a `config.load` error; the command still prints the report and exits, so a broken YAML or missing file never prevents it from running. Output never contains credential values. See [docs/configuration.en.md](docs/configuration.en.md#config-self-check-validate-and-doctor).
- **LlamaParse CE as a second cloud PDF parser**: new `pkg/fetch/pdfocr` provider abstraction and monthly credits ledger, plus a `pkg/fetch/llamaparse` v2 client. `pdf_parser.ocr_providers` controls the `mineru → llamaparse` attempt order (the default, with only configured providers participating); exhausted providers are skipped before the request. 429 cools down for 60 seconds, 5xx/polling network errors/job timeouts for 30 seconds, and 401 disables the client. LlamaParse covers local scans and remote PDFs, supports upload / `source_url`, page ranges, 48-hour result caching, 512 MB / 10,000-page job limits, and separates upload timeouts, 413, 402/quota, and server-side processing timeouts. Config keys are `pdf_parser.llamaparse.{token,tier,version,monthly_credits,reserve_credits,state_path,remote_pdf,disable_cache,timeout_sec,max_wait_sec}`; environment variables are `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN`. It is disabled by default and does not participate without a token. `monthly_credits` defaults to 10,000 (free tier); `0` or a negative value explicitly means unlimited (and can incur overage charges). Whole-document local precise archival remains MinerU's job; LlamaParse returns Markdown only. In golden cases, CE scored 25/25 on both Chinese digital and scanned pages and produced the best structure on an English two-column paper; `fast` is unsuitable for scans. See [docs/pdf-parser-providers.md](docs/pdf-parser-providers.md).
- **Firecrawl Search (keyless available)**: new `firecrawl` search mode and provider adapter using the Firecrawl v2 Search API, with `web` / `news` sources, time ranges, and key pools. With no key it uses the keyless tier (1,000 credits per month per egress IP); `FIRECRAWL_API_KEY` switches to Bearer auth. HTTP 402 is treated as quota exhaustion and rotates to the next key. Directly reachable from China. Config keys: `firecrawl.{enabled,api_key,sk_list,num_results,include_news}`.
- **You.com Search (free MCP tier / REST key tier)**: new `youcom` search mode. With `YDC_API_KEY` (or `YOU_API_KEY`) it uses the `ydc-index.io` REST API, returning highlights and `page_age`; without a key it calls the `you-search` tool on `api.you.com/mcp/free`. Direct access from China usually times out, so `youcom.proxy_required` (default true) fails fast when no proxy is available; international egress can set it to false. Config keys: `youcom.{enabled,api_key,sk_list,num_results,proxy_required}`.
- **MCP untrusted-content boundary**: every tool result registered through `addTool` now gets a security-notice prefix, treating external web, paper, and PDF text as data; ANSI CSI/OSC, control characters, format characters, and surrogates are stripped, while valid JSON results stay JSON. `/mcp` now validates `Origin`: native clients without an `Origin` header are unchanged, same-origin and loopback development origins are allowed, and cross-site browser requests return 403.
- **Read-only tool annotations**: `smartsearch`, `academicsearch`, `cleanfetch`, `pdf_parser`, `file_search`, and `search_history` declare read-only, non-destructive annotations; `file_search` / `search_history` are also marked idempotent, helping clients distinguish read operations.
- **Fetch source metadata**: `result_ref` from `cleanfetch` / `fetch_top_n` now includes `total_chars`, `truncated`, and `content_type`, plus `source_url` (final URL after redirects), `status_code` (error statuses only), `fetched_at` (RFC3339 UTC), and `parse_engine` (PDF backend) when known. Total characters are counted lazily on first read for older files. When the final URL differs from the requested URL, the body gains a one-line notice. Empty optional fields are omitted to keep token cost down.
- **`fetch_top_n` reuses site-specific fetches**: GitHub, StackExchange, Wikipedia, and arXiv now share the same specialist APIs as `cleanfetch`, instead of using only the generic webfetch path; if a specialist API fails, the original fetch chain still applies.
- **Documentation and research**: new notes on the cleanfetch local-HTML golden case, Firecrawl Local fetch-layer optimizations, free hosted medical/nursing MCP servers, five nogon design proposals plus a SQLite driver replacement evaluation, PDF OCR provider quality comparisons, and the 2026-12-02 code review; API, search, configuration, architecture, result-delivery, installation, and README docs were updated in both languages.

### Changed

- `firecrawl` and `youcom` join `apipool` and `hybrid` with weights 800 and 500. Their keyless tiers do not auto-join `hybrid`; enable them explicitly with `enabled: true` or by adding them to `apipool.engines`, so upstreams with poor China access cannot slow default searches.
- The search cache namespace includes `firecrawl` / `youcom` configuration; changing either source's switch, keys, or proxy settings invalidates old cache entries.
- `go-webfetch` is upgraded to `v0.3.1`; fetch results now carry the final URL and PDF parse backend.
- `result_ref` responses gain metadata fields, slightly increasing long-read output; pagination offsets and `total_chars` are both counted in Unicode code points.
- CLI `help` / `init` / error messages are now rendered in the configured language, and the usage text documents `validate` / `doctor`.
- Removed the stale `.qwen/` configuration and deployment-environment details; the dashboard settings page now exposes OCR provider order, LlamaParse tier/monthly credits/timeouts, and LlamaCloud credentials.

### Fixed

- After redirects, `cleanfetch` now marks the final URL and `result_ref` records `source_url`, so agents do not mistake the pre-redirect link for the body source.
- `result_ref` now backfills `total_chars` and `truncated` for existing on-disk files, so long-text paging no longer relies on `eof` alone.
- `fetch_top_n` matches `cleanfetch`'s specialist handling, so StackExchange / Wikipedia / arXiv no longer produce different body quality depending on the entry point.
- MCP tool results now strip invisible control characters and carry a security notice, reducing prompt-injection, terminal-escape, and hidden-text risk; cross-site browser requests can no longer call `/mcp` directly.

### Upgrade notes

- Existing deployments need no migration; `firecrawl` / `youcom` are optional new modes and do not auto-join `hybrid`.
- You.com's free tier requires a usable proxy by default; to route API providers through that proxy, also enable `proxy.api_providers: true` (default false forces direct connections).
- LlamaParse requires an explicit `pdf_parser.llamaparse.token`; `monthly_credits` defaults to 10,000, and `0` or a negative value means unlimited with possible overage charges. After purchasing credits, stop the service and delete the ledger at `state_path` to resume this month immediately.
- MCP clients will see the security notice before tool results; browser-based MCP clients need a same-origin or loopback development origin, while native clients without `Origin` are unaffected.
- `websearch-mcp-cli validate` exits 1 when errors are found, suitable for startup scripts and CI; `doctor` probes the proxy and local service port, and network-restricted environments can use `--offline`.

## v3.11.0 — 2026-11-27 (React control center, search budget, and mixed-search calibration)

> Credits: the dashboard backend and React console come from PRs [#35](https://github.com/daidaiJ/websearch-mcpserver/pull/35) and [#36](https://github.com/daidaiJ/websearch-mcpserver/pull/36) by [@MattLYT](https://github.com/MattLYT); concurrent mixed-source search, all-failure handling, and academic cache fixes come from PR [#37](https://github.com/daidaiJ/websearch-mcpserver/pull/37). Merge commits preserve the original authorship; the maintainer side added the external UI, `no_ui` build, quota hot-path optimization, partial-academic cache semantics, security boundaries, and documentation.

### Added

- **React control center (six pages)**: overview, traces, sources, tools and capabilities, diagnostics lab, and settings. Traces combine status, tool, source, error kind, application, project, and cache filters, expand a request-level source chain, and export CSV; sources show health, the last 20 results, failure breakdown, success rate, mean/P95 latency, API quota, and real routing cooldowns; settings use a draft with server-side diff preview, back up YAML before writing, and verify runtime values after restart. The backend also adds credential key pools, a quota ledger, runtime maintenance, and quota-aware diagnostics. (PR #35 / #36, @MattLYT)
- **Concurrent mixed-source search**: when `sources` contains both web and academic, the two run concurrently; one side failing still returns the other side's results plus the failure reason, and only a query with no usable results on either side fails. (PR #37, @MattLYT)
- **Documentation images**: the four README diagrams now use the light theme matching the latest control center; dashboard screenshots show the React UI, with `docs/images/src/render_dashboard.py` added for regeneration.
- **Dashboard frontend can be disabled or stripped**: `dashboard.ui.enabled: false` keeps `/__admin/api/` and mounts no page or static assets; `go build -tags no_ui` removes the embedded frontend assets while `ui.dir` can still serve an external UI. Default builds and configurations are unchanged.
- **External dashboard frontend**: `dashboard.ui.dir` can point at a static directory containing `index.html` to replace the embedded React console. The external page calls the same-origin `/__admin/api/`; JSON responses now carry the `X-WebSearch-Dashboard-API: 1` version header, and static serving rejects path traversal, dotfiles, and symlinks escaping the directory. See [docs/dashboard-api.en.md](docs/dashboard-api.en.md).
- **Admission control and a thin-VM preset**: new `limits` (defaults: 4 concurrent `tools/call`, 12 concurrent outbound requests, 2 s queue budget). The gate is a buffered channel; calls over budget return "server busy" instead of piling goroutines, sockets and page buffers into the process. Async fan-outs (engine calls, `fetch_top_n`, batch `cleanfetch`) share the outbound gate. New `config.slim.yaml` for 2C2G / 2C4G hosts and `websearch_admission_*` metrics; measurements are in the "Thin VM Deployment" section of `docs/installation.md`.
- **Memory policy `memory`**: `off` (default, stock Go) / `balanced` (GOGC=75, reclaim after 60 s idle) / `aggressive` (GOGC=40, `debug.FreeOSMemory` after 10 s idle when heap >4 MB), plus optional `limit_mb` soft limit. After fetching a 95 KB page: `off` stayed at 43.9 MB while `aggressive` fell to 37.7 MB within 20–35 s. New `websearch_memory_policy` and `websearch_memory_free_os_total` metrics.
- **mcphub as an apipool backup source**: `apipool.mcphub_fallback: true` appends the `mcp_hub` hosted-MCP cascade after configured providers and before `baidu_web`, adding keyless anonymous capacity; `mcphub` in `apipool.engines` places it explicitly. `apipool.mcphub_dedupe` (default true) skips hosted servers already covered by an apipool provider (anysearch / exa), so the same egress IP is not counted twice.

- **smartsearch domain filters**: new `include_domains` / `exclude_domains` (up to 20 entries each) match each result URL's host including subdomains, accept bare hosts, `*.` prefixes and full URLs, and let exclusions win. Filtering runs before hybrid per-engine truncation and `fetch_top_n` fetching, so excluded URLs do not consume fetch budget. The cache key includes the normalized lists, distinct filter conditions never share entries, and an academic-only request that passes the filters returns an error.
- **Search quality tuning benchmark**: `bench/tuning` is inspired by the open-source `fangchenghao/dsh-web-search` benchmark and reuses its MIT-licensed replay corpus (20 bilingual queries + real snapshots from five engines). The new `searchbench` offline sweep reports P@8 / R@8 / MRR@8, paired-bootstrap 95% CIs and per-query W/L/T for RRF K, lexical alignment, consensus/authority/recency/domain-quality/rare-term scales, threshold, MMR and engine weights. On this corpus the defaults stay stable; the only significant effect is that disabling authority boost clearly hurts (ΔMRR -0.1775, 95% CI [-0.3417, -0.0258]). Methodology, commands and the design for tuning on your own history are in `docs/search-quality.en.md`. The pipeline gained an internal `enhance.Options` entry point; production defaults are unchanged.
- **Session-aware provenance compression**: the first call keeps the full `retrieved_at` / `usage_note`, later fresh results in the same MCP session omit the repeated header, and cache hits show only `cache_age_seconds`; sessionless calls emit a compact timestamp. This stops multi-call sessions from paying the same context cost on every response.
- **Content quality gate and fetch fallback**: `pkg/fetch` now profiles markdown bodies for human-verification pages and navigation/link shells. When remote, local webfetch or Jina returns a low-quality body, `cleanfetch` continues down the fallback chain; `fetch_top_n` keeps the original snippet and adds a hint instead of overwriting it with an empty shell. Batch fetching deduplicates by normalized URL.
- **Real engine parsing snapshots**: Bing gained a real SERP snapshot captured on 2026-11-19; DDG gained a real result-page snapshot from the same day covering selectors, `uddg` redirect decoding and snippet extraction. The synthetic fixture remains for the intermittent HTTP 202 verification page, with recapture steps in `pkg/search/engine/ddg/testdata/README.md`.
- **`/metrics` business counters now aggregate in process**: tool/provider requests, successes/failures, cache hits and latency buckets come from in-process counters, and scrapes no longer read back SQLite. Business counters remain available with the dashboard disabled; `websearch_telemetry_enabled` only reports whether persistent telemetry is enabled.
- **Keyless Sogou and Mojeek web engines (disabled by default)**: Sogou (`sogou.enabled`) parses `div.rb` / `div.vrwrap`, prefers `data-url` over `/link?url=` wrappers, and surfaces `antispider`/verification pages as that engine's anti-bot failure; Mojeek (`mojeek.enabled`) parses the independent English index and solves altcha PoW challenges in-process (PBKDF2/SHA-256 prefix collision) with a cached `chllg`, invalidated when it expires or a challenge recurs so the next request solves it again. Both join the `engine` / `hybrid` / `mcphub` pools, the dashboard source catalog and the capabilities resource; default limits are 2/s·30/min and 1/s·20/min respectively.
- **Rank-aware search response budget**: when `max_chars` / `depth=deep` or `inline_max_chars` is exceeded, bodies are allocated in result order — leading results keep their full text, tail entries keep title/URL/excerpt plus a "body omitted" marker. The complete render is still written to `fetchdata/search-*.md` with a `result_ref`; if the fixed skeleton alone exceeds the limit, the response falls back to the whole-response preview.
- **cleanfetch site-specific expansion**: StackExchange question pages use API v2.3 (Markdown bodies, accepted answer first, at most 5 answers / 30 comments), Wikipedia `/wiki/` articles use the MediaWiki extract API, and arXiv `/abs/` and `/html/` pages use the export API (title/authors/abstract/categories/DOI). A specialist API failure falls back to the webfetch → Jina Reader chain; `/pdf/` stays on the PDF branch.
- **Data/statistics intent for authority scoring (configurable)**: queries carrying GDP, population, census, statistics, indicators or dataset signals give official primary sources such as `.gov`, `.gov.cn`, the World Bank, the IMF and the OECD an extra authority boost; other queries are unaffected. `smartsearch.primary_source_boost` defaults to true; set it to false to disable this branch.

### Changed

- **Dashboard frontend moved to React**: source lives in `frontend/`, the build writes `pkg/dashboard/web/dist/`, and `go:embed` puts it into the binary. Node/npm are needed only when editing the UI; runtime and releases remain a single offline binary with no CDN. The previous zero-dependency native-JS console is removed.
- **Fresh installs enable the control center**: the first `start` / `install` generates an enabled `dashboard.yaml` with a random local admin password; existing configurations are neither migrated nor changed. Set `dashboard.enabled: false` for zero backend cost, or `dashboard.ui.enabled: false` to keep only the API.
- **Dashboard settings split into five subpages**: routing, credentials and key pools, quota ledger, local storage, and service/appearance. Every edit enters one draft, is previewed as a server-side diff, and is written after admin-password verification; restarts verify that disk and runtime values agree.
- **Partial academic successes now use a short cache**: the key moves to `partial=v2`; partial results carry per-engine failure metadata and a 10-minute TTL. The next identical query retries only the failed engines and merges fresh hits, instead of skipping the cache and rerunning all nine engines whenever one fails.
- **Quota enforcement leaves the search hot path when disabled**: providers outside `enforce_providers` no longer read/write a SQLite reservation before every search, and stale official snapshots refresh in the background. Search admission reads an in-memory snapshot. See Performance below.
- **Web UI copy no longer enters the backend i18n bundle**: `web.*` is read on demand by the dashboard frontend through `RawMessages`, so the backend no longer parses two ~84KB frontend catalogs on its first log/MCP translation (microbenchmark: bundle load 7.1ms/4.07MB → 4.2ms/2.37MB).
- **Body-budget semantics**: `max_chars` now allocates by result rank with a 200-character floor per entry instead of splitting evenly; over-limit `inline_max_chars` responses keep leading bodies inline instead of dropping every body for a preview. No configuration change.

- **In-process concurrency is bounded by default**: without an explicit `limits` block the server now admits 4 / 12 / 2000 ms. Set `limits.max_inflight: -1` and `limits.max_outbound: -1` to restore the old unbounded behavior.
- **`max_retries` default 3 → 1**: upstream webfetch already retries 429/502/503 and transport errors. The old default turned this into four attempts with a worst-case wait around 11.5 seconds; sample configs and docs now state the actual semantics.
- **HEAD precheck reuses the connection pool**: the direct path now caches the HEAD client and keeps connections alive instead of opening TCP/TLS per URL; the proxy path still pins the target IP per request to preserve SSRF protection.

### Fixed

- **Mixed-search all-failure detection and concurrency**: web and academic now run concurrently, so one side failing no longer discards the other side's results. Partially successful batches are recorded as successful while keeping the failure text in the event. Academic keyword queries with zero hits return a successful empty result; exact DOI / arXiv misses still fail. (PR #37, @MattLYT)
- **Partial academic results no longer rerun the full search**: a partial cache hit retries only the failed engines, merges recovered hits with cached ones by DOI/URL/title, and keeps the short TTL plus per-engine errors while any engine still fails.
- **Quota adjustment rejects non-finite values**: `quotas/adjust` accepts only finite values from 0 to 1e12, preventing NaN/Inf/huge floats from overflowing `int64` or corrupting the ledger.
- **Admin writes now share a cross-origin check**: `authorizeWrite` checks same-origin before password verification, giving settings, secrets, restart, and quota actions the same CSRF boundary as local maintenance endpoints.
- **Telemetry cleanup runs when the dashboard is off but quota enforcement is on**: the cleanup loop no longer depends on `dashboard.enabled`, so quota-only deployments cannot grow SQLite details without bound.
- **README image legibility**: the four diagrams raise body text from 15px to 19px, strengthen headings and container borders, and give the architecture more height to avoid clipping. Dashboard screenshots keep 2x resolution and JPEG quality 95 instead of being downscaled twice.
- **cleanfetch keeps code blocks and table headers**: bumped `go-webfetch` (`v0.3.0`). `<pre>` blocks are extracted before cleaning and restored after body extraction, so multi-class containers such as `code-toolbar` and `has-sidebar` no longer take code down with them. Single-code toolbar containers collapse into placeholder paragraphs, so readability no longer drops blocks that sit in low-scoring sibling divs (Google Developers is one example). Tables without `<th>` promote their first row to a header, the body gains an H1 plus byline/published time, and H1s clean up site suffixes or meta-description tails in titles; `cleanfetch` skips its own title prefix when the body already starts with an H1. The offline regression now covers 28 full-page mock samples (GitHub, Microsoft, GitLab, Dev.to, Hashnode, freeCodeCamp, Go, Rust, Kubernetes, web.dev, MDN, JetBrains, SegmentFault and others); `TestGoldenPages` validates code blocks, titles and table headers through the full-page pipeline. Live checks on AWS, Google Developers, Docusaurus (59/59), VitePress, React, MDN, Rust Book, go.dev, Kubernetes, Juejin, Colobu, Cnblogs and Tencent Cloud showed zero lost code blocks. Aliyun's developer community still returns only its static shell because the article body is rendered by JavaScript.
- **AnySearch 402 quota and credential redaction**: HTTP 402 is now classified as quota exhaustion (`KeyErrorQuota`, 30-minute key cooldown; apipool rotates to the next key; the anonymous tier returns an actionable message) instead of retrying the exhausted key. AnySearch envelope errors keep only code/request_id and no longer forward the upstream message. mcphub error text and telemetry summaries redact `as_sk_`, `api_key=`, `password=`, and `username=` forms so credentials in a 402 body cannot reach logs or the dashboard.
- `cleanfetch` continues through its existing fallback chain when a remote response contains only a title or skip-navigation link. Short valid bodies remain accepted; no new parameters or configuration are required. (from PR [#33](https://github.com/daidaiJ/websearch-mcpserver/pull/33) by [@MattLYT](https://github.com/MattLYT))
- **Windows system proxy detection now loads its DLL securely**: `wininet.dll` is listed in neither KnownDLLs nor Go's `sysdll` allowlist, so `syscall.NewLazyDLL` resolved it through the default search order and a same-named DLL dropped next to the executable could hijack it (a planted copy was loaded in testing). It now goes through `windows.NewLazySystemDLL` (`LOAD_LIBRARY_SEARCH_SYSTEM32`) and loads from System32 only. `golang.org/x/sys` was already in the dependency graph, so the binary size is unchanged.
- **Anti-bot responses are no longer disguised as parse errors or empty results**: Baidu `antiFlag=1` now returns a blocking error carrying `message`, and redirects to wappass/seccaptcha or HTML bodies are classified as anti-bot blocks before JSON decoding; Google Scholar following a 302 to `/sgsync` now reports an explicit JS-challenge error instead of zero results; the integration-test gate classifies `invalid character '<'` and other HTML parse failures as blocked scenarios, and GitHub anonymous-quota HTTP 403 as rate_limited.

## v3.10.7 — 2026-11-14 (local PDF hardening + optional PDFium backend, search quality loop, CI/distribution)

> Credits: the PDF changes in this batch come from PRs [#30](https://github.com/daidaiJ/websearch-mcpserver/pull/30) and [#31](https://github.com/daidaiJ/websearch-mcpserver/pull/31) by [@MattLYT](https://github.com/MattLYT) (Matt.Li); his commits keep their original authorship, and later commits are absorb adaptations only.

### Added

- **Experimental optional PDFium dynamic-library text backend**: `pdf_parser.pdfium` auto-detects `pdfium.dll` (Windows), `libpdfium.so` (Linux) or `libpdfium.dylib` (macOS) in the executable, config directory and their `third_party/pdfium/<arch>/` subdirectories when `enabled` is omitted, and loads it lazily only when present. Platform archives fetch the pinned `chromium/8152` build via `third_party/pdfium/fetch.sh` and ship the matching architecture in the zip/tar.gz; the GHCR image (`/app/third_party/pdfium/linux-{x64,arm64}/`), MCP Registry `.mcpb` bundles (`server/third_party/pdfium/<arch>/`) and npm platform packages (`bin/third_party/pdfium/<arch>/`) carry the same pinned build. `mode: fallback` (default) tries PDFium once after ledongthuc fails before the guard/MinerU chain; `mode: primary` makes PDFium the default local backend. The main program stays pure Go / CGO-free / MIT and falls back automatically when the library is missing or unloadable; calls are serialized in-process and C-level crashes cannot be recovered by Go (worker isolation is recommended for production). Selection data and 34 pathological cases: `docs/pdf-parser.md`; the Linux `libpdfium.so` path has been smoke-tested under WSL (Ubuntu 22.04)
- **Local PDF precise archival with resumable MinerU parsing** (PR #31, @MattLYT): with a MinerU Token configured, local `pdf_parser` calls default to the whole document and continue in budget-sized batches; Markdown, images, original ZIPs and page records are stored in a sibling `.mineru/` package. Supports resume after restart, overlapping-page dedup, replacing generated files only after a successful new parse, and keeping extra user files; an unwritable target is rejected before upload, and `output_dir` can point elsewhere. Remote PDFs and Token-less local text extraction keep their existing routes
- **MCP `initialize` now carries tool-choice instructions**: the server returns a bilingual `ServerOptions.Instructions` block covering smartsearch (discovery), cleanfetch (bodies), academicsearch (papers), file_search (local names) and search_history (past queries), plus default parameter values and their scope. An explicit caller-provided `Instructions` value is respected. The field was previously empty, so clients could not fold tool roles into the system prompt
- **Offline ranking benchmark `bench/quality`**: 20 fixed English/Chinese fixtures (2 expected domains plus 4 distractors each, replayed at two different engine ranks), reporting per-case P@8 / R@8 / MRR@8 and aggregate means. Per-case hit and first-relevant-rank assertions plus aggregate floors catch weight or threshold regressions. No network dependency; runs with `go test ./...`
- **Stable error codes in `pkg/errcode`**: `timeout` / `rate_limit` / `challenge` / `blocked` / `access_denied` / `parse` / `no_result` / `network` / `off_topic`, readable through `errors.As`, with `Message` replacing display text while preserving the original error chain
- **smartsearch gains batch, depth, source and context-budget parameters**: `queries` accepts up to 5 entries (mutually exclusive with `query`; each runs independently and results are returned in per-query sections, so one failure does not hide the others, and the batch records a single tool event); `depth` supports `fast` / `balanced` / `deep` (deep fetches the top 3 bodies and enables a 24,000-character budget by default; an explicit `fetch_top_n` / `max_chars` wins); `sources` supports `web` / `academic` (both may be requested; academic reuses the existing academic cache and per-engine errors); `max_chars` is a shared body-character budget split evenly across results, truncating with a hint to read the full text via cleanfetch
- **cleanfetch `result_ref` no longer duplicates the body**: the same paginated JSON used to be written to both the text content and `structuredContent`, transferring large pages twice; it now keeps only the text JSON, and clients read from `content`
- **README transport diagram and npm publishing docs**: the English/Chinese READMEs now compare the stdio and HTTP daemon transports; `docs/npm` records the first Trusted Publishing validation and the batch configuration method

### Changed

- **Local PDFs with a Token take the precise archive path and skip text-first extraction**: disabling `mineru_ocr` does not block precise upload. Omitting `pages` now targets the whole local document instead of truncating at `max_pages` (default 20); that cap still applies to remote PDFs and Token-less text extraction. `pdf_parser` gains `output_dir`
- **`/metrics` gains in-process metrics**: always reports in-flight HTTP requests, process uptime, goroutine count, heap-allocated bytes and `websearch_telemetry_enabled`; tool/provider aggregates are appended when the dashboard is enabled. With the dashboard disabled the endpoint now returns 200 and omits only the telemetry series instead of returning 503, so monitoring does not go blind
- **Provider key pools use the named `mode.ProviderPools` struct**: `BuildApipoolMode` / `BuildHybridMode` replace 8–9 positional `*KeyPool` parameters with per-provider fields, so adding a provider cannot silently bind the wrong pool through argument drift
- **`core.ShowMeta` uses atomic access**: the package-level bool became `atomic.Bool` with `SetShowMeta` / `ShowMetaEnabled`, removing a data race on the global configuration value
- **Explicit scope for `depth` / `max_chars` / `fetch_top_n`**: all three shape web-section bodies only. An academic-only request (`sources: ["academic"]`) that passes any of them explicitly now returns an error instead of silently ignoring the parameter. In a mixed request the academic section follows its own defaults; tool descriptions and server instructions document the boundary
- **Docs and parser contracts**: clarified the TLS-fingerprint scope and the Go module embedding boundary; added Bing / DDG HTML parser contract fixtures; synced the search-quality-loop developer pointers

### Fixed

- **Local PDF parsing now recovers, times out, and caps heap growth; malformed files escalate to MinerU**: `ledongthuc/pdf` can still panic or hang on inline images, missing operands, or cyclic page trees. The guard runs the library in a goroutine, recovers panics, defaults to a 30s deadline, and aborts after 64 MiB of heap growth. With a token the file is retried through MinerU precise archival (`ParseLocalArchive`); without one the caller gets a `parse` error. Scanned PDFs with no text still take the existing OCR path. Tests cover stub panic/hang plus synthetic fixtures from the upstream issues/PRs (BI/EI, empty TJ, negative startxref, huge `/Size`, cyclic `/Kids`, and similar)
- **Unbounded memory growth in PDF text extraction** (PR #30, @MattLYT): bump `ledongthuc/pdf` to include the upstream EOF-exit and cross-content-stream fixes. When a content stream ended inside an open array, or a legal array spanned content streams, the old parser kept appending EOF until the process ran out of memory. Regression tests cover `Fetch` and `FetchPDFWithPages`, with a 64 MiB heap-growth budget and a 5s timeout in a child process
- **Initialization failures no longer panic out of the CLI / daemon**: `ServerOption` now returns an error and `Init` propagates it, so search-engine, cache-namespace and cache construction failures surface through `Run` / `cmd/cli` as the usual "failed to start server" message instead of a stack trace; the embedded `Handler` path still panics at the boundary as documented. Three new bilingual `tool.init.*` strings
- **Failure classification no longer depends on localized text**: `core.ClassifyFailure`, `telemetry.ClassifyErrorKind` and `mcp.isAntiBotFailure` matched English/Chinese keywords, so changing language or wording shifted the result. They now read the stable `pkg/errcode` code first (`antirobot`'s local-limit sentinel, `provider.KeyError`, and webfetch's WAF/timeout/empty-shell classes all attach one), and fall back to keywords for upstream errors that do not carry a code yet
- **Baidu API fallback keeps both causes when both engines fail**: `adapter/baidu_fallback.go` returned the fallback result directly after a primary failure, so a fallback failure surfaced only its own error. `errcode.Message` now combines both reasons while `errors.Is` still reaches either original error
- **`ContextEngine` for googlenews / wikipedia**: neither engine accepted a request context, so requests kept running after the orchestrator's soft timeout. `SearchContext` now uses `NewRequestWithContext` to abort promptly, and `Search` delegates to it
- **Hosted MCP upstreams now receive the agent's real User-Agent**: `mcphub` calls to Parallel / AnySearch / Exa / Firecrawl previously sent a fixed built-in Chrome UA and never forwarded the inbound MCP client's UA. They now forward the `User-Agent` of the inbound `tools/call` request (the agent host identity); stdio, background work, and invalid or overlong values fall back to the built-in desktop UA, so upstreams no longer see a uniform browser disguise
- **CI build cache no longer frozen (`-fuzz` recompiles)**: the `setup-go` built-in cache keeps its exact key after a hit and never writes back, so `~/.cache/go-build` stayed frozen at its first build. The coverage-instrumented binaries required by `-fuzz` were therefore recompiled from scratch every run (~70s, about two thirds of that step's 105s). `ci.yml` disables the built-in cache and restores both caches explicitly: the module cache reuses the `go-module-cache.yml` path and key (restore-only), and the build cache now uses a rolling key `go-build-<os>-<hash(go.sum)>-<run_number>` with a restore-key prefix, saved on master only and restored read-only on PRs
- **Docker cache backend moved to the registry**: `type=gha` never hit in this repository — the workflow is tag-triggered only, and gha caches are ref-scoped so tags cannot see each other (master builds no images). Three consecutive tags imported three different cache manifests with zero `CACHED` lines, while 69 buildkit entries still consumed about 2.4GB of the cache quota. Now `type=registry` against `ghcr.io/<repo>:buildcache`, shared across tags and outside the Actions cache quota
- **Docs-only pushes skip the full build**: `ci.yml` gained a shared `paths-ignore` (a YAML anchor) on both triggers, built from broad globs rather than a per-file list — `**.md` / `**.MD`, `docs/**`, `skills/**`, plus `*.png` / `*.svg` / `*.jpg` / `*.jpeg` / `*.gif` / `*.webp` / `*.txt` at the repository root — so new docs directories or root-level images do not require editing the list. A run is skipped only when every changed path matches, so mixed commits still trigger. Images are ignored at the root only (`*` does not cross directories): `cmd/assets/*.ico` and `pkg/dashboard/web/logo-*.png` are `go:embed` compiler inputs, and `**/*.png` would let an icon change skip rebuilding the binary
- **npm OIDC diagnostics mode**: `npm-plugin.yml`'s `workflow_dispatch` gained a `verbose` switch that sets `NPM_CONFIG_LOGLEVEL=verbose` and prints decoded OIDC claims (`sub` / `workflow_ref` / `job_workflow_ref` / `environment` and others, never the token) for checking the npm-side Trusted Publishing binding

### Performance

- **Quota admission hot path**: providers outside `enforce_providers` no longer write a SQLite reservation before every search; stale official snapshots refresh in the background and search reads an in-memory cache. Microbenchmarks: with a stale official snapshot and a 200ms upstream, `AdmitSearch` dropped from 201.3 ms/op to 0.179 ms/op; with enforcement off but historical `search_quota` rows present, it dropped from 174.5 µs/op to 20.3 ns/op.
- **`no_ui` binary size**: removing embedded frontend assets took the v3.11.0 release binary from 29,387,264 bytes to 28,584,960 bytes (-802,304 bytes, about 2.7%); process startup stayed within measurement noise (34.1ms vs 34.7ms).
- **Dashboard i18n first render**: `web.*` no longer enters the backend bundle; first translation load dropped from 7.1ms/4.07MB to 4.2ms/2.37MB.

### Removed

- **Removed dashboard design drafts**: `PRODUCT.md` and `prototypes/` no longer participate in the build or release; the React source and built assets are the only implementation.
- **Removed the `/searxng/search` compatibility endpoint**: it implemented only a JSON subset of SearXNG (reading `q`; no `engines` / `pageno` / non-JSON `format`), duplicating MCP `smartsearch` / `cleanfetch` with no real usage. The `searxng/` package, its route registration and `mcp.GetSearchGroup` (which existed only for it) are gone, along with the `log.searxng.*` strings, the auth comment in the sample config, and every documentation/diagram reference. **Breaking change**: clients that used the endpoint should switch to the MCP endpoint or adapt on their side

## v3.10.6 — 2026-11-07 (npm distribution, install/config guidance, follow-up research)

> Distribution, CI and docs only — **no Go code changes**. Also validates the npm Trusted Publisher with its first OIDC publish. MCP Registry is not published for this release.

### Added: npm / dsh plugin distribution

- **Six npm packages**: `dsh-websearch-mcpserver` (config-only Cordis bundle for DeepSeek Harness), `websearch-mcp-cli` (stdio wrapper for generic MCP clients), and four `os` / `cpu`-scoped platform binary packages. The Go binary ships in platform subpackages; the Node side is a single launcher shim. **No postinstall, no runtime download, no API key** — avoids pnpm 10+ `allowBuilds` gating
- **Symmetric release matrix**: a plain `vX.Y.Z` tag only produces Release binaries + GHCR; once assets are ready, a separate `vX.Y.Z-npm` tag publishes npm (same rhythm as `vX.Y.Z-registry` for the MCP Registry), with no rebuild, no extra Release and no image push. Versions come from the base tag; `publish.sh` verifies each Release `.sha256` and publishes platform packages → cli → bundle
- **Trusted Publishing (OIDC)**: `npm-plugin.yml` is triggered directly by `-npm` tags and manual dispatch, with Node 24 + npm 11 + `id-token: write` + `environment: PANDA`. npm CLI exchanges short-lived credentials on the fly and generates provenance automatically; no long-lived npm token remains in the repo or CI
- **CI guards**: the PR `npm-plugin-check` job runs structural checks, credential scanning and a placeholder-binary dry-run pack. A new OIDC release contract check prevents reverting to `workflow_call` or re-injecting a long-lived token — npm validates the **calling** workflow filename, so reuse via `release.yml` would break the identity

### Docs: install and personalized configuration

- npm install instructions added to both READMEs and both installation guides (`dsh plugin --profile web add ...`, `npm i -g websearch-mcp-cli`, `mcpServers` snippet), plus non-`web` profiles, platform matrix, checksums and trust boundaries
- **"It runs" is not "it works well"**: with no config the binary uses in-memory defaults (`mode: engine`) and misses the zero-key hosted-MCP cascade, provider key pools, academic weighting, fetch fallbacks, proxy handling and result budgets. Two paths are documented: read HUMAN_GUIDE / configuration yourself, or have your agent do it
- **Self-contained agent prompt**: copying it straight from the GitHub page no longer leaves "this project" ambiguous — it states the repository URL, `git clone --depth 1` and three raw doc links, an absolute output path on the user's machine, and asks the agent to report which absolute path belongs in `WEBSEARCH_MCP_CONFIG`
- **Stale claims corrected**: roadmap D8 / T2 status (`ShowMeta` is atomic; `bing` / `ddg` have parser fixtures) and `/metrics` returning 503 without the dashboard (now in-process metrics are always served), plus the README `/metrics` wording

### Follow-up research

- `docs/optimization-roadmap.md` gains "DSH ecosystem follow-ups (2026-11-07)" D1–D8: an offline retrieval quality benchmark (merged with T2), sentinel-based failure model + named error codes, a shared per-request budget with abort propagation, citation IDs / evidence packs, server instructions, narrow vertical/official sources, config layering with hot reload, and live metrics with explicit DI. It also records what **not** to copy (local LLM + browser pool, 10+ tools, full PTC)
- Derived from a survey of the dsh plugin marketplace and open-source search MCPs (`@fffangchenghao/dsh-web-search`, `dsh-free-search`, Wigolo). **None are scheduled**; they overlap the existing Q/T/E series and must be reconciled before any P0 work. The raw draft lives in `docs/plans/` (gitignored), and the roadmap now points at the tracked D-series section instead of a dead link

### Fixed

- **CI deprecation warning**: `checkout` / `setup-node` upgraded to v6 in `npm-plugin.yml`, removing the "Node.js 20 is deprecated" notice on Node 24 runners
- **Publish argument consistency**: stable releases no longer pass `--tag` explicitly (changing dist-tags under OIDC needs a separate permission); provenance is generated by npm under OIDC, and dry-run output now matches the real publish arguments

## v3.10.5 — 2026-11-07 (State-machine atomicity: concurrent cooldown, key classification, soft-timeout side effects)

> PR [#29](https://github.com/daidaiJ/websearch-mcpserver/pull/29). MCP Registry is not published for this release.

### Changed

- **MMR `target_count` default now follows `max_size`**: `smartsearch.mmr.target_count: 0` (the default) used to mean "re-rank every result", even though everything past `max_size` was truncated away right after — a quadratic greedy selection for nothing. The default now caps at `max_size`; when `max_size` is unlimited the old behaviour (re-rank everything) is kept, and an explicit `target_count` is unchanged. MMR greedy selection is prefix-stable (picking the first k equals the first k of a full run), so output is identical and only wasted work disappears
- **One URL normalization semantic everywhere**: the scoring pipeline's cross-engine dedup key (`enhance.normalizeURLKey`) now delegates to `core.NormalizeURL`, matching the main dedup path — it strips `utm_*`/`fbclid`/`gclid`/`ref`/`spm` tracking params and sorts query params. Stricter in one place: cross-scheme / `www.` variants are no longer merged (consistent with the `core` key)

### Fixed

- **Atomic concurrent state transitions (P0)**: session rotation, cooldown escalation and success cleanup each did "read, decide, write back" across lock boundaries, which races under concurrent searches. Rotation (count + decision + `client`/UA rewrite) now happens entirely under the lock, and each request takes a session snapshot from the same critical section; cooldown duration is computed by the pure function `antirobot.NextCooldownDuration` with read and write under one lock; the success path snapshots a state generation and only clears state when no concurrent request entered cooldown or recorded a failure during this call. Affects `ddg` / `baidu` / `bing` / `google` / `so360` / `arxiv`
- **A transport blip no longer freezes an API key for 30 minutes (P0)**: `KeyError` used to mean both "the key is bad" and "this call failed", so `apipool` marked the key invalid for 30 minutes on any hit — one network hiccup disabled a single-key provider for half an hour. `KeyError` now carries an explicit kind (`auth` / `rate_limit` / `transport` / `content`) and `apipool` looks up the policy: auth cools the key, rate limit cools it briefly (5 minutes), transport and content failures cool nothing and cascade to the next provider immediately
- **No known-invalid key is dispatched when every key is cooling**: `KeyPool.Next()` now returns an empty string when all keys are cooling, with a new `NextUsable()` reporting whether a key was obtained; the eight providers and mcphub report a clear error instead of spending a request that the upstream will reject
- **`MarkLastInvalid` removed**: it marked the pool's most recently returned key rather than the one this request actually used, so under concurrency it could freeze a healthy key and leave a bad one in rotation (its own comment admitted it was not concurrency-safe). The fallback path now dispatches on the `KeyError` kind
- **A soft-timed-out call no longer mutates state (P1)**: after the orchestrator gave up waiting on a slow engine, the engine's goroutine kept advancing cooldowns and session state, so metrics recorded a timeout failure while the upstream recorded a success. New optional interface `antirobot.ContextEngine` (implemented by `ddg`/`baidu`/`bing`/`google`/`so360`/`arxiv`/`github`): cancelling the context aborts the in-flight request, and an abandoned call no longer advances cooldown, session rotation or backoff; the pre-request backoff wait is cancellable too
- **A repeated `stop` no longer re-triggers shutdown (P1)**: `refcount` now does its check-and-update under a lock with saturation, so only a real `1 → 0` transition signals shutdown — previously another `-1` at zero (script retry, duplicate client stop) re-sent the signal every time
- **`academicsearch` pagination no longer silently degrades (P1)**: the cache key omitted `page`, so `page≥2` hit the page-1 record within the TTL and returned page-1 results. The page number now participates in the key
- **Silent discard of generation-stale cache writes is now reported**: when `Clear()` races an in-flight write, the old-generation write is discarded by design but used to return `nil`; it now returns the `cache.ErrStaleGeneration` sentinel, `mcp` treats it as the expected race, and other write errors are logged
- **mcphub empty results now cool down like any other failure**: a backend returning 200 with zero results (or an empty fetched body) entered the failure list without triggering cooldown — asymmetric, and repeated retries burn upstream quota. Now detected via the `mcphub.ErrEmptyResults` sentinel and cooled down (no error-text keyword matching)
- **Local rate limiting is attributable again**: `baidu` / `bing` / `google` / `github` / `googlenews` / `wikipedia` / `so360` returned "empty results + nil error" when the local limiter refused a request, so the orchestrator recorded it as "succeeded but empty" — the failure list stayed empty, the aggregate error became "no engine returned valid results", and rate limiting was invisible in the dashboard's failure breakdown. They now return the `antirobot.ErrLocalRateLimit` sentinel and the failure list correctly reports `kind=rate_limit`
- **Scoring pipeline hot spot: regex-free tokenizer**: `tokenize` was the CPU and allocation hot spot of the scoring pipeline (regex `FindAllString` match-state overhead); it now uses a hand-written byte scan with byte-for-byte equivalent semantics (equivalence tests use the old regex implementation as the oracle across mixed CJK/Latin, long CJK runs, emoji and ASCII boundaries)
- **Independent-review follow-ups (before merge)**: `baidu` / `bing` / `google` / `so360` / `arxiv` / `github` now implement `SearchContext` (a cancelled ctx no longer advances backoff / cooldown / session); `KeyPool.MarkInvalidFor` keeps the later deadline so a concurrent short cooldown cannot cut an auth cool-down short; DDG local limiting goes through `LocalLimitSkipped`; omitted `academicsearch` page shares the page=1 cache key; TinyFish / Keenable 429/403 are classified via `keyErrorKindByStatus`; `NewKeyError` coerces a zero Kind to transport

## v3.10.4 — 2026-11-05 (Platform archives, log-level and concurrent-failure observability, SQLite pool caps)

### Added

- **One release archive per platform (skills included)**: alongside the bare binaries the Release now ships four archives — `.zip` on Windows, `.tar.gz` on Linux/macOS — containing both `websearch-mcpserver` and `websearch-mcp-cli`, `config.example.yaml` / `dashboard.example.yaml`, LICENSE, both READMEs and `skills/` (`websearch-mcp` + `everything-http-server`). Each archive carries its own `.sha256`, and the bare binaries stay published for single-file downloads. Packing uses gzip -9 / zip -9 on the plain Go build output (no UPX or other packers): measured on the server binary, gzip -9 takes 26.8 MiB down to 10.6 MiB (−61%)
- **Configurable SQLite pool caps**: new `cache.max_open_conns` (default 2, was 4), `search_history.max_open_conns` (default 1, was 2) and `dashboard.max_open_conns` (default 1, unchanged). Zero/negative values fall back to each package default; the hard ceiling is 32. Every connection keeps its own page cache (SQLite default 2 MB), so lowering the defaults lowers resident memory; raise them if you need more concurrency

### Fixed

- **`log_level` never took effect**: `SetLoggerLevel` in `pkg/log` discarded the value returned by `zerolog.Logger.Level()` (that method returns a copy and leaves the original untouched), so the level stayed at trace — `log_level: error` still emitted info/debug lines, and every `/searxng/search` wrote the whole response JSON to the log as a debug line. It now writes the level back to the package logger and honours debug/info/warn/error as documented (case-insensitive); an unset (empty) or unknown value falls back to info instead of risking silence
- **Concurrent search failures were invisible in the log**: the failure branch of `/searxng/search` returned HTTP 500 without logging anything, so the mass failures under upstream rate limiting could only be diagnosed by reproducing them. Failures now leave a `search_failed` line (with the query and the error), and the `smartsearch` tool boundary logs `smartsearch_failed` as well. The upstream throttling itself still needs entry-side concurrency control; this release only adds the missing observability

## v3.10.3 — 2026-10-31 (Hosted MCP fetching: keyless endpoints actually take part in fetch)

> Making hosted MCP fetching a real optimization source for cleanfetch: `f835d60` (upstream response-header fallback timeout raised to 60s), `f935776` (proxy demoted from admission requirement to reachability optimization), `4886046` (remote fetch chain prefers hosted MCP), `e335777` / `0315e06` (search / configuration / roadmap docs and config samples synced).

### Changed
- **The proxy is a reachability optimization for hosted MCP servers, no longer an admission requirement**: the `exa` and `firecrawl` presets use the proxy when one is detected and connect directly otherwise, so a missing proxy no longer drops them from the rotation (`parallel` and `anysearch` always connect directly). `requires_proxy` remains an explicit override: `true` = hard requirement, skipped without a proxy; `false` = always direct. Two egress checks (2026-10-20 and 2026-10-31) found all four endpoints reachable without a proxy, so the hard skip only kept keyless hosted fetching out of the picture.
- **The cleanfetch remote chain now prefers hosted MCP**: with `fetch_mode` other than off, the chain order is reversed from "provider fetch APIs (TinyFish/Keenable) → mcphub hosted MCP" to "mcphub hosted MCP → provider fetch APIs → local webfetch/Jina". `tryRemote` returns the first non-empty result, and the provider fetch APIs only do plain HTTP fetching: TinyFish returns a 56-character app shell for the purely client-rendered `open.spotify.com`, so putting it first shut the rendering hosted MCP servers out (parallel / anysearch / exa return 8906 / 29553 / 2085 characters of rendered body for the same URL). Note that the hosted MCP `exa` / `anysearch` and the same-named apipool / hybrid providers are different entrances of the same upstream (the former usually the anonymous per-egress-IP tier, the latter your configured key), so allowances are accounted separately while sharing the egress IP.

### Fixed
- **The upstream response-header fallback timeout no longer cuts requests short before the caller's own budget**: the default transport in `pkg/proxy` now uses a 60s `ResponseHeaderTimeout` instead of 15s. The old value sat below every caller's own budget (`pkg/client` default 30s, `mcp_hub.fetch_timeout_sec` default 45s, `mcp_hub.timeout_sec` default 20s), so hosted MCP fetches — server-side rendering that occasionally needs tens of seconds before sending headers — were misread as timeouts, which put the server into its 60s cooldown and pushed the whole remote fetch chain down to local webfetch, surfacing as empty bodies flagged "may require JavaScript rendering" or `extract_failed`. Each caller's own timeout now decides when a request fails, and the fallback value only acts as a ceiling.

## v3.10.2 — 2026-10-25 (Internationalization: zh/en for logs, MCP metadata, the control center and tool results)

> All four surfaces delivered together: `d5f7780` (infrastructure + log layer + MCP descriptions), `7b1c246` (control center backend and frontend), `d51a0ea` (config samples and docs), `0268707` (tool domain), `2f18a0d` (fetch domain), `7e16572` (provider domain), `1fac4e9` (search domain).
>
> A three-surface version of this release shipped earlier the same day; because the i18n governance requirement also covers tool-returned content, the same version number was recycled and reissued. This entry describes the complete delivered scope.

### Added
- **Internationalization (i18n) for logs, MCP metadata, the control center and tool results, in Chinese and English**: new main config `language: auto|zh|en` (zero value `auto` follows the system language: the Windows user default locale, or `LC_ALL` / `LC_MESSAGES` / `LANG` on Unix, falling back to `en` when neither Chinese nor English matches; env `WEBCRAWLER_LANGUAGE`). Messages live in `pkg/i18n/locales/<domain>.<lang>.json` (`log` / `mcp` / `dashboard` / `web` plus `tool` / `fetch` / `provider` / `search` for tool results — eight domains), keyed by stable symbolic identifiers with named `{{.Name}}` placeholders and CLDR plural forms. Adding a language means adding one file per domain and appending its tag to `supported` in `pkg/i18n/language.go`; changing wording touches JSON only
- **Three lifecycles, each resolved appropriately**: logs, MCP tool descriptions/parameter schemas and tool results use the process default language (MCP descriptions are fixed at registration, so changing the language needs a restart); the console page and the `/__admin/api/*` responses negotiate per request from the browser's `Accept-Language`, falling back to the resolved config value. The console is correct on the first frame: the server rewrites `<html lang>` and inlines that language's frontend strings into the page, so there is no flash of the wrong language
- **Catalog audit (guardrail against missing translations)**: `pkg/i18n/catalog_test.go` enforces identical key sets per domain across zh/en, identical `{{.Placeholder}}` sets per key, and a bidirectional match between keys referenced in code and keys present in the catalogs (no missing entries, no dead ones). All four call-site shapes are scanned — `log.*T`, `i18n.T` / `i18n.TCtx`, `jsonschema` tags and frontend `web.*` references — and pass-through wrappers must be listed with a stated reason

### Changed
- **Log API moved to symbolic keys**: `log.Info/Infof/Warnf/Errf/Error/Debug/Debugf` become `log.InfoT/WarnT/ErrorT/DebugT(key, "name", value, …)`, so log wording no longer lives at the call site. An unregistered key renders as the key itself (easy to spot) and missing registrations are caught by the catalog audit
- **MCP parameter docs moved to catalog keys**: `jsonschema` tags now hold `mcp.param.*` keys instead of inline Chinese text, and the input schema is rendered in the current language at registration time. This also fixes a pre-existing defect where the tag prefix `description,` was sent to clients as part of the description
- **Tool-returned content localized (fourth surface, 390 keys)**: the notices, warnings, errors and progress text this service itself writes into MCP tool **results** moved to symbolic keys — parameter validation and degradation notes, anti-bot block notices, MinerU batch progress and page-range notes, saved-to-file and continuation hints, SSRF and DNS-rebinding pre-check rejections in the tool layer; failure and fallback messages in the fetch layer (webfetch / Jina / MinerU including its error-code map / Everything / sitefetch); call errors and config validation in the provider layer (tavily / exa / anysearch / baidu / baidu_ai / doubao / yuanbao / tinyfish / keenable / mcphub); and failure lists, off-topic guard reasons and rate-limit cooldown reasons in the orchestration layer (hybrid / adapter / apipool / engine)
- **Scope of tool-result localization**: only text **this service authors** is governed; **fetched page bodies, result text returned by API providers and Chinese strings coming from upstream libraries are not**. The result-record skeleton (`## 结果` / `**标题**` / `**url**` / `**内容**`, the date annotations and the fixed `usage_note` line in `pkg/search/core/format_md.go`) is frozen by `contract_test.go` and stays as it is; `BuildUserPrompt`'s LLM prompt, `enhance`'s stop-word and intent keyword tables, and `telemetry` / `antirobot`'s classification keywords are algorithmic inputs and are untouched

### Fixed
- **MCP parameter descriptions no longer carry a `description,` prefix**: `jsonschema:"description,…"` previously sent `description,` along with the text, so every parameter description in the tool list carried that noise prefix
- **Translating error messages no longer breaks keyword-based classification**: `isAntiBotFailure` in `mcp/tool_search.go` now matches Chinese and English keywords side by side (it previously recognized Chinese only); `ClassifyFailure` in `pkg/search/core/diagnostics.go` and the error-kind check in `pkg/telemetry/errorkind.go` already carried both and were verified to keep working
- **Stable sentinels separated from their wording**: `errResultUnavailable`, `errUnsafeRedirect`, `ErrPageLimit`, `ErrRemoteURLRejected`, `ErrUnavailable` and `ErrAuth` keep their `errors.Is` identity (ASCII marker plus a generic wrapper), while the user-facing text is rendered from a literal `i18n.T` key at the call site — so the catalog audit can still verify them statically

## v3.10.1 — 2026-10-25 (Provider expansion, GitHub engine, search_history and post-release review fixes)

> The survey-absorb batch (roadmap N series) and the post-release review fixes delivered together: `v3.10.0` shipped briefly on 2026-10-24 and was withdrawn across all three tracks (GitHub Release / tags / MCP Registry) after the post-release review found 2 P1 issues (`fetch_top_n` missing the GitHub site-specific path, no quota cooldown in sitefetch) and 7 P2 issues. Its full content merges with this fix batch into the single `v3.10.1` release. Commit map: `bb30253` (LLM deadline), `a7045b3` (provider expansion + remote fetch chain), `45104d7` (output contract tests), `7cf198e` (search_history), `bf9053d` (dashboard source panel and settings), `067fcf5` (TinyFish official usage), `c2e5a20` (post-release review fixes), plus follow-up roadmap / docs commits.

### Added
- **GitHub search engine and cleanfetch site-specific handling**: REST API engine (zero-key anonymous tier 10 searches/min, PAT raises it to 30/min, token rotation with dedup + 429/403 cooldown, direct connection from mainland networks — no proxy needed), `github.enabled` off by default, joins engine/hybrid/mcphub; on API failure (rate limit/403/zero results) it automatically falls back to Bing with `site:github.com`; cleanfetch routes `github.com/<owner>/<repo>` through the API first (metadata + raw README), fetches `blob` page source files via the contents API (`Accept: application/vnd.github.raw`, bypassing the raw.githubusercontent CDN unreachable from mainland networks), and falls back to the regular webfetch → Jina chain on failure, sharing `github.api_key` / `token_list` with the engine (env `GITHUB_TOKEN`)
- **TinyFish / Keenable Search+Fetch providers**: dual-capability API providers join the apipool / hybrid provider pools and the source switches (`tinyfish.enabled` / `keenable.enabled`); their fetch capability plugs into the cleanfetch remote-fetch chain (governed by the existing `mcp_hub.fetch_mode` key — zero breakage). TinyFish is key-only (free tier: 12,000 searches/day and 1,000 fetch URLs/day, reset at 00:00 UTC; direct connection from mainland networks verified without a proxy). Keenable falls back to its public keyless endpoint automatically (`X-Keenable-Title` app header, IP-based rate limiting) but does **not** join hybrid by default (quality under observation) — it needs an explicit `enabled: true` or an `apipool.engines` entry to opt in
- **Dashboard source panel and settings page kept in sync**: the source panel gains TinyFish / Keenable entries (active state, participation conditions, alias roll-up); the settings page exposes both new switches and extends the `apipool.engines` allowlist; with no Keenable key the missing switch defaults to false so saving any setting cannot silently opt the public tier into the config
- **TinyFish official usage queries**: the console quota panel now reads TinyFish's official `/usage` endpoints (api.search / api.fetch, X-API-Key; `total` is returned honoring the `start_after` filter), so today's (since 00:00 UTC) search/fetch call counts need no pagination aggregation; free-tier caps come from the official docs (12,000 searches/day, 1,000 fetch URLs/day). Search totals survive a fetch-query failure, and the whole official query falls back to local counts on error
- **Experimental `search_history` tool (off by default)**: after each successful smartsearch the query and result digest are stored in a local SQLite database (FTS5); the `search_history` MCP tool full-text searches "what was already searched", with data never leaving the machine and a default 30-day retention. `search_history.enabled` zero value = no database, no tool registration. **Experimental (idea)**: utility not yet confirmed — it becomes a formal tool once real-world use proves its value

### Changed
- **Bounded deadline for LLM calls**: new `llm.timeout_sec` (default 60s) so LLM summarization no longer waits indefinitely on slow upstreams; the client-side timeout and the caller's ctx deadline always resolve to whichever is earlier
- **MCP output contract tests**: `pkg/search/core/contract_test.go` pins the MCP tool output contract (fields/format) so provider expansion cannot break the existing result structure
- **Reddit integration dropped after review**: Reddit's 2026-09-30 announcement put the platform on a shutdown timeline (new public API applications close 2026-10-31, RSS support ends 2026-11-13, the public Data API terminates 2027-03); both candidate channels (OAuth script app / RSS fallback) sit on that timeline with less than five months of value, so the whole line was dropped. Research findings and revival conditions are archived in `docs/optimization-roadmap.md` N7

### Fixed
- **smartsearch `fetch_top_n` now goes through the GitHub site-specific path (P1)**: github.com pages are JS-rendered and webfetch cannot extract their body, so body enrichment for GitHub results always came back empty and was mislabeled as "anti-bot blocked". Both paths now share one entry point (REST API first, fall back to the regular chain on failure, same telemetry), with body text going through the unified size truncation
- **Quota cooldown for the cleanfetch GitHub path (P1)**: the sitefetch side previously had no rate limiting or cooldown — once the anonymous core quota (60/h, two calls per repo page) ran out it kept hitting 403s. It now enters cooldown on 403/429 per Retry-After / x-ratelimit-reset (capped at 10 minutes, same policy as the search engine side) and fails fast during cooldown, immediately falling back to the webfetch → Jina chain
- **Path encoding for GitHub blob pages**: owner / repo / file-path segments are now percent-encoded per segment with `PathEscape` (malformed segments could previously produce invalid request paths); `www.github.com` prefixes normalize into the site-specific path while spoofed suffix domains (`github.com.evil.example`) are excluded
- **Malformed `pushed_at` no longer panics**: a timestamp shorter than 10 characters previously caused an out-of-range slice that crashed the fetch chain; it is now defensively truncated and shown as-is
- **Quote-aware truncation for long GitHub engine queries**: quoted phrases count as one clause when truncating to 5 clauses, so truncation no longer produces unbalanced quotes (the GitHub search API rejects the whole query with 422)
- **`search_history` also records cache hits**: the tool description says "written after every successful smartsearch", but the cache-hit path previously skipped the write; live and cache-hit paths are now consistent (skipped only when the cached snapshot fails to parse)
- **Parallel dashboard quota queries**: the Tavily and TinyFish official `/usage` endpoints are queried in parallel (12s timeout each; serial worst case was 24s stalling the panel)
- **`search_history` header query truncation**: overly long queries (usually accidental pastes) are truncated to 200 characters in the display layer; the full original is still stored and FTS search is unaffected
- **`search_history` FTS5 special-character tolerance**: search terms containing quotes, parentheses, asterisks or `AND`-`OR` operators used to trigger FTS5 syntax errors; queries are now split on whitespace and each token is quote-wrapped (implicit AND), keeping the semantics of simple term queries unchanged
- **`search_history` database closes with graceful shutdown**: the shutdown path previously missed the history store (cleanup goroutine kept running, WAL never checkpointed); it now closes in the same sequence as cache/WebFetch
- **LLM client timeout now applies when the caller's deadline is later**: `withDeadline` previously gave up the client-side timeout whenever the caller carried any deadline; it now takes the earlier of the two
- The `search_history` tool description now carries the experimental label

## v3.9.1 — 2026-10-24 (Yuanbao search, fetch proxy switch and shortcut sync)

### Added
- **Tencent Yuanbao Search (`yuanbao`)**: API KEY mode (`POST https://api.wsa.cloud.tencent.com/SearchPro`) with `mode: yuanbao`, hybrid participation and explicit `apipool.engines` opt-in; parses `Response.Pages[]` title/URL/snippet/date/score, maps `time_range` to `dN`/`mN`/`yN`, supports `site`/`industry`/`mode` filters, local blacklists and `sk_list` rotation
- **Hard local monthly cap for Yuanbao**: `yuanbao.monthly_limit` defaults to 2000 (matching the monthly free tier); calls are counted before each request and stop at the cap, falling back to other sources. The counter persists in `data/yuanbao-quota.json` across restarts. Setting `0` explicitly disables the cap and accepts pay-as-you-go charges
- Dashboard source card and `TENCENTCLOUD_WSA_APIKEY` secret status for Yuanbao; `apipool.weights.yuanbao` defaults to 0 so the pay-as-you-go source stays out of weighted starts
- **Independent native-fetch proxy switch**: `cleanfetch.auto_proxy` (default true) controls whether cleanfetch/PDF follows the global proxy, with a "Fetch auto proxy" toggle in the WebUI. Disabling it forces direct connections regardless of system proxy, decoupled from the API-provider `proxy.api_providers` switch

### Fixed
- **Desktop shortcuts ignored configuration and executable moves**: `start`, `open` and `install` now share one sync routine that treats `dashboard.enabled`, `dashboard.shortcut`, `brand.theme`/`brand.icon` and the current executable path as the desired state. Each `.lnk` is read and its target, arguments, working directory, icon path and icon index are checked; missing, dead, manually broken or renamed/moved-executable shortcuts are rewritten with `created` / `updated` / `removed` / `unchanged` output. `shortcut: off` or a disabled dashboard now removes known desktop and Start-menu shortcuts instead of only skipping creation. Icon file names carry a content hash (`websearch-<theme|custom>-<hash8>.ico`) so theme or icon-content changes refresh the Windows icon cache

## v3.9.0 — 2026-10-22 (Keyless MCP cascade and observability guardrails)

> This release bundles the first roadmap batch (`b780769`), the keyless hosted-MCP cascade mode merged from the `feat/parallel-mcp` branch, and the absorbed [PR #26](https://github.com/daidaiJ/websearch-mcpserver/pull/26) by [@MattLYT](https://github.com/MattLYT) (Wikipedia search-operator stripping, merge `0d94295`).

### Added
- **Keyless hosted-MCP cascade mode `mcphub`**: four fixed presets (Parallel / AnySearch / Exa / Firecrawl) with preset-specific request arguments and response parsers; rotates with `priority` / `round-robin`, cools down failed upstreams and cascades to the next. Each upstream accepts optional `api_key`/`sk_list`; `exa`/`firecrawl` are enabled/skipped automatically based on proxy availability. `rotation_engines` can add local engines to the main rotation to spread rate limits, while `fallback_engines` defaults to `bing → so360` and the existing smartsearch Bing fallback remains last. cleanfetch can optionally reuse the same MCP pool via `fetch_mode: off/fallback/prefer`; PDF handling, SSRF/HEAD preflight and local webfetch/Jina degradation are preserved
- **`GET /metrics` observability endpoint**: read-only aggregates in Prometheus/OpenMetrics text format (today's tool/provider requests, successes/failures, cache hits, latency buckets), rendered by hand with no new dependencies, sourced from the privacy-preserving telemetry store (no URLs, raw text or secrets); requires `dashboard.enabled: true` and returns 503 otherwise
- **Off-topic guard calibration replay**: `shadow` decisions now record a `guard` telemetry event (mode, reference echo ratio, per-engine bucket echo/count), and the new `go run ./tools/guardreplay -db <dashboard.db>` replays them at candidate thresholds such as 0.15/0.25/0.35/0.5, reporting which buckets enforce would drop and how many queries are affected, with samples; `-json` for machine consumption

### Changed
- **Upstream rate limiting classified as a scenario failure**: `internal/testenv` now maps 429 / rate limit to a scenario class, and the DDG rate-limit test plus the CleanFetch network case use `HandleSearchError` — environment throttling or an unreachable site skips instead of failing as a regression

### Fixed
- **mcphub panicked on disabled fallback engines**: `fallback_engines` defaults to `[bing, so360]` while `so360.enabled` is off by default; assembly now skips unavailable local engines, so search no longer panics on an empty adapter
- **One bad mcphub key poisoned the whole server**: with `sk_list` configured, 401/403/unauthorized/forbidden/invalid api key marks only that key invalid (for 30 minutes) and tries the next, cooling down only after the key pool is exhausted; connection/timeout errors cool down the server directly and keep the remaining keys available
- **mcphub built separate hubs for search and cleanfetch**: when `mode=mcphub` and `fetch_mode` is not off, cleanfetch reuses the search hub, sharing its cooldown tables and key pool; search and fetch keep separate cooldown slots
- **Failure diagnostics leaking across concurrent requests**: orchestration diagnostics now travel with the return value (`core.DiagnosticsSearcher`); the legacy `SearchRaw` signature keeps a single-slot fallback. With two requests in flight, the failing request sees only its own failure list and a successful request is no longer polluted by another request's engine failures
- **Missed merges in cross-engine URL deduplication**: new `core.NormalizeURL` (lowercase scheme/host, drop fragment, strip `utm_*`/`fbclid`/`gclid`/`ref`/`spm`, sort query parameters, trim trailing slash on non-root paths) is shared by both dedup keys (within-engine and cross-engine) and `antirobot.DeduplicateResults`; scheme/trailing-slash/tracking-parameter variants of one page no longer each consume a `global_max_size` slot (display URLs stay untouched)
- **SQLite cache reads blocked by writes**: the cache database now enables WAL + `busy_timeout` + `synchronous=NORMAL` (applied per connection via the DSN) and the pool grows from 1 to 4 connections — readers no longer serialize against each other and write conflicts queue on the SQLite lock; the previous comment claimed WAL while no PRAGMA was ever executed
- **Log caller pointed into zerolog internals**: `pkg/log` `CallerWithSkipFrameCount` changed from 1 to 3 (zerolog's caller hook adds 2 internal frames plus the package-helper layer), so the caller field points at the real call site again instead of `github.com/rs/zerolog@…/event.go:131`
- **Wikipedia engine returned zero hits for operator-bearing queries**: MediaWiki `list=search` does not understand `site:` / `lang:` / `after:` / `before:`. Upstream query syntax embeds these operators, and MediaWiki treats them as literal terms, so the whole query returned 0 results. The engine now strips them before searching (falling back to the original query when sanitizing would leave nothing), turning `site:go.dev/ref/spec Go language specification interface types` from 0 hits into normal matches. Adds `sanitizeWikiQuery` with unit tests. ([PR #26](https://github.com/daidaiJ/websearch-mcpserver/pull/26), [@MattLYT](https://github.com/MattLYT))

### CI
- **SSRF guard fuzzing in CI**: `mcp/security_fuzz_test.go` covers `validateURLSecurity` / `isPublicIP` / `isPrivateHostFast` (seeds include decimal/hex/octal loopback, IPv4-mapped IPv6, cloud metadata addresses and non-http(s) schemes); the `test` job runs a 10s window
- **Race detection and static checks in PR CI**: the `test` job adds `go test -race -short ./...` (hybrid/apipool/progress aggregation are multi-goroutine hot spots where races stay invisible under ordinary tests); a new golangci-lint job (v2.12.2, `.golangci.yml`, `--new-from-rev` limited to new code — PR against the base, push against the previous commit) lets existing findings be paid down in batches
- **Release pipeline dedup and shared module cache** ([PR #22](https://github.com/daidaiJ/websearch-mcpserver/pull/22), [@MattLYT](https://github.com/MattLYT)): a new `go-module-cache.yml` maintains a module-only cache in the default-branch scope (rebuilt when go.mod/go.sum change, refreshed on a Mon/Thu schedule against GitHub's 7-day idle eviction, manually dispatchable); the four release build jobs switch to restore-only module restores (setup-go's mixed cache disabled, no more per-tag caches only the same tag could read); `mcpb-tool-cli` goes from two `@latest` installs to a single install pinned at commit `3cdeb94c` (supply-chain hardening for the MCP Registry publishing path, reproducible versions); docker.yml excludes `-registry`/`-preview` tags at trigger time (job-level guard retained). On a cache miss the release falls back to ordinary module downloads; the publishing matrices (Release four platforms / GHCR two platforms / MCPB follows Release) are unchanged
- **release.yml write permissions narrowed** (post-absorb adaptation): workflow-level `contents: write` becomes `contents: read`, with write permissions moved down to the release and publish-registry jobs; the build job stays read-only

## v3.8.1 — 2026-10-15 (Result delivery and source state fixes)

> Branch `feat/absorb-pr20`: absorbs [PR #20](https://github.com/daidaiJ/websearch-mcpserver/pull/20) by [@MattLYT](https://github.com/MattLYT) (Matt.Li), a follow-up to v3.8.0. The original commit keeps its authorship (merge `1b12267`); a follow-up hardening commit adds race elimination, progress batching and read-hotspot optimizations.

> Credits: the fixes in this release come from PR #20 by [@MattLYT](https://github.com/MattLYT) (structured saved-content state, summary buffer drain, provider-name normalization, cache-key bump, third-party notice correction); the commit keeps its original authorship.

### Added
- **`llm.summary_progress_interval`**: minimum interval (seconds) for streaming summary progress notifications, default 1; unset or non-positive values fall back to 1s — the zero value is the safe default

### Changed
- **Batched summary progress notifications** (post-absorb hardening): a progressBatcher pushes MCP progress notifications at most once per interval, removing the per-token notification hotspot (~270-450µs each in benchmarks, a bottleneck with fast providers)
- **telemetry WAL synchronous=NORMAL** (post-absorb hardening): drops the per-commit fsync (single event 8.2ms→1.1ms); telemetry is lossy observational data, a crash may lose only the most recent un-checkpointed transactions
- **cleanfetch continuation offset cache** (post-absorb hardening): paged reads cache the character/byte offset of the next page, sequential continuation seeks directly, removing the O(n²/limit) rune scan (128k-character full read 205ms→112ms)

### Fixed
- **Structured saved-content state** (PR #20, @MattLYT): `SearchResult` gains a `content_saved` flag replacing `**文件路径**:` label matching — ordinary documents that happen to contain that wording are no longer mistaken for transient file notices (cacheable again, no false saved-body notice appended to summaries); `fetch_top_n` delivery state travels with the flag, and `ContentSaved` is the single source of truth
- **Empty/truncated summaries** (PR #20, @MattLYT; eliminated at the source by post-absorb hardening): LLM `ChatStream` now orders the producer as "close the token channel first, then send the completion", so tokens and the completion signal are strictly ordered and the consumer drains the buffer before blocking on the final result — before the fix a fixed fixture produced 14 empty summaries in 20 repetitions
- **Web cache keys bumped to `web:v3:`** (PR #20, @MattLYT): legacy `web:v2` entries (possibly carrying file notices without structured state) are no longer reused and expire under their existing TTL; the first lookup after upgrade is a cold-cache request, time-window and config-generation isolation plus academic caching are unchanged, no database migration
- **Provider-name normalization** (PR #20, @MattLYT): `apipool.engines` values are trimmed/lowercased once in `GetEngines` and returned as a copy, leaving configuration order and values untouched — fixes the "routable but reported inactive" dashboard mismatch
- **Third-party notice correction** (PR #20, @MattLYT): PDF extraction delegates to go-webfetch (Apache-2.0); `THIRD_PARTY_NOTICES.md` corrected accordingly

## v3.8.0 — 2026-10-14 (Retrieval reliability and source control)

> Branch `feat/absorb-pr18`: absorbs [PR #18](https://github.com/daidaiJ/websearch-mcpserver/pull/18) by [@MattLYT](https://github.com/MattLYT) (Matt.Li). His six feature commits keep their original authorship; a follow-up adaptation aligns the control-center frontend and pending-PDF semantics. Writes stay loopback-only by default; operators may allow any CIDR via `write_allowed_networks`.

> Credits: the core of this release comes from PR #18 by [@MattLYT](https://github.com/MattLYT) (failure surfacing, source switches, call attribution, shared skill, time-window isolation, long-result `result_ref`); those commits keep their original authorship.

### Added
- **Source switches and draft settings save** (PR #18, @MattLYT): grouped web/API/academic switches, draft → diff preview → revision-checked write and restart; cache isolated by config generation
- **Call attribution and unified call log** (PR #18, @MattLYT): SDK client identity plus optional `project` stats label; expandable source attempts and CSV export
- **Shared retrieval skill** (PR #18, @MattLYT): `skills/websearch-mcp` for evidence checks, PDF path boundaries, and bounded resume
- **Long-result `result_ref` paging** (PR #18, @MattLYT): oversized bodies are read through `cleanfetch(result_ref, offset, limit)` without a sixth tool

### Changed
- **Independent write allowlist `write_allowed_networks`** (PR #18, @MattLYT): writes default to loopback; operators may allow any CIDR/IP in `dashboard.yaml`; the admin password is still required, forwarded headers are not trusted, and the read allowlist grants no writes
- **Native CSS variable switches** (absorb adaptation): drop the Bootstrap form-switch subset; switches follow theme `accent`
- **MinerU pending delivered as a tool error** (absorb adaptation): no-body status sets `IsError=true`, keeps `task_ref`, and is not counted as telemetry success

### Fixed
- **Retrieval failure surfacing and PDF text quality** (PR #18, @MattLYT): all-engine failure is no longer an empty success; optional OpenAlex Bearer; Everything quoting for spaced directories; PDF proxy pins public targets
- **Time-window and cache isolation** (PR #18, @MattLYT): omitted `time_range` defaults to 3 months, explicit `0` sends no filter; `web:v2` cache keys isolate months; providers no longer mutate shared defaults

## v3.7.0 — 2026-10-10 (Local File Search)

> Branch `feat/file-search-everything`: adds the fifth tool `file_search` (filename/path search over the Everything index) plus the `skills/everything-http-server` enable/hardening guide. The tool is probe-gated (no `enabled` switch) and its search path carries four context guards: directory whitelist, lexical-alignment second-stage filtering, a hard per-page cap, and paging.

### Added
- **`file_search` — local file quick search tool**: filename/path search over the Everything (voidtools) HTTP Server index (millisecond results, read-only), Windows only — not recommended on any Linux distribution unless WSL with `everything.url` explicitly pointing at the Windows host. **No enabled switch**: the server probes `everything.url` when the first MCP client connects (lazy probe — avoids the autostart race between websearch and Everything hiding the tool for the whole process lifetime) and registers the tool only when the HTTP Server is reachable and authentication passes; otherwise it stays hidden without affecting anything else
- **Restraint constraints & second-stage filtering** (agent cost optimization): `everything.roots` directory whitelist forcibly scopes every search (omitting `folder` still searches only whitelisted roots; Git Bash-style paths accepted); candidate over-fetch (3x the page size, hard cap 600) followed by local lexical-alignment re-ranking of filename/path (reusing the smartsearch scoring pipeline), noise-directory demotion (node_modules/.git/target etc.), and `everything.min_alignment` threshold dropping weak matches — one line per result
- **Hard per-page cap and paging** [cost]: results per page default to **10** (`everything.max_results` changes the default) with a hard cap of **20** — both an agent-supplied `max_results` and a configured value above 20 converge to 20, stated explicitly in the response (never silent); a new `page` parameter (default 1, cap 100) provides the rest. Paging deepens the candidate over-fetch with the page number (`page × page size × 3`, hard cap 600) and then slices the post-filter result set continuously, so pages neither duplicate nor skip entries; once the candidate pool hits its cap the response states that deeper pages are unreachable and suggests narrowing the query. Footer hints now cover paging / filtering / cap, and an overflowing query should be narrowed rather than answered with a bigger page size
- **Layered parameter flexibility**: passthrough of Everything native filters (`match_case`/`whole_word`/`match_regex`/`match_diacritics`), `sort`/`descending`/`max_results`/`page`, `exclude` NOT terms, call-level `min_alignment` override (config provides the default), `time_format` (`datetime`/`iso`/`filetime`)
- **`skills/everything-http-server`**: version-specific enable guidance (1.4 built-in vs 1.5a plugin), ini-overwritten-while-running pitfalls, curl verification, hardening checklist (loopback / Basic auth / download disabled / whitelist) and troubleshooting

## v3.6.2 — 2026-10-06 (Search Upgrade)

> Branch `feat/search-upgrade`: the full five-phase landing of the free-search-mcp / agent-search-mcp design-assessment follow-ups — phase 1 unified failure contract and scoring fixes (P0-1 + P1-6/7/8); phase 2 result date provenance, cooldown persistence and Resources (P1-4/P1-5/P1-10); phase 3 zero-key source expansion, oversize dump and guard three-state disposition (P0-2); phase 5 full documentation sync and tool-description scope boundaries. Phase 4 (evidence budget) and P0-3 plugin-marketplace distribution were cancelled after evaluation.

### Added
- **Unified failure contract** [stability] (phase 1, P0-1): partial engine failures in smartsearch are no longer silent — a structured failure list (engine name / kind timeout·rate_limit·challenge·off_topic / short reason) is appended to responses, matching the academic search per-engine passthrough; rate-limited engines surface their remaining cooldown (gated/benched); when everything fails the error carries a per-engine classified summary, and a main-engine failure followed by a failed Bing fallback shows both reasons; empty results are always explainable
- **Filter diagnostics** [stability] (phase 1): when filtering leaves ≤3 results, the per-filter drop counts (dedup / min_score / engine_max_size / global_max_size / scoring pipeline) plus a relaxation hint are surfaced so agents can decide to loosen thresholds and re-search; the failure list is never cached and never trimmed by the (upcoming) evidence budget
- **Off-topic whole-bucket guard** [stability] (phase 1, P1-7): the hybrid merge layer now drops an entire engine bucket when it barely echoes the query's non-leading terms while another engine proves those terms echo normally, recording an off_topic failure (Bing-style "HTTP 200 decoy pages" no longer pollute RRF); conservative pass-through when no reference bucket exists or the query is too short
- **Freshness-aware cache TTL** [stability] (phase 1, P1-8): academic day → 1h, week → 6h, month → 24h; smartsearch lookback ≤1 month → 24h, otherwise the 6h default; also fixes a legacy issue where Lookup never checked expiry (the 6h limit was enforced only by background cleanup on last_hit_at, so records kept being hit never expired); expired records are lazily deleted and old databases migrate automatically (ttl_seconds column)
- **Result date provenance** [stability/UX] (phase 2, P1-4): every result carries a three-state `date_source` — `structured` (engine API/structured field, trustworthy), `snippet` (parsed from snippet text, weak), `undated` (no date); responses now include a header with `retrieved_at` (original retrieval time on cache hits) and `cache_age_seconds` (cache hits only), plus a fixed `usage_note` ("snippets locate sources; verify dates, amounts and versions against the page itself"); cross-engine same-URL dedup prefers structured dates over snippet-parsed ones (`core.PreferDate`); legacy cache rows without the annotation fall back to the weak `snippet` interpretation; web results render a dated line annotated with its provenance
- **Engine cooldown persistence** [stability] (phase 2, P1-5): `pkg/antirobot` gains a unified cooldown registry; DDG / arXiv rate-limit cooldowns persist on entry (`engine_health.json` next to the cache DB, temp+rename writes) so frequently cold-started single binaries stop repeatedly hitting dead engines — new processes adopt unexpired cooldowns and keep backing off; expired entries stay for a 24h remember window so the doubling escalation survives restarts; one success clears everything; the file is advisory (corruption/absence costs one probe)
- **MCP Resource observability** [UX/cost] (phase 2, P1-10): two read-only resources — `search://capabilities` (capability matrix: registered tools, web engines, API providers with key counts only, feature flags) and `search://health` (engine cooldown/circuit state, process uptime) — no tool slot consumed, no schema tokens added to tool selection; content is secret-free by construction; enabled by default, add `mcp_resources: false` to disable
- **Zero-key source expansion (P0-2)** [UX/capability] (phase 3): four candidates each verified from this project's egress before registration —
  - **so360**: second Chinese web index, direct-connect reachable without proxy (`so360.enabled`, default off); parses `li.res-list` + `data-mdurl` real URLs, filters g-mohe promo cards, captcha pages report as anti-bot blocks
  - **AnySearch anonymous tier**: `mode=anysearch` with no keys automatically uses the anonymous tier (no auth header, IP-rate-limited upstream); also joins apipool / hybrid orchestrations keyless; conservative local clamp 1/s·20/min, failures switch sources at the orchestration layer instead of cooling keys
  - **Wikipedia engine**: MediaWiki API reference-type source (`wikipedia.enabled`, needs proxy); `wikipedia.lang` selects the edition (default zh)
  - **Google News RSS engine**: independent news index with structured publish dates (`google_news.enabled`, needs proxy); `news.google.com` redirect links are resolved to publisher URLs via the batchexecute RPC (aligned with upstream gnews.py, verified working); `google_news.edition` selects the edition; freshness maps to `when:` operators
  - Every source ships a real-network integration test gated by `WS_TEST_NETWORK`; Wikipedia / Google News follow the DDG pattern: skipped when no proxy resolver is available
- **Oversize search response dumped to file** [cost/stability] (phase 3): new `smartsearch.inline_max_chars` (default 32768, negative = disable); when the rendered result exceeds the limit it is **dumped wholesale to a temp file** (zero loss, no truncation) — the full result goes to `search-*.md` under the `cleanfetch.file_output_dir` convention directory (default `fetchdata/` next to the exe), stale files are lazily cleaned after 7 days; the response keeps the provenance header, stats (result count / chars), file path, read hint and the failure list (never trimmed by dumping); shared by the live path and cached query_only hits. Motivation: plug the response-size blowout hole of Tavily `raw_content` being on by default (following the Exa `text_max_characters` precedent; disposal = dump to file, not truncate)

### Changed
- **Off-topic bucket guard becomes a three-state config** [stability] (phase 3): new `smartsearch.off_topic_guard` — `shadow` (default: echo ratios are computed as before, suspected decoy buckets are only recorded to the failure list and logs, **results kept**) / `enforce` (phase-1 behavior: whole bucket dropped and reported, requires explicit opt-in) / `off` (fully disabled). Review conclusion: the three thresholds (echo 0.25 / reference 0.75 / min bucket 3) went live uncalibrated with no escape hatch, and false kills cost more than misses — shadow-by-default removes the false-kill risk, and shadow records accumulate real evidence for later threshold calibration

### Fixed
- **Consensus vote counting** [stability] (phase 1, P1-6): the Wigolo consensus boost now counts engine families — the Baidu web engine and the Baidu Qianfan API (baidu_api/baidu_ai/baidu_web) hitting the same URL no longer double-count consensus; the mapping table has room for future entries
- **Academic result date provenance** (phase 3): `academicsearch`'s `FormatPaperMD` renders the publication date through `FormatDateSource` (same as web results: annotated `structured` / `snippet (weak)`), so snippet dates (e.g. Google Scholar) are no longer presented as if structured
- **MCP handshake version alignment** (phase 3): the initialize handshake's `implementation.version` now uses the injected binary version (was hardcoded `1.0.0`), consistent with `search://capabilities`

### Docs (phase 5)
- docs/search (EN/中文) gains a "Response Behavior & Reliability" section consolidating: failure list / filter_diagnostics / off_topic_guard three states / date_source provenance & response headers / oversize dump / freshness-aware cache TTL / persisted circuit breaking / Resources; the engine reference table adds `so360` / `wikipedia` / `google_news`
- docs/api (EN/中文) MCP endpoint gains a response-behavior contract summary; README (EN/中文) key-features table gains a "Response transparency" row
- All four MCP tool descriptions gain a scope-boundary routing hint (smartsearch ↔ academicsearch division of labor, cleanfetch / pdf_parser responsibilities)

## v3.6.1 — 2026-10-01

> Credits: the core of this release comes from PR #17 by [@MattLYT](https://github.com/MattLYT) (Matt.Li) — MinerU oversized-PDF local cropping + image asset ZIP; his commit keeps its original authorship (`06e28e4`); later commits are extensions of his work (configurability / batching / budget / progress streaming).

### Fixed & improved
- **MinerU oversized PDFs and image assets** (PR #17, @MattLYT): the remote Standard API now passes `page_ranges` through instead of returning full text; when the source PDF exceeds the page limit or MinerU rejects the source URL, the service downloads the original, crops the selected pages locally with qpdf, and uploads via signed upload, returning a complete ZIP URL (with images/ assets); the scanned-OCR fallback supports page selection too; regression tests and docs included

### Added
- **`pdf_parser.mineru_page_limit`** (default 600, aligned with MinerU's official 2026-10 limits of 200MB/600 pages): per-task page limit for the Standard API, replacing the hardcoded 200; requests beyond it trigger the local crop fallback
- **`pdf_parser.mineru_page_batch_size`** (10–200, 0 = no batching by default): pages beyond the per-task limit are split into batches submitted serially with per-batch original page ranges; protects the 2000-pages/day priority quota
- **`pdf_parser.mineru_page_budget`** (0 = same as the per-task limit): MinerU page budget per call; on exhaustion the parsed part is returned with a continuation hint in the Preamble
- **Real-time batch progress**: source download and per-batch start/completion are streamed via MCP progress notifications (SSE under Streamable HTTP), so agents no longer block through the whole run

## v3.6.0 — 2026-09-23

> Credits: the core of this release (passive telemetry + local control center) comes from PR #15 by [@MattLYT](https://github.com/MattLYT) (Matt.Li); his feature commits keep their original authorship (`535b03a` / `62f6be4` / `beb0f9a`), and the remaining commits are adaptations and extensions of his work (authored by pandazhangs).

### Added
- **Local control center (optional)**: read-only `/dashboard/` console (overview / sources / events / usage / settings) + passive telemetry (`pkg/telemetry`, SQLite with sanitized metadata; queries stored only as hash/topic/language/keywords); absorbed from PR #15 (Matt.Li) with failure classes, confidence-aware health, suspension display, request-id call chains and Prometheus text metrics
- **Quota management**: local real-call counting with default caps (`dashboard.quotas.limits`, 1000/period when unset), automatic period resets (monthly/weekly/daily/none), admin-triggered manual reset and usage adjustment (real records untouched); Tavily official usage takes priority when available. **Note: caps are display/remaining math only — hitting the limit never blocks calls; enforcement is planned (TODO)**
- **Customizable branding & themes**: `dashboard.brand` (title / logo / theme / accent) with three built-in themes (office green, blue-white tech, greyscale layered) plus custom accent; the desktop shortcut icon follows the theme with a lightweight per-boot check
- **Desktop shortcut lazy start**: new `open` subcommand (launches the server if needed, then opens the console); `install` creates a deduplicated desktop shortcut with a hand-drawn W+magnifier icon (theme-aware via brand.theme, custom icon via brand.icon); boot autostart (autostart.vbs) remains an optional always-on mode
- **Console enabled by default for fresh deployments**: first `start`/`install` auto-generates an enabled `dashboard.yaml` with a random local admin password; disable via `enabled: false` or delete the file for zero telemetry overhead
- **Client usage grouping**: overview panel groups tool-level calls by MCP client (authoritative initialize clientInfo + UA fallback, last 7 days, embedded tabs for total/per-client); hidden automatically when no data
- **Frontend modernization (relayout)**: provider events moved to a dedicated Events page (fixes a legacy 8-header vs 9-cell column mismatch); overview aligned as 3 KPIs + 3 panels (redundant total-calls card removed); settings as an aligned 2×2 grid (advanced ops merged into "Appearance & Maintenance"); sticky horizontal scrollbar for wide tables that stays at the viewport bottom; pinned sidebar about-block; no-cache headers for embedded assets
- **Tiered source ordering**: source lists on the overview and sources pages now sort by "enabled → configured but inactive → unconfigured" (web and academic tables alike), keeping catalog order within each tier
- **Official quota synced at startup**: the server prefetches official Tavily usage in the background at boot (read-only, never a billed call) so the console has data on first open; failures stay silent and are retried on demand when the panel loads
- **Quota caps auto-scaled by key count**: `quotas.limits` now means the **per-key** per-period cap; the shown cap = per-key cap × configured key count, aligned with how apipool's real consumption scales with available keys — no manual math
- **API providers default to direct connections (proxy hardening)**: upstream API requests (Qianfan/Tavily/Exa/AnySearch/Doubao/LLM/usage queries) explicitly clear the transport proxy so HTTP(S)_PROXY env vars can no longer silently hijack them; `proxy.api_providers: true` opts in; docs note that niche providers like AnySearch can hit broken DNS resolution
- **Provider quota API survey (2026-09)**: Exa / AnySearch / Bocha (Doubao search) / Baidu Qianfan offer no official endpoint to query quota with the search key, so no auto-polling — caps are user-set via `dashboard.quotas.limits` alongside local real-call counting (conclusion documented in docs/dashboard.en.md)
- **Configurable shortcut placement**: `dashboard.shortcut = desktop (default) / start (Start menu, searchable from the Start screen) / both / off`; changing the value cleans the previous location, uninstall always cleans everything
- **Sidebar "about" block**: project intro + GitHub link, pinned above the loopback notice, hideable via `dashboard.brand.footer: false` (enabled by default)

### Security
- **Write gate**: settings/keys/restart/cache-clear/quota ops are loopback-only + `dashboard.admin_password` (or SHA-256); the password lives only in `dashboard.yaml` and can never be read or changed via the WebUI; with no password configured all write endpoints are disabled
- **Optional admin username**: when `dashboard.admin_username` is set, write requests must also carry a matching `X-Admin-User` header (constant-time compare); unset = password-only (same behavior as upstream), and the username lives only in dashboard.yaml
- **Access allowlist**: `dashboard.allowed_networks` (CIDR/bare IP) grants read-only access; any invalid entry falls back to loopback-only (fail-closed); the PR's Host-header loopback relaxation was removed as spoofable — Docker is handled by an explicit allowlist entry
- **Separate config file**: control-center-specific settings live in `dashboard.yaml` (overrides the main `dashboard:` block); the main config.yaml stays untouched for upgrades, and deleting the file is a clean rollback; a broken overlay is warned about and ignored

### Improved
- The key dialog links each provider's official "get key" console; console pages unified in style, zero third-party frontend dependencies embedded via go:embed
- The release workflow supports `-preview` tags: automatic Pre-release marking and GHCR skip
- **Docker docs cover the control center**: no new port (the console shares 8338 with MCP/SearXNG), `dashboard.yaml` and `data/` volume mappings with what breaks without them, and the bridge-network read-only console spelled out (writes need a loopback source; `network_mode: host` on Linux)
## v3.5.1 — 2026-09-14

### Fixed
- **CLI help no longer requires a config file**: `websearch-mcpserver -h` / `--help` / `help` now print full usage without any config present (previously `help` failed with "failed to load config" unless `-c` pointed to a valid config, and `-h` only printed the flag package's default listing)
- **`-c` now works after the subcommand**: Go's flag package stops at the first non-flag argument, so `-c` in `start -c /path/config.yaml` was silently ignored; flags following the command are now parsed in a second pass — `-c`/`--config` works before or after the command (`websearch-mcp-cli init -c` fixed the same way)
- **Usage examples aligned with actual behavior**: both binaries' help now documents `-c, --config` lookup order (`./config.yaml` / `$WEBSEARCH_CONFIG`) and command examples

## v3.5.0 — 2026-09-13

### Added
- **Three-way `fetch_top_n` semantics + dual-path body retrieval**: omitted = exactly as before (only engine/provider-provided content; server `smartsearch.fetch_top_n` can change the default, default 0); 0 = title+snippet+URL only; 1-5 = obtain page-original text for the top N results — **API engines that support full-text params use the fast path** (Tavily `include_raw_content`, Exa `contents.text` (`exa.text_max_characters`, default 3000), Doubao Custom `need_content`; all on by default, explicitly disableable), **other engines fetch internally** (webfetch lazily initializes, no cleanfetch required); results already carrying sufficient body text (≥1000 chars) skip the embedded fetch
- **Fetch failures are explicitly reported**: when the embedded fetch is blocked by anti-bot protection (JS challenge/WAF/captcha) or fails, the reason and suggestion (switch source / retry with cleanfetch) are annotated on that result instead of being silently swallowed
- The `fetch_top_n` tool parameter now distinguishes "omitted" from "explicit 0", with semantics documented in the schema; the two smartsearch param structs share fields via an embedded struct, so the schema is maintained in one place

- **`fetch_top_n` no longer mislabels large bodies saved to disk**: when the extracted body exceeds `max_inline_lines`, webfetch returns `saved_to_file` with an empty `Markdown`, which was treated as "empty content" failure; the result now carries the file path and reading hint (same format as cleanfetch's large-text output)
- **cleanfetch file TTL was never enforced**: upstream `CleanFiles()` was never invoked, so temp files piled up in the output directory; an idle-time janitor now cleans expired files (runs only with no in-flight fetch and ≥1 minute since the last fetch activity, checks every minute, stops with the engine); only files matching this program's naming pattern (date_time_slug_6-hex-hash.md) past TTL are removed — any other user files in the directory are untouched
### Fixed
- **`smartsearch` `fetch_top_n` now works on default deployments**: webfetch no longer requires `cleanfetch.enabled` / `pdf_parser.enabled` to be turned on explicitly; with `fetch_top_n>0` it lazily initializes from the current config. The fetch path is aligned with cleanfetch (SSRF pre-check + HEAD size pre-check) and gains a per-result byte cap (`cleanfetch.max_fetch_size_mb`, default 10MB); per-item failures log a warning and keep the snippet instead of being silently swallowed
- **`pdf_parser` `pages` ranges are width-capped before allocation**: a single range wider than 1000 pages (e.g. `pages="1-2147483647"`) raises a parameter error immediately instead of expanding the slice and ballooning memory
- **HEAD pre-check re-validates every redirect hop (up to 5)** against private-network / cloud-metadata checks; a public URL 302-ing to `169.254.169.254` or other internal addresses is rejected instead of being probed unauthenticated

- **Cache disabled by default (since v3.5.0)**: an unset `cache.enabled` no longer infers from `storage_path`; set `enabled: true` explicitly to enable. With `storage_path` unset the DB defaults to the exe sibling dir `cache/websearch-cache.db`
- **cleanfetch output dir defaults to the exe sibling dir `fetchdata/`**: no longer the system temp dir `webfetch/`
- **API key acquisition URLs added across config examples / configuration docs / mode tables**: Tavily / Exa / AnySearch / Doubao (`config.example.yaml`, `docs/configuration`, `docs/search`, README, both languages)
### Changed
- **Omitting `pages` in `pdf_parser` has meant "first `max_pages` (default 20) pages + truncation notice" since v3.4.0**, not full-text parsing; docs are now aligned — pass `pages` explicitly for long documents
- **`academicsearch` tool description and `docs/search` now document the DOI / arXiv id short-circuit** (passing an id as `query` ignores `engines`/`time_range`/`page`; `pdf_url` can be handed to `pdf_parser`); configuration docs now cover `academic.unpaywall_email` (env `UNPAYWALL_EMAIL`; empty = skip Unpaywall OA completion silently)

## v3.4.0 — 2026-09-11

### Added
- **Doubao Search**: Volcengine Doubao Search Global / Custom (`mode=doubao`); joins `hybrid` when a key is present; add `doubao` to `apipool.engines` explicitly (default provider list unchanged). `Name()` and result `Engine` are both `doubao`; Custom implements `SearchTimeRanger`. Env: `DOUBAO_SEARCH_API_KEY` (also `ASK_ECHO_SEARCH_INFINITY_API_KEY`). Free tier is 500 credits/month, so `apipool.weights.doubao` defaults to 500. Global / Custom / Custom `time_range` verified live; integration tests follow Tavily (`-short` skip, key only from gitignored `config.test.yaml`)

### Fixed
- **Academic `time_range` syntax**: Crossref now uses `filter=from-pub-date:`; DOAJ uses a closed `bibjson.year` range (no `*`); arXiv uses `submittedDate:[YYYYMMDDHHMM TO YYYYMMDDHHMM]` (UTC). `academicsearch` with a time range no longer fails these three engines at the upstream

### Credits
- [@matt1060338871-pixel](https://github.com/matt1060338871-pixel): [#5](https://github.com/daidaiJ/websearch-mcpserver/pull/5) academic `time_range`, [#6](https://github.com/daidaiJ/websearch-mcpserver/pull/6) Doubao Search (rewritten to match this repo's orchestration and landed in [#7](https://github.com/daidaiJ/websearch-mcpserver/pull/7))

### Docs
- **Split release matrices**: GitHub Release binaries cover 4 platforms (linux/windows amd64 + darwin amd64/arm64); GHCR is `linux/amd64,linux/arm64`; MCP Registry ships 4 mcpb bundles matching Release. linux-arm64 containers use GHCR; there is no GitHub `linux-arm64` binary
- **Tagging**: first push a plain tag (`vX.Y.Z`) for the GitHub Release and GHCR image; after that is done, separately push a `-registry` suffix tag to the MCP Registry. Do not push both at once. The follow-up tag stays on the same commit
- **Config and tool docs aligned with v3.4.0**: Doubao keys / `apipool.engines` omits doubao by default / `weights.doubao=500`, academicsearch `time_range` official syntax, stdio env vars, and gitignored `config.test.yaml`

## v3.3.0 — 2026-09-04

### Added
- **AnySearch engine**: integrated the [AnySearch API](https://www.anysearch.com/docs) (`POST /v1/search` + Bearer auth, envelope code=0/-1, invalid keys return 401/403); new `mode=anysearch` single-engine mode, and joined `apipool` / `hybrid`. The API has no exclude_domains support, so `black_list_host` is filtered locally
- **apipool weighted load balancing**: `apipool.strategy` gains a `weighted` strategy that picks the starting provider by weighted random (request bursts naturally spread across providers); a provider's effective weight = configured weight × currently available SK count (shrinks automatically while SKs cool down, self-healing); explicit `0` excludes a provider from starting selection, all-zero degrades to round-robin; the Baidu web search fallback keeps a fixed weight of 1
- **apipool.weights config**: per-key weights, defaults `anysearch=30000`, `baidu=1500`, `tavily=1200`, `exa=1200`, overridable per provider
- **Env var `ANYSEARCH_API_KEY`**: same mechanism as `BAIDU_SK` / `TAVILY_SK` / `EXA_API_KEY` (viper BindEnv + applyKnownEnv backfill)

### Changed
- **apipool.engines default order**: `[baidu, tavily, exa]` → `[anysearch, baidu, tavily, exa]` (anysearch has the largest free quota); behavior is unchanged when no anysearch key is configured
- **KeyPool per-provider SK dedup**: duplicate keys (compared after trim) keep only one entry, so the same key is no longer counted as multiple available keys for rotation and weight accumulation; an Info log is emitted when deduplication happens

## v3.2.1 — 2026-09-03

### Added
- **Stateless MCP HTTP mode**: new `mcp_stateless` config switch (default `false` = stateful); when enabled, each POST is handled independently with no initialize handshake or `Mcp-Session-Id` session, making reverse-proxy/load-balancer horizontal scaling easier; GET SSE long connections return 405. Aligns with the stateless-first direction of the MCP 2026-07-28 spec; all tools of this service are request-response, so stateless mode loses nothing
- **GHCR image publishing**: tag pushes now build and publish images to `ghcr.io` (closes #3); release artifacts include a linux/amd64 image tarball; Dockerfile fixes (golang:1.26 alignment, whole-module build, version injection)

### Changed
- **Dead engines disabled by default**: new `baidu.web_enabled` (default `false`) — the Baidu web search engine (tn=json scraping) is CAPTCHA-blocked in testing, disabled by default; deployments with clean egress IPs may enable it explicitly

## v3.2.0 — 2026-08-30

### Added
- **Academic search expanded to 9 engines**: new Europe PMC (biomedical, PubMed supplement), DBLP (CS conference/journal index), DOAJ (open-access journals) — all directly reachable from China; `academicsearch` tool description and engine-selection advice updated
- **Per-engine error passthrough**: failed academic engines are no longer swallowed silently — recorded in `EngineErrors` and surfaced as a "some engines failed this run" note appended to results; all-failed searches get a per-engine error summary
- **Semantic Scholar API key**: new `academic.semantic_scholar_api_key` (env `SEMANTIC_SCHOLAR_API_KEY`); with a key, 429/503 backs off and retries, then permanently degrades to anonymous in-process; anonymous-channel 429s error out immediately
- **Google Scholar retry hardening**: 403/429/503 exponential backoff (1.5s→3s + jitter) with rotating desktop user agents; CAPTCHA redirects fail fast without wasting retries; results now carry a DOI (extracted from the landing-page URL, falling back to abstract text)
- **Cross-engine DOI dedup (dual-key)**: academic results merge by DOI + URL keys — either key matching counts as the same paper, fixing missed merges when one side has only a DOI; new shared `antirobot.ExtractDOI` utility

### Changed
- **DDG rate-limit protection, three layers**: measured clamping (1/s, 6/min — looser configs clamped with a warning); 202/429 triggers a process-level cooldown (doubling, 2-min cap, Retry-After priority); cooldown avoidance is budget-aware — waits and retries within the search timeout budget, gives up fast when the wait is doomed to exceed it
- **arXiv rate-limit hardening**: same pattern as DDG — official Tou 1 req/3s minimum interval + built-in clamping (1/s, 12/min) + 429/503 cooldown avoidance with budget awareness
- `antirobot.RateLimiter` gained a minimum-interval constraint (`WithMinInterval`); `ParseRetryAfter` promoted to a shared antirobot utility (DDG now delegates); fixed the DDG cooldown error message double-doubling the actual wait

### Documentation
- README / AGENTS engine counts and capability descriptions updated to 9 academic engines; AGENTS stale "capability gaps" table replaced with current capability boundaries
- Google engine config now documents the JS-challenge timeline (2025-01 gray rollout → 2025 H2 full hardening) and the "cannot be bypassed by masquerading" conclusion
- Config docs (zh/en) and both `config.example.yaml` files updated for `semantic_scholar_api_key`, `disable_europepmc/dblp/doaj`
- Removed the fully-implemented planning doc `issues/academic-search-improvements.md`

## v3.1.0 — 2026-08-26

### Security
- **Loopback-only by default**: new `host` option (default `127.0.0.1`); the daemon no longer binds all interfaces by default. An Error-level warning is logged at startup when `0.0.0.0`/`::` is used without a token
- **Optional Bearer auth for business endpoints**: new `auth_token` (env `WEBSEARCH_TOKEN`); `/mcp` and `/searxng/search` accept `Authorization: Bearer` or `X-API-Key`. No token configured = no auth (backward compatible); `__admin/*` keeps the local-only protocol

### Fixed
- **30s default upstream timeout**: `pkg/client` DefaultClient now sets a timeout (configurable via `upstream_timeout_sec`, 0 = no timeout); a black-hole upstream can no longer hang MCP tools forever
- **KeyPool concurrency bug**: search adapters return errors carrying the actual key used; apipool cools down the exact key. `MarkLastInvalid` is marked not concurrency-safe and banned for new code
- **Single SearchGroup**: MCP and SearXNG now share one engine set (`GetSearchGroup`) — rate limits and key state no longer split. SearXNG returns 400 for empty `q` and 503 when no engine is available instead of panicking
- **Single-engine results no longer silently capped at 4**: without per-engine `max_size`, only the global `max_size` applies; apipool/baidu_ai result counts are configurable again
- **hybrid logs engine failures**: Warn log per failed engine + error summary when all fail (no API keys in logs)
- **Proxy transport cached per endpoint**: no per-request `Clone`, connection pooling works again; system proxy detection gets a 10s TTL cache
- **WinHTTP proxy string out-of-bounds**: UTF-16 read is bounded by the buffer up to NUL; the fixed 512-uint16 cast is gone
- **MinerU only for PDF URLs**: remote URLs go to the precise API only when the path ends with `.pdf` (disable via `mineru_remote_pdf`, default true); plain web pages no longer burn MinerU quota
- **viper env backfill**: `Load()` now calls `applyKnownEnv` explicitly, so `TAVILY_SK` etc. work even when the yaml omits the field
- **Shutdown order**: HTTP Shutdown first, then WebFetch/SQLite close — in-flight requests no longer hit `sql: database is closed`
- **start TOCTOU / stale PID**: PID is written only after the listener is bound; port-in-use returns an error instead of panicking
- **Jina private-IP check**: `net.ParseIP` + `IsPrivate()`; public ranges like `172.32.0.0/11` are no longer misclassified
- **Cache upsert**: unique index on `(query, intent, academic)` + `ON CONFLICT DO UPDATE`; legacy duplicate rows are cleaned on open
- **daemon PostShutdown leak**: response body closed properly; **CleanupScheduler.Stop** now actually waits for the goroutine (cancellable)

### Changed
- **"Zero config" = an editable preset yaml**: the first `start` (without `-c`) writes a `config.yaml` identical to `config.example.yaml` next to the executable; `install` / `cli init` share `EnsureExampleFile` (idempotent, never overwrites user edits)
- Network integration tests uniformly skip under `testing.Short()` (Bing / Crossref / arXiv / OpenAlex / Semantic Scholar / Google Scholar); `go test -short ./...` makes no external requests

### Docs
- Config / install / API docs (EN & ZH) updated for `host`, `auth_token`, `upstream_timeout_sec`, `mineru_remote_pdf`; MCP client registration shows headers examples; README notes that Google / DDG / Crossref / Google Scholar are unstable on direct China connections

## v3.0 — 2026-08-20

### Added
- **stdio CLI**: standalone `cmd/cli` entry that speaks MCP over stdin/stdout by default; uses in-memory `mode: engine` defaults when no config file is found
- Releases now also publish `websearch-mcp-cli-{linux,windows,darwin}-{amd64,arm64}` plus matching `.sha256` files
- CLI commands: `init` writes an example config, `version` prints the version; logs go to stderr so they do not corrupt JSON-RPC
- Docs: HTTP vs stdio config notes (`docs/config.en.md`)

## v2.15.0 — 2026-08-14

### Changed
- **pdf_parser local-first parsing**: local PDFs extract text via the PDF library (ledongthuc/pdf via go-webfetch) first and return immediately on success; MinerU is considered only when there is no text layer (scanned/image PDFs)
- **On-demand MinerU OCR fallback**: requires explicit `pdf_parser.mineru_ocr`; without it, errors hint to enable OCR; with it, uses MinerU Agent/Standard API and preserves the local parse error if OCR fails
- **MinerU client init condition**: changed from "`enabled` or Token" to "Token or `mineru_ocr`", so enabling pdf_parser alone no longer prefers MinerU upload for every local file
- `PDFParserConfig` adds `MinerUOCREnabled()`; tool description and config examples updated for the new strategy

### Tests
- Added unit tests for `needsOCRFallback`, MinerU OCR init conditions, and OCR hint when OCR is disabled

## v2.14.0 — 2026-08-02

### Added
- **Intelligent relevance scoring pipeline (Wigolo)**: multi-engine results use RRF (Reciprocal Rank Fusion, K=60) fusion ranking, combined with lexical alignment, rare-term/phrase contiguity matching, domain-quality penalties, and multi-engine consensus / authority-site / recency boosts — fully heuristic, no AI model required
  - Added `enhance.go` (RRF / ConsensusBoost / ApplyScoreFloor), `enhance_domain.go` (DomainQuality / AuthorityBoost), `enhance_text.go` (LexicalAlignment / RareTermsFactor), `enhance_intent.go` (intent classification)
- **MMR diversity re-ranking**: greedy MMR re-ranking (Token Jaccard similarity) runs after threshold filtering and before `max_size` truncation, breaking up highly similar results on the same topic (mirror sites / reposts / same-source blogs), with Top-1 protection
  - Added `mmr.go` (ApplyMMR); `enhance_text.go` exports `JaccardSimilarity`
  - Config: `smartsearch.mmr.enabled` (default true), `lambda` (default 0.7), `target_count` (default 0)
- **Academic search scoring enhancement**: six academic engines fused via RRF with academic-specific signals — citation count (log-compressed, clamped to [1.0, 1.7]), high-impact journal/conference boost, PDF availability, recency factor (×1.15 within 1 year for time-sensitive queries); low-score papers auto-filtered (Top-1 + per-engine floor)
  - Added `academic_enhance.go` (EnhanceAcademicResults / CiteFactor / JournalBoost / AcademicRecencyFactor); relevance scores returned by OpenAlex / Semantic Scholar participate in per-engine ranking
  - Config: `academic.enhance` (default true), `academic.threshold` (default 0.02), kept independent of `smartsearch` (decoupled tool configs)
- **LLM summary streaming**: the `smartsearch` summary stage pushes tokens in real time via MCP `notifications/progress` (search complete → stage notification → token stream); auto-cancels on client disconnect and falls back to non-streaming summary on failure
  - `pkg/llm` adds `ChatStream` (OpenAI-compatible SSE streaming); `pkg/summarizer` adds `SummarizeStream`

### Changed
- **Low-quality context is truly pruned**: fixed `ApplyScoreFloor` by removing the "per-engine floor retention" logic; results scoring below the global threshold (default 0.05) are discarded, keeping only Top-1 (with a minimum of 2 results retained)

### Fixed
- **Admin endpoints unreachable**: `config.Load` now defaults `port` to 8338 when unset, avoiding binding to random port `:0` that made daemon/CLI and agents unable to reach `http://127.0.0.1:{port}/__admin`
- **Baidu web search returning empty results**: `web_search` requests now include the required Qianfan field `search_source: "baidu_search_v2"`; `baidu.go` adds an HTTP status check that surfaces auth/quota/parameter errors on non-200 responses instead of mislabeling them as "empty content"

### Tests
- Added `TestEnhanceFiltersLowQuality` observability test verifying low-quality results are pruned (5→2)
- Added MMR tests (Top-1 protection / diversity / λ=1 degeneration / targetN truncation) and academic enhancement tests (citation / journal / recency signals / per-engine floor)
- Added `ChatStream` unit tests (httptest mock SSE server: normal stream / HTTP error / ctx cancellation / malformed line skipping)
- Baidu live-API integration tests now skip when the environment is unavailable (network/auth/quota/empty result), preventing `go test ./...` from failing on external dependency outages

## v2.13.0 — 2026-07-19

### Changed
- **Baidu AI search model optional**: free Baidu search when `baidu.model` is empty (no LLM cost); LLM-powered search only when a model name is explicitly set; `enable_ai_search` stays `true` by default
- **Upgraded go-webfetch to v0.2.0**: cleanfetch engine inherits TLS fingerprint spoofing (tls-client Chrome 131) + retry backoff + system proxy support for better anti-bot capabilities

### Added
- cleanfetch new config fields: `use_system_proxy` (default false) and `max_retries` (default 3)

## v2.12.0 — 2026-07-15

### Added
- **`apipool` search mode**: new API Key pool rotation mode, Baidu AI Search + Tavily + Exa concurrent dedup
  - Load balancing: provider selected first (round-robin), then SK rotated within that provider (KeyPool)
  - Baidu web search auto-participates as key-free fallback engine
  - Config: `mode: apipool`
- **Baidu AI Search endpoint**: new `chat/completions` intelligent search API (`baidu_ai.go`), returns LLM-generated answers + reference sources
  - `baidu.enable_ai_search` controls endpoint selection (default `true` = AI search, `false` = legacy web search)
  - Supports `model` (default `ernie-4.5-turbo-32k`), `search_source` (default `baidu_search_v2`), `enable_reasoning`, `enable_deep_search`, `search_mode` configs
- **API Key multi-key rotation (KeyPool)**: `baidu`/`tavily`/`exa` all support `sk_list` multi-key rotation
  - `sk_list` takes priority when non-empty; falls back to `api_key` as single-element list
  - KeyPool is thread-safe with round-robin rotation
  - Supports key invalidation (`MarkInvalid`), auto-recovers after 30 minutes
  - When all keys are invalid, degrades to the earliest-recovering key

### Changed
- `baidu` mode now uses AI search endpoint by default (`enable_ai_search: true`), configurable to switch back to legacy `web_search`
- `hybrid` mode Baidu engine also uses `enable_ai_search` config for endpoint selection
- `NewBaiduSeach`, `NewTavilySearch`, `NewExaSearch`/`NewExaSearchWithResults` constructors changed to accept `*KeyPool` parameter
- `lookbackDaysToRecency(0)` fixed to return `semiyear` (default) instead of `day`

## v2.11.0 — 2026-07-13

### Added
- **Exa Web Search API engine**: new Exa general search with `type: auto` automatic type selection, `highlights` summary extraction, and `excludeDomains` domain filtering
  - `mode=exa` for standalone Exa; `mode=hybrid` auto-includes Exa in mixed search
  - Config: `exa.api_key` (env `EXA_API_KEY`), `exa.num_results` (default 5), `exa.lookback_days` (default 90)
- **API engine time range config**: all API engines (Tavily, Baidu Qianfan, Exa) now support the unified `SearchTimeRanger` interface for time-filtered search results
  - Tavily: maps to `time_range` parameter (day/week/month/year)
  - Baidu Qianfan: maps to `search_recency_filter` parameter (day/week/month/semiyear/year)
  - Exa: maps to `startPublishedDate` / `endPublishedDate` date range
- **smartsearch tool time_range parameter**: new `time_range` parameter (in months) for dynamic search time range control, defaults to 3 months
  - Example: `time_range=1` for last month, `time_range=6` for last 6 months, `time_range=12` for last year
- New `SearchTimeRanger` optional interface; engines with time range support implement it automatically
- New `HybridSearchImpl.SearchRawWithTimeRange`, passes time range through to supporting sub-engines
- New Exa, Tavily, Baidu Qianfan integration tests (API keys stored in `config.test.yaml`, gitignored)

### Changed
- `config.example.yaml` mode comment now includes `exa` mode description
- Baidu Qianfan `search_recency_filter` changed from hardcoded `semiyear` to configurable, default unchanged

## v2.10.0 — 2026-07-12

### Added
- **DuckDuckGo search engine**: new DuckDuckGo general search (requires proxy), `html.duckduckgo.com/html/` POST + goquery parsing, auto-joins engine/hybrid modes
- **HEAD pre-check for large files**: cleanfetch sends HEAD request to check Content-Length before fetching, rejects if exceeds threshold (default 10MB, configurable via `max_fetch_size_mb`)
- **DNS rebinding protection**: cleanfetch resolves target domain DNS before fetching, checks all IPs against private/internal ranges, forms dual protection with go-webfetch's BlockPrivateIP
- **Jina Reader DNS protection enhancement**: `isPrivateHost()` now includes DNS resolution check, fixes bypass risk of pure string matching

### Changed
- **Google engine disabled by default**: Google search blocked by anti-bot mechanisms (TLS fingerprint + JS Challenge), defaults to `google.enabled: false`, needs explicit enable
- `CleanFetchConfig` added `MaxFetchSizeMB` field (default 10)
- `Config` added `DuckDuckGoConfig` and `GoogleConfig` structs

### Fixed
- **Google anti-bot detection enhancement**: `detectSorry()` adds JS Challenge page recognition (`/httpservice/retry/enablejs`, `SG_SS`)
- **Google parsing defense**: `parseResults()` adds `div#rso`/`div#search` container pre-check, returns empty for non-search-result pages
- **Google parsing strategy enhancement**: added SearXNG-style `a[data-ved]:not([class])` selector as primary parsing path, `div.g` as fallback

## v2.9.0 — 2026-07-12

### Added
- **MinerU AI-enhanced PDF parsing**: `pdf_parser` tool integrates [MinerU](https://mineru.net) document parsing platform, supporting intelligent table/formula/multi-column/image recognition
  - **Dual API mode with automatic switching**:
    - With Token → Standard API (`/api/v4`), supports remote URL input, ≤200MB/200 pages, ZIP output with Markdown + JSON
    - Without Token → Agent Lightweight API (`/api/v1/agent`), supports local file signed upload, ≤10MB/20 pages, Markdown output
  - **Local files prioritize MinerU**: Agent API auto-signed-uploads local PDFs, silently falls back to local parsing (go-webfetch) on failure
  - **Remote URLs prioritize MinerU**: Standard API parses remote URLs, falls back to local webfetch on failure
  - **Friendly error handling**: API error codes translated to Chinese prompts; raw errors only logged, never exposed to clients
  - Config: `mineru_token` (env `MINERU_TOKEN`), `mineru_model` (pipeline/vlm), `mineru_ocr`, `mineru_formula`, `mineru_table`, `mineru_lang`
- New `pkg/mineru/` package: MinerU API client implementation + unit tests + integration tests

### Changed
- `PDFParserConfig` extended with MinerU fields, new `MinerUEnabled()`, `GetMinerUModel()` helper methods
- `webfetch.Fetcher` auto-detects MinerU config during initialization and creates client
- `pdf_parser` MCP tool description dynamically shows MinerU enhancement status

## v2.8.0 — 2026-07-11

### Fixed
- **cleanfetch system proxy auto-detection**: fixed cleanfetch being unable to access overseas sites, now supports automatic system proxy detection

## v2.7.0 — 2026-06-25

### Added
- **Cache explicit toggle**: `CacheConfig` adds `cache.enabled` field (`*bool`), supports explicit cache enable/disable
  - Not set → judge by `storage_path` presence (backward compatible)
  - Explicit `false` → force disable cache (ignores `storage_path`)
  - Explicit `true` → force enable cache
- **English documentation**: added `README.EN.md`, `docs/config.en.md`, `docs/api.en.md`, `CHANGELOG.en.md` with language switch links at the top of each document
- Added `CacheEnabled()` unit tests (6 cases covering all branches)

## v2.6.0 — 2026-06-24

### Added
- **SmartSearch score filtering**: per-engine `min_score` / `max_size`, global `max_size`, `show_meta` controls source and score display
  - Engine returns score: filter by `min_score`, keep `max_size` results
  - Engine returns no score: ignore `min_score`, take `min(max_size, ⌈global_max_size / engine_count⌉)`
  - Global `max_size`: with scores → sort by score and truncate; without scores → round-robin distribution across engines
  - `show_meta` controls whether engine source and relevance score appear in output (default true)
- **API engine naming distinction**: Tavily → `tavily_api`, Baidu Qianfan → `baidu_api`; Baidu web search keeps `baidu`
- Engine `Name()` method unified into `SearchInf` interface

## v2.5.0 — 2026-06-03

### Added
- **System proxy auto-detection**: reads Windows registry (`ProxyEnable` / `ProxyServer`) and environment variables (`HTTP_PROXY` / `HTTPS_PROXY`) by default; Clash, V2RayN and similar proxy software work automatically without manually configuring `proxy.enabled` or restarting the service
  - `pkg/proxy/sysproxy.go` — cross-platform system proxy detection (Windows registry + WinHTTP + env vars)
  - `pkg/proxy/detector.go` — background polling detector, 30s cycle for proxy change detection with callbacks
  - `pkg/proxy/proxy.go` — `DynamicProxyTransport` request-level dynamic proxy resolution, resolves proxy endpoint per request
- **Jina Reader no longer depends on proxy.enabled**: configure `jina.api_key` to enable; proxy auto-detected by system
- **Global rate-limit retry**: all HTTP clients handle 429 responses automatically, read `Retry-After` header and wait before retrying (max wait 5s, returns 429 directly on limit exceeded)
- **arXiv engine rate limiting**: built-in 1 req/s limiter (arXiv official recommendation), waits on limit rather than triggering 429

### Changed
- **Engine initialization refactored**: Google, Semantic Scholar, Google Scholar always initialize (unless explicitly disabled via `disable_*`), proxy resolved dynamically at request level, toggling proxy no longer requires restart
- **Jina Reader removed proxy.enabled gate**: `NewFromConfig` only checks `jina.api_key`, proxy resolved by `ProxyResolver` dynamically
- **Google engine HTTP client**: changed from static `http.ProxyURL` to `DynamicProxyTransport`, resolves proxy at request time
- **Academic engine HTTP client**: changed from `proxy.NewHTTPClient(endpoint)` to `proxy.NewDynamicHTTPClient(resolver)`, supports runtime proxy switching; domestic engines also use retry-enabled client
- **Test URL updates**: `TestFetchWebPage` / `TestCleanFetch_WebFetchSuccess` test URLs changed from `arthurchiao.art` (unreachable) to `wmyskxz.cn`

### Backward Compatibility
- `proxy.enabled: true` + `proxy.endpoint` still works (explicit proxy mode)
- `proxy.enabled: false` still works (explicit proxy disable)
- `proxy.enabled` not set: behavior changed from "no proxy" to "auto-detect system proxy"

### New Files
- `pkg/proxy/sysproxy.go` — system proxy detection core logic
- `pkg/proxy/sysproxy_windows.go` — Windows registry + WinHTTP detection implementation
- `pkg/proxy/sysproxy_other.go` — non-Windows platform placeholder (env vars only)
- `pkg/proxy/detector.go` — background proxy change detector

## v2.4.0 — 2026-06-02

### Added
- **Baidu web search engine**: implemented by referencing SearXNG baidu.py, uses `tn=json` JSON API to directly fetch Baidu search results, no API key required
  - `mode=baidu` uses as primary engine when no SK; SK failure auto-falls back to web search
  - `mode=engine` searches concurrently with Bing by default
  - `mode=hybrid` automatically participates in mixed search
- **Google search engine**: implemented by referencing SearXNG google.py, parses Google search results from HTML, requires proxy
  - Auto-enables when `proxy.enabled=true`, supports CAPTCHA detection, CONSENT cookie bypass
  - `mode=engine` / `mode=hybrid` automatically joins concurrent search when proxy enabled
- **Global rate limit config**: new `rate_limit` section (`per_sec` / `per_min`), applies uniformly to all search engines (default 3/s, 60/min)

### Changed
- **`engine` mode engine combination**: from Bing-only to Baidu web search + Bing concurrent (Google joins when proxy enabled)
- **`hybrid` mode Baidu strategy**: with SK uses `BaiduWithFallback(SK, web search)`, SK failure auto-falls back; without SK uses web search directly
- **`baidu` mode enhanced**: without SK no longer falls back to Bing, uses Baidu web search engine instead
- **Rate limit defaults increased**: all engines default 3/s, 60/min (was Bing 1/s, 20/min)
- Bing rate limit config migrated from `bing.per_sec` / `bing.per_min` to global `rate_limit` section

### New Files
- `pkg/baidu/` — Baidu web search engine (engine + opts + 15 unit tests)
- `pkg/google/` — Google search engine (engine + opts + 17 unit tests)
- `pkg/search/engine_adapter.go` — generic engine adapter (antirobot.Engine → SearchInf)
- `pkg/search/baidu_fallback.go` — Baidu SK fallback wrapper

## 2026-05-28

### Added
- **cleanfetch enhanced web fetch**: integrates `go-webfetch` library, fetches web content without proxy, auto-falls back to Jina Reader on failure (requires proxy)
  - `cleanfetch.enabled` controls switch (default false, old configs don't enable)
  - Large content auto-stored to temp files, configurable output directory, TTL, inline thresholds
- **pdf_parser PDF parsing tool**: converts local PDF files to Markdown (`pdf_parser.enabled` controls, default false)
- **hybrid mode Bing mixed search**: Bing as native engine searches concurrently with API engines (Baidu/Tavily) in hybrid mode

### Changed
- cleanfetch tool now only needs `cleanfetch.enabled: true` to use, no longer requires proxy and Jina API key
- Go version upgraded to 1.26 (go-webfetch dependency requirement)

## 2026-05-26

### Added
- **Windows auto-start**: `install` / `uninstall` commands, uses COM API (ole32.dll) to create shortcuts, no PowerShell dependency
- **PubMed academic engine**: authoritative biomedical literature database, direct access from China
- **Google Scholar academic engine**: all-discipline academic search, requires proxy
- **MCP tool split**: `smartsearch` (general search) + `academicsearch` (academic search) as separate tools; `academicsearch` supports `engines` / `time_range` / `page` parameters
- **Academic search parallelization**: multi-engine concurrent requests, results deduplicated by URL + grouped normalized sorting
- **BingFallback config**: `academic.bing_fallback` controls whether to use Bing as fallback for academic search
- **proxy config**: only overseas academic engines (Semantic Scholar, Google Scholar) use proxy
- **CI auto-release**: GitHub Actions workflow, auto-builds linux/windows binaries and publishes Release on tag push, with SHA256 checksums

### Refactored
- **Extracted server package**: `RunServer`, admin handlers, reference count logic extracted from `cmd/main.go` to exportable `server` package, supports embedding as Go module
- **Academic engine independent modules**: new `pkg/academic` (6 engines independently implemented) and `pkg/antirobot` (shared engine framework: Engine interface, Searcher orchestrator, rate limiter)
- **Bing package slimmed**: `pkg/bing` retains only Bing general search engine + anti-bot logic

### Documentation
- New [docs/api.md](docs/api.md): Go Module API and HTTP API complete documentation
- New [docs/configuration.md](docs/configuration.md): config reference, defaults quick reference, environment variable overrides
- README fully rewritten: simplified structure, feature highlights, operations reference, troubleshooting guide

## 2026-05-23

### Added
- **cleanfetch web fetch tool**: obtains clean web content via Jina Reader API for specified URL, reduces anti-bot blocking risk
  - Only registers when `jina.api_key` is configured, doesn't affect existing features
  - Returns clear Chinese prompts for common HTTP errors (403/404/429 etc.)
  - SSRF protection: URL protocol validation, internal address blacklist
  - Client timeout (30s) to prevent goroutine leaks

### Optimized
- **Academic search result enhancement**: preserves paper metadata (author, DOI, type), auto-distinguishes papers and web results during formatting
- **Cache system improvements**:
  - Supports `academic` parameter distinction, prevents academic/non-academic cache mixing
  - Database auto-migration, backward compatible with old cache
  - Query optimization: two-step query fully utilizes indexes
- **Site blocking unified**: `black_list_host` and `bing.blocked` auto-merged, SearXNG backend synchronized
- **String concatenation optimization**: `MergeContent` uses `strings.Builder`, complexity reduced from O(n²) to O(n)
- **Sorting optimization**: `HybridSearchImpl` bubble sort replaced with `sort.Slice`

### Fixed
- Academic search failure no longer silently falls back to general search, returns clear error message
- Tavily search correctly uses `exclude_domains` for site filtering
- `describeHTTPError` uses `fmt.Sprintf` instead of unnecessary `fmt.Errorf`

---

## 2026-05-20

### Added
- `smartsearch` tool auto-removes `intent` parameter when LLM summary not enabled, saving client context tokens
- MCP service adds 30s heartbeat + 5min idle session auto-cleanup
- HTTP Server adds timeout config (ReadHeader 10s / Read 60s / Idle 120s)
- Async summary goroutine adds panic recover

### Fixed
- Dockerfile missing startup parameter causing container to exit immediately

---

## 2026-05-15

### Added
- `engine` search mode: no API key needed, uses Bing general search + academic search engines
- Academic search engine integration: arXiv, Crossref, OpenAlex, Semantic Scholar
- MCP tool adds `academic` parameter
- `black_list_host` site blocking config (applies to Bing and Tavily)

### Optimized
- LLM summary prompts: proactively filters low-quality content, merges duplicate results, preserves key original text with citation markers

---

## 2026-05-01

### Added
- Tavily Search API support
- LLM summary support (recommend using fast models)
- SQLite cache management

---

## 2026-04-15

### Initial Version
- Baidu Qianfan AI Search API support
- Basic MCP service framework
