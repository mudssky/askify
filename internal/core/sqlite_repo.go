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

	"github.com/mudssky/askify/internal/storage/migrate"
	sqlitestorage "github.com/mudssky/askify/internal/storage/sqlite"
	sqlitegen "github.com/mudssky/askify/internal/storage/sqlite/generated"
)

// SQLiteRepository 基于纯 Go 零 CGO 的 modernc.org/sqlite、goose/v3 嵌入式迁移与 sqlc 生成查询
// 实现核心持久化与 FTS5 全文检索。开启 WAL 模式与 busy_timeout，支持单二进制零外部依赖部署。
type SQLiteRepository struct {
	mu     sync.Mutex
	dbPath string
	db     *sql.DB
	q      *sqlitegen.Queries
}

// NewSQLiteRepository 打开并初始化 SQLite 数据库，自动通过 goose/v3 执行嵌入式迁移。
func NewSQLiteRepository(dbPath string) (*SQLiteRepository, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		return nil, fmt.Errorf("create sqlite dir: %w", err)
	}

	seeded, err := sqlitestorage.MaterializeCoreTemplate(dbPath)
	if err != nil {
		return nil, err
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(%s)", dbPath, sqlitestorage.SynchronousPragma())
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	// 单连接串行写避免 SQLite 内部锁争用，WAL 模式下性能已足够支撑高频并发推送。
	db.SetMaxOpenConns(1)

	if !seeded {
		migFS, err := sqlitestorage.CoreMigrationsFS()
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("load sqlite migrations: %w", err)
		}
		if err := migrate.UpSQLite(context.Background(), db, migFS); err != nil {
			_ = db.Close()
			return nil, err
		}
	}

	return &SQLiteRepository{
		dbPath: dbPath,
		db:     db,
		q:      sqlitegen.New(db),
	}, nil
}

// AuthRepository 返回复用当前 SQLite 连接的多用户认证仓储。
func (r *SQLiteRepository) AuthRepository() AuthRepository {
	return &AuthStore{repo: r}
}

// Driver 返回 "sqlite"。
func (r *SQLiteRepository) Driver() string {
	return DBDriverSQLite
}

// Location 返回当前 SQLite 文件路径。
func (r *SQLiteRepository) Location() string {
	return r.dbPath
}

// LoadAll 从 SQLite 加载全量历史条目。
func (r *SQLiteRepository) LoadAll() ([]*Item, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payloads, err := r.q.ListItemPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	out := make([]*Item, 0, len(payloads))
	for _, raw := range payloads {
		var item Item
		if err := json.Unmarshal([]byte(raw), &item); err != nil || item.ID == "" {
			continue
		}
		cp := item
		out = append(out, &cp)
	}
	return out, nil
}

type sqliteChangeWriter struct {
	q  *sqlitegen.Queries
	tx *sql.Tx
}

// CommitChanges 原子提交条目、FTS 索引及相关分享记录。
func (r *SQLiteRepository) CommitChanges(changes StoreChanges) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return commitChanges(r.db, changes, func(tx *sql.Tx) changeWriter {
		return sqliteChangeWriter{q: r.q.WithTx(tx), tx: tx}
	})
}

// UpsertItem 在同一事务中原子更新 items 主表与 items_fts 全文索引表。
func (r *SQLiteRepository) UpsertItem(item *Item) error {
	return r.CommitChanges(StoreChanges{Items: []*Item{item}})
}

func (w sqliteChangeWriter) UpsertItem(item *Item) error {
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

	ctx := context.Background()
	if err := w.q.UpsertItem(ctx, sqlitegen.UpsertItemParams{
		ID:         item.ID,
		Kind:       string(item.Kind),
		Status:     string(item.Status),
		Priority:   priority,
		Project:    item.Project,
		Host:       item.Host,
		Source:     item.Source,
		Title:      item.Title,
		SearchText: searchText,
		Payload:    string(payload),
		CreatedAt:  item.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:  updatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("upsert item %s: %w", item.ID, err)
	}

	if _, err := w.tx.ExecContext(ctx, `DELETE FROM items_fts WHERE id = ?`, item.ID); err != nil {
		return fmt.Errorf("clear fts %s: %w", item.ID, err)
	}
	if _, err := w.tx.ExecContext(ctx, `INSERT INTO items_fts (id, search_text) VALUES (?, ?)`, item.ID, searchText); err != nil {
		return fmt.Errorf("insert fts %s: %w", item.ID, err)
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
	ctx := context.Background()

	if ftsExpr := buildFTSQuery(q); ftsExpr != "" {
		r.collectFTSHitsLocked(ctx, ftsExpr, hits)
	}

	tokens := strings.Fields(strings.ToLower(q))
	if len(tokens) > 0 {
		clauses := make([]string, 0, len(tokens))
		args := make([]any, 0, len(tokens))
		for _, tok := range tokens {
			clauses = append(clauses, `LOWER(search_text) LIKE ? ESCAPE '\'`)
			args = append(args, "%"+escapeLike(tok)+"%")
		}
		sqlStr := `SELECT id FROM items WHERE ` + strings.Join(clauses, ` AND `)
		if err := r.collectLikeHitsLocked(ctx, sqlStr, args, hits); err != nil {
			return nil, err
		}
	}

	return hits, nil
}

func (r *SQLiteRepository) collectFTSHitsLocked(ctx context.Context, ftsExpr string, hits map[string]bool) {
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM items_fts WHERE items_fts MATCH ?`, ftsExpr)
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
}

func (r *SQLiteRepository) collectLikeHitsLocked(ctx context.Context, sqlStr string, args []any, hits map[string]bool) error {
	rows, err := r.db.QueryContext(ctx, sqlStr, args...)
	if err != nil {
		return fmt.Errorf("search items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			hits[id] = true
		}
	}
	return rows.Err()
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

	row, err := r.q.GetUserPreferences(context.Background(), uid)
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
	updatedAt, _ := time.Parse(time.RFC3339Nano, row.UpdatedAt)
	return &UserPreferencesRecord{
		UserID:      uid,
		Exists:      true,
		Version:     row.Version,
		Preferences: json.RawMessage(row.Payload),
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

	ctx := context.Background()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin preferences tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	qtx := r.q.WithTx(tx)
	prev, err := qtx.GetUserPreferencesPayloadVersion(ctx, uid)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("read existing preferences %s: %w", uid, err)
	}

	finalObj := incomingObj
	if merge && prev.Payload != "" {
		var prevObj map[string]any
		if json.Unmarshal([]byte(prev.Payload), &prevObj) == nil && prevObj != nil {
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

	nextVersion := prev.Version + 1
	if err := qtx.UpsertUserPreferences(ctx, sqlitegen.UpsertUserPreferencesParams{
		UserID:    uid,
		Payload:   string(encoded),
		Version:   nextVersion,
		UpdatedAt: ts.Format(time.RFC3339Nano),
	}); err != nil {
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

	payloads, err := r.q.ListArtifactPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query standalone_artifacts: %w", err)
	}
	out := make([]*StandaloneArtifact, 0, len(payloads))
	for _, raw := range payloads {
		var a StandaloneArtifact
		if err := json.Unmarshal([]byte(raw), &a); err != nil || a.ID == "" {
			continue
		}
		cp := a
		out = append(out, &cp)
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
	var pinned int64
	if a.Pinned {
		pinned = 1
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.q.UpsertArtifact(context.Background(), sqlitegen.UpsertArtifactParams{
		ID:        a.ID,
		Kind:      a.Kind,
		Project:   a.Project,
		Pinned:    pinned,
		Payload:   string(payload),
		CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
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

	n, err := r.q.DeleteArtifact(context.Background(), target)
	if err != nil {
		return fmt.Errorf("delete artifact %s: %w", target, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	return nil
}

// LoadAllArtifactFolders 从 SQLite 加载全部虚拟目录记录。
func (r *SQLiteRepository) LoadAllArtifactFolders() ([]*ArtifactFolder, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.q.ListArtifactFolders(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query artifact_folders: %w", err)
	}
	out := make([]*ArtifactFolder, 0, len(rows))
	for _, row := range rows {
		ownerID, rawPath := ParseScopedFolderKey(row.Path)
		norm, err := NormalizeArtifactFolderPath(rawPath)
		if err != nil || norm == "" {
			continue
		}
		createdAt, _ := time.Parse(time.RFC3339Nano, row.CreatedAt)
		updatedAt, _ := time.Parse(time.RFC3339Nano, row.UpdatedAt)
		out = append(out, &ArtifactFolder{
			OwnerUserID: ownerID,
			Path:        norm,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		})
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

	if err := r.q.UpsertArtifactFolder(context.Background(), sqlitegen.UpsertArtifactFolderParams{
		Path:      dbKey,
		CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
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

	if err := r.q.DeleteArtifactFolder(context.Background(), dbKey); err != nil {
		return fmt.Errorf("delete artifact_folder %s: %w", dbKey, err)
	}
	return nil
}

// LoadAllNotices 从 SQLite 加载全部历史通知记录（按 last_seen_at 升序返回）。
func (r *SQLiteRepository) LoadAllNotices() ([]*Notice, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payloads, err := r.q.ListNoticePayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query notices: %w", err)
	}
	out := make([]*Notice, 0, len(payloads))
	for _, raw := range payloads {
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
	var readInt, deferredInt int64
	if n.Read {
		readInt = 1
	}
	if n.Deferred {
		deferredInt = 1
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := r.q.UpsertNotice(context.Background(), sqlitegen.UpsertNoticeParams{
		ID:         n.ID,
		Level:      string(n.Level),
		Project:    n.Project,
		Source:     n.Source,
		GroupKey:   n.GroupKey,
		Read:       readInt,
		Deferred:   deferredInt,
		Payload:    string(payload),
		CreatedAt:  n.CreatedAt.UTC().Format(time.RFC3339Nano),
		LastSeenAt: lastSeen.UTC().Format(time.RFC3339Nano),
	}); err != nil {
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

	n, err := r.q.DeleteNotice(context.Background(), target)
	if err != nil {
		return fmt.Errorf("delete notice %s: %w", target, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: notice %s", ErrNotFound, target)
	}
	return nil
}

// DeleteNotices 批量清理通知记录（readOnly=true 时仅删除已读通知）。
func (r *SQLiteRepository) DeleteNotices(readOnly bool) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var (
		affected int64
		err      error
	)
	if readOnly {
		affected, err = r.q.DeleteReadNotices(context.Background())
	} else {
		affected, err = r.q.DeleteAllNotices(context.Background())
	}
	if err != nil {
		return 0, fmt.Errorf("delete notices: %w", err)
	}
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

	ctx := context.Background()
	val, err := r.q.GetShareMeta(ctx, k)
	if err == nil {
		return val, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("query share_meta %s: %w", k, err)
	}
	if err := r.q.InsertShareMeta(ctx, sqlitegen.InsertShareMetaParams{Key: k, Value: defaultValue}); err != nil {
		return "", fmt.Errorf("insert share_meta %s: %w", k, err)
	}
	return defaultValue, nil
}

// LoadAllShareLinks 从 SQLite 加载全部分享链接记录。
func (r *SQLiteRepository) LoadAllShareLinks() ([]*ShareLink, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payloads, err := r.q.ListShareLinkPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query share_links: %w", err)
	}
	out := make([]*ShareLink, 0, len(payloads))
	for _, raw := range payloads {
		var rec storedShareLink
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("decode share_link: %w", err)
		}
		out = append(out, rec.toDomain())
	}
	return out, nil
}

// storedShareLink 负责将包含敏感内部字段（PasscodeHash/Salt，对外 JSON 已隐去）的 ShareLink 完整序列化落盘。
type storedShareLink struct {
	OwnerUserID           string          `json:"owner_user_id,omitempty"`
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
		OwnerUserID:           l.OwnerUserID,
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
		OwnerUserID:           s.OwnerUserID,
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
	r.mu.Lock()
	defer r.mu.Unlock()
	return sqliteChangeWriter{q: r.q}.UpsertShareLink(link)
}

func (w sqliteChangeWriter) UpsertShareLink(link *ShareLink) error {
	if link == nil || strings.TrimSpace(link.ID) == "" {
		return fmt.Errorf("%w: share link is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(storedShareLinkFromDomain(link))
	if err != nil {
		return fmt.Errorf("marshal share_link %s: %w", link.ID, err)
	}

	if err := w.q.UpsertShareLink(context.Background(), sqlitegen.UpsertShareLinkParams{
		ID:         link.ID,
		ShortCode:  link.ShortCode,
		TargetKind: string(link.TargetKind),
		TargetID:   link.TargetID,
		Payload:    string(payload),
		CreatedAt:  link.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:  link.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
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

	payloads, err := r.q.ListShareVotePayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query share_votes: %w", err)
	}
	out := make([]*ShareVote, 0, len(payloads))
	for _, raw := range payloads {
		var rec storedShareVote
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("decode share_vote: %w", err)
		}
		out = append(out, rec.toDomain())
	}
	return out, nil
}

// UpsertShareVote 写入或更新单条投票/拍板记录。
func (r *SQLiteRepository) UpsertShareVote(vote *ShareVote) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return sqliteChangeWriter{q: r.q}.UpsertShareVote(vote)
}

func (w sqliteChangeWriter) UpsertShareVote(vote *ShareVote) error {
	if vote == nil || strings.TrimSpace(vote.ID) == "" {
		return fmt.Errorf("%w: share vote is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(storedShareVoteFromDomain(vote))
	if err != nil {
		return fmt.Errorf("marshal share_vote %s: %w", vote.ID, err)
	}

	if err := w.q.UpsertShareVote(context.Background(), sqlitegen.UpsertShareVoteParams{
		ID:           vote.ID,
		ShareID:      vote.ShareID,
		ItemID:       vote.ItemID,
		VoterKeyHash: vote.VoterKeyHash,
		DeviceFpHash: vote.DeviceFPHash,
		Role:         vote.Role,
		Payload:      string(payload),
		CreatedAt:    vote.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:    vote.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("upsert share_vote %s: %w", vote.ID, err)
	}
	return nil
}

// LoadAllDeviceAliases 加载全部匿名设备指纹别名标注。
func (r *SQLiteRepository) LoadAllDeviceAliases() ([]*VoterDeviceAlias, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	payloads, err := r.q.ListDeviceAliasPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query voter_device_aliases: %w", err)
	}
	out := make([]*VoterDeviceAlias, 0, len(payloads))
	for _, raw := range payloads {
		var rec VoterDeviceAlias
		if err := json.Unmarshal([]byte(raw), &rec); err != nil {
			return nil, fmt.Errorf("decode voter_device_alias: %w", err)
		}
		out = append(out, &rec)
	}
	return out, nil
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

	if err := r.q.UpsertDeviceAlias(context.Background(), sqlitegen.UpsertDeviceAliasParams{
		DeviceFpHash: alias.DeviceFPHash,
		Payload:      string(payload),
		UpdatedAt:    alias.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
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

	n, err := r.q.DeleteDeviceAlias(context.Background(), target)
	if err != nil {
		return fmt.Errorf("delete voter_device_alias: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("%w: device alias %s", ErrNotFound, target)
	}
	return nil
}

// LoadAllShareVisits 加载全部分享访问记录（按访问时间升序）。
func (r *SQLiteRepository) LoadAllShareVisits() ([]*ShareVisit, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.q.ListShareVisits(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query share_visits: %w", err)
	}
	out := make([]*ShareVisit, 0, len(rows))
	for _, row := range rows {
		rec := &ShareVisit{
			ID:            row.ID,
			ShareID:       row.ShareID,
			VisitorFPHash: row.VisitorFpHash,
			UASummary:     row.UaSummary,
			DeviceClass:   row.DeviceClass,
		}
		if t, parseErr := time.Parse(time.RFC3339Nano, row.VisitedAt); parseErr == nil {
			rec.VisitedAt = t.UTC()
		}
		out = append(out, rec)
	}
	return out, nil
}

// InsertShareVisit 追加写入单条真实访客访问记录。
func (r *SQLiteRepository) InsertShareVisit(visit *ShareVisit) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return sqliteChangeWriter{q: r.q}.InsertShareVisit(visit)
}

func (w sqliteChangeWriter) InsertShareVisit(visit *ShareVisit) error {
	if visit == nil || strings.TrimSpace(visit.ID) == "" {
		return fmt.Errorf("%w: share visit is empty", ErrInvalidInput)
	}

	if err := w.q.InsertShareVisit(context.Background(), sqlitegen.InsertShareVisitParams{
		ID:            visit.ID,
		ShareID:       visit.ShareID,
		VisitorFpHash: visit.VisitorFPHash,
		UaSummary:     visit.UASummary,
		DeviceClass:   visit.DeviceClass,
		VisitedAt:     visit.VisitedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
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
