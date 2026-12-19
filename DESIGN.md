---
# DESIGN.md：遵循 google-labs-code/design.md（version alpha）。
# 当前为立项基线（对应方案 A 浅色基准 token），待在 docs/prototypes/ 选定最终方向后锁定。
version: alpha
name: agent-bench
description: 面向 AI 研发协作的轻量本地审阅与工作区观测工作台（克制、高精度、画布优先）
colors:
  primary: "#1b6c80"
  secondary: "#2f70bb"
  neutral: "#5d5f60"
  success: "#1e7b4f"
  warning: "#92400e"
  error: "#c4242a"
  text: "#131416"
  text-secondary: "#5d5f60"
  border: "#e8eaec"
  background: "#ffffff"
typography:
  body:
    fontFamily: "\"IBM Plex Sans\", \"PingFang SC\", \"Microsoft YaHei\", system-ui, sans-serif"
    fontSize: 14px
    lineHeight: 1.6
  caption:
    fontFamily: "\"IBM Plex Mono\", ui-monospace, monospace"
    fontSize: 12px
    lineHeight: 1.5
rounded:
  sm: 6px
  md: 8px
  lg: 16px
spacing:
  xs: 4px
  sm: 8px
  md: 16px
  lg: 24px
  xl: 32px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.background}"
    rounded: "{rounded.sm}"
---

## Overview

`agent-bench` 是开发者在日常 AI 编码流水线中高频使用的本地审阅与观测工作台：左侧承接需要人工拍板的待审队列，中央主视口把 75%+ 面积留给截图并排/卷帘对比、原型预览或方案确认，同时通过顶部/侧边切换自然容纳工作区任务与遥测观测、以及后续 Skill 生态模块。

- **设计档位**：标准档（双主题支持、语义 token 变量映射、克制扁平层级）。
- **组件技术栈**：React + Vite + TypeScript + Tailwind CSS（CSS 变量遵循 `--ab-*` / 兼容 `--ui-*` 语义映射）。
- **当前原型候选**（见 `docs/prototypes/index.html`）：
  1. **方案 A — Framed Sheet（清爽亮色工作纸）**：低饱和蓝灰 L 型外框 + `1px` 细边纯白工作纸，零阴影，适合白天长看。
  2. **方案 B — Darkroom Precision（暗房高精看图台）**：低疲劳石墨深灰 + 中性暗房看图画布（白底截图不刺眼、边缘极清晰）+ 极窄导航栏让出最大画布。
  3. **方案 C — Editorial Warmth（暖纸分栏工作桌）**：温润暖石底色 + 纸面卡片 + 顶部模块导航（审阅 / 观测 / Skills），阅读长方案与综合观测体验最温和。
  4. **专项原型 D — 嵌入式插件态 & 桌面弹出窗**：验证 `?embed=1` 无外框窄栏嵌入（适配 DSH 插件 / 桌面端 WebView / iframe），以及 3 种可定制桌面端弹出窗（悬浮看图窗 / 紧凑通知卡 / 居中速审窗）与主 Web 端共享同一套主题变量。

## Embed & Desktop Popup Compatibility

- **原生无外框嵌入模式（`?embed=1`）**：
  - 自动隐藏顶栏与外层导航壳，仅渲染审阅内容与决策条，支持窄侧栏（`>= 340px`）自适应布局（如嵌入 DSH 插件或 IDE WebView）。
  - 支持通过 URL 参数（`?theme=framed|darkroom|warm|inherit`）或 `postMessage` 注入宿主主题 CSS 变量，做到与宿主明暗外观无缝统一。
- **桌面端弹出窗多风格可定制**：
  - Web 主端、嵌入式插件与 V2 桌面弹出窗（`compact-toast` / `floating-preview` / `spotlight-modal`）100% 共享同一套 CSS Token，支持用户自由切换配色皮肤与弹窗形态。

## Colors

- **色彩预算控制（<= 5%）**：颜色只落在状态语义、审阅结论、差异标记与数据趋势上，绝不给导航栏或普通容器大面积上色。
- **状态语义**：
  - `primary`（深青 `#1b6c80` / 暗色模式翡翠青 `#34d399`）：当前选中态指示与唯一主动作。
  - `success`：验收通过（`approved`）与改后正向变化。
  - `error`：打回修改（`changes_requested`）与异常失败率。
  - `warning`：待人工处理（`pending`）与 Spec 膨胀/过期提示。
- **画布底色独立控制**：截图对比区内置独立画布底色切换（深灰 / 浅灰 / 棋盘格），不随整体主题锁死，确保纯白网页截图和纯黑暗色截图都能看清边缘。

## Typography

- 正文与界面标签：`IBM Plex Sans` + 中文无衬线回退（`14px` 正文、`12px` 辅助元信息、`16px` 区块标题、`20px–22px` 主标题）。
- 代码路径、URL 引用、像素尺寸、快捷键提示与统计数字：`IBM Plex Mono` + `font-variant-numeric: tabular-nums` 保证数字列严格对齐。

## Layout

- **核心问题先行**：审阅页首屏必须一眼看到「当前待审条目是什么 + 改前/改后对比图或原型 + 通过/打回批注操作栏」，绝不把主要内容推到折叠线以下。
- **空间分配**：队列可折叠，审阅画布占主体宽度；决策操作区固定可见，支持键盘快捷键（`←/→` 切图、`1/2/3` 切换对比模式、`A` 通过、`R` 聚焦打回批注）。

## Elevation & Depth

- **扁平优先，极少用阴影**：表面层级依靠「1px 细边框」与「单阶背景明度差」区分，静态面板不加弥散阴影；仅浮层弹窗或悬浮快捷键提示可使用极轻边界阴影。

## Shapes

- 控件与按钮：`6px`
- 局部面板与批注卡：`8px`
- 主工作纸 / 外层画布容器：`12px–16px`

## Components

- 核心定制组件集中在 `web/src/components/`：
  - `VisualDiffCanvas`（并排 / 卷帘滑块 / 叠层切换 / 缩放平移 / 画布底色）
  - `PrototypeFrame`（URL & 本地路径 iframe 预览 + 桌面/移动视口切换 + 外链兜底）
  - `DecisionBar`（逐图批注、整单通过/打回、结构化 JSON 回执预览）
  - `QueueList`（状态筛选、快捷键切换、清零空态）

## Do's and Don'ts

- **Do**：用真实可核对的尺寸、路径、URL 与数字；把颜色留给数据与状态；为白底截图提供深色/棋盘格画布衬底。
- **Don't**：不要给导航栏加彩虹渐变或发光效果；不要用带图标圆底的假 KPI 瓷砖堆满首屏；不要在页面里直接写死色值字面量；不要在默认状态复制用户的本地截图文件。
