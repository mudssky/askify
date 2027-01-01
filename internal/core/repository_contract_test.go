package core

import (
	"context"
	"database/sql"
	"encoding/json"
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

	"github.com/mudssky/askify/internal/storage/migrate"
	sqlitestorage "github.com/mudssky/askify/internal/storage/sqlite"
)

func TestDatabaseConfigParsingAndMasking(t *testing.T) {
	t.Parallel()
	t.Run("default sqlite", func(t *testing.T) {
		var cfg DatabaseConfig
		if cfg.EffectiveDriver() != DBDriverSQLite || cfg.IsPostgres() {
			t.Fatalf("expected sqlite default, got %+v", cfg)
		}
	})

	t.Run("infer postgres from url", func(t *testing.T) {
		cfg := DatabaseConfig{URL: "postgresql://dbhost.example:5432/askify?sslmode=disable"}
		if cfg.EffectiveDriver() != DBDriverPostgres || !cfg.IsPostgres() {
			t.Fatalf("expected postgres inferred from url, got %+v", cfg)
		}
	})

	t.Run("env overrides and masking", func(t *testing.T) {
		testHost := "db.example.internal:5432"
		testDSN := (&url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword("askify_usr", "placeholder-token-val"),
			Host:     testHost,
			Path:     "/askify",
			RawQuery: "sslmode=disable",
		}).String()
		env := map[string]string{
			"ASKIFY_DB_DRIVER":    "postgres",
			"ASKIFY_DATABASE_URL": testDSN,
		}
		cfg, err := LoadLayeredConfig("", "", func(k string) string { return env[k] })
		if err != nil {
			t.Fatalf("LoadLayeredConfig: %v", err)
		}
		if !cfg.Database.IsPostgres() || cfg.Database.URL != testDSN {
			t.Fatalf("unexpected database config: %+v", cfg.Database)
		}
		masked := MaskDatabaseURL(cfg.Database.URL)
		if strings.Contains(masked, "placeholder-token-val") {
			t.Fatalf("expected password to be redacted in %q", masked)
		}
		if !strings.Contains(masked, testHost) {
			t.Fatalf("expected host preserved in masked url %q", masked)
		}
	})
}

func TestLegacySQLiteGooseMigrationBaseline(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "legacy-askify.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy sqlite: %v", err)
	}
	// 模拟历史旧版 askify.db（无 goose_db_version 表，也尚未存在多用户 users 等表）
	legacyDDL := []string{
		`CREATE TABLE items (
			id TEXT PRIMARY KEY, kind TEXT NOT NULL, status TEXT NOT NULL,
			priority TEXT NOT NULL DEFAULT 'normal', project TEXT NOT NULL DEFAULT '',
			host TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL, search_text TEXT NOT NULL DEFAULT '',
			payload TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
		);`,
		`CREATE VIRTUAL TABLE items_fts USING fts5(id UNINDEXED, search_text, tokenize = 'unicode61');`,
		`CREATE TABLE user_preferences (user_id TEXT PRIMARY KEY, payload TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1, updated_at TEXT NOT NULL);`,
		`CREATE TABLE standalone_artifacts (id TEXT PRIMARY KEY, kind TEXT NOT NULL, project TEXT NOT NULL DEFAULT '', pinned INTEGER NOT NULL DEFAULT 0, payload TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);`,
	}
	for _, stmt := range legacyDDL {
		if _, err := rawDB.Exec(stmt); err != nil {
			_ = rawDB.Close()
			t.Fatalf("seed legacy ddl: %v", err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	legacyItem := &Item{
		ID:        "it-legacy-001",
		Kind:      KindAsk,
		Status:    StatusPending,
		Priority:  PriorityNormal,
		Title:     "Legacy Ask Before Goose",
		CreatedAt: now,
		UpdatedAt: now,
	}
	itemBytes, _ := json.Marshal(legacyItem)
	if _, err := rawDB.Exec(
		`INSERT INTO items (id, kind, status, priority, project, host, source, title, search_text, payload, created_at, updated_at) VALUES (?, 'ask', 'pending', 'normal', '', '', '', ?, ?, ?, ?, ?)`,
		legacyItem.ID, legacyItem.Title, legacyItem.Title, string(itemBytes), now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy item: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO user_preferences (user_id, payload, version, updated_at) VALUES ('default', '{"theme":"sepia"}', 3, ?)`,
		now.Format(time.RFC3339Nano),
	); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy pref: %v", err)
	}
	_ = rawDB.Close()

	// 使用新版 goose/v3 SQLiteRepository 打开旧库
	repo, err := NewSQLiteRepository(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteRepository upgrade legacy db: %v", err)
	}
	defer func() { _ = repo.Close() }()

	items, err := repo.LoadAll()
	if err != nil || len(items) != 1 || items[0].ID != legacyItem.ID {
		t.Fatalf("expected legacy item preserved after goose baseline, got items=%+v err=%v", items, err)
	}
	pref, err := repo.GetUserPreferences(DefaultUserID)
	if err != nil || !pref.Exists || pref.Version != 3 {
		t.Fatalf("expected legacy preferences preserved, got pref=%+v err=%v", pref, err)
	}
	// 验证新表 users 已由 goose 自动建好且可写入
	if _, err := repo.AuthRepository().CreateUser(context.Background(), CreateUserInput{
		Username: "admin",
		Password: strings.Repeat("x", 12),
		Role:     UserRoleAdmin,
	}); err != nil {
		t.Fatalf("expected auth tables created by goose migration: %v", err)
	}
	migFS, _ := sqlitestorage.CoreMigrationsFS()
	ver, err := migrate.CurrentVersion(context.Background(), goose.DialectSQLite3, repo.db, migFS)
	if err != nil || ver < 1 {
		t.Fatalf("expected goose_db_version >= 1, got ver=%d err=%v", ver, err)
	}
}

func TestCoreRepositoryContract_SQLite(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "contract.db")
	openRepo := func(t *testing.T) (Repository, AuthRepository) {
		t.Helper()
		repo, err := NewSQLiteRepository(dbPath)
		if err != nil {
			t.Fatalf("NewSQLiteRepository: %v", err)
		}
		auth := repo.AuthRepository()
		return repo, auth
	}
	runCoreRepositoryContractSuite(t, DBDriverSQLite, openRepo)
}

func TestCoreRepositoryContract_Postgres(t *testing.T) {
	t.Parallel()
	baseDSN := strings.TrimSpace(os.Getenv("ASKIFY_TEST_PG_DSN"))
	if baseDSN == "" {
		t.Skip("ASKIFY_TEST_PG_DSN not set; skipping PostgreSQL contract test")
	}
	dsn, cleanup := createIsolatedPGSchemaDSN(t, baseDSN)
	t.Cleanup(cleanup)

	openRepo := func(t *testing.T) (Repository, AuthRepository) {
		t.Helper()
		repo, err := NewPostgresRepository(dsn)
		if err != nil {
			t.Fatalf("NewPostgresRepository: %v", err)
		}
		auth := repo.AuthRepository()
		return repo, auth
	}
	runCoreRepositoryContractSuite(t, DBDriverPostgres, openRepo)
}

func createIsolatedPGSchemaDSN(t *testing.T, baseDSN string) (string, func()) {
	t.Helper()
	adminDB, err := sql.Open("pgx", baseDSN)
	if err != nil {
		t.Fatalf("open pg admin db: %v", err)
	}
	schema := fmt.Sprintf("askify_test_%d", time.Now().UnixNano())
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

func runCoreRepositoryContractSuite(
	t *testing.T,
	expectedDriver string,
	openRepo func(t *testing.T) (Repository, AuthRepository),
) {
	t.Helper()
	repo, auth := openRepo(t)
	defer func() { _ = repo.Close() }()

	if repo.Driver() != expectedDriver {
		t.Fatalf("expected driver %q, got %q", expectedDriver, repo.Driver())
	}
	if strings.TrimSpace(repo.Location()) == "" {
		t.Fatalf("expected non-empty repository location")
	}

	now := time.Now().UTC().Truncate(time.Millisecond)

	// 1. Items CRUD + Search (English prefix + CJK + punctuation)
	it1 := &Item{
		ID:        "it-contract-01",
		Kind:      KindAsk,
		Status:    StatusPending,
		Priority:  PriorityHigh,
		Project:   "askify-dual-db",
		Title:     "PostgreSQL 迁移方案确认",
		Summary:   "验证 goose/v3 + pgx/v5 + sqlc 双库检索",
		CreatedAt: now,
		UpdatedAt: now,
	}
	it2 := &Item{
		ID:        "it-contract-02",
		Kind:      KindVisual,
		Status:    StatusAnswered,
		Priority:  PriorityNormal,
		Project:   "other-proj",
		Title:     "Frontend Motion Polish",
		CreatedAt: now.Add(time.Second),
		UpdatedAt: now.Add(time.Second),
	}
	if err := repo.UpsertItem(it1); err != nil {
		t.Fatalf("UpsertItem it1: %v", err)
	}
	if err := repo.UpsertItem(it2); err != nil {
		t.Fatalf("UpsertItem it2: %v", err)
	}
	loadedItems, err := repo.LoadAll()
	if err != nil || len(loadedItems) != 2 {
		t.Fatalf("LoadAll items: len=%d err=%v", len(loadedItems), err)
	}
	if hits, err := repo.SearchItemIDs("迁移方案"); err != nil || !hits[it1.ID] || hits[it2.ID] {
		t.Fatalf("CJK search mismatch: hits=%+v err=%v", hits, err)
	}
	if hits, err := repo.SearchItemIDs("PostgreSQL"); err != nil || !hits[it1.ID] {
		t.Fatalf("English search mismatch: hits=%+v err=%v", hits, err)
	}
	if hits, err := repo.SearchItemIDs("goose/v3"); err != nil || !hits[it1.ID] {
		t.Fatalf("Punctuation search mismatch: hits=%+v err=%v", hits, err)
	}

	// 2. User Preferences (empty -> upsert -> deep merge -> version increment)
	emptyPref, err := repo.GetUserPreferences("usr_alice")
	if err != nil || emptyPref.Exists || emptyPref.Version != 0 {
		t.Fatalf("expected non-existent pref, got %+v err=%v", emptyPref, err)
	}
	p1, err := repo.UpsertUserPreferences("usr_alice", json.RawMessage(`{"theme":"sepia","ui":{"density":"compact"}}`), false, now)
	if err != nil || !p1.Exists || p1.Version != 1 {
		t.Fatalf("UpsertUserPreferences initial: pref=%+v err=%v", p1, err)
	}
	p2, err := repo.UpsertUserPreferences("usr_alice", json.RawMessage(`{"ui":{"sidebar":"wide"}}`), true, now.Add(time.Second))
	if err != nil || p2.Version != 2 {
		t.Fatalf("UpsertUserPreferences merge: pref=%+v err=%v", p2, err)
	}
	var merged map[string]any
	_ = json.Unmarshal(p2.Preferences, &merged)
	uiMap, _ := merged["ui"].(map[string]any)
	if merged["theme"] != "sepia" || uiMap["density"] != "compact" || uiMap["sidebar"] != "wide" {
		t.Fatalf("expected deep merged preferences, got %s", string(p2.Preferences))
	}

	// 3. Standalone Artifacts & Scoped Artifact Folders
	art := &StandaloneArtifact{
		ID:        "art-contract-01",
		Kind:      "markdown",
		Project:   "askify",
		Title:     "Dual DB Spec",
		Pinned:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := repo.UpsertArtifact(art); err != nil {
		t.Fatalf("UpsertArtifact: %v", err)
	}
	arts, err := repo.LoadAllArtifacts()
	if err != nil || len(arts) != 1 || !arts[0].Pinned {
		t.Fatalf("LoadAllArtifacts: arts=%+v err=%v", arts, err)
	}
	if err := repo.DeleteArtifact(art.ID); err != nil {
		t.Fatalf("DeleteArtifact: %v", err)
	}
	if err := repo.DeleteArtifact(art.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting missing artifact, got %v", err)
	}

	if err := repo.UpsertArtifactFolder(&ArtifactFolder{OwnerUserID: "usr_alice", Path: "specs/v1", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("UpsertArtifactFolder alice: %v", err)
	}
	if err := repo.UpsertArtifactFolder(&ArtifactFolder{OwnerUserID: "usr_bob", Path: "specs/v1", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatalf("UpsertArtifactFolder bob: %v", err)
	}
	folders, err := repo.LoadAllArtifactFolders()
	if err != nil || len(folders) != 2 {
		t.Fatalf("LoadAllArtifactFolders: len=%d err=%v", len(folders), err)
	}
	if err := repo.DeleteArtifactFolder(ScopedFolderKey("usr_bob", "specs/v1")); err != nil {
		t.Fatalf("DeleteArtifactFolder bob: %v", err)
	}

	// 4. Notices (upsert, readOnly clear, full clear)
	n1 := &Notice{ID: "ntc-1", Level: NoticeInfo, Title: "Read Notice", Read: true, CreatedAt: now, LastSeenAt: now}
	n2 := &Notice{ID: "ntc-2", Level: NoticeWarn, Title: "Unread Notice", Read: false, CreatedAt: now, LastSeenAt: now.Add(time.Second)}
	if err := repo.UpsertNotice(n1); err != nil {
		t.Fatalf("UpsertNotice n1: %v", err)
	}
	if err := repo.UpsertNotice(n2); err != nil {
		t.Fatalf("UpsertNotice n2: %v", err)
	}
	if deleted, err := repo.DeleteNotices(true); err != nil || deleted != 1 {
		t.Fatalf("DeleteNotices(readOnly=true): deleted=%d err=%v", deleted, err)
	}
	if err := repo.DeleteNotice(n2.ID); err != nil {
		t.Fatalf("DeleteNotice n2: %v", err)
	}
	if err := repo.DeleteNotice(n2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound deleting missing notice, got %v", err)
	}

	// 5. Share meta, links, votes, device aliases, visits
	salt1, err := repo.GetOrCreateShareMeta("device_fp_salt", "salt-abc")
	if err != nil || salt1 != "salt-abc" {
		t.Fatalf("GetOrCreateShareMeta initial: %q err=%v", salt1, err)
	}
	salt2, err := repo.GetOrCreateShareMeta("device_fp_salt", "salt-other")
	if err != nil || salt2 != "salt-abc" {
		t.Fatalf("GetOrCreateShareMeta idempotent: %q err=%v", salt2, err)
	}
	link := &ShareLink{
		ID:           "shr-1",
		ShortCode:    "abc12345",
		TargetKind:   ShareTargetAsk,
		TargetID:     it1.ID,
		Mode:         ShareModeVote,
		HasPasscode:  true,
		PasscodeHash: "hash-val",
		Salt:         "salt-val",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.UpsertShareLink(link); err != nil {
		t.Fatalf("UpsertShareLink: %v", err)
	}
	links, err := repo.LoadAllShareLinks()
	if err != nil || len(links) != 1 || links[0].PasscodeHash != "hash-val" {
		t.Fatalf("LoadAllShareLinks: %+v err=%v", links, err)
	}
	vote := &ShareVote{
		ID:           "sv-1",
		ShareID:      link.ID,
		ItemID:       it1.ID,
		VoterKeyHash: "vk-1",
		DeviceFPHash: "fp-1",
		Role:         "voter",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.UpsertShareVote(vote); err != nil {
		t.Fatalf("UpsertShareVote: %v", err)
	}
	if votes, err := repo.LoadAllShareVotes(); err != nil || len(votes) != 1 {
		t.Fatalf("LoadAllShareVotes: %+v err=%v", votes, err)
	}
	if err := repo.UpsertDeviceAlias(&VoterDeviceAlias{DeviceFPHash: "fp-1", Alias: "Alice Phone", UpdatedAt: now}); err != nil {
		t.Fatalf("UpsertDeviceAlias: %v", err)
	}
	if aliases, err := repo.LoadAllDeviceAliases(); err != nil || len(aliases) != 1 {
		t.Fatalf("LoadAllDeviceAliases: %+v err=%v", aliases, err)
	}
	if err := repo.DeleteDeviceAlias("fp-1"); err != nil {
		t.Fatalf("DeleteDeviceAlias: %v", err)
	}
	visit := &ShareVisit{ID: "vis-1", ShareID: link.ID, VisitorFPHash: "fp-1", UASummary: "Chrome", DeviceClass: "desktop", VisitedAt: now}
	if err := repo.InsertShareVisit(visit); err != nil {
		t.Fatalf("InsertShareVisit: %v", err)
	}
	// Idempotent duplicate insert
	if err := repo.InsertShareVisit(visit); err != nil {
		t.Fatalf("InsertShareVisit duplicate should be ignored: %v", err)
	}
	if visits, err := repo.LoadAllShareVisits(); err != nil || len(visits) != 1 {
		t.Fatalf("LoadAllShareVisits: %+v err=%v", visits, err)
	}

	// 6. AuthRepository full contract
	runAuthRepositoryContractSuite(t, auth)

	// 7. Re-open same DB and confirm persistence survives restart
	_ = repo.Close()
	reopened, reopenedAuth := openRepo(t)
	defer func() { _ = reopened.Close() }()
	reItems, err := reopened.LoadAll()
	if err != nil || len(reItems) != 2 {
		t.Fatalf("expected 2 items after reopen, got %d err=%v", len(reItems), err)
	}
	if has, err := reopenedAuth.HasAnyUsers(context.Background()); err != nil || !has {
		t.Fatalf("expected persisted users after reopen, got has=%v err=%v", has, err)
	}
}

func runAuthRepositoryContractSuite(t *testing.T, auth AuthRepository) {
	t.Helper()
	ctx := context.Background()

	if has, err := auth.HasAnyUsers(ctx); err != nil || has {
		t.Fatalf("expected empty users initially, got has=%v err=%v", has, err)
	}

	adminPass := "test-fixture-admin-01"
	admin, err := auth.CreateUser(ctx, CreateUserInput{
		Username:    "Alice",
		DisplayName: "Alice Admin",
		Password:    adminPass,
		Role:        UserRoleAdmin,
	})
	if err != nil || admin.Username != "alice" || admin.Role != UserRoleAdmin {
		t.Fatalf("CreateUser admin: user=%+v err=%v", admin, err)
	}
	// Duplicate username -> ErrConflict
	if _, err := auth.CreateUser(ctx, CreateUserInput{Username: "alice", Password: adminPass}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate username, got %v", err)
	}
	// AuthenticatePassword
	if authed, err := auth.AuthenticatePassword(ctx, "alice", adminPass); err != nil || authed.ID != admin.ID {
		t.Fatalf("AuthenticatePassword failed: user=%+v err=%v", authed, err)
	}
	if _, err := auth.AuthenticatePassword(ctx, "alice", "wrong-fixture-val"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on bad password, got %v", err)
	}

	// Guard: cannot disable or demote last active admin
	disableTrue := true
	memberRole := UserRoleMember
	if _, _, err := auth.UpdateUser(ctx, admin.ID, UpdateUserInput{Disabled: &disableTrue}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden disabling last admin, got %v", err)
	}
	if _, _, err := auth.UpdateUser(ctx, admin.ID, UpdateUserInput{Role: &memberRole}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden demoting last admin, got %v", err)
	}

	// Invites & registration
	inv, err := auth.CreateInvite(ctx, admin.ID, UserRoleMember, "team", 1, 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if invs, err := auth.ListInvites(ctx); err != nil || len(invs) != 1 {
		t.Fatalf("ListInvites: %+v err=%v", invs, err)
	}
	bob, err := auth.RegisterWithInvite(ctx, inv.Code, "bob", "Bob", "test-fixture-bob-02")
	if err != nil || bob.Role != UserRoleMember {
		t.Fatalf("RegisterWithInvite bob: user=%+v err=%v", bob, err)
	}
	if _, err := auth.RegisterWithInvite(ctx, inv.Code, "charlie", "Charlie", "test-fixture-c-03"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected exhausted invite ErrForbidden, got %v", err)
	}

	inv2, err := auth.CreateInvite(ctx, admin.ID, UserRoleMember, "revokable", 5, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite inv2: %v", err)
	}
	if err := auth.RevokeInvite(ctx, inv2.ID); err != nil {
		t.Fatalf("RevokeInvite: %v", err)
	}

	// Session & PAT lifecycle + immediate revocation on disable
	rawSess, _, err := auth.CreateSession(ctx, bob.ID, "contract-ua", time.Hour)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if u, err := auth.ValidateSession(ctx, rawSess); err != nil || u.ID != bob.ID {
		t.Fatalf("ValidateSession: u=%+v err=%v", u, err)
	}
	pat, err := auth.CreatePersonalToken(ctx, bob.ID, "Contract CLI", nil)
	if err != nil {
		t.Fatalf("CreatePersonalToken: %v", err)
	}
	if tokens, err := auth.ListPersonalTokens(ctx, bob.ID); err != nil || len(tokens) != 1 {
		t.Fatalf("ListPersonalTokens: %+v err=%v", tokens, err)
	}
	if u, err := auth.ValidatePersonalToken(ctx, pat.Plaintext); err != nil || u.ID != bob.ID {
		t.Fatalf("ValidatePersonalToken: u=%+v err=%v", u, err)
	}

	// Disable bob -> session & PAT must immediately fail
	_, revoked, err := auth.UpdateUser(ctx, bob.ID, UpdateUserInput{Disabled: &disableTrue})
	if err != nil || !revoked {
		t.Fatalf("UpdateUser disable bob: revoked=%v err=%v", revoked, err)
	}
	if _, err := auth.ValidateSession(ctx, rawSess); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected revoked session ErrUnauthorized, got %v", err)
	}
	if _, err := auth.ValidatePersonalToken(ctx, pat.Plaintext); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected revoked PAT ErrUnauthorized, got %v", err)
	}

	// Batch import & DingTalk union matching
	impRes, _ := auth.ImportUsers(ctx, []ImportUserRecord{
		{Username: "carol", DisplayName: "Carol Ding", DingTalkUnionID: "union_carol_contract"},
		{Username: "alice", DisplayName: "Alice Renamed"},
	}, true)
	if impRes.Created != 1 || impRes.Updated != 1 || len(impRes.Errors) != 0 {
		t.Fatalf("ImportUsers unexpected result: %+v", impRes)
	}
	dtUser, created, err := auth.FindOrCreateDingTalkUser(ctx, DingTalkProfile{
		UnionID: "union_carol_contract",
		Nick:    "Carol",
	}, DingTalkAuthConfig{})
	if err != nil || created || dtUser.Username != "carol" {
		t.Fatalf("FindOrCreateDingTalkUser existing: user=%+v created=%v err=%v", dtUser, created, err)
	}

	// BindDingTalkIdentity & UnbindDingTalkIdentity contract
	boundAdmin, err := auth.BindDingTalkIdentity(ctx, admin.ID, DingTalkProfile{
		UnionID: "union_admin_contract",
		OpenID:  "open_admin_contract",
	})
	if err != nil || boundAdmin.DingTalkUnionID != "union_admin_contract" {
		t.Fatalf("BindDingTalkIdentity admin: user=%+v err=%v", boundAdmin, err)
	}
	if _, err := auth.BindDingTalkIdentity(ctx, bob.ID, DingTalkProfile{
		UnionID: "union_admin_contract",
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden binding disabled user, got %v", err)
	}
	if _, err := auth.BindDingTalkIdentity(ctx, dtUser.ID, DingTalkProfile{
		UnionID: "union_admin_contract",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict binding already-used unionId, got %v", err)
	}
	if _, err := auth.UnbindDingTalkIdentity(ctx, dtUser.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected ErrForbidden unbinding passwordless user, got %v", err)
	}
	unboundAdmin, err := auth.UnbindDingTalkIdentity(ctx, admin.ID)
	if err != nil || unboundAdmin.DingTalkUnionID != "" {
		t.Fatalf("UnbindDingTalkIdentity admin: user=%+v err=%v", unboundAdmin, err)
	}

	// ListUsers ordering (admin first)
	users, err := auth.ListUsers(ctx)
	if err != nil || len(users) != 3 || users[0].Role != UserRoleAdmin {
		t.Fatalf("ListUsers: %+v err=%v", users, err)
	}
}
