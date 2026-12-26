//go:build !nopostgres

package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/storage/migrate"
	pgstorage "github.com/mudssky/askify/internal/storage/postgres"
	pggen "github.com/mudssky/askify/internal/storage/postgres/generated"
)

// PostgresStore 基于 PostgreSQL（jackc/pgx/v5/stdlib + goose/v3 + sqlc pggen）实现 workspace.Repository。
type PostgresStore struct {
	location string
	db       *sql.DB
	ownsDB   bool
	q        *pggen.Queries
}

var _ Repository = (*PostgresStore)(nil)

// NewPostgresStore 打开独立的 PostgreSQL 连接池并执行 goose/v3 嵌入式迁移。
func NewPostgresStore(dsn string) (*PostgresStore, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: postgres database url is empty", ErrInvalidInput)
	}
	db, err := sql.Open("pgx", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open workspace postgres: %w", err)
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping workspace postgres: %w", err)
	}
	migFS, err := pgstorage.MigrationsFS()
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("load workspace postgres migrations: %w", err)
	}
	if err := migrate.UpPostgres(ctx, db, migFS); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &PostgresStore{
		location: core.MaskDatabaseURL(trimmed),
		db:       db,
		ownsDB:   true,
		q:        pggen.New(db),
	}, nil
}

// NewPostgresStoreWithDB 复用外部已初始化迁移的 PostgreSQL *sql.DB 连接池（Close 时不关闭外部连接池）。
func NewPostgresStoreWithDB(db *sql.DB, location string) (*PostgresStore, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: postgres db is nil", ErrInvalidInput)
	}
	return &PostgresStore{
		location: location,
		db:       db,
		ownsDB:   false,
		q:        pggen.New(db),
	}, nil
}

// Driver 返回 "postgres"。
func (s *PostgresStore) Driver() string {
	return core.DBDriverPostgres
}

// Location 返回脱敏后的 PostgreSQL 连接位置描述。
func (s *PostgresStore) Location() string {
	return s.location
}

// Close 若拥有独立连接池则关闭，复用主库连接池时静默返回 nil。
func (s *PostgresStore) Close() error {
	if s == nil || s.db == nil || !s.ownsDB {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

// ResolveWorkspaceID 按显式 ID / 已有 ID / 归一化 repo_key 解析规范工作区 ID。
func (s *PostgresStore) ResolveWorkspaceID(preferredID, repoKey string, explicitID bool) (string, bool, error) {
	return s.resolveWorkspaceID(context.Background(), s.q, preferredID, repoKey, explicitID)
}

func (s *PostgresStore) resolveWorkspaceID(
	ctx context.Context,
	q *pggen.Queries,
	preferredID, rawRepoKey string,
	explicitID bool,
) (string, bool, error) {
	pref := strings.TrimSpace(preferredID)
	repoKey := SanitizeRepoKey(rawRepoKey)

	if pref != "" {
		existingRepoKey, err := q.GetWorkspaceRepoKey(ctx, pref)
		if err == nil {
			if explicitID || repoKey == "" || existingRepoKey == "" || existingRepoKey == repoKey {
				return pref, true, nil
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return "", false, err
		}
		if explicitID {
			return pref, false, nil
		}
	}

	if repoKey != "" {
		matchedID, err := q.FindWorkspaceIDByRepoKey(ctx, repoKey)
		if err == nil && matchedID != "" {
			return matchedID, true, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", false, err
		}
	}
	return pref, false, nil
}

// LoadFileState 加载某个工作区上次同步记录的文件指纹表。
func (s *PostgresStore) LoadFileState(workspaceID string) (map[string]FileStateEntry, error) {
	rows, err := s.q.LoadFileStates(context.Background(), workspaceID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]FileStateEntry, len(rows))
	for _, r := range rows {
		out[fileStateKey(r.FileKind, r.RelPath)] = FileStateEntry{
			FileKind:    r.FileKind,
			RelPath:     r.RelPath,
			SizeBytes:   r.SizeBytes,
			MtimeNs:     r.MtimeNs,
			ContentHash: r.ContentHash,
		}
	}
	return out, nil
}

// GetHashes 返回工作区的文件内容哈希映射。
func (s *PostgresStore) GetHashes(workspaceID string) (*WorkspaceHashes, error) {
	return s.GetHashesWithRepoKey(workspaceID, "", false)
}

// GetHashesWithRepoKey 支持结合 repo_key 归一化定位已合并的工作区并返回其哈希映射。
func (s *PostgresStore) GetHashesWithRepoKey(workspaceID, repoKey string, explicitID bool) (*WorkspaceHashes, error) {
	ctx := context.Background()
	resolvedID, exists, err := s.resolveWorkspaceID(ctx, s.q, workspaceID, repoKey, explicitID)
	if err != nil {
		return nil, err
	}
	hashes := map[string]string{}
	var evCount int
	if exists {
		rows, err := s.q.LoadFileHashes(ctx, resolvedID)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			hashes[fileStateKey(r.FileKind, r.RelPath)] = r.ContentHash
		}
		if n, err := s.q.CountWorkspaceEvents(ctx, resolvedID); err == nil {
			evCount = int(n)
		}
	}
	return &WorkspaceHashes{
		WorkspaceID: resolvedID,
		Exists:      exists,
		Hashes:      hashes,
		EventCount:  evCount,
	}, nil
}

// ClaimLegacyBuiltinWorkspaces 将历史未归属的内置工作区迁移认领给首个管理员。
func (s *PostgresStore) ClaimLegacyBuiltinWorkspaces(adminUserID string) error {
	uid := strings.TrimSpace(adminUserID)
	if uid == "" || uid == "default" {
		return nil
	}
	return s.q.ClaimLegacyBuiltinWorkspaces(context.Background(), uid)
}

// CountWorkspaces 返回当前已同步工作区总数。
func (s *PostgresStore) CountWorkspaces() int {
	n, _ := s.q.CountWorkspaces(context.Background())
	return int(n)
}

func (s *PostgresStore) getWorkspace(ctx context.Context, workspaceID string) (*WorkspaceSummary, error) {
	row, err := s.q.GetWorkspaceByID(ctx, strings.TrimSpace(workspaceID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrWorkspaceNotFound
		}
		return nil, err
	}
	return &WorkspaceSummary{
		ID:           row.ID,
		OwnerUserID:  row.OwnerUserID,
		Name:         row.Name,
		Description:  row.Description,
		RelPath:      row.RelPath,
		RepoKey:      row.RepoKey,
		Kind:         FrameworkKind(row.Kind),
		DataDirName:  row.DataDirName,
		SourceHost:   row.SourceHost,
		SourceMode:   row.SourceMode,
		LastSyncedAt: row.LastSyncedAt,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
	}, nil
}

// ListWorkspaces 返回 PostgreSQL 中全部已同步工作区的摘要列表。
func (s *PostgresStore) ListWorkspaces() ([]WorkspaceSummary, error) {
	ctx := context.Background()
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			w.id, w.owner_user_id, w.name, w.description, w.rel_path, w.repo_key, w.kind, w.data_dir_name, w.source_host, w.source_mode, w.last_synced_at, w.created_at, w.updated_at,
			(SELECT COUNT(*) FROM ws_tasks t WHERE t.workspace_id = w.id AND t.archived = FALSE) AS active_tasks,
			(SELECT COUNT(*) FROM ws_tasks t WHERE t.workspace_id = w.id AND t.archived = TRUE) AS archived_tasks,
			(SELECT COUNT(*) FROM ws_specs sp WHERE sp.workspace_id = w.id) AS spec_count,
			(
				(SELECT COUNT(*) FROM ws_roadmaps r WHERE r.workspace_id = w.id) +
				CASE WHEN (LOWER(COALESCE(w.kind, '')) IN ('gitlab', 'gitea', 'github') OR LOWER(COALESCE(w.source_mode, '')) = 'external')
				     AND EXISTS (SELECT 1 FROM ws_tasks t WHERE t.workspace_id = w.id AND TRIM(t.milestone) <> '')
				THEN 1 ELSE 0 END
			) AS roadmap_count,
			(SELECT COUNT(*) FROM ws_events e WHERE e.workspace_id = w.id) AS event_count
		FROM ws_workspaces w
		ORDER BY CASE WHEN w.rel_path = '.' THEN 0 ELSE 1 END, w.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []WorkspaceSummary{}
	for rows.Next() {
		var ws WorkspaceSummary
		var kindStr string
		if err := rows.Scan(
			&ws.ID, &ws.OwnerUserID, &ws.Name, &ws.Description, &ws.RelPath, &ws.RepoKey, &kindStr, &ws.DataDirName,
			&ws.SourceHost, &ws.SourceMode, &ws.LastSyncedAt, &ws.CreatedAt, &ws.UpdatedAt,
			&ws.ActiveTasks, &ws.ArchivedTasks, &ws.SpecCount, &ws.RoadmapCount, &ws.EventCount,
		); err != nil {
			return nil, err
		}
		ws.Kind = FrameworkKind(kindStr)
		ws.HasTasks = ws.ActiveTasks > 0 || ws.ArchivedTasks > 0
		ws.HasSpecs = ws.SpecCount > 0
		ws.HasRoadmaps = ws.RoadmapCount > 0
		ws.HasTelemetry = ws.EventCount > 0
		out = append(out, ws)
	}
	return out, rows.Err()
}

// DeleteWorkspace 删除单个工作区及其全部投影数据。
func (s *PostgresStore) DeleteWorkspace(workspaceID string) (bool, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" || isAggregateWorkspacesID(id) {
		return false, nil
	}
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	var existed int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ws_workspaces WHERE id = $1`, id).Scan(&existed); err != nil {
		return false, err
	}
	if existed == 0 {
		return false, nil
	}
	if err := deleteWorkspaceTablesPG(ctx, tx, id); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func deleteWorkspaceTablesPG(ctx context.Context, tx *sql.Tx, id string) error {
	queries := []string{
		`DELETE FROM ws_file_state WHERE workspace_id = $1`,
		`DELETE FROM ws_docs WHERE workspace_id = $1`,
		`DELETE FROM ws_roadmaps WHERE workspace_id = $1`,
		`DELETE FROM ws_specs WHERE workspace_id = $1`,
		`DELETE FROM ws_tasks WHERE workspace_id = $1`,
		`DELETE FROM ws_events WHERE workspace_id = $1`,
		`DELETE FROM ws_workspaces WHERE id = $1`,
	}
	for _, q := range queries {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// PruneArchivedTasks 清理指定工作区的已归档任务与关联文档。
func (s *PostgresStore) PruneArchivedTasks(workspaceID, olderThanDate string) (int, int, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" || isAggregateWorkspacesID(id) {
		return 0, 0, nil
	}
	cutoff := strings.TrimSpace(olderThanDate)
	ctx := context.Background()

	relDirs, err := s.queryTaskRelDirs(ctx, id, cutoff)
	if err != nil || len(relDirs) == 0 {
		return 0, 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	deletedTasks, deletedDocs, err := deletePrunedTaskRelDirsPG(ctx, tx, id, relDirs)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return deletedTasks, deletedDocs, nil
}

const (
	pgDocKindTask      = "task"
	pgFileKindTaskJSON = "task_json"
	pgStatusCompleted  = "completed"
)

func (s *PostgresStore) queryTaskRelDirs(ctx context.Context, workspaceID, cutoff string) ([]string, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if cutoff != "" {
		rows, err = s.db.QueryContext(ctx,
			`SELECT rel_dir FROM ws_tasks WHERE workspace_id = $1 AND archived = TRUE AND SUBSTR(COALESCE(NULLIF(completed_at, ''), NULLIF(updated_at, ''), created_at), 1, 10) < $2`,
			workspaceID, cutoff,
		)
	} else {
		rows, err = s.db.QueryContext(ctx,
			`SELECT rel_dir FROM ws_tasks WHERE workspace_id = $1 AND archived = TRUE`,
			workspaceID,
		)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var dirs []string
	for rows.Next() {
		var rd string
		if rows.Scan(&rd) == nil && rd != "" {
			dirs = append(dirs, rd)
		}
	}
	return dirs, rows.Err()
}

func deletePrunedTaskRelDirsPG(ctx context.Context, tx *sql.Tx, id string, relDirs []string) (int, int, error) {
	deletedTasks := 0
	deletedDocs := 0
	for _, rd := range relDirs {
		res, err := tx.ExecContext(ctx, `DELETE FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`, id, rd)
		if err != nil {
			return 0, 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			deletedTasks += int(n)
		}
		docRes, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'task' AND task_rel_dir = $2`, id, rd)
		if err != nil {
			return 0, 0, err
		}
		if n, _ := docRes.RowsAffected(); n > 0 {
			deletedDocs += int(n)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_json' AND rel_path = $2`, id, rd); err != nil {
			return 0, 0, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_doc' AND rel_path LIKE $2`, id, rd+"/%"); err != nil {
			return 0, 0, err
		}
	}
	return deletedTasks, deletedDocs, nil
}

// PruneLocalWorkspaces 清理在本地挂载扫描中已移除的工作区记录。
func (s *PostgresStore) PruneLocalWorkspaces(activeLocalIDs map[string]bool) ([]string, error) {
	ctx := context.Background()
	stale, err := s.findStaleLocalWorkspaceIDs(ctx, activeLocalIDs)
	if err != nil || len(stale) == 0 {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	for _, id := range stale {
		if err := deleteWorkspaceTablesPG(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return stale, nil
}

func (s *PostgresStore) findStaleLocalWorkspaceIDs(ctx context.Context, activeLocalIDs map[string]bool) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM ws_workspaces WHERE source_mode = 'local'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil && !activeLocalIDs[id] {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

type pgSyncState struct {
	wsID                   string
	kind                   string
	incomingHost           string
	sourceMode             string
	syncedAt               string
	incomingByDirName      map[string]pgIncomingDirMeta
	skippedDeletedTaskDirs map[string]bool
	skippedTaskRelDirs     map[string]bool
	skippedTaskDocs        map[string]bool
	extraChangedWS         map[string]bool
}

type pgIncomingDirMeta struct {
	maxMtimeNs int64
	hasArchive bool
}

// ApplySync 在单事务内将一次增量同步批次原子写入 PostgreSQL（含 repo_key 合并与跨机防回退护栏）。
func (s *PostgresStore) ApplySync(payload SyncPayload, now time.Time) (SyncResult, error) {
	var res SyncResult
	preferredID := strings.TrimSpace(payload.Workspace.ID)
	if preferredID == "" {
		return res, errors.New("sync payload workspace.id is empty")
	}
	repoKey := SanitizeRepoKey(payload.Workspace.RepoKey)
	incomingHost := strings.TrimSpace(payload.Workspace.SourceHost)
	syncedAt := now.UTC().Format(time.RFC3339)

	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	wsID, existed, err := s.prepareSyncWorkspacePG(ctx, tx, preferredID, repoKey, payload.Workspace, incomingHost, syncedAt)
	if err != nil {
		return res, err
	}
	if !existed {
		res.WorkspacesCreated = 1
	}

	st := &pgSyncState{
		wsID:                   wsID,
		kind:                   firstNonEmpty(string(payload.Workspace.Kind), string(FrameworkFernFlow)),
		incomingHost:           incomingHost,
		sourceMode:             firstNonEmpty(strings.TrimSpace(payload.Workspace.SourceMode), "local"),
		syncedAt:               syncedAt,
		incomingByDirName:      buildIncomingDirMetaPG(payload.UpsertTasks),
		skippedDeletedTaskDirs: map[string]bool{},
		skippedTaskRelDirs:     map[string]bool{},
		skippedTaskDocs:        map[string]bool{},
		extraChangedWS:         map[string]bool{},
	}

	if err := applySyncBatchPG(ctx, tx, st, payload, &res); err != nil {
		return res, err
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.WorkspacesSynced = 1
	if res.HasChanges() {
		res.ChangedWorkspaceIDs = collectChangedWorkspacesPG(wsID, st.extraChangedWS)
	}
	return res, nil
}

func (s *PostgresStore) prepareSyncWorkspacePG(
	ctx context.Context,
	tx *sql.Tx,
	preferredID, repoKey string,
	meta SyncWorkspaceMeta,
	incomingHost, syncedAt string,
) (string, bool, error) {
	wsID, existed, err := s.resolveWorkspaceID(ctx, s.q.WithTx(tx), preferredID, repoKey, meta.ExplicitID)
	if err != nil {
		return "", false, err
	}
	if wsID == "" {
		wsID = preferredID
	}
	if existed {
		var existingKind, existingMode string
		if err := tx.QueryRowContext(ctx, `SELECT kind, source_mode FROM ws_workspaces WHERE id = $1`, wsID).Scan(&existingKind, &existingMode); err == nil {
			if strings.EqualFold(existingKind, string(FrameworkBuiltin)) || strings.EqualFold(existingMode, "builtin") {
				return "", false, fmt.Errorf("workspace %q is a builtin workspace and cannot be overwritten by sync", wsID)
			}
		}
	}
	kind := firstNonEmpty(string(meta.Kind), string(FrameworkFernFlow))
	if err := upsertSyncWorkspacePG(ctx, tx, meta, wsID, repoKey, kind, incomingHost, syncedAt, existed && wsID != preferredID); err != nil {
		return "", false, err
	}
	return wsID, existed, nil
}

func applySyncBatchPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, payload SyncPayload, res *SyncResult) error {
	if err := applySyncDeletesPG(ctx, tx, st, payload, res); err != nil {
		return err
	}
	if err := applySyncTasksPG(ctx, tx, st, payload.UpsertTasks, res); err != nil {
		return err
	}
	if err := applySyncSpecsPG(ctx, tx, st.wsID, payload.UpsertSpecs, res); err != nil {
		return err
	}
	if err := applySyncRoadmapsPG(ctx, tx, st.wsID, payload.UpsertRoadmaps, res); err != nil {
		return err
	}
	if err := applySyncDocsPG(ctx, tx, st, payload.UpsertDocs, res); err != nil {
		return err
	}
	if err := applySyncEventsPG(ctx, tx, st.wsID, payload.UpsertEvents, res); err != nil {
		return err
	}
	return applySyncFileStatesPG(ctx, tx, st, payload.UpsertFileStates)
}

func collectChangedWorkspacesPG(wsID string, extraChangedWS map[string]bool) []string {
	changed := []string{wsID}
	if len(extraChangedWS) == 0 {
		return changed
	}
	extra := make([]string, 0, len(extraChangedWS))
	for id := range extraChangedWS {
		extra = append(extra, id)
	}
	sort.Strings(extra)
	return append(changed, extra...)
}

func buildIncomingDirMetaPG(tasks []SyncTaskRecord) map[string]pgIncomingDirMeta {
	out := make(map[string]pgIncomingDirMeta, len(tasks))
	for _, rec := range tasks {
		dirName := strings.TrimSpace(rec.Task.DirName)
		if dirName == "" && strings.TrimSpace(rec.Task.RelDir) != "" {
			dirName = filepath.Base(strings.TrimSpace(rec.Task.RelDir))
		}
		if dirName == "" {
			continue
		}
		meta := out[dirName]
		if rec.MtimeNs > meta.maxMtimeNs {
			meta.maxMtimeNs = rec.MtimeNs
		}
		if rec.Task.Archived {
			meta.hasArchive = true
		}
		out[dirName] = meta
	}
	return out
}

func upsertSyncWorkspacePG(
	ctx context.Context,
	tx *sql.Tx,
	meta SyncWorkspaceMeta,
	wsID, repoKey, kind, incomingHost, syncedAt string,
	mergedByRepoKey bool,
) error {
	sourceMode := firstNonEmpty(strings.TrimSpace(meta.SourceMode), "local")
	wsName := firstNonEmpty(strings.TrimSpace(meta.Name), wsID)
	dataDirName := firstNonEmpty(strings.TrimSpace(meta.DataDirName), ".fernflow")

	if mergedByRepoKey {
		_, err := tx.ExecContext(ctx, `
			UPDATE ws_workspaces
			SET repo_key = CASE WHEN $1 <> '' THEN $1 ELSE repo_key END,
				kind = $2,
				data_dir_name = $3,
				source_host = CASE WHEN $4 <> '' THEN $4 ELSE source_host END,
				source_mode = $5,
				last_synced_at = $6
			WHERE id = $7
		`, repoKey, kind, dataDirName, incomingHost, sourceMode, syncedAt, wsID)
		if err != nil {
			return fmt.Errorf("merge workspace %s: %w", wsID, err)
		}
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO ws_workspaces (id, name, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT(id) DO UPDATE SET
			name = EXCLUDED.name,
			rel_path = EXCLUDED.rel_path,
			repo_key = CASE WHEN EXCLUDED.repo_key <> '' THEN EXCLUDED.repo_key ELSE ws_workspaces.repo_key END,
			kind = EXCLUDED.kind,
			data_dir_name = EXCLUDED.data_dir_name,
			source_host = CASE WHEN EXCLUDED.source_host <> '' THEN EXCLUDED.source_host ELSE ws_workspaces.source_host END,
			source_mode = EXCLUDED.source_mode,
			last_synced_at = EXCLUDED.last_synced_at
	`, wsID, wsName, meta.RelPath, repoKey, kind, dataDirName, incomingHost, sourceMode, syncedAt)
	if err != nil {
		return fmt.Errorf("upsert workspace %s: %w", wsID, err)
	}
	return nil
}

func applySyncDeletesPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, payload SyncPayload, res *SyncResult) error {
	if err := applyDeletedTaskDirsPG(ctx, tx, st, payload.DeletedTaskDirs, res); err != nil {
		return err
	}
	if err := applyDeletedExternalIDsPG(ctx, tx, st, payload.DeletedExternalIDs, res); err != nil {
		return err
	}
	if err := applyDeletedMiscPG(ctx, tx, st, payload, res); err != nil {
		return err
	}
	return nil
}

func applyDeletedTaskDirsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, deletedDirs []string, res *SyncResult) error {
	for _, relDir := range deletedDirs {
		var (
			existingHost    string
			existingArch    bool
			existingDirName string
			existingMtime   int64
		)
		err := tx.QueryRowContext(ctx,
			`SELECT source_host, archived, dir_name, mtime_ns FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`,
			st.wsID, relDir,
		).Scan(&existingHost, &existingArch, &existingDirName, &existingMtime)
		if errors.Is(err, sql.ErrNoRows) {
			_, _ = tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_json' AND rel_path = $2`, st.wsID, relDir)
			continue
		}
		if err != nil {
			return err
		}
		allowDelete := true
		if isCrossHostSync(existingHost, st.incomingHost, st.sourceMode) {
			repl, hasRepl := st.incomingByDirName[existingDirName]
			if !hasRepl || (existingMtime > 0 && repl.maxMtimeNs > 0 && repl.maxMtimeNs < existingMtime) {
				allowDelete = false
			}
		}
		if !allowDelete {
			st.skippedDeletedTaskDirs[relDir] = true
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`, st.wsID, relDir); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_json' AND rel_path = $2`, st.wsID, relDir); err != nil {
			return err
		}
		res.TasksDeleted++
	}
	return nil
}

type pgExternalDeleteTarget struct {
	wsID   string
	relDir string
}

func queryExternalDeleteTargetsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, extID string) ([]pgExternalDeleteTarget, error) {
	var (
		rows *sql.Rows
		qErr error
	)
	if st.incomingHost != "" {
		rows, qErr = tx.QueryContext(ctx, `
			SELECT t.workspace_id, t.rel_dir
			FROM ws_tasks t
			JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE LOWER(t.external_id) = LOWER($1)
			  AND LOWER(w.kind) = LOWER($2)
			  AND LOWER(w.source_host) = LOWER($3)
		`, extID, st.kind, st.incomingHost)
	} else {
		rows, qErr = tx.QueryContext(ctx, `
			SELECT t.workspace_id, t.rel_dir
			FROM ws_tasks t
			JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE LOWER(t.external_id) = LOWER($1)
			  AND LOWER(w.kind) = LOWER($2)
		`, extID, st.kind)
	}
	if qErr != nil {
		return nil, qErr
	}
	defer func() { _ = rows.Close() }()
	var out []pgExternalDeleteTarget
	for rows.Next() {
		var dt pgExternalDeleteTarget
		if scanErr := rows.Scan(&dt.wsID, &dt.relDir); scanErr != nil {
			return nil, scanErr
		}
		out = append(out, dt)
	}
	return out, rows.Err()
}

func deleteExternalTargetPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, dt pgExternalDeleteTarget, res *SyncResult) error {
	execRes, err := tx.ExecContext(ctx, `DELETE FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`, dt.wsID, dt.relDir)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_json' AND rel_path = $2`, dt.wsID, dt.relDir); err != nil {
		return err
	}
	docRes, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'task' AND task_rel_dir = $2`, dt.wsID, dt.relDir)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_doc' AND rel_path LIKE $2`, dt.wsID, dt.relDir+"/%"); err != nil {
		return err
	}
	if n, _ := execRes.RowsAffected(); n > 0 {
		res.TasksDeleted += int(n)
		if dt.wsID != st.wsID {
			st.extraChangedWS[dt.wsID] = true
		}
	}
	if dn, _ := docRes.RowsAffected(); dn > 0 {
		res.DocsDeleted += int(dn)
	}
	return nil
}

func applyDeletedExternalIDsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, extIDs []string, res *SyncResult) error {
	for _, rawExtID := range extIDs {
		extID := strings.TrimSpace(rawExtID)
		if extID == "" {
			continue
		}
		targets, err := queryExternalDeleteTargetsPG(ctx, tx, st, extID)
		if err != nil {
			return err
		}
		for _, dt := range targets {
			if err := deleteExternalTargetPG(ctx, tx, st, dt, res); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyDeletedMiscPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, payload SyncPayload, res *SyncResult) error {
	if err := applyDeletedSpecsAndDocsPG(ctx, tx, st, payload, res); err != nil {
		return err
	}
	return applyDeletedRoadmapsAndEventsPG(ctx, tx, st, payload, res)
}

func applyDeletedSpecsAndDocsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, payload SyncPayload, res *SyncResult) error {
	for _, relPath := range payload.DeletedSpecPaths {
		execRes, err := tx.ExecContext(ctx, `DELETE FROM ws_specs WHERE workspace_id = $1 AND rel_path = $2`, st.wsID, relPath)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'spec_doc' AND rel_path = $2`, st.wsID, relPath); err != nil {
			return err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.SpecsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedTaskDocs {
		if isDocUnderSkippedDir(relPath, st.skippedDeletedTaskDirs) {
			continue
		}
		execRes, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'task' AND rel_path = $2`, st.wsID, relPath)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_doc' AND rel_path = $2`, st.wsID, relPath); err != nil {
			return err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.DocsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedSpecDocs {
		execRes, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'spec' AND rel_path = $2`, st.wsID, relPath)
		if err != nil {
			return err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.DocsDeleted += int(n)
		}
	}
	return nil
}

func applyDeletedRoadmapsAndEventsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, payload SyncPayload, res *SyncResult) error {
	for _, rmKey := range payload.DeletedRoadmapIDs {
		execRes, err := tx.ExecContext(ctx, `DELETE FROM ws_roadmaps WHERE workspace_id = $1 AND (id = $2 OR slug = $2)`, st.wsID, rmKey)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'roadmap_json' AND rel_path = $2`, st.wsID, rmKey); err != nil {
			return err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.RoadmapsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedRoadmapDocs {
		execRes, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'roadmap' AND rel_path = $2`, st.wsID, relPath)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'roadmap_doc' AND rel_path = $2`, st.wsID, relPath); err != nil {
			return err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.DocsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedEventFiles {
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'event_file' AND rel_path = $2`, st.wsID, relPath); err != nil {
			return err
		}
	}
	return nil
}

type pgTwinRow struct {
	relDir     string
	archived   bool
	sourceHost string
	mtimeNs    int64
}

func applySyncTasksPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, tasks []SyncTaskRecord, res *SyncResult) error {
	if len(tasks) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO ws_tasks (
			workspace_id, rel_dir, dir_name, archived, archive_month,
			id, name, title, description, status, priority, scope,
			author, assignee, roadmap, milestone, checkpoint, labels_json,
			parent, repos_json, branch, source_kind, external_id, external_url,
			created_at, updated_at, completed_at, docs_json,
			source_host, content_hash, mtime_ns
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18::jsonb, $19, $20::jsonb, $21, $22, $23, $24, $25, $26, $27, $28::jsonb, $29, $30, $31)
		ON CONFLICT(workspace_id, rel_dir) DO UPDATE SET
			dir_name = EXCLUDED.dir_name,
			archived = EXCLUDED.archived,
			archive_month = EXCLUDED.archive_month,
			id = EXCLUDED.id,
			name = EXCLUDED.name,
			title = EXCLUDED.title,
			description = EXCLUDED.description,
			status = EXCLUDED.status,
			priority = EXCLUDED.priority,
			scope = EXCLUDED.scope,
			author = EXCLUDED.author,
			assignee = EXCLUDED.assignee,
			roadmap = EXCLUDED.roadmap,
			milestone = EXCLUDED.milestone,
			checkpoint = EXCLUDED.checkpoint,
			labels_json = EXCLUDED.labels_json,
			parent = EXCLUDED.parent,
			repos_json = EXCLUDED.repos_json,
			branch = EXCLUDED.branch,
			source_kind = EXCLUDED.source_kind,
			external_id = EXCLUDED.external_id,
			external_url = EXCLUDED.external_url,
			created_at = EXCLUDED.created_at,
			updated_at = EXCLUDED.updated_at,
			completed_at = EXCLUDED.completed_at,
			docs_json = EXCLUDED.docs_json,
			source_host = CASE WHEN EXCLUDED.source_host <> '' THEN EXCLUDED.source_host ELSE ws_tasks.source_host END,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()

	for _, rec := range tasks {
		if err := applySingleSyncTaskPG(ctx, tx, stmt, st, rec, res); err != nil {
			return err
		}
	}
	return nil
}

func applySingleSyncTaskPG(ctx context.Context, tx *sql.Tx, stmt *sql.Stmt, st *pgSyncState, rec SyncTaskRecord, res *SyncResult) error {
	t := rec.Task
	relDir := firstNonEmpty(strings.TrimSpace(t.RelDir), strings.TrimSpace(t.DirName))
	dirName := strings.TrimSpace(t.DirName)
	if dirName == "" && relDir != "" {
		dirName = filepath.Base(relDir)
	}

	var existingHost string
	var existingMtime int64
	err := tx.QueryRowContext(ctx,
		`SELECT source_host, mtime_ns FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`,
		st.wsID, relDir,
	).Scan(&existingHost, &existingMtime)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && isCrossHostSync(existingHost, st.incomingHost, st.sourceMode) && rec.MtimeNs > 0 && existingMtime > 0 && rec.MtimeNs < existingMtime {
		st.skippedTaskRelDirs[relDir] = true
		return nil
	}

	skip, twinsToRemove, err := resolveTaskTwinsPG(ctx, tx, st, dirName, relDir, t.Archived, rec.MtimeNs)
	if err != nil {
		return err
	}
	if skip {
		st.skippedTaskRelDirs[relDir] = true
		return nil
	}
	for _, oldRelDir := range twinsToRemove {
		execRes, delErr := tx.ExecContext(ctx, `DELETE FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`, st.wsID, oldRelDir)
		if delErr != nil {
			return delErr
		}
		if _, delErr := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_json' AND rel_path = $2`, st.wsID, oldRelDir); delErr != nil {
			return delErr
		}
		if _, delErr := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'task' AND task_rel_dir = $2`, st.wsID, oldRelDir); delErr != nil {
			return delErr
		}
		if _, delErr := tx.ExecContext(ctx, `DELETE FROM ws_file_state WHERE workspace_id = $1 AND file_kind = 'task_doc' AND rel_path LIKE $2`, st.wsID, oldRelDir+"/%"); delErr != nil {
			return delErr
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.TasksDeleted += int(n)
		}
	}

	taskHost := firstNonEmpty(st.incomingHost, strings.TrimSpace(t.SourceHost))
	sourceKind := firstNonEmpty(strings.ToLower(strings.TrimSpace(t.SourceKind)), strings.ToLower(st.kind))
	updatedAt := firstNonEmpty(strings.TrimSpace(t.UpdatedAt), t.CompletedAt, t.CreatedAt)
	if updatedAt == "" && rec.MtimeNs > 0 {
		updatedAt = time.Unix(0, rec.MtimeNs).UTC().Format(time.RFC3339)
	}
	if _, err := stmt.ExecContext(ctx,
		st.wsID, relDir, dirName, t.Archived, t.ArchiveMonth,
		t.ID, t.Name, t.Title, t.Description, t.Status, t.Priority, t.Scope,
		strings.TrimSpace(t.Author), strings.TrimSpace(t.Assignee),
		strings.TrimSpace(t.Roadmap), strings.TrimSpace(t.Milestone), strings.TrimSpace(t.Checkpoint), marshalStringSliceJSON(t.Labels),
		t.Parent, marshalStringSliceJSON(t.Repos), t.Branch, sourceKind, strings.TrimSpace(t.ExternalID), strings.TrimSpace(t.ExternalURL),
		t.CreatedAt, updatedAt, t.CompletedAt, marshalStringSliceJSON(t.Docs),
		taskHost, rec.ContentHash, rec.MtimeNs,
	); err != nil {
		return err
	}
	res.TasksUpserted++
	return nil
}

func resolveTaskTwinsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, dirName, relDir string, archived bool, mtimeNs int64) (bool, []string, error) {
	if dirName == "" {
		return false, nil, nil
	}
	rows, err := tx.QueryContext(ctx,
		`SELECT rel_dir, archived, source_host, mtime_ns FROM ws_tasks WHERE workspace_id = $1 AND dir_name = $2 AND rel_dir <> $3`,
		st.wsID, dirName, relDir,
	)
	if err != nil {
		return false, nil, err
	}
	defer func() { _ = rows.Close() }()
	var twins []pgTwinRow
	for rows.Next() {
		var tr pgTwinRow
		if scanErr := rows.Scan(&tr.relDir, &tr.archived, &tr.sourceHost, &tr.mtimeNs); scanErr != nil {
			return false, nil, scanErr
		}
		twins = append(twins, tr)
	}
	if err := rows.Err(); err != nil {
		return false, nil, err
	}
	var toRemove []string
	for _, tw := range twins {
		if !archived && tw.archived {
			if isCrossHostSync(tw.sourceHost, st.incomingHost, st.sourceMode) && (mtimeNs == 0 || tw.mtimeNs >= mtimeNs) {
				return true, nil, nil
			}
			toRemove = append(toRemove, tw.relDir)
		} else if archived && !tw.archived {
			if !isCrossHostSync(tw.sourceHost, st.incomingHost, st.sourceMode) || mtimeNs == 0 || tw.mtimeNs == 0 || mtimeNs >= tw.mtimeNs {
				toRemove = append(toRemove, tw.relDir)
			} else {
				return true, nil, nil
			}
		}
	}
	return false, toRemove, nil
}

func applySyncSpecsPG(ctx context.Context, tx *sql.Tx, wsID string, specs []SyncSpecRecord, res *SyncResult) error {
	if len(specs) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO ws_specs (
			workspace_id, rel_path, title, status, scope, repos_json, last_verified,
			has_frontmatter, legacy_format, size_bytes, line_count,
			oversized, template_stub, unverified, stale, issues_json,
			content_hash, mtime_ns
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16::jsonb, $17, $18)
		ON CONFLICT(workspace_id, rel_path) DO UPDATE SET
			title = EXCLUDED.title,
			status = EXCLUDED.status,
			scope = EXCLUDED.scope,
			repos_json = EXCLUDED.repos_json,
			last_verified = EXCLUDED.last_verified,
			has_frontmatter = EXCLUDED.has_frontmatter,
			legacy_format = EXCLUDED.legacy_format,
			size_bytes = EXCLUDED.size_bytes,
			line_count = EXCLUDED.line_count,
			oversized = EXCLUDED.oversized,
			template_stub = EXCLUDED.template_stub,
			unverified = EXCLUDED.unverified,
			stale = EXCLUDED.stale,
			issues_json = EXCLUDED.issues_json,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, rec := range specs {
		sp := rec.Spec
		if _, err := stmt.ExecContext(ctx,
			wsID, sp.RelPath, sp.Title, sp.Status, sp.Scope,
			marshalStringSliceJSON(sp.Repos), sp.LastVerified,
			sp.HasFrontmatter, sp.LegacyFormat,
			sp.SizeBytes, sp.LineCount,
			sp.Oversized, sp.TemplateStub, sp.Unverified, sp.Stale,
			marshalStringSliceJSON(sp.Issues),
			rec.ContentHash, rec.MtimeNs,
		); err != nil {
			return err
		}
		res.SpecsUpserted++
	}
	return nil
}

func applySyncRoadmapsPG(ctx context.Context, tx *sql.Tx, wsID string, roadmaps []SyncRoadmapRecord, res *SyncResult) error {
	if len(roadmaps) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO ws_roadmaps (
			workspace_id, id, slug, title, description, status, scope,
			naming, checkpoint_policy, created_at, external_ref_json,
			doc_path, doc_summary, milestones_json, content_hash, mtime_ns
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15, $16)
		ON CONFLICT(workspace_id, id) DO UPDATE SET
			slug = EXCLUDED.slug,
			title = EXCLUDED.title,
			description = EXCLUDED.description,
			status = EXCLUDED.status,
			scope = EXCLUDED.scope,
			naming = EXCLUDED.naming,
			checkpoint_policy = EXCLUDED.checkpoint_policy,
			created_at = EXCLUDED.created_at,
			external_ref_json = EXCLUDED.external_ref_json,
			doc_path = EXCLUDED.doc_path,
			doc_summary = EXCLUDED.doc_summary,
			milestones_json = EXCLUDED.milestones_json,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, rec := range roadmaps {
		rm := rec.Roadmap
		rmID := firstNonEmpty(rm.ID, rm.Slug)
		if rmID == "" {
			continue
		}
		extRefJSON := ""
		if rm.ExternalRef != nil {
			if b, mErr := json.Marshal(rm.ExternalRef); mErr == nil {
				extRefJSON = string(b)
			}
		}
		msClean := make([]RoadmapMilestone, 0, len(rm.Milestones))
		for _, ms := range rm.Milestones {
			msc := ms
			msc.ResolvedTasks = nil
			msc.MissingTasks = nil
			msc.Status = ""
			msc.IsBaseline = false
			msc.TotalTasks = 0
			msc.CompletedTasks = 0
			msc.InProgressTasks = 0
			msc.ArchivedTasks = 0
			msClean = append(msClean, msc)
		}
		msBytes, mErr := json.Marshal(msClean)
		if mErr != nil {
			msBytes = []byte("[]")
		}
		if _, err := stmt.ExecContext(ctx,
			wsID, rmID, firstNonEmpty(rm.Slug, rmID), firstNonEmpty(rm.Title, rmID), rm.Description,
			firstNonEmpty(rm.Status, "active"), rm.Scope,
			firstNonEmpty(rm.Naming, "custom"), firstNonEmpty(rm.CheckpointPolicy, "milestone"),
			rm.CreatedAt, extRefJSON, rm.DocPath, rm.DocSummary, string(msBytes),
			rec.ContentHash, rec.MtimeNs,
		); err != nil {
			return err
		}
		res.RoadmapsUpserted++
	}
	return nil
}

func applySyncDocsPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, docs []SyncedDoc, res *SyncResult) error {
	if len(docs) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO ws_docs (
			workspace_id, kind, rel_path, task_rel_dir, title, content,
			size_bytes, content_hash, mtime_ns, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT(workspace_id, kind, rel_path) DO UPDATE SET
			task_rel_dir = EXCLUDED.task_rel_dir,
			title = EXCLUDED.title,
			content = EXCLUDED.content,
			size_bytes = EXCLUDED.size_bytes,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns,
			updated_at = EXCLUDED.updated_at
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, doc := range docs {
		if doc.Kind == pgDocKindTask && (st.skippedTaskRelDirs[doc.TaskRelDir] || isDocUnderSkippedDir(doc.RelPath, st.skippedTaskRelDirs)) {
			st.skippedTaskDocs[doc.RelPath] = true
			continue
		}
		if _, err := stmt.ExecContext(ctx,
			st.wsID, doc.Kind, doc.RelPath, doc.TaskRelDir, doc.Title, doc.Content,
			doc.SizeBytes, doc.ContentHash, doc.MtimeNs, st.syncedAt,
		); err != nil {
			return err
		}
		res.DocsUpserted++
	}
	return nil
}

func applySyncEventsPG(ctx context.Context, tx *sql.Tx, wsID string, events []TelemetryEvent, res *SyncResult) error {
	if len(events) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO ws_events (
			workspace_id, event_id, ts, action, subaction, duration_ms,
			ok, exit_code, error_type, error_code, host, cwd_rel, scope,
			repos_json, task_id, args_json, payload_json
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb, $15, $16::jsonb, $17::jsonb)
		ON CONFLICT(workspace_id, event_id) DO NOTHING
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, ev := range events {
		evID := strings.TrimSpace(ev.EventID)
		if evID == "" {
			evID = fmt.Sprintf("%s-%s-%s", ev.Timestamp, ev.Action, ev.Subaction)
		}
		payloadBytes := []byte("{}")
		if ev.Payload != nil {
			if b, mErr := json.Marshal(ev.Payload); mErr == nil {
				payloadBytes = b
			}
		}
		execRes, err := stmt.ExecContext(ctx,
			wsID, evID, ev.Timestamp, ev.Action, ev.Subaction, ev.DurationMs,
			ev.OK, ev.ExitCode, ev.ErrorType, ev.ErrorCode, ev.Host, ev.CwdRel, ev.Scope,
			marshalStringSliceJSON(ev.Repos), ev.TaskID, marshalStringSliceJSON(ev.ArgsSummary), string(payloadBytes),
		)
		if err != nil {
			return err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.EventsInserted += int(n)
		}
	}
	return nil
}

func applySyncFileStatesPG(ctx context.Context, tx *sql.Tx, st *pgSyncState, states []FileStateEntry) error {
	if len(states) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO ws_file_state (workspace_id, file_kind, rel_path, size_bytes, mtime_ns, content_hash)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT(workspace_id, file_kind, rel_path) DO UPDATE SET
			size_bytes = EXCLUDED.size_bytes,
			mtime_ns = EXCLUDED.mtime_ns,
			content_hash = EXCLUDED.content_hash
	`)
	if err != nil {
		return err
	}
	defer func() { _ = stmt.Close() }()
	for _, fs := range states {
		if fs.FileKind == pgFileKindTaskJSON && st.skippedTaskRelDirs[fs.RelPath] {
			continue
		}
		if fs.FileKind == "task_doc" && (st.skippedTaskDocs[fs.RelPath] || isDocUnderSkippedDir(fs.RelPath, st.skippedTaskRelDirs)) {
			continue
		}
		if _, err := stmt.ExecContext(ctx, st.wsID, fs.FileKind, fs.RelPath, fs.SizeBytes, fs.MtimeNs, fs.ContentHash); err != nil {
			return err
		}
	}
	return nil
}

// Overview 从 PostgreSQL 读取单个工作区或聚合视角的完整观测快照。
func (s *PostgresStore) Overview(workspaceID string, days int, now time.Time) (*Overview, error) {
	ctx := context.Background()
	ws, err := s.resolveOverviewHeader(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if days < 0 {
		days = 90
	}
	activeTasks, err := s.queryTasks(ctx, workspaceID, false)
	if err != nil {
		return nil, err
	}
	months, archivedCount, err := s.queryArchiveMonths(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	tree, stats := buildTaskTreeAndStats(activeTasks, archivedCount)
	stats.ArchiveMonths = months

	events, err := s.queryAllEvents(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	telemetry := computeTelemetryReport(events, days, now)

	specs, err := s.querySpecReport(ctx, workspaceID, events)
	if err != nil {
		return nil, err
	}
	roadmaps, err := s.queryRoadmaps(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	ws.ActiveTasks = stats.Active
	ws.ArchivedTasks = stats.Archived
	ws.SpecCount = specs.Summary.Total
	ws.RoadmapCount = len(roadmaps)
	ws.EventCount = len(events)
	ws.HasTasks = stats.Active > 0 || stats.Archived > 0
	ws.HasSpecs = specs.Summary.Total > 0
	ws.HasRoadmaps = len(roadmaps) > 0
	ws.HasTelemetry = len(events) > 0

	if tree == nil {
		tree = []*TaskNode{}
	}
	if activeTasks == nil {
		activeTasks = []*TaskNode{}
	}
	if roadmaps == nil {
		roadmaps = []Roadmap{}
	}
	return &Overview{
		Workspace: *ws,
		TaskStats: stats,
		TaskTree:  tree,
		Tasks:     activeTasks,
		Roadmaps:  roadmaps,
		Specs:     specs,
		Telemetry: telemetry,
	}, nil
}

func (s *PostgresStore) resolveOverviewHeader(ctx context.Context, workspaceID string) (*WorkspaceSummary, error) {
	allMode := isAllWorkspacesID(workspaceID)
	builtinMode := isBuiltinWorkspacesID(workspaceID)
	localMode := isLocalWorkspacesID(workspaceID)
	externalMode := isExternalWorkspacesID(workspaceID)
	if !allMode && !builtinMode && !localMode && !externalMode {
		return s.getWorkspace(ctx, workspaceID)
	}
	countSQL := `SELECT COUNT(*) FROM ws_workspaces w`
	switch {
	case builtinMode:
		countSQL += ` WHERE ` + builtinWorkspaceFilterCond
	case localMode:
		countSQL += ` WHERE ` + localWorkspaceFilterCond
	case externalMode:
		countSQL += ` WHERE ` + externalWorkspaceFilterCond
	}
	var wsCount int
	if err := s.db.QueryRowContext(ctx, countSQL).Scan(&wsCount); err != nil {
		return nil, err
	}
	wsID := AllWorkspacesID
	wsName := "全部工作区"
	wsKind := FrameworkHybrid
	dataDir := fmt.Sprintf("%d 个工作区", wsCount)
	switch {
	case builtinMode:
		wsID = BuiltinWorkspacesID
		wsName = "全部内置项目"
		wsKind = FrameworkBuiltin
		dataDir = fmt.Sprintf("%d 个内置项目", wsCount)
	case localMode:
		wsID = LocalWorkspacesID
		wsName = "全部本地工作区"
	case externalMode:
		wsID = ExternalWorkspacesID
		wsName = "全部外部 Issues"
		dataDir = fmt.Sprintf("%d 个数据源", wsCount)
	}
	return &WorkspaceSummary{
		ID:          wsID,
		Name:        wsName,
		Kind:        wsKind,
		DataDirName: dataDir,
		SourceMode:  "aggregate",
	}, nil
}

// Roadmaps 返回指定工作区（或聚合视角）的全部本地/内置路线图与外部 Milestone 自动投影。
func (s *PostgresStore) Roadmaps(workspaceID string) ([]Roadmap, error) {
	ctx := context.Background()
	if !isAggregateWorkspacesID(workspaceID) {
		if _, err := s.getWorkspace(ctx, workspaceID); err != nil {
			return nil, err
		}
	}
	return s.queryRoadmaps(ctx, workspaceID)
}

type pgArgBuilder struct {
	args []any
}

func (b *pgArgBuilder) add(v any) string {
	b.args = append(b.args, v)
	return "$" + strconv.Itoa(len(b.args))
}

func (b *pgArgBuilder) addMany(vals []string) string {
	phs := make([]string, len(vals))
	for i, v := range vals {
		phs[i] = b.add(v)
	}
	return strings.Join(phs, ", ")
}

func appendTimeBoundFilterPG(where *[]string, ab *pgArgBuilder, timeExpr, raw string, isSince bool) {
	bound := strings.TrimSpace(raw)
	if bound == "" {
		return
	}
	op := ">="
	dateFill := "T23:59:59Z"
	if !isSince {
		op = "<="
		dateFill = "T00:00:00Z"
	}
	if len(bound) == 10 {
		if _, err := time.Parse("2006-01-02", bound); err == nil {
			*where = append(*where, fmt.Sprintf("(%s <> '' AND SUBSTR(%s, 1, 10) %s %s)", timeExpr, timeExpr, op, ab.add(bound)))
			return
		}
	}
	if parsed, err := time.Parse(time.RFC3339Nano, bound); err == nil {
		norm := parsed.UTC().Format(time.RFC3339)
		*where = append(*where, fmt.Sprintf("(%s <> '' AND (CASE WHEN LENGTH(%s) = 10 THEN %s || '%s' ELSE %s END) %s %s)", timeExpr, timeExpr, timeExpr, dateFill, timeExpr, op, ab.add(norm)))
	}
}

// ListTasks 从 PostgreSQL 按多维筛选条件、排序与分页检索任务列表。
func (s *PostgresStore) ListTasks(workspaceID string, filter TaskFilter) (*TaskListResult, error) {
	ctx := context.Background()
	if !isAggregateWorkspacesID(workspaceID) {
		if _, err := s.getWorkspace(ctx, workspaceID); err != nil {
			return nil, err
		}
	}
	months, _, err := s.queryArchiveMonths(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	ab := &pgArgBuilder{}
	whereSQL := strings.Join(buildTaskFilterWherePG(workspaceID, filter, ab), " AND ")
	dedupAggregate := isAllWorkspacesID(workspaceID) || isExternalWorkspacesID(workspaceID)
	rankedCTE := buildTaskRankedCTEPG(isExternalWorkspacesID(workspaceID))

	total, err := s.countFilteredTasksPG(ctx, dedupAggregate, rankedCTE, whereSQL, ab.args)
	if err != nil {
		return nil, err
	}
	tasks, err := s.queryFilteredTasksPG(ctx, dedupAggregate, rankedCTE, whereSQL, resolveTaskOrderSQLPG(filter.Sort), filter, ab)
	if err != nil {
		return nil, err
	}
	return &TaskListResult{
		Tasks:  tasks,
		Months: months,
		Total:  total,
		Count:  len(tasks),
	}, nil
}

func buildTaskRankedCTEPG(externalMode bool) string {
	dedupScopeWhere := ""
	if externalMode {
		dedupScopeWhere = "WHERE (" + externalWorkspaceFilterCond + ")"
	}
	return `
		WITH ranked AS (
			SELECT t.workspace_id, t.rel_dir,
			       ROW_NUMBER() OVER (
			         PARTITION BY ` + taskDedupKeyExpr + `
			         ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.archived DESC, t.workspace_id ASC
			       ) AS rn
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			` + dedupScopeWhere + `
		)`
}

func resolveTaskOrderSQLPG(sortKey string) string {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "updated_desc":
		return `ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.dir_name DESC`
	case "created_desc":
		return `ORDER BY t.created_at DESC, t.dir_name DESC`
	case "priority":
		return `ORDER BY CASE UPPER(t.priority) WHEN 'P0' THEN 0 WHEN 'P1' THEN 1 WHEN 'P2' THEN 2 WHEN 'P3' THEN 3 ELSE 4 END ASC, ` + effectiveUpdatedExpr + ` DESC, t.dir_name DESC`
	default:
		return `ORDER BY t.archived ASC, t.archive_month DESC, ` + effectiveUpdatedExpr + ` DESC, t.created_at DESC, t.dir_name DESC`
	}
}

func (s *PostgresStore) countFilteredTasksPG(ctx context.Context, dedupAggregate bool, rankedCTE, whereSQL string, args []any) (int, error) {
	var total int
	var sqlStr string
	if dedupAggregate {
		sqlStr = rankedCTE + `
			SELECT COUNT(*)
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1 AND ` + whereSQL
	} else {
		sqlStr = "SELECT COUNT(*) FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE " + whereSQL
	}
	if err := s.db.QueryRowContext(ctx, sqlStr, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func (s *PostgresStore) queryFilteredTasksPG(
	ctx context.Context,
	dedupAggregate bool,
	rankedCTE, whereSQL, orderSQL string,
	filter TaskFilter,
	ab *pgArgBuilder,
) ([]*TaskNode, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	limitPH := ab.add(limit)
	offsetPH := ab.add(max(filter.Offset, 0))

	var querySQL string
	if dedupAggregate {
		querySQL = rankedCTE + `
			SELECT ` + taskSelectColumns + `
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1 AND ` + whereSQL + ` ` + orderSQL + ` LIMIT ` + limitPH + ` OFFSET ` + offsetPH
	} else {
		querySQL = `SELECT ` + taskSelectColumns + `
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE ` + whereSQL + ` ` + orderSQL + ` LIMIT ` + limitPH + ` OFFSET ` + offsetPH
	}
	rows, err := s.db.QueryContext(ctx, querySQL, ab.args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	tasks := []*TaskNode{}
	for rows.Next() {
		node, scanErr := scanTaskRowPG(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		tasks = append(tasks, node)
	}
	return tasks, rows.Err()
}

func buildTaskFilterWherePG(workspaceID string, filter TaskFilter, ab *pgArgBuilder) []string {
	where := []string{"1 = 1"}
	switch {
	case isBuiltinWorkspacesID(workspaceID):
		where = append(where, "("+builtinWorkspaceFilterCond+")")
	case isLocalWorkspacesID(workspaceID):
		where = append(where, "("+localWorkspaceFilterCond+")")
	case isExternalWorkspacesID(workspaceID):
		where = append(where, "("+externalWorkspaceFilterCond+")")
	case !isAllWorkspacesID(workspaceID):
		where = append(where, "t.workspace_id = "+ab.add(workspaceID))
	}

	if filter.Archived != nil {
		where = append(where, "t.archived = "+ab.add(*filter.Archived))
	}
	if m := strings.TrimSpace(filter.Month); m != "" && !strings.EqualFold(m, "all") {
		where = append(where, "t.archive_month = "+ab.add(m))
	}

	rawStatuses := append([]string(nil), filter.Statuses...)
	if st := strings.TrimSpace(filter.Status); st != "" && !strings.EqualFold(st, "all") {
		rawStatuses = append(rawStatuses, st)
	}
	if statuses := normalizeFilterValues(rawStatuses, false); len(statuses) > 0 {
		where = append(where, fmt.Sprintf("LOWER(t.status) IN (%s)", ab.addMany(statuses)))
	}
	if sources := normalizeFilterValues(filter.Sources, false); len(sources) > 0 {
		where = append(where, fmt.Sprintf("LOWER(COALESCE(NULLIF(t.source_kind, ''), w.kind, '')) IN (%s)", ab.addMany(sources)))
	}
	appendPriorityFilterPG(&where, ab, filter.Priorities)
	if labels := normalizeFilterValues(filter.Labels, false); len(labels) > 0 {
		where = append(where, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM jsonb_array_elements_text(t.labels_json) AS elem WHERE LOWER(elem) IN (%s))",
			ab.addMany(labels),
		))
	}
	appendAssigneeFilterPG(&where, ab, filter.Assignees)
	if repos := normalizeFilterValues(filter.Repos, false); len(repos) > 0 {
		ph1 := ab.addMany(repos)
		ph2 := ab.addMany(repos)
		ph3 := ab.addMany(repos)
		where = append(where, fmt.Sprintf(
			`(EXISTS (SELECT 1 FROM jsonb_array_elements_text(t.repos_json) AS elem WHERE LOWER(TRIM(elem)) IN (%s)) OR (STRPOS(t.external_id, '#') > 1 AND LOWER(TRIM(SUBSTRING(t.external_id FROM 1 FOR STRPOS(t.external_id, '#') - 1))) IN (%s)) OR (jsonb_array_length(t.repos_json) = 0 AND STRPOS(t.external_id, '#') <= 1 AND %s AND LOWER(TRIM(COALESCE(w.name, ''))) IN (%s)))`,
			ph1, ph2, localWorkspaceFilterCond, ph3,
		))
	}
	if milestones := normalizeFilterValues(filter.Milestones, false); len(milestones) > 0 {
		where = append(where, fmt.Sprintf("LOWER(TRIM(t.milestone)) IN (%s)", ab.addMany(milestones)))
	}

	timeExpr := effectiveUpdatedExpr
	switch strings.ToLower(strings.TrimSpace(filter.TimeField)) {
	case "created_at":
		timeExpr = "t.created_at"
	case "completed_at":
		timeExpr = "t.completed_at"
	}
	appendTimeBoundFilterPG(&where, ab, timeExpr, filter.Since, true)
	appendTimeBoundFilterPG(&where, ab, timeExpr, filter.Until, false)

	if q := strings.TrimSpace(filter.Query); q != "" {
		ph := ab.add("%" + strings.ToLower(q) + "%")
		where = append(where, fmt.Sprintf(`(
			t.title ILIKE %[1]s OR
			t.description ILIKE %[1]s OR
			t.dir_name ILIKE %[1]s OR
			t.id ILIKE %[1]s OR
			t.external_id ILIKE %[1]s OR
			t.scope ILIKE %[1]s OR
			t.author ILIKE %[1]s OR
			t.assignee ILIKE %[1]s OR
			t.milestone ILIKE %[1]s OR
			t.labels_json::text ILIKE %[1]s OR
			t.repos_json::text ILIKE %[1]s OR
			COALESCE(w.name, t.workspace_id) ILIKE %[1]s OR
			t.workspace_id ILIKE %[1]s OR
			EXISTS (
				SELECT 1 FROM ws_docs d
				WHERE d.workspace_id = t.workspace_id
				  AND d.kind = 'task'
				  AND d.task_rel_dir = t.rel_dir
				  AND d.content ILIKE %[1]s
			)
		)`, ph))
	}
	return where
}

func appendPriorityFilterPG(where *[]string, ab *pgArgBuilder, rawPriorities []string) {
	priorities := normalizeFilterValues(rawPriorities, true)
	if len(priorities) == 0 {
		return
	}
	var pConds, named []string
	for _, p := range priorities {
		if p == "NONE" {
			pConds = append(pConds, "TRIM(t.priority) = ''")
		} else {
			named = append(named, p)
		}
	}
	if len(named) > 0 {
		pConds = append(pConds, fmt.Sprintf("UPPER(t.priority) IN (%s)", ab.addMany(named)))
	}
	if len(pConds) > 0 {
		*where = append(*where, "("+strings.Join(pConds, " OR ")+")")
	}
}

func appendAssigneeFilterPG(where *[]string, ab *pgArgBuilder, rawAssignees []string) {
	assignees := normalizeFilterValues(rawAssignees, false)
	if len(assignees) == 0 {
		return
	}
	var aConds, named []string
	for _, a := range assignees {
		if a == UnassignedFilterValue {
			aConds = append(aConds, "TRIM(t.assignee) = ''")
		} else {
			named = append(named, a)
		}
	}
	if len(named) > 0 {
		aConds = append(aConds, fmt.Sprintf("LOWER(TRIM(t.assignee)) IN (%s)", ab.addMany(named)))
	}
	if len(aConds) > 0 {
		*where = append(*where, "("+strings.Join(aConds, " OR ")+")")
	}
}

// ListEvents 从 PostgreSQL 查询脱敏调用事件列表。
func (s *PostgresStore) ListEvents(workspaceID string, filter EventFilter, now time.Time) ([]TelemetryEvent, int, error) {
	ctx := context.Background()
	if !isAggregateWorkspacesID(workspaceID) {
		if _, err := s.getWorkspace(ctx, workspaceID); err != nil {
			return nil, 0, err
		}
	}
	all, err := s.queryAllEvents(ctx, workspaceID)
	if err != nil {
		return nil, 0, err
	}
	filtered := filterTelemetryEvents(all, filter, now)
	total := len(filtered)
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := max(filter.Offset, 0)
	if offset >= len(filtered) {
		filtered = []TelemetryEvent{}
	} else {
		end := min(offset+limit, len(filtered))
		filtered = filtered[offset:end]
	}
	if filtered == nil {
		filtered = []TelemetryEvent{}
	}
	return filtered, total, nil
}

// ReadDocument 从 PostgreSQL 安全读取已同步的 Markdown 正文。
func (s *PostgresStore) ReadDocument(workspaceID, kind, relPath string) (*DocResponse, error) {
	normKind, normPath, err := validateDocQuery(kind, relPath)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if _, err := s.getWorkspace(ctx, workspaceID); err != nil {
		return nil, err
	}
	row, err := s.q.GetDocument(ctx, pggen.GetDocumentParams{
		WorkspaceID: workspaceID,
		Kind:        normKind,
		RelPath:     normPath,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return &DocResponse{
		WorkspaceID: workspaceID,
		Kind:        normKind,
		RelPath:     normPath,
		Title:       row.Title,
		Content:     row.Content,
		SizeBytes:   row.SizeBytes,
	}, nil
}

func (s *PostgresStore) queryTasks(ctx context.Context, workspaceID string, archived bool) ([]*TaskNode, error) {
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case isAllWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			WITH ranked AS (
				SELECT t.workspace_id, t.rel_dir,
				       ROW_NUMBER() OVER (
				         PARTITION BY `+taskDedupKeyExpr+`
				         ORDER BY `+effectiveUpdatedExpr+` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			)
			SELECT `+taskSelectColumns+`
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1 AND t.archived = $1`, archived)
	case isExternalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			WITH ranked AS (
				SELECT t.workspace_id, t.rel_dir,
				       ROW_NUMBER() OVER (
				         PARTITION BY `+taskDedupKeyExpr+`
				         ORDER BY `+effectiveUpdatedExpr+` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE (`+externalWorkspaceFilterCond+`)
			)
			SELECT `+taskSelectColumns+`
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1 AND t.archived = $1`, archived)
	case isBuiltinWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx,
			`SELECT `+taskSelectColumns+` FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE t.archived = $1 AND (`+builtinWorkspaceFilterCond+`)`, archived)
	case isLocalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx,
			`SELECT `+taskSelectColumns+` FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE t.archived = $1 AND (`+localWorkspaceFilterCond+`)`, archived)
	default:
		rows, err = s.db.QueryContext(ctx,
			`SELECT `+taskSelectColumns+` FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE t.workspace_id = $1 AND t.archived = $2`, workspaceID, archived)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	tasks := []*TaskNode{}
	for rows.Next() {
		node, scanErr := scanTaskRowPG(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		tasks = append(tasks, node)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(tasks, func(i, j int) bool {
		if tasks[i].Status != tasks[j].Status {
			return statusRank(tasks[i].Status) < statusRank(tasks[j].Status)
		}
		if tasks[i].Priority != tasks[j].Priority {
			return priorityRank(tasks[i].Priority) < priorityRank(tasks[j].Priority)
		}
		if tasks[i].CreatedAt != tasks[j].CreatedAt {
			return tasks[i].CreatedAt > tasks[j].CreatedAt
		}
		if tasks[i].WorkspaceName != tasks[j].WorkspaceName {
			return tasks[i].WorkspaceName < tasks[j].WorkspaceName
		}
		return tasks[i].DirName < tasks[j].DirName
	})
	return tasks, nil
}

func (s *PostgresStore) queryArchiveMonths(ctx context.Context, workspaceID string) ([]ArchiveMonthStat, int, error) {
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case isAllWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			WITH dedup AS (
				SELECT t.archive_month, t.archived,
				       ROW_NUMBER() OVER (
				         PARTITION BY `+taskDedupKeyExpr+`
				         ORDER BY `+effectiveUpdatedExpr+` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			)
			SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
			FROM dedup
			WHERE rn = 1 AND archived = TRUE
			GROUP BY m
			ORDER BY m DESC`)
	case isExternalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			WITH dedup AS (
				SELECT t.archive_month, t.archived,
				       ROW_NUMBER() OVER (
				         PARTITION BY `+taskDedupKeyExpr+`
				         ORDER BY `+effectiveUpdatedExpr+` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE (`+externalWorkspaceFilterCond+`)
			)
			SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
			FROM dedup
			WHERE rn = 1 AND archived = TRUE
			GROUP BY m
			ORDER BY m DESC`)
	case isBuiltinWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			SELECT CASE WHEN t.archive_month = '' THEN '未分组' ELSE t.archive_month END AS m, COUNT(*)
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.archived = TRUE AND (`+builtinWorkspaceFilterCond+`)
			GROUP BY m
			ORDER BY m DESC`)
	case isLocalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			SELECT CASE WHEN t.archive_month = '' THEN '未分组' ELSE t.archive_month END AS m, COUNT(*)
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.archived = TRUE AND (`+localWorkspaceFilterCond+`)
			GROUP BY m
			ORDER BY m DESC`)
	default:
		rows, err = s.db.QueryContext(ctx, `
			SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
			FROM ws_tasks
			WHERE workspace_id = $1 AND archived = TRUE
			GROUP BY m
			ORDER BY m DESC`, workspaceID)
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	months := []ArchiveMonthStat{}
	total := 0
	for rows.Next() {
		var st ArchiveMonthStat
		if err := rows.Scan(&st.Month, &st.Count); err != nil {
			return nil, 0, err
		}
		months = append(months, st)
		total += st.Count
	}
	return months, total, rows.Err()
}

func (s *PostgresStore) queryAllEvents(ctx context.Context, workspaceID string) ([]TelemetryEvent, error) {
	if isExternalWorkspacesID(workspaceID) || isBuiltinWorkspacesID(workspaceID) {
		return []TelemetryEvent{}, nil
	}
	const baseSelect = `
		SELECT e.workspace_id, COALESCE(w.name, e.workspace_id),
		       e.event_id, e.ts, e.action, e.subaction, e.duration_ms, e.ok, e.exit_code,
		       e.error_type, e.error_code, e.host, e.cwd_rel, e.scope, e.repos_json::text,
		       e.task_id, e.args_json::text, e.payload_json::text
		FROM ws_events e
		LEFT JOIN ws_workspaces w ON w.id = e.workspace_id`
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case isAllWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, baseSelect+` ORDER BY e.ts DESC, e.event_id DESC`)
	case isLocalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, baseSelect+` WHERE (`+localWorkspaceFilterCond+`) ORDER BY e.ts DESC, e.event_id DESC`)
	default:
		rows, err = s.db.QueryContext(ctx, baseSelect+` WHERE e.workspace_id = $1 ORDER BY e.ts DESC, e.event_id DESC`, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []TelemetryEvent{}
	for rows.Next() {
		var ev TelemetryEvent
		var reposJSON, argsJSON, payloadJSON string
		if err := rows.Scan(
			&ev.WorkspaceID, &ev.WorkspaceName,
			&ev.EventID, &ev.Timestamp, &ev.Action, &ev.Subaction, &ev.DurationMs,
			&ev.OK, &ev.ExitCode, &ev.ErrorType, &ev.ErrorCode, &ev.Host, &ev.CwdRel,
			&ev.Scope, &reposJSON, &ev.TaskID, &argsJSON, &payloadJSON,
		); err != nil {
			return nil, err
		}
		ev.SchemaVersion = 1
		ev.Repos = unmarshalStringSliceJSON(reposJSON)
		ev.ArgsSummary = unmarshalStringSliceJSON(argsJSON)
		if payloadJSON != "" && payloadJSON != "{}" {
			var p map[string]any
			if json.Unmarshal([]byte(payloadJSON), &p) == nil {
				ev.Payload = p
			}
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *PostgresStore) querySpecReport(ctx context.Context, workspaceID string, events []TelemetryEvent) (SpecReport, error) {
	if isExternalWorkspacesID(workspaceID) || isBuiltinWorkspacesID(workspaceID) {
		return buildSpecReport([]SpecDoc{}, events), nil
	}
	const baseSelect = `
		SELECT sp.workspace_id, COALESCE(w.name, sp.workspace_id),
		       sp.rel_path, sp.title, sp.status, sp.scope, sp.repos_json::text, sp.last_verified,
		       sp.has_frontmatter, sp.legacy_format, sp.size_bytes, sp.line_count,
		       sp.oversized, sp.template_stub, sp.unverified, sp.stale, sp.issues_json::text
		FROM ws_specs sp
		LEFT JOIN ws_workspaces w ON w.id = sp.workspace_id`
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case isAllWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, baseSelect+` ORDER BY sp.rel_path ASC, sp.workspace_id ASC`)
	case isLocalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, baseSelect+` WHERE (`+localWorkspaceFilterCond+`) ORDER BY sp.rel_path ASC, sp.workspace_id ASC`)
	default:
		rows, err = s.db.QueryContext(ctx, baseSelect+` WHERE sp.workspace_id = $1 ORDER BY sp.rel_path ASC`, workspaceID)
	}
	if err != nil {
		return SpecReport{}, err
	}
	defer func() { _ = rows.Close() }()

	docs := []SpecDoc{}
	for rows.Next() {
		var d SpecDoc
		var reposJSON, issuesJSON string
		if err := rows.Scan(
			&d.WorkspaceID, &d.WorkspaceName,
			&d.RelPath, &d.Title, &d.Status, &d.Scope, &reposJSON, &d.LastVerified,
			&d.HasFrontmatter, &d.LegacyFormat, &d.SizeBytes, &d.LineCount,
			&d.Oversized, &d.TemplateStub, &d.Unverified, &d.Stale, &issuesJSON,
		); err != nil {
			return SpecReport{}, err
		}
		d.Repos = unmarshalStringSliceJSON(reposJSON)
		d.Issues = unmarshalStringSliceJSON(issuesJSON)
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return SpecReport{}, err
	}
	return buildSpecReport(docs, events), nil
}

func (s *PostgresStore) queryRoadmaps(ctx context.Context, workspaceID string) ([]Roadmap, error) {
	allTasks, err := s.queryAllTasksForRoadmaps(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	var result []Roadmap
	if !isExternalWorkspacesID(workspaceID) {
		rawRoadmaps, err := s.queryRawRoadmapsPG(ctx, workspaceID)
		if err != nil {
			return nil, err
		}
		result = append(result, hydrateLocalRoadmaps(rawRoadmaps, allTasks)...)
	}
	if !isLocalWorkspacesID(workspaceID) && !isBuiltinWorkspacesID(workspaceID) {
		result = append(result, projectExternalRoadmaps(allTasks)...)
	}
	if result == nil {
		result = []Roadmap{}
	}
	return result, nil
}

func (s *PostgresStore) queryRawRoadmapsPG(ctx context.Context, workspaceID string) ([]Roadmap, error) {
	const roadmapSelect = `
		SELECT r.workspace_id, COALESCE(w.name, r.workspace_id), COALESCE(w.kind, ''),
		       r.id, r.slug, r.title, r.description, r.status, r.scope,
		       r.naming, r.checkpoint_policy, r.created_at, r.updated_at, r.external_ref_json,
		       r.doc_path, r.doc_summary, r.milestones_json::text
		FROM ws_roadmaps r
		LEFT JOIN ws_workspaces w ON w.id = r.workspace_id`
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case isAllWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, roadmapSelect+` ORDER BY COALESCE(w.name, r.workspace_id) ASC, r.id ASC`)
	case isBuiltinWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, roadmapSelect+` WHERE (`+builtinWorkspaceFilterCond+`) ORDER BY COALESCE(w.name, r.workspace_id) ASC, r.id ASC`)
	case isLocalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, roadmapSelect+` WHERE (`+localWorkspaceFilterCond+`) ORDER BY COALESCE(w.name, r.workspace_id) ASC, r.id ASC`)
	default:
		rows, err = s.db.QueryContext(ctx, roadmapSelect+` WHERE r.workspace_id = $1 ORDER BY r.id ASC`, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Roadmap
	for rows.Next() {
		rm, scanErr := scanRoadmapRowPG(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *rm)
	}
	return out, rows.Err()
}

func scanRoadmapRowPG(scanner sqlRowScanner) (*Roadmap, error) {
	var rm Roadmap
	var wsKind, extRefJSON, milestonesJSON string
	if err := scanner.Scan(
		&rm.WorkspaceID, &rm.WorkspaceName, &wsKind,
		&rm.ID, &rm.Slug, &rm.Title, &rm.Description, &rm.Status, &rm.Scope,
		&rm.Naming, &rm.CheckpointPolicy, &rm.CreatedAt, &rm.UpdatedAt, &extRefJSON,
		&rm.DocPath, &rm.DocSummary, &milestonesJSON,
	); err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(wsKind), string(FrameworkBuiltin)) {
		rm.SourceKind = string(FrameworkBuiltin)
	} else {
		rm.SourceKind = string(FrameworkFernFlow)
	}
	rm.Schema = 1
	if strings.TrimSpace(extRefJSON) != "" {
		var ref RoadmapExternalRef
		if json.Unmarshal([]byte(extRefJSON), &ref) == nil {
			rm.ExternalRef = sanitizeExternalRef(&ref)
		}
	}
	if strings.TrimSpace(milestonesJSON) != "" {
		var ms []RoadmapMilestone
		if json.Unmarshal([]byte(milestonesJSON), &ms) == nil {
			rm.Milestones = ms
		}
	}
	return &rm, nil
}

func (s *PostgresStore) queryAllTasksForRoadmaps(ctx context.Context, workspaceID string) ([]*TaskNode, error) {
	var (
		rows *sql.Rows
		err  error
	)
	switch {
	case isAllWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			WITH ranked AS (
				SELECT t.workspace_id, t.rel_dir,
				       ROW_NUMBER() OVER (
				         PARTITION BY `+taskDedupKeyExpr+`
				         ORDER BY `+effectiveUpdatedExpr+` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			)
			SELECT `+taskSelectColumns+`
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1`)
	case isExternalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx, `
			WITH ranked AS (
				SELECT t.workspace_id, t.rel_dir,
				       ROW_NUMBER() OVER (
				         PARTITION BY `+taskDedupKeyExpr+`
				         ORDER BY `+effectiveUpdatedExpr+` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE (`+externalWorkspaceFilterCond+`)
			)
			SELECT `+taskSelectColumns+`
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1`)
	case isBuiltinWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx,
			`SELECT `+taskSelectColumns+` FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE (`+builtinWorkspaceFilterCond+`)`)
	case isLocalWorkspacesID(workspaceID):
		rows, err = s.db.QueryContext(ctx,
			`SELECT `+taskSelectColumns+` FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE (`+localWorkspaceFilterCond+`)`)
	default:
		rows, err = s.db.QueryContext(ctx,
			`SELECT `+taskSelectColumns+` FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE t.workspace_id = $1`, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	tasks := []*TaskNode{}
	for rows.Next() {
		node, scanErr := scanTaskRowPG(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		tasks = append(tasks, node)
	}
	return tasks, rows.Err()
}

func scanTaskRowPG(rows sqlRowScanner) (*TaskNode, error) {
	var t TaskNode
	var labelsJSON, dependsOnJSON, reposJSON, extRefJSON, docsJSON string
	if err := rows.Scan(
		&t.WorkspaceID, &t.WorkspaceName,
		&t.SourceKind, &t.ExternalID, &t.ExternalURL,
		&t.RelDir, &t.DirName, &t.Archived, &t.ArchiveMonth,
		&t.ID, &t.Name, &t.Title, &t.Description, &t.Status, &t.Priority,
		&t.Scope, &t.Author, &t.Assignee, &t.Roadmap, &t.Milestone, &t.Checkpoint, &labelsJSON,
		&t.Parent, &dependsOnJSON, &reposJSON, &t.Branch, &extRefJSON,
		&t.CreatedAt, &t.UpdatedAt, &t.CompletedAt, &docsJSON, &t.SourceHost,
	); err != nil {
		return nil, err
	}
	t.Labels = unmarshalStringSliceJSON(labelsJSON)
	t.DependsOn = unmarshalStringSliceJSON(dependsOnJSON)
	t.Repos = unmarshalStringSliceJSON(reposJSON)
	t.Docs = unmarshalStringSliceJSON(docsJSON)
	if strings.TrimSpace(extRefJSON) != "" {
		var ref RoadmapExternalRef
		if json.Unmarshal([]byte(extRefJSON), &ref) == nil {
			t.ExternalRef = sanitizeExternalRef(&ref)
		}
	}
	return &t, nil
}
