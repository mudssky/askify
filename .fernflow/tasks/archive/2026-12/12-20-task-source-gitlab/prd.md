# GitLab Issues 任务源接入：通用只读同步、正文评论抽屉与设置页源管理

## Goal

基于子任务 1 建立的 `TaskProvider` 契约，使用 GitLab 官方 Go SDK（`gitlab.com/gitlab-org/api/client-go/v3`）接入通用 **GitLab REST API v4**（兼容 `gitlab.com` 与任意自托管 GitLab 实例），默认合并拉取「指派给我 + 我创建的」只读 Issue（含正文与讨论评论），并在统一设置页提供多数据源配置与同步状态管理。

## Requirements

### 1. 通用 GitLab Issues Provider（`internal/adapters/tasksource/gitlab.go`）
- **官方 Go SDK 集成**：采用 `gitlab.com/gitlab-org/api/client-go/v3`（官方高频维护，2026-12 已发布至 `v3.70.0`），通过 `gitlab.NewClient(token, gitlab.WithBaseURL(...), gitlab.WithHTTPClient(...))` 兼容自托管实例、超时控制、内置分页游标与限流重试。
- **默认拉取范围（指派给我 + 我创建的）**：
  - 默认勾选 `assigned_to_me` 与 `created_by_me`（分别请求 `/api/v4/issues?scope=assigned_to_me` 与 `scope=created_by_me` 后按全局 `id` 或 `project_id + iid` 合并去重）；
  - 也支持用户按需改为仅拉取其一，或限定具体 `project_ids` / `group_ids` 与 `filter_labels`，并可配置是否同步已关闭 Issue（如同步近 N 天内关闭项进入已归档视图）。
- **增量同步与正文/评论投影**：
  - 利用 `updated_after` 游标与内容哈希做增量同步；发生变动时通过既有 `workspace.updated` SSE 广播静默刷新前端。
  - 将 Issue 描述投影为 `issue.md`，将非系统噪音或可选全部评论 Notes 投影为 `comments.md`，用户点击卡片即可在右侧半屏/全屏抽屉直接阅读正文和讨论流，并可通过外链按钮一键打开原始 GitLab Issue 页面。
  - 按子任务 1 的可配置标签映射表将 `opened`/`closed` + Issue `labels` 归一化到看板状态与优先级，自动填充 `external_id`（`#<iid>` 或 `<project>#<iid>`）、`external_url`、`author`、`assignee`、`milestone`、`labels`、`created_at`、`updated_at`、`completed_at`（`closed_at`）。

### 2. 配置持久化、安全脱敏与后台调度
- 在服务端 `config.json`（`internal/core/config.go`）中新增通用的 `task_sources` 列表（支持同时接入多个 GitLab 实例或不同作用域，兼容通过环境变量或服务端配置文件初始化）。
- Token 仅在服务端落盘，对外 API（如 `GET /api/task-sources`）仅返回脱敏摘要（`has_token: true`、最近同步时间、最近错误信息、已同步任务数），绝不暴露明文 Token。
- 接入中心服务端后台定时轮询（每源可配轮询间隔，默认如 3 分钟），并与工作区顶栏「增量同步」按钮联动支持一键即时刷新。

### 3. 统一设置页外部任务源管理（整合进 `SettingsView.tsx`）
- 在 `SettingsView` 新增「外部任务源（GitLab 等）」区块：
  - 支持新增、编辑、启停、删除数据源，以及编辑该源的「标签 → 看板状态/优先级」映射规则；
  - 提供「测试连接」与「立即同步」按钮，即时反馈连通性（返回当前认证用户名、可见 Issue 预览计数或清晰错误提示）；
  - 严格遵守开源卫生红线：前端占位符与默认示例仅使用 `https://gitlab.example.com` 等 RFC 保留示例域名。

## Verification Strategy

- **Go 单元测试**（`go -C agents/agent-bench test -race ./...`）：
  - 使用 `httptest.Server` 模拟 GitLab REST API v4：验证 `assigned_to_me` + `created_by_me` 合并去重、多页分页、增量 `updated_after`、评论 `comments.md` 投影、自定义标签状态映射、401/429/5xx 容错与 Token 脱敏不回传；
  - 验证配置 CRUD API、连接测试接口与增量同步触发后的 SSE 广播。
- **前端单元测试与构建**（`pnpm --dir agents/agent-bench/web test && pnpm --dir agents/agent-bench/web build`）：
  - 覆盖数据源配置表单归一化、标签映射解析与展示逻辑。
- **真实联调核验**：在本地或自托管环境配置真实 GitLab Token（不入库），核验「指派给我 + 我创建的」Issue 出现在全局任务看板、支持时间/标签筛选、抽屉正常渲染 Markdown 与评论、且外链可准确跳回 GitLab。

## Acceptance Criteria

- [x] 通用 GitLab Provider 支持任意自托管/云端 GitLab 实例，默认合并拉取「指派给我 + 我创建的」并去重，增量同步正文（`issue.md`）与评论（`comments.md`）。
- [x] 配置的标签→状态/优先级映射规则在 GitLab Issue 上准确生效，且状态接口与日志绝不泄露明文 Token。
- [x] 统一设置页支持新增/编辑/测试连接/启停/立即同步 GitLab 数据源，同步结果实时推送至全局看板。
- [x] 源码、配置示例与测试中零私有域名、零公司项目名、零硬编码凭据。
- [x] 全量 Go（`-race`）与前端单测、构建通过。

## Delivery & Verification

- **本地提交（`agents/agent-bench` `main`）**：`59cfe7f`、`330a5ec`，以及边缘采集与真机体验增强 `122637a`、`34ee759`、`3e0ae84`、`22615f8`、`8982fbe`。
- **实际交付与方案演进**：
  - 基于官方 SDK `gitlab.com/gitlab-org/api/client-go/v3` 接入通用 GitLab REST API v4，合并去重「指派给我 + 我创建的」，增量投影 `issue.md` 与 `comments.md`，并在统一设置页集成多源 CRUD、连接测试与标签映射；
  - 针对内网隔离 GitLab 场景补充 `abench task-source sync/watch` 边缘采集推流、中心侧手动同步 SSE 唤醒边缘节点与白天日程守护模式；
  - 针对真机体验补充桌面端同源 `POST /_desktop/api/open-url` 外链唤起系统浏览器、`MarkdownView` 的 `flavor="gitlab"` 专用注释剥离/白名单折叠块渲染、卡片摘要 HTML 清洗与通用 Markdown 表格防挤压排版。
- **验证证据**：
  - `go -C agents/agent-bench test -count=1 -race ./...`、`abench` 与 Windows 桌面端交叉编译、Vitest（39/39）与 Vite 生产构建全绿；
  - 开源卫生扫描 `HYGIENE_CLEAN`（源码与测试零私有域名/凭据）；
  - 三端实机闭环：自托管服务端（`agent-bench:local-8982fbe-233913`）+ 边缘采集节点（`abench-task-source-watch.service` `active`）+ macOS 桌面端（`0.2.0-dev-8982fbe-2341`，`/_desktop/api/open-url` 探测通过），真实 GitLab Issues 47 活跃 / 645 归档跨规则去重正常展示。
- **规范**：建议按需沉淀 — 工作区 `.fernflow/spec/` 尚未初始化，本次复核无存量规范冲突；已验证「桌面端外链经同源本地网关唤起（零 Wails 绑定）+ 平台特定 Markdown 经 `flavor` prop 隔离 + 外部源 Token 仅服务端/边缘本地落盘」可作为后续规范候选。
