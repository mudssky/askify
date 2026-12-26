# 配置管理底座重构：迁移至 knadh/koanf/v2

## Goal

使用 `github.com/knadh/koanf/v2` 重构 `askify` 现有手写配置加载与合并实现，消除 `internal/core` 中数百行易漂移的 `merge*` / `apply*EnvOverrides` 样板代码，同步清理重复冗余配置项与散落加载逻辑，在保障核心用户契约的前提下形成清晰、可维护的配置加载底座。

## Requirements

### 1. 核心替换范围

- 引入纯 Go 依赖 `github.com/knadh/koanf/v2`（配套 `parsers/json`、`providers/rawbytes` 或 `providers/file`、`providers/confmap`、`providers/structs` 等必要子包），保持根仓 `CGO_ENABLED=0` 与 `desktop/` 子模块隔离红线（同步更新 `desktop/go.mod`）。
- 使用 `koanf/v2` 重构 `internal/core/config.go`、`internal/core/auth_config.go`、`internal/core/db_config.go`、`internal/core/profiles.go` 中的多层加载逻辑，替换以下手写代码：
  - `mergeConfigFile` / `mergeDesktop` / `mergeStorage` / `mergeMode` / `mergeQuietHours` / `mergeAuthConfig` / `mergeDingTalkAuth` / `mergeDatabaseConfig` / `mergeConfigConnFields` / `mergeProfiles`
  - `applyEnvOverrides` / `applyAuthEnvOverrides` / `applyStorageEnvOverrides` / `applyDesktopEnvOverrides` / `applyDatabaseEnvOverrides`
- 保留配置分层优先级：`DefaultConfig()` < 全局 `config.json` < 项目级 `.askify.json` < `ASKIFY_*` 环境变量 < CLI / 桌面端显式参数。
- 保留 `SaveConfig` 的 JSON 原子 0600 落盘能力，保障 Web UI 回调（`OnAuthSave`、`OnWorkspacesSave`、`OnTaskSourcesSave`、`OnNotificationsSave`）、`askify profile` 与桌面端配置持久化继续工作。

### 2. 必须清理的重复冗余与漂移项

1. **环境变量漂移与别名冗余**：
   - `ASKIFY_S3_PATH_STYLE`（代码实际读取）与 `ASKIFY_S3_FORCE_PATH_STYLE`（`compose.example.yml:43` 声明）不一致 → 统一收敛为与配置键对齐的规范名，并同步修正 `compose.example.yml` 与文档。
   - `ASKIFY_BROWSER_OPEN` 与 `ASKIFY_OPEN_BROWSER`（`internal/core/config.go:1048-1056`）重复 → 清理多余别名，统一为单一标准环境变量名。
2. **字段语义重叠**：
   - `Config.Profile`（仅作项目文件/环境变量的输入选择键）与 `Config.ActiveProfile`（持久化激活档案）在结构上重叠；重构时厘清两者边界，避免瞬态 `profile` 误写回全局 `config.json`。
3. **重复加载样板与二次查 Env**：
   - 收敛 `cmd/askify` 中 7 处重复的 `resolveConfigPath` + `os.Getwd` + `FindProjectConfigPath` + `LoadLayeredConfig` 调用为统一辅助入口。
   - 移除 `desktop/main.go:57-63` 通过 `os.Setenv` 把桌面端 `--mode`/`--server`/`--token` 传入配置加载的变通写法，改为显式覆盖层传入。
   - 评估用加载结果中的来源信息（或统一方法）替代 `cmd/askify/main.go:206` 与 `internal/desktop/runtime.go:1558` 对 `ASKIFY_WORKSPACES` 的二次 `os.Getenv` 探测。
4. **已知手写漏合并 Bug 修复**：
   - `mergeDesktop` 当前漏合并 `LargeWindowTarget`、`WindowSplitPolicy`、`WindowInterruptMode`、`WindowMotionStyle`、`UpdateSource` 5 个字段；迁移到 `koanf/v2` 后随递归合并自动修复并补测。

### 3. 行为变化与兼容性策略（先替换、以测试暴露差异为准）

- **必须保留的核心用户契约**：
  - 配置文件仍为 JSON（`config.json` / `.askify.json`），存量配置文件无需迁移即可加载。
  - `applyResolvedProfile` 的跨实例防凭据串用语义：高层切换 profile（含切到免密档案）时必须按档案完整覆写 `server` 与 `token`，仅同层或更高层显式指定的 `server`/`token` 可覆盖档案值；未知 profile 仍返回 `ErrProfileNotFound` 并附带可用列表。
  - `LoadLayeredConfig` 保持无全局单例副作用，支持注入 `getenv func(string) string` 以便并发单元测试。
- **允许按测试反馈调整的行为差异**：
  - 嵌套对象（`notifications`、`task_board`、`desktop.windows_notify_bridge`）从「整块替换」变为 `koanf` 递归按子键合并（slice 仍整块替换）。
  - 上层文件显式写入空字符串 `""` / 零值 `0` / 非法枚举时，不再静默回落到下层值，而是覆盖后统一进入归一化或校验报错。
  - 严格解析（未知键 / 类型错误是否直接报错）按“先替换 → 跑全量测试看暴露的问题 → 逐项确认是否保留或调整测试”推进，不强行一次性引入破坏实际使用的约束。

### 4. 排除项（Non-Goals）

- 本任务**不**将配置文件格式从 JSON 迁移到 TOML/YAML。
- 本任务**不**重构与核心 `Config` 结构体无关的独立运行时探测环境变量（如 `ASKIFY_AGENT`、`ASKIFY_TASK`、`ASKIFY_LANG`、`ASKIFY_HOST_ID`、`ASKIFY_TELEMETRY`、`ASKIFY_UPDATE_*`），除非实施中发现与 `Config` 强耦合。
- 本任务**不**改造数据库内用户偏好（`user_preferences`）表结构。

## Verification Strategy

- 根目录 Go 全量竞态测试：`go test -race ./...`（重点核对 `internal/core`、`internal/desktop`、`cmd/askify` 配置相关单测，记录首批失败用例并逐项评估行为变化）。
- Go 静态检查与格式化：`make fmt-check`、`make lint-go`。
- 桌面端隔离与跨平台编译校验：`make desktop-check`（确保未引入 CGO 或破坏 `desktop/go.mod`）。
- 补齐/更新关键回归测试：
  - `DesktopConfig` 全部字段（含此前漏合并的 5 个字段）分层合并与 `SaveConfig`/`LoadConfig` 往返测试；
  - Profile 切换防 token 串用与环境变量覆盖优先级测试；
  - 清理后的环境变量规范名与重复冗余清理验证。

## Acceptance Criteria

- [x] `internal/core` 使用 `github.com/knadh/koanf/v2` 完成分层配置装载，手写 `merge*` 与 `apply*EnvOverrides` 冗余合并函数已移除。
- [x] `DesktopConfig` 全字段（含 `large_window_target`、`window_split_policy`、`window_interrupt_mode`、`window_motion_style`、`update_source`）分层合并生效且有单测覆盖。
- [x] 盘点并清理重复/漂移配置项（`ASKIFY_S3_PATH_STYLE` vs `ASKIFY_S3_FORCE_PATH_STYLE`、`ASKIFY_BROWSER_OPEN` vs `ASKIFY_OPEN_BROWSER`、`Profile` vs `ActiveProfile` 写回边界、`desktop/main.go` `os.Setenv` 传参、`cmd/askify` 重复加载样板），并同步更新 `compose.example.yml` 及相关文档。
- [x] 核心用户契约保持正常（JSON 配置文件读写、`SaveConfig` 0600 原子写、Profile 切换防 token 泄漏、无包级全局 koanf 实例）。
- [x] 首批替换引发的测试差异已逐项核实结论（修代码或更新预期），且 `go test -race ./...`、`make fmt-check`、`make lint-go`、`make desktop-check` 全部通过。

## Delivery & Verification Record

- **核心交付**：
  - 新增 `internal/core/config_loader.go`，基于 `github.com/knadh/koanf/v2`（`parsers/json`、`providers/rawbytes`、`providers/confmap`）实现无包级全局状态的 5 层加载（`DefaultConfig < Global < Project < Env(ASKIFY_*) < Overrides`）、逐键来源追踪（`ConfigLoadResult.KeyOrigin`）与严格解码（`ErrorUnused: true`、`WeaklyTypedInput: false`）。
  - 移除 `internal/core/config.go`、`auth_config.go`、`db_config.go`、`profiles.go` 中约 450+ 行手写 `merge*` 与 `apply*EnvOverrides` 样板代码；`applyResolvedProfile` 改为声明式层序循环并支持 `Overrides` 层。
  - 清理冗余与漂移项：统一为 `ASKIFY_S3_FORCE_PATH_STYLE`（对齐 `compose.example.yml`）、移除重复别名 `ASKIFY_OPEN_BROWSER`、解析完成后清空瞬态 `Config.Profile`、移除 `desktop/main.go` 的 `os.Setenv` 传参改走 `desktop.Options` 显式覆盖、收敛 `cmd/askify` 全部 8 处配置加载至 `loadCLIConfig*`、用来源追踪替换对 `ASKIFY_WORKSPACES` / `ASKIFY_LISTEN` 的二次环境变量探测。
  - 新增 `internal/core/config_loader_test.go` 与 `internal/desktop/desktop_test.go` 回归测试，更新 `internal/core/core_test.go` 中直接调用已删私有函数 `mergeDesktop` 的测试为分层加载测试。
- **验证证据**：
  - `go test -race ./...`：全部 Go 包通过（`cmd/askify`、`internal/core`、`internal/desktop`、`internal/server` 等均绿）。
  - `make fmt-check`：通过（0 diff）。
  - `make lint-go LINT_BASE_REV=HEAD` 与 `golangci-lint run ./internal/core/...`（检查新增 `config_loader*.go`）：0 issues（注：全仓历史存量 lint 警告不在本次改动范围内）。
  - `make desktop-check`：`desktop/` 子模块 `go mod verify` 与 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64` 编译通过。
- **方案差异与实测观察**：
  - 替换后首批全仓测试除 `internal/core/core_test.go` 两处直接调用旧私有函数 `mergeDesktop` 外全部通过；开启 `ErrorUnused: true` 与 `WeaklyTypedInput: false` 严格解码未触发任何既有测试失败，直接保留为默认行为。
  - `compose.example.yml:43` 已写为 `ASKIFY_S3_FORCE_PATH_STYLE`，无需改动文件，与新映射表直接对齐。
- **规范**：无需更新 — 仓内未初始化 `.fernflow/spec/`，且本次 `koanf/v2` 分层加载、严格解码、来源追踪与环境变量映射契约已由 `internal/core/config_loader_test.go`、`internal/desktop/desktop_test.go` 与 CI/lint 门禁充分兜底。
