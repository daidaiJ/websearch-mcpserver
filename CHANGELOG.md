# Changelog

[English](CHANGELOG.en.md) | [中文](CHANGELOG.md)

## v3.11.10 — 2027-01-01（学术全文发现与核验归档）

> 本版吸收社区贡献 PR [#39](https://github.com/daidaiJ/websearch-mcpserver/pull/39)（作者 [@MattLYT](https://github.com/MattLYT)）的学术全文发现、原始文件核验归档与题名精确恢复功能，并在其基础上补齐默认归档目录、核验工具预检、远端 PDF 懒下载、限流封顶、遥测与国际化等收尾修复。无配置迁移要求；`save_pdf` 默认把核验原件保存到 `fetchdata/academic/`，独立部署需安装 `qpdf` 与 `poppler-utils`。

### 新增

- **学术全文发现与核验归档（PR #39，@MattLYT）**：`academicsearch` 新增 `fulltext`、`save_pdf`、`mineru_pages`、`author`、`year` 参数。单 DOI 且不指定 `engines` 时可补查 OpenAIRE、OSTI、Semantic Scholar、出版页、国内期刊/ChinaXiv 等公开来源，并最多探测三个候选文件头；无 DOI 时按完整题名、第一作者姓氏和四位年份在 OSTI/OpenAIRE 精确检索。`save_pdf=true` 依次尝试最多三个 HTTPS 候选，通过 PDF 结构（`qpdf --check`）、页数与身份校验（`pdftotext`，扫描件回退 `pdftoppm`+Tesseract）后按内容 SHA-256 去重保存到 `cleanfetch.file_output_dir` 下的 `academic/<SHA256>.pdf`。仅显式 `mineru_pages` 时把指定页提交已配置的 MinerU（最多 20 页）。
- **题名精确恢复与结果合并（PR #39，@MattLYT）**：学术搜索第 1 页出现精确题名时优先保留并排序，OpenAlex 限流时可由已选 Crossref 提升或补查精确题名；`EnhanceAcademicResults` 与 `MergePaper` 合并同一 DOI 的多来源元数据与全文候选链接，结果附候选全文链接。
- **学术来源冷却门（PR #39，@MattLYT）**：Crossref/OpenAlex/arXiv 等学术请求统一按 429/503 Retry-After 与指数退避冷却，`UnpaywallFulltext` 纳入同一门控。
- **本地化与遥测**：归档/MinerU 状态文案中英文化；题名检索与 `metadata_missing` 分支补齐工具与 provider 遥测事件。

### 修复

- **`save_pdf` 默认目录可用**：未配置 `searchDumpDir` 时回退到 `cleanfetch.file_output_dir` 默认值（exe 同目录 `fetchdata/`），不再直接报 `archive_dir_unconfigured`。
- **核验工具预检**：下载原件前检查 `qpdf`/`pdftotext`，缺失返回 `verifier_unavailable`；扫描件缺少 `pdftoppm` 或 `tesseract` 返回 `ocr_unavailable`，避免无效下载。
- **`pdf_parser` 远端 PDF 懒下载**：远端 PDF 走云端 OCR 前仅用 `Range: bytes=0-1023` 探测 1 KiB PDF 文件头，确认后才提交远端解析，不再无条件整包下载；仅在需要本地裁切上传或文本回退时下载原件，并保留原有大小上限与 HEAD/SSRF 预检。HTML 登录页等非 PDF 响应在解析前报错，低质量文本提示改用 OCR。
- **`Retry-After` 封顶**：来源返回的超长 Retry-After 最长按 5 分钟冷却，避免单个异常响应让来源长时间不可用。
- **精确题名命中不再重复请求**：已存在精确题名结果时直接返回，≤3 词短题名不再补发 Crossref `query.title` 请求。
- **预算到期保留原始摘要**：`fetch_top_n` 在抓取预算到期后忽略迟到的失败结果，避免原始摘要被“正文抓取失败”提示覆盖；`TestEnrichTopN_ReturnsOnBudgetDeadline` 不再受调度时序影响。
- **学术热路径分配优化**：`AddFulltext` 对常规链接走无分配快速校验并保留 `net/url` 回退，`MergePaper` / `EnhanceAcademicResults` 预分配合并切片；`archiveFold` 复用作者分隔替换器并增加纯 ASCII 快速路径。本地基准 `BenchmarkMergePaper` 约 848→359 ns/op（384→160 B/op、5→2 allocs/op），`BenchmarkArchiveIdentity` 约 10.6→6.0 µs/op（2.9→0.53 KiB/op、23→8 allocs/op）。
- **Docker 镜像补齐 PDF 核验依赖**：运行层除 `qpdf` 外加入 `poppler-utils`（`pdftotext`/`pdftoppm`）。

### 变更

- **文档与词条**：同步中英文 `docs/search`、`docs/api`、`docs/configuration`、`docs/pdf-parser` 与 README，补充新参数、归档目录与核验依赖说明。

### 升级注意

- 独立二进制/非官方镜像部署使用 `save_pdf` 需自行安装 `qpdf` 与 `poppler-utils`；扫描件核验另需 Tesseract。官方 Docker 镜像已包含 `qpdf` 与 `poppler-utils`。
- `save_pdf=true` 的核验原件保存在 `cleanfetch.file_output_dir/academic/`（默认 exe 同目录 `fetchdata/academic/`），属于持久归档，不随临时抓取文件 TTL 清理。
- `fulltext` / `save_pdf` 仅接受单个 DOI 且不能同时指定 `engines`；无 DOI 题名检索需同时提供 `author`、`year` 与 `fulltext=true` 或 `save_pdf=true`。
- 学术来源冷却期间（含 429/503）请求会快速失败并提示冷却剩余时间，属预期行为。

## v3.11.9 — 2026-12-25（零 Key 默认 mcphub、AnySearch 抽取、MCP 工具面与扩展点）

> 本版把零 Key 默认路径切到 `mcphub` 托管 MCP 级联，补齐统一工具响应预算与 `project` 参数开关，接入 AnySearch 新字段与 `/v1/extract` 抓取，并开放自定义 MCP 上游与主搜索 Provider 两个扩展点。新增官方 go-sdk 契约测试套件与 Inspector 冒烟脚本；`go-webfetch` 升级到 v0.4.0 吸收 defuddle 噪声清洗规则。现有配置无需迁移；默认模式与输出上限变化见升级注意。

### 新增

- **AnySearch 搜索字段与 `/v1/extract`**：解析 `published_at`，透传 `zone` / `language`，`num_results` 按上游上限钳制为 10；HTTP 与 envelope 错误保留 `error_code` 与 `request_id` 并继续屏蔽上游 `message`。实现 `/v1/extract`（Key 池轮转与匿名档），接入 cleanfetch 远端抓取链与诊断试抓。新增配置 `anysearch.zone` 与 `anysearch.language`。
- **`mcp_project_param` 开关**：省略或 `true` 保持现有工具 Schema；显式 `false` 从全部工具 Schema 隐藏内部 `project` 参数，调用归属仍读取 `X-WebSearch-Project` 请求头。
- **MCP 扩展点**：`mcphub.RegisterUpstream` 支持编译期注册自定义托管 MCP 上游（与内置 preset 共用检索/抓取、冷却、Key 轮换、代理与时间范围链路）；`mcp.WithCustomSearchProvider` 支持注入第三方主搜索 Provider。新增 `examples/youcom-hub`、`examples/brave-provider` 与 [docs/extending.md](docs/extending.md)。
- **CLI 初始化预设**：`websearch-mcp-cli init --preset free|cn-free|local|engine|academic|apipool` 生成对应配置，目标文件已存在时保持幂等不覆盖；未知预设输出本地化错误。
- **MCP 契约测试与回归用例**：`mcp/contract_test.go` 用官方 go-sdk 覆盖 in-memory、Streamable HTTP（有状态/无状态）与 stdio；新增 saved-result 内容类型回归（JSON/纯文本读回为 markdown 且无 `parse_engine`，PDF 保留 `content_type=pdf` 与 `parse_engine=pdf-lib`）；新增 `tools/mcp-smoke.sh` 与手动 `mcp-smoke` 工作流，说明见 [docs/mcp-testing.md](docs/mcp-testing.md)。

### 变更

- **默认模式改为 `mcphub`**：内存默认值与两份 `config.example.yaml` 的 `mode` 由 `engine` 改为 `mcphub`，零 Key 起步直接走托管 MCP 级联；需要纯本地引擎时显式设 `mode: engine` 或使用 `init --preset local`。
- **统一工具响应预算**：smartsearch 单查询保留既有按排名内联策略；其余工具（cleanfetch 单/批量、academicsearch、pdf_parser、file_search、search_history 及 smartsearch 批量合并结果）文本输出共享 32768 字符统一上限，超限时完整内容落盘 `search-*.md` 并返回 `result_ref` 与头尾预览；落盘失败回退内联。
- **时间过滤提示与 Firecrawl `tbs`**：调用方显式传入 `time_range`（>0）而本次命中后端未应用过滤时，普通响应、缓存命中与空结果错误附本地化提示；`mcphub` 下仅 Firecrawl 的 `firecrawl_search` 按 `tbs` 生成自定义日期区间真实过滤，Parallel / AnySearch / Exa 未应用时给出提示。
- **`mcphub` 上游描述重构**：收口时间参数、解析器与上游描述，支持内置 preset 与 `RegisterUpstream` 注册；为后续自定义上游配置化打底。
- **`go-webfetch` 升级到 v0.4.0**：吸收 defuddle 内容清洗规则（目录、related、newsletter、author 等噪声移除），cleanfetch 输出正文会随之变化；新增 `TestCleanFetchRemovesDefuddleNoise` 回归。
- **`pdf_parser` 工具注解对齐**：补充只读注解语义。
- **文档与词条**：同步 README、配置/搜索/安装/看板/开发者文档、配置样例与中英文 i18n 词条。

### 修复

- **测试日志初始化竞态**：测试日志改为进程级只初始化一次，后台抓取 goroutine 在 `-race` 下不再与下一个测试的日志重建竞争。

### 升级注意

- 零配置与 `config.example.yaml` 的默认模式改为 `mcphub`；依赖本地引擎的部署需显式保留 `mode: engine`（或 `init --preset local`）。
- 除 smartsearch 单查询外，工具文本输出超过 32768 字符时改为落盘 + `result_ref` + 头尾预览；完整正文用 `cleanfetch` 按引用分段读取。
- `go-webfetch v0.4.0` 会移除更多页面噪声，抓取正文可能与旧版不同。
- AnySearch `num_results` 上限为 10，超过会被钳制；新增 `anysearch.zone` / `anysearch.language` 可选配置。
- `mcp_project_param` 默认启用以保持兼容；严格 Schema 客户端可显式设为 `false`，并通过 `X-WebSearch-Project` 请求头传递归属。
- 扩展点为编译期 Go 注册（`mcphub.RegisterUpstream` / `mcp.WithCustomSearchProvider`），不支持运行时插件加载。

## v3.11.8 — 2026-12-14（cleanfetch 批量落盘与 PDF 标记修复）

> cleanfetch 批量抓取写盘时忽略来源 URL，同一秒内同标题的结果会命中同一文件名并互相覆盖，只有最后一份还能通过 `result_ref` 校验；同时非 PDF 结果沿用了 `pdf-lib` 解析标记，读回时被误判为 PDF。本版随上游 go-webfetch v0.3.2 一并修复，并开放自定义输出写入器。

### 修复

- **cleanfetch 批量写入不再互相覆盖**：go-webfetch 输出文件改为 `O_EXCL` 独占创建，文件名 hash 纳入来源 URL；同一秒内同标题的并发抓取得到独立文件与独立 `result_ref`，写入失败会清理半成品。上游补充 24 路并发同名写入回归测试。（Issue [#38](https://github.com/daidaiJ/websearch-mcpserver/issues/38)）
- **非 PDF 结果不再误标为 PDF**：只有带回页数的 PDF 分支保留 `parse_engine=pdf-lib`；HTML/JSON/纯文本的 `content_type` 为 `markdown`，引用读回时不再走 PDF 语义。新增 `TestFetchNonPDFLeavesParseEngineEmpty` 与引用读回元数据测试。

### 变更

- **升级 go-webfetch 至 v0.3.2**：新增 `Config.Store` / `FetchOptions.Store` 自定义 `StoreWriter`，可将大文本流式写到网络端点或对象存储；可选的 `Cleaner` 接口接管清理。默认 `FileStore` 继续按 `cleanfetch.file_ttl` 清理，并负责文件命名与唯一性。
- **文档**：`docs/api`、`docs/search`、`docs/result-delivery`、`docs/configuration`、`docs/developers` 同步 `content_type` / `parse_engine` 语义、独占落盘与自定义写入器说明。

### 升级注意

- 无需改配置。自定义写入器自行负责命名与唯一性；默认实现保持 TTL 清理与路径安全约束。

## v3.11.7 — 2026-12-11（进度推送与抓取等待解耦）

> 进度通知原先在 `enrichTopN` 的收集器和批量 `cleanfetch` 的 goroutine 里同步写客户端，客户端写阻塞时会把工具调用拖在 `wg.Wait()` 上，抓取预算到点也无法返回。本版把通知投递移出等待路径。

### 修复

- **异步进度队列**：`progressNotifier` 改为容量 16 的有界队列加单个写协程；`list` / `item` 只入队并立即返回，每次发送 2 秒超时，队列满时丢弃通知而不阻塞工具调用。
- **交付顺序**：`smartsearch` 在启动 `fetch_top_n` 之前先推送搜索清单，抓取结果按完成顺序推送；批量 `cleanfetch` 同样先推送 URL 清单，再逐条推送正文。
- **回归测试**：新增 `TestProgressEnqueueDoesNotBlockOnStuckWriter`，验证写协程卡住时 8 次入队在 200ms 内完成。

### 升级注意

- 无需改配置；进度通知仍是尽力投递，慢客户端可能丢失中间通知，最终结果不受影响。

## v3.11.6 — 2026-12-10（fetch 墙钟边界、hub 扇出与增量交付）

> v3.11.5 把每个 URL 的抓取链收紧到 `timeout_sec` 后，实测 10 秒配置仍得到 10.70 秒：MCP SDK 在 context 到期后会同步发送 `notifications/cancelled` 并等待它完成（SDK 给这条通知最多 5 秒），处理函数因此停在 deadline 之后。本版把预算到点变成真正的墙钟边界，并让 hub 候选并发、多条目增量交付。

### 修复

- **`trace.Within` 墙钟边界**：单 URL 预算到点时立即返回，取消通知与 session close 留在后台收尾；trace 记录 `host:budget_<n>s/timeout`，被取消的远端 span 保持 `/running`，边界可直接定位。
- **hub fetch 扇出**：配置供应商按 `ceil(配置数/2)` 并发（3 家 → 2 路），首个合格正文返回并取消其余；某个候选失败立即补位，冷却中的供应商不会把宽度降回串行。新增 `mcp_hub.fetch_fanout`（0=自动，1=串行，N=最多 N 路）。
- **增量交付**：客户端设置 `_meta.progressToken` 时，`fetch_top_n` 先发 search 摘要与 score，批量 `cleanfetch` 先发 URL 清单；每条完成即通过 `notifications/progress`（SSE）交付正文。超过 32KB 的进度正文落盘，进度项带 `file_path` 与 `chars`。
- **预算收敛**：`cleanfetch.total_timeout_sec` 默认 30 → 20 秒；每条 URL 独立预算并并发执行，整批墙钟由最慢一条决定。生产单 URL 使用 12 秒（11 秒工作窗口）。

### 升级注意

- `cleanfetch.total_timeout_sec` 缺省改为 20 秒；需要更长批量窗口时显式调大。
- 需要部分结果流式交付的客户端要设置进度 token；不设置的客户端仍收到完整结果。
- 单 URL 的实际抓取窗口为 `timeout_sec - 1` 秒（生产 12 秒 → 11 秒）。需要更长抓取时间时调大 `timeout_sec`。

## v3.11.5 — 2026-12-10（单个 URL 的整条抓取链预算）

> v3.11.4 把 hub 的 10 秒收紧为整次 fetch 后，远端链仍会在 hub 超时后继续尝试 TinyFish 等供应商。用两个 JS 站点实测仍是 20.99 秒：每段都有自己的超时，整条链没有共享 deadline。本版让 `cleanfetch.timeout_sec` 覆盖单个 URL 的整条链（HEAD 预检 + 本地 + 全部远端 fallback），批量里每个 URL 各持一份，`total_timeout_sec` 仍是整次调用的上限。

### 变更

- **`cleanfetch.timeout_sec` 语义扩展**：从“本地 webfetch 单请求超时”改为“单个 URL 整条抓取链预算”。任一阶段耗尽后不再进入下一个 fallback，避免 hub 10s + 供应商 6s 相加。
- **批量独立计时**：`urls` 里的每个 URL 各有一份预算，互不挤占；整批仍受 `total_timeout_sec` 约束。

### 升级注意

- 单 URL 的远端 fallback 窗口收紧到 `timeout_sec`（生产配置 10 秒）。JS 重站点需要更长渲染时间时调大该值，而不是只调 `mcp_hub.fetch_timeout_sec`。
- 无需迁移；配置键不变，只改变其覆盖范围。

## v3.11.4 — 2026-12-10（fetch 预算闭环：hub 总时限、清理预留与可归因 trace）

> 本版修复“配置了预算却仍能超”的两个根因：`mcp_hub.fetch_timeout_sec` 之前按后端各给一份，hub 依次级联三个后端时 10s 会放大到 30s；`cleanfetch.total_timeout_sec` 只是 context deadline，取消 I/O 后 `session.Close()` 与收尾统计仍在 deadline 之后执行，30s 预算实测到 30.687s。现在 hub 整次 fetch 共用一份预算，cleanfetch 预留 1s 收尾并给 session close 加 200ms 上限，trace 直接写出 `budget_ms` / `over_ms` / `cleanup`。

### 修复

- **hub 总时限**：`mcp_hub.fetch_timeout_sec` 改为整次 hub fetch 的预算，不再是每个后端各一份；并行、exa、firecrawl 的级联共享同一 deadline，避免 3×10s 叠加。
- **cleanfetch 收尾预留**：在 `total_timeout_sec` 内预留 1 秒给 session close、telemetry 与 trace 写入；`session.Close()` 最多等 200ms，远端不响应关闭握手时不再把总墙钟拖出预算。
- **`fetch_top_n` 边界标记**：到预算时 span 记为 `/timeout`，不再显示为无标记的正常结束。

### 变更

- **trace 预算字段**：`trace_dump` 每行新增 `budget_ms` 与 `over_ms`；链路末尾显示 `cleanup(Nms)`，把 span 总和与 total 的差值显式归因为收尾耗时。
- **批量 URL 标签**：批量 `cleanfetch` 的每个 span 带 host 前缀（如 `12pb.com:head_check`），并发链可区分。
- **后端级 span**：mcphub 的每个后端单独记录，形如 `12pb.com:mcphub:mcp_hub_parallel`，时间落在哪个后端一目了然。

### 升级注意

- 无需迁移。`mcp_hub.fetch_timeout_sec` 的语义收紧为整次 fetch：首个后端慢时，后续 fallback 只能使用剩余时间；需要更长级联窗口时调大该值。
- `cleanfetch.total_timeout_sec` 中可用于抓取的时间减少 1 秒（默认 29 秒），换取总墙钟不越界。

## v3.11.3 — 2026-12-10（cleanfetch 总预算、断连链路日志与 fetch_top_n 硬截止）

> 本版修复 `cleanfetch` 只有单请求超时、整条 fallback 链可累计等待到分钟级的问题：新增 `cleanfetch.total_timeout_sec`（默认 30 秒）作为整次调用的总预算，覆盖本地 webfetch/Jina、mcphub 与供应商 fetch API；客户端取消、预算耗尽或任一步失败时，都会在日志中输出带每段耗时的已执行链路。`fetch_top_n` 的 20 秒预算改为硬截止，不再等待未返回的抓取 goroutine。

### 新增

- **`cleanfetch.total_timeout_sec`**：整次 `cleanfetch` 调用的总预算（秒），默认 30；与父 context 取更短者。已注册进控制中心设置契约。
- **通用 `pkg/trace` 组件**：所有 `tools/call` 从请求进入到响应返回自动包一层 trace，handler 用 `trace.Begin(ctx, name)` 记录阶段耗时；失败、超时、客户端取消都会在结束时输出 `tool=... trace=head_check(5004ms)→mcphub(4862ms/timeout)`。仍在执行的调用在 10s/30s/60s dump 快照，未完成的 span 标 `/running`。
- **`trace_dump` 轮转文件**：`trace_dump.enabled=true` 时把每次工具的完整 span 链路按 JSONL 写入独立文件，按 `max_size_mb` / `max_backups` / `max_age_days` 轮转并 gzip 历史文件。
- **供应商 fetch 事件补全**：TinyFish / Keenable / mcphub 的 fetch 事件带 request id 与耗时，链路不再缺失远端尝试。

### 变更

- `cleanfetch` 的所有远端与本地抓取都使用同一个请求 context；Jina Reader 不再用 `context.Background()` 绕过取消。
- `fetch_top_n` 到预算后立即返回已完成条目并保留摘要，不再等待慢抓取 goroutine；未完成的正文增强直接丢弃。

### 修复

- 客户端在 19:35 取消 `cleanfetch` 时，服务端没有留下任何工具事件或链路日志；现在取消也会记录最终链路与总耗时。
- `cleanfetch.timeout_sec` 只作用于单次 webfetch 请求，远端 fallback 链可把一次调用拖到 100 秒以上；总预算默认 30 秒封顶。

### 升级注意

- 既有配置无需迁移；`total_timeout_sec` 缺省为 30 秒。需要给慢站点更多时间时调大该值，而不是调大 `timeout_sec`。
- 若网关或客户端自身的请求超时更短，仍以更短者为准。

## v3.11.2 — 2026-12-09（fetch_top_n 预算与 no-proxy 快速跳过）

> 本版修复 `fetch_top_n` 在父 context 携带长 deadline 时正文补抓预算失效的问题，把总预算改为配置项 `smartsearch.fetch_top_n_timeout_sec`（默认 20 秒），站点特判抓取单请求从 15 秒收紧到 6 秒；同时加入按代理状态匹配的 no-proxy 域名黑名单、运行时负缓存与 `sitefetch` CLI，让域名级 TLS/拨号超时只付一次代价。既有配置无需迁移。

### 新增

- **`smartsearch.fetch_top_n_timeout_sec`**：正文补抓阶段总预算（秒），默认 20；`0` 或负数仍取默认值，始终保留上限。三条 sitefetch 按 6s 串行上界 18s，留 2s 余量。字段已注册进控制中心设置契约。
- **no-proxy 域名黑名单**：新增 `sitefetch.blocklist_file`、`sitefetch.no_proxy_hosts`、`sitefetch.failure_ttl_min`。`fetch_top_n` 命中后只保留搜索摘要，不再深度抓取；显式 `cleanfetch` 仍按请求尝试。条目按 `proxy_state` 匹配：`direct` 记录只在无代理时生效，代理状态变化后自动不再命中；有代理时的瞬时网络失败按 TTL 进入运行时负缓存。
- **`websearch-mcp-cli sitefetch`**：`list` / `add` / `remove` / `import` 管理持久名单；`import` 接受一行一个域名（可附原因，`#` 注释）或 `{"version":1,"hosts":[...]}` JSON。`-c` 可放在 `sitefetch` 前后。

### 变更

- `fetch_top_n` 总预算默认 20 秒；父 ctx 更短时自动取父，不再继承网关的 120 秒死线。
- Wikipedia / GitHub / StackExchange / arXiv 站点特判客户端单请求超时从 15 秒收紧到 6 秒。
- `sitefetch.blocklist_file` 的相对路径统一按配置文件目录解析，HTTP 服务与 CLI 使用同一规则。
- `direct` 状态下的确定性网络失败持久保存到名单，不按时间过期；只有代理可用时的瞬时失败使用 `failure_ttl_min`。
- 命中黑名单的条目保留原搜索摘要，不标注为抓取失败；GitHub API 特判路径同样记录成功/失败。

### 修复

- 父 context 已带 deadline 时，`fetch_top_n` 不再绕过补抓预算；单次搜索的正文补抓阶段始终受配置上限约束。
- 同一域名反复 TLS 握手超时不再每次等待 6–15 秒；失败一次后后续自动跳过，直到代理状态变化或人工移除。
- 相对 `blocklist_file` 在服务端按进程 cwd、CLI 按配置目录解析的不一致问题。

### 升级注意

- 无需迁移；默认 20 秒是行为变化：旧版在网关长 deadline 下可能等待到 120 秒，升级后补抓阶段最多 20 秒。
- 名单默认空，不改变现有抓取；国内直连不可达的域名可写入 `sitefetch.no_proxy_hosts` 或用 `sitefetch import` 初始化。
- CLI 与服务共用同一配置文件；建议用服务运行用户执行 `sitefetch`，确保名单文件可写，否则 `direct` 失败只能留在内存、重启后丢失。
- 控制中心设置页可读取和修改补抓预算；管理操作写入仍需配置 `dashboard.admin_password`。

### 后续计划（v3.12.0）

- 为运行时 no-proxy 名单提供一组 API 与控制中心页面：查看 `list`、增删、批量 `import`，并展示来源与代理状态，运行时调整无需手工改文件或重启。

## v3.11.1 — 2026-12-03（配置自检、Firecrawl/You.com 与 LlamaParse）

> 本版加入 CLI `validate` / `doctor` 配置自检、Firecrawl 与 You.com 两个搜索源、LlamaParse CE 第二云端 PDF 解析供应商，并加厚 MCP 结果信任边界与抓取元数据；同时合入 cleanfetch 本地 HTML、Firecrawl Local、医学 MCP、nogon 设计借鉴与 SQLite 驱动评估等调研文档。既有配置与启动方式保持兼容，升级不需要迁移。

### 新增

- **CLI 配置自检 `validate` / `doctor`**：`websearch-mcp-cli validate` 做纯离线检查，`doctor` 在它之上追加代理、Everything 与本地服务端口探测；支持 `--json`、`--timeout`，`doctor` 另支持 `--offline`。检查覆盖配置文件可读性与 YAML 解析、未知配置键、`mode` 拼写、端口与监听地址、当前模式所需 Key 与回退来源、代理地址、网页/学术来源、apipool 来源与权重、控制中心网段/口令/外挂 UI、缓存/历史/看板/LlamaParse 账本路径可写性、PDF OCR 顺序、PDFium 动态库与本地服务端口。退出码 `0` = 无错误（允许警告），`1` = 有错误；配置加载失败会作为 `config.load` 错误输出，命令仍打印报告并退出，不会因 YAML 损坏或文件缺失而无法执行。输出不含 Key 值。用法见 [docs/configuration.md](docs/configuration.md#配置自检validate-与-doctor)。
- **LlamaParse CE 第二云端 PDF 解析供应商**：新增 `pkg/fetch/pdfocr` 供应商抽象与月度 credits 账本，以及 `pkg/fetch/llamaparse` v2 客户端。`pdf_parser.ocr_providers` 控制 `mineru → llamaparse` 的尝试顺序（默认顺序，仅已配置者参与），额度耗尽的供应商在发请求前跳过；429 冷却 60 秒，5xx/轮询网络错误/任务超时冷却 30 秒，401 禁用该客户端。LlamaParse 覆盖本地扫描件与远程 PDF 两条路径，支持上传 / `source_url`、页范围、48 小时结果缓存、512MB/10,000 页单任务上限，并区分上传超时、413、402/配额与任务处理超时。配置项包括 `pdf_parser.llamaparse.{token,tier,version,monthly_credits,reserve_credits,state_path,remote_pdf,disable_cache,timeout_sec,max_wait_sec}`，环境变量为 `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN`；默认关闭，未配 Token 不参与。`monthly_credits` 默认 10000（免费档），`0` 或负数表示显式不限制（会产生超额费用）。本地整本精准归档仍由 MinerU 负责，LlamaParse 只返回 Markdown。Golden case 中 CE 在中文数字版、中文扫描件均 25/25，英文双栏论文结构最佳；`fast` 不适合扫描件。评估与路由细节见 [docs/pdf-parser-providers.md](docs/pdf-parser-providers.md)。
- **Firecrawl Search（零 Key 可用）**：新增 `firecrawl` 搜索模式与供应商适配器，走 Firecrawl v2 Search API，支持 `web` / `news` 来源、时间范围与多 Key 池。未配置 Key 时走零 Key 档（按出口 IP 每月 1000 credits），配 `FIRECRAWL_API_KEY` 后走 Bearer 鉴权；HTTP 402 按配额耗尽处理并自动换 Key。国内可直连。配置项：`firecrawl.{enabled,api_key,sk_list,num_results,include_news}`。
- **You.com Search（免费 MCP 档 / REST Key 档）**：新增 `youcom` 搜索模式。有 `YDC_API_KEY`（兼容 `YOU_API_KEY`）时走 `ydc-index.io` REST，返回 highlights 与 `page_age`；无 Key 时走 `api.you.com/mcp/free` 的 `you-search` 工具。国内直连通常不可达，`youcom.proxy_required`（默认 true）会在无可用代理时快速失败；国际出口可设 false 直连。配置项：`youcom.{enabled,api_key,sk_list,num_results,proxy_required}`。
- **MCP 不可信内容边界**：所有经 `addTool` 注册的工具结果统一增加安全提示前缀，外部网页、论文与 PDF 文本按数据处理；清理 ANSI CSI/OSC、控制字符、格式字符与代理项等不可见内容，合法 JSON 结果保持 JSON 形态。新增 `/mcp` 的 `Origin` 校验：原生客户端不带 `Origin` 时行为不变，同源与 loopback 开发来源放行，浏览器跨站请求返回 403。
- **只读工具注解**：`smartsearch`、`academicsearch`、`cleanfetch`、`pdf_parser`、`file_search`、`search_history` 均声明只读、非破坏性 annotations；`file_search` / `search_history` 标记为幂等读取，帮助客户端区分读操作。
- **抓取来源元数据**：`cleanfetch` / `fetch_top_n` 的 `result_ref` 新增 `total_chars`、`truncated`、`content_type`，并在已知时附带 `source_url`（重定向后的最终地址）、`status_code`（仅异常状态码）、`fetched_at`（RFC3339 UTC）与 `parse_engine`（PDF 解析后端）；旧文件首次读取时惰性统计总字符数。正文头部在最终地址与请求地址不同时补一行提示。可选字段为空时省略，控制 token 开销。
- **`fetch_top_n` 复用站点专用抓取**：GitHub、StackExchange、Wikipedia、arXiv 与 `cleanfetch` 走同一套站点 API 特判，搜索内抓取不再只走通用 webfetch；专用 API 失败仍回落原抓取链。
- **文档与调研**：新增 cleanfetch 本地 HTML 提取 golden case、Firecrawl Local 抓取层优化项、医学/护理类免费托管 MCP 调研、nogon 五项设计借鉴与 SQLite 驱动替换评估、PDF OCR 供应商质量对照、2026-12-02 代码评审记录；同步更新 API、搜索、配置、架构、结果交付、安装与 README 中英文档。

### 变更

- `firecrawl` / `youcom` 接入 `apipool` 与 `hybrid`，权重分别为 800 / 500；两者的零 Key 档默认不自动加入 `hybrid`，需显式 `enabled: true` 或写入 `apipool.engines`，防止国内访问困难的上游拖慢默认搜索。
- 搜索缓存命名空间纳入 `firecrawl` / `youcom` 配置；切换这两个源的开关、Key 或代理设置会使旧缓存失效。
- `go-webfetch` 升级到 `v0.3.1`，抓取结果新增最终地址与 PDF 解析后端等来源字段。
- `result_ref` 响应新增元数据字段，长文本读取输出略增；分页偏移与 `total_chars` 均按 Unicode 码点计。
- CLI `help` / `init` / 错误提示改为按配置语言渲染，并新增 `validate` / `doctor` 子命令说明。
- 移除仓库内过期的 `.qwen/` 配置与部署环境细节；控制中心设置页同步 OCR 供应商顺序、LlamaParse 档位/月额度/超时与 LlamaCloud 凭据字段。

### 修复

- `cleanfetch` 跟随重定向后明确标注最终地址，`result_ref` 同时记录 `source_url`，避免 agent 把跳转前链接当成正文来源。
- `result_ref` 对已有落盘文件补算总字符数与 `truncated`，长文分段读取不再只能依赖 `eof` 判断是否还有正文。
- `fetch_top_n` 与 `cleanfetch` 的站点特判行为对齐，StackExchange / Wikipedia / arXiv 不再因入口不同得到不同正文质量。
- MCP 工具结果统一清理不可见控制字符并加安全提示，降低提示注入、终端转义与隐藏文本风险；跨站浏览器请求不再能直接调用 `/mcp`。

### 升级注意

- 既有部署无需迁移；`firecrawl` / `youcom` 是可选新模式，默认不会自动加入 `hybrid`。
- 使用 You.com 免费档时默认要求可用代理；若希望 API 供应商走代理，还需开启 `proxy.api_providers: true`（默认 false 强制直连）。
- 使用 LlamaParse 需显式配置 `pdf_parser.llamaparse.token`；默认 `monthly_credits: 10000`，设为 `0` 或负数表示不限制并可能产生费用。购买额度后如需本月立即恢复，停服删除 `state_path` 账本再启动。
- MCP 客户端会看到工具结果前的安全提示；浏览器类 MCP 客户端需同源或 loopback 开发来源，原生客户端不带 `Origin` 时不受影响。
- `websearch-mcp-cli validate` 在发现错误时退出码为 1，适合放入启动脚本与 CI；`doctor` 会访问代理/本地服务端口，网络受限环境可用 `--offline`。

## v3.11.0 — 2026-11-27（React 控制中心、搜索预算与混合检索校准）

> 致谢：控制中心后端与 React 控制台来自 [@MattLYT](https://github.com/MattLYT) 的 PR [#35](https://github.com/daidaiJ/websearch-mcpserver/pull/35) 与 [#36](https://github.com/daidaiJ/websearch-mcpserver/pull/36)；混合检索并行、全失败判定与学术缓存修复来自 PR [#37](https://github.com/daidaiJ/websearch-mcpserver/pull/37)。合并提交保留原作者署名；维护侧补充外挂 UI、`no_ui` 构建、额度热路径优化、学术部分缓存语义、安全边界与文档。

### 新增

- **React 控制中心（六页）**：总览/调用追踪/搜索源/工具与能力/诊断实验室/设置。调用追踪支持状态、工具、来源、错误类型、应用、项目与缓存状态组合筛选，展开请求级来源链并导出 CSV；搜索源展示健康、最近 20 次结果、失败构成、成功率、平均/P95 延迟、API 额度与真实路由冷却；设置以草稿 + 服务端差异预览写入，保存前备份 YAML，重启后核验运行值。后端同时补齐凭证 Key 池、额度账本、运行态维护与额度感知诊断。（PR #35 / #36，@MattLYT）
- **混合来源并行检索**：`sources` 同时包含 web 与 academic 时两路并发，一方失败仍返回另一方结果与失败原因；两方都无可用结果才报错。（PR #37，@MattLYT）

- **文档配图更新**：README 四张示意图切换为与最新控制中心一致的亮色主题；控制中心截图改用 React 版界面，并新增 `docs/images/src/render_dashboard.py` 以便重渲染。
- **控制中心前端可关闭 / 可裁剪**：`dashboard.ui.enabled: false` 只保留 `/__admin/api/`，不挂载页面与静态资源；`go build -tags no_ui` 从二进制移除内嵌前端资产（仍可用 `ui.dir` 外挂 UI）。默认构建与默认配置保持原样。
- **控制中心外挂前端**：新增 `dashboard.ui.dir`，指向含 `index.html` 的静态目录即可整体替换内置 React 控制台；外挂页面同源调用 `/__admin/api/`，JSON 响应新增 `X-WebSearch-Dashboard-API: 1` 版本头，静态服务拒绝路径穿越、点文件与越界符号链接。接入指南见 [docs/dashboard-api.md](docs/dashboard-api.md)。
- **并发准入与瘦虚机预设**：新增 `limits`（默认 4 个并发 `tools/call`、12 个并发出站请求、满额排队 2 s）。准入用带缓冲 channel 的闸门实现，超出预算的调用直接返回“服务繁忙”，不再把 goroutine、socket 与页缓冲堆进进程；异步路径（引擎扇出、`fetch_top_n`、批量 `cleanfetch`）共享同一出站闸门。新增 `config.slim.yaml`（2C2G / 2C4G）与 `/metrics` 的 `websearch_admission_*` 指标。实测见 `docs/installation.md`「瘦虚机部署」。
- **内存回收策略 `memory`**：`off`（默认，沿用 Go 默认）/ `balanced`（GOGC=75，空闲 60 s 归还）/ `aggressive`（GOGC=40，空闲 10 s、堆 >4 MB 即 `debug.FreeOSMemory`），可选 `limit_mb` 设置软内存上限。重载 95 KB 页面后实测：`off` 停留在 43.9 MB，`aggressive` 20–35 s 回落到 37.7 MB；`/metrics` 新增 `websearch_memory_policy` 与 `websearch_memory_free_os_total`。
- **apipool 的 mcphub 后备补充源**：`apipool.mcphub_fallback: true` 把 `mcp_hub` 托管 MCP 级联追加在已配置供应商之后、`baidu_web` 之前，无 Key 也能提供额外匿名用量；也可在 `apipool.engines` 里显式写 `mcphub` 自行决定位置。`apipool.mcphub_dedupe`（默认 true）跳过与 apipool 已启用供应商同源的托管 server（anysearch / exa），避免同一出口 IP 被两条链路叠加限流。

- **smartsearch 域名过滤参数**：新增 `include_domains` / `exclude_domains`（各最多 20 条），按结果 URL 的 host 做含子域匹配，支持裸域名、`*.` 前缀与完整 URL，排除优先。过滤在 hybrid 单引擎截断与 `fetch_top_n` 抓取之前执行，被排除的 URL 不消耗抓取预算；缓存键包含归一化名单，不同过滤条件互不复用；学术-only 请求显式传域名过滤会报错。
- **搜索质量调优基准**：`bench/tuning` 受开源项目 `fangchenghao/dsh-web-search` 的公开基准启发，沿用其 MIT 许可回放集（20 条中英 query + 5 引擎真实快照），新增 `searchbench` 离线 sweep：RRF K、词汇对齐、共识/权威/新鲜度/域名品质/稀有词倍率、阈值、MMR、引擎权重逐项输出 P@8 / R@8 / MRR@8、配对 bootstrap 95% CI 与逐 query W/L/T。实测默认配置在这批数据上保持稳定，唯一显著效果是关闭权威性加分明显变差（ΔMRR -0.1775，95% CI [-0.3417, -0.0258]）；结论、运行方式与“用户自有历史数据调优”设计见 `docs/search-quality.md`。评分管线内部增加 `enhance.Options` 参数化入口，生产默认值不变。
- **搜索结果溯源头按会话压缩**：首次调用保留完整 `retrieved_at` / `usage_note`，同一 MCP 会话的后续新结果省略重复头，缓存命中只显示 `cache_age_seconds`；无会话场景输出紧凑时间戳，避免多轮调用反复占用上下文。
- **正文质量门控与抓取回退**：`pkg/fetch` 新增 markdown 质量画像（人机验证页、导航/链接壳），`cleanfetch` 的远端、本地 webfetch 与 Jina 命中低质量正文时继续沿回退链尝试；`fetch_top_n` 遇到低质量抓取保留原 snippet 并追加提示，不再用空壳覆盖可用摘要。批量抓取按归一化 URL 去重。
- **真实引擎解析快照**：Bing 补 2026-11-19 真实 SERP 快照；DDG 补同日真实结果页快照，覆盖选择器、`uddg` 重定向解码与摘要提取。DDG 出口间歇性返回 HTTP 202 验证页时保留合成 fixture，复采方法见 `pkg/search/engine/ddg/testdata/README.md`。
- **`/metrics` 业务计数改为进程内聚合**：工具/供应商请求、成功失败、缓存命中与延迟分桶由进程内计数器维护，抓取时不再回读 SQLite；控制台关闭时业务计数仍输出，`websearch_telemetry_enabled` 只表示持久化遥测是否启用。
- **搜狗与 Mojeek 零 Key 网页引擎（默认关闭）**：搜狗（`sogou.enabled`）解析 `div.rb` / `div.vrwrap`，`/link?url=` 优先取 `data-url` 真实目标，跳转 `antispider` 或验证码页按该引擎反爬失败透传；Mojeek（`mojeek.enabled`）解析独立英文索引，页面下发 altcha PoW 时按 PBKDF2/SHA-256 前缀碰撞在进程内求解并缓存 `chllg`，过期或挑战复发时失效缓存、下次请求重新求解。两者均接入 `engine` / `hybrid` / `mcphub` 引擎池、控制中心来源表与能力资源，限流默认分别为 2/s·30/min 与 1/s·20/min
- **搜索结果预算改为排名优先**：`max_chars` / `depth=deep` 与 `inline_max_chars` 超限时按结果顺序分配正文，排名靠前的结果优先保留完整正文，尾部条目只留标题/URL/摘录并标注“正文已省略”；完整渲染仍写入 `fetchdata/search-*.md` 并返回 `result_ref`，固定骨架本身已超上限时回退整单预览。
- **cleanfetch 站点特判扩展**：StackExchange 问题页走 API v2.3（Markdown 正文、已采纳回答优先、最多 5 个回答/30 条评论），Wikipedia `/wiki/` 条目走 MediaWiki extract API，arXiv `/abs/` 与 `/html/` 走 export API（标题/作者/摘要/分类/DOI）；专用 API 失败自动回落 webfetch → Jina Reader 链，`/pdf/` 仍走 PDF 解析分支。
- **权威评分补数据/统计意图（可配置）**：查询命中 GDP、人口、普查、统计、指标、数据集等信号时，`.gov`、`.gov.cn`、世界银行、IMF、OECD 等官方一手源获得额外权威加分；非数据查询不受影响。`smartsearch.primary_source_boost` 默认 true，显式设 false 可关闭该分支。

### 变更

- **控制中心前端切换为 React**：源码位于 `frontend/`，构建产物写入 `pkg/dashboard/web/dist/` 后由 `go:embed` 打进二进制；Node/npm 只在修改前端时需要，运行与发布仍是单二进制、零 CDN、离线可用。原零依赖原生 JS 控制台移除。
- **全新部署默认启用控制中心**：首次 `start` / `install` 在配置目录生成默认启用的 `dashboard.yaml`（含随机本机管理员口令）；已有配置不迁移、不改变。不需要时设 `dashboard.enabled: false` 回退到零后端开销，或 `dashboard.ui.enabled: false` 只保留 API。
- **控制中心设置改为五个子页**：搜索路由、凭证与 Key 池、额度账本、本地存储、服务与外观；所有改动进入统一草稿，经服务端差异预览和管理员口令验证后写入，涉及重启时核验磁盘值与运行值一致。
- **学术部分成功结果进入短缓存**：缓存键升级为 `partial=v2`，部分成功的结果带逐引擎失败元数据写入 10 分钟短 TTL；下次相同查询只重试失败引擎并合并新结果，不再让任一引擎失败就跳过缓存、重复打满九个学术引擎。
- **额度强制关闭时退出搜索热路径**：未启用 `enforce_providers` 的供应商不再在每次搜索前读写 SQLite 预留；官方额度快照过期时改为后台节流刷新，搜索准入只读内存快照。基准见下方「性能」。
- **WebUI 文案不再进入后端 i18n bundle**：`web.*` 只由控制中心前端通过 `RawMessages` 按需读取；后端首次渲染日志/MCP 文案时不再解析两份约 84KB 的前端 JSON（微基准：bundle 加载 7.1ms/4.07MB → 4.2ms/2.37MB）。
- **正文预算语义**：`max_chars` 从“按条均分”改为“按排名分配、每条保底 200 字符”；`inline_max_chars` 超限时不再整单只给预览，排名靠前的结果正文继续保留在响应内。无配置变更。

- **进程内并发默认受限**：未显式配置 `limits` 时也会按 4 / 12 / 2000 ms 的默认值准入；需要旧的“来者不拒”行为可显式设 `limits.max_inflight: -1` 与 `limits.max_outbound: -1`。
- **`max_retries` 默认值 3 → 1**：上游 webfetch 自身会对 429/502/503 与传输错误重试，旧默认值会把尝试次数放大到 4 次、最坏等待约 11.5 秒；示例配置与文档同步说明语义。
- **HEAD 预检复用连接池**：直连路径缓存 HEAD client 并复用 keep-alive，减少每个 URL 新建 TCP/TLS；代理路径继续逐请求固定目标 IP，保留 SSRF 防护。

### 修复

- **混合检索全失败判定与并行化**：web + academic 并行执行，单路失败不再丢弃另一路结果；批量查询部分成功仍按成功记录，失败原因保留在事件中；学术关键词查询零命中按成功空结果返回，DOI / arXiv 精确查询未命中仍报错。（PR #37，@MattLYT）
- **学术部分结果不再重复全量检索**：部分成功的缓存命中后只重试失败引擎，恢复的引擎结果与缓存结果按 DOI/URL/标题去重合并；仍有失败时继续短 TTL 缓存并透出逐引擎错误。
- **额度修正拒绝非有限值**：`quotas/adjust` 只接受 0 到 1e12 的有限数值，避免 NaN/Inf/超大浮点转 `int64` 溢出或把账本写成异常值。
- **管理员写入统一校验跨站来源**：`authorizeWrite` 在口令校验前增加同源检查，设置、密钥、重启和额度操作与本地维护端点采用一致的 CSRF 边界。
- **控制中心关闭但额度强制开启时仍清理遥测**：清理循环不再依赖 `dashboard.enabled`，避免只启用额度硬限的部署让 SQLite 明细无界增长。
- **README 配图可读性**：四张示意图正文由 15px 提升到 19px、标题与容器边框加重，架构图加高避免裁切；控制中心截图保留 2x 分辨率与 JPEG 95 质量，避免二次缩放发糊。
- **cleanfetch 代码块与表头保留**：升级 `go-webfetch`（`v0.3.0`），在清理前提取 `<pre>` 占位、正文抽取后回填，`code-toolbar`、`has-sidebar` 等多 class 容器不再连带删除代码块；只包一个代码块的工具栏容器压成占位段落，Google Developers 这类低分兄弟容器里的代码块不再被 readability 排除；无 `<th>` 的表格自动把首行提升为表头；正文补 H1 与作者/发布时间，标题用正文 H1 去掉站点后缀/摘要，`cleanfetch` 在正文已有 H1 时不再重复添加标题。离线回归新增 28 个完整网页 mock 样本（GitHub、Microsoft、GitLab、Dev.to、Hashnode、freeCodeCamp、Go、Rust、Kubernetes、web.dev、MDN、JetBrains、SegmentFault 等），`TestGoldenPages` 在整页解析下校验代码块、标题与表头；线上实测 AWS、Google Developers、Docusaurus（59/59）、VitePress、React、MDN、Rust Book、go.dev、Kubernetes、掘金、鸟窝、博客园、腾讯云代码块零丢失；正文由 JS 渲染的阿里云开发者社区仍只能拿到静态外壳。
- **AnySearch 402 配额与凭据防泄漏**：HTTP 402 按配额耗尽处理（`KeyErrorQuota`，单个 Key 冷却 30 分钟，apipool 自动换 Key；匿名档返回可操作提示），不再把已耗尽的 Key 反复打上游；AnySearch envelope 错误只保留 code/request_id，不转发上游 message；mcphub 错误文本与遥测摘要统一脱敏 `as_sk_`、`api_key=`、`password=`、`username=` 等形态，避免 402 body 中的凭据进入日志或控制台。
- `cleanfetch` 远端抓取只返回标题或跳转导航时，继续尝试已有回退链，避免把空壳当正文；短小的有效正文仍正常返回，无需新增参数或配置。（来自 PR [#33](https://github.com/daidaiJ/websearch-mcpserver/pull/33)，作者 [@MattLYT](https://github.com/MattLYT)）
- **Windows 系统代理探测改用安全 DLL 加载**：`wininet.dll` 既不在 KnownDLLs 也不在 Go 的 sysdll 白名单内，`syscall.NewLazyDLL` 会按默认搜索顺序解析，exe 同目录放同名 DLL 即可劫持（实测可命中伪造副本）。改用 `windows.NewLazySystemDLL`（`LOAD_LIBRARY_SEARCH_SYSTEM32`）后只从 System32 加载；`golang.org/x/sys` 本就在依赖树内，二进制体积无变化
- **反爬响应不再伪装成解析错误/零结果**：百度 `antiFlag=1` 直接返回带 `message` 的拦截错误，重定向到 wappass/seccaptcha 或返回 HTML 的响应在 JSON 解析前按反爬拦截报错；Google Scholar 跟随 302 落到 `/sgsync` 的 `Verifying...` 挑战页时返回明确的 JS challenge 错误，而不是空结果；集成测试门控把 `invalid character '<'` 等 HTML 解析失败统一归为 blocked 场景，GitHub 匿名配额耗尽的 HTTP 403 归为 rate_limited 场景。

## v3.10.7 — 2026-11-14（PDF 本地解析加固与可选 PDFium 后端、搜索质量闭环、CI/分发改进）

> 致谢：本批 PDF 改动来自 [@MattLYT](https://github.com/MattLYT)（Matt.Li）的 PR [#30](https://github.com/daidaiJ/websearch-mcpserver/pull/30) 与 PR [#31](https://github.com/daidaiJ/websearch-mcpserver/pull/31)；原提交保留其署名，后续提交仅为吸收后的适配。

### 新增

- **实验性 PDFium 动态库文本后端（可选）**：`pdf_parser.pdfium` 省略 `enabled` 时自动检测 exe 目录、配置目录及其 `third_party/pdfium/<架构>/` 下的 `pdfium.dll`（Windows）/ `libpdfium.so`（Linux）/ `libpdfium.dylib`（macOS），库存在才按需加载；平台整包通过 `third_party/pdfium/fetch.sh` 下载固定 `chromium/8152` 并按架构随 zip/tar.gz 分发，GHCR 镜像（`/app/third_party/pdfium/linux-{x64,arm64}/`）、MCP Registry `.mcpb`（`server/third_party/pdfium/<架构>/`）与 npm 平台包（`bin/third_party/pdfium/<架构>/`）也随附同一份固定版本；`mode: fallback`（默认）在 ledongthuc 失败后先试一次 PDFium，再进入 guard/MinerU 链路，`mode: primary` 可把 PDFium 设为本地默认后端。主程序保持纯 Go / 无 CGO / MIT，库缺失或加载失败自动回退；调用在进程内串行，C 层崩溃无法被 Go recover（生产建议 worker 隔离）。选型与 34 条病态输入数据见 `docs/pdf-parser.md`；Linux `libpdfium.so` 已在 WSL（Ubuntu 22.04）实测通过
- **本地 PDF 精准归档与断点复用**（PR #31，@MattLYT）：配置 MinerU Token 后，本地 `pdf_parser` 默认以整本为目标，按单次预算分批接续；Markdown、图片、原始 ZIP 与页码记录保存在 PDF 旁同名 `.mineru/`。支持重启后续跑、重叠页去重、源文件更新后成功才替换自动生成文件、用户自放资料保留；目标目录不可写时上传前报错，可用 `output_dir` 指定。远程 PDF 与无 Token 的本地文本提取保持原路线
- **MCP `initialize` 下发工具选择 instructions**：服务端在 `ServerOptions.Instructions` 中返回一段中英双语的选择纪律（smartsearch 发现来源、cleanfetch 读正文、academicsearch 查论文、file_search 查本地文件、search_history 查历史），并说明参数默认值与作用域；调用方显式设置 `Instructions` 时尊重其值。此前该字段为空，客户端无法把工具分工并入系统提示
- **离线检索质量评测集 `bench/quality`**：20 条中英固定 fixture（各 2 个预期域名 + 4 个干扰项，按两引擎不同排名回放），输出逐 case 的 P@8 / R@8 / MRR@8 与聚合均值；断言命中数与首个相关结果排名，聚合门槛用于拦截评分权重/阈值退化。零网络依赖、随 `go test ./...` 运行
- **稳定错误码 `pkg/errcode`**：`timeout` / `rate_limit` / `challenge` / `blocked` / `access_denied` / `parse` / `no_result` / `network` / `off_topic`；支持 `errors.As` 穿透包装，并可用 `Message` 替换展示文案而保留原始错误链
- **smartsearch 增加批量、深度、来源与上下文预算参数**：`queries` 最多 5 条（与 `query` 互斥，逐条独立检索、分节返回，单条失败不影响其它；批量只记一条 tool 事件）；`depth` 支持 `fast` / `balanced` / `deep`（deep 默认抓前 3 条正文并启用 24000 字符预算，显式 `fetch_top_n` / `max_chars` 优先）；`sources` 支持 `web` / `academic`（可同时指定，academic 走现有学术缓存与逐引擎错误）；`max_chars` 为所有结果共享的正文总预算，按条均分，超出时截断并提示用 cleanfetch 读全文
- **cleanfetch 的 `result_ref` 不再重复正文**：此前同一份分页 JSON 同时写入文本内容与 `structuredContent`，大页面等于传输两遍；现在只保留文本 JSON，客户端按 `content` 读取
- **README 接入形态对比图与 npm 发布文档**：中英 README 补充 stdio 与 HTTP daemon 两种接入形态对比图；`docs/npm` 记录 Trusted Publishing 首次验证与批量配置方法

### 变更

- **有 Token 时本地 PDF 走精准归档、不再先抽文本**：关闭 `mineru_ocr` 也不禁止精准上传。省略 `pages` 时本地归档目标为整本，不再受 `max_pages`（默认 20）截断；该上限仍约束远程 PDF 与无 Token 的文本提取。`pdf_parser` 新增 `output_dir`
- **`/metrics` 增加进程内指标**：始终输出在飞 HTTP 请求数、进程 uptime、goroutine 数、堆分配字节与 `websearch_telemetry_enabled`；控制中心启用时再追加原有工具/供应商聚合。控制台关闭时端点从 503 改为 200，仅省略遥测序列，避免监控在关闭控制台后整段失明
- **provider Key 池改为命名结构体 `mode.ProviderPools`**：`BuildApipoolMode` / `BuildHybridMode` 由 8–9 个同类型 `*KeyPool` 位置参数改为按供应商命名的字段，新增供应商不会再因参数错位而静默接错池
- **`core.ShowMeta` 改为原子访问**：由包级 bool 改为 `atomic.Bool` + `SetShowMeta` / `ShowMetaEnabled`，消除并发读取全局配置值的数据竞争
- **`depth` / `max_chars` / `fetch_top_n` 的作用域显式化**：三者只塑造 web 分节的正文；`sources` 仅请求 `academic` 时显式传这三个参数会返回错误，避免参数被静默忽略。同时请求 web 与 academic 时，学术分节按自身默认返回；工具描述与 server instructions 同步写明这一边界
- **文档与解析契约**：澄清 TLS 指纹作用域与 Go 模块嵌入边界；补 Bing / DDG HTML 解析契约 fixture；同步搜索质量闭环的开发者落点

### 修复

- **本地 PDF 解析加 recover / 超时 / 堆预算，畸形输入升 MinerU**：`ledongthuc/pdf` 对内嵌图、缺操作数、循环页树等仍会 panic 或挂死；守卫在独立 goroutine 里跑本地库，捕获 panic，默认 30s 截止，堆增长超 64 MiB 中止。有 Token 时改走 MinerU 精准归档（`ParseLocalArchive`），无 Token 返回 `parse` 错误。扫描件无文本仍走原 OCR 路径。回归覆盖 stub 的 panic/挂起，以及上游 issue/PR 的合成病态 PDF（BI/EI、空 TJ、负 startxref、超大 `/Size`、循环 `/Kids` 等）
- **PDF 文本解析无限扩容**（PR #30，@MattLYT）：升级 `ledongthuc/pdf`，纳入上游 EOF 退出与跨内容流连续解析修复。内容流在数组闭合前结束、或合法数组跨内容流时，旧解析器会反复追加 EOF 直至耗尽内存。回归测试覆盖 `Fetch` 与 `FetchPDFWithPages`，子进程设 64 MiB 堆增长保护与 5 秒超时
- **初始化失败不再以 panic 终止 CLI / daemon**：`ServerOption` 改为返回 error，`Init` 逐项传播，搜索引擎、缓存命名空间与缓存构造失败沿 `Run` / `cmd/cli` 返回，由入口打印「failed to start server」等提示，不再直接抛堆栈；`Handler` 嵌入路径仍按文档 fail-fast panic。新增 3 条 `tool.init.*` 中英文案
- **错误判类不再依赖本地化文案**：`core.ClassifyFailure`、`telemetry.ClassifyErrorKind`、`mcp.isAntiBotFailure` 三处此前按中英关键词匹配，切换语言或改文案就会漂移。现在优先读取 `pkg/errcode` 的稳定错误码（`antirobot` 本端限流哨兵、`provider.KeyError`、`webfetch` 的 WAF/超时/空壳分类均已附码），未知错误继续回落关键词，兼容尚未接码的上游错误
- **百度 API 回退双失败保留主备两侧原因**：`adapter/baidu_fallback.go` 此前主引擎失败后直接返回回退结果，回退再失败时只剩回退错误。现在用 `errcode.Message` 组合两侧原因，`errors.Is` 仍可命中任一原始错误
- **googlenews / wikipedia 补齐 `ContextEngine`**：两个引擎此前不接收请求 ctx，编排层软超时后请求仍会跑完。现在 `SearchContext` 用 `NewRequestWithContext` 及时中止，`Search` 委托到同一实现
- **托管 MCP 上游改用 agent 的真实 User-Agent**：`mcphub` 调用 Parallel / AnySearch / Exa / Firecrawl 时，此前固定发内置 Chrome UA，入站 MCP 客户端的 UA 完全不下发。现在透传入站 `tools/call` 请求的 `User-Agent`（agent 宿主身份），stdio、后台任务或非法/超长 UA 回退内置桌面 UA；上游看到的不再是统一的浏览器伪装
- **CI 构建缓存不再冻结（`-fuzz` 插桩重编）**：`setup-go` 内置缓存命中 primary key 后不再回写，`~/.cache/go-build` 冻结在首次构建，导致 `-fuzz` 所需的覆盖率插桩二进制每次运行从零重编（实测约 70 秒，约占该步 105 秒的三分之二）。`ci.yml` 关闭内置缓存，改为显式恢复：模块缓存沿用 `go-module-cache.yml` 的路径与键（只恢复、不重复上传），构建缓存改用滚动键 `go-build-<os>-<hash(go.sum)>-<run_number>` + 前缀回退，仅 master 推送回写、PR 只读恢复
- **Docker 缓存后端改为镜像仓库**：`type=gha` 在本仓库从未命中——该工作流只由 tag 触发，而 gha 缓存按 ref 隔离、tag 之间互不可见（master 不构建镜像），实测连续三个 tag 导入的 cache manifest 各不相同、`CACHED` 零出现，同时 69 个 buildkit 条目白占约 2.4GB 缓存配额。改用 `type=registry` 指向 `ghcr.io/<repo>:buildcache`，跨 tag 共享且不占 Actions 缓存配额
- **纯文档推送不再跑全量构建**：`ci.yml` 的 `push` / `pull_request` 增加共享的 `paths-ignore`（YAML 锚点），用宽通配而非逐文件白名单——`**.md` / `**.MD`、`docs/**`、`skills/**`，加仓库根目录的 `*.png` / `*.svg` / `*.jpg` / `*.jpeg` / `*.gif` / `*.webp` / `*.txt`，新增文档目录或根目录配图都不必再改清单。只有全部改动路径都命中才跳过，混合提交照常触发。图片只忽略根目录（`*` 不跨目录）：`cmd/assets/*.ico` 与 `pkg/dashboard/web/logo-*.png` 是 `go:embed` 的编译输入，加 `**/*.png` 会让改图标不重编二进制
- **npm 发布 OIDC 增加排障模式**：`npm-plugin.yml` 的 `workflow_dispatch` 增加 `verbose` 开关，设置 `NPM_CONFIG_LOGLEVEL=verbose` 并解码打印 OIDC claims（`sub` / `workflow_ref` / `job_workflow_ref` / `environment` 等，不打印 token），用于核对 npm 侧 Trusted Publishing 绑定

### 性能

- **额度准入热路径**：`enforce_providers` 未包含的供应商不再逐次搜索写 SQLite；官方快照过期时由后台刷新，搜索侧只读内存缓存。微基准：官方快照过期且上游 200ms 时 `AdmitSearch` 从 201.3 ms/op 降到 0.179 ms/op；额度强制关闭但库中仍有历史 `search_quota` 行时从 174.5 µs/op 降到 20.3 ns/op。
- **`no_ui` 构建体积**：移除内嵌前端资产后，v3.11.0 Release 二进制从 29,387,264 字节降到 28,584,960 字节（-802,304 字节，约 2.7%）；进程启动时间在测量噪声内不变（34.1ms vs 34.7ms）。
- **控制中心 i18n 首屏**：`web.*` 不再进入后端 bundle，首次翻译加载从 7.1ms/4.07MB 降到 4.2ms/2.37MB。

### 移除

- **移除控制台设计草稿**：`PRODUCT.md` 与 `prototypes/` 不参与构建与发布，React 源码和构建产物已成为唯一实现。
- **移除 `/searxng/search` 兼容端点**：该端点只实现 SearXNG JSON 子集（仅读取 `q`，不支持 `engines` / `pageno` / 非 JSON `format`），与 MCP 的 `smartsearch` / `cleanfetch` 重复且实际使用面为零。删除 `searxng/` 包、路由注册与仅为它存在的 `mcp.GetSearchGroup`，同步清理 `log.searxng.*` 文案、配置样例的鉴权注释与全部文档/图源引用。**破坏性变更**：依赖该端点的客户端需改用 MCP 端点或自行适配

## v3.10.6 — 2026-11-07（新增 npm 分发方式、安装与配置引导、后续改进参考）

> 纯分发链路与文档版本，**不含 Go 代码改动**；同时用于完成 npm Trusted Publisher 的首次 OIDC 验证。本次不发 MCP Registry。

### 新增：npm / dsh 插件分发

- **一组 6 个 npm 包**：`dsh-websearch-mcpserver`（DeepSeek Harness 的 config-only Cordis bundle）、`websearch-mcp-cli`（通用 MCP 客户端的 stdio 壳）、4 个按 `os` / `cpu` 限定的平台二进制包。Go 单二进制随平台子包分发，Node 侧只有一个启动 shim；**无 postinstall、无运行时下载、无需 API Key**，绕开 pnpm 10+ 的 `allowBuilds` 门禁
- **发布矩阵与既有约定对称**：普通 `vX.Y.Z` tag 只发 Release + GHCR，产物就绪后另打 `vX.Y.Z-npm` 发 npm（与 `vX.Y.Z-registry` 发 MCP Registry 同节奏），不重编译、不建 Release、不推镜像；版本一律取 base tag，`publish.sh` 按「4 平台包 → cli → bundle」顺序发布并逐个校验 Release 的 `.sha256`
- **Trusted Publishing（OIDC）**：`npm-plugin.yml` 由自身接 `-npm` tag 与手动 dispatch，Node 24 + npm 11 + `id-token: write` + `environment: PANDA`，npm CLI 现场换取短期凭据并自动生成 provenance；仓库与 CI 不再保存任何长期 npm token
- **CI 护栏**：PR 上的 `npm-plugin-check` 跑结构检查、凭据扫描与占位二进制 dry-run pack；新增 OIDC 发布契约校验，防止把链路改回 `workflow_call` 或重新注入长期 token——npm 校验的是「调用方」工作流文件名，经 `release.yml` 复用会身份失配

### 文档：安装与个性化配置引导

- README / installation 中英四份补齐 npm 安装方式（`dsh plugin --profile web add ...`、`npm i -g websearch-mcp-cli`、`mcpServers` 片段），并说明非 web profile、平台矩阵、校验和与权限边界
- **强调「装完只是能跑」**：零配置只跑 `mode: engine`，拿不到零 Key 托管 MCP 级联、多供应商 Key 池、学术源权重、抓取回退、代理适配与结果预算；给出「自己读 HUMAN_GUIDE / configuration」与「让 agent 代读」两条路径
- **agent 提示词自包含**：从 GitHub 网页直接复制也不会出现「本项目」指代不明——写明仓库地址、`git clone --depth 1` 与三个 raw 文档链接、配置文件的本机绝对路径，并要求最后回报 `WEBSEARCH_MCP_CONFIG` 该设什么、怎么确认生效
- **校正过期口径**：roadmap 的 D8 / T2 状态（`ShowMeta` 已原子化、`bing` / `ddg` 已有解析 fixture）与 `/metrics` 未启用 503（改为进程内指标常开），README 同步 `/metrics` 的常开与追加关系

### 后续改进参考

- `docs/optimization-roadmap.md` 新增「DSH 生态调研衍生的改进参考（2026-11-07）」D1–D8：离线检索质量评测集（与 T2 合并）、失败模型哨兵化 + 命名错误码、共享 per-request 预算与 abort 传播、citation ID / 证据包、server instructions、垂直源窄查、配置分层与热重载、实时指标与显式 DI；同时写明不跟的方向（本地大模型与浏览器池、10+ 工具面、PTC 全套）
- 清单来自 dsh 插件市场与开源搜索 MCP 的横向评估（对标 `@fffangchenghao/dsh-web-search`、`dsh-free-search`、Wigolo），**均未拍板**；与既有 Q/T/E 系列有重叠，立项前先对齐。原始草稿在 `docs/plans/`，按 `.gitignore` 不入库，roadmap 顶部改为指向入库的 D 系列，避免 clone 后死链

### 修复

- **CI 弃用告警**：`npm-plugin.yml` 的 `checkout` / `setup-node` 升到 v6，消除 Node 24 runner 上「Node.js 20 is deprecated」的强制迁移告警
- **发布日志口径**：正式版本不再显式传 `--tag`（OIDC 下改 dist-tag 需额外授权），OIDC 下由 npm 自动生成 provenance，`dry-run` 输出与实际发布参数保持一致

## v3.10.5 — 2026-11-07（状态机原子性：并发冷却、Key 分类、软超时副作用）

> PR [#29](https://github.com/daidaiJ/websearch-mcpserver/pull/29)。本次不发 MCP Registry。

### 变更

- **MMR 的 `target_count` 缺省值改为跟随 `max_size`**：`smartsearch.mmr.target_count: 0`（缺省）此前表示「对全部结果做重排」，而超出 `max_size` 的尾部随后必被截断丢弃，等于白做一轮二次方贪心选择。现在缺省取 `max_size` 为上限，`max_size` 不限时仍重排全部（旧语义）；显式配置 `target_count` 的行为不变。MMR 贪心选择具有前缀性（选前 k 项与对全量选择后的前 k 项相同），输出内容不变，只省掉无用工作
- **URL 归一化统一为一套语义**：评分增强的跨引擎去重键（`enhance.normalizeURLKey`）改为委托 `core.NormalizeURL`，与去重主链路一致——现在同样剥离 `utm_*`/`fbclid`/`gclid`/`ref`/`spm` 追踪参数并排序查询参数。行为收紧点：跨 scheme / `www.` 的变体不再合并（与 `core` 键一致）

### 修复

- **并发状态迁移的原子性（P0）**：会话轮换、冷却档位升级、成功清理三处状态迁移此前跨锁边界「读出来-判断-写回」，并发搜索下可复现真实竞争。现在轮换（计数 + 判定 + `client`/UA 重写）整体入锁、请求取用同一临界区的会话快照；冷却档位计算收敛为纯函数 `antirobot.NextCooldownDuration`，读写在同一临界区完成；成功路径引入状态代次快照，只在「本次请求期间没有并发请求进入冷却或记录失败」时才清理对应状态。`ddg`/`baidu`/`bing`/`google`/`so360`/`arxiv` 六处受影响
- **传输层瞬断不再冻结 API Key 30 分钟（P0）**：`KeyError` 此前同时表达「key 坏了」与「这次调用失败了」，`apipool` 只要命中就 `MarkInvalid` 30 分钟——单 Key 供应商一次网络抖动即 30 分钟不可用。现在 `KeyError` 带显式分类（`auth` / `rate_limit` / `transport` / `content`），`apipool` 按分类查表：鉴权失败冷却该 key，限流短冷却（5 分钟），传输层与内容类失败不冷却任何 key 且立即级联下一供应商
- **全部 Key 失效时不再下发已知失效的 Key**：`KeyPool.Next()` 在池内全部冷却时返回空串，新增 `NextUsable()` 返回是否取到；8 个供应商与 mcphub 均改为「取不到即上报明确错误」，不再拿着已被冷却的 key 去打一次必然被拒的请求
- **删除并发下会标错 key 的 `MarkLastInvalid`**：该方法标记的是「池级最近返回的 key」而非「本请求实际使用的 key」，并发下会误冻好 key、放过坏 key（代码注释早已自认非并发安全）。已整体删除，兜底路径改为按 `KeyError` 分类处理
- **软超时放弃后不再改状态（P1）**：编排层对超时引擎放弃等待后，引擎的 goroutine 仍继续推进冷却与会话状态，导致观测层记「超时失败」而上游记「成功」。新增 `antirobot.ContextEngine` 可选接口（`ddg`/`baidu`/`bing`/`google`/`so360`/`arxiv`/`github` 实现），ctx 取消后请求立即中止，且被放弃的调用不再推进冷却 / 会话轮换 / 退避状态；前置退避等待也改为可被 ctx 取消
- **重复 `stop` 不再重复触发关闭（P1）**：`refcount` 的「检查 + 更新」改为锁内完成并按饱和处理，只有真正的 `1 → 0` 迁移才发关闭信号——此前计数已为 0 时再 `-1`（脚本重试、客户端重复 stop）会每次都重发一次关闭信号
- **`academicsearch` 分页不再静默退化（P1）**：缓存键此前不含 `page`，`page≥2` 在 TTL 内会命中第一页的记录并返回第一页结果。现在页码参与缓存键
- **缓存代次写入的静默丢弃变为显式报告**：`Clear()` 与在飞写入并发时，旧代次视图的写入按设计作废，此前静默返回 `nil`；现在返回哨兵 `cache.ErrStaleGeneration`，`mcp` 调用方按竞态静默处理，其它写入错误记日志
- **mcphub 空结果按失败同待遇冷却**：后端返回 200 但零结果（或抓取空正文）此前记进失败清单却不触发冷却，语义不对称且持续重试浪费上游配额；现在以哨兵 `mcphub.ErrEmptyResults` 判定并参与冷却（不靠错误文本关键词匹配）
- **本端限流的归因不再失真**：`baidu` / `bing` / `google` / `github` / `googlenews` / `wikipedia` / `so360` 七个引擎在本端限流器拒绝放行时返回「空结果 + nil error」，被编排层记成「成功但零结果」——失败清单为空、聚合错误变成「所有搜索引擎均未返回有效结果」，控制中心的失败构成里完全看不到限流这一类。现在统一返回哨兵 `antirobot.ErrLocalRateLimit`，失败清单正确产出 `kind=rate_limit`
- **评分流水线热点：分词去正则**：`tokenize` 是评分流水线的 CPU 与分配热点（正则 `FindAllString` 的匹配状态机开销高），改为手写字节扫描，语义逐字节等价（等价性用例以旧正则实现为 oracle 覆盖中英混排、CJK 长串、emoji、ASCII 边界等语料）
- **独立评审补缺口（合入前）**：`baidu` / `bing` / `google` / `so360` / `arxiv` / `github` 补齐 `SearchContext`（ctx 取消后不再改退避 / 冷却 / 会话）；`KeyPool.MarkInvalidFor` 取较长截止，并发短冷却不再覆盖鉴权长冷却；DDG 本端限流改走 `LocalLimitSkipped`；`academicsearch` 省略 page 与 page=1 共用缓存键；TinyFish / Keenable 的 429/403 按 `keyErrorKindByStatus` 分类；`NewKeyError` 零 Kind 强制写成 transport

## v3.10.4 — 2026-11-05（发布整包、日志级别与并发失败可观测性、SQLite 连接池上限）

### 新增

- **每平台发布整包（含 Skill）**：Release 除裸二进制外新增四个平台压缩包——Windows 用 `.zip`、Linux/macOS 用 `.tar.gz`，解压即得 `websearch-mcpserver` 与 `websearch-mcp-cli` 两个二进制、`config.example.yaml` / `dashboard.example.yaml`、LICENSE、中英 README 与 `skills/`（`websearch-mcp` + `everything-http-server`）。整包同样附 `.sha256`；裸二进制继续单独发布，要单文件仍可直接取。压缩走 gzip -9 / zip -9（Go 直出二进制，未做 UPX 等加壳），实测服务端单二进制 gzip -9 由 26.8 MiB 压到 10.6 MiB（−61%）
- **SQLite 连接池上限可配置**：新增 `cache.max_open_conns`（默认 2，原 4）、`search_history.max_open_conns`（默认 1，原 2）、`dashboard.max_open_conns`（默认 1，原 1）；0/负值取各自默认，上限 32。每条连接自带一份页缓存（SQLite 默认 2 MB），调低默认即压低常驻内存；需要更高并发可自行调回

### 修复

- **`log_level` 一直不生效**：`pkg/log` 的 `SetLoggerLevel` 丢弃了 `zerolog.Logger.Level()` 的返回值（该方法返回副本、不修改原 logger），级别始终停在 trace——配 `log_level: error` 仍会输出 info/debug，且每次 `/searxng/search` 都把整份响应 JSON 当 debug 落盘。改为写回包级 logger，并按文档承诺支持 debug/info/warn/error（大小写不敏感）；未配置（空串）与未知值回落 info，不再有静默风险
- **并发搜索失败在日志里不可见**：`/searxng/search` 的失败分支只回 HTTP 500 不写日志，并发限流下成片失败只能靠复现定位；现在失败留一行 `search_failed`（含 query 与错误原因），`smartsearch` 工具边界的失败同样补一行 `smartsearch_failed`。上游限流本身仍需靠入口侧并发控制缓解，本次只补可观测性

## v3.10.3 — 2026-10-31（托管 MCP 抓取：免 Key 端点真正参与 fetch）

> 让托管 MCP 抓取真正成为 cleanfetch 的优化来源：`f835d60`（上游响应头兜底超时放宽到 60s）、`f935776`（代理由准入条件改为可达性优化）、`4886046`（远端抓取链托管 MCP 优先）、`e335777` / `0315e06`（search / configuration / roadmap 文档与配置样例同步）。

### 变更
- **托管 MCP 的代理从「准入条件」改为「可达性优化」**：`exa`、`firecrawl` 预设默认「有代理则走代理、无代理直连」，不再因为未检测到代理被整轮跳过（`parallel`、`anysearch` 恒直连）；`requires_proxy` 保留为显式覆盖——`true` = 硬性要求代理、无代理则跳过，`false` = 强制直连。两轮出口实测（2026-10-20、2026-10-31）四个端点均可直连，硬性跳过只会让免 Key 托管抓取白白缺席
- **cleanfetch 远端抓取链改为托管 MCP 优先**：`fetch_mode` 非 off 时远端链顺序由「供应商 fetch API（TinyFish/Keenable）→ mcphub 托管 MCP」反转为「mcphub 托管 MCP → 供应商 fetch API → 本地 webfetch/Jina」。`tryRemote` 取第一个非空结果即返回，而供应商 fetch API 只做纯 HTTP 抓取：实测 TinyFish 对纯客户端渲染的 `open.spotify.com` 返回 56 字符应用外壳，排在前面等于把会渲染的托管 MCP 挡在门外（parallel / anysearch / exa 对同一 URL 分别返回 8906 / 29553 / 2085 字符渲染正文）。注意托管 MCP 的 `exa` / `anysearch` 与 apipool / hybrid 的同名供应商指向同一上游服务的不同入口（前者多走匿名档、按出口 IP 限流，后者用配置的 Key），额度口径独立但共用出口 IP

### 修复
- **上游响应头兜底超时不再先于调用方预算打断请求**：`pkg/proxy` 默认 transport 的 `ResponseHeaderTimeout` 由 15s 放宽到 60s。该值此前低于每个调用方自带的预算（`pkg/client` 默认 30s、`mcp_hub.fetch_timeout_sec` 默认 45s、`mcp_hub.timeout_sec` 默认 20s），托管 MCP 抓取是服务端渲染、偶发十几秒才出响应头，被误判为超时并触发该 server 60s 冷却，整条远端抓取链随即降级到本地 webfetch，表现为「可能需要 JavaScript 渲染」的空正文或 `extract_failed`；放宽后由各调用方自身的超时决定失败时机，兜底值只作上限

## v3.10.2 — 2026-10-25（国际化治理：日志 / MCP 元数据 / 控制中心 / 工具返回内容 zh-en 双档）

> 四面 i18n 一次交付：`d5f7780`（基础设施 + 日志层 + MCP 描述）、`7b1c246`（控制中心后端与前端）、`d51a0ea`（配置样例与文档同步）、`0268707`（tool 域）、`2f18a0d`（fetch 域）、`7e16572`（provider 域）、`1fac4e9`（search 域）。
>
> 本版曾于同日先行发布过「三面」版本；因 i18n 治理这一需求还包含工具返回内容一面，回收同版本号重发，本条为完整交付范围。

### 新增
- **国际化（i18n）治理：日志 / MCP 元数据 / 控制中心 / 工具返回内容四面 zh-en 双档**：新增主配置 `language: auto|zh|en`（零值 `auto` 按系统语言适配：Windows 取用户默认区域，类 Unix 取 `LC_ALL` / `LC_MESSAGES` / `LANG`，匹配不到中英时回落 `en`；环境变量 `WEBCRAWLER_LANGUAGE`）。文案数据住 `pkg/i18n/locales/<域>.<语言>.json`（`log` / `mcp` / `dashboard` / `web` + 工具返回内容的 `tool` / `fetch` / `provider` / `search`，共八域），key 为符号化稳定标识，占位符用命名模板 `{{.Name}}`，复数走 CLDR 规则；新增语言 = 新增一组同域文件并把标签加入 `pkg/i18n/language.go` 的 `supported`，改文案只动 JSON
- **三种生命周期各取所需**：日志、MCP 工具描述/参数 Schema 与工具返回内容取进程默认语言（MCP 描述在注册时固化，改语言需重启）；控制中心页面与 `/__admin/api/*` 响应按浏览器 `Accept-Language` 每请求协商，协商不出回退配置解析结果。控制台首帧即正确语言：服务端改写 `<html lang>` 并把当前语言的前端文案内联进页面，无切换闪烁
- **文案目录审计（防漏机制）**：`pkg/i18n/catalog_test.go` 强制每个域在 zh/en 下 key 集合一致、同一 key 的 `{{.占位符}}` 集合一致、代码引用的 key 与目录条目双向一致（无漏登记、无死条目）；`log.*T`、`i18n.T` / `i18n.TCtx`、`jsonschema` 标签与前端 `web.*` 引用四类落地形态都在扫描范围内，纯转发包装须显式登记理由

### 变更
- **日志 API 改为符号化 key**：`log.Info/Infof/Warnf/Errf/Error/Debug/Debugf` 统一为 `log.InfoT/WarnT/ErrorT/DebugT(key, "name", value, …)`，日志文案不再内联在调用点；未登记 key 原样输出 key 本身（便于定位），漏登记由目录审计拦截
- **MCP 工具参数说明改为目录 key**：`jsonschema` 标签从内联中文文案改为 `mcp.param.*` key，注册时按当前语言渲染输入 Schema；顺带修掉标签前缀 `description,` 被当作描述文本透出给客户端的既有缺陷
- **工具返回内容接入 i18n（第四面，390 条 key）**：MCP 工具**返回内容**里由本服务自产的提示、告警、错误与进度文案迁到符号化 key——工具层参数校验与降级说明、反爬拦截提示、MinerU 分批进度与页码说明、落盘/续读提示、SSRF 与 DNS rebinding 预检拒绝；抓取层（webfetch / Jina / MinerU 含错误码映射表 / Everything / sitefetch）的失败与回退说明；供应商层（tavily / exa / anysearch / baidu / baidu_ai / doubao / yuanbao / tinyfish / keenable / mcphub）的调用错误与配置校验；编排层（hybrid / adapter / apipool / engine）的失败清单、off-topic 守卫原因与限流冷却原因
- **工具返回内容的治理边界**：只治理**本服务自产**文案；**网页正文、API 供应商返回的结果文本、上游库自带的中文串不治理**。结果记录骨架（`pkg/search/core/format_md.go` 的 `## 结果` / `**标题**` / `**url**` / `**内容**` / 日期注记 / `usage_note` 固定行）由 `contract_test.go` 固化，保持原样；`BuildUserPrompt` 的 LLM 提示词、`enhance` 的停用词与意图关键词表、`telemetry` / `antirobot` 的判类关键词表同属算法输入，一律不动

### 修复
- **MCP 参数描述不再带 `description,` 前缀**：此前 `jsonschema:"description,…"` 会把 `description,` 一起当作描述文本发给客户端，工具列表里每条参数说明都带这个噪声前缀
- **翻译错误文案不再打断按关键词判类的逻辑**：`mcp/tool_search.go` 的 `isAntiBotFailure` 改为中英关键词并列（原先只认中文）；`pkg/search/core/diagnostics.go` 的 `ClassifyFailure` 与 `pkg/telemetry/errorkind.go` 的错误种类判定本就中英并列，核对后保持可用
- **稳定哨兵与文案分离**：`errResultUnavailable`、`errUnsafeRedirect`、`ErrPageLimit`、`ErrRemoteURLRejected`、`ErrUnavailable`、`ErrAuth` 保留 `errors.Is` 身份（改为 ASCII 标记 + 通用 wrapper），对外文案由调用点的 `i18n.T` 字面量 key 渲染，目录审计仍可静态校验

## v3.10.1 — 2026-10-25（供应商扩展、GitHub 引擎、search_history 与发布后审查修复）

> 调研吸收批次（路线图 N 系列）与发布后审查修复合并交付：`v3.10.0` 曾于 2026-10-24 短暂发布，因发布后审查发现 2 个 P1（`fetch_top_n` 未接 GitHub 站点特判、sitefetch 无配额冷却）与 7 个 P2 而全线回收（GitHub Release / tags / MCP Registry 均已下架），其全部内容与本批修复合并为 `v3.10.1` 一次发布。提交对照：`bb30253`（LLM deadline）、`a7045b3`（供应商扩展 + 远端抓取链）、`45104d7`（输出契约测试）、`7cf198e`（search_history）、`bf9053d`（dashboard 源面板与设置页）、`067fcf5`（TinyFish 官方额度直读）、`c2e5a20`（发布后审查修复）及后续 roadmap / 文档提交。

### 新增
- **GitHub 搜索引擎与 cleanfetch 站点特判**：REST API 引擎（零 Key 匿名档 search 10/min，配 PAT 提额 30/min，token 轮转去重 + 429/403 冷却，国内直连可达无需代理），`github.enabled` 默认关闭，参与 engine/hybrid/mcphub；API 失败（限流/403/零结果）自动回退 Bing `site:github.com` 检索；cleanfetch 对 `github.com/<owner>/<repo>` 优先走 API（元数据 + README raw），`blob` 页走 contents API 取源文件（`Accept: application/vnd.github.raw`，绕开国内不可达的 raw.githubusercontent CDN），失败回落常规 webfetch → Jina 链，与引擎共用 `github.api_key` / `token_list`（env `GITHUB_TOKEN`）
- **TinyFish / Keenable Search+Fetch 供应商**：双能力 API 供应商接入 apipool / hybrid 供应商池与源开关（`tinyfish.enabled` / `keenable.enabled`），fetch 能力接入 cleanfetch 远端抓取链（沿用 `mcp_hub.fetch_mode` 键治理整条远端抓取链，零破坏）。TinyFish 仅 Key 档（免费搜索 12000 次/天、fetch 1000 URL/天，00:00 UTC 重置，国内直连实测无需代理）；Keenable 无 Key 自动走 public 免 Key 端点（`X-Keenable-Title` 标识应用名，按出口 IP 限流），但**默认不自动参与 hybrid**（质量待观察）——需显式 `enabled: true` 或加入 `apipool.engines` opt-in
- **控制中心源面板与设置页同步**：源面板新增 TinyFish / Keenable 条目（Active 态、参与条件、别名归并）；设置页开放两个新开关并把 `apipool.engines` 白名单扩至新供应商；keenable 无 Key 时缺省开关按 false 处理，避免保存任意设置把 public 档静默写进配置
- **TinyFish 官方额度查询**：控制中心额度新增 TinyFish 官方 `/usage` 端点直读（api.search / api.fetch，X-API-Key，`total` 随 `start_after` 过滤返回），当日（00:00 UTC 起）搜索/抓取调用数无需翻页聚合；免费档上限按官方文档取值（搜索 12000/天、fetch 1000/天）；搜索主指标不受 fetch 查询失败影响，官方查询整体失败时回退本地用量
- **试验性 `search_history` 工具（默认关闭）**：smartsearch 成功后把 query + 结果摘要落本地 SQLite（FTS5），`search_history` MCP 工具支持全文检索「搜自己查过的东西」，数据不出网、保留期默认 30 天；`search_history.enabled` 零值 = 不建库、不注册工具。**试验性（idea）**：实用性尚未确认，体验确认有价值后再转正式工具

### 变更
- **LLM 调用有界 deadline**：新增 `llm.timeout_sec`（默认 60s），LLM 摘要不再无限等待慢上游；本端超时与调用方 ctx deadline 恒取更早者
- **MCP 输出契约测试**：`pkg/search/core/contract_test.go` 固化 MCP 工具输出契约（结果字段/格式），供应商扩展不得破坏既有输出结构
- **Reddit 接入评审后不做**：官方 2026-09-30 公告进入关停周期（新公共 API 申请 2026-10-31 截止、RSS 2026-11-13 停止支持、公共 Data API 2027-03 终止），OAuth script app 与 RSS 兜底两条候选通道均在死线上，收益期不足 5 个月，整线放弃；调研结论与重开条件留档 `docs/optimization-roadmap.md` N7

### 修复
- **smartsearch `fetch_top_n` 接入 GitHub 站点特判（P1）**：github.com 是 JS 渲染页，webfetch 抓不到正文，此前 `fetch_top_n` 对 GitHub 检索结果的正文补抓必然拿到空壳并误标"反爬拦截"。现与 cleanfetch 共用同一特判入口（REST API 优先、失败回落常规链、遥测同源），正文过统一大小截断
- **cleanfetch GitHub 特判增加配额冷却（P1）**：sitefetch 侧此前无限流无冷却，匿名 core 60/h（每个仓库页 2 次调用）耗尽后持续 403 空转；现 403/429 按 Retry-After / x-ratelimit-reset 进入冷却（封顶 10 分钟，与搜索引擎侧同口径），冷却中快速失败、立即回退 webfetch → Jina 链
- **GitHub blob 页路径编码**：owner / repo / 文件路径各段改 `PathEscape` 逐段编码（此前畸形段可产生非法请求路径）；`www.github.com` 前缀归一匹配特判，伪造后缀域（`github.com.evil.example`）不接管
- **畸形 `pushed_at` 不再 panic**：API 返回短于 10 字符的时间戳时裸切片越界会崩掉抓取链，现防御性截取、原样展示
- **GitHub 引擎超长查询引号感知截断**：截断到 5 子句时引号短语计为一个子句，不再切出不配对引号（GitHub search API 会以 422 拒绝整个查询）
- **`search_history` 缓存命中也写历史**：工具描述口径是「每次 smartsearch 成功后自动写入」，此前缓存命中路径漏写；现实时与命中路径一致（命中快照解析失败时跳过）
- **控制中心额度查询并行化**：Tavily 与 TinyFish 官方 `/usage` 端点改并行查询（各 12s 超时，串行最坏 24s 拖慢面板）
- **`search_history` 条目头部 query 截断**：超长 query（多为误粘贴）在展示层截断到 200 字符，库里仍存完整原文、FTS 检索不受影响
- **`search_history` FTS5 查询特殊字符兼容**：含引号/括号/星号/`AND`-`OR` 等操作符的检索词此前会触发 FTS5 语法错误，现按空白分词后引号包裹（隐式 AND），简单词组语义不变
- **`search_history` 库随服务优雅关闭**：此前关闭路径漏掉历史库（清理协程不停、WAL 不落盘），现与 cache/WebFetch 同一关闭序列
- **LLM 本端超时在调用方 deadline 更晚时生效**：`withDeadline` 此前在调用方带任意 deadline 时完全放弃本端超时，现修正为两者取更早者
- `search_history` 工具描述补「试验性」标注

## v3.9.1 — 2026-10-24（元宝搜索、抓取代理开关与快捷方式同步）

### 新增
- **腾讯云元宝搜索（`yuanbao`）**：新增 API KEY 方式接入（`POST https://api.wsa.cloud.tencent.com/SearchPro`），支持 `mode: yuanbao`、hybrid 并发与显式加入 `apipool.engines`；解析 `Response.Pages[]` 的标题/URL/摘要/发布日期/score，`time_range` 映射为 `dN`/`mN`/`yN`，支持 `site`/`industry`/`mode` 过滤、本地黑名单与 `sk_list` 多 Key 轮询
- **元宝月度调用硬上限**：`yuanbao.monthly_limit` 默认 2000（对齐每月免费额度），每次请求前本地计数并在达到上限后停止调用、回退其他来源；计数落盘 `data/yuanbao-quota.json`，重启后继续生效。`0` 显式关闭上限即接受后付费
- 控制中心加入元宝来源卡片与 `TENCENTCLOUD_WSA_APIKEY` 密钥状态；`apipool.weights.yuanbao` 默认 0，后付费源不参与加权起始
- **原生抓取独立代理开关**：`cleanfetch.auto_proxy`（默认 true）控制 cleanfetch/PDF 是否自动跟随全局代理，WebUI 增加“抓取自动走代理”开关；关闭后强制直连，不再受系统代理影响，与 API 供应商的 `proxy.api_providers` 解耦

### 修复
- **桌面快捷方式不随配置与程序路径更新**：`start` / `open` / `install` 统一以 `dashboard.enabled`、`dashboard.shortcut`、`brand.theme`/`brand.icon` 和当前 exe 路径为期望状态，逐个读取 `.lnk` 校验目标、参数、工作目录、图标路径与图标索引，缺失、坏链、手工改坏、exe 重命名/换目录时重写并输出 `created` / `updated` / `removed` / `unchanged`；`shortcut: off` 或控制台关闭时删除桌面与开始菜单的已知快捷方式（此前只跳过创建）；图标文件名带内容哈希（`websearch-<theme|custom>-<hash8>.ico`），主题或图标内容变化后能刷新 Windows 图标缓存

## v3.9.0 — 2026-10-22（零 Key MCP 级联与观测护栏）

> 本版包含路线图首批八项落地（`b780769`）、`feat/parallel-mcp` 分支合入的零 Key 托管 MCP 级联模式，以及吸收 [@MattLYT](https://github.com/MattLYT) 的 [PR #26](https://github.com/daidaiJ/websearch-mcpserver/pull/26)（Wikipedia 检索操作符剥离，merge `0d94295`）。

### 新增
- **零 Key 托管 MCP 级联模式 `mcphub`**：内置 Parallel / AnySearch / Exa / Firecrawl 四个 preset（请求参数与响应解析随 preset 固定），按 `priority` / `round-robin` 轮转，失败冷却后级联切换；每个上游可选 `api_key`/`sk_list`，`exa`/`firecrawl` 默认按代理可用性自动启用/跳过；`rotation_engines` 可把本地引擎加入主轮转分摊限流，`fallback_engines` 默认 `bing → so360`，全部失败仍由 smartsearch 回退 Bing。cleanfetch 另有 `fetch_mode: off/fallback/prefer` 可选复用同一批 MCP 抓取，PDF、SSRF/HEAD 预检与本地 webfetch/Jina 降级保持不变
- **`GET /metrics` 观测端点**：Prometheus/OpenMetrics 文本格式的只读聚合（今日工具/供应商请求数、成功失败、缓存命中、延迟分桶），零新依赖手写渲染，数据来自脱敏遥测库、不含 URL/原文/密钥；需 `dashboard.enabled: true`，未启用返回 503
- **off-topic 守卫校准回放**：`shadow` 判定落 `guard` 遥测事件（模式、参照回声率、各引擎桶回声率/条数），新增 `go run ./tools/guardreplay -db <dashboard.db>`，按 0.15/0.25/0.35/0.5 等候选阈值输出「若 enforce 会丢弃哪些桶、影响多少查询」与样例，`-json` 供机器消费

### 变更
- **测试场景分类补上游限流**：`internal/testenv` 把 429 / rate limit 归为场景类失败，DDG 限流测试与 CleanFetch 网络用例改走 `HandleSearchError`——环境限流或站点不可达时跳过，不再误报为回归

### 修复
- **mcphub 未启用降级引擎 panic**：`fallback_engines` 默认含 `so360`，而 `so360.enabled` 默认关闭；装配时跳过未启用/不可用的本地引擎，搜索不再因空适配器 panic
- **mcphub 单个 Key 鉴权失败连坐整个 server**：配置 `sk_list` 时，401/403/unauthorized/forbidden/invalid api key 只标记该 Key 无效（30 分钟）并换下一把，Key 池耗尽后才冷却；连接/超时错误直接冷却该 server 并级联，保留其余 Key
- **mcphub 搜索与 cleanfetch 各建一套 Hub**：`mode=mcphub` 且 `fetch_mode` 非 off 时，cleanfetch 复用搜索 Hub，冷却表与 Key 池共用；搜索/抓取仍分槽冷却
- **并发请求的失败诊断互相串扰**：编排层诊断改为随返回值传递（`core.DiagnosticsSearcher`），`SearchRaw` 旧签名保留单槽兜底；两请求并发时，失败请求只拿到自己的失败清单，成功请求不再被另一请求的引擎失败污染
- **跨引擎 URL 去重漏合**：新增 `core.NormalizeURL`（scheme/host 小写、去 fragment、剥离 `utm_*`/`fbclid`/`gclid`/`ref`/`spm`、查询参数排序、非根路径去尾斜杠），单引擎内与跨引擎两处去重键及 `antirobot.DeduplicateResults` 共用；同一页面的 scheme/尾斜杠/追踪参数变体不再各占一个 `global_max_size` 名额（展示 URL 保持原样）
- **SQLite 缓存读被写阻塞**：缓存库启用 WAL + `busy_timeout` + `synchronous=NORMAL`（DSN 按连接生效），连接池由 1 放宽到 4——读与读不再互斥，写冲突由 SQLite 锁排队；此前注释声明 WAL 但实际从未执行 PRAGMA
- **日志 caller 指向 zerolog 内部**：`pkg/log` 的 `CallerWithSkipFrameCount` 由 1 改为 3（zerolog caller hook 自带 2 层内部帧 + 包级 helper 1 层），caller 字段恢复指向真实调用点，不再出现 `github.com/rs/zerolog@…/event.go:131`
- **Wikipedia 引擎对带操作符的查询恒零命中**：MediaWiki `list=search` 不支持 `site:` / `lang:` / `after:` / `before:`，而上游检索语法会把它们拼进 query，MediaWiki 当成普通词面处理，整条查询返回 0 条。引擎现在检索前先剥离这些操作符（清洗后为空则回退原查询），`site:go.dev/ref/spec Go language specification interface types` 由 0 条恢复为正常命中。新增 `sanitizeWikiQuery` 及单测。（[PR #26](https://github.com/daidaiJ/websearch-mcpserver/pull/26)，[@MattLYT](https://github.com/MattLYT)）

### CI
- **SSRF 预检模糊测试进 CI**：`mcp/security_fuzz_test.go` 覆盖 `validateURLSecurity` / `isPublicIP` / `isPrivateHostFast`（种子含十进制/十六进制/八进制回环、IPv4-mapped IPv6、云元数据地址、非 http(s) 协议），`test` job 跑 10s 短窗口
- **PR CI 增加竞态检测与静态检查**：`test` job 追加 `go test -race -short ./...`（hybrid/apipool/进度聚合是多 goroutine 热区，竞态在普通测试下不可见）；新增 golangci-lint job（v2.12.2，`.golangci.yml`，`--new-from-rev` 只拦新增代码，PR 对比 base、push 对比上一提交），历史存量问题分批还
- **发布流程去重与模块共享缓存**（[PR #22](https://github.com/daidaiJ/websearch-mcpserver/pull/22)，[@MattLYT](https://github.com/MattLYT)）：新增 `go-module-cache.yml` 在默认分支作用域维护纯模块缓存（push 触碰 go.mod/go.sum 时重建，周一/周四定时保温防 7 天闲置回收，支持手动触发）；release 四平台构建改 restore-only 还原模块（setup-go 关闭混合缓存，不再为每个标签保存只有同一标签可用的缓存）；`mcpb-tool-cli` 从 `@latest` 两次安装改为固定 commit `3cdeb94c` 单次安装（MCP Registry 发布链路供应链加固，版本可复现）；docker.yml 触发层排除 `-registry`/`-preview` 标签（job 级保护保留）。缓存未命中回退普通模块下载，发布矩阵（Release 四平台 / GHCR 两平台 / mcpb 跟 Release）不变
- **release.yml 写权限收窄**（吸收后适配）：工作流级 `contents: write` 改为 `contents: read`，写权限下放至 release 与 publish-registry 两个 job，build job 仅保留读取

## v3.8.1 — 2026-10-15（正文交付与来源状态修复）

> 分支 `feat/absorb-pr20`：吸收 [@MattLYT](https://github.com/MattLYT)（Matt.Li）的 [PR #20](https://github.com/daidaiJ/websearch-mcpserver/pull/20)，v3.8.0 的后续修复。原提交保留原作者署名（merge `1b12267`）；吸收后追加加固提交（竞态消除、进度通知攒批与读取热点优化）。

> 致谢：本版修复来自 [@MattLYT](https://github.com/MattLYT) 的 PR #20（结构化正文交付状态、摘要缓冲消费、供应商名规范化、缓存键升级、第三方署名勘正）；其提交保留原作者署名进入本版。

### 新增
- **`llm.summary_progress_interval`**：摘要流式进度推送最小间隔（秒），默认 1；未配置或非正值回退 1s，零值即安全默认

### 变更
- **摘要进度通知攒批**（吸收后加固）：progressBatcher 按间隔攒批推送 MCP 进度通知，消除每 token 一次的通知热点（实测 ~270-450µs/次，快速供应商下成为瓶颈）
- **telemetry WAL synchronous=NORMAL**（吸收后加固）：免去逐 commit fsync（单事件 8.2ms→1.1ms）；遥测为可丢失观测数据，崩溃最多丢最近未 checkpoint 的事务
- **cleanfetch 续读偏移缓存**（吸收后加固）：分页读取缓存字符/字节偏移，顺序续读 Seek 直达，消除 O(n²/limit) 逐 rune 扫描（128k 字符完整读回 205ms→112ms）

### 修复
- **正文交付状态结构化**（PR #20，@MattLYT）：`SearchResult` 新增 `content_saved` 标记，替代正文 `**文件路径**:` 文案识别——普通文档恰好含该文案不再被误判为临时文件（不再错误跳过缓存、不再附加为落盘提示）；`fetch_top_n` 的落盘状态随结构化标记传递，`ContentSaved` 为唯一判据
- **摘要空结果/丢尾段**（PR #20，@MattLYT；吸收后加固从源头消除）：LLM `ChatStream` 生产端定序「先关 token 通道后发完成信号」，token 与完成信号严格有序，消费端排干缓冲后阻塞读取最终结果——修复前固定夹具重复 20 次出现 14 次空摘要
- **网页缓存键升级 `web:v3:`**（PR #20，@MattLYT）：旧 `web:v2` 记录（可能含无结构化状态的文件提示）不再复用，按原 TTL 清理；升级后首次查询为冷缓存，时间窗口与配置代次隔离、学术缓存均不变，无数据库迁移
- **供应商名规范化**（PR #20，@MattLYT）：`apipool.engines` 值的大小写/首尾空白在 `GetEngines` 统一归一并返回副本，不改写配置原值与顺序——修复「可路由但控制中心显示未激活」的不一致
- **第三方署名勘正**（PR #20，@MattLYT）：PDF 提取为 go-webfetch 委托（Apache-2.0），`THIRD_PARTY_NOTICES.md` 相应修正

## v3.8.0 — 2026-10-14（检索可靠性与来源控制）

> 分支 `feat/absorb-pr18`：吸收 [@MattLYT](https://github.com/MattLYT)（Matt.Li）的 [PR #18](https://github.com/daidaiJ/websearch-mcpserver/pull/18)。六个功能提交保留原作者署名；其后适配提交对齐控制中心前端与 PDF pending 语义。写操作默认仅 loopback，用户可自行配置 `write_allowed_networks`。

> 致谢：本版核心改动来自 [@MattLYT](https://github.com/MattLYT) 的 PR #18（检索失败透出、来源开关、调用归属、通用 Skill、时间窗口隔离、长结果 `result_ref`）；其提交保留原作者署名进入本版。

### 新增
- **来源开关与设置草稿保存**（PR #18，@MattLYT）：网页/API/学术来源可分组开关，草稿→差异预览→修订冲突检查后写入并重启；配置代次隔离缓存
- **调用归属与统一调用记录**（PR #18，@MattLYT）：SDK 客户端身份 + 可选 `project` 统计标签；调用记录可展开来源尝试、CSV 导出
- **通用检索 Skill**（PR #18，@MattLYT）：`skills/websearch-mcp` 指导原文核验、PDF 路径边界与有界续查
- **长结果 `result_ref` 分页读取**（PR #18，@MattLYT）：超限正文复用 `cleanfetch(result_ref, offset, limit)` 分段读取，不新增第六个工具

### 变更
- **独立写白名单 `write_allowed_networks`**（PR #18，@MattLYT）：写操作默认仅 loopback；用户可在 `dashboard.yaml` 自行放行任意 CIDR/IP，仍须管理员口令，不信任转发头，读白名单不授予写权限
- **控制中心开关改原生 CSS 变量**（吸收适配）：去掉 Bootstrap form-switch 子集，开关跟随主题 `accent`
- **MinerU pending 以工具错误交付**（吸收适配）：尚无正文时 `IsError=true` 并保留 `task_ref`，遥测不计为成功

### 修复
- **检索失败透出与 PDF 正文质量**（PR #18，@MattLYT）：引擎全失败不再伪装空成功；OpenAlex 可选 Bearer；Everything 带空格目录引用；PDF 代理钉扎公网目标
- **时间窗口与缓存隔离**（PR #18，@MattLYT）：`time_range` 省略默认 3 月、显式 `0` 不筛选；缓存键 `web:v2` 按月份隔离，供应商不再改共享默认

## v3.7.0 — 2026-10-10（本地文件检索）

> 分支 `feat/file-search-everything`：新增第五个工具 `file_search`（Everything 索引的本地文件名/路径检索），配套 `skills/everything-http-server` 启用与加固指导。工具走探测门控（无 `enabled` 开关），检索侧带目录白名单、词汇对齐二次过滤、单页条数硬上限与翻页四道上下文闸门。

### 新增
- **`file_search` 本地文件快速检索工具**：基于 Everything (voidtools) HTTP Server 索引的本地文件名/路径检索（毫秒级、只读），Windows 专属——任何 Linux 发行版不建议启用，除非 WSL 下显式配置 `everything.url` 指向 Windows 宿主。**无 enabled 开关**：首个 MCP 客户端接入时探测 `everything.url`（延迟探测，避免 websearch 与 Everything 双自启动的时序竞争导致工具缺失），连通且鉴权通过才注册工具，探测不过不暴露、不影响其它功能
- **克制约束与二次过滤**（agent cost 优化）：`everything.roots` 目录白名单强制限定检索范围（不传 folder 也不给全盘口子，支持 Git Bash 路径风格）；候选超采（单页条数的 3 倍，硬上限 600）后本地按文件名/路径词汇对齐重排（复用 smartsearch 评分管线），噪声目录（node_modules/.git/target 等）降权、`everything.min_alignment` 阈值丢弃弱匹配；每条结果一行紧凑输出
- **单页条数硬上限与翻页**【成本】：单页返回条数默认 **10**（`everything.max_results` 改默认值），硬上限 **20**——agent 传的 `max_results` 与配置值超过 20 都收敛到 20，并在响应内显式说明（不静默）；新增 `page` 参数（默认 1，上限 100）。翻页按页码加深候选超采（`page × 单页条数 × 3`，硬上限 600）后，在二次过滤后的结果集上连续切片，页与页之间不重复、不跳条；候选池触顶时响应明说「无法再深翻」并提示收窄 query。尾部提示按翻页 / 过滤 / 触顶三类去向给出，命中过多先收窄 query 而不是调大条数
- **参数灵活分层**：Everything 原生过滤透传（`match_case`/`whole_word`/`match_regex`/`match_diacritics`）、`sort`/`descending`/`max_results`/`page`、`exclude` NOT 排除项、`min_alignment` 调用级覆盖（配置作默认）、`time_format`（`datetime`/`iso`/`filetime`）
- **`skills/everything-http-server`**：分版本启用指导（1.4 内建 vs 1.5a 插件）、ini 运行中覆盖陷阱、curl 验证、加固清单（loopback / Basic 鉴权 / 禁下载 / 白名单）与故障速查

## v3.6.2 — 2026-10-06（搜索服务升级）

> 分支 `feat/search-upgrade`：对标 free-search-mcp / agent-search-mcp 设计评估的五期落地——一期失败透出统一契约与评分口径修正（P0-1 + P1-6/7/8）；二期结果来源注记、熔断落盘与 Resource 化（P1-4/P1-5/P1-10）；三期零 Key 来源扩充、响应超限落盘与守卫三态处置（P0-2）；五期全量文档同步与工具描述路由边界。四期（证据预算）与 P0-3 插件市场分发经评估取消。

### 新增
- **失败透出统一契约【稳定】**（一期 P0-1）：通用 smartsearch 部分引擎失败不再静默——响应末尾附结构化失败清单（引擎名 / 失败类型 timeout·rate_limit·challenge·off_topic / 短原因），与学术搜索逐引擎透传口径统一；限流冷却中的引擎带剩余冷却时间透出（gated/benched）；全部失败时错误信息带逐引擎分类摘要，主引擎失败 + Bing 回退也失败时两条原因都可见；空结果必须可解释
- **过滤诊断 filter_diagnostics【稳定】**（一期）：过滤后结果稀疏（≤3 条）时透出各过滤器丢弃数（去重 / min_score / engine_max_size / global_max_size / 评分管线）与放宽提示，agent 可据此决定是否放宽阈值重搜；失败清单不写入缓存、不受后续证据预算裁剪
- **off-topic 整桶守卫【稳定】**（一期 P1-7）：hybrid 合并层新增诱饵页防线——某引擎整桶几乎不 echo 查询其余词、且另一引擎证明这些词会被正常 echo 时整桶丢弃，以 off_topic 类型进失败清单（Bing 式"HTTP 200 诱饵页"不再整桶混入 RRF）；无参照或短查询时保守放行
- **缓存 TTL 按 freshness 分桶【稳定】**（一期 P1-8）：学术搜索 day → 1h、week → 6h、month → 24h；smartsearch 时间窗 ≤1 个月 → 24h、其余默认 6h；顺带修复 Lookup 从不查过期的遗留问题（原 6h 仅靠后台清理按 last_hit_at 淘汰，持续被命中的陈旧记录永不过期），过期记录惰性删除，旧库自动迁移（ttl_seconds 列）无感升级
- **结果来源注记【稳定/体验】**（二期 P1-4）：每条结果带 `date_source` 三态——`structured`（引擎 API/结构化字段，可直接采信）/ `snippet`（摘要文本解析，弱）/ `undated`（无日期）；响应头带 `retrieved_at`（缓存命中为原检索时间）与 `cache_age_seconds`（仅缓存命中），并附固定 `usage_note`（"snippet 日期仅用于定位来源，日期、金额、版本等细节必须读原页核实"）；跨引擎同 URL 去重时弱日期可被强日期覆盖（`core.PreferDate`），旧缓存行缺注记时按弱口径 `snippet` 兜底，网页引擎结果渲染新增带注记的日期行
- **引擎冷却状态落盘【稳定】**（二期 P1-5）：`pkg/antirobot` 新增冷却统一注册表，DDG / arXiv 的限流冷却随进随落盘（与缓存库同目录的 `engine_health.json`，temp+rename 写入）——单二进制频繁冷启动不再反复撞死引擎：新进程构造引擎时收养未过期冷却继续避让；已过期条目保留 24h 记忆窗，连续限流的翻倍档位跨进程续接；一次成功即全部清除；文件为 advisory 语义（损坏/缺失只损失一次试探）
- **MCP Resource 观测【体验/成本】**（二期 P1-10）：新增 `search://capabilities`（能力矩阵：已注册工具、网页引擎、API 供应商仅 Key 数量、功能开关）与 `search://health`（引擎冷却/熔断状态、进程运行时长）两个只读 Resource——不占工具槽位、不增加工具选择时的 schema token；内容结构上不含任何密钥（密钥值永不回显）；默认启用，新增 `mcp_resources` 配置项可关闭（省略 = 启用）
- **零 Key 来源扩充（P0-2）【体验/能力】**（三期）：四个候选逐个出口实测后注册——
  - **360 搜索（so360）**：中文第二索引，国内直连可用无需代理（`so360.enabled`，默认关闭）；解析 `li.res-list` + `data-mdurl` 真实 URL，过滤 g-mohe 特型卡，验证码页按反爬拦截报错
  - **AnySearch 匿名档**：`mode=anysearch` 无 Key 时自动走匿名档（省略鉴权头，上游按出口 IP 限流），apipool / hybrid 编排无 Key 也纳入；本端保守钳制 1/s·20/min，失败不冷却 Key 而是由编排层切换来源
  - **Wikipedia 引擎**：MediaWiki API 参考型来源（`wikipedia.enabled`，需代理）；`wikipedia.lang` 选语言版本（默认 zh）
  - **Google News RSS 引擎**：独立新闻索引带结构化发布日期（`google_news.enabled`，需代理）；`news.google.com` 跳转链接自动经 batchexecute RPC 回源发布方 URL（对齐上游 gnews.py 契约，实测可回源），`google_news.edition` 选新闻版本；freshness 映射 `when:` 操作符
  - 每个来源均带真网集成测试（`WS_TEST_NETWORK` 门控）；Wikipedia / Google News 与 DDG 同策略：无可用代理解析时跳过注册
- **搜索响应超限落盘【成本/稳定】**（三期）：新增 `smartsearch.inline_max_chars`（默认 32768，负数 = 禁用），渲染结果超限时**整体落盘临时文件**（零丢失，不截断）——完整结果写入 `cleanfetch.file_output_dir` 约定目录（默认 exe 同目录 `fetchdata/`）的 `search-*.md`，惰性清理超 7 天旧文件；响应内保留溯源头、统计（条数/字符数）、文件路径、读取提示与失败清单（失败清单永不因落盘裁剪）；实时搜索与缓存 query_only 命中路径共用。动机：堵 Tavily `raw_content` 默认开启的响应体积失控口（对齐 Exa `text_max_characters` 的先例，处置口径 = 落盘而非截断）

### 变更
- **off-topic 整桶守卫改为三态配置【稳定】**（三期）：新增 `smartsearch.off_topic_guard`——`shadow`（默认，照常计算回声率，疑似诱饵整桶只记失败清单与日志、**不丢弃结果**）/ `enforce`（一期行为：整桶丢弃并在失败清单透出，须显式开启）/ `off`（完全关闭）。回查结论：守卫三阈值（回声率 0.25 / 参照 0.75 / 最小桶 3）未实测校准即生效且无开关，误杀代价大于漏放——默认改为 shadow 消除误杀风险，shadow 记录为后续阈值校准积累真实证据

### 修复
- **共识计票口径修正【稳定】**（一期 P1-6）：Wigolo 共识 Boost 改按引擎家族（family）计票——百度网页引擎与百度千帆 API（baidu_api/baidu_ai/baidu_web）同上游命中同一 URL 不再双计共识；映射表留扩展位
- **学术结果日期来源注记**（三期）：`academicsearch` 的 `FormatPaperMD` 发表日期改用 `FormatDateSource` 渲染（与网页结果同口径带 `structured`/`snippet（弱）` 注记），Google Scholar 等 snippet 日期不再与结构化日期同样裸露呈现
- **MCP 握手版本对齐**（三期）：initialize 握手的 `implementation.version` 改用注入的二进制版本（原硬编码 `1.0.0`），与 `search://capabilities` 的版本同源

### 文档（五期）
- docs/search（中英）新增「响应行为与可靠性」：失败清单 / filter_diagnostics / off_topic_guard 三态 / date_source 注记与响应头 / 超限落盘 / freshness 缓存 TTL / 熔断落盘 / Resource 汇总；引擎对照表补 `so360` / `wikipedia` / `google_news`
- docs/api（中英）MCP 端点补响应行为契约摘要；README（中英）核心特性表补「响应透明」行
- 四个 MCP 工具描述补「适用边界」路由提示（smartsearch 与 academicsearch 分工、cleanfetch / pdf_parser 职责边界）

## v3.6.1 — 2026-10-01

> 致谢：本版核心改动来自 [@MattLYT](https://github.com/MattLYT)（Matt.Li）的 PR #17（MinerU 超页 PDF 本地裁切 + 图片资源包），其提交保留原作者署名进入本版（`06e28e4`）；后续提交为基于其实现的扩展（可配置化 / 分批 / 预算 / 进度推送）。

### 修复与增强
- **MinerU 超页 PDF 与图片资源包**（PR #17，@MattLYT）：远程精准 API 优先透传 `page_ranges`（不再全文返回）；原 PDF 超页或 MinerU 拒绝源 URL 时，本地下载原件用 qpdf 裁切所选页后走签名上传，返回完整 ZIP 地址（含 images/ 图片资源）；扫描件 OCR 回退同样支持选页裁切；新增回归测试与文档

### 新增
- **`pdf_parser.mineru_page_limit`**（默认 600，对齐 MinerU 官方 2026-10 限制 200MB/600 页）：精准 API 单任务页数上限，替代硬编码 200；请求页码超出时触发本地裁切回退
- **`pdf_parser.mineru_page_batch_size`**（10–200，0=不分批默认）：超出单任务上限的页码自动分批、串行提交，批内标注原页码；保护 2000 页/天优先级额度
- **`pdf_parser.mineru_page_budget`**（0=等于单任务上限）：单次调用 MinerU 页数预算，耗尽返回已解析部分并在 Preamble 提示续读页码
- **分批进度实时推送**：下载原件与每批开始/完成经 MCP progress notification 推送（Streamable HTTP 下走 SSE），agent 无需整批盲等

## v3.6.0 — 2026-09-23

> 致谢：本版核心能力（被动遥测层 + 本机控制中心）来自 [@MattLYT](https://github.com/MattLYT)（Matt.Li）的 PR #15，其功能提交保留原作者署名进入本版（`535b03a` / `62f6be4` / `beb0f9a`）；其余提交为基于其实现的适配与扩展（署名 pandazhangs）。

### 新增
- **本机控制中心（可选）**：`/dashboard/` 只读控制台（总览 / 搜索源 / 事件 / 调用记录 / 设置）+ 被动遥测（`pkg/telemetry`，SQLite 存脱敏元数据，查询只落哈希/主题/语言/关键词）；吸收自 PR #15（Matt.Li），含失败分类、置信度健康、熔断展示、request id 调用链与 Prometheus 文本指标
- **额度管理**：本地真实调用计数 + 默认上限（`dashboard.quotas.limits`，未配置 1000 次/周期）、自动周期重置（monthly/weekly/daily/none）、管理员手动重置与用量修正（真实记录不动）；Tavily 官方用量可用时优先。**注意：上限仅用于展示与剩余量计算，到达上限不会阻断调用——超限熔断为计划中能力（TODO）**
- **品牌与主题可定制**：`dashboard.brand`（title / logo / theme / accent），内置绿色办公、蓝白科技、黑白灰度·立体三主题 + 自定义主色；桌面快捷方式图标跟随主题，启动时轻量检查、变化即重建
- **桌面快捷方式 lazy 启动**：新增 `open` 子命令（先拉起服务再打开控制台），`install` 创建带自绘 W+放大镜图标的桌面快捷方式（去重、随 brand.theme 换图标、支持 brand.icon 自定义）；自启动（autostart.vbs）保留为可选常驻方案
- **全新部署默认启用控制台**：首次 `start`/`install` 自动生成默认启用的 `dashboard.yaml`（随机本机管理员口令）；改 `enabled: false` 或删文件即关闭，运行时零遥测开销
- **客户端用量归组**：总览页新增「客户端用量」面板（initialize clientInfo 权威识别 + UA 兜底，按最近 7 天工具层调用归组，内嵌 tab 切换总分/按客户端）；无数据时自动隐藏
- **前端布局现代化（重排）**：事件流拆独立「事件」页（修复表头 8 列与数据 9 格的错位遗留问题）；总览 3 KPI + 3 面板严格对齐（去掉冗余「今日调用总数」卡）；设置页 2×2 对齐网格（高级操作并入「外观与维护」）；宽表格粘性横向滚动条常驻可视区底部；侧边栏关于块吸底；内嵌资源 no-cache 防升级后旧缓存
- **搜索源分层排序**：总览与搜索源页的来源清单按「已启用 → 已配置未启用 → 未配置」排序（Web 表与学术表一致），同层内保持固定目录顺序
- **启动时自动同步官方额度**：服务启动即后台预热 Tavily 官方用量（只读、不产生计费调用），控制台首次打开即有数据；查询失败静默、访问面板时按需重试
- **额度上限按 Key 数自动换算**：`quotas.limits` 语义改为**单 Key** 每周期上限，展示上限 = 单 Key 上限 × 已配置 Key 数，与 apipool 按可用 Key 数累加的实际消耗容量对齐，用户无需手工换算
- **API 供应商默认直连（代理加固）**：上游 API 请求（千帆/Tavily/Exa/AnySearch/豆包/LLM/额度查询）显式置空 transport 代理，不再被 HTTP(S)_PROXY 等环境变量静默劫持；`proxy.api_providers: true` 可显式启用走代理；文档补充 AnySearch 等小众供应商 DNS 解析异常的说明
- **供应商额度接口调研结论（2026-09）**：Exa / AnySearch / 博查（豆包搜索）/ 百度千帆均无「用搜索 Key 直查额度」的官方端点，不做自动查询——额度上限由用户在 `dashboard.quotas.limits` 自设，配本地真实调用计数对照展示（结论已写入 docs/dashboard.md）
- **快捷方式落位可配置**：`dashboard.shortcut = desktop（默认）/ start（开始菜单，开始屏幕可搜索）/ both / off`；换值自动清理旧位置，uninstall 始终全清
- **侧边栏「关于」块**：项目自我介绍 + GitHub 链接，吸底显示于「仅限本机」上方，`dashboard.brand.footer: false` 可整块隐藏（默认启用）

### 安全
- **写操作闸门**：设置/密钥/重启/清缓存/额度管理仅限本机 loopback + `dashboard.admin_password`（或 SHA-256），口令只能配在 `dashboard.yaml`、WebUI 无法读取或修改；未配置口令 = 写端点全部禁用
- **可选管理员用户名**：`dashboard.admin_username` 配置后写请求还需携带匹配的 `X-Admin-User` 头（常量时间比较）；不配置 = 只验证口令（与上游行为一致），用户名同样只住 dashboard.yaml
- **访问白名单**：`dashboard.allowed_networks`（CIDR/裸 IP）显式放行只读网段，非法条目整体回退仅本机（fail-closed）；移除 PR 中基于 Host 头的 loopback 放宽（可伪造），`/docker` 场景改由白名单显式声明
- **独立配置文件**：控制中心专属配置住 `dashboard.yaml`（覆盖主配置 `dashboard:` 块），主 config.yaml 零改动升级、删文件即回退；损坏时警告并忽略，不拖垮主服务

### 优化
- 密钥设置弹窗内置各供应商官方「获取 Key」直达链接；控制台页面样式统一、零第三方依赖经 go:embed 内嵌
- release 工作流支持 `-preview` 后缀 tag：自动标记 Pre-release 并跳过 GHCR 镜像
- **Docker 文档补齐控制中心**：端口无需新增（控制台与 MCP/SearXNG 共用 8338），补 `dashboard.yaml` 与 `data/` 卷映射及不挂载的后果，并写明桥接网络下控制台只读（写操作要求 loopback，Linux 可用 `network_mode: host`）
## v3.5.1 — 2026-09-14

### 修复
- **CLI 帮助不再依赖配置文件**：`websearch-mcpserver -h` / `--help` / `help` 在无配置文件时即可查看完整用法（此前 `help` 在配置加载失败后直接报错退出，必须 `-c` 指向有效配置才能用；`-h` 则只打印 flag 包默认参数列表）
- **`-c` 支持放在子命令之后**：Go flag 遇到首个非 flag 参数即停止，此前 `start -c /path/config.yaml` 中的 `-c` 被静默忽略；现在子命令后的 flag 会二次解析，`-c`/`--config` 置于命令前或命令后均生效（`websearch-mcp-cli` 的 `init -c` 同步修复）
- **usage 示例对齐实际行为**：两个二进制的 help 补齐 `-c, --config` 默认查找顺序（`./config.yaml` / `$WEBSEARCH_CONFIG`）与命令示例

## v3.5.0 — 2026-09-13

### 新增
- **`fetch_top_n` 三分语义 + 双路径取正文**：不传 = 与旧版完全一致（只返回引擎/供应商自带内容，服务端 `smartsearch.fetch_top_n` 可改默认，默认 0）；传 0 = 只要标题摘要和 URL；传 1-5 = 为前 N 条获取页面原文——**支持原文传参的 API 引擎走快速路径**（Tavily `include_raw_content`、Exa `contents.text`（`exa.text_max_characters` 默认 3000）、豆包 Custom `need_content`，均默认开启、可显式关闭），**其余引擎内部抓取页面**（webfetch 惰性初始化，无需 cleanfetch 开启）；已有足量正文（≥1000 字符）的条目自动跳过内嵌抓取
- **抓取失败显式告知**：内嵌抓取被反爬防护（JS 挑战/WAF/验证码）拦截或失败时，在该条结果上标注原因与建议（换来源 / cleanfetch 重试），不再静默吞掉
- 工具参数 `fetch_top_n` 改为可区分「未传」与「显式传 0」，schema 写明语义；两个 smartsearch 参数定义改用匿名嵌入结构体共用字段，schema 单处维护

- **`fetch_top_n` 大正文落盘不再误判失败**：正文超过 `max_inline_lines` 时 webfetch 落盘返回 `saved_to_file`（`Markdown` 为空），此前被当成"抓取结果为空"标注失败；现在把文件路径与读取提示写回该条结果（与 cleanfetch 大文本输出格式一致）
- **cleanfetch 落盘文件 TTL 从未生效**：上游 `CleanFiles()` 从未被调用，输出目录无限堆积临时文件；新增空闲期清理协程（无进行中抓取且距上次活动 ≥1 分钟时执行，1 分钟检查一次，随引擎关闭停止）；只删除文件名匹配本程序保存模式（日期_时间_slug_6位hash.md）且超过 TTL 的文件，目录里的其它用户文件一律不动
### 修复
- **`smartsearch` 的 `fetch_top_n` 默认部署上真正生效**：webfetch 不再要求 `cleanfetch.enabled` / `pdf_parser.enabled` 显式开启，`fetch_top_n>0` 时按当前配置惰性初始化；抓取路径与 cleanfetch 对齐（SSRF 预检 + HEAD 体积预检），并新增单条正文字节上限（`cleanfetch.max_fetch_size_mb`，默认 10MB）；单条失败打 warning 日志并保留 snippet，不再静默吞掉
- **`pdf_parser` 的 `pages` 区间先限宽再分配**：单个区间宽度超过 1000 页（如 `pages="1-2147483647"`）立即报参数错误，不再先展开切片导致内存暴涨
- **HEAD 预检重定向逐跳安全复查**：HEAD 跟随重定向（最多 5 跳）时对每一跳目标复跑私网/云 metadata 校验；公网 URL 302 到 `169.254.169.254` 等内网地址会被拒绝，不再被当成未鉴权探针

- **缓存默认关闭（v3.5.0 起）**：`cache.enabled` 不设置时不再按 `storage_path` 判断；显式 `enabled: true` 启用，`storage_path` 未配置时默认 exe 同目录 `cache/websearch-cache.db`
- **cleanfetch 落盘目录默认 exe 同目录 `fetchdata/`**：不再用系统临时目录 `webfetch/`
- **配置示例 / 配置说明 / 模式表补齐 API Key 获取地址**：Tavily / Exa / AnySearch / 豆包（`config.example.yaml`、`docs/configuration`、`docs/search`、README，中英双语）
### 变更
- **`pdf_parser` 省略 `pages` 的行为自 v3.4.0 起为「前 `max_pages`（默认 20）页 + 截断提示」**，不再解析全文；文档已对齐，长文档请显式传 `pages`
- **`academicsearch` 工具描述与 `docs/search` 补充 DOI / arXiv id 短路查询用法**（query 直接传 id 时忽略 `engines`/`time_range`/`page`，`pdf_url` 可交给 `pdf_parser`）；配置文档补充 `academic.unpaywall_email`（环境变量 `UNPAYWALL_EMAIL`，空=跳过 Unpaywall OA 补链且不报错）

## v3.4.0 — 2026-09-11

### 新增
- **豆包联网搜索**：接入火山引擎 Doubao Search Global / Custom（`mode=doubao`）；有 Key 时参与 `hybrid`；`apipool` 需显式把 `doubao` 写入 `engines`（不改默认供应商列表）。`Name()` 与结果 `Engine` 均为 `doubao`，Custom 实现 `SearchTimeRanger`。环境变量 `DOUBAO_SEARCH_API_KEY`（兼容 `ASK_ECHO_SEARCH_INFINITY_API_KEY`）。免费档每月默认 500 积分，`apipool.weights.doubao` 默认 500。Global / Custom / Custom `time_range` 本地实测通过；集成测试对齐 Tavily（`-short` 跳过，Key 只从 gitignore 的 `config.test.yaml` 读取）

### 修复
- **学术 `time_range` 语法**：Crossref 改用 `filter=from-pub-date:`；DOAJ 改用 `bibjson.year` 闭区间（禁止 `*`）；arXiv 改用 `submittedDate:[YYYYMMDDHHMM TO YYYYMMDDHHMM]`（UTC）。带时间范围的 `academicsearch` 不再把这三家打成上游失败

### 致谢
- [@matt1060338871-pixel](https://github.com/matt1060338871-pixel)：[#5](https://github.com/daidaiJ/websearch-mcpserver/pull/5) 学术 `time_range`、[#6](https://github.com/daidaiJ/websearch-mcpserver/pull/6) 豆包联网搜索（按仓库编排改写后合入 [#7](https://github.com/daidaiJ/websearch-mcpserver/pull/7)）

### 文档
- **发布矩阵拆分**：GitHub Release 二进制 4 平台（linux/windows amd64 + darwin amd64/arm64）；GHCR `linux/amd64,linux/arm64`；MCP Registry 按 Release 封 4 个 mcpb。linux-arm64 容器走 GHCR，不提供 GitHub `linux-arm64` 二进制
- **打 tag 约定**：先打普通 tag（`vX.Y.Z`）发 GitHub Release 并推送 GHCR 镜像；发完后再单独补 `-registry` 后缀 tag 发布到 MCP Registry，不要和版本 tag 一起推。后补 tag 钉同一 commit
- **配置与工具文档对齐 v3.4.0**：豆包 Key / `apipool.engines` 默认不含 doubao / `weights.doubao=500`、academicsearch `time_range` 官方语法、stdio 环境变量与 gitignored `config.test.yaml`

## v3.3.0 — 2026-09-04

### 新增
- **AnySearch 搜索引擎**：接入 [AnySearch API](https://www.anysearch.com/docs)（`POST /v1/search` + Bearer 认证，envelope code=0/-1，Key 无效返回 401/403）；新增 `mode=anysearch` 单引擎模式，并加入 `apipool` / `hybrid`；API 不支持 exclude_domains，`black_list_host` 在本地过滤
- **apipool weighted 加权负载均衡**：`apipool.strategy` 新增 `weighted` 策略，按权重加权随机选起始供应商（突发请求天然分散）；供应商有效权重 = 配置权重 × 当前可用 SK 数（SK 冷却后权重自动下降，自愈）；显式 `0` 不参与起始选择、全 0 退化为 round-robin；百度网页搜索兜底固定权重 1
- **apipool.weights 权重配置**：单 Key 权重，默认 `anysearch=30000`、`baidu=1500`、`tavily=1200`、`exa=1200`，可按供应商覆盖
- **环境变量 `ANYSEARCH_API_KEY`**：与 `BAIDU_SK` / `TAVILY_SK` / `EXA_API_KEY` 同机制（viper BindEnv + applyKnownEnv 回填）

### 变更
- **apipool.engines 默认顺序**：`[baidu, tavily, exa]` → `[anysearch, baidu, tavily, exa]`（anysearch 免费额度最大）；未配置 anysearch Key 时行为不变
- **KeyPool 同供应商 SK 去重**：重复 Key（trim 后比对）只保留一个，避免相同 Key 被当成多个可用 Key 轮询与权重累加；去重时输出 Info 日志

## v3.2.1 — 2026-09-03

### 新增
- **MCP 无状态 HTTP 模式**：新增 `mcp_stateless` 配置开关（默认 `false` = 会话式）；开启后每个 POST 独立处理，免 initialize 握手与 `Mcp-Session-Id` 会话，便于反向代理/负载均衡水平扩展；GET SSE 长连返回 405。对齐 MCP 2026-07-28 规范的 stateless-first 方向；本服务工具均为请求-响应式，无状态模式下功能无损
- **GHCR 镜像发布**：tag 推送自动构建镜像发布 `ghcr.io`（closes #3），release 产物附带 linux/amd64 镜像 tar 包；Dockerfile 修复（golang:1.26 对齐、整包编译、版本号注入）

### 变更
- **失效引擎默认禁用**：`baidu.web_enabled` 新增（默认 `false`）——百度网页搜索引擎（tn=json 直抓）实测被 CAPTCHA 识别，默认禁用，出口 IP 干净的部署环境可显式开启

## v3.2.0 — 2026-08-30

### 新增
- **学术搜索扩展至 9 引擎**：新增 Europe PMC（生物医学 / PubMed 增补源）、DBLP（CS 会议/期刊索引）、DOAJ（开放获取期刊），国内均可直连；`academicsearch` 工具描述与引擎选择建议同步
- **逐引擎错误透传**：部分学术引擎失败不再静默吞掉——失败引擎记入 `EngineErrors`，结果末尾提示「部分引擎本次失败，结果可能不完整」；全部无结果时错误摘要带各引擎失败原因
- **Semantic Scholar API Key**：新增 `academic.semantic_scholar_api_key`（环境变量 `SEMANTIC_SCHOLAR_API_KEY`）；带 key 遇 429/503 退避重试，连续失败自动降级匿名模式（进程内不回切），匿名通道 429 直接报错
- **Google Scholar 重试强化**：403/429/503 指数退避（1.5s→3s + 随机抖动）并轮换桌面 UA 重试；CAPTCHA（/sorry 跳转）不浪费重试直接报错；结果补全 DOI（落地页 URL 提取，回退摘要内文匹配）
- **DOI 跨引擎去重（双键）**：学术结果按 DOI + URL 双键合并，任一键命中即视为同文，解决「一方有 DOI、一方只有相同 URL」的漏合并；新增 `antirobot.ExtractDOI` 通用 DOI 提取

### 变更
- **DDG 限流防护三层化**：实测校准内置钳制（1/s、6/min，宽松配置自动钳制并告警）；202/429 触发进程级冷却（连续翻倍、上限 2min、Retry-After 优先）；冷却避让与搜索超时预算联动——等待 + 重试能装进预算就等一次，注定超时快速放弃
- **arXiv 限流加强**：对齐 DDG 模式——官方 Tou 1 req/3s 最小间隔 + 内置钳制（1/s、12/min）+ 429/503 冷却避让；本地限流等待同样预算感知
- `antirobot.RateLimiter` 新增最小间隔约束（`WithMinInterval`）；`ParseRetryAfter` 提升为 antirobot 共享工具（DDG 改为委托）；修复 DDG 进入冷却时错误信息重复翻倍的问题

### 文档
- README / AGENTS 引擎数量与能力介绍同步 9 学术引擎；AGENTS 过时「能力缺口」表更新为当前能力边界
- Google 引擎配置处沉淀 JS 挑战时间线（2025-01 灰度上线 → 2025 H2 全量硬化）与「无法通过伪装绕过」的结论
- 配置文档（中英）与两份 `config.example.yaml` 同步 `semantic_scholar_api_key`、`disable_europepmc/dblp/doaj`
- 删除已实现完毕的规划文档 `issues/academic-search-improvements.md`

## v3.1.0 — 2026-08-26

### 安全
- **默认只监听本机**：新增 `host` 配置（默认 `127.0.0.1`），服务不再默认绑所有网卡；`0.0.0.0`/`::` 且未配置 token 时启动打 Error 警告
- **业务端点可选 Bearer 鉴权**：新增 `auth_token`（环境变量 `WEBSEARCH_TOKEN`），`/mcp` 与 `/searxng/search` 支持 `Authorization: Bearer` / `X-API-Key` 任一通过；未配置时不鉴权（向后兼容），`__admin/*` 保持本机协议不变

### 修复
- **API 上游默认 30s 超时**：`pkg/client` DefaultClient 设置超时（`upstream_timeout_sec` 可配置，0 = 不设超时），黑洞上游不再永久挂起 MCP 工具
- **KeyPool 并发标错 key**：搜索适配器失败时返回携带实际 key 的错误，apipool 按 key 精确冷却；`MarkLastInvalid` 标注非并发安全，新代码禁用
- **双 SearchGroup 合并**：MCP 与 SearXNG 共用同一套引擎（`GetSearchGroup`），限流与 Key 状态不再分裂；SearXNG 空 query 返回 400、无引擎返回 503，不再 panic
- **单引擎结果不再被默默截成 4 条**：per-engine `max_size` 未配置时只应用全局 `max_size`，apipool/baidu_ai 等模式结果数恢复可配置
- **hybrid 记录单引擎失败**：Warn 日志 + 全失败时错误摘要（不泄露 API Key）
- **代理 transport 按端点缓存**：不再每请求 Clone，连接池生效；系统代理检测加 10s TTL 缓存
- **WinHTTP 代理字符串越界**：按缓冲区边界读 UTF-16 至 NUL，删除定长 512 强转
- **MinerU 仅处理 PDF URL**：远程 URL 只有 `.pdf` 结尾才走精准 API（`mineru_remote_pdf` 可关闭，默认 true），普通网页不再消耗 MinerU 额度
- **viper env 回填**：`Load()` 后显式 `applyKnownEnv`，精简 yaml 缺字段时 `TAVILY_SK` 等环境变量仍生效
- **关机顺序**：先 HTTP Shutdown 再关 WebFetch/SQLite，进行中请求不再撞 `sql: database is closed`
- **start TOCTOU / 脏 PID**：监听成功后才写 PID；端口占用返回错误不 panic
- **Jina 内网判断**：`net.ParseIP` + `IsPrivate()`，`172.32.0.0/11` 等公网段不再被误判为内网
- **缓存 upsert**：`(query, intent, academic)` 唯一索引 + `ON CONFLICT DO UPDATE`，旧库先清理重复行，同 query 不再堆行
- **daemon PostShutdown 泄漏**：响应 body 正确 Close；**CleanupScheduler.Stop** 真正阻塞等待协程退出（可取消）

### 变更
- **「零配置」= 生成可编辑预设 yaml**：首次 `start`（未指定 `-c`）在可执行文件目录写出与 `config.example.yaml` 相同的 `config.yaml`；`install` / `cli init` 统一走 `EnsureExampleFile`（幂等，不覆盖用户改动）
- 外网集成测试统一 `testing.Short()` 跳过（Bing / Crossref / arXiv / OpenAlex / Semantic Scholar / Google Scholar），`go test -short ./...` 不再发起外网请求

### 文档
- 配置 / 安装 / API 文档（中英）同步 `host`、`auth_token`、`upstream_timeout_sec`、`mineru_remote_pdf`；MCP 客户端注册补 headers 示例；README 注明 Google / DDG / Crossref / Google Scholar 国内直连不稳定

## v3.0 — 2026-08-20

### 新增
- **stdio 纯 CLI**：独立入口 `cmd/cli`，默认在 stdin/stdout 上运行 MCP；无配置文件时使用 `mode: engine` 内存默认值
- Release 额外发布 `websearch-mcp-cli-{linux,windows,darwin}-{amd64,arm64}` 及对应 `.sha256`
- CLI 子命令：`init` 写出示例配置，`version` 显示版本；日志写 stderr，避免污染 JSON-RPC
- 文档补充 HTTP / stdio 配置差异说明（`docs/config.md`）

## v2.15.0 — 2026-08-14

### 变更
- **pdf_parser 本地优先解析**：本地 PDF 先用 PDF 库（ledongthuc/pdf via go-webfetch）提取文本，成功则直接返回；仅在无文本层（扫描件/图片型）时才考虑 MinerU
- **MinerU OCR 按需回退**：需显式开启 `pdf_parser.mineru_ocr`；未开启时错误提示可配置 OCR；开启后走 MinerU Agent/精准 API，失败保留本地解析错误信息
- **MinerU 客户端初始化条件**：由「`enabled` 或有 Token」改为「有 Token 或开启 `mineru_ocr`」，避免仅启用 pdf_parser 就对每个本地文件优先上传 MinerU
- `PDFParserConfig` 新增 `MinerUOCREnabled()`；工具描述与配置示例同步说明新策略

### 测试
- 新增 `needsOCRFallback`、MinerU OCR 初始化条件、无 OCR 时错误提示等单元测试

## v2.14.0 — 2026-08-02

### 新增
- **智能相关性评分管线（Wigolo）**：多引擎结果采用 RRF（Reciprocal Rank Fusion, K=60）融合排名，叠加词汇对齐、稀有词/短语连续匹配、域名品质惩罚、多引擎共识 / 权威站 / 时效性加分，纯启发式无需 AI 模型
  - 新增 `enhance.go`（RRF / ConsensusBoost / ApplyScoreFloor）、`enhance_domain.go`（DomainQuality / AuthorityBoost）、`enhance_text.go`（LexicalAlignment / RareTermsFactor）、`enhance_intent.go`（意图分类）
- **MMR 多样性重排**：评分流水线阀值过滤之后、maxSize 截断之前执行贪心 MMR 重排（Token Jaccard 相似度），打散同一话题的高相似结果（转载站/镜像站/同源博客），Top-1 保护
  - 新增 `mmr.go`（ApplyMMR）、`enhance_text.go` 导出 `JaccardSimilarity`
  - 配置项：`smartsearch.mmr.enabled`（默认 true）、`lambda`（默认 0.7）、`target_count`（默认 0）
- **学术搜索评分增强**：六大学术引擎结果采用 RRF 融合排名，叠加学术特有信号——引用数（对数压缩，clamp [1.0, 1.7]）、高影响力期刊/会议加分、PDF 全文可用性、新鲜度因子（时间敏感查询时近 1 年 ×1.15）；低分论文自动过滤（Top-1 + 每引擎保底）
  - 新增 `academic_enhance.go`（EnhanceAcademicResults / CiteFactor / JournalBoost / AcademicRecencyFactor）；OpenAlex / Semantic Scholar 回传的 relevance score 参与引擎内排名
  - 配置项：`academic.enhance`（默认 true）、`academic.threshold`（默认 0.02），独立于 smartsearch（四个工具配置解耦）
- **LLM 摘要流式推送**：`smartsearch` 摘要阶段通过 MCP `notifications/progress` 逐 token 实时推送生成过程（搜索完成 → 阶段通知 → token 流），客户端断开自动取消，失败自动回退非流式摘要
  - `pkg/llm` 新增 `ChatStream`（OpenAI 兼容 SSE 流式接口）、`pkg/summarizer` 新增 `SummarizeStream`

### 变更
- **低质量上下文真正被裁剪**：修正 `ApplyScoreFloor`，移除“每引擎保底保留”逻辑，score 低于全局阈值（默认 0.05）的结果被丢弃，仅保留 Top-1（并保证最少 2 条）

### 修复
- **admin 端点不可达**：`config.Load` 未配置 `port` 时默认为 8338，避免绑定到随机端口 `:0` 导致 daemon/CLI 与 agent 无法通过 `http://127.0.0.1:{port}/__admin` 访问端点
- **百度网页搜索返回空结果**：`web_search` 请求补充千帆必填字段 `search_source: "baidu_search_v2"`；`baidu.go` 新增 HTTP 状态码检查，非 200 时显式暴露鉴权/配额/参数错误，避免误报为“内容为空”

### 测试
- 新增 `TestEnhanceFiltersLowQuality` 观测性测试，实测低质量结果被裁剪（5→2）
- 新增 MMR 测试（Top-1 保护 / 多样性打散 / λ=1 退化 / targetN 截断）与学术增强测试（引用数 / 期刊 / 新鲜度信号 / 每引擎保底）
- 新增 `ChatStream` 单元测试（httptest mock SSE 服务：正常流 / HTTP 错误 / ctx 取消 / 畸形行跳过）
- 百度实时 API 集成测试改为环境不可用（网络/鉴权/配额/空结果）时 skip，避免 `go test ./...` 因外部依赖不可用而失败

## v2.13.0 — 2026-07-19

### 变更
- **百度智能搜索 model 可选**：不配置 `baidu.model` 时走免费百度搜索（不产生 LLM 费用），配置模型名才启用 LLM 智能搜索生成；`enable_ai_search` 保持默认 `true`
- **升级 go-webfetch v0.2.0**：cleanfetch 引擎继承 TLS 指纹伪装（tls-client Chrome 131）+ 重试退避 + 系统代理支持，增强反爬能力

### 新增
- cleanfetch 新增 `use_system_proxy`（默认 false）和 `max_retries`（默认 3）配置项

## v2.12.0 — 2026-07-15

### 新增
- **`apipool` 搜索模式**：新增 API Key 池轮转模式，百度智能搜索 + Tavily + Exa 并发去重
  - 负载策略：先选供应商（round-robin），再轮转该供应商的 SK（KeyPool）
  - 百度网页搜索作为无 Key 兜底引擎自动参与
  - 配置项：`mode: apipool`
- **百度智能搜索端点**：新增 `chat/completions` 智能搜索 API（`baidu_ai.go`），返回 LLM 生成的回答 + 参考来源
  - `baidu.enable_ai_search` 控制端点选择（默认 `true` = 智能搜索，`false` = 旧版网页搜索）
  - 支持 `model`（默认 `ernie-4.5-turbo-32k`）、`search_source`（默认 `baidu_search_v2`）、`enable_reasoning`、`enable_deep_search`、`search_mode` 等配置
- **API Key 多 Key 轮询（KeyPool）**：`baidu`/`tavily`/`exa` 三个供应商均支持 `sk_list` 多 Key 轮询
  - `sk_list` 非空时优先使用，为空时自动用 `api_key` 构造单元素列表
  - KeyPool 线程安全，round-robin 轮转
  - 支持 Key 失效标记（`MarkInvalid`），失效 30 分钟后自动恢复
  - 所有 Key 均失效时自动降级为最早恢复的 Key

### 变更
- `baidu` 模式默认使用智能搜索端点（`enable_ai_search: true`），可通过配置切回旧版 `web_search`
- `hybrid` 模式百度引擎也使用 `enable_ai_search` 配置控制端点选择
- `NewBaiduSeach`、`NewTavilySearch`、`NewExaSearch`/`NewExaSearchWithResults` 构造函数改为接收 `*KeyPool` 参数
- `lookbackDaysToRecency(0)` 修复为返回 `semiyear`（默认值）而非 `day`

## v2.11.0 — 2026-07-13

### 新增
- **Exa Web Search API 引擎**：新增 Exa 通用搜索，支持 `type: auto` 自动选择搜索类型、`highlights` 高亮摘要、`excludeDomains` 排除域名
  - `mode=exa` 独立使用 Exa；`mode=hybrid` 时自动参与混合搜索
  - 配置项：`exa.api_key`（环境变量 `EXA_API_KEY`）、`exa.num_results`（默认 5）、`exa.lookback_days`（默认 90）
- **API 引擎时间范围配置**：所有 API 引擎（Tavily、百度千帆、Exa）统一支持 `SearchTimeRanger` 接口，可按时间范围过滤搜索结果
  - Tavily：映射为 `time_range` 参数（day/week/month/year）
  - 百度千帆：映射为 `search_recency_filter` 参数（day/week/month/semiyear/year）
  - Exa：映射为 `startPublishedDate` / `endPublishedDate` 日期范围
- **smartsearch 工具 time_range 参数**：新增 `time_range` 参数（月为单位），支持动态控制搜索时间范围，默认 3 个月
  - 示例：`time_range=1` 搜索近 1 个月，`time_range=6` 搜索近半年，`time_range=12` 搜索近一年
- 新增 `SearchTimeRanger` 可选接口，支持时间范围的引擎自动实现
- 新增 `HybridSearchImpl.SearchRawWithTimeRange`，将时间范围透传给支持的子引擎
- 新增 Exa、Tavily、百度千帆集成测试（API Key 存储在 `config.test.yaml`，已 gitignore）

### 变更
- `config.example.yaml` 搜索模式注释新增 `exa` 模式说明
- 百度千帆 `search_recency_filter` 从硬编码 `semiyear` 改为可配置，默认值不变

## v2.10.0 — 2026-07-12

### 新增
- **DuckDuckGo 搜索引擎**：新增 DuckDuckGo 通用搜索（需代理），`html.duckduckgo.com/html/` POST + goquery 解析，自动参与 engine/hybrid 模式
- **HEAD 预检防大文件**：cleanfetch 抓取前先发 HEAD 请求检查 Content-Length，超过阈值（默认 10MB，`max_fetch_size_mb` 可配）直接拒绝
- **DNS rebinding 防护**：cleanfetch 抓取前 DNS 解析目标域名，检查所有 IP 是否为内网/私有地址，与 go-webfetch 的 BlockPrivateIP 形成双重防护
- **Jina Reader DNS 防护增强**：`isPrivateHost()` 增加 DNS 解析检查，修复纯字符串匹配的绕过风险

### 变更
- **Google 引擎默认禁用**：Google 搜索被反爬机制拦截（TLS 指纹+JS Challenge），默认 `google.enabled: false`，需显式启用
- `CleanFetchConfig` 新增 `MaxFetchSizeMB` 字段（默认 10）
- `Config` 新增 `DuckDuckGoConfig` 和 `GoogleConfig` 结构体

### 修复
- **Google 反爬检测增强**：`detectSorry()` 新增 JS Challenge 页面识别（`/httpservice/retry/enablejs`、`SG_SS`）
- **Google 解析防御**：`parseResults()` 增加 `div#rso`/`div#search` 容器预检，非搜索结果页面直接返回空
- **Google 解析策略增强**：新增 SearXNG 风格的 `a[data-ved]:not([class])` 选择器作为主解析路径，`div.g` 作为回退

## v2.9.0 — 2026-07-12

### 新增
- **MinerU AI 增强 PDF 解析**：`pdf_parser` 工具集成 [MinerU](https://mineru.net) 文档解析平台，支持表格/公式/多栏/图片智能识别
  - **双 API 模式自动切换**：
    - 有 Token → 精准解析 API（`/api/v4`），支持远程 URL 输入，≤200MB/200页，ZIP 输出含 Markdown + JSON
    - 无 Token → Agent 轻量 API（`/api/v1/agent`），支持本地文件签名上传，≤10MB/20页，Markdown 输出
  - **本地文件优先 MinerU**：Agent API 自动签名上传本地 PDF，失败时静默回退到本地解析（go-webfetch）
  - **远程 URL 优先 MinerU**：精准 API 解析远程 URL，失败时回退到本地 webfetch
  - **友好错误处理**：API 错误码统一翻译为中文提示，原始错误仅记录日志，不暴露给客户端
  - 配置项：`mineru_token`（环境变量 `MINERU_TOKEN`）、`mineru_model`（pipeline/vlm）、`mineru_ocr`、`mineru_formula`、`mineru_table`、`mineru_lang`
- 新增 `pkg/mineru/` 包：MinerU API 客户端实现 + 单元测试 + 集成测试

### 变更
- `PDFParserConfig` 扩展 MinerU 相关字段，新增 `MinerUEnabled()`、`GetMinerUModel()` 等辅助方法
- `webfetch.Fetcher` 初始化时自动检测 MinerU 配置并创建客户端
- `pdf_parser` MCP 工具描述动态显示 MinerU 增强状态

## v2.8.0 — 2026-07-11

### 修复
- **cleanfetch 系统代理自动检测**：修复 cleanfetch 无法访问境外站点的问题，支持自动检测系统代理配置

## v2.7.0 — 2026-06-25

### 新增
- **缓存显式开关**：`CacheConfig` 新增 `cache.enabled` 字段（`*bool`），支持显式启用/禁用缓存
  - 不设置时按 `storage_path` 是否非空判断（向后兼容旧行为）
  - 显式 `false` 强制禁用缓存（忽略 `storage_path`）
  - 显式 `true` 强制启用缓存
- **英文版文档**：新增 `README.EN.md`、`docs/config.en.md`、`docs/api.en.md`、`CHANGELOG.en.md`，中英文文档顶部互加语言切换链接
- 新增 `CacheEnabled()` 单元测试（6 个用例覆盖所有分支）

## v2.6.0 — 2026-06-24

### 新增
- **SmartSearch Score 过滤**：per-engine `min_score` / `max_size`，全局 `max_size`，`show_meta` 控制来源和分数展示
  - 引擎回传 score 时按 `min_score` 过滤，保留 `max_size` 条
  - 引擎不回传 score 时忽略 `min_score`，取 `min(max_size, ⌈global_max_size / 引擎数⌉)` 截断
  - 全局 `max_size`：有 score 时按 score 排序截断，无 score 时按引擎轮询均匀分配
  - `show_meta` 控制输出中是否显示引擎来源和相关性分数（默认 true）
- **API 引擎命名区分**：Tavily → `tavily_api`、百度千帆 → `baidu_api`；百度网页搜索保持 `baidu`
- 引擎 `Name()` 方法统一纳入 `SearchInf` 接口

## v2.5.0 — 2026-06-03

### 新增
- **系统代理自动检测**：默认读取 Windows 注册表（`ProxyEnable` / `ProxyServer`）和环境变量（`HTTP_PROXY` / `HTTPS_PROXY`），Clash、V2RayN 等代理软件开启系统代理后自动生效，无需手动配置 `proxy.enabled` 和重启服务
  - `pkg/proxy/sysproxy.go` — 跨平台系统代理检测（Windows 注册表 + WinHTTP + 环境变量）
  - `pkg/proxy/detector.go` — 后台轮询检测器，30s 周期检测代理变更并通知回调
  - `pkg/proxy/proxy.go` — `DynamicProxyTransport` 请求级动态代理解析，每次请求实时获取代理端点
- **Jina Reader 不再依赖 proxy.enabled**：配置 `jina.api_key` 即可启用，代理由系统自动检测
- **全局限流重试**：所有 HTTP 客户端自动处理 429 限流，读取 `Retry-After` 头等待后重试一次（最大等待 5s，超限直接返回 429）
- **arXiv 引擎限流**：内置 1 req/s 限流器（arXiv 官方建议），超限时等待而非触发 429

### 变更
- **引擎初始化逻辑重构**：Google、Semantic Scholar、Google Scholar 始终初始化（除非各自 `disable_*` 显式禁用），代理在请求级别动态解析，开关代理无需重启
- **Jina Reader 去除 proxy.enabled 门控**：`NewFromConfig` 仅检查 `jina.api_key`，代理由 `ProxyResolver` 动态解析
- **Google 引擎 HTTP 客户端**：从静态 `http.ProxyURL` 改为 `DynamicProxyTransport`，请求时实时解析代理
- **学术引擎 HTTP 客户端**：从 `proxy.NewHTTPClient(endpoint)` 改为 `proxy.NewDynamicHTTPClient(resolver)`，支持运行时代理切换；国内引擎也使用带 retry 的客户端
- **测试 URL 更新**：`TestFetchWebPage` / `TestCleanFetch_WebFetchSuccess` 测试 URL 从 `arthurchiao.art`（已不可达）更换为 `wmyskxz.cn`

### 向后兼容
- `proxy.enabled: true` + `proxy.endpoint` 仍正常工作（显式代理模式）
- `proxy.enabled: false` 仍正常工作（显式禁用代理）
- 未设置 `proxy.enabled` 时行为变更：从"不使用代理"变为"自动检测系统代理"

### 新增文件
- `pkg/proxy/sysproxy.go` — 系统代理检测核心逻辑
- `pkg/proxy/sysproxy_windows.go` — Windows 注册表 + WinHTTP 检测实现
- `pkg/proxy/sysproxy_other.go` — 非 Windows 平台占位（仅环境变量）
- `pkg/proxy/detector.go` — 后台代理变更检测器

## v2.4.0 — 2026-06-02

### 新增
- **百度网页搜索引擎**：参考 SearXNG baidu.py 实现，使用 `tn=json` JSON API 直接抓取百度搜索结果，无需 API Key
  - `mode=baidu` 无 SK 时作为主引擎；有 SK 时 SK 失败自动回退网页搜索
  - `mode=engine` 默认与 Bing 并发搜索
  - `mode=hybrid` 自动参与混合搜索
- **Google 搜索引擎**：参考 SearXNG google.py 实现，HTML 解析 Google 搜索结果，需代理访问
  - `proxy.enabled=true` 时自动启用，支持 CAPTCHA 检测、CONSENT Cookie 绕过
  - `mode=engine` / `mode=hybrid` 代理启用时自动加入并发搜索
- **全局限流配置**：新增 `rate_limit` 配置节（`per_sec` / `per_min`），对所有搜索引擎统一生效（默认 3/s, 60/min）

### 变更
- **`engine` 模式引擎组合**：从仅 Bing 改为百度网页搜索 + Bing 并发（代理启用时加入 Google）
- **`hybrid` 模式百度策略**：有 SK 时使用 `BaiduWithFallback(SK, 网页搜索)`，SK 失败自动回退；无 SK 时直接用网页搜索
- **`baidu` 模式增强**：无 SK 时不再回退到 Bing，而是使用百度网页搜索引擎
- **限流默认值提升**：全引擎默认 3/s, 60/min（原 Bing 1/s, 20/min）
- Bing 限流配置从 `bing.per_sec` / `bing.per_min` 迁移到全局 `rate_limit` 配置

### 新增文件
- `pkg/baidu/` — 百度网页搜索引擎（engine + opts + 15 个单元测试）
- `pkg/google/` — Google 搜索引擎（engine + opts + 17 个单元测试）
- `pkg/search/engine_adapter.go` — 通用引擎适配器（antirobot.Engine → SearchInf）
- `pkg/search/baidu_fallback.go` — 百度 SK 回退包装器

## 2026-05-28

### 新增
- **cleanfetch 增强型网页抓取**：集成 `go-webfetch` 库，无需代理即可抓取网页内容，失败时自动回退到 Jina Reader（需代理）
  - `cleanfetch.enabled` 控制开关（默认 false，旧配置不启用）
  - 大内容自动存储到临时文件，支持配置输出目录、TTL、内联阈值
- **pdf_parser PDF 解析工具**：将本地 PDF 文件转换为 Markdown（`pdf_parser.enabled` 控制，默认 false）
- **hybrid 模式 Bing 混合搜索**：hybrid 模式下 Bing 作为原生引擎与 API 引擎（Baidu/Tavily）并发搜索

### 变更
- cleanfetch 工具现在只需配置 `cleanfetch.enabled: true` 即可使用，不再强制要求代理和 Jina API Key
- Go 版本升级至 1.26（go-webfetch 依赖要求）

## 2026-05-26

### 新增
- **Windows 开机自启动**：`install` / `uninstall` 命令，使用 COM API (ole32.dll) 创建快捷方式，无需依赖 PowerShell
- **PubMed 学术引擎**：生物医学文献权威数据库，国内直连
- **Google Scholar 学术引擎**：全学科学术搜索，需代理
- **MCP 工具拆分**：`smartsearch`（通用搜索）+ `academicsearch`（学术搜索）独立工具，`academicsearch` 支持 `engines` / `time_range` / `page` 参数
- **学术搜索并行化**：多引擎并发请求，结果按 URL 去重 + 分组归一化排序
- **BingFallback 配置**：`academic.bing_fallback` 控制学术搜索时是否用 Bing 兜底
- **proxy 配置**：仅海外学术引擎（Semantic Scholar、Google Scholar）走代理
- **CI 自动发版**：GitHub Actions workflow，tag 推送后自动构建 linux/windows 二进制并发布 Release，附带 SHA256 校验

### 重构
- **提取 server 包**：`RunServer`、admin handlers、引用计数逻辑从 `cmd/main.go` 提取到可导出的 `server` 包，支持作为 Go 模块嵌入
- **学术引擎独立模块**：新增 `pkg/academic`（6 个引擎独立实现）和 `pkg/antirobot`（共享引擎框架：Engine 接口、Searcher 编排器、限流器）
- **Bing 包精简**：`pkg/bing` 仅保留 Bing 通用搜索引擎 + 反爬逻辑

### 文档
- 新增 [docs/api.md](docs/api.md)：Go Module API 和 HTTP API 完整文档
- 新增 [docs/configuration.md](docs/configuration.md)：配置参考、默认值速查、环境变量覆盖
- README 全面重写：精简结构化，补充特性亮点、运维参考、排障指南

## 2026-05-23

### 新增
- **cleanfetch 网页抓取工具**：通过 Jina Reader API 获取指定 URL 的干净网页内容，降低反爬拦截风险
  - 仅在配置 `jina.api_key` 后注册，不影响现有功能
  - 对常见 HTTP 错误（403/404/429 等）返回简明中文提示
  - 新增 SSRF 防护：URL 协议校验、内网地址黑名单
  - 新增客户端超时（30s）防止 goroutine 泄漏

### 优化
- **学术搜索结果增强**：保留论文元数据（作者、DOI、类型），格式化时自动区分论文和网页结果
- **缓存系统改进**：
  - 支持 `academic` 参数区分，防止学术/非学术缓存混用
  - 数据库自动迁移，兼容旧版缓存
  - 查询优化：两步查询充分利用索引
- **站点屏蔽统一**：`black_list_host` 和 `bing.blocked` 自动合并，SearXNG 后端同步生效
- **字符串拼接优化**：`MergeContent` 改用 `strings.Builder`，复杂度从 O(n²) 降为 O(n)
- **排序优化**：`HybridSearchImpl` 冒泡排序改为 `sort.Slice`

### 修复
- 学术搜索失败时不再静默回退到通用搜索，返回明确错误信息
- Tavily 搜索正确使用 `exclude_domains` 过滤站点
- `describeHTTPError` 使用 `fmt.Sprintf` 替代不必要的 `fmt.Errorf`

---

## 2026-05-20

### 新增
- LLM 摘要未启用时，`smartsearch` 工具自动移除 `intent` 参数，节省客户端上下文 token
- MCP 服务增加 30s 心跳 + 5 分钟空闲 session 自动清理
- HTTP Server 增加超时配置（ReadHeader 10s / Read 60s / Idle 120s）
- 异步摘要 goroutine 增加 panic recover

### 修复
- Dockerfile 启动参数缺失导致容器立即退出

---

## 2026-05-15

### 新增
- `engine` 搜索模式：无需 API Key，使用 Bing 通用搜索 + 学术搜索引擎
- 学术搜索引擎集成：arXiv、Crossref、OpenAlex、Semantic Scholar
- MCP 工具新增 `academic` 参数
- `black_list_host` 屏蔽站点配置（对 Bing 和 Tavily 生效）

### 优化
- LLM 摘要提示词：主动过滤低质量内容、合并重复结果、保留关键原文并标注引用

---

## 2026-05-01

### 新增
- Tavily 搜索 API 支持
- LLM 摘要支持（建议使用快速模型）
- SQLite 缓存管理

---

## 2026-04-15

### 初始版本
- 百度千帆 AI Search API 支持
- 基础 MCP 服务框架
