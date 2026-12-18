# Extension Guide: Custom MCP Upstreams and Search Providers

> For contributors and embedders adding external sources without touching core routing/orchestration. Chinese version: [extending.md](extending.md).
> For package responsibilities and call chains see [developers.en.md](developers.en.md); for configuration see [configuration.en.md](configuration.en.md).

## 1. Design Principles

- **Compile-time extensions**: extend through Go package imports plus registration functions / constructor options; no runtime plugins or dynamic scripts.
- **Reuse existing pipelines**: a registered upstream joins `mcphub`'s rotation, cooldown, key rotation, proxy handling, and time-range reporting; an injected custom provider keeps the MCP tool layer (schemas, response budget/spill, cache, formatting, time-range notice).
- **Reuse existing contracts**: `pkg/search/core` already defines `SearchInf` and the optional interfaces (`ContextSearcher`, `SearchTimeRanger`, `ContextTimeRanger`, `TimeRangeResultReporter`). Extension packages do not introduce parallel interfaces.
- **i18n for user-visible copy**: new errors/logs use `pkg/i18n` locale keys maintained in zh/en pairs and verified with `go test ./pkg/i18n/`.
- **Examples are tests**: every example under `examples/` ships `httptest` / mock-MCP cases and is covered by `go build ./...` and `go test ./...`.

Two lightweight extension points exist today. The core-package / feature-package split refactor is deferred, and the pure-config upstream DSL in `docs/mcphub-custom-upstream-design.md` is not enabled yet.

## 2. Extension Point 1: Register a Custom MCP Upstream with `mcphub`

Use this when an existing HTTP(S) Streamable HTTP MCP search/fetch service should participate in `mode: mcphub` cascading.

### 2.1 API

```go
mcphub.RegisterUpstream(name string, u mcphub.Upstream) error
mcphub.UnregisterUpstream(name string) bool
mcphub.KnownServer(name string) bool // built-in presets + registered upstreams
```

`mcphub.Upstream` fields:

| Field | Required | Notes |
|-------|----------|-------|
| `URL` | yes | `http` / `https` Streamable HTTP MCP endpoint |
| `SearchTool` | yes | Search tool name (all current upstreams must support search) |
| `FetchTool` | no | Fetch tool name; `cleanfetch`'s MCP fetch chain uses upstreams that declare it |
| `ResultEngine` | no | `SearchResult.Engine` source label; defaults to `<name>_mcp` |
| `AuthHeader` / `AuthPrefix` | no | Auth header sent when configured `api_key` / `sk_list` keys are rotated (e.g. `Authorization` + `Bearer `) |
| `Proxy` | no | `*mcphub.ProxyMode` (`ProxyDirect` / `ProxyPrefer` / `ProxyRequire`); `nil` defaults to `ProxyPrefer` (use a proxy when available, direct otherwise) |
| `SearchArgs` | no | `func(query string, max int) map[string]any`; defaults to `{"query": query}` |
| `SearchTimeArgs` | no | `func(query string, max, lookbackDays int) map[string]any`; **non-nil declares time-filter support**, so `time_range` is forwarded and counted as applied |
| `FetchArgs` | no | `func(rawURL string) map[string]any`; defaults to `{"url": rawURL}` |
| `ParseSearch` | yes | `func(res mcphub.ToolResult, max int) ([]core.SearchResult, error)`; `ToolResult{Structured map[string]any, Text string}` (structured content first) |
| `ParseFetch` | required with `FetchTool` | `func(res mcphub.ToolResult) (string, error)` |

Rules:

- `name` is trimmed and lowercased; it must be non-empty and must not collide with built-in presets (`parallel` / `anysearch` / `exa` / `firecrawl`) or another registered upstream. Duplicate registration returns an error (`UnregisterUpstream` is available for tests).
- Registering typically happens in the extension package's `init()` (like `database/sql` drivers). `newHub` snapshots the descriptor when constructing a server, so unregistering later does not affect existing `Hub`s and concurrent registration never exposes half-updated state on the request path.
- Wrap empty parse results with `mcphub.ErrEmptyResults` to trigger the existing empty-result cooldown. Empty `Engine` fields are filled with `ResultEngine`; extra results beyond `max` are truncated by the Hub.
- Config `requires_proxy` overrides `Upstream.Proxy`: `true` hard-requires a proxy (skipped without one), `false` forces direct. `api_key` / `sk_list` rotation still works.
- Any binary that references a registered upstream in config (including dashboard source validation and diagnostics) must import the registering package; otherwise startup/diagnostics report `unknown_server`.

### 2.2 Configuration

```yaml
mode: mcphub
mcp_hub:
  servers:
    - name: youcom       # name registered by the extension package
      enabled: true
      requires_proxy: true
    - name: parallel
```

Once `mcp_hub.servers` is configured explicitly, the default four presets are not filled in automatically; list every upstream in the desired rotation order.

### 2.3 Example Package

`examples/youcom-hub` registers You.com's free MCP endpoint (`https://api.you.com/mcp/free`, tool `you-search`) as upstream `youcom`:

- `init()` calls `mcphub.RegisterUpstream("youcom", NewUpstream(...))`; blank-import it from your entry point.
- `SearchArgs` sends `query` / `count` / `extraction`; `SearchTimeArgs` adds `freshness` (`day`/`week`/`month`/`year`).
- `ParseSearch` accepts both `structuredContent` and JSON text, merges `results.web` / `results.news`, and deduplicates URLs.
- Tests spin up a mock Streamable HTTP MCP server with the go-sdk and exercise the real `mcphub.New` call chain.

See [examples/youcom-hub/README.md](../examples/youcom-hub/README.md) for details.

## 3. Extension Point 2: Custom Primary Search Provider

Use this to talk to a search API directly (not over MCP) and replace or complement the primary search implementation.

### 3.1 Contract

Implement `core.SearchInf`:

```go
type SearchInf interface {
	Name() string
	Search(query string) (string, error)
	SearchRaw(query string) ([]SearchResult, error)
	MergeContent(query string, results []SearchResult) (string, error)
}
```

Recommended optional interfaces (all in `pkg/search/core`):

| Interface | Method | Purpose |
|-----------|--------|---------|
| `ContextSearcher` | `SearchRawContext(ctx, query)` | Propagates client disconnect / request deadline; the orchestrator prefers it |
| `SearchTimeRanger` | `SearchRawWithTimeRange(query, lookbackDays)` | Supports `smartsearch.time_range` |
| `ContextTimeRanger` | `SearchRawWithTimeRangeContext(ctx, query, lookbackDays)` | Supports both ctx and time range |
| `TimeRangeResultReporter` | `TimeRangeAppliedFor(resultEngine string, lookbackDays int) bool` | Only for orchestrating providers whose backends conditionally apply time filters; statically capable providers do not need it |

Return `core.SearchResult` values; set `DateSource: core.DateSourceStructured` when `PublishDate` comes from a structured field. Reuse `core.MDSearchHeader` / `core.FormatMDScore` / `core.FormatMD` for Markdown merging. Rotate API keys with `provider.KeyPool` (`NextUsable`, `MarkInvalid`, `MarkInvalidFor`) and classify failures with `provider.KeyError`; never put key material in error text.

### 3.2 Wiring

Use `mcpserver.WithCustomSearchProvider(conf, factory)` (a `ServerOption`):

```go
conf, err := config.LoadOrDefault("config.yaml")
// ...
err = mcpserver.Init(*conf,
	mcpserver.WithSearchEngine(*conf), // build the standard engine group first to keep Bing fallback / academic / cache namespace
	mcpserver.WithCustomSearchProvider(*conf, func(config.Config) (search.SearchInf, error) {
		return brave.New(brave.Options{APIKeys: []string{os.Getenv("BRAVE_API_KEY")}})
	}),
	// other With* options as needed
)
```

- Option order matters: after `WithSearchEngine` / `WithSearchEngineQuota` this replaces the primary engine (`searchapi` and `searchGroup.Primary`) while preserving the Bing fallback. Used alone, it still lets `smartsearch` register because `searchapi` is non-nil.
- Returning `nil` or an error from `factory` aborts `Init`, wrapped with the localized `tool.init.custom_search_provider_*` prefix.
- Once injected, the MCP tool layer (parameter schema, `time_range` forwarding, response budget/spill, cache, formatting) is reused automatically.

### 3.3 Example Package

`examples/brave-provider` implements a Brave Web Search API provider (package `brave`):

- Implements `SearchInf` + `ContextSearcher` + `SearchTimeRanger` + `ContextTimeRanger`; `lookbackDays` becomes `freshness=YYYY-MM-DDtoYYYY-MM-DD` (UTC).
- Rotates keys with `provider.KeyPool`: 401/403/402 mark the key invalid and try the next, 429 takes a short cooldown then tries the next, 5xx/network errors return `KeyErrorTransport` without rotating.
- `httptest` tests cover params/auth headers, parsing, time range, key rotation, and error classification.

See [examples/brave-provider/README.md](../examples/brave-provider/README.md) for wiring code and details.

## 4. Choosing an Integration Path

| Scenario | Recommended path |
|----------|------------------|
| Existing HTTP MCP search/fetch service | Extension point 1 (`mcphub.RegisterUpstream`), configured in `mcp_hub.servers` |
| Plain REST search API | Extension point 2 (implement `core.SearchInf` + `WithCustomSearchProvider`) |
| Needs `apipool`/`hybrid` orchestration or a standalone `mode` | Add to `pkg/search/provider` and `pkg/search/mode` inside the repo (see section 3 of [developers.en.md](developers.en.md)); requires touching core mode wiring |
| Local HTTP web engine (anti-bot/rate limits) | `pkg/search/engine/` + `pkg/search/adapter` (reuse `pkg/antirobot`) |

## 5. Verification Checklist

```bash
go test ./examples/... ./pkg/search/provider/mcphub/ ./mcp/ -count=1
go test ./pkg/i18n/ -count=1
go build ./...
```

- Changes to extension points must update this file and [extending.md](extending.md) together.
- If an extension adds user-visible copy, update both `pkg/i18n/locales/*.zh.json` and `*.en.json`.
