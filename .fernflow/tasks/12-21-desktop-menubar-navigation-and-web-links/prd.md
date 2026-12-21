# 顶部菜单栏、通用导航历史栈与页面 Web 链接（复制/浏览器打开）

> 本任务已完成原型评审（`ab-20261221-013` / `docs/prototypes/prototype-n-topbar-and-fullscreen.html`）并落地实现，待上线与桌面端构建验收后归档。

## 1. 问题与背景

1. **顶部功能栏大面积空置**：当前 `web/src/App.tsx` 的顶部 `<header>` 仅在「审阅比选」页渲染了「队列」与来源主机徽章；切到「历史检索」「工作区观测」「路由与设置」时，左侧仅剩一个「侧栏」切换按钮，中间大段空间完全空白。
2. **桌面端缺少浏览器级导航体验**：桌面端通过 Wails WebView 加载应用，没有浏览器自带的前进/后退按钮、地址栏和一键复制 URL；从历史检索点进条目、或跨工作区/路线图/产物中心跳转后，仅靠单点「返回历史检索」难以覆盖所有回退路径。
3. **页面对应的 Web 链接无法一键复制或外开**：`agent-bench` 的待审条目、历史记录、工作区任务、路线图里程碑与即将落地的产物中心均具备稳定标识，适合在聊天、PR、Issue、手机或外部浏览器中直接打开；但桌面端加载的是本地回环网关地址（`http://127.0.0.1:<port>/...`），直接复制 `window.location.href` 无法在外部使用，必须自动映射回已配置的远端 Server URL。
4. **原生窗口顶部菜单栏空置**：`desktop/main.go` 与 `desktop/main_window.go` 目前未配置 Wails 应用菜单栏，高频操作（重载、强制重建、打开设置、检查更新、缩放、复制链接）全部隐藏在系统托盘右键菜单里，不够直观。

## 2. 建议分层方案（待讨论确认）

建议将能力清晰拆为两层，**前端应用顶栏（Web + 桌面端共用、服务端发版即生效）** 为主力，**Wails 原生菜单栏（桌面端补齐系统习惯）** 为辅助：

### A. 应用内顶部导航栏（Web + 桌面端通用，优先落地）

| 区域 | 能力 | 说明 |
| --- | --- | --- |
| 左侧导航组 | **侧栏切换 + 通用 `← 后退` / `→ 前进`** | 维护应用内导航历史栈（联动 `history.pushState` / `popstate`），支持 `Alt+←` / `Alt+→` 与鼠标侧键，覆盖「审阅 ↔ 历史 ↔ 工作区/路线图 ↔ 产物中心 ↔ 设置」任意回退，替代临时单点返回按钮 |
| 中左位置感 | **当前页面面包屑 / 上下文胶囊** | 例如：`历史检索 / ab-20261221-012`、`工作区 / agent-bench / 路线图 / v0-workbench`，点击任意层级快速回跳 |
| 中右快捷区 | **一键「复制 Web 链接」+「在浏览器打开」** | 仅在当前页有明确可直达状态时高亮；桌面端自动将本地网关 `127.0.0.1:<port>` 替换为真实配置的远端 `server` 基地址（若为纯本地模式则给出提示） |
| 右侧全局控制 | **命令面板入口（可选 `Ctrl/Cmd+K`）+ 现有弹窗/刷新/音效/同步指示** | 保持克制简洁，不把顶栏塞成工具栏杂货铺 |

### B. 页面 Web Deep Link URL 规范

统一通过 Query 参数同步关键视图状态，既保证浏览器刷新不丢位置，也保证复制出去的链接可精确落位：

- 审阅 / 历史条目：`/?tab=workbench&item=<item_id>`（已部分支持 `/?item=<id>`，需补齐切换时反向写回 URL）
- 历史检索：`/?tab=history&q=<keyword>&host=<host>`
- 工作区观测：`/?tab=workspaces&ws=<workspace_id>&sub=<tasks|roadmaps|specs|telemetry>&task=<dir>`
- 产物中心（规划中）：`/?tab=artifacts&artifact=<blob_id>`
- 路由与设置：`/?tab=settings&section=<anchor>`

> 注：内部自用 Deep Link 走常规鉴权（桌面端自动带会话/Token，浏览器需已登录或局域网信任模式）；对外公开只读分享与短链统计仍归属 `12-21-shareable-ask-voting-and-access-control` 与产物中心短链体系，职责互不重叠。

### C. 桌面端原生菜单栏（Wails v3 `app.Menu`）

重点讨论 Windows 与 macOS 的差异：
- **macOS**：顶部系统菜单栏是常驻的，非常值得补齐标准菜单项（`文件 / 编辑 / 视图 / 导航 / 窗口 / 帮助`），尤其保证 `Cmd+C/V/A`、`Cmd+[ / ]`（后退/前进）、`Cmd+L`（复制当前链接）、`Cmd+R`（刷新）、`Cmd+,`（设置）符合原生直觉。
- **Windows**：默认标题栏上方多加一条传统 Win32 菜单栏可能会占用垂直高度、视觉略显厚重；可在以下两种风格中择一：
  1. **轻量自定义顶栏优先（推荐）**：Windows 端不额外加厚重 Win32 菜单栏，把回退/前进、复制链接、全局菜单收进现有的应用顶栏（或折叠成左上角 `☰` 汉堡菜单），仅在 macOS 启用原生系统菜单栏；
  2. **跨平台标准菜单栏**：Windows 也显示紧凑的原生顶部菜单栏（导航/视图/窗口/帮助），适合偏爱传统桌面软件菜单栏的习惯。

## 3. 待讨论决策项

1. **Windows 顶部形态**：偏好「保留现有简洁标题栏 + 强化应用内顶栏（含前进/后退、面包屑、复制链接、汉堡菜单）」，还是希望 Windows 窗口原生菜单栏（文件/导航/视图/帮助）也直接露出来？
2. **顶栏常驻哪些高频动作**：除了 `← / →` 导航、面包屑、「复制 Web 链接」「在浏览器打开」，是否希望在顶栏放全局快捷搜索 / `Ctrl+K` 命令面板，或者快速切换工作区/皮肤？
3. **桌面端复制链接的目标地址**：当桌面端连着远端 Server（配置了域名或局域网 IP）时，默认复制该 Server 基地址拼出的 Web 链接；若未来配置了公网反代域名，是否需要一个独立的「对外展示基地址（Public Web URL）」配置项？

## 4. 验收标准与落地记录

- [x] 应用内顶栏提供通用 `← 后退` / `→ 前进` 导航栈，覆盖主 Tab、历史进详情、队列切换与工作区/子页签切换，支持 `Alt+←` / `Alt+→` 与鼠标侧键（`web/src/lib/navigation.ts`、`web/src/components/AppTopBar.tsx`、`web/src/App.tsx`）。
- [x] 核心视图状态与 URL Query（`?item=`、`?tab=`、`?ws=`、`?sub=`）双向同步，浏览器刷新或直接打开深链可准确还原目标页面/条目/工作区子页签。
- [x] 顶栏提供「复制当前页 Web 链接（`Ctrl+L`）」与桌面端「在默认浏览器打开」，桌面端自动将本地回环网关 Origin 映射为真实配置的服务端基地址（`target_url`/`remote_url`）并给出 Toast 提示。
- [x] 落地 **方案 B · 40px 无边框合一顶栏**（Windows/Linux 启用 `Frameless: true` + `DisableFramelessWindowDecorations: false`，新增 `/_desktop/api/main/window` 支持原生拖动/双击最大化/最小化/最大化还原/关闭/重载/重建，前端与 `/_desktop/setup` 均采用 1px 像素对齐矢量 SVG 窗口按钮；macOS 启用透明标题栏 + 原生系统菜单栏 `installMacApplicationMenu`）。
- [x] 顶栏接入 `Ctrl+K` 快捷跳转与命令面板（`web/src/components/CommandPaletteModal.tsx`）及桌面 `⋯` 应用菜单（重载、强制重建窗口、释放后台内存、检查更新、设置）。
- [x] 一并落地全屏零滚动条与 `AskCard` 4 项高度优化（桌面双栏锁定视口高度 `lg:h-full lg:overflow-hidden` 与右侧 `fillHeight` 撑满、元信息单行防折行、多题题签 `formatQuestionPillLabel` 智能去重单行化、Note 图片附件单行 `56×38px` 缩略图）。

## 5. 验证结果

- 前端单测：`pnpm test` — 13/13 文件、59/59 用例通过（新增 `navigation.test.ts` 与 `ask.test.ts` 题签去重测试）。
- 类型与生产构建：`pnpm exec tsc --noEmit` & `pnpm build` — 零错误通过。
- Go 全量竞态测试：`go test -race ./...` — 全部通过（新增 `TestMainWindowActionAndWindowStateSSE`）。
- Windows 桌面端编译：`GOOS=windows GOARCH=amd64 go build -o /dev/null .`（`desktop/`）— 编译通过。

