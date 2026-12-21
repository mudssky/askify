# 内置原生任务、路线图与里程碑系统（开放给 Agent 自主创建与多 Agent 协作）

## 状态与定位

- **状态**：`planning`（远期规划，归属 `v0-workbench` → `v1-0-team-collab`，放后面专项讨论）
- **核心定位**：在保留既有「本地 FernFlow/Trellis 只读采集」与「外部 GitLab/GitHub/Gitea 只读聚合」边界的同时，于 `agent-bench` 平台内部新增一套**原生可写的 Task / Roadmap / Milestone 系统**，彻底脱离外部平台与本地文件采集限制，让用户与多 Agent 能够直接通过统一 API / CLI 在平台上创建任务、拆解里程碑、绑定 Ask 与产物并开展协同。

## 背景与动机

目前 `agent-bench` 的任务与路线图数据源都遵循「只读投影」模式：
- 本地仓库依赖 `.fernflow/` / `.trellis/` 磁盘扫描与跨机 sync；
- 外部仓库依赖 GitLab / GitHub / Gitea 只读拉取，不反写外部平台。

当进入多 Agent 协作编排（`12-21-multi-agent-inbox-orchestration`）或跨项目/非 Git 场景时，会遇到明显缺口：
1. **Agent 无法直接新建与流转任务**：没有接入外部 Issue 平台或本地 FernFlow 目录的 Agent，无法自主创建子任务、认领状态或更新进度；
2. **路线图与里程碑缺少在线开放入口**：希望无需手动改仓库 JSON/MD 文件，也能直接在 `agent-bench` 中创建与维护 Roadmap / Milestone，并向 Agent 开放读写能力；
3. **外部开源用户开箱即用**：不强依赖 FernFlow Skill，安装 `agent-bench` 即可直接拥有一套「任务 + 路线图 + 审阅 Ask + 产物库」完整工作台。

## 初步规划边界（待后续讨论）

1. **三类工作区源共存，职责严格隔离**
   - **内置原生源（Built-in Writable）**：由 `agent-bench` SQLite 直接持久化管理，支持完整 CRUD（创建/编辑/状态流转/归档/依赖关系/Roadmap 与 Milestone 维护），对人类 UI 与已授权 Agent API/CLI 全面开放；
   - **本地采集源（FernFlow/Trellis Read-Only Projection）**：继续保持磁盘只读投影，不反写用户代码仓；
   - **外部平台源（GitLab/GitHub/Gitea Read-Only Projection）**：继续保持只读聚合，写操作留给原生平台或各自 CLI。
2. **统一前端体验与双向闭环**
   - 内置原生任务与路线图复用现有的任务看板、多维筛选、Roadmap 大纲/看板双视图，并在 UI 中提供轻量的新建/编辑/拖拽流转入口；
   - 天然与 `12-21-task-ask-artifact-binding-and-versioning`、`12-21-multi-agent-inbox-orchestration` 贯通：Agent 建任务 → 发 Ask 审阅 → 推产物版本 → 派给下一个 Agent 接力。
3. **开放接口与权限护栏**
   - 提供标准 REST API 与 `abench task / roadmap / milestone` 子命令（JSON 输入输出），方便任何 Harness（Claude / Codex / DSH / Orca）零门槛接入；
   - 配合 `12-21-multi-user-team-mode` 区分操作人身份（人类 vs 指定 Agent），记录完整审计变更历史。

## 待后续讨论项

1. 内置任务是否需要支持导出/双向同步回 `.fernflow/` 仓库，还是保持为独立的平台原生工作区？
2. 内置任务的编辑体验做到哪一层最合适（克制轻量表单 vs 完整项目管理），避免把 `agent-bench` 做成臃肿的 Jira？
3. 与 `12-21-multi-agent-inbox-orchestration` 的联动方式：任务指派/状态变更是否自动触发对应 Agent 的 Inbox 唤醒？
