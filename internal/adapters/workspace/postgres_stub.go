//go:build nopostgres

package workspace

import (
	"database/sql"
	"errors"
)

// PostgresStore 在 -tags nopostgres（例如桌面端构建）下提供编译期占位实现，
// 避免将 jackc/pgx/v5 与 PG 工作区查询代码静态链接进仅需 SQLite 的桌面端二进制。
type PostgresStore struct {
	Repository
}

var errPostgresDisabled = errors.New("postgres workspace backend is disabled in this build (-tags nopostgres)")

// NewPostgresStore 在禁用 PostgreSQL 驱动的构建中返回明确错误提示。
func NewPostgresStore(_ string) (*PostgresStore, error) {
	return nil, errPostgresDisabled
}

// NewPostgresStoreWithDB 在禁用 PostgreSQL 驱动的构建中返回明确错误提示。
func NewPostgresStoreWithDB(_ *sql.DB, _ string) (*PostgresStore, error) {
	return nil, errPostgresDisabled
}
