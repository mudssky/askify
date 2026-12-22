package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// SQLiteRepository 基于纯 Go 零 CGO 的 modernc.org/sqlite 实现持久化与 FTS5 全文检索。
// 开启 WAL 模式与 busy_timeout，支持多机并发推送与零外部依赖单二进制部署。
type SQLiteRepository struct {
	mu     sync.Mutex
	dbPath string
	db     *sql.DB
}

// NewSQLiteRepository 打开并初始化 SQLite 数据库与 FTS5 索引表。
func NewSQLiteRepository(dbPath string) (*SQLiteRepository, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("create sqlite dir: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	// 单连接串行写避免 SQLite 内部锁争用，WAL 模式下性能已足够支撑高频并发推送。
	db.SetMaxOpenConns(1)

	repo := &SQLiteRepository{
		dbPath: dbPath,
		db:     db,
	}
	if err := repo.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return repo, nil
}

func (r *SQLiteRepository) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS items (
			id          TEXT PRIMARY KEY,
			kind        TEXT NOT NULL,
			status      TEXT NOT NULL,
			priority    TEXT NOT NULL DEFAULT 'normal',
			project     TEXT NOT NULL DEFAULT '',
			host        TEXT NOT NULL DEFAULT '',
			source      TEXT NOT NULL DEFAULT '',
			title       TEXT NOT NULL,
			search_text TEXT NOT NULL DEFAULT '',
			payload     TEXT NOT NULL,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_items_status_created ON items(status, created_at);`,
		`CREATE INDEX IF NOT EXISTS idx_items_project ON items(project);`,
		`CREATE INDEX IF NOT EXISTS idx_items_host ON items(host);`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
			id UNINDEXED,
			search_text,
			tokenize = 'unicode61'
		);`,
		`CREATE TABLE IF NOT EXISTS user_preferences (
			user_id    TEXT PRIMARY KEY,
			payload    TEXT NOT NULL,
			version    INTEGER NOT NULL DEFAULT 1,
			updated_at TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS standalone_artifacts (
			id         TEXT PRIMARY KEY,
			kind       TEXT NOT NULL,
			project    TEXT NOT NULL DEFAULT '',
			pinned     INTEGER NOT NULL DEFAULT 0,
			payload    TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_standalone_artifacts_created ON standalone_artifacts(created_at);`,
		`CREATE INDEX IF NOT EXISTS idx_standalone_artifacts_project ON standalone_artifacts(project);`,
		`CREATE TABLE IF NOT EXISTS notices (
			id           TEXT PRIMARY KEY,
			level        TEXT NOT NULL DEFAULT 'info',
			project      TEXT NOT NULL DEFAULT '',
			source       TEXT NOT NULL DEFAULT '',
			group_key    TEXT NOT NULL DEFAULT '',
			read         INTEGER NOT NULL DEFAULT 0,
			deferred     INTEGER NOT NULL DEFAULT 0,
			payload      TEXT NOT NULL,
			created_at   TEXT NOT NULL,
			last_seen_at TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_notices_last_seen ON notices(last_seen_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_notices_read_seen ON notices(read, last_seen_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_notices_group_key ON notices(group_key, last_seen_at DESC);`,
	}
	for _, stmt := range stmts {
		if _, err := r.db.Exec(stmt); err != nil {
			return fmt.Errorf("init sqlite schema: %w", err)
		}
	}
	return nil
}

// Driver 返回 "sqlite"。
func (r *SQLiteRepository) Driver() string {
	return "sqlite"
}

// Location 返回当前 SQLite 文件路径。
func (r *SQLiteRepository) Location() string {
	return r.dbPath
}

// LoadAll 从 SQLite 加载全量历史条目。
func (r *SQLiteRepository) LoadAll() ([]*Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.Query(`SELECT payload FROM items ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	defer rows.Close()

	var out []*Item
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan item payload: %w", err)
		}
		var item Item
		if err := json.Unmarshal([]byte(raw), &item); err != nil {
			continue
		}
		if item.ID == "" {
			continue
		}
		cp := item
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate items: %w", err)
	}
	return out, nil
}

// UpsertItem 在同一事务中原子更新 items 主表与 items_fts 全文索引表。
func (r *SQLiteRepository) UpsertItem(item *Item) error {
	if item == nil || item.ID == "" {
		return fmt.Errorf("%w: item id is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(item)
	if err != nil {
		return fmt.Errorf("marshal item %s: %w", item.ID, err)
	}
	searchText := buildSearchText(item)
	updatedAt := item.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = item.CreatedAt
	}
	priority := string(item.Priority)
	if priority == "" {
		priority = string(PriorityNormal)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	_, err = tx.Exec(`
		INSERT INTO items (id, kind, status, priority, project, host, source, title, search_text, payload, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind        = excluded.kind,
			status      = excluded.status,
			priority    = excluded.priority,
			project     = excluded.project,
			host        = excluded.host,
			source      = excluded.source,
			title       = excluded.title,
			search_text = excluded.search_text,
			payload     = excluded.payload,
			updated_at  = excluded.updated_at
	`,
		item.ID,
		string(item.Kind),
		string(item.Status),
		priority,
		item.Project,
		item.Host,
		item.Source,
		item.Title,
		searchText,
		string(payload),
		item.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		updatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
	)
	if err != nil {
		return fmt.Errorf("upsert item %s: %w", item.ID, err)
	}

	if _, err := tx.Exec(`DELETE FROM items_fts WHERE id = ?`, item.ID); err != nil {
		return fmt.Errorf("clear fts %s: %w", item.ID, err)
	}
	if _, err := tx.Exec(`INSERT INTO items_fts (id, search_text) VALUES (?, ?)`, item.ID, searchText); err != nil {
		return fmt.Errorf("insert fts %s: %w", item.ID, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit item %s: %w", item.ID, err)
	}
	return nil
}

// SearchItemIDs 结合 FTS5 词元索引（覆盖英文前缀/多词）与 LIKE 子串匹配（覆盖中文分词与局部符号）返回命中 ID 集合。
func (r *SQLiteRepository) SearchItemIDs(query string) (map[string]bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	hits := make(map[string]bool)

	// 1. 尝试 FTS5 前缀匹配（适合英文标识符、项目名、ID 前缀）
	if ftsExpr := buildFTSQuery(q); ftsExpr != "" {
		rows, err := r.db.Query(`SELECT id FROM items_fts WHERE items_fts MATCH ?`, ftsExpr)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					hits[id] = true
				}
			}
			_ = rows.Close()
		}
	}

	// 2. 结合大小写不敏感的 LIKE 子串匹配，确保中文词组和符号子串精准命中
	tokens := strings.Fields(strings.ToLower(q))
	if len(tokens) > 0 {
		var clauses []string
		var args []any
		for _, tok := range tokens {
			clauses = append(clauses, `LOWER(search_text) LIKE ? ESCAPE '\'`)
			args = append(args, "%"+escapeLike(tok)+"%")
		}
		sqlStr := `SELECT id FROM items WHERE ` + strings.Join(clauses, ` AND `)
		rows, err := r.db.Query(sqlStr, args...)
		if err != nil {
			return nil, fmt.Errorf("search items: %w", err)
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				hits[id] = true
			}
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}

	return hits, nil
}

const maxUserPreferencesPayloadBytes = 256 * 1024

// NormalizePreferenceUserID 规范化偏好归属用户 ID（空值默认回退为 DefaultUserID）。
func NormalizePreferenceUserID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return DefaultUserID, nil
	}
	if len(id) > 128 {
		return "", fmt.Errorf("%w: user_id too long", ErrInvalidInput)
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: user_id contains control character", ErrInvalidInput)
		}
	}
	return id, nil
}

// parsePreferenceObject 校验并解析偏好载荷为顶层 JSON Object（拒绝数组、原始值或超大载荷）。
func parsePreferenceObject(raw json.RawMessage) (map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("%w: preferences payload is empty", ErrInvalidInput)
	}
	if len(trimmed) > maxUserPreferencesPayloadBytes {
		return nil, fmt.Errorf("%w: preferences payload exceeds %d bytes", ErrInvalidInput, maxUserPreferencesPayloadBytes)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil {
		return nil, fmt.Errorf("%w: preferences must be a JSON object: %v", ErrInvalidInput, err)
	}
	if obj == nil {
		return nil, fmt.Errorf("%w: preferences must be a non-null JSON object", ErrInvalidInput)
	}
	return obj, nil
}

// mergePreferenceObjects 将 patch 递归合并进 base（仅当同名键两侧均为 JSON Object 时深合并，其余直接覆盖）。
func mergePreferenceObjects(base, patch map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(patch))
	for k, v := range base {
		out[k] = v
	}
	for k, pv := range patch {
		if bv, ok := out[k]; ok {
			bMap, bIsMap := bv.(map[string]any)
			pMap, pIsMap := pv.(map[string]any)
			if bIsMap && pIsMap {
				out[k] = mergePreferenceObjects(bMap, pMap)
				continue
			}
		}
		out[k] = pv
	}
	return out
}

// GetUserPreferences 按 user_id 读取持久化用户偏好；若尚无记录返回 Exists=false。
func (r *SQLiteRepository) GetUserPreferences(userID string) (*UserPreferencesRecord, error) {
	uid, err := NormalizePreferenceUserID(userID)
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var (
		rawPayload string
		version    int64
		rawUpdated string
	)
	err = r.db.QueryRow(
		`SELECT payload, version, updated_at FROM user_preferences WHERE user_id = ?`,
		uid,
	).Scan(&rawPayload, &version, &rawUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return &UserPreferencesRecord{
			UserID:  uid,
			Exists:  false,
			Version: 0,
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query user preferences %s: %w", uid, err)
	}
	updatedAt, _ := time.Parse(time.RFC3339Nano, rawUpdated)
	return &UserPreferencesRecord{
		UserID:      uid,
		Exists:      true,
		Version:     version,
		Preferences: json.RawMessage(rawPayload),
		UpdatedAt:   updatedAt,
	}, nil
}

// UpsertUserPreferences 在事务中原子更新指定 user_id 的偏好记录并递增版本号。
func (r *SQLiteRepository) UpsertUserPreferences(
	userID string,
	payload json.RawMessage,
	merge bool,
	now time.Time,
) (*UserPreferencesRecord, error) {
	uid, err := NormalizePreferenceUserID(userID)
	if err != nil {
		return nil, err
	}
	incomingObj, err := parsePreferenceObject(payload)
	if err != nil {
		return nil, err
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin preferences tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var (
		prevPayload string
		prevVersion int64
	)
	err = tx.QueryRow(
		`SELECT payload, version FROM user_preferences WHERE user_id = ?`,
		uid,
	).Scan(&prevPayload, &prevVersion)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read existing preferences %s: %w", uid, err)
	}

	finalObj := incomingObj
	if merge && prevPayload != "" {
		var prevObj map[string]any
		if json.Unmarshal([]byte(prevPayload), &prevObj) == nil && prevObj != nil {
			finalObj = mergePreferenceObjects(prevObj, incomingObj)
		}
	}

	encoded, err := json.Marshal(finalObj)
	if err != nil {
		return nil, fmt.Errorf("marshal preferences %s: %w", uid, err)
	}
	if len(encoded) > maxUserPreferencesPayloadBytes {
		return nil, fmt.Errorf("%w: merged preferences payload exceeds %d bytes", ErrInvalidInput, maxUserPreferencesPayloadBytes)
	}

	nextVersion := prevVersion + 1
	tsStr := ts.Format(time.RFC3339Nano)
	_, err = tx.Exec(`
		INSERT INTO user_preferences (user_id, payload, version, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			payload    = excluded.payload,
			version    = excluded.version,
			updated_at = excluded.updated_at
	`, uid, string(encoded), nextVersion, tsStr)
	if err != nil {
		return nil, fmt.Errorf("upsert user preferences %s: %w", uid, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit user preferences %s: %w", uid, err)
	}

	return &UserPreferencesRecord{
		UserID:      uid,
		Exists:      true,
		Version:     nextVersion,
		Preferences: json.RawMessage(encoded),
		UpdatedAt:   ts,
	}, nil
}

// LoadAllArtifacts 从 SQLite 加载全部独立直推产物。
func (r *SQLiteRepository) LoadAllArtifacts() ([]*StandaloneArtifact, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.Query(`SELECT payload FROM standalone_artifacts ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query standalone_artifacts: %w", err)
	}
	defer rows.Close()

	var out []*StandaloneArtifact
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan standalone_artifact payload: %w", err)
		}
		var a StandaloneArtifact
		if err := json.Unmarshal([]byte(raw), &a); err != nil || a.ID == "" {
			continue
		}
		cp := a
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate standalone_artifacts: %w", err)
	}
	return out, nil
}

// UpsertArtifact 写入或更新独立直推产物记录。
func (r *SQLiteRepository) UpsertArtifact(a *StandaloneArtifact) error {
	if a == nil || strings.TrimSpace(a.ID) == "" {
		return fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("marshal artifact %s: %w", a.ID, err)
	}
	updatedAt := a.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = a.CreatedAt
	}
	pinned := 0
	if a.Pinned {
		pinned = 1
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	_, err = r.db.Exec(`
		INSERT INTO standalone_artifacts (id, kind, project, pinned, payload, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind       = excluded.kind,
			project    = excluded.project,
			pinned     = excluded.pinned,
			payload    = excluded.payload,
			updated_at = excluded.updated_at
	`,
		a.ID,
		a.Kind,
		a.Project,
		pinned,
		string(payload),
		a.CreatedAt.UTC().Format(time.RFC3339Nano),
		updatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("upsert artifact %s: %w", a.ID, err)
	}
	return nil
}

// DeleteArtifact 按 ID 删除独立产物记录。
func (r *SQLiteRepository) DeleteArtifact(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	res, err := r.db.Exec(`DELETE FROM standalone_artifacts WHERE id = ?`, target)
	if err != nil {
		return fmt.Errorf("delete artifact %s: %w", target, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	return nil
}

// LoadAllNotices 从 SQLite 加载全部历史通知记录（按 last_seen_at 升序返回）。
func (r *SQLiteRepository) LoadAllNotices() ([]*Notice, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.QueryContext(context.Background(), `SELECT payload FROM notices ORDER BY last_seen_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query notices: %w", err)
	}
	defer rows.Close()

	var out []*Notice
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan notice payload: %w", err)
		}
		var n Notice
		if err := json.Unmarshal([]byte(raw), &n); err != nil || n.ID == "" {
			continue
		}
		if n.OccurrenceCount <= 0 {
			n.OccurrenceCount = 1
		}
		if n.LastSeenAt.IsZero() {
			n.LastSeenAt = n.CreatedAt
		}
		cp := n
		out = append(out, &cp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notices: %w", err)
	}
	return out, nil
}

// UpsertNotice 原子写入或更新单条通知记录。
func (r *SQLiteRepository) UpsertNotice(n *Notice) error {
	if n == nil || strings.TrimSpace(n.ID) == "" {
		return fmt.Errorf("%w: notice id is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(n)
	if err != nil {
		return fmt.Errorf("marshal notice %s: %w", n.ID, err)
	}
	lastSeen := n.LastSeenAt
	if lastSeen.IsZero() {
		lastSeen = n.CreatedAt
	}
	readInt := 0
	if n.Read {
		readInt = 1
	}
	deferredInt := 0
	if n.Deferred {
		deferredInt = 1
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	_, err = r.db.ExecContext(context.Background(), `
		INSERT INTO notices (id, level, project, source, group_key, read, deferred, payload, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			level        = excluded.level,
			project      = excluded.project,
			source       = excluded.source,
			group_key    = excluded.group_key,
			read         = excluded.read,
			deferred     = excluded.deferred,
			payload      = excluded.payload,
			last_seen_at = excluded.last_seen_at
	`,
		n.ID,
		string(n.Level),
		n.Project,
		n.Source,
		n.GroupKey,
		readInt,
		deferredInt,
		string(payload),
		n.CreatedAt.UTC().Format(time.RFC3339Nano),
		lastSeen.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("upsert notice %s: %w", n.ID, err)
	}
	return nil
}

// DeleteNotice 按 ID 删除单条通知记录。
func (r *SQLiteRepository) DeleteNotice(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return fmt.Errorf("%w: notice id is empty", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	res, err := r.db.ExecContext(context.Background(), `DELETE FROM notices WHERE id = ?`, target)
	if err != nil {
		return fmt.Errorf("delete notice %s: %w", target, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: notice %s", ErrNotFound, target)
	}
	return nil
}

// DeleteNotices 批量清理通知记录（readOnly=true 时仅删除已读通知）。
func (r *SQLiteRepository) DeleteNotices(readOnly bool) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	query := `DELETE FROM notices`
	if readOnly {
		query = `DELETE FROM notices WHERE read = 1`
	}
	res, err := r.db.ExecContext(context.Background(), query)
	if err != nil {
		return 0, fmt.Errorf("delete notices: %w", err)
	}
	affected, _ := res.RowsAffected()
	return int(affected), nil
}

// Close 关闭底层 SQLite 连接。
func (r *SQLiteRepository) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.db == nil {
		return nil
	}
	err := r.db.Close()
	r.db = nil
	return err
}

func buildFTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	var quoted []string
	for _, f := range fields {
		clean := strings.ReplaceAll(f, `"`, `""`)
		if clean == "" {
			continue
		}
		quoted = append(quoted, `"`+clean+`"*`)
	}
	return strings.Join(quoted, " AND ")
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
