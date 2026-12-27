# windows-desktop-zip-updater

## Goal

Windows 桌面端发版同时保留裸 `.exe`（保障旧版自更新器与直接双击用户兼容）并新增压缩包 `askify-desktop-windows-amd64.zip`（下载体积从 ~31 MB 降至 ~12–13 MB，节省约 60% 流量）；新版自更新器默认优先下载 `.zip`、校验 SHA-256 后本地流式解压提取 `.exe` 并校验 PE 魔数头原位替换，缺失 `.zip` 时无缝回退裸 `.exe`。

## Scope

1. **发布流水线（`.github/workflows/release.yml`）**：
   - 在 `build-desktop-windows` 编完 `askify-desktop-windows-amd64.exe` 后，同步执行 `zip -j -9` 产出 `askify-desktop-windows-amd64.zip`，双产物一并上传 Release 并纳入 `SHA256SUMS.txt`。
2. **桌面自更新器（`internal/desktop/updater.go`）**：
   - `githubDesktopAssetCandidates("windows", arch)` 调整为 `[]string{prefix + ".zip", prefix + ".exe"}`；
   - `isReleaseNewer` 对归档类产物（`.tar.gz` / `.zip`）优先按 SemVer 比对，避免归档包与已解压 `.exe` 哈希不同导致循环更新；
   - 使用标准库 `archive/zip` 实现 `extractWindowsZipBinary`（路径穿越过滤、zip 炸弹上限、最小体积与 PE `MZ` 魔数头校验），与既有 `extractMacOSAppBinary` 共用 `writeExtractedBinary` 与临时归档自动清理逻辑。
3. **单元测试（`internal/desktop/updater_test.go`）**：
   - 覆盖 `.zip` 优先匹配与 `.exe` 回退、端到端下载 `.zip` → SHA-256 校验 → 流式解压替换 → 清理临时文件 → 同版本 `up_to_date` 不循环更新，以及损坏/无 `.exe` 压缩包拒绝替换。

## Acceptance Criteria

1. `go test -race ./internal/desktop/...` 全绿（含新增 Windows `.zip` 自更新端到端单测）；
2. Windows 桌面端交叉编译与 `go vet` 零错误。
