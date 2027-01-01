# Askify CI（Go + Playwright E2E + Web）与测试提速分层

## Baseline（2027-01-01）

### GitHub Actions 基线（步骤级拆分）

- **GitHub `CI`**（run `52707468393`）：中位 **157s**（2m37s）
  - `Go (Mod + Race Tests + Build)`: **156s** — `go test -race ./...` 97s + 串行 `CGO_ENABLED=0 go build` 46s（两者因 `CGO_ENABLED` 与 `-race` 编译标签不共享构建缓存）
  - `E2E (Playwright Chromium Regression)`: **137s** — 安装 Chromium 19s + 重复 `pnpm build`（含 `tsc --noEmit`）26s + `pnpm test:e2e` 68s
  - `Web (Biome + Typecheck + Vitest + Build)`: **49s** — `pnpm typecheck` 12s + `Vitest` 5s + `pnpm build`（再次跑 `tsc --noEmit` + `vite build`）18s
  - `Go (Format + Lint)`: **44s** — `golangci-lint run` 32s（无分析缓存）
  - `Desktop (Mod + Windows Zero-CGO Cross Build)`: **21s**
  - `Secret Scan (Betterleaks 2.x)`: **6s**
- **GitHub `Release`**（run `52706626347`，`v0.7.22`）：中位 **22m**
  - `Build & Push Multi-Arch Docker Image (GHCR)`: **1291s**（其中 `Build and push multi-arch container image` **1255s**）
  - **根因定位**：`Dockerfile` 的 `web-builder`（Node/pnpm/Vite）与 `go-builder`（Go 编译器）未声明 `FROM --platform=$BUILDPLATFORM`，在 `ubuntu-latest` (amd64) 构建 `linux/amd64,linux/arm64` 时，整个 `arm64` 前端安装/打包与纯 Go 编译均落入 QEMU ARM64 仿真执行。

### 本地单测基线（无缓存 `-count=1`，342 Go 用例 / 158 Web 用例）

| 套件 | 基线总耗时 | Top 包 / 文件分布 |
|---|---:|---|
| `go test -count=1 ./...` | **10.69s** | `internal/desktop` 8.93s、`internal/core` 4.41s、`cmd/askify` 2.56s、`internal/server` 2.29s、`internal/adapters/workspace` 0.43s |
| `go test -race -count=1 ./...` | **30.35s** | `internal/desktop` 14.63s、`internal/server` 11.91s、`internal/core` 10.89s、`cmd/askify` 7.54s、`internal/adapters/workspace` 4.39s |
| `TMPDIR=/dev/shm` 对照（普通 Go） | **10.38s** | 仅 `-0.31s`，证实本地瓶颈主要在定时等待、3s 热切阻塞、重复 DDL 迁移与缺少并行 |
| `cd web && pnpm test`（Vitest） | **7.14s**（Duration **6.42s**） | `transform` 8.82s、`collect` 22.95s、`tests` 3.10s、`prepare` 5.50s；最慢：`i18n.test.ts` 1.20s、`sound.test.ts` 0.90s |

基线最慢 Go 用例 Top 10（普通 / `-race`）：

1. `internal/desktop::TestDesktopProbeAndPasswordLoginToMultiUserServer`（3.23s / 3.93s）— `connectRemote` 先调用 `oldEmb.shutdown(3s)` 再停 `watcher`，SSE 长连接阻塞关服满 3s
2. `internal/desktop::TestDesktopLocalEmbeddedAttachAndHotSwitch`（3.15s / 3.70s）— 同上（热切远端卡满 3s）
3. `internal/core::TestRichAskMultiStepTimeoutPauseDraftAndDiscuss`（2.23s / 2.38s）— 硬编码 `TimeoutSeconds: 1` + `time.Sleep(1200ms)`
4. `cmd/askify::TestCLIAskJSONRichMediaAndTimeout`（1.04s / 1.21s）— 硬编码 `timeout_seconds: 1`
5. `internal/core::TestAskTimeoutRetryAndPause`（1.02s / 1.20s）— `executeAskTimeout` 硬编码 `time.Second<<attempt` 重试退避
6. `internal/server::TestOwnerScopedOperations`（0.15s / 0.94s）— 串行且多次新建 SQLite + Argon2id
7. `internal/desktop::TestDesktopPopupReadyAndSelfUpdateFlow`（0.36s / 0.84s）
8. `internal/desktop::TestWindowsNotifyBridgeLifecyclePrivacyAndGatewayAPI`（0.52s / 0.78s）
9. `internal/core::TestCoreRepositoryContract_SQLite`（0.18s / 0.68s）
10. `cmd/askify::TestCLIBuiltinTaskWorkflow`（0.13s / 0.60s）

---

## 分步优化与实测对比

### Step 1：Go 测试热点治理（commit `8b1b52b`）

- **修复真实 3s 热切阻塞**：`internal/desktop/runtime.go` 在 `connectRemote` 关闭旧 `embeddedBackend` 前先调用 `watcher.Stop()`，消除 SSE 长连接阻塞 `http.Server.Shutdown` 满 3s 的问题（同时修复桌面端本地热切远端 3s 卡顿）。
- **测试专用 SQLite 模板库复用 + `PRAGMA synchronous=OFF`**：新增 `internal/storage/sqlite/fasttest.go`（零 `testing` 依赖，生产默认关闭并保持 `synchronous(NORMAL)`），在 `internal/core`、`internal/server`、`internal/desktop`、`internal/adapters/workspace`、`cmd/askify` 的 `TestMain` 中启用，新建空库直接复用 `sync.Once` 预迁移模板并跳过重复 `goose` DDL（已有/legacy 文件不受影响）。
- **测试期定时注入与去竞态**：为 `core.StoreOptions` 增加 `AskTimeoutUnit`（默认 `time.Second`）、为 `Store` 增加 `timeoutRetryBase`（默认 `time.Second`），消除 1s / 1.2s 真实等待；将 `TestAskTimeoutRetryAndPause` 的失败 trigger 限定为 `WHEN NEW.status = 'timeout_auto'` 并在解除前先暂停，彻底消除高并发竞态；补齐 `updater_test.go` 对 `defer os.Remove` 的短轮询。
- **并发化**：经审计确认无环境变量/全局状态改写后，为 65 个测试文件中的 170 个隔离测试函数补齐 `t.Parallel()`，并通过 `go test -race -count=3 ./...`（1,026 次执行）零竞态、零 flaky 压测。

| 指标 | 基线 | Step 1 后 | 变化 |
|---|---:|---:|---:|
| `go test -count=1 ./...`（墙钟） | 10.69s | **3.72s**（验收 4.06s） | **-65.2%** |
| `go test -race -count=1 ./...`（热缓存墙钟） | 30.35s | **5.61s** | **-81.5%** |
| `internal/desktop`（普通 / `-race`） | 8.93s / 14.63s | **1.36s / 3.60s** | **-84.8% / -75.4%** |
| `internal/core`（普通 / `-race`） | 4.41s / 10.89s | **0.55s / 2.72s** | **-87.5% / -75.0%** |
| `internal/server`（普通 / `-race`） | 2.29s / 11.91s | **0.52s / 2.85s** | **-77.3% / -76.1%** |
| `cmd/askify`（普通 / `-race`） | 2.56s / 7.54s | **1.20s / 3.65s** | **-53.1% / -51.6%** |
| `internal/adapters/workspace`（普通 / `-race`） | 0.43s / 4.39s | **0.25s / 2.70s** | **-41.9% / -38.5%** |

### Step 2：前端 Vitest 与构建入口优化（commit `93bdd51`）

- **`web/vitest.config.ts`**：切为 `pool: 'threads'` 并固定 `poolOptions.threads.maxThreads: 4`；按 `test-layering.md` 拆为 `unit-pure`（29 个零全局改写纯 `.test.ts`，`isolate: false`）与 `unit-isolated`（5 个含 `vi.stubGlobal`/`vi.resetModules`/`globalThis` 改写的文件及未来 `.test.tsx`，`isolate: true`）。
- **`web/src/i18n/i18n.test.ts`**：`ts.createSourceFile` 关闭无用的 `setParentNodes`（改为 `false` 并用 `node.getStart(sf)`）。
- **`web/package.json`**：新增 `build:bundle`（`vite build`），保留 `build`（`tsc --noEmit && vite build`）原语义不变，供 CI 在已运行 `pnpm typecheck` 后跳过重复 `tsc`。

| 指标 | 基线 | Step 2 后 | 变化 |
|---|---:|---:|---:|
| Vitest `Duration`（34 文件 / 158 用例） | 6.42s | **3.92s**（复测 4.05s） | **-38.9%** |
| `pnpm test` 墙钟 | 7.14s | **4.43s** | **-38.0%** |
| `transform` / `collect` / `prepare` | 8.82s / 22.95s / 5.50s | **2.54s / 5.39s / 2.26s** | **-71.2% / -76.5% / -58.9%** |

### Step 3A：CI 工作流分层与缓存加速（commit `b1c28b3`）

- **`.github/workflows/ci.yml`**：
  - 拆分 `go-test`（`go mod verify` + `go mod tidy -diff` + `go test -count=1 ./...` + `CGO_ENABLED=0 go build`）与 `go-race`（`go test -race -count=1 ./...`）**并行执行**，保留 100% PR / `main` `-race` 覆盖的同时消除 97s + 46s 串行叠加；
  - 新增 `changes` 路径作用域检测（采用保守策略：仅白名单纯文档跳过重型 lane，未知/共享文件自动全量触发）+ 每周日 02:30 UTC 定时全量巡检 + `workflow_dispatch`（`scope: full|auto`），纯文档或仅桌面壳变更不再空跑 137s E2E；
  - `web-check` 与 `web-e2e` 改用 `pnpm build:bundle` 消除重复 `tsc --noEmit`（各省 ~12s）；
  - 为 `web-e2e` 补齐 `~/.cache/ms-playwright` 浏览器缓存（命中时仅装 OS 依赖），为 `go-lint` 补齐 `~/.cache/golangci-lint` 分析缓存；
  - `secret-scan` 保持每次无条件运行，所有 Action 严格保持 commit SHA pinning。
- **`Makefile`**：新增 `test-go-fast` 与 `test-fast` 一键本地快测入口（不改原有 `test` / `qa` 完整门禁语义）。

### Step 3B：Release 多架构 Docker 根因修复（commit `1a46284`）

- **`Dockerfile`**：
  - `web-builder` 与 `go-builder` 启用 `FROM --platform=$BUILDPLATFORM`，在宿主原生架构上仅构建一次前端并纯 Go 交叉编译 `linux/amd64` 与 `linux/arm64`，彻底消除 QEMU ARM64 仿真编译瓶颈；
  - 为 `pnpm install`、`go mod download` 与 `go build` 补充 BuildKit `--mount=type=cache`；
  - 保留 `web-builder` 完整 `pnpm build`（含 `tsc --noEmit`）与 `runtime` 目标架构镜像契约不变，不触碰 `release.yml` 发布链；
  - 通过 `docker buildx build --check .`（0 warnings）。

---

## 验收结果与 Commit 清单

- Commits（均在本地 `main`，尚未推送）：
  - `8b1b52b` `perf(test): speed up Go unit and race tests with SQLite template cache and parallelism`
  - `93bdd51` `perf(web): speed up Vitest with thread pool projects and add bundle-only build script`
  - `b1c28b3` `ci: parallelize Go race tests, cache Playwright/lint, and scope CI lanes by path`
  - `1a46284` `perf(docker): build web and cross-compile Go on native BUILDPLATFORM with BuildKit caches`
- 本地门禁全绿验证：
  - `golangci-lint fmt --diff` & `golangci-lint run --new-from-rev=df290968dfee96e0ea2f33127c07d6fe6412edfb ./...`（0 issues）
  - `go mod verify` & `go mod tidy -diff`
  - `go test -count=1 ./...`（4.06s）& `go test -race -count=1 ./...`（热缓存 5.61s / 验收 14.63s）& `-race -count=3` 压测全绿
  - `CGO_ENABLED=0 go build ./cmd/askify` & `make desktop-check`
  - `cd web && pnpm lint && pnpm typecheck && pnpm test && pnpm build:bundle` & `node --test npm/askify/test/resolve.test.js`
  - `docker buildx build --check .`（0 warnings）
  - `betterleaks git --revision="origin/main..HEAD"`（0 leaks）

## Acceptance Criteria

- [x] 记录本地 Go（普通 / `-race`）、Web 与 GitHub CI 各 job 基线。
- [x] 完成 Go 测试与 CI 分层/缓存提速并记录前后对比。
- [x] 完整本地门禁全绿，不削弱安全与发布验证。

## 后续观测与建议

1. 推送合入后在 GitHub Actions 核对一次真实 `CI` run 各 job 实测耗时（预期 `Go` 关键路径从 156s 降至 ~45–55s，`Web` 从 49s 降至 ~35s，`E2E` 暖缓存从 137s 降至 ~90s，纯文档 PR 仅跑 `changes` + `secret-scan` ~10s），以及下一次发版 `Release` 的 `publish-docker` 实测耗时（预期从 1291s 降至 ~2–3 分钟）。
2. 若后续 E2E 进一步增长，可考虑将 `web-e2e` 复用 `go-test` 的编译缓存或把非关键视觉/动效 spec 拆至夜间 `schedule` 档，日常 PR 保留核心鉴权/审批/分享冒烟。
