# MCP 测试与验证

> 说明本仓库对 MCP 服务接口的自动化验证覆盖、运行方式与边界。English version: [mcp-testing.en.md](mcp-testing.en.md)。
> 扩展点见 [extending.md](extending.md)；长结果与 `result_ref` 契约见 [result-delivery.md](result-delivery.md)；网络集成测试门控见 [developers.md](developers.md) 第 5 节。

## 1. 三层验证与门控

| 层 | 位置 | 何时运行 | 覆盖 |
|----|------|----------|------|
| 契约测试（主门控） | `mcp/contract_test.go`（官方 go-sdk 客户端） | `go test ./mcp/`，随 `go test -short ./...` 在 CI 必跑；离线、无网络 | 协议握手、四工具 schema 与注解、`project` 开关、时间范围提示、resources、错误路径、响应预算与 `result_ref`、HTTP 鉴权、四种传输 |
| 外部 CLI 冒烟（可选） | `tools/mcp-smoke.sh` + `.github/workflows/mcp-smoke.yml` | 本地手动执行，或 GitHub Actions 手动 `workflow_dispatch` | Inspector CLI `--strict` 对 stdio 二进制做 `tools/list` 与 `resources/read` 校验 |
| 手动探索 | `@modelcontextprotocol/inspector` UI | 需要交互调试单个工具时 | 可视化逐工具试用；不参与自动门控 |

## 2. 官方 go-sdk 契约测试（`mcp/contract_test.go`）

使用官方 `github.com/modelcontextprotocol/go-sdk` 客户端，对着进程内或子进程服务端跑同一组断言；搜索 fixture 为确定性 mock，不依赖外网。

### 2.1 传输矩阵

| 传输 | 建立方式 |
|------|----------|
| `in-memory` | `mcp.NewInMemoryTransports()` 进程内管道 |
| `streamable-http-stateful` | `httptest` + `RegisterRouter` + `StreamableClientTransport`（`Mcp-Session-Id`） |
| `streamable-http-stateless` | 同上，配置 `mcp_stateless: true` |
| `stdio` | `CommandTransport` 拉起辅助子进程 `TestMCPContractStdioHelperProcess`，子进程调用 `RunStdio`（通过 `WS_CONTRACT_*` 环境变量传入开关） |

### 2.2 用例与断言

| 测试 | 传输 | 主要断言 |
|------|------|----------|
| `TestMCPContract` | 全部四种 | `initialize` 返回 `serverInfo.name = "websearch server"` 且 instructions 非空；`tools/list` 恰为 `smartsearch` / `academicsearch` / `cleanfetch` / `pdf_parser` 四个；每个工具描述非空、输入 schema 为合法 object、启用时暴露 `project` 属性；注解矩阵（smartsearch / academicsearch / cleanfetch：ReadOnlyHint=true、DestructiveHint=false、IdempotentHint=false、OpenWorldHint=true；pdf_parser：ReadOnlyHint=false、DestructiveHint=true、IdempotentHint=false、OpenWorldHint=true）；带 `project` 参数调用 smartsearch 成功返回 fixture；对不支持时间过滤的上游显式传 `time_range` 时返回 `tool.search.time_range_not_applied` 提示；`resources/list` 含 `search://capabilities` / `search://health`，`resources/read` 分别返回 Markdown 能力说明与合法 JSON |
| `TestMCPContractToolErrors` | 全部四种 | 缺 `query`、参数类型错误、未知工具三类错误均返回调用错误或 `isError` 结果；每类错误使用全新连接（见 2.3） |
| `TestMCPContractProjectParamDisabled` | 全部四种 | `mcp_project_param: false` 时所有工具 schema 隐藏 `project`；不带 `project` 调用成功；隐藏后再传 `project` 被拒绝 |
| `TestMCPContractResultBudgetAndResultRef` | 全部四种 | 大结果 fixture + `smartsearch.inline_max_chars=120` 时响应不超过统一预算 32768 字符且包含 `result_ref` 提示；用 `cleanfetch(result_ref, offset, limit)` 分页读到 `eof` 并找回 `LARGE_BODY_` 正文 |
| `TestMCPContractStreamableHTTPAuth` | HTTP 有状态 + 无状态 | 无 token 与错误 token 被拒绝；`Authorization: Bearer` 与 `X-API-Key` 均可连接并列出四工具 |

### 2.3 运行

```bash
go test ./mcp/ -run TestMCPContract -count=1 -v
go test -short ./...
LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 go test -short ./...
```

说明：go-sdk v1.7.0 的 Streamable HTTP 客户端在收到非 2xx 的 JSON-RPC 错误响应后会把连接标记为失败（无状态模式尤甚），因此 `TestMCPContractToolErrors` 对每个错误场景单独建连，避免把连接状态误判成工具行为。

## 3. 可选外部冒烟：Inspector CLI

`tools/mcp-smoke.sh` 构建 `cmd/cli` 到临时目录，生成最小临时配置（`mode: mcphub`，关闭 cache / dashboard / search_history / academic / cleanfetch / pdf_parser，`memory.mode: off`），然后执行：

```bash
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli --strict --method tools/list "$BIN" -c "$CFG"
npx --yes @modelcontextprotocol/inspector@2.20.0 --cli --method resources/read --uri "search://capabilities" "$BIN" -c "$CFG"
```

脚本校验 `tools/list` 含 `smartsearch` 与 `cleanfetch`，且能力资源文本包含 `websearch-mcpserver`。`INSPECTOR_SPEC` 可覆盖固定版本；找不到 `npx` 时打印提示并跳过（退出码 0）。Windows 下自动构建 `.exe`。

`.github/workflows/mcp-smoke.yml` 只在手动 `workflow_dispatch` 时用 Node 24 + `go.mod` 指定的 Go 运行该脚本；不接入默认 CI，避免把主分支绑定到 npm registry 的可用性。

实测记录（2026-12-18）：`@modelcontextprotocol/inspector@2.20.0` 可用，`--strict` 对当前 go-sdk schema 报告 0 个 error、10 个 warning（nullable type array 写法），退出码 0；Inspector CLI 在协议错误时退出码为 6。另核实 `github.com/modelcontextprotocol/mcp-tools` 在 Go module proxy 与 npm 均不存在（404），因此不接入。

## 4. 手动 Inspector 调试

```bash
go build -o websearch-mcp-cli ./cmd/cli
npx @modelcontextprotocol/inspector ./websearch-mcp-cli -c config.yaml
```

通过 UI 逐个调用工具、查看 schema 与结果，用于排查具体客户端表现；不作为回归门控。

## 5. 覆盖边界

- 契约测试验证 MCP 协议面与工具接线：初始化、工具/资源清单、schema 与注解、`project` 开关、时间范围提示、错误路径、响应预算/落盘引用、HTTP 鉴权与四种传输。它使用确定性 mock，不证明真实供应商的搜索质量、限流、代理与超时行为。
- 真实外网链路由网络集成测试覆盖（见 [developers.md](developers.md) 第 5 节与 `internal/testenv`）；各引擎/供应商与 dashboard 另有各自的单元与前端测试。
- 契约测试不证明 Claude Code / Cursor 等第三方宿主自动发现并选择工具；这类宿主行为需要真机验收。
- Inspector 冒烟只覆盖 stdio 二进制的 `tools/list`（含 schema 可移植性）与能力资源读取，用于发现 schema 写法与生态工具漂移。

## 6. 维护要求

- 修改工具清单、参数 schema、注解、鉴权、响应预算或 `result_ref` 语义时，同步更新 `mcp/contract_test.go` 与本文档；保持 `runBaseContractChecks` 中的工具清单与注册结果一致。
- 新增错误场景加入 `TestMCPContractToolErrors`；新增传输加入 `contractTransports()`。
- 修改时间范围提示文案或触发条件时同步更新引用 `tool.search.time_range_not_applied` 的断言。
- 契约 fixture 保持确定性、离线；需要真实网络的验证放进 `internal/testenv` 门控测试。
- 默认门控保持 `go test -short ./...` 全绿；Inspector 冒烟仅在需要复核生态兼容性时手动运行。
