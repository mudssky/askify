# AI 交互式讲解生态与多文件 HTML/CSS/JS 打包交付方案

## Goal

围绕「让 AI 通过交互式可视化页面解释任何复杂技术概念/代码/架构」这一超高频刚需场景，梳理并决策三个核心问题：
1. **最佳讲解 Skill 选型**：对比现有有状态课程型 `teach` skill 与社区单文件可视化讲解标杆（`visual-explainer` / `html-explainer` / `explainer-pack`），沉淀与 `askify` 护眼阅读台绝配的工作流；
2. **单文件 vs 多文件（HTML/CSS/JS/assets 分离）交付方案**：核实现有 `askify` 目录打包能力，补齐非根入口页（如 `lessons/0001-xxx.html`）与跨机 MCP 多文件推送缺口；
3. **产品边界**：明确哪些属于 `askify` 本体内置能力，哪些保持为官方配套可选 Skill，不破坏单二进制与 Agent-agnostic 架构红线。

## Current State Audit（基于源码核实）

- **单文件推送**：`askify push --file ./explain.html` 走 SHA-256 去重秒传 / Presign 直传，开箱最轻、可单文件下载离线打开、分享最稳。
- **多文件目录推送（已内置底座）**：`cmd/askify/client.go` 中 `uploadLocalPath` 在传入目录时已自动跳过 `.git` / `node_modules`，经 `blob.PackDirectoryTarGz` 打成 `.tar.gz` 上传为 `kind=archive`；服务端按静态目录托管，默认访问根目录 `index.html`，相对路径引用的 `./style.css`、`./app.js`、`./assets/*` 均可正常加载。
- **当前真实缺口（卡在 `teach` 与模块化讲解上的 3 个点）**：
  1. **不支持指定非根子入口（`--entry`）**：像 `teach` 工作区采用 `./lessons/0001-raft.html` + `./assets/theme.css` + `./reference/glossary.html` 结构，根目录并无 `index.html`；直接推单文件会导致 `../assets/theme.css` 404，直接推整目录又没法直接打开指定课时；
  2. **缺少「单文件自动内联」辅助选项**：当用户只想发一个离线便携单文件给他人或永久归档，但源码拆成 `index.html + style.css + app.js` 时，缺少一键内联打包（或推目录后导出单文件）的轻量路径；
  3. **跨机 MCP 工具推多文件不便**：远端纯 HTTP MCP 场景（无本机 CLI）目前对多文件 HTML/CSS/JS 组合推送缺乏简洁接口。

## Single-File vs Multi-File Trade-offs

| 维度 | 单文件自包含 HTML（Inline CSS/JS/SVG） | 多文件分离目录打包（HTML + CSS + JS + assets） |
| :--- | :--- | :--- |
| **最佳适用场景** | 一次性临时讲解（“图解这段并发代码 / 解释 Raft / 讲清这次 PR Diff”） | 系列课程工作区（`teach`）、共享主题/组件库的多页教程、超长交互微应用 |
| **Agent 生成与修改成本** | 初次一次生成最快、零路径配置；超过 800 行后局部修改费 Token | 模块清晰，AI 局部 Edit 样式/逻辑极省 Token，易于复用 `./assets/` 公共组件 |
| **交付与分享便携性** | 极佳（单文件下载、微信/邮件发送、双击离线可读） | 依赖目录托管（Askify archive 或在线分享页可完美展示，离线需解压或导出单文件） |

**推荐结论**：两条路径并存而非二选一——**临时单次讲解默认推荐单文件自包含 HTML；系列课程与复杂微应用原生支持目录整包 + 指定入口页 `--entry`**。

## Ecosystem Benchmark（开源讲解类 Skill 调研）

1. **`nicobailon/visual-explainer`（~11.5k+ stars，社区标杆）**：专为编程 Agent 设计，把终端输出、代码架构、Git Diff 转化为单文件、排版考究的交互式 HTML 图解页（支持内联 SVG/Mermaid、零构建即开即看），非常适合作为临时一次性讲解的参考范式；
2. **`ds-vibe/html-explainer`**：强调教学结构设计 + 严苛的去“AI 味”视觉清单 + 无头浏览器截图自检闭环，输出单文件可滚动或幻灯片式交互 HTML；
3. **`Angelopvtac/explainer-pack`**：主打“图表为主、文字作注脚”的高密度技术参考页，内置 15 种内联 SVG 图表范式（DAG、决策树、泳道、甘特图等），零外网依赖；
4. **本地既有 `teach` skill（`~/.agents/skills/teach/SKILL.md`）**：定位为**多会话、有状态的长期课程工作区**（`MISSION.md` + `lessons/*.html` + `assets/*` + `reference/*.html` + `learning-records/*.md`），强调检索练习、间隔重复与复用组件库，与上述“单次快讲”型 Skill 完美互补。

## Architecture Boundary：什么该内置进 `askify`，什么不该内置？

- **应该内置进 `askify` 本体（通用交付与阅读运行时）**：
  1. **目录打包指定入口（`--entry <rel-path>`）**：例如 `askify push --file ./my-course --entry lessons/0001-raft.html`，打包整个工作区静态资源并直接渲染目标课时，保留 `../assets/*` 与 `./reference/*` 跨页跳转；
  2. **可选轻量化单文件内联（`--inline` 或导出单文件快照）**：将简单的本地相对 `<link rel="stylesheet">` / `<script src>` 自动内联为便携单文件（零 Node/Vite 构建依赖，纯 Go 轻处理即可）；
  3. **皮肤变量注入与离线兜底**：自动注入 `--askify-*` 三套护眼主题变量，兼容暗房/暖纸长阅读；
  4. **MCP 多文件推送支持**：允许 MCP `files: [{path, content}]` 一次性提交小规模分离的 HTML/CSS/JS 并打包为 archive。
- **不应该硬编码进 `askify` 二进制（保持为官方配套可选 Skill）**：
  - 具体的“教学法 / 讲解提示词 / 视觉图解模板”（如 `askify-explainer` 或与 `visual-explainer` / `teach` 的联动规则）应放在仓库 `skills/` 目录或推荐生态里作为**可选 Skill** 提供，不绑死在 Go 后端或主前端里，守住 Agent-agnostic 与单一控制面边界。

## Open Questions（待讨论拍板）

> **最新实测进展（2026-12-22）**：已按「独立讲解 Skill + 极轻 Kit 单文件编译（不照搬重型全家桶）」原则，在 `skills/askify-explainer/` 下落地首个可用 MVP（含 `SKILL.md`、`assets/explainer-kit.{css,js}`、`scripts/build_explainer.py` 与标准库单测，通过 `audit_skill.py --strict` 零告警校验），并实测编译输出 `docs/prototypes/06-v0.6-generative-ui/25-askify-architecture-explainer.html`（49.1 KB 零依赖单文件，已推送至 `ask-20261222-013` 体验）。

1. **目录入口体验**：推送带 `--entry` 的目录时，是否在 `PrototypeFrame` 顶栏额外提供一个轻量的“同包页面切换下拉（如在 `lessons/*` 和 `reference/*` 之间跳转）”？
2. **讲解产物默认归属**：由讲解类 Skill 推送的交互式 HTML 讲解页，属于“长效学习参考资料”，默认是否走 `askify artifact add`（直接进产物库学习目录，不阻塞提问）而非阻塞式 `askify push --wait`？
3. **官方配套 Skill 形态**：是直接在 `askify` 仓库下新增一个官方推荐的 `skills/askify-explainer/SKILL.md`（融合 `visual-explainer` 单文件优点 + 自动适配 Askify 三套皮肤与一键直推产物库），还是先在 `skills/askify/SKILL.md` 里以指引方式兼容用户自带的 `teach` / `visual-explainer`？
4. **参考仓纳管**：是否需要把 `nicobailon/visual-explainer`、`ds-vibe/html-explainer`、`modelcontextprotocol/ext-apps` 纳入工作区 `reference/github/...`（`@reference`）便于本地直接读源码借鉴？

## Delivery & Evidence
- **官方配套讲解 Skill（前期已交付）**：`skills/askify-explainer/`（`SKILL.md`、`assets/explainer-kit.{css,js}`、`scripts/build_explainer.py`）并通过 `askify skill` 离线内置分发。
- **目录归档非根入口 `--entry <rel-path>`**：
  - `internal/blob/blob.go` 新增 `SplitBlobRef`；`internal/core/artifact.go`、`internal/core/store.go`、`internal/server/{artifacts,artifacts_download,blobs}.go` 与 `web/src/lib/api.ts` 全链路支持 `d-<hash>/<entry>` 规范子路径，确保 `lessons/0001-raft.html` 内 `../assets/theme.css` 等相对资源原生解析，且同一课程目录多课时共享同一 SHA-256 归档零重复存储；
  - `cmd/askify/{client,main,artifact}.go` 在 `askify push` 与 `askify artifact push` 新增 `--entry` 参数并做上传前本地文件存在校验。
- **纯 Go 轻量化单文件内联 `--bundle-single`**：
  - `internal/blob/inline.go` 新增零外部依赖的 `InlineLocalHTML`，将相对本地 `<link rel="stylesheet">`、`<script src>` 与 ≤2MB 本地 `<img>` 自动内联为单文件便携 HTML（保留外网 URL，安全转义 `</script>` / `</style>`，遵守体积护栏）；
  - `askify push --bundle-single` 与 `askify artifact push --bundle-single` 一键将目录/多文件 HTML 打包为可单文件下载离线阅读的 `f-*` Blob。
- **MCP 多文件内存打包推送**：
  - `internal/blob/archive.go` 新增 `PackMemoryFilesTarGz`（路径穿越与重名校验）；
  - `internal/server/mcp.go` 为 `askify_push` 与 `askify_push_artifact` 新增可选 `files: [{path, content}]` 与 `entry` 字段及对应 JSON Schema，纯 HTTP MCP 远端场景可直接一次提交多文件微应用/讲解页。
- **Verification（隔离 worktree 全量验证）**：
  - `golangci-lint run --allow-parallel-runners --new-from-rev=HEAD ./...`：`0 issues`
  - `go test -race ./internal/blob/... ./internal/core/... ./internal/server/... ./internal/desktop/... ./cmd/askify/...`：全部 PASS（含 `TestSplitBlobRefAndPackMemoryFiles`、`TestInlineLocalHTML`、`TestMCPMultiFilePushAndArtifactEntry`、`TestCLIMultiFileEntryAndBundleSingle`）
  - `make desktop-check`：PASS
  - `pnpm --dir web exec biome check ... && pnpm --dir web typecheck && pnpm --dir web test`：30 个测试文件 / 129 项测试全部 PASS。
- 规范：严守单二进制与 Agent-agnostic 架构边界，教学提示词留在 `skills/askify-explainer/`，运行时通用交付能力沉淀进 `askify` 本体。

