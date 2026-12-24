# 公开产物分享展示模式优化（讲解页直出 vs 原型套壳）

## Goal

讨论并设计 HTML 产物公开分享（`/s/{code}`）的去套壳直出/全屏模式，区分「原型评审」与「独立讲解页/汇报页」两类场景，避免双顶栏、双标题、双滚动条以及必须二次点击「新标签页打开预览」的割裂体验。

## Current Behavior & Pain Points

现状核实：
- `GET /s/{code}`（`internal/server/shares.go:338`）统一返回 `share.html` SPA 外壳；
- `PublicArtifactView` 与 `PublicArtifactMediaRenderer`（`web/src/components/PublicReadonlyViews.tsx:112-182, 341-380`）对所有 `kind === 'html'` 产物固定套上 4 层外壳：
  1. 顶部 Askify 导航栏（Logo + 主题切换）
  2. 产物元信息区（标题、HTML 徽标、摘要、文件名、体积、标签）
  3. 视口切换条（`铺满 / 1280 / 820 / 390` + `新标签页打开预览`）
  4. 限高 `iframe`（`h-[72vh] min-h-[480px]`），指向 `/api/share/{code}/media/{assetId}`
- **痛点**：
  - 对于 UI 原型（如移动端 H5 / 页面草图），视口切换和元信息卡片有价值；
  - 对于自带完整排版、导航栏与主题切换的独立 HTML（如 `askify-explainer` 生成的汇报页/架构图解/ELI5 讲解页），套壳后会出现**双顶栏、双主题切换、双标题摘要、双滚动条、画布偏窄**，访客不得不额外点一次「新标签页打开预览」才能正常阅读。

## Discussion Updates

- **2026-12-24（外壳精简与无壳配置）**：方向收拢为两层优化——① **先把有壳态彻底精简为全幅占满父容器**（去掉 `max-w-5xl` 居中留白、大标题元信息区与外层嵌套卡片，压缩为 36px 单行极薄顶条 + 详情 Popover，默认 100% 铺满，无论整页浏览还是嵌入右侧栏都能严丝合缝占满区域）；② **支持配置是否要外壳**（如「精简顶条」vs「无壳直出」）。
- **2026-12-24（顶部居中 HUD 与 Ask UI 双层头核查）**：
  - **无壳模式交互**：复用现有 `FullscreenHud` 交互语言（默认停靠 `top-center` 避开右上角按钮区，短暂展示后自动收起为 20px 贴顶半透明拉条，悬停/点击滑出胶囊看详情、展开外壳或新标签打开，且可彻底关闭），单产物场景关闭 `enableKeyboardNav` 避免抢占讲解页 `← / →` 翻页键。
  - **Ask UI 双层头排查**（待确认是否纳入同批或拆子项）：核实 `MediaAssetRenderer.tsx:320-396, 650-658` 与 `PrototypeFrame.tsx:611-698`，目前在工作台/Ask 卡片渲染 HTML 附件时，外层 `MediaAssetRenderer` 已画了 `headerBar`（含文件名、`渲染/源码`、`HTML 原型` 徽标、`全屏预览`、`下载`、`新标签`），内层 `PrototypeFrame` 又因 `showViewportBar={!compact}` 再画了一层控制条（`铺满 / 1280 / 820 / 390` + 重复的 `新标签打开`）。建议将视口切换控件提升/合并进外层单行 `headerBar`（或给 `PrototypeFrame` 增加 `hideOpenNewTab` 并在外层合并成单行工具条），彻底消除双层头和重复的「新标签」入口。
- 交互对比原型：`docs/prototypes/07-v0.7-multi-user/27-public-artifact-shell-modes.html`（已升级无壳态顶部居中可收起 HUD 拉条，支持现场切换「精简全幅 / 无壳直出 / 旧版套壳」、「整页占满 / 右侧栏占满」、「独立讲解页 / UI 原型页」与三套皮肤）。

## Candidate Options（待讨论选型）

### 方案 A：分享链接增加展示形态（`presentation`: `direct` 直出 vs `framed` 原型框）

在 `ShareLink` 模型、创建分享弹窗及 `askify share create` CLI 增加展示形态选项（仅作用于单 HTML 产物只读分享，多方案对比/Task/Ask 仍保持现有结构）。`direct` 的具体渲染有两种技术路线：

- **路线 A1：服务端直出 / 重定向到原生 HTML**
  - 无密码且链接有效时，访问 `/s/{code}` 直接返回或 302 跳转至 `/api/share/{code}/media/{assetId}`（同步计入 PV/UV，爬虫请求保留 OG/基础元信息）。
  - 有密码、已过期、已吊销或次数耗尽时，仍回落 `share.html` 展示解锁页或失效提示（解锁写入 scoped cookie 后自动跳转直出）。
  - **优点**：彻底零 iframe、原生滚动、原生标题与键盘快捷键（如 `← / →` 翻页）零阻隔，与点击「新标签页打开预览」体验完全一致。
  - **注意项**：需核对单文件与多文件归档（`d-xxx/` 相对资源路径）在 `/s/{code}` vs `/api/share/{code}/media/{assetId}/` 下的相对路径解析，以及同源 HTML 脚本访问边界（与当前点击「新标签页打开」边界一致，但变成默认入口后需明确预期）。

- **路线 A2：`/s/{code}` 无边框全屏铺满（Full-bleed `100vw × 100dvh`）**
  - 仍由 `share.html` 统一承载解锁、失效页、PV/UV 与主题同步，但 `direct` 模式下隐藏外层顶栏、标题区与设备栏，让 `iframe` 无边框铺满整个视口。
  - 可选提供一个极低干扰的悬浮角标（可收起/默认隐藏），仅用于切回「查看产物信息/原型视口」或「新标签打开」。
  - **优点**：URL 始终保持干净的 `/s/{code}`、多文件归档与提取码解锁零跳转逻辑，且保留 `iframe sandbox` 与 `postMessage` 主题联动能力。
  - **缺点**：仍有一层 `iframe`，全局键盘快捷键（如未点击 iframe 内部直接按 `← / →`）和浏览器地址栏标题需要额外桥接或聚焦处理。

### 方案 B：仅保留单壳层 + URL 参数 / 记忆切换（如 `?full=1`）

- 不改后端模型，只在前端增加全屏开关或 URL 参数。
- **优点**：改动极小；
- **缺点**：默认发出去的短链仍带套壳，或需要拼 query 参数，无法在创建分享时直观区分「原型」和「讲解页」。

## Open Questions（待确认）

1. **展示形态选择策略**：HTML 产物创建分享时，默认走 `direct`（需要切设备宽度时再勾「原型预览框」），还是按默认设置/产物标签自动推断？
2. **直出实现倾向**：偏好 **A1（零 iframe 原生直出/解锁后跳转）** 还是 **A2（`/s/{code}` 全屏无边框 iframe）**？
3. **非 HTML 产物边界**：图片、Markdown、PDF、音视频、对比快照、Task 分享是否维持当前展示外壳不变？
4. **CLI 顺手联动**：是否在本任务或后续任务中给 `askify artifact push` 补上 `--share view`（支持 `--presentation direct|framed`），一步推送讲解页并输出免密 `/s/{code}`？

## Verification Strategy（待定稿后细化）

- Go 单测：覆盖 `ShareLink` 展示形态校验、无密码直出/有密码解锁后跳转、过期/吊销拦截、单文件与目录归档相对路径及 PV/UV 计数。
- 前端单测与手工核验：覆盖分享弹窗形态切换、无套壳全屏渲染、原型框模式回归以及移动端/桌面端浏览器实测。

## Acceptance Criteria

- [x] 明确 HTML 产物分享的展示形态模型与默认策略：后端/CLI/弹窗新增 `shell` 配置（默认 `frameless` 无壳 + 顶部居中 HUD，可选 `slim` 36px 精简单行全幅外壳）。
- [x] 独立 HTML 讲解页通过公开分享链接打开后，默认 100% 全幅占满父容器，无双顶栏/双标题/双滚动条，顶部居中复用 `FullscreenHud` 贴边拉条（悬停滑出详情/展开外壳/新标签/原生全屏），且不抢占讲解页 `← / →` 翻页键。
- [x] UI 原型类 HTML 可通过创建配置或访客一键「展开外壳」切换 36px 精简顶条，保留视口切换（`铺满 / 1280 / 820 / 390`）、详情 Popover 与三套皮肤，且切换有壳/无壳时不刷新卸载 iframe。
- [x] Ask UI / 工作台 HTML 媒体预览（`MediaAssetRenderer` + `PrototypeFrame`）合并为单行顶栏，消除双层头与重复的「新标签」入口，且不影响 `CompareStage` 独立用法与 Ask 公开投票页。
- [x] 提取码解锁、过期/吊销/访问上限拦截与 PV/UV 统计保持一致且无越权暴露。

## Verification Evidence

- Go：`go vet ./...` 与 `go test -race ./...` 全包通过（含 `shares_readonly_test.go` 新增默认 `frameless` / 显式 `slim` / 非法 `shell` 400 校验）。
- Web：`biome check`（0 error）、`vitest run`（31 files / 132 tests，含禁止硬编码中文 UI 检查）与 `tsc --noEmit && vite build` 全部通过。

