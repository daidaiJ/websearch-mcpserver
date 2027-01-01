# 配置参考

[English](configuration.en.md) | [中文](configuration.md)

## 目录

- [配置文件路径](#配置文件路径)
- [stdio CLI 配置说明](#stdio-cli-配置说明)
- [完整配置](#完整配置)
- [搜索源与模式路由](#搜索源与模式路由)
- [环境变量覆盖](#环境变量覆盖)
- [默认值速查](#默认值速查)

---

## 配置文件路径

优先级（从高到低）：
1. 环境变量 `WEBSEARCH_CONFIG`
2. CLI 参数 `-c / --config`
3. 当前目录 `config.yaml`

> 本地集成测试可把 API Key 写在仓库根目录、已被 `.gitignore` 的 `config.test.yaml`，测试通过环境变量 `WEBSEARCH_CONFIG` 加载。**不要提交该文件。**

> HTTP daemon：通过 `-c` 指定后，PID 文件和日志文件写到配置文件所在目录。
> stdio CLI：无 PID；日志写到配置目录下的 `websearch.log`（控制台日志在 **stderr**，避免污染 stdout 上的 JSON-RPC）。

HTTP daemon（`websearch-mcpserver start`）与 stdio CLI（`websearch-mcp-cli`）**共用同一套 YAML**，搜索/工具字段含义相同。差异见下一节。

---

## stdio CLI 配置说明

stdio 二进制与 HTTP 服务使用同一配置 schema（`config.example.yaml` / `websearch-mcp-cli init` 写出的内容一致），**不必**单独维护一份 CLI 配置。

| 项 | HTTP daemon | stdio CLI（`websearch-mcp-cli`） |
|----|-------------|-------------------------------|
| 配置是否必需 | `start` **必须**能读到配置文件 | **可选**：未找到文件时用内存默认值（`mode: mcphub`，零 Key 托管级联 + Bing/学术默认开） |
| `-c` / `WEBSEARCH_CONFIG` 指向不存在的文件 | 报错退出 | 报错退出（不会静默回落到默认值） |
| `port` | 监听端口（默认 8338），admin / 控制台依赖 | **忽略**（不监听 HTTP） |
| `host` | 监听地址（默认 `127.0.0.1`，只绑本机） | **忽略**（不监听 HTTP） |
| `auth_token` | 业务端点鉴权 token（空 = 不鉴权） | **忽略**（stdio 无 HTTP 暴露面） |
| 日志控制台 | stdout | **stderr**（文件日志仍为 `websearch.log`） |
| 进程管理 | `start`/`stop`/`kill`、refcount、PID、Windows `install` | 无；由 MCP 客户端拉起/结束进程 |

**推荐最小配置（stdio，零 Key）**：

```yaml
mode: mcphub
# port 可省略；写了也不生效
```

也可用环境变量注入 Key（与 HTTP 相同）：`BAIDU_SK`、`TAVILY_SK`、`EXA_API_KEY`、`ANYSEARCH_API_KEY`、`DOUBAO_SEARCH_API_KEY`（兼容 `ASK_ECHO_SEARCH_INFINITY_API_KEY`）、`LLM_BASE_URL`、`LLM_API_KEY`、`MINERU_TOKEN` 等。无配置文件走内存默认时，上述 Key 类环境变量仍会被读取；完整字段默认值仍以「读配置文件 + Viper」路径为准。

生成示例文件：

```bash
./websearch-mcp-cli init
./websearch-mcp-cli init --preset cn-free     # 零 Key 默认（mcphub）
./websearch-mcp-cli init --preset local       # 纯本地 engine
./websearch-mcp-cli init --preset academic    # mcphub + 国际学术源
./websearch-mcp-cli init --preset apipool     # 有 API Key
./websearch-mcp-cli -c ~/.config/websearch/config.yaml init
```

### 配置自检：`validate` 与 `doctor`

`validate` 只做离线检查，不访问网络；`doctor` 在它之上追加代理、Everything 与本地服务端口探测。两者都支持 `--json`；`doctor` 还支持 `--offline` 跳过网络检查、`--timeout` 设置单项网络超时。退出码：`0` = 无错误（允许警告），`1` = 有错误。

```bash
./websearch-mcp-cli validate -c ~/.config/websearch/config.yaml
./websearch-mcp-cli validate -c ~/.config/websearch/config.yaml --json
./websearch-mcp-cli doctor -c ~/.config/websearch/config.yaml --timeout 3s
```

检查范围包括：配置文件可读与 YAML 可解析、未知配置键、`mode` 拼写、端口/监听地址、当前模式所需 Key 与回退来源、代理地址、网页/学术来源、apipool 来源与权重、控制中心网段与管理员口令、缓存/历史/看板/LlamaParse 账本路径可写性、PDF OCR 顺序、PDFium 动态库、Everything 与服务端口（`doctor`）。

配置加载失败本身会作为一条 `config.load` 错误输出，命令仍会打印汇总并以非零码退出；`doctor` 会跳过依赖有效配置的检查，不会因为 YAML 损坏或文件缺失而无法执行。输出不会包含 Key 值。

### no-proxy 黑名单：`sitefetch`

`fetch_top_n` 命中黑名单时只保留搜索摘要，不再做深度抓取；显式 `cleanfetch` 仍按请求尝试。条目按代理状态匹配：`direct` 记录只在无代理时生效，切换代理后自动不再命中；`failure_ttl_min` 只作用于有代理时的瞬时网络失败。

```bash
./websearch-mcp-cli sitefetch list -c ~/.config/websearch/config.yaml
./websearch-mcp-cli sitefetch add example.org "TLS handshake timeout" -c ~/.config/websearch/config.yaml
./websearch-mcp-cli sitefetch import no-proxy-hosts.txt -c ~/.config/websearch/config.yaml
./websearch-mcp-cli sitefetch remove example.org -c ~/.config/websearch/config.yaml
```

`import` 接受一行一个域名的文本（可附原因，`#` 开头为注释），也接受 `{"version":1,"hosts":[...]}` JSON。`-c` 可放在 `sitefetch` 前后。

---

## 完整配置

```yaml
port: 8338                  # MCP HTTP 端口（stdio CLI 忽略此字段）
host: "127.0.0.1"           # 监听地址（默认 127.0.0.1，只绑本机；0.0.0.0 开放所有网卡，需配 auth_token）
auth_token: ""              # 业务端点鉴权 token（空 = 不鉴权；环境变量 WEBSEARCH_TOKEN）
mcp_resources: true         # MCP Resource 观测（默认 true）：search://capabilities 与 search://health，
                            # 只读、不含密钥、不占工具槽位；false 关闭
mcp_project_param: true     # MCP 工具输入 Schema 是否暴露内部 project 参数（默认 true）；
                            # false = 从全部工具 Schema 隐藏，调用归属仍读取 X-WebSearch-Project 请求头
mcp_stateless: false        # MCP 无状态 HTTP 模式（默认 false = 会话式）：true 时每个 POST 独立处理，
                            # 免 initialize 握手与 Mcp-Session-Id 会话，便于反向代理/负载均衡水平扩展；
                            # GET SSE 长连返回 405。本服务工具均为请求-响应式，无状态模式下功能无损
log_level: info             # debug / info / warn / error
language: auto              # auto / zh / en；auto 按系统语言适配（Windows 用户默认区域、
                            # 类 Unix 的 LC_ALL/LC_MESSAGES/LANG），匹配不到中英时回落 en；
                            # 环境变量 WEBCRAWLER_LANGUAGE
mode: mcphub                # 默认零 Key 推荐；baidu / apipool / tavily / exa / anysearch / doubao / yuanbao / firecrawl / youcom / hybrid / engine / mcphub
network: china              # 学术适配区域 china / international；不切换网页来源或豆包站点范围

# 全局限流（对所有搜索引擎统一生效）
rate_limit:
  per_sec: 3                # 每秒请求数上限（默认 3）
  per_min: 60               # 每分钟请求数上限（默认 60）

# 进程内并发准入（默认开启；只约束并发，不改变单次请求的结果）
# 满额时在 queue_wait_ms 内排队，预算耗尽返回“服务繁忙”，
# 避免突发调用把 goroutine、socket 与页缓冲堆在进程里。
limits:
  max_inflight: 4           # 并发 tools/call 上限（默认 4）；0=默认，负数=不限制
  max_outbound: 12          # 并发出站请求（搜索/抓取）上限（默认 12）；0=默认，负数=不限制
  queue_wait_ms: 2000       # 满额后的排队预算（默认 2000）；0=默认，负数=立即失败

# 内存回收策略（默认 off：完全沿用 Go 运行时默认值）
# balanced: GOGC=75，空闲 60s 且堆 >16MB 时 FreeOSMemory 归还系统
# aggressive: GOGC=40，空闲 10s 且堆 >4MB 即归还；limit_mb 同时设置软内存上限
memory:
  mode: off                 # off / balanced / aggressive
  limit_mb: 0               # >0 时设置 Go 软内存上限（GOMEMLIMIT 语义）

# 屏蔽站点（对所有搜索引擎生效）
black_list_host:
  - "csdn.net"
  - "baidu.com"

# 百度千帆（mode=baidu/apipool/hybrid 时需要）
baidu:
  enabled: true             # 千帆 API 源开关；false 保留 Key，不影响 web_enabled
  web_enabled: false        # 百度网页搜索引擎（tn=json 直抓）默认禁用：实测被百度 CAPTCHA 识别，
                            # 出口 IP 干净的部署环境可显式开启
  api_key: ""               # 环境变量: BAIDU_SK（sk_list 为空时自动作为单元素列表）
  sk_list: []               # 多 Key 轮询列表（优先级高于 api_key）
  enable_ai_search: true    # true=智能搜索 chat/completions（默认），false=网页搜索 web_search
  model: ""                 # 智能搜索模型名，不传=免费搜索（不产生 LLM 费用），传入=LLM 智能搜索
  search_source: "baidu_search_v2" # 搜索引擎版本
  enable_reasoning: false   # 深度思考
  enable_deep_search: false # 深搜索
  search_mode: "auto"       # auto / required / disabled

# Tavily（mode=tavily/apipool/hybrid 时需要）
tavily:
  enabled: true             # API 源开关；false 保留 api_key/sk_list
  api_key: ""               # 环境变量: TAVILY_SK（sk_list 为空时自动作为单元素列表）
  sk_list: []               # 多 Key 轮询列表（优先级高于 api_key）

# Exa（mode=exa/apipool/hybrid 时需要）
# 获取地址: https://dashboard.exa.ai/api-keys
exa:
  enabled: true             # API 源开关；false 保留 api_key/sk_list
  api_key: ""               # 环境变量: EXA_API_KEY（sk_list 为空时自动作为单元素列表）
  sk_list: []               # 多 Key 轮询列表（优先级高于 api_key）
  num_results: 5            # 单次搜索结果数量（默认 5）
  lookback_days: 90         # 搜索时间范围（天），默认 90

# AnySearch（mode=anysearch/apipool/hybrid 时需要；也可零 Key 使用匿名档）
# 获取地址: https://www.anysearch.com/console/api-keys
anysearch:
  enabled: true             # API 源开关；false 保留 api_key/sk_list，匿名档也禁用
  api_key: ""               # 环境变量: ANYSEARCH_API_KEY（sk_list 为空时自动作为单元素列表）
  sk_list: []               # 多 Key 轮询列表（优先级高于 api_key；重复 Key 自动去重）
  num_results: 10           # 单次搜索结果数量（默认 10，上游上限 10）
  zone: ""                  # 搜索区域偏好：cn / intl（省略 = 上游自动）
  language: ""              # 结果语言偏好（BCP 47，如 zh / en；省略 = 上游自动）
  # 未配置任何 Key 时自动走匿名档（省略鉴权头，按出口 IP 限流，上游 20 次/天、00:00 UTC 重置，
  # 本端保守钳制 1/s·20/min）；匿名档无 Key 轮转，失败由编排层切换下一来源。
  # /v1/extract 抽取能力接入 cleanfetch 远端抓取链（mcp_hub.fetch_mode 非 off 时）

# 豆包联网搜索 Global / Custom（mode=doubao/hybrid；apipool 需显式加入 engines）
# 开通: https://console.volcengine.com/search-infinity/web-search
# API Key 获取: https://console.volcengine.com/search-infinity/api-key
# 免费档每月默认 500 积分；apipool.weights.doubao 默认 500
doubao:
  enabled: true             # API 源开关；false 保留 api_key/sk_list
  api_key: ""               # 环境变量: DOUBAO_SEARCH_API_KEY（兼容 ASK_ECHO_SEARCH_INFINITY_API_KEY）
  sk_list: []               # 多 Key 轮询列表（优先级高于 api_key；重复 Key 自动去重）
  version: global           # global（默认）/ custom
  num_results: 10           # Global 最大 20；Custom 最大 50
  max_snippet_length: 500   # Global: 单片段最大 tokens，最大 3000
  max_image_count_per_doc: 0 # Global: 图片数，默认 0
  icp_host_only: false      # Global: 仅搜索国内 ICP 备案网站
  time_range: ""            # Custom 默认时间范围；MCP 请求级 time_range 优先（映射 OneDay/OneWeek/OneMonth/OneYear；Global 忽略）
  auth_level: 0             # Custom: 0=默认，1=仅非常权威来源
  query_rewrite: false      # Custom: 是否启用查询改写
  need_content: false       # Custom: 是否请求网页正文

# 腾讯云元宝搜索（API KEY 方式；mode=yuanbao/hybrid；apipool 需显式加入 engines）
# 文档: https://cloud.tencent.com/document/product/1806/130615
# 控制台: https://console.cloud.tencent.com/wsapi/index
# 每月免费额度 2000 次，超出后按量后付费（约 20 元/千次，以官网计费为准）；
# 默认本地月上限 2000 次，达到后停止调用并回退其他来源，避免意外后付费。
yuanbao:
  enabled: true             # API 源开关；false 保留 api_key/sk_list
  api_key: ""               # 环境变量: TENCENTCLOUD_WSA_APIKEY（sk_list 为空时自动作为单元素列表）
  sk_list: []               # 多 Key 轮询列表（优先级高于 api_key；重复 Key 自动去重）
  num_results: 0            # 0=不传 Cnt（上游默认 10）；其余收敛到 10/20/30/40/50
  mode: 0                   # 0=公开网页 / 1=权威垂直信源 / 2=混合；0 不传（兼容极速版）
  site: ""                  # 指定站点（qq.com）或过滤（exclude:qq.com|sohu.com，最多 5 个）
  industry: ""              # gov / news / acad / finance
  freshness: ""             # 默认时效 dN/mN/yN/日期；MCP 请求级 time_range 优先
  monthly_limit: 2000       # 本端月调用上限；0=不限制（显式承担后付费风险），正数=自定义
  state_path: ""            # 月计数落盘路径；空 = exe 同目录 data/yuanbao-quota.json

# TinyFish Search/Fetch API（mode=apipool 需显式加入 engines；hybrid 有 Key 自动参与）
# 免费额度：搜索 12000 次/天（30 请求/分钟）、fetch 1000 URL/天（150 URL/分钟，
# 按成功抓取的 URL 计数），均 00:00 UTC 重置。仅 Key 档，无匿名档。
# fetch 能力接入 cleanfetch 远端抓取链（mcp_hub.fetch_mode 非 off 时作为托管 MCP 之后的兜底，按 URL 计数）。
tinyfish:
  enabled: true             # API 源开关；false 保留 api_key/sk_list
  api_key: ""               # TinyFish API Key（https://docs.tinyfish.ai）
  sk_list: []               # 多 Key 轮转列表（优先级高于 api_key）

# Keenable Search/Fetch API（mode=apipool 需显式加入 engines）
# 免费 10 请求/秒；keyed 端点按 credits 计费，未配 Key 自动走 public 免 Key 端点
# （按出口 IP 限流、不消耗 credits）；public 档默认不自动参与 hybrid，需显式 enabled: true。
# fetch 仅供已索引 URL（live: true 强制源站实抓）；同样接入 cleanfetch 远端抓取链。
keenable:
  enabled: false            # API 源开关；public 免 Key 档需显式 true 才参与 hybrid
  api_key: ""               # Keenable API Key（keen_ 前缀，https://docs.keenable.ai）
  sk_list: []               # 多 Key 轮转列表（优先级高于 api_key）
  live: false               # fetch 是否强制源站实抓（true 可抓未索引 URL）

# Firecrawl Search API（mode=firecrawl/apipool/hybrid 时可用；零 Key 档国内直连可用）
# 零 Key：POST /v2/search 不带鉴权，按出口 IP 每月 1000 credits（实测约 500 次/月）；
# 配 Key 后走 Bearer 鉴权档。零 Key 档默认不自动参与 hybrid，需显式 enabled: true
# 或写入 apipool.engines。单次结果数上限 20，默认 5。
firecrawl:
  enabled: false            # API 源开关；零 Key 档需显式 true 才参与 hybrid
  api_key: ""               # 环境变量: FIRECRAWL_API_KEY（fc- 前缀）
  sk_list: []               # 多 Key 轮转列表（优先级高于 api_key）
  num_results: 5            # 单次结果数（默认 5，上限 20）
  include_news: false       # 同时请求 news 源（默认仅 web）

# You.com Search API（mode=youcom/apipool/hybrid 时可用）
# 有 Key 走 REST（X-API-Key）；无 Key 走免费 MCP（https://api.you.com/mcp/free，
# 按出口 IP 每天 100 次查询）。国内直连通常超时，proxy_required 默认 true，
# 无可解析代理时快速失败；国际出口可显式 false 允许直连。
# 依赖代理时还需开启 proxy.api_providers: true（其默认 false 强制 API 供应商直连）。
# 免费档默认不自动参与 hybrid，需显式 enabled: true 或写入 apipool.engines。
# 免费档上游限制 50 词/400 字符，超长查询会按词边界截断后再提交；有 Key 的 REST 路径不截断。
youcom:
  enabled: false            # API 源开关；免费 MCP 档需显式 true 才参与 hybrid
  api_key: ""               # 环境变量: YDC_API_KEY（兼容 YOU_API_KEY）
  sk_list: []               # 多 Key 轮转列表（优先级高于 api_key）
  num_results: 10           # 单次结果数（默认 10，上限 50）
  proxy_required: true      # 无可用代理时快速失败；国际出口可设 false 直连

# Bing 引擎（兜底 + engine 模式主力，无需 Key）
# 仅控制 Bing 源，不是 smartsearch 工具总开关
bing:
  enabled: true             # 总开关
  blocked: []               # Bing 专用屏蔽（与 black_list_host 合并）

# 360 引擎（so.com，中文第二索引，无需 Key、无需代理，2026-10-06 出口实测可用）
so360:
  enabled: false            # 总开关（默认 false）
  blocked: []               # 360 专用屏蔽（与 black_list_host 合并）
  # per_sec: 3              # 每秒限流（默认 3）
  # per_min: 60             # 每分钟限流（默认 60）
  # safe_search: 0          # 安全搜索：0=关, 1/2=开（secure=1）

# 搜狗引擎（sogou.com，中文第三索引，无需 Key、无需代理，2026-11-20 出口实测可用）
sogou:
  enabled: false            # 总开关（默认 false）
  blocked: []               # 搜狗专用屏蔽（与 black_list_host 合并）
  # per_sec: 2              # 每秒限流（默认 2）
  # per_min: 30             # 每分钟限流（默认 30）

# Mojeek 引擎（mojeek.com，独立英文索引，无需 Key；altcha PoW 自动求解）
mojeek:
  enabled: false            # 总开关（默认 false）
  blocked: []               # Mojeek 专用屏蔽（与 black_list_host 合并）
  # per_sec: 1              # 每秒限流（默认 1）
  # per_min: 20             # 每分钟限流（默认 20）
  # safe_search: 0          # 安全搜索：0=关, 1/2=开（safe=1）

# Wikipedia 引擎（MediaWiki API，零 Key，参考型来源；需代理）
wikipedia:
  enabled: false            # 总开关（默认 false）
  # lang: zh                # 语言版本（默认 zh）
  # num_results: 10         # 单次结果数（默认 10，上限 50）
  # per_sec: 1              # 每秒限流（默认 1，MediaWiki 礼仪取保守值）
  # per_min: 30             # 每分钟限流（默认 30）

# Google News RSS 引擎（零 Key，独立新闻索引，带结构化发布日期；需代理）
google_news:
  enabled: false            # 总开关（默认 false）
  # edition: zh-CN          # 新闻版本（默认 zh-CN；zh-CN/zh-TW/en-US/en-GB/ja-JP/ko-KR）
  # num_results: 10         # 单次结果数（默认 10）
  # per_sec: 1              # 每秒限流（默认 1）
  # per_min: 30             # 每分钟限流（默认 30）

# GitHub 引擎（REST API，零 Key 匿名档可用，国内直连可达无需代理）
# 匿名 search 10/min；配 PAT 提额 30/min（core 60/h → 5000/h）；
# cleanfetch 对 github.com 仓库/blob 页的站点特判与引擎复用同一批 token
github:
  enabled: false            # 总开关（默认 false）
  # api_key: ""             # PAT（github_pat_/ghp_ 前缀）；环境变量 GITHUB_TOKEN
  # token_list:             # 多 PAT 轮转列表（优先级高于 api_key）
  #   - "github_pat_xxxx"
  # num_results: 10         # 单次结果数（默认 10，上限 50）
  # per_min: 30             # search 每分钟限流（默认按是否配 token 取 10/30）

# DuckDuckGo 引擎（需代理，无需 Key）
duckduckgo:
  enabled: true             # 总开关（代理可用时自动参与搜索）
  blocked: []               # DuckDuckGo 专用屏蔽（与 black_list_host 合并）

# Google 引擎（默认禁用，被反爬拦截暂不可用）
google:
  enabled: false            # 显式 true 可尝试启用，但可能返回安全挑战页面
  blocked: []               # Google 专用屏蔽（与 black_list_host 合并）

# 学术引擎（无需 Key）
academic:
  enabled: true             # 总开关，开启后注册 academicsearch 工具
  bing_fallback: true       # 兼容保留键；当前 academicsearch 不调用 Bing
  enhance: true             # 学术评分增强（RRF 融合 + 引用数/期刊权威/PDF/新鲜度信号），默认 true
  threshold: 0.02           # 学术结果阀值（比通用搜索更宽松），默认 0.02
  # Semantic Scholar 可选 API key（匿名限流严格，带 key 连续 429 自动降级匿名）
  # semantic_scholar_api_key: ""   # 环境变量: SEMANTIC_SCHOLAR_API_KEY
  # openalex_api_key: ""          # 环境变量: OPENALEX_API_KEY
  # Unpaywall 邮箱：结果有 DOI 且无 PDF 时补 OA 全文链接；留空则跳过、不报错
  # unpaywall_email: "you@example.com"   # 环境变量: UNPAYWALL_EMAIL
  disable_arxiv: false
  disable_crossref: false
  disable_openalex: false
  disable_pubmed: false
  disable_semantic_scholar: true    # 默认禁用（开启后自动通过代理访问）
  disable_google_scholar: true      # 默认禁用（开启后自动通过代理访问）
  disable_europepmc: false  # Europe PMC 生物医学增补源（国内可直连）
  disable_dblp: false       # DBLP CS 会议/期刊索引（国内可直连）
  disable_doaj: false       # DOAJ 开放获取期刊（国内可直连）

# 代理（默认自动检测系统代理，无需手动配置）
proxy:
  enabled: false          # 留空→自动检测；true→使用 endpoint；false→禁用
  endpoint: "http://127.0.0.1:7897"  # 仅 enabled: true 时生效
  # API 供应商上游请求（百度千帆/Tavily/Exa/AnySearch/豆包/元宝/Firecrawl/You.com/LLM 等）是否走代理。
  # 默认 false = 强制直连：即使系统设了 HTTP_PROXY/HTTPS_PROXY 环境变量也不会
  # 被静默劫持（供应商请求对环境变量代理免疫）。true 时与引擎代理共用
  # enabled/endpoint/自动检测同一套解析。
  api_providers: false
  # 注意：AnySearch 这类小众供应商的 DNS 解析可能异常（官方 GTM 曾只返回
  # 单个海外 IP），直连下走系统 DNS；若解析到不可达地址可在 hosts 里固定
  # 正确 IP，或开启 api_providers 走代理绕开本地 DNS 污染。

# LLM 摘要（可选）
llm:
  base_url: "https://api.openai.com/v1"   # 环境变量: LLM_BASE_URL
  api_key: ""                               # 环境变量: LLM_API_KEY
  model_id: "gpt-4o-mini"
  summary_progress_interval: 1              # 摘要进度推送最小间隔（秒），默认 1
  timeout_sec: 60                           # 单次 LLM 调用整体超时（秒，含流式全程），默认 60；
                                            # 超时按摘要失败处理，搜索回退原始结果

# 缓存（默认关闭）
cache:
  # enabled: true            # 不设置时默认关闭（v3.5.0 起）；显式 true 启用
  # storage_path: ""         # 未配置时默认 exe 同目录 cache/websearch-cache.db
  cleanup_interval: 30      # 清理间隔（分钟），最大 360
  max_open_conns: 2         # SQLite 连接池上限（默认 2，上限 32）；每条连接自带约 2 MB 页缓存

# 搜索历史（默认关闭；FTS5 全文检索「自己查过的东西」）
# 启用后每次 smartsearch 成功自动写入 query + 结果快照（标题/URL/截断摘要，最多 20 条/次），
# 并注册 search_history MCP 工具；数据只落本地 SQLite、不出网，不含密钥。
# search_history:
#   enabled: true             # 显式 true 启用；关闭时不建库、不注册工具
#   storage_path: ""          # 未配置时默认 exe 同目录 history/search-history.db
#   retention_days: 30        # 保留天数，默认 30；过期行每小时自动清理
#   max_open_conns: 1         # SQLite 连接池上限（默认 1，上限 32）

# 本机控制中心（默认关闭；仅被动记录真实调用，不主动探测，不保存完整查询或 URL）
# 推荐用独立配置文件 dashboard.yaml 管理（主配置同目录，样例见 dashboard.example.yaml）：
# 按字段覆盖这里的 dashboard: 块；删除该文件并重启 = 完整回退。
# 管理员口令 / 访问网段 / 额度 / 品牌主题建议只写在 dashboard.yaml（WebUI 无法修改）。
# 完整配置项与字段说明见 docs/dashboard.md（含快捷方式落位 shortcut 与品牌 footer）。
# dashboard:
#   enabled: false
#   storage_path: "./data/dashboard.db"
#   retention_days: 30       # 明细保留天数；每日汇总长期保留
#   max_open_conns: 1        # 遥测库 SQLite 连接池上限（默认 1，上限 32）
#   secrets_path: "./data/dashboard-secrets.json" # 私密覆盖文件，不回显 Key
#   config_path: ""          # 独立配置文件路径；空 = 主配置同目录 dashboard.yaml
#   ui:
#     enabled: true          # false = 只保留 API，不挂载 /dashboard/ 页面
#     dir: ""                # 外挂前端目录（含 index.html）；空 = 内置 React 页面
#   admin_password: ""       # 管理操作口令（明文）；与 admin_password_sha256 二选一
#   admin_password_sha256: "" # 管理操作口令（SHA-256 十六进制）
#   allowed_networks: []     # 只读放行网段（CIDR/裸 IP）；空 = 仅本机 loopback
#   write_allowed_networks: [] # 独立操作白名单；空/非法 = 仅 loopback
#   quotas:
#     reset: monthly         # monthly / weekly / daily / none（仅手动重置）
#     reset_day: 1           # monthly 的每月重置日（1-28）
#     limits: {}             # 每供应商上限（次/周期），未配置默认 1000
#   brand:
#     title: ""              # 控制台标题，默认 "WebSearch 控制中心"
#     logo: ""               # http(s) URL 或本地图片路径；空 = 内置 W+放大镜
#     theme: ""              # green（默认）/ blue / mono
#     accent: ""             # 自定义主色 #RRGGBB，覆盖主题主色
#     icon: ""               # 自定义快捷方式图标（.ico 路径）；空 = 主题内置

# Jina Reader（可选，cleanfetch 失败时回退）
jina:
  api_key: ""               # 留空则不启用 Jina 回退
  base_url: ""              # 默认 https://r.jina.ai

# 增强型网页抓取（默认关闭）
cleanfetch:
  enabled: false            # 仅启用 URL 抓取；cleanfetch 始终注册，result_ref 读取与 smartsearch.fetch_top_n 不受约束
  file_output_dir: ""       # 默认 exe 同目录 fetchdata/
  file_ttl_hours: 24        # 临时文件保留时长（小时）
  max_inline_lines: 100     # 超过此行数存文件
  max_inline_chars: 0       # 超过此字符数存文件，0=不限
  timeout_sec: 30           # 单个 URL 整条抓取链预算（秒），默认 30；其中预留 1s 收尾
  total_timeout_sec: 20     # 整个 cleanfetch 调用的总预算（秒），默认 20；批量时覆盖所有 URL
  max_fetch_size_mb: 10     # HEAD 预检最大文件大小（MB），超过拒绝抓取（默认 10）；也是 fetch_top_n 单条正文字节上限
  use_system_proxy: false   # 自动使用系统代理（环境变量+注册表），默认 false
  auto_proxy: true          # 原生 cleanfetch/PDF 抓取自动跟随全局代理（含系统代理检测），默认 true；false = 强制直连
  max_retries: 1            # 最大重试次数（上游对 429/502/503 与传输错误重试），默认 1

`file_output_dir` 下的网页/PDF 文件由 go-webfetch 独占创建，文件名含时间、标题与 URL hash；同秒同标题的并发批量抓取会得到不同文件，`result_ref` 各自独立，互不覆盖。

# 站点特判抓取的 no-proxy 黑名单（默认空；命中后 fetch_top_n 只保留摘要）
sitefetch:
  blocklist_file: data/sitefetch_no_proxy.json  # JSON 文件；相对路径按配置文件目录解析
  no_proxy_hosts: []        # direct 状态生效；支持 example.com / *.example.com
  failure_ttl_min: 30       # 有代理时的瞬时失败 TTL；direct 失败持久保存

# PDF 解析工具（默认关闭，独立于 cleanfetch）
# MinerU AI 增强（可选）：有 Token 用精准 API（远程 URL，≤200MB/600页），无 Token 用 Agent 轻量 API（本地文件，≤10MB/20页）
# 获取 Token: https://mineru.net/apiManage | 环境变量: MINERU_TOKEN
pdf_parser:
  # max_pages: 20            # 省略 pages 时一次最多解析的页数（默认 20）
  enabled: false            # 显式 true 才启用
  # mineru_token: ""        # JWT Token，有则启用精准 API
  # mineru_model: "pipeline" # pipeline(默认) / vlm(推荐)
  # mineru_ocr: false        # 扫描件 OCR 回退（本地库读不到文本时启用）
  # mineru_formula: true     # 公式识别（默认 true）
  # mineru_table: true       # 表格识别（默认 true）
  # mineru_lang: "ch"        # 文档语言（默认 ch）
  # mineru_page_limit: 600   # 精准 API 单任务页数上限（默认 600，对齐 MinerU 官方限制）
  # mineru_page_batch_size: 0 # 本地裁切回退的自动分批大小：0=不分批（超上限即拒绝）；10-200=每批页数，串行提交
  # mineru_page_budget: 0    # 单次调用 MinerU 页数预算（0=等于 mineru_page_limit）；耗尽时返回已解析部分并提示续读
  # 实验性：PDFium 动态库文本后端（可选）
  # 把 pdfium.dll（Windows）或 libpdfium.so（Linux）放到 exe 同目录即可；
  # 动态库按需加载，缺失/加载失败时自动回退纯 Go 解析。
  # pdfium:
  #   enabled: true           # 三态：省略=自动检测（库存在则启用 fallback）；true=强制启用；false=关闭
  #   path: ""                # 相对路径按 exe / exe/third_party/pdfium/<架构> / 配置目录 / 配置目录/third_party/pdfium/<架构> 依次查找；空=平台默认文件名
  #   mode: fallback          # fallback=本地库失败后试一次；primary=优先 PDFium（实验性）

# Everything 本地文件检索（file_search 工具，可选；仅 Windows + Everything HTTP Server）
# 注意：任何 Linux 发行版不建议启用，除非 WSL 下显式配置 everything.url 指向 Windows 宿主；非 Windows 且未显式配置 url 时不会探测、工具不暴露。
# 无 enabled 开关：首个 MCP 客户端接入时探测 everything.url（延迟探测，避免与
# Everything 自启动的时序竞争），连通且鉴权通过才注册 file_search 工具，
# 探测不过（Everything 未运行 / HTTP Server 未启用 / 鉴权失败）则不暴露，不影响其它功能。
# everything:
#   url: "http://127.0.0.1:4180"   # HTTP Server 地址（Everything 工具→选项→HTTP Server）
#   username: ""                   # 服务端启用鉴权时的 Basic 用户名/密码
#   password: ""
#   roots: []                      # 目录白名单（绝对路径）：非空时检索强制限定在白名单内，防越界
#   max_results: 10                # 单页返回条数（默认 10，硬上限 20；更多结果用 page 翻页）
#   timeout_sec: 5                 # 单次请求超时（秒）
#   noise_dirs: ~                  # 噪声目录降权：nil=内置默认（node_modules/.git/target 等）；空数组=关闭
#   min_alignment: 0               # 词汇对齐阈值（0~1）：低于阈值的弱结果丢弃防打爆上下文，0=只重排不过滤

# 搜索结果过滤与输出格式（可选）
# smartsearch:
#   max_size: 10          # 全局最大结果数（按 score 排序后截断），0 = 不限
#   fetch_top_n: 0        # 服务端默认抓取正文条数（agent 未传 fetch_top_n 时生效），0 = 不抓取，1-5 = 抓前 N 条
#   fetch_top_n_timeout_sec: 20 # 正文补抓总预算（秒），默认 20；批量查询共用同一份，超预算保留摘要，始终与父 ctx 取更短者
#   show_meta: true       # 输出中显示引擎来源和相关性分数（默认 true）
#   enhance: true         # 本地评分增强（RRF 融合 + 词汇对齐 + 域名品质 + 多层 Boost + 阀值过滤），默认 true
#   primary_source_boost: true # 数据/统计意图下的官方一手源加分（FirstData 式权威层级），默认 true
#   relevance_threshold: 0.05  # 增强后相关性阀值，低于此值过滤（Top-1 保护），默认 0.05
#   inline_max_chars: 32768    # smartsearch 渲染响应内联字符上限，超限整体落盘临时文件（cleanfetch.file_output_dir 目录下
#                              # search-*.md，保留 7 天）；响应内保留溯源头/统计/路径/读取提示/失败清单。
#                              # 0 = 默认 32768，负数 = 禁用 smartsearch 落盘恒内联；
#                              # 其它工具的文本输出固定统一上限 32768 字符，超限同样落盘并返回 result_ref（保留开头/结尾预览）
#   off_topic_guard: shadow    # off-topic 整桶守卫：shadow（默认，疑似诱饵整桶只记失败清单与日志、不丢弃结果）/
#                              # enforce（整桶丢弃并在失败清单透出）/ off（完全关闭）
#   engine_timeout_sec: 10     # 单引擎软超时（秒）：超时引擎按 timeout 进失败清单，其余引擎结果照常返回；
#                              # 0 = 默认 10s，负数 = 只依赖请求 ctx 死线
#   success_grace_sec: 4       # 首个非空成功结果后的宽限等待（秒）：其余引擎在宽限内返回即合并，逾期未返回按 timeout；
#                              # 0 = 默认 4s，负数 = 关闭（等全部引擎或各自软超时）
#   content_dedup: true        # 正文近重复过滤：去 URL 后 8 字符片段 80% 以上覆盖视为重复（短文本豁免），默认 true
#   mmr:                       # MMR 多样性重排（打散同话题高相似结果）
#     enabled: true            # 总开关（默认 true）
#     lambda: 0.7              # 相关性-多样性权衡系数 [0,1]，越高越偏相关性（默认 0.7）
#     target_count: 0          # MMR 后目标条数，0 = 跟随 max_size（默认 max_size 上限；max_size 不限时不额外截断）
#   engines:              # 按引擎名配置（引擎名: tavily_api, exa, baidu_api, baidu, so360, bing, google, duckduckgo, anysearch, doubao, yuanbao）
#     tavily_api:
#       min_score: 0.5    # Tavily API 最低相关性分数阈值（0 = 不过滤）
#       max_size: 6       # Tavily API 单引擎最大结果数（默认 4）
#       weight: 1.0       # 引擎权重，影响 RRF 融合分（enhance=true 时生效），0 = 默认 1.0
#     exa:
#       min_score: 0      # Exa 不回传 score，此字段无效
#       max_size: 4       # Exa 单引擎最大结果数
#       weight: 1.0
#     baidu_api:
#       min_score: 0      # 百度千帆搜索不回传 score（enable_ai_search 控制端点）
#       max_size: 5
#       weight: 1.0
#     baidu:
#       min_score: 0      # 百度网页搜索不回传 score
#       max_size: 5
#       weight: 1.0
#     bing:
#       min_score: 0      # Bing 不回传 score，此字段无效
#       max_size: 4
#       weight: 1.0
#     google:
#       min_score: 0      # Google 不回传 score，此字段无效
#       max_size: 4
#       weight: 1.0
#     duckduckgo:
#       min_score: 0      # DuckDuckGo 不回传 score，此字段无效
#       max_size: 4
#       weight: 1.0
#     anysearch:
#       min_score: 0      # AnySearch 不回传 score，此字段无效
#       max_size: 4
#       weight: 1.0
#     doubao:
#       min_score: 0      # Custom 回传 score；Global 不回传
#       max_size: 4
#       weight: 1.0
#     yuanbao:
#       min_score: 0      # 上游回传 0~1 相关性分数
#       max_size: 4
#       weight: 1.0

# MCP Hub 零 Key 级联（可选，mode=mcphub 时作为搜索引擎）
# fetch_mode 非 off 时，cleanfetch 远端抓取链按「同一批 MCP server（会渲染 JS，优先）、
# 再供应商 fetch API（tinyfish/keenable/anysearch extract，纯 HTTP 抓取）」顺序抓取
# （需 cleanfetch.enabled=true；mode=mcphub 时复用搜索 hub）
# 注意：托管 MCP 的 exa/anysearch 与 apipool 的同名供应商指向同一上游服务的不同入口
# （前者多走匿名档、按出口 IP 限流；后者用你配置的 Key），两者额度口径独立但共用出口 IP。
# 调用上游时透传入站 MCP 请求的 User-Agent（agent 宿主的真实 UA）；
# stdio、后台任务或 UA 非法时回退内置桌面 UA。
# 时间过滤：仅 firecrawl 的 firecrawl_search 支持 tbs（按 smartsearch.time_range 生成自定义日期区间）；
# parallel / anysearch / exa 的 MCP 工具无时间字段，会忽略过滤；显式 time_range 且结果未应用时响应头提示。
# 自定义 MCP 上游可通过 Go 扩展包注册（mcphub.RegisterUpstream，见 docs/extending.md）；
# 纯配置上游 DSL 草案见 docs/mcphub-custom-upstream-design.md（尚未启用实现）。
# mcp_hub:
#   enabled: true
#   strategy: priority      # priority（默认，稳定优先）/ round-robin（跨请求轮转起始 server）
#   timeout_sec: 20         # 单次搜索超时
#   fetch_timeout_sec: 45   # 整次 hub fetch（含后端级联）
#   cooldown_sec: 60        # 失败冷却（秒），期间跳过该 server；Keyless server 分搜索/抓取能力冷却，
#                           # Keyed server 先冷却 Key（鉴权/配额 30 分钟、限流按 Retry-After 封顶 10 分钟），池耗尽才降级 server 冷却
#   max_results: 10
#   max_fetch_chars: 200000 # 单页正文最大字符数，超出截断
#   fetch_mode: off         # off（默认）/ fallback / prefer
#   fetch_fanout: 0         # hub 抓取并发宽度：0=配置供应商数一半向上取整（默认），1=串行，N=最多 N 路
#   rotation_engines: []    # 加入主轮转池的本地引擎（MCP 之后轮转），如 [so360]；分摊 MCP 限流
#   fallback_engines: [bing, so360]  # 主轮转失败后的降级链（未启用自动跳过）；[] = 不降级，最终仍回退 Bing
#   servers:                # 省略 = parallel → anysearch → exa → firecrawl
#                           # 未配置 api_key/sk_list 走匿名档；Key 鉴权/配额/限流失败换下一把 Key，连接/超时冷却并级联
#     - name: parallel      # 可选 Key: https://platform.parallel.ai/
#     - name: anysearch     # 可选 Key: https://www.anysearch.com/console/api-keys
#     - name: exa           # 有代理则走代理、无代理直连；可选 Key: https://dashboard.exa.ai/api-keys
#     - name: firecrawl     # 有代理则走代理、无代理直连；可选 Key: https://www.firecrawl.dev/app/api-keys

# Apipool 模式配置（可选，mode=apipool 时生效）
# apipool:
#   strategy: weighted    # round-robin（默认）: 跨请求轮转起始供应商
#                         # priority: 始终从第一个供应商开始
#                         # weighted: 按权重加权随机选起始供应商（见 weights）
#   engines:              # 供应商优先级顺序（默认 [anysearch, baidu, tavily, exa]，网页引擎兜底始终在末尾）
#                         # 豆包/元宝不在默认列表；有 Key 时请显式加入
#     - anysearch
#     - baidu
#     - tavily
#     - exa
#     # - doubao
#     # - yuanbao
#   weights:              # weighted 策略权重（单 Key 权重，实际权重按可用 Key 数累加）
#     anysearch: 30000    # 默认值: anysearch=30000, baidu=1500, tavily=1200, exa=1200,
#     baidu: 1500         #   doubao=500（每月默认积分）, yuanbao=0（后付费源默认不参与加权起始）,
#     tavily: 1200        #   tinyfish=1200（免费 12000 次/天）, keenable=800（public 免 Key 档按 IP 限流）
#     exa: 1200
#     doubao: 500
#     yuanbao: 0          # 后付费源默认不参与加权起始；显式配正数才会被加权选中
#   mcphub_fallback: true # 把 mcp_hub 托管 MCP 级联作为后备补充源（默认 false）：
#                         # 追加在已配置供应商之后、baidu_web 之前；无 Key 也能提供额外匿名用量
#   mcphub_dedupe: true   # 跳过与 apipool 已启用供应商同源的托管 server（默认 true），
#                         # 例如 apipool 已有 anysearch/exa 时，mcphub 不再重复请求，避免叠加 IP 限流

# 日志滚动
log:
  max_size: 1               # 单文件最大 MB
  max_age: 1                # 保留天数
```

---

## 搜索源与模式路由

`baidu.enabled`、`tavily.enabled`、`exa.enabled`、`anysearch.enabled`、`doubao.enabled`、`yuanbao.enabled`、`tinyfish.enabled`、`keenable.enabled`、`firecrawl.enabled`、`youcom.enabled` 是各 API 的独立开关，省略时均视为 `true`，保持旧配置行为。关闭只停止参与路由，不删除 `api_key`、`sk_list` 或私密覆盖中的 Key。AnySearch 的有 Key 和无 Key 匿名档共用开关；Keenable 无 Key 时走 public 免 Key 档，但默认不自动参与 hybrid，需显式 `enabled: true` 或写入 `apipool.engines` 才启用；Firecrawl 零 Key 档与 You.com 免费 MCP 档同理，默认不自动参与 hybrid；You.com 无可用代理时按 `youcom.proxy_required` 快速失败。TinyFish 无 Key 时不参与（无匿名档）。`baidu.web_enabled` 单独控制百度网页源，不受 `baidu.enabled` 影响。元宝的 `yuanbao.monthly_limit` 在发请求前本地拦截，达到上限后该源按不可用处理，由其他来源回退。

开关决定源是否允许使用，`mode` 决定从允许源中如何选用：

| 模式 | 路由 |
|------|------|
| `engine` | 仅组合已启用的网页源，不因 API 开关开启而添加 API |
| `baidu` | 已启用且有 Key 的千帆 API，可回退至独立启用的百度网页源；无可用主源时使用已启用 Bing |
| `tavily` / `exa` / `doubao` / `yuanbao` | 对应已启用且有 Key 的 API；不可用时使用已启用 Bing |
| `firecrawl` | Firecrawl Search；无 Key 走零 Key 档，有 Key 走 Bearer 档；不可用时使用已启用 Bing |
| `youcom` | You.com Search；无 Key 走免费 MCP 档，有 Key 走 REST；无可用代理时快速失败，不可用时使用已启用 Bing |
| `anysearch` | 已启用的 AnySearch，有 Key 用 Key 池，否则匿名；关闭后仅可回退至已启用 Bing |
| `apipool` | 按 `apipool.engines` 顺序过滤禁用/不可用 API，再执行轮转与失败切换；已启用的网页引擎作为末尾兜底；全部为空时可使用已启用 Bing |
| `hybrid` | 并发组合已启用、可用的 API 与网页源；禁用源不参与，包括匿名 AnySearch |
| `mcphub` | 按 `mcp_hub.servers` 顺序级联托管 MCP；单个 server 失败冷却后切换，全部失败按 `fallback_engines` 降级（未启用引擎自动跳过）并最终回退已启用 Bing；每个 server 的 `api_key`/`sk_list` 可选，Key 鉴权/配额/限流失败先换下一把 Key，池耗尽才冷却 server |

**失败冷却分层**：API Key 池只在 Key 层冷却（鉴权/配额失败 30 分钟；429 优先按 `Retry-After`，缺失为 5 分钟，封顶 10 分钟），同供应商换下一把 Key 重试，池耗尽才报 `all_keys_failed` 并带最早恢复时间；无 Key 的按出口 IP 计额供应商（AnySearch 匿名档、Firecrawl 零 Key 档、You.com 免费 MCP 档、Keenable public 档）记录独立的供应商级冷却，不伪装成 Key 失效。`mcphub` 的 Keyless server 按能力分别冷却搜索与抓取（401/403 与配额 30 分钟，429 按 `Retry-After` 钳制到 [1s, 10m]、缺失回落 `mcp_hub.cooldown_sec`，传输/空结果用 `mcp_hub.cooldown_sec`）；配置了 Key 的 server 先按 Key 层规则轮换 Key，池耗尽后才降级为 server 冷却。本地引擎与 `mcphub` 自带冷却，`apipool` 不再叠加供应商冷却。

> **推荐**：零 Key 部署用 `mcphub`（托管 MCP 级联 + 本地引擎/Bing 降级）；有 API Key 时用 `apipool`（多供应商 Key 池轮转）。`mcphub` 的 `rotation_engines` 可把本地引擎加入轮转分摊限流；`exa`/`firecrawl` 默认按代理可用性自动启用/跳过。

`bing.enabled` 只控制 Bing 源及其回退，不是 `smartsearch` 的工具总开关。关闭 Bing 后，当前模式仍有其他可用路由时 `smartsearch` 继续可用；模式没有任何可用主源或回退时才不注册工具。

控制台提供 `hybrid`、`engine`、`apipool` 和单供应商四个入口；单供应商下选择原有六个供应商，保存的十种 `mode` 值不变。模式与所选供应商提供悬停、聚焦或点击展开的说明。`apipool` 的实际首选还由 `apipool.strategy` 与权重决定，不承诺总按列表顺序调用。供应商优先模式仍可能使用已启用的 Bing 回退，不代表完全独占该供应商。

`network` 当前只传入独立学术检索适配器，国内区域不注册 Semantic Scholar / Google Scholar；国际区域仍需各源开关和代理条件。它不是全局“国内/国外网页”选择，也不自动开代理。控制台将其放在高级学术连接设置。豆包站点范围独立使用 `doubao.icp_host_only`：Global 版 `true` 仅搜索国内 ICP 备案站点，`false` 不限制，并非“仅国外”；Custom 不消费此字段。版本与过滤位于供应商启动参数，保存并重启才生效，并失效旧搜索缓存。[官方 Global API](https://docs.volcengine.com/docs/Networkedsearch/doubao-search-global-edition?lang=zh)

学术搜索先从已注册源中按请求 `engines` 过滤。DOI 精确查询只使用该集合中的 Crossref/OpenAlex；arXiv ID 精确查询只使用其中的 arXiv。没有对应精确源时，仅在所选可用源执行普通检索，不跨源补查；指定源全部不可用时返回错误。关闭学术源同样约束精确查询。

`academic.bing_fallback` 是兼容保留键，当前学术链路不消费它，也不调用 Bing；学术源全部不可用时不会借助网页源注册 `academicsearch`。

---

## 控制中心安全与品牌（dashboard）

> 本文只覆盖安全要点；**完整配置参考**（含 `shortcut` 快捷方式落位、`brand.footer` 关于块、全部键的默认值）见 [dashboard.md](dashboard.md)。

### 访问与操作权限

| 场景 | 规则 |
|------|------|
| 读取（页面 + 只读 API） | 默认仅本机 loopback；`dashboard.allowed_networks` 显式放行的网段只读 |
| 免密运行态操作 | 解除单源或全部路由冷却、强刷 Tavily / TinyFish 官方额度、清搜索缓存、清空搜索历史、清理过期或全部合规临时抓取文件、手动重探 Everything、代理连通检查、单源试搜、单 URL 试抓。直接调用免密 POST 只需通过操作来源校验。默认仅 loopback，允许 `dashboard.write_allowed_networks` 中的显式来源。 |
| 验密的管理操作 | 设置保存与备份恢复、密钥管理、重启、额度重置与修正、查看 Everything 完整索引范围。须通过页面/API 访问边界和操作来源校验，并提供 `X-Admin-Password`。已配置用户名时还需 `X-Admin-User`。 |
| 管理员口令 | 只能配置在 `dashboard.yaml`（`admin_password` 明文或 `admin_password_sha256` 十六进制），WebUI 无法读取或修改。未配置时，验密操作禁用。 |

- 两份白名单均接受 CIDR 或裸 IP，任一条目非法时该白名单整体回退 loopback。实际连接来源决定访问权限。在浏览器内打开页面和执行操作应同时满足两份白名单要求。只在操作白名单中的来源可以直接调用九个免密 POST 端点。免密端点拒绝浏览器跨站请求，无 `Origin` 的原生调用仍检查 `RemoteAddr`。可能消耗供应商额度的诊断须确认后执行。
- Docker 固定发布到宿主回环，如 `-p 127.0.0.1:8338:8338`。宿主浏览器请求在容器内可能表现为 bridge 网关；须以服务端实际看到的请求来源 IP 为准，`docker inspect` 的网关地址只供核对，不能单独作为已实测的访问来源。需要宿主写入时，只把这个实测地址的 `/32` 同时加入读/写白名单，不放行整个 bridge 子网。

```yaml
# dashboard.yaml；地址仅示意，必须替换成服务端实测的宿主请求来源
dashboard:
  allowed_networks: ["172.17.0.1/32"]
  write_allowed_networks: ["172.17.0.1/32"]
  admin_password: "replace-with-a-private-admin-password"
```

- 未确认请求来源前保持 `write_allowed_networks: []`；不要照抄示意地址。独立 overlay 显式配置 `[]` 可清空主配置中的写白名单。
- 远程链路为明文 HTTP，只建议放行受信内网；不受信网络请走 SSH 隧道或带 TLS 的反向代理。
- 口令校验为常量时间比较；推荐配置 `admin_password_sha256`（`sha256sum` 明文的小写十六进制）避免明文落盘。

### 额度管理

- 本地用量 = 遥测中的真实成功调用（按供应商、按周期计数），不主动探测无官方端点的供应商；Tavily / TinyFish 官方用量端点可用时优先展示官方数字（TinyFish 为官方 `/usage` 当日调用数，搜索 12000 次/天、fetch 1000 URL/天免费档）。
- 上限 `quotas.limits` 未配置的供应商默认 **1000 次/周期**；周期 `reset` 支持 monthly / weekly / daily / none（仅手动）。
- WebUI「设置 → 额度管理」可手动重置（从现在重新累计）或把展示用量修正为指定值（真实记录不动），两者都遵守同一来源白名单与管理员口令规则。

### 品牌与主题

- `brand.theme`：`green`（默认，绿色办公）/ `blue`（蓝白科技）/ `mono`（黑白灰度·立体）；`brand.accent` 自定义主色（`#RRGGBB`）覆盖主题主色。
- `brand.title` / `brand.logo` 自定义标题与 logo（http(s) URL 或本地图片路径）；WebUI 内也提供仅存本浏览器的外观选择。
- `dashboard.ui.dir` 指向包含 `index.html` 的目录可整体替换控制中心前端；接口与最小示例见 [dashboard-api.md](dashboard-api.md)。
- 桌面快捷方式图标跟随 `brand.theme`：每次启动做一次轻量检查，主题变化即重建快捷方式（每主题独立 ico 文件，规避 Windows 图标缓存）。

### 客户端用量归组

- 识别来源：initialize 握手的 `clientInfo.name`（MCP 规范必带，权威）+ User-Agent 关键词归一化（兜底）；都拿不到记为 unknown。
- 仅用于控制台展示分组（最近 7 天工具层调用），不做主动探测，不影响搜索；前端在无任何客户端数据时自动隐藏该面板。

### 预设与默认启用

- 全新部署（无任何控制中心配置）首次 `start` / `install` 会自动生成 `dashboard.yaml`：默认启用 + 随机本机管理员口令（0600）。
- 用户显式配置过控制中心（主配置有 dashboard 块或 dashboard.yaml 已存在）时绝不静默追加；关闭 = 改 `enabled: false` 或删文件，运行时零遥测开销。

### 迁移与回退

- 老配置（无 `dashboard:` 块）零改动兼容：控制中心保持关闭，行为与上游一致。
- PR 时代已建过的 `dashboard.db` 会自动补建 `quota_state` 表；回退旧版本时该表被忽略。
- 回退到旧版本前建议删除桌面快捷方式（旧版本不识别 `open` 子命令）。

---

## 环境变量覆盖

| 环境变量 | 覆盖字段 | 说明 |
|----------|---------|------|
| `WEBSEARCH_CONFIG` | 配置文件路径 | 最高优先级 |
| `WEBSEARCH_DASHBOARD_CONFIG` | 控制中心独立配置路径 | 见 [dashboard.example.yaml](../dashboard.example.yaml) |
| `BAIDU_SK` | `baidu.api_key` | |
| `TAVILY_SK` | `tavily.api_key` | Tavily API Key（[获取地址](https://app.tavily.com/home)） |
| `EXA_API_KEY` | `exa.api_key` | Exa Web Search API Key（[获取地址](https://dashboard.exa.ai/api-keys)） |
| `ANYSEARCH_API_KEY` | `anysearch.api_key` | AnySearch API Key（[获取地址](https://www.anysearch.com/console/api-keys)） |
| `DOUBAO_SEARCH_API_KEY` | `doubao.api_key` | 豆包联网搜索 API Key（[控制台](https://console.volcengine.com/search-infinity/api-key)） |
| `ASK_ECHO_SEARCH_INFINITY_API_KEY` | `doubao.api_key` | 火山官方 MCP 兼容变量名 |
| `TENCENTCLOUD_WSA_APIKEY` | `yuanbao.api_key` | 腾讯云元宝搜索服务 API KEY（[控制台](https://console.cloud.tencent.com/wsapi/index)） |
| `FIRECRAWL_API_KEY` | `firecrawl.api_key` | Firecrawl API Key（[控制台](https://www.firecrawl.dev/app/api-keys)）；不配 Key 走零 Key 档 |
| `YDC_API_KEY` / `YOU_API_KEY` | `youcom.api_key` | You.com API Key（[控制台](https://you.com/platform)）；不配 Key 走免费 MCP 档 |
| `LLM_BASE_URL` | `llm.base_url` | |
| `LLM_API_KEY` | `llm.api_key` | |
| `LLM_SUMMARY_PROGRESS_INTERVAL` | `llm.summary_progress_interval` | |
| `MINERU_TOKEN` | `pdf_parser.mineru_token` | MinerU 精准解析 API Token |
| `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN` | `pdf_parser.llamaparse.token` | LlamaParse（LlamaCloud）解析 Key；前者优先 |

> Viper 的 `AutomaticEnv()` 还支持 `APP_` 前缀覆盖任意配置项。

---

## 默认值速查

| 字段 | 默认值 | 说明 |
|------|--------|------|
| `port` | 8338 | stop/kill/status 无配置时也用此端口 |
| `mode` | mcphub | 默认零 Key 托管 MCP 级联；按模式组合允许源，不可用时仅可使用已启用回退，AnySearch 无 Key 可走匿名档 |
| `baidu.enabled` / `tavily.enabled` / `exa.enabled` / `anysearch.enabled` / `doubao.enabled` / `yuanbao.enabled` / `tinyfish.enabled` / `keenable.enabled` / `firecrawl.enabled` / `youcom.enabled` | true（省略） | API 源独立开关；false 保留 Key，约束所有模式；AnySearch 匿名档同受约束；Firecrawl/You.com 零 Key 档默认不参与 hybrid |
| `dashboard.write_allowed_networks` | [] | 运行态和验密操作的独立来源白名单。默认仅 loopback，非法条目使白名单整体回退 loopback。 |
| `mcp_resources` | true | MCP Resource 观测开关：`search://capabilities` 与 `search://health`，只读、不含密钥、不占工具槽位 |
| `mcp_project_param` | true | MCP 工具输入 Schema 的内部 `project` 参数开关；false 从全部工具 Schema 隐藏，调用归属仍从 `X-WebSearch-Project` 请求头读取 |
| `mcp_stateless` | false | MCP 无状态 HTTP 模式：每个 POST 独立处理、免会话握手，便于水平扩展；GET SSE 返回 405 |
| `baidu.web_enabled` | false | 百度网页搜索引擎默认禁用（实测被 CAPTCHA 识别），出口 IP 干净时可显式开启 |
| `network` | china | 学术检索适配区域；不是网页来源、代理开关或豆包站点过滤 |
| `doubao.icp_host_only` | false | 仅 Global：true 限国内 ICP 备案站点，false 不限制；Custom 不使用 |
| `rate_limit.per_sec` | 3 | 全局限流 |
| `rate_limit.per_min` | 60 | 全局限流 |
| `limits.max_inflight` | 4 | 并发 `tools/call` 上限；0=默认，负数=不限制 |
| `limits.max_outbound` | 12 | 并发出站搜索/抓取上限；0=默认，负数=不限制 |
| `limits.queue_wait_ms` | 2000 | 满额排队预算；0=默认，负数=立即失败 |
| `memory.mode` | off | `off` 沿用 Go 默认 / `balanced` GOGC=75 空闲 60s 归还 / `aggressive` GOGC=40 空闲 10s 归还（2C2G 推荐） |
| `memory.limit_mb` | 0 | >0 时设置 Go 软内存上限；0 = 不设 |
| `apipool.strategy` | round-robin | `round-robin` 跨请求轮转供应商 / `priority` 固定优先级顺序 / `weighted` 加权随机 |
| `apipool.engines` | [anysearch, baidu, tavily, exa] | 供应商优先级顺序，网页引擎兜底始终在末尾；`doubao`/`yuanbao`/`tinyfish`/`keenable`/`firecrawl`/`youcom` 不在默认列表，有 Key（keenable/firecrawl/youcom 也可无 Key）时显式加入 |
| `apipool.weights` | anysearch=30000, baidu=1500, tavily=1200, exa=1200, doubao=500, yuanbao=0, tinyfish=1200, keenable=800, firecrawl=800, youcom=500 | weighted 策略单 Key 权重，实际权重按可用 Key 数累加；豆包 500 对齐免费档每月积分；元宝默认 0（后付费源不参与加权起始，需显式配权重）；TinyFish 1200 对齐免费搜索 12000 次/天，Keenable 800 为 public 免 Key 档，Firecrawl 800 对齐每月 1000 credits，You.com 500 对齐免费档每天 100 次 |
| `apipool.mcphub_fallback` | false | 把 mcp_hub 托管 MCP 级联作为后备补充供应商，追加在已配置供应商之后、baidu_web 之前 |
| `apipool.mcphub_dedupe` | true | 跳过与 apipool 已启用供应商同源的托管 server（anysearch/exa），避免同一出口 IP 叠加限流 |
| `doubao.version` | global | Global / Custom；两版并发走 hybrid，适配器内不提供 both |
| `doubao.num_results` | 10 | Global 最大 20；Custom 最大 50 |
| `doubao.time_range` | "" | Custom 默认时间范围；MCP 请求级 `time_range` 优先（映射 OneDay/OneWeek/OneMonth/OneYear） |
| `doubao.need_content` | true | Custom 请求网页正文（API 快速路径）；显式 false 退回摘要 |
| `yuanbao.monthly_limit` | 2000 | 本端月调用上限，达到后停止请求并回退其他来源；0=不限制（会产生后付费） |
| `yuanbao.num_results` | 0 | 0=不传 Cnt（上游默认 10）；其余收敛到 10/20/30/40/50 |
| `yuanbao.mode` | 0 | 0=公开网页 / 1=权威垂直信源 / 2=混合；0 不传（兼容极速版） |
| `yuanbao.freshness` | "" | 默认时效 dN/mN/yN/日期；MCP 请求级 `time_range` 优先 |
| `yuanbao.state_path` | exe 同目录 `data/yuanbao-quota.json` | 月调用计数落盘路径，重启后继续守住额度 |
| `anysearch.num_results` | 10 | 单次结果数；上游上限 10，超出自动钳制 |
| `anysearch.zone` | "" | 搜索区域偏好：`cn` / `intl`；省略 = 上游自动 |
| `anysearch.language` | "" | 结果语言偏好（如 `zh` / `en`）；省略 = 上游自动 |
| `anysearch` 匿名档 | 20 次/天（00:00 UTC 重置） | 无 Key 时按出口 IP 限流；402 表示当日额度耗尽，配置 Key 可继续 |
| `tinyfish.enabled` | true（省略） | TinyFish 源开关；无 Key 时该源不参与（仅 Key 档） |
| `keenable.enabled` | true（省略） | Keenable 源开关；无 Key 时 public 免 Key 档仍需显式 `true` 才参与 hybrid |
| `keenable.live` | false | fetch 是否强制源站实抓（true 可抓未索引 URL，跳过索引副本） |
| `firecrawl.enabled` | true（省略） | Firecrawl 源开关；无 Key 时零 Key 档仍需显式 `true` 才参与 hybrid |
| `firecrawl.num_results` | 5 | 单次结果数（上限 20）；零 Key 额度按结果计，默认保守 |
| `firecrawl.include_news` | false | 同时请求 news 源；默认只用 web |
| `youcom.enabled` | true（省略） | You.com 源开关；无 Key 时免费 MCP 档仍需显式 `true` 才参与 hybrid |
| `youcom.num_results` | 10 | 单次结果数（上限 50） |
| `youcom.proxy_required` | true | 无可用代理时快速失败；国际出口可设 false 直连 |
| `tavily.include_raw_content` | true | Tavily 请求返回页面原文（raw_content，快速路径）；显式 false 退回摘要片段 |
| `exa.include_text` | true | Exa 请求返回页面正文（contents.text） |
| `exa.text_max_characters` | 3000 | Exa 正文最大字符数 |
| `baidu.enable_ai_search` | true | true=智能搜索 chat/completions，false=网页搜索 web_search；不传 model 不产生 LLM 费用 |
| `bing.enabled` | true | 仅控制 Bing 源与回退，不是 smartsearch 工具总开关 |
| `duckduckgo.enabled` | true | 需代理，代理可用时自动参与 |
| `google.enabled` | false | 被反爬拦截，需显式启用 |
| `academic.enabled` | true | |
| `academic.bing_fallback` | true | 兼容保留键；当前 academicsearch 不使用 Bing |
| `academic.enhance` | true | 学术评分增强 |
| `academic.threshold` | 0.02 | 学术结果阀值 |
| `academic.disable_semantic_scholar` | true | 默认禁用，开启后自动走代理 |
| `academic.disable_google_scholar` | true | 默认禁用，开启后自动走代理 |
| `academic.semantic_scholar_api_key` | "" | 可选 API key，带 key 连续 429 自动降级匿名（环境变量 `SEMANTIC_SCHOLAR_API_KEY`） |
| `academic.openalex_api_key` | "" | OpenAlex 可选 API Key，关键词检索与 DOI 精确查询共用；空值使用出口 IP 共享匿名日额度（环境变量 `OPENALEX_API_KEY`） |
| `academic.unpaywall_email` | "" | Unpaywall OA 补链邮箱（结果有 DOI 且无 PDF 时补全）；空=跳过且不报错（环境变量 `UNPAYWALL_EMAIL`） |
| `academic.disable_europepmc` | false | Europe PMC 生物医学增补源，国内可直连 |
| `academic.disable_dblp` | false | DBLP CS 会议/期刊索引，国内可直连 |
| `academic.disable_doaj` | false | DOAJ 开放获取期刊，国内可直连 |
| `proxy.enabled` | 未设置 | 未设置时自动检测系统代理；显式 false 禁用；显式 true 使用 endpoint |
| `proxy.endpoint` | `http://127.0.0.1:7897` | 仅 `enabled: true` 时生效 |
| `proxy.api_providers` | false | API 供应商上游请求（千帆/Tavily/Exa/AnySearch/豆包/元宝/Firecrawl/You.com/LLM）是否走代理；false 强制直连，环境变量代理不生效 |
| `cleanfetch.enabled` | false | 仅启用 URL 抓取；工具始终注册，result_ref 正文读取与 `fetch_top_n` 不受限 |
| `cleanfetch.file_ttl_hours` | 24 | |
| `cleanfetch.max_inline_lines` | 100 | |
| `cleanfetch.timeout_sec` | 30 | 单个 URL 整条抓取链的预算：HEAD 预检 + 本地 webfetch/Jina + 远端 fallback 共享同一 deadline；其中预留 1 秒给收尾 |
| `cleanfetch.total_timeout_sec` | 20 | 整个 cleanfetch 调用的总预算；每条 URL 独立预算并并发执行，整批墙钟由最慢一条决定，超时后返回已完成的链路 |
| `trace_dump.enabled` | false | 按工具调用写 span 链路文件；开启后按 `max_size_mb` / `max_backups` / `max_age_days` 轮转 |
| `trace_dump.dir` | `<cache dir>/traces` | trace 链路输出目录 |
| `trace_dump.file_name` | trace.log | trace 文件名 |
| `trace_dump.max_size_mb` | 20 | 单文件上限（MB） |
| `trace_dump.max_backups` | 5 | 保留的历史文件数 |
| `trace_dump.max_age_days` | 7 | 历史文件保留天数 |

每行 JSONL 含 `total_ms`、`trace`；调用设置了预算时另有 `budget_ms`，超出预算时写 `over_ms`。`trace` 末尾的 `cleanup(Nms)` 是最后一个 span 之后的收尾耗时（session close、telemetry、trace 写入），批量抓取的 span 带 host 前缀以便区分并发链。
| `cleanfetch.max_fetch_size_mb` | 10 | HEAD 预检阈值；也是 `fetch_top_n` 单条正文字节上限 |
| `cleanfetch.use_system_proxy` | false | 自动使用系统代理（环境变量+注册表） |
| `cleanfetch.auto_proxy` | true | 原生 cleanfetch/PDF 抓取自动跟随全局代理；false = 强制直连（不影响 API 供应商的 `proxy.api_providers`） |
| `cleanfetch.max_retries` | 1 | 上游对 429/502/503 与传输错误的重试次数；失败页会在约 2s 后进入回退链 |
| `sitefetch.blocklist_file` | `data/sitefetch_no_proxy.json` | no-proxy 域名黑名单 JSON；相对路径按配置文件目录解析 |
| `sitefetch.no_proxy_hosts` | `[]` | 启动即生效的初始域名，支持 `example.com` / `*.example.com`；只匹配 `direct` 状态 |
| `sitefetch.failure_ttl_min` | 30 | 有代理时的瞬时网络失败负缓存 TTL（分钟）；`direct` 失败持久保存，不按时间过期 |
| `pdf_parser.enabled` | false | 独立于 cleanfetch |
| `pdf_parser.max_pages` | 20 | 省略 pages 时一次最多解析的页数；单个 pages 区间宽度上限 1000 页 |
| `pdf_parser.mineru_model` | pipeline | pipeline / vlm |
| `pdf_parser.mineru_formula` | true | 公式识别 |
| `pdf_parser.mineru_table` | true | 表格识别 |
| `pdf_parser.mineru_lang` | ch | 文档语言 |
| `pdf_parser.mineru_page_limit` | 600 | 精准 API 单任务页数上限；请求超出时触发本地 qpdf 裁切回退 |
| `pdf_parser.mineru_page_batch_size` | 0 | 裁切回退自动分批大小：0=不分批；10-200=每批页数（1-9 视为 0，>200 收敛到 200） |
| `pdf_parser.mineru_page_budget` | 0 | 单次调用 MinerU 页数预算（0=等于 page_limit）；预算耗尽返回已解析部分并提示续读页码 |
| `pdf_parser.ocr_providers` | [] | 云端 OCR 优先级（`mineru` / `llamaparse`）；省略 = MinerU → LlamaParse，仅已配置者参与；额度耗尽的供应商发请求前跳过 |
| `pdf_parser.llamaparse.token` | "" | LlamaParse Key；也可用 `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN` |
| `pdf_parser.llamaparse.tier` | cost_effective | fast(1 credit/页) / cost_effective(3/页) / agentic(10/页) / agentic_plus(25/页) |
| `pdf_parser.llamaparse.version` | latest | 解析版本；生产可固定日期版本 |
| `pdf_parser.llamaparse.monthly_credits` | 10000 | **用户自设**每月 credits 上限；0 或负数 = 不限制（会真实产生超额费用） |
| `pdf_parser.llamaparse.reserve_credits` | 0 | 每次请求额外保留的安全余量 |
| `pdf_parser.llamaparse.state_path` | data/llamaparse-quota.json | 月度账本落盘路径；进程内共享，重启后沿用 |
| `pdf_parser.llamaparse.remote_pdf` | true | 远程 PDF URL 走 `source_url` |
| `pdf_parser.llamaparse.disable_cache` | false | 关闭 LlamaParse 48h 结果缓存 |
| `pdf_parser.llamaparse.timeout_sec` | 180 | 单次 HTTP 请求超时（上传/创建/轮询），用于区分上传链路与上游处理慢 |
| `pdf_parser.llamaparse.max_wait_sec` | 600 | 单任务最长等待；任务已受理但超时归因为服务端处理慢 |
| `pdf_parser.pdfium.enabled` | 自动 | 三态：省略=自动检测（库存在则启用 fallback）；true=强制启用；false=关闭 |
| `pdf_parser.pdfium.path` | 平台默认 | `pdfium.dll` / `libpdfium.so`；相对路径按 exe 目录、exe/third_party/pdfium/&lt;架构&gt;、配置目录、配置目录/third_party/pdfium/&lt;架构&gt; 依次查找 |
| `pdf_parser.pdfium.mode` | fallback | fallback=本地库失败后试一次 PDFium；primary=优先 PDFium（实验性），失败后回退本地库 |
| `smartsearch.show_meta` | true | 输出中显示引擎来源和相关性分数 |
| `smartsearch.fetch_top_n` | 0 | 服务端默认抓取正文条数（agent 未传 `fetch_top_n` 参数时生效）；默认 0 = 与旧版一致不抓取，1-5 = 一次搜索即含正文（API 引擎走原文传参快速路径，网页引擎内部抓取） |
| `smartsearch.fetch_top_n_timeout_sec` | 20 | `fetch_top_n` 正文补抓总预算（秒）；批量查询共用同一份预算，超预算保留摘要，始终与父 ctx 取更短者；调小可更快返回，调大给慢站点更多时间 |
| `smartsearch.enhance` | true | 本地评分增强 |
| `smartsearch.primary_source_boost` | true | 数据/统计意图下的官方一手源加分（FirstData 式权威层级，`.gov`/`.gov.cn`、世界银行、IMF 等）；false = 关闭该分支 |
| `smartsearch.relevance_threshold` | 0.05 | 增强后相关性阀值 |
| `smartsearch.inline_max_chars` | 32768 | smartsearch 渲染响应内联字符上限；超限整体落盘临时文件（fetchdata/ 下 search-*.md，保留 7 天，响应内留路径与失败清单）。0 = 默认值，负数 = 禁用 smartsearch 落盘；其它工具的文本输出固定统一 32768 字符上限（超限落盘并返回 `result_ref` 与头尾预览） |
| `smartsearch.off_topic_guard` | shadow | off-topic 整桶守卫模式：shadow 只记录不丢弃 / enforce 整桶丢弃并透出 / off 关闭 |
| `smartsearch.engine_timeout_sec` | 10 | 单引擎软超时（秒）：超时引擎按 `timeout` 进失败清单，其余引擎结果照常返回；负数 = 只依赖请求 ctx 死线 |
| `smartsearch.success_grace_sec` | 4 | 首个非空成功结果后的宽限等待（秒）：其余引擎在宽限内返回即合并，逾期未返回按 `timeout` 进失败清单；0 = 默认 4s，负数 = 关闭 |
| `smartsearch.content_dedup` | true | 正文近重复过滤：去 URL 后按 8 字符片段比较，较短正文 ≥100 片段且 ≥80% 被另一结果覆盖即视为重复丢弃；短文本豁免；false = 关闭 |
| `so360.enabled` | false | 360 搜索引擎（so.com，中文第二索引，零 Key、国内直连可用；2026-10-06 出口实测） |
| `so360.blocked` | [] | 360 专用屏蔽域名（与 black_list_host 合并） |
| `sogou.enabled` | false | 搜狗搜索引擎（sogou.com，中文第三索引，零 Key、国内直连可用；2026-11-20 出口实测；antispider 拦截透传为该引擎失败） |
| `sogou.blocked` | [] | 搜狗专用屏蔽域名（与 black_list_host 合并） |
| `mojeek.enabled` | false | Mojeek 搜索引擎（mojeek.com，独立英文索引，零 Key；altcha PoW 挑战自动求解并缓存 `chllg`） |
| `mojeek.blocked` | [] | Mojeek 专用屏蔽域名（与 black_list_host 合并） |
| `wikipedia.enabled` | false | Wikipedia 引擎（MediaWiki API，零 Key，参考型来源；需代理，2026-10-06 出口实测） |
| `wikipedia.lang` | zh | 语言版本 |
| `google_news.enabled` | false | Google News RSS 引擎（零 Key 新闻索引，带结构化发布日期；需代理，2026-10-06 出口实测；跳转链接自动回源发布方 URL） |
| `google_news.edition` | zh-CN | 新闻版本（zh-CN/zh-TW/en-US/en-GB/ja-JP/ko-KR） |
| `github.enabled` | false | GitHub 引擎（REST API 仓库搜索，零 Key 匿名档 search 10/min；国内直连可达无需代理，2026-10-24 实测） |
| `github.api_key` | "" | PAT（github_pat_/ghp_ 前缀）；提额 search 30/min、core 5000/h；cleanfetch 仓库/blob 特判共用；环境变量 `GITHUB_TOKEN` |
| `github.token_list` | [] | 多 PAT 轮转列表（优先级高于 api_key） |
| `github.num_results` | 10 | 单次结果数（上限 50） |
| `github.per_min` | 10/30 | search 每分钟限流（默认按是否配 token 取匿名/提额档） |
| `smartsearch.mmr.enabled` | true | MMR 多样性重排 |
| `smartsearch.mmr.lambda` | 0.7 | 相关性-多样性权衡系数 |
| `cache.enabled` | false | 不设置时默认关闭（v3.5.0 起）；显式 true 启用（storage_path 默认 exe 同目录 cache/websearch-cache.db） |
| `cache.cleanup_interval` | 30 (min) | 最大 360 |
| `cache.max_open_conns` | 2 | SQLite 连接池上限；<=0 取默认，上限 32。每条连接自带一份页缓存（SQLite 默认 2 MB） |
| 缓存过期 | 6 小时 | 基于最近命中时间，硬编码不可配置 |
| `log.max_size` | 1 (MB) | |
| `log.max_age` | 1 (day) | |

PDFium 是实验性可选后端：平台整包会在 `third_party/pdfium/<架构>/` 携带标准动态库，服务按需懒加载、进程内串行调用，主程序保持纯 Go / 无 CGO / MIT。省略 `enabled` 时自动检测，库存在即启用 fallback；`fallback` 先走 ledongthuc，失败后尝试一次 PDFium，再进入 guard/MinerU 链路；`primary` 先走 PDFium，失败后回退 ledongthuc。该开关同时影响 `cleanfetch` 与 `pdf_parser` 的本地 PDF 文本路径。自动检测模式下库缺失保持静默；显式 `enabled: true` 时缺失或加载失败会记一次告警。PDFium 的 C 层崩溃无法被 Go recover，生产部署建议把动态库放在独立 worker 中；当前实现是进程内实验性接入。

配置 MinerU Token 后，本地 `pdf_parser` 默认在 PDF 旁做整本精准归档。`max_pages` 继续约束远程/文本提取请求；`mineru_page_budget` 限制每次新增本地解析页数，本地 `mineru_page_batch_size: 0` 则按单任务页限分批。关闭远程 PDF 开关或 OCR 回退不会禁止本地精准上传。

`pdf_parser.ocr_providers` 控制云端 OCR 的尝试顺序：本地扫描件读不到文本、或远程 PDF 走云端解析时，按顺序跳过未配置/本月额度耗尽的供应商。MinerU 排第一时本地 PDF 仍走整本精准归档；把 `llamaparse` 放第一可优先 LlamaParse。`llamaparse.monthly_credits` 是用户自设的本端月度 credits 上限，账本按 UTC 自然月落盘到 `state_path`，重启用同一文件继续累计；额度耗尽后该供应商在发请求前被跳过，不会先消耗再报错。默认 10000 对齐免费档，设为 0 或负数表示显式关闭本端限额（上游仍会按账户额度拒绝）。购买 credits 或升级套餐后如需本月立即恢复，停服后删除 `state_path` 指向的账本再启动；否则等到下个 UTC 月自动清零。

LlamaParse 的错误按链路归因：上传请求超时/连接重置会带文件体积与单次超时；上游 413 表示文件体积被拒；402/任务失败含 credit/quota 表示额度不足并直接把本地账本标记为耗尽；429 带 `Retry-After`；任务提交成功但超过 `max_wait_sec` 仍在排队/解析则归因为服务端处理慢。病态 PDF（例如异常大的字体嵌入）不做事先压缩门槛，直接透传给上游判定，由上述错误区分“body 过大/上传链路”与“服务端慢”。

获取 LlamaParse Key：

1. 打开 [LlamaCloud](https://cloud.llamaindex.ai/)，用常用方式登录。
2. 左侧导航点击 **API Key**。
3. 点击 **Generate New Key**。
4. 输入便于识别的名称，点击 **Create new key**。
5. 把 Key 写入 `pdf_parser.llamaparse.token`，或设置环境变量 `LLAMA_CLOUD_API_KEY`。

多供应商路由采用“配置优先级 + 能力/额度过滤 + 短期熔断”：429 冷却 60 秒，5xx/轮询网络错误/任务超时冷却 30 秒；401 禁用该客户端，需改配置或重启恢复。冷却期内跳过该供应商直接尝试下一家。默认 `["mineru","llamaparse"]` 偏成本；扫描件质量优先可改为 `["llamaparse","mineru"]`；大文件（>200MB）建议 LlamaParse 在前。完整评估见 [`pdf-parser-providers.md`](pdf-parser-providers.md)。

---

## 最小配置

```yaml
port: 8338
mode: mcphub
```

零 API Key 即可运行：默认走 mcphub 托管 MCP 级联（parallel → anysearch → exa → firecrawl），全部失败后按 fallback_engines 降级并最终回退 Bing，同时启用学术搜索引擎。
