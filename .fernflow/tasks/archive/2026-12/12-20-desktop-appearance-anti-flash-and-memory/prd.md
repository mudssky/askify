# 桌面与外观体验增强：字体设置、WebView 防白屏与后台内存治理

## Goal

围绕 `agent-bench` 的长期桌面与 Web 日常使用舒适度，统筹交付全套字体与外观定制、WebView 打开零白屏以及面向低内存设备的后台可选释放策略。

## Confirmed Decisions

- **字体配置全套**：界面字号缩放 + Markdown 阅读独立字号/行高 + 正文/等宽字体族（含自定义本机字体名），按本机 `localStorage` 独立保存，适配不同电脑屏幕 DPI。
- **外观增强 6 项全纳入**：跟随系统明暗、界面紧凑密度、主强调色预设、默认侧栏形态与画布默认底色显式配置、减弱动效开关、Markdown 阅读宽幅与代码块自动换行。
- **后台内存策略默认不释放**：默认保持 `keep`（常驻极速，不释放主窗/弹窗 WebView）以确保日常秒开体验；低内存释放策略（闲置自动释放 / 关闭即释放 / 弹窗闲置回收 / 手动一键释放）作为可选配置，供内存吃紧的设备按需开启。
- **按独立可交付成果拆分为 2 个子任务**（均归属 `agents/agent-bench`）：
  1. `12-20-appearance-typography-and-reading-prefs`：前端外观与字体全套设置、阅读增强与 HTML 首帧防闪烁脚本（独立交付，Web 与嵌入态立即可用）。
  2. `12-20-desktop-anti-flash-and-memory-policy`：Wails v3 桌面壳原生底色同步、主窗首帧显现、SSE 软导航与可选后台低内存策略（依赖子任务 1 的主题与视图状态契约）。

## Shared Constraints

1. **前后端零桌面绑定红线**：`web/` 仅通过标准 HTTP + SSE（含回环网关 `/_desktop/api/...`）与桌面壳交互，严禁引入 Wails 专有 JS 绑定；旧版桌面壳或纯浏览器访问时缺失 `/_desktop/api/...` 必须静默降级。
2. **统一设置页整合**：所有外观、字体与桌面端低内存配置一律整合在 `SettingsView` 内，不新增独立设置页。
3. **皮肤变量与克制设计**：严格复用并扩展 `web/src/tokens.css` 的 `--ab-*` 语义变量（兼容 `sheet` / `sepia` / `darkroom`、Web 主端、`?embed=1` 与 `popup.html`），不写死杂乱颜色与任意字号。
4. **单仓与测试边界**：遵循 `agents/agent-bench/AGENTS.md`，根目录 `go.mod` 不引入 Wails/CGO；前端只测偏好解析、缩放/主题映射、状态同步等逻辑，不写纯样式或静态 DOM 测试。

## Verification Strategy

- 各子任务独立完成自身 `go test -race ./...`、`pnpm --dir agents/agent-bench/web test` 与构建验证。
- 两个子任务全部交付后，执行一次跨子项集成核验（暗色皮肤 + 自定义字号/密度配置下，测试冷启动、最小化到托盘触发可选释放策略后重新唤起、以及从置顶弹窗跳转条目，确认零白屏、外观配置与原视图现场完整恢复）。

## Acceptance Criteria

- [x] 子任务 `12-20-appearance-typography-and-reading-prefs` 独立验收通过（单测与生产构建全绿）。
- [x] 子任务 `12-20-desktop-anti-flash-and-memory-policy` 独立验收通过（Go `-race` 单测、前端单测与 Windows 桌面壳交叉编译全绿）。
- [x] 跨子项真机人工核验：已在自托管服务端容器与 macOS 桌面端完成端到端实测，用户确认外观实时生效、预览直观且体验无问题。

## Delivery & Spec Review

- **本地提交（`agents/agent-bench`）**：`217e557`、`170449e`、`f009c84`
- **规范**：无需更新 — 全部改动遵守既有 `AGENTS.md` 与 `DESIGN.md` 边界，无新增跨项目强制规范或需淘汰条目。
