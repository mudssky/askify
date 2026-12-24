# 纯 CLI + Skill 场景的链接触达与可控浏览器打开策略（讨论稿）

## 1. 背景与痛点

当前 Askify 已经为安装桌面客户端（Askify Desktop）的用户提供了较为顺滑的托盘常驻、智能弹窗路由与免打扰体验。但对于**只安装 `askify` CLI + `askify` Skill、不装桌面端**的轻量用户，目前存在一个明显的交互断点：

1. **阻塞调用导致链接不可见**：
   - `askify ask` 默认阻塞等待（`--wait`）；创建完审阅项后只在 `stderr` 输出一行 `waiting for answer on <id> (<url>)`。
   - 当编程 Agent（如 Claude Code / Codex / Cursor 等）通过工具调用同步执行 `askify ask` 时，`stderr` 往往被折叠在运行中的工具面板里，用户主对话窗口里看不到可点击链接；如果用户没有提前把 Askify Web 固定在浏览器标签页中，就不知道去哪点。
   - 另外，`askify ask --no-wait` 与 `askify push --no-wait` 输出的 `stdout` JSON 为原始 `core.Item` 对象，目前**不包含**可直接拼接好的 `review_url` 字段（仅开启 `--share` 时才附带外部分享链接）。
2. **反面教材：强制自动弹浏览器非常难用**：
   - 类似 Serena 等 MCP 工具/插件在启动或触发时**默认强行弹出浏览器标签页**，实际体验极差：
     - **抢夺输入焦点**：用户正在 IDE / 终端里打字或思考，浏览器突然弹到前台打断心流；
     - **标签页轰炸**：多 Agent 并行工作或连续提问时，会瞬间弹出多个重复的 Web 标签页；
     - **远程/无头环境失效**：在 SSH 远程开发机、DevContainer、WSL、tmux 或 headless 环境下，自动调用 `xdg-open` / `open` 要么失败报错，要么打在错误机器上；
     - **重复打扰**：用户如果已经在副屏或固定标签页开着 Askify Web（已有 SSE 实时刷新、页面提示音和浏览器通知），再弹出新标签页纯属多余。

因此，我们需要为「纯 CLI + Skill 用户」设计一套**克制、可控、零惊吓、且在本地与远程环境都能优雅工作**的链接触达与可选打开策略。

---

## 2. 现状基线（代码核查）

- `cmd/askify/main.go`：
  - `runAsk`：阻塞模式下在 `stderr` 打印 `waiting for answer on <id> (<url>)`；`--no-wait` 仅向 `stdout` 输出 `core.Item` JSON（无 `review_url` 字段）。
  - `runPush`：`--no-wait` 在 `stderr` 打印 `pushed <id> -> <url>` 并向 `stdout` 输出 `core.Item` JSON；`--wait` 在 `stderr` 打印 `waiting for review on <id> (<url>)`。
  - `ask` / `push` / `serve` 均尚未提供 `--open` / `--no-open` 开关或配置项。
- `cmd/askify/client.go`：已有 `itemPreviewURL(id)` 生成完整审阅直达链接（形如 `<server>/?item=<id>`）。
- `skills/askify/SKILL.md`：要求 Agent 在发往工作台前先在聊天窗口留 1–2 行极简摘要，但目前**没有约定是否需要把审阅直达链接直接贴在对话里**，也没有区分「有桌面端」与「纯 CLI + Web」用户。
- `internal/server/notification_dispatcher.go`：服务端已具备 `smart_single` 策略所需的**在线客户端活跃感知能力**，可判断当前是否有活跃 Web / Desktop SSE 连接。

---

## 3. 备选方案与权衡分析

本问题建议拆成**两个正交层级**讨论：**（A）链接怎么给到用户**、**（B）浏览器要不要自动弹、怎么控制**。

### 3.1 层级 A：链接触达方式（给用户一个明确、好点的入口）

| 方案 | 具体做法 | 优点 | 缺点 / 代价 |
| --- | --- | --- | --- |
| **A1. 链接优先流（推荐基线）**：`--no-wait` 输出 `review_url` + Skill 约定贴链接 + 后台 `wait` | 1. CLI 在 `ask --no-wait` / `push --no-wait` 的 JSON 中补充 `review_url` 字段；<br>2. Skill 指引 Agent：在纯 CLI/Web 场景下优先 `askify ask --no-wait` 拿到 `review_url`，立刻在聊天窗口发 1–2 行摘要 + 可点击链接，然后后台挂 `askify wait <id>` 等待回执（或并行继续其他独立任务）。 | - **零弹窗惊吓**，完全由用户决定何时点击；<br>- 天然兼容 SSH / 远程开发机 / IDE 内嵌聊天窗口；<br>- 聊天记录本身留下可追溯的直达链接。 | - 相比单条阻塞 `askify ask`，Agent 需多做一次工具调用（`ask --no-wait` → 发链接 → `wait`）；若宿主 Agent 不支持后台任务唤醒，则需要在「先发消息再阻塞」的回合切分上做适配。 |
| **A2. 固定工作台入口 + 终端 OSC 8 超链接** | Agent 仍可直接阻塞调 `askify ask`；在调用前的 1–2 行摘要里附带固定工作台入口（或由 CLI 在 TTY `stderr` 输出 OSC 8 可点击直达链接）。用户习惯在浏览器 Pin 一个 Askify 标签页，靠页面内 SSE 实时弹新卡片。 | - 保持 Agent 单次工具调用，最省上下文与轮次；<br>- 不会产生多个浏览器标签页。 | - 如果用户没提前 Pin 标签页、且 Agent 工具 UI 折叠了 `stderr`，新用户首次上手仍可能不知道去哪里点。 |
| **A3. 混合策略（推荐组合）** | - CLI 始终在 JSON 输出补充 `review_url`，并在 TTY `stderr` 输出 OSC 8 链接；<br>- Skill 保持极薄：提示 Agent 若使用 `--no-wait` 或面向未装桌面端用户，直接把 `review_url` 放进回复消息；若已常驻桌面端/固定标签页，继续默认阻塞 `askify ask` 不增额外轮次。 | - 兼顾老用户低上下文开销与纯 CLI 新用户的开箱可见性。 | - 需要给 Agent 一个清晰、不啰嗦的判断规则（避免增加 Skill 负担）。 |

### 3.2 层级 B：浏览器自动打开与控制策略

**核心原则：默认绝对不强制弹浏览器（拒绝 Serena 式体验）**，把控制权明确交给用户，并做好防打扰护栏。

建议引入统一的策略枚举 `browser_open`（配置项 + 环境变量 + CLI 旗标三级覆盖：`CLI flag > ENV > profile/global config > default`）：

| 策略值 | 行为说明 | 适用人群 |
| --- | --- | --- |
| **`never`（建议默认）** | 永不自动拉起浏览器；只输出链接（JSON `review_url` + stderr/OSC 8）由用户或 Agent 呈现。 | 绝大多数开发者（尤其多 Agent 并行、SSH 远程开发、已 Pin Web 标签页或已用桌面端用户）。 |
| **`when_no_client`（智能兜底）** | 创建审阅项前/后检查服务端当前活跃 Web/Desktop SSE 客户端数：<br>- 若已有活跃客户端（`active_clients > 0`）：**绝对不弹**，直接走已有页面 SSE + 提示音/浏览器通知；<br>- 若为 0 且处于本机图形会话且不在冷却期内（如 60s 冷却）：才自动打开一次浏览器。 | 只用纯 CLI + 浏览器、偶尔忘了开 Askify 标签页、希望“没开时帮我拉起来一次，开了就别再弹”的本机用户。 |
| **`always`（仅显式开启）** | 每次 `ask` / `push`（或加 `--open`）都尝试打开该审阅项直达 URL。 | 极少数单线程交互且明确偏好自动拉起的用户（仅作显式 opt-in，绝不作为默认值）。 |

#### 必选安全护栏（即使开启 `when_no_client` / `--open`）

1. **远程 / 无头环境自动静默降级**：检测到 `SSH_CONNECTION` / `SSH_TTY` / `CI=true` / 容器环境，或 Linux 无 `DISPLAY` & `WAYLAND_DISPLAY` 时，**自动跳过打开浏览器**（不报错、不污染输出），静默回退到输出链接。
2. **防多标签页轰炸（冷却与单实例节流）**：同一实例在冷却窗口（例如 30s–60s）内只允许自动拉起一次浏览器，避免并行 Agent 瞬间弹出 5 个标签页。
3. **单次显式覆写**：提供 `--open` / `--no-open` CLI 参数，方便单次命令临时覆写默认策略。

### 3.3 层级 C：比「弹浏览器」更轻量的低打扰提醒替代

如果用户的核心诉求其实是「**我知道 Agent 在等我，然后我自己决定什么时候切过去点**」，以下方式往往比强弹浏览器舒服得多：

1. **终端原生提醒（零焦点抢夺）**：
   - 可选输出终端铃声 `\a` 或现代终端通知序列（OSC 9 / OSC 777，支持 Ghostty / iTerm2 / WezTerm / Kitty / Windows Terminal 等），只在状态栏/Dock 轻微提示而不抢焦点。
2. **浏览器固定标签页 + Web 通知 / 提示音**：
   - 用户只需在浏览器 Pin 一个 Askify 标签页，新审阅项通过 SSE 实时抵达，配合标题闪烁 / 未读角标 / 提示音即可，完全零弹窗。
3. **服务端通知中枢（已有能力）**：
   - 当不在电脑前或未开页面时，走服务端已有 `smart_single` 路由推送至 ntfy / Webhook / 飞书 / 钉钉 / Bark 等渠道，点击通知直达 `review_url`。
4. **本地系统通知 + “打开”按钮（远期可选）**：
   - 不直接拉起浏览器，而是发一条带点击跳转动作的 OS 原生通知，用户点通知才开浏览器（仅本机图形环境有效，优先级低于上述方案）。

---

## 4. 建议推进路线（待确认）

如果按「最小改动、最高体感收益、零打扰」原则，建议分两阶段评估：

- **Phase 1（低侵入高收益）**：
  1. CLI：`askify ask` / `askify push` 的 JSON 输出统一补齐 `review_url`（保持向后兼容），TTY `stderr` 支持 OSC 8 可点击链接；新增显式 `--open` / `--no-open` 与 `browser_open` 配置（默认 `never`），含 SSH/无头环境自动静默。
  2. Skill（`skills/askify/SKILL.md`）与 `askify guide ask`：明确纯 CLI/Web 场景下的「发链接优先」规范（贴出直达链接让用户自己点，不强制弹浏览器）。
- **Phase 2（按需演进）**：
  1. 服务端在创建 Item 响应或轻探针中返回 `active_ui_clients` 计数，支撑 `browser_open: "when_no_client"` 智能兜底 + 本地冷却节流。
  2. 按需增加可选的终端通知（OSC 9 / `\a`）配置项。

---

## 5. 待拍板的开放问题

请先确认以下 4 个产品决策，拍板后再拆解具体实现与验收用例：

1. **默认打开策略**：是否确定把 `browser_open` 默认值锁定为 **`never`**（纯链接优先，绝不默认弹窗），把 `when_no_client` / `--open` 作为纯可选能力？还是希望本机无客户端时默认 `when_no_client`？
2. **Skill 对 Agent 的行为约定**：对于纯 CLI + Skill 用户，更偏好：
   - **路线 1**：Agent 先 `askify ask --no-wait` 拿到 `review_url` → 在对话里贴出具体审阅链接 → 后台挂 `askify wait`；
   - **路线 2**：Agent 保持单次阻塞 `askify ask`，只由用户提前 Pin 浏览器标签页，或仅在需要并行/明确要贴链接时才用 `--no-wait`？
3. **是否值得做 `when_no_client` 智能检测**：你觉得「判断服务端当前有没有活跃 Web/Desktop 页面，仅在 0 在线且本机图形会话时才弹一次」这个能力有价值，还是干脆彻底不做自动弹浏览器、只保留显式 `--open` + 贴链接？
4. **轻量提醒偏好**：是否需要顺带支持终端通知（OSC 9 / `\a`），还是依靠聊天链接 + Web 固定标签页 / 已有服务端通知中枢就足够了？

---

## 6. 已落地实现摘要（2026-12-24）

已按「默认 `never` 零惊吓 + `review_url` 链接优先 + 可选 `when_no_client` 智能在线感知与冷却护栏」完成全部核心落地（保留 `in_progress` 待真机验收与发版）：

- **配置与数据契约（`internal/core`）**：
  - `core.Item` 新增 `review_url`（`omitempty`），透传直达审阅链接；
  - `core.Config` 新增 `browser_open`（`never` 默认 / `when_no_client` / `always`），支持全局 `config.json` < 项目 `.askify.json` < `ASKIFY_BROWSER_OPEN`（含别名 `ASKIFY_OPEN_BROWSER`）分层覆盖。
- **服务端实时 UI 在线感知（`internal/server`）**：
  - 在 `/api/events` 对非 `edge` 的 UI SSE 连接按 `ownerScope` 实时计数；
  - `POST /api/items` 自动返回 `X-Askify-Active-Clients` 响应头并填充 `review_url`（MCP `askify_ask` / `askify_push` 同步填充）；`/api/health` 暴露 `active_ui_clients`。
- **CLI 链接触达、安全护栏与可控打开（`cmd/askify`）**：
  - 新增 `cmd/askify/browser.go`：严格限制仅允许 `http`/`https` URL，自动在 `SSH_CONNECTION`/`SSH_TTY`/`CI`/Linux 无 `DISPLAY`&`WAYLAND_DISPLAY` 环境下静默降级，`when_no_client` 模式在有活跃客户端或 60s 冷却期内自动跳过；
  - `askify ask` / `askify push` 新增 `--open` / `--no-open`（互斥校验），JSON 输出稳定包含 `review_url`，交互式 TTY `stderr` 输出 OSC 8 可点击超链接（管道/非 TTY 自动回退纯文本）；
  - `askify serve` 新增显式 `--open`（默认关闭），新增 `askify open [item-id]`（含 `--print-only`）；
  - 更新 `cmd/askify/guide.go` 与内嵌 `skills/askify/SKILL.md`，明确纯 CLI/Web 场景优先贴出 `review_url`、绝不强行弹浏览器。

