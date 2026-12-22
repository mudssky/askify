# 通知中心基建：持久化收件箱、折叠去重、免打扰时段与 MCP notify

## Goal

补齐 Askify 的通知中枢底座与站内消费体验，让非阻塞通知不再一闪而过、可控防轰炸、并开放给 MCP Agent 直接发送：

1. **SQLite 持久化与收件箱状态**：将 `Notice` 从内存 50 条环形缓冲升级为 SQLite 持久化表，支持未读/已读状态、分页/过滤查询、单条标已读、一键全部已读与清理；
2. **折叠合并与去重防轰炸**：
   - 显式传 `dedupe_key` 时按该 key 折叠更新最新内容并累加 `occurrence_count`（`×N`）与 `last_seen_at`；
   - 未传 `dedupe_key` 时，对短窗口（默认 10 分钟）内完全相同的 `(source, project, title)` 自动折叠；
   - 同一折叠组在短冷却窗口（默认 60 秒）内重复到来时，静默更新计数与时间，不重复触发桌面弹窗、音效或 Toast（SSE 携带 `suppressed_alert: true` + `notice.updated`）；
3. **可配置免打扰时段（Quiet Hours）**：
   - 支持开关、起止时间（如默认 `23:00–08:00`）、时区（默认跟随服务端/本机时区）、以及「紧急穿透」开关（默认允许 `error` 级别通知与 `urgent`/转人工待审 Ask 穿透免打扰）；
   - 免打扰期间普通通知与待办照常落库与进站内通知中心，但桌面端与前端静默不弹窗不响铃，并标记 `deferred` 供 Task 2 的「免打扰结束汇总外推」复用；
   - 设置页提供直观配置卡片（跨设备同步）；
4. **站内通知中心 UI（方案 1：顶栏铃铛抽屉 + 历史页二级 Tab）**：
   - 顶栏右侧增加克制的铃铛图标 + 紧凑未读徽标（`formatCompactCount`，未读为 0 不抢视觉）；
   - 点击展开轻量通知抽屉：支持「全部 / 未读」切换、显示折叠次数 `×N`、点击标已读、点击外链直达、一键全部已读、底部「查看全部」跳转至历史页「通知记录」二级 Tab；
   - 历史页支持二级 Tab（`审阅历史` | `通知记录`）：支持关键词搜索、级别/未读/来源筛选与翻页回看；
5. **MCP `askify_notify` 工具**：在 `/mcp` Streamable HTTP 工具集中新增 `askify_notify`，支持 `title`、`body`、`level`、`project`、`url`、`dedupe_key`、`source`，同步更新 `skills/askify/SKILL.md` 与 `askify notify` CLI 的 `--dedupe-key` 选项。

## Scope & Acceptance Criteria

- [x] SQLite `notices` 表与迁移（含索引、未读计数、过滤查询、折叠更新、单条/全部已读与清空接口）
- [x] `POST /api/notices`、`GET /api/notices`（带 `unread_count`、`total`、过滤与分页）、`POST /api/notices/{id}/read`、`POST /api/notices/read-all`、`DELETE /api/notices/{id}`、`DELETE /api/notices`
- [x] SSE 新增 `notice.updated` 与 `notice.read` 事件，支持实时同步未读数与折叠计数，且短冷却期内自动抑制重复提醒
- [x] `NotificationPolicy` / `QuietHoursConfig` 配置模型、API（`GET/PUT /api/mode` 或独立通知策略段）与桌面端/前端免打扰时段联动
- [x] MCP 新增 `askify_notify` 工具并通过 `go test -race ./...`
- [x] 前端顶栏铃铛抽屉 + 历史页「通知记录」二级 Tab + 设置页免打扰时段配置 + 中英双语完整对齐并通过 `vitest` / `tsc` / `biome` / `build`
