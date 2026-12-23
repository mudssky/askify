# 桌面端开机自启动（Windows 注册表 + macOS LaunchAgent）

## 1. 目标

Askify 桌面端是常驻托盘接收 Agent 审阅弹窗与通知的客户端。补齐原生、零重依赖的开机自启动能力（默认带 `--minimized` 静默驻留托盘），让用户重启电脑后不再漏接弹窗。

## 2. 方案设计

1. **后端实现（`internal/desktop/`）**：
   - 抽象 `AutoStartStatus`（`supported`、`enabled`、`command`、`path_stale`、`error`）并挂入 `Snapshot.AutoStart`；
   - **Windows (`autostart_windows.go`)**：直接通过 `golang.org/x/sys/windows/registry` 读写当前用户注册表 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 键 `AskifyDesktop`，写入 `"<exePath>" --minimized`（免管理员、免 UAC）；同时检测当前注册表路径是否与运行中的可执行文件一致（支持自动同步/一键修正）；
   - **macOS (`autostart_darwin.go`)**：读写 `~/Library/LaunchAgents/io.askify.desktop.plist`（`Label=io.askify.desktop`、`ProgramArguments=[<exePath>, "--minimized"]`、`RunAtLoad=true`），纯 Go 写 XML plist，零 CGO；
   - **其他平台 (`autostart_other.go`)**：返回 `supported: false` 优雅降级；
   - **Controller & Gateway**：
     - `SetAutoStart(enabled bool) (AutoStartStatus, error)`
     - 启动时（如开启了自启且可执行文件路径发生迁移，例如 `.app` 搬家）自动静默修复注册路径；
     - 网关接口 `POST /_desktop/api/autostart`（`{"enabled": true|false}`，经 `verifyDesktopMutation` 校验）。
2. **托盘右键菜单（`desktop/tray.go` + `internal/desktop/i18n.go`）**：
   - 在托盘菜单中新增「开机自启动」勾选菜单项（仅在 `supported=true` 平台展示），实时同步勾选态。
3. **前端设置页（`web/src/components/SettingsView.tsx` + `web/src/lib/{types,api}.ts` + 中英 i18n）**：
   - 在桌面端设置区块（`仅本机生效`）增加「开机自启动（登录系统时自动在托盘运行）」开关；
   - 保持零硬编码中文、中英双语齐全。

## 3. 验收标准

- [x] Windows 下开启/关闭正确写入与删除 `HKCU\...\Run\AskifyDesktop`，命令行带引号与 `--minimized`；
- [x] macOS 下开启/关闭正确生成与删除 `~/Library/LaunchAgents/io.askify.desktop.plist`（含单元测试验证 plist 内容与路径更新）；
- [x] 桌面端设置页与托盘右键菜单双入口双向同步，支持中英双语；
- [x] `go test -race ./internal/desktop/...`、Windows 交叉 `go vet` / `go build`、`golangci-lint`、前端 `tsc` / `biome` / `vitest` 全绿。
