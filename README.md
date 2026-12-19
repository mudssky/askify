# agent-bench

面向编程 Agent 协作流程的独立本地研发工作台（CLI：`abench`）。

> 当前已完成视觉原型定稿（方案 I）与 V1.0 规格设计（见 `DESIGN.md` 与 `docs/v1-spec.md`），即将进入 V1.0 核心开发。交互式历史原型留存于 `docs/prototypes/index.html`。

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

1. **框架无关 + 插件化**：不绑死任何特定任务框架；FernFlow / Trellis 观测与未来 Skill 管理模块通过可选 Adapter 挂载。
2. **默认只记引用，不复制文件（Reference-first）**：
   - 本地截图、HTML 原型默认仅记录路径引用，由服务端按 `item_id + asset_id` 受控只读代理访问；
   - 原生支持 `http://` / `https://` URL 链接（开发服务预览、设计稿、远端图片等）。
3. **单一控制面，CLI 与 MCP 一等公民**：`abench serve` 同时提供 WebUI、HTTP+SSE API 和 `/mcp`（Streamable HTTP）端点，CLI 与 stdio MCP 桥接共用同一份内核逻辑。
4. **门铃与桌面解耦**：工作台专注待办审阅状态机（`pending` → `approved` / `changes_requested` / `answered` / `dismissed`），可选通过 `ntfy` Webhook 在新条目入队时发送带直达链接的提醒。
5. **跨机、可嵌入与轻量化**：
   - Go 单二进制 + `go:embed` React/TS 前端，零数据库依赖（本地 JSONL），原生适配 Linux 跑 Agent + Windows 浏览器跨 Tailscale 审阅；
   - 原生提供 **`?embed=1` 无外框嵌入模式**与宿主主题同步协议，可直接通过 iframe / WebView 嵌入到 DSH 插件或各类桌面宿主侧栏；
   - 支持多种主题与桌面端弹出窗风格定制（悬浮看图窗 / 紧凑通知卡 / 居中速审窗），V2 可复用 100% 前端零重写套 Wails 轻量桌面壳。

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

- **V1.0（单展示 + 多方案比选 + 替代 Ask UI + 决策路由闭环）**：`abench serve`（HTTP + SSE + `/mcp`）+ CLI（`ask` / `push` / `wait` / `reply` / `feedback` / `mode` / `mcp`）+ 跨 Tailscale 最小 Token/Cookie 鉴权 + 四大交互形态（单产物全幅展示、2..N 方案网格/漫画翻页/一滚一屏/横滚/任选卷帘 PK、提问确认卡）+ 三态决策路由（人工 / 全自动规则 / 主 Agent 托管协议预留）+ `?embed=1` 无外框嵌入模式 + 3 套皮肤（`sheet`/`sepia`/`darkroom`）+ 可选 `ntfy` 门铃。
- **V1.1（工作区观测台）**：接入 FernFlow v0.4.0（`task list`、`spec audit`、`stats --format json`、`.runtime/events-*.jsonl`）与只读 Trellis 适配器。
- **V2（桌面壳与扩展）**：Wails 轻量桌面壳（多风格弹出窗：悬浮选片窗 / 灵动胶囊 / 居中速选窗）、截图画框坐标批注、三栏对比（原型 ↔ 改前 ↔ 改后）及个人 Skill 生态观测/管理模块。

## 预览 UI 原型

直接用浏览器打开或启动临时静态服务查看：

```bash
python3 -m http.server 8765 -d docs/prototypes
# 浏览器访问 http://127.0.0.1:8765/
```

## 许可

[MIT](LICENSE)
