# 产物统一导出下载与跨实例定向复制（Server + Web UI + CLI）

## Goal

打通服务端产物统一导出下载（单文件直下、目录原型按 `zip`/`tar.gz` 打包、inline 文本导出为 `.md`/`.txt`）、Web UI 产物库与媒体预览一键下载，以及 CLI `askify artifact download/pull` 与 `askify artifact copy/cp --to <profile>`（支持 `--folder` 与可选 `--share readonly`）按需跨实例定向搬运；坚持显式 ID 搬运、不做全库自动同步，守住个人/公司多实例隐私边界。

## Scope & Design

### 1. Blob 归档导出与安全解压（`internal/blob/`）
- `blob.Meta` 新增可选字段 `files`（归档内相对文件路径清单），`LocalStore.PutArchive` 与 `S3Store.PutArchive` 写入时自动记录有序相对路径。
- 新增 `ArchiveLister` 可选接口：
  - `LocalStore.ListArchiveFiles`：优先返回 `meta.Files`，兼容存量归档自动遍历 `files/` 目录；
  - `S3Store.ListArchiveFiles`：优先返回 `meta.Files`，兼容存量归档调用 S3 `ListObjectsV2`（扩展 `signV4` 支持 canonical query string）。
- 新增 `internal/blob/archive.go`：
  - `PackDirectoryZip`：安全打包本地目录为 `.zip`（与 `PackDirectoryTarGz` 一致跳过 `.git`/`node_modules`/符号链接）；
  - `ExportArchive`：统一从 `Store` 流式导出归档 Blob 为 `zip` 或 `tar.gz`；
  - `ExtractTarGzToDir`：复用 `readSafeArchive` 安全校验（防路径穿越、防软链逃逸、大小与文件数上限）解压到目标目录。

### 2. Server 统一产物下载端点（`internal/server/`）
- 新增受主 Token 保护的路由 `GET/HEAD /api/artifacts/{id}/download`（并支持 `GET /api/blobs/{blobId}?download=1`）：
  - 复用 `s.store.GetArtifact(id, true, ...)`，覆盖独立产物（`art-*`）与审阅/提问/Note 归集产物；
  - `ref_type=blob`：单文件（`f-*`）直接附带 `Content-Disposition: attachment` 与 `X-Askify-Artifact-Archive: false` 流式返回；目录归档（`d-*`）按 `?format=zip|tar.gz`（默认 `zip`）打包返回并带 `X-Askify-Artifact-Archive: true`；
  - `ref_type=path`：经 `resolveSafeAssetPath` 校验后，单文件直接 attachment 下载，目录按 `?format=zip|tar.gz` 动态打包；
  - `ref_type=inline`：导出为 `.md` 或 `.txt` attachment；
  - `ref_type=url`：返回 `400` 明确提示外链不支持服务端代理下载。

### 3. Web UI 一键下载（`web/src/`）
- `ArtifactLibraryView.tsx`：检查器工具栏新增「下载」按钮（`ref_type !== 'url'` 可见），统一走同源 `/api/artifacts/{id}/download?format=zip`（桌面壳与浏览器自动携带鉴权上下文，目录自动打包 `.zip`）。
- `MediaAssetRenderer.tsx`：通用预览头部 `headerBar` 补充紧凑下载按钮（单文件资产支持 `?download=1` 或浏览器直下，inline 文本支持前端 Blob 导出；已有外链不显示下载按钮）。
- `en.json` / `zh-CN.json` 双语补齐，零硬编码中文。

### 4. CLI `artifact download` & `artifact copy`（`cmd/askify/`）
- `askify artifact download <id>`（别名 `pull`）：
  - 支持 `-o/--out <path>`、`--archive`（保留归档包不解压）、`--format tar.gz|zip`、`--json` 及全局 `--profile`/`--server`/`--token`/`--config`；
  - 单文件/inline 默认保留源文件名落盘；目录归档默认请求 `tar.gz` 并安全解压到本地目录（若 `-o` 以 `.zip`/`.tar.gz`/`.tgz` 结尾或传 `--archive` 则直接保存压缩包）；
  - 输出保存路径、字节数、SHA-256（单文件/压缩包）或解压文件数。
- `askify artifact copy <id...>`（别名 `cp`）：
  - `--to <profile|url>`（必填，优先通过 `config.json` 命名档案解析，兼容直接 `http(s)://` URL + `--to-token`）、`--from <profile>`（省略则走默认分层配置）；
  - 可选 `--folder <path>`、`--project <name>`、`--share readonly`（复制成功后立即在目标实例生成只读分享链接并输出 `share_url`）、`--force-upload`、`--json`；
  - 无损搬运单文件 Blob、目录归档 Blob、inline 文本与 URL 产物，保留标题、描述、标签、类型与目录元数据。
- 更新 `cmd/askify/guide.go` 补齐 `artifact download` 与 `artifact copy` 速查。

## Verification Plan
- `go test -race ./internal/blob/... ./internal/server/... ./internal/desktop/... ./cmd/askify/...`
- `golangci-lint fmt --diff && golangci-lint run --allow-parallel-runners --new-from-rev=HEAD ./...`
- `make desktop-check`
- `pnpm --dir web exec biome check <modified-files> && pnpm --dir web typecheck && pnpm --dir web test && pnpm --dir web build`

## Delivery & Evidence
- **Layer 1 (`internal/blob`)**: 扩展 `Meta.Files` 与 `ArchiveLister`（`LocalStore` / `S3Store` 均支持存量归档自动遍历 / `ListObjectsV2` 兜底），新增 `PackDirectoryZip`（基于 `os.OpenRoot` 防符号链接 TOCTOU）、`ExportArchive`（zip / tar.gz）与 `ExtractTarGzToDir`。
- **Layer 2 (`internal/server` + `internal/desktop`)**: 新增 `GET/HEAD /api/artifacts/{id}/download` 统一导出下载端点与 `/api/blobs/{blobId}?download=1` 附件/归档导出支持；桌面端网关 `handleBlobProxy` 对 `?download=` 请求绕过磁盘缓存直通上游，保障鉴权与归档导出头完整透传。
- **Layer 3 (`web/src`)**: `ArtifactLibraryView.tsx` 检查器工具栏与 `MediaAssetRenderer.tsx` 预览顶栏新增一键下载按钮（覆盖单文件、目录归档自动 zip 与 inline 文本前端 Blob 导出），双语 `zh-CN.json` / `en.json` 严格对齐。
- **Layer 4 (`cmd/askify`)**: 新增 `askify artifact download|pull`（自动安全解压目录或 `--archive` 保留压缩包）与 `askify artifact copy|cp --to <profile|url>`（支持命名档案键名/中文别名、多 ID 批量复制、复用 SHA-256 秒传/直传、`--folder`/`--project` 覆盖、`--share readonly` 一键生成目标实例只读分享链，且显式 URL 未传 `--to-token` 时绝不泄漏默认实例 Token）；同步更新 `askify guide artifact`。
- **Verification**:
  - `golangci-lint fmt --diff` 与 `golangci-lint run --allow-parallel-runners --new-from-rev=HEAD ./...`：`0 issues`
  - `go test -race ./internal/blob/... ./internal/server/... ./internal/desktop/... ./cmd/askify/...`：全部 PASS
  - `make desktop-check`：PASS（`all modules verified`，零 CGO Windows 桌面壳编译通过）
  - `pnpm --dir web exec biome check ... && pnpm --dir web typecheck && pnpm --dir web test && pnpm --dir web build`：29 个测试文件 / 125 项测试全部 PASS（含零硬编码 CJK 守卫），生产构建通过。
- 规范：无新增跨模块规范变更；复用现有单控制面鉴权、零 CGO 与双语 i18n 既有约定。

