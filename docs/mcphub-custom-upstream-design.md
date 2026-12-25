# 自定义 mcp_hub 上游设计（草案）

> 状态：draft，供多设备协作评审；本文的纯配置上游 DSL 尚未启用实现。
> 已落地的轻量扩展方式是通过 Go 扩展包调用 `mcphub.RegisterUpstream` 注册上游，见 [extending.md](extending.md) 与 `examples/youcom-hub`。
> 目标读者：维护者、接入自定义 MCP 搜索/抓取服务的贡献者。

## 1. 问题与目标

当前 `mcphub` 只有 4 个编译进二进制的 preset（Parallel / AnySearch / Exa / Firecrawl）：端点、工具名、鉴权头和响应解析都在 Go 代码里。接入任意兼容 MCP 的外部搜索服务必须改代码、补分支和发版，扩展成本高。

目标：

- 让标准 MCP 搜索/抓取服务通过配置接入 `mcp_hub.servers`，无需修改 Go 代码。
- 保持内置 preset 的响应质量与既有配置完全兼容。
- 让自定义上游进入同一套轮转、降级、冷却、限流、密钥轮换和观测面，而不是旁路插件。
- 不引入可执行模板或脚本：扩展靠声明式字段与受限映射，避免把调试成本转嫁给用户。

非目标：

- 不实现任意 MCP 工具编排/工作流 DSL。
- 不支持自定义 stdio 子进程作为上游（只接受 HTTP(S) Streamable HTTP MCP 端点；本地 stdio MCP 可先通过独立网关暴露为 HTTP）。
- 不追求“填一个 URL 就猜出所有参数”；显式模板优先，自动发现只能作为显式 opt-in。

## 2. 配置模型（建议最终形态）

```yaml
mcp_hub:
  enabled: true
  servers:
    - name: mysearch
      url: https://search.example.com/mcp
      enabled: true
      # 可选鉴权：复用 Key 池轮换；未配 Key 时不发鉴权头
      api_key: "sk-..."
      # sk_list: ["sk-1", "sk-2"]
      auth_header: Authorization
      auth_prefix: "Bearer "
      requires_proxy: false
      search_tool: find_web
      fetch_tool: read_page
      search_args:
        query: "{query}"
        limit: "{max}"
        filters:
          lang: zh
      fetch_args:
        url: "{url}"
      response:
        result_path: data.web         # 结果数组路径；省略自动探测
        url_field: link
        title_field: title
        content_field: snippet
        date_field: published_at
        fetch_content_field: markdown
      supports: [search, fetch, time_range]
```

约定：

- `name` 是唯一标识与冷却/额度/看板 key；不得与内置 preset 重名（内置名保持专用解析器，禁止通过自定义字段覆盖）。
- 只有配置了 `url` 的条目才进入自定义路径；内置 preset 忽略自定义字段。
- 模板占位符仅支持 `{query}`、`{max}`、`{url}`。值恰好等于占位符时保留类型（`{max}` → int），字符串内拼接时转字符串；嵌套 map/slice 递归渲染。
- `search_args` 省略时默认 `{query: "{query}"}`；`fetch_tool` 存在而 `fetch_args` 省略时默认 `{url: "{url}"}`。`search_args` 必须包含 `{query}`，`fetch_args` 必须包含 `{url}`，配置加载/validate 阶段即报错。
- `supports` 缺省由工具字段推断：配了 `search_tool` = search，配了 `fetch_tool` = fetch；`time_range` 只有在适配器能真正把时间约束传给上游时才声明，默认不声明。
- `response` 字段使用点路径（如 `data.items`），`url_field` 等显式指定时严格按指定字段取值；未指定时走候选键自动识别。
- 自定义字段不写入 `mcp_hub.preset` 等旧键；旧配置零迁移。

## 3. 请求参数与工具发现

1. **显式模式（先做）**：要求配置 `search_tool` / `fetch_tool` 与参数模板；调用前离线校验 schema，不联网。
2. **工具发现（后做）**：`search_tool` 省略时，首次调用前通过 MCP `tools/list` 读取工具清单与 `inputSchema`，按工具名/描述和参数名匹配候选；匹配结果缓存到进程内（带 TTL），失败不自动乱猜，返回“请显式配置 search_tool”。`validate --online` / `doctor` 可联网展示候选工具与参数 schema，便于填配置。
3. 参数模板在发送前只做纯函数渲染，不读取环境变量、不执行表达式。

## 4. 响应解析（通用优先，映射兜底）

优先级：

1. MCP `structuredContent`（若服务端返回）；
2. 文本内容解析 JSON（支持剥离 Markdown 代码围栏；根为数组时按 `items` 处理）；
3. 仅抓取路径允许纯文本 Markdown 直接作为正文。

搜索结果提取顺序：

1. 配置了 `response.result_path` → 严格按路径取数组；
2. 否则按候选路径依次探测：`results`、`data.results`、`data.web`、`data.items`、`data.pages`、`data`、`items`、`pages`、`web`、`organic_results`、`search_results`、`hits`；
3. 仍未命中时做有界递归（深度 ≤4），找第一个“元素为对象且含 url/link/href/source_url”的数组。

字段识别：

- URL 候选：`url` / `link` / `href` / `source_url`；
- 标题候选：`title` / `name`；
- 正文/摘要候选：`content` / `snippet` / `description` / `summary` / `text` / `excerpt`；
- 日期候选：`publish_date` / `published_date` / `published` / `date` / `published_at` / `publish_time`；
- 有日期时标记 `date_source: structured`；无日期不伪造。

抓取结果：

- 优先 `fetch_content_field` 点路径；
- 否则找 `markdown` / `content` / `text` / `body` / `result` / `page_content` / `answer`，并支持 `data` / `result` 包装层与 `items[0]`；
- 有标题时仅当正文不以 `# ` 开头才补一级标题；
- 空结果包装 `ErrEmptyResults` 语义，进入既有冷却判定。

解析失败/结构不匹配返回明确错误（含 server 名和可用配置项提示），不静默降级成空结果。解析不修改原始文本，不将上游内容当作可信指令。

## 5. 错误分类与冷却

自定义上游会把更多外部响应形态带进判断路径，不能继续依赖中英文关键词匹配：

- 入口边界统一把以下信号收敛为强类型错误码（`pkg/errcode`）：
  - MCP 调用结果 `isError=true` 与错误文本中的标准 JSON-RPC 错误码；
  - HTTP 状态（401/403/429/5xx）；
  - 配额/额度耗尽 vs 鉴权失败 vs 参数错误 vs 超时/网络错误；
  - 空结果与响应不可解析分开归类。
- 冷却判定只读错误码/哨兵类型；移除 `isAuthError` / `isQuotaError` / `shouldCooldown` 中的文本关键词回退（与内部技术债治理第 5a 项合并推进）。
- 冷却键使用 `serverName + scope(search|fetch)`，接入统一 `engine_health.json` 持久化；多进程/重启后采纳未过期冷却，避免匿名出口重复撞限流。
- 自定义 server 的单 Key 传输层错误与内置 KeyPool 同口径（30 分钟冷却)，但先完成错误码收口再启用。

## 6. 级联与能力声明

- 自定义 server 直接进入 `mcp_hub.servers` 顺序轮转，也可被 `apipool` 的 `mcp_hub` 兜底引用；不需要第二套路由 DSL。
- 能力声明驱动路由：
  - 带 `time_range` 的请求优先选声明了 `time_range` 的后端；若最终未应用，响应按现有 `tool.search.time_range_not_applied` 提示。
  - fetch-only 条目不参与搜索轮转；search-only 条目不加入 `cleanfetch` 的 MCP 抓取候选。
- `fallback_engines` 与 Bing 最终回退保持现状。
- 长期再考虑“后端列表即路由”的统一表达，让现有 `mode` 成为预置列表；本次不做。

## 7. 安全、隐私与运行限制

- URL 只允许 `http` / `https`，包含 host；拒绝 `file://` 等。
- 鉴权头与 Key 值不写入日志、看板、诊断响应或错误文本；沿用密钥掩码与秘密覆盖文件机制。
- 限制单次响应大小与超时，沿用 `timeout` / `fetch_timeout` 预算；结果内容继续走现有不可信内容边界与来源注记。
- 自定义 server 默认 `proxy_prefer`（有代理走代理，无代理直连）；`requires_proxy: true` 时无代理跳过。
- 空结果、解析失败、鉴权失败分别决定是否冷却，避免把配置错误打成长期熔断。

## 8. 校验、观测与文档

- `validate` 离线检查：重名、内置名冲突、URL、模板占位符、fetch-only/search-only 组合、Key 合法性形状。
- `doctor --network` 联网探测：MCP 初始化、`tools/list` 是否存在声明工具、参数 schema 是否接受模板字段；不发送真实搜索请求（或需显式确认）。
- 看板 `sources` 以 `ValidServer` 口径展示自定义条目，保留冷却/参与态；Markdown 工具与配置文档由结构体/注册表生成校验（与第 5b 项合并），预设表与字段说明不手工漂移。
- i18n 所有新增错误/提示走 locale key，zh/en 成对提交并跑 `go test ./pkg/i18n/`。

## 9. 分阶段实施

| 阶段 | 内容 | 验收 |
|---|---|---|
| P0 设计评审 | 本文档定稿：字段名、嵌套 response、错误码映射、默认值 | 评审收敛，无未决阻塞项 |
| P1 配置 + 解析 | 配置结构、模板渲染、通用搜索/抓取解析、离线校验、基础测试 | 用 mock MCP server 完成 search/fetch；内置 preset 零回归 |
| P2 级联与健康 | 轮转/fetch 能力、错误码收口、冷却持久化、`time_range` 路由与提示 | 自定义后端可降级、冷却跨进程生效；错误分类测试覆盖中英文文案变化 |
| P3 发现与观测 | `tools/list` 发现、doctor 联网探测、看板展示、文档生成/校验 | `validate --online` 给出可用工具；配置字段参考与代码一致 |

## 10. 测试矩阵

- 配置解码：自带 YAML 解析、缺省值、重名/内置冲突、非法 URL、占位符缺失。
- 参数渲染：`{query}`/`{max}`/`{url}` 类型保留、嵌套 map/slice、特殊字符。
- 响应解析：`structuredContent`、JSON 文本、代码围栏、根数组、各候选路径、自定义 `result_path`/字段覆盖、空结果、无结果数组、非 JSON 文本、抓取 Markdown/JSON/包装层/标题补全。
- 密钥：KeyPool 轮换、鉴权头前缀、secret 不泄漏。
- 错误与冷却：鉴权/配额/超时/空结果/解析失败分类不依赖文案，冷却持久化与采纳。
- 级联与能力：自定义与内置混排、fetch-only 排除、`time_range` 未应用提示、fallback 链。
- 回归：现有 4 个内置 preset 的解析与轮转测试全绿；零 Key 默认 `mcphub` 行为不变。

## 11. 待评审问题

1. `response` 嵌套对象与扁平字段二选一，是否保持嵌套（推荐嵌套，避免 `result_path` 与 `url_field` 散落）。
2. 是否需要在 P1 就支持 fetch-only server，还是先要求 search + 可选 fetch。
3. `tools/list` 自动发现在 P3 的匹配失败策略：硬失败（推荐）还是回退到第一个 search 工具（不推荐）。
4. 冷却持久化是否与 `antirobot` 注册表合并命名空间，以及 fetch/search 是否共享冷却额度。
5. 自定义上游是否允许指向本机/内网 MCP（配置属可信输入；需明确是否保留 localhost 用途）。
