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
		`CREATE TABLE IF NOT EXISTS artifact_folders (
			path       TEXT PRIMARY KEY,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		);`,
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
		`CREATE TABLE IF NOT EXISTS share_meta (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS share_links (
			id          TEXT PRIMARY KEY,
			short_code  TEXT UNIQUE NOT NULL,
			target_kind TEXT NOT NULL,
			target_id   TEXT NOT NULL,
			payload     TEXT NOT NULL,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_share_links_target ON share_links(target_kind, target_id);`,
		`CREATE TABLE IF NOT EXISTS share_votes (
			id             TEXT PRIMARY KEY,
			share_id       TEXT NOT NULL,
			item_id        TEXT NOT NULL,
			voter_key_hash TEXT NOT NULL,
			device_fp_hash TEXT NOT NULL DEFAULT '',
			role           TEXT NOT NULL DEFAULT 'voter',
			payload        TEXT NOT NULL,
			created_at     TEXT NOT NULL,
			updated_at     TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_share_votes_item ON share_votes(item_id, updated_at DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_share_votes_share ON share_votes(share_id, updated_at DESC);`,
		`CREATE TABLE IF NOT EXISTS voter_device_aliases (
			device_fp_hash TEXT PRIMARY KEY,
			payload        TEXT NOT NULL,
			updated_at     TEXT NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS share_visits (
			id              TEXT PRIMARY KEY,
			share_id        TEXT NOT NULL,
			visitor_fp_hash TEXT NOT NULL,
			ua_summary      TEXT NOT NULL DEFAULT '',
			device_class    TEXT NOT NULL DEFAULT 'desktop',
			visited_at      TEXT NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_share_visits_share_time ON share_visits(share_id, visited_at DESC);`,
	}
	for _, stmt := range stmts {
		if _, err := r.db.Exec(stmt); err != nil {
			return fmt.Errorf("init sqlite schema: %w", err)
		}
	}
	return r.initAuthSchema()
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
		func() {
			rows, err := r.db.QueryContext(context.Background(), `SELECT id FROM items_fts WHERE items_fts MATCH ?`, ftsExpr)
			if err != nil {
				return
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					hits[id] = true
				}
			}
			_ = rows.Err()
		}()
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
		if err := func() error {
			rows, qErr := r.db.QueryContext(context.Background(), sqlStr, args...)
			if qErr != nil {
				return fmt.Errorf("search items: %w", qErr)
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					hits[id] = true
				}
			}
			return rows.Err()
		}(); err != nil {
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
		return nil, fmt.Errorf("%w: preferences must be a JSON object: %w", ErrInvalidInput, err)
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

// LoadAllArtifactFolders 从 SQLite 加载全部虚拟目录记录。
func (r *SQLiteRepository) LoadAllArtifactFolders() ([]*ArtifactFolder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.QueryContext(context.Background(), `SELECT path, created_at, updated_at FROM artifact_folders ORDER BY path ASC`)
	if err != nil {
		return nil, fmt.Errorf("query artifact_folders: %w", err)
	}
	defer rows.Close()

	var out []*ArtifactFolder
	for rows.Next() {
		var p, rawCreated, rawUpdated string
		if err := rows.Scan(&p, &rawCreated, &rawUpdated); err != nil {
			return nil, fmt.Errorf("scan artifact_folder: %w", err)
		}
		ownerID, rawPath := ParseScopedFolderKey(p)
		norm, err := NormalizeArtifactFolderPath(rawPath)
		if err != nil || norm == "" {
			continue
		}
		createdAt, _ := time.Parse(time.RFC3339Nano, rawCreated)
		updatedAt, _ := time.Parse(time.RFC3339Nano, rawUpdated)
		out = append(out, &ArtifactFolder{
			OwnerUserID: ownerID,
			Path:        norm,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate artifact_folders: %w", err)
	}
	return out, nil
}

// UpsertArtifactFolder 写入或更新虚拟目录记录。
func (r *SQLiteRepository) UpsertArtifactFolder(f *ArtifactFolder) error {
	if f == nil {
		return fmt.Errorf("%w: artifact folder is nil", ErrInvalidInput)
	}
	norm, err := NormalizeArtifactFolderPath(f.Path)
	if err != nil {
		return err
	}
	if norm == "" {
		return fmt.Errorf("%w: artifact folder path is empty", ErrInvalidInput)
	}
	dbKey := ScopedFolderKey(f.OwnerUserID, norm)
	createdAt := f.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	updatedAt := f.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	_, err = r.db.ExecContext(context.Background(), `
		INSERT INTO artifact_folders (path, created_at, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(path) DO UPDATE SET
			updated_at = excluded.updated_at
	`, dbKey, createdAt.UTC().Format(time.RFC3339Nano), updatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("upsert artifact_folder %s: %w", dbKey, err)
	}
	return nil
}

// DeleteArtifactFolder 按路径或作用域键删除单个虚拟目录记录（不存在时静默幂等返回 nil）。
func (r *SQLiteRepository) DeleteArtifactFolder(rawPath string) error {
	ownerID, innerPath := ParseScopedFolderKey(rawPath)
	norm, err := NormalizeArtifactFolderPath(innerPath)
	if err != nil {
		return err
	}
	if norm == "" {
		return fmt.Errorf("%w: artifact folder path is empty", ErrInvalidInput)
	}
	dbKey := ScopedFolderKey(ownerID, norm)
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, err := r.db.ExecContext(context.Background(), `DELETE FROM artifact_folders WHERE path = ?`, dbKey); err != nil {
		return fmt.Errorf("delete artifact_folder %s: %w", dbKey, err)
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

// GetOrCreateShareMeta 读取或初始化分享模块内部元数据键值（如实例私有设备指纹盐值）。
func (r *SQLiteRepository) GetOrCreateShareMeta(key, defaultValue string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" {
		return "", fmt.Errorf("%w: share meta key is empty", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	var val string
	err := r.db.QueryRowContext(context.Background(), `SELECT value FROM share_meta WHERE key = ?`, k).Scan(&val)
	if err == nil {
		return val, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("query share_meta %s: %w", k, err)
	}
	if _, err := r.db.ExecContext(context.Background(), `INSERT INTO share_meta (key, value) VALUES (?, ?)`, k, defaultValue); err != nil {
		return "", fmt.Errorf("insert share_meta %s: %w", k, err)
	}
	return defaultValue, nil
}

// LoadAllShareLinks 从 SQLite 加载全部分享链接记录。
func (r *SQLiteRepository) LoadAllShareLinks() ([]*ShareLink, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.QueryContext(context.Background(), `SELECT payload FROM share_links ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query share_links: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*ShareLink
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan share_link: %w", err)
		}
		var rec storedShareLink
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("decode share_link: %w", err)
		}
		out = append(out, rec.toDomain())
	}
	return out, rows.Err()
}

// storedShareLink 负责将包含敏感内部字段（PasscodeHash/Salt，对外 JSON 已隐去）的 ShareLink 完整序列化落盘。
type storedShareLink struct {
	ID                    string          `json:"id"`
	ShortCode             string          `json:"short_code"`
	TargetKind            ShareTargetKind `json:"target_kind"`
	TargetID              string          `json:"target_id"`
	Title                 string          `json:"title,omitempty"`
	CompareArtifactIDs    []string        `json:"compare_artifact_ids,omitempty"`
	IncludeDecision       bool            `json:"include_decision,omitempty"`
	Mode                  ShareMode       `json:"mode"`
	SignoffLabel          string          `json:"signoff_label,omitempty"`
	HasPasscode           bool            `json:"has_passcode"`
	PasscodeHash          string          `json:"passcode_hash,omitempty"`
	Salt                  string          `json:"salt,omitempty"`
	MaxVisits             int             `json:"max_visits"`
	VisitCount            int             `json:"visit_count"`
	OneTimeLock           bool            `json:"one_time_lock"`
	DelegateDecision      bool            `json:"delegate_decision"`
	AllowRevote           bool            `json:"allow_revote"`
	ShowResultsBeforeVote bool            `json:"show_results_before_vote"`
	ExpiresAt             *time.Time      `json:"expires_at,omitempty"`
	RevokedAt             *time.Time      `json:"revoked_at,omitempty"`
	LockedAt              *time.Time      `json:"locked_at,omitempty"`
	CreatedAt             time.Time       `json:"created_at"`
	UpdatedAt             time.Time       `json:"updated_at"`
}

func storedShareLinkFromDomain(l *ShareLink) storedShareLink {
	return storedShareLink{
		ID:                    l.ID,
		ShortCode:             l.ShortCode,
		TargetKind:            l.TargetKind,
		TargetID:              l.TargetID,
		Title:                 l.Title,
		CompareArtifactIDs:    append([]string(nil), l.CompareArtifactIDs...),
		IncludeDecision:       l.IncludeDecision,
		Mode:                  l.Mode,
		SignoffLabel:          l.SignoffLabel,
		HasPasscode:           l.HasPasscode,
		PasscodeHash:          l.PasscodeHash,
		Salt:                  l.Salt,
		MaxVisits:             l.MaxVisits,
		VisitCount:            l.VisitCount,
		OneTimeLock:           l.OneTimeLock,
		DelegateDecision:      l.DelegateDecision,
		AllowRevote:           l.AllowRevote,
		ShowResultsBeforeVote: l.ShowResultsBeforeVote,
		ExpiresAt:             l.ExpiresAt,
		RevokedAt:             l.RevokedAt,
		LockedAt:              l.LockedAt,
		CreatedAt:             l.CreatedAt,
		UpdatedAt:             l.UpdatedAt,
	}
}

func (s storedShareLink) toDomain() *ShareLink {
	return &ShareLink{
		ID:                    s.ID,
		ShortCode:             s.ShortCode,
		TargetKind:            s.TargetKind,
		TargetID:              s.TargetID,
		Title:                 s.Title,
		CompareArtifactIDs:    append([]string(nil), s.CompareArtifactIDs...),
		IncludeDecision:       s.IncludeDecision,
		Mode:                  s.Mode,
		SignoffLabel:          s.SignoffLabel,
		HasPasscode:           s.HasPasscode,
		PasscodeHash:          s.PasscodeHash,
		Salt:                  s.Salt,
		MaxVisits:             s.MaxVisits,
		VisitCount:            s.VisitCount,
		OneTimeLock:           s.OneTimeLock,
		DelegateDecision:      s.DelegateDecision,
		AllowRevote:           s.AllowRevote,
		ShowResultsBeforeVote: s.ShowResultsBeforeVote,
		ExpiresAt:             s.ExpiresAt,
		RevokedAt:             s.RevokedAt,
		LockedAt:              s.LockedAt,
		CreatedAt:             s.CreatedAt,
		UpdatedAt:             s.UpdatedAt,
	}
}

// UpsertShareLink 原子写入或更新单条分享链接。
func (r *SQLiteRepository) UpsertShareLink(link *ShareLink) error {
	if link == nil || strings.TrimSpace(link.ID) == "" {
		return fmt.Errorf("%w: share link is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(storedShareLinkFromDomain(link))
	if err != nil {
		return fmt.Errorf("marshal share_link %s: %w", link.ID, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	_, err = r.db.ExecContext(context.Background(), `
		INSERT INTO share_links (id, short_code, target_kind, target_id, payload, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			short_code  = excluded.short_code,
			target_kind = excluded.target_kind,
			target_id   = excluded.target_id,
			payload     = excluded.payload,
			updated_at  = excluded.updated_at
	`,
		link.ID,
		link.ShortCode,
		string(link.TargetKind),
		link.TargetID,
		string(payload),
		link.CreatedAt.UTC().Format(time.RFC3339Nano),
		link.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("upsert share_link %s: %w", link.ID, err)
	}
	return nil
}

type storedShareVote struct {
	ID            string                    `json:"id"`
	ShareID       string                    `json:"share_id"`
	ItemID        string                    `json:"item_id"`
	VoterKeyHash  string                    `json:"voter_key_hash"`
	DeviceFPHash  string                    `json:"device_fp_hash,omitempty"`
	DeviceShortID string                    `json:"device_short_id,omitempty"`
	VoterLabel    string                    `json:"voter_label,omitempty"`
	Role          string                    `json:"role"`
	Answers       map[string]QuestionAnswer `json:"answers,omitempty"`
	Note          string                    `json:"note,omitempty"`
	IPHash        string                    `json:"ip_hash,omitempty"`
	UASummary     string                    `json:"ua_summary,omitempty"`
	RevoteCount   int                       `json:"revote_count"`
	CreatedAt     time.Time                 `json:"created_at"`
	UpdatedAt     time.Time                 `json:"updated_at"`
}

func storedShareVoteFromDomain(v *ShareVote) storedShareVote {
	return storedShareVote{
		ID:            v.ID,
		ShareID:       v.ShareID,
		ItemID:        v.ItemID,
		VoterKeyHash:  v.VoterKeyHash,
		DeviceFPHash:  v.DeviceFPHash,
		DeviceShortID: v.DeviceShortID,
		VoterLabel:    v.VoterLabel,
		Role:          v.Role,
		Answers:       v.Answers,
		Note:          v.Note,
		IPHash:        v.IPHash,
		UASummary:     v.UASummary,
		RevoteCount:   v.RevoteCount,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
	}
}

func (s storedShareVote) toDomain() *ShareVote {
	return &ShareVote{
		ID:            s.ID,
		ShareID:       s.ShareID,
		ItemID:        s.ItemID,
		VoterKeyHash:  s.VoterKeyHash,
		DeviceFPHash:  s.DeviceFPHash,
		DeviceShortID: s.DeviceShortID,
		VoterLabel:    s.VoterLabel,
		Role:          s.Role,
		Answers:       s.Answers,
		Note:          s.Note,
		IPHash:        s.IPHash,
		UASummary:     s.UASummary,
		RevoteCount:   s.RevoteCount,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.UpdatedAt,
	}
}

// LoadAllShareVotes 加载全部公开投票与拍板记录。
func (r *SQLiteRepository) LoadAllShareVotes() ([]*ShareVote, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.QueryContext(context.Background(), `SELECT payload FROM share_votes ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("query share_votes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*ShareVote
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan share_vote: %w", err)
		}
		var rec storedShareVote
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("decode share_vote: %w", err)
		}
		out = append(out, rec.toDomain())
	}
	return out, rows.Err()
}

// UpsertShareVote 写入或更新单条投票/拍板记录。
func (r *SQLiteRepository) UpsertShareVote(vote *ShareVote) error {
	if vote == nil || strings.TrimSpace(vote.ID) == "" {
		return fmt.Errorf("%w: share vote is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(storedShareVoteFromDomain(vote))
	if err != nil {
		return fmt.Errorf("marshal share_vote %s: %w", vote.ID, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	_, err = r.db.ExecContext(context.Background(), `
		INSERT INTO share_votes (id, share_id, item_id, voter_key_hash, device_fp_hash, role, payload, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			device_fp_hash = excluded.device_fp_hash,
			role           = excluded.role,
			payload        = excluded.payload,
			updated_at     = excluded.updated_at
	`,
		vote.ID,
		vote.ShareID,
		vote.ItemID,
		vote.VoterKeyHash,
		vote.DeviceFPHash,
		vote.Role,
		string(payload),
		vote.CreatedAt.UTC().Format(time.RFC3339Nano),
		vote.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("upsert share_vote %s: %w", vote.ID, err)
	}
	return nil
}

// LoadAllDeviceAliases 加载全部匿名设备指纹别名标注。
func (r *SQLiteRepository) LoadAllDeviceAliases() ([]*VoterDeviceAlias, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.QueryContext(context.Background(), `SELECT payload FROM voter_device_aliases ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("query voter_device_aliases: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*VoterDeviceAlias
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan voter_device_alias: %w", err)
		}
		var rec VoterDeviceAlias
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("decode voter_device_alias: %w", err)
		}
		out = append(out, &rec)
	}
	return out, rows.Err()
}

// UpsertDeviceAlias 写入或更新设备指纹别名标注。
func (r *SQLiteRepository) UpsertDeviceAlias(alias *VoterDeviceAlias) error {
	if alias == nil || strings.TrimSpace(alias.DeviceFPHash) == "" {
		return fmt.Errorf("%w: device alias is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(alias)
	if err != nil {
		return fmt.Errorf("marshal voter_device_alias: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	_, err = r.db.ExecContext(context.Background(), `
		INSERT INTO voter_device_aliases (device_fp_hash, payload, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(device_fp_hash) DO UPDATE SET
			payload    = excluded.payload,
			updated_at = excluded.updated_at
	`,
		alias.DeviceFPHash,
		string(payload),
		alias.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("upsert voter_device_alias: %w", err)
	}
	return nil
}

// DeleteDeviceAlias 删除指定设备指纹别名标注。
func (r *SQLiteRepository) DeleteDeviceAlias(deviceFPHash string) error {
	target := strings.TrimSpace(deviceFPHash)
	if target == "" {
		return fmt.Errorf("%w: device_fp_hash is empty", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	res, err := r.db.ExecContext(context.Background(), `DELETE FROM voter_device_aliases WHERE device_fp_hash = ?`, target)
	if err != nil {
		return fmt.Errorf("delete voter_device_alias: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: device alias %s", ErrNotFound, target)
	}
	return nil
}

// LoadAllShareVisits 加载全部分享访问记录（按访问时间升序）。
func (r *SQLiteRepository) LoadAllShareVisits() ([]*ShareVisit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.QueryContext(
		context.Background(),
		`SELECT id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at FROM share_visits ORDER BY visited_at ASC, id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("query share_visits: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*ShareVisit
	for rows.Next() {
		var rec ShareVisit
		var tsRaw string
		if err := rows.Scan(&rec.ID, &rec.ShareID, &rec.VisitorFPHash, &rec.UASummary, &rec.DeviceClass, &tsRaw); err != nil {
			return nil, fmt.Errorf("scan share_visit: %w", err)
		}
		if t, parseErr := time.Parse(time.RFC3339Nano, tsRaw); parseErr == nil {
			rec.VisitedAt = t.UTC()
		}
		out = append(out, &rec)
	}
	return out, rows.Err()
}

// InsertShareVisit 追加写入单条真实访客访问记录。
func (r *SQLiteRepository) InsertShareVisit(visit *ShareVisit) error {
	if visit == nil || strings.TrimSpace(visit.ID) == "" {
		return fmt.Errorf("%w: share visit is empty", ErrInvalidInput)
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	_, err := r.db.ExecContext(context.Background(), `
		INSERT INTO share_visits (id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO NOTHING
	`,
		visit.ID,
		visit.ShareID,
		visit.VisitorFPHash,
		visit.UASummary,
		visit.DeviceClass,
		visit.VisitedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("insert share_visit %s: %w", visit.ID, err)
	}
	return nil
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
