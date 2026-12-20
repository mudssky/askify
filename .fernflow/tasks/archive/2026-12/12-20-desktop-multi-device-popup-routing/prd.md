# 多桌面端互斥弹窗与勿扰护栏：活跃设备接管、自动跟随、锁屏静默与勿扰模式

## Goal

解决多台电脑（如工位电脑与个人笔记本）同时开启 `agent-bench` 桌面端连接同一中心服务端时，**非当前使用设备意外弹出 AlwaysOnTop 置顶浮窗**带来的打扰与隐私泄露风险：建立轻量级「单一活跃弹窗设备（手动接管 / 自动跟随最近活跃）」互斥机制，叠加**锁屏自动静默**与**本机一键勿扰模式（DND）**。

## Confirmed Decisions

- **路由策略（服务端统一协调，支持 4 种模式）**：
  - `single_device`（手动指定单台设备）：仅 `active_popup_device_id` 对应的桌面端弹出置顶浮窗，其他设备静默更新角标与列表；托盘菜单和设置页支持一键「由本机接管弹窗」。
  - `follow_active`（自动跟随最近活跃桌面端）：哪台非勿扰、未锁屏的桌面端最近刚有窗口激活/交互（`last_active_at` 最新），服务端就自动将弹窗路由给哪台设备，无需每次手动切换。
  - `mute_all`（全局静音）：所有桌面端统一暂停置顶弹窗。
  - `all_devices`（全部弹窗）：兼容旧行为。
- **锁屏自动静默（系统级可靠信号，不做不可靠的离席猜测）**：
  - 桌面端弹出 AlwaysOnTop 浮窗前检测系统锁屏状态（macOS 通过 `CGSessionCopyCurrentDictionary` / `Quartz` 锁屏标志，Windows 通过桌面句柄/Session 锁屏状态；纯 Go 接口可注入 mock 单测），锁屏期间自动拒弹浮窗并跳过声音。
- **本机「勿扰模式（Do Not Disturb）」**：
  - 面向离开工位或投屏/演示前手动开启的场景：支持托盘右键一键开启/关闭「本机勿扰」（可选「直到手动关闭」或快捷定时如 1 小时 / 2 小时自动恢复）；
  - 本机处于勿扰模式时：本机绝不弹置顶浮窗且不参与 `follow_active` 自动接管，但**不影响用户在另一台电脑（如家里笔记本）正常接收弹窗**。
- **WebUI 边界**：WebUI 不跨窗口强行置顶弹屏，不纳入桌面端互斥抢占。
- **UI 整合约束**：所有设置统一整合进 `SettingsView` 的「桌面置顶弹窗与托盘通知」区块，不拆独立菜单。

## Requirements

### 1. 服务端设备在线注册与弹窗路由策略（`internal/core/` + `internal/server/`）
- 在 `core.DesktopConfig` 中新增稳定的匿名本机标识 `device_id`（首次启动自动生成 UUID 持久化）与可选 `device_name`（默认 `os.Hostname()`），以及本机勿扰状态 `dnd_enabled` / `dnd_until`。
- 服务端新增轻量内存注册表（`internal/server/desktop_devices.go`）与持久化路由配置（保存在 `mode` 或服务端 `config.json` 的 `desktop_popup_routing`）：
  - `POST /api/desktop/devices/heartbeat`：桌面端上报 `{ device_id, name, os, last_active_at, dnd_active, locked }`（超时如 90s 自动标离线，内存态不写数据库垃圾表）；
  - `GET /api/desktop/devices`：返回在线桌面端列表与当前全局路由策略（`routing_mode`、`active_popup_device_id`、由 `follow_active` 推导出的 `effective_device_id`）；
  - `PUT /api/desktop/popup-routing`：更新路由模式（`single_device` / `follow_active` / `mute_all` / `all_devices`）或指定 `active_popup_device_id`（一键接管），并向 `store.Bus()` 广播 `desktop_routing.changed` SSE 事件让所有桌面端毫秒级同步状态。

### 2. 纯 Go 桌面运行时判定与本地网关接口（`internal/desktop/`）
- 在 `internal/desktop/` 实现确定性弹窗放行判定函数 `ShouldShowPopupForDevice(...)`：
  1. 本机 `dnd_active` 为真（手动开启或定时未到期）→ **拒弹**；
  2. 本机系统 `locked` 为真 → **拒弹**；
  3. 远端模式下按服务端策略判定：
     - `mute_all` → **拒弹**；
     - `single_device` → 仅 `active_popup_device_id == self.device_id` 时放行（若未指定任何设备时回退为允许或提示选择）；
     - `follow_active` → 仅 `effective_device_id == self.device_id` 时放行；
     - `all_devices` → 放行；
  4. 本机单机模式（`local`）→ 仅检查本机 `dnd_active` 与 `locked`。
- 桌面回环网关 `/_desktop/api/status` 返回本机 `device_id`、`device_name`、`dnd_enabled`、`dnd_until`、`is_popup_owner` 与在线设备列表；新增 `/_desktop/api/dnd` 与 `/_desktop/api/claim-popup` 供前端和托盘调用。
- 桌面端在主窗口获焦、点击托盘、前端提交反馈时刷新 `last_active_at` 并即时上报一次心跳，保证 `follow_active` 切换跟手无延迟。

### 3. Wails 桌面壳托盘菜单与跨平台锁屏检测（`desktop/`）
- 托盘右键菜单新增：
  - **「由本机接收弹窗」**（当前为活跃接收机时显示勾选态）；
  - **「勿扰模式（本机静默）」**开关（含快捷子项：开启直到手动关闭 / 勿扰 1 小时 / 勿扰 2 小时 / 关闭勿扰）。
- 按平台编译标签实现轻量锁屏检测（`desktop/screen_lock_darwin.go`、`desktop/screen_lock_windows.go`、`desktop/screen_lock_other.go`），确保零重型依赖且 Windows/macOS 交叉编译通过。

### 4. 统一设置页集成（`web/src/components/SettingsView.tsx`）
- 在现有「桌面置顶弹窗与托盘通知」区块内新增：
  - **多设备弹窗路由策略切换**（手动指定单台 / 自动跟随最近活跃 / 全局静音 / 全部设备）；
  - **本机勿扰模式卡片**（一键开关 + 1 小时 / 2 小时倒计时截止时间显示）；
  - **轻量在线桌面端列表**（设备名、系统图标、活跃/勿扰/在线状态徽标、一键「设为弹窗设备」按钮）。
- 同步更新 `settingsSearch.ts` 检索关键词（加入 `勿扰`、`dnd`、`锁屏`、`多设备`、`接管`、`自动跟随`）。

## Verification Strategy

- **Go 单元测试**（`go -C agents/agent-bench test -race ./...`）：
  - 覆盖设备心跳注册、超时淘汰、`single_device` / `follow_active`（跳过勿扰与锁屏设备自动回落次活跃设备）/ `mute_all` / `all_devices` 路由判定；
  - 覆盖本机 DND（永久/定时过期自动恢复）、锁屏 mock 拒弹、一键接管接口与 SSE 广播。
- **跨平台编译验证**：`CGO_ENABLED=0 go build ./cmd/abench` 与 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go -C desktop build .`。
- **前端单元测试与构建**（`pnpm --dir agents/agent-bench/web test && pnpm --dir agents/agent-bench/web build`）：
  - 覆盖路由状态展示、DND 倒计时状态归一化与设置搜索关键词单测。

## Acceptance Criteria

- [x] 服务端支持桌面端心跳注册与 4 种弹窗路由模式（`single_device` / `follow_active` / `mute_all` / `all_devices`），变更经 SSE 实时同步。
- [x] `follow_active` 自动跳过已开勿扰或锁屏的设备，路由给最近活跃的可用桌面端；手动接管立即生效。
- [x] 桌面端支持锁屏自动静默，以及托盘/设置页一键开启本机勿扰模式（支持持续或定时恢复），本机勿扰不影响其他电脑弹窗。
- [x] 统一设置页「桌面置顶弹窗与托盘通知」集成策略切换、本机勿扰与在线桌面端列表，并支持设置搜索直达。
- [x] 全量 Go（`-race`）、桌面模块交叉编译与前端单测、构建通过，严守开源卫生与零桌面绑定红线。
