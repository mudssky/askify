//go:build nopostgres

package pgmigrate

import "context"

// Run 在 -tags nopostgres 构建下返回清晰错误提示，避免把 pgx/v5 编入桌面端。
func Run(_ context.Context, _ Options) (*Report, error) {
	return nil, ErrNoPostgresSupport
}
