# 前端外观与字体定制：字体全套设置、系统主题跟随与阅读体验增强

## Goal

在统一设置页 `SettingsView` 的外观区块内提供全套字体定制、6 项外观与阅读体验增强以及 HTML 首帧防闪烁脚本，让不同屏幕与阅读习惯的用户都能即时调出最舒适的工作台外观。

## Requirements

### 1. 全套字体设置（本机 `localStorage` 独立存储）
- **界面整体字号 / 缩放**：提供多档预设（如 `90%` 紧凑 / `100%` 标准（默认）/ `110%` 舒适 / `120%` 大号），通过根 CSS 变量统一缩放工作台字号，确保看板、任务树与比选栏不发生错位溢出。
- **Markdown 阅读独立排版**：提供独立的 Markdown 正文字号档位（如 `13px` / `14px` 默认 / `15px` / `16px` / `18px`）与行高预设（紧凑 / 标准 / 舒展），实时作用于任务抽屉、Spec 预览和 Markdown 审阅页。
- **正文与等宽字体族（含自定义字体名）**：
  - 正文字体预设：默认（IBM Plex Sans + 系统中文）、系统原生无衬线、偏阅读衬线/圆润中文回退，以及允许用户输入本机已安装字体名（安全拼接回退链，防止非法 CSS 注入）。
  - 等宽字体预设：默认（IBM Plex Mono）、JetBrains Mono、Cascadia Code、Fira Code、系统等宽，以及支持自定义输入本机等宽字体名。
- 提供外观区即时预览样例与「恢复默认外观」一键重置按钮。

### 2. 6 项外观与阅读体验增强
1. **跟随系统明暗（`system` 模式）**：在皮肤选择中支持「跟随系统」，监听 `prefers-color-scheme`，系统暗色自动切换 `darkroom`，系统浅色可选择映射为 `sheet`（默认）或 `sepia`。
2. **界面密度（`comfortable` / `compact`）**：默认标准密度；切为紧凑模式后适当收紧看板卡片、任务列表行、侧栏与工具栏间距，提升多仓同屏信息量。
3. **主强调色预设（Accent Preset）**：在克制用色原则下提供 4 组低饱和强调色预设（默认青蓝 / 苔绿 / 钴蓝 / 暖琥珀），自动适配三套皮肤的浅/暗对比度（含 `--ab-accent`、`--ab-accent-soft`、`--ab-accent-fg`）。
4. **默认侧栏形态与截图画布默认底色**：在外观设置中显式配置启动默认侧栏形态（图标轨 / 展开 / 隐藏）与比选画布默认底色（随主题 / 浅白 / 深黑 / 棋盘格），并与当前会话状态联动记忆。
5. **减弱动效（Reduced Motion）**：支持「跟随系统 / 始终开启 / 始终减弱」三态，减弱时关闭 CSS 过渡动画、加载微动效与 `CelebrationFX` 粒子效果。
6. **Markdown 阅读宽幅与代码块自动换行**：提供阅读列宽（`readable` ~76ch 居中最佳阅读宽 / `full` 铺满宽度）与代码块自动换行开关，同步生效于工作区文档抽屉与 Markdown 审阅视图。

### 3. HTML 首帧防闪烁与跨端同步契约
- 在 `web/index.html` 与 `web/popup.html` 的 `<head>` 注入极简同步初始化脚本，在首帧绘制前读取 `localStorage` 外观偏好，立即设置 `data-theme`、密度/动效/强调色属性、字体 CSS 变量及对应皮肤的内联底色，消除从默认浅色跳变到暗色/暖米的闪烁。
- 保留对旧版 `localStorage` 主题键的向后兼容迁移；`?embed=1` URL 显式传入的 `?theme=...` 参数优先级高于本机缓存。
- 预留与桌面壳的主题同步约定：当解析后的有效皮肤（`sheet` / `sepia` / `darkroom`）发生变化且当前处于桌面壳回环网关时，以 best-effort 方式同步给 `/_desktop/api/prefs`（失败静默忽略，供子任务 `12-20-desktop-anti-flash-and-memory-policy` 消费）。

## Verification Strategy

- **前端单元测试**（`pnpm --dir agents/agent-bench/web test`）：覆盖外观偏好模型解析、旧存储键迁移、非法值与自定义字体名清洗兜底、系统主题跟随解析（`system` + 浅色映射）、强调色/缩放档位到 CSS 变量映射逻辑。
- **构建与类型检查**：`pnpm --dir agents/agent-bench/web build`（`tsc --noEmit` + Vite 生产打包，含 `index.html` 与 `popup.html` 双入口）及 `go -C agents/agent-bench test -race ./...`。
- **手工视觉核验**：分别在 `sheet`、`sepia`、`darkroom` 与 `system` 模式下刷新页面确认无首帧白闪；在任务抽屉与看板页验证字体缩放、自定义字体、紧凑密度、强调色、减弱动效与 Markdown 宽幅/换行切换均即时生效且不破坏布局。

## Acceptance Criteria

- [x] 统一设置页外观区支持界面字号缩放、Markdown 独立字号/行高、正文与等宽字体预设及自定义字体名输入，刷新页面后本机持久化生效，且一键重置可恢复默认。
- [x] 皮肤支持「跟随系统」（含浅色对应 `sheet`/`sepia` 可选），操作系统切换明暗时页面实时响应。
- [x] 界面紧凑密度、4 组强调色预设、默认侧栏形态/画布底色、减弱动效（含关闭庆祝粒子）、Markdown 列宽与代码自动换行均可配置并即时生效。
- [x] `darkroom` / `sepia` 皮肤下刷新 `index.html` 与 `popup.html` 时，首帧即呈现对应底色与字体配置，无默认浅色闪白。
- [x] 新增前端逻辑单测与全量 `tsc --noEmit && vite build` 全部通过（4 测试文件 / 23 用例全绿）。
- [x] 真机交互收尾修复：`tokens.css` 皮肤作用域收紧到 `html[data-theme]` 根治 `<body>` 覆盖强调色/字体变量问题，并新增 `AppearancePreview.tsx` 实时联动预览台。

## Delivery & Spec Review

- **本地提交（`agents/agent-bench`）**：`f009c84`
- **规范**：无需更新 — 本次仅沿用并扩展既定 `DESIGN.md` `--ab-*` 皮肤变量与 `AGENTS.md` 前端零桌面绑定约定，未引入新的跨仓工程规范或冲突旧规范。
