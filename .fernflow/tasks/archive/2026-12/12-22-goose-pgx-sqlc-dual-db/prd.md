# 双数据库存储底座升级：goose/v3 嵌入式迁移 + pgx/v5 + sqlc 支持 SQLite 与 PostgreSQL

## 1. 背景与目标

在 `12-21-multi-user-team-mode`（v0.7 多用户团队模式）落地后，Askify 已在单二进制零依赖的 SQLite 上跑通团队多用户闭环，且业务层仅依赖受限接口契约（`core.Repository` 与 `core.AuthRepository`）。

为支撑公司团队长期多人并发、远程 SQL 排查与标准数据库灾备，本任务在不引入任何 ORM 的前提下，采用 **`pressly/goose/v3` + `jackc/pgx/v5/stdlib` + `sqlc`** 为核心主库与工作区库补齐 PostgreSQL 后端，同时保持单人单机默认 SQLite 零配置、零回归。

## 2. 技术选型与分层红线（已确认）

1. **严格无 ORM**：禁用 GORM / Ent / Bun / AutoMigrate，全部基于 `database/sql` + `sqlc`（SQL-first 编译期类型安全）+ `pressly/goose/v3`（`go:embed` 嵌入式 SQL 迁移，服务启动自动 `goose.Up()`）。
2. **双引擎独立方言目录**：
   - SQLite（`modernc.org/sqlite`，零 CGO 默认引擎）与 PostgreSQL（`jackc/pgx/v5/stdlib`，零 CGO）各自的 `migrations/`、`queries/`、`generated/`、`store` 目录分开存放；
   - 不强求两套数据库 SQL 文本一致（例如 SQLite FTS5 vs PostgreSQL `tsvector` / `ILIKE`、`TEXT` vs `TIMESTAMPTZ` / `JSONB`），但对外提供 100% 一致的业务语义与错误类型。
3. **业务层零 driver 分支**：
   - 上层 `core.Store`、`internal/server`、`internal/adapters/workspace.Registry` 与 MCP 层只依赖受限的仓储接口契约（`core.Repository`、`core.AuthRepository`、工作区仓储接口），禁止在业务代码里判断 `sqlite` / `postgres`。
4. **配置与环境变量**：
   - `ASKIFY_DB_DRIVER=sqlite|postgres`（默认 `sqlite`）；
   - `ASKIFY_DATABASE_URL=postgres://<USER>:<PASSWORD>@<HOST>:5432/askify?sslmode=disable`；
   - 保持单二进制 + 单容器形态不变，支持 `work-dev-compose` 直接连公司现有 PostgreSQL。

## 3. 范围拆解

1. **迁移层（`goose/v3` + `go:embed`）**：
   - 为 SQLite 与 PostgreSQL 分别建立版本化 SQL 迁移目录（覆盖 `items`、`user_preferences`、`standalone_artifacts`、`artifact_folders`、`notices`、`share_*`、`users`、`user_sessions`、`user_tokens`、`user_invites` 与 `ws_*` 表）；
   - 确保已有 SQLite 旧库（无 `goose_db_version` 表）平滑基线接管，零数据丢失。
2. **查询生成层（`sqlc`）**：
   - 新增 `sqlc.yaml` 分别配置 `sqlite` 与 `postgresql` 两套 codegen target；
   - 将多用户认证表与主库/工作区核心 CRUD 查询统一通过 `sqlc` 生成强类型 Go 代码。
3. **PostgreSQL 仓储实现（`pgx/v5/stdlib`）**：
   - 实现 `core.Repository`、`core.AuthRepository` 与 `workspace` 仓储的 PostgreSQL 后端；
   - 启动入口 `cmd/askify/main.go` 根据 `ASKIFY_DB_DRIVER` 装配对应实现。
4. **双引擎共享契约测试**：
   - 编写与引擎无关的 `Repository` / `AuthRepository` / `Workspace` 契约测试套件；
   - SQLite 在 `go test -race ./...` 中默认全跑；PostgreSQL 在提供 `ASKIFY_TEST_PG_DSN`（或 Docker PG）时跑同一套契约测试全绿。

## 4. 验收标准

- [x] SQLite 与 PostgreSQL 均接入 `goose/v3` 嵌入式 SQL 迁移，既有 SQLite 库升级零报错、零丢数据。
- [x] `sqlc generate` 产出两套独立方言的强类型查询代码，业务层无 driver 分支。
- [x] `ASKIFY_DB_DRIVER=postgres` + `ASKIFY_DATABASE_URL` 模式下，完整跑通单人/多用户认证、审阅队列、产物中心、通知、分享与内置工作区全链路契约测试。
- [x] 默认 SQLite 零配置模式、`golangci-lint`、`go test -race ./...` 与 Playwright E2E 全部零回归通过；同步补充 `docs/deploy-multi-user-dingtalk.md` 的 PostgreSQL Compose 配置段。
