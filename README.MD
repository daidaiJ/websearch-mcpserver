# websearch-mcpserver

> 轻量级 Web Search MCP Server — 零 API Key 即可运行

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
  <img src="docs/images/hero-banner.png" alt="多引擎搜索融合示意：百度 / Bing / DuckDuckGo / API 引擎 / 9 大学术源汇入本地编排，输出搜索结果、论文、网页 PDF 与本地文件" width="900">
</p>

用 Go 编写的 MCP 搜索服务。内置百度网页、Bing、DuckDuckGo 等通用引擎、Parallel / AnySearch / Exa / Firecrawl 四个零 Key 托管 MCP 上游和 9 个学术引擎，搜索、评分、缓存全部在本地完成。可作为 MCP 工具接入 Claude Code、Qwen Code、Cursor，也可作为 Go 模块单实例嵌入自有服务（边界见 [docs/api.md](docs/api.md)）。

**免费、国内可用、结果可直接给 LLM 消费。** 无 Key 也能搜；有 Key 才用 Key。

---

## 架构一览

分层设计：客户端最多面对 5 个 MCP 工具；引擎组由 `mode` 组装；评分、缓存、代理、抓取都在本进程内完成，查询不会经过第三方聚合服务。

<p align="center">
  <img src="docs/images/architecture.png" alt="系统组成架构：接入层、检索协议层与 dashboard、编排层、9 个通用引擎与 9 个学术引擎、支撑组件" width="900">
</p>

| 层 | 做什么 |
|----|--------|
| **接入** | Claude Code / Qwen Code / Cursor / HTTP API / 嵌入 Go 模块 |
| **协议** | `/mcp` 最多五个工具 · `/__admin` 进程管理 · `/dashboard` 可选本机控制台 · `/metrics` Prometheus 观测 |
| **编排** | `factory` / `mode` 组装 · `hybrid` / `apipool` / `mcphub` · `enhance`（RRF / Boost / MMR） |
| **引擎** | 通用：百度网页 / 千帆 / Bing / DDG / Tavily / Exa / AnySearch / 豆包 / 元宝 / TinyFish / Keenable + 4 个托管 MCP 上游；学术 9 源并行 |
| **支撑** | SQLite 缓存、系统代理自动检测、webfetch（SSRF 防护）、MinerU、LLM 流式摘要、Everything |

### 两种接入形态：stdio 与 HTTP daemon

两条链路共用同一个 `mcp.NewMCPServer(conf)` 和同一份 `config.yaml`，工具能力等价；差别在 transport 与管控 / 观测面：

<p align="center">
  <img src="docs/images/transport-modes.svg" alt="npm / dsh 的 stdio 链路与 Release / GHCR 的 HTTP daemon 链路对比，两者共用 mcp.NewMCPServer 内核" width="900">
</p>

| | npm / dsh（stdio） | Release / GHCR（HTTP daemon） |
|---|----|----|
| 进程 | dsh 的 MCP client 每个会话拉起一个 `cmd/cli` 子进程 | `websearch-mcpserver start` 常驻，refcount / PID 管理多客户端 |
| 协议 | stdin/stdout JSON-RPC，不监听端口 | `POST /mcp` Streamable HTTP，默认 `127.0.0.1:8338` |
| 工具 | 同一批最多 5 个工具 | 同一批最多 5 个工具 |
| 独有 | Node shim 只做平台包解析与 `spawn`，无 postinstall、无运行时下载 | `/dashboard/`、`/metrics`、`/__admin`、`auth_token`、SSE 进度推送 |
| 配置 | 缺省时走 `mode: mcphub` 内存默认值（零 Key 推荐），建议用 `WEBSEARCH_MCP_CONFIG` 指向个性化 `config.yaml` | `start` 首次自动生成完整 `config.yaml` |

> **HTTP daemon 是全特性的完全形态**；stdio 不是功能裁剪版，也不是「轻客户端拉起 daemon」——npm 里的 Node shim 只负责 `spawn`，被拉起的 Go 二进制本身就是完整 MCP server，只是不监听端口、没有管控与观测面。两种形态的配置文件通用，字段差异见 [docs/configuration.md](docs/configuration.md)。

更完整的回退链、代理检测与嵌入方式见 [docs/architecture.md](docs/architecture.md)。

---

## 面向 LLM 的工具链

五个检索工具互相衔接；已保存的长搜索、网页/PDF 正文通过 `cleanfetch` 分段读回，无需客户端访问容器文件。读取从 `offset=0` 开始，按 `next_offset` 续读到 `eof=true`。

单篇 DOI 可通过 `academicsearch` 的 [fulltext 全文发现](docs/search.md#academicsearch--学术论文检索) 补查公开来源并探测 PDF 文件头。用 `save_pdf=true` 核验并保存原件，也可用题名、第一作者姓氏和年份检索。

<p align="center">
  <img src="docs/images/toolchain.png" alt="smartsearch → academicsearch → cleanfetch → pdf_parser 工具链，以及 file_search 本地文件检索" width="900">
</p>

---

## 核心特性

| 能力 | 说明 |
|------|------|
| 零 Key 搜索 | 推荐 `mcphub`：Parallel / AnySearch / Exa / Firecrawl 托管 MCP 级联，失败冷却后切换，无需 API Key；`engine` 模式则走百度网页 + Bing 等本地引擎 |
| 多引擎融合 | 多种搜索模式、9 个通用引擎 + 4 个托管 MCP 上游 + 9 个学术引擎，主引擎失败自动回退；`smartsearch` 支持工具级 `include_domains` / `exclude_domains` 域名硬过滤（含子域、排除优先、抓取与截断前生效） |
| 相关性评分 | RRF 融合排名 + 词汇对齐 / 域名品质 / 共识 / 权威 / 时效加分，低分自动裁剪；MMR 打散转载 / 镜像 |
| 响应透明 | 失败清单、日期与检索溯源；请求取消贯穿各引擎并带单引擎软超时；超限搜索保留候选预览，完整结果落盘后提供 `result_ref`，通过 `cleanfetch` 的引用读取模式分段读取 |
| 学术搜索 | 9 大学术引擎并行，按引用数 / 期刊权威 / PDF 可用性 / 新鲜度评分；DOI 跨引擎去重 |
| 网页抓取 | `cleanfetch` 内置 SSRF / DNS rebinding 防护与超大文件预检，失败回退 Jina Reader；可选 `fetch_mode` 复用托管 MCP 抓取 |
| PDF 解析 | 有 Token 时，本地 PDF 默认 MinerU 整本精准归档，复用已保存页与任务，Markdown、图片和 ZIP 长期保存在 PDF 旁；Agent 可先抽查复用旧 Markdown。支持按预算分批与重启后接续；远程 PDF 保持精准解析及文本回退。配置 `pdf_parser.llamaparse.token` 后，本地扫描件与远程 PDF 可按 `ocr_providers` 顺序使用 LlamaParse CE（默认 3 credits/页，免费档 10,000 credits/月；用户可自设 `monthly_credits`，耗尽自动跳过）。可选实验性 PDFium 动态库文本后端（`pdf_parser.pdfium`；整包在 `third_party/pdfium/<架构>/` 携带标准库，GHCR 镜像、MCPB 与 npm 平台包也随附同一固定版本，存在时自动启用，缺失自动回退纯 Go）。 |
| LLM 摘要 | 可选接入 OpenAI 兼容 API 生成结构化摘要，支持流式推送 |
| 系统代理 | Clash 等开启系统代理后，海外引擎 / Jina Reader 自动走代理 |
| 本地文件检索 | `file_search` 基于 Everything 索引毫秒级定位本地文件，目录白名单防越界，词汇对齐二次过滤防上下文爆炸（需 Everything HTTP Server） |
| 本机控制台 | 可选 `dashboard.enabled`：内嵌 React 控制中心，六个页面覆盖总览、调用追踪、搜索源、工具与能力、诊断实验室和设置；支持 `dashboard.ui.dir` 外挂前端与 `no_ui` 精简构建；`GET /metrics` 始终提供进程内指标，启用控制台后追加脱敏遥测聚合 |
| 轻量部署 | 单二进制、无 CGO、引用计数进程管理；`config.slim.yaml` 面向 2C2G 瘦虚机（并发准入 + 缓存 + 内存归还），可作为单实例 Go 模块嵌入 |
| 中文 / 英文 | `language: auto|zh|en` 统一控制日志、MCP 工具描述与参数说明、控制中心界面；`auto` 按系统语言适配，控制中心另按浏览器语言每请求协商 |

---

## 搜索与评分管线

结果不是原始聚合。多引擎回传后在本地做去重、融合排名和多样性重排，再可选生成摘要：

<p align="center">
  <img src="docs/images/pipeline.png" alt="查询经 factory/mode、并发检索、去重、RRF、Boost、阈值、MMR 后返回" width="900">
</p>

---

## 设计背景与目标

现成的 MCP 搜索方案各有短板：厂商服务（Tavily / Exa 等）要 Key、按量付费、数据过第三方、国内访问不稳；自建 SearXNG 要维护 Python 服务，结果是未优化的原始聚合。本项目把这些能力收回本地：单二进制自带多引擎融合、9 大学术源、抓取与 PDF 解析，让搜索成为 LLM 的**免费、国内可用、结果可直接消费**的基础能力。

完整的立项动机、与现成方案的逐维度对比、以及设计原则（本地优先隐私默认 / 零成本起步 / 丰简由人 / 解耦可组合 / 面向 LLM 的完整工具链 / 场景化优化）见 [docs/design.md](docs/design.md)。

---

## 快速开始

```bash
# 1. 下载: https://github.com/daidaiJ/websearch-mcpserver/releases
#    推荐整包（Windows .zip / Linux+macOS .tar.gz）：含两个二进制、样例配置、skills/ 与 PDFium 动态库
# 2. 启动（无需手写配置，无需 API Key）
# Windows 开机自启动 可选
./websearch-mcpserver.exe install
#
#    首次 install 会在可执行文件目录自动生成一份可编辑的预设 config.yaml 和 autostart.vbs
./websearch-mcpserver start
# 或者点击
autostart.vbs
# 3. 注册到 MCP 客户端（见 docs/installation.md）
```

> 「零配置」= 首次启动自动生成与 `config.example.yaml` 相同的预设 `config.yaml`，改端口 / Key / 模式都改这一份文件。默认只监听 `127.0.0.1`；开放网卡（`host: 0.0.0.0`）时建议配置 `auth_token` 保护业务端点。
>
> 预设 `config.yaml` 默认已启用 `mode: mcphub`（零 Key 托管 MCP 级联，`mcp_hub.enabled` 默认为开）；只需纯本地网页引擎时把 `mode` 改为 `engine`。

或通过 MCP Hooks 实现会话自动启停（Qwen Code 示例，完整说明见 [docs/installation.md](docs/installation.md)）：

```json
{
  "hooks": {
    "SessionStart": [{ "matcher": "*", "hooks": [{ "type": "command", "command": "/path/to/websearch-mcpserver start", "timeout": 10000 }] }],
    "SessionEnd":   [{ "matcher": "*", "hooks": [{ "type": "command", "command": "/path/to/websearch-mcpserver stop",  "timeout": 10000 }] }]
  }
}
```

### 通过 npm 安装（dsh 插件 / 通用 MCP 客户端）

每个版本的 Release 产物就绪后，由单独的 `vX.Y.Z-npm` tag 发一组 npm 包（`v3.10.5-npm` → npm `3.10.5`）：四平台预编译二进制按 `os` / `cpu` 自动挑选，无 postinstall、无运行时下载、无需 API Key。Go 二进制随平台子包分发，Node 侧只有一个轻量的启动 shim。

```bash
# DeepSeek Harness：一行装成 dsh 插件（web profile）
dsh plugin --profile web add dsh-websearch-mcpserver
dsh --profile web --dump-config       # 应能看到 mcp-websearch 行
dsh web                               # web bundle 没有 HMR，必须重启

# 其他 MCP 客户端（Claude Code / Cursor / Qwen Code / ...）：装通用 stdio CLI
npm i -g websearch-mcp-cli
```

```json
{
  "mcpServers": {
    "websearch": { "command": "websearch-mcp-cli" }
  }
}
```

> **重要：装完只是「能跑」，最佳体验必须做个性化配置。**
> 零配置时 stdio 二进制走内存默认值（`mode: mcphub`，零 Key 托管 MCP 级联）：能搜，但多供应商 Key 池、学术源权重、抓取回退、代理适配、语言与结果预算这些决定质量的部分仍需要一份个性化配置。可用 `websearch-mcp-cli init --preset free|local|academic|apipool` 生成预设后再按需调整。

**请自己读，或者让 agent 代读**（推荐后者，省时间）：人类看 [docs/HUMAN_GUIDE.md](docs/HUMAN_GUIDE.md) 的调优路线 + [docs/configuration.md](docs/configuration.md) 的完整字段；agent 看 [docs/AGENT_GUIDE.md](docs/AGENT_GUIDE.md) + `docs/configuration.md` + `config.example.yaml`。

npm 装到的只有 Go 二进制，**本机通常没有这个仓库的源码**，所以下面这段提示词写清了仓库地址，是**自包含的**：直接从网页复制给任意 agent 都行，不会出现「本项目」指代不明、agent 满地找文档的情况。若你本来就在仓库副本里工作，把取文档那句删掉即可。

```text
我通过 npm 安装了 websearch-mcp-cli / dsh-websearch-mcpserver，要为它做个性化配置。
项目仓库是 https://github.com/daidaiJ/websearch-mcpserver ，配置文档只在仓库里，
我本机可能没有源码。请先确认当前目录是不是这个仓库的副本：是就直接读；
否则 git clone --depth 1 https://github.com/daidaiJ/websearch-mcpserver 到临时目录，
或直接读取这三个 raw 文件：
  https://raw.githubusercontent.com/daidaiJ/websearch-mcpserver/master/docs/AGENT_GUIDE.md
  https://raw.githubusercontent.com/daidaiJ/websearch-mcpserver/master/docs/configuration.md
  https://raw.githubusercontent.com/daidaiJ/websearch-mcpserver/master/config.example.yaml
读完先问清我的操作系统、网络环境（是否需要代理）、有哪些可用的 API Key、
主要用途（中文网页 / 学术论文 / 代码资料 / 深度调研），再生成一份 config.yaml：
写到我本机的绝对路径（Windows 用 %USERPROFILE%\.config\websearch\config.yaml，
其他用 ~/.config/websearch/config.yaml），只写必要的覆盖项，逐条解释为什么这样选，
不要开启我不用的引擎，不要把密钥明文写进文件。
最后告诉我 WEBSEARCH_MCP_CONFIG 该设成哪个绝对路径，以及怎么确认它已生效。
```

配置写好后，dsh 启动前导出 `WEBSEARCH_MCP_CONFIG=/abs/path/to/config.yaml`（插件 shim 会转成 `-c`）；通用客户端可在 `mcpServers.websearch.env` 里设同一个变量，或直接写 `args: ["-c", "/abs/path/config.yaml"]`。优先调：`mode`（零 Key `mcphub` / 有 Key `apipool` / 纯本地 `engine`）、`mcp_hub.servers` 与 `fallback_engines`、`sk_list`、系统代理、`language`、`fetch_mode`、学术引擎开关、结果条数与超时预算、`cache`。

非 `web` profile、平台矩阵、校验和、权限声明与排障见 [docs/installation.md#npm--dsh-插件分发](docs/installation.md#npm--dsh-插件分发)；发布与打包口径见 [npm/README.md](npm/README.md)。

---

## 搜索模式速览

`mode` 一个字段决定引擎组合（零配置默认 `mcphub`）：**零 Key 推荐 `mcphub`**（托管 MCP 级联，失败冷却 + 本地引擎/Bing 降级）；**有 API Key 推荐 `apipool`**（多供应商 Key 池轮转，失败自动切换，网页引擎兜底）。`engine` 适合只依赖本地网页引擎、不需要 MCP 的场景；`baidu` / `tavily` / `exa` / `anysearch` / `doubao` / `yuanbao` / `firecrawl` / `youcom` 为单供应商直连（前六者需 Key；Firecrawl 零 Key 可直连，You.com 无 Key 走免费档且默认要求代理；主引擎失败自动回退）；`hybrid` 全引擎并发；`mcphub` 支持 `rotation_engines` 把本地引擎加入轮转、按代理可用性自动启用/跳过需代理上游。需 Key 的单供应商模式无 Key 时自动降级为 `engine`，AnySearch / Firecrawl / You.com 的零 Key 档不降级。

各模式的参与引擎、获取 Key 入口、`sk_list` 多 Key 轮询与逐引擎限流口径见 [docs/search.md](docs/search.md)。

`mcphub` 的四个内置 preset：

| preset | 默认需代理 | 特点 |
|--------|-----------|------|
| `parallel` | 否 | 直连可用，延迟最低 |
| `anysearch` | 否 | 国内直连友好，中文结果稳定 |
| `exa` | 是 | 匿名限流较低 |
| `firecrawl` | 是 | 匿名额度按出口 IP 分配 |

- 级联顺序默认 `parallel → anysearch → exa → firecrawl`，单次请求命中一个；失败冷却 60s 后切换，这是路由与降级，多家的结果不会合并返回。
- 全部失败后按 `fallback_engines`（默认 `bing → so360`，未启用的引擎自动跳过，so360 默认关闭）降级，最终仍由 `smartsearch` 回退 Bing。
- 每个上游可配 `api_key` / `sk_list`，留空走匿名档；鉴权失败自动换下一把 Key，连接/超时则冷却该 server 并级联；`exa` / `firecrawl` 仅在检测到代理时参与轮转，代理恢复后自动回归。
- `rotation_engines` 可把本地引擎（如 `so360`）加入主轮转，分摊匿名限流。
- `fetch_mode: off / fallback / prefer` 让 `cleanfetch` 复用同一批 MCP 抓取（`mode=mcphub` 时共用搜索 Hub 的冷却与 Key 池）；PDF 仍走本地解析，SSRF / HEAD 预检不跳过。

---

## 本机控制中心（新装默认启用，可关闭）

全新部署首次 `start` / `install` 会生成默认启用的 `dashboard.yaml`（含随机本机管理员口令）；已有配置不受影响。启用后本机浏览器访问 `http://127.0.0.1:8338/dashboard/`。六个页面分别展示总览与客户端用量、调用追踪、搜索源、工具与能力、诊断实验室和设置。调用追踪支持筛选和 CSV 导出。

![控制中心总览](docs/images/dashboard-overview.jpg)

启用方式是把 `dashboard.example.yaml` 复制为 `config.yaml` 同目录的 `dashboard.yaml`；全新部署已自动生成。删除该文件并重启即完整回退，运行时零遥测开销。隐私默认：查询只存哈希 + 主题等脱敏元数据，密钥与查询原文永不落库、接口永不回显；默认仅 loopback 可访问。符合来源限制时，可以免密解除路由冷却、强刷官方额度、清理本地存储和运行人工诊断。可能消耗供应商额度的试搜与试抓仍需确认。设置保存或恢复、密钥、重启及额度重置或修正需管理员口令。另提供 `GET /metrics`（Prometheus/OpenMetrics 文本，只读）：进程内指标（在飞请求、uptime、goroutine、堆分配、遥测开关）始终输出；工具/供应商聚合来自脱敏遥测库，启用 `dashboard.enabled: true` 后追加，未启用时仅省略该部分。

> 页面明细、全部配置键、快捷方式落位、安全模型与调用归属见 [docs/dashboard.md](docs/dashboard.md)。不需要页面时设 `dashboard.ui.enabled: false` 只保留 API；连控制中心后端也不要时设 `dashboard.enabled: false`；极限体积用 `go build -tags no_ui`。想用自建页面替换内置控制台，见 [docs/dashboard-api.md](docs/dashboard-api.md)。

---

## 文档导航

> 各文档均为中文默认，同名 `.en.md` 为英文版。

| 读者 | 文档 | 内容 |
|------|------|------|
| 👤 人类用户 | [docs/HUMAN_GUIDE.md](docs/HUMAN_GUIDE.md) | 人类阅读版：文档导读、模式选择、调优路线、排障速查 |
| 🤖 AI Agent | [docs/AGENT_GUIDE.md](docs/AGENT_GUIDE.md) | 省 token 版：部署速查、工具参数速查、机器契约、错误速诊 |
| 📚 参考 | [docs/installation.md](docs/installation.md) | 安装部署（二进制 4 平台 / GHCR linux amd64+arm64 / 源码 / 客户端注册）、运维与排障 |
| 📚 参考 | [docs/configuration.md](docs/configuration.md) | 完整配置参考、环境变量覆盖、默认值速查 |
| 📚 参考 | [docs/search.md](docs/search.md) | 搜索模式详解、引擎对照、相关性评分、MCP 工具参数 |
| 📚 参考 | [docs/architecture.md](docs/architecture.md) | 架构设计、回退链、代理检测、缓存、Go 模块嵌入、web-researcher 扩展 |
| 📚 参考 | [docs/design.md](docs/design.md) | 设计背景与目标：立项动机、与现成方案对比、设计原则 |
| 📚 参考 | [docs/api.md](docs/api.md) | Go Module API 与 HTTP API（MCP / Admin / 观测端点） |
| 📚 参考 | [docs/dashboard.md](docs/dashboard.md) | 本机控制中心：全部配置键、写操作安全模型、隐私边界 |
| 📚 参考 | [docs/dashboard-api.md](docs/dashboard-api.md) | 外挂控制台：同源 API、权限、端点与最小示例 |
| 📚 参考 | [docs/developers.md](docs/developers.md) | 开发者指南：包结构、接口契约、工具调用链、改动落点 |
| 📚 参考 | [docs/extending.md](docs/extending.md) | 扩展开发：自定义 MCP 上游（`mcphub.RegisterUpstream`）与主搜索 Provider 注入 |
| 📚 参考 | [docs/mcp-testing.md](docs/mcp-testing.md) | MCP 协议契约测试与可选 Inspector CLI 冒烟 |
| 📚 参考 | [CHANGELOG.md](CHANGELOG.md) | 版本变更日志 |

## 相关项目

- [web-researcher](https://github.com/daidaiJ/web-researcher) — 配套 Qwen Code 扩展，将网络调研卸载到子智能体，保持主模型上下文干净（详见 [docs/architecture.md](docs/architecture.md)）
