package core

import (
	"net/url"
	"strings"
)

const (
	// DBDriverSQLite 表示默认单机零配置嵌入式 SQLite 存储引擎。
	DBDriverSQLite = "sqlite"
	// DBDriverPostgres 表示团队共享部署使用的 PostgreSQL 存储引擎。
	DBDriverPostgres = "postgres"
)

// DatabaseConfig 定义主库与工作区库的数据库连接策略。
// 默认零配置使用本地 SQLite；配置 ASKIFY_DB_DRIVER=postgres 与 ASKIFY_DATABASE_URL 后切换到 PostgreSQL。
type DatabaseConfig struct {
	Driver string `json:"driver,omitempty"`
	URL    string `json:"url,omitempty"`
}

// EffectiveDriver 返回规范化后的数据库驱动标识（"sqlite" 或 "postgres"）。
// 当 Driver 留空但 URL 以 postgres:// 或 postgresql:// 开头时自动识别为 postgres。
func (d DatabaseConfig) EffectiveDriver() string {
	raw := strings.ToLower(strings.TrimSpace(d.Driver))
	switch raw {
	case "postgres", "postgresql", "pg", "pgx":
		return DBDriverPostgres
	case "sqlite", "sqlite3":
		return DBDriverSQLite
	}
	u := strings.ToLower(strings.TrimSpace(d.URL))
	if strings.HasPrefix(u, "postgres://") || strings.HasPrefix(u, "postgresql://") {
		return DBDriverPostgres
	}
	return DBDriverSQLite
}

// IsPostgres 判断当前配置是否启用 PostgreSQL 后端。
func (d DatabaseConfig) IsPostgres() bool {
	return d.EffectiveDriver() == DBDriverPostgres
}

// MaskDatabaseURL 对数据库连接串中的密码做安全脱敏，便于启动日志与状态接口展示。
func MaskDatabaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" {
		return "<configured-dsn>"
	}
	return parsed.Redacted()
}

func mergeDatabaseConfig(dst *DatabaseConfig, src DatabaseConfig) {
	if s := strings.TrimSpace(src.Driver); s != "" {
		dst.Driver = s
	}
	if s := strings.TrimSpace(src.URL); s != "" {
		dst.URL = s
	}
}

func applyDatabaseEnvOverrides(dst *DatabaseConfig, getenv func(string) string) {
	if v := strings.TrimSpace(getenv(EnvKey("DB_DRIVER"))); v != "" {
		dst.Driver = v
	}
	if v := strings.TrimSpace(getenv(EnvKey("DATABASE_URL"))); v != "" {
		dst.URL = v
	}
}
