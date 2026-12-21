# agent-bench

**面向多编程 Agent 协作的独立审阅台与集中通知中心（CLI：`abench`）。**

让分散在多台工作机、多个终端里的编码 Agent（Claude Code / Codex / OpenCode 等），拥有同一张专为人类设计的**并排对比审阅桌**、**不打扰又不漏消息的集中通知中心**，以及**有温度的正向情绪反馈体验**。

> 单二进制 · 零 CGO · 框架无关 · Web + Wails v3 桌面端共享 100% 同一套前端 · 开源协议 [MIT](LICENSE)
>
> **当前状态**：已完成 V1–V2 核心闭环（审阅台、CLI/MCP、桌面置顶快回、三层本地缓存、多源任务看板），正在小范围真实使用打磨，后续将推进「程序员夸夸师」与正式公开开源。

---

## 为什么需要 agent-bench？

当你同时开着多个编码 Agent（甚至跨多台工作机并行开发）时，真正的瓶颈往往不在「让 Agent 写代码」，而在**人机交接与视觉验收的最后 1 公里**：

- **视觉与原型不好并排对比**：改前/改后 UI 截图、多套设计候选、交互式 HTML 原型散落在不同目录、终端或临时预览页里，来回切窗口很难看清细节，也难以把精准修改意见结构化回传给 Agent；
- **多终端提问容易漏掉、纯通知又没法就地回复**：多个 Agent 各自停在终端里等拍板，常常忘在角落；而单向通知只能「看一眼划走」，真正需要你做决定的事项缺少一个可清零的集中队列；
- **盯着终端读长方案太费眼**：AI 编程时代大量时间都在读技术方案、审报告与看上下文，长时间面对高反差、密密麻麻的纯黑终端文字非常容易视觉疲劳；
- **频繁切回终端翻上下文、高频当「AI 监工」很消耗心神**：看到提问还得切回终端回忆前因后果，连续挑刺拍板久了容易疲惫麻木，缺少顺手的连审节奏和正向反馈。

`agent-bench` 把**视觉并排审阅台**、**多 Agent 集中通知与桌面置顶快回**、**暖纸护眼阅读体验**以及**有温度的情绪正反馈**收拢到同一张独立工作桌上，让你把注意力留给真正需要人类判断的决策。

---

## 四大核心亮点

### 1. 专为 AI 产物打造的并排对比与交互审阅 UI

不止是“看图”，而是围绕 AI 编程常见产出物（改前/改后 UI 截图、多套前端方案、交互式 HTML 原型、Markdown 技术方案、关键拍板问题）提供顺手的连审工作流：

- **五大对比视图**：`网格画廊`（2/3 栏）、`逐页翻看`、`上下对比`、`左右分屏`、`1v1 PK`（支持并排与**卷帘滑块 Wipe 拖动对比**），键盘 `←/→` 翻页、`1–5` 秒切视图。
- **多方案筛选闭环**：支持 2..N 个候选方案同时入场，随手标星保留、划掉淘汰、指定胜出方案，一键放行或打回修改，自动推进下一条待审项。
- **真实原型与富文本审阅**：原生预览静态 HTML 目录与本地开发 URL，内置桌面 / 平板 / 手机视口预设；Markdown 原生支持 Mermaid 图表、数学公式与代码高亮。
- **自带前因后果**：审阅卡片侧边自动呈现对应 Agent 的最近数轮对话摘要，不用回忆“这个终端刚才在干嘛”。

### 2. 多 Agent 集中通知中心 & 桌面置顶快回

当你同时开着多个 Agent 在本机或远程 Linux 工作机跑任务时，`agent-bench` 就是你的统一调度台：

- **阻塞队列 vs 单向提醒解耦**：需要人拍板、验收的走 `abench ask` / `abench push --wait` 进入可清零待审队列；纯进度汇报、构建完成、异常告警走 `abench notify`，不占待审数字。
- **桌面端无边框 AlwaysOnTop 置顶浮窗（Wails v3）**：主窗口在后台或失焦时，新提问/提醒直接在屏幕边缘弹出（支持九宫格拖拽定位），绕过系统免打扰静默；1–4 选项单选提问**直接点击或按数字键 `1–4` 秒回并唤醒 Agent**，复杂条目一键唤起主窗精准定位。
- **多设备协同不轰炸**：支持多桌面端**互斥弹窗路由**、系统锁屏自动静默、本机勿扰开关与在线设备列表；同时支持可选 `ntfy` 门铃推送到手机。
- **透明三层本地缓存 + 桌面自更新**：内容寻址 SHA-256 LRU 本地磁盘缓存（支持 HTTP `Range` 206），高清截图、视频与 3D 模型二次打开毫秒级命中且离线可读。

### 3. 告别终端费眼：暖纸护眼主题与阅读级排版

AI 辅助研发下，你每天要阅读大量由 Agent 生成的技术方案、验收清单与长篇 Markdown 报告。相比长期盯着高反差、紧凑拥挤的终端界面，`agent-bench` 从视觉底层为长时间阅读与审阅做了专门调校：

- **暖纸护眼模式（`sepia`）**：采用柔和低眩光的暖纸底色与温和深墨文字搭配苔绿强调色，避免纯白刺眼与黑底白字的晕影疲劳；支持一键切换 `sepia`（暖纸）/ `sheet`（浅纸）/ `darkroom`（暗房）或跟随系统（系统浅色模式可直接默认启用暖纸）。
- **阅读级精细排版**：支持全局字号缩放、正文与等宽字体预设（含阅读体/楷体/自定义字体）、Markdown 字号、行距、适读栏宽、代码块换行与减弱动效调节，并提供实时预览。
- **桌面端防闪白**：桌面端主窗与弹窗同步主题原生底色，冷启动与切换窗口不闪刺眼白屏。

### 4. 有温度的情绪正反馈 → 即将上线「程序员夸夸师」

高频审阅 AI 代码、挑刺和拍板其实非常消耗心神。`agent-bench` 想做的是一个**有陪伴感、懂程序员辛苦**的工作台，而不只是冷冰冰的工单队列：

- **已落地仪式感**：内置轻快交互音效，以及待办清零时的 4 种庆祝动效（彩带礼花 / 星环礼炮 / 极光水波 / 流星划空），让每一次清零都有明确收尾感。
- **规划中的差异化核心——两层低延迟「程序员夸夸师」**（设计详见 [`docs/roadmap-v2-praise-coach.md`](docs/roadmap-v2-praise-coach.md)）：
  - **快通道（`< 20ms` 零延迟）**：预制多风格语音包（温柔导师 / 热血队友 / 克制战友），结合决策类型（果断放行 / 精准打回 / 多方案拍板 / 深夜加班 / 连续审阅连击 / 队列清零）毫秒级匹配播放，绝不打断连审节奏；
  - **慢通道（预生成竞态 TTS，可选）**：在你打开条目时后台异步针对有限分支预生成贴合上下文的定制语音（兼容 OpenAI `POST /v1/audio/speech`，可接本地 Qwen3-TTS / CosyVoice / Kokoro / Piper 等）；提交瞬间就绪则 `0ms` 秒播，未就绪则零阻塞无缝回退快通道；
  - **克制可控**：默认关闭，按需开启，支持自定义触发频率与导入个人语音包。

---

## 更多已落地能力

### 一条命令接入任意编码 Agent

不绑定特定 AI 框架，通过 CLI、Streamable HTTP `/mcp`（及 stdio 桥接）或极薄发现型 Skill 即可接入 Claude Code、Codex、OpenCode 等任意编码 Agent：

- **25 秒分段长轮询 + 断线重连**：`abench ask` / `abench wait` 既能秒级响应点击，又能穿透反向代理超时稳定等待人工回执；
- **批量免输 ID 回收**：Agent 一次连续推送多条 `--no-wait` 项，再用一条 `abench wait` 或非阻塞 `abench collect` 按会话/批次统一回收 JSON 回执；
- **三态决策路由**：支持 `manual`（人工把关）/ `auto`（自动放行）/ `supervisor`（交由上位 Agent 审阅），高风险操作支持 `--require-human` 强制人工逃生舱；
- **超大文件免上传直连**：通过 `--serve-assets` 在 CLI 进程内起临时 Range HTTP 服务，随 `--wait` 结束自动关闭，适合百 MB 级演示视频或 3D 资产。

### 多源任务看板与工作区观测台（可选）

除了审阅流，`agent-bench` 还内置了一个零侵入只读多源看板，帮你在一处看清所有进行中的工作：

- **本地工作区同步**：只读消费 FernFlow / Trellis 工作区任务树、按月归档、Spec 文档体检与运行期调用统计，跨机用 `abench workspace sync` 按内容哈希增量同步（0 常驻守护进程，多机同仓自动按 Git remote 合并并防旧覆盖）；
- **外部平台 Issue 聚合**：内置官方 SDK 接入 **GitLab / GitHub / Gitea / Forgejo Issues**，支持按分区增量同步、回看窗口选择、跨规则外部 ID 去重、多维多选筛选与自定义标签列；
- **内网/边缘采集模式**：对于仅特定办公机可访问的私有 GitLab，可通过 `abench task-source sync` 或 `abench task-source watch`（SSE 实时唤醒 + 白天低频定时）将增量结果安全推送到中心服务端。

---

## 5 分钟快速开始

### 1. 构建并启动中心服务端

```bash
# 构建单二进制（内嵌 React 前端，纯 Go 零 CGO）
make build

# 启动中心服务端（默认监听 127.0.0.1:4173，本机免鉴权）
./abench serve

# 若需跨局域网 / Tailscale 访问，监听 0.0.0.0 并自动生成访问 Token
./abench serve --listen 0.0.0.0:4173
```

浏览器打开 `http://127.0.0.1:4173` 即可进入工作台（也可使用 `?embed=1` 无外框窄栏模式嵌入其他页面）。

### 2. 用 CLI 体验 4 种高频交互

```bash
# 1）发起提问拍板（自动附带当前 Agent 最近对话上下文，阻塞等待 JSON 回执）
./abench ask "跨机资产存储使用哪种后端？" \
  -o "s3:S3 / RustFS / OSS 预签名直传（推荐）" \
  -o "local:服务端本地 blobs 目录" \
  --allow-text

# 2）推送改前 / 改后对比图，进入并排 & 卷帘审阅台
./abench push --title "首页视觉修复" --before ./before.png --after ./after.png --wait

# 3）推送静态 HTML 原型目录（支持桌面 / 平板 / 手机多视口切换）
./abench push --title "新页面原型" --file ./dist-preview --wait

# 4）发送单向非阻塞提醒（不占待审数字，适合进度汇报 / 构建完成 / 异常告警）
./abench notify "构建完成" -m "桌面安装包已就绪" --level success --project agent-bench
```

多方案对比（2..N 个图片 / HTML / URL 候选）只需传入 `--manifest ./compare.json`：

```json
{
  "candidates": [
    { "id": "a", "label": "方案 A", "ref": "./a.png" },
    { "id": "b", "label": "方案 B", "ref": "./b.html" }
  ]
}
```

### 3. 接入你的编码 Agent

为避免冗长参数手册常驻上下文，`abench` 采用「2 行极简常驻提示词 + 按需查卡」设计：

```bash
./abench guide          # Agent 按需查看精简操作卡
./abench guide snippet  # 输出 2 行可直接放入 AGENTS.md / CLAUDE.md 的提示词
```

仓库同时提供极薄发现型 Skill 模板 [`skills/agent-bench/SKILL.md`](skills/agent-bench/SKILL.md)，可安装到 `~/.agents/skills/agent-bench/` 供各类编码 Agent 自动触发。

### 4. 构建桌面客户端（Wails v3.1.0）

桌面端位于独立 Go 子模块 `desktop/`，与浏览器共享 **100% 同一套前端代码**，支持 **远端中心服（Remote）** 与 **本机模式（Local，未启动时可内嵌拉起服务端）** 热切换，首次启动自动进入连接向导：

```bash
# 构建 Windows x64 客户端（在 Linux / macOS / Windows 均可零 CGO 直接交叉编译）
make desktop-win
# 产物：dist/agent-bench-desktop-windows-amd64.exe

# 构建 macOS .app 应用包（需在 macOS 本机执行，内置 ad-hoc 签名以支持原生通知中心）
make desktop-mac
# 产物：desktop/build/bin/Agent Bench.app
```

### 5. 可选：对接 S3 兼容对象存储（RustFS / 阿里云 OSS / MinIO / R2）

默认上传至服务端本地 `<data-dir>/blobs/`（SHA-256 秒传去重）。在 `~/.config/agent-bench/config.json`（或通过 `ABENCH_S3_*` 环境变量）配置 S3 存储后，服务端自动签发 **Presigned PUT URL** 让 CLI 零中转直传，工作机无需分发对象存储密钥：

```json
{
  "storage": {
    "driver": "s3",
    "s3": {
      "endpoint": "http://127.0.0.1:9000",
      "public_endpoint": "https://s3.example.com",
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

### 6. 可选：接入本地工作区与多源任务看板

```bash
# 方式 1：同机只读挂载（自动发现下级 1–2 层子仓的 .fernflow / .trellis）
./abench serve --workspace dev=/path/to/workspace

# 方式 2：跨机按内容哈希增量同步（0 常驻进程；支持 Hook 自动触发）
./abench workspace sync /path/to/workspace
./abench workspace hook-snippet

# 方式 3：边缘采集外部 Issue 源（GitLab / GitHub / Gitea / Forgejo）
./abench task-source sync
./abench task-source watch --schedule "09:00,11:00,13:30,15:30,17:30,20:00"
```

---

## 架构速览

```text
                ┌── WebUI（浏览器 / Wails v3 桌面壳 + 置顶浮窗）── HTTP + SSE ──┐
                │                                                               ▼
外部脚本/终端 ──┴── CLI（ask / push / notify / wait / sync）─── HTTP API ──▶ [ abench serve ]
                                                                                ▲
Claude/Codex/OMP ── MCP（/mcp Streamable HTTP + stdio 桥接）────────────────────┘
                                                                                │
                              SQLite WAL + FTS5 / 本地 Blobs 或 S3 预签名直传 ◀──┘
```

### 核心工程原则

1. **单中心服务端 + 多机无状态 CLI**：`abench serve` 是唯一写盘与状态真源；其他工作机仅安装 `abench` CLI，平时 0 常驻守护进程。
2. **纯 Go 零 CGO 单二进制**：内置 `modernc.org/sqlite`（WAL + FTS5 全文检索），抽象 `core.Repository` 接口保留按需扩展 PostgreSQL 的能力；服务端与 CLI 零 Wails/CGO 依赖。
3. **前后端零桌面绑定**：`web/` 前端仅通过标准 HTTP + SSE 通信，无任何桌面框架专有绑定，保证浏览器端与桌面端体验一致。
4. **安全边界清晰**：跨机访问默认 Token/Cookie 最小鉴权；可选本地路径引用严格校验登记表、`filepath.Clean`、根目录白名单并拒绝符号链接逃逸；工作区与任务源只读投影，绝不反写仓库。

### 目录结构

```text
agent-bench/
├── cmd/abench/          # 单二进制入口：serve / ask / push / notify / wait / collect / mcp / workspace / task-source
├── desktop/             # 独立 Wails v3.1.0 桌面壳子模块（主窗、置顶浮窗、系统托盘、原生通知、自更新、打包脚本）
├── internal/
│   ├── core/            # 条目状态机、SQLite/WAL+FTS5 存储、多层配置、SSE 总线、ntfy 门铃
│   ├── blob/            # 本地与 S3/RustFS/OSS 预签名直传 Blob 存储
│   ├── cache/           # 内容寻址 SHA-256 LRU 本地磁盘缓存（Singleflight + Range 206）
│   ├── desktop/         # 纯 Go 桌面回环网关、双模式控制面、多端互斥弹窗路由与连接向导
│   ├── adapters/        # 只读适配器（本地工作区增量同步 + GitLab/GitHub/Gitea/Forgejo 任务源）
│   └── server/          # HTTP API、受白名单保护的资源代理、最小鉴权、/mcp 端点
├── web/                 # React + Vite + TypeScript 前端（纯 HTTP + SSE + 零 React 独立弹窗入口）
├── skills/agent-bench/  # 供编码 Agent 自动触发的发现型 Skill 模板
├── docs/                # 规格文档、交互式历史原型与 V2/V3 路线图
├── DESIGN.md            # 设计系统规范（色板、字号阶梯与交互约束）
└── LICENSE              # MIT
```

---

## 路线图

- [x] **V1.0 核心审阅台与闭环**：`abench serve`（HTTP + SSE + `/mcp`）、完整 CLI 工作流、五大对比视图与 HTML 原型沙箱、会话上下文自动附带、三态决策路由、`?embed=1` 嵌入、3 套皮肤与可选 `ntfy` 门铃。
- [x] **V1.1 本地工作区观测台**：基于独立 SQLite 投影接入 FernFlow / Trellis，支持跨机 `workspace sync`、看板/列表树切换、按月归档、全文检索、Spec 体检与事件统计下钻。
- [x] **V2.0 / V2.1 桌面端与集中通知体验**：Wails v3.1.0 独立桌面壳（远端/本机双模式、系统托盘、原生通知、九宫格可拖拽 AlwaysOnTop 置顶快回浮窗、多设备互斥弹窗路由、锁屏静默/勿扰模式、三层 SHA-256 本地缓存与桌面自更新）；Windows 已验证，macOS 构建脚本就绪待真机验收（[`docs/roadmap-v2-desktop-cache.md`](docs/roadmap-v2-desktop-cache.md)）。
- [x] **多源任务看板**：统一只读聚合本地工作区与 GitLab / GitHub / Gitea / Forgejo Issues，支持按分区同步、回看窗口、边缘采集与自定义标签列。
- [ ] **V2.2 差异化体验与公开开源准备（下一阶段）**：
  - **「程序员夸夸师」情绪价值系统**（`<20ms` 预制语音池快通道 + 聚焦预生成竞态 TTS 慢通道，[`docs/roadmap-v2-praise-coach.md`](docs/roadmap-v2-praise-coach.md)）；
  - 截图画框坐标批注与三栏对比增强；
  - 补充实机演示截图 / GIF、小范围试用反馈打磨与官网文档上线。
- [ ] **V3+ 远期（可选团队协作）**：保持个人单机/自托管默认形态不变，按需开启 OIDC + 个人 PAT 多用户队列、审阅转交与 PostgreSQL 后端（[`docs/roadmap-v3-multi-user-team.md`](docs/roadmap-v3-multi-user-team.md)）。

---

## 预览交互式历史原型

```bash
python3 -m http.server 8765 -d docs/prototypes
# 浏览器访问 http://127.0.0.1:8765/
```

## 许可

基于 [MIT License](LICENSE) 开源。
