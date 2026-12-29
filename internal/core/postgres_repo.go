//go:build !nopostgres

package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mudssky/askify/internal/storage/migrate"
	pgstorage "github.com/mudssky/askify/internal/storage/postgres"
	pggen "github.com/mudssky/askify/internal/storage/postgres/generated"
)

// PostgresRepository 基于纯 Go 零 CGO 的 jackc/pgx/v5/stdlib、goose/v3 嵌入式迁移与 sqlc 生成查询
// 实现 core.Repository 契约，并使用 PostgreSQL 原生 JSONB、TIMESTAMPTZ 与 tsvector GIN 全文检索。
type PostgresRepository struct {
	dsn string
	db  *sql.DB
	q   *pggen.Queries
}

// NewPostgresRepository 连接 PostgreSQL、执行 goose/v3 嵌入式迁移并返回就绪的主库仓储实例。
func NewPostgresRepository(dsn string) (*PostgresRepository, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: postgres database url is empty", ErrInvalidInput)
	}
	db, err := sql.Open("pgx", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	migFS, err := pgstorage.MigrationsFS()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("load postgres migrations: %w", err)
	}
	if err := migrate.UpPostgres(ctx, db, migFS); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &PostgresRepository{
		dsn: trimmed,
		db:  db,
		q:   pggen.New(db),
	}, nil
}

// AuthRepository 返回复用当前 PostgreSQL 连接池的多用户认证仓储。
func (r *PostgresRepository) AuthRepository() AuthRepository {
	return &PostgresAuthStore{repo: r}
}

// DB 返回底层 *sql.DB 连接池（供工作区 PostgreSQL 仓储复用同一连接池与统一数据库）。
func (r *PostgresRepository) DB() *sql.DB {
	return r.db
}

// Driver 返回 "postgres"。
func (r *PostgresRepository) Driver() string {
	return DBDriverPostgres
}

// Location 返回已脱敏口令的 PostgreSQL 连接地址描述。
func (r *PostgresRepository) Location() string {
	return MaskDatabaseURL(r.dsn)
}

// LoadAll 从 PostgreSQL 加载全量历史条目。
func (r *PostgresRepository) LoadAll() ([]*Item, error) {
	payloads, err := r.q.ListItemPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query items: %w", err)
	}
	out := make([]*Item, 0, len(payloads))
	for _, raw := range payloads {
		var item Item
		if err := json.Unmarshal(raw, &item); err != nil || item.ID == "" {
			continue
		}
		cp := item
		out = append(out, &cp)
	}
	return out, nil
}

// CommitChanges 在同一个 PostgreSQL 事务中写入所有关联变更。
func (r *PostgresRepository) CommitChanges(changes StoreChanges) error {
	return commitChanges(r.db, changes, func(tx *sql.Tx) changeWriter {
		return &PostgresRepository{q: r.q.WithTx(tx)}
	})
}

// UpsertItem 写入或更新单条记录（search_tsv 由 PostgreSQL GENERATED STORED 列自动维护）。
func (r *PostgresRepository) UpsertItem(item *Item) error {
	if item == nil || item.ID == "" {
		return fmt.Errorf("%w: item id is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(item) //nolint:gosec // G117: Item.SessionKey is a session binding key, not a secret credential
	if err != nil {
		return fmt.Errorf("marshal item %s: %w", item.ID, err)
	}
	updatedAt := item.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = item.CreatedAt
	}
	priority := string(item.Priority)
	if priority == "" {
		priority = string(PriorityNormal)
	}

	if err := r.q.UpsertItem(context.Background(), pggen.UpsertItemParams{
		ID:         item.ID,
		Kind:       string(item.Kind),
		Status:     string(item.Status),
		Priority:   priority,
		Project:    item.Project,
		Host:       item.Host,
		Source:     item.Source,
		Title:      item.Title,
		SearchText: buildSearchText(item),
		Payload:    json.RawMessage(payload),
		CreatedAt:  item.CreatedAt.UTC(),
		UpdatedAt:  updatedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert item %s: %w", item.ID, err)
	}
	return nil
}

// SearchItemIDs 结合 PostgreSQL tsvector GIN 前缀检索与多词 ILIKE 子串匹配返回命中条目 ID 集合。
func (r *PostgresRepository) SearchItemIDs(query string) (map[string]bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}

	ctx := context.Background()
	hits := make(map[string]bool)

	if tsExpr := buildPGTSQuery(q); tsExpr != "" {
		if ids, err := r.q.SearchItemIDsByTSQuery(ctx, tsExpr); err == nil {
			for _, id := range ids {
				hits[id] = true
			}
		}
	}

	tokens := strings.Fields(strings.ToLower(q))
	if len(tokens) > 0 {
		clauses := make([]string, 0, len(tokens))
		args := make([]any, 0, len(tokens))
		for i, tok := range tokens {
			clauses = append(clauses, `search_text ILIKE $`+strconv.Itoa(i+1)+` ESCAPE '\'`)
			args = append(args, "%"+escapeLike(tok)+"%")
		}
		sqlStr := `SELECT id FROM items WHERE ` + strings.Join(clauses, ` AND `) //nolint:gosec // G202: clauses only contain fixed parameterized ILIKE placeholders ($1..$N)
		rows, err := r.db.QueryContext(ctx, sqlStr, args...)
		if err != nil {
			return nil, fmt.Errorf("search items: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				hits[id] = true
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	return hits, nil
}

func buildPGTSQuery(raw string) string {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return ""
	}
	var terms []string
	for _, f := range fields {
		var b strings.Builder
		for _, r := range f {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(unicode.ToLower(r))
			}
		}
		if b.Len() > 0 {
			terms = append(terms, b.String()+":*")
		}
	}
	return strings.Join(terms, " & ")
}

// GetUserPreferences 按 user_id 读取持久化用户偏好；若尚无记录返回 Exists=false。
func (r *PostgresRepository) GetUserPreferences(userID string) (*UserPreferencesRecord, error) {
	uid, err := NormalizePreferenceUserID(userID)
	if err != nil {
		return nil, err
	}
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
	return &UserPreferencesRecord{
		UserID:      uid,
		Exists:      true,
		Version:     row.Version,
		Preferences: append(json.RawMessage(nil), row.Payload...),
		UpdatedAt:   row.UpdatedAt.UTC(),
	}, nil
}

// UpsertUserPreferences 在事务中通过行级锁原子合并更新指定 user_id 的偏好记录并递增版本号。
func (r *PostgresRepository) UpsertUserPreferences(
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
	if merge && len(prev.Payload) > 0 {
		var prevObj map[string]any
		if json.Unmarshal(prev.Payload, &prevObj) == nil && prevObj != nil {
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
	if err := qtx.UpsertUserPreferences(ctx, pggen.UpsertUserPreferencesParams{
		UserID:    uid,
		Payload:   json.RawMessage(encoded),
		Version:   nextVersion,
		UpdatedAt: ts,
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

// LoadAllArtifacts 从 PostgreSQL 加载全部独立直推产物。
func (r *PostgresRepository) LoadAllArtifacts() ([]*StandaloneArtifact, error) {
	payloads, err := r.q.ListArtifactPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query standalone_artifacts: %w", err)
	}
	out := make([]*StandaloneArtifact, 0, len(payloads))
	for _, raw := range payloads {
		var a StandaloneArtifact
		if err := json.Unmarshal(raw, &a); err != nil || a.ID == "" {
			continue
		}
		cp := a
		out = append(out, &cp)
	}
	return out, nil
}

// UpsertArtifact 写入或更新独立直推产物记录。
func (r *PostgresRepository) UpsertArtifact(a *StandaloneArtifact) error {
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
	if err := r.q.UpsertArtifact(context.Background(), pggen.UpsertArtifactParams{
		ID:        a.ID,
		Kind:      a.Kind,
		Project:   a.Project,
		Pinned:    a.Pinned,
		Payload:   json.RawMessage(payload),
		CreatedAt: a.CreatedAt.UTC(),
		UpdatedAt: updatedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert artifact %s: %w", a.ID, err)
	}
	return nil
}

// DeleteArtifact 按 ID 删除独立产物记录。
func (r *PostgresRepository) DeleteArtifact(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	n, err := r.q.DeleteArtifact(context.Background(), target)
	if err != nil {
		return fmt.Errorf("delete artifact %s: %w", target, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	return nil
}

// LoadAllArtifactFolders 从 PostgreSQL 加载全部虚拟目录记录。
func (r *PostgresRepository) LoadAllArtifactFolders() ([]*ArtifactFolder, error) {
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
		out = append(out, &ArtifactFolder{
			OwnerUserID: ownerID,
			Path:        norm,
			CreatedAt:   row.CreatedAt.UTC(),
			UpdatedAt:   row.UpdatedAt.UTC(),
		})
	}
	return out, nil
}

// UpsertArtifactFolder 写入或更新虚拟目录记录。
func (r *PostgresRepository) UpsertArtifactFolder(f *ArtifactFolder) error {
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
	if err := r.q.UpsertArtifactFolder(context.Background(), pggen.UpsertArtifactFolderParams{
		Path:      dbKey,
		CreatedAt: createdAt.UTC(),
		UpdatedAt: updatedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert artifact_folder %s: %w", dbKey, err)
	}
	return nil
}

// DeleteArtifactFolder 按路径或作用域键删除单个虚拟目录记录（不存在时静默幂等返回 nil）。
func (r *PostgresRepository) DeleteArtifactFolder(rawPath string) error {
	ownerID, innerPath := ParseScopedFolderKey(rawPath)
	norm, err := NormalizeArtifactFolderPath(innerPath)
	if err != nil {
		return err
	}
	if norm == "" {
		return fmt.Errorf("%w: artifact folder path is empty", ErrInvalidInput)
	}
	dbKey := ScopedFolderKey(ownerID, norm)
	if err := r.q.DeleteArtifactFolder(context.Background(), dbKey); err != nil {
		return fmt.Errorf("delete artifact_folder %s: %w", dbKey, err)
	}
	return nil
}

// LoadAllNotices 从 PostgreSQL 加载全部历史通知记录（按 last_seen_at 升序返回）。
func (r *PostgresRepository) LoadAllNotices() ([]*Notice, error) {
	payloads, err := r.q.ListNoticePayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query notices: %w", err)
	}
	out := make([]*Notice, 0, len(payloads))
	for _, raw := range payloads {
		var n Notice
		if err := json.Unmarshal(raw, &n); err != nil || n.ID == "" {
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
func (r *PostgresRepository) UpsertNotice(n *Notice) error {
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
	if err := r.q.UpsertNotice(context.Background(), pggen.UpsertNoticeParams{
		ID:         n.ID,
		Level:      string(n.Level),
		Project:    n.Project,
		Source:     n.Source,
		GroupKey:   n.GroupKey,
		Read:       n.Read,
		Deferred:   n.Deferred,
		Payload:    json.RawMessage(payload),
		CreatedAt:  n.CreatedAt.UTC(),
		LastSeenAt: lastSeen.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert notice %s: %w", n.ID, err)
	}
	return nil
}

// DeleteNotice 按 ID 删除单条通知记录。
func (r *PostgresRepository) DeleteNotice(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return fmt.Errorf("%w: notice id is empty", ErrInvalidInput)
	}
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
func (r *PostgresRepository) DeleteNotices(readOnly bool) (int, error) {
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

// GetOrCreateShareMeta 读取或初始化分享模块内部元数据键值。
func (r *PostgresRepository) GetOrCreateShareMeta(key, defaultValue string) (string, error) {
	k := strings.TrimSpace(key)
	if k == "" {
		return "", fmt.Errorf("%w: share meta key is empty", ErrInvalidInput)
	}
	ctx := context.Background()
	if err := r.q.InsertShareMeta(ctx, pggen.InsertShareMetaParams{Key: k, Value: defaultValue}); err != nil {
		return "", fmt.Errorf("insert share_meta %s: %w", k, err)
	}
	val, err := r.q.GetShareMeta(ctx, k)
	if err != nil {
		return "", fmt.Errorf("query share_meta %s: %w", k, err)
	}
	return val, nil
}

// LoadAllShareLinks 从 PostgreSQL 加载全部分享链接记录。
func (r *PostgresRepository) LoadAllShareLinks() ([]*ShareLink, error) {
	payloads, err := r.q.ListShareLinkPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query share_links: %w", err)
	}
	out := make([]*ShareLink, 0, len(payloads))
	for _, raw := range payloads {
		var rec storedShareLink
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("decode share_link: %w", err)
		}
		out = append(out, rec.toDomain())
	}
	return out, nil
}

// UpsertShareLink 原子写入或更新单条分享链接。
func (r *PostgresRepository) UpsertShareLink(link *ShareLink) error {
	if link == nil || strings.TrimSpace(link.ID) == "" {
		return fmt.Errorf("%w: share link is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(storedShareLinkFromDomain(link))
	if err != nil {
		return fmt.Errorf("marshal share_link %s: %w", link.ID, err)
	}
	if err := r.q.UpsertShareLink(context.Background(), pggen.UpsertShareLinkParams{
		ID:         link.ID,
		ShortCode:  link.ShortCode,
		TargetKind: string(link.TargetKind),
		TargetID:   link.TargetID,
		Payload:    json.RawMessage(payload),
		CreatedAt:  link.CreatedAt.UTC(),
		UpdatedAt:  link.UpdatedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert share_link %s: %w", link.ID, err)
	}
	return nil
}

// LoadAllShareVotes 加载全部公开投票与拍板记录。
func (r *PostgresRepository) LoadAllShareVotes() ([]*ShareVote, error) {
	payloads, err := r.q.ListShareVotePayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query share_votes: %w", err)
	}
	out := make([]*ShareVote, 0, len(payloads))
	for _, raw := range payloads {
		var rec storedShareVote
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("decode share_vote: %w", err)
		}
		out = append(out, rec.toDomain())
	}
	return out, nil
}

// UpsertShareVote 写入或更新单条投票/拍板记录。
func (r *PostgresRepository) UpsertShareVote(vote *ShareVote) error {
	if vote == nil || strings.TrimSpace(vote.ID) == "" {
		return fmt.Errorf("%w: share vote is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(storedShareVoteFromDomain(vote))
	if err != nil {
		return fmt.Errorf("marshal share_vote %s: %w", vote.ID, err)
	}
	if err := r.q.UpsertShareVote(context.Background(), pggen.UpsertShareVoteParams{
		ID:           vote.ID,
		ShareID:      vote.ShareID,
		ItemID:       vote.ItemID,
		VoterKeyHash: vote.VoterKeyHash,
		DeviceFpHash: vote.DeviceFPHash,
		Role:         vote.Role,
		Payload:      json.RawMessage(payload),
		CreatedAt:    vote.CreatedAt.UTC(),
		UpdatedAt:    vote.UpdatedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert share_vote %s: %w", vote.ID, err)
	}
	return nil
}

// LoadAllDeviceAliases 加载全部匿名设备指纹别名标注。
func (r *PostgresRepository) LoadAllDeviceAliases() ([]*VoterDeviceAlias, error) {
	payloads, err := r.q.ListDeviceAliasPayloads(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query voter_device_aliases: %w", err)
	}
	out := make([]*VoterDeviceAlias, 0, len(payloads))
	for _, raw := range payloads {
		var rec VoterDeviceAlias
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil, fmt.Errorf("decode voter_device_alias: %w", err)
		}
		out = append(out, &rec)
	}
	return out, nil
}

// UpsertDeviceAlias 写入或更新设备指纹别名标注。
func (r *PostgresRepository) UpsertDeviceAlias(alias *VoterDeviceAlias) error {
	if alias == nil || strings.TrimSpace(alias.DeviceFPHash) == "" {
		return fmt.Errorf("%w: device alias is empty", ErrInvalidInput)
	}
	payload, err := json.Marshal(alias)
	if err != nil {
		return fmt.Errorf("marshal voter_device_alias: %w", err)
	}
	if err := r.q.UpsertDeviceAlias(context.Background(), pggen.UpsertDeviceAliasParams{
		DeviceFpHash: alias.DeviceFPHash,
		Payload:      json.RawMessage(payload),
		UpdatedAt:    alias.UpdatedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("upsert voter_device_alias: %w", err)
	}
	return nil
}

// DeleteDeviceAlias 删除指定设备指纹别名标注。
func (r *PostgresRepository) DeleteDeviceAlias(deviceFPHash string) error {
	target := strings.TrimSpace(deviceFPHash)
	if target == "" {
		return fmt.Errorf("%w: device_fp_hash is empty", ErrInvalidInput)
	}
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
func (r *PostgresRepository) LoadAllShareVisits() ([]*ShareVisit, error) {
	rows, err := r.q.ListShareVisits(context.Background())
	if err != nil {
		return nil, fmt.Errorf("query share_visits: %w", err)
	}
	out := make([]*ShareVisit, 0, len(rows))
	for _, row := range rows {
		out = append(out, &ShareVisit{
			ID:            row.ID,
			ShareID:       row.ShareID,
			VisitorFPHash: row.VisitorFpHash,
			UASummary:     row.UaSummary,
			DeviceClass:   row.DeviceClass,
			VisitedAt:     row.VisitedAt.UTC(),
		})
	}
	return out, nil
}

// InsertShareVisit 追加写入单条真实访客访问记录。
func (r *PostgresRepository) InsertShareVisit(visit *ShareVisit) error {
	if visit == nil || strings.TrimSpace(visit.ID) == "" {
		return fmt.Errorf("%w: share visit is empty", ErrInvalidInput)
	}
	if err := r.q.InsertShareVisit(context.Background(), pggen.InsertShareVisitParams{
		ID:            visit.ID,
		ShareID:       visit.ShareID,
		VisitorFpHash: visit.VisitorFPHash,
		UaSummary:     visit.UASummary,
		DeviceClass:   visit.DeviceClass,
		VisitedAt:     visit.VisitedAt.UTC(),
	}); err != nil {
		return fmt.Errorf("insert share_visit %s: %w", visit.ID, err)
	}
	return nil
}

// Close 关闭 PostgreSQL 连接池。
func (r *PostgresRepository) Close() error {
	if r.db == nil {
		return nil
	}
	err := r.db.Close()
	r.db = nil
	return err
}
