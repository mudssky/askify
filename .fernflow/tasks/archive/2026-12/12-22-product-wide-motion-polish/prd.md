# 全产品微动效体系统一打磨（模态框、抽屉、下拉菜单与状态反馈）

## 1. 定位与选型原则

- **零新增第三方依赖**：复用 `web/src/tokens.css` + GPU 合成属性（`transform` + `opacity`）+ 轻量 `useAnimatedPresence` / `useAnimatedValue` Hook 实现全产品进退场微动效，保持单二进制轻量、零布局重排，并完整联动 `[data-motion="reduced"]` 与系统 `prefers-reduced-motion: reduce`。
- **同类组件 100% 统一手感**：通过 5 类共享动效原语 / `data-motion-surface` 契约统一时长阶梯与缓动曲线，禁止在业务组件里各写一套零散动画。

## 2. 统一动效体系与覆盖范围

1. **统一动效 Design Tokens（`web/src/tokens.css`）**：
   - 时长阶梯：`--askify-motion-fast: 120ms`（下拉/浮层/微反馈）、`--askify-motion-normal: 170ms`（模态框入场）、`--askify-motion-panel: 210ms`（抽屉滑入与宽度切换）、`--askify-motion-exit: 130ms`（利落退场）；
   - 统一缓动：`--askify-ease-out: cubic-bezier(0.22, 1, 0.36, 1)`、`--askify-ease-in: cubic-bezier(0.4, 0, 1, 1)`、`--askify-ease-standard: cubic-bezier(0.2, 0, 0, 1)`；
   - 全局减弱动效：`html[data-motion="reduced"]` 与 `@media (prefers-reduced-motion: reduce)` 自动关闭全部动画/过渡，且退场 Hook 0ms 直接卸载。
2. **五大组件家族统一收口**：
   - **中心模态框（`ModalShell`）**：遮罩柔和淡入淡出 + 面板轻微缩放上浮（`0.965 → 1`），统一覆盖命令面板、快捷键、内置项目/任务、产物对比/上传/虚拟目录、分享链接与投票明细、分享中心 QR、通知中枢 Webhook/渠道、外部任务源清理、任务引用预览与关联弹窗；
   - **全屏沉浸层（`modal-fullscreen`）**：极克制淡入微缩放（`0.985 → 1`），覆盖图片灯箱、画框批注与真全屏原型/文档预览层；
   - **侧滑抽屉（`DrawerShell`）**：遮罩淡入 + 侧边滑入/滑出 + `50vw ↔ 100vw` 宽度平滑过渡，覆盖工作区任务/文档详情抽屉与分享中心右侧统计详情抽屉；
   - **锚点浮层与下拉菜单（`PopoverShell` / `popover-panel`）**：按对齐角（`top-left`/`top-right`/`bottom-left`/`bottom-right`）轻缩放展开，覆盖顶栏档案切换与操作菜单、通知中心浮层、全屏 HUD 切方案菜单、工作区新建/同步/关联筛选菜单、日期选择器、同步回看选择器、可搜索单/多选框；
   - **状态反馈与微过渡**：底部 Toast 与右下角新待办胶囊平滑入场/退场、Ask 切题轻量微淡入、左侧栏展开/折叠宽度平滑过渡。
3. **克制边界（刻意不加拖沓动效）**：
   - 主 Tab 切换、看板大量卡片重排、表格翻页保持即时响应；
   - 画框拖拽标注与卷帘滑块拖动保持 0ms 跟手零延迟。

## 3. 验收标准

- [x] `web/src/tokens.css` 落地统一动效变量与 5 类 `[data-motion-surface]` 进退场规则，完整兼容 `[data-motion="reduced"]` 与 `prefers-reduced-motion: reduce`。
- [x] `web/src/components/ui/` 落地 `useAnimatedPresence` / `useAnimatedValue` 与单测，`ModalShell` / `DrawerShell` / `PopoverShell` 支持平滑进退场。
- [x] 全仓散落模态框、全屏沉浸层、抽屉、锚点下拉与状态反馈完成统一收口。
- [x] 通过前端 `biome check`、`pnpm typecheck`、`pnpm test` 与 Playwright E2E 回归（含减弱动效无延迟降级验证）。

## 4. 实际交付与验证记录

- **零依赖动效基座**：
  - `web/src/tokens.css`：新增 `--askify-motion-{fast,normal,panel,exit}` 与 `--askify-ease-{out,in,standard}` Tokens，定义 5 大 Surface 进退场 keyframes（`modal-backdrop/panel`、`modal-fullscreen`、`drawer-backdrop/panel`、`popover-panel`、`toast-pill/floating-banner/step-fade/sidebar-rail`），统一联动 `html[data-motion="reduced"]` 与 `@media (prefers-reduced-motion: reduce)`。
  - `web/src/components/ui/useAnimatedPresence.ts` & `useAnimatedPresence.test.ts`：零依赖进退场生命周期与快照保留 Hook，减弱动效时 0ms 即时卸载；同步升级 `ModalShell` / `DrawerShell` / `PopoverShell`。
- **全仓五大组件家族统一收口**：
  - **中心模态框**：已有 7 处 `ModalShell` 自动获得进退场，同时将 `ShareCenterView`（QR 弹窗）、`NotificationHubSection`（出站/入站弹窗）、`TaskSourcesSection`（数据源弹窗）、`TaskRefBadge`、`TaskLinksSection` 迁移至 `ModalShell`，为 `ShareLinkModal` / `ShareVotesDetailModal` 接入统一 `modal-backdrop/panel` Surface。
  - **全屏沉浸层**：`ImageLightboxModal`、`ImageAnnotatorModal`、`MediaAssetRenderer` 真全屏层统一接入 `modal-fullscreen`。
  - **侧滑抽屉**：`WorkspaceDetailDrawer`（`useAnimatedValue` 退场 + 统一 `50vw ↔ 100vw` 宽度过渡）与 `ShareCenterView` 统计抽屉统一接入 `DrawerShell`。
  - **锚点下拉与浮层**：`AppTopBar`（档案切换与更多菜单）、`NoticeCenterDrawer`、`FullscreenHud`（按上下停靠自适应 `top-left`/`bottom-left` 锚点）、`SearchableSelect`、`SearchableMultiSelect`、`TaskTimeRangePicker`、`SyncLookbackPicker`、`WorkspaceView`（新建/同步/标签配置菜单）统一接入 `useAnimatedPresence` + `popover-panel`。
  - **状态反馈与微过渡**：`App.tsx` 的 Toast 与右下角新待办胶囊接入 `useAnimatedValue` 进退场、快捷键懒加载弹窗支持退场保留、左侧栏接入 `sidebar-rail` 宽度过渡；`AskCard.tsx` 连问切题接入轻量 `step-fade`。
- **验证结果**：
  - `biome check`（本次改动 29 个文件）：0 error
  - `pnpm typecheck`：0 error
  - `pnpm test`：29 个测试文件、125 条测试全部通过（含 `useAnimatedPresence.test.ts` 与零硬编码中文检查）
  - `ASKIFY_E2E_REBUILD_WEB=1 pnpm test:e2e`：6/6 全部通过（含新增 `web/e2e/product-wide-motion.spec.ts`）
  - `task.py spec match`：无规范冲突或待更新项
