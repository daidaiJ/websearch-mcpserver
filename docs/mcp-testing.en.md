# MCP Testing and Verification

> Explains the automated coverage for the MCP service interface, how to run it, and its boundaries. Chinese version: [mcp-testing.md](mcp-testing.md).
> For extension points see [extending.en.md](extending.en.md); for the long-result / `result_ref` contract see [result-delivery.md](result-delivery.md); for network integration test gating see section 5 of [developers.en.md](developers.en.md).

## 1. Layers and Gates

| Layer | Location | When it runs | Coverage |
|-------|----------|--------------|----------|
| Contract tests (primary gate) | `mcp/contract_test.go` (official go-sdk client) | `go test ./mcp/`, and required in CI via `go test -short ./...`; offline, no network | Protocol handshake, four-tool schemas and annotations, `project` switch, time-range notice, resources, error paths, response budget and `result_ref`, HTTP auth, four transports |
| External CLI smoke (optional) | `tools/mcp-smoke.sh` + `.github/workflows/mcp-smoke.yml` | Locally on demand, or GitHub Actions manual `workflow_dispatch` | Inspector CLI `--strict` checks `tools/list` and `resources/read` against the stdio binary |
| Manual exploration | `@modelcontextprotocol/inspector` UI | When interactively debugging a tool | Visual per-tool calls; not part of automated gates |

## 2. Official go-sdk Contract Tests (`mcp/contract_test.go`)

Uses the official `github.com/modelcontextprotocol/go-sdk` client and runs the same assertions against an in-process or subprocess server. The search fixture is deterministic and does not depend on the network.

### 2.1 Transport Matrix

| Transport | Setup |
|-----------|-------|
| `in-memory` | `mcp.NewInMemoryTransports()` in-process pipes |
| `streamable-http-stateful` | `httptest` + `RegisterRouter` + `StreamableClientTransport` (`Mcp-Session-Id`) |
| `streamable-http-stateless` | Same with `mcp_stateless: true` |
| `stdio` | `CommandTransport` launches the helper subprocess `TestMCPContractStdioHelperProcess`, which calls `RunStdio` (options passed via `WS_CONTRACT_*` env vars) |

### 2.2 Cases and Assertions

| Test | Transports | Main assertions |
|------|------------|-----------------|
| `TestMCPContract` | All four | `initialize` returns `serverInfo.name = "websearch server"` and non-empty instructions; `tools/list` returns exactly `smartsearch` / `academicsearch` / `cleanfetch` / `pdf_parser`; every tool has a non-empty description, a valid object input schema, and the `project` property when enabled; annotation matrix (smartsearch / academicsearch / cleanfetch: ReadOnlyHint=true, DestructiveHint=false, IdempotentHint=false, OpenWorldHint=true; pdf_parser: ReadOnlyHint=false, DestructiveHint=true, IdempotentHint=false, OpenWorldHint=true); smartsearch call with the `project` argument succeeds with fixture content; explicit `time_range` against a provider without time filtering returns the `tool.search.time_range_not_applied` notice; `resources/list` includes `search://capabilities` / `search://health`, and `resources/read` returns Markdown capability text and valid JSON respectively |
| `TestMCPContractToolErrors` | All four | Missing `query`, wrong argument type, and unknown tool all yield a call error or `isError` result; each error uses a fresh connection (see 2.3) |
| `TestMCPContractProjectParamDisabled` | All four | With `mcp_project_param: false` every tool schema hides `project`; calls without `project` succeed; passing the hidden `project` argument is rejected |
| `TestMCPContractResultBudgetAndResultRef` | All four | With the large fixture and `smartsearch.inline_max_chars=120`, the response stays within the unified 32768-character budget and carries a `result_ref` notice; `cleanfetch(result_ref, offset, limit)` pages to `eof` and recovers the `LARGE_BODY_` body |
| `TestMCPContractStreamableHTTPAuth` | HTTP stateful + stateless | Missing token and wrong token are rejected; both `Authorization: Bearer` and `X-API-Key` connect and list four tools |

### 2.3 Running

```bash
go test ./mcp/ -run TestMCPContract -count=1 -v
go test -short ./...
LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 go test -short ./...
```

Note: in go-sdk v1.7.0 the Streamable HTTP client marks the connection failed after a non-2xx JSON-RPC error response (especially in stateless mode), so `TestMCPContractToolErrors` opens a fresh connection per error scenario instead of mistaking connection state for tool behavior.

## 3. Optional External Smoke: Inspector CLI

`tools/mcp-smoke.sh` builds `cmd/cli` into a temp directory, writes a minimal temp config (`mode: mcphub`; cache / dashboard / search_history / academic / cleanfetch / pdf_parser disabled; `memory.mode: off`), then runs:

```bash
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli --strict --method tools/list "$BIN" -c "$CFG"
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli --method resources/read --uri "search://capabilities" "$BIN" -c "$CFG"
```

The script checks that `tools/list` includes `smartsearch` and `cleanfetch`, and that the capabilities resource text contains `websearch-mcpserver`. `INSPECTOR_SPEC` overrides the pinned version; if `npx` is missing it prints a notice and skips with exit code 0. On Windows it builds `.exe`.

`.github/workflows/mcp-smoke.yml` runs the script only on manual `workflow_dispatch`, with Node 24 and the Go version from `go.mod`; it stays out of default CI so the main branch is not tied to npm registry availability.

Measured (2026-12-18): `@modelcontextprotocol/inspector@2.20.0` works; `--strict` reports 0 errors and 10 warnings against the current go-sdk schemas (nullable type arrays) with exit code 0; the Inspector CLI exits with code 6 on protocol errors. Also verified that `github.com/modelcontextprotocol/mcp-tools` does not exist on the Go module proxy or npm (404), so it is not integrated.

## 4. Manual Inspector Debugging

```bash
go build -o websearch-mcp-cli ./cmd/cli
npx @modelcontextprotocol/inspector ./websearch-mcp-cli -c config.yaml
```

Use the UI to call tools, inspect schemas, and view results while investigating a specific client; it is not a regression gate.

## 5. Coverage Boundaries

- Contract tests cover the MCP protocol surface and tool wiring: initialization, tool/resource listing, schemas and annotations, the `project` switch, time-range notice, error paths, response budget/spilled references, HTTP auth, and four transports. They use a deterministic mock and do not prove real-provider search quality, rate limits, proxies, or timeouts.
- Real network paths are covered by network integration tests (see section 5 of [developers.en.md](developers.en.md) and `internal/testenv`); engines/providers and the dashboard have their own unit and frontend tests.
- Contract tests do not prove that third-party hosts such as Claude Code or Cursor auto-discover and select tools; that behavior needs real-host acceptance.
- The Inspector smoke only covers `tools/list` (including schema portability) and capabilities resource reads for the stdio binary, catching schema-style and ecosystem-tool drift.

## 6. Maintenance Requirements

- When changing the tool list, parameter schemas, annotations, auth, response budget, or `result_ref` semantics, update `mcp/contract_test.go` and this document together; keep the tool list in `runBaseContractChecks` aligned with registration.
- Add new error scenarios to `TestMCPContractToolErrors`; add new transports to `contractTransports()`.
- When changing time-range notice text or trigger conditions, update assertions referencing `tool.search.time_range_not_applied`.
- Keep contract fixtures deterministic and offline; put real-network checks in `internal/testenv`-gated tests.
- Keep the default gate `go test -short ./...` green; run the Inspector smoke manually when rechecking ecosystem compatibility.
