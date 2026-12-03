# cleanfetch 本地 HTML 提取评估：X Article Golden Case

> 测试对象：X Article《Sandboxes from 0 to 1》浏览器保存页（本地 HTML，1,315,312 bytes，SHA-256 `391e988d36920080080b7d0f7fb3abed69cbe7a252ed81a8a0b0f5712c86c275`）。
> 来源：`https://x.com/heman10x/status/2127188624735457667`
> 测试时间：2026-12-01；工具：`github.com/daidaiJ/go-webfetch` 本地工作树 `c992aec`（对应 `v0.3.0` 依赖线）的 `parse.ProcessHTML`。
> 结论：**库层可以**从本地 HTML 直接提取 Markdown（29,522 字符 / 245 行）；**`cleanfetch` 工具当前不能**接收本地输入（只允许 http/https，且拦截内网地址）。输出是全文清洗结果，**不是“精简版”**；X Article 的章节标题与部分链接文字会丢失。

---

## 0. 结论表

| 问题 | 结论 |
|---|---|
| 本地 HTML 能走 `parse.ProcessHTML` 吗 | 能。正文、发布时间、术语表、代码关键词都在 |
| 能走 MCP `cleanfetch` 工具吗 | 当前不能。`file://` 被协议校验拒绝；`http://127.0.0.1` 被 SSRF 预检拒绝 |
| 只上传正文容器（一部分）可行吗 | 可行。只传 `article[data-testid="twitterArticleReadView"]` 也能提取 29,030 字符；补标题 class 适配后保留 13 个章节标题 |
| 输出是“md 精简版”吗 | 不是。全文约 29.5k 字符，仍带“文章 / 对话”导航和图片链接 |
| 作为 golden case 有价值吗 | 有。它同时暴露 X Article 标题丢失、链接文字丢失和本地输入缺口 |
| 需要改代码吗 | 本轮只记录评估与改造建议，不改 `cleanfetch` / `go-webfetch` |

---

## 1. 输入与复现

### 1.1 输入

| 项 | 值 |
|---|---|
| 文件 | `X 上的 Hemant：“Sandboxes from 0 to 1” _ X.html` |
| 大小 | 1,315,312 bytes |
| SHA-256 | `391e988d36920080080b7d0f7fb3abed69cbe7a252ed81a8a0b0f5712c86c275` |
| 来源 URL | `https://x.com/heman10x/status/2127188624735457667` |
| 页面标题 | `X 上的 Hemant：“Sandboxes from 0 to 1” / X`（`<title>` 与 `og:title` 相同） |
| 正文容器 | `div[data-testid="twitterArticleReadView"]` → `div[data-testid="longformRichTextComponent"]` |
| 文章标题 | `div[data-testid="twitter-article-title"]`，纯文本 `Sandboxes from 0 to 1`，不是 `<h1>` |
| 正文块 | Draft.js 的 `div.longform-unstyled`、`h2.longform-header-two`、`div.longform-unordered-list-item` 等 |

保存页保留了完整的页面 HTML，包括脚本、样式和页面 chrome，符合“整页 dump”样本的约定。

### 1.2 复现程序

```go
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/daidaiJ/go-webfetch/parse"
)

func main() {
	const htmlPath = `C:\path\to\x-sandboxes.html`
	const sourceURL = "https://x.com/heman10x/status/2127188624735457667"

	b, err := os.ReadFile(htmlPath)
	if err != nil {
		panic(err)
	}
	r, err := parse.ProcessHTML(context.Background(), string(b), sourceURL)
	if err != nil {
		panic(err)
	}
	fmt.Printf("title=%q\nbyline=%q\npublished=%v\nchars=%d lines=%d\npre=%d/%d/%d table_headers_promoted=%d title_injected=%v\n",
		r.Title, r.Byline, r.PublishedTime,
		len(r.Markdown), len(strings.Split(r.Markdown, "\n")),
		r.PreBlocksInput, r.PreBlocksRestored, r.PreBlocksLost,
		r.TableHeadersPromoted, r.TitleInjected)
	if err := os.WriteFile("sandboxes.md", []byte(r.Markdown), 0o644); err != nil {
		panic(err)
	}
}
```

`go.mod` 指向本地 `go-webfetch`：

```text
require github.com/daidaiJ/go-webfetch v0.0.0

replace github.com/daidaiJ/go-webfetch => D:/pro/go-webfetch
```

运行：`go run .`。

### 1.3 实测输出

```text
title="X 上的 Hemant：“Sandboxes from 0 to 1” / X"
byline=""
published=2026-11-29 23:51:04 +0000 UTC
markdown_chars=29522 lines=245
pre_in=0 pre_restored=0 pre_lost=0
table_headers_promoted=0 title_injected=true
```

`ProcessHTMLWithDiag` 的分阶段数据：

| 指标 | 值 |
|---|---|
| `ReadabilityOK` | true |
| `ContentLength` | 54,412 |
| `StagePreCleanLen` | 135,076 |
| `StageAnchoredLen` | 136,418 |
| `StageExtractSrc` | `readability` |
| `StageExtractLen` | 54,412 |
| `StageConvertLen` | 29,529 |
| `StageFinalLen` | 29,522 |
| `StructureTags` | `h1=2`、`h2=16`、`pre=0`、`table=0`、`ul=7`、`blockquote=0` |

最终 Markdown 只有 3 个标题：一个注入的 H1，加上 `## 文章`、`## 对话` 两个页面导航；正文里的 13 个章节标题（11 个编号章节、`Why sandboxes matter`、`Glossary`）全部消失。图片链接保留了 11 个。

---

## 2. 正文完整性

正文内容是完整的，关键概念均在：

- syscall / user mode / kernel mode、namespace、cgroup v2；
- Firecracker、KVM、`MAP_PRIVATE`、Copy-on-Write；
- mmap / `fadvise` / userfaultfd 三条 demand paging 路径；
- netns、veth / TAP、nftables、SSRF；
- OpenAI Artifactory 事件、BranchVM 工作流、基准数据与 glossary。

因此“能不能提取正文”这一层没有问题；问题集中在标题、链接和“精简”语义。

---

## 3. 质量问题与根因

### 3.1 章节标题全部丢失

X Article 的文章标题和章节标题都不是普通文章标签：文章标题在 `div[data-testid="twitter-article-title"]` 里，章节标题是 Draft.js 的 `<h2 class="longform-header-two">`：

```html
<div data-testid="twitterArticleRichTextView">
  <div class="DraftEditor-root">
    <h2 class="longform-header-two" data-block="true">
      <div class="public-DraftStyleDefault-block">
        <span data-text="true">...</span>
      </div>
    </h2>
  </div>
</div>
```

`go-readability` 的 `prepArticle` 会把命中“不可能候选”正则的节点整块删除。该正则定义在 `internal/re2go/grab-article.go`：

```text
(?i)-ad-|ai2html|banner|breadcrumbs|combx|comment|community|cover-wrap|
disqus|extra|footer|gdpr|header|legends|menu|related|remark|replies|rss|
shoutbox|sidebar|skyscraper|social|sponsor|supplemental|ad-break|agegate|
pagination|pager|popup|yom-remote
```

`longform-header-two` 和 `longform-header-one` 都包含 `header`，命中后走 `parser.go:828` 的删除分支。锚定阶段加在标签上的 `data-wf-struct` 属性不被 readability 识别，无法阻止删除。

最小复现（同一个带填充段落的 `<article>`，只改 `h2` 的 class）：

| `h2` class | readability 输出中的 `<h2>` |
|---|---|
| 无 / `longform` / `longform-unstyled` | 1 |
| `header` / `header-two` / `longform-header` | **0** |
| `longform-header-two` / `longform-header-one` | **0** |

所以这不是 X 页面整体被误删，而是标题标签单独被 class 规则删除；正文段落仍保留，形成了“有正文、无章节”的输出。

### 3.2 链接文字丢失

段落中的独立链接被包在 `div` 里：

```html
<div class="longform-unstyled">
  <div class="public-DraftStyleDefault-block">
    <span data-text="true">To understand the mechanics firsthand, I built </span>
  </div>
  <div class="css-g5y9jx ...">
    <a href="https://github.com/Heman10x-NGU/branchvm"><span data-text="true">BranchVM</span></a>
  </div>
  <span data-text="true">. I wanted to run...</span>
</div>
```

`go-readability` 的 `cleanConditionally` 对 `div` 有一条规则：`weight < 25 && linkDensity > 0.2` 时删除（`parser.go:2080`）。这个 `div` 只包一个链接，link density 为 1，class 也没有正权重，于是整个 wrapper 被删除，`BranchVM` 文字消失，输出变成：

```markdown
To understand the mechanics firsthand, I built

.
```

`gVisor` 等行内链接也有同类损失。

### 3.3 标题使用浏览器标题

页面 `<title>` 和 `og:title` 都是 `X 上的 Hemant：“Sandboxes from 0 to 1” / X`；文章自己的标题 `Sandboxes from 0 to 1` 在 `div[data-testid="twitter-article-title"]` 里，是纯文本块，没有 `<h1>` 语义。`ProcessHTML` 在 readability 没拿到标题时使用 `og:title`，并通过 `injectTitleH1` 注入到正文开头，于是最终 H1 是带站点后缀的浏览器标题。

### 3.4 “精简版”不成立

`cleanfetch` 的“clean”指去导航、去侧栏、去广告，不是摘要。这个样本的输出：

- 29,522 字符、245 行，覆盖全文；
- 保留 `## 文章`、`## 对话` 两个导航标题；
- 保留 11 个图片 / 视频链接；
- 没有按章节收敛，也没有要点摘要。

要得到“md 精简版”，需要在提取之后再加一层摘要或章节抽取，属于独立能力。

---

## 4. 为什么 MCP `cleanfetch` 当前不能吃本地 HTML

现有安全策略有三层拦截：

1. **MCP 层 URL 校验只允许 http/https**。`fetchCleanPage` 先调用 `validateURLSecurity`（`mcp/tool_cleanfetch.go:215`），后者在 `mcp/security.go:37-40` 检查 scheme：

   ```go
   scheme := strings.ToLower(parsed.Scheme)
   if scheme != "http" && scheme != "https" {
       return errors.New(i18n.T("tool.security.scheme_unsupported", "Scheme", scheme))
   }
   ```

   实测 `file:///C:/.../sandboxes.html` 返回：

   ```text
   Failed to call cleanfetch: 不支持的协议: file（仅支持 http/https）
   ```

2. **内网地址在 DNS/IP 预检阶段被拒绝**。`isPrivateHostFast` 直接拦截 `127.0.0.1`，实测本机 HTTP 服务返回：

   ```text
   Failed to call cleanfetch: 不允许访问内网地址: 127.0.0.1
   ```

   即使绕过第一步，`webfetch.New` 仍固定 `BlockPrivateIP: true`（`pkg/fetch/webfetch/webfetch.go:125`），库层还会再拦一次。

3. **`Fetcher.Fetch` 的 `file://` 分支只解析 PDF**（`pkg/fetch/webfetch/webfetch.go:198`）：

   ```go
   if strings.HasPrefix(rawURL, "file://") {
       return f.parseLocalPDF(ctx, localPathFromFileURL(rawURL))
   }
   ```

   它没有本地 HTML 分支；`parse.ProcessHTML` 也没有被 `Fetcher.Fetch` 直接调用。

这些限制本身是正确行为：`cleanfetch` 是面向远程 URL 的抓取工具，放开 `file://` 或内网地址会扩大 SSRF 和本地文件读取面。本地 HTML 需要一条显式的、默认关闭的本地输入通道。

---

## 5. 优化建议

### L1（P0）本地 HTML 显式入口

在 `cleanfetch` 增加 opt-in 的本地输入通道，支持两种形态：服务端文件路径（`local_path`）和客户端上传的 HTML 片段（`html`）。前者适合整页保存文件，后者适合只上传正文容器，且不读服务端磁盘。配置示例：

```yaml
cleanfetch:
  local_html:
    enabled: false
    allowed_dirs: []
    max_bytes: 20971520
    max_fragment_bytes: 5242880
```

要求：

- 默认关闭；`local_path` 只接受普通文件，拒绝目录、设备文件和符号链接逃逸；
- 路径必须落在 `allowed_dirs` 白名单内，做 `filepath.Clean` + `EvalSymlinks` 后比较；
- `html` 片段入口独立限流、限制字节数，不读服务端文件；
- 两种入口都复用 `parse.ProcessHTML`；`local_path` 分支不经过 `validateURLSecurity`；
- 远程 URL 的 SSRF 预检保持原样，不放宽 `BlockPrivateIP`。

这样可以覆盖“浏览器保存页离线提取”，同时不改变现有远程抓取语义。

### L2（P0）X Article 预提取适配

在调用 `parse.ProcessHTML` 前增加站点特判：

- 选择 `div[data-testid="twitterArticleReadView"]` 作为正文根；
- 从 `div[data-testid="twitter-article-title"]` 取文章标题；
- 把 `h2.longform-header-two` 映射为普通 `<h2>`，或直接转换为 Markdown 标题；
- 把 `div.longform-unstyled` 转成 `<p>`，`longform-unordered-list-item` / `longform-ordered-list-item` 转成列表项，`longform-blockquote` 转成引用；
- 删除“文章 / 对话”导航、图片 / 视频占位和页尾推荐；
- 标题优先取 `twitter-article-title`，取不到再回落 `og:title` / `<title>`。

该适配同时解决 3.1 的标题丢失、3.3 的标题错误和大部分页面 chrome。

### L3（P1）通用标题保护

如果不想做站点特判，可在 `go-webfetch` 的预清理阶段给正文内 `h1`–`h6` 的 class 做中性化（例如移除 `header` token 后再交给 readability），或给 `anchorStructure` 增加 readability 能识别的保护标记。

注意不要全局豁免 `header` class：站点页头、卡片头也常用这个词，粗暴放行会把导航重新带进正文。更稳妥的做法是只在已判定为文章容器的子树内做标题保护。

### L4（P1）独立链接块保留

对文章容器内“只包含一个文本链接”的 `div`，在 readability 清理前把链接文字并入相邻段落，或把 `div` 改成 `<p>`，避免 `weight < 25 && linkDensity > 0.2` 整块删除。验收时检查 `I built BranchVM.` 句子完整，以及正文首次出现的 `gVisor` 链接文字仍在。

### L5（P2）“精简要点”独立建模

把“正文提取”和“摘要”分开：

- `cleanfetch` 只负责 HTML → 干净 Markdown；
- 需要“精简版”时，另加章节感知的摘要步骤（按 H2/H3 分块，控制 token 预算），输出“要点 + 原文链接”；
- 不要在工具描述里把全文清洗称为“精简版”，避免调用方误判输出长度。

---

## 6. Golden case 验收口径

### 6.1 当前基线（优化前）

| 检查项 | 期望 |
|---|---|
| `Title` 包含 `Sandboxes from 0 to 1` | 通过（当前值带 `X 上的 Hemant` 前缀和 `/ X` 后缀） |
| `PublishedTime` | `2026-11-29T23:51:04Z` |
| Markdown 长度 | `>= 29,000` 字符 |
| 行数 | `>= 240` |
| `PreBlocksInput` / `PreBlocksLost` | `0` / `0` |
| `TableHeadersPromoted` | `0` |
| 正文关键词 | `Firecracker`、`KVM`、`cgroup v2`、`MAP_PRIVATE`、`userfaultfd`、`nftables` 均存在 |
| 标题数量 | 当前只有 3 个（1 个注入 H1 + 2 个导航 H2），作为缺陷基线记录 |

### 6.2 优化后（L2/L3/L4 落地）

| 检查项 | 期望 |
|---|---|
| 文章章节标题 | 13 个 H2（11 个编号章节、`Why sandboxes matter`、`Glossary`）；`## 文章` / `## 对话` 不再出现 |
| 文章 H1 | 等于 `Sandboxes from 0 to 1`，不带 ` / X` 后缀 |
| 链接文字 | `To understand the mechanics firsthand, I built BranchVM.` 完整；正文首次出现的 `gVisor` 链接文字保留 |
| 图片 / 视频 chrome | 可配置保留或剔除，但默认不进入“精简”输出 |
| `PreBlocksLost` | 仍为 `0`（本文没有 `<pre>`，该项只防回归） |

### 6.3 建议的自动化落点

如果要把它变成真正的回归测试，推荐落在 `go-webfetch` 的 golden suite：

- 文件：`parse/testdata/pages/x-hemant-sandboxes.html`；
- 注册：`parse/golden_pages_test.go` 增加一条 `goldenPage{pre: 0, tables: 0, titleContains: "Sandboxes from 0 to 1", codeMarker: "Firecracker"}`；
- 注意：保存页含 viewer 相关的 `userHash` 和功能开关 JSON，提交前需要脱敏或用脚本重建一个只保留文章 DOM 的 fixture；
- L2/L3 落地后，可在 golden test 中追加“标题数”和“链接文字”断言。

本轮不提交 1.3 MB 原始 dump，避免把登录态页面元数据带进仓库。

### 6.4 局部 HTML 上传验证（2026-12-01）

如果用户只上传正文容器，而不是整页保存文件，结果是否可用？追加验证：

- 用 goquery 取 `article[data-testid="twitterArticleReadView"]` 的 inner HTML，包上 `<html><head><title>Sandboxes from 0 to 1</title></head><body><article>...</article></body></html>`，再调 `parse.ProcessHTML`：
  - 29,030 字符 / 237 行；标题为 `Sandboxes from 0 to 1`；`h2` 为 0（章节标题仍被 readability 删除）。
- 在同一片段上移除 `h2.longform-header-two` 的 class，再跑同一管线：
  - 29,536 字符 / 263 行；标题不变；`h2` 为 13（11 个编号章节、`Why sandboxes matter`、`Glossary`）。

结论：局部上传可行，客户端只需发正文容器，服务端无需读磁盘；但“上传哪一部分”需要客户端选择容器或服务端提供 `selector` 规则，标题 class 适配仍是必需项。片段入口的安全面比 `file://` 路径小，适合作为 L1 的第一阶段。

---

## 7. 证据边界

- 只测了一个 X Article 保存页（中文界面），没有验证其他语言、其他 X 版式或实时抓取；
- 评估使用本地 `go-webfetch` 工作树 `c992aec`；`websearch-mcpserver` 的 `master` 仍指向 `v0.2.1-0.20260913051955-85f5174c4851`，统计数字以 `v0.3.0` 线为准；
- 没有改 `cleanfetch` / `go-webfetch` 代码，也没有在生产实例验证 L1–L5；
- `cleanfetch` 的拒绝行为来自现有安全策略，属于预期行为，不是本次评估引入的缺陷。

---

## 8. 证据索引

| 位置 | 内容 |
|---|---|
| `mcp/tool_cleanfetch.go:215` | `fetchCleanPage` 调用 `validateURLSecurity` |
| `mcp/security.go:32-60` | 协议白名单、内网主机 / IP 预检 |
| `pkg/fetch/webfetch/webfetch.go:125` | `BlockPrivateIP: true` |
| `pkg/fetch/webfetch/webfetch.go:198` | `file://` 只走本地 PDF |
| `parse/html.go:59-183` | `ProcessHTML` 管线（预清理 → 锚定 → readability → 回填 → Markdown） |
| `parse/html.go:185-211` | `anchorStructure` 只加 `data-wf-struct`，readability 不识别 |
| `github.com/go-shiori/go-readability/internal/re2go/grab-article.go:4` | 不可能候选正则包含 `header` |
| `github.com/go-shiori/go-readability/parser.go:828` | `prepArticle` 删除不可能候选 |
| `github.com/go-shiori/go-readability/parser.go:2080` | `weight < 25 && linkDensity > 0.2` 删除链接 wrapper |
