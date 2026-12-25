# 扩展开发指南：自定义 MCP 上游与搜索 Provider

> 面向希望在不改动核心路由/编排的前提下接入外部来源的贡献者与嵌入方。English version: [extending.en.md](extending.en.md)。
> 包职责与调用链见 [developers.md](developers.md)；配置参考见 [configuration.md](configuration.md)。

## 1. 设计原则

- **编译期扩展**：通过 Go 包导入 + 注册函数 / 构造选项扩展，不做运行时插件或动态脚本加载。
- **复用现有链路**：注册后的上游直接进入 `mcphub` 的轮转、冷却、Key 轮换、代理与时间范围判定；自定义 provider 注入主搜索位后继续复用 MCP 工具层（schema、响应预算/落盘、缓存、格式化、时间范围提示）。
- **只复用既有契约**：`pkg/search/core` 的 `SearchInf` 与可选接口（`ContextSearcher`、`SearchTimeRanger`、`ContextTimeRanger`、`TimeRangeResultReporter`）已是稳定边界，扩展包不新增平行接口。
- **文案走 i18n**：新增用户可见错误/日志使用 `pkg/i18n` 的 locale key，中英文成对维护并运行 `go test ./pkg/i18n/`。
- **示例即测试**：`examples/` 下的示例包都带 `httptest` / mock MCP 用例，纳入 `go build ./...` 与 `go test ./...`。

当前提供两个轻量扩展点，暂不做「核心包 / 功能包」拆分重构，也不启用 `docs/mcphub-custom-upstream-design.md` 里的纯配置上游 DSL。

## 2. 扩展点一：给 `mcphub` 注册自定义 MCP 上游

适合已有 HTTP(S) Streamable HTTP MCP 搜索/抓取服务（例如托管 MCP 或自建网关），希望它参与 `mode: mcphub` 级联的场景。

### 2.1 API

```go
mcphub.RegisterUpstream(name string, u mcphub.Upstream) error
mcphub.UnregisterUpstream(name string) bool
mcphub.KnownServer(name string) bool // 内置 preset + 已注册上游
```

`mcphub.Upstream` 字段：

| 字段 | 必填 | 说明 |
|------|------|------|
| `URL` | 是 | `http` / `https` Streamable HTTP MCP 端点 |
| `SearchTool` | 是 | 搜索工具名（当前所有上游都须支持搜索） |
| `FetchTool` | 否 | 抓取工具名；`cleanfetch` 的 MCP 抓取链会使用声明了该字段的上游 |
| `ResultEngine` | 否 | `SearchResult.Engine` 来源标签；空值默认为 `<name>_mcp` |
| `AuthHeader` / `AuthPrefix` | 否 | 用配置的 `api_key` / `sk_list` 轮换时发送的鉴权头（如 `Authorization` + `Bearer `） |
| `Proxy` | 否 | `*mcphub.ProxyMode`（`ProxyDirect` / `ProxyPrefer` / `ProxyRequire`）；`nil` 默认 `ProxyPrefer`（有代理走代理，无代理直连） |
| `SearchArgs` | 否 | `func(query string, max int) map[string]any`；默认 `{"query": query}` |
| `SearchTimeArgs` | 否 | `func(query string, max, lookbackDays int) map[string]any`；**非空即声明支持时间过滤**，`time_range` 会透传并计入「已应用」判定 |
| `FetchArgs` | 否 | `func(rawURL string) map[string]any`；默认 `{"url": rawURL}` |
| `ParseSearch` | 是 | `func(res mcphub.ToolResult, max int) ([]core.SearchResult, error)`；`ToolResult{Structured map[string]any, Text string}`（优先结构化内容） |
| `ParseFetch` | 声明 `FetchTool` 时必填 | `func(res mcphub.ToolResult) (string, error)` |

约定：

- `name` 会去除首尾空白并转小写；不能为空，不能与内置 preset（`parallel` / `anysearch` / `exa` / `firecrawl`）或已注册上游重名，重复注册返回错误（测试可用 `UnregisterUpstream` 清理）。
- 注册通常在扩展包 `init()` 中完成（`database/sql` 驱动风格）；`newHub` 构造 server 时冻结上游描述，因此后续注销不影响已创建的 `Hub`，并发注册也不会在请求路径上读到半更新状态。
- 解析结果为空时请包裹 `mcphub.ErrEmptyResults`（触发既有空结果冷却）；结果 `Engine` 为空会补为 `ResultEngine`，超过本次 `max` 的部分由 Hub 截断。
- 配置里的 `requires_proxy` 可覆盖 `Upstream.Proxy`：`true` 硬性要求代理（无代理跳过），`false` 强制直连。`api_key` / `sk_list` 继续支持轮换。
- 配置引用自定义上游时，运行二进制（以及控制中心来源校验、诊断）必须已导入注册它的包；否则启动或诊断会按 `unknown_server` 报错。

### 2.2 配置

```yaml
mode: mcphub
mcp_hub:
  servers:
    - name: youcom       # 由扩展包注册的名字
      enabled: true
      requires_proxy: true
    - name: parallel
```

显式配置 `mcp_hub.servers` 后，默认四家 preset 不会自动补入，请按期望轮转顺序列全。

### 2.3 示例包

`examples/youcom-hub` 把 You.com 免费 MCP（`https://api.you.com/mcp/free`，工具 `you-search`）注册为 `youcom` 上游：

- `init()` 调用 `mcphub.RegisterUpstream("youcom", NewUpstream(...))`；入口空白导入即可生效。
- `SearchArgs` 发送 `query` / `count` / `extraction`，`SearchTimeArgs` 追加 `freshness`（`day`/`week`/`month`/`year`）。
- `ParseSearch` 兼容 `structuredContent` 与 JSON 文本，合并 `results.web` / `results.news` 并去重。
- 测试用 go-sdk 搭建 mock Streamable HTTP MCP server，走通 `mcphub.New` 真实调用链。

细节见 [examples/youcom-hub/README.md](../examples/youcom-hub/README.md)。

## 3. 扩展点二：自定义主搜索 Provider

适合直接对接搜索 API（不走 MCP），替代或补充主搜索实现的场景。

### 3.1 实现契约

实现 `core.SearchInf`：

```go
type SearchInf interface {
	Name() string
	Search(query string) (string, error)
	SearchRaw(query string) ([]SearchResult, error)
	MergeContent(query string, results []SearchResult) (string, error)
}
```

建议同时实现的可选接口（均为 `pkg/search/core`）：

| 接口 | 方法 | 作用 |
|------|------|------|
| `ContextSearcher` | `SearchRawContext(ctx, query)` | 透传客户端断连/请求死线，编排层优先调用 |
| `SearchTimeRanger` | `SearchRawWithTimeRange(query, lookbackDays)` | 支持 `smartsearch.time_range` |
| `ContextTimeRanger` | `SearchRawWithTimeRangeContext(ctx, query, lookbackDays)` | 同时支持 ctx 与时间范围 |
| `TimeRangeResultReporter` | `TimeRangeAppliedFor(resultEngine string, lookbackDays int) bool` | 仅「部分后端支持时间过滤」的编排型 provider 需要；静态支持的 provider 无需实现 |

结果按 `core.SearchResult` 返回，`PublishDate` 来自结构化日期时置 `DateSource: core.DateSourceStructured`；Markdown 合并复用 `core.MDSearchHeader` / `core.FormatMDScore` / `core.FormatMD`。API Key 轮换复用 `provider.KeyPool`（`NextUsable`、`MarkInvalid`、`MarkInvalidFor`）与 `provider.KeyError` 分类，错误文案不要包含 Key 明文。

### 3.2 注入方式

使用 `mcpserver.WithCustomSearchProvider(conf, factory)`（`ServerOption`）：

```go
conf, err := config.LoadOrDefault("config.yaml")
// ...
err = mcpserver.Init(*conf,
	mcpserver.WithSearchEngine(*conf), // 先建标准引擎组，保留 Bing 兜底 / 学术配置 / 缓存命名空间
	mcpserver.WithCustomSearchProvider(*conf, func(config.Config) (search.SearchInf, error) {
		return brave.New(brave.Options{APIKeys: []string{os.Getenv("BRAVE_API_KEY")}})
	}),
	// 其他 With* 选项按需添加
)
```

- 选项执行顺序有意义：放在 `WithSearchEngine` / `WithSearchEngineQuota` 之后会替换主引擎（`searchapi` 与 `searchGroup.Primary`），保留 Bing 兜底；只单独使用本选项也可让 `smartsearch` 注册（`searchapi` 非空即可）。
- `factory` 返回 `nil` 或错误会中止 `Init`，错误带 `tool.init.custom_search_provider_*` 本地化前缀。
- 注入后 MCP 工具层（参数 schema、`time_range` 写入、响应预算与落盘、缓存与结果格式化）全部自动复用。

### 3.3 示例包

`examples/brave-provider` 实现 Brave Web Search API provider（包名 `brave`）：

- 实现 `SearchInf` + `ContextSearcher` + `SearchTimeRanger` + `ContextTimeRanger`；`lookbackDays` 转为 `freshness=YYYY-MM-DDtoYYYY-MM-DD`（UTC）。
- 用 `provider.KeyPool` 轮换多个 Key：401/403/402 标记无效并换 Key，429 短冷却后换 Key，5xx/网络错误直接返回 `KeyErrorTransport`。
- 测试基于 `httptest` 覆盖参数/鉴权头、解析、时间范围、Key 轮换与错误分类。

接线代码与细节见 [examples/brave-provider/README.md](../examples/brave-provider/README.md)。

## 4. 新增自定义来源的选型建议

| 场景 | 推荐路径 |
|------|----------|
| 现成 HTTP MCP 搜索/抓取服务 | 扩展点一（`mcphub.RegisterUpstream`），配置放 `mcp_hub.servers` |
| 普通 REST 搜索 API | 扩展点二（实现 `core.SearchInf` + `WithCustomSearchProvider`） |
| 需要进入 `apipool`/`hybrid` 多源编排或单引擎 `mode` | 在仓库内按 [developers.md](developers.md) 第 3 节添加到 `pkg/search/provider` 与 `pkg/search/mode`（需改核心模式装配） |
| 本地 HTTP 网页引擎（反检测/限流） | `pkg/search/engine/` + `pkg/search/adapter`（复用 `pkg/antirobot`） |

## 5. 验证清单

```bash
go test ./examples/... ./pkg/search/provider/mcphub/ ./mcp/ -count=1
go test ./pkg/i18n/ -count=1
go build ./...
```

- 新扩展点改动需同步更新本文件与 [extending.en.md](extending.en.md)。
- 扩展包若新增用户可见文案，记得同步 `pkg/i18n/locales/*.zh.json` 与 `*.en.json`。
