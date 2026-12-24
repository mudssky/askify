# 产物库非图片类型渲染缩略图与可视化卡片预览

## Goal

为 HTML 原型/讲解页、Markdown、代码、PDF、视频、表格、Office、3D 模型等非图片产物提供可辨识的卡片缩略图或微缩渲染预览，解决产物库网格（Grid）卡片视图中除图片外清一色图标占位、无法一眼区分内容的问题。

## Current Behavior & Constraints

现状核实：
- **前端网格卡片**（`web/src/components/ArtifactLibraryView.tsx:1555-1613`）：仅当 `entry.kind === 'image' && Boolean(entry.preview_url)` 时渲染 `<img loading="lazy">`，其余所有非图片类型（`html` / `markdown` / `code` / `pdf` / `table` / `office` / `video` / `audio` / `model` / `url` / `file`）统一退化为「居中图标 + 单行文件名」占位卡。
- **图片卡片裁切隐身问题（已复现）**：当前图片缩略图使用 `h-full w-full object-cover`（居中放大裁切）且底色为浅灰 `--askify-raised`；遇到「顶部留白、主体在底部」的细长/白底截图时，`object-cover` 会直接把有效内容裁出可视区，且白底与卡片底色融为一体，导致卡片看起来完全空白（应改为 `object-contain` + 对比画布底纹/细边）。
- **后端产物模型**（`internal/core/artifact.go`）：`StandaloneArtifact` 与 `ArtifactEntry` 尚无持久化缩略图字段（如 `thumbnail_ref` / `thumbnail_url`）或轻量内容摘录字段（如 `preview_excerpt`）。
- **部署与架构红线**（`AGENTS.md`、`Dockerfile`）：Askify 核心是纯 Go 单二进制 + `alpine:3.20` 极简容器（无内置 Chromium / LibreOffice / ffmpeg），严禁为了缩略图把重型无头浏览器强塞进默认二进制或默认容器镜像。

## Discussion Updates

- **2026-12-24（否决网格活 `iframe` + 开源工具调研）**：
  - **已明确排除**：在网格卡片列表里直接挂载缩小版活 `iframe`（无论是否禁 JS，多卡片并发维护独立文档/合成层都容易造成滚动掉帧、内存暴涨与样式/脚本副作用）。网格卡片层统一收敛为「**静态 `<img>` 缩略图**（HTML/PDF/Video/Image/Office/3D）」+「**纯 DOM 迷你排版摘要卡**（Markdown/Code/Table）」。
  - **GitHub 成熟开源工具候选**：
    1. **浏览器端单次捕获回传（零额外容器）**：`qq15725/modern-screenshot`（或 `bubkoo/html-to-image` / `zumerlab/snapdom`）用于同源 HTML/SVG 截图，`mozilla/pdf.js`（`pdfjs-dist`）用于 PDF 首页渲染，原生 `<video> + <canvas>` 用于视频首帧捕获；只在上传或首次点开详情时单张捕获压缩为小体积 WebP 回传，列表页永远只加载静态 `<img>`。
    2. **服务端外置渲染器（全自动高保真、不污染 Go 单二进制）**：Go 侧通过 `go-rod/rod` 或 `chromedp/chromedp` 连接外部可选 CDP（如 `chromedp/headless-shell`、`browserless/browserless` 或已有 `steel-browser` / `agent-browser-runtime`），或对接 `gotenberg/gotenberg`（Chromium + LibreOffice HTTP API）统一处理 HTML/URL/Office/PDF 截图。
    3. **纯 Go 轻量图片处理**：`disintegration/imaging`（纯 Go 零 CGO，用于压缩大尺寸图片缩略图）。
- **2026-12-24（优先级收拢与微缩 `iframe` 控性能备忘）**：
  - **排期结论**：本需求属于体验锦上添花项，紧迫性低，**当前暂不实施**，保留为低优先级规划项，待核心工作流稳定后再按需排期。
  - **若未来采用极简微缩 `iframe` 方案时的性能护栏**：
    1. `IntersectionObserver` 视口虚拟化：仅屏幕内卡片挂载 `iframe`，离开视口立即卸载回占位骨架，避免常驻内存累积；
    2. 滚动防抖（停顿 ~200ms 后再挂）+ 并发加载池限流（同时加载 ≤ 2~3 个）；
    3. 默认 `sandbox=""` 禁用脚本 + `pointer-events: none` + `tabIndex={-1}`（零定时器/动画开销，适合静态 HTML/SVG 讲解页；纯客户端 JS 渲染页需靠静态封面兜底）；
    4. 虚拟视口收敛到 `800×500` 或 `960×600` 再等比缩放，并给卡片容器加 `contain: strict`；
    5. 极简替代思路：卡片常驻纯标题/摘要，仅悬停停顿 300ms 时对当前单张卡片加载预览（整页任意时刻最多 1 个 `iframe`）。
  - **各格式分流策略（不硬套 `iframe`）**：
    - `image`：`object-contain` + 轻微对比底纹/细边，完整显示不裁切；
    - `html`：简单期可用受控微缩 `iframe`（禁 JS + 视口虚拟化或悬停加载），远期切静态封面图；
    - `markdown` / `code` / `table`：不用 `iframe`，用纯 DOM 迷你排版卡（前 5~6 行文本/代码或 3×4 迷你表格）；
    - `video`：`<video preload="metadata" muted playsInline>` 原生出首帧（可加 `#t=0.1` 避黑帧）；
    - `pdf`：慎用 `iframe`（带浏览器插件工具栏且重），简单期做信息卡，要封面用 `pdfjs-dist` 渲染第 1 页到小 `<canvas>`；
    - `office` / `model`：浏览器不支持直接 iframe 或多 WebGL Context 易崩，简单期做类型摘要卡，远期靠首次打开详情时 canvas/渲染器回填静态图或 Gotenberg；
    - `audio` / `url`：轻量元信息卡（音频时长/波形条、外链域名 Favicon + 路径摘要，避免外站 `X-Frame-Options` 拦截）。

## Candidate Options（待讨论选型）

### 方案 1：纯前端轻量实时微缩预览（零后端存储膨胀、最快见效）

在网格卡片中按产物类型做差异化微缩渲染（统一挂载 `IntersectionObserver` 视口懒加载，离开视口释放或暂停）：
- **`html`**：虚拟宽画布（如 `1280×800`）按容器比例 `transform: scale(...)` 微缩的只读 `iframe`（`pointer-events: none`、`loading="lazy"`、限制同时渲染数量），直接看到首屏排版与 SVG 图解。
- **`markdown` / `code` / `table`**：展示迷你纸张/代码块/3×4 表格缩略卡（数据源可由后端随列表附带轻量 `preview_excerpt`，或前端按需懒拉前 2KB 文本）。
- **`video`**：`<video preload="metadata" muted playsInline>` 自动停在首帧出画面。
- **`pdf` / `office` / `model` / `audio` / `url`**：按文档类型呈现更有辨识度的视觉骨架卡（如域名/波形/文档页头预览）。

- **优点**：零新依赖、不增加对象存储开销、存量产物立即生效。
- **缺点**：重型 JS 渲染的 HTML 原型在禁脚本沙箱下可能只见骨架，开脚本又需严格控并发；PDF / Office / 3D 难以在列表页批量实时渲染高清封面。

### 方案 2：持久化缩略图槽位 + 前端轻量微缩兜底（推荐 · 分层演进）

结合「静态封面图（秒开、零卡顿、全类型通吃）」与「无封面时自动降级为方案 1 轻量实时预览」：
1. **数据模型与接口（底座）**：
   - 给 `StandaloneArtifact` / `ArtifactEntry` 增加可选 `thumbnail_ref`（复用既有 Blob/S3 存储 `f-*` WebP/PNG 缩略图）与衍生 `thumbnail_url`（公开分享时自动走受控代理，零越权）；
   - 新增 `PUT /api/artifacts/{id}/thumbnail` 与 CLI 参数 `askify artifact push/update --thumb <path>`；
   - 原地重推内容（`PUT /api/artifacts/{id}/content`）时同步清除旧缩略图或接受新缩略图，防止封面与新版内容错位。
2. **低成本缩略图生成来源（按需叠加，互不阻塞）**：
   - **推送端附带**：`askify-explainer` / Agent / CLI 推送产物时顺手传入 `--thumb`；
   - **浏览器端无感回填**：用户首次打开产物详情预览视频/PDF/3D/HTML 等时，前端在浏览器空闲时捕获一帧压缩为小体积 WebP（如 `480×300`，< 30KB）静默回传服务端缓存，后续所有成员与设备秒开静态 `<img>`；
   - **外置可选渲染器（远期扩展）**：预留配置口对接独立 CDP / Playwright sidecar，默认不启用、不污染主镜像。
3. **无封面降级兜底**：
   - 未生成持久化缩略图时，前端卡片按方案 1 展示实时微缩预览（Markdown/Code 迷你排版 + HTML 懒加载微缩首屏 + Video 首帧），保证「永远不是干巴巴的纯图标」。

### 方案 3：服务端内置无头浏览器异步截图 Worker

上传产物后由服务端统一拉起 Headless Chromium / LibreOffice / ffmpeg 生成全格式缩略图。
- **优点**：上传即自动覆盖所有格式（含外链 URL、重 JS 原型、Office、PDF）。
- **缺点**：显著拉高镜像体积与内存占用，引入 SSRF / 沙箱隔离复杂度，违背 Askify 轻量单二进制初衷；更适合作为方案 2 的可选外置能力而非核心强依赖。

## Open Questions（待讨论拍板）

1. **路线选择**：倾向 **方案 2（持久化缩略图槽位 + 前端轻量微缩兜底）** 分期落地，还是先只做 **方案 1（纯前端微缩预览）** 快速验证体感？
2. **HTML 卡片实时微缩的安全与性能取舍**：在无静态封面图、使用微缩 `iframe` 展示 HTML 卡片时：
   - **选项 A（保守轻量）**：`sandbox=""`（禁 JS），对 `askify-explainer` 静态 SVG 讲解页/纯 HTML 原型秒出画面且零 CPU 开销，但纯客户端 JS 渲染的页面会空白；
   - **选项 B（有限放开）**：`sandbox="allow-scripts allow-same-origin"` + 仅视口内渲染 + 并发上限（如最多 6 个活跃卡片）+ 渲染完可尝试静止或延迟加载，兼容性好但略吃内存。
3. **文本类产物（Markdown / Code / Table）摘要来源**：倾向在产物入库/原地重推时由后端截取前 ~500 字存为 `preview_excerpt` 随列表直接下发（零额外 HTTP 请求），还是前端对可见卡片按需 `Range` 拉取？
4. **哪些类型需要纳入首期优先覆盖**：建议首期优先覆盖最高频的 **`html`、`markdown`、`code`、`video`、`pdf`**（加持久化封面接口），`office` / `model` / `url` 放二期或依赖封面回填？
5. **列表视图（List）是否同步展示小缩略图**：还是首期只优化网格卡片视图（Grid）？

## Verification Strategy（待定稿后细化）

- Go 单测（若采用方案 2）：覆盖 `thumbnail_ref` 读写、多用户归属鉴权、原地重推时旧缩略图失效/替换、公开分享受控代理与越权拦截。
- 前端单测与真机核验：覆盖缩略图渲染策略分派（静态封面优先 vs 实时微缩降级）、懒加载与并发上限控制、暗房/暖米/浅纸三皮肤下的卡片可读性，以及多卡片滚动性能实测。

## Phase 1 Confirmed Scope（本次实施：前两档轻量可复用缩略图）

1. **抽离独立可复用组件 `web/src/components/artifacts/ArtifactThumbnail.tsx` + 纯逻辑/缓存模块 `web/src/lib/artifactThumb.ts`**：
   - 预留可选 `thumbnailUrl` / `artifact.thumbnail_url` 静态封面槽位（优先级最高，后续接入后端封面生成零破坏）；
2. **第一档（超高性价比、零额外请求/极低开销）**：
   - `image`：改为 `object-contain` + 留白 + `.canvas-bg-checker` 对比底纹与细边，彻底解决细长/白底截图裁切隐身问题，加载失败平滑降级兜底卡；
   - `video`：进视口后按需挂载 `<video src="${url}#t=0.1" preload="metadata" muted playsInline>` 原生出首帧并附播放角标；
   - `url`：纯前端解析域名 + 路径 + 摘要渲染链接预览卡，不发外站请求；
   - 内联 `markdown` / `code` / `csv|tsv`：直接渲染纯 DOM 迷你排版卡 / 代码块 / 3×4 迷你表格；
   - 兜底卡（`html` / `pdf` / `office` / `xlsx|xls` / `audio` / `model` / `file`）：格式图标 + 扩展名色标 + 体积 + 最多 2 行 `description` 摘要（缺省显示文件名）。
3. **第二档（轻量进阶：文件型文本与表格按需摘录预览）**：
   - 文件型 `markdown` / `code` / `csv|tsv`（排除二进制 `.xlsx`/`.xls`）在进入视口后通过 `Range: bytes=0-4095` + 流式 4KB 上限读取（读满即取消）+ 最多 4 并发限流 + 模块级 LRU 缓存（按 `preview_url|updated_at` 做键，原地重推自动失效）渲染迷你文档/代码/表格预览。
4. **明确延后（第三档 · 远期按需扩展）**：
   - 涉及封面生成或高内存开销的 `html`（无头截图/受控微缩 iframe）、`pdf`（`pdfjs-dist`）、`office`（Gotenberg/LibreOffice）、`3D model`（WebGL 截图回填）及后端持久化 `thumbnail_ref` 槽位延后，不纳入本次交付。

## Acceptance Criteria（Phase 1）

- [x] 抽离独立可复用的 `ArtifactThumbnail` 组件并接入 `ArtifactLibraryView` 网格卡片视图，预留 `thumbnailUrl` 静态封面扩展口。
- [x] `image` 卡片采用 `object-contain` + 对比画布底纹与细边，白底/细长截图完整呈现不裁切隐身。
- [x] `video` 卡片按视口懒加载首帧画面，`url` 展示域名+路径+摘要卡，其余无封面类型展示格式徽标与最多 2 行说明摘要。
- [x] `markdown`、`code` 与文本型 `table`（CSV/TSV，含内联与文件型）均能渲染纯 DOM 迷你排版/代码块/3×4 表格预览；文件型采用 4KB 截断读取 + 视口懒加载 + 并发限流 + 缓存（原地重推后 `updated_at`/`preview_url` 变化自动刷新）。
- [x] `artifactThumb.ts` 核心分派、解析与截断缓存逻辑具备 Vitest 单元测试，前端 `biome check`、`tsc --noEmit`、`vitest run` 与 `vite build` 全部通过。

## Verification Evidence（Phase 1）

- `biome check`（5 个涉及文件）：0 error / 0 warning。
- `vitest run`：32 files / 139 tests 全通过（含新增 `src/lib/artifactThumb.test.ts` 7 项单测与无硬编码中文检查）。
- `tsc --noEmit && vite build`：构建成功，无类型错误。
- 规范：无需更新 — 本次仅抽离前端独立展示组件与纯工具函数，复用既有 `.canvas-bg-checker` token、`parseDelimitedText` 与 Vitest 规则，未引入新的全局架构约束。

