# websearch-mcpserver

> Lightweight Web Search MCP Server — runs with zero API keys

<p align="center">
  <a href="README.EN.md">English</a> · <a href="README.MD">中文</a>
</p>

<p align="center">
  <a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go" alt="Go"></a>
  <a href="https://github.com/daidaiJ/websearch-mcpserver/releases"><img src="https://img.shields.io/github/v/release/daidaiJ/websearch-mcpserver" alt="Release"></a>
  <img src="https://img.shields.io/badge/MCP-Streamable%20HTTP%20%2F%20stdio-7C3AED" alt="MCP">
  <img src="https://img.shields.io/badge/API%20Key-optional-22C55E" alt="Zero API Key">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-yellow.svg" alt="MIT"></a>
</p>

<p align="center">
  <img src="docs/images/hero-banner.png" alt="Multi-engine search fusion: Baidu, Bing, DuckDuckGo, API engines and 9 academic sources merge locally into search results, papers, pages/PDFs and local files" width="900">
</p>

An MCP search service written in Go. Built-in Baidu web search, Bing, DuckDuckGo and other general-purpose engines, four zero-key hosted MCP upstreams (Parallel / AnySearch / Exa / Firecrawl), and 9 academic search engines. Search, scoring, and caching all happen locally. Use it as MCP tools in Claude Code, Qwen Code, or Cursor, or embed it as a single-instance Go module in your own service (boundaries in [docs/api.en.md](docs/api.en.md)).

**Free, China-friendly, LLM-ready.** Works with zero keys; keys are used only when you provide them.

---

## Architecture at a glance

Layered design: clients see up to five MCP tools; the engine group is assembled by `mode`; scoring, cache, proxy, and fetch all run in-process. Queries never pass through a third-party aggregator.

<p align="center">
  <img src="docs/images/architecture.png" alt="System architecture: client, retrieval protocol and dashboard, orchestration, 9 general and 9 academic engines, supporting components" width="900">
</p>

| Layer | Role |
|-------|------|
| **Client** | Claude Code / Qwen Code / Cursor / HTTP API / embed as a Go module |
| **Protocol** | `/mcp` up to five tools · `/__admin` process management · `/dashboard` optional local console · `/metrics` Prometheus observability |
| **Orchestration** | `factory` / `mode` · `hybrid` / `apipool` / `mcphub` · `enhance` (RRF / Boost / MMR) |
| **Engines** | General: Baidu web / Qianfan / Bing / DDG / Tavily / Exa / AnySearch / Doubao / Yuanbao / TinyFish / Keenable + 4 hosted MCP upstreams; 9 academic sources in parallel |
| **Support** | SQLite cache, system-proxy auto-detect, webfetch (SSRF), MinerU, streaming LLM summary, Everything |

### Two access modes: stdio and HTTP daemon

Both paths share the same `mcp.NewMCPServer(conf)` and the same `config.yaml`, so tool capabilities are equal. The difference is the transport and the management / observability surface:

<p align="center">
  <img src="docs/images/transport-modes.en.svg" alt="npm / dsh stdio path versus Release / GHCR HTTP daemon path, both built on the same mcp.NewMCPServer core" width="900">
</p>

| | npm / dsh (stdio) | Release / GHCR (HTTP daemon) |
|---|----|----|
| Process | the dsh MCP client spawns one `cmd/cli` child per session | `websearch-mcpserver start` stays resident; refcount / PID across clients |
| Protocol | stdin/stdout JSON-RPC, no listening port | `POST /mcp` Streamable HTTP, `127.0.0.1:8338` by default |
| Tools | the same set of up to 5 tools | the same set of up to 5 tools |
| Exclusive | Node shim only resolves the platform package and `spawn`s it; no postinstall, no runtime download | `/dashboard/`, `/metrics`, `/__admin`, `auth_token`, SSE progress |
| Config | falls back to in-memory `mode: mcphub` defaults (recommended for zero-key use); point `WEBSEARCH_MCP_CONFIG` at a personalized `config.yaml` | `start` writes a complete preset `config.yaml` on first run |

> **The HTTP daemon is the full-featured form.** stdio is not a stripped-down build, and it is not a thin client that starts the daemon: the Node shim only `spawn`s a binary, and that Go binary is already a complete MCP server — it simply listens on no port and has no management / observability surface. Config files are interchangeable between the two; see [docs/configuration.en.md](docs/configuration.en.md) for the field differences.

Fallback chain, proxy detection, and embedding details: [docs/architecture.en.md](docs/architecture.en.md).

---

## A complete tool chain for LLMs

Five retrieval tools feed into each other. Saved long search, webpage and PDF bodies are read through `cleanfetch` without client access to container files. Start at `offset=0`, then follow `next_offset` until `eof=true`.

For a single DOI, `academicsearch` can run [fulltext discovery](docs/search.en.md#academicsearch--academic-paper-search) across public sources and probe PDF headers. Use `save_pdf=true` to verify and archive the original, or search by title, first author surname and year.

<p align="center">
  <img src="docs/images/toolchain.png" alt="smartsearch → academicsearch → cleanfetch → pdf_parser toolchain, plus file_search for local files" width="900">
</p>

---

## Key Features

| Capability | Description |
|------------|-------------|
| Zero-key search | Recommended `mcphub`: hosted-MCP cascade over Parallel / AnySearch / Exa / Firecrawl with cooldown failover, no API keys required; `engine` mode uses local Baidu web + Bing instead |
| Multi-engine fusion | Multiple search modes, 9 general engines + 4 hosted MCP upstreams + 9 academic engines, auto-fallback on primary failure; `smartsearch` supports tool-level `include_domains` / `exclude_domains` host filters (subdomains included, exclusions win, applied before fetching and truncation) |
| Relevance scoring | RRF fusion ranking + lexical alignment / domain quality / consensus / authority / recency boosts, low-score results pruned; MMR breaks up mirrors / reposts |
| Response transparency | Failure lists, date and retrieval provenance; request cancellation propagates through every engine with a per-engine soft timeout; oversize search results retain candidate previews and a `result_ref` for complete body delivery through the `cleanfetch` saved-result mode |
| Academic search | 9 academic engines in parallel, scored by citation count / journal authority / PDF availability / recency; cross-engine DOI dedup |
| Web fetching | `cleanfetch` with built-in SSRF / DNS-rebinding protection and oversized-file pre-check; fallback to Jina Reader; optional `fetch_mode` reuses hosted MCP fetching |
| PDF parsing | With a token, local PDFs use whole-document MinerU precise archival, reusing saved pages/tasks; Markdown, images and ZIPs persist beside the PDF. Agents can inspect and reuse existing Markdown. Supports budgeted batches and restart-safe continuation. Remote PDFs retain precise parsing and text fallback. With `pdf_parser.llamaparse.token`, local scans and remote PDFs can use LlamaParse CE in `ocr_providers` order (3 credits/page by default, 10,000 free credits/month; users set `monthly_credits` and exhausted providers are skipped). Optional experimental PDFium dynamic-library text backend (`pdf_parser.pdfium`; platform archives ship a standard library under `third_party/pdfium/<arch>/`, and the GHCR image, MCPB bundles and npm platform packages carry the same pinned build, auto-enabled when present, falling back to pure Go when missing). |
| LLM summarization | Optional OpenAI-compatible API for structured summaries, with streaming progress |
| System proxy | Once Clash etc. enables the system proxy, overseas engines / Jina Reader use it automatically |
| Local file search | `file_search` uses the Everything index for millisecond path lookup, with directory allowlists and lexical filtering (requires Everything HTTP Server) |
| Local console | Optional `dashboard.enabled`: an embedded React control center with six pages for overview, traces, sources, tools and capabilities, the diagnostics lab, and settings; supports `dashboard.ui.dir` external UI and `no_ui` slim builds; `GET /metrics` always serves in-process metrics and adds sanitized telemetry aggregates when the console is enabled |
| Lightweight deploy | Single binary, no CGO, reference-counted process management; `config.slim.yaml` targets 2C2G VMs (admission control + cache + memory reclaim); embeddable as a single-instance Go module |
| Chinese / English | `language: auto|zh|en` covers logs, MCP tool descriptions and parameter docs, and the console UI in one switch; `auto` follows the system language, and the console additionally negotiates per request from the browser language |

---

## Search & scoring pipeline

Results are not raw aggregation. After engines return, the server locally dedups, fusion-ranks, and re-ranks for diversity, then optionally summarizes:

<p align="center">
  <img src="docs/images/pipeline.png" alt="Query flows through factory/mode, concurrent search, dedup, RRF, boost, threshold, MMR, then returns" width="900">
</p>

---

## Design Background & Goals

Existing MCP search solutions each fall short: vendor services (Tavily / Exa, etc.) require keys and per-use payment, route data through third-party servers, and are unstable from China; self-hosted SearXNG means maintaining a Python service and returns unoptimized raw aggregation. This project brings those capabilities back local: a single binary with multi-engine fusion, 9 academic sources, web fetch and PDF parsing — making search a **free, China-friendly, LLM-ready** basic capability.

The full project motivation, a dimension-by-dimension comparison with existing solutions, and the design principles (local-first privacy / zero cost to start / scalable complexity / decoupled and composable / a complete tool chain for LLMs / scenario-specific optimization) live in [docs/design.en.md](docs/design.en.md).

---

## Quick Start

```bash
# 1. Download: https://github.com/daidaiJ/websearch-mcpserver/releases
#    Prefer the platform archive (Windows .zip / Linux+macOS .tar.gz): both binaries, config samples, skills/ and the PDFium library
# 2. Start (no hand-written config, no API keys)
#    Windows auto-start on boot (optional)
./websearch-mcpserver.exe install
#
#    The first `install` writes an editable preset config.yaml and autostart.vbs next to the executable
./websearch-mcpserver start
#    Or double-click
autostart.vbs
# 3. Register with your MCP client (see docs/installation.md)
```

> "Zero config" = the first start writes a preset `config.yaml` identical to `config.example.yaml`; edit that file for port/keys/mode. The daemon listens on `127.0.0.1` by default; when opening the network (`host: 0.0.0.0`), configure `auth_token` to protect business endpoints.
>
> The preset `config.yaml` already defaults to `mode: mcphub` (zero-key hosted-MCP cascade, `mcp_hub.enabled` defaults to on); set `mode: engine` only for local web engines without MCP.

Or use MCP Hooks for session auto start/stop (Qwen Code example; full details in [docs/installation.md](docs/installation.md)):

```json
{
  "hooks": {
    "SessionStart": [{ "matcher": "*", "hooks": [{ "type": "command", "command": "/path/to/websearch-mcpserver start", "timeout": 10000 }] }],
    "SessionEnd":   [{ "matcher": "*", "hooks": [{ "type": "command", "command": "/path/to/websearch-mcpserver stop",  "timeout": 10000 }] }]
  }
}
```

### Install via npm (dsh plugin / any MCP client)

Once a version's Release assets are ready, a separate `vX.Y.Z-npm` tag publishes the npm packages (`v3.10.5-npm` -> npm `3.10.5`): prebuilt per-platform binaries are selected automatically via `os` / `cpu`, with no postinstall, no runtime download and no API key. The Go binary ships in platform subpackages; the Node side is a ~90-line launcher shim.

```bash
# DeepSeek Harness: install as a one-line plugin (web profile)
dsh plugin --profile web add dsh-websearch-mcpserver
dsh --profile web --dump-config       # the mcp-websearch row should appear
dsh web                               # web bundles have no HMR; restart required

# Any other MCP client (Claude Code / Cursor / Qwen Code / ...): generic stdio CLI
npm i -g websearch-mcp-cli
```

```json
{
  "mcpServers": {
    "websearch": { "command": "websearch-mcp-cli" }
  }
}
```

> **Important: a fresh install only gets you "it runs". Getting the best results requires a personalized config.**
> With no config file the stdio binary uses in-memory defaults (`mode: mcphub`, the zero-key hosted-MCP cascade): search works, but multi-provider key pools, academic-source weighting, fetch fallbacks, proxy handling, language and result budgets still need a personalized config. Generate a preset with `websearch-mcp-cli init --preset free|local|academic|apipool`, then adjust as needed.

**Read the docs yourself, or have your agent read them** (recommended, saves time): humans start with the tuning path in [docs/HUMAN_GUIDE.en.md](docs/HUMAN_GUIDE.en.md) and the full reference in [docs/configuration.en.md](docs/configuration.en.md); agents should read [docs/AGENT_GUIDE.en.md](docs/AGENT_GUIDE.en.md) plus `docs/configuration.en.md` and `config.example.yaml`.

An npm install only gives you the Go binary — **the repo source is usually not on your machine**. The prompt below is therefore self-contained: it names the repository and the exact doc URLs, so you can paste it straight from the GitHub page into any agent without "this project" being ambiguous. If you already work inside a checkout, drop the fetch step.

```text
I installed websearch-mcp-cli / dsh-websearch-mcpserver via npm and need a
personalized config for it.
The repository is https://github.com/daidaiJ/websearch-mcpserver ; the config
docs live only there and I may not have the source on this machine. First check
whether the current directory is a checkout of that repo: if so read it directly;
otherwise clone it shallowly with
git clone --depth 1 https://github.com/daidaiJ/websearch-mcpserver to a temp dir,
or fetch these raw files:
  https://raw.githubusercontent.com/daidaiJ/websearch-mcpserver/master/docs/AGENT_GUIDE.en.md
  https://raw.githubusercontent.com/daidaiJ/websearch-mcpserver/master/docs/configuration.en.md
  https://raw.githubusercontent.com/daidaiJ/websearch-mcpserver/master/config.example.yaml
Then ask me about my OS, network (do I need a proxy), which API keys I have, and
my main use case (Chinese web / academic papers / code docs / deep research).
Generate config.yaml at an absolute path on my machine
(Windows: %USERPROFILE%\.config\websearch\config.yaml;
 otherwise ~/.config/websearch/config.yaml) with only the necessary overrides,
explain each choice, skip engines I do not use, and never write secrets in plain text.
Finally tell me the exact absolute path to put in WEBSEARCH_MCP_CONFIG and how to
verify it took effect.
```

Then export `WEBSEARCH_MCP_CONFIG=/abs/path/to/config.yaml` before launching dsh (the plugin shim turns it into `-c`); other clients can set the same variable under `mcpServers.websearch.env`, or pass `args: ["-c", "/abs/path/config.yaml"]`. Tune first: `mode` (`mcphub` for zero key / `apipool` with keys / `engine` fully local), `mcp_hub.servers` and `fallback_engines`, `sk_list`, system proxy, `language`, `fetch_mode`, academic engine switches, result count and timeout budgets, `cache`.

Non-`web` profiles, the platform matrix, checksums, permission disclosure and troubleshooting: [docs/installation.en.md](docs/installation.en.md#npm--dsh-plugin-distribution). Packaging and release notes: [npm/README.md](npm/README.md).

---

## Search Modes at a Glance

The single `mode` field decides the engine group (`mcphub` is the zero-config default): **use `mcphub` for zero-key deployments** (hosted-MCP cascade with cooldown and local-engine/Bing degradation); **use `apipool` when API keys are available** (multi-provider key rotation with automatic failover and web-engine fallback). `engine` remains the choice when only local web engines are needed and MCP is not desired; `baidu` / `tavily` / `exa` / `anysearch` / `doubao` / `yuanbao` / `firecrawl` / `youcom` are single-provider modes (the first six require a key; Firecrawl works keyless, and You.com falls back to its free tier which requires a proxy by default; auto-fallback on failure); `hybrid` runs all engines concurrently. `mcphub` also supports `rotation_engines` to share load with local engines and automatically enables/skips proxy-required upstreams. Single-provider modes that require a key auto-degrade to `engine`; the keyless tiers of AnySearch / Firecrawl / You.com do not.

Participating engines per mode, key-signup links, `sk_list` multi-key rotation, and per-engine rate limits: [docs/search.en.md](docs/search.en.md).

The four built-in `mcphub` presets:

| Preset | Proxy by default | Notes |
|--------|------------------|-------|
| `parallel` | No | Directly reachable, lowest latency |
| `anysearch` | No | China-friendly direct access, stable Chinese results |
| `exa` | Yes | Lower anonymous rate limit |
| `firecrawl` | Yes | Anonymous quota allocated per egress IP |

- Default cascade is `parallel → anysearch → exa → firecrawl`; one upstream serves each request. A failure cools that upstream down for 60s before switching. This is routing and failover; results from multiple upstreams are not merged.
- When the whole pool fails, the server degrades through `fallback_engines` (default `bing → so360`; unavailable engines are skipped, and so360 is off by default), and `smartsearch` still falls back to Bing last.
- Each upstream accepts optional `api_key` / `sk_list`; empty means anonymous. An auth failure rotates to the next key, while connection/timeout errors cool down that server and cascade. `exa` / `firecrawl` join the rotation only when a proxy is detected and return automatically once it is available.
- `rotation_engines` can add local engines (such as `so360`) to the main rotation to spread anonymous rate limits.
- `fetch_mode: off / fallback / prefer` lets `cleanfetch` reuse the same MCP pool (with `mode=mcphub` it shares the search hub's cooldowns and key pool); PDFs still use local parsing and SSRF / HEAD preflight is never skipped.

---

## Local Control Center (enabled on fresh installs, can be turned off)

A fresh deployment generates an enabled `dashboard.yaml` with a random local admin password on first `start` / `install`; existing configurations are untouched. With `dashboard.enabled: true`, open `http://127.0.0.1:8338/dashboard/` in a local browser. The six pages cover overview and client usage, traces, sources, tools and capabilities, the diagnostics lab, and settings. Traces support filtering and CSV export.

![Control center overview](docs/images/dashboard-overview.jpg)

To enable, copy `dashboard.example.yaml` to `dashboard.yaml` next to `config.yaml`; fresh deployments already generate it. Delete the file and restart for a clean rollback with zero telemetry overhead. Privacy defaults: queries are stored only as sanitized hash + topic metadata; secrets and raw query text never reach the database and are never echoed; Access is loopback-only by default. Eligible clients can release routing cooldowns, refresh official quota, clean local storage, and run manual diagnostics without a password. Search and fetch trials that may consume provider quota still require confirmation. Saving or restoring settings, managing keys, restarting, and resetting or adjusting quota require the admin password. `GET /metrics` additionally exposes Prometheus/OpenMetrics text (read-only): in-process metrics (in-flight requests, uptime, goroutines, heap allocation, telemetry flag) are always present, while tool/provider aggregates come from the sanitized telemetry store and are appended once `dashboard.enabled: true`.

> Page details, every config key, shortcut placement, the security model and call attribution: [docs/dashboard.en.md](docs/dashboard.en.md). Set `dashboard.ui.enabled: false` for API-only operation; set `dashboard.enabled: false` to skip the dashboard backend as well; build with `-tags no_ui` for the smallest binary. To replace the built-in console with your own page, see [docs/dashboard-api.en.md](docs/dashboard-api.en.md).

---

## Documentation

> All documents default to Chinese; the same-named `.en.md` file is the English edition.

| Reader | Document | Contents |
|--------|----------|----------|
| 👤 Human users | [docs/HUMAN_GUIDE.md](docs/HUMAN_GUIDE.md) | Human edition: doc routing, mode selection, tuning path, troubleshooting quick reference |
| 🤖 AI agents | [docs/AGENT_GUIDE.md](docs/AGENT_GUIDE.md) | Token-efficient edition: deploy quick reference, tool parameters, machine contract, error diagnosis |
| 📚 Reference | [docs/installation.md](docs/installation.md) | Installation (4-platform binaries / GHCR linux amd64+arm64 / source / client registration), operations & troubleshooting |
| 📚 Reference | [docs/configuration.md](docs/configuration.md) | Full config reference, environment variable overrides, defaults quick reference |
| 📚 Reference | [docs/search.md](docs/search.md) | Search modes, engine reference, relevance scoring, MCP tool parameters |
| 📚 Reference | [docs/architecture.md](docs/architecture.md) | Architecture, fallback chain, proxy detection, caching, Go module embedding, web-researcher extension |
| 📚 Reference | [docs/design.md](docs/design.md) | Design background & goals: project motivation, comparison with existing solutions, design principles |
| 📚 Reference | [docs/api.md](docs/api.md) | Go Module API and HTTP API (MCP / Admin / observability endpoints) |
| 📚 Reference | [docs/dashboard.md](docs/dashboard.md) | Local dashboard: every config key, write-operation security model, privacy boundaries |
| 📚 Reference | [docs/dashboard-api.en.md](docs/dashboard-api.en.md) | External console: same-origin API, permissions, endpoints, minimal example |
| 📚 Reference | [docs/developers.md](docs/developers.md) | Developer guide: package layout, interface contracts, tool call chains, change touchpoints |
| 📚 Reference | [docs/extending.en.md](docs/extending.en.md) | Extending: custom MCP upstreams (`mcphub.RegisterUpstream`) and primary search provider injection |
| 📚 Reference | [docs/mcp-testing.en.md](docs/mcp-testing.en.md) | MCP protocol contract tests and optional Inspector CLI smoke |
| 📚 Reference | [CHANGELOG.md](CHANGELOG.md) | Version changelog |

## Related Projects

- [web-researcher](https://github.com/daidaiJ/web-researcher) — companion Qwen Code extension that offloads web research to a sub-agent, keeping the main model's context clean (see [docs/architecture.md](docs/architecture.md))
