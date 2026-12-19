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

# 3. 发起提问确认卡（自动附带当前 Agent 最近会话上下文，阻塞等待 JSON 回执）
./abench ask "跨机资产存储使用哪种后端？" \
  -o "s3:RustFS 预签名直传（推荐）" \
  -o "local:服务端本地 blobs 目录"

# 4. 推送改前/改后对比图或静态 HTML 原型目录
./abench push --title "首页视觉修复" --before ./before.png --after ./after.png --wait
./abench push --title "新页面原型" --file ./dist-preview --wait

# 5. Agent 按需查看精简用法卡片（避免冗长参数手册常驻上下文）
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

## 架构分层

```text
agent-bench/
├── cmd/
│   └── abench/          # 单二进制入口：serve / push / wait / feedback / mcp
├── internal/
│   ├── core/            # 条目状态机、JSONL 存储、SSE 总线、ntfy 钩子
│   ├── adapters/        # 可插拔只读适配器（fernflow / trellis / skills）
│   └── server/          # HTTP API、受白名单保护的资源代理、最小鉴权、/mcp 端点
├── web/                 # React + Vite + TypeScript 前端（纯 HTTP + SSE，不绑定桌面壳）
├── docs/
│   └── prototypes/      # V1 交互式 UI 原型（3 套风格方案对比）
├── DESIGN.md            # 设计系统规范（google-labs-code/design.md 格式）
└── LICENSE              # MIT
```

## 路线图

- **V1.0（单展示 + 多方案比选 + 替代 Ask UI + 决策路由闭环 · 已完成）**：`abench serve`（HTTP + SSE + `/mcp`）+ CLI（`guide` / `ask` / `push` / `wait` / `collect` / `reply` / `feedback` / `mode` / `storage` / `mcp`）+ 跨 Tailscale 最小 Token/Cookie 鉴权 + 四大交互形态 + 三态决策路由 + `?embed=1` 无外框嵌入模式 + 3 套皮肤（`sheet`/`sepia`/`darkroom`）+ 可选 `ntfy` 门铃。
- **V1.1（工作区观测台 · 已完成）**：基于独立 SQLite 增量同步投影接入 FernFlow v0.4.0 与老 Trellis（看板/列表树切换、按月归档与正文检索、半屏/全屏文档抽屉、Spec 体检/老格式降噪/僵尸榜/易碎榜、`.runtime/events-*.jsonl` 统计下钻及跨机 `abench workspace sync`）。
- **V2（桌面壳与体验增强）**：
  - Wails 轻量桌面壳与内容寻址本地磁盘缓存（[`docs/roadmap-v2-desktop-cache.md`](docs/roadmap-v2-desktop-cache.md)）、多风格弹出窗、截图画框坐标批注与三栏对比；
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
