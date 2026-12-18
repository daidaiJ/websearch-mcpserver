# You.com MCP 上游示例（`examples/youcom-hub`）

本示例把 You.com 免费 MCP 端点（`https://api.you.com/mcp/free`，工具 `you-search`）注册为 `mcphub` 自定义上游，用来演示**不改核心编排即可接入一个托管 MCP 搜索源**。

## 用法

在程序入口空白导入本包（示例包默认不编入主二进制）：

```go
import _ "websearch/examples/youcom-hub"
```

随后把 `youcom` 写入 `mcp_hub.servers`。注意：只要显式配置了 `servers`，默认四家（parallel → anysearch → exa → firecrawl）就不会自动填入，需要一并列出：

```yaml
mode: mcphub
mcp_hub:
  servers:
    - name: youcom
      enabled: true
      requires_proxy: true   # 可选；国内直连通常超时，默认是有代理走代理、无代理直连
    - name: parallel
    - name: anysearch
```

注册后的行为与内置 preset 一致：进入轮转/冷却、可按 `api_key`/`sk_list` 轮换 Key、支持 `time_range` 提示、可参与 `cleanfetch` 的 `fetch_mode` 候选（本示例未声明 `fetch_tool`，只参与搜索）。

## 映射关系

| 项 | 取值 |
|----|------|
| 上游名 | `youcom` |
| MCP 端点 | `https://api.you.com/mcp/free`（按出口 IP 每天 100 次） |
| 搜索工具 | `you-search` |
| 结果来源标签 | `youcom_mcp` |
| 参数 | `query`、`count`（默认 10，上限 50）、`extraction: highlights`，时间范围追加 `freshness` |
| 时间范围 | `lookbackDays <= 0` 不发送；≤1 天 `day`、≤7 天 `week`、≤30 天 `month`、≤365 天 `year`（与内置 `youcom` provider 的口径一致） |

`ParseSearch` 同时兼容 MCP `structuredContent` 与 JSON 文本，自动合并 `results.web` / `results.news`、按 URL 去重、读取 `page_age` 作为结构化日期，空结果包裹 `mcphub.ErrEmptyResults` 以触发既有冷却判定。

## 验证

```bash
go test ./examples/youcom-hub/ -count=1
```

测试使用 `httptest` + go-sdk Streamable HTTP mock 走通 `mcphub.New` 的完整调用链，不访问真实网络。

扩展 API 说明见 [docs/extending.md](../../docs/extending.md)。
