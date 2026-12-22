# 开源首发前 Simplify 全仓代码治理（复用、质量、效率与超大文件收敛）

## 1. 定位与执行时机

- **最佳卡点**：置于 `v0-4-ecosystem-and-launch` 末尾——**所有 v0.4 功能封板（Feature Freeze）之后、`12-21-macos-verification-and-oss-launch` 正式公开开源发布与真机验收之前**。
- **为什么卡在这里**：
  - 功能快速迭代阶段过早全仓重构容易随新特性迅速反弹；
  - 而在仓库切换 Public 公开给社区前做一轮系统性的 Simplify 治理，可一次性提升开源代码门面、消除存量告警、压降维护成本，并由紧随其后的发版前真机验收兜底。

## 2. 治理重点（按 Simplify 三维度 + 风险分级执行）

1. **代码复用（Reuse）**：
   - 收敛 `internal/server/` 重复的媒体路径/Blob 读取与 JSON 校验样板；
   - 收敛 `web/src/` 中重复的弹窗外壳、徽章样式、媒体 URL 解析与剪贴板/Toast 交互。
2. **代码质量与可读性（Quality & Decomposition）**：
   - 优先拆解已过度膨胀的单文件组件：`web/src/App.tsx`（3100+ 行）、`WorkspaceView.tsx`（4800+ 行）、`AskCard.tsx`（2000+ 行）、`ArtifactLibraryView.tsx`（2300+ 行）；
   - 清理前端存量 ~200 条 Biome warning（`useExhaustiveDependencies`、`noNonNullAssertion`、`noLabelWithoutControl` 等）与历史遗留死代码；
   - 核对 Go 侧 `golangci-lint` 基线，逐步前移 `GOLANGCI_LINT_BASELINE` 直至全仓零基线豁免。
3. **效率与构建体积（Efficiency）**：
   - 检查前端首屏 chunk 拆分（解决 Vite `> 500 kB` chunk 提醒，把低频弹窗与重型模块进一步懒加载）；
   - 检查高频列表渲染与 SSE 广播路径中的多余深拷贝或重复请求。
4. **执行纪律（SAFE → CAREFUL → RISKY）**：
   - 先批量落地 SAFE 级清理（死代码、重复工具函数、静态告警）；
   - CAREFUL 级拆分（大组件拆文件、公共 Hook 抽取）分模块小步提交，每步跑通 `make qa`；
   - RISKY 级结构调整（如引入 TanStack Router / TanStack Query）严格留到 `v0-5-frontend-arch-and-e2e`，不在发版前 Simplify 中混做。

## 3. 验收标准

- [x] 完成全仓复用/质量/效率三维度 Simplify 审查并清零 SAFE 级与选定 CAREFUL 级问题；
- [x] `web/` 前端 Biome warning 显著收敛（202 warnings + 9 infos → 46 warnings + 0 infos，-77%，全部核心巨石文件 0 告警）、超大核心组件完成合理模块化拆解；
- [x] `make qa`、`make desktop-check` 与 `betterleaks` 全绿，零功能回归。

## 4. 实际交付与验证记录

- **分批原子提交（共 12 个主题提交）**：
  - `c611099`：沉淀统一弹层原语 `web/src/components/ui/{ModalShell,DrawerShell,PopoverShell}.tsx`（预埋 `data-motion-surface` 动效挂载点）、新增 Vite `manualChunks` 分包（`MarkdownRenderer` 856 kB → 52 kB，清零 `>500 kB` chunk 提醒）、迁移 `ShortcutModal` / `CommandPaletteModal` / `BuiltinWorkspaceModals` 并清零 `web/src/lib/` 告警；
  - `ed28d2b`：拆解 `WorkspaceView.tsx`（4,963 → 3,793 行，-1,170 行）至 `web/src/components/workspace/{WorkspaceSpecsTab,WorkspaceTelemetryTab,WorkspaceDetailDrawer,workspaceBadges}.tsx`，抽屉接入 `DrawerShell`，告警 29 → 0；
  - `a84378d`：拆解 `ArtifactLibraryView.tsx`（2,899 → 2,372 行，-527 行）至 `web/src/components/artifacts/{ArtifactCompareModal,ArtifactUploadModal,artifactHelpers}.tsx`，双弹窗接入 `ModalShell`，告警 12 → 0；
  - `6727fdc`：拆解 `SettingsView.tsx`（4,106 → 2,984 行，-1,122 行）至 `web/src/components/settings/{AppearanceSettingsSection,SoundSettingsSection}.tsx`，告警 7 → 0；
  - `3264a67` / `11d7d89` / `24043bb` / `b698038` / `176032d`：依次清零 `App.tsx`（27→0）、`TaskSourcesSection.tsx` + `api.ts`（24→0）、`AskCard.tsx`（12→0）、日期选择器/会话面板/代码查看器/顶栏面包屑与 `MarkdownRenderer` Mermaid 灯箱（迁至 `ModalShell`）/`RoadmapView` 告警；
  - `8effd02`：清零全仓 Go 正确性与资源关闭类告警（`govet` / `ineffassign` / `unused` / `wastedassign` / `sqlclosecheck` / `errorlint` 全仓 0 issues）；
  - `f6e0d39`：按领域平拆 `internal/core/store.go`（2,043 → 1,161 行）为 `store.go` + `store_notices.go` + `store_artifacts.go`；
  - `597adea`：将 `internal/server/server.go` 路由注册按安全鉴权域抽离至 `internal/server/routes.go`（公开分享域 / Webhook 域 / 主 Token API 域 / MCP 域 / 静态域），与后续 `chi/v5` 子路由 1:1 映射。
- **为后续底座升级与微动效的刻意留白**：
  - 未重复重构即将由 Cobra 与官方 MCP SDK 替换的 `cmd/askify/main.go` 与 `internal/server/mcp.go` 底层胶水；
  - 全部公共弹窗/抽屉外壳均已统一预留 `data-motion-surface` 属性，后续微动效打磨可直接集中挂载。
- **验证证据**：
  - 前端：`pnpm typecheck` 0 错、`vitest run` 25 files / 112 tests 全绿、`vite build` 0 大包告警、Biome 0 errors（202 → 46 warnings，0 infos）；
  - Go 后端：`go test -race ./...` 全仓 9 包通过、`golangci-lint` 正确性规则集全仓 0 issues、Windows 桌面端交叉 `go vet` & `go build -tags production` 通过；
  - 安全门禁：每次提交均通过 `betterleaks` 零泄漏扫描。
- **规范**：无需更新 — 项目尚未初始化 `.fernflow/spec` 目录（且当前策略 `collaborative.updateSpec=ask`）；公共弹层原语（`components/ui/*`）与安全鉴权域路由分组（`internal/server/routes.go`）模式已在代码注释中明确沉淀，后续初始化规范目录时可直接纳入。

