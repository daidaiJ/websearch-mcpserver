# API Documentation

[English](api.en.md) | [中文](api.md)

## Table of Contents

- [Go Module API (server package)](#go-module-api-server-package)
- [HTTP API](#http-api)
  - [MCP Endpoint](#mcp-endpoint)
  - [Observability Endpoint](#observability-endpoint)
  - [Admin Endpoints](#admin-endpoints)

---

## Go Module API (server package)

External projects can embed this project as a Go module and manage the MCP service lifecycle through the `server` package.

### Install

```bash
go get websearch/server
```

### Types

```go
// Server encapsulates the MCP service lifecycle management.
type Server struct { ... }
```

### Functions

#### `New`

```go
func New() *Server
```

Creates a new Server instance with internal reference count and shutdown channel initialized.

#### `(*Server) SetRefCount`

```go
func (s *Server) SetRefCount(n int32)
```

Sets the initial reference count, typically `1` on first start.

#### `(*Server) RefCount`

```go
func (s *Server) RefCount() int32
```

Returns the current reference count value.

#### `(*Server) Run`

```go
func (s *Server) Run(conf config.Config, onListening ...func()) error
```

Full startup flow: initializes search engine, MCP routes, Admin routes, cache cleanup goroutine, then listens on the port (default `127.0.0.1:8338`) and blocks until `SIGINT`/`SIGTERM` signal or reference count reaches zero. `onListening` callbacks run only after the listener is bound (e.g. write the PID file); a listen failure (e.g. port in use) returns an error instead of panicking. On exit, performs graceful shutdown (stop cache cleanup → HTTP Shutdown → close WebFetch → close SQLite → clean PID file).

Suitable for CLI or standalone deployment scenarios.

#### `(*Server) Handler`

```go
func (s *Server) Handler(conf config.Config) http.Handler
```

Only initializes components and returns an `http.Handler` with all routes registered, **without starting the HTTP Server**.

Suitable for embedding scenarios — the caller creates its own `http.Server`, reusing existing port, TLS config, or middleware stack.

**Embedding boundary**: initialization is eager; `Run` returns search-engine/cache construction failures as errors, while `Handler` still panics (fail-fast at startup), so embedded callers should validate config first or recover at the boundary and return their own error. Assembly uses package-level singletons and is designed for one instance per process; multiple `Server` values share the same components, so run separate processes for multiple instances. `Run` returns an error for listen failures and does not panic.

### Usage Examples

#### Option 1: Full Hosting (CLI / Standalone)

```go
package main

import (
    "websearch/pkg/config"
    "websearch/server"
)

func main() {
    conf, _ := config.Load("config.yaml")
    srv := server.New()
    srv.SetRefCount(1)
    srv.Run(*conf)
}
```

#### Option 2: Embed in Existing HTTP Server

The embedded handler uses the same quota ledger as the standalone HTTP server. Run one WebSearch MCP instance per process. After the host stops accepting requests and drains in-flight requests, call `srv.Close()` to release the server resources.

```go
package main

import (
    "context"
    "net/http"
    "os"
    "os/signal"
    "time"

    "websearch/pkg/config"
    "websearch/server"
)

func main() {
    conf, _ := config.Load("config.yaml")

    srv := server.New()
    mux := http.NewServeMux()
    mux.Handle("/", srv.Handler(*conf))

    // Register custom routes
    mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
        w.Write([]byte("ok"))
    })

    httpSrv := &http.Server{
        Addr:    ":9000",
        Handler: mux,
    }

    go httpSrv.ListenAndServe()

    quit := make(chan os.Signal, 1)
    signal.Notify(quit, os.Interrupt)
    <-quit

    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    // If shutdown times out, the host handles any remaining requests.
    if err := httpSrv.Shutdown(ctx); err == nil {
        _ = srv.Close()
    }
}
```

---

## HTTP API

### MCP Endpoint

| Property | Value |
|----------|-------|
| Path | `POST /mcp` |
| Protocol | [MCP Streamable HTTP](https://modelcontextprotocol.io/specification/2025-03-26/basic/transports#streamable-http) |
| Content-Type | `application/json` |

MCP clients use this endpoint for protocol handshake, tool listing, and tool invocation. See [MCP Specification](https://modelcontextprotocol.io/) for protocol details.

#### Tool List

| Tool | Description | Parameters |
|------|-------------|------------|
| `smartsearch` | Web search | `query` (one of `query`/`queries`), `queries` (batch, up to 5), `intent` (optional, when LLM is enabled), `time_range` (optional, months; default 3), `depth` (`fast`/`balanced`/`deep`), `sources` (`web`/`academic`), `max_chars` (shared body budget), `fetch_top_n` (optional: omitted → same as before, only engine/provider-provided content (server default 0, configurable), 0 = title+snippet+URL only, 1-5 = obtain page-original text for top N — API engines use the fast path, web engines fetch internally, anti-bot blocks are annotated; the total body-fetch budget is controlled by `smartsearch.fetch_top_n_timeout_sec` (default 20s, configurable) and shared by batch queries), `include_domains`/`exclude_domains` (optional, up to 20 entries each; host suffix match including subdomains, exclusions win, applied before body fetching and truncation, web only) |
| `academicsearch` | Academic paper search (arXiv / Crossref / OpenAlex / PubMed / Europe PMC / DBLP / DOAJ, etc.) | `save_pdf` (verified archive; saved under `cleanfetch.file_output_dir`/`academic/`), `mineru_pages` (explicit pages uploaded only with `save_pdf`), `author` and `year` (with an exact title for DOI-free discovery), `fulltext` (discover public sources, omit `engines`), `query` (required; a DOI or arXiv id can be passed directly for single-paper lookup, ignoring `time_range`/`page` but respecting enabled sources and requested `engines`), `engines` (optional), `time_range` (optional: `year`/`month`/`week`/`day`), `page` (optional) |
| `cleanfetch` | URL fetch returns Markdown, or reads saved bodies; always registered | `url`/`urls` (fetch, deduplicated up to 5, requires `cleanfetch.enabled=true`); or `result_ref` with `offset` (default 0) and `limit` (default/0 = 4096, maximum 8192); mutually exclusive modes, paging fields only for references |
| `pdf_parser` | PDF parsing and local precise archival | `path` (PDF path/URL or existing local package), `pages` (original pages), `task_ref` (resume, mutually exclusive with other inputs except wait/project), `wait_seconds` (0–1800), `output_dir` (optional local package directory). With a MinerU token, local PDFs default to whole-document archival in a same-name `.mineru/` beside the source, bounded per call by the page budget. Reuses saved pages/tasks and persists Markdown, images and original ZIPs. Remote PDFs and text extraction without a token retain the default first 20 pages. Remote PDFs entering cloud OCR first probe the PDF header with a 1 KiB Range request and download the whole file only for a local crop or text fallback. With `llamaparse.token`, local scans and remote PDFs join cloud OCR in `ocr_providers` order; users set a monthly limit with `llamaparse.monthly_credits`. |
| `file_search` | Local file quick search over the Everything index (read-only, Windows only) | `query` (required, Everything syntax), `folder` (optional directory scope, Git Bash `/d/code/ai` style accepted), `match_case`/`whole_word`/`match_regex`/`match_diacritics` (optional native filters), `max_results` (default 10, hard cap 20), `page` (page number, default 1), `sort`/`descending`, `exclude` (optional NOT terms), `min_alignment` (optional, overrides the server-side alignment threshold), `time_format` (`datetime`/`iso`/`filetime`) — no enabled switch: registered when the lazy probe of `everything.url` at first MCP client connection succeeds, hidden otherwise; Windows only, not recommended on Linux distributions unless WSL pointing at the Windows host; the `everything.roots` whitelist forcibly scopes searches, and second-stage filtering (alignment re-ranking / noise demotion / threshold) keeps weak matches out of the context |

Local archival uploads selected pages to MinerU even when OCR fallback is off. Its package survives temporary `result_ref` expiry; call again with the PDF/package path to obtain a fresh reading reference. An unwritable package directory fails before upload. Agents can inspect and reuse older Markdown without calling the parser. Remote PDFs check the file header before cloud OCR, so non-PDF responses such as HTML login pages fail before parsing. Verified originals saved by `academicsearch(save_pdf=true)` live under `cleanfetch.file_output_dir/academic/` (default: a `fetchdata/academic/` directory beside the exe) and are likewise not removed by temporary-file cleanup.

#### Response Behavior

Local `pdf_parser.path` values must be visible to the service process. Docker can only read container or mounted paths, not host drive paths returned by `file_search`. Responses identify the actual PDF parser. When a Token and the MinerU remote switch are enabled, both `.pdf` and strict `arxiv.org/pdf/<id>` endpoints qualify. Text extraction uses upstream go-webfetch and may contain joined words, encoding artifacts or missing layout. Check readability for the task; use public HTML, another extractor or MinerU when missing content affects the conclusion. LlamaParse credentials are configured server-side; the tool never accepts keys. A provider whose monthly ledger is exhausted is skipped before any request and the next configured provider is tried.

`pdf_parser` also accepts `wait_seconds` (0-1800, default 300 per new job) and `task_ref` (`standard:<task_id>` / `batch:<batch_id>` / `agent:<task_id>`). Omit `path/pages` when resuming. By default it queries once, returning status for pending jobs and retrieving completed results without resubmission. Timeout retains the last state and known page progress. Polling backs off from 2 to at most 30 seconds. Credentials remain in server configuration.

One `cleanfetch` call is bounded by `cleanfetch.total_timeout_sec` (default 20s); each URL also has its own `cleanfetch.timeout_sec` budget and runs concurrently, and on timeout or client cancellation the completed portion is returned with the executed chain logged per stage.

When the client sets `_meta.progressToken`, multi-item fetches first publish the fixed list over `notifications/progress` (`fetch_top_n`: search snippets and scores; batch `cleanfetch`: URL list), then each completed item's body, character count and score in completion order. Progress bodies above 32KB are written to `cleanfetch.file_output_dir` and the progress item carries `file_path` to the complete file. The final tool result still contains the complete set, so clients that ignore progress lose nothing.

`cleanfetch` rejects title-only and standard skip-navigation shells. Eligible failures use Jina's content mode; 404/410, security blocks and cancellation do not trigger fallback. Dynamic pages can still fail to yield a body, which is reported explicitly rather than treated as successful content. When redirects are followed, a final-URL line is added before the body; `result_ref` records the same value as `source_url`.

All four tools share a unified response contract (full details in [docs/search.en.md](search.en.md#response-behavior--reliability)):

- The response ends with a structured failure list (engine / failure kind `timeout`·`rate_limit`·`challenge`·`off_topic`·`error` / short reason), so empty results are explainable; the list is exempt from any budget or dump trimming, and sparse results (≤3) carry filter diagnostics
- The request context flows through to every engine, so a client disconnect stops the wait; `smartsearch.engine_timeout_sec` (default 10s) is a per-engine soft timeout — a timed-out engine is reported as `timeout` in the failure list while other engines still return results
- Result dates carry a `date_source` provenance state; response headers include `retrieved_at` / `cache_age_seconds` and a fixed `usage_note`
- Oversize search results retain provenance, counts, candidate titles/URLs/sources/short excerpts and `result_ref`; saved webpage/PDF bodies also provide a reference. Use MCP to read the body without client access to container files
- Other tools share a unified 32768-character text limit; oversized output is saved to the same `search-*.md` files with `result_ref` plus head/tail previews, falling back to inline text if persistence fails
- The same endpoint mounts read-only Resources `search://capabilities` and `search://health` (no tool slots, no secrets; `mcp_resources` disables them)
- Tool schemas keep the internal `project` attribution parameter by default; with `mcp_project_param: false` it is hidden everywhere and attribution reads the `X-WebSearch-Project` request header

#### Reading Long Results

`cleanfetch` is always registered. `cleanfetch.enabled=false` disables only URL fetching, not saved-body reads. `result_ref` cannot be mixed with `url`/`urls`; URL mode rejects `offset`/`limit`. Existing URL and batch calls remain compatible.

Pass the returned `result_ref` unchanged as `cleanfetch.result_ref`, starting at `offset=0`. Output fields are `ref`, `content`, `offset`, `next_offset`, `total_chars`, `truncated`, `eof`, and `content_type`, plus `source_url` (final URL after redirects), `status_code` (error statuses only), `fetched_at` (RFC3339 UTC), and `parse_engine` (PDF backend; omitted for non-PDF results) when known. `content_type` is `markdown` (web/JSON/plain text) or `pdf`. Each result in a batch is stored in its own file, so one expired `result_ref` does not affect the others. Empty optional fields are omitted. The response is provided as both JSON text content and structured content. Continue with `next_offset` until `eof=true`. `total_chars` and offsets count Unicode code points, not bytes or lines; `truncated` means more body follows. Out-of-range offsets, negative values and `limit>8192` are errors.

Every tool text result is prefixed with an untrusted-content security notice, and external page/paper/PDF text is treated as data. Tool registrations carry read-only annotations. `/mcp` rejects cross-origin browser requests; native clients that send no `Origin` are unaffected.

References are random process-local capabilities, independent of MCP sessions and `project`, subject to endpoint authentication. They grant access only to the referenced service-generated file. Saved files are created exclusively by the upstream library, with the timestamp, title and URL hash in the filename, so concurrent same-second batches with the same title cannot overwrite each other. Search references last at most 7 days; ordinary fetches use `cleanfetch.file_ttl` (default 24 hours), with expiry in the notice. Restart, cleanup or detected identity/size/modification-time changes yield `result_unavailable`; repeat the original tool call. The output directory requires a trusted host; checks do not defend against writers deliberately preserving metadata. Temporary file notices are not persisted or reused from old caches. Ordinary long search cache hits generate fresh files and references. Successful summaries retain saved-body references. These are not permanent citations, paths, or MinerU `task_ref` values.

Saved enriched content is identified by structured state, not by file-path wording in the body. Web cache keys use `web:v3:`; older entries are not reused and retain their existing TTL. The first lookup may be a cold-cache request; academic caching is unchanged. Summary progress notifications are batched by `llm.summary_progress_interval` (default 1s); each message carries the text accumulated since the last push.

#### Client Config Examples

**Claude CLI**
```bash
claude mcp add --transport http websearch-mcp http://localhost:8338/mcp
```

**Config file** (`.claude.json` / `mcp.json`)
```json
{
  "mcpServers": {
    "websearch-mcp": {
      "type": "http",
      "url": "http://localhost:8338/mcp",
      "timeoutMs": 5000
    }
  }
}
```

---

### Observability Endpoint

| Property | Value |
|------|-----|
| Path | `GET /metrics` |
| Content-Type | `text/plain; version=0.0.4; charset=utf-8` |

Read-only aggregates in Prometheus / OpenMetrics text format. In-process metrics are always available: in-flight HTTP requests, process uptime, goroutine count, heap-allocated bytes and `websearch_telemetry_enabled`. MCP tool calls (by tool name) and search provider calls (by provider name) with request, success/failure, cache-hit counts and latency buckets are aggregated by in-process counters; scraping `/metrics` does not read back SQLite, and the counters accumulate from process start and reset at day rollover. The telemetry store only persists dashboard history (sanitized metadata; queries are stored as hashes and keywords only; no URLs, raw text or secrets), and nothing is actively probed.

- Business counters do not require the dashboard and appear as soon as calls are recorded; `websearch_telemetry_enabled` only reports whether SQLite-backed telemetry persistence is enabled (`dashboard.enabled: true` gives 1, disabled gives 0).
- Read-only and independent of the write guard; accepts `GET` / `HEAD` only.
- Example: `curl -s http://127.0.0.1:8338/metrics`

---

### Admin Endpoints

Admin endpoints only allow local access (`127.0.0.1` / `::1` / `localhost`). Remote requests return `403 Forbidden`.

#### `POST /__admin/refcount`

Modify reference count. When count reaches zero, triggers graceful service shutdown.

**Request Body**
```json
{ "delta": 1 }
```

| Field | Type | Description |
|-------|------|-------------|
| `delta` | `int` | Change amount, positive to increase, negative to decrease |

**Response**
```json
{
  "ref_count": 2,
  "message": ""
}
```

When count reaches zero:
```json
{
  "ref_count": 0,
  "message": "refcount reached zero, server will shutdown gracefully"
}
```

---

#### `GET /__admin/status`

Query current reference count.

**Response**
```json
{
  "ref_count": 1
}
```

---

#### `POST /__admin/shutdown`

Request immediate graceful shutdown (ignores reference count).

**Response**
```json
{ "message": "shutdown requested" }
```
