# Askify UI 交互原型索引（按版本阶段与全局序号）

本地打开 [`index.html`](./index.html) 即可在统一原型台内按阶段切换预览所有原型。

为方便一眼看出全部原型的演进顺序，目录统一按 **阶段子目录 + 两位全局递增序号（`01` → `23`）** 组织，共享示例数据集中在 `shared/`：

```text
docs/prototypes/
├── index.html                  # 统一原型索引台（支持阶段切换与 URL hash 定位）
├── README.md                   # 本演进索引
├── shared/                     # 早期原型（01–10）共享的静态演示数据
├── 01-v0.1-early/              # 01–08：视觉基线与去班味探索
├── 02-v0.2-workbench/          # 09–11：融合工作台与统一 Ask
├── 03-v0.3-review-loop/        # 12–16：路线图、产物中心、顶栏全屏、画框批注、分页
├── 04-v0.4-ecosystem/          # 17–22：窗口路由动效、侧栏图标、官网候选、可分享投票
└── 05-v0.5-arch-and-drive/     # 23+：虚拟目录与轻量云盘、架构演进
```

---

## `05-v0.5-arch-and-drive/` · 虚拟目录、轻量云盘与全栈进阶

| 序号 | 文件 | 原代号 | 主题 | 状态 |
| --- | --- | --- | --- | --- |
| **23** | `05-v0.5-arch-and-drive/23-artifact-drive-and-folders.html` | — | 产物中心虚拟目录与轻量云盘（方案 2：SQLite `artifact_folders` + 固定「审阅自动归集」+ 本地目录批量导入 vs 原型整包） | 评审中 |

## `04-v0.4-ecosystem/` · 生态联动、桌面动效与官网候选

| 序号 | 文件 | 原代号 | 主题 | 状态 |
| --- | --- | --- | --- | --- |
| **22** | `04-v0.4-ecosystem/22-shareable-voting.html` | T | 可分享只读链接与社区投票拍板（底特律变人式分支统计） | 已落地 |
| **21** | `04-v0.4-ecosystem/21-site-swiss-craft.html` | S3 | 官网方案 C · 瑞士极净图录风 | 官网候选 |
| **20** | `04-v0.4-ecosystem/20-site-split-playground.html` | S2 | 官网方案 B · 首屏虚拟桌面交互演示 | 官网候选 |
| **19** | `04-v0.4-ecosystem/19-site-editorial-warm.html` | S1 | 官网方案 A · 暖纸编辑部风格 | 官网候选 |
| **18** | `04-v0.4-ecosystem/18-sidebar-toggle-icons.html` | R | 顶栏与侧栏折叠切换图标与落位对比 | 已落地 |
| **17** | `04-v0.4-ecosystem/17-window-routing-and-motion.html` | Q | 桌面待办窗口路由可配置化与托盘角 GPU 投影舒展入场动效 | 已落地 |

## `03-v0.3-review-loop/` · 审阅闭环与路线图可视化

| 序号 | 文件 | 原代号 | 主题 | 状态 |
| --- | --- | --- | --- | --- |
| **16** | `03-v0.3-review-loop/16-list-pagination-modes.html` | P | 长列表加载与分页交互（画廊自动续载 + 表格服务端分页，采纳方案 C） | 已落地 |
| **15** | `03-v0.3-review-loop/15-image-annotations.html` | O | 图片与截图画框坐标批注（侧栏/气泡/双图对比，采纳方案 A） | 已落地 |
| **14** | `03-v0.3-review-loop/14-topbar-and-fullscreen.html` | N | 40px 无边框合一顶栏、导航历史栈与全屏零滚动条 | 已落地 |
| **13** | `03-v0.3-review-loop/13-artifact-library.html` | M | 统一 Artifact 产物管理中心（三方案对比，采纳方案 C） | 已落地 |
| **12** | `03-v0.3-review-loop/12-roadmap-views.html` | L | 工作区路线图与里程碑视图（三方案对比） | 已落地 |

## `02-v0.2-workbench/` · 统一工作台与多模态 Ask

| 序号 | 文件 | 原代号 | 主题 | 状态 |
| --- | --- | --- | --- | --- |
| **11** | `02-v0.2-workbench/11-rich-ask-unified.html` | K | 统一 Ask 连问、逐题 Note、异步超时与异构富媒体预览 | 已落地 |
| **10** | `02-v0.2-workbench/10-tasteskill-ledger.html` | J | 无色克制工作面探索 | 参考基线 |
| **09** | `02-v0.2-workbench/09-unified-workbench.html` | I | 融合工作台（A 可折壳 + F 沉浸工作纸） | 已落地 |

## `01-v0.1-early/` · 早期视觉与交互探索（历史归档）

| 序号 | 文件 | 原代号 | 主题 | 批次 |
| --- | --- | --- | --- | --- |
| **08** | `01-v0.1-early/08-v2-embed-popup.html` | H | 二版嵌入与桌面弹窗 | 二版去班味 |
| **07** | `01-v0.1-early/07-lighttable.html` | G | 摄影灯箱选片对比 | 二版去班味 |
| **06** | `01-v0.1-early/06-reader-flow.html` | F | 漫画阅读流 | 二版去班味 |
| **05** | `01-v0.1-early/05-gallery-stage.html` | E | 极简画廊舞台 | 二版去班味 |
| **04** | `01-v0.1-early/04-embed-and-popup.html` | D | 初版嵌入与弹窗 | 初版视觉基线 |
| **03** | `01-v0.1-early/03-editorial-desk.html` | C | 暖纸编辑台（`sepia` 基线） | 初版视觉基线 |
| **02** | `01-v0.1-early/02-darkroom.html` | B | 暗房模式（`darkroom` 基线） | 初版视觉基线 |
| **01** | `01-v0.1-early/01-framed-sheet.html` | A | 工作纸（`sheet` 基线） | 初版视觉基线 |
