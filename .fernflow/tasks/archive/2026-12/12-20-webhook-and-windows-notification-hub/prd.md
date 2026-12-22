# Windows 系统通知接管与过滤（WinRT + Sparse Package）

## Goal

在 `12-22-notification-center-dnd-and-mcp`（通知中心基建）与 `12-22-webhook-and-outbound-channels`（Webhook 与多渠道路由）完成后，针对 Windows 原生 Toast 体验割裂、样式不可控、容易漏看或堆叠混乱的痛点，在 Windows 桌面端实现受控的系统通知监听、过滤与统一自绘浮窗接管。

> **关于 macOS 的明确结论（2026-12-22 决策）**：
> macOS 原生通知体验整体可用，且 Apple 未提供类似 WinRT `UserNotificationListener` 的公开跨应用通知拦截/接管 API（社区依赖 `AXUIElement` 或完全磁盘访问读私有 SQLite 的方案既无法屏蔽原生横幅，又脆弱且权限过重）。**macOS 明确不做系统通知接管**，跨应用通知统一通过 Webhook / 快捷指令 / MCP 接入。

## Dependency

- `depends_on`: `12-22-webhook-and-outbound-channels`

## Scope

### Windows 系统通知接管
- **官方技术路线**：
  - 基于 Windows 10/11 WinRT `Windows.UI.Notifications.Management.UserNotificationListener` API：
    - 引导用户在「Windows 设置 → 隐私和安全性 → 通知」授予 `askify` 通知访问权限；
    - 监听 `NotificationChanged` 事件读取应用名、标题、正文与时间戳，交由 `askify` 统一自绘浮窗与音效呈现；
    - 支持可选从 Windows 操作中心移除已接管条目（`RemoveNotification`），避免双份重复提示；
    - **打包前提**：验证免商店本地 Sparse Package 注册脚本的最低摩擦方案，赋予 `askify-desktop.exe` 包身份，避免退化为轮询私有 `wpndatabase.db`。
- **隐私与噪声护栏（强制红线）**：
  - **默认本机就地消费**：接管到的其他应用通知（微信、邮箱、短信验证码等）**默认仅在本机桌面端展示，绝不自动上传中心服务端或跨机广播**；仅当用户显式将某应用加入「允许同步到中心通知流」白名单时才转发；
  - **白名单 / 黑名单 + 关键词脱敏**：支持屏蔽敏感字段（如 2FA 验证码隐藏预览正文）、静音噪声应用、复用折叠防刷屏；
  - **一键开关与即时回退**：桌面设置页提供总开关与权限检测，关闭接管后立即恢复 Windows 原生行为。

## Design Decisions & Acceptance Criteria

1. **默认模式**：采用「默认关闭 + 白名单优先 + 仅本机就地消费 + 2FA 验证码自动脱敏且强制拦截外传」，绝不默认将第三方应用通知上传至中心服务端；
2. **包身份与自更新协同**：采用「本地 Sparse Package（`desktop/build/windows/AppxManifest.xml` + `desktop/scripts/register-windows-sparse-package.ps1`）+ 旁挂 `<exe>.manifest`」方案，免上架商店、免付费证书，且只要安装目录与可执行文件名保持不变，Askify 桌面端原地自更新后包身份持续有效。

- [x] `internal/core/win_notify.go`：Windows 通知接管配置模型、Askify 自身防环路过滤、白/黑名单过滤、2FA/验证码与自定义关键词敏感脱敏、隐私转发红线裁决及单元测试
- [x] `internal/desktop/win_notify_bridge.go` & `win_notify_gateway.go`：跨平台无 CGO 接管控制器、存量通知 seed 防轰炸、高频刷屏冷却去重、本机自绘浮窗展示、显式白名单才转发中心服及 `/_desktop/api/windows-notify/*` 本地网关接口与竞态测试
- [x] `desktop/win_notify_windows.go` & `win_notify_other.go`：零 CGO 纯 Go WinRT `UserNotificationListener`（`GetCurrentPackageFullName` / `GetAccessStatus` / `RequestAccessAsync` / `GetNotificationsAsync` / `RemoveNotification` / `ms-settings:privacy-notifications`），macOS/Linux 返回 `nil`
- [x] `desktop/build/windows/AppxManifest.xml`、`askify-desktop.exe.manifest` 与 `desktop/scripts/register-windows-sparse-package.ps1`：本地 Sparse Package 一键注册/查询/卸载脚本
- [x] `web/src/components/WindowsNotifyBridgeSection.tsx`：Windows 桌面端设置页管理卡片（权限状态、Sparse Package 注册引导、白/黑名单、敏感脱敏、模拟测试、已发现应用一键加白与近期脱敏流水）与中英双语对齐
- [x] Windows 实机（`ser6pro`）注册 Sparse Package 并完成 `UserNotificationListener` 真实接管验收

## Delivery & Verification

- **实际交付提交**：
  - `3f76b05`：初始 Windows 系统通知接管引擎、本地网关、零 CGO WinRT Provider、Sparse Package 模板与设置页卡片；
  - `2cebc53` / `41dbb5b`：桌面端内置一键 Sparse Package 注册/移除与重启引导、PE 内嵌 `RT_MANIFEST`（`rsrc_windows_amd64.syso`）及设置目录索引 `sec-desktop-win-notify`；
  - `a34929c` / `beacc2a`：修复本机接管与模拟预览被前台/跨设备路由静默拦截的问题，增加本机勿扰提醒横幅与一键关闭勿扰；
  - `de3eae9`：非敏感接管通知默认入 Askify 通知中心（源主机 SSE 回显抑制防二次弹窗）、点击浮窗打开链接或激活来源应用、重编 PE 图标（ID 1/3）与 `WM_SETICON`、修复 Windows 托盘中英双语与 `&` 转义；
  - `a210044`：补全 24/32/48 `altform-unplated` 图标并同步写入外部位置目录与清单版本递增（增加「刷新包与图标」按钮）、兼容空 `AppInfo` 应用（如 Orca）捕获与流水一键 `+ 允许`；
  - `537e080`：升级为真正零 CGO WinRT `NotificationChanged` 事件回调订阅 + `O(1)` `GetNotificationByID`（平时零轮询、30s 低频对账、失败自动降级 2s 轮询）并在设置页展示「监听中 · 事件回调 / 轮询兜底」。
- **验证证据**：
  - 自动化测试：`go test -race -count=1 ./internal/desktop/...`、`go test ./internal/core/...`、Windows 交叉 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./... && go build -tags production`、前端 `biome check` 与 `vitest run`（24 files / 106 tests）均通过；
  - 线上部署：`ser8` 容器 `askify-app-1` 运行 `askify:local-537e080-141445`（`healthy`），Windows 桌面端自更新包发布为 `0.3.0-dev-537e080-141445`；
  - 实机验收（`ser6pro`，2026-12-22）：用户实机确认更新后任务栏图标正常显示，事件回调系统通知接管工作正常。
- **方案差异与说明**：
  - 按实机体验迭代，非敏感接管通知调整为默认写入 Askify 通知中心与历史记录（可在设置页取消勾选切回纯本机模式），而 2FA 验证码与敏感词仍强制脱敏并绝对禁止外传；
  - 浏览器 Web Push 点击受 Windows 平台私有激活令牌边界限制，点击后优先打开正文提取的 `http(s)://` 链接，否则切回来源应用窗口。
- **规范**：无需更新 — 项目尚未初始化 `.fernflow/spec` 目录（且当前策略 `collaborative.updateSpec=ask`）；后续若初始化规范目录，可将 Windows Sparse Package PE 清单/图标（ID 1/3 + `altform-unplated`）与零 CGO WinRT COM 堆对象回调约束沉淀为工程规范。

