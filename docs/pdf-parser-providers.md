# PDF 解析多供应商：LlamaParse 接入与质量评估

状态：已实现（2026-11-29）
实现范围：`pkg/fetch/pdfocr`（供应商抽象 + 月度账本）、`pkg/fetch/llamaparse`（v2 API + Provider）、`pkg/fetch/webfetch`（路由与回退）、`mcp/tool_pdf.go`（工具入口）

## 1. 定位

LlamaParse 作为 MinerU 之外的第二云端解析供应商，默认关闭，配置 Token 后参与。它覆盖两条路径：

- 远程 PDF URL：按 `pdf_parser.ocr_providers` 顺序尝试，额度耗尽的供应商在发请求前跳过。
- 本地扫描件：本地文本库与 PDFium 都读不到文本时，按同一顺序尝试云端 OCR。

本地整本精准归档仍只走 MinerU（ZIP、图片、断点续传）；LlamaParse 只返回 Markdown，不参与归档产物。默认顺序是 `mineru → llamaparse`，把 `llamaparse` 放第一即可优先使用 LlamaParse。

## 2. 能力与成本

| 项 | LlamaParse |
|---|---|
| 免费档 | 10,000 credits/月，组织级共享，月底清零 |
| 并发 | 免费档 5 个 Parse 任务 |
| 每页 credits | `fast` 1、`cost_effective` 3、`agentic` 10、`agentic_plus` 25 |
| 缓存 | 相同请求 48 小时内命中缓存不计费 |
| 单任务限制 | 512MB、10,000 页、130+ 格式 |
| 远程输入 | `POST /api/v2/parse`，`source_url` 或 `file_id` 二选一 |
| 本地输入 | `POST /api/v2/parse/upload`，multipart `file` + `configuration` JSON |
| 结果 | `GET /api/v2/parse/{job_id}?expand=markdown,usage`，Markdown 在顶层 `markdown.pages[]` |
| 版本 | v2 必填 `tier` + `version`；生产建议固定日期版本 |

按 `max_pages` 默认 20 页/次折算：

| 档位 | credits/页 | 10K 免费≈页数 | 20 页/次≈调用次数 |
|---|---:|---:|---:|
| `fast` | 1 | 10,000 | 500 |
| `cost_effective` | 3 | ~3,333 | ~166 |
| `agentic` | 10 | 1,000 | 50 |
| `agentic_plus` | 25 | 400 | 20 |

MinerU 官方免费档为每天 1,000 页最高优先级，超出后进入低优先级队列；项目早期的“2,000 页/天”注释已过时。

## 3. Golden case 质量对照（2026-11-29）

三个小样本，覆盖数字版中文、扫描版中文、英文双栏论文；每个样本检查 25 个关键事实/结构点。

| 样本 | LlamaParse Fast | LlamaParse CE | MinerU Flash（Agent） | MinerU VLM（精准） | 本地 OCRia-nano + LiteParse |
|---|---|---|---|---|---|
| 中文数字版（1 页，表格+公式+页眉页脚） | 25/25；表头行丢失，页眉页脚保留 | 25/25；5/5 表头单元格，LaTeX 公式，页眉页脚移除；多出 1 个伪标题 | 25/25；表头塌成 1 格，数字被拆开（`135. 2`） | 25/25；表头与公式正确，页眉页脚移除 | 25/25；Markdown 表格 5/5，公式被拍平但内容正确 |
| 中文扫描件（同页 200 DPI 灰度） | 10/25；中文乱码，只剩数字/表格值，不可用 | 25/25；与数字版输出几乎一致，最佳 | 24/25；`×_i` OCR 错误，表头塌陷 | 25/25；表格/公式正确，轻微标点问题 | 21/25；章节号丢失，公式损坏（`W1%x1`），表格数字带空格 |
| 英文 BERT 论文 5–6 页（双栏、图、公式） | 文本/表格可用；图注变正文，`P_i` 公式损坏，无版面理解 | 结构最佳；两行表头与计数分离，LaTeX 公式，下标保留，图 2 重建为 HTML 表 | 表格/公式正确；计数并入表头 | 表格/公式正确；正文丢失 `BERT_BASE` 下标，图片为占位 | token 召回最高；图 2 误判为宽表并重复，`P_i` 公式损坏 |

结论：

- `cost_effective` 是质量与成本的平衡点，扫描件和英文论文均达到可用/最佳；`fast` 只适合数字版纯文本，扫描件不可用。
- MinerU VLM 与 LlamaParse CE 质量接近；MinerU Flash 便宜但有表头与数字间距问题。
- 本地 nano 在干净扫描件上可用但结构不稳，且把图误判为表；适合离线兜底，不适合作为默认。
- CE 每页 3 credits，10K 免费档约 3,333 页/月；作为 MinerU 的兜底足够。

### 3.1 延迟与成本

| 管线 | 单文档延迟 | 成本 |
|---|---|---|
| LlamaParse Fast | 1.4–4.3s | 1 credit/页 |
| LlamaParse CE | 4.3–5.0s | 3 credits/页；PAYG $4.50/1k 页 |
| MinerU Flash | 6.5–7.4s | 免费、无 Token，≤10MB/20 页，仅 Markdown |
| MinerU VLM | 9.1–24.5s | 1,000 页/天优先额度，≤200MB/200 页 |
| 本地 OCRia-nano | 0.6–1.4s/文档，OCR 约 0.4–0.7s/页 | 零边际成本，模型 60–75MB |

### 3.2 本地 OCRia-nano / LiteParse 结论

本地 nano 的收益是零成本、离线、低延迟；代价是结构识别不稳、图/公式误判，以及许可证限制：OCRia-nano 使用修改版 Open RAIL-M，组织收入/融资低于 $2M 可免费使用，但任何与 LlamaParse/LlamaCloud 竞争的文档解析/OCR/抽取产品必须商用授权。本项目因此不做内置默认后端，只保留“可选离线 sidecar”路线；纯 Go 主程序不引入 ONNX 运行时。

## 4. 国内直连访问性（不走代理）

2026-11-29 实测 `api.cloud.llamaindex.ai`：

| 场景 | 结果 |
|---|---|
| DNS/TCP/TLS | 可用，TLS 握手 2.1–3.5s；未认证 GET 3.4–3.8s 返回 401/404 |
| 40KB 中文单页 CE | 2.7s，3 credits |
| 194KB 三页 CE | 6.9s，9 credits |
| 3.7MB 扫描件 CE | 3.1s，3 credits |
| 9.7MB 字体膨胀 PDF CE（直连） | 首次连接被重置（WinError 10053）；重试约 95s 完成 |
| 9.7MB 同上（系统代理） | 4.9s 完成 |

结论：常规大小文件可直连；大文件上传链路不稳定，建议走系统代理。实现沿用现有 `proxyURL` / `cleanfetch.use_system_proxy`，没有单独硬编码代理。

## 5. 接口抽象与路由

```text
pkg/fetch/pdfocr
  Provider: Name / Available / SupportsFile / SupportsURL / ParseFile / ParseURL / Status
  Manager: 按顺序跳过不可用（未配置、鉴权失败、本月额度耗尽）的供应商；
           请求失败自动尝试下一个；最终错误 errors.Join，保留各供应商哨兵错误
```

- `pkg/fetch/webfetch/ocr_provider.go`：MinerU 适配器，包装现有客户端，不改 `pkg/fetch/mineru` 接口。
- `pkg/fetch/llamaparse`：v2 REST 客户端 + `pdfocr.Provider`。
- `ParseEngine` 取值：`mineru-ocr`、`mineru-remote`、`llamaparse-ocr`、`llamaparse-remote`。
- MinerU 的 `ErrPageLimit` / `ErrRemoteURLRejected` 经 Manager 包装后仍可 `errors.Is`，上层继续走 qpdf 裁切分批。
- 远程大小上限取可用供应商的最大值：MinerU 200MB、LlamaParse 512MB；超限由上游返回 413，再由 Manager 尝试下一家或回退文本。

### 5.1 多供应商负载路由策略评估

| 策略 | 优点 | 问题 | 结论 |
|---|---|---|---|
| 配置优先级（当前默认） | 可预测、成本可控、用户可按质量/成本调整 | 需要用户理解两家差异 | **采用为基线** |
| 轮询 / 加权轮询 | 负载均摊 | 两家计费与额度模型不同；LlamaParse 按页扣 credits，MinerU 免费但有日页数上限；轮询会无谓消耗付费额度 | 不采用 |
| 成本优先（免费供应商优先） | 最大化免费额度 | MinerU 免费额度耗尽后仍会尝试并失败；扫描件质量低于 CE | 作为默认顺序的配置建议 |
| 质量优先（LlamaParse 优先） | 扫描件/复杂版面质量最好 | 每页 3 credits，10K 免费档约 3,333 页 | 作为扫描件密集场景的可选顺序 |
| 健康/额度感知 | 避免反复打已限流或已耗尽的供应商 | 需要错误分类与短期状态 | **叠加在优先级上采用** |

最终策略是“**配置优先级 + 能力/额度过滤 + 短期熔断**”：

1. 按 `ocr_providers` 顺序选第一个支持当前输入（本地文件/远程 URL）的供应商。
2. 未配置 Token、被 401 禁用、本月 credits 耗尽的供应商在发请求前跳过。
3. 429 冷却 60 秒；5xx、轮询网络错误、任务等待超时冷却 30 秒；401 禁用该客户端（需改配置/重启恢复），路由侧同时冷却 10 分钟。冷却期内不发请求，直接尝试下一家。
4. 冷却只影响路由，不改变错误归因；最终错误仍保留“限流/额度/体积/服务端慢”的分类。

推荐配置：

- 默认/成本优先：`ocr_providers: ["mineru", "llamaparse"]`，MinerU 承担主力，LlamaParse 兜底。
- 扫描件质量优先：`["llamaparse", "mineru"]`，CE 先处理，MinerU 兜底免费额度。
- 大文件为主（>200MB）：LlamaParse 优先，避免 MinerU 先上传再被 413 拒绝。

不做自动“按文件体积/页数预测质量”的动态路由：扫描件与数字版在解析前无法可靠区分，误判会把付费额度花在纯文本 PDF 上；把选择权留给配置顺序更稳妥。

## 6. 月度额度账本

实现位于 `pkg/fetch/pdfocr/quota.go`：

- 状态 JSON `{month, used, exhausted}`，按 UTC 自然月重置，0600 原子写入。
- 默认路径 `data/llamaparse-quota.json`，同路径在进程内共享；重启后先 load 再 roll，不会把旧账本清零。
- 用户通过 `pdf_parser.llamaparse.monthly_credits` 自设上限：省略 = 10,000（免费档）；`0` 或负数 = 不限制（显式承担超额费用）。
- 提交前 `Reserve(estimated_pages * credits_per_page + reserve_credits)`；`estimated_pages` 取 `len(pages)`，否则 `max_pages`，都省略时按 20 页保守估算。
- 成功后用 `job.usage.credits` 结算；实际值缺失时按返回页数 × 档位单价。请求失败全额退回预留。
- 402、或任务失败消息含 credit/quota 时，将账本标记为 `exhausted`；该供应商在下次请求前被跳过，直到下个 UTC 月。购买 credits 后如需本月立即恢复，停服删除 `state_path` 再启动。

获取 LlamaParse Key：打开 [LlamaCloud](https://cloud.llamaindex.ai/) 登录 → 左侧 **API Key** → **Generate New Key** → 输入名称 → **Create new key**。Key 写入 `pdf_parser.llamaparse.token`，或设置 `LLAMA_CLOUD_API_KEY` / `LLAMAPARSE_TOKEN`。Token 缺失或 401 时，错误文本会附带这条指引。

配置：

```yaml
pdf_parser:
  ocr_providers: ["mineru", "llamaparse"]  # 可改为 ["llamaparse", "mineru"]
  llamaparse:
    token: ""                 # 或 LLAMA_CLOUD_API_KEY / LLAMAPARSE_TOKEN
    tier: "cost_effective"    # fast / cost_effective / agentic / agentic_plus
    version: "latest"
    monthly_credits: 10000    # 用户自设；0 或负数 = 不限制
    reserve_credits: 0
    state_path: ""            # 空 = data/llamaparse-quota.json
    remote_pdf: true
    disable_cache: false
    timeout_sec: 180          # 单次 HTTP 请求超时
    max_wait_sec: 600         # 单任务最长等待
```

## 7. 错误归因

| 上游/本地结果 | 处理与错误 |
|---|---|
| 本地月额度不足 | 不发请求，`pdfocr.ErrQuotaExhausted`，错误含已用/上限/重置日期 |
| 401/403 | 禁用该客户端（进程内），`llamaparse.ErrAuth`，尝试下一供应商 |
| 402 / job FAILED 含 credit、quota | `ErrQuotaExhausted`，标记本地账本耗尽，不重试 |
| 429 | `ErrRateLimited`，错误带 `Retry-After`，不进入长冷却 |
| 413 | `ErrFileTooLarge`，错误带文件体积，尝试下一供应商/文本回退 |
| 上传请求超时 | `ErrUploadTimeout`，带文件体积与 `timeout_sec`，归因为上传链路或体积 |
| 上传连接重置/其他传输错误 | `ErrUploadFailed`，带文件体积，归因为体积/网络链路 |
| 任务受理后超过 `max_wait_sec` | `ErrJobTimeout`，归因为服务端处理慢，上传与提交已成功 |
| 状态查询单次超时 | `ErrPollFailed`，归因为状态接口或网络慢 |
| 5xx | `ErrService`，有限重试后回退 |
| job FAILED 其他消息 | 任务失败，保留脱敏后的上游消息 |

病态 PDF（例如异常大的字体嵌入）不做事先压缩门槛：直接上传，让上游用 413/超时/处理时长给出判定；错误文本同时带体积与阶段，便于区分“body 过大/上传链路”与“服务端慢”。

## 8. 安全与数据边界

- 远程 `source_url` 由 LlamaCloud 抓取；本地 SSRF 防护只约束提交前的 URL 选择。需要鉴权、内网或来源不明的 PDF 应下载后上传。
- 本地文件上传会把内容送到 LlamaCloud。官方称缓存 48 小时后永久删除；敏感文件可用 `disable_cache: true`，但会失去缓存免费额度。
- 错误摘要经 `pkg/redact` 脱敏后写入日志或 telemetry，避免 key 出现在错误文本里。
- 密钥值不出现在任何 HTTP 响应。

## 9. 非目标

- 不做 LlamaParse 本地整本归档；ZIP、图片和断点继续由 MinerU 提供。
- 不做 LiteParse/OCRia-nano 内置 sidecar（见 3.2）。
- 不做供应商 round-robin；按页计费且输出形态不同，并发打多家会浪费额度并产生不一致结果。
- 不做“探测任务”预检额度；使用本地账本 + 402 兜底，避免探测本身消耗 credits。

## 10. 验证与待办

已实现单测：

- `pkg/fetch/pdfocr`：Manager 顺序/回退/跳过/取消；月度账本预留、结算、退款、耗尽、跨月重置、共享与持久化。
- `pkg/fetch/llamaparse`：multipart 配置与 page_ranges、Markdown 提取、实际 credits 结算、本地额度拦截、402/401/413/429、job 超时与失败归因。

待真机长期验证：

- 9.7MB 以上病态 PDF 在直连与代理下的稳定性、上传耗时分布。
- 429 与 5 并发的真实账号表现。
- `job.usage.credits` 从 `null` 到实际值的延迟窗口。
- 真实扫描件批量下的 CE 质量与月度额度消耗曲线。

## 11. 参考

- LlamaParse 定价：https://www.llamaindex.ai/pricing
- LlamaParse 计费与额度：https://developers.llamaindex.ai/llamaparse/general/billing/
- LlamaParse REST API：https://developers.llamaindex.ai/llamaparse/parse/guides/api-reference/
- LlamaParse 限制：https://developers.llamaindex.ai/llamaparse/general/limitations/
- OCRia-nano：https://huggingface.co/llamaindex/OCRia-nano-1
- LiteParse：https://github.com/run-llama/liteparse
- 代码：`pkg/fetch/pdfocr/`、`pkg/fetch/llamaparse/`、`pkg/fetch/webfetch/ocr_provider.go`
