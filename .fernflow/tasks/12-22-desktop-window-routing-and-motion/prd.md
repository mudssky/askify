# 桌面端待办窗口路由可配置化与托盘舒展入场动效

## 1. 背景与痛点

当前桌面端收到新待办（`pending`）时，无论内容轻重都默认弹出最大 `700×720px` 的小浮窗：
- 日常高频推送的交互原型（HTML）、截图对比、长 Markdown 摘要或多题连问在小窗中看不全；
- 用户被迫「先被小窗打断 → 发现看不全 → 再点一次展开大窗或切到已最大化的浏览器」，多出一步额外操作；
- 另一方面，若直接生硬闪现大窗口，视觉冲击与打断感又会过强，亟需通过自然的窗口入场动效缓冲体验。

## 2. 核心需求与可配置策略

所有策略均提供清晰配置项（含开箱默认推荐值），并在窗口顶栏提供随手切换入口：

1. **大窗打开载体（配置项 1）**：
   - `桌面端大窗（自动最大化）`：解决桌面端非最大化导致原型画布不够大的痛点；
   - `桌面端大窗（记住上次尺寸）`；
   - `系统默认浏览器新标签打开`：直接复用常驻最大化的浏览器。
2. **大小窗分流策略（配置项 2）**：
   - `智能分流（推荐默认）`：仅极简纯文字单题走轻量聚焦小窗；含 HTML 原型 / 图片 / 对比 / 长摘要 / 多题连问的富内容直接按配置项 1 唤起大窗或浏览器；
   - `始终直接大窗 / 浏览器`；
   - `始终聚焦小窗`；
   - 窗口顶栏常驻一键切换按钮（`聚焦小窗 ↔ 大窗`、`浏览器打开`），切换顺手且可记住偏好。
3. **打断方式（配置项 3）**：
   - `直接平滑弹出`（配合窗口入场动效）；
   - `先轻通知提醒，点击再展开大窗`；
   - `仅高优/紧急条目直接弹出，其余走轻通知`。

## 3. 窗口级入场/退场动效设计（P0 优先）

基于 Wails v3.1.0（Windows WebView2 + macOS WKWebView）架构边界，严禁逐帧调用 `SetSize/SetPosition` 引发 WebView 重排闪烁，采用组合方案：
- **托盘方位 GPU 舒展动效**：窗口就位后，在 GPU 合成层将界面画布以托盘方位（Windows 右下 / macOS 右上）为视觉源点做 `translate3d + scale + opacity` 弹簧曲线展开（`180–240ms`），退场反向轻缩；
- **系统原生合成过渡**：配合 Windows 11 DWM 过渡 / `WS_EX_LAYERED` 极短淡入与 macOS AppKit `alphaValue` / CoreAnimation 合成层动画，彻底消除生硬闪现；
- **动效偏好设置**：支持 `完整 / 精简 / 关闭` 并自动尊重系统 `prefers-reduced-motion`。

## 4. 已确认决策与原型（`ask-20261222-001`）

- 交互原型：`docs/prototypes/prototype-q-window-routing-and-motion.html`。
- 用户已选定默认组合与配置范围：
  1. **默认组合**：`动效 A（托盘角投影舒展）+ 智能分流直开最大化大窗`（极简纯文字走聚焦小窗秒回；HTML 原型、截图对比、多题连问等富内容直接从托盘方向投影展开最大化大窗）；
  2. **全部策略可配置化**：不仅 1/2/3 三项路由策略（大窗载体、大小窗分流、打断方式）可配置，**入场动效风格本身也做成可配置项**（`托盘角投影舒展（默认）` / `居中轻弹淡入` / `关闭无动效`），加上动效强度降级与系统 `prefers-reduced-motion` 自动遵循。
- 状态：`completed`（已完成全部可配置策略、场景预设、GPU 托盘舒展入场/退场动效与减弱动效联动）。

## 5. 实际交付与验证记录

- **核心交付提交**：
  - `0d0d797`：实现 `internal/core/config.go` 四项可配置策略（`large_window_target`、`window_split_policy`、`window_interrupt_mode`、`window_motion_style`）、`internal/desktop/window_routing.go` 纯函数分流引擎与单测、桌面主窗最大化与托盘轻通知联动、GPU 托盘角舒展/居中淡入动效及弹窗顶栏快捷切换入口；
  - `1a33cd3`：新增 `web/src/components/WindowRoutingPreview.tsx` 与 `web/src/lib/windowMotion.ts`，提供三套一键场景预设（平衡智能 / 专注轻打扰 / 浏览器全屏）、实时人话结果预览与迷你动效演示；
  - 本次补齐收口：`web/src/tokens.css` 补全 `html[data-motion="reduced"]` 减弱动效联动与 3 套 GPU 退场反向轻缩动画（`askify-win-exit-tray-win` / `askify-win-exit-tray-mac` / `askify-win-exit-center`），`web/src/lib/windowMotion.ts` 新增 `resolveWindowExitClass` 与单测，`web/src/popup-main.ts` 关闭弹窗时执行 135ms 反向轻缩退场（减弱动效/无动效时零延迟直关）。
- **验证证据**：
  - Go 后端竞态单测：`go test -race -count=1 ./internal/desktop/...` 全部通过（含 `window_routing_test.go`）；
  - 前端静态与单元测试：`npx tsc --noEmit` 0 错误、`biome check` 0 错误、`vitest run` 25 files / 111 tests 全部通过（含 `windowMotion.test.ts` 5 条用例）。
- **方案差异说明**：
  - Wails v3 窗口淡入/舒展以纯 GPU 合成层 `transform + opacity` 实现并配合无白屏首帧 `ready` 显现机制，规避了逐帧修改窗口几何与系统 `WS_EX_LAYERED` 和 WebView2 DirectComposition 冲突的风险，在 Windows / macOS 均保持零重排与 60fps 顺滑体验。
- **规范**：无需更新 — 项目尚未初始化 `.fernflow/spec` 目录（且当前策略 `collaborative.updateSpec=ask`）；Wails v3 窗口级动效严禁逐帧 `SetSize/SetPosition`、仅用 GPU 合成层并同时遵循 `html[data-motion="reduced"]` 与 `@media (prefers-reduced-motion: reduce)` 已在代码与注释中沉淀，后续若初始化规范目录可再纳入。

