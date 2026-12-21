# 内置原生任务、路线图与里程碑系统（开放给 Agent 自主创建与多 Agent 协作）

## 状态与定位

- **状态**：`in_progress`（已由 `v1-0-team-collab` 提前至 `v0-3-review-and-roadmap`，作为 `12-21-task-ask-artifact-binding-and-versioning` 的 Schema 底座与前置任务）
- **核心定位**：在保留既有「本地 FernFlow/Trellis 只读采集」与「外部 GitLab/GitHub/Gitea 只读聚合」严格只读边界的同时，于 `agent-bench` 平台内部新增一套**原生可写的 Task / Roadmap / Milestone / Multi-Doc 系统**，让人类与任意 Agent（CLI / MCP / REST）无需依赖外部平台或本地仓库目录即可直接创建与流转任务、规划路线图、设置检查点并开展协作。

## 定稿 Schema 规范（v1）

### 1. 层级与工作区隔离
- 新增第三类工作区：`kind = "builtin"`，`source_mode = "builtin"`（与本地仓库 `local`、外部 Issues `external` 并列为前端第三个分区「内置项目」，全局 `__all__` 视角照常聚合，另增 `__builtin__` 聚合视角）。
- **只读护栏**：写操作（创建/编辑/状态流转/归档/文档修改/删除）仅对 `kind == "builtin"` 工作区生效；本地采集与外部 Sync 逻辑严格跳过 `source_mode = "builtin"`，绝不覆盖或误删原生数据。
- **显式建工作区**：`abench task create --ws <id>` 目标工作区不存在时默认显式报错（防 Agent 拼错名称产生幽灵工作区），可通过 `--auto-create-ws` 显式允许自动创建。

### 2. 核心对象定义

1. **`BuiltinWorkspace`**
   - `id`（slug，全局唯一）、`name`、`description`、`kind: "builtin"`、`created_at`、`updated_at`
2. **`BuiltinRoadmap`**
   - `id`（工作区内唯一 slug）、`workspace_id`、`title`、`description`、`status`（`active | completed | archived`）
   - `naming`（`version | phase | custom`）、`checkpoint_policy`（`task | milestone | release | manual`，默认 `milestone`）
   - `doc_markdown`（路线图说明正文，同步落入 `ws_docs` 供抽屉阅读）、`external_ref?`、`created_at`、`updated_at`
3. **`BuiltinMilestone`**
   - `id`（路线图内唯一 slug）、`roadmap_id`、`workspace_id`、`title`、`target_version`、`due_date`（`YYYY-MM-DD`）、`description`、`acceptance`
   - `status`（`planned | active | completed`）、`checkpoint`（`inherit | required | skip`，默认 `inherit`）、`is_baseline`、`sort_order`、`external_ref?`、`created_at`、`updated_at`
4. **`BuiltinTask`**
   - `id`（全局唯一流水号 `tsk-YYYYMMDD-NNN`）、`workspace_id`、`title`、`description`
   - `status`（6 态：`planning | in_progress | review | blocked | completed | cancelled`）+ 独立 `archived: bool`
   - `priority`（`P0 | P1 | P2 | P3`，默认 `P2`）
   - `roadmap_id`、`milestone_id`、`parent_id`、`depends_on[]`、`checkpoint`（`inherit | required | skip`，默认 `inherit`）
   - `effective_checkpoint`（计算只读字段：`required | none`，按 `Task > Milestone > Roadmap.checkpoint_policy` 三层规则推导）
   - `labels[]`、`creator`、`assignee`、`repos[]`、`branch`、`external_ref?`、`docs[]`、`created_at`、`updated_at`、`completed_at`
5. **`BuiltinTaskDoc`**（多文档）
   - `(task_id, path)` 联合唯一，支持 `prd.md`、`design.md`、`notes.md`、`acceptance.md` 等多篇命名 Markdown 文档
   - 落入 `ws_docs`（`kind = "task"`, `rel_path = "<task_id>/<doc_name>"`），无缝复用任务抽屉多 Tab 阅读，并支持在线编辑及 CLI/MCP 读写

### 3. 检查点（Checkpoint）三层推导规则
- 若 `task.checkpoint == "required"` → `effective_checkpoint = "required"`；若 `"skip"` → `"none"`。
- 否则回退到所属里程碑：若 `milestone.checkpoint == "required"` → 里程碑级检查点；若 `"skip"` → `"none"`。
- 否则回退到路线图 `checkpoint_policy`：
  - `task`：每个任务默认需要检查点验收；
  - `milestone`：每个非 baseline 里程碑需要检查点验收（单任务不强制，里程碑汇总停下）；
  - `release` / `manual`：默认不自动要求，仅当里程碑或任务显式标 `required` 时触发。

## 验收标准

- [x] SQLite 持久化层支持 Builtin Workspace / Roadmap / Milestone / Task / TaskDoc 完整 CRUD、全局唯一 `tsk-YYYYMMDD-NNN` 发号、`depends_on` 与三层 `checkpoint` 计算、只读保护（非 builtin 工作区拒绝写操作；本地/外部同步不触碰 builtin 数据）与单元测试。
- [x] REST API 完整暴露 `/api/builtin/workspaces`、`/api/builtin/workspaces/{ws}/roadmaps`、`/api/builtin/workspaces/{ws}/roadmaps/{rm}/milestones`、`/api/builtin/tasks` 及 `/docs` 接口，并实时广播 `workspace.updated` SSE 事件。
- [x] CLI 新增 `abench workspace create/list/delete`、`abench roadmap create/list/show/update/delete`、`abench milestone create/list/update/delete`、`abench task create/list/show/update/archive/delete` 与 `abench task doc set/get/list/rm`，配套 `abench guide task` 与 MCP 工具组。
- [x] Web 工作区页新增「内置项目」分区（与本地仓库/外部 Issues 并列），支持创建内置项目、新建/编辑任务、快捷改状态与归档、多文档在线增删改、新建/编辑路线图与里程碑（含 `checkpoint_policy` / `checkpoint` 标识）。
- [x] `go test -race ./...`、`pnpm test`、`tsc --noEmit`、`pnpm build` 全部通过。
