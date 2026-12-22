# 任务页来源按需可配置化：默认聚焦内置任务，本地工作区与外部 Issue 源配置后才展示

## 1. 背景与现状问题

当前「任务 / 工作区」页同时承载三类来源分区：

1. **内置项目（`builtin`）**：Askify 原生可写的项目、路线图与任务管理（通用刚需）。
2. **本地工作区（`local`）**：只读观察本地 FernFlow / Trellis 仓库（附带 `Spec 体检`、`调用统计` 等强耦合子页签）。
3. **外部 Issues（`external`）**：只读同步 GitLab / Gitea / GitHub Issues（通过设置页 `TaskSourcesSection` 配置）。

对照现有代码，存在三个明显的开箱体验问题：

- **非必要分区硬露在外面**：`web/src/components/WorkspaceView.tsx` 中 `external` 已在 `externalWorkspaces.length === 0` 时隐藏，但 `local`（「本地工作区」）无论是否配置都无条件展示（会出现 `本地工作区 0`）；同时 `local` 绑定的 `Spec 体检`、`调用统计` 等概念对不使用 FernFlow/Trellis 的普通用户没有意义。
- **新用户零配置时入口反而消失**：`web/src/App.tsx` 中主导航的 `workspaces` 入口受 `workspaces.length > 0` 门控——若新用户既没配 `ASKIFY_WORKSPACES` 也没配外部源，且还没创建过内置项目，就根本看不到「任务」入口，无法开箱使用内置任务。
- **本地观察源缺少与外部源对等的可配置入口**：外部任务源已在 `SettingsView` → `TaskSourcesSection` 具备完整的配置/启停界面，但本地工作区（FernFlow/Trellis）仍偏向环境变量或 CLI 启动参数驱动，缺少统一、直观的按需开关与管理体验。

## 2. 目标与设计原则（类 Orca 按需接入模型）

核心理念：**默认只给通用刚需（内置任务），其他来源按需挂载——配置并启用后才在任务页露面，不加就不占视觉认知成本。**

1. **内置任务（`builtin`）常驻必选**
   - 左侧/顶栏「任务」入口默认**始终可见**（不再依赖 `workspaces.length > 0`）。
   - 零配置启动后，用户进入任务页直接落在内置项目/任务视角，可立即新建内置项目、路线图与任务；空态提供简洁的「新建项目 / 新建任务」引导。
2. **扩展来源统一按需显隐（未配置不展示）**
   - **本地工作区观察源（FernFlow / Trellis）**：仅当存在至少 1 个已启用/已同步的本地工作区（来自设置页配置、环境变量 `ASKIFY_WORKSPACES` 或远端 `askify workspace sync`）时，任务页才显示「本地工作区」分区及其专属子页签（`Spec 体检` / `调用统计`）。
   - **外部 Issue 源（GitLab / Gitea / GitHub）**：仅当存在至少 1 个已启用的外部任务源时，任务页才显示「外部 Issues」分区；全部停用或删除后自动隐藏，并平滑回退到可用分区（优先 `builtin`）。
   - **后续新增适配器遵循同一契约**：任何新接入的任务来源（如 Jira / Linear / 飞书 / DSH 等）默认不展示，显式添加后才出现在任务页。
3. **单分区自适应降噪**
   - 当任务页仅有 `builtin` 1 个活跃分区时，**自动隐藏**顶部分区切换胶囊（`本地工作区 / 内置项目 / 外部 Issues`），让界面保持清爽、无多余层级。
   - 在任务页顶部右侧或空态角落提供一个克制的轻量入口（例如「+ 任务来源」或「管理来源」按钮），一键跳转到设置页的「任务来源」配置区，方便进阶用户发现与开启本地工作区或外部 Issue 源。
4. **设置页统一「任务来源」配置面**
   - 将现有「外部任务源（GitLab / Gitea / GitHub）」与「本地工作区（FernFlow / Trellis）」整合到设置页同一「任务来源 / 扩展集成」分区下管理：
     - **内置项目（核心）**：常驻启用，不可移除（可展示简要说明）。
     - **本地工作区（FernFlow / Trellis）**：支持按需添加/移除本地目录路径或启用/停用观察器；若服务端通过环境变量 `ASKIFY_WORKSPACES` 或 CLI 远端推送自动挂载，则自动识别为已启用状态并标注来源（只读标识或支持前端隐藏开关）。
     - **外部 Issue 源（GitLab / Gitea / GitHub）**：复用并整理现有 `TaskSourcesSection` 的新增、编辑、启停、手动同步与删除能力。
5. **向后兼容与路由回退**
   - 已有老用户若已配置 `ASKIFY_WORKSPACES`、已有远端同步的本地工作区，或已启用外部 `task_sources`，升级后保持原分区立即可见，无感知迁移。
   - 若用户通过历史书签/深链（如 `?ws=...` 或持久化 `localStorage`）指向了一个已被禁用或移除的分区/工作区，前端自动安全回退到 `builtin` 分区，不出现空白页或报错。
   - 与 `12-22-sidebar-nav-ia-and-naming` 保持命名协同（任务页主导航命名与分区文案统一维护在 `zh-CN` / `en` 双语词条中）。

## 3. 范围拆解

### 后端 / 配置层（`internal/core`、`internal/server`、`internal/adapters/workspace`）
- 盘点 `config.json` 中 `workspaces`（本地目录配置）与 `task_sources` 的持久化结构，补充/确认本地工作区观察源的启停与配置 API（兼容只读环境变量 `ASKIFY_WORKSPACES` 与远端推送 `workspace sync` 两条链路）。
- `/api/workspaces` 返回的工作区元数据明确区分来源与可管理状态（如 `builtin` / `local-env` / `local-config` / `local-sync` / `external`），便于前端精确判断是否显示分区及在设置页展示来源标签。

### 前端 UI（`web/src/App.tsx`、`web/src/components/WorkspaceView.tsx`、`web/src/components/SettingsView.tsx`、`web/src/components/TaskSourcesSection.tsx`）
- 解除 `App.tsx` 中任务页入口对 `workspaces.length > 0` 的隐藏限制，确保内置任务入口始终可达。
- 改造 `WorkspaceView.tsx` 分区可见性逻辑：
  - `visiblePartitions` 仅包含 `builtin` + 非空且已启用的 `local` / `external`；
  - `visiblePartitions.length <= 1` 时隐藏分区切换条，默认直接聚焦 `builtin`；
  - 提供轻量的「配置任务来源」跳转至设置页对应区块；
  - `effectivePartition` 在当前记忆分区不可用时自动回退至 `builtin`。
- 升级设置页任务来源管理区域，统一收纳本地工作区（FernFlow/Trellis）与外部 Issue 源的添加/启停操作，并补齐中英文 i18n 文案。

## 4. 验收标准

- [x] **零配置新用户**：全新数据目录启动 `askify serve`（未设 `ASKIFY_WORKSPACES`、无 `task_sources`），左侧导航仍可见「任务」入口；进入后直接显示内置任务视图，**不出现**「本地工作区 0」「外部 Issues」「Spec 体检」「调用统计」等未配置元素，且分区切换条自动隐藏。
- [x] **按需添加本地工作区**：在设置页添加本地工作区（或通过 `ASKIFY_WORKSPACES` / `askify workspace sync` 接入）后，任务页自动出现「本地工作区」分区及对应工作区内容；移除或停用全部本地工作区后，该分区自动消失并平滑回退到内置项目。
- [x] **按需启停外部 Issue 源**：在设置页新增并启用 GitLab/Gitea/GitHub 任务源后，任务页出现「外部 Issues」分区；全部停用或删除后该分区自动隐藏。
- [x] **老用户兼容与深链回退**：已有本地工作区或外部任务源的配置升级后无缝保留；访问指向已禁用/不存在工作区的深链或旧本地缓存时，自动回退到内置分区且无控制台报错。
- [x] **双语与回归验证**：新增/修改 UI 文案通过 `zh-CN` / `en` i18n 一致性测试；补充前端单测（分区显隐与回退逻辑）及至少 1 条 Playwright E2E 回归用例覆盖「零配置隐藏扩展分区 → 配置后显示」。

## 5. 实际交付与验证记录

- **后端与配置层**：
  - `internal/core/config.go`：允许显式空数组 `"workspaces": []` 覆盖清空已持久化的本地工作区挂载。
  - `internal/adapters/workspace/{types.go,store.go,discovery.go}`：新增 `Mounts()` / `SetMounts()` 与移除裁剪逻辑（保留 `builtin`/`remote`/`external` 投影），支持动态新增挂载自动进入后台定时增量同步。
  - `internal/adapters/tasksource/manager.go`：新增 `DisabledWorkspaceIDs()`，配合 `internal/server/workspaces.go` 的 `visibleWorkspaces()` 在停用外部任务源时即时从 `/api/workspaces` 隐藏（同时保留 SQLite 投影缓存便于秒级重新启用）。
  - `internal/server/{routes.go,server.go,workspaces.go,task_sources.go}`、`cmd/askify/main.go`、`internal/desktop/runtime.go`：新增 `GET/PUT /api/workspaces/mounts` 与 `DELETE /api/workspaces/{id}`（仅允许删除 `remote` 远端同步工作区），外部源 `PUT /api/task-sources/{id}` 广播 `workspace.updated` SSE，并接线 `OnWorkspacesSave` 与 `WorkspacesFromEnv`。
  - `internal/server/workspaces_mounts_test.go`：补充本地挂载 CRUD、远端同步删除保护与外部源停用隐藏单测。
- **前端与 E2E**：
  - `web/src/lib/{types.ts,api.ts,workspace.ts,workspace.test.ts}`：默认分区切换为 `builtin`，新增 `resolveVisiblePartitions` / `resolveEffectivePartition` 与 14 条单测。
  - `web/src/App.tsx` & `web/src/components/{WorkspaceView.tsx,SettingsView.tsx,TaskSourcesSection.tsx}`：常驻任务导航入口；单分区自动隐藏分区切换胶囊并提供「任务来源 / 配置更多任务源」跳转至设置 `#sec-task-sources`；统一内置核心说明 + 本地工作区挂载管理 + 外部 Issue 源管理；失效深链与本地缓存安全回退到 `builtin`。
  - `web/src/i18n/locales/{zh-CN.json,en.json}`：同步中英双语词条并通过零硬编码中文校验。
  - `web/e2e/configurable-task-sources.spec.ts`：新增 Playwright E2E 回归验证零配置默认态 → 添加本地工作区显现分区 → 移除后自动隐藏回退闭环。
- **验证命令与结果**：
  - `golangci-lint fmt --diff`（本次改动文件）：无 diff；`golangci-lint run --new-from-rev=origin/main ./internal/adapters/tasksource ./internal/adapters/workspace ./internal/core ./internal/desktop ./internal/server`：`0 issues.`
  - `go test -race ./internal/adapters/tasksource ./internal/adapters/workspace ./internal/core ./internal/desktop ./internal/server ./cmd/askify`：全部通过
  - `(cd desktop && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...)`：通过
  - `(cd web && pnpm exec biome check ... && pnpm typecheck && pnpm test)`：Biome 0 问题、TypeScript 0 错误、28 个测试文件 123 条测试全部通过
  - `(cd web && ASKIFY_E2E_REBUILD_WEB=1 pnpm test:e2e)`：5/5 全部通过
  - `task.py spec match`：`matched: []`，无规范冲突或待更新项
