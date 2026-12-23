package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
)

// UpSQLite 使用并发安全的 goose/v3 Provider 对 SQLite 数据库执行嵌入式 SQL 迁移。
func UpSQLite(ctx context.Context, db *sql.DB, migrationsFS fs.FS) error {
	return up(ctx, goose.DialectSQLite3, db, migrationsFS)
}

// UpPostgres 使用并发安全的 goose/v3 Provider 对 PostgreSQL 数据库执行嵌入式 SQL 迁移。
func UpPostgres(ctx context.Context, db *sql.DB, migrationsFS fs.FS) error {
	return up(ctx, goose.DialectPostgres, db, migrationsFS)
}

// CurrentVersion 返回当前数据库在 goose_db_version 中记录的最新迁移版本号。
func CurrentVersion(ctx context.Context, dialect goose.Dialect, db *sql.DB, migrationsFS fs.FS) (int64, error) {
	p, err := goose.NewProvider(dialect, db, migrationsFS, goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return 0, fmt.Errorf("create goose provider (%s): %w", dialect, err)
	}
	return p.GetDBVersion(ctx)
}

func up(ctx context.Context, dialect goose.Dialect, db *sql.DB, migrationsFS fs.FS) error {
	p, err := goose.NewProvider(dialect, db, migrationsFS, goose.WithLogger(goose.NopLogger()))
	if err != nil {
		return fmt.Errorf("create goose provider (%s): %w", dialect, err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("apply goose migrations (%s): %w", dialect, err)
	}
	return nil
}
