package postgres

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrationsEmbed embed.FS

// MigrationsFS 返回 PostgreSQL 统一库（主库 + 多用户认证 + 工作区投影）的嵌入式 goose 迁移文件系统。
func MigrationsFS() (fs.FS, error) {
	return fs.Sub(migrationsEmbed, "migrations")
}
