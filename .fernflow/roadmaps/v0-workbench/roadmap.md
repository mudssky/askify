# Askify v0.x 审阅与多源工作台演进路线

## 目标与范围

沉淀 `askify` v0.2 已交付基线，系统规划 v0.3 审阅闭环与路线图可视化、v0.4 生态联动与开源发布，以及 v1.0 远期团队协作方向。所有路线图视图与任务看板保持「只读聚合、不抢写路径」的架构边界。

- Schema 版本：`v1`
- 命名模式：`version`
- 检查点策略：`milestone`

## v0-2-baseline

已完成并上线运行的核心基线能力（以只读方式挂载已归档主任务，不回填零散修补）：

- **桌面端与多设备协作**：独立轻量弹窗入口、三层缓存、防白屏与低内存策略、多设备互斥弹窗与离席静默；
- **多源任务底座**：统一 TaskProvider 抽象、FernFlow 本地实时跟踪、GitLab / Gitea / GitHub Issues 只读聚合与多维时间筛选；
- **统一 Ask 与偏好同步**：浮窗连问、逐题 Note 附件、服务端异步超时与人工交互瞬时暂停、异构富媒体预览与跨端偏好持久化。

## v0-3-review-and-roadmap

当前第一梯队核心迭代，聚焦「看得清全局路线 + 审得透视觉产物」两条主线：

- **先做路线图适配（`12-21-roadmap-view-and-fernflow-adaptation`）**：让 `askify` 能直接消费 FernFlow `roadmap-v1` 并把外部 Milestone 自动投影进来，先用交互原型定好布局再动代码；
- **再补产物管理闭环（`12-21-unified-artifact-library`）**：把 Ask/Push/Note 中的图片、HTML 原型、Markdown、视频等沉淀为可分类检索、可跨条目对比、可一键跳回原提问的统一 Artifact 中心；
- **收口视觉批注最后一公里（`12-21-image-annotation-boxes`）**：在截图/灯箱中直接拖框标号 `1/2/3`，回传结构化坐标与标注合成图，减少「左上角那个按钮」式的口头沟通成本；
- **补齐顶栏导航与页面 Web 链接（`12-21-desktop-menubar-navigation-and-web-links`）**：讨论并落地应用顶栏通用 `←/→` 导航历史栈、面包屑、页面 Deep Link 双向同步、桌面端「复制真实 Server Web 链接 / 在浏览器打开」及桌面原生菜单栏方案；
- **打通任务/Issue 与 Ask、产物版本闭环（`12-21-task-ask-artifact-binding-and-versioning`）**：让 Ask 决策与推送产物可绑定本地 FernFlow 任务或外部 GitHub/GitLab/Gitea Issue，串联同任务下的产物版本链（v1/v2/v3），配合 Skill 自动绑定引导与开放任务源接入。

## v0-4-ecosystem-and-launch

第二梯队聚焦核心体验收口、通知与分享闭环以及开源 MVP 正式首发（非核心爆点与重底座改造已后置至 v0.5）：

- **桌面端待办窗口路由可配置化与托盘舒展入场动效（`12-22-desktop-window-routing-and-motion`）**：将大窗载体（桌面自动最大化 / 记住尺寸 / 浏览器打开）、大小窗智能分流与打断方式全部做成可配置，并落地从托盘方向 GPU 舒展淡入的窗口动效；
- **全屏沉浸模式增强：全屏内无缝切方案与防遮挡 HUD（`12-22-fullscreen-immersive-switching-and-hud`）**：支持在真全屏内直接切换同组其他方案/原型，重构防遮挡可拖拽吸附 HUD；
- **通知中枢、Webhook 与 Windows 系统通知接管**：持久化收件箱与 DND（`12-22-notification-center-dnd-and-mcp`）、Webhook 双向接入与多渠道外推（`12-22-webhook-and-outbound-channels`）以及 Windows 系统通知接管（`12-20-webhook-and-windows-notification-hub`）；
- **可分享 Ask 投票与访问安全治理（`12-21-shareable-ask-voting-and-access-control`）**：支持把 Ask / 对比方案一键生成分享链接与二维码，呈现杂志进度条投票汇总与一次性拍板模式（Sign-off），配套公开域硬隔离与可选提取码；
- **全形态只读分享与链接统计中心（`12-22-universal-readonly-share-and-analytics` · 当前推进）**：复用 `share_links` 与公开分享域硬隔离底座，扩展单产物、历史 Ask 复盘、多方案对比快照与任务决策流的纯只读分享，并合批落地真实访客 PV/UV/设备分布统计与全站分享集中管理中心；
- **安装引导、桌面端安装 CLI 与本机路径适配（`12-22-onboarding-mcp-profiles-and-local-files` · 瘦身版）**：面向非程序员的一键 MCP 接入引导、桌面端按需安装 `askify` CLI 到 PATH，以及同机本机路径与跨机 MCP 透明上传适配（MCP 工具分组开关移至 v0.5 官方 MCP SDK 迁移后一次完成）；
- **开源工程基建、官网与零成本分发**：工程基建与 Release 流水线（`12-22-oss-engineering-readiness`）、官网与高清截图（`12-22-oss-showcase-media-and-site`）、npm 跨平台分发与国内 `npmmirror` 加速（`12-22-npm-package-and-cn-mirror-distribution`）；
- **公开发版前收口与门禁**：
  - `12-22-product-wide-motion-polish`：全产品弹窗、抽屉、下拉菜单与状态反馈微动效统一打磨；
  - `12-22-pre-launch-code-simplify-and-hygiene`：MVP 功能封板后、公开仓库前执行复用/质量/效率三维度 Simplify 治理与超大文件收敛；
  - `12-21-macos-verification-and-oss-launch`：macOS 桌面端真机验收与 v0.4 公开开源首发检查单。

## v0-5-frontend-arch-and-e2e

v0.4 开源 MVP 首发与 Simplify 治理之后的架构底座进阶、生态扩展与传播爆点（对照 `/project-standards` 沉淀，不阻塞首发，同时为 v1.0 用户模式铺路）：

- **前端路由与数据层升级 + 产物路径层级（`12-22-frontend-router-query-and-artifact-paths`）**：渐进引入 **TanStack Router**（类型安全嵌套路径与筛选搜索参数，向后兼容历史 `?tab=...` 深链）与 **TanStack Query**（对接 SSE 事件精准失效、收敛手写 fetch/syncTick 样板），同步落地产物虚拟目录路径层级（`folder_path`）与 `/shares` 集中管理子页；
- **Go 底座升级：Cobra CLI、chi/v5 安全分域与官方 MCP SDK（`12-22-go-stack-cobra-chi-and-mcp-sdk`）**：将 20+ CLI 子命令迁至 `cobra`、用 `chi/v5` 在路由树层面物理隔离公开分享域/Webhook 域/主 Token 域、`/mcp` 迁至官方 `modelcontextprotocol/go-sdk` 并同步落地 **MCP 工具分组开关**（`core` / `artifacts` / `tasks` + `/mcp?groups=...` 覆盖）；
- **设置页用户自定义预设体系（`12-22-custom-settings-presets-management`）**：在 Simplify 治理与前后端底座升级之后，为分享默认策略与桌面窗口路由补齐「内置预设只读 + 用户自建/覆盖更新/重命名/删除自定义预设」的通用预设管理能力；
- **Playwright 核心流程 E2E 回归与截图统一（`12-22-playwright-e2e-regression-suite`）**：建立真实浏览器 E2E 回归护栏，并替代手写 CDP 截图脚本；
- **情绪正反馈与桌宠插件生态（`12-21-praise-coach-emotional-feedback`）**：程序员夸夸师快通道语音包 + 可选预生成 TTS，并规划低门槛 **Galgame 立绘差分** 与 **VRM 3D 桌宠** 插件化渲染；
- **宣传演示视频制作与宣发（`12-22-promo-video-production`）**：待可分享投票、夸夸师等高传播爆点齐备后统一录制剪辑 PV 与宣发素材；
- **外部生态插件适配**：Orca 侧边栏面板轻插件（`12-21-orca-sidebar-panel-plugin`）与 DSH 生态复用适配层（`12-21-dsh-ecosystem-and-plugin-reuse`）。

## v0-6-generative-ui

在 v0.5 前后端与官方 MCP SDK 底座就绪后，以「极轻底座 + 10x 质变场景」为原则，把 `askify` 的 HTML 沙箱升级为双向交互微应用运行时，并打通 AI 交互式知识讲解工作流（原型：`docs/prototypes/06-v0.6-generative-ui/24-generative-ui-popup-and-workbench.html`）：

- **双向交互微应用桥接（`12-22-generative-ui-protocol-and-renderer`）**：
  - **高 ROI 主路径（MCP Apps 思路）**：给 `PrototypeFrame` 增加受控 `postMessage` Bridge（`nonce` 校验 + `askify.submit(payload)` 唤醒阻塞 Agent）与 `--askify-*` 三套护眼皮肤自动注入，零引擎负担直接解锁实时调参预览、批量评测筛选、快捷键打标复核、What-if 试算与原理演练 4 类高价值场景；重型声明式表单引擎（`json-render` / `A2UI`）暂缓评估；
  - **历史与产物库分层**：一次性审批/调参会话默认留存 Ask 历史（敏感字段自动脱敏），不污染产物库；好用的试算器、调参板或长效看板支持一键手动收藏进产物库。
- **AI 交互式讲解生态与多文件 HTML/CSS/JS 打包交付（`12-22-interactive-explainer-and-multifile-bundle`）**：
  - 梳理一次性单文件讲解（类 `visual-explainer`）与多会话课程工作区（如 `teach`）的互补分工；
  - 在现有目录 `.tar.gz` archive 基础上讨论补齐 `--entry` 非根子入口（支持 `lessons/0001-xxx.html` + `../assets/*`）、可选单文件内联及 MCP 多文件提交，并明确「运行时能力内置，讲解 Skill 作为官方可选配套」的边界。
- **CLI 内置多 Skill 统一管理（`12-22-cli-multi-skill-management`）**：
  - 通过 `skills/catalog.json` + `go:embed` 将官方多 Skill（`core` 必装 + `optional` 选装）离线打入单二进制，沉淀纯 Go 共享包 `internal/skills/` 与 `askify skill list|install|update|uninstall` 子命令，支持多宿主相对软链、哈希漂移检测与本地修改保护，零硬编码扩展未来第 3..N 个 Skill。
- **桌面端与 CLI 共享命名实例档案与一键切换（`12-22-named-server-profiles-and-switcher`）**：
  - 在 `config.json` 扩展 `profiles` + `active_profile`（不指定 `--profile` 时 100% 兼容既有默认配置），支持项目 `.askify.json` 引用档案名零明文 Token、CLI `--profile <name|label>` 与 `askify profile` 管理，以及桌面托盘/顶栏/设置页一键热切换（单活跃连接，避免公私实例数据串库与隐私泄漏）。
- **产物统一导出下载与跨实例定向复制（`12-22-artifact-download-and-cross-instance-copy`）**：
  - 补齐服务端 `GET /api/artifacts/{id}/download` 统一导出（单文件直下、目录原型按 `zip`/`tar.gz` 打包、inline 文本导出为 `.md`/`.txt`）与 Web UI 产物库/预览头部一键下载；
  - 新增 CLI `askify artifact download/pull <id>` 与 `askify artifact copy/cp <id...> --to <profile>`（按显式 ID 跨实例无损搬运并支持 `--folder` 与 `--share readonly`，坚持「按需显式复制、不做全库自动同步」隐私边界）。

## v1-0-team-collab

远期预留方向：仅在单人零配置形态完全成熟、且出现真实多人团队协作诉求时再立项细化，避免过早引入权限体系复杂度：

- **多用户与团队协作底座（`12-21-multi-user-team-mode`）**：补齐账号体系、团队空间与细粒度权限边界；
- **多 Agent 协作编排与基于 Inbox 的身份化消息总线（`12-21-multi-agent-inbox-orchestration`）**：基于现有 Inbox 队列与等待/唤醒机制演化为类似 Orca 的多 Agent 编排总线，配合用户系统为每个 Agent 自动绑定身份，实现 Agent 间互发消息、任务接力与人工介入仲裁；并预留**远期高复杂度探索方向——「群众投票驱动多分支并行开发」**（主 Agent 持续监听 Ask 与投票流，当某个分支达到票数阈值时在独立 `git worktree` 中自动派发子 Agent 并行开发对应分支，受算力预算与人工开关约束，放最后期专项评估）；
- **内置原生任务、路线图与里程碑系统（`12-21-builtin-task-and-roadmap-system`）**：在保持外部平台与本地采集只读边界的前提下，新增平台原生可写的 Task / Roadmap / Milestone 能力，脱离外部采集限制、向人与 Agent 开放自主创建与协作流转（放后面专项讨论）；
- **Agent CLI/MCP 使用遥测与敏感操作审计日志（`12-22-agent-cli-telemetry-and-audit-log`）**：优先补齐本地可关闭、零正文采集的 Agent CLI/MCP 调用遥测（追踪命令频次、报错原因、参数误用与等待耗时以反哺产品优化），远期企业级再为桌面/Web 敏感操作（Token 轮换、公网模式、让渡选择权拍板生效、分享吊销与删除等）补齐只追加审计日志。

## 暂缓与非目标

- **不做外部 Issue 平台反写**：GitLab / GitHub / Gitea 的写操作与深度管理交给 `glab` / `gh` / `tea` 与原生页面，`askify` 坚持只读聚合与审阅定位；
- **不做无上限批跑执行器**：路线图批量推进严格服从里程碑检查点（`checkpoint: review`），不牺牲人工验收把关。
