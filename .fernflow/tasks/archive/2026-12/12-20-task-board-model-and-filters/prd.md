# 多源任务底座与看板多维筛选：Provider 契约、可配置映射与时间/多选筛选

## Goal

构建 `agent-bench` 多源任务统一抽象底座与配置驱动的看板列/标签映射机制，并为全局任务观测台（活跃看板、活跃列表树、已归档列表）补齐时间范围筛选与多维多选组合筛选，使现有 FernFlow/Trellis 任务立即受益并为后续 GitLab/Gitea/GitHub 接入做好无缝铺垫。

## Requirements

### 1. 多源任务投影模型与 `TaskProvider` 契约
- **SQLite `ws_tasks` 幂等扩展**（兼容已有 `workspaces.db`，通过 `ensureColumn` 自动迁移）：
  - 新增 `source_kind`（默认按工作区框架填充 `fernflow` / `trellis` / `hybrid`，后续支持 `gitlab` / `gitea` / `github`）、`external_id`、`external_url`、`labels_json`、`author`、`milestone`、`updated_at`。
  - 本地 FernFlow/Trellis 扫描器同步填充 `updated_at`（取任务元信息 `updatedAt` / 文件 `mtime` / `completed_at` / `created_at` 回退）与 `labels`（兼容 `tags` / `labels` 字段）。
- **统一只读 `TaskProvider` 接口**（`internal/adapters/tasksource/`）：
  - 定义标准数据源配置 `ExternalSourceConfig` 与同步接口 `Provider.Kind()` / `Provider.Sync(ctx, cursor) (SyncPayload, error)`；
  - 实现与平台无关的**配置驱动状态与优先级映射引擎**：支持用户配置每个看板列对应的标签列表（例如 `status_label_map`：`in_progress` / `blocked` / `todo` / `completed` 各自对应的标签别名）以及优先级标签规则，内置合理默认值，修改配置即驱动归类结果，不写死固定标签。
  - 扩展 `WorkspaceSummary` 与 `TaskNode` JSON 契约，向前兼容旧客户端。

### 2. 全局任务看板时间筛选与多维多选筛选
- **时间筛选（看板、列表树、已归档三视图通用）**：
  - 时间维度可选：`更新时间`（默认）/ `创建时间` / `完成时间`；
  - 快捷范围预设：`全部时间` / `今天` / `近 7 天` / `近 30 天` / `本月` / `自定义起止日期`；
  - 排序方式可选：`最近更新` / `最近创建` / `优先级优先`。
  - 后端 `/api/workspaces/{id}/tasks`（含 `__all__`）同步支持 `time_field`、`since`、`until`、`sources`、`statuses`、`priorities`、`labels`、`assignee`、`sort` 参数，确保已归档分页检索与活跃视图过滤口径完全一致。
- **多维组合筛选（严格保留多选能力）**：
  - 扩展 `SearchableSelect` 或提供配套的轻量多选下拉组件 `SearchableMultiSelect`（遵循 `--ab-*` 皮肤变量、支持搜索与键盘操作）；
  - 支持组合多选：**来源类型（Source）**、**状态（Status）**、**优先级（Priority）**、**标签（Labels，自动汇总当前视图全部可用标签）**、**负责人（Assignee）**；
  - 已选筛选条件在主筛选行下方独立次行以可点删芯片展示，附命中数量与一键「清空筛选」，不覆盖或挤占主筛选行。
- **看板分组与列配置**：
  - 支持看板切换分组模式：**按状态列（默认 4 列）** / **按自定义标签列**（用户在配置/设置中指定一组关心标签作为看板列，未命中归入「其他」列），且允许自定义列显示与标签映射规则。
- **卡片与抽屉展示升级**：
  - 任务卡片、列表行、归档行与抽屉顶部支持展示来源徽标、`external_id`、`labels` 芯片、相对/精确更新时间以及可选的「打开原链接」外链按钮（仅当 `external_url` 合法且为 `http/https` 时渲染）。

## Verification Strategy

- **Go 单元测试**（`go -C agents/agent-bench test -race ./...`）：
  - 旧版 `workspaces.db` 自动迁移新增列不丢数据；
  - 配置驱动的标签→状态/优先级映射引擎（默认规则 + 自定义覆盖 + 大小写与优先级冲突处理）；
  - SQLite 多维组合筛选（时间区间边界、多选状态/来源/优先级/标签、排序及 `__all__` 全局聚合）。
- **前端单元测试**（`pnpm --dir agents/agent-bench/web test`）：
  - 时间范围预设与自定义日期边界筛选；
  - 多维多选组合筛选（来源/状态/优先级/标签/负责人交并集逻辑）、排序、自定义标签列分组与重置；
  - `SearchableMultiSelect` 纯过滤与勾选逻辑。
- **构建核验**：`pnpm --dir agents/agent-bench/web build` + `go -C agents/agent-bench test -race ./...`。

## Acceptance Criteria

- [x] `ws_tasks` 幂等扩展多源字段并兼容现有数据库；`TaskProvider` 契约与可配置标签→状态/优先级映射引擎落地并有完整单测。
- [x] 全局与单仓视角下，活跃看板、列表树、已归档视图均支持时间维度 + 快捷/自定义时间范围筛选与排序。
- [x] 来源、状态、优先级、标签、负责人均支持多选组合筛选，已选条件以次行芯片展示且支持单删与一键清空。
- [x] 看板支持默认 4 列状态视图与可配置自定义标签列分组切换，且卡片/抽屉正确渲染标签、更新时间与外链（若有）。
- [x] 全量 Go（`-race`）与前端单测、Vite 构建均通过。

## Delivery & Verification

- **本地提交（`agents/agent-bench` `main`）**：`929222e`、`330a5ec`，以及联调收口增强 `6dbffd7`、`54976c1`、`3548687`、`21b7b06`、`8982fbe`。
- **实际交付与方案演进**：
  - 落地 `ws_tasks` 幂等迁移、`TaskProvider` 契约与可配置标签→状态/优先级映射引擎；
  - 全局任务看板支持时间维度/快捷与自定义日期范围、多选筛选（仓库、来源、状态、优先级、标签、负责人）、次行筛选芯片与自定义标签列分组；
  - 在联调期进一步演进为「本地工作区（`__local__`）」与「外部 Issues（`__external__`）」分区持久化视图、跨规则按 `external_id` 去重、解析本地 `meta.fernflow.repos`（单仓回退工作区名），并按视图数据自适应隐藏空/无效筛选项。
- **验证证据**：
  - `go -C agents/agent-bench test -count=1 -race ./...` 全绿；
  - `pnpm --dir agents/agent-bench/web test`（8 文件 / 39 用例）与 `pnpm --dir agents/agent-bench/web build` 通过；
  - 自托管服务端实机部署 `agent-bench:local-8982fbe-233913`（`ui_hash: 87442de333b7`），`__local__` 31 条活跃任务正确识别 8 个仓库并命中筛选。
- **规范**：建议按需沉淀 — 工作区 `.fernflow/spec/` 尚未初始化，本次复核无存量规范冲突；已验证「多源投影幂等迁移 + 分区筛选口径前后端一致 + 空筛选项自适应隐藏」可在后续建档时纳入前端/工作区规范。
