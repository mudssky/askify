# agent-bench V1.0 实施规格（开发单一真源）

> 状态：设计已定稿（2026-12-19），准备进入 V1.0 编码实施。  
> 视觉规范见根目录 `DESIGN.md`（已锁定方案 I：`docs/prototypes/prototype-i-unified-workbench.html` + 嵌入态参考 `docs/prototypes/prototype-h-v2-embed-popup.html`）。

---

## 一、核心定位与四大工作形态

`agent-bench`（CLI：`abench`）是一个**框架无关、跨 Agent、可嵌入**的本地人机协作工作台与决策总线。

一条推送条目（`Item`）统一承载四类高频场景，界面按形态与候选数量自动适配：

| 形态 | 触发条件 | 默认展示与交互 |
| --- | --- | --- |
| **1. 单产物展示（Single Showcase）** | `kind` 为 `visual` / `prototype` / `markdown` 且 `candidates.length == 1` | 不显示网格或对比工具条；单张图、单个 HTML/URL 或单份 Markdown 全幅干净呈现（支持缩放、桌面/移动视口切换、`F` 键沉浸看），底部提供「已阅 / 通过」或「留批注打回」 |
| **2. 双项对照（2-up / Wipe）** | `candidates.length == 2`（如改前 vs 改后） | 默认并排对照或拖拽卷帘滑块（网页原型自动双 iframe 交互对照），支持深底/浅底/棋盘格底色切换 |
| **3. 多方案海选（N-way Compare）** | `candidates.length >= 3`（如 3–8 套视觉稿或 React/HTML 原型） | 默认 2 列网格海选（支持标星/排除/选它），可无损切换 **漫画翻页（点边缘 + `←/→`）**、**竖向一滚一屏**、**横向画廊滚**、以及 **任选两项并排/卷帘 PK** |
| **4. 提问卡片（替代内置 Ask UI）** | `kind == "ask"`（由 `abench ask` 或 MCP `agent_bench.ask` 发起） | 干净的提问确认卡：支持单选/多选选项（可标 `(recommended)`）、补充说明 Markdown、自由文本输入，提交后立即唤醒等待中的 Agent |

---

## 二、单一中心服务端 + 多机无状态 CLI（WebUI + CLI + MCP）

```text
多台工作机（无需常驻进程，按需采集上传）              中心控制面（单机或自托管）
  Shell / Skill ─▶ abench CLI ── HTTP + Blob 上传 ──▶ ┌──────────────────────┐
  Claude/Codex  ─▶ MCP / CLI  ── /mcp + Bearer   ───▶ │     abench serve     │
                                                      │  SQLite (WAL+FTS5)   │
浏览器 / DSH 插件 / 未来桌面端 ◀── HTTP + SSE ────────┤  BlobStore(Local/S3) │
                                                      └──────────┬───────────┘
                                                                 │ 可选 S3 兼容协议
                                                                 ▼
                                                      RustFS / 阿里云 OSS / R2
```

- **单中心服务端 + 多机无状态 CLI**：无需像扫描型工具那样在每台机器跑守护进程；其他工作机仅安装 `abench` CLI，按需在客户端采集本地文件/目录与当前 Agent 会话上下文、附带本机 `host` 标签后推送到中心服务端，拿到回执即退出；单机使用时 GUI 亦可自启或复用本机 `abench serve`。
- **数据库（抽象 `Repository` 接口，V1.0 内置纯 Go SQLite）**：
  - 使用零 CGO 的 `modernc.org/sqlite`，开启 WAL 模式与 `busy_timeout`，原生支持多机多 Agent 并发写入与 **FTS5 全文检索**（`items` + `items_fts`），单文件 `<data-dir>/agent-bench.db` 易于备份与迁移；
  - 通过 `core.Repository` 接口隔离存储实现，保留后续无缝扩展 PostgreSQL 的扩展点。
- **默认上传模式 + 资产存储（Local / S3 兼容 / 可选本地引用）**：
  - **服务端本地目录（默认）**：未配置对象存储时，CLI 默认将待审图片、Markdown 或静态 HTML 目录上传至 `POST /api/blobs`（按 SHA-256 去重），落盘于 `<data-dir>/blobs/`，离开工作机仍可完整回看历史；
  - **S3 兼容对象存储（支持 RustFS / 阿里云 OSS / MinIO / R2）**：服务端配置 S3 参数（支持 path-style 与 virtual-host）后，上传自动写入对象存储并经 `/api/blobs/{blobId}` 受控提供访问，保护私有桶凭据不外泄；
  - **大文件保护与可选引用模式**：单文件默认上限 `20MB`、目录归档默认上限 `50MB`，超限时拦截提示（支持 `--force-upload` 强传，或 `--local-ref` 退回受控本地路径引用模式）；`http(s)://` 链接始终保持 URL 引用。
- **默认地址与配置**：
  - 默认监听：`127.0.0.1:4173`（跨 Tailscale 或自托管监听传入 `--listen 0.0.0.0:4173` 或写入配置）；
  - 数据目录：`${XDG_DATA_HOME:-~/.local/share}/agent-bench/`（Windows：`%LOCALAPPDATA%\agent-bench\`），主库 `agent-bench.db`，本地上传目录 `blobs/`，配置 `${XDG_CONFIG_HOME:-~/.config}/agent-bench/config.json`；
  - 零 CGO，纯 Go 编译为单二进制并 `go:embed web/dist`。

---

## 三、极简 CLI 与替代 Ask UI 的提示词约定

### 1. CLI 子命令总览

```bash
# 启动控制面（HTTP REST + SSE + WebUI + /mcp）
abench serve [--listen 127.0.0.1:4173] [--ntfy-url https://ntfy.example/topic] [--token ...]

# 1) 极简提问（替代任意 Harness 内置 Ask UI，默认阻塞等待并向 stdout 输出纯 JSON 回执）
abench ask "跨 Tailscale 访问用哪种鉴权？" \
  -o "cookie:首次链接自动种 Cookie（推荐）" \
  -o "token:手动粘贴 Token" \
  --allow-text \
  [--multi] [--project agent-bench] [--require-human] [--timeout 0]

# 2) 单产物展示或双项/多项对比（默认客户端上传至服务端或预签名直传 RustFS/OSS）
abench push --title "Melo 首页 4 套方案" --manifest review-manifest.json --wait
abench push --title "结算页修复前后" --before /tmp/before.png --after /tmp/after.png --wait
abench push --title "新页面预览" --url http://127.0.0.1:5173/preview --wait
abench push --title "排查报告" --markdown ./report.md --wait
# 超大素材（如 3D 模型 .glb / 录屏）免上传临时托管（支持 HTTP Range，审完即退）
abench push --title "角色模型预览" --file ./hero.glb --serve-assets

# 3) 免输 ID 批量等待与延迟收集、外部/主 Agent 代答
abench list [--status pending|done|all] [--mine] [--batch <name>] [--project <name>] [--q <keyword>] [--json]
abench wait [item-id ...] [--batch <name>] [--timeout 0]   # 省略 ID 自动等待本会话全部 pending
abench collect [--batch <name>] [--all] [--peek]           # 免 ID 批量拉取未消费回执
abench feedback <item-id>
abench reply <item-id> --decision approved|changes_requested|answered [--winner <cand-id>] [-m "说明"] [--by agent:lead]

# 4) 切换决策路由模式与存储一键探活
abench mode [manual | auto | supervisor] [--auto-reply "继续，按计划全自主开发"] [--auto-pick-recommended]
abench storage check [--config PATH] [--json]

# 5) 极薄 stdio MCP 桥接（供只支持 stdio MCP 的宿主转发到 abench serve）
abench mcp [--server http://127.0.0.1:4173]
```

### 2. 让任意 Agent 用 `abench` 替代内置 Ask UI 的极简提示词模板

只需放入全局或项目 `AGENTS.md` / `CLAUDE.md`：

```markdown
需要向用户提问拍板、展示单份页面/截图/报告，或对比多个 UI 方案时，优先使用 `abench`（或 MCP `agent_bench`）而非终端内置 Ask UI：
- 提问决策：`abench ask "<问题>" -o "<key>:<选项>" --allow-text`（不阻塞可加 `--no-wait`）
- 单产物展示：`abench push --title "<标题>" --url <URL> --wait`（或 `--file <路径>`；超大素材用 `--serve-assets`）
- 多方案对比：`abench push --title "<标题>" --manifest <manifest.json> --wait`
- 批量免输 ID 回收：连续非阻塞推送后，用 `abench wait` 等本会话全部答完，或事后用 `abench collect` 一次拉取所有未读回执
收到返回的 JSON 回执后按其中的 `decision`、`selected_options`、`winner`、`comment` 继续执行。
```

---

## 四、三态决策路由（人工 / 全自动 / 主 Agent 调度）

服务端内置轻量 `Responder` 策略层，支持在 WebUI 顶栏或 CLI 一键切换（支持全局默认 + 按 `project` 覆盖）：

1. **`manual`（默认人工模式）**：
   - 新条目状态为 `pending`，通过 SSE 推给已打开的浏览器 / DSH 嵌入面板；如配置了 `ntfy`，可选发送一条带直达链接的门铃通知；
   - 阻塞中的 `abench ask` / `abench push --wait` / MCP 工具调用在用户提交后立即收到结构化 JSON 回执。
2. **`auto`（全自动规则模式）**：
   - 适合夜间无人值守或明确授权全自主推进的阶段；
   - 命中规则时服务端即时生成回执（`answered_by: "auto-rule"`），例如：
     - `ask` 类：若存在标记为 `recommended: true` 的选项则自动选中，否则回复预设指令（如「继续，按已确认方案全自主推进」）；
     - 展示/对比类：自动放行并记入已处理列表；
   - **安全逃生舱**：调用方显式传 `--require-human`（如破坏性操作、对外发布、凭据变更）时，即使处于 `auto` 模式也强制停留 `pending` 等待真人确认；所有自动回复均在时间线清晰标出，随时可一键切回人工接管。
3. **`supervisor`（主 Agent 调度托管模式，V1.0 预留协议字段与代答接口）**：
   - 子 Agent 推送条目保持 `pending`；主 Agent 可通过 SSE 事件流或 MCP `list_pending` 监听新条目，读完上下文后调用 `abench reply <id> --by agent:supervisor` 直接代答放行，或标记 `escalated: true` 升级转交真人处理。

### 多 Agent 并发队列调度与优先级（`QueueConfig`）

面向多 Agent 同时推入待审/提问消息的场景，队列行为可在 `config.json`、WebUI 顶栏/设置或 `abench mode` 中实时配置：

1. **四级简洁优先级**：`urgent`（紧急）> `high`（高）> `normal`（默认）> `low`（低）；CLI/MCP 支持 `--priority` 显式指定。
2. **默认优先级推导（显式优先）**：显式 `--priority` > `project_priorities[project]`（按项目设默认权重）> `boost_ask`（默认开启：`ask` 提问卡因通常阻塞 Agent 决策自动给 `high`）> `normal`。
3. **排序策略（`queue.order`）**：
   - `priority_fifo`（默认）：先按优先级降序（开启 `boost_escalated` 时主 Agent 升级转人工的条目自动置顶），同优先级按**先到先得（FIFO）**解锁等得最久的 Agent；
   - `priority_lifo` / `fifo` / `lifo`：可随时切换。
4. **连审自动推进（`queue.auto_advance`，默认 `true`）**：
   - 提交当前条目的反馈后，WebUI 自动平滑切到队列中的下一条 `pending` 条目，全部清零时展示清爽的「待办已清零」态；
   - 新消息到达时，若用户正在审阅/编写批注，**不粗暴抢焦点**，仅静默入队并显示轻提示（点击即可跳转）；若当前为空闲或正在看历史已完成条目，则自动聚焦新条目。

---

## 五、最小数据契约与安全红线

### 1. Item JSON Schema（写入 `items.jsonl`）

```json
{
  "id": "ab-20261219-001",
  "kind": "visual | prototype | markdown | ask",
  "title": "Melo 播放器首页 4 套方案海选",
  "summary": "可选说明或问题背景（支持 Markdown）",
  "project": "apps/melo",
  "source": "claude-code | codex | cli | mcp",
  "status": "pending | approved | changes_requested | answered | dismissed",
  "require_human": false,
  "escalated": false,
  "candidates": [
    {
      "id": "opt-1",
      "label": "方案 1 · 极简画廊",
      "ref_type": "path | url | inline",
      "ref": "/tmp/shots/01.png",
      "asset_id": "a1",
      "note": "可选说明"
    }
  ],
  "ask": {
    "options": [
      { "key": "cookie", "label": "首次链接自动种 Cookie", "desc": "...", "recommended": true }
    ],
    "multi_select": false,
    "allow_free_text": true
  },
  "feedback": {
    "decision": "approved | changes_requested | answered | dismissed",
    "answered_by": "human | auto-rule | agent:<name>",
    "winner": "opt-1",
    "selected_options": ["cookie"],
    "starred": ["opt-1"],
    "eliminated": ["opt-2"],
    "comment": "就用方案 1，底部留白再收敛 8px",
    "decided_at": "2026-12-19T12:40:00Z"
  },
  "created_at": "2026-12-19T12:35:00Z"
}
```

### 2. 安全红线（V1.0 必测）

- **默认零拷贝只记引用**：本地文件代理 `GET /api/assets/{itemId}/{assetId}` 严格只服务已登记在合法 `Item` 中的 `asset_id`；校验 `filepath.Clean`、拒绝 `..` 与符号链接逃逸，对 HTML 目录资产只允许访问该登记根目录内子文件；
- **跨 Tailscale 最小鉴权**：
  - 仅绑定 loopback（`127.0.0.1` / `::1` / `localhost`）时默认免鉴权；
  - 绑定非 loopback（如 `0.0.0.0` 或 Tailscale IP）时自动启用持久化随机 Token；
  - 浏览器首次打开带 `?token=...` 的链接时校验通过并种下 `HttpOnly + SameSite=Lax` Cookie，随即 `302` 跳转剥离 URL 中的 `token` 参数；CLI 与 `/mcp` 请求通过 `Authorization: Bearer <token>` 认证；
- **URL 引用安全**：仅允许 `http://` / `https://` 协议，拒绝 `javascript:` / `file:` 等危险 scheme。

---

## 六、HTTP API 与 MCP 工具清单

### HTTP REST & SSE
- `GET /api/health` — 健康状态、当前版本与生效模式
- `GET /api/items` / `POST /api/items` / `GET /api/items/{id}`
- `POST /api/items/{id}/feedback` — 提交审阅结论或回答（立刻唤醒长等待者并广播 SSE）
- `GET /api/items/{id}/wait` — 长轮询/流式阻塞等待直到条目离开 `pending`
- `GET /api/events` — SSE 实时推送（`item.created`、`item.updated`、`mode.changed`）
- `GET /api/mode` / `PUT /api/mode` — 查询或切换 `manual` / `auto` / `supervisor` 路由策略
- `GET /api/assets/{itemId}/{assetId}` 及 `GET /api/assets/{itemId}/{assetId}/*filepath` — 受控只读代理本地文件或静态 HTML 目录
- `POST /mcp`（+ `GET /mcp`）— Streamable HTTP MCP 端点

### MCP 工具（与 CLI 一一对应）
- `agent_bench_ask` — 推送提问卡并等待回执
- `agent_bench_push` — 推送单产物展示或 2..N 方案对比并可选等待回执
- `agent_bench_list` — 列出待处理/历史条目（支持主 Agent 巡检）
- `agent_bench_reply` — 由外部或主 Agent 提交代答回执 / 升级转人工

---

## 七、前端技术栈与 V1.0 垂直切片顺序

### 前端选型（对齐升级后的 `project-standards` 路线 ①）
- **React 19 + Vite + TypeScript + Tailwind CSS v4 + 轻量自控源码组件（shadcn/无样式原语按需引入）**，零 antd 依赖；
- 严格遵守 `DESIGN.md` 方案 I：三态侧栏（默认 `54px` 图标轨）、默认收起队列、3 套皮肤（`sheet`/`sepia`/`darkroom`）、`?embed=1` 无外框嵌入模式与 `postMessage` 宿主主题同步。

### V1.0 实施顺序（垂直切片）
1. **Slice 1 — Go 核心存储、状态机、Responder 与单元测试**（`internal/core/`）
2. **Slice 2 — HTTP API、SSE、受控资产代理、Token/Cookie 鉴权与 `ntfy` 钩子**（`internal/server/`）
3. **Slice 3 — `/mcp` Streamable HTTP 端点与 CLI 全套子命令**（`internal/server/mcp.go` + `cmd/abench/`）
4. **Slice 4 — React 前端（方案 I 壳 + 单展示 + 5 种多对比视图 + 漫画沉浸 + Ask 卡 + `?embed=1` + 3 套皮肤 + 顶栏模式切换）与 `go:embed` 单二进制集成**
5. **Slice 5 — 全套单元与端到端闭环验收**（`go test -race ./...` + 前端单测 + 真实 `abench serve` + `abench ask` / `abench push --wait` 跨机验证）
