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

## Open Questions (待开工前确认)

1. 默认接管模式采用「白名单 + 仅本机接管」（推荐）还是「全量接管 + 黑名单过滤」？
2. Sparse Package 本地注册脚本与桌面自更新机制如何协同保持包身份稳定？
