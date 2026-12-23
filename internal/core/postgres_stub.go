//go:build nopostgres

package core

import (
	"database/sql"
	"fmt"
)

// PostgresRepository 在 -tags nopostgres（例如桌面端构建）下提供编译期占位实现，
// 避免将 jackc/pgx/v5、golang.org/x/text 与 PG SQL 查询代码静态链接进仅需 SQLite 的桌面端二进制。
type PostgresRepository struct {
	Repository
}

// NewPostgresRepository 在禁用 PostgreSQL 驱动的构建中返回明确错误提示。
func NewPostgresRepository(_ string) (*PostgresRepository, error) {
	return nil, fmt.Errorf("%w: postgres backend is disabled in this build (-tags nopostgres)", ErrInvalidInput)
}

// DB 返回 nil（占位实现）。
func (r *PostgresRepository) DB() *sql.DB { return nil }

// AuthRepository 返回 nil（占位实现）。
func (r *PostgresRepository) AuthRepository() AuthRepository { return nil }
