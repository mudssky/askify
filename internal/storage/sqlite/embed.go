package sqlite

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var coreMigrationsEmbed embed.FS

//go:embed ws_migrations/*.sql
var workspaceMigrationsEmbed embed.FS

// CoreMigrationsFS 返回 SQLite 主库与多用户认证表的嵌入式 goose 迁移文件系统。
func CoreMigrationsFS() (fs.FS, error) {
	return fs.Sub(coreMigrationsEmbed, "migrations")
}

// WorkspaceMigrationsFS 返回 SQLite 工作区投影库的嵌入式 goose 迁移文件系统。
func WorkspaceMigrationsFS() (fs.FS, error) {
	return fs.Sub(workspaceMigrationsEmbed, "ws_migrations")
}
