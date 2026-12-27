# desktop-zero-webview-and-web-notifications

## Goal

补齐 Askify 桌面端与纯网页端在极致省内存场景下的完整闭环：

1. **新增第 4 档省内存模式 `browser_only`（极简浏览器 · 全程 0 WebView）**：
   - 启动不创建主窗口与弹窗 WebView（纯 Go 托盘常驻 ~15–25 MB）；
   - 点击托盘左键、点「打开工作台」、点「桌面与连接设置」、以及点击系统原生通知 → 全部直接用系统默认浏览器打开对应本地回环网关地址（含 `?item=<id>`）；
   - 新待办到达时在 `browser_only` 模式下强制走系统原生通知（OS Toast），不创建 WebView 弹窗；从其他模式切到 `browser_only` 时立刻销毁隐藏或现存的 WebView 窗口以彻底释放 WebView2 进程。
2. **托盘右键菜单补齐「后台内存模式」4 档子菜单**：
   - 同时覆盖 Wails 标准托盘菜单（macOS/Linux）与 Windows 原生自绘菜单（`tray_menu_windows.go` / `buildMenuSpec`），中英文 i18n 严格对齐；
   - 无需先拉起主窗即可一键勾选切换 `keep`（常驻极速）/ `idle`（闲置自动释放）/ `aggressive`（关闭即释放）/ `browser_only`（极简浏览器 · 0 WebView）。
3. **PWA 单窗复用 + 纯网页端浏览器桌面通知**：
   - 为前端提供标准 `manifest.webmanifest`（`launch_handler: { client_mode: ["focus-existing", "auto"] }`）并在应用启动时接入 `window.launchQueue`，使 Chrome/Edge「安装为应用」后点外部通知原生聚焦已有窗口并切换目标条目，避免重复开 Tab；
   - 为纯网页端（不开桌面端）新增「浏览器桌面通知」开关（标准 Web `Notification` API），当页面处于后台收到 SSE 新待办时弹出通知，点击直接 `window.focus()` 并定位该条目；非安全上下文下给出明确友好提示。

## Acceptance Criteria

1. Go 单元测试（含 `-race`）覆盖：`BackgroundMemoryBrowserOnly` 配置校验与持久化、新待办路由在 `browser_only` 下强制走系统原生通知且 `ExpandAction` 为 `open_browser`、托盘中英文 key 对齐与 4 档菜单项渲染；
2. 桌面壳 `desktop/` 交叉编译（`GOOS=windows GOARCH=amd64` 或对应 `go test`/`go vet`）零错误；
3. 前端 `manifest.webmanifest` 与服务端静态路由正确伺服、`launchQueue` 与 `Notification` 辅助逻辑通过 Vitest 单元测试、`pnpm verify`/构建全绿。
