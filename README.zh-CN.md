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
| **`askify` CLI & 中心服务端**（`askify_<ver>_<os>_<arch>.tar.gz` / `.zip`） | 终端命令（`ask` / `push` / `notify` / `wait` / `mcp`）+ 无头服务端（`serve`） | 每台跑 AI Agent 的本机 / WSL / 远程 Linux 开发机（支持 Linux/macOS/Windows 的 amd64 & arm64） |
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

### 1. 专为 AI 产物打造的并排对比、画框批注与统一产物库
- **五大对比视图**：`网格画廊`（2/3 栏）、`逐页翻看`、`上下对比`、`左右分屏`、`1v1 PK`（支持并排与**卷帘滑块 Wipe 拖动对比**），键盘 `←/→` 翻页、`1–5` 秒切视图。
- **截图画框坐标批注**：直接在截图/灯箱中拖框标号 `1/2/3`，一键回传结构化坐标与标注合成 PNG 给 Agent，告别“左上角那个按钮往右挪一点”的口头沟通成本。
- **真实原型、异构预览与真全屏**：原生预览静态 HTML 目录（内置桌面 / 平板 / 手机视口）与 `100vw × 100vh` 真全屏模式（含原生 Fullscreen API）；Markdown 原生支持 Mermaid 图表、KaTeX 公式与代码高亮；支持 PDF、CSV/TSV/XLSX 与懒加载 `.docx` / `.pptx`。
- **统一 Artifact 产物中心**：画廊自动续载流 + 服务端分页明细表，支持跨条目选中对比与一键回跳原提问。
- **自带前因后果**：审阅卡片侧边自动呈现对应 Agent 的最近数轮对话摘要，不用回忆“它刚才在干嘛”。

### 2. 多 Agent 集中 Ask 中心 & 可配置桌面窗口路由与入场动效
- **阻塞队列 vs 单向提醒解耦**：需要人拍板、验收的走 `askify ask` / `askify push --wait` 进入可清零待审队列；纯进度汇报、构建完成、异常告警走 `askify notify`，不占待审数字。
- **智能大小窗路由与托盘舒展入场动效（Wails v3）**：极简纯文字单题走无边框 AlwaysOnTop 置顶快回小窗（`↑/↓` + `Enter`、`1–9` 秒回），HTML 原型/图片/多方案对比可直开最大化桌面主窗或浏览器标签页；内置 3 套一键场景预设与 GPU 零重排入场动效。
- **多设备协同不轰炸**：支持多桌面端**互斥弹窗路由**、系统锁屏自动静默、本机勿扰开关；可选 `ntfy` 门铃推送到手机。
- **透明三层本地缓存 + 桌面自更新**：内容寻址 SHA-256 LRU 本地磁盘缓存（支持 HTTP `Range` 206），高清截图与媒体二次打开毫秒级命中且支持后台自更新。

### 3. 告别费眼：暖纸护眼主题、精细排版与中英双语
- **暖纸护眼模式（`sepia`）**：柔和低眩光暖纸底色与温和深墨文字搭配苔绿强调色，支持 `sepia`（暖纸）/ `sheet`（浅纸）/ `darkroom`（暗房）与跟随系统；桌面端同步原生底色冷启动防闪白。
- **阅读级排版与双语**：全局字号、字体预设、Markdown 行距/栏宽、减弱动效均可实时预览；顶栏与设置页一键切换中英文（`zh-CN` / `en`），Web 与桌面弹窗实时同步。

### 4. 一条命令接入任意 Agent + 多源任务与路线图看板（可选）
- **零框架绑定**：通过 CLI、`Streamable HTTP /mcp`（含 stdio 桥接）或极薄发现型 Skill [`skills/askify/SKILL.md`](skills/askify/SKILL.md) 接入任意编码或通用 AI Agent；`askify ask` / `wait` 采用 25 秒分段长轮询穿透反代超时。
- **多源任务与路线图看板**：只读聚合本地 FernFlow / Trellis 工作区与 GitLab / GitHub / Gitea / Forgejo Issues，同时提供内置可写项目、任务与路线图里程碑，支持 Task ↔ Ask ↔ Artifact 版本链绑定。

---

## 5 分钟快速开始

### 方式一：通过 npm（国内可走 npmmirror）或源码构建单二进制

```bash
# 通过 npm 安装预编译原生单文件（按系统自动只拉当前平台 ~8 MB 子包）
npm i -g @mudssky/askify --registry=https://registry.npmmirror.com

# 或从源码构建单二进制（内嵌 React 前端，纯 Go 零 CGO）
make build

# 启动中心服务端（默认监听 127.0.0.1:4173，本机免鉴权）
askify serve

# 若需跨局域网 / Tailscale 自托管，监听 0.0.0.0；首次打开网页可选择「多用户」或「单人」模式
askify serve --listen 0.0.0.0:4173
```

浏览器打开 `http://127.0.0.1:4173` 即可进入工作台（支持 `?embed=1` 无外框嵌入与 `?lang=zh-CN|en` 语言指定）。

### 方式二：Docker Compose 自托管

```bash
cp compose.example.yml compose.yml
docker compose up -d --build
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
  - 可选 **PostgreSQL**（`pgx/v5/stdlib` + `sqlc`，原生 `JSONB` / `TIMESTAMPTZ` / `tsvector` GIN 全文索引）：设置 `ASKIFY_DB_DRIVER=postgres` 与 `ASKIFY_DATABASE_URL` 即可无缝切换，启动自动建表迁移。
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

### 接入你的 AI Agent

```bash
./askify guide          # Agent 按需查看精简操作卡
./askify guide snippet  # 输出 2 行可直接放入 AGENTS.md / CLAUDE.md 的提示词
```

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

- [x] **v0.1–v0.2 核心审阅台与桌面端闭环**：`askify serve`（HTTP + SSE + `/mcp`）、五大对比视图、HTML 原型沙箱、Wails v3 独立桌面壳、多设备互斥弹窗、三层本地缓存、桌面自更新与多源只读任务看板。
- [x] **v0.3 审阅闭环与路线图可视化**：工作区路线图与内置项目/任务系统、统一 Artifact 产物中心、截图画框坐标批注、顶栏导航与页面深链、真全屏预览与长列表混合续载/分页。
- [ ] **v0.4 生态联动、差异化亮点与公开开源发布（进行中）**：
  - [x] 桌面端窗口路由可配置化与托盘 GPU 舒展入场动效；
  - [x] 开源工程基建（多平台 CI/Release 流水线、GHCR 多架构镜像、体积瘦身、社区合规与离线 Demo）；
  - [ ] Webhook 与 Windows 系统通知中枢扩展；
  - [ ] 可分享 Ask 投票链接与访问安全治理（底特律变人式分支统计）；
  - [ ] 「程序员夸夸师」情绪正反馈系统与生态插件接入（[`docs/roadmap-v2-praise-coach.md`](docs/roadmap-v2-praise-coach.md)）；
  - [ ] macOS 实机验收、国内镜像分发线路与正式公开展示素材 / 官网。
- [ ] **v1.0 远期（可选团队协作）**：保持个人单机/自托管零配置默认形态不变，按需评估多用户空间与多 Agent 编排总线（[`docs/roadmap-v3-multi-user-team.md`](docs/roadmap-v3-multi-user-team.md)）。

---

## 参与贡献、安全与变更记录

- **贡献指南与多语言翻译**：参见 [`CONTRIBUTING.md`](CONTRIBUTING.md)
- **安全策略与漏洞披露**：参见 [`SECURITY.md`](SECURITY.md)
- **变更日志**：参见 [`CHANGELOG.md`](CHANGELOG.md)

## 许可

基于 [MIT License](LICENSE) 开源。
