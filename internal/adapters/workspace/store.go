package workspace

import (
	"database/sql"
	"encoding/json"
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
// 也与主 HITL 数据库 agent-bench.db 物理隔离，避免大批量归档同步阻塞实时审阅写操作。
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
			assignee      TEXT NOT NULL DEFAULT '',
			parent        TEXT NOT NULL DEFAULT '',
			repos_json    TEXT NOT NULL DEFAULT '[]',
			branch        TEXT NOT NULL DEFAULT '',
			created_at    TEXT NOT NULL DEFAULT '',
			completed_at  TEXT NOT NULL DEFAULT '',
			docs_json     TEXT NOT NULL DEFAULT '[]',
			content_hash  TEXT NOT NULL DEFAULT '',
			mtime_ns      INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workspace_id, rel_dir)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_arch ON ws_tasks(workspace_id, archived, archive_month);`,
		`CREATE INDEX IF NOT EXISTS idx_ws_tasks_ws_status ON ws_tasks(workspace_id, status);`,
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
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("init workspace sqlite schema: %w", err)
		}
	}
	return nil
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
	s.mu.Lock()
	defer s.mu.Unlock()

	hashes := map[string]string{}
	rows, err := s.db.Query(
		`SELECT file_kind, rel_path, content_hash FROM ws_file_state WHERE workspace_id = ?`,
		workspaceID,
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

	var evCount int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM ws_events WHERE workspace_id = ?`, workspaceID).Scan(&evCount)

	return &WorkspaceHashes{
		WorkspaceID: workspaceID,
		Hashes:      hashes,
		EventCount:  evCount,
	}, nil
}

// ApplySync 在单事务内将一次增量同步批次原子写入 SQLite。
func (s *Store) ApplySync(payload SyncPayload, now time.Time) (SyncResult, error) {
	var res SyncResult
	wsID := strings.TrimSpace(payload.Workspace.ID)
	if wsID == "" {
		return res, fmt.Errorf("sync payload workspace.id is empty")
	}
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

	if _, err := tx.Exec(`
		INSERT INTO ws_workspaces (id, name, rel_path, kind, data_dir_name, source_host, source_mode, last_synced_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			rel_path = excluded.rel_path,
			kind = excluded.kind,
			data_dir_name = excluded.data_dir_name,
			source_host = CASE WHEN excluded.source_host != '' THEN excluded.source_host ELSE ws_workspaces.source_host END,
			source_mode = excluded.source_mode,
			last_synced_at = excluded.last_synced_at
	`, wsID, wsName, payload.Workspace.RelPath, kind, dataDirName, payload.Workspace.SourceHost, sourceMode, syncedAt); err != nil {
		return res, fmt.Errorf("upsert workspace %s: %w", wsID, err)
	}

	// 1. 删除已消失的任务、Spec、文档和文件状态
	for _, relDir := range payload.DeletedTaskDirs {
		if _, err := tx.Exec(`DELETE FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`, wsID, relDir); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_json' AND rel_path = ?`, wsID, relDir); err != nil {
			return res, err
		}
		res.TasksDeleted++
	}
	for _, relPath := range payload.DeletedSpecPaths {
		if _, err := tx.Exec(`DELETE FROM ws_specs WHERE workspace_id = ? AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'spec_doc' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		res.SpecsDeleted++
	}
	for _, relPath := range payload.DeletedTaskDocs {
		if _, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'task_doc' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		res.DocsDeleted++
	}
	for _, relPath := range payload.DeletedSpecDocs {
		if _, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'spec' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
		res.DocsDeleted++
	}
	for _, relPath := range payload.DeletedEventFiles {
		if _, err := tx.Exec(`DELETE FROM ws_file_state WHERE workspace_id = ? AND file_kind = 'event_file' AND rel_path = ?`, wsID, relPath); err != nil {
			return res, err
		}
	}

	// 2. 增量 Upsert 任务
	if len(payload.UpsertTasks) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO ws_tasks (
				workspace_id, rel_dir, dir_name, archived, archive_month,
				id, name, title, description, status, priority, scope, assignee,
				parent, repos_json, branch, created_at, completed_at, docs_json,
				content_hash, mtime_ns
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
				assignee = excluded.assignee,
				parent = excluded.parent,
				repos_json = excluded.repos_json,
				branch = excluded.branch,
				created_at = excluded.created_at,
				completed_at = excluded.completed_at,
				docs_json = excluded.docs_json,
				content_hash = excluded.content_hash,
				mtime_ns = excluded.mtime_ns
		`)
		if err != nil {
			return res, err
		}
		defer stmt.Close()

		for _, rec := range payload.UpsertTasks {
			t := rec.Task
			relDir := t.RelDir
			if relDir == "" {
				relDir = t.DirName
			}
			reposJSON := marshalStringSliceJSON(t.Repos)
			docsJSON := marshalStringSliceJSON(t.Docs)
			if _, err := stmt.Exec(
				wsID, relDir, t.DirName, boolToInt(t.Archived), t.ArchiveMonth,
				t.ID, t.Name, t.Title, t.Description, t.Status, t.Priority, t.Scope, t.Assignee,
				t.Parent, reposJSON, t.Branch, t.CreatedAt, t.CompletedAt, docsJSON,
				rec.ContentHash, rec.MtimeNs,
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
	return res, nil
}

// PruneLocalWorkspaces 清理在本地挂载扫描中已移除的工作区记录（保留 remote 跨机同步的工作区）。
func (s *Store) PruneLocalWorkspaces(activeLocalIDs map[string]bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`SELECT id FROM ws_workspaces WHERE source_mode = 'local'`)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil && !activeLocalIDs[id] {
			stale = append(stale, id)
		}
	}
	_ = rows.Close()
	if len(stale) == 0 {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	for _, id := range stale {
		for _, tbl := range []string{"ws_file_state", "ws_docs", "ws_specs", "ws_tasks", "ws_events", "ws_workspaces"} {
			col := "workspace_id"
			if tbl == "ws_workspaces" {
				col = "id"
			}
			if _, err := tx.Exec("DELETE FROM "+tbl+" WHERE "+col+" = ?", id); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

// ListWorkspaces 返回 SQLite 中全部已同步工作区的摘要列表。
func (s *Store) ListWorkspaces() ([]WorkspaceSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`
		SELECT
			w.id, w.name, w.rel_path, w.kind, w.data_dir_name, w.source_host, w.source_mode, w.last_synced_at,
			(SELECT COUNT(*) FROM ws_tasks t WHERE t.workspace_id = w.id AND t.archived = 0) AS active_tasks,
			(SELECT COUNT(*) FROM ws_tasks t WHERE t.workspace_id = w.id AND t.archived = 1) AS archived_tasks,
			(SELECT COUNT(*) FROM ws_specs s WHERE s.workspace_id = w.id) AS spec_count,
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
			&ws.ID, &ws.Name, &ws.RelPath, &kindStr, &ws.DataDirName,
			&ws.SourceHost, &ws.SourceMode, &ws.LastSyncedAt,
			&ws.ActiveTasks, &ws.ArchivedTasks, &ws.SpecCount, &ws.EventCount,
		); err != nil {
			return nil, err
		}
		ws.Kind = FrameworkKind(kindStr)
		ws.HasTasks = ws.ActiveTasks > 0 || ws.ArchivedTasks > 0
		ws.HasSpecs = ws.SpecCount > 0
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

// Overview 从 SQLite 快速读取单个工作区的完整观测快照（所有切片保证非 nil）。
func (s *Store) Overview(workspaceID string, days int, now time.Time) (*Overview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.getWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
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

	ws.ActiveTasks = stats.Active
	ws.ArchivedTasks = stats.Archived
	ws.SpecCount = specs.Summary.Total
	ws.EventCount = len(events)
	ws.HasTasks = stats.Active > 0 || stats.Archived > 0
	ws.HasSpecs = specs.Summary.Total > 0
	ws.HasTelemetry = len(events) > 0

	if tree == nil {
		tree = []*TaskNode{}
	}
	if activeTasks == nil {
		activeTasks = []*TaskNode{}
	}

	return &Overview{
		Workspace: *ws,
		TaskStats: stats,
		TaskTree:  tree,
		Tasks:     activeTasks,
		Specs:     specs,
		Telemetry: telemetry,
	}, nil
}

// ListTasks 从 SQLite 按活跃/归档、月份、状态与关键词（含已同步 Markdown 正文）查询任务。
func (s *Store) ListTasks(workspaceID string, filter TaskFilter) (*TaskListResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
		return nil, err
	}

	months, _, err := s.queryArchiveMonthsLocked(workspaceID)
	if err != nil {
		return nil, err
	}

	where := []string{"t.workspace_id = ?"}
	args := []any{workspaceID}

	if filter.Archived != nil {
		where = append(where, "t.archived = ?")
		args = append(args, boolToInt(*filter.Archived))
	}
	if m := strings.TrimSpace(filter.Month); m != "" && !strings.EqualFold(m, "all") {
		where = append(where, "t.archive_month = ?")
		args = append(args, m)
	}
	if st := strings.ToLower(strings.TrimSpace(filter.Status)); st != "" && st != "all" {
		where = append(where, "LOWER(t.status) = ?")
		args = append(args, st)
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(
			LOWER(t.title) LIKE ? OR
			LOWER(t.description) LIKE ? OR
			LOWER(t.dir_name) LIKE ? OR
			LOWER(t.id) LIKE ? OR
			LOWER(t.scope) LIKE ? OR
			LOWER(t.repos_json) LIKE ? OR
			EXISTS (
				SELECT 1 FROM ws_docs d
				WHERE d.workspace_id = t.workspace_id
				  AND d.kind = 'task'
				  AND d.task_rel_dir = t.rel_dir
				  AND LOWER(d.content) LIKE ?
			)
		)`)
		args = append(args, like, like, like, like, like, like, like)
	}

	whereSQL := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM ws_tasks t WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return nil, err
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

	orderSQL := `ORDER BY t.archived ASC, t.archive_month DESC, t.completed_at DESC, t.created_at DESC, t.dir_name DESC`
	querySQL := `
		SELECT t.rel_dir, t.dir_name, t.archived, t.archive_month,
		       t.id, t.name, t.title, t.description, t.status, t.priority,
		       t.scope, t.assignee, t.parent, t.repos_json, t.branch,
		       t.created_at, t.completed_at, t.docs_json
		FROM ws_tasks t
		WHERE ` + whereSQL + ` ` + orderSQL + ` LIMIT ? OFFSET ?`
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

// ListEvents 从 SQLite 过滤查询脱敏调用事件列表。
func (s *Store) ListEvents(workspaceID string, filter EventFilter, now time.Time) ([]TelemetryEvent, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
		return nil, 0, err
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
	if len(filtered) > limit {
		filtered = filtered[:limit]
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
		if err == sql.ErrNoRows {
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
		SELECT id, name, rel_path, kind, data_dir_name, source_host, source_mode, last_synced_at
		FROM ws_workspaces
		WHERE id = ?
	`, strings.TrimSpace(workspaceID)).Scan(
		&ws.ID, &ws.Name, &ws.RelPath, &kindStr, &ws.DataDirName,
		&ws.SourceHost, &ws.SourceMode, &ws.LastSyncedAt,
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

func (s *Store) queryTasksLocked(workspaceID string, archived bool) ([]*TaskNode, error) {
	rows, err := s.db.Query(`
		SELECT rel_dir, dir_name, archived, archive_month,
		       id, name, title, description, status, priority,
		       scope, assignee, parent, repos_json, branch,
		       created_at, completed_at, docs_json
		FROM ws_tasks
		WHERE workspace_id = ? AND archived = ?
	`, workspaceID, boolToInt(archived))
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
		return tasks[i].DirName < tasks[j].DirName
	})
	return tasks, nil
}

func (s *Store) queryArchiveMonthsLocked(workspaceID string) ([]ArchiveMonthStat, int, error) {
	rows, err := s.db.Query(`
		SELECT CASE WHEN archive_month = '' THEN '未分组' ELSE archive_month END AS m, COUNT(*)
		FROM ws_tasks
		WHERE workspace_id = ? AND archived = 1
		GROUP BY m
		ORDER BY m DESC
	`, workspaceID)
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
	rows, err := s.db.Query(`
		SELECT event_id, ts, action, subaction, duration_ms, ok, exit_code,
		       error_type, error_code, host, cwd_rel, scope, repos_json,
		       task_id, args_json, payload_json
		FROM ws_events
		WHERE workspace_id = ?
		ORDER BY ts DESC, event_id DESC
	`, workspaceID)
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
	rows, err := s.db.Query(`
		SELECT rel_path, title, status, scope, repos_json, last_verified,
		       has_frontmatter, legacy_format, size_bytes, line_count,
		       oversized, template_stub, unverified, stale, issues_json
		FROM ws_specs
		WHERE workspace_id = ?
		ORDER BY rel_path ASC
	`, workspaceID)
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

func scanTaskRow(rows *sql.Rows) (*TaskNode, error) {
	var t TaskNode
	var archivedInt int
	var reposJSON, docsJSON string
	if err := rows.Scan(
		&t.RelDir, &t.DirName, &archivedInt, &t.ArchiveMonth,
		&t.ID, &t.Name, &t.Title, &t.Description, &t.Status, &t.Priority,
		&t.Scope, &t.Assignee, &t.Parent, &reposJSON, &t.Branch,
		&t.CreatedAt, &t.CompletedAt, &docsJSON,
	); err != nil {
		return nil, err
	}
	t.Archived = archivedInt != 0
	t.Repos = unmarshalStringSliceJSON(reposJSON)
	t.Docs = unmarshalStringSliceJSON(docsJSON)
	return &t, nil
}

func validateDocQuery(kind, relPath string) (string, string, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k != "task" && k != "spec" {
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
