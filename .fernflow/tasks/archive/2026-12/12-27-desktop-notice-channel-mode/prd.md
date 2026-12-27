# desktop-notice-channel-mode

## Goal

为 Askify 桌面端的**单向通知（`askify notify` / Webhook 通知）**新增独立的提醒渠道策略 `notice_channel`，解耦“单向通知提醒”与“Ask 交互式提问弹窗”，既能默认只走系统原生通知以减少不必要的 WebView 内存占用与双份打扰，也能按需切换为美观的 Askify 自定义通知浮窗或两边都弹。

## Scope

1. **核心配置（`internal/core/config.go`）**：
   - 新增枚举 `DesktopNoticeChannel`：
     - `native`（默认）：仅发系统原生通知，不拉起 WebView 通知浮窗；
     - `custom`：仅弹 Askify 自定义美观通知浮窗（不重复发系统原生通知）；
     - `both`：系统原生通知 + Askify 自定义通知浮窗两边都弹；
     - `off`：关闭桌面端单向通知提醒（仅写入通知中心历史）。
2. **桌面运行时路由（`internal/desktop/runtime.go`）**：
   - 仅作用于单向通知分发 `handleWatcherNotice`，**完全不影响 `ask` 提问与审阅弹窗（`handleWatcherItemCreated`）**；
   - 在 `browser_only`（0 WebView）模式下，即便选了 `custom` / `both` 也保持不建 WebView 浮窗（仅走系统原生通知，除非为 `off`）；
   - `Snapshot` / `PrefsPatch` / `/_desktop/api/prefs` 支持查询、校验与持久化 `notice_channel`。
3. **前端设置页与双语文案（`web/`）**：
   - 在桌面设置区新增「单向通知提醒方式（不影响 Ask 提问弹窗）」4 选 1 卡片，中英文对齐、零硬编码中文。

## Acceptance Criteria

1. `go test -race ./...` 全绿，新增单元测试完整覆盖 `native` / `custom` / `both` / `off` 四种渠道、`browser_only` 护栏以及 `ask` 弹窗零受影响；
2. Windows 桌面端交叉编译与 `go vet` 零错误；
3. 前端 Biome、TypeScript、Vitest（含 i18n 守卫）与 Vite 生产构建全绿。
