# 桌面端与 CLI 共享命名实例档案（Profiles）与一键切换

## Goal

在 `config.json` 中扩展多实例命名档案（`profiles` + `active_profile`），由 CLI 与桌面端共用同一份连接配置与 Token：
- **不指定 `--profile` 时 100% 沿用既有默认逻辑**（零破坏兼容）；
- **CLI 侧**：支持全局 `--profile <name|label>`（支持键名与中文别名直达、报错自引导列出可用档案）、项目 `.askify.json` 引用 `{"profile": "work"}`（项目目录零明文 Token）、环境变量 `ASKIFY_PROFILE` 与 `askify profile list|add|use|remove` 管理命令；
- **桌面端侧**：网关新增 `/_desktop/api/profiles/{switch,upsert,delete}`（CSRF 护栏保护、快照不回传明文 Token），系统托盘新增「切换实例」子菜单，设置页与桌面顶栏支持零重填 Token 一键热切换实例。

## Design & Precedence

### 1. 配置契约（向后 100% 兼容）
- `config.json` 扩展可选字段：
  - `active_profile`: 全局默认激活档案键名（如 `"home"`）；
  - `profiles`: `map[string]ServerProfile`，每项含 `label`（如 `"家里"` / `"公司"`）、`server`、`token`；
- 项目级 `.askify.json` 支持 `{"profile": "work"}`，无需在项目内保存明文 Token；
- 首次新增第二个档案时，若此前仅存在顶层 `server` + `token`，自动将其保留为 `default` 档案，避免覆盖原连接；切换激活档案时同步刷新顶层 `server` / `token` 以兼容既有调用路径；
- **解析优先级**（从高到低）：
  1. CLI `--server` / `--token`
  2. CLI `--profile`
  3. 环境变量 `ASKIFY_SERVER` / `ASKIFY_TOKEN`
  4. 环境变量 `ASKIFY_PROFILE`
  5. 项目 `.askify.json` 中的 `server` / `token`
  6. 项目 `.askify.json` 中的 `profile`
  7. 全局 `config.json` 的 `active_profile`
  8. 全局 `config.json` 顶层 `server` / `token`（历史兼容）
- 切换档案时严格覆盖 `token = profile.Token`（即使为空），绝不把另一实例的 Token 误带给目标实例。

### 2. CLI 与零上下文开销
- 根命令 `root.go` 新增全局持久标志 `--profile`（在子命令前后均可放置），由入口统一解析并注入 `--server` / `--token`，35+ 子命令零重复改造；
- `--profile` 同时匹配键名（`work`）与 `label`（`公司`），未命中时报错直接列出全部可用档案；
- 新增 `askify profile list|add|use|remove` 与 `askify guide profile`；保持 `skills/askify/SKILL.md` 极薄不增加日常上下文。

### 3. 桌面端与前端（零 Wails JS 绑定）
- `internal/desktop/runtime.go`：`Snapshot` 暴露 `active_profile` 与脱敏 `profiles`（仅含 `has_token`），新增 `SwitchProfile` / `UpsertProfile` / `DeleteProfile`；
- `internal/desktop/gateway.go`：新增 `POST /_desktop/api/profiles/{switch,upsert,delete}`；
- `desktop/tray.go` & `internal/desktop/i18n.go`：托盘菜单支持「切换实例」动态子菜单（含勾选态、点击即热切并刷新主窗）与双语词典；
- `web/src/`：设置页桌面连接区支持实例档案管理（新增/编辑/一键切换/删除）；桌面端存在 `>= 2` 个实例时顶栏展示轻量实例切换胶囊（支持 `en` / `zh-CN` 双语无硬编码）。

## Non-Goals
- 不做多实例同时聚合收件箱（保持单一活跃上游控制面与职场/个人隐私隔离）。

## Verification
- `go test -race ./internal/core/... ./internal/desktop/... ./cmd/askify/...`
- `golangci-lint fmt --diff` & `golangci-lint run`
- `make desktop-check`
- `pnpm --dir web qa` & `pnpm --dir web build`

## Delivery & Evidence（2026-12-22）
- **交付文件**：
  - `internal/core/profiles.go`、`internal/core/profiles_test.go`、`internal/core/config.go`：扩展 `profiles` + `active_profile` + 项目级 `profile` 分层解析（不指定时 100% 沿用既有默认配置，首次新增自动保留历史连接为 `default`，切档严格覆写 token 防串用，支持键名与中文 `label` 别名解析及错误自引导）。
  - `cmd/askify/profile.go`、`cmd/askify/profile_test.go`、`cmd/askify/client.go`、`cmd/askify/root.go`、`cmd/askify/guide.go`：根命令新增 `--profile` 持久标志与 `askify profile list|add|use|remove`、`askify guide profile`。
  - `internal/desktop/profiles.go`、`internal/desktop/profiles_test.go`、`internal/desktop/runtime.go`、`internal/desktop/gateway.go`、`internal/desktop/i18n.go`、`desktop/tray.go`：桌面快照脱敏暴露 `active_profile`/`profiles`，新增 `/_desktop/api/profiles/{switch,upsert,delete}` 及系统托盘「切换实例档案」动态子菜单。
  - `web/src/components/settings/DesktopProfilesSection.tsx`、`web/src/components/SettingsView.tsx`、`web/src/components/AppTopBar.tsx`、`web/src/App.tsx`、`web/src/lib/{api,types}.ts`、`web/src/i18n/locales/{en,zh-CN}.json`：设置页实例档案管理卡片 + 顶栏 `>= 2` 实例轻量切换胶囊（中英双语零硬编码）。
- **验证证据**：
  - `golangci-lint fmt --diff` 与 `golangci-lint run --new-from-rev=HEAD ./...`：`0 issues`；
  - `go test -race ./internal/core/... ./internal/desktop/... ./cmd/askify/...`：全部通过；
  - `make desktop-check`：通过（零 CGO 约束完整保持）；
  - `pnpm --dir web exec biome check`（0 error）、`tsc --noEmit`、`vitest run`（28 文件 / 123 用例全绿，含 i18n 无硬编码检查）、`pnpm --dir web build`：通过；
  - 真实二进制冒烟：`askify profile --help` 与根命令全局 `--profile` 输出正常。
- **规范**：无需更新 — 沿用纯标准库分层配置、桌面网关零 Wails JS 绑定、`DESIGN.md` token 与双语 `i18n` 契约，未引入新跨模块工程规范。
