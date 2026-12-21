# 任务/Issue 与 Ask、产物双向绑定闭环（含 Skill 引导与 Roadmap 级联聚合）

> 状态：`in_progress`（已定稿，基于已交付的 `12-21-unified-artifact-library` 与 `12-21-builtin-task-and-roadmap-system`）。

## 1. 定稿决策（极简、低心智负担原则）

1. **统一 `TaskRef` 模型（内置任务一等公民）**：
   - `Item`（Ask / Push）与独立 `Artifact` 共用可选字段 `task_ref`：
     ```json
     {
       "kind": "builtin | fernflow | github | gitlab | gitea | custom",
       "workspace_id": "demo-atlas",
       "task_id": "tsk-20261221-002",
       "external_ref": "owner/repo#42",
       "url": "https://github.com/owner/repo/issues/42",
       "title": "标题快照（离线/归档兜底）"
     }
     ```
   - Ask 内附带的产物默认继承所属 `Item.task_ref`；也支持在 UI / API 中对任意 Item 或独立 Artifact 进行事后补绑、改绑或解绑。
2. **砍掉 `--artifact-key` 与 CLI 隐式版本猜链**：
   - 不在 CLI 强塞需要人工记忆/约定的 `--artifact-key`，保持 CLI 只有极简的 `--task <id>` 与 `--issue <ref|url>`；
   - 当 `--task` 传入内置任务号（如 `tsk-20261221-002`）或 `<ws>/<task>` 时，服务端自动反查并补全 `kind`、`workspace_id`、`title` 与 `external_ref`；
   - 同一任务下沉淀的多份产物在任务抽屉内按时间线自然排列，支持标「定稿 (`final`)」并在 UI 直接任选 2 份产物拉起现有并排/卷帘对比台。
3. **环境变量兜底、绝不盲猜 Git 分支**：
   - 仅认显式 `--task` / `--issue` 及可选环境变量 `ASKIFY_TASK` / `FERNFLOW_TASK`，禁止从 Git 分支名自动猜测，防止多会话并行串台。
4. **Roadmap / Milestone 级联筛选**：
   - 产物中心支持按 `Roadmap` / `Milestone` 过滤（服务端将关联的 `task_ref` 映射至工作区任务元数据完成级联命中）。
5. **保持轻量边界**：
   - 暂不引入自定义动态字段 `meta` 或通用外部 Custom Task Source 协议；全部新增 UI 文案严格走中英双语 i18n 词典。

## 2. 验收标准

- [x] `core.TaskRef` 与持久化迁移落地：`items` 与 `standalone_artifacts` 持久化 `task_ref_json`（及独立产物 `final` 标记），支持 `PATCH /api/items/{id}/task-ref` 与 `PATCH /api/artifacts/{id}` 补绑/改绑/解绑/标定稿，并暴露 `GET /api/tasks/links`（按任务聚合关联 Ask 与产物时间线）。
- [x] 服务端自动反查内置/已同步任务元信息（传入 `tsk-*` 或 `workspace_id + task_id` 自动补全 `kind`、`workspace_id`、`title`、`external_ref`、`url`），并在 `GET /api/artifacts` 支持按 `task_id`、`workspace_id`、`roadmap`、`milestone` 过滤。
- [x] `askify ask`、`askify artifact push`（及 MCP `agent_bench_ask` / `agent_bench_push_artifact` / `agent_bench_task_links`）支持 `--task` / `--issue` 与 `ASKIFY_TASK` / `FERNFLOW_TASK` 兜底，并同步更新 `askify guide` 与 `skills/askify`。
- [x] Web UI（全量中英双语 i18n，通过 AST 守卫单测）：
  - 工作区任务详情抽屉新增「关联 Ask 与产物」时间线，支持一键跳转原 Ask、标定稿与任选 2 项拉起并排/卷帘对比；
  - Ask 卡片与产物中心展示可点击任务/Issue 徽章，支持跳回对应任务以及对未绑定条目事后一键补绑/解绑；
  - 产物中心新增按 `Roadmap / Milestone` 筛选。
- [x] `go test -race ./...`、`golangci-lint fmt --diff`、`golangci-lint run --new-from-rev=df29096 ./...`、`pnpm --dir web qa`（含 i18n AST 守卫）、`pnpm --dir web build` 全部通过。
