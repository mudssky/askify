# Roadmap V2：桌面端与内容寻址本地缓存

> 状态：**V2.0 核心架构与磁盘缓存已完成落地**（2026-12-20）；Windows x64 可执行文件已在 Linux 环境完成纯 Go 零 CGO 交叉编译验证，macOS `.app` 构建脚本已就绪、待在 Mac 本机执行 `make desktop-mac` 完成真机验收。多风格弹出窗列为 V2.1 后续迭代。

## 背景

在开发游戏或多媒体项目时，工作台可能会承载体积较大的 3D 模型（`.glb` / `.gltf`）、高清贴图包或演示视频。浏览器的 IndexedDB / CacheStorage 受限于单域配额、内存拷贝和清理策略，不适合承担几百 MB 级资产的持久化本地缓存；同时纯浏览器标签页也缺少系统托盘常驻、未读提醒与原生系统通知能力。

## V2.0 已落地架构

1. **内容寻址 LRU 本地磁盘缓存（`internal/cache/lru.go`）**：
   - 复用 SHA-256 内容寻址 ID（`f-<hash>` / `d-<hash>`），按 `<cacheDir>/entries/<sha256[:2]>/<sha256>.bin` + `.meta.json` 落盘，默认上限 `2048 MB`（可配 `desktop.cache_max_mb` / `ABENCH_CACHE_MAX_MB`）；
   - 具备 Singleflight 并发回源合并、活跃读句柄引用计数（防止 Windows 删除在读文件报错）、LRU 自动淘汰、`http.ServeContent` 原生 `Range`（206）与离线读取能力，响应头附带 `X-ABench-Cache: HIT|MISS|BYPASS`。
2. **纯 Go 桌面回环网关与双模式控制面（`internal/desktop/`）**：
   - 桌面壳启动本机 `127.0.0.1:<随机端口>` 回环网关，WebView 仅加载该回环地址；
   - 支持 **远端中心服（Remote）** 与 **本机模式（Local：优先直连本机已有 `abench serve`，否则进程内嵌启动）** 热切换，未配置时自动进入纯 HTML/JS `/_desktop/setup` 配置向导；
   - 后台 SSE 监听器（`watcher.go`）断线自动指数退避重连，实时驱动系统托盘未读数与新条目通知（启动存量条目静默不轰炸）。
3. **独立 Wails v3.1.0 桌面壳子模块（`desktop/`）**：
   - 独立 `desktop/go.mod`（`github.com/wailsapp/wails/v3 v3.1.0`），确保根目录 `go.mod`、`abench` CLI 与容器构建保持 100% 零 Wails、零 CGO；
   - 集成单实例防多开、系统托盘动态菜单（模式切换 / 缓存统计与一键清空 / 浏览器打开）、关窗最小化到托盘，以及 `notifications` 原生通知服务（点击通知直接唤起主窗并定位到 `/?item=<id>`）；
   - 严守 `AGENTS.md` 红线，`web/` 前端保持 **0 行 Wails JS 绑定**。

## 后续 V2.1 扩展项

- 多风格桌面弹出窗（悬浮看图窗 `floating-deck` / 紧凑通知卡 `compact-capsule` / 居中速审窗 `spotlight-center`，复用 `?embed=1` 同源前端）；
- 自动更新（Updater）与开机自启偏好细化。
