# 前端与桌面加载性能优化：轻量弹窗独立入口与 SPA 三层缓存

## Goal

将桌面置顶弹窗从 ~1.12 MB 的主 SPA bundle 中拆出独立超轻量入口，并补齐服务端静态资源缓存头、桌面网关 `/assets/*` 本地磁盘缓存与固定首选回环端口，让弹窗和主工作台在冷启动、重启与弱网环境下都能做到毫秒级秒开，同时保留「服务端发版、桌面端自动同步新前端」的灵活性。

## 背景与现状实测问题

在 V2.1 桌面端联调与打包中，实测暴露出四类影响首帧速度与重复请求体验的问题：

1. **弹窗窗口背负完整主 SPA（最明显瓶颈）**：
   - 当前 Vite 单入口构建产物 `web/dist/assets/index-*.js` 约 **1,124.54 kB**（gzip **330.64 kB**），外加 ~68 kB CSS 与大量 KaTeX 字体/数学渲染、Mermaid、代码高亮、`WorkspaceView`、`SettingsView`、`CompareStage` 等重型模块。
   - `desktop/popup.go` 当前加载 `/?popup=1&...`（复用同一个 `index.html`），导致一个只渲染标题、正文、0–4 个按钮和提示音的置顶浮窗，冷启动时必须完整下载并解析整包 1.1 MB JS 才能渲染首帧。
2. **服务端静态资源缺少 HTTP 缓存协商头**：
   - `internal/server/server.go` 的 `handleWebUI` 直接通过 `http.FileServer(http.FS(s.webFS))` 托管前端产物，且 `embed.FS` 默认零修改时间（zero `ModTime`），既没有给带内容哈希的 `/assets/*` 下发长期 `immutable` 缓存头，也没有给 `index.html` / `popup.html` 下发基于 `uiHash` 的 `ETag` 与 `304 Not Modified`。
3. **桌面端本地网关未缓存前端静态资源**：
   - `internal/desktop/gateway.go` 目前仅将 `/api/blobs/{blobId}` 接入了本地 LRU `DiskCache`，前端 `/assets/*` 每次仍全部穿透代理回源请求远端服务。
4. **桌面网关每次重启使用随机端口，导致 WebView2 缓存与本地偏好失效**：
   - `internal/desktop/gateway.go` 固定监听 `127.0.0.1:0`，每次桌面端重启 Origin 都会变化，不仅使 WebView2 原生 HTTP 缓存全部失效，也会让保存在 `localStorage` 中的主题、音效设置、快捷键模式等前端状态丢失。

## Scope（分阶段独立实测推进）

### 阶段一：独立零 React 原生 TS 弹窗入口（核心）

- **Vite 多页构建（MPA Entry）**：
  - 在 `web/vite.config.ts` 配置双入口：`index.html`（主 SPA）与 `popup.html`（桌面浮窗专用极简入口）。
  - 新增 `web/popup.html`、`web/src/popup.css` 与 `web/src/popup-main.ts`：纯原生 TypeScript 渲染（**零 React / ReactDOM 依赖**），直接复用现有 `web/src/lib/sound.ts`、`web/src/lib/api.ts`、`web/src/lib/workbench.ts` 纯函数与 `--ab-*` 皮肤 CSS 变量，严禁引入主站组件或重型依赖。
  - 目标：弹窗入口首包 JS 压至 **≤ 12 kB gzip**（较现状 323 kB gzip 缩减 >96%），解析与首次绘制时间显著缩短。
- **服务端托管与桌面端接入**：
  - `internal/server/server.go` 的 `handleWebUI` 正确托管 `/popup.html`（不走 SPA fallback 重写为 `index.html`）。
  - `desktop/popup.go` 默认改加载 `/popup.html?popup=1&kind=...&id=...`：新版远端直接命中零 React `popup.html`；旧版远端无 `popup.html` 时 SPA fallback 回落至 `index.html`，URL 中的 `popup=1` 仍自动进入旧版 `PopupView`，实现零开销向后兼容。

### 阶段二：主 SPA 重型组件自然按需拆包

- 对主工作台中非首屏必需的重型模块（`WorkspaceView`、`SettingsView`、`MarkdownView` / KaTeX / 代码高亮渲染器、`CompareStage` 等）实施 `React.lazy` + `Suspense` 动态拆包。
- 不强行配置 `manualChunks` 合并，按 Vite/Rollup 自然模块边界拆包，并在前后用同一测量口径实测首包体积与 chunk 分布。

### 阶段三：SPA 静态资源三层本地缓存与固定首选回环端口

- **第一层：服务端精准 HTTP 缓存头（`internal/server/server.go`）**
  - `/assets/*`（Vite 内容哈希文件名）：响应 `Cache-Control: public, max-age=31536000, immutable`。
  - HTML 入口（`/`、`index.html`、`popup.html` 及 SPA fallback）：响应 `Cache-Control: no-cache` + `ETag: "<uiHash>"`；请求携带匹配 `If-None-Match` 时直接返回 `304 Not Modified`，零流量确认前端版本是否最新。
- **第二层：桌面网关 `/assets/*` 本地磁盘缓存（`internal/desktop/gateway.go`）**
  - 在本地网关中拦截 `GET /assets/*` 请求并复用现有 `internal/cache.DiskCache`（按路径哈希映射安全缓存键，文件名已含构建内容哈希，天然无陈旧失效风险）。
  - 远端发版产生新哈希文件时自动按需回源缓存，旧哈希资源随 LRU 自动淘汰；桌面端冷启动、弹窗新建窗口时直接本机磁盘毫秒级返回。
- **第三层：桌面网关固定首选回环端口（`internal/desktop/gateway.go` + `internal/core/config.go`）**
  - 优先尝试绑定固定首选回环端口（默认 `127.0.0.1:41740`，支持配置项 `desktop.gateway_port` 覆盖），若端口被占用则平滑回退到 `127.0.0.1:0`（不阻断启动）。
  - 稳定 Origin 后，WebView2 原生磁盘 HTTP 缓存与 `localStorage`（主题、音效开关、快捷键习惯等）在重启后得以持久化复用。

## Non-Goals & 架构红线

- **不破坏零 Wails JS 绑定红线**：`web/` 继续只通过标准 HTTP（`/_desktop/api/*` + `/api/*`）与桌面端和后端交互，根目录 `go.mod` 严禁引入 Wails 依赖。
- **不将前端资源永久写死在桌面二进制内**：继续保持「远端升级 WebUI 后桌面端通过 HTML `ETag` 校验即可热同步」的架构，通过上述三层缓存解决速度问题，而非牺牲热更新能力。
- **不改动现有弹窗业务交互逻辑**：九宫格定位、首帧 `/_desktop/api/popup/ready` 防黑屏握手、`agent-bench:popup-refresh` 复用机制、1–4 快捷键直答与音效去重逻辑保持一致。

## Acceptance Criteria & Verification

1. **弹窗瘦身验证**：
   - 执行 `cd web && pnpm build` 后，检查 `web/dist/popup.html` 引用的 JS/CSS 产物清单，确认**零 React 运行时**且不包含 `WorkspaceView`、`SettingsView`、KaTeX 等主站重型模块，弹窗首包 JS gzip 体积 **≤ 12 kB**。
   - 桌面端实测冷启动弹窗与二次复用弹窗均正常渲染、防黑屏握手正常、音效与快捷回执正常。
2. **服务端缓存头单元测试**：
   - `GET /assets/<hashed>.js` 返回 `Cache-Control: public, max-age=31536000, immutable`。
   - `GET /` 与 `GET /popup.html` 返回 `Cache-Control: no-cache` 与 `ETag`，携带 `If-None-Match` 再次请求返回 `304 Not Modified`。
3. **桌面网关静态资源缓存单元测试**：
   - 首次通过桌面网关请求 `GET /assets/<hashed>.js` 回源上游并写入 `DiskCache`；第二次请求（即便上游关闭或计数验证）直接命中本地磁盘缓存返回 `200`，零上游请求。
4. **固定首选回环端口单元测试**：
   - 首选端口空闲时绑定成功；首选端口已被占用时自动回退到随机可用端口且网关正常工作。
5. **全量回归**：
   - `cd web && pnpm test && pnpm build`、`go test -count=1 -race ./...`、`(cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...)` 全部通过。

## Decisions Confirmed

1. **弹窗技术栈选型**：已确认采用 **Vite 多页入口 `popup.html` + 零 React 原生 TypeScript**，直接复用现有 `sound.ts`、`api.ts` 与 `--ab-*` 皮肤 CSS 变量，最大化压缩弹窗首包体积与内存占用。
2. **桌面网关默认首选端口**：已确认默认使用 `127.0.0.1:41740`（端口冲突自动回退 `127.0.0.1:0`）。
3. **主站拆包策略**：按 Vite 自然动态 `import()` 边界拆包，不做强行 `manualChunks` 合并；分阶段独立测量前后体积对比。

## 分阶段实测基准与验证结果（2026-12-20）

| 阶段 | 弹窗首包 JS（raw / gzip） | 弹窗首包 CSS（raw / gzip） | 主 SPA 首包 JS（raw / gzip） | 主 SPA 首包 CSS（raw / gzip） | 关键变化 |
| --- | --- | --- | --- | --- | --- |
| **优化前（Baseline）** | 1,098.19 KB / 322.89 KB | 66.14 KB / 15.86 KB | 1,098.19 KB / 322.89 KB | 66.14 KB / 15.86 KB | 弹窗复挂主 SPA 全家桶 |
| **第 1 步：零 React `popup.html`** | **28.93 KB / 10.48 KB**（`-96.8%`） | **6.95 KB / 1.86 KB**（`-88.3%`） | 1,098.99 KB / 323.28 KB | 66.14 KB / 15.86 KB | 弹窗零 React，`popup.js` 11.40 KB + `workbench.js` 17.53 KB |
| **第 2 步：主 SPA 按需懒加载** | **28.93 KB / 10.48 KB** | **6.95 KB / 1.86 KB** | **301.05 KB / 91.83 KB**（`-71.6%`） | **36.60 KB / 7.72 KB**（`-51.3%`） | `MarkdownRenderer`（~201 KB gzip + KaTeX CSS）、`SettingsView`、`WorkspaceView`、`CompareStage` 等全部按需拆出 |
| **第 3 步：三层缓存 + 固定首选端口** | 同上（线上 `/assets/popup-*.js` 11.68 KB raw） | 同上 | 同上 | 同上 | 服务端 `/assets/*` `immutable`、HTML `no-cache` + `ETag`/`304`；桌面网关 `/assets/*` 走本地 `DiskCache`；首选 `127.0.0.1:41740` + 冲突回退 |

### 自动化验证与线上冒烟
- 前端单测 & 构建：`pnpm test`（14/14 passed）、`pnpm build` 通过。
- Go 全量竞态测试：`go test -count=1 -race ./...` 8 个包全绿（新增 `TestWebUICacheHeadersAndETag304`、`TestDiskCacheServeOrFetchAsset`、`TestGatewayPreferredPortAndFallback`、`TestGatewayCachesRemoteFrontendAssets`）。
- Windows 交叉校验：`(cd desktop && CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...)` 与 `make desktop-win` 通过；产物 SHA-256 `eb9b621d7aa3233ce277f2ea737d1875c7c4f4637ebc5d35de687151bf7e120a`。
- 容器实测（`agent-bench-app-1` `healthy`）：`GET /` 与 `GET /popup.html` 返回 `Cache-Control: no-cache` + `ETag`，带 `If-None-Match` 实测返回 `304 Not Modified`；`GET /assets/popup-*.js` 返回 `Cache-Control: public, max-age=31536000, immutable`。

