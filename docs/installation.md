# 安装部署与运维

[English](installation.en.md) | [中文](installation.md)

## 目录

- [安装部署](#安装部署)
  - [二进制下载](#二进制下载)
  - [Docker](#docker)
  - [源码构建](#源码构建)
  - [瘦虚机部署（2C2G 及以下）](#瘦虚机部署2c2g-及以下)
- [注册 MCP 客户端](#注册-mcp-客户端)
  - [Claude Code](#claude-code)
  - [Qwen Code](#qwen-code)
  - [Cursor / 其他客户端](#cursor--其他客户端)
- [stdio CLI 接入](#stdio-cli-接入)
- [npm / dsh 插件分发](#npm--dsh-插件分发)
- [Agent 快速部署](#agent-快速部署)
- [运维](#运维)
  - [子命令](#子命令)
  - [Windows 开机自启动](#windows-开机自启动)
  - [MCP Hooks 自动启停](#mcp-hooks-自动启停)
  - [后台常驻](#后台常驻)
  - [健康检查与 Admin 端点](#健康检查与-admin-端点)
- [排障](#排障)
  - [自启动报 0x800704C7（杀软 / SmartScreen 拦截）](#自启动报-0x800704c7杀软--smartscreen-拦截)

---

## 安装部署

### 二进制下载

从 [Release 页面](https://github.com/daidaiJ/websearch-mcpserver/releases) 下载，每个产物旁附带对应 `.sha256` 校验文件。

**整包（推荐）**：每个平台一个压缩包，解压即得两个二进制、样例配置、LICENSE、README、`skills/`（WebSearch Skill + Everything 接入指导）与可选的 PDFium 动态库，不必逐个下载：

| 平台 | 整包 |
|------|------|
| Linux x86_64 | `websearch-mcpserver-linux-amd64.tar.gz` |
| Windows x86_64 | `websearch-mcpserver-windows-amd64.zip` |
| macOS Intel | `websearch-mcpserver-darwin-amd64.tar.gz` |
| macOS Apple Silicon | `websearch-mcpserver-darwin-arm64.tar.gz` |

包内结构（`<平台>` 形如 `windows-amd64`；Windows 下两个二进制带 `.exe`）：

```
websearch-mcpserver-<平台>/
├── websearch-mcpserver[.exe]   # HTTP daemon（start 后监听 /mcp）
├── websearch-mcp-cli[.exe]     # stdio CLI
├── config.example.yaml
├── dashboard.example.yaml
├── LICENSE
├── README.MD / README.EN.md
├── skills/                     # websearch-mcp + everything-http-server
└── third_party/
    └── pdfium/
        └── <架构>/             # 例：win-x64、linux-x64、mac-arm64
            ├── pdfium.dll / libpdfium.so / libpdfium.dylib
            ├── LICENSE
            └── licenses/
```

解压后按[快速开始](../README.MD#快速开始)运行 `./websearch-mcpserver[.exe] start`；Skill 的安装见 [Skill / 应用项目归属](#skill--应用项目归属)。

#### 可选 PDFium 本地文本后端

整包按当前平台携带一份标准 PDFium 动态库，放在 `third_party/pdfium/<架构>/`。服务启动时不加载，首次解析本地 PDF 时按需打开；省略 `pdf_parser.pdfium.enabled` 时自动检测，库存在即启用 `fallback`，库缺失或加载失败自动回退纯 Go，默认行为不变。需要让所有本地 PDF 优先走 PDFium 时：

```yaml
pdf_parser:
  pdfium:
    mode: primary      # fallback（默认）| primary
    # enabled: true    # 可选：强制启用；false 关闭；省略=自动检测
```

- 整包用户解压即可；GHCR 镜像、MCP Registry 的 `.mcpb` 与 npm 平台包也已内置同一份库，均无需运行下载脚本。`third_party/pdfium/fetch.sh` 只供发布 CI 和本地开发准备库文件使用。
- 支持 Windows x86_64、Linux x86_64/ARM64、macOS Intel/Apple Silicon；动态库与主程序架构必须一致。解析结果头部出现 `PDF 解析器: pdfium` 表示本次实际使用；启动日志会打印已配置的库路径。
- 相对 `path` 依次在可执行文件目录、其 `third_party/pdfium/<架构>/`、配置目录、其 `third_party/pdfium/<架构>/` 查找。手工替换库可放在可执行文件根目录，优先于整包副本。
- 只下载裸二进制时整包目录不存在；可从 [pdfium-binaries](https://github.com/bblanchon/pdfium-binaries) 取对应构建放入上述目录，或直接使用整包。
- PDFium 为 BSD-3-Clause，各分发形态都附 `LICENSE` 与 `licenses/`；主程序仍为纯 Go、无 CGO、MIT。
- GHCR 镜像按架构放在 `/app/third_party/pdfium/linux-{x64,arm64}/`；npm 平台包在 `bin/third_party/pdfium/<架构>/`，`.mcpb` 在 `server/third_party/pdfium/<架构>/`。三者与整包同源，均为固定 `chromium/8152`（PDFium 159.0.8152.0）。

**单文件下载**（只想拿一个二进制时）：

**HTTP daemon**（`start` 后监听 `/mcp`）：

| 平台 | 文件 |
|------|------|
| Linux x86_64 | `websearch-mcpserver-linux-amd64` |
| Windows x86_64 | `websearch-mcpserver-windows-amd64.exe` |
| macOS Intel | `websearch-mcpserver-darwin-amd64` |
| macOS Apple Silicon | `websearch-mcpserver-darwin-arm64` |

> **发布矩阵拆分**：GitHub Release 只提供上表 4 个平台（linux/windows amd64 + darwin amd64/arm64）。Linux ARM64 没有对应二进制，请用下面的 GHCR 镜像。Windows ARM64 不发布。MCP Registry 的 `.mcpb` 与这 4 个平台一致。
>
> **打 tag**（两步，不要一起推）：先推普通版本 tag（如 `v3.4.0`）发 GitHub Release **并同时推送 GHCR 镜像**；**等 Release 产物就绪后再单独打** `-registry` 后缀 tag（如 `v3.4.0-registry`）发布到 MCP Registry（从已有 `v3.4.0` Release 拉二进制封 `.mcpb`），不重复推镜像。后补的 registry tag 钉在同一个 commit。

**stdio CLI**（由 MCP 客户端拉起，无 HTTP 端口）：

| 平台 | 文件 |
|------|------|
| Linux x86_64 | `websearch-mcp-cli-linux-amd64` |
| Windows x86_64 | `websearch-mcp-cli-windows-amd64.exe` |
| macOS Intel | `websearch-mcp-cli-darwin-amd64` |
| macOS Apple Silicon | `websearch-mcp-cli-darwin-arm64` |

### Docker

官方镜像在 GHCR，清单为 **linux/amd64 + linux/arm64**（Apple Silicon / ARM 服务器直接拉镜像即可）：

```bash
docker pull ghcr.io/daidaij/websearch-mcpserver:latest
# 或钉版本：ghcr.io/daidaij/websearch-mcpserver:3.6.0
```

```yaml
# docker-compose.yml
services:
  websearch:
    image: ghcr.io/daidaij/websearch-mcpserver:latest
    restart: always
    volumes:
      - ./config.yaml:/app/config.yaml               # 主配置（必须）
      - ./dashboard.yaml:/app/dashboard.yaml         # 控制中心配置（建议）
      - ./data:/app/data                             # 控制中心数据：遥测库 + 密钥覆盖文件（建议）
    ports:
      - "8338:8338"
```

**端口**：镜像只暴露 8338（`EXPOSE 8338`），MCP（`/mcp`）与控制台（`/dashboard/`）共用这一个端口。v3.6.0 的控制中心**没有新增端口**，端口映射不用改。容器内用 `network_mode: host` 时注意主机 8338 未被占用。

**卷映射**（`/app` 是镜像工作目录，配置里的相对路径都相对它解析）：

| 宿主机 | 容器 | 作用 | 不挂载的后果 |
|---|---|---|---|
| `./config.yaml` | `/app/config.yaml` | 主配置（必须） | 用镜像内置的 `config.example.yaml`，改配置只能重建镜像 |
| `./dashboard.yaml` | `/app/dashboard.yaml` | 控制中心配置：管理员口令、放行网段、额度、品牌 | 首次 `start` 会在容器内自动生成一份随机口令的 `dashboard.yaml`；容器重建后口令、放行网段、额度、品牌全部丢失 |
| `./data` | `/app/data` | 遥测库 `dashboard.db` + 密钥覆盖文件 `dashboard-secrets.json` | 调用记录、额度用量、WebUI 里写入的 API Key 随容器重建清空 |
| `./cache`（可选） | `/app/cache` | 搜索缓存（`cache.enabled: true` 时） | 缓存随容器重建清空 |
| `./fetchdata`（可选） | `/app/fetchdata` | cleanfetch 落盘的页面正文 | 落盘文件随容器重建清空 |

> 控制中心配置也可以放别处：用环境变量 `WEBSEARCH_DASHBOARD_CONFIG` 或 `dashboard.config_path` 指定路径（详见 [dashboard.md](dashboard.md)）。

**控制台在 Docker 下的访问边界**。端口经桥接网络发布时，容器可能把宿主请求识别为 bridge 网关。两份白名单默认都只允许容器内的 loopback。

- 保持回环端口映射。需要宿主只读访问时，在 `allowed_networks` 中加入服务端实际看到的宿主来源单地址，例如已实测的 IPv4 `/32`。需要执行操作时，再把同一地址加入 `write_allowed_networks`。
- 列举的运行态维护和人工诊断免密，跨站浏览器请求仍被拒绝。可能消耗额度的诊断在执行前要求确认。保存或恢复设置、管理密钥、重启及额度重置或修正继续验密。
- Linux 主机也可以使用 `network_mode: host`。宿主浏览器访问回环时，服务看到的来源为 loopback，`ports` 映射在此模式下被忽略。管理操作仍须管理员口令。
- 也可直接修改宿主挂载的 `config.yaml` / `dashboard.yaml` 后重启容器。完整范围见 [控制中心安全模型](dashboard.md#安全模型)。

本地构建：

```bash
git clone --depth 1 https://github.com/daidaiJ/websearch-mcpserver.git
cd websearch-mcpserver && docker build -t websearch:v1 .
```

### 源码构建

```bash
go build -o websearch ./cmd/
go build -o websearch-mcp-cli ./cmd/cli
# 注入版本号
go build -ldflags="-X main.version=v1.0.0" -o websearch ./cmd/
go build -ldflags="-X main.version=v1.0.0" -o websearch-mcp-cli ./cmd/cli
```

---

### 瘦虚机部署（2C2G 及以下）

仓库根目录的 `config.slim.yaml` 面向 2C2G / 2C4G 轻量云主机：

```bash
cp config.slim.yaml config.yaml
./websearch-mcpserver start
```

它保留 `smartsearch` / `academicsearch` / `cleanfetch` 的完整链路，只做三件事：把并发准入收紧到 2 个调用 / 8 个出站请求，开启搜索缓存，关掉需要代理的海外源与控制中心、历史库、PDF 解析等可选面。需要 PDF 或海外源时逐个改回 `true` 即可。

#### 实测（腾讯云 Debian 13，2 vCPU / 1.9 GB，AMD EPYC 7K83）

| 场景 | 耗时 | 进程 RSS |
|---|---|---|
| 常驻空闲 | — | 30.6 MB |
| 单次 `smartsearch`（百度 + Bing） | 1.66 s | 峰值 36.5 MB |
| `cleanfetch` 抓取 95 KB 页面 | 1.67 s | 峰值 46.6 MB |
| 10 次串行搜索 | 12.2 s | 进程 CPU 合计 0.10 s |
| 12 个并发搜索（`max_inflight: 2`） | 4 个成功、8 个在 1.5 s 预算后返回忙碌；总 2.7 s | 峰值 42.7 MB |
| 12 个并发搜索（`max_inflight: 4`） | 3 个成功、9 个引擎空结果；总 1.4 s | 峰值 43.3 MB |
| 相同查询缓存命中 | 1 ms | — |

主机侧：服务常驻后已用内存从 471 MB 升到 525 MB，可用仍有 1.4 GB；进程常驻约占整机 2%。

> 并发上限不是越大越好：4 个并发时同一出口对搜索引擎的瞬时请求翻倍，12 个请求里有 9 个只拿到空结果；2 个并发时 4 个成功、其余快速失败，结果质量更稳定。

#### 内存归还

`config.slim.yaml` 设置 `memory.mode: aggressive`：GOGC=40，空闲 10 s 且堆大于 4 MB 时调用 `debug.FreeOSMemory`。抓取 95 KB 页面后的实测：

| 时间点 | `memory.mode: off` | `memory.mode: aggressive` |
|---|---|---|
| 抓取峰值 | 42.0 MB | 42.6 MB |
| 空闲 5–10 s | 43.9 MB | 39.3 MB |
| 空闲 20–35 s | 43.9 MB | 37.7 MB |

绝对收益约 5–6 MB：2C2G 上它的价值主要在突发抓取后把内存还给系统，稳态空闲的下降很小；如果 CPU 是瓶颈（本机不是），保持 `off` 或 `balanced` 即可。

`GET /metrics` 的 `websearch_memory_free_os_total` 记录回收次数（本次 3 次）。想更保守可用 `balanced`；完全沿用 Go 默认则保持 `off`。

#### 观测

- `websearch_admission_{capacity,inflight,queued,admitted_total,shed_total}{gate="ingress|outbound"}`
- `websearch_memory_policy{mode=...}` 与 `websearch_memory_free_os_total`

> 测量口径：单次运行、`mode: engine`（百度 + Bing，Bing 直连可用），每次运行前清空缓存，查询带唯一后缀；网络耗时随出口变化，RSS 为 `ps -o rss` 采样值。

---

## 注册 MCP 客户端

服务启动后（HTTP daemon 监听 `http://localhost:8338/mcp`），按客户端注册。以下同时给出 **Claude Code** 与 **Qwen Code** 两种配置方式。

> **鉴权**：若配置了 `auth_token`（或环境变量 `WEBSEARCH_TOKEN`），客户端需携带 `Authorization: Bearer <token>` 头访问 `/mcp`，否则返回 401。未配置 token 时无需任何头。

### Claude Code

**命令行**：

```bash
claude mcp add --transport http websearch http://localhost:8338/mcp
# 配置了 auth_token 时：
claude mcp add --transport http websearch http://localhost:8338/mcp --header "Authorization: Bearer <token>"
```

**JSON**（`.claude.json` / `mcp.json`）：

```json
{
  "mcpServers": {
    "websearch": {
      "type": "http",
      "url": "http://localhost:8338/mcp",
      "headers": {
        "Authorization": "Bearer <token>"
      }
    }
  }
}
```

### Qwen Code

> Qwen Code 的 HTTP 传输字段是 `httpUrl`（不是 Claude Code 的 `type`+`url`），stdio 用 `command`+`args`。

**命令行**（写入用户级 `~/.qwen/settings.json`，`-s project` 可改为项目级）：

```bash
qwen mcp add --transport http websearch http://localhost:8338/mcp
```

**JSON**（`~/.qwen/settings.json` 或项目 `.qwen/settings.json`）：

```jsonc
{
  "mcpServers": {
    "websearch": {
      "httpUrl": "http://localhost:8338/mcp",
      "headers": {
        "Authorization": "Bearer <token>"
      }
    }
  }
}
```

> 未配置 `auth_token` 时省略 `headers` 即可。

Qwen Code 常用参数：

| 参数 | 说明 |
|------|------|
| `-s, --scope` | `user`（默认，全局）/ `project`（仅当前项目） |
| `--timeout` | 工具调用超时（毫秒），默认 600000（10 分钟） |
| `--trust` | 信任该服务器，跳过工具调用确认 |
| `-e KEY=value` | 注入环境变量（如 `-e BAIDU_SK=xxx`） |

配置后需重启 Qwen Code（`/exit` 再启动）生效，用 `/mcp` 查看连接状态。

### Skill / 应用项目归属

应用使用标准 MCP clientInfo；项目通过五个工具共有的可选 `project` 参数随每次调用传递，HTTP 与 stdio 都适用。它只用于统计，不改变检索范围、认证、来源选择或配额。旧客户端不传参数仍可正常使用，不要求为新项目生成客户端配置。

将本仓库的 [websearch-mcp Skill](../skills/websearch-mcp/SKILL.md) 安装到宿主支持的 Skill 目录，或通过现有技能管理器导入整个 `skills/websearch-mcp` 文件夹。Skill 的 `agents/openai.yaml` 声明本机 `http://127.0.0.1:8338/mcp` 依赖；支持该机制的宿主可据此接入，不支持的宿主仍须按其通常方式连接一次 MCP，依赖声明不能替代授权。服务在其他地址时修改这一 URL，不把项目名写进全局连接配置。

Skill 只从明确的当前工作区、项目名或已确认项目根目录获取非敏感简称；同一任务保持简称，切换工作区重新确定。标签最多 64 个字母、数字、空格及 `._-`，支持中文，禁止路径、URL、凭证和对话标识。没有明确项目时省略，不根据检索内容猜测，也不为补齐统计询问用户。调用示例：

```json
{"url":"https://example.com","project":"Example"}
```

升级后刷新工具清单，再使用 Skill 抓取公开网页，在控制台调用主行核对应用与项目。工具旧版本没有 `project` 时，Skill 不传该字段。Skill 未加载、上下文缺少项目或 Agent 漏传时会保持未标注；这是自报标签，不是操作系统核验的身份，也不能还原旧历史。

高级客户端仍可使用已有 `X-WebSearch-Project` / `X-WebSearch-Client` 请求头；合法逐调用 `project` 优先于项目头，缺少或无效时回退。若设置 `mcp_project_param: false`，工具 Schema 不再暴露 `project`，请改用 `X-WebSearch-Project` 请求头传递。通用客户端名不能证明宿主应用，无法确定时保持未识别。完整优先级见[控制中心归属规则](dashboard.md#搜索调用用量)。

### Cursor / 其他客户端

```json
{
  "mcpServers": {
    "websearch": {
      "type": "http",
      "url": "http://localhost:8338/mcp"
    }
  }
}
```

---

## stdio CLI 接入

不启动 HTTP 服务时，下载 `websearch-mcp-cli-*`，由客户端直接拉起进程（默认走 stdin/stdout）。无配置文件时使用 `mode: mcphub` 内存默认值（零 Key 托管级联）。

```bash
# 可选：写出预设配置（默认 free = 零 Key mcphub；可选 local/academic/apipool）
./websearch-mcp-cli init
./websearch-mcp-cli init --preset apipool
# 或指定路径
./websearch-mcp-cli -c ~/.config/websearch/config.yaml init
# 启动前自检
./websearch-mcp-cli validate -c ~/.config/websearch/config.yaml
./websearch-mcp-cli doctor -c ~/.config/websearch/config.yaml
```

**Claude Code**：

```json
{
  "mcpServers": {
    "websearch": {
      "command": "/path/to/websearch-mcp-cli",
      "args": ["-c", "/path/to/config.yaml"]
    }
  }
}
```

**Qwen Code**：

```bash
qwen mcp add websearch /path/to/websearch-mcp-cli -c /path/to/config.yaml
```

```jsonc
{
  "mcpServers": {
    "websearch": {
      "command": "/path/to/websearch-mcp-cli",
      "args": ["-c", "/path/to/config.yaml"]
    }
  }
}
```

无配置文件时可省略 `args`。日志写到 stderr 与配置目录下的 `websearch.log`，不会污染 stdout 上的 JSON-RPC。

CLI 子命令：无参数 = stdio；`init [--preset free|local|academic|apipool]` 写预设配置；`version` 显示版本。

配置与 HTTP 共用同一 YAML；`port` 等差异见 [configuration.md#stdio-cli-配置说明](configuration.md#stdio-cli-配置说明)。

---

## npm / dsh 插件分发

不想手动管二进制就用 npm：每个版本的 Release 产物就绪后，由单独的 `vX.Y.Z-npm` tag 发布一组 6 个包，版本与 base tag 同源（`v3.10.5-npm` → `3.10.5`）。四个平台二进制包按 `os` / `cpu` 由 `optionalDependencies` 自动挑选；**没有 postinstall / prepare 脚本**，不会触发 pnpm 10+ 的 `allowBuilds` 门禁，也不在安装时联网下载。

| 包 | 用途 |
|----|------|
| `dsh-websearch-mcpserver` | DeepSeek Harness 的 config-only Cordis bundle（插件壳 + 启动 shim） |
| `websearch-mcp-cli` | 通用 MCP 客户端用的 stdio CLI 包装包 |
| `websearch-mcp-cli-<os>-<arch>` × 4 | 预编译 Go 二进制 + `.sha256` |

### 安装

**dsh（web profile）**：

```bash
dsh plugin --profile web add dsh-websearch-mcpserver
dsh --profile web --dump-config       # 应出现 id: mcp-websearch 的行
dsh web                               # web bundle 无 HMR，必须重启
```

默认镜像报 404 时指定官方源：`dsh plugin --profile web add dsh-websearch-mcpserver --registry=https://registry.npmjs.org`。工具名形如 `mcp__websearch__smartsearch` / `academicsearch` / `cleanfetch` / `pdf_parser` / `file_search`。卸载用 `dsh plugin --profile web remove dsh-websearch-mcpserver`。

**其他 MCP 客户端**：

```bash
npm i -g websearch-mcp-cli
```

```json
{
  "mcpServers": {
    "websearch": {
      "command": "websearch-mcp-cli",
      "env": { "WEBSEARCH_MCP_CONFIG": "/abs/path/to/config.yaml" }
    }
  }
}
```

不用插件也能在 dsh 里达到同样效果：往 `.mcp.json` / `~/.dsh/mcp.json` 加上面这段 `mcpServers` 即可（工具名同样是 `mcp__websearch__*`）。

### 个性化配置（重要，别跳过）

零配置时 Go 二进制跑内存默认值（`mode: mcphub`，零 Key 托管级联），**能搜但远非最佳体验**：多供应商 Key 池、学术源权重、抓取回退、代理适配、语言与结果预算都不生效。

请二选一：

- **自己读**：[HUMAN_GUIDE.md](HUMAN_GUIDE.md) 的调优路线 → [configuration.md](configuration.md) 完整字段 → `config.example.yaml`。
- **让 agent 代读**（推荐）：把下面这段发给 agent，让它按你的实际环境生成配置。npm 安装只带 Go 二进制，本机通常没有仓库源码，所以这段提示词自带仓库地址，从网页复制给任意 agent 都能用；若你本来就在仓库副本里，删掉取文档那句即可。

```text
我通过 npm 安装了 websearch-mcp-cli / dsh-websearch-mcpserver，要为它做个性化配置。
项目仓库是 https://github.com/daidaiJ/websearch-mcpserver ，配置文档只在仓库里，
我本机可能没有源码。请先确认当前目录是不是这个仓库的副本：是就直接读；
否则 git clone --depth 1 https://github.com/daidaiJ/websearch-mcpserver 到临时目录，
或直接读这三个 raw 文件：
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

生成后启动 dsh 前导出（**绝对路径**）：

```bash
export WEBSEARCH_MCP_CONFIG=/abs/path/to/config.yaml
dsh web
```

shim 会把它转成 `-c <path>`。Go 侧原生的 `WEBSEARCH_CONFIG` 也可用，但优先级高于 `-c`，两者同时设置时别写不一样的值；`WEBSEARCH_MCP_CONFIG` 指向不存在的文件会直接报错，不会静默回落默认值。

优先调整：`mode`（零 Key `mcphub` / 有 Key `apipool` / 纯本地 `engine`）、`mcp_hub.servers` 与 `fallback_engines`、`sk_list` 多 Key 轮换、系统代理、`language`、`fetch_mode`、学术引擎开关、结果条数与超时预算、`cache`、`dashboard.enabled`。完整字段以 [configuration.md](configuration.md) 为准，别照抄别人的配置。

### 平台矩阵与校验

与 [Release 四平台](../.github/workflows/release.yml) 一致：`linux-amd64`、`windows-amd64`、`darwin-amd64`、`darwin-arm64`。`linux-arm64` 走 GHCR 镜像、`windows-arm64` 需手动下载 Release 二进制，再用 `WEBSEARCH_MCP_CLI_BINARY=/abs/path/to/websearch-mcp-cli` 指过去。

每个平台包内 `bin/websearch-mcp-cli*.sha256` 的哈希与该 tag 的 GitHub Release 附带校验和一致：

```bash
cd $(npm root -g)/websearch-mcp-cli-linux-amd64/bin && sha256sum -c websearch-mcp-cli.sha256
```

### 非 web profile / 自定义 args

`cordis.patch.yml` 的 shim 路径按 `$DSH_HOME/profiles/web/` 拼。装到别的 profile 时，启动前 `export DSH_PROFILE=<name>`；或在该 profile 自己的 `cordis.patch.yml` 覆盖整行（后应用层**整体替换** `config`，字段必须写全）：

```yaml
- insert:
    - id: mcp-websearch
      name: '@deepseek-ai/dsh-mcp-client'
      config:
        serverName: websearch
        transport: stdio
        command: !!js process.execPath
        args:
          - !!js ((process.env.DSH_HOME || ((process.env.USERPROFILE || process.env.HOME) + '/.dsh')) + '/profiles/my-profile/node_modules/dsh-websearch-mcpserver/bin/websearch-mcp-cli.cjs')
          - '-c'
          - '/abs/path/to/config.yaml'
```

### 权限与信任边界

npm 壳只有启动 shim，不发网络请求、不写文件；实际 Go 二进制**会**发网络请求（搜索引擎 / 网页抓取 / 可选托管 MCP 上游）、**会**落 SQLite 缓存与日志，`file_search` **会**读本地目录索引。服务端自带 SSRF / DNS rebinding 防护、目录白名单与隐私默认（查询原文与密钥不落库）；启用 `file_search` 前请自行确认白名单。stdio 子进程日志写 stderr，不开端口、不需要 `auth_token`。

### 排障

| 现象 | 处理 |
|------|------|
| `dsh plugin add` 报 404 | 镜像未同步，加 `--registry=https://registry.npmjs.org` 重试 |
| 装上了但工具不出现 | `dsh --profile web --dump-config` 查 `mcp-websearch` 行；没有说明 patch 没挂载，重启 `dsh web` |
| `platform package ... is not installed` | 平台不在矩阵内或镜像缺包，用官方源重装；或设 `WEBSEARCH_MCP_CLI_BINARY` |
| 搜索质量差 / 没有学术结果 | 零配置只跑 `mode: mcphub` 内存默认值或未调学术开关，按上一节做个性化配置（可先用 `init --preset`） |
| `WEBSEARCH_MCP_CONFIG` 不生效 | 检查是否同时设了优先级更高的 `WEBSEARCH_CONFIG`，且路径为绝对路径 |

维护者视角的包结构、发布顺序与本地 dry-run 见 [npm/README.md](../npm/README.md)。

---

## Agent 快速部署

Agent 可按以下步骤自动完成安装：

```bash
# 1. 下载最新二进制
#    Linux:
curl -sL https://api.github.com/repos/daidaiJ/websearch-mcpserver/releases/latest \
  | grep "browser_download_url.*linux-amd64\"" \
  | cut -d '"' -f 4 \
  | xargs curl -sL -o /usr/local/bin/websearch-mcpserver
chmod +x /usr/local/bin/websearch-mcpserver

#    macOS (Intel):
# curl -sL https://api.github.com/repos/daidaiJ/websearch-mcpserver/releases/latest \
#   | grep "browser_download_url.*darwin-amd64\"" \
#   | cut -d '"' -f 4 \
#   | xargs curl -sL -o /usr/local/bin/websearch-mcpserver
# chmod +x /usr/local/bin/websearch-mcpserver

#    macOS (Apple Silicon):
# curl -sL https://api.github.com/repos/daidaiJ/websearch-mcpserver/releases/latest \
#   | grep "browser_download_url.*darwin-arm64\"" \
#   | cut -d '"' -f 4 \
#   | xargs curl -sL -o /usr/local/bin/websearch-mcpserver
# chmod +x /usr/local/bin/websearch-mcpserver

#    Windows (PowerShell):
# $release = Invoke-RestMethod https://api.github.com/repos/daidaiJ/websearch-mcpserver/releases/latest
# $asset = $release.assets | Where-Object { $_.name -match 'windows-amd64' }
# Invoke-WebRequest -Uri $asset.browser_download_url -OutFile "C:\tools\websearch-mcpserver.exe"

# 2. 写入最小配置（零 Key 即可运行）
# 也可以跳过本步：首次 start 会在可执行文件目录自动生成一份与 config.example.yaml
# 相同的预设 config.yaml（显式 -c 指定路径时不会自动生成，文件缺失会报错）
mkdir -p ~/.config/websearch
cat > ~/.config/websearch/config.yaml << 'EOF'
port: 8338
mode: mcphub          # 零 Key 托管 MCP 级联（默认推荐）；纯本地改用 engine
EOF

# 3. 启动并注册（见上方「注册 MCP 客户端」）
./websearch-mcpserver start
```

> **「零配置」的含义**：`install` / `websearch-mcp-cli init` / 首次 `start`（未指定 `-c`）会自动生成一份与 `config.example.yaml` 相同的预设 `config.yaml`，之后改端口、Key、模式都改这一份文件。服务**不会**在没有任何配置文件时靠内存隐式默认值运行。

Windows 自启动（可选）：下载后执行 `websearch-mcpserver.exe install`。

---

## 运维

### 子命令

HTTP daemon 二进制 `websearch-mcpserver`：

| 命令 | 说明 |
|------|------|
| `start` | 启动服务（ref=1 或 ref+1） |
| `stop` | 减少引用（ref-1，归零优雅退出） |
| `kill` | 强制结束（无视引用计数） |
| `status` | 查看状态、端口、引用计数 |
| `version` | 显示版本号（构建时注入，默认 `dev`） |
| `install` | 安装 Windows 开机自启动 |
| `uninstall` | 卸载 Windows 自启动 |

CLI 参数：`-c, --config` 指定配置文件路径。

### Windows 开机自启动

```bash
./websearch-mcpserver.exe install   # 生成 VBS 脚本 + 启动目录快捷方式
./websearch-mcpserver.exe uninstall # 移除快捷方式
```

使用 COM API（ole32.dll）创建快捷方式，不依赖 PowerShell。

### MCP Hooks 自动启停

推荐通过 Hooks 实现会话自动启停，以 Qwen Code 为例：

```json
{
  "hooks": {
    "SessionStart": [{ "matcher": "*", "hooks": [{ "type": "command", "command": "/path/to/websearch-mcpserver start", "timeout": 10000 }] }],
    "SessionEnd":   [{ "matcher": "*", "hooks": [{ "type": "command", "command": "/path/to/websearch-mcpserver stop",  "timeout": 10000 }] }]
  }
}
```

引用计数确保多会话共享实例，全部关闭后自动退出。

### 后台常驻

| 平台 | 方案 |
|------|------|
| Windows | `nssm` 注册为 Windows Service |
| Linux | systemd `Restart=always` |
| macOS | launchd plist |

常驻模式下 `start` 一次即可，无需 hooks。

#### Linux 开机自启动（systemd）

```bash
# 1. 创建 systemd 服务文件
sudo tee /etc/systemd/system/websearch.service << 'EOF'
[Unit]
Description=WebSearch MCP Server
After=network.target

[Service]
Type=simple
User=你的用户名
ExecStart=/usr/local/bin/websearch-mcpserver start
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF

# 2. 启用并启动服务
sudo systemctl daemon-reload
sudo systemctl enable websearch
sudo systemctl start websearch

# 3. 查看状态
sudo systemctl status websearch
```

#### macOS 开机自启动（launchd）

```bash
# 1. 创建 plist 文件
tee ~/Library/LaunchAgents/com.websearch.server.plist << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.websearch.server</string>
    <key>ProgramArguments</key>
    <array>
        <string>/usr/local/bin/websearch-mcpserver</string>
        <string>start</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>WorkingDirectory</key>
    <string>/tmp</string>
</dict>
</plist>
EOF

# 2. 加载并启动
launchctl load ~/Library/LaunchAgents/com.websearch.server.plist
launchctl start com.websearch.server

# 3. 查看状态
launchctl list | grep websearch
```

### 健康检查与 Admin 端点

| 项目 | 说明 |
|------|------|
| **健康检查** | `GET /__admin/health` — 返回 `{"ref_count": N, "message": "running"}`，远程可访问 |
| **Admin 端点** | `GET /__admin/status` · `POST /__admin/refcount` · `POST /__admin/shutdown` — 仅本地访问 |
| **PID 文件** | `.websearch.pid`（JSON 格式），位于配置文件目录或可执行文件目录 |
| **日志文件** | `websearch.log`，同目录，按大小滚动（默认 1MB，保留 1 天） |
| **缓存** | SQLite WAL 模式，6h 过期（基于最近命中），30min 定时清理 |

---

## 排障

| 问题 | 排查 |
|------|------|
| 启动后工具不可用 | 检查 `mode` 和对应 Key；`cleanfetch` 始终注册，URL 抓取需 `cleanfetch.enabled: true` |
| 学术搜索超时 | 检查 `network` 设置；海外引擎需代理（默认自动检测系统代理） |
| 端口被占用 | `status` 查看是否已运行，或 `kill` 后重启 |
| 缓存结果过旧 | 缓存 6h 自动过期，或删除 `cache.storage_path` 文件重启 |
| Docker 容器立即退出 | 确认挂载了 `config.yaml`，检查日志输出 |
| Docker 下控制台设置页 403 | 核对服务端看到的连接来源、两份白名单及管理员口令，见 [Docker](#docker) 小节 |
| stop 后进程仍在 | 等待最多 10s；若仍在用 `kill` 强制结束 |
| 搜索无结果或限流 | 检查 `rate_limit` 配置（默认 3/s, 60/min）；Google 等引擎代理不可用时自动跳过 |

### 自启动报 0x800704C7（杀软 / SmartScreen 拦截）

**现象**：开机自启脚本（autostart.vbs / `install` 子命令生成的计划任务）报错误码 `0x800704C7`，指向脚本里 `WshShell.Run` 启动 exe 的那一行，例如：

```vb
WshShell.Run """D:\Programs\websearch\websearch-mcpserver.exe"" start", 0, False
```

**含义**：`0x800704C7` = `ERROR_OPERATION_ABORTED`（操作已被用户取消）——要启动的程序在启动瞬间被某个弹窗或拦截动作取消了，**脚本本身没有问题**。常见原因按概率排序：

1. **SmartScreen 拦截（Mark of the Web）**：exe 通过微信/QQ/网盘传输或浏览器下载后带了"来自网络"标记，启动时弹 SmartScreen 警告被点"否"或闪掉。解决：右键 exe → 属性 → 勾选底部"**解除锁定**"；`.vbs` 脚本也顺手解除一次。命令行方式：

   ```powershell
   Unblock-File .\websearch-mcpserver.exe
   Unblock-File .utostart.vbs
   ```

2. **杀软拦截**：360/火绒/卡巴等把无签名 exe 拦截或直接终止。查杀软的拦截记录/隔离区，把安装目录加白。

3. **UAC 提权被拒**：exe 属性 → 兼容性选项卡若勾选了"**以管理员身份运行此程序**"，取消勾选；或启动时 UAC 弹窗被点了"否"。

**定位技巧**：绕过自启脚本，在前台直接跑一次即可看到被"取消"的到底是什么弹窗：

```powershell
cd D:\Programs\websearch
.\websearch-mcpserver.exe start
```

> 注意：文件传输损坏一般报"不是有效的 Win32 程序"，而不是 `0x800704C7`。十有八九是第 1 种——exe 没解除锁定，SmartScreen 弹窗在开机自启场景下被闪掉或点了拒绝。
