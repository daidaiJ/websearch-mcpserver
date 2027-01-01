# API 文档

[English](api.en.md) | [中文](api.md)

## 目录

- [Go Module API（server 包）](#go-module-api-server-包)
- [HTTP API](#http-api)
  - [MCP 端点](#mcp-端点)
  - [观测端点](#观测端点)
  - [Admin 端点](#admin-端点)

---

## Go Module API（server 包）

外部项目可将本项目作为 Go 模块嵌入，通过 `server` 包管理 MCP 服务的生命周期。

### 安装

```bash
go get websearch/server
```

### 类型

```go
// Server 封装了 MCP 服务的生命周期管理。
type Server struct { ... }
```

### 函数

#### `New`

```go
func New() *Server
```

创建一个新的 Server 实例，内部初始化引用计数和关闭通道。

#### `(*Server) SetRefCount`

```go
func (s *Server) SetRefCount(n int32)
```

设置初始引用计数，通常在首次启动时设为 `1`。

#### `(*Server) RefCount`

```go
func (s *Server) RefCount() int32
```

返回当前引用计数值。

#### `(*Server) Run`

```go
func (s *Server) Run(conf config.Config, onListening ...func()) error
```

完整启动流程：初始化搜索引擎、MCP 路由、Admin 路由、缓存清理协程，然后监听端口（默认 `127.0.0.1:8338`）并阻塞直到收到 `SIGINT`/`SIGTERM` 信号或引用计数归零。监听成功后才调用 `onListening` 回调（可用于写 PID 文件）；监听失败（如端口占用）返回错误，不 panic。退出时自动执行优雅关闭（停止缓存清理 → HTTP Shutdown → 关闭 WebFetch → 关闭 SQLite → 清理 PID 文件）。

适合 CLI 或独立部署场景。

#### `(*Server) Handler`

```go
func (s *Server) Handler(conf config.Config) http.Handler
```

仅初始化组件并返回注册了所有路由的 `http.Handler`，**不启动 HTTP Server**。

适合嵌入场景——调用方自行创建 `http.Server`，可复用已有端口、TLS 配置或中间件栈。

**嵌入边界**：组件初始化是急切的，`Run` 会把搜索引擎/缓存构造失败作为 error 返回；`Handler` 仍以 panic 暴露（便于启动期 fail-fast），嵌入方应在调用前校验配置，或在边界 `recover` 后转为自身错误返回。装配使用包级单例，按进程单实例设计，多个 `Server` 实例共享同一组组件；需要多实例请拆进程。`Run` 的端口监听失败返回 error，不 panic。

### 使用示例

#### 方式一：完整托管（CLI / 独立部署）

```go
package main

import (
    "websearch/pkg/config"
    "websearch/server"
)

func main() {
    conf, _ := config.Load("config.yaml")
    srv := server.New()
    srv.SetRefCount(1)
    srv.Run(*conf)
}
```

#### 方式二：嵌入已有 HTTP Server

嵌入式 Handler 使用与独立 HTTP 服务相同的额度账本。每个进程运行一个 WebSearch MCP 实例。宿主停止接收请求并等在途请求退出后，调用 `srv.Close()` 释放服务资源。

```go
package main

import (
    "context"
    "net/http"
    "os"
    "os/signal"
    "time"

    "websearch/pkg/config"
    "websearch/server"
)

func main() {
    conf, _ := config.Load("config.yaml")

    srv := server.New()
    mux := http.NewServeMux()
    mux.Handle("/", srv.Handler(*conf))

    // 注册自己的路由
    mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
        w.Write([]byte("ok"))
    })

    httpSrv := &http.Server{
        Addr:    ":9000",
        Handler: mux,
    }

    go httpSrv.ListenAndServe()

    quit := make(chan os.Signal, 1)
    signal.Notify(quit, os.Interrupt)
    <-quit

    ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
    defer cancel()
    // 关闭超时时，由宿主负责处理尚未退出的请求。
    if err := httpSrv.Shutdown(ctx); err == nil {
        _ = srv.Close()
    }
}
```

---

## HTTP API

### MCP 端点

| 属性 | 值 |
|------|-----|
| 路径 | `POST /mcp` |
| 协议 | [MCP Streamable HTTP](https://modelcontextprotocol.io/specification/2025-03-26/basic/transports#streamable-http) |
| Content-Type | `application/json` |

MCP 客户端通过此端点完成协议握手、工具列表获取和工具调用。具体协议细节参见 [MCP 规范](https://modelcontextprotocol.io/)。

#### 工具列表

| 工具名 | 说明 | 参数 |
|--------|------|------|
| `smartsearch` | 网络检索 | `query`（与 `queries` 二选一）、`queries`（最多 5 条批量）、`intent`（可选，LLM 启用时可用）、`time_range`（可选，月；省略/null 为 3，显式 0 不发送时间筛选，负数拒绝；上游粒度不同）、`depth`（`fast`/`balanced`/`deep`）、`sources`（`web`/`academic`）、`max_chars`（共享正文预算）、`fetch_top_n`（可选：不传与旧版一致只返回自带内容（服务端默认 0 可配），传 0 只要标题摘要和 URL，传 1-5 获取前 N 条页面原文——API 引擎走快速路径、网页引擎内部抓取，反爬拦截会显式标注；正文补抓总预算由 `smartsearch.fetch_top_n_timeout_sec` 控制，默认 20s、可配置，批量查询共用同一份预算）、`include_domains`/`exclude_domains`（可选，最多 20 条；按 host 含子域匹配，排除优先，在正文抓取与截断前执行，仅作用于 web） |
| `academicsearch` | 学术论文检索（arXiv / Crossref / OpenAlex / PubMed / Europe PMC / DBLP / DOAJ 等） | `save_pdf`（核验保存）、`mineru_pages`（仅保存时显式上传指定页）、`author` 和 `year`（无 DOI 时与完整题名合用）、`fulltext`（补查公开来源，省略 `engines`），`query`（必填；也可直接传 DOI 或 arXiv id 走单篇精确查询，忽略 `time_range`/`page`，仍遵守已启用来源与指定 `engines`）、`engines`（可选）、`time_range`（可选：`year`/`month`/`week`/`day`）、`page`（可选） |
| `cleanfetch` | URL 抓取返回 Markdown，或读取已保存正文；始终注册 | `url`/`urls`（抓取，合并去重最多 5 个，需 `cleanfetch.enabled=true`）；或 `result_ref`（引用读取）及 `offset`（默认 0）、`limit`（默认/0 为 4096，上限 8192）；两种模式互斥，分页字段仅用于引用模式 |
| `pdf_parser` | PDF 解析与本地精准归档 | `path`（PDF 路径/URL 或已有本地解析包）、`pages`（原页码）、`task_ref`（续查；与 path/pages/output_dir 互斥）、`wait_seconds`（0–1800）、`output_dir`（可选本地包目录）。本地有 MinerU Token 默认整本归档，按每次页预算接续，结果在 PDF 旁同名 `.mineru/`，复用已有页和任务，持久保存 Markdown、图片及原始 ZIP。远程或无 Token 文本提取仍默认前 20 页。远程 PDF 走云端 OCR 前先以 1 KiB Range 探测 PDF 文件头，仅在本地裁切或文本回退时整包下载。配置 `llamaparse.token` 后，本地扫描件与远程 PDF 按 `ocr_providers` 顺序参与云端 OCR；用户可用 `llamaparse.monthly_credits` 自设月额度。 |
| `file_search` | 本地文件快速检索（Everything 索引，只读，Windows 专属） | `query`（必填，Everything 语法）、`folder`（可选目录限定，接受 Git Bash `/d/code/ai` 风格）、`match_case`/`whole_word`/`match_regex`/`match_diacritics`（可选原生过滤）、`max_results`（默认 10，硬上限 20）、`page`（页码，默认 1）、`sort`/`descending`、`exclude`（可选 NOT 排除项）、`min_alignment`（可选，覆盖服务端对齐阈值）、`time_format`（`datetime`/`iso`/`filetime`） — 无 enabled 开关：首个 MCP 客户端接入时探测 `everything.url`，通过即注册，探测不过不暴露；仅 Windows，Linux 发行版不建议启用（除非 WSL 指向 Windows 宿主）；`everything.roots` 白名单强制限定检索范围，二次过滤（对齐重排/噪声降权/阈值）防止弱匹配打爆上下文 |

本地精准归档会上传所选页面，关闭 OCR 回退不禁止精准上传。解析包不随临时 `result_ref` 过期，再次传 PDF/包路径可取得新读取引用；包目录不可写时在上传前报错。Agent 可先抽查并复用旧 Markdown，无需调用解析器。远程 PDF 云端 OCR 前先探测文件头，HTML 登录页等非 PDF 响应在解析前报错。`academicsearch(save_pdf=true)` 保存的核验原件位于 `cleanfetch.file_output_dir/academic/`（默认 exe 同目录 `fetchdata/academic/`），同样不随临时文件清理。

#### 响应行为

`pdf_parser.path` 的本地路径须对服务进程可见：Docker 只能读取容器内或已挂载路径，不能直接复用 `file_search` 返回的宿主盘符路径。响应标明实际 PDF 解析器；MinerU 远程开关与 Token 生效时，支持 `.pdf` 和严格的 `arxiv.org/pdf/<编号>` 入口。文本提取沿用上游 go-webfetch，结果可能有词粘连、乱码或排版缺失；按任务检查可读性，缺失内容影响结论时改用公开 HTML、其他提取工具或 MinerU。LlamaParse 凭据只由服务端配置提供，工具参数不接收 Key；本月额度耗尽的供应商在发请求前跳过，自动尝试下一家。

`pdf_parser` 还接受 `wait_seconds`（0-1800，每任务新解析默认 300 秒）和 `task_ref`（`standard:<task_id>` / `batch:<batch_id>` / `agent:<task_id>`）。续查必须省略 `path/pages`，默认只查询一次；仍处理中返回状态与引用，完成后下载原任务结果，不提交新任务。超时保留最后状态与页进度；轮询间隔从 2 秒退避到最多 30 秒。Token 仍由服务端配置提供，参数不接收凭据。

`cleanfetch` 的单次调用受 `cleanfetch.total_timeout_sec`（默认 20s）总预算约束；每条 URL 另持 `cleanfetch.timeout_sec` 的独立预算，批量并发执行，超时或客户端取消时返回已完成部分，并在日志中输出带耗时的已执行链路。

多条目抓取在客户端设置 `_meta.progressToken` 时先通过 `notifications/progress` 交付固定清单（`fetch_top_n` 为 search 摘要与 score，批量 `cleanfetch` 为 URL 清单），之后每条完成即按完成顺序交付正文、字数与 score；超过 32KB 的进度正文写入 `cleanfetch.file_output_dir`，进度项带 `file_path` 指向完整文件。最终工具结果仍包含完整集合，不依赖客户端消费进度通知。

`cleanfetch` 拒绝仅标题/标准 skip 导航的空壳；允许回退时使用 Jina 正文模式，404/410、安全拦截和取消不回退。动态页面仍可能无法恢复正文，此时返回明确失败，不表示浏览器不可访问。跟随重定向时，正文前会补一行最终地址；`result_ref` 同时记录 `source_url`。

四个工具共用统一响应契约（完整说明见 [docs/search.md](search.md#响应行为与可靠性)）：

- 响应末尾附结构化失败清单（引擎 / 失败类型 `timeout`·`rate_limit`·`challenge`·`off_topic`·`error` / 短原因），空结果可归因，失败清单不受任何预算或落盘裁剪；结果稀疏（≤3 条）时附过滤诊断
- 请求 context 全程下传各引擎：客户端断连即停止等待；`smartsearch.engine_timeout_sec`（默认 10s）为单引擎软超时，超时引擎按 `timeout` 进失败清单，其余引擎结果照常返回
- 结果日期带 `date_source` 三态来源注记，响应头含 `retrieved_at` / `cache_age_seconds` 与固定 `usage_note`
- 渲染结果超 `smartsearch.inline_max_chars`（默认 32768）时整体落盘 `fetchdata/search-*.md`，响应内保留溯源头、统计、候选标题/URL/来源/短摘录与 `result_ref`。网页/PDF 落盘同样提供引用；常规读取通过 MCP，无需客户端访问容器文件
- 其余工具文本输出共用 32768 字符统一上限，超限完整落盘同类 `search-*.md` 并返回 `result_ref` 与头尾预览；落盘失败回退内联
- 同一端点挂载只读 Resource `search://capabilities` 与 `search://health`（不占工具槽位、不带密钥，`mcp_resources` 可关）
- 工具 Schema 默认保留内部 `project` 统计参数；`mcp_project_param: false` 时全部隐藏，调用归属改读 `X-WebSearch-Project` 请求头

#### 长结果读取

`cleanfetch` 始终注册；`cleanfetch.enabled=false` 只关闭 URL 抓取，引用读取仍可用。`result_ref` 与 `url`/`urls` 互斥；URL 模式拒绝 `offset`/`limit`，原 URL/批量调用保持兼容。

将返回的 `result_ref` 原样作为 `cleanfetch.result_ref`，从 `offset=0` 开始。输出为 `ref`、`content`、`offset`、`next_offset`、`total_chars`、`truncated`、`eof`、`content_type`，并在已知时附带 `source_url`（重定向后的最终地址）、`status_code`（仅异常状态码）、`fetched_at`（RFC3339 UTC）与 `parse_engine`（PDF 解析后端；非 PDF 结果省略）；`content_type` 为 `markdown`（网页/JSON/纯文本）或 `pdf`。批量抓取中每个结果独立落盘，一个 `result_ref` 失效不影响其他引用。可选字段为空时省略，同时提供 JSON text content 与 structured content。继续使用 `next_offset`，直到 `eof=true`；`total_chars` 与偏移均按 Unicode 码点计，不是字节或行号；`truncated` 表示后续仍有正文。越界偏移、负数和 `limit>8192` 报错。

所有工具文本输出前会加一行不可信内容安全提示，外部网页/论文/PDF 文本按数据处理；工具注册带只读 annotations。`/mcp` 拒绝浏览器跨站 `Origin` 请求，原生客户端不带 `Origin` 时行为不变。

引用是进程内随机能力凭据，与 MCP 会话和 `project` 无关；沿用端点鉴权，仅授予所引用的服务生成文件。保存文件由上游独占创建，文件名带时间、标题与 URL hash，同秒同标题的并发抓取不会互相覆盖。搜索引用最长 7 天，普通抓取沿用 `cleanfetch.file_ttl`（默认 24 小时），实际过期时间随提示返回。重启、清理或检测到文件身份/大小/修改时间变化时返回 `result_unavailable`，重新调用原工具取得新引用。结果目录需由可信宿主维护；校验不对抗已有文件写权限且刻意保留元数据的修改者。含临时文件提示的补抓结果不持久缓存，已有此类缓存也不复用；普通长搜索缓存命中时重新生成文件和引用。摘要成功时仍保留已保存正文的引用。引用不是永久引用或路径，与 MinerU 的 `task_ref` 不同。

补抓落盘状态来自结构化标记，不解析正文中的文件路径文案。网页缓存键升级为 `web:v3:`，旧记录按原 TTL 清理且不复用；首次查询可能冷缓存，学术缓存不变。摘要进度通知按 `llm.summary_progress_interval`（默认 1s）攒批推送，消息为自上次推送以来的累积文本。

#### 客户端配置示例

**Claude CLI**
```bash
claude mcp add --transport http websearch-mcp http://localhost:8338/mcp
```

**配置文件**（`.claude.json` / `mcp.json`）
```json
{
  "mcpServers": {
    "websearch-mcp": {
      "type": "http",
      "url": "http://localhost:8338/mcp",
      "timeoutMs": 5000
    }
  }
}
```

---

### 观测端点

| 属性 | 值 |
|------|-----|
| 路径 | `GET /metrics` |
| Content-Type | `text/plain; version=0.0.4; charset=utf-8` |

Prometheus / OpenMetrics 文本格式的只读聚合。进程内指标始终可用：在飞 HTTP 请求数、进程 uptime、goroutine 数、堆分配字节数与 `websearch_telemetry_enabled`。MCP 工具调用（按工具名）与搜索供应商调用（按供应商名）的请求数、成功/失败数、缓存命中数与延迟分桶由进程内计数器聚合，抓取 `/metrics` 不回读 SQLite，进程启动后累计、跨天清零。遥测库只负责控制台历史持久化（只存脱敏元数据，查询只存哈希与关键词，不含 URL、原文或密钥），不做主动探测。

- 业务计数不依赖控制中心，有调用事件即输出；`websearch_telemetry_enabled` 只表示 SQLite 持久化遥测是否启用（`dashboard.enabled: true` 为 1，关闭为 0）。
- 端点只读，与写操作守卫无关；只接受 `GET` / `HEAD`。
- 示例：`curl -s http://127.0.0.1:8338/metrics`

---

### Admin 端点

Admin 接口仅允许本地访问（`127.0.0.1` / `::1` / `localhost`），远程请求返回 `403 Forbidden`。

#### `POST /__admin/refcount`

变更引用计数。当计数归零时触发服务优雅关闭。

**请求体**
```json
{ "delta": 1 }
```

| 字段 | 类型 | 说明 |
|------|------|------|
| `delta` | `int` | 变更量，正数增加，负数减少 |

**响应**
```json
{
  "ref_count": 2,
  "message": ""
}
```

计数归零时：
```json
{
  "ref_count": 0,
  "message": "refcount reached zero, server will shutdown gracefully"
}
```

---

#### `GET /__admin/status`

查询当前引用计数。

**响应**
```json
{
  "ref_count": 1
}
```

---

#### `POST /__admin/shutdown`

请求服务立即优雅关闭（无视引用计数）。

**响应**
```json
{ "message": "shutdown requested" }
```
