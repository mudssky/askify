# 路线图视图已完成路线图 / 里程碑的排序后置与过滤策略

## 背景与痛点

随着工作区数量增加（尤其是跨工作区聚合视图下），大量历史路线图和早期里程碑已全部交付完成（100% / `completed` / `archived`）。此外，FernFlow `trellis: reuse` 模式下存放在 `.trellis/roadmaps/` 的路线图此前未被扫描同步。

## 已确认设计决策（2026-12-29 定稿）

1. **已完成判定口径**：
   - 路线图：`status` 为 `completed` / `done` / `archived`，或 `total_tasks > 0 && completed_tasks >= total_tasks` 且无任何里程碑存在进行中任务；刚建好的空白草案路线图不算已完成。
   - 里程碑：`status` 为 `completed` / `done` / `archived`，或 `total_tasks > 0 && completed_tasks >= total_tasks && in_progress_tasks === 0`。
2. **方案 A（活跃优先排序 + 底部折叠分组 + 一键隐藏开关）**：
   - 路线图默认按「进行中 > 规划中 > 已全部完成」稳定排序，已完成路线图自然沉底；左栏大纲将已完成路线图收纳至底部可折叠分组「已完成路线图 (N)」（默认折叠，命中搜索词或用户主动选中内部里程碑时自动展开）；
   - 顶部工具栏新增一键开关「隐藏已完成」，持久化至 `localStorage`（`askify:roadmap:hide-completed`），开启后过滤已全部完成的路线图与已完成里程碑。
3. **路线图内部已完成里程碑（保持版本序）**：
   - 严格保留里程碑版本顺序不打乱；在存在未完成里程碑的活跃路线图内，默认将已全部完成的里程碑收起到紧凑折叠条，点击可按原版本顺序展开；默认选中项优先落在未完成/进行中的里程碑上。

## Checklist

- [x] 确认「已完成判定口径」、默认展示策略（方案 A 沉底折叠 + 一键隐藏）及已完成里程碑处理方式
- [x] 同步修复 `.trellis/roadmaps/` 路线图扫描（`internal/adapters/workspace/roadmaps.go`）并补齐 Go 回归测试
- [x] 在 `web/src/lib/workspace.ts` 实现 `isMilestoneCompleted`、`isRoadmapCompleted`、`getRoadmapSortBucket`、`sortRoadmapsActiveFirst` 与 `filterRoadmaps({ hideCompleted })` 并补齐 `workspace.test.ts` 单测
- [x] 在 `web/src/components/RoadmapView.tsx` 接入隐藏已完成开关、已完成路线图折叠分组、已完成里程碑折叠条与中英文 i18n 文案
- [x] 运行 `make fmt-check`、`make lint-go LINT_BASE_REV=HEAD`、`make lint-web`、`make test-web`、`make test-go` 与 `make web-build` 全部通过

## 实际交付与验证证据

- **后端修复**：`internal/adapters/workspace/roadmaps.go` 支持同时扫描 `.fernflow/roadmaps` 与 `.trellis/roadmaps`（同名 slug `.fernflow` 优先）；`internal/adapters/workspace/roadmap_test.go` 新增 `TestTrellisReuseRoadmapDiscoveryAndSync`。
- **前端实现**：`web/src/lib/workspace.ts`、`web/src/lib/workspace.test.ts`、`web/src/components/RoadmapView.tsx`、`web/src/i18n/locales/zh-CN.json`、`web/src/i18n/locales/en.json`。
- **验证证据**：
  - `make fmt-check` 通过；`make lint-go LINT_BASE_REV=HEAD` 0 issues；
  - `make lint-web`（Biome + `tsc --noEmit`）通过；
  - `make test-web`：34 test files / 157 tests passed（含 `i18n.test.ts` 无硬编码中文门禁）；
  - `make test-go`（`go test -race ./...`）全仓通过；
  - `make web-build` 构建成功。
- **规范**：无需更新 — `task spec match --git-diff` 命中 0 条活跃规范（当前仓库无活跃 `spec/` 规则），本次为常规适配层 bug 修复与前端筛选排序交互增强。
