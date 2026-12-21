# 任务看板多源接入与多维筛选：统一任务源抽象、GitLab Issue 接入与时间筛选

## Goal

将 `agent-bench` 的全局任务观测台演进为**可扩展的多源只读任务聚合看板**：建立与具体平台解耦的 `TaskProvider` 契约和可配置看板列/标签映射规则，先补齐全局看板的时间范围与多维多选筛选，再首批接入通用 GitLab Issues（默认拉取指派给我 + 我创建的），并按独立子任务后置扩展 Gitea 与 GitHub Issues。

## Confirmed Decisions

- **只读观测定位**：外部任务源采用「只读同步投影 + 抽屉阅读正文与评论 + 一键外链跳转原页面」，不向外部 Issue Tracker 反写状态，确保架构克制、零误操作风险（契约层保留未来可选写接口扩展余地）。
- **默认拉取范围**：外部 Issue 源默认支持全局合并拉取 **「指派给我（`assigned_to_me`）+ 我创建的（`created_by_me`）」** 并按外部 ID 去重，同时允许在配置中按需单选或附加限定 `projects` / `groups` / `filter_labels`。
- **看板列与标签映射完全配置驱动**：
  - 保留默认的跨源标准 4 列状态看板（`待办 / 规划中` · `进行中` · `阻塞 / 待审` · `已完成`），但每列对应的**匹配标签列表**与**可选自定义列/标签分组**均由配置驱动，不写死固定标签；
  - 额外支持「按自定义标签列分组」模式，方便直接按 GitLab/Gitea 标签（如 `bug / feat / ops`）横向展开看板列。
- **拆分 3 个独立可交付子任务**（全部归属 `agents/agent-bench`）：
  1. `12-20-task-board-model-and-filters`：多源任务数据底座（`ws_tasks` 扩展 + `TaskProvider` 接口 + 配置驱动状态/列映射）+ 全局任务看板时间筛选与多维多选组合筛选。
  2. `12-20-task-source-gitlab`（依赖 1）：通用 GitLab Issues Provider（兼容自托管 REST API v4，默认指派给我 + 我创建的，增量同步正文与评论）+ 统一设置页外部任务源管理。
  3. `12-20-task-source-gitea-github`（依赖 2，后置独立任务）：基于同一套 `TaskProvider` 与设置页源管理 UI 扩展 Gitea Issues 与 GitHub Issues。

## Shared Constraints

1. **开源卫生红线**：源码、默认配置、文档与单测严禁出现任何私有/公司 GitLab 或 Gitea 主机名、项目名或凭据；外部源 Token 仅持久化在服务端配置文件，HTTP 状态接口严禁回传明文 Token（仅返回 `has_token: true`）。
2. **单一控制面与零桌面绑定**：所有外部源同步与定时轮询均运行在中心 `abench serve` 进程内并投影至独立 `workspaces.db`（WAL），前端仅通过标准 HTTP + SSE 消费，不引入 Wails 绑定。
3. **保留多选筛选与清爽布局**：任务页筛选控件必须支持多选（状态、来源、优先级、标签等），已选条件摘要行放在主筛选行下方独立次行，不覆盖或挤占筛选栏。
4. **官方 SDK 优先与测试边界**：外部平台客户端优先采用官方持续维护的 Go SDK（GitLab 使用 `gitlab.com/gitlab-org/api/client-go/v3`，后置 Gitea/GitHub 分别使用 `code.gitea.io/sdk/gitea` 与 `github.com/google/go-github`），减少自维护协议与升级成本；通过 `WithBaseURL` + `httptest.Server` 完整覆盖分页、增量与异常分支；前端仅测筛选/时间/映射逻辑，不写纯样式或静态 DOM 测试。

## Verification Strategy

- 各子任务独立完成自身 `go -C agents/agent-bench test -race ./...`、`pnpm --dir agents/agent-bench/web test` 与生产构建验证。
- 子任务 1 + 2 完成后进行一次跨子项集成验收：同时展示本地 FernFlow/Trellis 仓库与真实自托管 GitLab Issue，验证全局聚合、时间范围筛选、多选标签/来源/状态筛选、自定义标签→看板列映射生效以及抽屉阅读正文/评论与跳转原链接。

## Acceptance Criteria

- [x] 子任务 `12-20-task-board-model-and-filters` 独立验收通过。
- [x] 子任务 `12-20-task-source-gitlab` 独立验收通过。
- [x] 跨子项集成核验：本地 FernFlow/Trellis 任务与 GitLab Issue 同屏全局展示，时间筛选、多维多选筛选与自定义看板列映射端到端无误。
- [x] 后置子任务 `12-20-task-source-gitea-github` 按需验收交付。

## Integration Progress (2026-12-20)

- **已归档子任务（2/3）**：`12-20-task-board-model-and-filters`、`12-20-task-source-gitlab`。
- **跨子项端到端核验**：
  - `agents/agent-bench` 本地提交 `929222e`..`8982fbe` 全量 `go test -count=1 -race ./...`、Vitest（39/39）、多端构建及开源卫生扫描均通过；
  - 自托管服务端（`agent-bench:local-8982fbe-233913`）、边缘采集节点（守护服务 `active`）与 macOS 桌面端（`0.2.0-dev-8982fbe-2341`）实机联调完成，本地 14 工作区（`__local__`）与外部 2 规则（`__external__`）分区展示、跨规则去重、仓库多选、GitLab 抽屉折叠块/表格排版与桌面外链唤起均已确认可用。
- **待按需推进**：后置子任务 `12-20-task-source-gitea-github` 保持 `planning`，待需要接入 Gitea / GitHub Issues 时再展开实施与父任务最终归档。
- **规范**：建议按需沉淀 — 工作区尚未初始化 `.fernflow/spec/`，本次无存量规范冲突，可复用约束已分别记录于上述两项子任务交付记录中。

## Final Integration & Closure (2026-12-21)

- **全部子任务已交付并归档（3/3）**：`12-20-task-board-model-and-filters`、`12-20-task-source-gitlab`、`12-20-task-source-gitea-github`。
- **三源跨子项集成验收**：
  - `agents/agent-bench` 本地提交 `5616410`、`9344379`、`6b0e6b5` 全量 Go（`-race`，9/9 包）、Vitest（40/40）、Vite 构建、Windows 桌面端交叉编译与开源卫生扫描全部通过；
  - 自托管服务端实机完成 GitLab + Gitea + GitHub 三源接入与本地工作区同屏聚合验证，来源筛选、仓库多选、失败进度条一键重试及正文/评论抽屉端到端无误。
- **规范复核**：`agents/agent-bench/.fernflow/spec` 未初始化（`updateSpec: ask`），无存量规范冲突；本次收尾不单方面新建规范目录，相关架构约定已沉淀在各子任务交付记录中。
