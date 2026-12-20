# 通知中枢扩展：Webhook 接入与 Windows 系统通知接管

## Goal

在 `12-20-desktop-popup-notify-and-agent-loop`（`abench notify` + 桌面端独立置顶自绘浮窗）的基础上，将 `agent-bench` 扩展为个人研发桌面统一通知中枢：
1. **Webhook 双向接入**：支持外部系统（CI/CD、Gitea/GitHub、Gatus、监控告警、自定义脚本）通过标准 Webhook 推送到 `agent-bench` 通知流，并支持按规则出站转发至外部 Webhook；
2. **优先接管 Windows 系统通知**：针对 Windows 原生 Toast 体验割裂、样式不可控、容易漏看或堆叠混乱的痛点，在 Windows 桌面端实现受控的系统通知监听、过滤与统一自绘浮窗接管；
3. **macOS 系统通知接管（低优先级 / 二期预研）**：macOS 原生通知体系整体可用性较好且无官方跨应用拦截 API，本任务暂不强做，保留接口扩展位与二期调研说明。

## Dependency

- 依赖 `12-20-desktop-popup-notify-and-agent-loop` 完成：复用其 `Notice` / `notice.created` SSE 通道、桌面端独立置顶自绘浮窗（`PopupView`）与通知偏好配置体系。

## Scope & Phased Plan

### Phase 1：Webhook 接入（Inbound + 可选 Outbound）
- **Inbound Webhook（`POST /api/webhooks/notify` 及常见源适配）**：
  - 支持独立 Webhook Token（或复用 `ABENCH_TOKEN` + 可选 HMAC 签名校验），避免暴露主控制面全量写权限；
  - 内置通用 JSON 适配器（`title` / `body` / `level` / `project` / `url` / `dedupe_key`），并兼容常见外部格式（如 Gitea/GitHub Actions、Gatus、Alertmanager、Bark 风格载荷）归一化为 `Notice`；
  - 支持按 `dedupe_key` 短窗去重与限流护栏，防止监控告警风暴轰炸桌面浮窗。
- **Outbound Webhook（可选转发）**：
  - 在 `config.json` 中支持配置 `webhooks.outbound[]`（按事件类型 `item.created` / `notice.created`、级别与项目过滤，异步 POST JSON，带超时与失败不阻塞主流程），可作为 `ntfy` 之外的通用外推通道（如转发到飞书/钉钉/Discord/LifeOps 等）。

### Phase 2：Windows 系统通知接管（优先平台）
- **官方技术路线（优先评估）**：
  - 基于 Windows 10/11 WinRT `Windows.UI.Notifications.Management.UserNotificationListener` API：
    - 引导用户在「Windows 设置 → 隐私和安全性 → 通知」授予 `agent-bench` 通知访问权限；
    - 监听 `NotificationChanged` 事件读取应用名、标题、正文与时间戳，交由 `agent-bench` 统一自绘浮窗与音效呈现；
    - 支持可选从 Windows 操作中心移除已接管条目（`RemoveNotification`），避免双份重复提示；
    - **打包前提调研**：`UserNotificationListener` 需要应用包身份（MSIX 或 Sparse Package 清单注册），开工前需先验证免商店本地 Sparse Package 注册脚本的最低摩擦方案，避免退化为不稳定地轮询系统 `wpndatabase.db`。
- **隐私与噪声护栏（强制红线）**：
  - **默认本机就地消费**：接管到的 Windows 其他应用通知（微信、邮箱、短信验证码等）**默认仅在本机桌面端展示，绝不自动上传到中心服务端或跨机广播**；仅当用户显式把某应用加入「允许同步到中心通知流」白名单时才转发；
  - **按应用白名单 / 黑名单 + 关键词规则**：支持静音低优噪声应用、合并同一应用高频刷屏、屏蔽敏感字段（如 2FA 验证码屏蔽预览正文）；
  - **一键开关与回退**：桌面设置页提供总开关与权限状态检测，关闭接管后瞬间恢复 Windows 原生行为。

### Phase 3：macOS 通知接管（远期预研，不在本批实施）
- macOS 原生通知体验已基本可用，且 Apple 未提供类似 WinRT `UserNotificationListener` 的公开跨应用通知读取 API（仅存在依赖辅助功能 `AXUIElement` 监听 NotificationCenter 进程等脆弱方案）。
- 本阶段不纳入必做范围，仅保持桌面通知抽象层平台无关，未来按需评估。

## Open Questions (待开工前确认)

1. **Webhook 鉴权策略**：Inbound Webhook 是复用单一 `ABENCH_TOKEN`，还是支持配置独立的只写通知 `webhook_tokens`（可按来源命名与吊销）？
2. **Windows 通知接管的默认模式**：
   - 模式 A（推荐）：默认**白名单 + 仅本机接管**（不上传中心服），用户勾选想接管或想跨机转发的应用；
   - 模式 B：默认接管全部应用（配合敏感词/黑名单过滤），在 Windows 端彻底替代原生 Toast 视觉？
3. **Windows 打包形态**：是否接受在 Windows 上通过轻量 Sparse Package 注册脚本赋予 `agent-bench-desktop.exe` 包身份以使用官方 `UserNotificationListener` API？

## Status

- 当前阶段：`planning`（已独立建项留档，待前置任务 `12-20-desktop-popup-notify-and-agent-loop` 实施完成后再展开细化与开工）。
