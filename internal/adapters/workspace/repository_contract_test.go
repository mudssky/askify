package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/storage/migrate"
	sqlitestorage "github.com/mudssky/askify/internal/storage/sqlite"
)

func TestLegacyWorkspaceSQLiteGooseBaseline(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "legacy-workspaces.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy ws sqlite: %v", err)
	}
	// 模拟历史旧版 workspaces.db（无 goose_db_version 表，且缺少 owner_user_id / updated_at / depends_on_json 等后期列）
	legacyDDL := []string{
		`CREATE TABLE ws_workspaces (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, rel_path TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL, data_dir_name TEXT NOT NULL, source_host TEXT NOT NULL DEFAULT '',
			source_mode TEXT NOT NULL DEFAULT 'local', last_synced_at TEXT NOT NULL DEFAULT ''
		);`,
		`CREATE TABLE ws_tasks (
			workspace_id TEXT NOT NULL, rel_dir TEXT NOT NULL, dir_name TEXT NOT NULL,
			archived INTEGER NOT NULL DEFAULT 0, archive_month TEXT NOT NULL DEFAULT '',
			id TEXT NOT NULL, name TEXT NOT NULL, title TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, priority TEXT NOT NULL DEFAULT '',
			scope TEXT NOT NULL DEFAULT '', assignee TEXT NOT NULL DEFAULT '',
			parent TEXT NOT NULL DEFAULT '', repos_json TEXT NOT NULL DEFAULT '[]',
			branch TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL DEFAULT '',
			completed_at TEXT NOT NULL DEFAULT '', docs_json TEXT NOT NULL DEFAULT '[]',
			content_hash TEXT NOT NULL DEFAULT '', mtime_ns INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (workspace_id, rel_dir)
		);`,
	}
	for _, stmt := range legacyDDL {
		if _, err := rawDB.Exec(stmt); err != nil {
			_ = rawDB.Close()
			t.Fatalf("seed legacy ws ddl: %v", err)
		}
	}
	if _, err := rawDB.Exec(
		`INSERT INTO ws_workspaces (id, name, rel_path, kind, data_dir_name, source_mode) VALUES ('legacy-proj', 'Legacy Proj', '', 'builtin', 'builtin', 'builtin')`,
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy ws: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO ws_tasks (workspace_id, rel_dir, dir_name, id, name, title, status, priority) VALUES ('legacy-proj', 'tsk-1', 'tsk-1', 'tsk-1', 'tsk-1', 'Legacy Task', 'planning', 'P1')`,
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy ws task: %v", err)
	}
	_ = rawDB.Close()

	st, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore upgrade legacy workspaces.db: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.ClaimLegacyBuiltinWorkspaces("usr_admin_1"); err != nil {
		t.Fatalf("ClaimLegacyBuiltinWorkspaces: %v", err)
	}
	list, err := st.ListWorkspaces()
	if err != nil || len(list) != 1 || list[0].OwnerUserID != "usr_admin_1" || list[0].ActiveTasks != 1 {
		t.Fatalf("expected legacy workspace preserved & claimed, got %+v err=%v", list, err)
	}
	migFS, _ := sqlitestorage.WorkspaceMigrationsFS()
	ver, err := migrate.CurrentVersion(context.Background(), goose.DialectSQLite3, st.db, migFS)
	if err != nil || ver < 1 {
		t.Fatalf("expected goose_db_version >= 1, got ver=%d err=%v", ver, err)
	}
}

func TestWorkspaceRepositoryContract_SQLite(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "ws-contract.db")
	st, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = st.Close() }()
	runWorkspaceRepositoryContractSuite(t, core.DBDriverSQLite, st)
}

func TestWorkspaceRepositoryContract_Postgres(t *testing.T) {
	t.Parallel()
	baseDSN := strings.TrimSpace(os.Getenv("ASKIFY_TEST_PG_DSN"))
	if baseDSN == "" {
		t.Skip("ASKIFY_TEST_PG_DSN not set; skipping PostgreSQL workspace contract test")
	}
	dsn, cleanup := createIsolatedWSPGSchemaDSN(t, baseDSN)
	t.Cleanup(cleanup)

	st, err := NewPostgresStore(dsn)
	if err != nil {
		t.Fatalf("NewPostgresStore: %v", err)
	}
	defer func() { _ = st.Close() }()
	runWorkspaceRepositoryContractSuite(t, core.DBDriverPostgres, st)
}

func createIsolatedWSPGSchemaDSN(t *testing.T, baseDSN string) (string, func()) {
	t.Helper()
	adminDB, err := sql.Open("pgx", baseDSN)
	if err != nil {
		t.Fatalf("open pg admin db: %v", err)
	}
	schema := fmt.Sprintf("askify_ws_test_%d", time.Now().UnixNano())
	if _, err := adminDB.ExecContext(context.Background(), "CREATE SCHEMA "+schema); err != nil {
		_ = adminDB.Close()
		t.Fatalf("create pg test schema %s: %v", schema, err)
	}
	parsed, err := url.Parse(baseDSN)
	if err != nil {
		_ = adminDB.Close()
		t.Fatalf("parse pg dsn: %v", err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	cleanup := func() {
		_, _ = adminDB.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		_ = adminDB.Close()
	}
	return parsed.String(), cleanup
}

func runWorkspaceRepositoryContractSuite(t *testing.T, expectedDriver string, repo Repository) {
	t.Helper()
	if repo.Driver() != expectedDriver {
		t.Fatalf("expected driver %q, got %q", expectedDriver, repo.Driver())
	}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	// 1. Builtin Workspace + ClaimLegacy + Roadmap + Milestone + Task + Docs
	ws, err := repo.CreateBuiltinWorkspace(CreateBuiltinWorkspaceRequest{
		ID:          "team-proj",
		Name:        "Team Project",
		Description: "Dual DB test workspace",
	}, now)
	if err != nil || ws.Kind != FrameworkBuiltin {
		t.Fatalf("CreateBuiltinWorkspace: ws=%+v err=%v", ws, err)
	}
	if err := repo.ClaimLegacyBuiltinWorkspaces("usr_alice"); err != nil {
		t.Fatalf("ClaimLegacyBuiltinWorkspaces: %v", err)
	}
	newName := "Team Project Renamed"
	ws, err = repo.UpdateBuiltinWorkspace(ws.ID, UpdateBuiltinWorkspaceRequest{Name: &newName}, now.Add(time.Minute))
	if err != nil || ws.Name != newName || ws.OwnerUserID != "usr_alice" {
		t.Fatalf("UpdateBuiltinWorkspace: ws=%+v err=%v", ws, err)
	}

	rm, err := repo.CreateBuiltinRoadmap(ws.ID, CreateBuiltinRoadmapRequest{
		ID:               "v1-release",
		Title:            "v1.0 Release",
		CheckpointPolicy: "milestone",
		DocMarkdown:      "# v1.0\n\nDual database release roadmap.",
	}, now)
	if err != nil || rm.DocPath == "" {
		t.Fatalf("CreateBuiltinRoadmap: rm=%+v err=%v", rm, err)
	}
	rm, err = repo.CreateBuiltinMilestone(ws.ID, rm.ID, CreateBuiltinMilestoneRequest{
		ID:    "m1-storage",
		Title: "Storage Layer",
	}, now)
	if err != nil || len(rm.Milestones) != 1 {
		t.Fatalf("CreateBuiltinMilestone: rm=%+v err=%v", rm, err)
	}

	detail, err := repo.CreateBuiltinTask(ws.ID, CreateBuiltinTaskRequest{
		Title:     "Implement PostgreSQL Adapter",
		Priority:  "P1",
		Status:    "in_progress",
		Roadmap:   rm.ID,
		Milestone: "m1-storage",
		Assignee:  "alice",
		Labels:    []string{"backend", "postgres"},
		Repos:     []string{"askify"},
		Docs: []BuiltinTaskDocInput{
			{Path: "prd.md", Title: "PRD", Content: "# Dual DB PRD\n\nUses goose/v3 + pgx/v5 + sqlc."},
		},
	}, now)
	if err != nil || detail.Task.ID == "" || len(detail.Docs) != 1 {
		t.Fatalf("CreateBuiltinTask: detail=%+v err=%v", detail, err)
	}
	// Sequential task ID check
	detail2, err := repo.CreateBuiltinTask(ws.ID, CreateBuiltinTaskRequest{
		Title:    "Write Contract Tests",
		Priority: "P2",
		Status:   "planning",
		Assignee: "bob",
		Labels:   []string{"testing"},
	}, now.Add(time.Second))
	if err != nil || detail2.Task.ID == detail.Task.ID {
		t.Fatalf("CreateBuiltinTask second: detail2=%+v err=%v", detail2, err)
	}

	// Put / Get / ReadDocument / Delete task doc
	if _, err := repo.PutBuiltinTaskDoc(detail.Task.ID, "notes.md", "Notes", "Implementation notes for JSONB", now); err != nil {
		t.Fatalf("PutBuiltinTaskDoc: %v", err)
	}
	if doc, err := repo.GetBuiltinTaskDoc(detail.Task.ID, "notes.md"); err != nil || !strings.Contains(doc.Content, "JSONB") {
		t.Fatalf("GetBuiltinTaskDoc: doc=%+v err=%v", doc, err)
	}
	if docResp, err := repo.ReadDocument(ws.ID, "task", detail.Task.ID+"/prd.md"); err != nil || !strings.Contains(docResp.Content, "goose/v3") {
		t.Fatalf("ReadDocument: doc=%+v err=%v", docResp, err)
	}
	if _, err := repo.DeleteBuiltinTaskDoc(detail.Task.ID, "notes.md", now); err != nil {
		t.Fatalf("DeleteBuiltinTaskDoc: %v", err)
	}

	// 2. Multi-dimensional ListTasks filters (labels JSONB, repos JSONB, assignee, priority, doc content query)
	filtered, err := repo.ListTasks(BuiltinWorkspacesID, TaskFilter{
		Statuses:   []string{"in_progress"},
		Priorities: []string{"P1"},
		Labels:     []string{"postgres"},
		Assignees:  []string{"alice"},
		Repos:      []string{"askify"},
		Milestones: []string{"m1-storage"},
		Query:      "goose/v3",
	})
	if err != nil || filtered.Total != 1 || len(filtered.Tasks) != 1 || filtered.Tasks[0].ID != detail.Task.ID {
		t.Fatalf("ListTasks multi-filter mismatch: res=%+v err=%v", filtered, err)
	}

	// Archive task2 + verify Overview & PruneArchivedTasks
	archTrue := true
	if _, err := repo.UpdateBuiltinTask(detail2.Task.ID, UpdateBuiltinTaskRequest{Archived: &archTrue}, now.Add(2*time.Second)); err != nil {
		t.Fatalf("UpdateBuiltinTask archive: %v", err)
	}
	ov, err := repo.Overview(ws.ID, 30, now)
	if err != nil || ov.TaskStats.Active != 1 || ov.TaskStats.Archived != 1 || len(ov.Roadmaps) != 1 {
		t.Fatalf("Overview mismatch: ov=%+v err=%v", ov, err)
	}
	if delT, _, err := repo.PruneArchivedTasks(ws.ID, ""); err != nil || delT != 1 {
		t.Fatalf("PruneArchivedTasks: delT=%d err=%v", delT, err)
	}

	// 3. ApplySync (local/remote workspace + specs + events + file states + hashes + prune)
	syncRes, err := repo.ApplySync(SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          "local-repo",
			Name:        "Local Repo",
			RelPath:     ".",
			RepoKey:     "github.com/example/demo",
			Kind:        FrameworkFernFlow,
			DataDirName: ".fernflow",
			SourceHost:  "devbox-a",
			SourceMode:  "local",
		},
		UpsertTasks: []SyncTaskRecord{
			{
				Task: TaskNode{
					RelDir:    "12-22-sync-task",
					DirName:   "12-22-sync-task",
					ID:        "12-22-sync-task",
					Name:      "12-22-sync-task",
					Title:     "Synced Local Task",
					Status:    "in_progress",
					Priority:  "P0",
					Labels:    []string{"sync"},
					Repos:     []string{"demo"},
					CreatedAt: now.Format(time.RFC3339),
				},
				ContentHash: "h1",
				MtimeNs:     now.UnixNano(),
			},
		},
		UpsertSpecs: []SyncSpecRecord{
			{
				Spec: SpecDoc{
					RelPath:        "backend/db.md",
					Title:          "DB Spec",
					Status:         "active",
					HasFrontmatter: true,
					Repos:          []string{"demo"},
				},
				ContentHash: "s1",
				MtimeNs:     now.UnixNano(),
			},
		},
		UpsertEvents: []TelemetryEvent{
			{
				EventID:    "ev-1",
				Timestamp:  now.Format(time.RFC3339),
				Action:     "task",
				Subaction:  "create",
				DurationMs: 12.5,
				OK:         true,
				Host:       "devbox-a",
				Payload:    map[string]any{"k": "v"},
			},
		},
		UpsertFileStates: []FileStateEntry{
			{FileKind: "task_json", RelPath: "12-22-sync-task", SizeBytes: 128, MtimeNs: now.UnixNano(), ContentHash: "h1"},
		},
	}, now)
	if err != nil || syncRes.TasksUpserted != 1 || syncRes.SpecsUpserted != 1 || syncRes.EventsInserted != 1 {
		t.Fatalf("ApplySync unexpected result: res=%+v err=%v", syncRes, err)
	}
	hashes, err := repo.GetHashesWithRepoKey("other-id", "github.com/example/demo", false)
	if err != nil || !hashes.Exists || hashes.WorkspaceID != "local-repo" || hashes.EventCount != 1 {
		t.Fatalf("GetHashesWithRepoKey mismatch: hashes=%+v err=%v", hashes, err)
	}
	evs, evTotal, err := repo.ListEvents("local-repo", EventFilter{}, now)
	if err != nil || evTotal != 1 || len(evs) != 1 || !evs[0].OK {
		t.Fatalf("ListEvents mismatch: evs=%+v total=%d err=%v", evs, evTotal, err)
	}
	// Read-only guard on synced workspace
	if err := repo.DeleteBuiltinWorkspace("local-repo"); !errors.Is(err, ErrBuiltinReadOnly) {
		t.Fatalf("expected ErrBuiltinReadOnly deleting synced workspace as builtin, got %v", err)
	}

	// PruneLocalWorkspaces removes local-repo but keeps builtin team-proj
	pruned, err := repo.PruneLocalWorkspaces(map[string]bool{})
	if err != nil || len(pruned) != 1 || pruned[0] != "local-repo" {
		t.Fatalf("PruneLocalWorkspaces: pruned=%+v err=%v", pruned, err)
	}
	if repo.CountWorkspaces() != 1 {
		t.Fatalf("expected only builtin workspace remaining, got %d", repo.CountWorkspaces())
	}

	// Cleanup builtin roadmap / task / workspace
	if _, err := repo.DeleteBuiltinMilestone(ws.ID, rm.ID, "m1-storage", now); err != nil {
		t.Fatalf("DeleteBuiltinMilestone: %v", err)
	}
	if err := repo.DeleteBuiltinRoadmap(ws.ID, rm.ID, now); err != nil {
		t.Fatalf("DeleteBuiltinRoadmap: %v", err)
	}
	if _, err := repo.DeleteBuiltinTask(detail.Task.ID, now); err != nil {
		t.Fatalf("DeleteBuiltinTask: %v", err)
	}
	if err := repo.DeleteBuiltinWorkspace(ws.ID); err != nil {
		t.Fatalf("DeleteBuiltinWorkspace: %v", err)
	}
	if repo.CountWorkspaces() != 0 {
		t.Fatalf("expected 0 workspaces after delete, got %d", repo.CountWorkspaces())
	}
}
