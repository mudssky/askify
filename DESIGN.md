---
# DESIGN.md：遵循 google-labs-code/design.md（version alpha）。
# 已于 2026-12-19 锁定为「方案 I：可折叠清爽工作纸 + 漫画沉浸比选 + 三套皮肤切换」。
# front matter 固定记录默认（清爽工作纸浅色）主题 token；多套换肤映射见正文 Colors 表格。
version: alpha
name: askify
description: 面向 AI 研发协作的轻量本地比选、审阅与工作区观测工作台（可折叠清爽工作纸 + 漫画沉浸画布）
colors:
  primary: "#1b6c80"
  secondary: "#2f70bb"
  neutral: "#5a626b"
  success: "#1e7b4f"
  warning: "#92400e"
  error: "#c4242a"
  text: "#131518"
  text-secondary: "#5a626b"
  border: "#e3e8ec"
  background: "#ffffff"
typography:
  body:
    fontFamily: "\"IBM Plex Sans\", \"PingFang SC\", \"Microsoft YaHei\", system-ui, sans-serif"
    fontSize: 14px
    lineHeight: 1.5
  caption:
    fontFamily: "\"IBM Plex Mono\", ui-monospace, monospace"
    fontSize: 12px
    lineHeight: 1.5
rounded:
  sm: 6px
  md: 8px
  lg: 14px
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

`askify` 定稿采用 **方案 I（可折叠工作纸 + 漫画沉浸比选）**（参考原型：`docs/prototypes/prototype-i-unified-workbench.html` 与嵌入式/弹窗补充：`docs/prototypes/prototype-h-v2-embed-popup.html`；V1.0 完整实施规格见 `docs/v1-spec.md`）：

- **长期工作舒适度优先**：以低饱和蓝灰 L 型外框 + `1px` 细边圆角工作纸承载全部综合模块（单展示与多方案比选 / Ask 提问卡 / 工作区观测 / Skills 扩展 / 外观与路由设置），零阴影、零视觉噪声；
- **画布空间最大化**：常态侧栏默认折成 **54px 极窄图标轨**（支持 `图标轨 ↔ 完整文字侧栏 ↔ 彻底隐藏` 三态循环），多推送队列**默认收起**、管理多条推送时一键展开；
- **漫画沉浸模式（`F` 键）**：一键隐去全部外框，作品铺满全屏，支持点击边缘翻页、一滚一屏、横向画廊滚与工具栏静默淡出，按 `Esc` 退回常态工作台；
- **设计档位与路线**：标准档 · 路线 ①（轻原语 + 源码可控，内置三套皮肤切换、CSS 变量语义映射、克制扁平层级）；
- **前端技术栈**：React + Vite + TypeScript + Tailwind CSS v4 + 轻量 shadcn/无样式原语（页面层一律使用 `--askify-*` 语义变量，不写死颜色字面量，不引入重型后台 UI 框架）。

## Colors & Themes

色彩预算控制在 `<= 5%`，颜色只用于当前选中态、状态语义与数据焦点。内置 3 套一键切换皮肤（Web 主端、嵌入式面板与 V2 桌面弹窗 100% 共用同一套变量名）：

| CSS 变量 | 清爽工作纸 `sheet`（默认） | 护眼暖米 `sepia` | 暗房深灰 `darkroom` | 用途 |
| --- | --- | --- | --- | --- |
| `--askify-ground` | `#f3f6f8` | `#f1ece2` | `#0e1013` | 外层 L 型工作台底色 |
| `--askify-surface` | `#ffffff` | `#fdfbf6` | `#15181d` | 工作纸与卡片表面 |
| `--askify-raised` | `#f7f9fb` | `#f6f2e9` | `#1b1f26` | 次级抬升面板与控件底 |
| `--askify-canvas-well` | `#f4f6f8` | `#f3eee3` | `#0a0c0f` | 对比画布背景槽 |
| `--askify-border` | `#e3e8ec` | `#e2dacb` | `rgba(255,255,255,0.09)` | 1px 细边框 |
| `--askify-text` | `#131518` | `#262018` | `#eef1f5` | 主文字 |
| `--askify-muted` | `#5a626b` | `#706556` | `#8a94a3` | 次级说明文字 |
| `--askify-accent` | `#1b6c80` | `#1f6f54` | `#34d399` | 主动作与选中态 |
| `--askify-positive` | `#1e7b4f` | `#1f6f54` | `#34d399` | 验收通过 / 正向变化 |
| `--askify-warning` | `#92400e` | `#9a5514` | `#f59e0b` | 待处理 / 预警提示 |
| `--askify-negative` | `#c4242a` | `#b42d2d` | `#f87171` | 打回修改 / 错误 |

- **画布底色独立开关**：截图对比区支持独立切换深底 / 浅底 / 棋盘格，不随整站主题锁死，确保纯白或纯黑截图边缘清晰可见。

## Single Showcase, Ask UI & Multi-Candidate Modes

依据条目类型与候选数量 `N` 自动匹配最干净的界面，不堆砌多余控件：

0. **单产物展示（`N == 1`）与 Ask 提问卡（`kind: ask`）**：
   - 仅推送 1 张图 / 1 个 HTML / 1 个 URL / 1 份 Markdown 报告时，隐藏网格与对比切换栏，全幅清爽展示；
   - `ask` 提问卡用于替代任意 Harness 终端内置 Ask UI，清晰展示单选/多选选项（标出推荐项）与自由文本输入；顶栏常驻极轻的决策路由模式开关（`人工` / `全自动规则` / `主 Agent 托管`）。
1. **网格海选（Grid）**：`N >= 3` 时默认入口，一行 2 列（宽屏可选 3 列），支持一键「排除（变暗）」与「选它」，点击卡片直接放大；
2. **漫画翻页（Flip）**：单页完整呈现，支持键盘 `← / →` 与点击屏幕左右边缘翻页，不限页数；
3. **竖向一滚一屏（Vertical Snap）**：`scroll-snap-type: y mandatory` 整屏吸附，一滚一个完整方案；
4. **横向画廊滚（Horizontal Snap）**：左右平滑滚动，方便自然扫视相邻方案；
5. **双方案 PK / 卷帘（2-up & Wipe）**：`N == 2` 时默认入口；`N >= 3` 时支持任选任意两个候选进行并排对照或拖拽卷帘滑块 PK（HTML/URL 网页原型自动切换为双 iframe 同时交互对比）。

## Embed & Desktop Popup Compatibility

- **原生无外框嵌入模式（`?embed=1`）**：
  - 自动隐藏顶栏、左侧导航轨与外层工作纸边距，仅保留精简切换条、核心对比画布与底部反馈条，支持窄侧栏（`>= 340px`）自适应，直接以 iframe / WebView 嵌入 DSH 插件或 IDE 侧栏；
  - 支持通过 URL 参数（`?theme=sheet|sepia|darkroom|inherit`）或 `postMessage` 注入宿主主题变量，自然融入宿主明暗外观。
- **桌面端弹出窗多风格可定制（V2）**：
  - Web 主端、嵌入式插件与桌面弹出窗共享 100% 同一套 `--askify-*` 皮肤变量；
  - 弹出窗支持多风格切换（`floating-deck` 悬浮选片窗 / `compact-capsule` 极简灵动胶囊 / `spotlight-center` 快捷键居中速选窗）。

## Typography

- 正文与界面标签：`IBM Plex Sans` + 中文无衬线回退（`14px` 正文、`13px` 紧凑控件、`12px` 辅助元信息、`16px–20px` 标题）。
- 路径引用、URL、像素尺寸、统计数字与快捷键提示：`IBM Plex Mono` + `font-variant-numeric: tabular-nums`。

## Layout

- **核心问题先行**：打开即直达当前比选画布与决策条，不堆砌无意义的欢迎横幅或假 KPI 瓷砖；
- **三态侧栏 + 按需队列**：默认图标轨 `54px` + 队列收起，按需展开为 `200px` 完整导航与 `264px` 多推送队列；
- **快捷键一等公民**：`F` 切换漫画沉浸模式、`Esc` 退出全屏、`← / →` 翻页、`1-5` 切换比选视图。

## Elevation & Depth

- **扁平优先，极少用阴影**：静态界面全部依靠 `1px` 细边框与单阶明度差表达层次，绝不堆砌弥散阴影或彩虹渐变；仅浮动回执提示和桌面弹出窗使用轻盈边界阴影。

## Shapes

- 控件与按钮：`6px`
- 局部面板与候选卡片：`8px–10px`
- 主工作纸容器：`14px`

## Components

核心前端组件收敛在 `web/src/components/`：
- `WorkbenchShell`（三态可折叠侧栏 + 按需队列 + `?embed=1` 嵌入降级 + 皮肤切换）
- `CompareStage`（网格 / 漫画翻页 / 竖向一滚一屏 / 横向画廊 / 任选两项并排与卷帘 PK）
- `PrototypeFrame`（URL & 本地路径只读代理 iframe 沙箱 + 桌面/移动视口切换）
- `DecisionBar`（胜出方案标记、排除列表、批注输入、通过/打回及回执 JSON 预览）
- `TelemetryPanel`（V1.1 挂载：消费 FernFlow v0.4.0 JSON/JSONL 契约）

## Do's and Don'ts

- **Do**：默认只记本地路径或 URL 引用，不拷贝待审文件；把颜色留给状态与作品本身；保证 2 方案和多方案使用同一套干净心智。
- **Don't**：不要在常态页面里写死任意色值字面量；不要在 `web/` 中引入 Wails 专有 JS 绑定；不要用重阴影和花哨渐变制造视觉疲劳。
