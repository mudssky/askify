# 顶栏侧栏切换按钮 Bug 排查与三态细微图标交互方案讨论

## Goal

定位并根治顶栏侧栏切换按钮「偶尔不灵敏、点了没反应」与「切换中间突然冒出『侧栏』两字」的问题，并围绕 **固定位置 + 图标细微状态切换** 讨论定稿一套干净、零布局抖动的交互方案。

---

## 1. 源码根因定位（三个叠加 Bug）

实查 `web/src/components/AppTopBar.tsx` 后，发现用户感知到的异常由 **3 个相互叠加的问题** 共同造成：

### 根因 A（核心 Bug）：点击图标 `<svg>` 误触发无边框窗口拖拽，吞掉点击
- **位置**：`web/src/components/AppTopBar.tsx:76-81`、`151-159`
- **现状代码**：
  ```tsx
  function isInteractiveTarget(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
      return false
    }
    return Boolean(target.closest('button, a, input, select, textarea, [data-no-drag="true"]'))
  }
  ```
- **触发机理**：
  - 按钮内部的 Lucide 图标（`<svg>` / `<rect>` / `<path>`）属于 `SVGElement`（继承自 `Element`），**不是 `HTMLElement` 的实例**！
  - 在无边框桌面端（Windows / macOS `framelessDesktop === true`）下，只要鼠标点在图标线条本身，而不是点在按钮边缘的 5px 空白 padding 上，`isInteractiveTarget(e.target)` 就会返回 `false`，`handleHeaderMouseDown` 随即调用 `onWindowAction('drag')` 触发系统级窗口拖拽，直接吞掉后续 `mouseup`/`click` 事件！
  - 这导致**整个顶栏所有图标按钮**（侧栏、后退、前进、刷新、快捷键、更多等）都出现「点边缘/文字灵、点图标正中间没反应」的幽灵失灵现象。
  - **真机实测佐证**：用户现场验证顶栏快捷键按钮 `[键盘SVG] ?` 时，**点击右侧 `<span>?</span>`（`HTMLElement`）能正常弹窗，点击左侧 `<Keyboard />`（`SVGElement`）完全无反应**，100% 吻合本根因。

### 根因 B（布局瞬移）：`expanded` 态左侧突然插入 `askify` 字标，把按钮挤跑
- **位置**：`web/src/components/AppTopBar.tsx:188-198`
- **现状代码**：
  ```tsx
  <AskifyMark className="h-6 w-6 shrink-0" />
  {navState === 'expanded' && !isMacFrameless && (
    <span className="hidden text-[0.88rem] font-semibold tracking-tight md:inline">
      askify
    </span>
  )}
  ```
- **触发机理**：
  - 侧栏在 `rail → expanded → hidden → rail` 循环切换。
  - 从 `rail` 点第一下进入 `expanded` 时（Windows 桌面端或 Web 端 `md` 以上宽度），按钮**左侧**突然插入约 50px 宽的 `askify` 文本，把侧栏按钮整体向右挤走；
  - 用户鼠标停在原地准备点第二下时，指针下面已经变成不可点击的 `askify` 文字，于是「连点第二下完全没反应」。

### 根因 C（突兀文案抖动）：`hidden` 态突然冒出「侧栏」两个字
- **位置**：`web/src/components/AppTopBar.tsx:208-209`
- **现状代码**：
  ```tsx
  <PanelLeft className="h-3.5 w-3.5" />
  {navState === 'hidden' && <span className="hidden sm:inline">{t('topBar.sidebar')}</span>}
  ```
- **触发机理**：
  - 最初意图大概是「侧栏藏起来后怕找不到入口，加两个字提示」，但实际效果极差：
    - 三态用的是同一个静止的 `<PanelLeft />` 图标，没有任何视觉状态反馈；
    - 切到 `hidden` 时不仅左侧 `askify` 消失（按钮左跳），右侧又突然冒出「侧栏」文字（把后退/前进/刷新/队列整排按钮往右顶），视觉非常突兀。

---

## 2. 讨论议题与备选方案

### 议题 1：侧栏按钮的「三态细微图标」视觉方案（固定 `26×26px`，彻底去掉「侧栏」文字）

按钮始终保持与刷新/导航按钮一致的固定正方形尺寸（零横向抖动），只通过 14–16px 图标内部左栏区域的细微变化直觉映射当前形态：

- **方案 1A（推荐 · 自定义极简三态 SVG 骨架图标）**
  - 同一圆角外框（`viewBox="0 0 16 16"`，`strokeWidth="1.5"`），仅左栏区域的宽度与实/虚填充随状态平滑变化：
    - `hidden`（隐藏）：空框（无左栏或极淡虚线左栏），一眼看出「主内容全宽、侧栏收起」；
    - `rail`（图标轨）：左侧窄栏（约占 22% 宽度，类似 54px 图标轨，可带 2–3 个微点或细竖线）；
    - `expanded`（完整展开）：左侧宽栏 + 柔和半透明填充（约占 38% 宽度，类似 200px 完整侧栏）。
  - 配合动态 `title`（tooltip）标明当前态与下一态，例如：`侧栏：图标轨（点击切换为完整展开）`。
- **方案 1B（Lucide 现成图标三态映射）**
  - `hidden` → `PanelLeftDashed`（或 `PanelLeftOpen`）
  - `rail` → `PanelLeft`
  - `expanded` → `PanelLeftClose`（或高亮实心边框的 `PanelLeft`）
  - 优点：零自定义 SVG 维护；缺点：Lucide `Open/Close` 的箭头表达的是「动作」而非「三态形态」，`rail` 与 `expanded` 辨识度不如方案 1A 直观。
- **方案 1C（自定义三态 SVG + 可选微动画过渡）**
  - 在方案 1A 基础上，给 SVG 内左栏分割线的 `x` 与填充矩形的 `width` 加 `150ms ease-out` CSS transition（与侧栏 `aside` 的 `duration-150` 同步，`reduced-motion` 下自动关闭动画），点击时图标内的左栏像「微缩模型」一样跟着真实侧栏同步伸缩。

### 议题 2：顶栏 `askify` 品牌字标怎么放，才能让侧栏按钮坐标永远不动？

- **方案 2A（推荐 · 顶栏常驻极简徽标，不随侧栏态增减文字）**：顶栏左侧固定只放 `<AskifyMark />`（和现在 macOS 无边框一致），品牌辨识度已经足够，且按钮坐标在所有状态与平台下绝对静止。
- **方案 2B（字标固定常驻）**：非 macOS 端顶栏始终显示 `<AskifyMark /> askify`（无论 `rail`/`expanded`/`hidden` 都不隐藏），避免宽度变化。
- **方案 2C（调换顺序或移入侧栏）**：把侧栏切换按钮放在最左侧，或把 `askify` 字标放进 `expanded` 时的侧栏内部顶部，确保顶栏按钮 X 坐标恒定。

### 议题 3：三态切换交互方式是否保留单击循环？

- **方案 3A（默认推荐）**：保持单击循环 `rail → expanded → hidden → rail`（按钮固定不乱跑 + 修复 SVG 吞点击后，连点手感会非常跟手），顺便补上键盘快捷键（如 `Cmd/Ctrl + \` 或 `Cmd/Ctrl + B`）方便键盘党秒切。
- **方案 3B**：主单击改为两态切换（如 `上次可见态 ↔ hidden`），在按钮上右键或下拉切换 `rail / expanded`（操作步数更少，但发现成本略高）。

### 议题 4：顺带根治顶栏所有按钮的 `SVGElement` 误拖拽 Bug

- 将 `AppTopBar.tsx:76-81` 的 `isInteractiveTarget` 改为 `target instanceof Element`（覆盖所有 `HTMLElement` 与 `SVGElement`），并同时检查 `handleHeaderDoubleClick` 与所有顶栏可交互元素，避免双击连点侧栏按钮时意外触发窗口最大化！
- 核查：连点两下侧栏按钮（例如 `rail → expanded → hidden`）如果速度很快，浏览器会派发 `dblclick`——当前 `handleHeaderDoubleClick` 也依赖 `isInteractiveTarget(e.target)`，修复 `instanceof Element` 后连点两下图标也不会再误触发窗口最大化！

---

## 3. 已拍板决策与实施清单

- **已确认选型**（通过 `ask-20261222-002` 原型 R 拍板 + 对话确认）：
  - 三态图标：**方案 1C（微缩骨架 + 150ms 平滑伸缩）+ `rail` 3 微点 / `hidden` 纯空框**
  - 顶栏品牌：**方案 2A（顶栏仅留 `<AskifyMark />`，彻底零横向位移）**
  - 交互方式：**方案 3A（保持单击三态循环 + `Ctrl/Cmd+B` 全局快捷键）**
  - 顺带收敛：侧栏 4 项业务菜单统一显示数字角标（`0` 弱化显示，仅「路由与设置」不设角标）+ 全站统一 `formatCompactCount` 大数缩略（`k/M/B` + hover 千分位完整数值）；`TaskRefBadge` 改为居中 Portal 弹窗 + 触发胶囊防竖排挤扁。

- [x] 修复 `AppTopBar.tsx` `isInteractiveTarget` 对 `SVGElement` 误判问题（`instanceof Element`），补齐 `AppTopBar.test.ts` 单测
- [x] 消除侧栏切换过程中顶栏按钮的横向位移（2A 固定徽标 + 固定 `26×26px` 按钮）
- [x] 移除 `hidden` 态突兀的「侧栏」文字，落地 `SidebarStateIcon.tsx`（1C + `rail` 3 微点 + `reduced-motion` 降级）、动态 Tooltip 与 `Ctrl/Cmd+B` 快捷键
- [x] 落地 `formatCount.ts` / `formatCount.test.ts`，统一侧栏与顶栏队列计数缩略与 hover 完整数字，并升级 `TaskRefBadge.tsx` 为不裁切的居中 Portal 弹窗
- [x] 发布最新 WebUI / 桌面端并在真机（Windows / macOS 无边框）验收连点、快捷键与弹窗手感

---

## Status

- 当前阶段：`completed`（所有实现、单测 `AppTopBar.test.ts` / `formatCount.test.ts` 均已合入上线，用户已确认真机验收通过并授权归档）。
- 规范：无需更新 — 项目尚未初始化 `.fernflow/spec` 目录。
