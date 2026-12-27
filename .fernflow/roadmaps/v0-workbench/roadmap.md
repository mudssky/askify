# Askify v0.x 审阅与多源工作台演进路线

## 目标与范围

沉淀 `askify` v0.2 已交付基线，系统规划 v0.3 审阅闭环与内置任务系统、v0.4 通知分享与开源首发、v0.5 架构底座与 E2E、v0.6 生成式 UI 与多实例协作、v0.7 多用户团队模式、v0.8 生态插件与宣发，以及 v1.0 远期多 Agent 编排方向。所有外部平台任务源保持「只读聚合、不抢写路径」的架构边界。

- Schema 版本：`v1`
- 命名模式：`version`
- 检查点策略：`milestone`

## v0-2-baseline（✅ 已完成归档）

已完成并上线运行的核心基线能力（以只读方式挂载已归档主任务，不回填零散修补）：

- **桌面端与多设备协作**：独立轻量弹窗入口、三层缓存、防白屏与低内存策略、多设备互斥弹窗与离席静默；
- **多源任务底座**：统一 TaskProvider 抽象、FernFlow 本地实时跟踪、GitLab / Gitea / GitHub Issues 只读聚合与多维时间筛选；
- **统一 Ask 与偏好同步**：浮窗连问、逐题 Note 附件、服务端异步超时与人工交互瞬时暂停、异构富媒体预览与跨端偏好持久化。

## v0-3-review-and-roadmap（✅ 已完成归档）

第一梯队核心迭代，聚焦「看得清全局路线 + 审得透视觉产物 + 原生任务闭环」：

- **路线图适配（`12-21-roadmap-view-and-fernflow-adaptation`）**：直接消费 FernFlow `roadmap-v1` 并把外部 Milestone 自动投影进工作区视图；
- **统一产物管理中心（`12-21-unified-artifact-library`）**：把 Ask/Push/Note 中的图片、HTML 原型、Markdown、视频等沉淀为可分类检索、可跨条目对比、可一键跳回原提问的统一 Artifact 中心；
- **内置原生任务、路线图与里程碑系统（`12-21-builtin-task-and-roadmap-system`）**：在保持外部平台与本地采集只读边界的前提下，新增平台原生可写的 Task / Roadmap / Milestone 能力，向人与 Agent 开放自主创建与协作流转；
- **任务/Issue 与 Ask、产物版本双向绑定（`12-21-task-ask-artifact-binding-and-versioning`）**：串联同任务下的 Ask 决策与产物版本链（v1/v2/v3），配合 Skill 自动绑定引导与开放任务源接入；
- **视觉批注最后一公里（`12-21-image-annotation-boxes`）**：在截图/灯箱中直接拖框标号 `1/2/3`，回传结构化坐标与标注合成图；
- **顶栏导航与页面 Web 链接（`12-21-desktop-menubar-navigation-and-web-links`）**：落地应用顶栏通用 `←/→` 导航历史栈、面包屑、页面 Deep Link 双向同步、桌面端「复制真实 Server Web 链接 / 在浏览器打开」及原生菜单栏。

## v0-4-ecosystem-and-launch（13/14 · 仅剩真机验收与公开打标）

第二梯队聚焦核心体验收口、通知与分享闭环以及开源 MVP 正式首发：

- **桌面端待办窗口路由可配置化与托盘舒展入场动效（`12-22-desktop-window-routing-and-motion`）**：将大窗载体、大小窗智能分流与打断方式全部做成可配置，并落地从托盘方向 GPU 舒展淡入的窗口动效；
- **全屏沉浸模式增强：全屏内无缝切方案与防遮挡 HUD（`12-22-fullscreen-immersive-switching-and-hud`）**：支持在真全屏内直接切换同组其他方案/原型，重构防遮挡可拖拽吸附 HUD；
- **通知中枢、Webhook 与 Windows 系统通知接管**：持久化收件箱与 DND（`12-22-notification-center-dnd-and-mcp`）、Webhook 双向接入与多渠道外推（`12-22-webhook-and-outbound-channels`）以及 Windows 系统通知接管（`12-20-webhook-and-windows-notification-hub`）；
- **可分享 Ask 投票与访问安全治理（`12-21-shareable-ask-voting-and-access-control`）**：支持把 Ask / 对比方案一键生成分享链接与二维码，呈现杂志进度条投票汇总与一次性拍板模式（Sign-off），配套公开域硬隔离与可选提取码；
- **全形态只读分享与链接统计中心（`12-22-universal-readonly-share-and-analytics`）**：扩展单产物、历史 Ask 复盘、多方案对比快照与任务决策流的纯只读分享，配套真实访客 PV/UV/设备统计与全站分享集中管理中心；
- **安装引导、桌面端安装 CLI 与本机路径适配（`12-22-onboarding-mcp-profiles-and-local-files`）**：面向非程序员的一键 MCP 接入引导、桌面端按需安装 `askify` CLI 到 PATH，以及同机本机路径与跨机 MCP 透明上传适配；
- **开源工程基建、官网与零成本分发**：工程基建与 Release 流水线（`12-22-oss-engineering-readiness`）、官网与高清截图（`12-22-oss-showcase-media-and-site`）、npm 跨平台分发与国内 `npmmirror` 加速（`12-22-npm-package-and-cn-mirror-distribution`）；
- **公开发版前收口与门禁**：
  - `12-22-product-wide-motion-polish`（已完成归档）：全产品弹窗、抽屉、下拉菜单与状态反馈微动效统一打磨；
  - `12-22-pre-launch-code-simplify-and-hygiene`（已完成归档）：复用/质量/效率三维度 Simplify 治理与超大文件收敛；
  - `12-21-macos-verification-and-oss-launch`（待执行）：macOS 桌面端真机验收与 v0.4 公开开源首发检查单。

## v0-5-frontend-arch-and-e2e（✅ 已完成归档）

专注前后端架构底座升级与真实浏览器回归护栏（外围生态插件与宣发项已独立迁至 `v0-8-ecosystem-and-showcase`）：

- **前端路由与数据层升级 + 产物路径层级（`12-22-frontend-router-query-and-artifact-paths`）**：引入 **TanStack Router**（类型安全嵌套路径与搜索参数，向后兼容历史 `?tab=...` 深链）与 **TanStack Query**（对接 SSE 事件精准失效），同步落地产物虚拟目录路径层级（`folder_path`）与 `/shares` 集中管理子页；
- **Go 底座升级：Cobra CLI、chi/v5 安全分域与官方 MCP SDK（`12-22-go-stack-cobra-chi-and-mcp-sdk`）**：将 CLI 子命令迁至 `cobra`、用 `chi/v5` 在路由树层面物理隔离公开分享域/Webhook 域/主 Token 域、`/mcp` 迁至官方 `modelcontextprotocol/go-sdk` 并落地 **MCP 工具分组开关**；
- **Playwright 核心流程 E2E 回归与截图统一（`12-22-playwright-e2e-regression-suite`）**：建立真实浏览器 E2E 回归护栏，替代手写 CDP 截图脚本；
- **设置页用户自定义预设体系（`12-22-custom-settings-presets-management` · 已取消归档）**：经评估为过度设计，保持简洁内置预设。

## v0-6-generative-ui（✅ 已完成归档 · 5/5）

在 v0.5 前后端与官方 MCP SDK 底座就绪后，以「极轻底座 + 10x 质变场景」为原则，完成双向微应用运行时、多文件讲解交付与多实例协作闭环：

- **双向交互微应用桥接（`12-22-generative-ui-protocol-and-renderer`）**：
  - `PrototypeFrame` 落地 `askify.bridge.v1` 受控 `postMessage` 协议（单次 `nonce` 校验、零 Token 暴露、256KB 负载护栏、自动注入 `window.askify.submit(payload, summary)` 与 21 项 `--askify-*` 主题 CSS 变量实时同步）；
  - `Feedback.data` 持久化自动脱敏敏感键为 `***`，并新增「收藏微工具」一键沉淀到产物库与 `askify guide bridge`；重型声明式表单引擎（`json-render` / `A2UI`）明确暂缓；
- **AI 交互式讲解生态与多文件 HTML/CSS/JS 打包交付（`12-22-interactive-explainer-and-multifile-bundle`）**：
  - 落地官方配套 `skills/askify-explainer/`；
  - 补齐目录归档非根入口 `--entry <rel-path>`（全链路支持 `d-<hash>/<entry>`）、纯 Go 零依赖单文件内联 `--bundle-single` 以及 MCP `files: [{path, content}]` 多文件内存打包推送；
- **CLI 内置多 Skill 统一管理（`12-22-cli-multi-skill-management`）**：
  - 通过 `skills/catalog.json` + `go:embed` 将官方多 Skill 离线打入单二进制，提供 `askify skill list|install|update|uninstall` 与多宿主软链管理；
- **桌面端与 CLI 共享命名实例档案与一键切换（`12-22-named-server-profiles-and-switcher`）**：
  - 在 `config.json` 扩展 `profiles` + `active_profile`，支持项目 `.askify.json` 无明文 Token 引用、CLI `--profile <name|label>` 与桌面托盘/顶栏/设置页一键热切换；
- **产物统一导出下载与跨实例定向复制（`12-22-artifact-download-and-cross-instance-copy`）**：
  - 补齐 `GET/HEAD /api/artifacts/{id}/download` 与 Web UI 一键下载（单文件/目录 `zip`·`tar.gz`/inline），新增 CLI `askify artifact download|pull` 与 `askify artifact copy|cp --to <profile>`（支持 `--folder` 与 `--share readonly`，坚持显式 ID 搬运隐私边界）。

## v0-7-multi-user-and-team-auth（🚧 进行中）

经 2026-12-22 架构评审提前实施，聚焦公司团队共用单一 Askify 实例的真实上线闭环，同时严格保持单人单机默认零回归：

- **多用户团队模式（`12-21-multi-user-team-mode`）**：
  - **Phase 1**：`auth_mode: "single" | "multi-user"`（默认 `single`）、零 CGO SQLite 单二进制承载 `users` / `user_sessions` / `user_tokens`（个人 PAT `askify_pat_...`）、内置账号密码 + 纯 Go 钉钉 OAuth 2.0、全量业务数据/SSE/桌面在线设备按 `owner_user_id` 硬隔离、匿名外部分享 100% 保留与管理员成员管理；
  - **Phase 2（后续迭代）**：定向指派同事拍板（`--reviewer`）、审阅卡片转交、分享链接「仅登录成员可见」、内置项目团队共享开关及 OIDC / 企微 / 飞书扩展。

## v0-8-ecosystem-and-showcase（规划中）

原 v0.5 中的外围生态插件、情绪正反馈与宣发爆点，在主干核心与多用户底座稳固后按需推进：

- **情绪正反馈与桌宠插件生态（`12-21-praise-coach-emotional-feedback`）**：默认关闭、零内存常驻的程序员夸夸师快通道语音包 + 可选预生成 TTS，以及低门槛 Galgame 立绘差分 / VRM 3D 桌宠插件化渲染；
- **宣传演示视频制作与宣发（`12-22-promo-video-production`）**：待核心演示素材与传播爆点齐备后统一录制剪辑 PV；
- **外部生态插件适配**：Orca 侧边栏面板轻插件（`12-21-orca-sidebar-panel-plugin`）与 DSH 生态复用适配层（`12-21-dsh-ecosystem-and-plugin-reuse`）；
- **极致低内存原生交互式通知（候选方向，暂不单建任务）**：默认将普通单向通知与简单快答收归系统原生通知（支持 Windows WinRT Toast `<input type="text">` 回复输入框 / 下拉单选 / 快捷动作按钮，全程 0 WebView 零额外内存），并将现有自定义样式的 WebView 通知浮窗保留为可选「美观自定义通知」开关。

## v1-0-team-collab（远期规划）

建立在多用户与团队身份体系之上的高阶协作与企业治理方向：

- **多 Agent 协作编排与基于 Inbox 的身份化消息总线（`12-21-multi-agent-inbox-orchestration`）**：基于现有 Inbox 队列与等待/唤醒机制演化为类似 Orca 的多 Agent 编排总线，配合用户系统为每个 Agent 自动绑定身份，实现 Agent 间互发消息、任务接力与人工介入仲裁，并预留「群众投票驱动多分支并行开发」远期探索；
- **Agent CLI/MCP 使用遥测与敏感操作审计日志（`12-22-agent-cli-telemetry-and-audit-log`）**：本地可关闭、零正文采集的 Agent CLI/MCP 调用遥测，以及面向企业多用户场景的只追加敏感操作审计日志。

## 暂缓与非目标

- **不做外部 Issue 平台反写**：GitLab / GitHub / Gitea 的写操作与深度管理交给 `glab` / `gh` / `tea` 与原生页面，`askify` 坚持只读聚合与审阅定位；
- **不做无上限批跑执行器**：路线图批量推进严格服从里程碑检查点（`checkpoint: review`），不牺牲人工验收把关。
