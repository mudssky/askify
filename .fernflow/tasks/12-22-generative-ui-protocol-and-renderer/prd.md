# 生成式 UI 交互协议（MCP Apps 双向微应用桥接优先）与弹窗动态渲染

## Goal

以最小侵入成本把 `askify` 现有的 HTML 原型沙箱（`PrototypeFrame`）升级为**可回传、自动换肤的双向交互微应用运行时（MCP Apps 风格）**，率先解锁自然语言 + 普通 Ask 无法替代的 4 类高 ROI 场景（实时调参预览、批量数据筛选、快捷键打标复核、What-if 试算与原理演练），暂缓重型声明式表单引擎以避免过度工程。

## Key Product Insight（2026-12-22 评审收敛）

- **低维离散表单不值得重造引擎**：普通部署参数、4 项开关、短语确认等场景，本质上可用自然语言 + 现有 `askify ask` 连问完成，引入完整声明式 UI 引擎（如整套 A2UI / json-render）仅带来 ~1.5x 渐进提升，却要维护私有 DSL 并教育所有 Agent 学习新语法。
- **10x 质变集中在“自然语言天然盲区”**：
  1. **视觉 / 动效 / 主题实时调参板**：连续拖拽 + 16ms 所见即所得预览，满意后把精确 CSS/Token JSON 回传给 Agent 改代码；
  2. **批量数据 / 评测结果交互筛选器**：面对 50~200 行 Benchmark / 日志 / 清理清单，本地零延迟排序、过滤、散点图框选并提交 ID 数组；
  3. **批量素材快捷键打标 / 复核台**：一屏一条素材 + `1/2/3` / `J/K` 快捷键快速刷完 30 条语音包/配图/代码告警，打包提交结果；
  4. **What-if 试算器 & 交互式原理演练**：动态改参数看成本/容量曲线跳动，或单步播放状态机/算法/执行计划，把人类理解速度拉满。

## Storage Boundary（历史记录 vs 产物库）

- **默认进 Ask 历史记录，不自动污染产物库**：一次性审批/调参/打标会话保留完整快照与回执 JSON（敏感字段落盘自动脱敏为 `***`），支持历史检索与只读分享复盘。
- **3 种例外按需进产物库**：
  1. 伴生实质文件交付物（导出报告、标注图、配置文件等）；
  2. 用户手动点击「收藏为微工具 / 模板快照」沉淀到产物库反复使用；
  3. Agent 显式声明 `artifact: true` 的长效展示型看板或知识讲解页。

## Phased Scope（高 ROI 收敛版）

### Phase 1 — Askify Interactive Bridge v1（核心优先，约 200 行代码）
- **受控 `postMessage` 回传协议（对齐 `@modelcontextprotocol/ext-apps` 思路）**：
  - 宿主向沙箱 iframe 注入/传递单次 `nonce` 与精简桥接约定；
  - 页面内调用 `askify.submit(payload, summary)` 即可将结构化 JSON 写入当前条目的反馈回执并唤醒阻塞中的 `askify push --wait` / MCP 调用，严禁暴露控制面鉴权 Token。
- **皮肤 CSS 变量自动同步**：
  - 父窗口自动向 iframe 同步当前 `sepia` / `sheet` / `darkroom` 的 `--askify-*` 变量（切主题时实时更新），让微应用顺手读变量即可无缝融入护眼外观。
- **Skill 接入引导**：
  - 在 `skills/askify/SKILL.md` 补充上述 4 类高 ROI 场景的触发指引与 10 行标准桥接片段。

### Phase 2 — 现有 Ask 轻量补充 & 一键收藏微工具（按需）
- 为现有 `askify ask` 按需补 1~2 个高频轻字段（如高危确认词校验），不引入重型表单引擎；
- 在审阅页提供「一键收藏此交互微应用进产物库」入口。

### Deferred / Non-Goals（明确暂缓）
- **暂缓自研或全量接入重型声明式 UI 引擎**（`json-render` / `A2UI` 仅作远期跨端原生渲染评估参考，不阻塞 v0.6）；
- **暂缓非终态多轮流式 Patch**（待单轮 `submit` 跑出高频多轮诉求后再演进状态机）；
- **不做通用重型画图/多轨剪辑器**（大模型单次手写边界脆弱，优先聚焦结构清晰的轻微应用）。

## Reference & Prototype

- 交互原型：`docs/prototypes/06-v0.6-generative-ui/24-generative-ui-popup-and-workbench.html`（已推送至 `ask-20261222-012` 评审并收敛优先级）。
- 重点参考生态：`modelcontextprotocol/ext-apps`（MCP Apps 沙箱与 JSON-RPC 桥接标准）、`vercel-labs/json-render`、`a2ui-project/a2ui`（后两者留作远期声明式路线参考）。

## Delivery & Evidence
- **后端结构化回执与自动脱敏 (`internal/core`)**: `Feedback` 新增 `Data map[string]any` (`json:"data,omitempty"`)，`Store.SubmitFeedback` 落盘前自动深拷贝并通过 `RedactFeedbackData` 将敏感键（`password`/`token`/`secret`/`api_key`/`credential`/`authorization`/`cookie` 等）脱敏为 `***`，持久化于 SQLite `feedback_json`。
- **前端双向桥接运行时 (`web/src/lib/interactiveBridge.ts`, `PrototypeFrame.tsx`, `CompareStage.tsx`, `DecisionBar.tsx`, `App.tsx`)**:
  - 实现 `askify.bridge.v1` 受控 `postMessage` 协议（每挂载独立 `nonce`、`event.source` 严格校验、256KB 负载护栏、只读态自动拦截、零 Token 暴露）；
  - 同源沙箱自动注入零样板 `window.askify.submit(payload, summary, opts)` 与 `--askify-*` 21 项主题 CSS 变量，并通过 `MutationObserver` 实时推送 `askify:theme` 随 Sepia/Sheet/Darkroom 换肤；
  - 工作台 `CompareStage` / `PrototypeFrame` 接入 `onInteractiveSubmit` 直连 `POST /api/items/{id}/feedback`（立即唤醒阻塞中的 `askify push --wait` / MCP），并补齐「收藏微工具」一键沉淀到产物库入口与 `DecisionBar` 结构化回执展示/指令复制。
- **CLI Guide & Skill**: `cmd/askify/guide.go` 新增 `askify guide bridge`（含 4 类场景、极简接入片段与纯 `postMessage` 契约），`skills/askify/SKILL.md` 精简补充触发指引。
- **Verification**:
  - `go test -race ./internal/core/... ./internal/server/... ./cmd/askify/...`：全部 PASS（含 `TestSubmitFeedbackDataRedactionAndPersistence`）
  - `golangci-lint run --allow-parallel-runners --new-from-rev=HEAD ./...`：`0 issues`
  - `pnpm --dir web exec biome check ... && pnpm --dir web typecheck && pnpm --dir web test`：30 个测试文件 / 129 项测试全部 PASS（含 `interactiveBridge.test.ts` 与零硬编码中文守卫）。
- 规范：复用既有单控制面回执契约与双语 i18n 规范，无新增跨模块规范变更。

