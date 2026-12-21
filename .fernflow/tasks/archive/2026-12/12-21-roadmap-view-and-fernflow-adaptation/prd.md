# 工作区路线图（Roadmap）视图适配：本地 FernFlow Roadmap 与外部 Milestone 自动聚合

## 1. 背景与目标

FernFlow 已落地语言无关的 `roadmap-v1` 契约（`.fernflow/roadmaps/<slug>/{roadmap.json,roadmap.md}`）及 `task.json` 上的 `meta.fernflow.{roadmap,milestone,checkpoint,external_ref}` 关联字段。与此同时，`agent-bench` 的多源任务看板已经把 GitLab / Gitea / GitHub Issues 的 `Milestone` 同步进统一 `TaskNode` 模型。

本任务目标是在 `agent-bench` 中补齐**统一只读路线图视图**，让开发者在同一个工作区界面里既能看清本地 FernFlow 演进路线（含历史归档基线与里程碑验收检查点），也能把外部平台的 Milestone 自动投影聚合进来，彻底摆脱 GitLab 原生看板筛选与版本总览难用的痛点。

## 2. 已确认决策

1. **信息架构入口（1 → A）**：在 `WorkspaceView` 中新增同级子页签 **「路线图（Roadmap）」**，与现有的 `任务 / 规范 / 动态` 并列，不额外增加顶层主导航。
2. **数据源范围（2 → A）**：
   - **本地源（FernFlow）**：解析 `.fernflow/roadmaps/<slug>/{roadmap.json,roadmap.md}`，识别 `naming`、`checkpoint_policy`、`milestones[]`、历史归档基线任务（只读挂载）以及 `roadmap.md` 按 `## <milestone_id>` 锚定的里程碑说明；同时解析任务上的 `meta.fernflow.{roadmap,milestone,checkpoint,external_ref}`。
   - **外部源（GitLab / Gitea / GitHub）**：阶段一直接复用已有 `TaskNode.Milestone` 做自动分组聚合，投影成只读路线图卡片/里程碑（零新增外部 Milestone API 轮询，保持只读不反写边界）。
3. **布局方案（已通过原型 `prototype-l-roadmap-views.html` 评审定稿）**：
   - **默认主视图采用方案 C（左栏里程碑大纲 + 右栏工作台）**：左侧紧凑导航本地 FernFlow 与外部 Milestone 投影，右侧集中展示当前里程碑的 `roadmap.md` 设计取舍、批跑计划与关联任务列表，空间利用率最高且零横向滚动；
   - **右上角提供轻量 2 态视图切换：`大纲（C） | 看板（B）`**（持久化偏好），需要横向鸟瞰多个版本/周期范围与体量时可一键切到方案 B（横向多列看板），两套视图 100% 共用同一数据源与 `TaskDetail` 抽屉；
   - **与「任务」子页签联动打通**：本地 FernFlow 任务的 `meta.fernflow.milestone` 统一映射进 `TaskNode.Milestone`，在「任务」子页签同步露出 Milestone 徽章并支持按 Milestone 筛选；在「路线图」页签查看任意里程碑时支持一键跳转到「任务」页签并自动带上该 Milestone 筛选条件。
   - **阶段二预留**：数据模型预留 `due_date` / `description` / 空里程碑占位字段，后续按需扩展外部 GitLab / GitHub / Gitea Milestone 元数据拉取，不破坏现有契约。

## 3. 拟落地改动范围（待原型定稿后细化）

- **Go 适配层（`internal/adapters/workspace/`）**：
  - 新增 `roadmaps.go` 解析 `.fernflow/roadmaps/<slug>/{roadmap.json,roadmap.md}`，按 `## <milestone_id>` 提取里程碑正文摘要；
  - 扩展 `tasks.go` 中 `rawTaskMetaFernflow`，读取 `roadmap`、`milestone`、`checkpoint`、`external_ref` 并映射到 `TaskNode`；
  - 扩展 `SyncPayload` / `WorkspaceSnapshot` 与只读 API，让本机与远端同步的仓库都能展示路线图；
  - 新增外部源按 `TaskNode.Milestone` 自动投影为只读虚拟 Roadmap 的聚合器（前端或后端纯函数，单一数据源）。
- **Web 前端（`web/src/components/WorkspaceView.tsx` 等）**：
  - 在 `WorkspaceView` 顶部子页签栏新增 **「路线图」**（带里程碑计数）；
  - 实现定稿后的路线图视图组件，支持按来源（全部 / FernFlow / GitLab / Gitea / GitHub）、状态与关键词过滤；
  - 点击路线图中的任意任务直接打开现有 `TaskDetail` 抽屉，保持同一对象多入口一致；
  - 清晰呈现进度条、归档基线徽章、Checkpoint 检查点标识与外部 Issue 跳转链接。

## 4. 验收标准

- [x] 交互式原型 `docs/prototypes/prototype-l-roadmap-views.html` 评审定稿，选定最终布局（默认方案 C · 左栏大纲 + 右栏工作台，支持右上角切换方案 B · 横向多列看板）。
- [x] `agent-bench` 自身的 `.fernflow/roadmaps/v0-workbench/` 能够在工作区「路线图」页签中完整渲染（含 `v0-2-baseline` 归档基线与 `v0-3 / v0-4 / v1-0` 规划里程碑）。
- [x] 外部 GitLab / Gitea / GitHub 任务若携带 `Milestone`，自动按里程碑聚合展示且无重复计数（支持在「外部 Issues」分区独立切入「路线图」子页签）。
- [x] 点击路线图中的任务可打开现有任务详情抽屉，并支持一键跳往关联的外部 Issue 链接（只读，不反写外部平台），以及一键跳转到「任务看板」并自动按该 Milestone 筛选（归档基线自动切入已归档视图）。
- [x] 保持对旧版 `.trellis` 与无 `roadmaps/` 目录项目的 100% 向后兼容，空态友好引导。

## 5. 验证记录

- Go 后端单测与竞态检测：`go test -race ./...` 全包通过（新增 `internal/adapters/workspace/roadmap_test.go` 覆盖本地 FernFlow Roadmap 解析、历史归档基线挂载、增量防重复同步、`roadmap.md` 章节提取、外部源跨规则去重 Milestone 投影、任务按 `milestones` 过滤以及老 `.trellis` 兼容）。
- Web 前端验证：`pnpm test`（12 files / 56 tests，含 `workspace.test.ts` 新增里程碑筛选、持久化与路线图过滤单测）、`pnpm exec tsc --noEmit`、`pnpm build` 全部通过。

