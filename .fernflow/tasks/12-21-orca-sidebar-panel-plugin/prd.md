# Orca 侧边栏面板插件接入 agent-bench（任务/路线图聚合与一键派活）

## 1. 背景与定位

调研 Orca CLI 与插件能力后确认：
- Orca 原生内置的 Issue/Review 源是固定白名单（GitHub / GitLab / Linear / Jira），未对外开放自定义 Tracker/Issue Provider 扩展点；
- 但 Orca 原生支持完整的 **Plugin 体系**（`orca plugin create --template worker-panel` + `orca-plugin-authoring` skill），允许开发者在 Orca 侧边栏提供独立交互面板与 TypeScript Node worker。

因此，与其强行模拟外部 Issue 平台接入 Orca 原生任务流，不如封装一层薄薄的 **Orca 侧边栏面板插件**，直接复用 `agent-bench` 的只读 API（多源任务、路线图与待办 Ask），让开发者在 Orca 窗口内零切换完成「看任务 → 看路线图 → 派活给 worktree / Agent」闭环。

## 2. 核心场景与能力设想

1. **侧边栏聚合视图（只读）**：
   - 在 Orca 侧边栏面板展示 `agent-bench` 当前工作区的待办 Ask、多源任务（FernFlow + GitLab/Gitea/GitHub）与路线图进度；
   - 复用 `agent-bench` 服务端筛选与偏好配置，避免在 Orca 内重复配置多平台 Token。
2. **Orca 原生动作桥接（薄层交互）**：
   - 点击某条任务 / 里程碑项，支持一键调用 Orca 能力：新建/切换对应 worktree、启动指定 Agent 会话并注入任务上下文提示词；
   - 若任务带 `external_ref`（GitHub/GitLab Issue URL），自动调用 `orca reference add` 挂到新建的 worktree 上。
3. **待办 Ask 轻提醒**：
   - 侧边栏顶部展示当前待回复 Ask 计数，点击可直达 `agent-bench` 居中弹窗或内嵌审阅视图。

## 3. 边界与依赖

- **前置依赖**：建议在 `v0.3` 的 `agent-bench` Roadmap 视图与统一 Artifact 中心稳定后启动，避免 API 契约频繁变动。
- **边界原则**：插件仅做薄 UI 壳 + Orca 动作桥接，不在插件内复制多源抓取逻辑，保持 `agent-bench` 为单一聚合数据源。

## 4. 验收标准（待正式开工前确认）

- [ ] 通过 `orca plugin check` 与 `orca plugin test` 校验，具备最小权限清单。
- [ ] 可在 Orca 侧边栏查看 `agent-bench` 多源任务与路线图，并支持基础状态/来源筛选。
- [ ] 支持选中任务一键派发到 Orca worktree / 终端 Agent，并自动附带任务上下文。
