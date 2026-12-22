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

## 3. 验收标准（规划态）

- [ ] 完成全仓复用/质量/效率三维度 Simplify 审查并清零 SAFE 级与选定 CAREFUL 级问题；
- [ ] `web/` 前端 Biome warning 显著收敛（目标接近 0）、超大核心组件完成合理模块化拆解；
- [ ] `make qa`、`make desktop-check` 与 `betterleaks` 全绿，零功能回归。
