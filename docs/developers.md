# 开发者指南 — 包结构、接口与关键链路

> 面向本仓库的日常开发与 AI 智能体协作。English version: [developers.en.md](developers.en.md)包结构的权威描述同步维护在 [AGENTS.md](../AGENTS.md)；
> 本文补充**每个包的接口职责**、**「我要改 X 该动哪个包」**和**MCP 工具的调用链**。

## 1. 包地图与依赖方向

依赖方向自上而下（下层不知道上层）：

```
cmd/ ──► server/ ──► mcp/ ──► pkg/search（组合根）──► pkg/search/{mode,hybrid,apipool}
                                        │                    │
                                        │                    ├──► provider / adapter / enhance
                                        │                    └──► core（类型契约，叶子）
                                        └──► pkg/academic ──► antirobot
mcp/ ──► pkg/fetch/{webfetch,jina,mineru,pdfium} ──► go-webfetch / MinerU / PDFium(可选动态库)
mcp/ ──► pkg/search（组合根）；pkg/cache  pkg/llm ──► 仅依赖 pkg/search/core（契约叶子）
所有包 ──► pkg/config  pkg/log  pkg/client  pkg/proxy  pkg/antirobot  pkg/daemon
```

`pkg/errcode` 是叶子包（只依赖标准库）：`core`、`telemetry`、`provider`、`webfetch`、`mcp` 共享同一套稳定错误码，判类不再依赖本地化文案。

## 2. 各包职责与关键接口

### 顶层装配

| 包 | 职责 | 关键接口/类型 |
|----|------|--------------|
| `cmd/` | 入口：配置加载、平台初始化（Windows 代理检测等） | `main` |
| `server/` | HTTP 服务生命周期、路由、优雅关停 | `Run`、关机顺序引用 `mcp.GetWebFetch/GetCache` |
| `mcp/` | MCP 协议层：工具注册、schema、handler、缓存与摘要编排 | `server.go registerTools`、`tool.go`（参数/装配）、`tool_search.go`、`tool_academic.go`、`tool_cleanfetch.go`、`tool_pdf.go`、`tool_result.go`（正文引用/读取）、`tool_filesearch.go`、`tool_summarize.go`、`security.go`（SSRF/HEAD 预检 + 重定向逐跳复查）、`options.go` 按需装配（webfetch 支持 fetch_top_n 惰性初始化、everything 接入时惰性探测门控、`WithCustomSearchProvider` 自定义 provider 注入） |

### pkg/search — 搜索编排（分 7 个子包）

| 子包 | 职责 | 关键接口/类型 |
|------|------|--------------|
| `search`（根） | **组合根**：`SearchGroup` 装配 + 对外类型别名（外部一律用 `search.SearchResult` 等） | `NewFromConfig(conf) *SearchGroup`、`SearchGroup{Primary, Fallback, Academic}` |
| `search/core` | 类型契约叶子层：所有子包共用，**禁止** import 其它 search 子包 | `SearchInf`、`SearchResult`、`SearchTimeRanger`、`ContextSearcher`/`ContextTimeRanger`/`ContextAcademicSearcher`、`DiagnosticsSearcher`/`ContextDiagnosticsSearcher`、`AcademicSearcher`、`ScoreBucket`、`FilterByScore/SortByScore`、`NormalizeURL`、`FormatMD` 系列结果格式化 |
| `search/engine` | 底层网页引擎（HTTP 抓取 + 反检测参数），实现 `antirobot.Engine` | `baidu/bing/ddg/google` 各自的 `Engine` + `Opts` |
| `search/provider` | API 供应商适配器（实现 `SearchInf`）+ Key 池 | `NewTavilySearch/NewExaSearchWithResults/NewAnysearchSearch/NewDoubaoSearch/NewYuanbaoSearch/NewBaiduAISearch/NewBaiduSeach`、`KeyPool`（单供应商 SK 轮转；`Next`/`NextUsable`、`MarkInvalid`/`MarkInvalidFor`）、`KeyError`（带 `Kind` 分类：auth/rate_limit/transport/content）|
| `search/provider/mcphub` | 托管 MCP 级联 hub（实现 `SearchInf` + `Fetch`） | `New`、`RegisterUpstream`/`UnregisterUpstream`/`KnownServer`（自定义上游注册）、built-in presets（parallel/anysearch/exa/firecrawl）、MCP Streamable HTTP 客户端（透传入站 UA）、`priority`/`round-robin`、搜索/抓取独立冷却、结果解析 |
| `search/adapter` | 把「非 API 供应商」适配成 `SearchInf` | `EngineSearchAdapter`（antirobot.Engine → SearchInf）、`BingSearchAdapter`、`BaiduWithFallback`、`AcademicAdapter`（学术 → SearchInf/AcademicSearcher） |
| `search/apipool` | 跨供应商轮转策略（与 hybrid 同级实现） | `ApipoolSearchImpl`（round-robin/priority/weighted）、`ApipoolProvider` |
| `search/hybrid` | 多引擎并发编排策略 | `HybridSearchImpl`（并发调用、请求 ctx 下传与 per-engine 软超时、去重合并、`EngineFilter` per-engine 过滤、失败诊断） |
| `search/enhance` | 高阶评分功能（评分流水线只吃 `ScoreBucket`，与引擎无关） | `EnhanceResults/EnhanceResultsMMR`（RRF/域名品质/词汇对齐/稀有词/共识 Boost/阀值）、`ApplyMMR`、`EnhanceAcademicResults`（学术信号：引用数/期刊/PDF/新鲜度） |
| `search/mode` | 搜索模式构建：按 `config.mode` 组装 Primary | `BuildEngineMode/BuildBaiduMode/BuildTavilyMode/BuildExaMode/BuildAnysearchMode/BuildDoubaoMode/BuildYuanbaoMode/BuildApipoolMode/BuildHybridMode/BuildMCPHubMode`、`InitBingEngine/InitBaiduWebEngine/InitGoogleEngine/InitDuckDuckGoEngine/InitAcademicEngine` |

### 其它领域包

| 包 | 职责 | 关键接口 |
|----|------|---------|
| `pkg/academic` | 9 学术源引擎实现（arXiv/Crossref/OpenAlex/PubMed/S2/GS/EuropePMC/DBLP/DOAJ），DOI 去重、单篇 lookup、Unpaywall OA 补全 | `Engine.Search()`、`lookup.go`（DOI/arXiv id 单篇） |
| `pkg/fetch/webfetch` | 增强抓取（SSRF/DNS rebinding 防护 + PDF 解析分支 + 大文本落盘） | `Fetcher.Fetch`、`Fetcher.FetchPDFWithPages` |
| `pkg/fetch/jina` | Jina Reader 备选抓取（需代理） | `Reader.Fetch` |
| `pkg/fetch/mineru` | MinerU AI 增强 PDF 解析（OCR/表格/公式） | `Client.ParseURL/ParseFile` |
| `pkg/fetch/pdfium` | 实验性 PDFium 动态库文本后端（purego 懒加载，进程内串行；整包在 `third_party/pdfium/<架构>/` 携带标准库，缺失/加载失败回退纯 Go） | `Parser.Extract`、`ResolvePath`、`SearchDirs`、`ErrUnavailable`、`ErrNoText` |
| `pkg/llm` | LLM Client + 搜索结果摘要 | `Client.Chat/ChatStream`、`Summarizer.Summarize/SummarizeStream` |
| `pkg/antirobot` | 反检测公共层（**跨层共享，保持顶层**） | `Engine`、`ContextEngine`（可选 ctx 入口）、`Searcher`、限流器、`TimeRange`、`NextCooldownDuration`（冷却档位升级的唯一实现）、`ErrLocalRateLimit`（本端限流哨兵）、`LocalLimitSkipped`、`SleepCtx` |
| `pkg/cache` | SQLite 缓存（6h 过期，key 含 intent/fetch_top_n） | `Cache.Lookup/Store/UpdateSummary`、`ErrStaleGeneration`（代次作废的写入哨兵） |
| `pkg/client` | API 供应商共用 HTTP 客户端（超时/重试/代理） | `Client` |
| `pkg/config` | 全部配置结构体 + Viper 加载 + 环境变量覆盖 | `Load`、各 XxxConfig |
| `pkg/proxy` | 系统代理检测（注册表/WinHTTP，10s TTL）+ transport 池 | `DetectSystemProxy` |
| `pkg/daemon` | 引用计数进程管理 | — |
| `pkg/trace` | 通用请求 span 链路：上下文传递、in-flight 快照、轮转 JSONL dump；MCP 的 `tools/call` 中间件在此之上做工具名与错误归类 | `trace.With/Begin/Snapshot/Dump`、`trace.ConfigureDump` |
| `pkg/log` / `pkg/xml`(已并入 search/core) | 日志配置 / — | — |
| `pkg/errcode` | 跨包稳定错误码（timeout / rate_limit / challenge / blocked / access_denied / parse / no_result / network / off_topic） | `CodeOf`、`New`、`Wrap`、`Message` |
| `bench/quality` | 离线检索质量回放：固定中英 fixture，输出 P@8 / R@8 / MRR@8 并设回归门槛 | `go test ./bench/quality/` |

## 3. 「我要改 X」对照表

| 想做的事 | 看 / 改哪里 |
|----------|------------|
| 新增底层网页引擎（如搜狗） | `pkg/search/engine/` 新包（实现 `antirobot.Engine`）→ `pkg/search/adapter` 加适配 → `pkg/search/mode` 注册进各模式 → `pkg/config` 加开关 |
| 新增 API 供应商（如 Serper） | `pkg/search/provider/` 新适配器（实现 `SearchInf`，用 `KeyPool`）→ `pkg/search/mode` 注册（单引擎模式 + apipool/hybrid 可选）→ `pkg/config` + 文档 |
| 新增托管 MCP server / 调整级联顺序 | 内置 preset 在 `pkg/search/provider/mcphub/hub.go` 的 `builtinPresets` 与 `config.MCPHubConfig.GetServers`；第三方上游用 `mcphub.RegisterUpstream`（见 [extending.md](extending.md)）；抓取顺序在 `mcp/tool_cleanfetch.go` 的 `fetchPageWithFallback` |
| 第三方 MCP 上游 / 搜索 provider 扩展（不改核心） | [extending.md](extending.md)；示例 `examples/youcom-hub`、`examples/brave-provider` |
| 调整搜索模式组合逻辑 / 兜底顺序 | `pkg/search/mode/factory.go`；模式开关在根包 `factory.go` 的 switch |
| 改多引擎去重/合并/per-engine 过滤 | `pkg/search/hybrid/hybrid.go` |
| 改 apipool 轮转策略、SK 失效标记 | `pkg/search/apipool/apipool.go`（Key 池原语在 `provider/keypool.go`）；供应商 Key 池按 `mode.ProviderPools` 的命名字段传入 |
| 改 `/metrics` 指标 | 进程内进程指标在 `server/metrics.go` 的 `renderProcessMetrics`；工具/供应商聚合来自 `pkg/telemetry/runtime.go` 的进程内计数器（`RuntimeSnapshot`），抓取不回读 SQLite |
| 改评分（RRF/Boost/阀值/MMR） | `pkg/search/enhance/`（web）与 `enhance/academic_enhance.go`（学术）；scoreBucket 结构在 `search/core`；改完跑 `bench/quality` 看 P@8 / R@8 / MRR@8 |
| 改失败判类 / 新增错误码 | 新码加在 `pkg/errcode`；`core.ClassifyFailure`、`telemetry.ClassifyErrorKind`、`mcp.isAntiBotFailure` 先读码，未知时回落中英关键词 |
| 改结果输出格式（Markdown 样式） | `pkg/search/core/format_md.go`（所有引擎共用） |
| 改某引擎限流/反检测参数 | `pkg/antirobot/` 层 + 引擎 Opts；**勿**在引擎包内重复实现限流 |
| 学术源增删 / DOI 单篇 / OA 补全 | `pkg/academic/`；学术工具描述在 `mcp/server.go buildAcademicToolDescription` |
| 新增/修改 MCP 工具参数 | 对应 `mcp/tool*.go`（Params struct + handler）+ `mcp/server.go`（注册与描述） |
| 新增配置项 | `pkg/config/config.go` + 两份 `config.example.yaml` + `docs/configuration*.md`（工具参数还要 `docs/search*.md`、`docs/api*.md`） |
| 改 URL 安全校验 / 大小预检 | `mcp/security.go`（MCP 层预检）+ `pkg/fetch/webfetch`（库层 BlockPrivateIP，双重防护） |
| 改抓取行为（UA/超时/落盘阈值） | `pkg/fetch/webfetch/webfetch.go`（底层库为 `github.com/daidaiJ/go-webfetch` v0.3.2+；自定义输出可注入 `Config.Store` / `FetchOptions.Store`） |
| 改 PDF 页范围 / MinerU 策略 | 工具参数 `mcp/tool.go`（`pages`）+ `pkg/fetch/webfetch`（`FetchPDFWithPages`）+ 配置 `pdf_parser.max_pages` |
| 改本地 PDF 文本后端 / PDFium 试一次 / 默认后端 | `pkg/fetch/pdfium/`（懒加载与抽取）+ `pkg/fetch/webfetch/webfetch.go` 的 `parseLocalPDFWithPages` + 配置 `pdf_parser.pdfium.{enabled,path,mode}` |
| 改缓存语义（key/过期/命中类型） | `pkg/cache/` + `mcp/tool.go` 的 `webSearchCacheQuery` 等 |
| 新增本地检索能力 / 改过滤策略 | `pkg/fetch/everything/`（HTTP 客户端 + ScopeQuery 白名单 + EnhanceItems 二次过滤）+ `mcp/tool_filesearch.go` + 配置 `everything.*` |
| 用户问怎么启用/加固 Everything HTTP Server | `skills/everything-http-server/SKILL.md`（分版本流程 + 陷阱 + 验证 + 加固清单），agent 走 `/everything-http-server` |

## 4. 工具的关键链路

### smartsearch（网页搜索）

```
mcp/server.go registerTools（按 LLM 开关注册 With/NoIntent 两套 schema）
  └► mcp/tool.go WebSearchWithIntent/NoIntent ─► doWebSearch
        ├► 缓存查询 cacheInst.Lookup（key = query|fetch_top_n）
        ├► searchapi.SearchRaw（= SearchGroup.Primary）
        │     └► pkg/search/factory.NewFromConfig 装配：
        │          mode.BuildXxxMode ─► hybrid.HybridSearchImpl（多引擎并发）
        │                                / apipool.ApipoolSearchImpl（轮转）
        │                                / provider.*（单供应商）
        │          每个 provider/adapter ─► pkg/search/engine/* 或外部 API
        │                                  ─► pkg/antirobot（限流 / UA 轮换；TLS 指纹只在 webfetch）
        ├► postSearchFilter（单引擎模式的 score/maxsize 过滤，FilterByScore 来自 core）
        ├► enrichFetchedTopN ─► ensureWebFetch（未启用 cleanfetch/pdf_parser 时惰性初始化）
        │                      └► pkg/fetch/webfetch（fetch_top_n 抓正文，SSRF+HEAD 预检+字节上限）
        └► finishWebSearch ─► pkg/llm Summarizer（流式 progress，失败回退原文）
                             ─► cacheInst.Store
```

### academicsearch（学术搜索）

```
mcp/tool.go AcademicSearchHandler ─► doAcademicSearch
      ├► 缓存查询（key = query|timeRange|engines）
      ├► academicSearcher.SearchAcademicRaw
      │     └► pkg/search/adapter AcademicAdapter
      │          ├► 按已注册源与请求 engines 过滤，再识别 DOI/arXiv id（paperid.go + lookup.go）
      │          │    → 允许的单篇 lookup（DOI: Crossref/OpenAlex；arXiv id: arXiv）
      │          ├► 无对应精确源时，仅在所选可用源 Engine.Search 并行（pkg/academic/*）─► antirobot
      │          ├► 合并去重 + OA 补全（pkg/academic/unpaywall.go，UNPAYWALL_EMAIL）
      │          └► enhance.EnhanceAcademicResults（RRF + 引用数/期刊/PDF/新鲜度）
      └► formatAcademicResults（AcademicAdapter.MergeContentWithErrors，逐引擎错误透传）
```

### cleanfetch（网页抓取）

```
mcp/tool.go CleanFetch（url + urls 批量，合并去重上限 5）
  └► fetchCleanPage（每条独立）
        ├► validateURLSecurity（DNS rebinding 预检）+ headCheck（大小预检）
        ├► pkg/fetch/webfetch Fetcher.Fetch（TLS 指纹 + 大文本落盘 saved_to_file）
        └► 失败 ─► pkg/fetch/jina Reader.Fetch（需代理）
```

### pdf_parser（PDF 解析）

```
mcp/tool.go PDFParserHandler
      ├► parsePagesSpec（pages 表达式校验："1-10"、"1,3,5-7"）
      ├► resolvePDFPath（本地路径/file:// 与远程 http(s) 分流；远程走 SSRF+HEAD 预检）
      └► pkg/fetch/webfetch Fetcher.FetchPDFWithPages（pages + pdf_parser.max_pages）
            ├► 本地：go-webfetch ledongthuc 按页抽取（保留 CJK 清洗/结构启发式；对照评估见 docs/pdf-parser.md）
            │        └► 可选 PDFium 动态库（pkg/fetch/pdfium，实验性）：整包在 third_party/pdfium/<架构>/ 携带标准库；fallback=本地库失败后试一次；primary=优先 PDFium；库缺失/加载失败自动回退，MinerU 与 guard 链路不变
            ├► 远程：MinerU 精准 API（先尝试 page_ranges；请求页码超出单任务上限（mineru_page_limit，默认 600）或原件页数／URL 被拒绝时，下载原件按 mineru_page_batch_size 分批 qpdf 裁切串行上传，累计受 mineru_page_budget 预算约束，逐批经 MCP progress notification 推送进度，返回完整 ZIP 地址）
            │        或 webfetch 管线按 Content-Type 分流 PDF 解析
            └► 截断时 Result.Preamble 说明总页数与用 pages 继续
```

### file_search（本地文件检索）

```
mcp/tool_filesearch.go FileSearch
      ├► everything.ScopeQuery（folder/roots 白名单校验，路径项保留原始大小写；match_regex 走 regex: 函数避免污染范围限定）
      ├► everythingInst.Search（候选超采 page × 单页条数 × 3，硬上限 600，透传原生 i/w/m 过滤与 sort/ascending）
      └► everything.EnhanceItems（词汇对齐重排（name 1.0 / path 0.3，复用 enhance.LexicalAlignment）
            ├► 噪声目录降权（everything.noise_dirs，组件级匹配）
            └► everything.min_alignment 阈值过滤 → 过滤后按页切片（单页 ≤ 20 条，跨页不重复不跳条），逐条一行输出
```

### cleanfetch（服务生成正文读取）

`mcp/tool_result.go` 为服务生成文件签发进程内随机引用；搜索落盘、网页/PDF 格式化共用入口。`cleanfetch` 按 Unicode 字符分页，校验有效期、文件身份与改动，沿用 MCP 鉴权。工具快照、能力资源及控制中心同步状态，遥测只记工具元数据。契约与验收见 [长结果交付](result-delivery.md)。

## 5. 网络集成测试的门控（internal/testenv）

真实外网集成测试（九学术源、四大引擎、真实抓取）统一走 `internal/testenv` 门控，
按网络场景动态启用或跳过，不产生环境性假失败：

```go
func TestBaiduSearch(t *testing.T) {
    testenv.Require(t, testenv.Baidu)          // 连通性探测门控
    resp, err := engine.Search(...)
    if testenv.HandleSearchError(t, err) {     // CAPTCHA/WAF/超时 → 场景类处理
        return
    }
    ...                                        // 真正的断言
}
```

模式由 `WS_TEST_NETWORK` 环境变量决定（默认 `auto`）：

| 模式 | 行为 |
|------|------|
| `auto`（默认） | 探测可达 → 运行；不可达 / 被反爬拦截（CAPTCHA/WAF）→ **Skip**（附原因） |
| `on`（CI/强制） | 必须运行；不可达或被拦截 → **t.Fatalf**（特殊 case 被禁用即报 fail，防止 Skip 掩盖引擎回归） |
| `off` | 一律 Skip |

另：`go test -short` 一律跳过网络集成测试（优先级高于 `WS_TEST_NETWORK=on`）。
注意：非场景类错误（引擎逻辑缺陷、断言失败）**不会**被 HandleSearchError 吞掉，照常 Fatal。

**例外：本机服务（Everything / file_search）不走 testenv**。Everything 是带 Basic 鉴权的本机服务，testenv 的连通性探测模型带不了凭据，且 `auto` 模式下探测通过即自动运行，会在任何装了 Everything 的开发机上打真实索引。`mcp/tool_filesearch_live_test.go` 改用显式环境变量开关（`WS_EVERYTHING_URL` 缺省即整包 Skip，另有 `WS_EVERYTHING_USER`/`PASS`/`ROOT`/`QUERY`），需要 URL 与凭据的真实链路测试按此模式扩展。

### 模糊测试（SSRF 预检）

`mcp/security_fuzz_test.go` 覆盖 `validateURLSecurity` / `isPublicIP` / `isPrivateHostFast` 三个纯函数，种子语料含十进制/十六进制/八进制回环、IPv4-mapped IPv6、云元数据地址与非 http(s) 协议。本地长跑：

```bash
go test -run=^$ -fuzz=FuzzValidateURLSecurity -fuzztime=30s ./mcp/
```

CI 在 `test` job 内跑 10s 短窗口（种子语料始终随 `go test` 执行）；发现新 crasher 时 Go 会写入 `mcp/testdata/fuzz/`，该目录需随修复一起提交。

### MCP 协议契约测试

MCP 服务的接口回归（四种传输、工具 schema 与注解、`project` 开关、时间范围提示、响应预算与 `result_ref`、HTTP 鉴权）由 `mcp/contract_test.go` 用官方 go-sdk 客户端离线覆盖；可选 Inspector CLI 冒烟与覆盖边界见 [mcp-testing.md](mcp-testing.md)。

## 6. 改动落点速查（按调用链）

- **搜索请求进来到返回**的横切逻辑（缓存、超时、参数）→ `mcp/tool_search.go`（doWebSearch 一段）。
- **引擎结果如何变成最终列表**（并发、去重、过滤、排序）→ `pkg/search/hybrid` + `pkg/search/core`。
- **结果如何评分** → `pkg/search/enhance`。
- **结果如何渲染成 Markdown** → `pkg/search/core/format_md.go`（search/academic 共用）、`mcp/tool_academic.go formatAcademicResults`。
- **抓取/解析类工具的预检与回退** → `mcp/security.go`（validateURLSecurity/headCheck）+ `mcp/tool_cleanfetch.go` + `pkg/fetch/webfetch`。
- **LLM 摘要** → `mcp/tool_summarize.go streamSummarize`（progress 流式）+ `pkg/llm`。
- **工具注册/schema/描述** → `mcp/server.go`；handler 与参数结构 → `mcp/tool.go`。
- **服务生命周期/路由/鉴权** → `server/` + `mcp/server.go AuthMiddleware/RegisterRouter`。

## 7. 国际化（i18n）

文案语言有 `zh` / `en` 两档，由主配置 `language: auto|zh|en` 决定（`auto` 按系统语言适配）。三种生命周期各取所需：

| 面 | 语言来源 | 生效时机 |
|---|---|---|
| 日志 | 进程默认（`i18n.Configure(conf.Language)`） | 启动时 |
| MCP 工具描述与参数 Schema | 进程默认 | 工具注册时固化，改语言需重启 |
| HTTP（控制中心） | `Accept-Language` 协商 → 回退进程默认 | 每请求 |

**目录**：`pkg/i18n/locales/<域>.<语言>.json`，扁平 JSON，key 是符号化稳定标识，值用 go-i18n 模板语法（`{{.Name}}` 占位符，`{"one": …, "other": …}` 复数形态）。加一门语言 = 加一组同域文件并把标签加进 `pkg/i18n/language.go` 的 `supported`；改文案只动 JSON，不动代码。

| 域 | 内容 | 代码侧形态 |
|---|---|---|
| `log.*` | 全部日志文案 | `log.InfoT("log.cache.cleanup_started", "interval", d)` |
| `mcp.*` | 工具描述、参数说明、Resource 描述与正文 | `i18n.T("mcp.tool.smartsearch.desc")`；参数说明写在 `jsonschema` 标签里 |
| `dashboard.*` | 控制中心 HTTP 响应文案 | `i18n.TCtx(r.Context(), "dashboard.source.baidu.name")` |
| `web.*` | 控制中心前端文案 | `t('web.nav.overview')`，数据由 `serveIndex` 内联注入 |
| `tool.*` | MCP 工具**返回内容**里 `mcp/` 自产的提示/告警/错误/进度 | `i18n.T("tool.pdf.batch_start", "Index", i+1, …)` |
| `fetch.*` | 同上，产出方是 `pkg/fetch/**`（抓取、Jina、MinerU、Everything、sitefetch） | `i18n.T("fetch.mineru.err_quota_exhausted")` |
| `provider.*` | 同上，产出方是 `pkg/search/provider/**`（各 API 供应商与 mcphub） | `i18n.T("provider.tavily.bad_status", "Status", code)` |
| `search.*` | 同上，产出方是 `pkg/search/{core,hybrid,adapter,apipool,engine}`、`pkg/llm`、`pkg/history`、`pkg/academic` | `i18n.T("search.hybrid.no_valid_results")` |

**工具返回内容的治理边界（重要）**：`tool` / `fetch` / `provider` / `search` 四域**只装本服务自己产出的文案**（提示、告警、错误、进度、分节标题）。**不治理**外部内容：网页正文、API 供应商返回的结果文本、上游库自带的中文串（如 go-webfetch 的 `AgentHint` 里被 `cleanAgentHint` 解析的「预览（」）。**也不要动** `pkg/search/core/format_md.go` 的结果记录骨架（`## 结果` / `**标题**` / `**url**` / `**内容**` / 日期注记 / `usage_note` 固定行）——那是 `contract_test.go` 固化的输出契约；`BuildUserPrompt` 的 LLM 提示词、`enhance` 的停用词与意图关键词表、`telemetry` / `antirobot` 的判类关键词表同属算法输入，一律保持原样。

**改错误文案前必读**：有三处逻辑按**关键词**对错误分类，翻译文案会静默打断它们——`mcp/tool_search.go` 的 `isAntiBotFailure`、`pkg/search/core/diagnostics.go` 的 `ClassifyFailure`、`pkg/telemetry/errorkind.go` 的错误种类判定。改对应文案时必须同步补英文关键词，或改用哨兵错误（`errors.Is` + 携带本地化文案的 wrapper）。

**约定与防漏**（`pkg/i18n/catalog_test.go` 是唯一入口，改动后必须跑 `go test ./pkg/i18n/`）：

1. **加文案**：先写 key 再用，不写裸字符串。日志走 `log.*T`；Go 侧走 `i18n.T` / `i18n.TCtx`；MCP 参数说明走 `jsonschema:"mcp.param.<工具>.<字段>"`；控制中心 TS/TSX 走 `t()`。
2. **审计不变量**：每个域在 zh/en 下 key 集合完全一致；同一 key 的 `{{.占位符}}` 集合一致；代码引用的 key 与目录条目双向一致（既无漏登记，也无死条目）；`{{.}}` 之外的花括号与裸 `%` 动词不再使用。
3. **新增域**：加 `locales/<域>.<语言>.json` 并同步 `catalog_test.go` 的 `keyDomains`。
4. **纯转发包装**（key 由调用方给出）要显式登记到 `catalog_test.go` 的 `dynamicKeyAllowlist` 并写清理由，其余任何非字面量 key 都是审计失败。
5. **分隔符归翻译数据**：拼接的分段文案（如 smartsearch 描述）在英文目录里自带前导空格，代码不写"中文不加空格、英文加空格"这类语言规则。
