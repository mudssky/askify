# agent-bench

面向编程 Agent 协作流程的独立本地研发工作台（CLI：`abench`）。

> 当前已完成 **V1.0 核心开发与闭环验收**（视觉规范见 `DESIGN.md`，实施规格见 `docs/v1-spec.md`）。交互式历史原型留存于 `docs/prototypes/index.html`。

## 为什么做 agent-bench？

在 AI 辅助研发（获取任务 → 编码 → 检查 → 测试 → 修复）中，真正的卡点往往出现在**人机交接的最后 1 公里**：
- Agent 在 Linux 工作机上跑出改前/改后截图或 HTML 原型，人在另一台电脑上不好并排对比、更不好把精准修改意见结构化回传给 Agent；
- 纯通知（如 `ntfy` 监控告警）适合“看一眼划走”，但需要人拍板、打回、补充决策的条目需要一个**可清零的审阅队列**；
- 多工作区的任务树、Spec 体检、运行期统计与 Skill 生态缺少一个轻量的统一观测台。

`agent-bench` 提供一个**框架无关**的单二进制服务端，把上述能力收纳到同一张工作桌上：

```text
                ┌── React WebUI（浏览器 / 未来 Wails 壳）── HTTP + SSE ──┐
                │                                                       ▼
外部脚本/终端 ──┴── CLI（push / wait / feedback）──── HTTP API ──▶ [ abench serve ]
                                                                        ▲
Claude/Codex/OMP ── MCP（/mcp Streamable HTTP + stdio 桥接）─────────────┘
```

## 核心设计原则

1. **单中心服务端 + 多机无状态 CLI**：中心 `abench serve` 统一承载 WebUI、HTTP+SSE、`/mcp` 与数据库状态；其他工作机仅安装 `abench` CLI，按需采集文件与 Agent 会话上下文推送，**平时 0 常驻守护进程**；单机使用也可随时自启或复用本机服务端。
2. **默认上传持久化 + 可选对象存储直传**：
   - 本地截图、Markdown 与静态 HTML 目录默认上传，离开工作机后仍可随时回看完整历史；
   - 未配置对象存储时默认落盘服务端 `<data-dir>/blobs/`（SHA-256 秒传去重）；配置 S3 兼容存储（原生支持 **RustFS** / 阿里云 OSS / MinIO / R2）后默认由服务端签发 **Presigned PUT URL** 让 CLI 零中转直传，工作机无需分发对象存储密钥；
   - 超大文件默认设体积保护阈值（`--force-upload` 强传 / `--local-ref` 退回受控本地路径引用），`http(s)://` 链接始终保留 URL 引用。
3. **零 CGO 纯 Go 持久化与全文检索**：内置纯 Go `modernc.org/sqlite`（WAL + FTS5 全文检索），抽象 `core.Repository` 接口保留未来按需扩展 PostgreSQL 的口子；多层配置（默认值 < 全局配置 < 项目 `.agent-bench.json` < `ABENCH_*` 环境变量 < CLI 参数）纯标准库零重依赖实现。
4. **多 Agent 并发队列 + 会话上下文自动附带**：支持 `urgent`/`high`/`normal`/`low` 四级优先级、`priority_fifo` 等排序策略与连审自动推进；`abench ask` 自动探测并摘取 Claude Code / Codex / omp / pi / dsh / zcode（及可选 `agentsview` HTTP 兜底）最近数轮对话上下文，审阅时无需切回终端。
5. **框架无关 + 可嵌入 + 门铃解耦**：支持三态决策路由（`manual` / `auto` / `supervisor`）、跨 Tailscale Token/Cookie 最小鉴权、`?embed=1` 无外框窄栏嵌入、3 套一键换肤（`sheet` / `sepia` / `darkroom`）以及可选 `ntfy` 门铃。

## 快速开始

```bash
# 1. 构建单二进制（内嵌 React 前端，零 CGO）
make build

# 2. 启动中心服务端（本机免鉴权；跨 Tailscale 传入 --listen 0.0.0.0:4173 自动生成 Token）
./abench serve

# 3. 发起提问确认卡（自动附带当前 Agent 最近会话上下文，25s 分段长轮询穿透反代超时等待 JSON 回执）
./abench ask "跨机资产存储使用哪种后端？" \
  -o "s3:RustFS 预签名直传（推荐）" \
  -o "local:服务端本地 blobs 目录"

# 4. 推送改前/改后对比图或静态 HTML 原型目录
./abench push --title "首页视觉修复" --before ./before.png --after ./after.png --wait
./abench push --title "新页面原型" --file ./dist-preview --wait

# 5. 发送单向非阻塞提醒（不进审阅 pending 队列，适合进度汇报 / 构建完成 / 异常告警）
./abench notify "构建完成" -m "Windows 桌面包已就绪" --level success --project agent-bench

# 6. Agent 按需查看精简用法卡片（避免冗长参数手册常驻上下文）
./abench guide          # 总览
./abench guide snippet  # 输出 2 行 AGENTS.md 极简提示词
```

> 仓库同时提供极薄发现型 Skill 模板 [`skills/agent-bench/SKILL.md`](skills/agent-bench/SKILL.md)，可安装到 `~/.agents/skills/agent-bench/` 供各类编码 Agent 自动触发。

### FernFlow / Trellis 工作区观测台与增量同步（V1.1）

服务端维护独立只读投影库 `<data-dir>/workspaces.db`（SQLite WAL），支持两种零侵入数据接入方式（均将活跃任务、按月归档任务、Spec 与全部 Markdown 正文及 `.runtime/events-*.jsonl` 增量同步入库，绝不反写仓库）：

```bash
# 方式 1：同机只读挂载（自动发现根目录与下级 1–2 层子仓的 .fernflow / .trellis）
./abench serve --workspace dev=/path/to/workspace
# 或通过环境变量（多工作区逗号分隔）：
ABENCH_WORKSPACES="dev=/path/to/workspace" ./abench serve

# 方式 2：跨机工作机按内容哈希增量同步（仅上传新增/变动文件，0 常驻进程）
./abench workspace sync /path/to/workspace
```

观测台提供**看板 / 列表树切换**、**按月归档与正文全文检索**、**半屏/宽屏文档抽屉**、**老 Trellis 无 Frontmatter 规范降噪体检**（超长/占位/老格式/僵尸榜/易碎榜）与调用统计下钻。

### 对接 RustFS / S3 兼容对象存储

在 `~/.config/agent-bench/config.json`（或通过 `ABENCH_S3_*` 环境变量）配置即可启用默认预签名直传：

```json
{
  "storage": {
    "driver": "s3",
    "s3": {
      "endpoint": "http://127.0.0.1:9000",
      "public_endpoint": "https://s3.example.internal",
      "region": "us-east-1",
      "bucket": "agent-bench",
      "access_key": "<ACCESS_KEY>",
      "secret_key": "<SECRET_KEY>",
      "force_path_style": true,
      "direct_upload": true
    }
  }
}
```

### 工作区任务状态与归档实时跟踪（事件驱动 · 0 常驻进程）

面向「单中心服务端 + 多机无状态 CLI」架构，工作机无需常驻文件监听守护进程：

```bash
# 增量同步当前工作区（省略 PATH 自动向上定位最近 .fernflow/.trellis 根；无变更直接 0 POST 跳过）
abench workspace sync --no-sub --quiet

# 一键输出非阻塞自动同步模板（Claude Code PostToolUse Hook / Git post-commit·post-merge·post-checkout）
abench workspace hook-snippet
```

- **自动 SSE 实时刷新**：服务端仅在 SQLite 发生真实变更时广播 `workspace.updated`，浏览器与桌面端看板自动静默刷新，不关闭文档抽屉、不重置筛选条件。
- **多机同仓合并与防旧覆盖**：同一仓库在不同机器检出时自动按脱敏后的 Git `origin` URL（`repo_key`）合并为一个工作区（无 Git remote 时可用 `--id <name>` 指定），跨机同步自动保护较新的状态修改与归档，防止未拉取代码的旧机器回退新状态。
- **可选顺手同步**：在配置中设置 `"sync_on_push": true` 或环境变量 `ABENCH_SYNC_ON_PUSH=true`，即可在 `abench ask` / `push` 时顺手静默增量同步当前工作区。

### 桌面客户端（V2.0 · Wails v3.1.0 + 内容寻址本地磁盘缓存）

桌面客户端位于独立 Go 子模块 `desktop/`（不污染根目录 `go.mod` 与服务端纯 Go 零 CGO 构建），与浏览器端共享 **100% 同一套 `web/` 前端代码**：

- **远端 / 本机双模式热切换**：
  - **远端模式（Remote）**：连接中心 `abench serve`（通过本机回环网关透明注入 `Authorization: Bearer` 鉴权与 SSE 流转发）；
  - **本机模式（Local）**：优先直连本机已在运行的 `abench serve`，若未启动则直接在桌面进程内嵌入启动完整服务端（无需手工开终端）；
  - 首次未配置时自动打开内置连接向导页（`/_desktop/setup`）。
- **SHA-256 内容寻址 LRU 本地磁盘缓存（默认 2 GB）**：自动透明拦截 `/api/blobs/{blobId}`（支持 `f-*` 文件、`d-*` 归档与 HTTP `Range` 206 拖动），大体积 3D 模型/视频/截图二次打开毫秒级命中且离线可读。
- **系统托盘、原生 OS 通知与自绘 AlwaysOnTop 置顶浮窗（V2.1）**：
  - 实时监听 SSE 待审数更新托盘标题与菜单、支持关窗最小化到托盘；
  - 新待审条目或 `abench notify` 到达时，除原生系统通知外，支持在主窗后台/失焦时自动在屏幕角落（默认右上角，可切右下角）弹出无边框 AlwaysOnTop 浮窗，绕过系统免打扰静默；
  - 单选 Ask（1–4 项）可在浮窗内直接点击或按数字键 `1–4` 秒回并唤醒 Agent，复杂条目一键打开主窗精准定位；桌面设置页与托盘均内置「发送测试弹窗」一键验收。

```bash
# 构建 Windows x64 客户端（在 Linux / macOS / Windows 均可零 CGO 直接交叉编译）
make desktop-win
# 产物：dist/agent-bench-desktop-windows-amd64.exe

# 构建 macOS .app 应用包（需在 macOS 本机执行，内置 ad-hoc 签名以支持原生通知中心）
make desktop-mac
# 产物：desktop/build/bin/Agent Bench.app
```

> 也可在 `desktop/` 目录下通过 `task` 执行 `desktop/Taskfile.yml` 中的构建与校验任务。

## 架构分层

```text
agent-bench/
├── cmd/
│   └── abench/          # 单二进制入口：serve / push / wait / feedback / mcp / workspace
├── desktop/             # 独立 Wails v3.1.0 桌面壳子模块（主窗 + 系统托盘 + 原生通知 + 打包脚本）
├── internal/
│   ├── core/            # 条目状态机、SQLite/WAL+FTS5 存储、配置层、SSE 总线、ntfy 钩子
│   ├── blob/            # 本地与 S3/RustFS 预签名直传 Blob 存储与工厂
│   ├── cache/           # 内容寻址 SHA-256 LRU 本地磁盘缓存（Singleflight + Range 206）
│   ├── desktop/         # 纯 Go 桌面回环网关、双模式控制面、SSE 监听与 /_desktop/setup 向导
│   ├── adapters/        # 可插拔只读适配器（fernflow / trellis / SQLite 增量同步投影）
│   └── server/          # HTTP API、受白名单保护的资源代理、最小鉴权、/mcp 端点
├── web/                 # React + Vite + TypeScript 前端（纯 HTTP + SSE，零 Wails 绑定）
├── docs/
│   └── prototypes/      # V1 交互式 UI 原型（3 套风格方案对比）
├── DESIGN.md            # 设计系统规范（google-labs-code/design.md 格式）
└── LICENSE              # MIT
```

## 路线图

- **V1.0（单展示 + 多方案比选 + 替代 Ask UI + 决策路由闭环 · 已完成）**：`abench serve`（HTTP + SSE + `/mcp`）+ CLI（`guide` / `ask` / `push` / `wait` / `collect` / `reply` / `feedback` / `mode` / `storage` / `mcp`）+ 跨 Tailscale 最小 Token/Cookie 鉴权 + 四大交互形态 + 三态决策路由 + `?embed=1` 无外框嵌入模式 + 3 套皮肤（`sheet`/`sepia`/`darkroom`）+ 可选 `ntfy` 门铃。
- **V1.1（工作区观测台 · 已完成）**：基于独立 SQLite 增量同步投影接入 FernFlow v0.4.0 与老 Trellis（看板/列表树切换、按月归档与正文检索、半屏/全屏文档抽屉、Spec 体检/老格式降噪/僵尸榜/易碎榜、`.runtime/events-*.jsonl` 统计下钻及跨机 `abench workspace sync`）。
- **V2（桌面壳与体验增强）**：
  - **V2.0（已完成核心与 Windows 打包，macOS 待本机验收）**：独立 Wails v3.1.0 桌面壳子模块（远端/本机双模式、系统托盘、原生通知）与 SHA-256 内容寻址 LRU 本地磁盘缓存（[`docs/roadmap-v2-desktop-cache.md`](docs/roadmap-v2-desktop-cache.md)）；
  - **V2.1（待开发）**：多风格桌面弹出窗（悬浮看图窗 / 紧凑通知卡 / 居中速审窗）、截图画框坐标批注与三栏对比；
  - 可选夸夸师情绪价值系统（[`docs/roadmap-v2-praise-coach.md`](docs/roadmap-v2-praise-coach.md)）。
- **V3+（远期 · 多人团队协作与组织级人机交互数据采集）**：坚持单人单机单 WebUI 为默认主力形态；在团队/公司采用时按需开启多用户模式（OIDC + 个人 PAT、队列隔离与审阅转交、PostgreSQL 后端及团队级人机交互数据汇聚分析），详见 [`docs/roadmap-v3-multi-user-team.md`](docs/roadmap-v3-multi-user-team.md)。

## 预览 UI 原型

直接用浏览器打开或启动临时静态服务查看：

```bash
python3 -m http.server 8765 -d docs/prototypes
# 浏览器访问 http://127.0.0.1:8765/
```

## 许可

[MIT](LICENSE)
