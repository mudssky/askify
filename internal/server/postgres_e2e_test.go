package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func TestPostgresMultiUserEndToEndIsolationAndAnonymousShare(t *testing.T) {
	t.Parallel()
	baseDSN := strings.TrimSpace(os.Getenv("ASKIFY_TEST_PG_DSN"))
	if baseDSN == "" {
		t.Skip("ASKIFY_TEST_PG_DSN not set; skipping PostgreSQL server E2E test")
	}
	adminDB, err := sql.Open("pgx", baseDSN)
	if err != nil {
		t.Fatalf("open pg admin db: %v", err)
	}
	schema := fmt.Sprintf("askify_srv_test_%d", time.Now().UnixNano())
	if _, err := adminDB.ExecContext(context.Background(), "CREATE SCHEMA "+schema); err != nil {
		_ = adminDB.Close()
		t.Fatalf("create pg schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminDB.ExecContext(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		_ = adminDB.Close()
	})

	parsed, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatalf("parse pg dsn: %v", err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()

	pgRepo, err := core.NewPostgresRepository(parsed.String())
	if err != nil {
		t.Fatalf("NewPostgresRepository: %v", err)
	}
	t.Cleanup(func() { _ = pgRepo.Close() })

	store, err := core.NewStore(core.StoreOptions{
		DataDir:    t.TempDir(),
		Repository: pgRepo,
	})
	if err != nil {
		t.Fatalf("core.NewStore(postgres): %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	wsReg, err := workspace.NewRegistryWithPostgresDB(pgRepo.DB(), pgRepo.Location(), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithPostgresDB: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	srv := New(Options{
		Store:      store,
		Workspaces: wsReg,
		Version:    "test-pg",
		Auth:       core.AuthConfig{Mode: core.AuthModeMultiUser},
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// 1. Setup initial admin Alice on PostgreSQL
	aliceJar, _ := cookiejar.New(nil)
	aliceClient := &http.Client{Jar: aliceJar}
	setupBody, _ := json.Marshal(map[string]string{
		"username":     "alice",
		"display_name": "Alice PG",
		"password":     strings.Repeat("a", 10),
	})
	res, err := aliceClient.Post(ts.URL+"/api/auth/setup", "application/json", bytes.NewReader(setupBody))
	if err != nil || res.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/auth/setup on PG failed: err=%v status=%v", err, res.StatusCode)
	}
	_ = res.Body.Close()

	// 2. Alice creates Ask + Builtin Workspace + Public Share
	itemRes, err := aliceClient.Post(ts.URL+"/api/items", "application/json",
		strings.NewReader(`{"kind":"ask","title":"PG Multi-User Ask"}`))
	if err != nil || itemRes.StatusCode != http.StatusCreated {
		t.Fatalf("alice create item on PG failed: err=%v", err)
	}
	var createdItem core.Item
	_ = json.NewDecoder(itemRes.Body).Decode(&createdItem)
	_ = itemRes.Body.Close()

	wsRes, err := aliceClient.Post(ts.URL+"/api/builtin/workspaces", "application/json",
		strings.NewReader(`{"id":"pg-proj","name":"PG Project"}`))
	if err != nil || wsRes.StatusCode != http.StatusCreated {
		t.Fatalf("alice create builtin workspace on PG failed: err=%v status=%v", err, wsRes.StatusCode)
	}
	_ = wsRes.Body.Close()

	shareRes, err := aliceClient.Post(ts.URL+"/api/shares", "application/json",
		strings.NewReader(`{"target_kind":"ask","target_id":"`+createdItem.ID+`","mode":"vote"}`))
	if err != nil || shareRes.StatusCode != http.StatusCreated {
		t.Fatalf("alice create share on PG failed: err=%v status=%v", err, shareRes.StatusCode)
	}
	var sharePayload struct {
		ShortCode string `json:"short_code"`
	}
	_ = json.NewDecoder(shareRes.Body).Decode(&sharePayload)
	_ = shareRes.Body.Close()

	// 3. Anonymous visitor accesses public share on PG without login
	anonRes, err := http.Get(ts.URL + "/api/share/" + sharePayload.ShortCode)
	if err != nil || anonRes.StatusCode != http.StatusOK {
		t.Fatalf("anonymous share on PG failed: err=%v status=%v", err, anonRes.StatusCode)
	}
	_ = anonRes.Body.Close()

	// 4. Invite Bob -> verify hard isolation on PG (cannot see Alice's item or builtin workspace)
	invRes, err := aliceClient.Post(ts.URL+"/api/admin/invites", "application/json",
		strings.NewReader(`{"role":"member","note":"pg team","max_uses":1}`))
	if err != nil || invRes.StatusCode != http.StatusCreated {
		t.Fatalf("create invite on PG failed: err=%v", err)
	}
	var invPayload struct {
		Invite core.UserInvite `json:"invite"`
	}
	_ = json.NewDecoder(invRes.Body).Decode(&invPayload)
	_ = invRes.Body.Close()

	bobJar, _ := cookiejar.New(nil)
	bobClient := &http.Client{Jar: bobJar}
	regBody, _ := json.Marshal(map[string]string{
		"invite_code": invPayload.Invite.Code,
		"username":    "bob",
		"password":    strings.Repeat("b", 10),
	})
	regRes, err := bobClient.Post(ts.URL+"/api/auth/register", "application/json", bytes.NewReader(regBody))
	if err != nil || regRes.StatusCode != http.StatusCreated {
		t.Fatalf("register bob on PG failed: err=%v status=%v", err, regRes.StatusCode)
	}
	_ = regRes.Body.Close()

	bobItemsRes, _ := bobClient.Get(ts.URL + "/api/items")
	var bobItems struct {
		Items []core.Item `json:"items"`
	}
	_ = json.NewDecoder(bobItemsRes.Body).Decode(&bobItems)
	_ = bobItemsRes.Body.Close()
	if len(bobItems.Items) != 0 {
		t.Fatalf("bob should not see alice items on PG, got %+v", bobItems.Items)
	}

	bobWSRes, _ := bobClient.Get(ts.URL + "/api/workspaces")
	var bobWS struct {
		Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	}
	_ = json.NewDecoder(bobWSRes.Body).Decode(&bobWS)
	_ = bobWSRes.Body.Close()
	if len(bobWS.Workspaces) != 0 {
		t.Fatalf("bob should not see alice builtin workspace on PG, got %+v", bobWS.Workspaces)
	}
}
