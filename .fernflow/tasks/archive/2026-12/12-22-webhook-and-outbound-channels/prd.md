# Webhook 双向接入、多渠道外推与智能单点投递路由

## Goal

在 Task 1（`12-22-notification-center-dnd-and-mcp`）的通知持久化、折叠去重与免打扰时段底座之上，补全外部系统双向联通与防轰炸单点送达能力：

1. **Inbound Webhook（独立只写 Token + 多格式适配）**：
   - `POST /api/webhooks/notify`（及 `POST /api/webhooks/notify/{token}` / `POST /api/webhooks/ntfy/{topic}`）使用**独立只写 Webhook Token**（`whk_...`），与全局 `ASKIFY_TOKEN` 隔离，不暴露控制面读写权限；
   - 支持按来源命名、预设默认 `project`/`source`、启用/禁用与随时吊销；
   - 核心主推**标准通用 JSON 载荷**（`title` / `body` / `level` / `project` / `url` / `dedupe_key`），同时内置轻量可选格式适配器：`ntfy`（Header/JSON 兼容，方便存量自托管工具迁移与联调）、GitHub / Gitea、Gatus、Prometheus Alertmanager；
   - 复用 Task 1 的折叠去重与速率护栏，防告警风暴；
2. **Outbound 多渠道外推（清理旧顶层 `ntfy_url`）**：
   - 移除未公开发布前的顶层硬编码 `ntfy_url` / `ntfy_token`（`internal/core/ntfy.go` 重构为多渠道分发引擎）；
   - 内置 3 种渠道类型：
     - **钉钉群自定义机器人**（Webhook URL + 可选加签 Secret HMAC-SHA256，Markdown 卡片）
     - **通用 JSON Webhook**（自定义 Header + 可选 HMAC 签名）
     - **`ntfy`**（保留作为轻量可选渠道，方便直接复用现成 `ntfy` 实例联调）
   - 支持按事件（`item.created` / `notice.created`）、级别、项目过滤，异步发送且失败不阻塞主流程；
3. **默认「智能单点」投递路由（防多端重复轰炸）**：
   - 3 档可配策略：
     - **`smart_single`（默认：智能单点）**：检测到有活跃 Askify 桌面端在线且未锁屏/未勿扰时，仅 Askify 桌面端弹窗、不重复推外部渠道；所有桌面端离线/锁屏/勿扰时自动接力推送到外部渠道；
     - **`external_only`（仅外部渠道，Askify 静默）**：有已启用外部渠道时，Askify 本机不弹窗不响铃（只进通知中心留底 + 未读红点），提醒统一交由外部渠道负责；无启用外部渠道时自动回退 Askify 提醒；
     - **`broadcast`（全渠道同时发送）**：桌面端与外部渠道同时推送；
4. **免打扰时段结束汇总推送**：
   - 免打扰期间被抑制外推且在结束时刻仍未读的普通通知，在免打扰结束时自动按渠道汇总为 **1 条轻量汇总消息**（不含敏感正文，附直达 Askify 通知中心链接）发送一次；
5. **设置页可视化弹窗管理与一键测试**：
   - 延续外部任务源弹窗规范（居中可全屏 Portal 弹窗、点击遮罩不误关、吸底测试/取消/保存栏），管理 Inbound Token、Outbound 渠道与投递路由策略，支持一键「发送测试消息」。

## Dependency

- `depends_on`: `12-22-notification-center-dnd-and-mcp`

## Acceptance Criteria

- [x] 独立只写 Inbound Webhook Token（`whk_*`）与 `/api/webhooks/notify`、`/api/webhooks/notify/{token}`、`/api/webhooks/ntfy/{topic}` 鉴权隔离及速率限流
- [x] 内置通用 JSON + `ntfy` / GitHub / Gitea / Gatus / Alertmanager 载荷适配器，复用折叠去重与未读计数
- [x] 清理旧顶层 `ntfy_url` / `ntfy_token`，统一重构为多渠道 Outbound 分发引擎（钉钉加签 Markdown / 通用 JSON Webhook + HMAC / `ntfy`）
- [x] 实现默认 `smart_single`（智能单点）、`external_only`（仅外部渠道，无渠道自动回退）、`broadcast` 三档投递路由与免打扰结束轻量汇总推送
- [x] 设置页「外部通知与 Webhook」区块 + 居中可全屏 Portal 弹窗 + 一键发送测试 + 中英双语对齐，全量测试与 lint 通过
