# DSH 生态接入与模块复用适配层

## 1. 背景与目标

随着 `agent-bench` 的能力从单点 Ask 审阅扩展到「多源任务看板 + 路线图可视化 + 富媒体并排对比 + 跨端通知 + 夸夸师/桌宠情绪反馈」，越来越多的 Agent Harness（以 DSH 及 Orca 等工作台为代表）希望以**薄插件、零侵入主对话区**的方式复用这些能力。

本任务的目标是：在 `agent-bench` 侧沉淀稳定、无 UI 耦合的**复用原语与桥接协议**，并规划面向 DSH（及同类多 profile Harness）的渐进式接入形态，避免每个宿主重复造轮子。

## 2. 模块复用分层设计（对外暴露的三类原语）

1. **轻量 SDK / CLI 协议层**：
   - 统一封装 `endpoint + token` 鉴权、`abench ask --json` 推送/等待回收、附件/对比图上传与任务状态查询；
   - 让外部插件（TypeScript / Go / Python）无需感知 SQLite、S3 直传或缓存细节，几行代码即可完成接入。
2. **统一事件总线（Notification & Emotion Event Stream）**：
   - 基于现有 WebSocket 事件流抽象结构化主题：`item.pending`（待审通知）、`item.answered`（人工拍板回执）、`agent.status`（完工/等待状态）、`emotion.trigger`（夸夸师/鼓励师情绪事件，含情境标签、台词与可选语音 URL）；
   - 通知插件、桌宠渲染器、侧栏面板均作为轻量“订阅者”消费事件，彻底解耦业务与表现层。
3. **可嵌入独立视图路由（Embeddable Views）**：
   - 提供精简顶栏的嵌入路由（如 `/embed/review`、`/embed/roadmap`、`/embed/tasks`），支持主题跟随与只读/操作参数；
   - 让 DSH 面板或 Orca `worker-panel` 插件以极薄壳层直接渲染完整交互能力，无需重复维护前端。

## 3. DSH 完整接入后的四种渐进形态（按 Profile 按需组合）

所有形态均遵守**不接管主对话区、可按 profile（headless / web / desktop / tui）独立开关**的原则：

1. **无感通知与 Ask 桥接插件（P0，最先落地）**：
   - DSH 遇到人工决策点、长任务完工或需要展示截图/原型验收时，通过 Hook/Tool 自动向 `agent-bench` 发起 Ask；
   - 触发桌面置顶弹窗或跨端通知，用户在任意设备回复后自动回传唤醒 DSH。
2. **多方案赛马对比桥接（联动多路并行对比场景）**：
   - 并行生成 2–4 份候选实现或设计稿后，一键打包截图/HTML 预览/摘要推送为多候选 Ask，直接在 `agent-bench` 并排/卷帘对比台中择优拍板。
3. **独立侧栏 / 控制台面板**：
   - 在 DSH desktop/web 侧栏或独立控制台中聚合 `agent-bench` 待审队列、多源任务与路线图，支持直达工作区或一键向终端派活；
   - 安全边界：所有本地桥接 HTTP 路由强制校验会话鉴权与 Origin，严禁任意网页跨站调用。
4. **独立可插拔的桌宠 / 鼓励师联动（非强绑定、按需加载）**：
   - 夸夸师与桌宠不强绑定 `agent-bench` 的 Ask 链路——即使在 DSH 里只使用 DSH 自带的原生 Ask 或任务完成 Hook，也可以直接发送通用情绪触发事件（`event_type` + `context`）驱动鼓励师/桌宠反馈；
   - `agent-bench` 桌面端、DSH 桌宠与其他 3D/立绘展示端共享同一套角色资产清单（支持轻量 **Galgame 立绘表情差分** 与 **VRM 3D 模型**）及语音包，并支持社区通过 GitHub 仓库发布插件、经官方轻量 Catalog 索引仓统一收录；
   - **低内存与按需启停**：桌宠/立绘渲染器作为独立可选组件运行，未启用或一键休眠时彻底卸载窗口与图形/音频资源，不拖累日常开发时的内存占用。

## 4. 待进一步评估的问题

1. **SDK 形态**：优先维护极薄 TypeScript 客户端包（直接供 DSH/Orca 插件引用）还是优先以 `abench` CLI JSON 子命令作为跨语言唯一稳定边界？
2. **嵌入路由鉴权**：WebView/iframe 嵌入时如何安全传递一次性短期会话令牌，同时防止本地路由被第三方页面滥用？
3. **插件清单规范对齐**：`pet-manifest.json` 如何在 `galgame-sprite`（低门槛立绘差分）与 `vrm-3d`（动作/嘴型驱动）之间保持字段最小集且向后兼容？

## 5. Status

- 当前阶段：`planning`（归属 `v0-workbench` 的 `v0-4-ecosystem-and-launch` 里程碑，待 `v0.3` 产物中心与批注收口后细化落地）。
