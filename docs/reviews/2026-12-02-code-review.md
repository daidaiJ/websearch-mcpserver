# 代码评审记录：安全与并发重点（2026-12-02）

> 评审对象：`websearch-mcpserver` master @ `3a0e759`
> 评审日期：2026-12-02
> 评审方式：`grok2` headless（Responses 后端、read-only sandbox、无 subagent、禁用 web search）；仓库内容与远程内容按不可信数据处理。
> 覆盖范围：`pkg/config`、`pkg/dashboard`、`pkg/fetch/webfetch`、`pkg/proxy`、`mcp/security.go`、`pkg/fetch/temporary_outputs.go`。
> 未覆盖：`pkg/search/hybrid`、`apipool`、`provider/keypool`、`pkg/cache`、`pkg/quota`、`pkg/daemon`、`mcp/server` 及各工具参数校验。
> 可信度说明：本文为 AI 评审记录，P1 项已抽查源码；行号以 `3a0e759` 为准，修复前请结合当前代码复核。本文不是已批准的设计或排期，落地状态见 `docs/optimization-roadmap.md` 的「2026-12-02 代码评审发现」小节。

## 结论摘要

本轮未发现 P0：配置、凭据、重启等写端点都要求管理员口令，未看到可远程直接触发的认证绕过或命令执行。发现 4 条 P1、8 条 P2，集中在 Dashboard 写授权、SSRF 网段策略、HTTP 重试语义、PDF 解析资源治理和凭据文件生命周期。

## P1

**P1-1 `pkg/dashboard/handler.go:107-133`（`registerRoutes` 的 `localAction`）+ `:450-471`（`localActionAccess`）**
- 问题：`/__admin/api/cache/clear`、`/history/clear`、`/fetchdata/clear`、`/quotas/refresh`、`/sources/cooldowns/release` 与 diagnostics 只经过 `authorizeLocalAction`，不会校验管理员口令；`RegisterWithReadGuard` 给这些路由传入的是恒等 `runtimeGuard`，AuthToken 的 `guard` 也被跳过。授权只按 `RemoteAddr` 判断 loopback 或命中 `write_allowed_networks`；`localActionOrigins.Check` 只约束带 Origin 的浏览器跨源请求，非浏览器客户端不带 Origin 即可通过。
- 影响：任何本机进程都能免密清空缓存与搜索历史、释放上游冷却；Dashboard 放在同机反向代理后时，远端请求的 `RemoteAddr` 都是 `127.0.0.1`，等于把这组破坏性接口开放给整个内网。
- 修复：这组路由统一要求管理员口令或独立管理 token；增加显式 `trusted_proxies`，只有来自受信代理的请求才读取转发头判定来源；文档中标注 `write_allowed_networks` 同时授予免密维护权限。

**P1-2 `mcp/security.go:71-73`（`isPublicIP`）+ `:97-113`（`publicDownloadIPs`）**
- 问题：`isPublicIP` 只排除 loopback、private、link-local 和两个固定 metadata 地址，`100.64.0.0/10`（CGNAT）按公网放行；`publicDownloadIPs` 与 `cropDialContext` 复用它，因此 `http://100.100.100.200/...`（阿里云 metadata）能通过预检并在 PDF 下载/裁切路径真实建连。依赖的 go-webfetch v0.3.0 在 `guard/ssrf.go` 里明确拦截 CGNAT，MCP 层比库层更宽松。
- 影响：持 PDF 工具调用权的客户端可对内网 CGNAT 段和云元数据端点发起请求、探测内部服务；若结果随后进入 MinerU 上传路径，取回内容还会外发第三方服务。
- 修复：把网段策略收敛到一个函数，拒绝 `0.0.0.0/8`、`100.64/10`、`192.0.0.0/24`、`198.18/15`、`240/4`、IPv6 ULA 等，`isPublicIP`、`validateURLSecurity`、`publicDownloadIPs` 共用；补表驱动测试覆盖 `100.100.100.200` 和 `100.64.0.1`。

**P1-3 `pkg/proxy/proxy.go:159-187`（`retryTransport.RoundTrip`）**
- 问题：收到 429 后直接 `inner.RoundTrip(req)` 重放同一个 `*http.Request`，而 `req.Body` 已被第一次尝试读完并关闭，`ContentLength` 仍非零，第二次请求会以空 body 发出或返回 `ContentLength=N with Body length 0`。等待用 `time.Sleep(wait)`，不响应 `req.Context()` 取消。
- 影响：所有经 `NewDynamicHTTPClient` 的 POST 上游（搜索、OCR、LLM 的 JSON 请求）在 429 时的自动重试实际失效，错误被归类为网络错误；已取消的请求仍占用 goroutine 最多 5 秒。
- 修复：重试前用 `req.GetBody` 重建 body，`GetBody == nil` 时不重试；等待改为 `select` 同时监听 `time.After` 与 `req.Context().Done()`；只对幂等请求重试。

**P1-4 `pkg/fetch/webfetch/pdf_guard.go:56-100`（`parsePDFFileGuarded`）**
- 问题：超时或堆预算超限时只让调用方返回，解析 goroutine 没有取消手段，继续在后台分配内存、占用 CPU。堆检查在调用方执行，真正分配的是被检查的 goroutine，`initial.HeapAlloc+64MB` 只能决定「放弃等待」，拦不住继续增长。
- 影响：单个恶意或畸形 PDF 超时后仍可能把堆推到 OOM，并发多个时进程被杀，guard 的设计目标落空；20ms 一次的 `runtime.ReadMemStats` 会频繁触发 stop-the-world，高并发下放大延迟。
- 修复：把解析放进可 kill 的子进程，或在库层接入 context 取消与 `debug.SetMemoryLimit`；堆检查改为自适应采样（如 200ms）并区分并发抓取造成的全局增长；暴露仍在运行的解析 goroutine 数。

## P2

**P2-1 `mcp/security.go:129-140`（`pdfDownloadTransport.RoundTrip` 代理分支）**
- 问题：每个请求新建 `http.Transport`，设置 `DisableKeepAlives: true` 并 `defer CloseIdleConnections()`，且只取 `addrs[0]` 建连。
- 影响：批量 PDF 抓取时每条请求重新 TCP/TLS 握手，连接与文件描述符抖动；首个 A 记录不可达即失败，其它可用记录被忽略。
- 修复：按 client 复用一个 transport 并保留连接池；对解析出的多个公网 IP 依次尝试，全部失败再报错。

**P2-2 `mcp/security.go:356-390`（`headCheckWithLimit`）**
- 问题：大小预检只读 `Content-Length`；头缺失、无法解析、服务端谎报或分块传输时一律放行，HEAD 失败也放行。
- 影响：10MB 预检可被绕过，完整下载的大小约束退化为下游引擎与 `saveLimitedPDF` 各自为政，不同路径的上限可能不一致。
- 修复：预检失败时降级为带 `io.LimitReader` 的首字节探测，或把 `maxBytes` 统一强制在下载层；限制值从同一配置项读取。

**P2-3 `mcp/security.go:55-61`（`validateURLSecurity` 的 DNS 分支）**
- 问题：DNS 解析失败时返回 `nil`（fail-open），注释说明是为了不阻断临时 DNS 故障。
- 影响：解析失败时预检失去防护作用，安全性完全依赖 `cropDialContext` 的连接时校验；将来任何复用该函数但使用普通 dialer 的客户端会直接变成 SSRF。
- 修复：解析失败返回可重试的明确错误，由上层决定是否放行；或拆成 `CheckURL`（格式）与 `ResolveAndCheck`（安全）两个 API，避免误用 fail-open 版本。

**P2-4 `pkg/fetch/webfetch/webfetch.go:240-252`、`:350`**
- 问题：`rawURL` 原样写入日志，包含 query string；这条路径未接入 `pkg/redact`。
- 影响：带签名或临时 token 的 URL（S3、OSS、分享链接）落盘到 `websearch.log`，日志被收集或转发时泄露凭证。
- 修复：日志只记录 scheme+host+path，query 以 `?…` 代替；或按敏感参数名（`token`、`sig`、`key`、`X-Amz-*`）脱敏。

**P2-5 `pkg/dashboard/credentials.go:157-185`（`replaceCredentialFile`）**
- 问题：每次保存都把旧文件完整复制到 `dashboard-secrets-backups/`，该路径内未见数量或时间上限，也没有清理入口。
- 影响：备份目录随编辑次数持续增长，长期保留历史上所有 API Key 与管理员口令配置，磁盘占用与泄露面线性上升。
- 修复：保留最近 N 份或按 TTL 清理，保存时顺带删除最旧备份；目录与文件保持 0700/0600，并在设置页显示备份数量。

**P2-6 `pkg/dashboard/handler.go:99-110` + `pkg/config/config.go:1350-1366`（`VerifyAdminPassword`）**
- 问题：口令通过 `X-Admin-Password` 头校验，没有失败计数、退避或锁定；明文分支的 `subtle.ConstantTimeCompare` 在长度不同时立即返回，泄露口令长度。
- 影响：能访问 Dashboard 的对端（含 `write_allowed_networks` 放行的网段）可以高速在线爆破；长度侧信道降低猜测成本。
- 修复：优先只支持 SHA-256 配置并迁移；按来源 IP 做令牌桶或指数退避；先对输入做定长哈希再比较，消除长度差异。

**P2-7 `pkg/config/credential_overlay.go:122-140`（`applyDashboardSecretsAt`）**
- 问题：任一字段解析失败（未知字段、含换行的 value、重复 ID）都会直接 `return`，整个 overlay 被丢弃，且没有日志。
- 影响：用户在控制台保存后重启，所有 API 密钥同时「消失」，搜索回退到引擎模式；控制台只显示未配置，排查成本高。
- 修复：按 provider 独立解析，坏字段跳过并记录 warn；或启动时返回错误让进程明确失败；错误信息带上具体字段名。

**P2-8 `pkg/config/config.go:1679-1696`（`Load` 的配置查找顺序）**
- 问题：`v.AddConfigPath(".")` 排在可执行文件目录之前，CWD 里的 `config.yaml` 优先于安装目录的配置。
- 影响：从被投毒目录启动（下载目录、项目仓库、快捷方式工作目录）会加载攻击者的配置；攻击者可通过 `proxy.url` 劫持上游请求、通过 `dashboard.secrets_path` 指向任意 JSON 读取本地文件、通过 `dashboard.admin_password` 接管控制台。
- 修复：优先使用 exe 目录或用户配置目录，CWD 只在显式 `--config`/`WEBSEARCH_CONFIG` 时使用；启动时打印实际加载路径，来源为 CWD 时给出警告。

## 检查过、未发现明显问题的位置

- `pkg/fetch/temporary_outputs.go`：用 `os.OpenRoot` 加逐级 `Lstat` 身份比对防止 junction/symlink 逃逸，只处理文件名白名单内的普通文件，路径拼接没有发现问题。
- `pkg/dashboard` 的锁顺序：`editCredential` 先取 `settingsMu`（`validateCredentialPaths`）再取 `credentialsMu`，`settingsFileView` 只取 `settingsMu`，没有反向获取，未发现死锁路径。
- 凭据读取视图：`CredentialEditor.View` 只输出随机 slot ID、label、source 与计数，密钥值不进入 JSON，`WEBSEARCH_TOKEN` 被标记为只读。

## 建议落地顺序

1. **P1-2 SSRF 网段收敛**：安全影响最大，先统一网段表并补 `100.64/10` / metadata 测试。
2. **P1-1 Dashboard 维护接口授权**：把免密 local action 改为显式管理 token/口令，补 `trusted_proxies`。
3. **P1-3 429 重试语义**：用 `GetBody` 重建请求体，等待接入 context；影响所有 POST 上游。
4. **P1-4 PDF guard**：优先做可取消/可 kill 的隔离，再调采样频率。
5. **P2-8 配置查找顺序**：与启动安全相关，建议与 P1-1 一起处理。
6. 其余 P2 按维护成本排期。

## 评审边界

本轮是聚焦评审，不是全仓审计。`pkg/search/hybrid`、`apipool`、`provider/keypool`、`pkg/cache`、`pkg/quota`、`pkg/daemon` 与 `mcp/server` 的工具参数校验未在 turn 预算内读完，因此本文的「未发现 P0」仅限已覆盖区域。后续如做第二轮，应优先补这些并发与协议边界。
