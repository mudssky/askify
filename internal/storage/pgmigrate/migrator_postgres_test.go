//go:build !nopostgres

package pgmigrate

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func createIsolatedTestPGSchema(t *testing.T, baseDSN string) (string, func()) {
	t.Helper()
	adminDB, err := sql.Open("pgx", baseDSN)
	if err != nil {
		t.Fatalf("open pg admin db: %v", err)
	}
	schema := fmt.Sprintf("askify_pgmigrate_%d", time.Now().UnixNano())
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

// seedFullSQLiteFixture 通过真实 SQLite 迁移建库，并向 24 张白名单表全部写入至少 1 行代表性数据。
func seedFullSQLiteFixture(t *testing.T, dataDir string) (string, string) {
	t.Helper()
	ctx := context.Background()
	corePath := filepath.Join(dataDir, "askify.db")
	wsPath := filepath.Join(dataDir, "workspaces.db")

	// 1. 初始化最新 core SQLite schema（执行全部 core goose 迁移）
	coreRepo, err := core.NewSQLiteRepository(corePath)
	if err != nil {
		t.Fatalf("NewSQLiteRepository: %v", err)
	}
	if err := coreRepo.Close(); err != nil {
		t.Fatalf("close coreRepo: %v", err)
	}

	// 2. 初始化最新 workspace SQLite schema（执行全部 workspace goose 迁移）
	wsStore, err := workspace.NewStore(wsPath)
	if err != nil {
		t.Fatalf("workspace.NewStore: %v", err)
	}
	if err := wsStore.Close(); err != nil {
		t.Fatalf("close wsStore: %v", err)
	}

	nowStr := time.Date(2026, 12, 23, 8, 30, 0, 0, time.UTC).Format(time.RFC3339Nano)

	// 3. 写入全部 16 张 core 表样本数据（严格匹配 SQLite/PG schema，含边界值）
	cdb, err := sql.Open("sqlite", corePath)
	if err != nil {
		t.Fatalf("open core sqlite for seed: %v", err)
	}
	defer func() { _ = cdb.Close() }()

	coreStmts := []string{
		`INSERT INTO items (id, kind, status, priority, project, host, source, title, search_text, payload, created_at, updated_at)
		 VALUES ('it-mig-1', 'ask', 'pending', 'normal', 'askify', 'node-1', 'cli', 'Migration FullText Check', 'Migration FullText Check PostgreSQL',
		 '{"id":"it-mig-1","kind":"ask","status":"pending","priority":"normal","project":"askify","title":"Migration FullText Check","created_at":"` + nowStr + `","updated_at":"` + nowStr + `"}',
		 '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO user_preferences (user_id, payload, version, updated_at)
		 VALUES ('usr-mig-1', '{"theme":"paper"}', 3, '` + nowStr + `')`,
		`INSERT INTO standalone_artifacts (id, kind, project, pinned, payload, created_at, updated_at)
		 VALUES ('art-mig-1', 'markdown', 'askify', 1,
		 '{"id":"art-mig-1","project":"askify","title":"Spec Doc","kind":"markdown","folder_path":"docs/v0.7"}',
		 '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO artifact_folders (path, created_at, updated_at)
		 VALUES ('docs/v0.7', '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO notices (id, level, project, source, group_key, read, deferred, payload, created_at, last_seen_at)
		 VALUES ('nt-mig-1', 'info', 'askify', 'cli', 'grp-1', 0, 0,
		 '{"id":"nt-mig-1","project":"askify","level":"info","title":"Notice Title","body":"Body text","read":false,"created_at":"` + nowStr + `"}',
		 '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO share_meta (key, value) VALUES ('telemetry_config', '{"enabled":true,"retention_days":0}')`,
		`INSERT INTO share_links (id, short_code, target_kind, target_id, payload, created_at, updated_at)
		 VALUES ('sh-mig-1', 'sc-mig-1', 'item', 'it-mig-1',
		 '{"id":"sh-mig-1","short_code":"sc-mig-1","target_kind":"item","target_id":"it-mig-1"}',
		 '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO share_votes (id, share_id, item_id, voter_key_hash, device_fp_hash, role, payload, created_at, updated_at)
		 VALUES ('sv-mig-1', 'sh-mig-1', 'it-mig-1', 'vkh-1', 'dfp-1', 'voter', '{"choice":"A"}', '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO voter_device_aliases (device_fp_hash, payload, updated_at)
		 VALUES ('dfp-1', '{"device_fp_hash":"dfp-1","alias":"Alice Laptop"}', '` + nowStr + `')`,
		`INSERT INTO share_visits (id, share_id, visitor_fp_hash, ua_summary, device_class, visited_at)
		 VALUES ('vis-mig-1', 'sh-mig-1', 'vfp-1', 'Chrome/Linux', 'desktop', '` + nowStr + `')`,
		// 两条 user：均为空 dingtalk_union_id，验证 NULL 归一化不会触发 PG 唯一索引冲突，且空 last_login_at 转 NULL。
		`INSERT INTO users (id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at)
		 VALUES ('usr-mig-1', 'admin', 'Admin User', '', 'admin', 'scrypt$stub', '', '', 0, '` + nowStr + `', '` + nowStr + `', '')`,
		`INSERT INTO users (id, username, display_name, avatar_url, role, password_hash, dingtalk_union_id, dingtalk_open_id, disabled, created_at, updated_at, last_login_at)
		 VALUES ('usr-mig-2', 'member', 'Member User', '', 'member', 'scrypt$stub2', '', '', 0, '` + nowStr + `', '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO user_sessions (id, user_id, token_hash, user_agent, expires_at, created_at, last_seen_at)
		 VALUES ('sess-mig-1', 'usr-mig-1', 'hash-sess-1', 'Mozilla', '` + nowStr + `', '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO user_tokens (id, user_id, name, prefix, token_hash, last_used_at, expires_at, revoked_at, created_at)
		 VALUES ('pat-mig-1', 'usr-mig-1', 'CI Token', 'ask_1234', 'hash-pat-1', '', '', '', '` + nowStr + `')`,
		`INSERT INTO user_invites (id, code, role, note, max_uses, used_count, created_by_user_id, expires_at, revoked_at, created_at)
		 VALUES ('inv-mig-1', 'INVITE-MIG-1', 'member', 'team invite', 5, 1, 'usr-mig-1', '', '', '` + nowStr + `')`,
		`INSERT INTO telemetry_events (id, created_at, entry, agent, command, ok, exit_code, error_code, duration_ms, human_wait_ms, auto_released, asset_kind, user_id, username, auth_source, token_id, device_id, device_name, device_fp_hash, host, os, arch, client_version, meta)
		 VALUES ('tel-mig-1', '` + nowStr + `', 'cli', 'claude-code', 'ask', 1, 0, '', 120, 45, 0, 'markdown', 'usr-mig-1', 'admin', 'pat', 'pat-mig-1', 'dev-1', 'node-1', 'dfp-1', 'node-1', 'linux', 'amd64', '0.5.0', '{"from":"test"}')`,
		`INSERT INTO audit_logs (id, created_at, category, action, result, actor_user_id, actor_username, actor_role, auth_source, token_id, device_id, device_name, device_fp_hash, client_ip_hash, user_agent, target_type, target_id, summary, meta)
		 VALUES ('aud-mig-1', '` + nowStr + `', 'security', 'telemetry.config.update', 'success', 'usr-mig-1', 'admin', 'admin', 'session', '', 'dev-1', 'node-1', 'dfp-1', 'ip-hash-1', 'Mozilla', 'telemetry_config', 'global', 'updated retention', '{"retention_days":0}')`,
	}
	for i, stmt := range coreStmts {
		if _, err := cdb.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed core stmt #%d failed: %v", i, err)
		}
	}

	// 4. 写入全部 8 张 workspace 表样本数据
	wdb, err := sql.Open("sqlite", wsPath)
	if err != nil {
		t.Fatalf("open workspace sqlite for seed: %v", err)
	}
	defer func() { _ = wdb.Close() }()

	wsStmts := []string{
		`INSERT INTO ws_workspaces (id, owner_user_id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at)
		 VALUES ('ws-mig-1', 'usr-mig-1', 'askify', 'Askify repo', '/repo/askify', 'github.com/mudssky/askify', 'fernflow', '.fernflow', 'node-1', 'synced', '` + nowStr + `', '` + nowStr + `', '` + nowStr + `')`,
		`INSERT INTO ws_tasks (workspace_id, rel_dir, dir_name, archived, archive_month, id, name, title, description, status, priority, scope, author, assignee, roadmap, milestone, checkpoint, labels_json, parent, depends_on_json, repos_json, branch, source_kind, external_id, external_url, external_ref_json, created_at, updated_at, completed_at, docs_json, source_host, content_hash, mtime_ns)
		 VALUES ('ws-mig-1', 'tasks/12-23-pg-mig', '12-23-pg-mig', 0, '', '12-23-pg-mig', 'pg-mig', 'PG Migration', 'Move to PG', 'in_progress', 'P0', '', 'mudssky', 'mudssky', 'v0-workbench', 'v0-7', '', '["db"]', '', '[]', '["askify"]', 'main', '', '', '', '', '` + nowStr + `', '` + nowStr + `', '', '["prd.md"]', 'node-1', 'sha-task-1', 1798011000)`,
		`INSERT INTO ws_specs (workspace_id, rel_path, title, status, scope, repos_json, last_verified, has_frontmatter, legacy_format, size_bytes, line_count, oversized, template_stub, unverified, stale, issues_json, content_hash, mtime_ns)
		 VALUES ('ws-mig-1', '.fernflow/spec/db.md', 'DB Spec', 'ok', '', '["askify"]', '2026-12-23', 1, 0, 1024, 80, 0, 0, 0, 0, '[]', 'sha-spec-1', 1798011000)`,
		`INSERT INTO ws_roadmaps (workspace_id, id, slug, title, description, status, scope, naming, checkpoint_policy, created_at, updated_at, external_ref_json, doc_path, doc_summary, milestones_json, content_hash, mtime_ns)
		 VALUES ('ws-mig-1', 'v0-workbench', 'v0-workbench', 'Askify v0.x', 'Roadmap', 'active', '', 'version', 'milestone', '` + nowStr + `', '` + nowStr + `', '', '', '', '[{"id":"v0-7","title":"v0.7"}]', 'sha-rm-1', 1798011000)`,
		`INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
		 VALUES ('ws-mig-1', 'task', 'tasks/12-23-pg-mig/prd.md', 'tasks/12-23-pg-mig', 'PRD', '# Migration PRD', 16, 'sha-doc-1', 1798011000, '` + nowStr + `')`,
		`INSERT INTO ws_events (workspace_id, event_id, ts, action, subaction, duration_ms, ok, exit_code, error_type, error_code, host, cwd_rel, scope, repos_json, task_id, args_json, payload_json)
		 VALUES ('ws-mig-1', 'ev-mig-1', '` + nowStr + `', 'task', 'update', 25.5, 1, 0, '', '', 'node-1', '.', '', '["askify"]', '12-23-pg-mig', '["--status","in_progress"]', '{"ok":true}')`,
		`INSERT INTO ws_file_state (workspace_id, file_kind, rel_path, size_bytes, mtime_ns, content_hash)
		 VALUES ('ws-mig-1', 'doc', 'tasks/12-23-pg-mig/prd.md', 16, 1798011000, 'sha-doc-1')`,
		`INSERT INTO ws_sequences (prefix, seq)
		 VALUES ('ws-mig-1:task', 42)`,
	}
	for i, stmt := range wsStmts {
		if _, err := wdb.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("seed workspace stmt #%d failed: %v", i, err)
		}
	}

	return corePath, wsPath
}

func TestRunSQLiteToPostgres_AllTables(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("ASKIFY_TEST_PG_DSN"))
	if baseDSN == "" {
		t.Skip("ASKIFY_TEST_PG_DSN not set; skipping real PostgreSQL migration test")
	}
	pgDSN, cleanup := createIsolatedTestPGSchema(t, baseDSN)
	t.Cleanup(cleanup)

	ctx := context.Background()
	dataDir := t.TempDir()
	corePath, wsPath := seedFullSQLiteFixture(t, dataDir)

	// 1. Dry-Run：应通过所有校验且不向目标表写入任何行
	dryReport, err := Run(ctx, Options{
		DataDir:   dataDir,
		TargetDSN: pgDSN,
		Mode:      ModeEmpty,
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("Run dry-run failed: %v", err)
	}
	if !dryReport.DryRun || dryReport.TotalMigrated != 0 || dryReport.TotalSource != 25 {
		t.Fatalf("unexpected dry-run report: dry=%v source=%d migrated=%d", dryReport.DryRun, dryReport.TotalSource, dryReport.TotalMigrated)
	}
	if len(dryReport.Tables) != len(Catalog()) {
		t.Fatalf("expected %d table reports, got %d", len(Catalog()), len(dryReport.Tables))
	}
	for _, tr := range dryReport.Tables {
		if tr.SourceMissing || tr.SourceRows < 1 {
			t.Fatalf("fixture must exercise every table in importCatalog: table=%s missing=%v rows=%d", tr.Table, tr.SourceMissing, tr.SourceRows)
		}
		if tr.TargetAfter != 0 {
			t.Fatalf("dry-run should leave target empty, table=%s has %d rows", tr.Table, tr.TargetAfter)
		}
	}

	// 2. 正式迁移（mode=empty）
	rep, err := Run(ctx, Options{
		DataDir:   dataDir,
		TargetDSN: pgDSN,
		Mode:      ModeEmpty,
	})
	if err != nil {
		t.Fatalf("Run mode=empty failed: %v", err)
	}
	if rep.TotalMigrated != rep.TotalSource || rep.TotalMigrated != 25 {
		t.Fatalf("expected 25 migrated rows, got source=%d migrated=%d", rep.TotalSource, rep.TotalMigrated)
	}
	for _, tr := range rep.Tables {
		if tr.TargetAfter != tr.SourceRows {
			t.Fatalf("table %s mismatch: source=%d target_after=%d", tr.Table, tr.SourceRows, tr.TargetAfter)
		}
	}

	// 3. 通过生产 Repository 读回校验（含生成列 search_tsv 全文检索、Auth、遥测/审计与 Workspace）
	pgRepo, err := core.NewPostgresRepository(pgDSN)
	if err != nil {
		t.Fatalf("NewPostgresRepository after migration: %v", err)
	}
	defer func() { _ = pgRepo.Close() }()

	items, err := pgRepo.LoadAll()
	if err != nil {
		t.Fatalf("LoadAll from PG: %v", err)
	}
	if len(items) != 1 || items[0].ID != "it-mig-1" {
		t.Fatalf("unexpected migrated items: %#v", items)
	}
	notices, err := pgRepo.LoadAllNotices()
	if err != nil {
		t.Fatalf("LoadAllNotices from PG: %v", err)
	}
	if len(notices) != 1 || notices[0].ID != "nt-mig-1" {
		t.Fatalf("unexpected migrated notices: %#v", notices)
	}
	hits, err := pgRepo.SearchItemIDs("FullText")
	if err != nil || !hits["it-mig-1"] {
		t.Fatalf("expected PG generated search_tsv to match migrated item, got hits=%v err=%v", hits, err)
	}

	users, err := pgRepo.AuthRepository().ListUsers(ctx)
	if err != nil || len(users) != 2 {
		t.Fatalf("expected 2 migrated users, got len=%d err=%v", len(users), err)
	}
	telRes, err := pgRepo.QueryTelemetryEvents(core.TelemetryQuery{PageSize: 10})
	if err != nil || telRes.Total != 1 || len(telRes.Events) != 1 || telRes.Events[0].ID != "tel-mig-1" {
		t.Fatalf("unexpected migrated telemetry events: res=%#v err=%v", telRes, err)
	}
	auditRes, err := pgRepo.QueryAuditLogs(core.AuditQuery{PageSize: 10})
	if err != nil || auditRes.Total != 1 || len(auditRes.Entries) != 1 || auditRes.Entries[0].ID != "aud-mig-1" {
		t.Fatalf("unexpected migrated audit logs: res=%#v err=%v", auditRes, err)
	}

	pgWS, err := workspace.NewPostgresStore(pgDSN)
	if err != nil {
		t.Fatalf("NewPostgresStore after migration: %v", err)
	}
	defer func() { _ = pgWS.Close() }()
	wsList, err := pgWS.ListWorkspaces()
	if err != nil || len(wsList) != 1 || wsList[0].ID != "ws-mig-1" {
		t.Fatalf("unexpected migrated workspaces: %#v err=%v", wsList, err)
	}

	// 4. 目标非空时，mode=empty 必须拒绝写入
	if _, err := Run(ctx, Options{
		CoreDBPath:           corePath,
		WorkspacesDB:         wsPath,
		WorkspacesDBExplicit: true,
		TargetDSN:            pgDSN,
		Mode:                 ModeEmpty,
	}); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("expected mode=empty to reject non-empty target, got: %v", err)
	}

	// 5. mode=upsert 幂等重跑
	upsertRep, err := Run(ctx, Options{
		DataDir:   dataDir,
		TargetDSN: pgDSN,
		Mode:      ModeUpsert,
	})
	if err != nil {
		t.Fatalf("Run mode=upsert failed: %v", err)
	}
	if upsertRep.TotalMigrated != 25 {
		t.Fatalf("expected 25 upserted rows, got %d", upsertRep.TotalMigrated)
	}

	// 6. 修改源库一行后执行 mode=replace，确认目标被原子覆盖为最新值
	cdb, err := sql.Open("sqlite", corePath)
	if err != nil {
		t.Fatalf("reopen core sqlite: %v", err)
	}
	if _, err := cdb.ExecContext(ctx, `UPDATE share_meta SET value = '{"enabled":true,"retention_days":30}' WHERE key = 'telemetry_config'`); err != nil {
		t.Fatalf("update share_meta in sqlite: %v", err)
	}
	_ = cdb.Close()

	replaceRep, err := Run(ctx, Options{
		DataDir:   dataDir,
		TargetDSN: pgDSN,
		Mode:      ModeReplace,
	})
	if err != nil {
		t.Fatalf("Run mode=replace failed: %v", err)
	}
	if replaceRep.TotalMigrated != 25 {
		t.Fatalf("expected 25 replaced rows, got %d", replaceRep.TotalMigrated)
	}
	rawVal, err := pgRepo.GetOrCreateShareMeta("telemetry_config", "")
	if err != nil || !strings.Contains(rawVal, `"retention_days":30`) {
		t.Fatalf("expected replaced meta value in PG, got %q err=%v", rawVal, err)
	}
}
