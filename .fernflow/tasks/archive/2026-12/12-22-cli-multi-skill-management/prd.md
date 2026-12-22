# CLI 内置多 Skill 统一管理（askify skill list/install/update/uninstall）

## Goal

以 `skills/` 为单一真源，通过 `skills/catalog.json` + `go:embed` 将官方多 Skill（按 `core` / `optional` 分级）内嵌进 `askify` 单二进制，落地纯 Go 共享包 `internal/skills/` 与 Cobra 子命令 `askify skill list|install|update|uninstall`，实现离线一键安装、多宿主软链、安全增量更新与未来 3..N 个 Skill 的零硬编码扩展。

## Scope & Design

### 1. 嵌入式清单与目录契约（`skills/`）
- `skills/catalog.json`：声明官方内置 Skill 目录，每项包含 `name`、`tier`（`core` | `optional`）、`default`（是否随无参 `install` 默认安装）、`summary`；
  - `askify`：`tier=core`, `default=true`（极薄 HITL 交付底座）
  - `askify-explainer`：`tier=optional`, `default=false`（按需选装的交互式单文件图解 Skill）
- `skills/embed.go`：通过 `//go:embed` 打包 `catalog.json` 与各官方 Skill 目录；安装时由 `internal/skills` 自动剔除开发态目录（`tests/`、`__pycache__/`、`*.pyc`、`.DS_Store`），确保安装副本纯净；
- `Dockerfile` 与 `.dockerignore` 同步放行并拷贝 `skills/`，保证容器构建零报错。

### 2. 共享纯 Go 管理引擎（`internal/skills/`）
- 跨平台、零 GUI 依赖，方便 CLI 与未来桌面端 Onboarding 共同复用，可在无 GUI 环境下用 `t.TempDir()` 完整运行 `go test -race`；
- **作用域与目录策略**：
  - `--scope global`（默认）：实体安装至 `~/.agents/skills/<name>/`，并自动对本机已存在的宿主目录（如 `~/.claude/skills/<name>`）建立相对软链 `../../.agents/skills/<name>`（可通过 `--no-links` 关闭或 `--dir` 覆盖实体根目录）；
  - `--scope project`：实体安装至 `<cwd>/.agents/skills/<name>/`，并在存在 `.claude/` 目录时同步建立 `.claude/skills/<name>` 相对软链；
- **内容哈希与本地修改保护**：
  - 安装时写入轻量受管清单 `.askify-skill-meta.json`（记录每个受管文件的 SHA-256 与安装版本）；
  - `Status` 精确区分 5 种状态：`not_installed` / `installed`（与当前二进制完全一致）/ `outdated`（内置版本有更新且本地未改动）/ `modified`（用户本地改过文件）/ `unmanaged`（目录已存在但非 `askify skill` 写入，如手动复制）；
  - `install` / `update` 遇到 `modified` 或 `unmanaged` 时默认拒绝覆盖并给出明确提示，传 `--force` 后才覆盖；
  - `update` 无参时只升级**当前已安装**的官方 Skill，绝不强行塞入未选装的 `optional` Skill；
  - `uninstall` 仅允许卸载官方目录中受管理的 Skill，移除实体目录并清理指向它的宿主软链（不误删指向其他路径的外部软链）。

### 3. CLI 子命令（`cmd/askify/skill.go` + `root.go`）
挂载在 `ops`（服务、接入与运维）分组：
- `askify skill list [--scope global|project] [--dir <path>] [--json]`
- `askify skill install [names...] [--all] [--scope global|project] [--dir <path>] [--no-links] [--force] [--json]`
- `askify skill update [names...] [--scope global|project] [--dir <path>] [--no-links] [--force] [--json]`
- `askify skill uninstall <names...> [--scope global|project] [--dir <path>] [--json]`

## Non-Goals（本任务不做）
- 不改桌面端 SettingsView / OnboardingSection 前端 UI（待后续按需直接复用 `internal/skills/` 暴露给桌面网关）；
- 不替代社区通用第三方 Skill 安装器（`npx skills`），只负责 `askify` 自身内置官方 Skill 的离线生命周期管理。

## Verification
- `go test -race ./internal/skills/... ./cmd/askify/...`（覆盖 catalog 一致性校验、开发态 `tests/` 过滤、default/named/`--all` 安装、多宿主相对软链、`outdated` 升级、`modified`/`unmanaged` 保护与 `--force`、`uninstall` 软链清理、`project` 作用域、CLI JSON 与文本输出）；
- `golangci-lint fmt --diff && golangci-lint run ./...`；
- `make desktop-check` 与真实二进制冒烟验证 `askify skill list`。

## Delivery & Evidence（2026-12-22）
- **交付文件**：
  - `skills/catalog.json`、`skills/embed.go`（声明 `core`/`optional` 分级清单并通过 `go:embed` 内嵌官方 Skill，扩展新 Skill 只需放目录 + 登记清单 + 补 embed 路径）；
  - `internal/skills/catalog.go`、`internal/skills/manager.go`、`internal/skills/manager_test.go`（纯 Go 跨平台管理引擎：自动剔除 `tests/` 等开发态产物、`.askify-skill-meta.json` 哈希漂移与本地篡改保护、`global`/`project` 双作用域、Claude 相对软链维护、受管旧文件清理）；
  - `cmd/askify/skill.go`、`cmd/askify/skill_test.go`、`cmd/askify/root.go`（挂载 `askify skill list|install|update|uninstall`，支持位置参数后置 flag 重排与 `--json` 输出）；
  - `Dockerfile`、`.dockerignore`（放行并拷贝 `skills/` 保证容器构建一致）。
- **验证证据**：
  - `golangci-lint fmt --diff` 与 `golangci-lint run`（`./skills/... ./internal/skills/...` 及 `--new-from-rev=HEAD ./cmd/askify/...`）：`0 issues`；
  - `go test -race -v ./internal/skills/...`：4/4 PASS（含 catalog 漏登记自检、`tests/` 过滤、多宿主软链、`outdated`/`modified`/`--force`、项目作用域与 `--all`）；
  - `go test -race -v -run "TestCLISkill|TestCobraRoot" ./cmd/askify/...`：2/2 PASS；
  - `make desktop-check`：通过（零 CGO 约束完整保持）；
  - 真实临时二进制 `askify skill list` 冒烟：正确识别本机 `~/.agents/skills/askify` 与 `askify-explainer` 状态及 `~/.claude/skills/*` 软链。
- **规范**：无需更新 — 本次严格复用现有 Cobra 子命令挂载、`reorderFlagArgs` / `writePrettyJSON`、`go:embed` 与零 CGO 架构红线，未引入新跨模块工程规范。
- **后续可选事项**：待并行会话合拢后按需重编更新本机 `~/.local/bin/askify`；桌面端 Onboarding 如需可视化开关官方 Skill，可直接复用 `internal/skills` 包。
