# SQLite 到 PostgreSQL 数据迁移工具与 ser8 切库

## 1. 背景与目标

- Askify 支持开箱即用的双 SQLite（`askify.db` + `workspaces.db`）以及适合团队多用户/自托管部署的统一 PostgreSQL 数据库。
- 此前缺少一键迁移工具将已有 SQLite 实例平滑迁入 PostgreSQL。本任务补充内置迁移能力 `askify db migrate-to-postgres`，并将 `ser8` 生产实例从 SQLite 切到 `shared-paradedb` PostgreSQL，同时配置 `ser8` 遥测保留周期为 `0`（不清理）。

## 2. 核心设计

### 2.1 `internal/storage/pgmigrate`
- **显式白名单 (`importCatalog`) + Fail-Closed**：
  - 显式枚举全部 16 张核心主库表（`askify.db`）与 8 张工作区投影表（`workspaces.db`），以及显式忽略的 SQLite 内部/FTS/迁移系统表（`sqlite_sequence`、`goose_db_version`、`items_fts*`）。
  - 扫描源库 `sqlite_master`，若出现未知用户表立即 fail-closed 报错拒绝迁移，防止未来新增表静默漏迁。
- **跨方言类型精确转换**：
  - `items.search_tsv` 为 PostgreSQL `GENERATED ALWAYS AS (...) STORED` 列，导入时不写入，由 PG 自动生成。
  - SQLite `INTEGER (0/1)` ↔ PG `BOOLEAN`。
  - SQLite `TEXT` 时间戳 ↔ PG `TIMESTAMPTZ`（可空时间列空串转 `NULL`，非空时间列按 RFC3339Nano/RFC3339/SQLite 日期格式解析）。
  - SQLite `TEXT` JSON ↔ PG `JSONB`（空白规范化为默认 `{}` 或 `[]` 并验证 JSON 合法性）。
  - `users.dingtalk_union_id` 空串规范化为 `NULL` 以满足部分唯一索引约束。
- **安全模式与原子性**：
  - 自动在目标 PostgreSQL 上运行 `goose` 嵌入式迁移，确保表结构最新。
  - 支持 `--dry-run`（仅校验白名单与统计源/目标行数，零写入）与 `--mode empty|upsert|replace`（默认 `empty`，目标非空直接拒绝，防误覆盖）。
  - 全量迁移包在单个 PostgreSQL 事务内，提交前逐表核对导入行数，失败自动回滚。
- **零 CGO & `nopostgres` 兼容**：
  - 导入 `pgx/v5/stdlib` 的执行体使用 `//go:build !nopostgres`，提供 `//go:build nopostgres` 友好报错桩，确保桌面端瘦身构建零回归。

### 2.2 CLI 入口
- 新增 `askify db migrate-to-postgres`：
  - 参数：`--data-dir`、`--core-db`、`--workspaces-db`、`--target`（默认读 `ASKIFY_DATABASE_URL` 或配置文件 `database.url`）、`--mode`（`empty|upsert|replace`）、`--dry-run`、`--json`。

### 2.3 验证与 ser8 切库（已完成）
- **真实 PostgreSQL 集成测试**：`internal/storage/pgmigrate/migrator_postgres_test.go` 针对真实 PostgreSQL 覆盖 `importCatalog` 全部 24 张表（每表非空），校验 `--dry-run`、`empty`（含非空拒绝）、`upsert`、`replace` 逐表行数一致，并通过 `core.NewPostgresRepository` 与 `workspace.NewPostgresStore` 读回校验（含 `items` 生成列 `search_tsv` 全文检索）。
- **单测与多标签门禁**：`go test -race ./...`、`go test -tags nopostgres ./internal/storage/pgmigrate ./cmd/askify`、Windows `nopostgres` 桌面端编译、`golangci-lint`（默认与 `nopostgres` 双标签 0 issues）全部通过。
- **`ser8` 切库验收**：停机冷备 `/mnt/data/docker_data/askify/sqlite-backup-*` 后通过 `askify db migrate-to-postgres --mode empty` 原子迁移 28,732 行（3.8s，24 表行数 100% 吻合）至 `shared-paradedb` 专属 `askify` 库与角色；切换容器上线后 `/api/health` 显示 `db_driver: "postgres"`、`workspace_count: 22`、`items: 40`，`search_tsv` 全文检索正常，并将 `ser8` 遥测清理周期设为 `0`（永不清理）且审计留痕已落库。
