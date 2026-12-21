# 多 Agent 协作编排与基于 Inbox 的身份化消息总线（类 Orca 编排）

## 状态与定位

- **状态**：`planning`（远期规划，归属 `v0-workbench` → `v1-0-team-collab`，放后面讨论）
- **前置依赖**：`12-21-multi-user-team-mode`（多用户与团队身份系统）
- **核心定位**：不另起炉灶造一套重型框架，而是把 `agent-bench` 现有的 **Inbox 队列 + 异步等待/回传 + SSE 事件流** 自然演化为类似 Orca 的轻量多 Agent 编排与协作总线。

## 背景与灵感

`agent-bench` 现有的 Inbox 机制（提交请求 → 路由/排队 → 审阅/答复 → 唤醒等待方）在结构上天然等价于**异步消息队列 + 审阅仲裁点**：

1. **人 ↔ Agent 协作（当前 v0.2–v0.4）**：由 Agent 投递到人类审阅台的 Inbox，人类通过桌面浮窗或主工作台回复后唤醒 Agent。
2. **Agent ↔ Agent 协作（远期 v1.0）**：在用户与身份体系落地之后，为每个接入的 Agent 实例自动绑定身份（例如 `agent_id` / `role` / `session_key` / 归属用户与工作区），就可以把同一套 Inbox 路由推广到 **Agent 之间互发消息、任务接力与编排调度**。

## 远期构想方向（待后续展开讨论）

1. **Agent 自动身份绑定**
   - 依托 `12-21-multi-user-team-mode` 的账号与凭证体系，每个 Agent 启动或连接时自动注册/绑定独立身份（携带所属用户、项目/工作区、能力标签与在线状态）。
   - 保持单人/零配置模式下的向后兼容：不开启多用户时零负担。
2. **基于 Inbox 的 Agent 间消息与派工**
   - 复用统一的 Item / Inbox 模型支持 `Agent → Agent` 定向投递、广播订阅或角色池认领（类似 Orca 的多 Agent 槽位与任务分发）。
   - 支持同步/异步 `wait`、`collect` 批量回收与超时回退（无人/无 Agent 响应时升级到人类审阅或按策略兜底）。
3. **人在回路（Human-in-the-Loop）仲裁与观测**
   - 人类可在 `agent-bench` 主工作台实时旁观多 Agent 间的消息流与任务接力链路，并在关键检查点（或冲突时）一键介入拍板、打断或改派。
4. **编排原语与生态协同**
   - 与 `12-21-dsh-ecosystem-and-plugin-reuse`、`12-21-orca-sidebar-panel-plugin` 的事件总线保持语义对齐，便于把 Claude / Codex / DSH / Orca 等不同来源的 Agent 纳入同一协作网络。

## 关键边界与待讨论取舍

- **「常驻 Agent 通信总线」 vs 「主动拉起 Agent CLI」**：
  - 若 `agent-bench` **不负责启动/拉起**外部 Agent CLI 进程，它的核心价值是面向**已在运行的常驻 Agent** 提供异步 Inbox 通信总线、状态可观测性与人在回路仲裁，轻量且与宿主解耦。
  - 若扩展为由 `agent-bench` 按 prompt 自动拉起并调度 Agent CLI，则与 Orca 的核心职责高度重叠（「把 Orca 的活干了」），目前判断**大概率没必要在 `agent-bench` 内重复做进程拉起与会话宿主**，待后续真正立项时再专项评审是否严格限定为纯消息总线与审阅仲裁层。

## 当前决策

- 先沉淀进路线图 `v1-0-team-collab` 末尾作为远期协作演进方向，等 v0.3/v0.4 与用户身份系统成熟后再专项出设计方案与交互原型。
