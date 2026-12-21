# 统一 Artifact 产物管理中心：分类浏览、检索与溯源跳转

## 1. 背景与痛点

随着统一 `abench ask`（支持异构 `MediaAsset`、选项预览、改前/改后对比、用户 Note 贴图/附件）与 `abench push` 的落地，Agent 与人类在协作过程中会持续沉淀大量高价值中间产物：

- UI 改前/改后截图、多套设计候选图、标注附图
- 可交互 HTML 原型目录（`dist-preview` / 交互 Demo）
- Markdown 技术方案、架构评审报告、代码片段
- 视频录屏、音频片段、未来 3D 模型（`.glb`/`.gltf`）及通用附件

当前现状是：**所有产物都依附在各自的历史条目（`Item`）内部**，虽然底层 `Blob`（本地目录 / S3 兼容对象存储）已经完成了内容寻址存储与去重，但缺少面向人的「产物视角」视图：

1. **找产物难**：想找三天前 Agent 画的那版 HTML 原型或某个方案的对比图，只能去「历史检索」一条条点开回忆；
2. **缺少分类浏览**：没法只看“所有 HTML 原型”“所有截图”“所有 Markdown 报告”，也无法按项目或是否最终采纳筛选；
3. **上下文割裂与复用不便**：看到一张图或一份报告后，需要一键回到当初讨论它的那条提问/验收上下文，或者跨不同轮次把两版历史产物拉到一起做 1v1 对比；
4. **存储治理缺口**：随着时间推移，难以直观查看 Blob/S3 空间占用与清理不再需要的历史大文件。

---

## 2. 核心目标与功能范围（分阶段）

本功能的两大核心价值场景同等重要：
1. **独立产物交付与分享（不一定要走阻塞 `ask`）**：Agent 做完一个交互式 HTML Demo、可视化图表、设计稿、压测报告、演示录屏或导出文件后，很多时候**并不需要人类做阻塞拍板**，只是想把产物推送上来方便随时打开、分类回看或发给别人/其他设备看。通过统一产物中心，Agent 可以零阻塞直推产物，彻底告别“临时起 `python -m http.server`”或拿 `ask/push` 硬凑待审队列；
2. **审阅产物自动归集与溯源回跳**：所有通过 `ask` / `push` / `note` 产生的附件、选项预览和改前/改后对比图也自动沉淀在同一座产物库里，支持按类型分类浏览、跨轮次拉起对比，并一键跳回当时对应的提问上下文。

### Phase 1：统一产物中心 + 独立直推 + 溯源回跳（MVP）

1. **双源统一入库（全部复用既有 Local / S3 Blob 存储）**：
   - **独立直推入口（非阻塞、不占待审红点）**：新增 `abench artifact push`（或兼容 `abench share` 别名）与 `POST /api/artifacts`，支持推单文件、静态 HTML 目录、Markdown 报告、图片/视频/模型等，附带 `--title` / `--project` / `--tags` / `--desc`，推送完成后立即返回可直接访问的预览链接；
   - **自动归集既有审阅/提问产物**（一份 `Item` 中的全部产物按细粒度投影）：
     - `push` 候选列表：`Item.Candidates[]`
     - `ask` 整卡附件与对比：`Item.Ask.Attachments[]`、`Item.Ask.Compare.{Before, After}`
     - `ask` 题级附件与对比：`Item.Ask.Questions[].Attachments[]`、`Compare`
     - `ask` 选项预览：`Item.Ask.Questions[].Options[].Preview`
     - 人类批注附件：`Item.Feedback.Attachments[]`、`Item.Feedback.Answers[].Attachments[]`
2. **多维分类与筛选**：
   - **产物类型 Tab / Chip**：全部 / HTML 原型 & Demo / 图片 / Markdown 文档 / 代码 / 视频音频 / 3D 模型 / 其他文件
   - **来源类型过滤**：独立分享产物（Demo/交付物）/ 提问与审阅产物 / 人类 Note 附图
   - **项目与标签过滤**：按 `project` 与 `tags` 快速切换
   - **采纳结果过滤**（针对来自 Ask/Push 的产物）：全部 / 已采纳（`approved` / 胜出候选 / 所选选项预览）/ 已打回 / 待审中
   - **关键词检索**：按产物标题（`label`）、文件名、标签、所属提问标题与摘要即时筛选
3. **应用内预览、一键分享与溯源跳转**：
   - 列表支持**网格画廊（视觉 / HTML Demo 友好）**与**紧凑明细列表（文档 / 文件友好）**切换；
   - 点击产物直接在右侧抽屉或应用内灯箱预览（100% 复用现有 `MediaAssetRenderer` + `ImageLightboxModal`，HTML 桌面/平板/手机多视口、Markdown Mermaid、高清图原生可看）；
   - **一键复制直达预览链接**（方便在团队内网 / 聊天窗口直接分享刚生成的 Demo 或报告）；
   - **一键「跳转到原提问 ↗」**（若来自 Ask/Push/Note）：直接切换到对应审阅/历史条目并高亮定位到所属 `item_id`（多题时自动切到对应 `question_id`），完整还原当时的决策上下文与对话摘要。
4. **跨条目对比（复用现有 `CompareStage` 杀手级联动）**：
   - 在产物库中支持勾选任意 2–4 个同类型（或异构）产物，一键拉起 `CompareStage` 进行并排/卷帘对比——例如把“第一版 Demo”和“第三版定稿 Demo”跨轮次拉到一起对比。

### Phase 2：收藏置顶、统一短链访问统计、OSS 原链策略与存储治理

1. **收藏 / 置顶与版本分组**：允许人类把定稿原型、关键架构图标记为 `Pinned / Final`，或按 `series / slug` 把同一 Demo 的 v1 / v2 / v3 串成版本时间线；
2. **统一短链访问统计与可选 OSS 原链开关**：
   - 底层无论是本地存储还是 RustFS/S3（OSS），对外默认统一收敛为 `agent-bench` 服务链接（`/api/blobs/{id}` 及可选短链 `/a/{short_id}`），避免暴露私有桶凭据；
   - **全量收集、精选展示**：在统一访问入口全量落盘 HTTP 层访问元信息（受信任代理透传的客户端 IP、完整 `User-Agent` 与 `Sec-CH-UA` Client Hints 解析出的 OS/设备类型/浏览器、来源 `Referer`、`Accept-Language`、访问时间、状态码/响应字节数/`Range` 标识、`is_bot` 爬虫标记、以及是否为登录态/桌面端访问；支持短时间窗去重与保留期滚动清理）；**UI 首期聚焦展示高价值核心指标**（总访问量、估算独立访客、主要设备/OS 分布、最近访问时间），其余细粒度字段入库留底，后续按需随时开放筛选与图表展示；
   - 提供**可选存储链接策略开关**：默认走 `agent-bench` 统一代理链（兼顾鉴权与访问统计）；若用户明确配置了公有 OSS/CDN 域名，可选开启「302 跳转至 OSS 原链（保留统计后转大流量直下）」或「直接展示原链」。
3. **分享权限边界、二维码与访问安全治理（与 `12-21-shareable-ask-voting-and-access-control` 共用同一套分享令牌底座）**：
   - 默认局域网免打扰直通，可按需开启公网安全模式；
   - 单条分享链接支持按需配置**安全码（Passcode）**、**最大访问次数上限（如 1/10/50 次或无限）**、**有效期（TTL）**与**一键吊销**，且分享令牌严格限定仅访问该产物，绝不暴露主工作台或其他管理接口；
   - 所有分享链接支持**一键切换二维码弹窗 / 导出**，方便手机端扫码直开预览。
4. **存储空间观测与引用计数清理（GC）**：展示本地 `blobs/` 或 S3 Bucket 占用分布，支持按时间/未收藏/孤立 Blob 安全清理。

---

## 3. 技术方案概要

- **数据索引策略（零侵入、可重建）**：
  - 方案 A（推荐）：在 SQLite 新增轻量索引表 `item_artifacts`（字段：`artifact_id`, `item_id`, `question_id`, `option_key`, `source_role`, `kind`, `label`, `mime`, `size`, `blob_id`, `project`, `item_title`, `item_status`, `decision`, `adopted`, `created_at`），写入/更新 `Item` 或 `Feedback` 时同步更新索引，启动时若检测到空表/版本升级则自动从 `items` 全量回填（回填耗时毫秒级）。
  - 方案 B（纯内存/按需扫描）：条目数 < 1000 时也可直接查询 `items` 展开投影，但分页、按类型计数与跨项目排序不如独立索引表干净。
- **API 契约**：
  - `GET /api/artifacts?kind=&project=&role=&adopted=&q=&limit=&offset=`：返回分页产物列表与各分类聚合计数（`facets`）。
  - 复用既有 `/api/items/{id}/assets/...` 与 `/api/blobs/{id}` 资源访问链路（含桌面端 SHA-256 LRU Range 206 缓存）。
- **前端导航**：
  - 左侧导航栏在「审阅比选」「历史检索」之后新增「产物库」（`artifacts`），视觉严格遵循 `DESIGN.md` 暖纸/暗房/浅纸三套主题。

---

## 4. 待讨论问题（Open Questions）

1. **导航定位**：是作为独立一级 Tab「产物库」放在左侧栏，还是先作为「历史检索」下的二级视图切换（`按提问` / `按产物`）？
2. **默认去重粒度**：同一个 `blob_id`（SHA-256 相同）如果在多次提问中被反复引用，在产物库中是按「每次出现」展开（方便看每次提问记录），还是按 `blob_id` 折叠聚合（显示“被 3 条提问引用”并展开跳转列表）？
3. **是否需要独立推送命令**：Phase 1 先纯粹做现有 `ask` / `push` / `note` 产物的统一聚合视图，还是同步提供 `abench artifact push`？
4. **跨条目对比与清理优先级**：Phase 1 是否把「勾选 2 个历史产物拉起 `CompareStage` 对比」一并纳入，还是先做好分类浏览 + 预览 + 跳转回提问？

---

## 5. Status & Phase 1 落地记录

- 当前阶段：`completed`（Phase 1 已完成前后端 + CLI + MCP 全链路落地、线上部署与人工真机验收；Phase 2 统一短链统计与分享权限治理并入后续分享治理迭代）。
- 已落地的核心能力：
  - **后端核心与存储（`internal/core/artifact.go`、`sqlite_repo.go`、`store.go`）**：新增 `standalone_artifacts` SQLite 持久化表、`artifact.created / updated / deleted` SSE 事件，以及双源（独立直推 + Ask/Push/Note 自动细粒度投影）聚合索引、按 `blob_id` 默认去重与逐次展开切换、多维交叉分面统计（`facets`）、`pdf / table / office` 分类归一及静态目录（`d-*`）尾斜杠预览路径。
  - **API 与 MCP（`internal/server/artifacts.go`、`mcp.go`）**：实现 `GET/POST /api/artifacts`、`GET/PATCH/DELETE /api/artifacts/{id}`（自动补全 Blobstore 元信息）以及 MCP 工具 `agent_bench_push_artifact`、`agent_bench_list_artifacts`。
  - **CLI（`cmd/abench/artifact.go`、`guide.go`）**：新增 `abench artifact push|list|delete` 与 `abench share` 别名及 `abench guide artifact` 帮助卡片。
  - **Web 前端（`ArtifactLibraryView.tsx`、`MediaAssetRenderer.tsx`、`viewers/*`）**：落地「方案 C 融合工作台」（顶栏分类 Chip、网格/明细双视图、右侧可折叠预览与溯源检查器、`SearchableMultiSelect` + `TaskTimeRangePicker`、跨条目 2–4 产物 `CompareStage` 对比、溯源跳转精确聚焦 `question_id`、独立直推/上传弹窗、深链 `/?tab=artifacts&artifact=...` 接入顶栏面包屑与前进/后退历史栈及 `Ctrl+K` 命令面板）。
  - **按格式独立懒加载查看器（零首屏/弹窗开销）**：PDF 原生 iframe + 全屏预览；代码高亮 `CodeViewer`（`highlight.js/lib/core` + diff/JSON 美化）；CSV/TSV 零依赖 RFC-4180 解析与交互表格 `TableViewer`；Excel `.xlsx` 仅在打开 `.xlsx` 时动态加载 `read-excel-file/browser` 多 Sheet 表格；Word `.docx` 懒加载 `DocxViewer`（`docx-preview` 白纸画布）；PowerPoint `.pptx` 懒加载 `PptxViewer`（`jszip` 幻灯片卡片与嵌图解析）。
- 自动化验证：
  - `web`: `pnpm test`（14 文件 64 用例全绿）、`tsc --noEmit` 零错误、`vite build` 确认主包与弹窗包零侵入，所有重型格式查看器均拆为独立异步 chunk。
  - `go`: `go test -race ./...` 全包通过；`desktop/` Windows `amd64` 交叉编译通过。
  - Phase 2（统一短链访问统计、安全码/TTL 分享令牌与存储 GC）保留后续迭代。
