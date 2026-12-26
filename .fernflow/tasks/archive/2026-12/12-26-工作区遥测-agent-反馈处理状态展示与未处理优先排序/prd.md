# 工作区遥测 Agent 反馈处理状态展示与未处理优先排序

## Goal

让 Askify 工作区观测台只读消费 FernFlow `feedback resolve` 状态事件：后端折叠反馈最新处理状态并按“未处理优先 + 时间倒序”排序，前端提供待处理/已处理筛选与已处理条目的视觉降噪展示。

## Requirements

### 1. 后端只读聚合与排序（`internal/adapters/workspace`）
- `TelemetryFeedbackItem` 新增字段：
  - `Status string`（`json:"status"`：`"open"` / `"resolved"` / `"wontfix"`，未匹配到状态事件时默认 `"open"`）
  - `ResolvedAt string`（`json:"resolved_at,omitempty"`）
  - `ResolutionNote string`（`json:"resolution_note,omitempty"`）
- `TelemetryReport` 新增字段：
  - `FeedbackOpenCount int`（`json:"feedback_open_count"`）
- `computeTelemetryReport` 从全量事件 `all` 中按时间顺序折叠所有 `ok=true`、`action=="feedback"`、`subaction=="resolve"` 事件（按 `payload.target_event_id` 关联，避免跨时间窗丢状态），写入每条反馈的最新状态；状态切回 `open` 时清空 `ResolvedAt` / `ResolutionNote`。
- `Feedbacks` 排序：**未处理（`open`）永远优先于已处理（`resolved` / `wontfix`）**，同组按 `Timestamp` 倒序、`EventID` 倒序；排序后再按 `maxReportFeedbacks`（50）截断，避免大量历史已处理反馈挤掉未处理反馈。
- `filterTelemetryEvents` 的关键词检索包含 `payload.target_event_id`、`payload.status`、`payload.note`。

### 2. 前端展示与交互（`web/src/components/workspace/WorkspaceTelemetryTab.tsx` 等）
- 更新 `web/src/lib/types.ts` 中 `WorkspaceTelemetryFeedback` 与 `WorkspaceTelemetryReport` 类型定义。
- KPI 卡片直观展示待处理反馈数（有待处理时凸显待处理数量，全部处理完则平稳展示）。
- Agent 反馈区块顶栏增加轻量状态筛选胶囊：`全部 / 待处理 (N) / 已处理 (M)`，并保留「在事件流中筛选」按钮（筛选 `feedback` 以便同时查看 `feedback add` 和 `feedback resolve` 事件）。
- 每条反馈展示：
  - 状态徽章（`open` 待处理 / `resolved` 已处理 / `wontfix` 已忽略）及前 8 位短 `event_id`（等宽方便复制到 CLI 执行 `task feedback resolve`）。
  - **已处理 / 已忽略视觉降噪**：整体微降透明度、弱化摘要文字，并在底部以紧凑一行展示处理备注（`resolution_note`）与处理时间（`resolved_at`），不与未处理项争抢视觉焦点。
- 原始事件下钻表兼容展示 `feedback resolve` 事件摘要（目标短 ID、状态与备注）。
- 补齐 `zh-CN.json` 与 `en.json` i18n 文案。

## Verification Strategy

- Go 后端竞态测试：`go test -race ./internal/adapters/workspace/...` 与 `go test -race ./...`；
- 前端校验与单测：`make lint-web`、`make test-web`；
- 补齐 `internal/adapters/workspace/telemetry_test.go` 单测覆盖状态折叠、跨时间窗解决、重开 `open`、未处理优先排序及截断保护，以及前端反馈辅助/状态逻辑单测。

## Acceptance Criteria

- [x] Askify 后端正确折叠 `feedback resolve` 状态事件（含跨时间窗与重开 `open`），返回 `status`、`resolved_at`、`resolution_note` 与 `feedback_open_count`。
- [x] `TelemetryReport.Feedbacks` 严格按未处理优先、同组时间倒序排列，且 50 条截断不会挤掉未处理反馈。
- [x] 前端提供 `全部 / 待处理 / 已处理` 筛选、状态徽章、短 ID 展示以及已处理条目视觉降噪和备注展示，中英文文案齐全。
- [x] Go 与 Web 单元测试及 lint/typecheck 全部通过。

## Delivery & Verification Record

- **核心交付**：
  - 后端（`internal/adapters/workspace/types.go`、`telemetry.go`、`telemetry_test.go`）：
    - `TelemetryFeedbackItem` 补充 `status` / `resolved_at` / `resolution_note`，`TelemetryReport` 补充 `feedback_open_count`。
    - `computeTelemetryReport` 通过 `foldFeedbackResolutions` 对全量事件按时间升序折叠 `feedback resolve` 事件（支持跨时间窗、失败事件忽略与切回 `open` 清空备注/时间），并按「未处理（`open`）优先 + 同组时间倒序」排序后再截断至 50 条。
    - `filterTelemetryEvents` 关键词检索补充 `target_event_id`、`status`、`note`。
  - 前端（`web/src/lib/types.ts`、`telemetryFeedback.ts`、`telemetryFeedback.test.ts`、`web/src/components/workspace/WorkspaceTelemetryTab.tsx`、`web/src/i18n/locales/zh-CN.json`、`en.json`）：
    - KPI 卡片突出展示待处理反馈数与「待处理 / 已处理」明细；
    - 反馈区块新增 `全部 / 待处理 / 已处理` 筛选胶囊、状态徽章（待处理 / 已处理 / 已忽略）、8 位短 `event_id` 展示，对已处理/已忽略条目做视觉降噪（柔和底色、降低透明度、弱化摘要字色）并在底部紧凑展示处理记录与时间；
    - 原始事件下钻表兼容渲染 `feedback resolve` 事件摘要与备注，事件流筛选放宽至 `feedback` 以同时查看 `add` 与 `resolve`。
- **验证证据**：
  - `go test -race ./...`：全部 Go 包通过（含新增 `TestComputeTelemetryReportFoldsFeedbackResolveAndPrioritizesOpen`）。
  - `make fmt-check` & `make lint-go LINT_BASE_REV=HEAD`：0 issues。
  - `make lint-web`（Biome 0 errors + `tsc --noEmit` 通过）、`make test-web`（含新增 `telemetryFeedback.test.ts` 通过）与 `cd web && pnpm build`（生产构建成功）。
- **规范**：无需更新 — 仓内未初始化 `.fernflow/spec/`，本次只读消费 FernFlow `feedback resolve` 契约与排序逻辑均已由 Go/Vitest 单元测试覆盖。
