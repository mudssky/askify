# 项目正式更名为 askify（agent-bench → askify 全量统一切换）

## Goal

待并行开发中的内置原生任务与路线图系统（`12-21-builtin-task-and-roadmap-system`）完成后，将项目从 `agent-bench` 一次性、无历史包袱地更名为 **`askify`**，统一仓库名、Go module、CLI 命令、环境变量、构建/容器配置、文档与外部自托管部署，彻底消除 `bench` 带来的 Benchmark 跑分语义误导。

## Final Decisions（2026-12-21 已拍板）

1. **最终名称**：**`askify`**
   - 定位锚定核心差异化：**「展示产物/原型，提醒并请人拍板」**（融合 `ask` + `notify`，品牌名 = 仓库名 = CLI 命令名，不为了附属任务管理稀释辨识度）。
   - Go Module：`github.com/mudssky/askify` 与 `github.com/mudssky/askify/desktop`
   - CLI 入口与命令：`cmd/askify/` → 二进制 `askify`（如 `askify ask` / `askify push` / `askify notify` / `askify serve`）
   - 环境变量前缀：`ASKIFY_*`（如 `ASKIFY_TOKEN`、`ASKIFY_LISTEN`、`ASKIFY_DATA_DIR`、`ASKIFY_CONFIG_DIR`、`ASKIFY_STORAGE_DRIVER` 等）
2. **全量编码与标识契约（统一去 `ab` / `agent-bench`）**：
   - **审阅条目 Item ID**：`ab-YYYYMMDD-NNN` → **`ask-YYYYMMDD-NNN`**（与现有 `nt-` 通知、`art-` 产物保持业务语义统一；历史库中已有的 `ab-...` 记录原样可读不迁库）
   - **MCP 工具名**：`agent_bench_*`（13 个工具） → **`askify_*`**（如 `askify_ask`、`askify_push`、`askify_task_create`）
   - **Auth Cookie 名**：`abench_token` → **`askify_token`**
   - **回执摘要文本前缀**：`[agent-bench 回执]` → **`[askify 回执]`**
   - **浏览器 `localStorage` 键名**：`agent-bench:*` / `ab.workspace.*` → **`askify:*`**
   - **前端 CSS 主题变量与类名**：`--ab-*` / `.ab-*` → **`--askify-*` / `.askify-*`**（方便外部宿主嵌入时记忆与安全覆写主题变量，避免 `--ab-*` 难记或 `--ask-*` 撞名）
3. **收口真源常量，避免散落硬编码**：
   - Go 侧在 `internal/core/` 集中导出应用与契约常量（如 `AppName`、`EnvPrefix`、`ItemIDPrefix`、`AuthCookieName`、`MCPToolPrefix`），供 `cmd/askify` 与 `internal/server` 统一拼接复用，消灭跨包字面量漂移。
   - 前端 TS 侧在 `web/src/lib/brand.ts` 集中导出 `APP_NAME`、`STORAGE_PREFIX` 及 `storageKey(name)` 辅助函数，统一生成各模块 `localStorage` 键与回执摘要前缀（`[${APP_NAME} 回执]`）。
   - 静态 CSS 文件中直接使用定稿后的 `--askify-*` / `.askify-*`。
4. **不保留旧兼容层**：直接彻底清理 `abench` / `ABENCH_*`，不引入双读环境变量回退或旧命令软链，确保开源代码库干干净净。
5. **执行窗口（前置依赖）**：等待 `12-21-builtin-task-and-roadmap-system` 开发验收并提交后再开窗统一执行，避免多分支/多会话大面积合并冲突。
6. **数据安全边界**：自托管容器数据卷原地复用既有 SQLite 数据目录，不搬迁数据库文件。

## Scope & Execution Plan

### Step 1：仓库内 Go、ID 编码与 CLI/MCP 契约切换
- 更新 `go.mod`、`desktop/go.mod` 模块路径及全部内部 Go `import`。
- 将 `cmd/abench/` 重命名为 `cmd/askify/`，更新 CLI 帮助文本、Usage 示例、子命令描述与内置提示文案。
- 更新新生成 Item ID 前缀为 `ask-YYYYMMDD-NNN`（`internal/core/store.go`），同时确保历史数据库中的 `ab-...` 条目正常读取。
- 将 MCP Server 标识及全部 `agent_bench_*` 工具名切换为 `askify_*`（`internal/server/mcp.go` 及对应测试）。
- 将 Auth Cookie 名 `abench_token` 切换为 `askify_token`（`internal/server/auth.go`）。
- 全量替换 `ABENCH_*` 环境变量定义与默认配置/数据目录名（同步更新相关 Go 单元测试）。
- 更新 `Makefile`、`Dockerfile`、`.github/` CI workflow 与桌面端构建脚本（`desktop/` 下窗口标题、托盘提示、打包名称、自更新产物命名约定）。

### Step 2：前端对外文案、存储键与 CSS 主题变量切换
- 更新 `web/package.json` 名称、`web/index.html` / `web/popup.html` 页面标题、顶栏品牌名、回执摘要前缀（`[askify 回执]`）、设置页与快捷键/命令示例中的 `abench` 文案。
- 将 `web/src/lib/` 中的 `localStorage` 键名统一迁移为 `askify:*`。
- 将前端样式中的 CSS 主题变量 `--ab-*` 与类名 `.ab-*` 统一替换为 `--askify-*` 与 `.askify-*`（含 `tokens.css`、`index.css`、`popup.css`、`appearance.ts` 及各组件引用）。

### Step 3：仓库文档同步
- 更新 `README.md`、`DESIGN.md`（同步主题变量名为 `--askify-*`）、`AGENTS.md` 及 `docs/` 下的现行文档与示例命令。
- 历史已归档任务文档保持原貌，不改写历史记录。

### Step 4：仓外个人工作区与自托管环境联动（仓库外单独执行）
- 更新多仓工作区目录名与仓库注册清单、私有跨平台桌面发布脚本及闭源宣传文档。
- 更新自托管 Compose 部署栈、镜像名、域名路由与环境变量（复用原数据卷），重新构建并验证 `/api/health`。
- 更新本机与各工作机已安装的 CLI 二进制（移除旧 `abench`，安装 `askify`）及全局 Agent Skill。

## Out of Scope

- 不修改已归档的 `.fernflow/tasks/archive/` 历史文档，不改写既有 Git 历史。
- 不批量改写 SQLite 历史表中已存在的 `ab-...` 旧条目 ID（仅新条目使用 `ask-...`）。
- 不引入 `ABENCH_*` 兼容回退逻辑。

## Verification

- **残留核查**：全仓检索确认公开代码、Go module、CLI 帮助文本、MCP 工具名、CSS 主题变量、构建与容器脚本、现行文档中不再残留 `agent-bench` / `abench` / `ABENCH_*` / `--ab-`（历史归档与允许项除外）。
- **Go 验证**：`go test -race ./...` 与 `CGO_ENABLED=0 go build ./cmd/askify` 通过。
- **前端验证**：`cd web && pnpm test && pnpm typecheck && pnpm build` 通过。
- **容器与端到端冒烟**：Docker 多阶段构建通过，容器健康检查 `healthy`，核心 CLI（`askify ask` / `askify push` / `askify notify`）与 `/mcp` 连通性验活通过。

## Delivery & Evidence（2026-12-21）

- **本地目录与多仓登记**：工作区目录已由 `agents/agent-bench` 重命名为 `agents/askify`，根仓 `agent-repos.yaml` 已同步更新。
- **第 1 批提交（`d95922d`）**：新增 `internal/core/brand.go` 收口 Go 侧品牌/契约常量，迁移 `cmd/abench` → `cmd/askify`，全量更新 Go module（`github.com/mudssky/askify`）、`ASKIFY_*` 环境变量、`ask-YYYYMMDD-NNN` Item ID、`askify_*` MCP 工具、`askify_token` / `X-Askify-Token` / `X-Askify-Cache`、桌面壳配置及 `Makefile` / `Dockerfile` / `.golangci.yml`。
- **第 2 批提交（`ed35566`）**：新增 `web/src/lib/brand.ts` 收口前端品牌与 `storageKey` 常量，全量替换 `askify:*` 存储键、`--askify-*` / `.askify-*` CSS 主题变量与类名、页面标题与现行文档（`README.md`、`DESIGN.md`、`AGENTS.md`、`docs/*.md`）。
- **实测证据**：
  - `go test -race ./...` 全部 9 个测试包通过；
  - `CGO_ENABLED=0 go build ./cmd/askify` 与 Windows 桌面端交叉编译通过；
  - `cd web && pnpm test`（15 文件 / 72 条用例）、`pnpm typecheck`、`pnpm build` 全部通过；
  - 全仓公开代码与现行文档残留检索 `abench|agent[-_ ]?bench|--ab-` 为 0。
- **仓外自托管联动（待用户确认窗口或单独切换）**：Gitea 远端仓库名、自托管 Compose 栈与多机本机 CLI/Skill 切换属于仓库外个人环境操作，待本批任务收尾后统一核对执行。
- **规范**：无需更新 — 本次仅完成既有品牌与契约更名及常量收口，未新增跨任务通用架构规范，`AGENTS.md` 与 `DESIGN.md` 已同步反映最新命名。
