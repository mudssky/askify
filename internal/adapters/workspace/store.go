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
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Store 是工作区观测台的独立 SQLite（WAL）增量投影仓库（<dataDir>/workspaces.db）。
// 仅作为磁盘 .fernflow/.trellis 仓库与跨机同步数据的可重建只读索引，不反写任何业务仓库，
// 也与主 HITL 数据库 askify.db 物理隔离，避免大批量归档同步阻塞实时审阅写操作。
type Store struct {
	mu     sync.Mutex
	dbPath string
	db     *sql.DB
}

// NewStore 打开并初始化工作区 SQLite 投影库；传入 ":memory:" 可创建纯内存测试库。
func NewStore(dbPath string) (*Store, error) {
	dsn := ":memory:"
	if strings.TrimSpace(dbPath) != "" && dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			return nil, fmt.Errorf("create workspace db dir: %w", err)
		}
		dsn = fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", dbPath)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open workspace sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{
		dbPath: dbPath,
		db:     db,
	}
	if err := s.initSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close 关闭底层 SQLite 连接。
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Close()
}

func (s *Store) initSchema() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS ws_workspaces (
			id             TEXT PRIMARY KEY,
			name           TEXT NOT NULL,
			rel_path       TEXT NOT NULL DEFAULT '',
			repo_key       TEXT NOT NULL DEFAULT '',
			kind           TEXT NOT NULL,
			data_dir_name  TEXT NOT NULL,
			source_host    TEXT NOT NULL DEFAULT '',
			source_mode    TEXT NOT NULL DEFAULT 'local',
			last_synced_at TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE IF NOT EXISTS ws_tasks (
			workspace_id  TEXT NOT NULL,
			rel_dir       TEXT NOT NULL,
			dir_name      TEXT NOT NULL,
			archived      INTEGER NOT NULL DEFAULT 0,
			archive_month TEXT NOT NULL DEFAULT '',
			id            TEXT NOT NULL,
			name          TEXT NOT NULL,
			title         TEXT NOT NULL,
			description   TEXT NOT NULL DEFAULT '',
			status        TEXT NOT NULL,
			priority      TEXT NOT NULL DEFAULT '',
			scope         TEXT NOT NULL DEFAULT '',
			author        TEXT NOT NULL DEFAULT '',
			assignee      TEXT NOT NULL DEFAULT '',
			roadmap       TEXT NOT NULL DEFAULT '',
			milestone     TEXT NOT NULL DEFAULT '',
			checkpoint    TEXT NOT NULL DEFAULT '',
			labels_json   TEXT NOT NULL DEFAULT '[]',
			parent        TEXT NOT NULL DEFAULT '',
			repos_json    TEXT NOT NULL DEFAULT '[]',
			branch        TEXT NOT NULL DEFAULT '',
			source_kind   TEXT NOT NULL DEFAULT '',
			external_id   TEXT NOT NULL DEFAULT '',
			external_url  TEXT NOT NULL DEFAULT '',
			created_at    TEXT NOT NULL DEFAULT '',
			updated_at    TEXT NOT NULL DEFAULT '',
			completed_at  TEXT NOT NULL DEFAULT '',
			docs_json     TEXT NOT NULL DEFAULT '[]',
			source_host   TEXT NOT NULL DEFAULT '',
			content_hash  TEXT NOT NULL DEFAULT '',
			mtime_ns      INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workspace_id, rel_dir)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_arch ON ws_tasks(workspace_id, archived, archive_month);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_status ON ws_tasks(workspace_id, status);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_dirname ON ws_tasks(workspace_id, dir_name);`,
		`CREATE TABLE IF NOT EXISTS ws_specs (
			workspace_id    TEXT NOT NULL,
			rel_path        TEXT NOT NULL,
			title           TEXT NOT NULL,
			status          TEXT NOT NULL,
			scope           TEXT NOT NULL DEFAULT '',
			repos_json      TEXT NOT NULL DEFAULT '[]',
			last_verified   TEXT NOT NULL DEFAULT '',
			has_frontmatter INTEGER NOT NULL DEFAULT 0,
			legacy_format   INTEGER NOT NULL DEFAULT 0,
			size_bytes      INTEGER NOT NULL DEFAULT 0,
			line_count      INTEGER NOT NULL DEFAULT 0,
			oversized       INTEGER NOT NULL DEFAULT 0,
			template_stub   INTEGER NOT NULL DEFAULT 0,
			unverified      INTEGER NOT NULL DEFAULT 0,
			stale           INTEGER NOT NULL DEFAULT 0,
			issues_json     TEXT NOT NULL DEFAULT '[]',
			content_hash    TEXT NOT NULL DEFAULT '',
			mtime_ns        INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workspace_id, rel_path)
		);`,
		`CREATE TABLE IF NOT EXISTS ws_roadmaps (
			workspace_id      TEXT NOT NULL,
			id                TEXT NOT NULL,
			slug              TEXT NOT NULL DEFAULT '',
			title             TEXT NOT NULL,
			description       TEXT NOT NULL DEFAULT '',
			status            TEXT NOT NULL DEFAULT 'active',
			scope             TEXT NOT NULL DEFAULT '',
			naming            TEXT NOT NULL DEFAULT 'custom',
			checkpoint_policy TEXT NOT NULL DEFAULT 'milestone',
			created_at        TEXT NOT NULL DEFAULT '',
			external_ref_json TEXT NOT NULL DEFAULT '',
			doc_path          TEXT NOT NULL DEFAULT '',
			doc_summary       TEXT NOT NULL DEFAULT '',
			milestones_json   TEXT NOT NULL DEFAULT '[]',
			content_hash      TEXT NOT NULL DEFAULT '',
			mtime_ns          INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workspace_id, id)
		);`,
		`CREATE TABLE IF NOT EXISTS ws_docs (
			workspace_id TEXT NOT NULL,
			kind         TEXT NOT NULL,
			rel_path     TEXT NOT NULL,
			task_rel_dir TEXT NOT NULL DEFAULT '',
			title        TEXT NOT NULL DEFAULT '',
			content      TEXT NOT NULL,
			size_bytes   INTEGER NOT NULL DEFAULT 0,
			content_hash TEXT NOT NULL DEFAULT '',
			mtime_ns     INTEGER NOT NULL DEFAULT 0,
			updated_at   TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (workspace_id, kind, rel_path)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_docs_task ON ws_docs(workspace_id, kind, task_rel_dir);`,
		`CREATE TABLE IF NOT EXISTS ws_events (
			workspace_id TEXT NOT NULL,
			event_id     TEXT NOT NULL,
			ts           TEXT NOT NULL,
			action       TEXT NOT NULL,
			subaction    TEXT NOT NULL DEFAULT '',
			duration_ms  REAL NOT NULL DEFAULT 0,
			ok           INTEGER NOT NULL DEFAULT 1,
			exit_code    INTEGER NOT NULL DEFAULT 0,
			error_type   TEXT NOT NULL DEFAULT '',
			error_code   TEXT NOT NULL DEFAULT '',
			host         TEXT NOT NULL DEFAULT '',
			cwd_rel      TEXT NOT NULL DEFAULT '',
			scope        TEXT NOT NULL DEFAULT '',
			repos_json   TEXT NOT NULL DEFAULT '[]',
			task_id      TEXT NOT NULL DEFAULT '',
			args_json    TEXT NOT NULL DEFAULT '[]',
			payload_json TEXT NOT NULL DEFAULT '{}',
			PRIMARY KEY (workspace_id, event_id)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_events_ws_ts ON ws_events(workspace_id, ts DESC);`,
		`CREATE TABLE IF NOT EXISTS ws_file_state (
			workspace_id TEXT NOT NULL,
			file_kind    TEXT NOT NULL,
			rel_path     TEXT NOT NULL,
			size_bytes   INTEGER NOT NULL DEFAULT 0,
			mtime_ns     INTEGER NOT NULL DEFAULT 0,
			content_hash TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (workspace_id, file_kind, rel_path)
		);`,
		`CREATE TABLE IF NOT EXISTS ws_sequences (
			prefix TEXT PRIMARY KEY,
			seq    INTEGER NOT NULL DEFAULT 0
		);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("init workspace sqlite schema: %w", err)
		}
	}
	// 兼容旧版 workspaces.db：幂等补齐新增列与索引。
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{"repo_key", "TEXT NOT NULL DEFAULT ''"},
		{"description", "TEXT NOT NULL DEFAULT ''"},
		{"owner_user_id", "TEXT NOT NULL DEFAULT ''"},
		{"created_at", "TEXT NOT NULL DEFAULT ''"},
		{"updated_at", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := s.ensureColumn("ws_workspaces", col.name, col.ddl); err != nil {
			return err
		}
	}
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{"source_host", "TEXT NOT NULL DEFAULT ''"},
		{"source_kind", "TEXT NOT NULL DEFAULT ''"},
		{"external_id", "TEXT NOT NULL DEFAULT ''"},
		{"external_url", "TEXT NOT NULL DEFAULT ''"},
		{"labels_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"author", "TEXT NOT NULL DEFAULT ''"},
		{"roadmap", "TEXT NOT NULL DEFAULT ''"},
		{"milestone", "TEXT NOT NULL DEFAULT ''"},
		{"checkpoint", "TEXT NOT NULL DEFAULT ''"},
		{"updated_at", "TEXT NOT NULL DEFAULT ''"},
		{"depends_on_json", "TEXT NOT NULL DEFAULT '[]'"},
		{"external_ref_json", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := s.ensureColumn("ws_tasks", col.name, col.ddl); err != nil {
			return err
		}
	}
	if err := s.ensureColumn("ws_roadmaps", "updated_at", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	for _, idxStmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_ws_workspaces_repo_key ON ws_workspaces(repo_key);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_source_kind ON ws_tasks(source_kind);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_updated_at ON ws_tasks(updated_at);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_milestone ON ws_tasks(workspace_id, milestone);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_id ON ws_tasks(id);`,
	} {
		if _, err := s.db.Exec(idxStmt); err != nil {
			return fmt.Errorf("init workspace index: %w", err)
		}
	}
	return nil
}

func (s *Store) ensureColumn(table, column, colDDL string) error {
	rows, err := s.db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return err
		}
		if strings.EqualFold(name, column) {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := s.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, colDDL)); err != nil {
		return fmt.Errorf("alter %s add %s: %w", table, column, err)
	}
	return nil
}

// ResolveWorkspaceID 按显式 ID / 已有 ID / 归一化 repo_key 解析规范工作区 ID。
func (s *Store) ResolveWorkspaceID(preferredID, repoKey string, explicitID bool) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resolveWorkspaceIDLocked(s.db, preferredID, repoKey, explicitID)
}

type sqlQueryRower interface {
	QueryRow(query string, args ...any) *sql.Row
}

func (s *Store) resolveWorkspaceIDLocked(q sqlQueryRower, preferredID, rawRepoKey string, explicitID bool) (string, bool, error) {
	pref := strings.TrimSpace(preferredID)
	repoKey := SanitizeRepoKey(rawRepoKey)

	if pref != "" {
		var existingRepoKey string
		err := q.QueryRow(`SELECT repo_key FROM ws_workspaces WHERE id = ?`, pref).Scan(&existingRepoKey)
		if err == nil {
			// 若显式指定 ID，或已有记录本身匹配该 ID（且无冲突 repo_key），直接沿用 pref。
			if explicitID || repoKey == "" || existingRepoKey == "" || existingRepoKey == repoKey {
				return pref, true, nil
			}
		} else if err != sql.ErrNoRows {
			return "", false, err
		}
		if explicitID {
			return pref, false, nil
		}
	}

	if repoKey != "" {
		var matchedID string
		err := q.QueryRow(
			`SELECT id FROM ws_workspaces WHERE repo_key = ? ORDER BY last_synced_at DESC, id ASC LIMIT 1`,
			repoKey,
		).Scan(&matchedID)
		if err == nil && matchedID != "" {
			return matchedID, true, nil
		}
		if err != nil && err != sql.ErrNoRows {
			return "", false, err
		}
	}

	return pref, false, nil
}

// LoadFileState 加载某个工作区上次同步记录的文件指纹表（key: "<file_kind>:<rel_path>"）。
func (s *Store) LoadFileState(workspaceID string) (map[string]FileStateEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := map[string]FileStateEntry{}
	rows, err := s.db.Query(
		`SELECT file_kind, rel_path, size_bytes, mtime_ns, content_hash FROM ws_file_state WHERE workspace_id = ?`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var e FileStateEntry
		if err := rows.Scan(&e.FileKind, &e.RelPath, &e.SizeBytes, &e.MtimeNs, &e.ContentHash); err != nil {
			return nil, err
		}
		out[fileStateKey(e.FileKind, e.RelPath)] = e
	}
	return out, rows.Err()
}

// GetHashes 返回工作区的文件内容哈希映射，供跨机 CLI 增量比对。
func (s *Store) GetHashes(workspaceID string) (*WorkspaceHashes, error) {
	return s.GetHashesWithRepoKey(workspaceID, "", false)
}

// GetHashesWithRepoKey 支持结合 repo_key 归一化定位已合并的工作区并返回其哈希映射。
func (s *Store) GetHashesWithRepoKey(workspaceID, repoKey string, explicitID bool) (*WorkspaceHashes, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	resolvedID, exists, err := s.resolveWorkspaceIDLocked(s.db, workspaceID, repoKey, explicitID)
	if err != nil {
		return nil, err
	}

	hashes := map[string]string{}
	if exists {
		rows, err := s.db.Query(
			`SELECT file_kind, rel_path, content_hash FROM ws_file_state WHERE workspace_id = ?`,
			resolvedID,
		)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var kind, rel, h string
			if err := rows.Scan(&kind, &rel, &h); err != nil {
				return nil, err
			}
			hashes[fileStateKey(kind, rel)] = h
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}

	var evCount int
	if exists {
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM ws_events WHERE workspace_id = ?`, resolvedID).Scan(&evCount)
	}

	return &WorkspaceHashes{
		WorkspaceID: resolvedID,
		Exists:      exists,
		Hashes:      hashes,
		EventCount:  evCount,
	}, nil
}

// ApplySync 在单事务内将一次增量同步批次原子写入 SQLite（含策略 A 逻辑仓库合并与跨机防回退护栏）。
func (s *Store) ApplySync(payload SyncPayload, now time.Time) (SyncResult, error) {
	var res SyncResult
	preferredID := strings.TrimSpace(payload.Workspace.ID)
	if preferredID == "" {
		return res, fmt.Errorf("sync payload workspace.id is empty")
	}
	repoKey := SanitizeRepoKey(payload.Workspace.RepoKey)
	incomingHost := strings.TrimSpace(payload.Workspace.SourceHost)
	syncedAt := now.UTC().Format(time.RFC3339)

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	wsID, existed, err := s.resolveWorkspaceIDLocked(tx, preferredID, repoKey, payload.Workspace.ExplicitID)
	if err != nil {
		return res, err
	}
	if wsID == "" {
		wsID = preferredID
	}
	// 防护：只读同步批次绝不允许覆盖或污染已存在的内置原生工作区。
	if existed {
		var existingKind, existingMode string
		if err := tx.QueryRow(`SELECT kind, source_mode FROM ws_workspaces WHERE id = ?`, wsID).Scan(&existingKind, &existingMode); err == nil {
			if strings.EqualFold(existingKind, string(FrameworkBuiltin)) || strings.EqualFold(existingMode, "builtin") {
				return res, fmt.Errorf("workspace %q is a builtin workspace and cannot be overwritten by sync", wsID)
			}
		}
	}
	mergedByRepoKey := existed && wsID != preferredID

	sourceMode := strings.TrimSpace(payload.Workspace.SourceMode)
	if sourceMode == "" {
		sourceMode = "local"
	}
	wsName := strings.TrimSpace(payload.Workspace.Name)
	if wsName == "" {
		wsName = wsID
	}
	kind := string(payload.Workspace.Kind)
	if kind == "" {
		kind = string(FrameworkFernFlow)
	}
	dataDirName := strings.TrimSpace(payload.Workspace.DataDirName)
	if dataDirName == "" {
		dataDirName = ".fernflow"
	}

	if mergedByRepoKey {
		if _, err := tx.Exec(`
			UPDATE ws_workspaces
			SET repo_key = CASE WHEN ? != '' THEN ? ELSE repo_key END,
				kind = ?,
				data_dir_name = ?,
				source_host = CASE WHEN ? != '' THEN ? ELSE source_host END,
				source_mode = ?,
				last_synced_at = ?
			WHERE id = ?
		`, repoKey, repoKey, kind, dataDirName, incomingHost, incomingHost, sourceMode, syncedAt, wsID); err != nil {
			return res, fmt.Errorf("merge workspace %s: %w", wsID, err)
		}
	} else {
		if _, err := tx.Exec(`
			INSERT INTO ws_workspaces (id, name, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				rel_path = excluded.rel_path,
				repo_key = CASE WHEN excluded.repo_key != '' THEN excluded.repo_key ELSE ws_workspaces.repo_key END,
				kind = excluded.kind,
				data_dir_name = excluded.data_dir_name,
				source_host = CASE WHEN excluded.source_host != '' THEN excluded.source_host ELSE ws_workspaces.source_host END,
				source_mode = excluded.source_mode,
				last_synced_at = excluded.last_synced_at
		`, wsID, wsName, payload.Workspace.RelPath, repoKey, kind, dataDirName, incomingHost, sourceMode, syncedAt); err != nil {
			return res, fmt.Errorf("upsert workspace %s: %w", wsID, err)
		}
	}
	if !existed {
		res.WorkspacesCreated = 1
	}

	isCrossHost := func(existingHost, inHost string) bool {
		return existingHost != "" && inHost != "" && existingHost != inHost
	}

	// 预扫描本批次 UpsertTasks，建立按 dir_name 索引，用于跨机归档/恢复配对放行。
	type incomingDirMeta struct {
		maxMtimeNs int64
		hasArchive bool
	}
	incomingByDirName := make(map[string]incomingDirMeta, len(payload.UpsertTasks))
	for _, rec := range payload.UpsertTasks {
		dirName := strings.TrimSpace(rec.Task.DirName)
		if dirName == "" {
			rel := strings.TrimSpace(rec.Task.RelDir)
			if rel != "" {
				dirName = filepath.Base(rel)
			}
		}
		if dirName == "" {
			continue
		}
		meta := incomingByDirName[dirName]
		if rec.MtimeNs > meta.maxMtimeNs {
			meta.maxMtimeNs = rec.MtimeNs
		}
		if rec.Task.Archived {
			meta.hasArchive = true
		}
		incomingByDirName[dirName] = meta
	}

	skippedDeletedTaskDirs := map[string]bool{}
	skippedTaskRelDirs := map[string]bool{}
	skippedTaskDocs := map[string]bool{}
	extraChangedWS := map[string]bool{}

	// 1. 删除已消失的任务、Spec、文档和文件状态（带跨机防误删护栏）
	for _, relDir := range payload.DeletedTaskDirs {
		var (
			existingHost    string
			existingArch    int
			existingDirName string
			existingMtime   int64
		)
		err := tx.QueryRow(
			`SELECT source_host, archived, dir_name, mtime_ns FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`,
			wsID, relDir,
		).Scan(&existingHost, &existingArch, &existingDirName, &existingMtime)
		if err == sql.ErrNoRows {
			_, _ = tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_json' AND rel_path = ?`, wsID, relDir)
			continue
		}
		if err != nil {
			return res, err
		}

		allowDelete := true
		if isCrossHost(existingHost, incomingHost) {
			repl, hasRepl := incomingByDirName[existingDirName]
			if !hasRepl {
				// 跨机且本批次无同任务的新形态替换：保护另一主机的新建/归档任务不被未拉代码的旧机误删。
				allowDelete = false
			} else if existingMtime > 0 && repl.maxMtimeNs > 0 && repl.maxMtimeNs < existingMtime {
				allowDelete = false
			}
		}
		if !allowDelete {
			skippedDeletedTaskDirs[relDir] = true
			continue
		}

		if _, err := tx.Exec(`DELETE FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`, wsID, relDir); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_json' AND rel_path = ?`, wsID, relDir); err != nil {
			return res, err
		}
		res.TasksDeleted++
	}
	// 1b. 若远端确认单条工单已物理删除（404/410），按同平台 + 同实例跨规则一并清理所有同名副本，避免聚合视图反复回弹。
	for _, rawExtID := range payload.DeletedExternalIDs {
		extID := strings.TrimSpace(rawExtID)
		if extID == "" {
			continue
		}
		type delTarget struct {
			wsID   string
			relDir string
		}
		var targets []delTarget
		var rows *sql.Rows
		var qErr error
		if incomingHost != "" {
			rows, qErr = tx.Query(`
				SELECT t.workspace_id, t.rel_dir
				FROM ws_tasks t
				JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE LOWER(t.external_id) = LOWER(?)
				  AND LOWER(w.kind) = LOWER(?)
				  AND LOWER(w.source_host) = LOWER(?)
			`, extID, kind, incomingHost)
		} else {
			rows, qErr = tx.Query(`
				SELECT t.workspace_id, t.rel_dir
				FROM ws_tasks t
				JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE LOWER(t.external_id) = LOWER(?)
				  AND LOWER(w.kind) = LOWER(?)
			`, extID, kind)
		}
		if qErr != nil {
			return res, qErr
		}
		for rows.Next() {
			var dt delTarget
			if scanErr := rows.Scan(&dt.wsID, &dt.relDir); scanErr != nil {
				rows.Close()
				return res, scanErr
			}
			targets = append(targets, dt)
		}
		rows.Close()

		for _, dt := range targets {
			execRes, delErr := tx.Exec(`DELETE FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`, dt.wsID, dt.relDir)
			if delErr != nil {
				return res, delErr
			}
			if _, delErr := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_json' AND rel_path = ?`, dt.wsID, dt.relDir); delErr != nil {
				return res, delErr
			}
			docRes, delErr := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?`, dt.wsID, dt.relDir)
			if delErr != nil {
				return res, delErr
			}
			if _, delErr := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_doc' AND rel_path LIKE ?`, dt.wsID, dt.relDir+"/%"); delErr != nil {
				return res, delErr
			}
			if n, _ := execRes.RowsAffected(); n > 0 {
				res.TasksDeleted += int(n)
				if dt.wsID != wsID {
					extraChangedWS[dt.wsID] = true
				}
			}
			if dn, _ := docRes.RowsAffected(); dn > 0 {
				res.DocsDeleted += int(dn)
			}
		}
	}
	for _, relPath := range payload.DeletedSpecPaths {
		execRes, err := tx.Exec(`DELETE FROM ws_specs WHERE workspace_id = ? AND rel_path = ?`, wsID, relPath)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'spec_doc' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.SpecsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedTaskDocs {
		if isDocUnderSkippedDir(relPath, skippedDeletedTaskDirs) {
			continue
		}
		execRes, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND rel_path = ?`, wsID, relPath)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_doc' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.DocsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedSpecDocs {
		execRes, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'spec' AND rel_path = ?`, wsID, relPath)
		if err != nil {
			return res, err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.DocsDeleted += int(n)
		}
	}
	for _, rmKey := range payload.DeletedRoadmapIDs {
		execRes, err := tx.Exec(`DELETE FROM ws_roadmaps WHERE workspace_id = ? AND (id = ? OR slug = ?)`, wsID, rmKey, rmKey)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'roadmap_json' AND rel_path = ?`, wsID, rmKey); err != nil {
			return res, err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.RoadmapsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedRoadmapDocs {
		execRes, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'roadmap' AND rel_path = ?`, wsID, relPath)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'roadmap_doc' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		if n, _ := execRes.RowsAffected(); n > 0 {
			res.DocsDeleted += int(n)
		}
	}
	for _, relPath := range payload.DeletedEventFiles {
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'event_file' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
	}

	// 2. 增量 Upsert 任务（带跨机防旧状态覆盖与防复活已归档任务护栏）
	if len(payload.UpsertTasks) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO ws_tasks (
				workspace_id, rel_dir, dir_name, archived, archive_month,
				id, name, title, description, status, priority, scope,
				author, assignee, roadmap, milestone, checkpoint, labels_json,
				parent, repos_json, branch, source_kind, external_id, external_url,
				created_at, updated_at, completed_at, docs_json,
				source_host, content_hash, mtime_ns
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(workspace_id, rel_dir) DO UPDATE SET
				dir_name = excluded.dir_name,
				archived = excluded.archived,
				archive_month = excluded.archive_month,
				id = excluded.id,
				name = excluded.name,
				title = excluded.title,
				description = excluded.description,
				status = excluded.status,
				priority = excluded.priority,
				scope = excluded.scope,
				author = excluded.author,
				assignee = excluded.assignee,
				roadmap = excluded.roadmap,
				milestone = excluded.milestone,
				checkpoint = excluded.checkpoint,
				labels_json = excluded.labels_json,
				parent = excluded.parent,
				repos_json = excluded.repos_json,
				branch = excluded.branch,
				source_kind = excluded.source_kind,
				external_id = excluded.external_id,
				external_url = excluded.external_url,
				created_at = excluded.created_at,
				updated_at = excluded.updated_at,
				completed_at = excluded.completed_at,
				docs_json = excluded.docs_json,
				source_host = CASE WHEN excluded.source_host != '' THEN excluded.source_host ELSE ws_tasks.source_host END,
				content_hash = excluded.content_hash,
				mtime_ns = excluded.mtime_ns
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		type twinRow struct {
			relDir     string
			archived   bool
			sourceHost string
			mtimeNs    int64
		}

		for _, rec := range payload.UpsertTasks {
			t := rec.Task
			relDir := strings.TrimSpace(t.RelDir)
			if relDir == "" {
				relDir = strings.TrimSpace(t.DirName)
			}
			dirName := strings.TrimSpace(t.DirName)
			if dirName == "" && relDir != "" {
				dirName = filepath.Base(relDir)
			}

			// 2a. 同 rel_dir 跨机防旧状态覆盖
			var existingHost string
			var existingMtime int64
			err := tx.QueryRow(
				`SELECT source_host, mtime_ns FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`,
				wsID, relDir,
			).Scan(&existingHost, &existingMtime)
			if err != nil && err != sql.ErrNoRows {
				return res, err
			}
			if err == nil && isCrossHost(existingHost, incomingHost) {
				if rec.MtimeNs > 0 && existingMtime > 0 && rec.MtimeNs < existingMtime {
					skippedTaskRelDirs[relDir] = true
					continue
				}
			}

			// 2b. 检查同 dir_name 的孪生行（活跃态 <-> 归档态迁移或冲突）
			var twins []twinRow
			if dirName != "" {
				var queryErr error
				twins, queryErr = func() ([]twinRow, error) {
					tRows, err := tx.QueryContext(
						context.Background(),
						`SELECT rel_dir, archived, source_host, mtime_ns FROM ws_tasks WHERE workspace_id = ? AND dir_name = ? AND rel_dir != ?`,
						wsID, dirName, relDir,
					)
					if err != nil {
						return nil, err
					}
					defer func() { _ = tRows.Close() }()
					var out []twinRow
					for tRows.Next() {
						var tr twinRow
						var archInt int
						if scanErr := tRows.Scan(&tr.relDir, &archInt, &tr.sourceHost, &tr.mtimeNs); scanErr != nil {
							return nil, scanErr
						}
						tr.archived = archInt != 0
						out = append(out, tr)
					}
					if rErr := tRows.Err(); rErr != nil {
						return nil, rErr
					}
					return out, nil
				}()
				if queryErr != nil {
					return res, queryErr
				}
			}

			skipThisTask := false
			var twinsToRemove []string
			for _, tw := range twins {
				if !t.Archived && tw.archived {
					// 传入活跃态，但库内已有归档态：若跨机且归档态更新（或传入无 mtime），拒绝复活旧活跃任务。
					if isCrossHost(tw.sourceHost, incomingHost) {
						if rec.MtimeNs == 0 || tw.mtimeNs >= rec.MtimeNs {
							skipThisTask = true
							break
						}
					}
					// 同机 restore 或跨机更新的 restore：清理旧归档孪生行。
					twinsToRemove = append(twinsToRemove, tw.relDir)
				} else if t.Archived && !tw.archived {
					// 传入归档态，库内存在旧活跃态：若同机或不比活跃态更旧，清理旧活跃行，避免双份残留。
					if !isCrossHost(tw.sourceHost, incomingHost) || rec.MtimeNs == 0 || tw.mtimeNs == 0 || rec.MtimeNs >= tw.mtimeNs {
						twinsToRemove = append(twinsToRemove, tw.relDir)
					} else {
						// 跨机且归档快照比库内活跃任务更旧：跳过旧归档。
						skipThisTask = true
						break
					}
				}
			}
			if skipThisTask {
				skippedTaskRelDirs[relDir] = true
				continue
			}

			for _, oldRelDir := range twinsToRemove {
				execRes, delErr := tx.Exec(`DELETE FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`, wsID, oldRelDir)
				if delErr != nil {
					return res, delErr
				}
				if _, delErr := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_json' AND rel_path = ?`, wsID, oldRelDir); delErr != nil {
					return res, delErr
				}
				if _, delErr := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?`, wsID, oldRelDir); delErr != nil {
					return res, delErr
				}
				if _, delErr := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_doc' AND rel_path LIKE ?`, wsID, oldRelDir+"/%"); delErr != nil {
					return res, delErr
				}
				if n, _ := execRes.RowsAffected(); n > 0 {
					res.TasksDeleted += int(n)
				}
			}

			taskHost := incomingHost
			if taskHost == "" {
				taskHost = strings.TrimSpace(t.SourceHost)
			}
			sourceKind := strings.ToLower(strings.TrimSpace(t.SourceKind))
			if sourceKind == "" {
				sourceKind = strings.ToLower(kind)
			}
			updatedAt := strings.TrimSpace(t.UpdatedAt)
			if updatedAt == "" {
				updatedAt = firstNonEmpty(t.CompletedAt, t.CreatedAt)
			}
			if updatedAt == "" && rec.MtimeNs > 0 {
				updatedAt = time.Unix(0, rec.MtimeNs).UTC().Format(time.RFC3339)
			}
			reposJSON := marshalStringSliceJSON(t.Repos)
			docsJSON := marshalStringSliceJSON(t.Docs)
			labelsJSON := marshalStringSliceJSON(t.Labels)
			if _, err := stmt.Exec(
				wsID, relDir, dirName, boolToInt(t.Archived), t.ArchiveMonth,
				t.ID, t.Name, t.Title, t.Description, t.Status, t.Priority, t.Scope,
				strings.TrimSpace(t.Author), strings.TrimSpace(t.Assignee),
				strings.TrimSpace(t.Roadmap), strings.TrimSpace(t.Milestone), strings.TrimSpace(t.Checkpoint), labelsJSON,
				t.Parent, reposJSON, t.Branch, sourceKind, strings.TrimSpace(t.ExternalID), strings.TrimSpace(t.ExternalURL),
				t.CreatedAt, updatedAt, t.CompletedAt, docsJSON,
				taskHost, rec.ContentHash, rec.MtimeNs,
			); err != nil {
				return res, err
			}
			res.TasksUpserted++
		}
	}

	// 3. 增量 Upsert Spec 元信息
	if len(payload.UpsertSpecs) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO ws_specs (
				workspace_id, rel_path, title, status, scope, repos_json, last_verified,
				has_frontmatter, legacy_format, size_bytes, line_count,
				oversized, template_stub, unverified, stale, issues_json,
				content_hash, mtime_ns
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(workspace_id, rel_path) DO UPDATE SET
				title = excluded.title,
				status = excluded.status,
				scope = excluded.scope,
				repos_json = excluded.repos_json,
				last_verified = excluded.last_verified,
				has_frontmatter = excluded.has_frontmatter,
				legacy_format = excluded.legacy_format,
				size_bytes = excluded.size_bytes,
				line_count = excluded.line_count,
				oversized = excluded.oversized,
				template_stub = excluded.template_stub,
				unverified = excluded.unverified,
				stale = excluded.stale,
				issues_json = excluded.issues_json,
				content_hash = excluded.content_hash,
				mtime_ns = excluded.mtime_ns
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		for _, rec := range payload.UpsertSpecs {
			sp := rec.Spec
			if _, err := stmt.Exec(
				wsID, sp.RelPath, sp.Title, sp.Status, sp.Scope,
				marshalStringSliceJSON(sp.Repos), sp.LastVerified,
				boolToInt(sp.HasFrontmatter), boolToInt(sp.LegacyFormat),
				sp.SizeBytes, sp.LineCount,
				boolToInt(sp.Oversized), boolToInt(sp.TemplateStub),
				boolToInt(sp.Unverified), boolToInt(sp.Stale),
				marshalStringSliceJSON(sp.Issues),
				rec.ContentHash, rec.MtimeNs,
			); err != nil {
				return res, err
			}
			res.SpecsUpserted++
		}
	}

	// 3b. 增量 Upsert FernFlow Roadmap 路线图元信息
	if len(payload.UpsertRoadmaps) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO ws_roadmaps (
				workspace_id, id, slug, title, description, status, scope,
				naming, checkpoint_policy, created_at, external_ref_json,
				doc_path, doc_summary, milestones_json, content_hash, mtime_ns
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(workspace_id, id) DO UPDATE SET
				slug = excluded.slug,
				title = excluded.title,
				description = excluded.description,
				status = excluded.status,
				scope = excluded.scope,
				naming = excluded.naming,
				checkpoint_policy = excluded.checkpoint_policy,
				created_at = excluded.created_at,
				external_ref_json = excluded.external_ref_json,
				doc_path = excluded.doc_path,
				doc_summary = excluded.doc_summary,
				milestones_json = excluded.milestones_json,
				content_hash = excluded.content_hash,
				mtime_ns = excluded.mtime_ns
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		for _, rec := range payload.UpsertRoadmaps {
			rm := rec.Roadmap
			rmID := firstNonEmpty(rm.ID, rm.Slug)
			if rmID == "" {
				continue
			}
			rmSlug := firstNonEmpty(rm.Slug, rmID)
			extRefJSON := ""
			if rm.ExternalRef != nil {
				if b, mErr := json.Marshal(rm.ExternalRef); mErr == nil {
					extRefJSON = string(b)
				}
			}
			msClean := make([]RoadmapMilestone, 0, len(rm.Milestones))
			for _, ms := range rm.Milestones {
				msc := ms
				// 落库仅存规范定义与文档片段，任务列表与统计在读取时实时水合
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
			msBytes, err := json.Marshal(msClean)
			if err != nil {
				msBytes = []byte("[]")
			}
			if _, err := stmt.Exec(
				wsID, rmID, rmSlug, firstNonEmpty(rm.Title, rmID), rm.Description,
				firstNonEmpty(rm.Status, "active"), rm.Scope,
				firstNonEmpty(rm.Naming, "custom"), firstNonEmpty(rm.CheckpointPolicy, "milestone"),
				rm.CreatedAt, extRefJSON, rm.DocPath, rm.DocSummary, string(msBytes),
				rec.ContentHash, rec.MtimeNs,
			); err != nil {
				return res, err
			}
			res.RoadmapsUpserted++
		}
	}

	// 4. 增量 Upsert Markdown 正文（任务文档 & Spec 文档统一落盘 SQLite，跨机直接可读可搜）
	if len(payload.UpsertDocs) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO ws_docs (
				workspace_id, kind, rel_path, task_rel_dir, title, content,
				size_bytes, content_hash, mtime_ns, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(workspace_id, kind, rel_path) DO UPDATE SET
				task_rel_dir = excluded.task_rel_dir,
				title = excluded.title,
				content = excluded.content,
				size_bytes = excluded.size_bytes,
				content_hash = excluded.content_hash,
				mtime_ns = excluded.mtime_ns,
				updated_at = excluded.updated_at
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		for _, doc := range payload.UpsertDocs {
			if doc.Kind == "task" && (skippedTaskRelDirs[doc.TaskRelDir] || isDocUnderSkippedDir(doc.RelPath, skippedTaskRelDirs)) {
				skippedTaskDocs[doc.RelPath] = true
				continue
			}
			if _, err := stmt.Exec(
				wsID, doc.Kind, doc.RelPath, doc.TaskRelDir, doc.Title, doc.Content,
				doc.SizeBytes, doc.ContentHash, doc.MtimeNs, syncedAt,
			); err != nil {
				return res, err
			}
			res.DocsUpserted++
		}
	}

	// 5. 幂等增量写入 Telemetry 事件（按 workspace_id + event_id 去重，保留多机汇聚历史）
	if len(payload.UpsertEvents) > 0 {
		stmt, err := tx.Prepare(`
			INSERT OR IGNORE INTO ws_events (
				workspace_id, event_id, ts, action, subaction, duration_ms,
				ok, exit_code, error_type, error_code, host, cwd_rel, scope,
				repos_json, task_id, args_json, payload_json
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		for _, ev := range payload.UpsertEvents {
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
			execRes, err := stmt.Exec(
				wsID, evID, ev.Timestamp, ev.Action, ev.Subaction, ev.DurationMs,
				boolToInt(ev.OK), ev.ExitCode, ev.ErrorType, ev.ErrorCode, ev.Host, ev.CwdRel, ev.Scope,
				marshalStringSliceJSON(ev.Repos), ev.TaskID, marshalStringSliceJSON(ev.ArgsSummary), string(payloadBytes),
			)
			if err != nil {
				return res, err
			}
			if n, _ := execRes.RowsAffected(); n > 0 {
				res.EventsInserted += int(n)
			}
		}
	}

	// 6. 更新文件状态指纹
	if len(payload.UpsertFileStates) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO ws_file_state (workspace_id, file_kind, rel_path, size_bytes, mtime_ns, content_hash)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(workspace_id, file_kind, rel_path) DO UPDATE SET
				size_bytes = excluded.size_bytes,
				mtime_ns = excluded.mtime_ns,
				content_hash = excluded.content_hash
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		for _, fs := range payload.UpsertFileStates {
			if fs.FileKind == "task_json" && skippedTaskRelDirs[fs.RelPath] {
				continue
			}
			if fs.FileKind == "task_doc" && (skippedTaskDocs[fs.RelPath] || isDocUnderSkippedDir(fs.RelPath, skippedTaskRelDirs)) {
				continue
			}
			if _, err := stmt.Exec(wsID, fs.FileKind, fs.RelPath, fs.SizeBytes, fs.MtimeNs, fs.ContentHash); err != nil {
				return res, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	tx = nil
	res.WorkspacesSynced = 1
	if res.HasChanges() {
		changed := []string{wsID}
		if len(extraChangedWS) > 0 {
			extra := make([]string, 0, len(extraChangedWS))
			for id := range extraChangedWS {
				extra = append(extra, id)
			}
			sort.Strings(extra)
			changed = append(changed, extra...)
		}
		res.ChangedWorkspaceIDs = changed
	}
	return res, nil
}

func isDocUnderSkippedDir(relPath string, skippedDirs map[string]bool) bool {
	if len(skippedDirs) == 0 {
		return false
	}
	for dir := range skippedDirs {
		if dir != "" && strings.HasPrefix(relPath, dir+"/") {
			return true
		}
	}
	return false
}

// DeleteWorkspace 删除单个工作区及其全部投影数据（用于移除外部任务源或手动清理失效工作区）。
func (s *Store) DeleteWorkspace(workspaceID string) (bool, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" || isAggregateWorkspacesID(id) {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	var existed int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ws_workspaces WHERE id = ?`, id).Scan(&existed); err != nil {
		return false, err
	}
	if existed == 0 {
		return false, nil
	}
	for _, tbl := range []string{"ws_file_state", "ws_docs", "ws_roadmaps", "ws_specs", "ws_tasks", "ws_events", "ws_workspaces"} {
		col := "workspace_id"
		if tbl == "ws_workspaces" {
			col = "id"
		}
		if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE "+col+" = ?", id); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	tx = nil
	return true, nil
}

// PruneArchivedTasks 清理指定工作区的已归档任务与关联文档（olderThanDate 为空时清理全部已归档项，非空 YYYY-MM-DD 时清理早于该日期的归档项）。
func (s *Store) PruneArchivedTasks(workspaceID, olderThanDate string) (int, int, error) {
	id := strings.TrimSpace(workspaceID)
	if id == "" || isAggregateWorkspacesID(id) {
		return 0, 0, nil
	}
	cutoff := strings.TrimSpace(olderThanDate)

	s.mu.Lock()
	defer s.mu.Unlock()

	where := "workspace_id = ? AND archived = 1"
	args := []any{id}
	if cutoff != "" {
		where += " AND substr(COALESCE(NULLIF(completed_at, ''), NULLIF(updated_at, ''), created_at), 1, 10) < ?"
		args = append(args, cutoff)
	}

	relDirs, err := func() ([]string, error) {
		rows, qErr := s.db.QueryContext(context.Background(), "SELECT rel_dir FROM ws_tasks WHERE "+where, args...)
		if qErr != nil {
			return nil, qErr
		}
		defer func() { _ = rows.Close() }()
		var dirs []string
		for rows.Next() {
			var rd string
			if scanErr := rows.Scan(&rd); scanErr == nil && rd != "" {
				dirs = append(dirs, rd)
			}
		}
		return dirs, rows.Err()
	}()
	if err != nil {
		return 0, 0, err
	}
	if len(relDirs) == 0 {
		return 0, 0, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	deletedTasks := 0
	deletedDocs := 0
	for _, rd := range relDirs {
		if res, err := tx.Exec(`DELETE FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`, id, rd); err != nil {
			return 0, 0, err
		} else if n, _ := res.RowsAffected(); n > 0 {
			deletedTasks += int(n)
		}
		if res, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?`, id, rd); err != nil {
			return 0, 0, err
		} else if n, _ := res.RowsAffected(); n > 0 {
			deletedDocs += int(n)
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_json' AND rel_path = ?`, id, rd); err != nil {
			return 0, 0, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_doc' AND rel_path LIKE ?`, id, rd+"/%"); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	tx = nil
	return deletedTasks, deletedDocs, nil
}

// PruneLocalWorkspaces 清理在本地挂载扫描中已移除的工作区记录（保留 builtin / remote / external 工作区），
// 返回实际被删除的工作区 ID 列表。
func (s *Store) PruneLocalWorkspaces(activeLocalIDs map[string]bool) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stale, err := func() ([]string, error) {
		rows, qErr := s.db.QueryContext(context.Background(), `SELECT id FROM ws_workspaces WHERE source_mode = 'local'`)
		if qErr != nil {
			return nil, qErr
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var id string
			if scanErr := rows.Scan(&id); scanErr == nil && !activeLocalIDs[id] {
				out = append(out, id)
			}
		}
		return out, rows.Err()
	}()
	if err != nil {
		return nil, err
	}
	if len(stale) == 0 {
		return nil, nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	for _, id := range stale {
		for _, tbl := range []string{"ws_file_state", "ws_docs", "ws_roadmaps", "ws_specs", "ws_tasks", "ws_events", "ws_workspaces"} {
			col := "workspace_id"
			if tbl == "ws_workspaces" {
				col = "id"
			}
			if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE "+col+" = ?", id); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return stale, nil
}

// ListWorkspaces 返回 SQLite 中全部已同步工作区的摘要列表。
func (s *Store) ListWorkspaces() ([]WorkspaceSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`
		SELECT
			w.id, w.owner_user_id, w.name, w.description, w.rel_path, w.repo_key, w.kind, w.data_dir_name, w.source_host, w.source_mode, w.last_synced_at, w.created_at, w.updated_at,
			(SELECT COUNT(*) FROM ws_tasks t WHERE t.workspace_id = w.id AND t.archived = 0) AS active_tasks,
			(SELECT COUNT(*) FROM ws_tasks t WHERE t.workspace_id = w.id AND t.archived = 1) AS archived_tasks,
			(SELECT COUNT(*) FROM ws_specs s WHERE s.workspace_id = w.id) AS spec_count,
			(
				(SELECT COUNT(*) FROM ws_roadmaps r WHERE r.workspace_id = w.id) +
				CASE WHEN (LOWER(COALESCE(w.kind, '')) IN ('gitlab', 'gitea', 'github') OR LOWER(COALESCE(w.source_mode, '')) = 'external')
				     AND EXISTS (SELECT 1 FROM ws_tasks t WHERE t.workspace_id = w.id AND TRIM(t.milestone) != '')
				THEN 1 ELSE 0 END
			) AS roadmap_count,
			(SELECT COUNT(*) FROM ws_events e WHERE e.workspace_id = w.id) AS event_count
		FROM ws_workspaces w
		ORDER BY CASE WHEN w.rel_path = '.' THEN 0 ELSE 1 END, w.name ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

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

// CountWorkspaces 返回当前已同步工作区总数。
func (s *Store) CountWorkspaces() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM ws_workspaces`).Scan(&n)
	return n
}

const (
	builtinWorkspaceFilterCond  = `LOWER(COALESCE(w.kind, '')) = 'builtin' OR LOWER(COALESCE(w.source_mode, '')) = 'builtin'`
	localWorkspaceFilterCond    = `LOWER(COALESCE(w.kind, '')) NOT IN ('gitlab', 'gitea', 'github', 'builtin') AND LOWER(COALESCE(w.source_mode, '')) NOT IN ('external', 'builtin')`
	externalWorkspaceFilterCond = `LOWER(COALESCE(w.kind, '')) IN ('gitlab', 'gitea', 'github') OR LOWER(COALESCE(w.source_mode, '')) = 'external'`
	// 跨规则聚合去重键：有 external_id 的外部 Issue 按「平台:external_id」去重，本地/内置任务按「workspace_id:rel_dir」永不误合并。
	taskDedupKeyExpr = `CASE WHEN TRIM(t.external_id) != '' AND LOWER(COALESCE(NULLIF(t.source_kind, ''), w.kind, '')) IN ('gitlab', 'gitea', 'github') THEN LOWER(COALESCE(NULLIF(t.source_kind, ''), w.kind, '')) || ':' || LOWER(TRIM(t.external_id)) ELSE t.workspace_id || ':' || t.rel_dir END`
)

func isAllWorkspacesID(workspaceID string) bool {
	return strings.TrimSpace(workspaceID) == AllWorkspacesID
}

func isBuiltinWorkspacesID(workspaceID string) bool {
	return strings.TrimSpace(workspaceID) == BuiltinWorkspacesID
}

func isLocalWorkspacesID(workspaceID string) bool {
	return strings.TrimSpace(workspaceID) == LocalWorkspacesID
}

func isExternalWorkspacesID(workspaceID string) bool {
	return strings.TrimSpace(workspaceID) == ExternalWorkspacesID
}

func isAggregateWorkspacesID(workspaceID string) bool {
	return isAllWorkspacesID(workspaceID) || isBuiltinWorkspacesID(workspaceID) || isLocalWorkspacesID(workspaceID) || isExternalWorkspacesID(workspaceID)
}

// Overview 从 SQLite 快速读取单个工作区、全部内置项目（__builtin__）、全部本地工作区（__local__）、全部外部 Issues（__external__）或全局聚合（__all__）的完整观测快照。
func (s *Store) Overview(workspaceID string, days int, now time.Time) (*Overview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	allMode := isAllWorkspacesID(workspaceID)
	builtinMode := isBuiltinWorkspacesID(workspaceID)
	localMode := isLocalWorkspacesID(workspaceID)
	externalMode := isExternalWorkspacesID(workspaceID)
	var ws *WorkspaceSummary
	if allMode || builtinMode || localMode || externalMode {
		var wsCount int
		countSQL := `SELECT COUNT(*) FROM ws_workspaces w`
		if builtinMode {
			countSQL += ` WHERE ` + builtinWorkspaceFilterCond
		} else if localMode {
			countSQL += ` WHERE ` + localWorkspaceFilterCond
		} else if externalMode {
			countSQL += ` WHERE ` + externalWorkspaceFilterCond
		}
		if err := s.db.QueryRow(countSQL).Scan(&wsCount); err != nil {
			return nil, err
		}
		wsID := AllWorkspacesID
		wsName := "全部工作区"
		wsKind := FrameworkHybrid
		dataDir := fmt.Sprintf("%d 个工作区", wsCount)
		if builtinMode {
			wsID = BuiltinWorkspacesID
			wsName = "全部内置项目"
			wsKind = FrameworkBuiltin
			dataDir = fmt.Sprintf("%d 个内置项目", wsCount)
		} else if localMode {
			wsID = LocalWorkspacesID
			wsName = "全部本地工作区"
		} else if externalMode {
			wsID = ExternalWorkspacesID
			wsName = "全部外部 Issues"
			wsKind = FrameworkHybrid
			dataDir = fmt.Sprintf("%d 个数据源", wsCount)
		}
		ws = &WorkspaceSummary{
			ID:          wsID,
			Name:        wsName,
			Kind:        wsKind,
			DataDirName: dataDir,
			SourceMode:  "aggregate",
		}
	} else {
		var err error
		ws, err = s.getWorkspaceLocked(workspaceID)
		if err != nil {
			return nil, err
		}
	}
	if days < 0 {
		days = 90
	}

	activeTasks, err := s.queryTasksLocked(workspaceID, false)
	if err != nil {
		return nil, err
	}
	months, archivedCount, err := s.queryArchiveMonthsLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	tree, stats := buildTaskTreeAndStats(activeTasks, archivedCount)
	stats.ArchiveMonths = months

	events, err := s.queryAllEventsLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	telemetry := computeTelemetryReport(events, days, now)

	specs, err := s.querySpecReportLocked(workspaceID, events)
	if err != nil {
		return nil, err
	}

	roadmaps, err := s.queryRoadmapsLocked(workspaceID)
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

// Roadmaps 返回指定工作区（或聚合视角）的全部本地 FernFlow 路线图与外部 Milestone 自动投影列表。
func (s *Store) Roadmaps(workspaceID string) ([]Roadmap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !isAggregateWorkspacesID(workspaceID) {
		if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
			return nil, err
		}
	}
	return s.queryRoadmapsLocked(workspaceID)
}

const taskSelectColumns = `
	t.workspace_id, COALESCE(w.name, t.workspace_id),
	LOWER(COALESCE(NULLIF(t.source_kind, ''), w.kind, '')),
	t.external_id, t.external_url,
	t.rel_dir, t.dir_name, t.archived, t.archive_month,
	t.id, t.name, t.title, t.description, t.status, t.priority,
	t.scope, t.author, t.assignee, t.roadmap, t.milestone, t.checkpoint, t.labels_json,
	t.parent, t.depends_on_json, t.repos_json, t.branch, t.external_ref_json,
	t.created_at,
	COALESCE(NULLIF(t.updated_at, ''), NULLIF(t.completed_at, ''), t.created_at),
	t.completed_at, t.docs_json, t.source_host
`

const effectiveUpdatedExpr = `COALESCE(NULLIF(t.updated_at, ''), NULLIF(t.completed_at, ''), t.created_at)`

func normalizeFilterValues(vals []string, toUpper bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range vals {
		v := strings.TrimSpace(raw)
		if v == "" || strings.EqualFold(v, "all") {
			continue
		}
		if toUpper {
			v = strings.ToUpper(v)
		} else {
			v = strings.ToLower(v)
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func makeSQLPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "?"
	}
	return strings.Join(parts, ", ")
}

func appendTimeBoundFilter(where *[]string, args *[]any, timeExpr, raw string, isSince bool) {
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
			*where = append(*where, fmt.Sprintf("(%s != '' AND substr(%s, 1, 10) %s ?)", timeExpr, timeExpr, op))
			*args = append(*args, bound)
			return
		}
	}
	if parsed, err := time.Parse(time.RFC3339Nano, bound); err == nil {
		norm := parsed.UTC().Format(time.RFC3339)
		*where = append(*where, fmt.Sprintf("(%s != '' AND (CASE WHEN length(%s) = 10 THEN %s || '%s' ELSE %s END) %s ?)", timeExpr, timeExpr, timeExpr, dateFill, timeExpr, op))
		*args = append(*args, norm)
	}
}

// ListTasks 从 SQLite 按活跃/归档、月份、时间范围、多维多选筛选、排序与关键词（含已同步 Markdown 正文）查询任务。
// 当 workspaceID == AllWorkspacesID 时，聚合检索全部已同步工作区并附带所属工作区元信息。
func (s *Store) ListTasks(workspaceID string, filter TaskFilter) (*TaskListResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	allMode := isAllWorkspacesID(workspaceID)
	builtinMode := isBuiltinWorkspacesID(workspaceID)
	localMode := isLocalWorkspacesID(workspaceID)
	externalMode := isExternalWorkspacesID(workspaceID)
	if !allMode && !builtinMode && !localMode && !externalMode {
		if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
			return nil, err
		}
	}

	months, _, err := s.queryArchiveMonthsLocked(workspaceID)
	if err != nil {
		return nil, err
	}

	where := []string{"1 = 1"}
	args := []any{}
	if builtinMode {
		where = append(where, "("+builtinWorkspaceFilterCond+")")
	} else if localMode {
		where = append(where, "("+localWorkspaceFilterCond+")")
	} else if externalMode {
		where = append(where, "("+externalWorkspaceFilterCond+")")
	} else if !allMode {
		where = append(where, "t.workspace_id = ?")
		args = append(args, workspaceID)
	}

	if filter.Archived != nil {
		where = append(where, "t.archived = ?")
		args = append(args, boolToInt(*filter.Archived))
	}
	if m := strings.TrimSpace(filter.Month); m != "" && !strings.EqualFold(m, "all") {
		where = append(where, "t.archive_month = ?")
		args = append(args, m)
	}

	rawStatuses := append([]string(nil), filter.Statuses...)
	if st := strings.TrimSpace(filter.Status); st != "" && !strings.EqualFold(st, "all") {
		rawStatuses = append(rawStatuses, st)
	}
	if statuses := normalizeFilterValues(rawStatuses, false); len(statuses) > 0 {
		where = append(where, fmt.Sprintf("LOWER(t.status) IN (%s)", makeSQLPlaceholders(len(statuses))))
		for _, v := range statuses {
			args = append(args, v)
		}
	}

	if sources := normalizeFilterValues(filter.Sources, false); len(sources) > 0 {
		where = append(where, fmt.Sprintf("LOWER(COALESCE(NULLIF(t.source_kind, ''), w.kind, '')) IN (%s)", makeSQLPlaceholders(len(sources))))
		for _, v := range sources {
			args = append(args, v)
		}
	}

	if priorities := normalizeFilterValues(filter.Priorities, true); len(priorities) > 0 {
		var pConds []string
		var namedPrios []string
		for _, p := range priorities {
			if p == "NONE" {
				pConds = append(pConds, "TRIM(t.priority) = ''")
			} else {
				namedPrios = append(namedPrios, p)
			}
		}
		if len(namedPrios) > 0 {
			pConds = append(pConds, fmt.Sprintf("UPPER(t.priority) IN (%s)", makeSQLPlaceholders(len(namedPrios))))
			for _, p := range namedPrios {
				args = append(args, p)
			}
		}
		if len(pConds) > 0 {
			where = append(where, "("+strings.Join(pConds, " OR ")+")")
		}
	}

	if labels := normalizeFilterValues(filter.Labels, false); len(labels) > 0 {
		where = append(where, fmt.Sprintf(
			"EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(t.labels_json) THEN t.labels_json ELSE '[]' END) WHERE LOWER(value) IN (%s))",
			makeSQLPlaceholders(len(labels)),
		))
		for _, l := range labels {
			args = append(args, l)
		}
	}

	if assignees := normalizeFilterValues(filter.Assignees, false); len(assignees) > 0 {
		var aConds []string
		var namedAssignees []string
		for _, a := range assignees {
			if a == UnassignedFilterValue {
				aConds = append(aConds, "TRIM(t.assignee) = ''")
			} else {
				namedAssignees = append(namedAssignees, a)
			}
		}
		if len(namedAssignees) > 0 {
			aConds = append(aConds, fmt.Sprintf("LOWER(TRIM(t.assignee)) IN (%s)", makeSQLPlaceholders(len(namedAssignees))))
			for _, a := range namedAssignees {
				args = append(args, a)
			}
		}
		if len(aConds) > 0 {
			where = append(where, "("+strings.Join(aConds, " OR ")+")")
		}
	}

	if repos := normalizeFilterValues(filter.Repos, false); len(repos) > 0 {
		ph := makeSQLPlaceholders(len(repos))
		where = append(where, fmt.Sprintf(
			`(EXISTS (SELECT 1 FROM json_each(CASE WHEN json_valid(t.repos_json) THEN t.repos_json ELSE '[]' END) WHERE LOWER(TRIM(value)) IN (%s)) OR (INSTR(t.external_id, '#') > 1 AND LOWER(TRIM(SUBSTR(t.external_id, 1, INSTR(t.external_id, '#') - 1))) IN (%s)) OR ((TRIM(t.repos_json) = '' OR TRIM(t.repos_json) = '[]') AND INSTR(t.external_id, '#') <= 1 AND %s AND LOWER(TRIM(COALESCE(w.name, ''))) IN (%s)))`,
			ph, ph, localWorkspaceFilterCond, ph,
		))
		for _, r := range repos {
			args = append(args, r)
		}
		for _, r := range repos {
			args = append(args, r)
		}
		for _, r := range repos {
			args = append(args, r)
		}
	}

	if milestones := normalizeFilterValues(filter.Milestones, false); len(milestones) > 0 {
		where = append(where, fmt.Sprintf("LOWER(TRIM(t.milestone)) IN (%s)", makeSQLPlaceholders(len(milestones))))
		for _, m := range milestones {
			args = append(args, m)
		}
	}

	timeExpr := effectiveUpdatedExpr
	switch strings.ToLower(strings.TrimSpace(filter.TimeField)) {
	case "created_at":
		timeExpr = "t.created_at"
	case "completed_at":
		timeExpr = "t.completed_at"
	}
	appendTimeBoundFilter(&where, &args, timeExpr, filter.Since, true)
	appendTimeBoundFilter(&where, &args, timeExpr, filter.Until, false)

	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(
			LOWER(t.title) LIKE ? OR
			LOWER(t.description) LIKE ? OR
			LOWER(t.dir_name) LIKE ? OR
			LOWER(t.id) LIKE ? OR
			LOWER(t.external_id) LIKE ? OR
			LOWER(t.scope) LIKE ? OR
			LOWER(t.author) LIKE ? OR
			LOWER(t.assignee) LIKE ? OR
			LOWER(t.milestone) LIKE ? OR
			LOWER(t.labels_json) LIKE ? OR
			LOWER(t.repos_json) LIKE ? OR
			LOWER(COALESCE(w.name, t.workspace_id)) LIKE ? OR
			LOWER(t.workspace_id) LIKE ? OR
			EXISTS (
				SELECT 1 FROM ws_docs d
				WHERE d.workspace_id = t.workspace_id
				  AND d.kind = 'task'
				  AND d.task_rel_dir = t.rel_dir
				  AND LOWER(d.content) LIKE ?
			)
		)`)
		args = append(args, like, like, like, like, like, like, like, like, like, like, like, like, like, like)
	}

	whereSQL := strings.Join(where, " AND ")
	dedupAggregate := allMode || externalMode
	dedupScopeWhere := ""
	if externalMode {
		dedupScopeWhere = "WHERE (" + externalWorkspaceFilterCond + ")"
	}
	rankedCTE := `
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

	var total int
	if dedupAggregate {
		countSQL := rankedCTE + `
			SELECT COUNT(*)
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1 AND ` + whereSQL
		if err := s.db.QueryRow(countSQL, args...).Scan(&total); err != nil {
			return nil, err
		}
	} else {
		if err := s.db.QueryRow(
			"SELECT COUNT(*) FROM ws_tasks t LEFT JOIN ws_workspaces w ON w.id = t.workspace_id WHERE "+whereSQL,
			args...,
		).Scan(&total); err != nil {
			return nil, err
		}
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	orderSQL := `ORDER BY t.archived ASC, t.archive_month DESC, ` + effectiveUpdatedExpr + ` DESC, t.created_at DESC, t.dir_name DESC`
	switch strings.ToLower(strings.TrimSpace(filter.Sort)) {
	case "updated_desc":
		orderSQL = `ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.dir_name DESC`
	case "created_desc":
		orderSQL = `ORDER BY t.created_at DESC, t.dir_name DESC`
	case "priority":
		orderSQL = `ORDER BY CASE UPPER(t.priority) WHEN 'P0' THEN 0 WHEN 'P1' THEN 1 WHEN 'P2' THEN 2 WHEN 'P3' THEN 3 ELSE 4 END ASC, ` + effectiveUpdatedExpr + ` DESC, t.dir_name DESC`
	}

	var querySQL string
	if dedupAggregate {
		// 跨规则聚合时（如「指派给我」与「单项目全量」有重叠工单），先按 dedup_key 取最新快照去重，再应用筛选条件。
		querySQL = rankedCTE + `
			SELECT ` + taskSelectColumns + `
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1 AND ` + whereSQL + ` ` + orderSQL + ` LIMIT ? OFFSET ?`
	} else {
		querySQL = `SELECT ` + taskSelectColumns + `
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE ` + whereSQL + ` ` + orderSQL + ` LIMIT ? OFFSET ?`
	}
	queryArgs := append(append([]any{}, args...), limit, offset)

	rows, err := s.db.Query(querySQL, queryArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := []*TaskNode{}
	for rows.Next() {
		node, scanErr := scanTaskRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		tasks = append(tasks, node)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &TaskListResult{
		Tasks:  tasks,
		Months: months,
		Total:  total,
		Count:  len(tasks),
	}, nil
}

// ListEvents 从 SQLite 过滤查询脱敏调用事件列表（支持 AllWorkspacesID 跨仓聚合）。
func (s *Store) ListEvents(workspaceID string, filter EventFilter, now time.Time) ([]TelemetryEvent, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !isAggregateWorkspacesID(workspaceID) {
		if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
			return nil, 0, err
		}
	}
	all, err := s.queryAllEventsLocked(workspaceID)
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

// ReadDocument 从 SQLite 安全读取已同步的 Markdown 正文（仍严格校验路径格式防止穿越输入）。
func (s *Store) ReadDocument(workspaceID, kind, relPath string) (*DocResponse, error) {
	normKind, normPath, err := validateDocQuery(kind, relPath)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
		return nil, err
	}

	var doc DocResponse
	err = s.db.QueryRow(`
		SELECT title, content, size_bytes
		FROM ws_docs
		WHERE workspace_id = ? AND kind = ? AND rel_path = ?
	`, workspaceID, normKind, normPath).Scan(&doc.Title, &doc.Content, &doc.SizeBytes)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	doc.WorkspaceID = workspaceID
	doc.Kind = normKind
	doc.RelPath = normPath
	return &doc, nil
}

func (s *Store) getWorkspaceLocked(workspaceID string) (*WorkspaceSummary, error) {
	var ws WorkspaceSummary
	var kindStr string
	err := s.db.QueryRow(`
		SELECT id, owner_user_id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at
		FROM ws_workspaces
		WHERE id = ?
	`, strings.TrimSpace(workspaceID)).Scan(
		&ws.ID, &ws.OwnerUserID, &ws.Name, &ws.Description, &ws.RelPath, &ws.RepoKey, &kindStr, &ws.DataDirName,
		&ws.SourceHost, &ws.SourceMode, &ws.LastSyncedAt, &ws.CreatedAt, &ws.UpdatedAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrWorkspaceNotFound
		}
		return nil, err
	}
	ws.Kind = FrameworkKind(kindStr)
	return &ws, nil
}

// ClaimLegacyBuiltinWorkspaces 将历史未归属的内置工作区迁移认领给首个管理员。
func (s *Store) ClaimLegacyBuiltinWorkspaces(adminUserID string) error {
	uid := strings.TrimSpace(adminUserID)
	if uid == "" || uid == "default" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(
		context.Background(),
		`UPDATE ws_workspaces SET owner_user_id = ? WHERE kind = 'builtin' AND (owner_user_id = '' OR owner_user_id = 'default')`,
		uid,
	)
	return err
}

func (s *Store) queryTasksLocked(workspaceID string, archived bool) ([]*TaskNode, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if isAllWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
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
			WHERE r.rn = 1 AND t.archived = ?`,
			boolToInt(archived),
		)
	} else if isExternalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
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
			WHERE r.rn = 1 AND t.archived = ?`,
			boolToInt(archived),
		)
	} else if isBuiltinWorkspacesID(workspaceID) {
		rows, err = s.db.Query(
			`SELECT `+taskSelectColumns+`
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.archived = ? AND (`+builtinWorkspaceFilterCond+`)`,
			boolToInt(archived),
		)
	} else if isLocalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(
			`SELECT `+taskSelectColumns+`
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.archived = ? AND (`+localWorkspaceFilterCond+`)`,
			boolToInt(archived),
		)
	} else {
		rows, err = s.db.Query(
			`SELECT `+taskSelectColumns+`
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.workspace_id = ? AND t.archived = ?`,
			workspaceID, boolToInt(archived),
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := []*TaskNode{}
	for rows.Next() {
		node, scanErr := scanTaskRow(rows)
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

func (s *Store) queryArchiveMonthsLocked(workspaceID string) ([]ArchiveMonthStat, int, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if isAllWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			WITH dedup AS (
				SELECT t.archive_month, t.archived,
				       ROW_NUMBER() OVER (
				         PARTITION BY ` + taskDedupKeyExpr + `
				         ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			)
			SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
			FROM dedup
			WHERE rn = 1 AND archived = 1
			GROUP BY m
			ORDER BY m DESC
		`)
	} else if isExternalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			WITH dedup AS (
				SELECT t.archive_month, t.archived,
				       ROW_NUMBER() OVER (
				         PARTITION BY ` + taskDedupKeyExpr + `
				         ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE (` + externalWorkspaceFilterCond + `)
			)
			SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
			FROM dedup
			WHERE rn = 1 AND archived = 1
			GROUP BY m
			ORDER BY m DESC
		`)
	} else if isBuiltinWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			SELECT CASE WHEN t.archive_month = '' THEN '未分组' ELSE t.archive_month END AS m, COUNT(*)
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.archived = 1 AND (` + builtinWorkspaceFilterCond + `)
			GROUP BY m
			ORDER BY m DESC
		`)
	} else if isLocalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			SELECT CASE WHEN t.archive_month = '' THEN '未分组' ELSE t.archive_month END AS m, COUNT(*)
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.archived = 1 AND (` + localWorkspaceFilterCond + `)
			GROUP BY m
			ORDER BY m DESC
		`)
	} else {
		rows, err = s.db.Query(`
			SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
			FROM ws_tasks
			WHERE workspace_id = ? AND archived = 1
			GROUP BY m
			ORDER BY m DESC
		`, workspaceID)
	}
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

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

func (s *Store) queryAllEventsLocked(workspaceID string) ([]TelemetryEvent, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if isAllWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			SELECT e.workspace_id, COALESCE(w.name, e.workspace_id),
			       e.event_id, e.ts, e.action, e.subaction, e.duration_ms, e.ok, e.exit_code,
			       e.error_type, e.error_code, e.host, e.cwd_rel, e.scope, e.repos_json,
			       e.task_id, e.args_json, e.payload_json
			FROM ws_events e
			LEFT JOIN ws_workspaces w ON w.id = e.workspace_id
			ORDER BY e.ts DESC, e.event_id DESC
		`)
	} else if isLocalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			SELECT e.workspace_id, COALESCE(w.name, e.workspace_id),
			       e.event_id, e.ts, e.action, e.subaction, e.duration_ms, e.ok, e.exit_code,
			       e.error_type, e.error_code, e.host, e.cwd_rel, e.scope, e.repos_json,
			       e.task_id, e.args_json, e.payload_json
			FROM ws_events e
			LEFT JOIN ws_workspaces w ON w.id = e.workspace_id
			WHERE (` + localWorkspaceFilterCond + `)
			ORDER BY e.ts DESC, e.event_id DESC
		`)
	} else if isExternalWorkspacesID(workspaceID) || isBuiltinWorkspacesID(workspaceID) {
		return []TelemetryEvent{}, nil
	} else {
		rows, err = s.db.Query(`
			SELECT e.workspace_id, COALESCE(w.name, e.workspace_id),
			       e.event_id, e.ts, e.action, e.subaction, e.duration_ms, e.ok, e.exit_code,
			       e.error_type, e.error_code, e.host, e.cwd_rel, e.scope, e.repos_json,
			       e.task_id, e.args_json, e.payload_json
			FROM ws_events e
			LEFT JOIN ws_workspaces w ON w.id = e.workspace_id
			WHERE e.workspace_id = ?
			ORDER BY e.ts DESC, e.event_id DESC
		`, workspaceID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []TelemetryEvent{}
	for rows.Next() {
		var ev TelemetryEvent
		var okInt int
		var reposJSON, argsJSON, payloadJSON string
		if err := rows.Scan(
			&ev.WorkspaceID, &ev.WorkspaceName,
			&ev.EventID, &ev.Timestamp, &ev.Action, &ev.Subaction, &ev.DurationMs,
			&okInt, &ev.ExitCode, &ev.ErrorType, &ev.ErrorCode, &ev.Host, &ev.CwdRel,
			&ev.Scope, &reposJSON, &ev.TaskID, &argsJSON, &payloadJSON,
		); err != nil {
			return nil, err
		}
		ev.SchemaVersion = 1
		ev.OK = okInt != 0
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

func (s *Store) querySpecReportLocked(workspaceID string, events []TelemetryEvent) (SpecReport, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if isAllWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			SELECT s.workspace_id, COALESCE(w.name, s.workspace_id),
			       s.rel_path, s.title, s.status, s.scope, s.repos_json, s.last_verified,
			       s.has_frontmatter, s.legacy_format, s.size_bytes, s.line_count,
			       s.oversized, s.template_stub, s.unverified, s.stale, s.issues_json
			FROM ws_specs s
			LEFT JOIN ws_workspaces w ON w.id = s.workspace_id
			ORDER BY s.rel_path ASC, s.workspace_id ASC
		`)
	} else if isLocalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			SELECT s.workspace_id, COALESCE(w.name, s.workspace_id),
			       s.rel_path, s.title, s.status, s.scope, s.repos_json, s.last_verified,
			       s.has_frontmatter, s.legacy_format, s.size_bytes, s.line_count,
			       s.oversized, s.template_stub, s.unverified, s.stale, s.issues_json
			FROM ws_specs s
			LEFT JOIN ws_workspaces w ON w.id = s.workspace_id
			WHERE (` + localWorkspaceFilterCond + `)
			ORDER BY s.rel_path ASC, s.workspace_id ASC
		`)
	} else if isExternalWorkspacesID(workspaceID) || isBuiltinWorkspacesID(workspaceID) {
		return buildSpecReport([]SpecDoc{}, events), nil
	} else {
		rows, err = s.db.Query(`
			SELECT s.workspace_id, COALESCE(w.name, s.workspace_id),
			       s.rel_path, s.title, s.status, s.scope, s.repos_json, s.last_verified,
			       s.has_frontmatter, s.legacy_format, s.size_bytes, s.line_count,
			       s.oversized, s.template_stub, s.unverified, s.stale, s.issues_json
			FROM ws_specs s
			LEFT JOIN ws_workspaces w ON w.id = s.workspace_id
			WHERE s.workspace_id = ?
			ORDER BY s.rel_path ASC
		`, workspaceID)
	}
	if err != nil {
		return SpecReport{}, err
	}
	defer rows.Close()

	docs := []SpecDoc{}
	for rows.Next() {
		var d SpecDoc
		var reposJSON, issuesJSON string
		var hasFM, legacy, oversized, stub, unverified, stale int
		if err := rows.Scan(
			&d.WorkspaceID, &d.WorkspaceName,
			&d.RelPath, &d.Title, &d.Status, &d.Scope, &reposJSON, &d.LastVerified,
			&hasFM, &legacy, &d.SizeBytes, &d.LineCount,
			&oversized, &stub, &unverified, &stale, &issuesJSON,
		); err != nil {
			return SpecReport{}, err
		}
		d.HasFrontmatter = hasFM != 0
		d.LegacyFormat = legacy != 0
		d.Oversized = oversized != 0
		d.TemplateStub = stub != 0
		d.Unverified = unverified != 0
		d.Stale = stale != 0
		d.Repos = unmarshalStringSliceJSON(reposJSON)
		d.Issues = unmarshalStringSliceJSON(issuesJSON)
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return SpecReport{}, err
	}
	return buildSpecReport(docs, events), nil
}

func (s *Store) queryRoadmapsLocked(workspaceID string) ([]Roadmap, error) {
	allMode := isAllWorkspacesID(workspaceID)
	builtinMode := isBuiltinWorkspacesID(workspaceID)
	localMode := isLocalWorkspacesID(workspaceID)
	externalMode := isExternalWorkspacesID(workspaceID)

	allTasks, err := s.queryAllTasksForRoadmapsLocked(workspaceID)
	if err != nil {
		return nil, err
	}

	var result []Roadmap

	// 1. 本地 FernFlow 与内置原生 Roadmaps（__external__ 视图跳过本地表查询）
	if !externalMode {
		var (
			rows *sql.Rows
			qErr error
		)
		const roadmapSelect = `
			SELECT r.workspace_id, COALESCE(w.name, r.workspace_id), COALESCE(w.kind, ''),
			       r.id, r.slug, r.title, r.description, r.status, r.scope,
			       r.naming, r.checkpoint_policy, r.created_at, r.updated_at, r.external_ref_json,
			       r.doc_path, r.doc_summary, r.milestones_json
			FROM ws_roadmaps r
			LEFT JOIN ws_workspaces w ON w.id = r.workspace_id
		`
		if allMode {
			rows, qErr = s.db.Query(roadmapSelect + ` ORDER BY COALESCE(w.name, r.workspace_id) ASC, r.id ASC`)
		} else if builtinMode {
			rows, qErr = s.db.Query(roadmapSelect + ` WHERE (` + builtinWorkspaceFilterCond + `) ORDER BY COALESCE(w.name, r.workspace_id) ASC, r.id ASC`)
		} else if localMode {
			rows, qErr = s.db.Query(roadmapSelect + ` WHERE (` + localWorkspaceFilterCond + `) ORDER BY COALESCE(w.name, r.workspace_id) ASC, r.id ASC`)
		} else {
			rows, qErr = s.db.Query(roadmapSelect+` WHERE r.workspace_id = ? ORDER BY r.id ASC`, workspaceID)
		}
		if qErr != nil {
			return nil, qErr
		}
		var rawRoadmaps []Roadmap
		for rows.Next() {
			var rm Roadmap
			var wsKind, extRefJSON, milestonesJSON string
			if scanErr := rows.Scan(
				&rm.WorkspaceID, &rm.WorkspaceName, &wsKind,
				&rm.ID, &rm.Slug, &rm.Title, &rm.Description, &rm.Status, &rm.Scope,
				&rm.Naming, &rm.CheckpointPolicy, &rm.CreatedAt, &rm.UpdatedAt, &extRefJSON,
				&rm.DocPath, &rm.DocSummary, &milestonesJSON,
			); scanErr != nil {
				_ = rows.Close()
				return nil, scanErr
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
			rawRoadmaps = append(rawRoadmaps, rm)
		}
		if rErr := rows.Err(); rErr != nil {
			_ = rows.Close()
			return nil, rErr
		}
		_ = rows.Close()
		result = append(result, hydrateLocalRoadmaps(rawRoadmaps, allTasks)...)
	}

	// 2. 外部平台 Milestone 自动投影（__local__ / __builtin__ 视图不包含外部任务）
	if !localMode && !builtinMode {
		result = append(result, projectExternalRoadmaps(allTasks)...)
	}

	if result == nil {
		result = []Roadmap{}
	}
	return result, nil
}

func (s *Store) queryAllTasksForRoadmapsLocked(workspaceID string) ([]*TaskNode, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if isAllWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			WITH ranked AS (
				SELECT t.workspace_id, t.rel_dir,
				       ROW_NUMBER() OVER (
				         PARTITION BY ` + taskDedupKeyExpr + `
				         ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			)
			SELECT ` + taskSelectColumns + `
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1`)
	} else if isExternalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(`
			WITH ranked AS (
				SELECT t.workspace_id, t.rel_dir,
				       ROW_NUMBER() OVER (
				         PARTITION BY ` + taskDedupKeyExpr + `
				         ORDER BY ` + effectiveUpdatedExpr + ` DESC, t.archived DESC, t.workspace_id ASC
				       ) AS rn
				FROM ws_tasks t
				LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
				WHERE (` + externalWorkspaceFilterCond + `)
			)
			SELECT ` + taskSelectColumns + `
			FROM ranked r
			JOIN ws_tasks t ON t.workspace_id = r.workspace_id AND t.rel_dir = r.rel_dir
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE r.rn = 1`)
	} else if isBuiltinWorkspacesID(workspaceID) {
		rows, err = s.db.Query(
			`SELECT ` + taskSelectColumns + `
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE (` + builtinWorkspaceFilterCond + `)`,
		)
	} else if isLocalWorkspacesID(workspaceID) {
		rows, err = s.db.Query(
			`SELECT ` + taskSelectColumns + `
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE (` + localWorkspaceFilterCond + `)`,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT `+taskSelectColumns+`
			FROM ws_tasks t
			LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
			WHERE t.workspace_id = ?`,
			workspaceID,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := []*TaskNode{}
	for rows.Next() {
		node, scanErr := scanTaskRow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		tasks = append(tasks, node)
	}
	return tasks, rows.Err()
}

type sqlRowScanner interface {
	Scan(dest ...any) error
}

func scanTaskRow(rows sqlRowScanner) (*TaskNode, error) {
	var t TaskNode
	var archivedInt int
	var labelsJSON, dependsOnJSON, reposJSON, extRefJSON, docsJSON string
	if err := rows.Scan(
		&t.WorkspaceID, &t.WorkspaceName,
		&t.SourceKind, &t.ExternalID, &t.ExternalURL,
		&t.RelDir, &t.DirName, &archivedInt, &t.ArchiveMonth,
		&t.ID, &t.Name, &t.Title, &t.Description, &t.Status, &t.Priority,
		&t.Scope, &t.Author, &t.Assignee, &t.Roadmap, &t.Milestone, &t.Checkpoint, &labelsJSON,
		&t.Parent, &dependsOnJSON, &reposJSON, &t.Branch, &extRefJSON,
		&t.CreatedAt, &t.UpdatedAt, &t.CompletedAt, &docsJSON, &t.SourceHost,
	); err != nil {
		return nil, err
	}
	t.Archived = archivedInt != 0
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

func validateDocQuery(kind, relPath string) (string, string, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k != "task" && k != "spec" && k != "roadmap" {
		return "", "", ErrInvalidDocPath
	}
	cleaned := strings.TrimSpace(relPath)
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, "\\") || strings.Contains(cleaned, "\x00") {
		return "", "", ErrInvalidDocPath
	}
	norm := filepath.Clean(cleaned)
	if norm == "." || norm == ".." || strings.HasPrefix(norm, "..") || filepath.IsAbs(norm) {
		return "", "", ErrInvalidDocPath
	}
	if !strings.HasSuffix(strings.ToLower(norm), ".md") {
		return "", "", ErrInvalidDocPath
	}
	return k, filepath.ToSlash(norm), nil
}

func fileStateKey(fileKind, relPath string) string {
	return fileKind + ":" + relPath
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func marshalStringSliceJSON(s []string) string {
	if len(s) == 0 {
		return "[]"
	}
	b, err := json.Marshal(s)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func unmarshalStringSliceJSON(raw string) []string {
	if raw == "" || raw == "[]" || raw == "null" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}
