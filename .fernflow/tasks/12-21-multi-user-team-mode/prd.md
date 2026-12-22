# 多用户团队模式（Phase 1：内置账号 + 钉钉 OAuth 2.0 + 个人 PAT + 全量按人硬隔离）

> 原远期构想文档留档于 `docs/roadmap-v3-multi-user-team.md`。经 2026-12-22 架构评审提前实施，聚焦公司团队共用单一 Askify 实例的真实上线闭环，同时严格保持单人单机默认零回归。

## 1. 核心设计原则（已确认）

1. **单人默认零回归 & SQLite 单二进制**：
   - `auth_mode: "single" | "multi-user"`（环境变量 `ASKIFY_AUTH_MODE`，默认 `single`）；
   - Phase 1 继续使用零 CGO 的 **SQLite WAL + FTS5**，保住单二进制与单容器极简运维；
   - `GET /api/health` 暴露 `auth_mode`（`none` / `token` / `multi-user`）与 `auth_providers`（如 `["password", "dingtalk"]`）。
2. **统一身份与凭据体系（内置账号 + 钉钉 OAuth 2.0 + 个人 PAT）**：
   - SQLite 持久化 `users`、`user_sessions`（Web `HttpOnly` Cookie，库内仅存 SHA-256 哈希）、`user_tokens`（个人 PAT `askify_pat_...`，同样只存哈希）；
   - 钉钉 OAuth 2.0（纯 Go 标准库）：`GET /api/auth/dingtalk/start` → `GET /api/auth/dingtalk/callback`，首次钉钉登录默认自动建 `member` 普通成员账号（首个管理员通过启动环境变量 / 首次初始化创建，或由 `ASKIFY_DINGTALK_ADMIN_UNIONS` 指定）；
   - CLI / MCP / 桌面端无缝复用现有 `token` 凭据位填入个人 `askify_pat_...`，桌面端同时支持「系统浏览器钉钉登录 → 回调本机回环 `/_desktop/auth/callback` 签发设备 PAT」。
3. **「各用各的」按人硬隔离 + 匿名外部分享 100% 保留**：
   - 按 `owner_user_id` 严格隔离：`items`（待审与历史）、`notices`（通知中心）、`standalone_artifacts` 与 `artifact_folders`（产物与虚拟目录）、`share_links`（我的分享中心）、`builtin workspaces`（内置项目/任务/路线图）、`user_preferences`（个人偏好）、**SSE 实时事件流**与**桌面端在线设备互斥弹窗**；
   - 公开分享域 `/s/{code}` 与 `/api/share/{code}/*` 维持物理隔离，未登录访客依然可直接浏览只读分享、参与投票或受邀拍板；
   - 历史单人数据（`owner_user_id` 为空或 `default`）在首个管理员就绪时自动迁移认领，不丢失既有数据。
4. **管理员（`admin`）与成员（`member`）权限边界**：
   - `admin` 可见所有成员列表（账号、钉钉绑定状态、角色、状态、最近登录、活跃 PAT 数），可执行建号、重置密码、升降角色、启用/禁用（**禁用立即全链路踢除 Session、拦截 PAT 并断开 SSE**，且禁止禁用/降权最后一个管理员），并拥有系统级全局集成配置写权限（本地挂载、外部任务源、Webhook 通知中枢）；
   - `admin` 工作台日常数据默认依然仅看自己的条目，不混看同事私有待审；
   - `member` 独享个人工作台全套功能与自主签发/撤销个人 PAT。

## 2. 分期范围

- **Phase 1（本次落地，可直接上公司 `AI admin` 的 `work-dev-compose`）**：
  - 后端：`AuthConfig` / `DingTalkAuthConfig`、`users` / `user_sessions` / `user_tokens` 表、密码哈希、钉钉 OAuth 2.0、统一 `RequestIdentity` 鉴权中间件、全量数据/SSE/桌面设备 `user_id` 隔离、历史数据认领、`/api/auth/*` 与 `/api/admin/users/*`、`/api/me/tokens/*` 接口；
  - 前端：登录页（钉钉一键登录 + 账号密码 + 首次初始化管理员）、顶栏用户信息与登出、设置页「账号与个人令牌（PAT）」与管理员专属「成员管理」区块、权限门控；
  - 桌面端：`GET /api/health` 探测 `auth_mode` / `auth_providers`，支持个人 PAT 与浏览器 OAuth 回调签发；
  - 部署文档：输出 `work-dev-compose` 可直接复用的 Docker Compose + 钉钉开放平台配置模板。
- **Phase 2（后续迭代）**：
  - `askify ask/push --reviewer <username>` 定向指派同事拍板、WebUI 审阅卡片转交、分享链接「仅指定登录成员可见」、内置项目「团队共享」开关、OIDC / 企微 / 飞书扩展。

## 3. Phase 1 验收标准

- [x] **单人模式零回归**：`auth_mode` 默认 `single`，既有 `go test -race ./...`、`web` 单测与 Playwright E2E 全部通过。
- [x] **认证与安全闭环**：`multi-user` 模式下支持首次初始化管理员、Argon2id 密码登录、管理员邀请链接注册、批量 JSON/CSV 名单导入、钉钉 OAuth 2.0 回调（默认关闭，配置即生效；含 mock 单元测试与桌面回环回调校验）、个人 PAT 签发/吊销；禁用成员后其 Session、PAT、桌面设备与 SSE 立即失效。
- [x] **按人硬隔离 & 匿名分享保留**：成员 A 与 B 的 `items` / `notices` / `artifacts` / `artifact_folders` / `share_links` / `builtin workspaces` / `preferences` / `SSE` / `desktopDevices` / `MCP` 严格隔离；未登录访客访问 `/s/{code}` 投票与只读分享 100% 正常；历史单人数据自动归属首个管理员。
- [x] **前端与管理员控制台**：登录页、首次初始化管理员页、邀请注册页、设置页个人 PAT 管理与管理员成员/邀请/批量导入控制台完备，中英双语零硬编码中文，Biome / TypeScript / Vitest / Playwright E2E 全绿。
- [x] **部署就绪**：补齐 `docs/deploy-multi-user-dingtalk.md` 配置模板与钉钉开放平台接入指南，可直接复制到 `AI admin` 的 `work-dev-compose` 启动。

## 4. 实际交付与验证记录

- **核心身份与数据层（`internal/core/`、`internal/adapters/workspace/`）**：
  - `internal/core/{auth_config.go,auth.go,sqlite_auth.go,auth_test.go}`：落地 `AuthConfig` / `DingTalkAuthConfig`（钉钉默认关闭）、`AuthRepository` 接口契约（为后续独立 `goose/v3 + pgx/v5 + sqlc` PostgreSQL 双引擎任务做好零耦合边界）、Argon2id（OWASP PHC 格式，零 CGO）密码哈希、SQLite `users / user_sessions / user_tokens / user_invites` 表、一次性邀请码与幂等批量导入。
  - `internal/core/{store_isolation.go,bus.go,...}` & `internal/adapters/workspace/{types.go,store.go,builtin.go}`：全量实体补齐 `owner_user_id` 隔离与 `ClaimLegacyData` / `ClaimLegacyBuiltinWorkspaces` 历史数据认领；`EventBus` 支持按人定向推送与 `DisconnectUser` 即时踢线。
- **服务端、MCP 与桌面回环网关（`internal/server/`、`internal/desktop/gateway.go`、`cmd/askify/main.go`）**：
  - `internal/server/{auth_identity.go,auth_api.go,auth_dingtalk.go,auth_multiuser_test.go}`：双模式鉴权中间件、公开分享域 `/s/{code}` 保持匿名可用、`/api/auth/*` / `/api/me/*` / `/api/admin/*` 接口、标准库钉钉 OAuth 2.0（含严格回环校验的桌面回调）；
  - 全链路 `items` / `notices` / `artifacts` / `artifact-folders` / `shares` / `builtin workspaces` / `desktop_devices` / `preferences` / `mcp` 按人隔离与管理员权限门控；`internal/desktop/gateway.go` 新增 `GET /_desktop/auth/callback`。
- **前端与部署指南（`web/`、`docs/deploy-multi-user-dingtalk.md`）**：
  - `web/src/components/{AuthGatePage.tsx,settings/AccountAndTokensSection.tsx,settings/TeamAdminSection.tsx}`：登录/初始化/邀请注册三态门页、个人资料与 PAT 管理（附一键复制 `askify profile add` 命令）、管理员成员/角色/禁用/强制下线/邀请链接/批量导入与钉钉回调地址核对；
  - `web/e2e/multi-user-auth.spec.ts`：真实浏览器端到端验收；
  - `docs/deploy-multi-user-dingtalk.md`：提供可直接复制到 `work-dev-compose` 的配置模板。
- **验证结果**：
  - `golangci-lint run --new-from-rev=origin/main ./...`：`0 issues.`
  - `go test -race ./...`：全部 10 个 Go 包通过；Windows 桌面端交叉 `go vet` 通过
  - 前端 Biome `0 error`、`tsc --noEmit` `0 error`、Vitest `30/30` 文件 `129/129` 用例通过（含零硬编码中文与中英双语一致校验）
  - Playwright E2E `7/7` 全部通过（含新增 `e2e/multi-user-auth.spec.ts`）
