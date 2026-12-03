# 后续优化增强方向（Todo 专题）

> 2026-10-19 调研产出的路线图。首批八项已于同日落地并推送（`b780769`），本文件收敛为**剩余事项清单**；已完成项的落地要点见文末归档表，详细实现见对应提交与 CHANGELOG。
>
> 总评：项目已过功能建设期，投入方向为四条线——搜索链路的 context 化与并发正确性、结果去重与守卫校准的质量收尾、MCP 协议新代际跟进、可观测性与测试护栏。零 Key + 反检测 + agent 成本控制是既有差异化定位，继续深耕而非扩面。
>
> 2026-11-07 的 DSH 生态同类评估（含 Go 二进制分发到 dsh 插件市场的路径调研）已把**代码侧改进参考**合并进下面的「DSH 生态调研衍生的改进参考」小节；原始草稿 `docs/plans/2026-11-07-dsh-ecosystem-review.md` 按 `.gitignore` 不入库，仅本地留档。该轮已落地的是 npm / dsh 插件分发、文档引导与 Trusted Publishing 发布链路，**别把「已发版」当成「改进项已完成」**；D 系列与 Q/T/E 系列有重叠，立项前先对齐。
>
> 2026-11-19：[Firecrawl Local 抓取层优化项](firecrawl-local-optimization.md)（F1–F5，P0 = F1/F2；仅文档，待评审）。
>
> 2026-12-01：[cleanfetch 本地 HTML 提取 golden case](cleanfetch-local-html-golden-case.md)（X Article：go-webfetch 可提取全文，`cleanfetch` 入口仍限 http/https；L1–L5 待拍板）。

## 待办

### 2026-12-02 代码评审发现（待排期）

> 来源：[docs/reviews/2026-12-02-code-review.md](reviews/2026-12-02-code-review.md)（master @ `3a0e759`）。本轮为聚焦评审，P0 结论仅限已覆盖范围；P1 已抽查源码，修复前按当前代码复核行号。建议顺序：P1-2 → P1-1 → P1-3 → P1-4 → P2-8 → 其余。

- [ ] **R1（P1-1）Dashboard 维护接口免密**：`localAction` 只按 `RemoteAddr` 校验 loopback / `write_allowed_networks`，且仅附加可被非浏览器客户端绕过的跨源检查（不带 Origin 即可），不校验管理员口令；同机反向代理会把内网暴露给缓存清理、历史清理、冷却释放等破坏性接口。见 `pkg/dashboard/handler.go:107-133`、`:450-471`。
- [ ] **R2（P1-2）CGNAT / metadata SSRF**：`isPublicIP` 放行 `100.64.0.0/10`，`100.100.100.200` 等云 metadata 地址可进入 PDF 下载/裁切路径。见 `mcp/security.go:71-73`、`:97-113`。
- [ ] **R3（P1-3）429 重试复用已读 body**：`retryTransport.RoundTrip` 直接重放同一个 `*http.Request`，POST body 丢失；`time.Sleep` 不响应取消。见 `pkg/proxy/proxy.go:159-187`。
- [ ] **R4（P1-4）PDF 解析超时后不可取消**：guard 只放弃等待，解析 goroutine 继续分配内存；20ms `ReadMemStats` 采样放大开销。见 `pkg/fetch/webfetch/pdf_guard.go:56-100`。
- [ ] **R5（P2-1）PDF 下载 transport 每请求新建**：`DisableKeepAlives` + `CloseIdleConnections`，且只用 `addrs[0]`。见 `mcp/security.go:129-140`。
- [ ] **R6（P2-2）`headCheckWithLimit` 只信 Content-Length**：头缺失、谎报或分块传输时放行。见 `mcp/security.go:356-390`。
- [ ] **R7（P2-3）DNS 解析失败 fail-open**：`validateURLSecurity` 返回 `nil`，安全依赖连接时校验。见 `mcp/security.go:55-61`。
- [ ] **R8（P2-4）抓取日志泄露 URL query**：`rawURL` 原样落盘，未接 `pkg/redact`。见 `pkg/fetch/webfetch/webfetch.go:240-252`、`:350`。
- [ ] **R9（P2-5）凭据备份无上限**：`dashboard-secrets-backups/` 随保存次数增长，长期保留历史密钥。见 `pkg/dashboard/credentials.go:157-185`。
- [ ] **R10（P2-6）管理员口令可在线爆破**：无失败计数/退避；明文比较在长度不同时提前返回。见 `pkg/dashboard/handler.go:99-110`、`pkg/config/config.go:1350-1366`。
- [ ] **R11（P2-7）凭据 overlay 整份丢弃**：任一字段解析失败即 `return` 且无日志，表现为保存后重启密钥全消失。见 `pkg/config/credential_overlay.go:122-140`。
- [ ] **R12（P2-8）CWD 配置优先于 exe 目录**：从被投毒目录启动会加载攻击者 `config.yaml`，可改 `proxy.url` / `secrets_path` / `admin_password`。见 `pkg/config/config.go:1679-1696`。

### AnyCrawl 抓取层借鉴（2026-11-20）

> 来源：`any4ai/AnyCrawl`（MIT）main `129bed7` 的 `packages/scrape/src` 代码走查。它的搜索层是 Google / SearXNG / AC-Engine 单引擎选择，可迁移价值集中在失败语义、会话生命周期、能力声明和空壳识别。当前项目只有单个 `proxy.endpoint` 或系统代理（`ProxyConfig`），没有代理池，因此 proxy tier / sticky proxy / stealth upgrade / 浏览器池均不采纳；以下五项按「固定出口 + 纯 Go」改写，只借鉴设计，不引入 Node/TS 依赖。
>
> 建议顺序：X1 / X2 先做（不动抓取协议），X4 先小流量验证命中率，X3 先在搜狗灰度，X5 最后用基准验证。

- [ ] **X1. 统一失败分类与恢复决策（P0，功能 + 性能）**
  现状：`pkg/errcode` 与 `core.ClassifyFailure` 已有错误码，但各引擎仍自行维护 backoff / recordFail；`hybrid` 只能从 error string 和失败清单反推处置。
  方向：在 `pkg/antirobot` 增加 `FailureKind`（timeout / rate_limit / challenge / blocked / network / parse / no_result）与 `RecoveryDecision{Retry, SessionAction, Cooldown, SkipEngine}`；引擎返回带分类的错误或提供 `Classify(err)`，`hybrid` 统一决定是否重试、冷却、换会话或跳过。无代理池，动作限定为 `retry / rotate_session / cooldown / skip`，不设 proxy action。
  收益：避免对 403/验证码做无意义重试；失败清单、控制中心与遥测口径一致。
  验收：各引擎单测覆盖分类；`hybrid` 失败清单与 `errcode` 一致；固定 fixture 下搜索耗时不增加；`go test ./...` 全绿。

- [ ] **X2. JS 空壳预检前移（P0，功能 + 性能）**
  现状：`pkg/fetch/quality.go` 的 `ContentQuality` 只接收 Markdown（设计上不依赖原始 HTML），本地 webfetch 仍先完成抓取与转换，再判定低质量并走回退链。
  方向：借鉴 `autoEngine.analyzeHtmlForJSRequirement`，在 `pkg/fetch` 新增独立的 `AnalyzeHTMLShell(raw []byte)`，由 `webfetch` 在转 Markdown 前调用；信号包括空 `#root` / `#app` / `__next`、可见文本 <100 且 HTML >2KB、noscript 兜底、脚本数 >10 且文本 <500。强信号标记 `needs_remote_render`，让 `cleanfetch` / `fetch_top_n` 跳过本地解析，优先走 Jina / mcphub 渲染链。
  收益：JS 站点少一次无效解析与等待；降低把空壳当正文返回的概率。
  验收：新增静态页 / JS 壳 / 验证码页 fixture；静态页零误判；JS 壳页端到端延迟下降；现有 webfetch / Jina 测试全绿。

- [ ] **X3. 固定出口下的会话租约（P1，功能）**
  现状：`ddg` / `baidu` / `bing` / `google` / `so360` 已有会话轮换，但 cookie/UA 状态分散在各引擎，并发请求可能共用同一会话。
  方向：借鉴 `StickyBrowserManager` 的 lease 语义，简化为 HTTP 版：每引擎维护带 TTL 的 session（cookie jar + UA + 可选 header 快照），并发请求独占租约；命中 antispider / 验证码时 retire 当前 session，下一次请求新建。只锁会话分配，不锁整个请求；不绑定代理出口。
  收益：减少并发请求互相污染 cookie；被拦截后不再复用脏会话。
  验收：并发测试无共享 cookie；antispider fixture 能触发 retire；会话数有上限且空闲回收；真网搜狗/百度拦截率不上升。

- [ ] **X4. 页面正文缓存与准入（P1，性能 + 功能）**
  现状：`cleanfetch` 与 `fetch_top_n` 每次都重新抓取；搜索缓存按 query 维度，跨 query 的同一 URL 不共享正文，重复抓同一页仍要付网络与解析成本。AnyCrawl `CacheManager` 按 URL + options 哈希缓存页面，写入前用 `shouldCache` 拒绝非 2xx 和低质量正文，命中时跳过抓取。
  方向：在现有 SQLite 增加 `page_cache`（归一化 URL + 提取格式 + 创建时间 + TTL），正文可存 BLOB 或 `fetchdata` 文件索引；写入前复用 `pkg/fetch/quality.go`，拒绝验证码、空壳和低质量正文；默认 TTL 1h、容量上限 64MB，过期与 LRU 清理复用 cache 后台协程；配置 `cleanfetch.page_cache.enabled`（默认关闭，命中率验证后开启）。
  收益：重复 URL 的 cleanfetch / fetch_top_n 从「网络 + 解析」降为本地读；降低上游限流与验证码触发概率。
  验收：同 URL 不同 query 能命中；低质量正文不写入；容量上限与过期清理可测；关闭开关后行为与当前一致；命中/未命中延迟对比有数据。

- [ ] **X5. 单引擎自适应软超时（P2，性能）**
  现状：`smartsearch.engine_timeout_sec` 全局默认 10s，慢引擎每次拖满预算。
  方向：借鉴 `smartWait` 的按域滚动统计，在 `hybrid` 维护每引擎滚动 p95（样本 ≥20 才启用），软超时取 `clamp(p95*2, 2s, 配置上限)`；低样本时沿用配置值，只缩短不放大。
  收益：降低长尾延迟，同时保留慢引擎的成功请求。
  验收：合成慢引擎基准总耗时下降；真实套件超时失败数不增加；提供关闭开关。

> 配套维护项：X3 / X4 落地时给 `adapter.EngineSearchAdapter` 补可选 `Capabilities()`（`MaxPerPage` / `RequiresProxy` / `SupportsTimeRange` / `Region`），把注册条件从 `mode` 的硬编码逐步收敛；该接口本身是维护项，不单独立项。

### 结果质量收尾

- [ ] **Q3. LLM 摘要请求无 token/预算控制**
  `pkg/llm/llm.go` 的 `ChatRequest` 只有 Model/Messages/Stream，无 `max_tokens`、温度透传；摘要 prompt 拼入结果的长度控制未见配置项。
  方向：配置项 + prompt 截断预算，减少快速供应商下的无谓 token 开销。配置变更须同步两份 `config.example.yaml` 与 docs。
- [ ] **Q4. 历史数据采集与参数调优（待拍板，设计见 `docs/search-quality.md` 第 7 节）**
  离线调优基准已落地（`bench/tuning` + `searchbench`，适配开源项目 `dsh-web-search` 的 MIT 公开回放集），但 20 条公共 query 只能识别大效应。下一步：`search_eval.capture_raw`（默认关闭）在 `hybrid.mergeResults` 调 `EnhanceResultsMMR` 前落本地 per-engine buckets（`history/search-eval.db`，30 天保留，只在本机），配套 `tune export` 导出同格式回放目录；agent 用 `searchbench -data` 跑 sweep、提出配置 diff，用户确认后改 `config.yaml`。不新增 MCP 工具，保持 5 工具面。验收：采集 < 1 ms、断网可回放、删库不影响搜索。

### PDF 本地解析

- [ ] **P1. PDFium 动态库加载路线对比与优化（下个版本，2026-11-14 记录）**
  现状：`pkg/fetch/pdfium` 用 purego 在进程内懒加载 `pdfium.dll` / `libpdfium.so` / `libpdfium.dylib`，首次解析才 `LoadLibrary` / `dlopen`，所有调用走进程级互斥串行；`fallback` 在 ledongthuc 失败后试一次，`primary` 优先 PDFium。优点是零 CGO、启动零成本；限制是 C 层 SIGSEGV 无法被 Go recover，且首次解析与热路径共用 MCP 主进程。
  下个版本对比验证的路线（按性能与限制两轴）：
  - 进程内懒加载（现状）：首次加载延迟、常驻内存、无隔离；
  - 独立 worker 进程：崩溃隔离、可超时重启，代价是 IPC、常驻内存与部署复杂度；
  - 启动预加载 / 常驻：去掉首次解析抖动，代价是启动时间与空跑内存；
  - 短生命周期加载（按请求 / 按批）：隔离性最好，加载与卸载开销最大；
  - 纯 Go 替代（wasm/wazero 或其他解析器）：无 C 依赖，代价是内存、冷启动与抽取质量。
  验收：固定 corpus 上首解 / 热解延迟、常驻与峰值内存、畸形输入存活率、部署与配置复杂度；结论回写 `docs/pdf-parser.md`，再决定是否调整默认加载策略与 worker 方案。当前先保持实验性进程内实现，不做行为变更。

### 存储层性能验证

- [ ] **S1. 评估 `liustack/sqlite` 替代 `modernc.org/sqlite`（待定，未实施）**
  当前搜索缓存、遥测与守卫回放均使用 `modernc.org/sqlite v1.48.1`（纯 Go）。候选 `github.com/liustack/sqlite` v0.1.8 为 CGO-free 的 SQLite Go 汇编实现，上游基准声称点查、批量读和并发写明显快于 modernc；本项目需在真实 schema 与查询上验证是否有可感知收益，并核对 v0.1 API 稳定性、跨平台构建、DSN/错误语义与供应链风险。
  评估方案、验收阈值与回退条件见 [sqlite-driver-evaluation.md](sqlite-driver-evaluation.md)。

### MCP 生态跟进

- [x] **N1. TinyFish Search/Fetch REST provider（2026-10-24 拍板并落地）**
  免费额度：搜索 12000 次/天（30 req/min）、fetch 1000 URL/天（150 URL/min，按成功 URL 计数），00:00 UTC 重置；仅 Key 档无匿名档。`pkg/search/provider/tinyfish.go`：GET `api.search.tinyfish.ai`（X-API-Key）+ POST `api.fetch.tinyfish.ai`；接入 apipool/hybrid 供应商池与 source switch（`tinyfish.enabled`）；fetch 能力接入 cleanfetch 远端抓取链。国内直连实测 200（1.8s），无需代理。
- [x] **N2. Keenable Search/Fetch REST provider（拍板并落地，测试 Key 实测通过）**
  免费 10 req/s；keyed 端点 + public 免 Key 端点（X-Keenable-Title，按 IP 限流不耗 credits，anysearch 匿名档同模式）。POST `api.keenable.ai/v1/search`（`mode: pro`、`max_results` 1-50）+ GET `/v1/fetch`（仅索引页，`live=true` 实抓）；接入供应商池、source switch（`keenable.enabled`）与 cleanfetch 远端抓取链；public 档默认不自动参与 hybrid（`PublicTierOptedIn`）。国内直连实测 200（3.0s）。
- [x] **N3. cleanfetch 远端抓取链扩展（拍板并落地；v3.10.3 顺序反转）**
  `fetch_mode` 非 off 时远端链按「mcphub 托管 MCP（会渲染 JS）→ 供应商 fetch API（TinyFish/Keenable）→ 本地 webfetch/Jina」顺序级联；`fetchPageWithFallback` 改链式逐级失败切换。初版把供应商 fetch API 排在前面（理由：优先消耗按 URL 计数的免费额度），实测其对客户端渲染页面只返回应用外壳（TinyFish 对 open.spotify.com 返回 56 字符空壳），而 `tryRemote` 取第一个非空结果即返回，等于把渲染能力挡在门外，故反转。
- [x] **N4. `search_history` FTS5 查询史工具（拍板并落地）**：`pkg/history` SQLite FTS5 虚表 + 触发器同步；独立保留期默认 30 天可配，每小时后台清理；MCP 只读工具 `search_history`（query/limit/offset）；**独立配置开关** `search_history.enabled` 默认关闭（不建库、不注册工具）；隐私红线：只存 query 与结果快照，不含密钥、不出网。
- [x] **N5. 输出契约测试（拍板并落地）**：`pkg/search/core/contract_test.go` 固化字段顺序、「空结果≠合法输入隐藏该行」、易变字段集中在 ProvenanceHeader；不改 ProvenanceHeader 置顶设计。
- [x] **N6. quota 多供应商额度感知（拍板并落地，2026-10-24 真机实测）**：仅接入有官方用量端点的供应商——TinyFish 接入 `pkg/quota`：官方 `GET api.search.tinyfish.ai/usage` 与 `api.fetch.tinyfish.ai/usage`（X-API-Key），`limit=1 + start_after=当日 00:00 UTC` 直读响应 `total`（真机实测 total 随过滤条件返回，无需翻页聚合），免费档上限按官方文档取值（搜索 12000/天、fetch 1000/天）；搜索主指标不受 fetch 查询失败影响，官方查询整体失败回退本地用量。智谱/Keenable 无公开用量端点不探测。
- [x] ~~智谱 webSearchPrime mcphub preset~~ **评审后不做**：调用会消耗 GLM Coding Plan 套餐额度，与零增量额度定位冲突（已从分支历史整体撤出）。
- [ ] **N7. GitHub 站点接入 + Reddit 整线放弃（2026-10-24 落地）**
  - **GitHub（落地）**：`pkg/search/engine/github` REST API 引擎——`api.github.com` 国内直连可达（无需代理）；零 Key 匿名档 search 10/min + PAT 提额 30/min（token 轮转 + 429/403 冷却，Retry-After / x-ratelimit-reset 双来源）；`github.enabled` 默认关闭（wikipedia 同口径），参与 engine/hybrid/mcphub。cleanfetch 站点特判：`pkg/fetch/sitefetch` 对 `github.com/<owner>/<repo>` 改走 API（元数据 + README raw），`blob` 页转 raw.githubusercontent 直取源文件（不耗 API 配额），token 与引擎同批（`github.api_key` / `token_list`，env `GITHUB_TOKEN`）。github.com HTML 是 JS 渲染抓不到，API 是唯一正道；code search 要求认证不做。
  - **Reddit（评审后不做，2026-10-24 用户拍板）**：官方 2026-09-30 公告进入关停周期——新公共 API 申请 2026-10-31 截止、RSS 2026-11-13 全线停止支持、未注册 app 2027-01-12 移除访问、公共 Data API 2027-03 终止。原方案（OAuth script app 100 QPM 优先 + RSS 兜底）两条通道均在死线上，建在将死的 API 上不值得；引擎失败虽可软降级，但整线收益期 < 5 个月。已完成的 OAuth/auth.ts 调研结论留档：script app 注册制（reddit.com/prefs/apps 自建）、client_credentials / password grant 均无 refresh token、过期静默重取（reddit-mcp-buddy src/core/auth.ts 模式）。上游若重新开放（Devvit/付费 API 出现普适免费档）再重立项目。
- [ ] **N8. 医学/护理类免费托管 MCP 调研（2026-11-26，待拍板）**
  免费托管集中在 PubMed 文献（cyanheads 公共托管、Pipeworx 匿名 50 次/天）与 usefulapi 的临床试验/药品结构化数据（50 次/月）；护理专属免费托管未发现，NANDA/CINAHL/UpToDate 均有付费墙。完整端点、额度、探测结果与接入建议见 [medical-mcp-servers.md](medical-mcp-servers.md)。默认不进 `mcphub` 级联，先作为可选 preset 评估；OAuth 类端点只适合人工客户端。
- 原 N-llm（LLM 摘要有界 deadline）已落地，见下方归档表。

- [ ] **E1. go-sdk v1.7.0 → v1.8.0（2026-07-28 新 spec：stateless core / extensions / elicitation / sampling / tasks）**
  对本项目有实际价值的两点：
  - **sampling**：摘要借客户端模型，把"自配 LLM key 才能摘要"的门槛降为可选项；
  - **elicitation**：查询意图不明确时向用户澄清（学术搜索 engines 选择是天然场景）。
  步骤：先升 SDK 跑回归，能力按"客户端支持才启用"的门控引入，与能力边界表的谨慎风格一致。

### 可观测性与测试护栏

- [ ] **T2. 引擎解析契约与真实快照（部分落地 2026-11-19）**：`bing` 已补 2026-11-19 真实 SERP 快照；`ddg` 已补同日真实结果页快照并覆盖选择器/重定向解码/摘要提取，出口间歇性返回 HTTP 202 验证页，复采方法见 `pkg/search/engine/ddg/testdata/README.md`；`so360` 沿用真实出口 fixture；`baidu` 的 JSON 解析与 `google` 的 HTML 解析已有既有表驱动用例。**剩余**：继续补 `google` / `baidu` 真实响应快照，并为真实快照加定期线上冒烟，防住上游改版导致的静默零结果。

### DSH 生态调研衍生的改进参考（2026-11-07）

> 横向评估 DeepSeek Harness 插件市场与开源搜索 MCP 后识别的**代码侧**方向。D1 / D2 / D5 已于 2026-11-11 落地（见勾选项与说明），D3 / D8 部分落地；其余仍未拍板。参照对象最强的是 `@fffangchenghao/dsh-web-search`（8 引擎 RRF + 20-query 离线评测集 + 81 组参数扫描）、`dsh-free-search`（20+ 引擎回退）、Wigolo（本地 rerank + citation）。本项目在零 Key + 9 学术源 + 单二进制上工程深度更高，短板集中在「质量闭环」而非「功能广度」。

- [x] **D1. 离线检索质量评测集（与 T2 合并做，2026-11-11 落地；2026-11-17 扩展调优基准）**：`bench/quality` 固定 20 条中英 fixture（各 2 个预期域名 + 4 个干扰项，按两引擎不同排名回放），回放 `enhance.EnhanceResults` 输出逐 case 与聚合的 P@8 / R@8 / MRR@8；逐 case 断言命中数与首个相关结果排名，聚合门槛拦退化。零网络依赖。**2026-11-17 扩展**：`bench/tuning` 受 `fangchenghao/dsh-web-search` 公开基准启发，沿用其 MIT 回放集（20 条中英 query + 5 引擎真实快照），`searchbench` 对 RRF K、Boost 倍率、阈值、MMR、引擎权重做逐项 sweep，输出配对 bootstrap 95% CI 与 W/L/T；结论与用户自有历史调优设计见 `docs/search-quality.md`。**边界**：fixture 为固定候选集，衡量评分与排序回归，不代表真实检索召回；真实引擎 HTML fixture 仍归 T2。
- [x] **D2. 失败模型哨兵化 + 命名错误码（2026-11-11 落地）**：新增叶子包 `pkg/errcode`（`timeout` / `rate_limit` / `challenge` / `blocked` / `access_denied` / `parse` / `no_result` / `network` / `off_topic`，支持 `errors.As` 穿透与 `Message` 换文案保错误链）；`core.ClassifyFailure`、`telemetry.ClassifyErrorKind`、`mcp.isAntiBotFailure` 改为错误码优先、中英关键词兜底；`antirobot.ErrLocalRateLimit`、`provider.KeyError`、`webfetch` 的 WAF/超时/空壳分类附码；`adapter/baidu_fallback.go` 双失败用 `errcode.Message` 保留主备原因。**遗留**：尚未给所有引擎/供应商的原始错误逐点附码，关键词兜底仍参与。
- [ ] **D3. 共享 per-request 预算与 abort 传播（部分落地 2026-11-11）**：`googlenews` / `wikipedia` 已补 `ContextEngine`；`hybrid` 软超时的包装 goroutine 仍存在，`cleanfetch` 抓取链尚无统一预算对象。剩余工作集中在 `hybrid` 与 `cleanfetch`，收益与并发风险需单独评估。
- [ ] **D4. citation ID 与证据包**：现有 `result_ref` + `cleanfetch(offset/next_offset/eof)` 分段读回比参考项目的 `read_page` 更完整，值得保留；缺稳定引用 ID、source span、cited evidence pack，以及把网页正文包进 `<untrusted-web-content>` 代码标记防提示注入。dsh research 模式明确要求「给有来源的结论」。
- [x] **D5. 工具面与 server instructions（2026-11-11 落地）**：`NewMCPServer` 在 `ServerOptions.Instructions` 下发中英双语工具选择纪律（发现 / 读正文 / 查论文 / 本地文件 / 历史），说明参数默认值与作用域；调用方显式设置时尊重其值。`skills/websearch-mcp/SKILL.md` 增补「参数纪律」。长度控制在数行，避免常驻系统提示膨胀。
- [ ] **D6. 垂直源 / 官方源窄查（只做 optional action）**：对标插件有 34 垂直源与 2.5s 官方源 lookup；本项目已有 9 学术引擎与 GitHub 特判，可只补包管理 registry + 官方发布源一路，**不要全量扩面**——与「深耕不扩面」定位冲突。
- [ ] **D7. 配置分层与热重载**：`config.go` 1,863 行 / 236 字段、`config.example.yaml` 559 行，dashboard 只能改白名单、不能热重载装配。引入 preset 分层（profile → bundle → patch）比继续堆字段划算。
- [ ] **D8. 实时指标与显式 DI（部分落地 2026-11-19）**：`/metrics` 已补进程内 gauge（在飞 HTTP 请求、uptime、goroutine、堆分配、`websearch_telemetry_enabled`），控制台关闭时不再 503；工具/供应商计数已改为进程内聚合，抓取不再回读 SQLite；全仓仍无 tracing；`mcp/options.go` 的包级变量 + `ServerOption func() error` 全局装配不支持多实例；`core.ShowMeta` 已改为 `atomic.Bool`，但仍是包级全局状态。

**不跟**：Wigolo 的 1.5GB 本地模型 + 浏览器池（毁掉单二进制轻量定位）、10+ 工具面（与「客户端最多 5 工具」的省 token 设计冲突）、PTC 全套（可降维成 `search_many` 式批量 query 并发，与 E1 一起评估）。

### Awesome-MCP-ZH 搜索类调研（2026-11-17；A4 已落地）

> 来源：`yzfly/Awesome-MCP-ZH` main `dc9d5b4` 的「🔍 搜索」66 条。多数是 API 包装或垂直检索，可迁移设计集中在 You.com、ContextFetch、mcpsurfr、open-webSearch、Search1API、Zoom Search。完整证据与实测记录见本地草稿 `docs/plans/2026-11-17-awesome-mcp-zh-search-review.md`（`docs/plans/` 不入库）。

- [ ] **A1. You.com 免密 MCP 档（opt-in mcphub preset）**：`https://api.you.com/mcp?profile=free` 无鉴权，提供 `you-search` / `you-discover`，官方额度 100 次/天；实测本机直连 `api.you.com:443` 超时、经 Clash 代理 200。免费档没有 `you-contents`，cleanfetch 不能复用。落地前要先解决 mcphub 的代理策略：本机 `proxy.enabled: false` 会让现有 `proxyRequire` 直接跳过，需要独立的 `mcp_hub` 代理配置；**默认关闭，不进默认级联**。
- [ ] **A2. 段落级裁剪**：mcpsurfr / ContextFetch / Desearch 只返回与查询相关的段落；本项目已有 `fetch_top_n` + `inline_max_chars`，但抓取后仍是整页。可在 `smartsearch` 抓取后或 `cleanfetch` 增加可选 `query`，用本地词法选段（无新依赖），以 `bench/quality` 验证后再决定默认值。
- [ ] **A3. 抽取式证据包并入 D4**：ContextFetch 的 `answer` 用原文段落 + `[n]` 引用、不生成文本；与 D4 的 citation / `<untrusted-web-content>` 同向，不单独立项。
- [x] **A4. 工具级域名过滤（2026-11-17 落地）**：`smartsearch` 新增 `include_domains` / `exclude_domains`（各最多 20 条），按结果 URL host 含子域匹配，支持裸域名、`*.` 前缀与完整 URL，排除优先。hybrid 经请求级 context 在 per-engine `max_size` 截断前过滤，工具层对单引擎/回退路径幂等兜底；过滤先于 `fetch_top_n`，缓存键含归一化名单。当前不做 `domain_mode` / 路径过滤 / academic 过滤。
- [ ] **A5. MCP Sampling 并入 E1**：Secret MCP 用 `sampling/createMessage` 逐条处理，可作为 E1 的隔离设计参考，不另立项目。
- **不跟**：本地 rerank 模型（破坏纯 Go/单二进制）、站点 crawl/map、25+ 工具面、垂直源全量扩面（D6 仍只做窄查）、MCP Apps UI/OAuth/server card（本地单用户不需要）。open-webSearch 的 `FAKE_IP_CIDRS` 已核对，本项目 `isPublicIP` 与 go-webfetch 都不拦 `198.18.0.0/15`，无需等价配置。

## 已完成归档（2026-10-19）

| 项 | 落地要点 | 提交 |
|---|---|---|
| **R1** context 贯通 | 可选 `ContextSearcher` / `ContextTimeRanger` / `ContextAcademicSearcher` / `ContextDiagnosticsSearcher`，`SearchInf` 原签名不变；新配置 `smartsearch.engine_timeout_sec`（默认 10s，负数=只依赖请求死线） | `b780769` |
| **R2** 诊断 per-request | `core.DiagnosticsSearcher` 值传递，单槽降为兜底；并发请求不再互相覆盖失败清单 | `b780769` |
| **R3** 缓存并发读 | DSN 级 WAL / `busy_timeout` / `synchronous=NORMAL`，连接池 1→4；原实现只注释声明 WAL、从未执行 PRAGMA | `b780769` |
| **Q1** URL 归一化 | `antirobot.NormalizeURL`（core 转发）：scheme/host 小写、去 fragment、剥追踪参数、参数排序、去尾斜杠；接入两处 hybrid 去重键与 `DeduplicateResults` | `b780769` |
| **Q2** 守卫校准 | `guard` 遥测事件（脱敏）+ `go run ./tools/guardreplay -db <dashboard.db>` 阈值回放 | `b780769` |
| **O1** metrics 端点 | `GET /metrics` 零依赖手写 Prometheus 文本；只读脱敏，遥测未启用返回 503（2026-11-11 起进程内指标常开、不再 503，见 D8） | `b780769` |
| **T1** SSRF fuzz | 三个 Fuzz 目标覆盖 `validateURLSecurity` / `isPublicIP` / `isPrivateHostFast`，CI 跑 10s 短窗口 | `b780769` |
| **T3** CI 护栏 | `go test -race -short` 步骤 + golangci-lint v2 job（`--new-from-rev` 只拦新增代码） | `b780769` |
| **N-llm** LLM 调用有界 deadline | `llm.timeout_sec`（默认 60s，含流式全程）；调用方 ctx 更早 deadline 优先；超时按摘要失败回退原始结果。原拟「智谱 webSearchPrime mcphub preset」经评审不做——会消耗 GLM Coding Plan 套餐额度，与零增量额度定位冲突 | `01dd2fa` |

> 验证：`go build ./...`、`go vet ./...`、`go test ./...`（含网络集成）、`go test -race -short ./...`、golangci-lint（新增代码 0 issues）、actionlint 全绿；`/metrics` 已用真实二进制实机验证。

## 外部参照（2026-10 检索）

- 同类项目对比（braintrust.dev 2026-09）：Parallel / You.com / Exa / TinyFish / Firecrawl / Brave Search API / Tavily——均为 API Key 商业服务；本项目的零 Key + 反检测 + 本地文件检索（Everything）是差异位，不建议追功能广度。
- MCP 2026-07-28 spec 已由 Cloudflare MCP v2、GitHub MCP Server 跟进落地；go-sdk v1.8.0 对应就绪。
- nogon 设计借鉴（2026-11）：MCP 不可信内容边界、能力 schema、抽取器链、分页游标、契约测试/doctor/端点注册表，详见 [nogon-improvement-proposals.md](nogon-improvement-proposals.md)。
