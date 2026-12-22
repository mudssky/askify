# 前端路由与数据层升级：TanStack Router、TanStack Query 与产物目录路径层级

## 1. 目标与时机

- **阶段归属**：`v0-5-frontend-arch-and-e2e`（置于 v0.4 公开首发之后、v1.0 用户模式之前），在不影响 v0.4 稳定发版的前提下完成前端架构升级，并为后续多层级详情页与用户模式权限路由铺平道路。
- **对照 `/project-standards`**：遵循「有明确收益信号再引入」原则，引入与既有技术生态一致的 **TanStack Router** + **TanStack Query**。

## 2. 核心规划

1. **TanStack Router 渐进迁移与类型安全 Search Params**：
   - 保留 Go 服务端 `handleWebUI` 现有 SPA fallback 与保留前缀隔离（避开 `/api/`、`/s/`、`/mcp`、`/_desktop/`），浏览器与 Wails 桌面端本地回环网关 100% 通用；
   - 逐步把平级 `?tab=...` 升级为语义化嵌套路径：
     - `/asks/:itemId`、`/asks/:itemId/votes`（全员投票与设备明细独立可直链页）
     - `/artifacts`、`/artifacts/:project/*folderPath`（产物虚拟目录路径层级）
     - `/workspaces/:wsId/roadmaps/:roadmapId`、`/workspaces/:wsId/tasks/:taskId`（含任务级决策树与多文档视图）
     - `/history`、`/settings`
   - 保留对老 `?tab=...&item=...&artifact=...&ws=...` 深链的兼容重定向层，确保历史上发出去的链接永不失效；
   - 将筛选条件（分类、标签、时间范围、分页页码、关键词）升级为类型安全的 Search Params，刷新不丢、复制链接直接还原现场。
2. **TanStack Query 统一服务端状态与 SSE 精准失效**：
   - 收拢散落在 `App.tsx`、`WorkspaceView.tsx`、`ArtifactLibraryView.tsx`、`AskShareBar.tsx` 中的手写 `useEffect + fetch + loading + syncTick` 样板逻辑；
   - 将现有 SSE 事件总线（`item.updated`、`artifact.*`、`share.updated`、`workspace.updated`、`notice.*`）直接映射为 `queryClient.invalidateQueries` / 局部缓存更新，获得请求去重、后台刷新与切页秒开体验。
3. **产物库虚拟目录路径层级（`folder_path`）**：
   - 为独立直推与审阅沉淀产物补齐可选逻辑目录路径（如 `prototypes/homepage/`、`specs/v0.4/`、`screenshots/before-after/`），支持左侧目录树浏览与面包屑钻取，同时兼容既有平铺画廊与表格筛选。

## 3. 验收标准（已完成）

- [x] 引入 TanStack Router 与 TanStack Query，主端 5 大模块与深层详情页均具备类型安全路径与搜索参数，且完整兼容历史 `?tab=...` 深链（提交 `adfd582`、`d3f4966`）；
- [x] Wails 桌面端导航栈（`←/→`）、菜单栏软导航与 `?embed=1` 嵌入模式全部兼容（`navigation.test.ts` + `App.tsx` 路由同步）；
- [x] 产物中心支持虚拟目录路径层级（`artifact_folders` + `folder_path`）、系统固定「审阅自动归集」按项目分组、左侧默认展开目录树（C2 纯左树导航）、拖拽归类与本地文件夹批量导入（提交 `bd8d2e3`、`3df7290`）。
