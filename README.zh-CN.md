# askify

[English](README.md) | **简体中文**

**面向多 AI Agent 协作的独立审阅台与集中 Ask / 通知中心（CLI：`askify`）。**

无论是编程 Agent（Claude Code / Codex / OpenCode 等），还是其他支持 CLI / MCP 的多 Agent 办公与创作工作流，`askify` 都能为分散在多终端、多台工作机上的 AI Agent 提供同一张专为人类设计的**并排对比审阅桌**、**不打扰又不漏消息的桌面快回中心**，以及**暖纸护眼阅读体验**。

> 单二进制 · 零 CGO · 框架无关 · Web + Wails v3 桌面端共享 100% 同一套前端 · 开源协议 [MIT](LICENSE)

<p align="center">
  <img src="site/public/screenshots/workbench-compare-sepia.png" alt="Askify 暖纸护眼主题下的改前改后对比审阅台" width="920" />
</p>

<details>
<summary>展开更多实机截图（暗房低眩光模式、HTML 原型多视口沙箱、统一 Artifact 产物中心）</summary>

| 暗房低眩光模式（darkroom） | HTML 交互原型多视口沙箱 |
| --- | --- |
| ![Askify 暗房模式](site/public/screenshots/workbench-compare-darkroom.png) | ![Askify HTML 原型沙箱](site/public/screenshots/workbench-prototype-sepia.png) |

![Askify 统一 Artifact 产物中心](site/public/screenshots/artifacts-library-sepia.png)

</details>

---

## 我该下载哪个安装包？

每次 Release 会使用**同一版本号**同步提供两类互补产物 + 多架构 Docker 镜像：

| 产物 | 角色定位 | 适合场景 |
| --- | --- | --- |
| **Askify 桌面端**（`askify-desktop-windows-amd64.exe` / `askify-desktop-darwin-arm64.app.tar.gz`） | 系统托盘 + 置顶快回弹窗 + **内置本机服务端** | 日常盯屏的 Windows / macOS 电脑（纯单机双击即用，也可连远端中心服） |
| **`askify` CLI & 中心服务端**（`npm i -g @mudssky/askify` 或 `askify_<ver>_<os>_<arch>.tar.gz` / `.zip`） | 终端命令（`ask` / `push` / `notify` / `wait` / `mcp`）+ 无头服务端（`serve`） | 每台跑 AI Agent 的本机 / WSL / 远程 Linux 开发机（按 OS/架构精准下发纯 Go 二进制，零 `postinstall` 脚本，支持 `npmmirror`） |
| **Docker 镜像**（`ghcr.io/mudssky/askify`，`linux/amd64` + `linux/arm64`） | 自托管中心控制面 | 常驻 NAS / 局域网主机 / 云服务器，配合 [`compose.example.yml`](compose.example.yml) 一键启动 |

---

## 为什么需要 askify？

当你同时驱动多个 AI Agent 并行工作时，真正的瓶颈往往不在「让 AI 生成内容」，而在**人机交接、集中回答 Ask 与视觉验收的最后 1 公里**：

- **视觉与原型不好并排对比**：改前/改后 UI 截图、多套设计候选、交互式 HTML 原型散落在不同目录或临时预览页里，来回切窗口很难看清细节，也难以把精准修改意见结构化回传给 Agent；
- **多 Agent 提问容易漏掉、纯通知又没法就地回复**：多个 Agent 各自停在后台等拍板，常常忘在角落；而单向通知只能「看一眼划走」，真正需要你做决定的事项缺少一个可清零的集中队列；
- **盯着终端读长方案太费眼**：AI 时代大量时间都在读技术方案、审报告与看上下文，长时间面对高反差纯黑终端非常容易视觉疲劳；
- **频繁切窗口翻上下文很消耗心神**：看到提问还得切回去回忆前因后果，连续挑刺拍板久了容易疲惫麻木，缺少顺手的连审节奏和正向反馈。

`askify` 把**视觉并排审阅台 + 画框批注**、**多 Agent 集中 Ask 与可配置桌面窗口路由**、**统一产物库**、**暖纸护眼阅读**收拢到同一张独立工作桌上，让你把注意力留给真正需要人类判断的决策。

---

## 四大核心亮点

### 1. 专为 AI 产物打造的并排对比、画框批注、微应用桥接与统一产物库
- **五大对比视图**：`网格画廊`（2/3 栏）、`逐页翻看`、`上下对比`、`左右分屏`、`1v1 PK`（支持并排与**卷帘滑块 Wipe 拖动对比**），键盘 `←/→` 翻页、`1–5` 秒切视图。
- **截图画框坐标批注**：直接在截图/灯箱中拖框标号 `1/2/3`，一键回传结构化坐标与标注合成 PNG 给 Agent，告别“左上角那个按钮往右挪一点”的口头沟通成本。
- **交互式微应用双向桥接（`window.askify.submit`）**：同源 HTML 沙箱自动注入 `--askify-*` 主题变量与回传桥接，拖拽调参或批量筛选后直接把结构化 JSON 送回阻塞等待的 Agent（敏感键自动脱敏为 `***`，并支持一键收藏为常用微工具）。
- **真实原型、异构预览与真全屏**：原生预览静态 HTML 目录（支持 `--entry` 非根入口与 `--bundle-single` 离线内联、桌面/平板/手机视口）与 `100vw × 100vh` 真全屏模式；Markdown 原生支持 Mermaid 图表、KaTeX 公式与代码高亮；支持 PDF、CSV/TSV/XLSX 与懒加载 `.docx` / `.pptx`。
- **统一 Artifact 产物中心**：画廊自动续载流 + 服务端分页明细表，支持虚拟文件夹、打包下载、跨实例复制（`askify artifact copy --to <profile>`）与跨条目对比。
- **自带前因后果**：审阅卡片侧边自动呈现对应 Agent 的最近数轮对话摘要，不用回忆“它刚才在干嘛”。

### 2. 多 Agent 集中 Ask、对外分享拍板链接 & 桌面窗口路由
- **阻塞队列 vs 单向提醒解耦**：需要人拍板、验收的走 `askify ask` / `askify push --wait` 进入可清零待审队列；纯进度汇报、异常告警走 `askify notify`（支持入站 Webhook 与 Windows 通知接管），不占待审数字。
- **对外免登录投票与拍板链接（`/s/{code}`）**：与主控制面物理隔离，支持群投票、一次性让渡拍板（点击后直接唤醒终端 Agent）、可选提取码与二维码，以及产物与任务时间线的只读分享。
- **智能大小窗路由与托盘舒展入场动效（Wails v3）**：极简纯文字单题走无边框 AlwaysOnTop 置顶快回小窗（`↑/↓` + `Enter`、`1–9` 秒回），HTML 原型/图片/多方案对比可直开最大化桌面主窗或浏览器标签页；内置 3 套一键场景预设与 GPU 零重排入场动效。
- **多设备协同不轰炸**：支持多桌面端**互斥弹窗路由**、系统锁屏自动静默、本机勿扰开关、Windows/macOS 开机自启动，以及 SHA-256 LRU 本地磁盘缓存（HTTP `Range` 206）与桌面后台自更新。

### 3. 告别费眼：暖纸护眼主题、精细排版与中英双语
- **暖纸护眼模式（`sepia`）**：柔和低眩光暖纸底色与温和深墨文字搭配苔绿强调色，支持 `sepia`（暖纸）/ `sheet`（浅纸）/ `darkroom`（暗房）与跟随系统；桌面端同步原生底色冷启动防闪白。
- **阅读级排版与双语**：全局字号、字体预设、Markdown 行距/栏宽、减弱动效均可实时预览；顶栏与设置页一键切换中英文（`zh-CN` / `en`），Web 与桌面弹窗实时同步。

### 4. 一条命令接入任意 Agent、本地可观测审计与多源任务看板
- **零框架绑定**：通过 CLI、`Streamable HTTP /mcp`（含 stdio 桥接）或离线内置 Skill（`askify skill install`）接入任意编码或通用 AI Agent；`askify ask` / `wait` 采用 25 秒分段长轮询穿透反代超时。
- **零正文本地遥测与敏感操作审计日志**：可选采集本机 Agent CLI / MCP 调用习惯与耗时指标（支持 `7–365` 天或 `0` 永不清理，亦可通过 `ASKIFY_TELEMETRY=0` 一键关闭），并只追加记录安全与拍板审计日志，在「设置 → 观测与审计管理台（`/observability`）」按需查阅。
- **多源任务与路线图看板（可选）**：只读聚合本地 FernFlow / Trellis 工作区与 GitLab / GitHub / Gitea / Forgejo Issues，同时提供内置可写项目、任务与路线图里程碑，支持 Task ↔ Ask ↔ Artifact 版本链绑定。

---

## 5 分钟快速开始

### 方式一：通过 npm 一行安装 CLI（推荐）、Releases 单文件或源码构建

```bash
# 通过 npm 安装（按系统/架构自动匹配预编译纯 Go 二进制，零 postinstall 脚本）
npm i -g @mudssky/askify
# 国内网络可直接使用 npmmirror 镜像加速：
# npm i -g @mudssky/askify --registry=https://registry.npmmirror.com

# 或从 GitHub Releases 直接下载预编译单文件（支持 Linux / macOS / Windows 的 amd64 & arm64）
# https://github.com/mudssky/askify/releases/latest
curl -fsSL https://github.com/mudssky/askify/releases/download/v0.7.0/askify_0.7.0_linux_amd64.tar.gz | tar -xz
sudo mv askify /usr/local/bin/

# 或从源码构建单二进制（内嵌 React 前端，纯 Go 零 CGO）
make build

# 启动中心服务端（默认监听 127.0.0.1:4173，本机免鉴权）
askify serve

# 若需跨局域网 / Tailscale 自托管，监听 0.0.0.0；首次打开网页可选择「多用户」或「单人」模式
askify serve --listen 0.0.0.0:4173
```

浏览器打开 `http://127.0.0.1:4173` 即可进入工作台（支持 `?embed=1` 无外框嵌入与 `?lang=zh-CN|en` 语言指定）。

### 方式二：Docker / GHCR 多架构镜像自托管

```bash
# 直接拉取官方 GHCR 多架构镜像（linux/amd64 + linux/arm64）
docker pull ghcr.io/mudssky/askify:latest

# 或使用 Docker Compose 一键启动
cp compose.example.yml compose.yml
docker compose up -d
```

### 自托管模式、数据库与多实例混连

全新自托管实例（监听 `0.0.0.0` 且未通过环境变量固定模式或令牌）在首次打开浏览器时会进入**开局一次性模式引导**，选定后写入 `/data/config.json` 即刻生效且不再重复弹出；本机 `127.0.0.1` 与桌面端独立 Local 模式始终保持免登录零配置。

| 维度 | 个人单人模式（`single`） | 团队多用户模式（`multi-user`） |
| --- | --- | --- |
| **适用场景** | 个人本机 / 个人自托管节点 | 团队或公司多人共用同一台中心实例 |
| **认证与隔离** | 本机免鉴权，对外由单一 `ASKIFY_TOKEN` 保护；零登录页、无成员管理菜单 | Argon2id 本地账号、邀请链接、批量导入与可选钉钉 OAuth 2.0；按人硬隔离待审队列、通知、产物库与内置项目，`/s/{code}` 公开分享仍免登录可用 |
| **配置方式** | 开局引导选「单人」，或设置 `ASKIFY_AUTH_MODE=single` / `ASKIFY_TOKEN` | 开局引导选「多用户」创建管理员，或设置 `ASKIFY_AUTH_MODE=multi-user`（详见 [`docs/deploy-multi-user-dingtalk.md`](docs/deploy-multi-user-dingtalk.md)） |

- **双数据库后端（零 CGO · 嵌入式 `goose/v3` 自动迁移）**：
  - 默认 **SQLite**（`modernc.org/sqlite`，WAL + FTS5）：零外部依赖，开箱即用；
  - 可选 **PostgreSQL**（`pgx/v5/stdlib` + `sqlc`，原生 `JSONB` / `TIMESTAMPTZ` / `tsvector` GIN 全文索引）：设置 `ASKIFY_DB_DRIVER=postgres` 与 `ASKIFY_DATABASE_URL` 即可无缝切换，启动自动建表迁移；存量 SQLite 实例支持通过 `askify db migrate-to-postgres` 原子迁移全部 24 张表。
- **桌面端与 CLI 多实例混连**：
  - 同一台电脑的桌面端与 CLI 共享 `~/.config/askify/config.json` 命名档案，可同时登记**个人单人服 + 团队多用户服 + 本机独立 Local 模式**并在顶栏/托盘一键热切换；
  - 桌面端新增远端档案时会自动探测目标服务端认证模式：连单人服填访问 Token，连多用户服可直接用**账号密码**或**钉钉一键登录**自动签发并保存设备 PAT（`askify_pat_...`），CLI 亦可用 `askify profile add work --server <url> --token <pat> --use` 绑定。

### 3 分钟离线交互体验（Demo 脚本）

在本地启动 `./askify serve` 后，运行离线演示脚本即可一键推送 4 条样例（结构化 Ask、改前/改后 SVG 卷帘对比、交互式 HTML 原型与非阻塞 Notify）：

```bash
./scripts/demo.sh
```

### 高频 CLI 命令速览

```bash
# 1）发起提问拍板（自动附带当前 Agent 最近对话上下文，阻塞等待 JSON 回执）
./askify ask "跨机资产存储使用哪种后端？" \
  -o "s3:S3 / RustFS / OSS 预签名直传（推荐）" \
  -o "local:服务端本地 blobs 目录" \
  --allow-text

# 2）推送改前 / 改后对比图，进入并排 & 卷帘审阅台
./askify push --title "首页视觉修复" --before ./before.png --after ./after.png --wait

# 3）推送静态 HTML 原型目录（支持桌面 / 平板 / 手机多视口切换）
./askify push --title "新页面原型" --file ./dist-preview --wait

# 4）发送单向非阻塞提醒（不占待审数字）
./askify notify "构建完成" -m "桌面安装包已就绪" --level success --project askify
```

### 接入你的 AI Agent & 内置官方 Skill

`askify` 单二进制内置了两套离线官方 Skill，一条命令即可安装到 Claude Code、Codex、OpenCode 等兼容宿主（`askify skill list` / `askify skill install`）：

| Skill | 定位 | 能力说明 |
| --- | --- | --- |
| **`askify`**（[`skills/askify/SKILL.md`](skills/askify/SKILL.md)） | 核心默认 | 极薄 HITL 发现入口：不往上下文堆砌大段参数手册，只教 Agent 何时把提问拍板、改前改后对比、交互式微应用或对外投票链接交给 `askify`，需要具体参数时按需跑 `askify guide`。 |
| **`askify-explainer`**（[`skills/askify-explainer/SKILL.md`](skills/askify-explainer/SKILL.md)） | 可选增强 | 零外网依赖单文件交互图解生成器：基于真实源码产出首屏 SVG 架构图、图文双向悬停高亮、单步推演器（Stepper），并原生支持暖纸 / 浅纸 / 暗房三套皮肤联动。 |

```bash
askify skill install          # 离线安装核心 askify Skill
askify skill install --all    # 同时安装 askify-explainer 交互架构图解 Skill
askify guide                  # Agent 按需查看精简操作卡
askify guide snippet          # 输出 2 行可直接放入 AGENTS.md / CLAUDE.md 的提示词
```

**由 `askify-explainer` Skill 基于源码直接生成的交互式架构图解**（点击下方预览图直达在线可交互 HTML 页面，可现场悬停 SVG 节点、点击卡片并切换「6 步唤醒推演」）：

<p align="center">
  <a href="https://mudssky.github.io/askify/demos/askify-architecture-explainer.html">
    <img src="site/public/screenshots/explainer-architecture-sepia.png" alt="由 askify-explainer 生成的 Askify 交互式项目架构图解" width="920" />
  </a>
</p>

### 构建桌面客户端（Wails v3.1.0）

```bash
# Windows x64 客户端（在 Linux / macOS / Windows 均可零 CGO 直接交叉编译）
make desktop-win
# 产物：dist/askify-desktop-windows-amd64.exe

# macOS .app 应用包（需在 macOS 本机执行，内置 ad-hoc 签名以支持原生通知中心）
make desktop-mac
# 产物：desktop/build/bin/Askify.app
```

### 可选：对接 S3 兼容对象存储（RustFS / 阿里云 OSS / MinIO / R2）

默认上传至服务端本地 `<data-dir>/blobs/`（SHA-256 秒传去重）。配置 S3 后服务端自动签发 **Presigned PUT URL** 让 CLI 零中转直传，工作机无需分发对象存储密钥：

```json
{
  "storage": {
    "driver": "s3",
    "s3": {
      "endpoint": "http://127.0.0.1:9000",
      "public_endpoint": "https://s3.example.com",
      "region": "us-east-1",
      "bucket": "askify",
      "access_key": "<ACCESS_KEY>",
      "secret_key": "<SECRET_KEY>",
      "force_path_style": true,
      "direct_upload": true
    }
  }
}
```

---

## 架构速览

```text
                ┌── WebUI（浏览器 / Wails v3 桌面壳 + 置顶浮窗）── HTTP + SSE ──┐
                │                                                               ▼
外部脚本/终端 ──┴── CLI（ask / push / notify / wait / sync）─── HTTP API ──▶ [ askify serve ]
                                                                                ▲
各类 AI Agent ───── MCP（/mcp Streamable HTTP + stdio 桥接）────────────────────┘
                                                                                │
                      SQLite (WAL+FTS5) / PostgreSQL (pgx+goose) + Local/S3 Blobs ◀──┘
```

### 目录结构

```text
askify/
├── cmd/askify/          # 单二进制入口：serve / ask / push / notify / wait / collect / artifact / mcp / workspace / task-source
├── desktop/             # 独立 Wails v3.1.0 桌面壳子模块（主窗、置顶浮窗、系统托盘、原生通知、自更新、打包脚本）
├── internal/
│   ├── core/            # 条目状态机、SQLite/WAL+FTS5 存储、多层配置、SSE 总线、ntfy 门铃
│   ├── blob/            # 本地与 S3/RustFS/OSS 预签名直传 Blob 存储
│   ├── cache/           # 内容寻址 SHA-256 LRU 本地磁盘缓存（Singleflight + Range 206）
│   ├── desktop/         # 纯 Go 桌面回环网关、双模式控制面、智能窗口路由、多端互斥弹窗与连接向导
│   ├── adapters/        # 只读适配器（本地工作区增量同步 + GitLab/GitHub/Gitea/Forgejo 任务源）
│   └── server/          # HTTP API、受白名单保护的资源代理、最小鉴权、/mcp 端点与预压缩静态托管
├── web/                 # React + Vite + TypeScript 前端（纯 HTTP + SSE + 零 React 独立弹窗入口）
├── scripts/             # 离线体验演示脚本（demo.sh）
├── skills/askify/       # 供 AI Agent 自动触发的发现型 Skill 模板
├── docs/                # 规格文档、交互式历史原型与演进路线图
├── compose.example.yml  # 标准 Docker Compose 自托管示例
├── DESIGN.md            # 设计系统规范（色板、字号阶梯与交互约束）
└── LICENSE              # MIT
```

---

## 路线图

- [x] **v0.1–v0.3 核心审阅台、桌面端与产物中心**：`askify serve`（HTTP + SSE + `/mcp`）、五大对比视图、HTML 原型沙箱、Wails v3 独立桌面壳、多设备互斥弹窗、三层本地缓存、桌面自更新、工作区路线图/内置任务系统、统一 Artifact 产物中心、截图画框坐标批注与真全屏预览。
- [x] **v0.4–v0.6 生态扩展、对外分享与交互式微应用**：可配置桌面窗口路由与托盘 GPU 动效、通知中心与多格式 Webhook / Windows 通知接管、`/s/{code}` 对外投票与一次性拍板链接、Askify Interactive Bridge v1 双向微应用回传、多文件 `--entry` / `--bundle-single` 离线打包、命名多实例档案（`profile`）与跨实例产物复制、离线内置 Skill 管理（`askify skill`）。
- [x] **v0.7 多用户团队版、PostgreSQL 双库迁移、可观测审计与正式开源发布**：开局单人/多用户模式向导、Argon2id + 邀请链接 + 钉钉 OAuth、独立 `/profile` 头像页与设置三层归属、PostgreSQL 双库驱动与 `askify db migrate-to-postgres` 24 表原子迁移、零正文 Agent 遥测与敏感操作审计管理台、桌面开机自启动与 `nopostgres` 瘦身构建、GitHub Release / GHCR / 官网上线。
- [ ] **后续演进**：
  - [ ] macOS 实机全链路验收与桌面端 GitHub Releases 直连自更新源；
  - [ ] npm Trusted Publishing（OIDC）零 Token 自动发版；
  - [ ] 「程序员夸夸师」情绪正反馈系统与多 Agent 协作收件箱编排（[`docs/roadmap-v2-praise-coach.md`](docs/roadmap-v2-praise-coach.md)）。

---

## 参与贡献、安全与变更记录

- **贡献指南与多语言翻译**：参见 [`CONTRIBUTING.md`](CONTRIBUTING.md)
- **安全策略与漏洞披露**：参见 [`SECURITY.md`](SECURITY.md)
- **变更日志**：参见 [`CHANGELOG.md`](CHANGELOG.md)

## 许可

基于 [MIT License](LICENSE) 开源。
