# 工作区任务状态与归档实时跟踪

## Goal

在坚持「**单中心服务端 + 多机无状态 CLI（0 常驻守护进程）**」架构红线的前提下，让任意工作机上的 FernFlow / Trellis 任务状态变更或归档动作通过**事件驱动增量推送**秒级同步到中心 `agent-bench` 服务端，并经由 SSE 主动刷新所有已打开的 WebUI 与桌面端看板，同时在多机检出同一仓库时合并视图且防止未拉取代码的旧机器回退新状态。

## Confirmed Decisions

1. **同步范式：事件驱动为主（拒绝重监听）**
   - 不在服务端把本地目录轮询作为主架构假设（`--workspace` 同机挂载仅作为可选特例保留）；
   - 不在工作机常驻后台目录监听守护进程，也不在桌面端引入重监听；
   - 由工作机在真实发生任务变更的时机通过轻量 `abench workspace sync` 推送增量，中心服落盘后通过 SSE 实时广播刷新前端。
2. **多机同仓策略：策略 A（按仓库逻辑标识合并 + 来源主机标注 + 防旧状态回退）**
   - 同一逻辑工作区在多台机器检出并推送时合并展示为同一工作区卡片，记录最近同步的 `source_host` 与 `last_synced_at`；
   - 服务端在事务落盘时保护单任务不被另一台未同步/更旧的机器回退状态或误删已归档任务。

## Current State & Root Causes (Verified)

1. `internal/core/types.go` 的 SSE `EventType` 仅有 `item.created` / `item.updated` / `mode.changed`；`POST /api/workspaces/sync`（`internal/server/workspaces.go`）在 `SyncRemote` / `SyncLocal` 落盘后不会广播工作区刷新事件。
2. `web/src/components/WorkspaceView.tsx` 不会响应 SSE 自动静默刷新，必须手动点击「增量同步」或刷新页面才能看到新状态。
3. `cmd/abench/workspace.go` 已有按内容 SHA-256 增量推送的 `abench workspace sync`，但缺少面向 hook/脚本自动调用的 `--quiet`、`--debounce` / 轻量快速退出、自动向上查找工作区根、以及一键生成/安装事件钩子（Agent 宿主 `PostToolUse` hook、Git `post-commit`/`post-merge` hook）的能力；`abench ask` / `push` 也未支持顺手异步触发同步。
4. `internal/adapters/workspace/discovery.go` 当前仅按目录名/相对路径生成 `workspace.id`，同一仓库在不同机器若目录名或挂载名不同会分裂为两个工作区；`internal/adapters/workspace/store.go` 的 `ApplySync` 直接按传入列表删除/覆盖 `ws_tasks`，在多机并发推送且某台机器未 `git pull` 时存在旧机器把已归档任务删掉并复活旧活跃记录的风险。

## Scope

### 1. 中心服务端：变更广播与策略 A 多机合并护栏（`internal/core/`、`internal/adapters/workspace/`、`internal/server/`）
- **SSE 事件广播**：
  - `internal/core/types.go` 新增 `EventWorkspaceUpdated`（`workspace.updated`），载荷仅含变更的工作区 ID 列表与汇总变更计数（不携带文档正文或私有路径）。
  - `internal/server/workspaces.go`（`SyncRemote` 与 `SyncLocal`）以及后台兜底同步在**实际产生增量变更**时统一通过 `core.Bus` 广播 `workspace.updated`；无变更的空同步不广播。
- **策略 A — 工作区逻辑标识归一化**：
  - 扫描工作区时优先采集脱敏后的 Git 规范化远端标识（如 `repo_key`，统一剥离协议/端口/鉴权用户信息与 `.git` 后缀，仅存脱敏仓库定位符，不落私密凭据），并在 `ws_workspaces` 增加 `repo_key` 字段。
  - `ApplySync` 优先按显式 `--id` / 已有 `id` 或 `repo_key` 命中同一逻辑工作区进行合并，避免同一仓库在多机因检出目录名不同而出现重复工作区卡片；非 Git 目录保持原 `id` 规则兼容。
- **策略 A — 跨机单任务防回退护栏**：
  - `ws_tasks` 记录 `source_host`（最后写入该任务的主机），区分「同机同步」与「跨机同步」：
    - **同机同步**（`incoming.source_host == existing.source_host`）：完全信任本机磁盘状态，支持正常状态回改、删除与 `task restore` 恢复归档。
    - **跨机同步**（`incoming.source_host != existing.source_host`）：
      - Upsert 时，若传入任务的 `mtime_ns` 严格早于库内已存同任务的 `mtime_ns`，跳过覆盖（避免旧机回退新状态）；若同 `dir_name` 已被另一主机以更新的 `mtime_ns` 归档（`archived=1`），拒绝把旧活跃记录复活；
      - Delete 时，仅当库内记录的 `source_host` 与本次一致、或本次批次中同时包含同一 `dir_name` 的更新态（如从活跃迁入 `archive/YYYY-MM/<dir>`）时才删除旧行；避免未 `git pull` 的旧机器把另一台机器新创建或刚归档的任务误删。

### 2. 前端与桌面端：SSE 无感自动刷新（`web/src/`）
- `web/src/App.tsx` 的 `/api/events` SSE 监听器处理 `workspace.updated`，带 300–500ms 防抖递增 `workspaceVersion`（同步更新侧栏工作区列表摘要）。
- `web/src/components/WorkspaceView.tsx` 响应 `workspaceVersion` 变化时静默重新拉取当前工作区的概览、活跃任务（看板/列表）与归档列表，**保持当前选中的工作区、筛选器、搜索词及已打开的文档抽屉状态不重置**。
- 严守 `AGENTS.md` 红线：前端保持 0 Wails JS 绑定，桌面端通过现有回环网关自动享有同一套 SSE 刷新能力。

### 3. 工作机侧：事件驱动低侵入 CLI 同步与钩子集成（`cmd/abench/`）
- 增强 `abench workspace sync`：
  - 新增 `--quiet`（无变更或成功时静默无输出，便于后台 hook 调用）；
  - 新增 `--id <workspace-id>`（显式指定逻辑工作区 ID，覆盖自动推导）；
  - 自动从当前目录向上查找最近的 `.fernflow` / `.trellis` 根（当未传路径且当前在子目录时，与 `--no-sub` 配合精准秒级单仓同步，不扫无关兄弟仓）；
  - 当检测到全部文件与服务端哈希一致且无删除时，**直接跳过 POST 上传**（0 字节写请求，减少无效网络往返）。
- 提供即用型事件触发能力（不强绑单一框架、零常驻守护进程）：
  - `abench workspace hook-snippet`（或 `abench guide` 附带）：一键输出两类极简异步触发片段，全部采用后台静默执行、超时保护、失败绝不阻塞主流程：
    1. **编码 Agent 宿主 `PostToolUse` Hook**（如 Claude Code 识别 `task.py` 的 `create`/`update`/`archive`/`restore`/`link` 写操作后，异步跑 `abench workspace sync --quiet` — 未 commit 即可 1–2 秒内刷新看板）；
    2. **Git Hook（`post-commit` / `post-merge` / `post-checkout`）**（框架无关兜底，切分支、合并或提交任务变动后自动推给中心服）。
  - 可选配置开关（`sync_on_push` 或同类配置项，默认关闭或可按需启用）：在 `abench ask` / `abench push` 时顺手异步捎带当前工作区增量同步。

## Non-Goals (Out of Scope)

- 不在工作机引入任何后台常驻守护进程或目录 watcher（`--watch` / 桌面端监听均排除）。
- 不改造服务端本地挂载为高频轮询（同机挂载仅保留现有 `SyncLocal` 与落盘后发 `workspace.updated` 的顺带受益）。
- 不修改 FernFlow 核心源码或反写 `.fernflow/` / `.trellis/` 文件（保持完全解耦与只读红线）。

## Key Trade-offs

- **事件驱动（Agent Hook + Git Hook）vs 常驻文件监听**：事件驱动严格遵守「0 常驻进程」原则、零后台内存/CPU 占用、跨 Linux/macOS/Windows 行为一致；代价是纯手工在编辑器里改完 `task.json` 且既未调用 Agent 也未 `git commit` 时不会即时推送，此时可手工点「增量同步」或跑一次 `abench workspace sync` 兜底。
- **跨机防回退以 `source_host` + `mtime_ns` + 归档迁移配对为依据**：不依赖外部时钟同步服务，也无需引入复杂 CRDT；同机操作 100% 即时生效（含误操作删除与 `task restore`），跨机仅拦截明显陈旧的覆盖与误删。

## Verification & Acceptance Criteria

- **Go 单元测试**：`go test -count=1 -race ./internal/adapters/workspace ./internal/server ./cmd/abench`
  - [x] `SyncRemote` / `SyncLocal` 产生任务状态变更或归档时广播 `workspace.updated` SSE 事件；无变更同步不广播；
  - [x] 两台不同 `source_host` 同步同一 `repo_key`（即使本地目录名不同）时正确合并为同一工作区并更新 `source_host` / `last_synced_at`；
  - [x] 跨机防回退单测：主机 A 将任务归档或更新为 `completed`（较新 `mtime_ns`）后，未拉代码的旧主机 B 推送旧快照时，不删除主机 A 的归档记录、也不把旧活跃任务复活或回退状态；
  - [x] 同机单测：同一主机执行归档、`task restore`（归档恢复为活跃）或删除草稿任务时均正常立即生效；
  - [x] `abench workspace sync --quiet` 在无变更时跳过 POST 上传且静默返回退出码 0；在子目录运行时能向上定位最近工作区根。
- **前端测试与构建**：`cd web && pnpm test && pnpm build`
  - [x] SSE 收到 `workspace.updated` 后按防抖触发静默刷新，且保持当前工作区、筛选条件与文档抽屉不重置。
- **开源卫生与端到端验证**：
  - [x] `repo_key` 严格脱敏（不含 token/user/密码），仓库扫描无私有主机名或个人路径泄漏；
  - [x] 实测：在工作机触发一次 `abench workspace sync`（模拟任务改状态与归档），打开的 WebUI / 桌面端看板无需手动刷新即自动更新。

## Delivery & Verification Record

- **本地提交（`agents/agent-bench`，未推送远端）**：
  - `0c421ab` `feat(workspace,server): 新增 workspace.updated SSE 广播与多机同仓策略 A 合并护栏`
  - `aea3bde` `feat(cli): 增强 abench workspace sync 无变更跳过、向上定位与 hook-snippet 模板`
  - `8cf1330` `feat(web): 接入 workspace.updated SSE 防抖静默刷新工作区看板与任务树`
- **验证证据**：
  - `cd web && pnpm test && pnpm build`：2 个测试文件、13 个用例全部通过（含 `shouldRefreshWorkspace`），TypeScript 与 Vite 构建通过；
  - `go test -count=1 -race -timeout 60s ./...`：全仓 8 个 Go 包全部通过（含 `internal/adapters/workspace/live_tracking_test.go`、`TestWorkspaceSyncBroadcastsSSEOnlyOnChange`、`TestCLIWorkspaceLiveTrackingFeatures`）；
  - `make build && make desktop-win`：主二进制 `abench` 与 Windows 桌面壳 `dist/agent-bench-desktop-windows-amd64.exe` 均编译通过，根 `go.mod` 与 `web/src/` 零 Wails 依赖泄漏；
  - 开源卫生扫描：无私有 IP/主机名/绝对路径/凭据泄漏（仅 `README.md` 示例占位域名）；
  - 真实二进制端到端冒烟：临时 `abench serve` + `/api/events` SSE 流验证首次同步推送 `workspace.updated`、无变更 `--quiet` 同步输出为空且 0 新增 SSE、归档迁移后再次推送 `workspace.updated` 且 `overview` 实时变为 `active=0, archived=1`（`2026-12`）。
- **规范**：无需更新 — `task spec match --git-diff` 未命中工作区活跃规范；本改动属于 `agents/agent-bench` 独立子仓内的工作区事件驱动增量同步与 SSE 刷新机制，遵循其 `AGENTS.md` 单一控制面与零常驻守护进程边界，无跨仓复用规范新增或旧规范失效。
