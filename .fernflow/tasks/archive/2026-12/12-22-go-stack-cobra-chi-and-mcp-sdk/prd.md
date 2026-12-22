# Go 底座升级：Cobra CLI、chi/v5 安全分域路由与官方 MCP SDK

## 1. 背景与目标

对照 `/project-standards`（`references/go-libraries.md`），当前 `askify` Go 代码已成长至 ~3.1 万行（`cmd/askify/` 9,000+ 行、`internal/server/` 10,000+ 行）。在不引入重型 ORM/专有 Context 框架、保持零 CGO 与标准 `net/http` 风格的前提下，精准引入三项高收益标准库/官方依赖，显著提升长期可维护性与开源协作体验：

## 2. 核心改造清单

1. **CLI 迁至 `github.com/spf13/cobra`（高收益）**：
   - 将 `cmd/askify/` 20+ 个子命令与嵌套子命令收敛到 Cobra 命令树；
   - `--server` / `--token` / `--config` 等通用开关收拢至根命令 `PersistentFlags`，彻底删除分散在各处的 `reorderFlagArgs` 手工重排与重复 flag 声明；
   - 自动提供一致的 `--help` 文档与 `askify completion bash|zsh|fish|powershell` 补全脚本，并为远期 `12-22-agent-cli-telemetry-and-audit-log`（遵循 `project-standards/cli-telemetry.md` 的 Cobra 统一埋点）铺路；
   - 保持现有命令名、参数与 `askify share <文件>` 旧别名 100% 向后兼容。
2. **HTTP 路由迁至 `github.com/go-chi/chi/v5`（零 handler 重写）**：
   - 利用 `r.Group` / `r.Route` 将「公开分享域 `/s/` + `/api/share/`」「Webhook 独立令牌域 `/api/webhooks/`」「主工作台 Token 域 `/api/*` + `/mcp`」在路由树层面物理分块挂中间件，取代 `authMiddleware` 中的手工前缀白名单；
   - 保持所有 handler 使用标准库 `(w http.ResponseWriter, r *http.Request)` 签名，现有 `httptest` 单测零重写；
   - 顺手用 `golang.org/x/time/rate` 替换手写限流桶，并为 `askify share create --qr` 评估接入 `github.com/mdp/qrterminal/v3` 终端扫码。
3. **MCP 协议层迁至官方 `github.com/modelcontextprotocol/go-sdk` 并落地工具分组开关**：
   - 替换 `internal/server/mcp.go`（1,068 行）中的手写 JSON-RPC 分发与 `map[string]any` schema；
   - 获得强类型工具入参校验与更干净的动态工具列表能力，并同步落地 **MCP 工具分组开关**（按 `core` / `artifacts` / `tasks` 分组默认全开、设置页可视化复选持久化 + `/mcp?groups=core,artifacts` 查询参数按客户端覆盖，从 `12-22-onboarding-mcp-profiles-and-local-files` 移入以免重复实现）。

## 3. 明确不做

- **不引入 Gin / Echo / Fiber / Beego**（保持标准 `net/http` 契约）；
- **不引入 GORM，暂不强行全量 `sqlc`**（保持 SQLite 灵活的索引列 + JSON payload 模型；文件按领域拆解留在 v0.4 发版前 Simplify 任务）。

## 4. 验收标准

- [x] `cmd/askify/` 完成 Cobra 迁移，所有既有 CLI 命令与单测 100% 通过且提供分组帮助与 shell 补全（`bash`/`zsh`/`fish`/`powershell`）；
- [x] `internal/server/` 通过 `chi/v5` 分组清晰隔离公开分享域、Webhook 域与主 Token 域，并改用 `golang.org/x/time/rate` 令牌桶限流，安全隔离单测全绿；
- [x] `/mcp` 迁至 `github.com/modelcontextprotocol/go-sdk` 并落地 `core` / `artifacts` / `tasks` 工具分组持久化开关与 `?groups=...` 客户端覆盖，MCP 单测、`go test -race ./...` 与 `golangci-lint` 全绿。

## 5. 实际交付与验证记录

- **分批原子提交（共 4 个主题提交）**：
  - `1da17dd`：`internal/server/` 迁至 `github.com/go-chi/chi/v5`（v5.5.0）物理安全分域子路由（健康探活与公开资产 / 公开分享域 / Webhook 独立令牌域 / `requireTokenMiddleware` 主 Token 域），取消全局前缀白名单，加固 `stripTokenQuery` 防 `//host` 重定向，并用 `golang.org/x/time/rate` 替换手写分享限流桶；
  - `a5025e3`：`internal/server/mcp.go` 迁至官方 `github.com/modelcontextprotocol/go-sdk`（v1.9.1）无状态 JSON Streamable HTTP 处理器，新增 `core.MCPToolGroupsConfig` 持久化配置与 `/mcp?groups=core,artifacts` 按客户端动态覆盖，补齐 `internal/server/mcp_test.go` 与 `cmd/askify/client.go` 标准 `Accept` 头；
  - `08763cc`：`cmd/askify/root.go` 迁至 `github.com/spf13/cobra`（v1.10.2），建立完整顶层与嵌套子命令树、统一根 `PersistentFlags`（`--server`/`--token`/`--config`）、分组 `--help` 与 `askify completion`，补齐 `cmd/askify/root_test.go`；
  - `b4591b2`：前端设置页 `OnboardingSection.tsx` / `SettingsView.tsx` 补齐 MCP 工具分组可视化复选持久化开关与中英双语词条，并同步修正 Web 与桌面端 MCP 探活请求的 `Accept: application/json, text/event-stream` 头。
- **验证证据**：
  - `golangci-lint run --new-from-rev=origin/main ./...`：0 issues；
  - `go test -race ./...`：全仓 9 包通过（含 `TestMCPToolGroupsFilteringAndQueryOverride`、`TestCobraRootHelpVersionAndCompletion`）；
  - Windows 桌面端交叉检查：`GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./... && go build -tags production` 通过；
  - 前端：`biome check` 0 errors、`pnpm typecheck` 0 errors、`vitest run` 25 files / 112 tests 全绿、`pnpm build` 0 大包告警。
- **规范**：无需更新 — 项目尚未初始化 `.fernflow/spec` 目录；`chi/v5` 物理安全分域、`go-sdk` Streamable HTTP 标准 `Accept` 头约束和 Cobra 命令树已在代码注释中沉淀，后续初始化规范目录时可直接纳入。

