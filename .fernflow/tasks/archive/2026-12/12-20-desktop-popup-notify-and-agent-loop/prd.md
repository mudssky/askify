# V2.1 桌面弹窗通知、非阻塞消息与 Agent 回执协作规范

## Goal

围绕 macOS 桌面端实测暴露的四类真实协作痛点，交付 V2.1 体验闭环：
1. **抗网关超时的分段长轮询等待 + Agent 零废话协作规范**：将 `abench wait` / `ask` / `push --wait` 升级为 **25 秒分段长轮询 + 断网/502/504 自动重试**（兼容任意反代超时、支持数小时甚至无限等待，且用户一回复毫秒级返回）；同步更新 `abench guide` 与薄 Skill 规范，固化「单条卡点阻塞 / 并行挂后台等待 / 聊天留 1–2 行极简核心摘要」纪律。
2. **单向非阻塞消息（`abench notify`）**：新增独立单向通知能力（不污染审阅 `pending` 队列计数），支持桌面弹窗、音效与 WebUI 轻提示及最近历史回看。
3. **桌面端独立置顶快捷弹窗（方案 B）+ 设置与一键测试**：当主窗收进托盘或不在前台焦点时，弹出应用自绘置顶小浮窗（不受 macOS 专注/勿扰静默吞掉）；对选项 `≤ 4` 的 `ask` 支持在浮窗内直接点选快捷回复；在桌面连接设置与主界面「路由与设置」提供弹窗开关、触发时机与「发送测试弹窗」按钮。
4. **`AskView` 快捷键与桌面宽度角标补齐**：为 `AskView` 选项补齐数字键 `1..9` 快捷键与显式 `<kbd>` 角标，并确保桌面端常见窗口宽度下快捷键标注清晰可见。

## Confirmed Decisions

1. **等待机制（决策 1：方案 A + 25s 分段长轮询）**
   - 保留服务端既有 `GET /api/items/{id}/wait` 事件唤醒能力（不引入额外 WebSocket 协议复杂度）；
   - CLI 侧 `client.waitItem` 改为 **25s 分段长轮询**：每次携带 `?timeout=25s`（或剩余超时时间），收到 `408` 立即无缝续接下一段，遇到网关 `502`/`503`/`504` 或短暂断网/休眠恢复时按 `1s→2s→3s` 退避自动重连，`400`/`401`/`404` 立即报错退出；
   - 既保留用户点击回复后 **<10ms 即时返回**，又能安全穿透 60s 网关空闲超时并支持无限时长等待；
   - Agent 侧协作纪律（写入 `abench guide` 与 `~/.agents/skills/agent-bench/SKILL.md`）：单条卡点直接阻塞等待；并行干活时把 `abench wait` 挂在后台任务里等待自动唤醒；严禁对需要回答的提问使用 `--no-wait` 后直接结束回合；发 `ask`/`push` 前在聊天窗口留 **1–2 行零废话核心摘要**（问题/结论 + 已推工作台），拿到回执后一句话确认结论并直接执行。
2. **单向非阻塞消息（决策 2：已确认）**
   - 新增 CLI 子命令：`abench notify "<标题>" [-m "<正文>"] [--level info|success|warn|error] [--project NAME] [--source NAME] [--url URL]`；
   - 服务端新增 `POST /api/notices`、`GET /api/notices` 与独立 SSE 事件 `notice.created`（`core.EventNoticeCreated`），内存环形缓冲保存最近 50 条（不落盘、不污染 `pending` 审阅队列计数）；
   - 触发桌面浮窗 / 系统通知 + WebUI 顶部轻气泡提示（可自动关闭，也可查看最近通知列表）。
3. **桌面端独立置顶快捷弹窗（决策 3：方案 B，已确认）**
   - 保持「**前后端零 Wails JS 绑定**」红线：桌面壳新增独立 Wails v3 `WebviewWindow`（无边框/轻边框、`AlwaysOnTop: true`、屏幕右上角/右下角定位、不抢占当前输入焦点），页面通过回环网关加载标准前端路由 `/?popup=1&...`；
   - **触发策略**（可配置）：默认 `background`（主窗隐藏或不在前台焦点时弹出），支持切为 `always`（始终弹出）或 `off`（关闭浮窗）；与系统原生通知独立可配；
   - **快捷交互（方案 B）**：
     - `ask` 且 `options.length <= 4` 且非多选：可直接在浮窗里点击选项一步提交回执（提交成功后短暂显示「已发送」并自动收起浮窗）；
     - 复杂 `ask`（多选/超 4 项）或 `visual`/`prototype`/`markdown`：显示标题、项目与摘要 + 「打开主窗审阅」与「稍后/忽略」按钮；
     - `notify` 单向通知：按 `level` 着色展示标题与正文 + 可选跳转链接 + 自动倒计时收起（默认 6 秒，鼠标悬停暂停）；
   - **设置与一键测试入口**：
     - 桌面网关新增 `/_desktop/api/prefs`（支持保存 `popup_mode` / `popup_position` / `notify_enabled` / `close_to_tray`）与 `/_desktop/api/test-popup`（立即触发一条本地测试弹窗，无需走终端）；
     - 桌面设置页 `/_desktop/setup` 提供完整控制项与「发送测试弹窗」按钮；
     - 主前端「路由与设置」页通过无侵入探测 `/_desktop/api/status`（仅在桌面回环网关返回 200 时显示，纯浏览器打开时自动隐藏，零 Wails JS 绑定）直接内嵌「桌面弹窗与托盘」卡片与「发送测试弹窗」按钮，省去必须从托盘菜单进设置页的绕路。
4. **键盘快捷键标注（决策 4：已确认）**
   - `web/src/components/AskView.tsx`：为每个选项补齐数字键 `1`..`9` 快捷键监听（输入焦点在输入框/文本框时不劫持）与显式 `<kbd>` 角标；
   - 调整 `CompareStage.tsx` 与 `AskView.tsx` 快捷键角标断点，确保桌面端常规窗口宽度（`md:` / `>= 768px`）下清晰可见。

## Scope

### 1. 服务端与核心层（`internal/core/`、`internal/server/`）
- `internal/core/types.go`：
  - 新增 `NoticeLevel`（`info|success|warn|error`）、`Notice` 结构体、`EventNoticeCreated = "notice.created"`，在 `Event` 中新增 `Notice *Notice` 字段；
  - `DesktopConfig` 扩展 `PopupMode`（`background|always|off`，默认 `background`）与 `PopupPosition`（`top-right|bottom-right`，默认 `top-right`）及对应 `Effective*` 方法与 `mergeConfigFile` 支持。
- `internal/core/store.go`：维护线程安全的内存环形缓冲（默认 50 条）`CreateNotice` / `ListNotices`，创建时通过 `Bus` 广播 `EventNoticeCreated`（不写入待审 `items` 表，不影响 `pending_count`）。
- `internal/server/server.go`：
  - 注册 `POST /api/notices` 与 `GET /api/notices`（受同一最小 Token 鉴权保护）；
  - 可选：若启用了 `ntfy` 门铃且 `level == warn || error`，可复用异步投递（默认 `info`/`success` 仅站内与桌面端，避免打扰）。

### 2. CLI 与 Agent 协作规范（`cmd/abench/`、`~/.agents/skills/agent-bench/SKILL.md`）
- `cmd/abench/client.go`：
  - 重构 `waitItem` 为 **25s 分段长轮询 + 瞬态故障退避重连**（可配置内部 slice 时长以便单元测试毫秒级验证，不写慢测试）；
  - 新增 `createNotice`。
- `cmd/abench/main.go` & `cmd/abench/guide.go`：
  - 新增 `abench notify "<标题>" [-m "<正文>"] [--level info|success|warn|error] [--project NAME] [--url URL]`；
  - 更新 `abench guide`（新增 `notify` 说明、强化「单条阻塞 / 并行后台 `abench wait` / 禁止 `--no-wait` 遗弃提问 / 聊天留 1–2 行零废话摘要」规则）。
- 同步精简更新本机 `~/.agents/skills/agent-bench/SKILL.md`（保持极薄，同步到 macOS 桌面端（若需要））。

### 3. 桌面运行时与 Wails v3 独立置顶弹窗（`internal/desktop/`、`desktop/`）
- `internal/desktop/watcher.go`：订阅 `notice.created` 事件，新增 `PopupEvent`（统一承载 `item` 与 `notice` 两种弹窗负载）与 `OnPopup` 回调。
- `internal/desktop/runtime.go` & `gateway.go` & `setup_page.go`：
  - 扩展 `Snapshot`、`UpdatePrefs`（含 `popup_mode` / `popup_position`）；
  - 网关新增 `GET /_desktop/api/status`（仅本机回环安全暴露非敏感桌面状态，不泄漏 token）、`POST /_desktop/api/prefs`、`POST /_desktop/api/test-popup`、`POST /_desktop/api/open-main`（弹窗点「打开主窗」时通知原生层聚焦并跳转主窗，零 Wails JS 绑定！）与 `POST /_desktop/api/dismiss-popup`（收起浮窗）；
  - 更新 `/_desktop/setup` 页面增加弹窗模式/位置选择器与「发送测试弹窗」按钮。
- `desktop/popup.go`（NEW）& `desktop/main.go`：
  - 封装 Wails v3 `popupController`：懒创建/复用无边框 `AlwaysOnTop` 置顶小浮窗（如 `380x260` 紧凑尺寸，自动按主屏幕工作区计算右上角/右下角坐标）；
  - 判断触发条件：`popup_mode == "always"`，或 `popup_mode == "background"` 且主窗未显示或未聚焦（`!mainWin.IsVisible() || !mainWin.IsFocused()`）；
  - 窗口关闭/忽略时 `Hide()` 而不销毁，实现秒级弹出与零闪烁；测试弹窗无论主窗是否在前台都强制弹出以便直观预览。

### 4. Web 前端（`web/src/`，保持 100% 零 Wails JS 绑定）
- `web/src/lib/types.ts` & `web/src/lib/api.ts`：
  - 新增 `Notice`、`DesktopStatus` 类型，注册 `EventSource` 对 `notice.created` 的监听；
  - 新增 `fetchDesktopStatus()`、`updateDesktopPrefs()`、`triggerDesktopTestPopup()`、`openDesktopMainWindow(itemId?)`、`dismissDesktopPopup()`（全部标准 HTTP `fetch("/_desktop/api/...")`，纯浏览器访问返回 404 时静默降级为非桌面模式）。
- `web/src/components/PopupView.tsx`（NEW）& `web/src/App.tsx`：
  - 识别 `?popup=1` 路由渲染紧凑精致的置顶弹窗卡片：
    - `ask`（`≤ 4` 单选选项）：一键点选直接调 `submitFeedback` 提交并反馈「已提交」后自动调用 `dismissDesktopPopup()`；
    - 复杂条目：标题 + 项目 + 摘要 + 「打开主窗审阅」（调 `openDesktopMainWindow(id)`）+ 「稍后」；
    - `notify` / 测试弹窗：按 `level` 渲染状态图标与内容 + 自动倒计时进度条 + 关闭按钮。
  - 主界面收到 `notice.created` 时弹出轻量顶部 Toast 提醒 + 播放轻提示音（不影响待审计数）。
- `web/src/components/SettingsView.tsx`：当探测到处于桌面壳内（`desktopStatus !== null`）时，展示「桌面弹窗与托盘」卡片（弹窗模式、弹出位置、系统原生通知开关、关窗驻留托盘开关、**「发送测试弹窗」按钮**）。
- `web/src/components/AskView.tsx` & `web/src/components/CompareStage.tsx`：
  - `AskView` 选项补齐数字键 `1..9` 快捷键与 `<kbd>` 角标（输入态自动跳过）；
  - 放宽 `CompareStage` `<kbd>` 显示断点至 `md:inline`，确保桌面端常见宽度可见。

## Non-Goals (Out of Scope)

- 不引入 WebSocket 双通道（分段长轮询 + 现有 SSE 已完美覆盖所有代理场景且维护成本最低）。
- 不在 `web/` 中引入任何 Wails JS SDK 绑定（桌面弹窗交互全部走回环 HTTP `/_desktop/api/*`）。
- 暂不包含截图画框坐标批注、三栏对比与夸夸师 TTS（留待后续独立任务）。

## Verification & Acceptance Criteria

- **Go 单元测试（`go test -count=1 -race ./...`）**：
  - [x] 分段长轮询单测：`waitItem` 在服务端连续返回 `408` 和瞬态 `502`/`504` 后无缝续接，并在最终 `200` 到达时立即返回正确回执；遇到 `404`/`401` 立即失败不重试；
  - [x] `POST /api/notices` 与 `GET /api/notices` 广播 `notice.created` SSE 且不增加 `pending_count`，环形缓冲按上限淘汰旧记录；
  - [x] `abench notify` CLI 端到端单测通过；
  - [x] `internal/desktop` 单测覆盖 `popup_mode` / `popup_position` 持久化、`/_desktop/api/status`（不泄漏 token）、`/_desktop/api/prefs`、`/_desktop/api/test-popup` 及 `notice.created` 触发 `OnPopup`。
- **前端测试与构建（`cd web && pnpm test && pnpm build`）**：
  - [x] 新增前端逻辑单测覆盖 `AskCard` 快捷键映射与弹窗模式辅助逻辑，构建通过且零 `wails` 依赖泄漏。
- **跨平台构建与实机验收**：
  - [x] `make build` 与 `make desktop-win` 编译通过（含 `dist/agent-bench-desktop-windows-amd64.exe`、`dist/abench-windows-amd64.exe` 与 `GOOS=windows go vet ./...` 零告警）；
  - [x] 在 Windows 实机运行新版桌面客户端完成验证并收口：
    - [x] 在主界面「路由与设置」/ 托盘「工具与维护」点击测试提问与测试通知弹窗均按九宫格配置位置正常弹出，支持顶栏原生拖拽、2.2s 结果确认与随时关闭；
    - [x] 收起主窗或后台状态下的 Ask 快捷回复与单向通知弹窗均工作正常，且已补齐零 React 独立弹窗入口与一键自更新；
    - [x] 发送 `abench notify` 弹出轻提示浮窗且不增加待审队列数字；
    - [x] `AskCard` 选项清晰展示 `1..N` 快捷键角标并支持键盘直接选择。

## Delivery & Verification Record

- **代码提交（`agents/agent-bench` `main` 本地已提交，未 push）**：
  - `d585bc9` `feat(core,server): 新增单向通知缓冲、/api/notices 接口与桌面弹窗配置字段`
  - `4522efb` `feat(cli,skill): 升级 25s 分段长轮询等待、新增 abench notify 并更新精简协作规范`
  - `d677fdb` `feat(desktop): 新增置顶自绘弹窗控制器、/_desktop/api 接口与测试弹窗入口`
  - `23327bd` `feat(web): 新增桌面置顶快捷回复浮窗、设置页桌面配置卡与 Ask 数字快捷键角标`
  - `7ea004b` `feat(desktop,server,cache): 补齐桌面自更新、九宫格拖拽弹窗、精简托盘与三层缓存`
  - `255e945` `feat(web): 拆出零 React 独立弹窗入口、主 SPA 按需懒加载与桌面设置联动`
- **自动化验证结果**：
  - `cd web && pnpm test && pnpm build`：2 个测试文件、14 个用例全部通过；`tsc --noEmit && vite build` 成功。
  - `go test -count=1 -race -timeout 90s ./...`：全量 8 个 Go package 通过。
  - `make build`、`make desktop-win`、`GOOS=windows GOARCH=amd64 go build ./cmd/abench`、`(cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...)`：全部成功。
  - 架构与卫生检查：根 `go.mod` 与 `web/src/` 均零 `wails` 引用；开源卫生扫描无私有主机名/内网 IP/Token 泄漏。
- **环境部署与产成品**：
  - 本机 CLI：已安装新版 Linux 二进制至 `~/.local/bin/abench`，并同步薄 Skill 至 `~/.agents/skills/agent-bench/SKILL.md`。
  - 自托管服务端容器：已构建镜像并完成重建上线；`GET /api/health` 返回 `ok: true`、`ui_hash: "a699d9231584"`；线上 `abench notify` 冒烟成功返回 `nt-20261220-001` 且 `pending_count` 保持 `0`。
  - Windows 预编译产物（位于服务端构建产物目录 `dist/`，gitignored）：
    - `agents/agent-bench/dist/agent-bench-desktop-windows-amd64.exe`（21 MB）
    - `agents/agent-bench/dist/abench-windows-amd64.exe`（16 MB）
- **规范回检**：
  - 规范：无需更新 — `task.py spec match --git-diff` 返回 `matched: []`，本次改动属于 `agents/agent-bench` 独立子仓内的 V2.1 桌面弹窗、单向通知与分段长轮询增强，无跨仓规范新增或旧规范失效。
- **当前状态**：保持 `in_progress`，待 Windows 实机 GUI 验收四项全部确认后再执行最终收口与归档。

