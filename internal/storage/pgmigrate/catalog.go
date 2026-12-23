package pgmigrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

// SourceDB 标识数据表来自哪一个 SQLite 源库。
type SourceDB string

const (
	SourceCore       SourceDB = "core"
	SourceWorkspaces SourceDB = "workspaces"
)

// Mode 控制目标 PostgreSQL 非空时的导入策略。
type Mode string

const (
	// ModeEmpty 默认安全模式：目标库任一目标表非空即拒绝导入，避免误覆盖线上数据。
	ModeEmpty Mode = "empty"
	// ModeUpsert 幂等合并模式：按主键执行 ON CONFLICT DO UPDATE。
	ModeUpsert Mode = "upsert"
	// ModeReplace 全量覆盖模式：在事务内先 TRUNCATE 目标表再写入源库全量数据。
	ModeReplace Mode = "replace"
)

// ColumnKind 描述源 SQLite 列到目标 PostgreSQL 列的转换类型。
type ColumnKind string

const (
	ColText              ColumnKind = "text"
	ColNullableText      ColumnKind = "nullable_text"
	ColInt               ColumnKind = "int"
	ColFloat             ColumnKind = "float"
	ColBool              ColumnKind = "bool"
	ColTimestamp         ColumnKind = "timestamptz"
	ColNullableTimestamp ColumnKind = "nullable_timestamptz"
	ColJSONObject        ColumnKind = "jsonb_object"
	ColJSONArray         ColumnKind = "jsonb_array"
)

const (
	colKind         = "kind"
	colTitle        = "title"
	colPayload      = "payload"
	colCreatedAt    = "created_at"
	colUpdatedAt    = "updated_at"
	colUserID       = "user_id"
	colDeviceFPHash = "device_fp_hash"
	colRelPath      = "rel_path"
	colWorkspaceID  = "workspace_id"
	colContentHash  = "content_hash"
	colMtimeNS      = "mtime_ns"
)

// ColumnSpec 定义单列映射规则。
type ColumnSpec struct {
	Name string
	Kind ColumnKind
}

// TableSpec 定义一张可迁移表的白名单元数据。
type TableSpec struct {
	Name        string
	Source      SourceDB
	PrimaryKeys []string
	Columns     []ColumnSpec
}

// Options 配置一次 SQLite -> PostgreSQL 迁移任务。
type Options struct {
	DataDir      string
	CoreDBPath   string
	WorkspacesDB string
	TargetDSN    string
	Mode         Mode
	DryRun       bool
	// WorkspacesDBExplicit 标记 --workspaces-db 是否由用户显式传入（显式传入但缺失时报错）。
	WorkspacesDBExplicit bool
}

// TableReport 记录单表迁移前后统计。
type TableReport struct {
	Table         string   `json:"table"`
	Source        SourceDB `json:"source"`
	SourceMissing bool     `json:"source_missing,omitempty"`
	SourceRows    int64    `json:"source_rows"`
	TargetBefore  int64    `json:"target_before"`
	MigratedRows  int64    `json:"migrated_rows"`
	TargetAfter   int64    `json:"target_after"`
}

// Report 返回整次迁移的结构化结果，便于 CLI 文本或 --json 输出。
type Report struct {
	DryRun        bool          `json:"dry_run"`
	Mode          Mode          `json:"mode"`
	CoreDB        string        `json:"core_db"`
	WorkspacesDB  string        `json:"workspaces_db,omitempty"`
	Target        string        `json:"target"`
	TotalSource   int64         `json:"total_source_rows"`
	TotalMigrated int64         `json:"total_migrated_rows"`
	DurationMs    int64         `json:"duration_ms"`
	Tables        []TableReport `json:"tables"`
}

// ErrNoPostgresSupport 在使用 -tags nopostgres 编译的二进制中调用 PG 迁移时返回。
var ErrNoPostgresSupport = errors.New("this binary was built with -tags nopostgres and does not include the PostgreSQL driver")

// ignoredCoreTables 显式列出 askify.db 中无需迁移的 SQLite 内部、迁移元数据与 FTS5 影子表。
var ignoredCoreTables = map[string]bool{
	"sqlite_sequence":   true,
	"goose_db_version":  true,
	"items_fts":         true,
	"items_fts_data":    true,
	"items_fts_idx":     true,
	"items_fts_content": true,
	"items_fts_docsize": true,
	"items_fts_config":  true,
}

// ignoredWorkspaceTables 显式列出 workspaces.db 中无需迁移的 SQLite 内部与迁移元数据表。
var ignoredWorkspaceTables = map[string]bool{
	"sqlite_sequence":  true,
	"goose_db_version": true,
}

// importCatalog 是允许迁移的全部 24 张表的显式白名单（16 张核心主库表 + 8 张工作区投影表）。
// 顺序保持确定性，方便测试与日志审阅。
var importCatalog = []TableSpec{
	// --- askify.db (16 tables) ---
	{
		Name:        "items",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: colKind, Kind: ColText},
			{Name: "status", Kind: ColText},
			{Name: "priority", Kind: ColText},
			{Name: "project", Kind: ColText},
			{Name: "host", Kind: ColText},
			{Name: "source", Kind: ColText},
			{Name: colTitle, Kind: ColText},
			{Name: "search_text", Kind: ColText},
			// 注意：PostgreSQL items.search_tsv 是 GENERATED ALWAYS AS (...) STORED，不写入由 PG 自动计算。
			{Name: colPayload, Kind: ColJSONObject},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "user_preferences",
		Source:      SourceCore,
		PrimaryKeys: []string{colUserID},
		Columns: []ColumnSpec{
			{Name: colUserID, Kind: ColText},
			{Name: colPayload, Kind: ColJSONObject},
			{Name: "version", Kind: ColInt},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "standalone_artifacts",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: colKind, Kind: ColText},
			{Name: "project", Kind: ColText},
			{Name: "pinned", Kind: ColBool},
			{Name: colPayload, Kind: ColJSONObject},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "artifact_folders",
		Source:      SourceCore,
		PrimaryKeys: []string{"path"},
		Columns: []ColumnSpec{
			{Name: "path", Kind: ColText},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "notices",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "level", Kind: ColText},
			{Name: "project", Kind: ColText},
			{Name: "source", Kind: ColText},
			{Name: "group_key", Kind: ColText},
			{Name: "read", Kind: ColBool},
			{Name: "deferred", Kind: ColBool},
			{Name: colPayload, Kind: ColJSONObject},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: "last_seen_at", Kind: ColTimestamp},
		},
	},
	{
		Name:        "share_meta",
		Source:      SourceCore,
		PrimaryKeys: []string{"key"},
		Columns: []ColumnSpec{
			{Name: "key", Kind: ColText},
			{Name: "value", Kind: ColText},
		},
	},
	{
		Name:        "share_links",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "short_code", Kind: ColText},
			{Name: "target_kind", Kind: ColText},
			{Name: "target_id", Kind: ColText},
			{Name: colPayload, Kind: ColJSONObject},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "share_votes",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "share_id", Kind: ColText},
			{Name: "item_id", Kind: ColText},
			{Name: "voter_key_hash", Kind: ColText},
			{Name: colDeviceFPHash, Kind: ColText},
			{Name: "role", Kind: ColText},
			{Name: colPayload, Kind: ColJSONObject},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "voter_device_aliases",
		Source:      SourceCore,
		PrimaryKeys: []string{colDeviceFPHash},
		Columns: []ColumnSpec{
			{Name: colDeviceFPHash, Kind: ColText},
			{Name: colPayload, Kind: ColJSONObject},
			{Name: colUpdatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "share_visits",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "share_id", Kind: ColText},
			{Name: "visitor_fp_hash", Kind: ColText},
			{Name: "ua_summary", Kind: ColText},
			{Name: "device_class", Kind: ColText},
			{Name: "visited_at", Kind: ColTimestamp},
		},
	},
	{
		Name:        "users",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "username", Kind: ColText},
			{Name: "display_name", Kind: ColText},
			{Name: "avatar_url", Kind: ColText},
			{Name: "role", Kind: ColText},
			{Name: "password_hash", Kind: ColText},
			{Name: "dingtalk_union_id", Kind: ColNullableText},
			{Name: "dingtalk_open_id", Kind: ColText},
			{Name: "disabled", Kind: ColBool},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: colUpdatedAt, Kind: ColTimestamp},
			{Name: "last_login_at", Kind: ColNullableTimestamp},
		},
	},
	{
		Name:        "user_sessions",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: colUserID, Kind: ColText},
			{Name: "token_hash", Kind: ColText},
			{Name: "user_agent", Kind: ColText},
			{Name: "expires_at", Kind: ColTimestamp},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: "last_seen_at", Kind: ColTimestamp},
		},
	},
	{
		Name:        "user_tokens",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: colUserID, Kind: ColText},
			{Name: "name", Kind: ColText},
			{Name: "prefix", Kind: ColText},
			{Name: "token_hash", Kind: ColText},
			{Name: "last_used_at", Kind: ColNullableTimestamp},
			{Name: "expires_at", Kind: ColNullableTimestamp},
			{Name: "revoked_at", Kind: ColNullableTimestamp},
			{Name: colCreatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "user_invites",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "code", Kind: ColText},
			{Name: "role", Kind: ColText},
			{Name: "note", Kind: ColText},
			{Name: "max_uses", Kind: ColInt},
			{Name: "used_count", Kind: ColInt},
			{Name: "created_by_user_id", Kind: ColText},
			{Name: "expires_at", Kind: ColNullableTimestamp},
			{Name: "revoked_at", Kind: ColNullableTimestamp},
			{Name: colCreatedAt, Kind: ColTimestamp},
		},
	},
	{
		Name:        "telemetry_events",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: "entry", Kind: ColText},
			{Name: "agent", Kind: ColText},
			{Name: "command", Kind: ColText},
			{Name: "ok", Kind: ColBool},
			{Name: "exit_code", Kind: ColInt},
			{Name: "error_code", Kind: ColText},
			{Name: "duration_ms", Kind: ColInt},
			{Name: "human_wait_ms", Kind: ColInt},
			{Name: "auto_released", Kind: ColBool},
			{Name: "asset_kind", Kind: ColText},
			{Name: colUserID, Kind: ColText},
			{Name: "username", Kind: ColText},
			{Name: "auth_source", Kind: ColText},
			{Name: "token_id", Kind: ColText},
			{Name: "device_id", Kind: ColText},
			{Name: "device_name", Kind: ColText},
			{Name: colDeviceFPHash, Kind: ColText},
			{Name: "host", Kind: ColText},
			{Name: "os", Kind: ColText},
			{Name: "arch", Kind: ColText},
			{Name: "client_version", Kind: ColText},
			{Name: "meta", Kind: ColJSONObject},
		},
	},
	{
		Name:        "audit_logs",
		Source:      SourceCore,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: colCreatedAt, Kind: ColTimestamp},
			{Name: "category", Kind: ColText},
			{Name: "action", Kind: ColText},
			{Name: "result", Kind: ColText},
			{Name: "actor_user_id", Kind: ColText},
			{Name: "actor_username", Kind: ColText},
			{Name: "actor_role", Kind: ColText},
			{Name: "auth_source", Kind: ColText},
			{Name: "token_id", Kind: ColText},
			{Name: "device_id", Kind: ColText},
			{Name: "device_name", Kind: ColText},
			{Name: colDeviceFPHash, Kind: ColText},
			{Name: "client_ip_hash", Kind: ColText},
			{Name: "user_agent", Kind: ColText},
			{Name: "target_type", Kind: ColText},
			{Name: "target_id", Kind: ColText},
			{Name: "summary", Kind: ColText},
			{Name: "meta", Kind: ColJSONObject},
		},
	},

	// --- workspaces.db (8 tables) ---
	{
		Name:        "ws_workspaces",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{"id"},
		Columns: []ColumnSpec{
			{Name: "id", Kind: ColText},
			{Name: "owner_user_id", Kind: ColText},
			{Name: "name", Kind: ColText},
			{Name: "description", Kind: ColText},
			{Name: colRelPath, Kind: ColText},
			{Name: "repo_key", Kind: ColText},
			{Name: colKind, Kind: ColText},
			{Name: "data_dir_name", Kind: ColText},
			{Name: "source_host", Kind: ColText},
			{Name: "source_mode", Kind: ColText},
			{Name: "last_synced_at", Kind: ColText},
			{Name: colCreatedAt, Kind: ColText},
			{Name: colUpdatedAt, Kind: ColText},
		},
	},
	{
		Name:        "ws_tasks",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{colWorkspaceID, "rel_dir"},
		Columns: []ColumnSpec{
			{Name: colWorkspaceID, Kind: ColText},
			{Name: "rel_dir", Kind: ColText},
			{Name: "dir_name", Kind: ColText},
			{Name: "archived", Kind: ColBool},
			{Name: "archive_month", Kind: ColText},
			{Name: "id", Kind: ColText},
			{Name: "name", Kind: ColText},
			{Name: colTitle, Kind: ColText},
			{Name: "description", Kind: ColText},
			{Name: "status", Kind: ColText},
			{Name: "priority", Kind: ColText},
			{Name: "scope", Kind: ColText},
			{Name: "author", Kind: ColText},
			{Name: "assignee", Kind: ColText},
			{Name: "roadmap", Kind: ColText},
			{Name: "milestone", Kind: ColText},
			{Name: "checkpoint", Kind: ColText},
			{Name: "labels_json", Kind: ColJSONArray},
			{Name: "parent", Kind: ColText},
			{Name: "depends_on_json", Kind: ColJSONArray},
			{Name: "repos_json", Kind: ColJSONArray},
			{Name: "branch", Kind: ColText},
			{Name: "source_kind", Kind: ColText},
			{Name: "external_id", Kind: ColText},
			{Name: "external_url", Kind: ColText},
			{Name: "external_ref_json", Kind: ColText},
			{Name: colCreatedAt, Kind: ColText},
			{Name: colUpdatedAt, Kind: ColText},
			{Name: "completed_at", Kind: ColText},
			{Name: "docs_json", Kind: ColJSONArray},
			{Name: "source_host", Kind: ColText},
			{Name: colContentHash, Kind: ColText},
			{Name: colMtimeNS, Kind: ColInt},
		},
	},
	{
		Name:        "ws_specs",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{colWorkspaceID, colRelPath},
		Columns: []ColumnSpec{
			{Name: colWorkspaceID, Kind: ColText},
			{Name: colRelPath, Kind: ColText},
			{Name: colTitle, Kind: ColText},
			{Name: "status", Kind: ColText},
			{Name: "scope", Kind: ColText},
			{Name: "repos_json", Kind: ColJSONArray},
			{Name: "last_verified", Kind: ColText},
			{Name: "has_frontmatter", Kind: ColBool},
			{Name: "legacy_format", Kind: ColBool},
			{Name: "size_bytes", Kind: ColInt},
			{Name: "line_count", Kind: ColInt},
			{Name: "oversized", Kind: ColBool},
			{Name: "template_stub", Kind: ColBool},
			{Name: "unverified", Kind: ColBool},
			{Name: "stale", Kind: ColBool},
			{Name: "issues_json", Kind: ColJSONArray},
			{Name: colContentHash, Kind: ColText},
			{Name: colMtimeNS, Kind: ColInt},
		},
	},
	{
		Name:        "ws_roadmaps",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{colWorkspaceID, "id"},
		Columns: []ColumnSpec{
			{Name: colWorkspaceID, Kind: ColText},
			{Name: "id", Kind: ColText},
			{Name: "slug", Kind: ColText},
			{Name: colTitle, Kind: ColText},
			{Name: "description", Kind: ColText},
			{Name: "status", Kind: ColText},
			{Name: "scope", Kind: ColText},
			{Name: "naming", Kind: ColText},
			{Name: "checkpoint_policy", Kind: ColText},
			{Name: colCreatedAt, Kind: ColText},
			{Name: colUpdatedAt, Kind: ColText},
			{Name: "external_ref_json", Kind: ColText},
			{Name: "doc_path", Kind: ColText},
			{Name: "doc_summary", Kind: ColText},
			{Name: "milestones_json", Kind: ColJSONArray},
			{Name: colContentHash, Kind: ColText},
			{Name: colMtimeNS, Kind: ColInt},
		},
	},
	{
		Name:        "ws_docs",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{colWorkspaceID, colKind, colRelPath},
		Columns: []ColumnSpec{
			{Name: colWorkspaceID, Kind: ColText},
			{Name: colKind, Kind: ColText},
			{Name: colRelPath, Kind: ColText},
			{Name: "task_rel_dir", Kind: ColText},
			{Name: colTitle, Kind: ColText},
			{Name: "content", Kind: ColText},
			{Name: "size_bytes", Kind: ColInt},
			{Name: colContentHash, Kind: ColText},
			{Name: colMtimeNS, Kind: ColInt},
			{Name: colUpdatedAt, Kind: ColText},
		},
	},
	{
		Name:        "ws_events",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{colWorkspaceID, "event_id"},
		Columns: []ColumnSpec{
			{Name: colWorkspaceID, Kind: ColText},
			{Name: "event_id", Kind: ColText},
			{Name: "ts", Kind: ColText},
			{Name: "action", Kind: ColText},
			{Name: "subaction", Kind: ColText},
			{Name: "duration_ms", Kind: ColFloat},
			{Name: "ok", Kind: ColBool},
			{Name: "exit_code", Kind: ColInt},
			{Name: "error_type", Kind: ColText},
			{Name: "error_code", Kind: ColText},
			{Name: "host", Kind: ColText},
			{Name: "cwd_rel", Kind: ColText},
			{Name: "scope", Kind: ColText},
			{Name: "repos_json", Kind: ColJSONArray},
			{Name: "task_id", Kind: ColText},
			{Name: "args_json", Kind: ColJSONArray},
			{Name: "payload_json", Kind: ColJSONObject},
		},
	},
	{
		Name:        "ws_file_state",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{colWorkspaceID, "file_kind", colRelPath},
		Columns: []ColumnSpec{
			{Name: colWorkspaceID, Kind: ColText},
			{Name: "file_kind", Kind: ColText},
			{Name: colRelPath, Kind: ColText},
			{Name: "size_bytes", Kind: ColInt},
			{Name: colMtimeNS, Kind: ColInt},
			{Name: colContentHash, Kind: ColText},
		},
	},
	{
		Name:        "ws_sequences",
		Source:      SourceWorkspaces,
		PrimaryKeys: []string{"prefix"},
		Columns: []ColumnSpec{
			{Name: "prefix", Kind: ColText},
			{Name: "seq", Kind: ColInt},
		},
	},
}

// Catalog 返回显式迁移白名单的只读拷贝（供测试与诊断校验）。
func Catalog() []TableSpec {
	out := make([]TableSpec, len(importCatalog))
	copy(out, importCatalog)
	return out
}

// ParseMode 规范化迁移模式字符串。
func ParseMode(raw string) (Mode, error) {
	switch Mode(strings.ToLower(strings.TrimSpace(raw))) {
	case "", ModeEmpty:
		return ModeEmpty, nil
	case ModeUpsert:
		return ModeUpsert, nil
	case ModeReplace:
		return ModeReplace, nil
	default:
		return "", fmt.Errorf("invalid migration mode %q (want empty, upsert, or replace)", raw)
	}
}

// openSQLiteReadOnly 以 query_only 只读保护模式打开 SQLite，允许读取 WAL 而不修改源库文件。
func openSQLiteReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set sqlite query_only on %s: %w", path, err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 5000;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set sqlite busy_timeout on %s: %w", path, err)
	}
	return db, nil
}

// sqliteTableInfo 描述源库中存在的单表及其列集合。
type sqliteTableInfo struct {
	Columns map[string]bool
}

// inspectSQLiteSource 扫描源库 sqlite_master 并执行 fail-closed 白名单校验：
// - 任何不在 importCatalog 且不在 ignoredTables 中的表直接报错；
// - 任何已支持表中出现白名单之外的未知列直接报错。
func inspectSQLiteSource(ctx context.Context, db *sql.DB, source SourceDB) (map[string]sqliteTableInfo, error) {
	allowed := make(map[string]TableSpec)
	for _, spec := range importCatalog {
		if spec.Source == source {
			allowed[spec.Name] = spec
		}
	}
	ignored := ignoredCoreTables
	if source == SourceWorkspaces {
		ignored = ignoredWorkspaceTables
	}

	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list sqlite tables (%s): %w", source, err)
	}
	defer func() { _ = rows.Close() }()

	var tableNames []string
	for rows.Next() {
		var name string
		if scanErr := rows.Scan(&name); scanErr != nil {
			return nil, fmt.Errorf("scan sqlite table name (%s): %w", source, scanErr)
		}
		tableNames = append(tableNames, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sqlite tables (%s): %w", source, err)
	}

	var unsupported []string
	present := make(map[string]sqliteTableInfo)
	for _, name := range tableNames {
		if ignored[name] || strings.HasPrefix(name, "sqlite_") {
			continue
		}
		spec, ok := allowed[name]
		if !ok {
			unsupported = append(unsupported, name)
			continue
		}
		cols, colErr := inspectSQLiteColumns(ctx, db, name, spec)
		if colErr != nil {
			return nil, colErr
		}
		present[name] = sqliteTableInfo{Columns: cols}
	}

	if len(unsupported) > 0 {
		sort.Strings(unsupported)
		return nil, fmt.Errorf("source %s contains an unsupported table: %s", source, strings.Join(unsupported, ", "))
	}
	return present, nil
}

func inspectSQLiteColumns(ctx context.Context, db *sql.DB, tableName string, spec TableSpec) (map[string]bool, error) {
	// tableName 已通过 importCatalog 白名单严格校验。
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%q)", tableName))
	if err != nil {
		return nil, fmt.Errorf("inspect sqlite columns for %s: %w", tableName, err)
	}
	defer func() { _ = rows.Close() }()

	allowedCols := make(map[string]bool, len(spec.Columns))
	for _, c := range spec.Columns {
		allowedCols[c.Name] = true
	}

	present := make(map[string]bool, len(spec.Columns))
	var extraCols []string
	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if scanErr := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); scanErr != nil {
			return nil, fmt.Errorf("scan column metadata for %s: %w", tableName, scanErr)
		}
		if !allowedCols[name] {
			extraCols = append(extraCols, name)
			continue
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate column metadata for %s: %w", tableName, err)
	}
	if len(extraCols) > 0 {
		sort.Strings(extraCols)
		return nil, fmt.Errorf("source table %s contains an unsupported column: %s", tableName, strings.Join(extraCols, ", "))
	}
	for _, pk := range spec.PrimaryKeys {
		if !present[pk] {
			return nil, fmt.Errorf("source table %s is missing primary key column %q", tableName, pk)
		}
	}
	return present, nil
}

// sanitizePGText 清洗 PostgreSQL TEXT/JSONB 不允许的 NUL 字节与无效 UTF-8 序列。
func sanitizePGText(s string) string {
	if strings.IndexByte(s, 0) >= 0 {
		s = strings.ReplaceAll(s, "\x00", "")
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	return s
}

func convertCellValue(tableName string, col ColumnSpec, raw any) (any, error) {
	switch col.Kind {
	case ColText:
		return convertText(raw), nil
	case ColNullableText:
		s := strings.TrimSpace(convertText(raw))
		if s == "" {
			return nil, nil
		}
		return s, nil
	case ColInt:
		return convertInt(tableName, col.Name, raw)
	case ColFloat:
		return convertFloat(tableName, col.Name, raw)
	case ColBool:
		return convertBool(tableName, col.Name, raw)
	case ColTimestamp:
		return convertTimestamp(tableName, col.Name, raw, false)
	case ColNullableTimestamp:
		return convertTimestamp(tableName, col.Name, raw, true)
	case ColJSONObject:
		return convertJSON(tableName, col.Name, raw, "{}")
	case ColJSONArray:
		return convertJSON(tableName, col.Name, raw, "[]")
	default:
		return nil, fmt.Errorf("unsupported column kind %q on %s.%s", col.Kind, tableName, col.Name)
	}
}

func convertText(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return sanitizePGText(v)
	case []byte:
		return sanitizePGText(string(v))
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano)
	default:
		return sanitizePGText(fmt.Sprint(v))
	}
}

func convertInt(tableName, colName string, raw any) (int64, error) {
	switch v := raw.(type) {
	case nil:
		return 0, nil
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, fmt.Errorf("%s.%s has non-finite float %v", tableName, colName, v)
		}
		return int64(v), nil
	case []byte:
		return parseIntString(tableName, colName, string(v))
	case string:
		return parseIntString(tableName, colName, v)
	default:
		return 0, fmt.Errorf("%s.%s unexpected int value type %T", tableName, colName, raw)
	}
}

func parseIntString(tableName, colName, raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s.%s invalid int %q: %w", tableName, colName, s, err)
	}
	return n, nil
}

func convertFloat(tableName, colName string, raw any) (float64, error) {
	switch v := raw.(type) {
	case nil:
		return 0, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, nil
		}
		return v, nil
	case int64:
		return float64(v), nil
	case int:
		return float64(v), nil
	case []byte:
		return parseFloatString(tableName, colName, string(v))
	case string:
		return parseFloatString(tableName, colName, v)
	default:
		return 0, fmt.Errorf("%s.%s unexpected float value type %T", tableName, colName, raw)
	}
}

func parseFloatString(tableName, colName, raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("%s.%s invalid float %q: %w", tableName, colName, s, err)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, nil
	}
	return f, nil
}

func convertBool(tableName, colName string, raw any) (bool, error) {
	switch v := raw.(type) {
	case nil:
		return false, nil
	case bool:
		return v, nil
	case int64:
		return v != 0, nil
	case int:
		return v != 0, nil
	case float64:
		return v != 0, nil
	case []byte:
		return parseBoolString(tableName, colName, string(v))
	case string:
		return parseBoolString(tableName, colName, v)
	default:
		return false, fmt.Errorf("%s.%s unexpected bool value type %T", tableName, colName, raw)
	}
}

func parseBoolString(tableName, colName, raw string) (bool, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "0", "false", "f", "no":
		return false, nil
	case "1", "true", "t", "yes":
		return true, nil
	default:
		return false, fmt.Errorf("%s.%s invalid bool %q", tableName, colName, raw)
	}
}

var timestampLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
}

func convertTimestamp(tableName, colName string, raw any, nullable bool) (any, error) {
	if raw == nil {
		if nullable {
			return nil, nil
		}
		return nil, fmt.Errorf("%s.%s is NULL for NOT NULL timestamptz column", tableName, colName)
	}
	if t, ok := raw.(time.Time); ok {
		if t.IsZero() && nullable {
			return nil, nil
		}
		return t.UTC(), nil
	}
	s := strings.TrimSpace(convertText(raw))
	if s == "" {
		if nullable {
			return nil, nil
		}
		return nil, fmt.Errorf("%s.%s is empty for NOT NULL timestamptz column", tableName, colName)
	}
	for _, layout := range timestampLayouts {
		if parsed, err := time.Parse(layout, s); err == nil {
			return parsed.UTC(), nil
		}
	}
	return nil, fmt.Errorf("%s.%s invalid timestamp %q", tableName, colName, s)
}

func convertJSON(tableName, colName string, raw any, fallback string) (string, error) {
	s := strings.TrimSpace(convertText(raw))
	if s == "" {
		return fallback, nil
	}
	if !json.Valid([]byte(s)) {
		return "", fmt.Errorf("%s.%s contains invalid JSON payload", tableName, colName)
	}
	return s, nil
}
