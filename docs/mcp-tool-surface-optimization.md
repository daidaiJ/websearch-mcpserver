# MCP 工具面测量与优化方案（审计与拟议工具树）

> 基准提交：`c3c7731`（`master`）
> 审计日期：2026-12-18
> 状态：待评审；仅包含测量、问题清单与拟议方案，尚未修改实现。
> 范围：MCP `tools/list` 工具面、输入 Schema、注解、作用域过滤、服务器指令、响应大小与集成测试。

## 1. 测量方法与口径

- 在启用全部可选工具模块的配置下，通过 MCP 内存传输建立客户端会话，拉取 `tools/list` 并序列化完整结果。
- 粗略 token = JSON 字节数 ÷ 4，用于控制上下文开销；不是分词器精确计数。
- 描述长度按 Unicode 字符数统计；注解数量同时统计带 `annotations` 对象的工具数和 4 个 hint 字段总数。
- 30 天使用数据来自本仓库 `data/dashboard.db` 的 `usage_events`（`kind='tool'`）；`retries` 无独立字段，目前只有 `attempt_chain` 记录供应商尝试链。

### 1.1 当前测量结果

| 指标 | 当前值 |
|---|---:|
| 工具数 | 6 |
| `tools/list` JSON | 15,556 B |
| 粗略 token | ≈3,889 |
| 描述平均长度 | 347.5 字符 |
| 描述最大长度 | 636 字符（`academicsearch`） |
| 注解对象 / hint 字段 | 6 / 24 |
| `readOnlyHint=true` | 6 |
| `destructiveHint=true` | 0 |
| `openWorldHint=true` | 4 |
| `idempotentHint=true` | 2 |
| 根级 `anyOf` / `oneOf` | 0 |
| 根级 `additionalProperties:false` | 6 / 6 |

分工具数据：

| 工具 | 描述字符数 | 输入 Schema 字节 |
|---|---:|---:|
| `smartsearch` | 310 | 3,205 |
| `academicsearch` | 636 | 1,005 |
| `cleanfetch` | 203 | 1,121 |
| `file_search` | 282 | 2,659 |
| `pdf_parser` | 476 | 1,631 |
| `search_history` | 178 | 723 |

服务器 `instructions` 长度：

- 中文：327 字符
- 英文：702 字符

### 1.2 使用记录

- 最近 30 天：0 条工具调用事件。
- 全库仅 2 条 `kind='tool'` 事件，均为 2026-10-20 的 `client=e2e` 调用：
  - `smartsearch`：1 次成功
  - `cleanfetch`：1 次成功
- 日志目录为空，没有可用的线上工具调用日志或追踪记录。
- 因此无法按近 30 天使用量、错误率、重试次数对工具做统计排序；本方案按仓库核心工作流覆盖设计最小工具集。

## 2. 审计发现

### 2.1 命名与粒度

- 名称未统一为 `verb_noun`：`smartsearch`、`academicsearch`、`cleanfetch`、`pdf_parser`、`file_search`。
- `cleanfetch` 同时承担两项不同工作：
  - 访问外部 URL 抓取正文（`url` / `urls`）
  - 读取本地已保存结果分段（`result_ref` / `offset` / `limit`）
- `pdf_parser` 同时承担两项不同工作：
  - 解析 PDF 并写入本地 `.mineru` 解析包（`path` / `pages` / `output_dir`）
  - 用 `task_ref` 续查任务并保存已完成结果
- `smartsearch` 的 `sources=academic` 与 `academicsearch` 能力重叠，首次选择工具存在歧义。
- `query` 与 `queries` 互斥并存，Schema 无法表达互斥关系。

### 2.2 Schema 与参数

- 6 个工具根级均为严格对象：`type:"object"`、`additionalProperties:false`、无根级 `anyOf`/`oneOf`。
- 按 SDK Schema 校验路径，未知键会在 handler 之前被拒绝；仓库目前没有端到端回归测试固定该行为。
- 内部字段 `project` 出现在全部 6 个输入 Schema 中。该字段用于调用归属统计，应继续从 `X-WebSearch-Project` 请求头读取。
- 合并模式字段存在泄漏：
  - `cleanfetch` 同表暴露 `url/urls` 与 `result_ref/offset/limit`。
  - `pdf_parser` 同表暴露 `path/pages/output_dir` 与 `task_ref`。
- 可空参数使用指针类型，生成 `["null","array"]`、`["null","integer"]` 等联合类型，增加 Schema 体积。
- 工具参数中未发现密钥或令牌字段。

### 2.3 注解准确性

- 6 个工具均有注解对象，共 24 个 hint 字段。
- `pdf_parser` 当前标为 `readOnlyHint=true`，实际行为包括：
  - 写入本地 `.mineru` 解析包；
  - 保存任务状态与已完成结果；
  - 配置 MinerU / LlamaParse 时上传远端解析。
- `smartsearch` 启用搜索历史后会自动写入本地 SQLite 历史库；只读视图需要与写入行为保持一致。
- 当前没有工具设置 `destructiveHint=true`；PDF 解析链路会更新或覆盖同名 `.mineru` 包内生成文件，需要重新判定。

### 2.4 作用域与指令

- 当前仅支持全局 `auth_token`，没有静态令牌级工具集/只读范围。
- `/mcp` 不支持 `?read_only=true` 或 `?toolsets=...` 收窄参数。
- 服务器 `instructions` 固定提到 `academicsearch`、`file_search`、`search_history`，使用“若已注册”表述；当工具未启用或被过滤隐藏时，指令仍包含这些名称，违反“指令只提及可见工具”的要求。

### 2.5 描述与输出

- 描述超 250 字符：`smartsearch`、`academicsearch`、`pdf_parser`、`file_search`。
- 描述大量重复输入 Schema 已说明的参数含义和默认值。
- 输出大小边界不统一：
  - `cleanfetch` 单 URL 内联依赖行数/正文大小配置，批量可达多倍；
  - `smartsearch` 单条默认内联上限 32,768 字符，批量查询可叠加；
  - `academicsearch` 多引擎并发返回，缺少统一总预算；
  - `read_result` 已按 4,096 / 8,192 字符分段，是现有较清晰的边界。
- 输出中存在可压缩的空值/元数据样板，但安全边界所需的来源 URL、抓取时间、缓存状态等溯源字段需要保留。

## 3. 拟议工具树

目标：8 个工具，覆盖核心工作流，不含初始化/设置工具。保持不同工作分离，同时合并单条/批量等同一操作的可选模式。

### 3.1 工具清单

注解缩写：`RO`=`readOnlyHint`，`D`=`destructiveHint`，`OW`=`openWorldHint`，`Idem`=`idempotentHint`。

| 工具 | 工具集 | RO / D / OW / Idem | 输入参数 |
|---|---|---|---|
| `search_web` | `web` | `true† / false / true / false` | `queries*`（1–5 条）、`intent`、`depth`、`fetch_top_n`、`max_chars`、`time_range`、`include_domains`、`exclude_domains` |
| `search_papers` | `papers` | `true / false / true / false` | `query*`、`engines`、`time_range`、`page` |
| `fetch_url` | `web` | `true / false / true / false` | `urls*`（1–5 个） |
| `read_result` | `web`、`papers`、`pdf` | `true / false / false / true` | `result_ref*`、`offset`、`limit` |
| `search_files` | `local` | `true / false / false / true` | `query*`、`folder`、`max_results`、`page`、`sort`、`descending`、`exclude`、`min_alignment`、`match_case`、`whole_word`、`match_regex`、`match_diacritics`、`time_format` |
| `parse_pdf` | `pdf` | `false / true* / true / false` | `path*`、`pages`、`output_dir`、`wait_seconds` |
| `get_pdf_task` | `pdf` | `false / true* / true / true` | `task_ref*`、`wait_seconds` |
| `search_history` | `local` | `true / false / false / true` | `query`、`limit`、`offset` |

说明：

- `search_web` 合并原 `query` 与 `queries` 为必填 `queries` 数组，移除 `sources` 与 `project`。
- `fetch_url` 合并原 `url` 与 `urls` 为必填 `urls` 数组，移除 `result_ref/offset/limit`。
- `read_result` 独立承接保存正文的分段读取。
- `parse_pdf` 承接解析与写入，`get_pdf_task` 只承接已有任务续查；两者移除 `project`。
- `†`：`search_web` 在搜索历史关闭时为只读；启用 `search_history` 后会自动落库，此时 `readOnlyHint=false`，并从 `read_only=true` 视图隐藏。
- `*`：PDF 工具会更新或覆盖同名 `.mineru` 包内的生成文件，拟设 `destructiveHint=true`；不会删除用户原 PDF。若实现阶段确认只追加不覆盖既有包内文件，可降为 `false`。

### 3.2 描述草稿

以下草稿均低于 250 字符；英文目录同步重写。

- `search_web`：联网检索网页、新闻与文档线索，返回标题、摘要和 URL。与 `search_papers` 区分：这里覆盖通用网页。默认 `depth=balanced` 且不抓正文；仅需前 N 条正文时设 `fetch_top_n`（1–5），长正文另用 `fetch_url`。
- `search_papers`：检索学术论文并返回标题、作者、DOI、期刊、引用数和 PDF 链接。与 `search_web` 区分：这里覆盖论文与引用数据。已有 DOI 或 arXiv id 可直接作为 `query`；默认使用全部已启用引擎，可用 `engines` 缩小范围。
- `fetch_url`：抓取 1–5 个网页 URL 的正文并转为 Markdown。与 `read_result` 区分：这里访问外部 URL，默认走本地抓取链并在失败时按配置回退；大结果落盘并返回 `result_ref`，不在响应内展开全文。
- `read_result`：按 `result_ref` 读取已保存的检索或抓取正文。与 `fetch_url` 区分：这里只读本地已保存结果，不访问网络。默认每段 4096 字符、上限 8192；按 `next_offset` 续读直到 `eof`。
- `search_files`：用 Everything 索引检索本地文件名与路径，只返回元数据。与 `search_web`/`search_papers` 区分：这里查本地文件。默认每页 10 条、上限 20，用 `page` 翻页；`folder` 限定白名单内目录。
- `parse_pdf`：解析 PDF 并返回 Markdown，可传 `pages` 选页、`output_dir` 指定输出目录。与 `fetch_url` 区分：这里面向 PDF 并会写入本地 `.mineru` 解析包。MinerU 本地 PDF 省略 `pages` 时整本归档；未完成任务返回 `task_ref`。
- `get_pdf_task`：用 `parse_pdf` 返回的 `task_ref` 查询任务并保存已完成的本地解析结果。与 `parse_pdf` 区分：这里只续查已有任务，不重新提交。默认只查一次，`wait_seconds` 可设 0–1800 秒；超时保留 `task_ref`。
- `search_history`：检索本服务记录的历史查询和结果摘要，省略 `query` 返回最近记录。与 `read_result` 区分：这里返回历史索引，需要完整正文时再用 `read_result`。数据存本地 SQLite，默认保留 30 天。

### 3.3 Schema 约定

- 每个 `inputSchema` 为根级严格对象：`type:"object"`、`additionalProperties:false`，根级无 `anyOf`/`oneOf`。
- 每个工具保留一个主必填字段；`search_history` 允许全部省略以列出最近记录。
- 删除全部工具中的 `project` 参数，归属统计从 `X-WebSearch-Project` 请求头读取。
- 用普通标量替代指针类型，消除 `["null", ...]` 可空联合类型。
- 未知键在 handler 与后端调用前拒绝；工具参数不接收任何密钥。

## 4. 作用域与指令设计

### 4.1 工具集

| 工具集 | 包含工具 |
|---|---|
| `web` | `search_web`、`fetch_url`、`read_result` |
| `papers` | `search_papers`、`read_result` |
| `pdf` | `parse_pdf`、`get_pdf_task`、`read_result` |
| `local` | `search_files`、`search_history` |

### 4.2 收窄规则

- `/mcp` 支持可选查询参数 `?read_only=true` 和 `?toolsets=web,papers`。
- `read_only=true` 仅保留最终 `readOnlyHint=true` 的工具。
- `toolsets` 取所选集合的并集；未知工具集返回 400。
- 两个参数同时出现时取交集。
- 新增静态令牌配置，建议结构：`mcp_tokens: [{name, token, toolsets, read_only}]`；现有 `auth_token` 保持全量权限。
- 令牌范围与查询参数只能收窄，不能扩大。
- `tools/list`、`tools/call` 与 `instructions` 共用同一可见集合；隐藏工具调用在入口拒绝，不触及后端。
- `instructions` 按当前可见工具动态生成，只提及已注册且获准的工具。

## 5. 响应大小与输出清理

- 每次调用文本输出统一限制在 32 KiB 左右；超出部分沿用落盘机制并返回 `result_ref`。
- `read_result` 保持默认 4,096、最大 8,192 字符分段读取。
- 批量抓取与批量搜索共享单次总预算，避免多条目叠加放大。
- 去除空值与内部元数据，保留安全边界所需的来源 URL、抓取时间、缓存状态等溯源字段。
- `search_web` 批量正文、`search_papers` 多引擎结果、`parse_pdf` 长 Markdown 均受同一上限约束。

## 6. 集成测试

新增集成测试，覆盖：

1. 动态拉取 `tools/list`，每个已公布工具必须存在于测试覆盖表中，并校验没有遗漏或多出工具。
2. 对每个工具做端到端调用，覆盖 mock 搜索引擎、论文搜索、网页抓取、Everything、历史库和 PDF 后端。
3. 覆盖 `?read_only=true`、`?toolsets=...`、两者交集、非法工具集与静态令牌范围过滤。
4. 隐藏/越权工具调用被拒绝，且后端调用计数保持为 0。
5. 未知参数在调用后端前失败，后端调用计数保持为 0。
6. Schema 不变量：描述不超过 250 字符、根级无 `anyOf`/`oneOf`、无 `project`、注解齐全、工具数不超过 25、`tools/list` 不超过 6k token。
7. `instructions` 不包含当前隐藏工具的名称。
8. 超长响应被截断并返回 `result_ref`，输出不含空值样板字段。
9. 运行 `go test ./pkg/i18n/` 与 `LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8 go test -short ./...`。

工具重命名属于破坏性变更，需同步更新：

- `pkg/i18n/locales/mcp.{zh,en}.json`
- 工具注册与快照（控制中心工具列表）
- `docs/search*.md`、`docs/api*.md`、`docs/configuration*.md`、README
- `skills/websearch-mcp/SKILL.md`
- 相关测试与前端引用（如有）

## 7. 验收目标

| 指标 | 当前 | 目标 |
|---|---:|---:|
| 工具数 | 6 | 8（≤25） |
| `tools/list` token | 3,889 | ≤3,000（硬上限 6,000） |
| 描述平均长度 | 347.5 | ≤160 |
| 描述最大长度 | 636 | ≤250 |
| 注解对象 / hint 字段 | 6 / 24 | 8 / 32 |
| 根级 `anyOf`/`oneOf` | 0 | 0 |
| Schema 中 `project` | 6 | 0 |
| 隐藏/越权工具调用拦截 | 无 | 全部在入口拒绝 |

## 8. 待确认项

- 工具重命名（`smartsearch` → `search_web` 等）按破坏性变更处理，直接切换发布，不保留旧名别名。
- `parse_pdf` / `get_pdf_task` 的 `destructiveHint` 是否按“覆盖 `.mineru` 包内生成文件”设为 `true`。
- `search_web` 启用搜索历史时的 `readOnlyHint` 采用动态值（建议），还是固定为 `false`。
- 静态限定范围令牌的配置键名与结构（建议 `mcp_tokens`）。
