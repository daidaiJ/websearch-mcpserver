# Brave Search Provider 示例（`examples/brave-provider`）

本示例用 Brave Web Search API 演示**自定义主搜索 provider 的最小实现**：实现 `core.SearchInf`（以及可选的 `ContextSearcher`、`SearchTimeRanger`、`ContextTimeRanger`），用 `provider.KeyPool` 轮换 API Key，并通过 `mcpserver.WithCustomSearchProvider` 注入 MCP 服务。

## 实现要点

- 端点：`https://api.search.brave.com/res/v1/web/search`（`Options.Endpoint` 可覆盖，测试用 `httptest`）。
- 鉴权：`X-Subscription-Token: <key>`，`Accept: application/json`。
- 参数：`q`、`count`（默认 10，上限 20）；时间范围转为 `freshness=YYYY-MM-DDtoYYYY-MM-DD`（UTC，`lookbackDays <= 0` 不发送）。
- 响应：解析 `web.results[]`（`title` / `url` / `description` / `page_age` / `extra_snippets`），空 `description` 回退 `extra_snippets`，`page_age` 解析为结构化日期。
- Key 失效：`401/403` → 标记该 Key 无效并换下一把；`402` 同；`429` 短冷却（`provider.KeyRateLimitCooldown`）后换下一把；`5xx`/网络错误不轮换 Key，直接返回 `KeyErrorTransport`；其它状态码返回 `KeyErrorContent`。所有错误都不包含 Key 明文。

## 接线方式

示例包不会被默认二进制导入，需要在自己的嵌入入口或 `cmd/` 中把 provider 注入：

```go
import (
	"os"

	mcpserver "websearch/mcp"
	"websearch/pkg/config"
	"websearch/pkg/search"

	brave "websearch/examples/brave-provider"
)

func main() {
	conf, err := config.LoadOrDefault("config.yaml")
	if err != nil {
		panic(err)
	}
	if err := mcpserver.Init(*conf,
		mcpserver.WithSearchEngine(*conf), // 保留 Bing 兜底与学术配置
		mcpserver.WithCustomSearchProvider(*conf, func(config.Config) (search.SearchInf, error) {
			return brave.New(brave.Options{APIKeys: []string{os.Getenv("BRAVE_API_KEY")}})
		}),
	); err != nil {
		panic(err)
	}
	// 之后按 server.Run / 自定义 transport 启动即可。
}
```

`WithCustomSearchProvider` 替换主搜索实例（`searchapi` 与 `searchGroup.Primary`）；因为继续复用 MCP 工具层，`smartsearch`、参数 schema、响应预算/落盘、结果格式化与时间范围提示都会按自定义 provider 生效。`WithSearchEngine` 放在前面时保留 Bing 兜底：主 provider 失败后仍按既有链路回退。

## 验证

```bash
go test ./examples/brave-provider/ -count=1
```

测试覆盖请求参数/鉴权头、响应解析、时间范围生成、Key 轮换与 429/5xx 分类，全部基于 `httptest`，不访问真实网络。

扩展 API 说明见 [docs/extending.md](../../docs/extending.md)。
