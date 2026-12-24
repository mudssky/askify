# CLI 内置自更新能力（`askify update`）

## 1. 背景与痛点

当前 `askify` 已同时提供桌面客户端、多平台独立 CLI 二进制（GitHub Releases：`askify_<version>_<os>_<arch>.tar.gz` / `.zip` + `SHA256SUMS.txt`）以及 npm 全局包（`@mudssky/askify`）。桌面端已具备双源自动更新能力（`internal/desktop/updater.go`），但 CLI 端尚无内置 `update` 子命令：

- 当用户在多台开发机或远程无头环境通过独立二进制安装 `askify` 后，随着新子命令（如 `profile`、多用户鉴权等）发布，旧二进制容易滞后且无法自助升级；
- 手动查 Release、下载对应架构归档、校验哈希再覆盖本地二进制的步骤繁琐，也不利于脚本或 Agent 自动化检测与维护。

## 2. 目标与命令设计

新增 `askify update`（别名 `upgrade`）子命令，归入运维命令组：

1. **检查更新（只读）**：
   - `askify update --check`：查询最新稳定版本并与当前版本比较，不修改本地文件；
   - `askify update --check --json`：输出结构化 JSON（`current_version`、`latest_version`、`update_available`、`install_method`、`asset_name`、`download_url`、`source`）。
2. **执行更新**：
   - `askify update`：自动定位当前平台归档、校验 `SHA256SUMS.txt`、解包并原子替换当前可执行文件；
   - `askify update --version <vX.Y.Z>`：升级或回退到指定 Release 版本；
   - `askify update --force`：允许从开发版（如 `0.1.0-dev`）或同版本强制覆写；
   - `askify update --source <auto|github|mirror>` / `--base-url <url>`：支持优先走自定义镜像或自托管发布源，失败时回落 GitHub Releases。

## 3. 核心技术设计

### 3.1 复用与抽象更新内核
- 从 `internal/desktop/updater.go` 提炼或对齐无桌面依赖的版本比较、双源元数据拉取与 SHA256 校验逻辑（例如沉淀到 `internal/updater`），避免桌面端与 CLI 各维护一套校验代码。

### 3.2 归档下载与安全校验
- 按 `runtime.GOOS` / `runtime.GOARCH` 映射到官方 Release 产物命名：
  - Linux / macOS：`askify_<version>_<os>_<arch>.tar.gz`
  - Windows：`askify_<version>_windows_<arch>.zip`
- 强制拉取对应版本的 `SHA256SUMS.txt`，校验下载归档的 SHA-256 摘要；校验不通过或缺失摘要时直接中止并清理临时文件，拒绝覆盖原二进制。
- 解包时限制路径穿越（拒绝 `..` 或绝对路径条目）并仅提取目标 `askify` / `askify.exe` 可执行文件。

### 3.3 原子替换与平台差异
- 通过 `os.Executable()` + `filepath.EvalSymlinks()` 解析实际落盘路径；
- 在目标可执行文件同目录创建临时文件并保留可执行权限（`0755`），再原子 `os.Rename` 覆盖，避免跨文件系统 rename 失败或中途损坏；
- Windows 平台下若运行中文件无法直接覆盖，采用先将当前二进制重命名为 `.old`、移入新文件并在下次启动清理的策略；
- 目标目录无写权限时返回清晰错误提示（指出具体路径与建议操作），不静默失败。

### 3.4 包管理器托管路径保护
- 若检测到真实可执行文件路径位于 `node_modules/@mudssky/askify*`（npm / pnpm / yarn 全局安装）或 Homebrew Cellar 下：
  - 默认拒绝直接覆写托管文件，避免与包管理器元数据脱节；
  - 清晰提示对应升级命令（如 `npm install -g @mudssky/askify@latest`），或在 JSON 输出中标记 `install_method: "npm"` / `"homebrew"`。

## 4. 验证与验收标准

1. **单元测试（纯离线 mock HTTP）**：
   - 覆盖 Semver 比较（稳定版、`dev` 版、指定 `--version`、`--force`）；
   - 覆盖 `tar.gz` 与 `zip` 解包、路径穿越拦截、SHA256 校验通过与篡改拒绝；
   - 覆盖独立二进制原子替换、权限保留、软链解析及 npm 托管路径识别；
   - 覆盖 `--check --json` 输出字段完整性。
2. **质量门禁**：
   - `go test -race ./...` 全绿；
   - `golangci-lint` 0 issues；
   - 同步更新 `askify guide` 与 README 安装/升级说明。
3. **脱敏要求**：
   - 任务文档、测试夹具与日志中严禁出现私有主机名、内网 IP 或个人/团队本地目录路径。

## 5. Status

- 当前阶段：`completed`（已完成 `cmd/askify/update.go` 与 `cmd/askify/update_test.go` 实现，并通过 `go test -race ./...` 与 `golangci-lint` 验证）。
