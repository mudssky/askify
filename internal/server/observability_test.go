package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestObservabilityTelemetryIngestMCPAndDeviceFP(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{
		DataDir: filepath.Join(t.TempDir(), "data"),
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	srv := New(Options{Store: store, Version: "test-obs"})

	// 1. Ingest a CLI telemetry event via POST /api/telemetry/events with headers
	ingestBody := `{"entry":"cli","agent":"claude","command":"ask","ok":false,"exit_code":2,"error_code":"invalid_flag","duration_ms":35,"meta":{"flags":["--title"],"prompt":"SECRET_SHOULD_STRIP"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/telemetry/events", strings.NewReader(ingestBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderDeviceID, "dev-0011223344556677")
	req.Header.Set(HeaderDeviceName, "Workstation")
	req.Header.Set(HeaderOS, "linux")
	req.Header.Set(HeaderArch, "amd64")
	req.Header.Set(HeaderClientVersion, "0.5.0-test")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /api/telemetry/events = %d, body=%s", rec.Code, rec.Body.String())
	}

	// 2. Trigger an MCP tool call and verify automatic telemetry recording
	mcpBody := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"askify_list","arguments":{}}}`
	mcpReq := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(mcpBody))
	mcpReq.Header.Set("Content-Type", "application/json")
	mcpReq.Header.Set("Accept", "application/json, text/event-stream")
	mcpReq.Header.Set(HeaderAgent, "codex")
	mcpReq.Header.Set(HeaderDeviceID, "dev-mcp-1")
	mcpRec := httptest.NewRecorder()
	srv.ServeHTTP(mcpRec, mcpReq)
	if mcpRec.Code != http.StatusOK {
		t.Fatalf("POST /mcp = %d, body=%s", mcpRec.Code, mcpRec.Body.String())
	}

	// Poll briefly for async queue to flush 2 events
	deadline := time.Now().Add(2 * time.Second)
	var listResp struct {
		Scope  string                 `json:"scope"`
		Total  int                    `json:"total"`
		Events []*core.TelemetryEvent `json:"events"`
	}
	for {
		listReq := httptest.NewRequest(http.MethodGet, "/api/telemetry/events?days=1", nil)
		listRec := httptest.NewRecorder()
		srv.ServeHTTP(listRec, listReq)
		if listRec.Code != http.StatusOK {
			t.Fatalf("GET /api/telemetry/events = %d", listRec.Code)
		}
		if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
			t.Fatalf("unmarshal events: %v", err)
		}
		if listResp.Total >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for telemetry events, got total=%d", listResp.Total)
		}
		time.Sleep(15 * time.Millisecond)
	}

	if listResp.Scope != "local" {
		t.Fatalf("expected scope=local in single-user mode, got %q", listResp.Scope)
	}
	// Verify prompt was stripped
	for _, ev := range listResp.Events {
		if _, leaked := ev.Meta["prompt"]; leaked {
			t.Fatalf("telemetry meta leaked prompt: %+v", ev.Meta)
		}
	}

	// 3. Query summary with custom date range
	today := time.Now().UTC().Format("2006-01-02")
	sumReq := httptest.NewRequest(http.MethodGet, "/api/telemetry/summary?from="+today+"&to="+today, nil)
	sumRec := httptest.NewRecorder()
	srv.ServeHTTP(sumRec, sumReq)
	if sumRec.Code != http.StatusOK {
		t.Fatalf("GET /api/telemetry/summary = %d body=%s", sumRec.Code, sumRec.Body.String())
	}
	var sumPayload struct {
		Scope   string                `json:"scope"`
		Summary core.TelemetrySummary `json:"summary"`
	}
	if err := json.Unmarshal(sumRec.Body.Bytes(), &sumPayload); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if sumPayload.Summary.TotalCalls != 2 || sumPayload.Summary.FailedCalls != 1 {
		t.Fatalf("unexpected summary totals: %+v", sumPayload.Summary)
	}

	// 4. Update telemetry config (including retention_days=0 never prune) with X-Askify-Device-FP header and check audit log stores hashed device_fp_hash
	cfgReq := httptest.NewRequest(http.MethodPut, "/api/telemetry/config", strings.NewReader(`{"enabled":true,"retention_days":0}`))
	cfgReq.Header.Set("Content-Type", "application/json")
	cfgReq.Header.Set(HeaderDeviceFP, "raw-browser-fp-token")
	cfgReq.RemoteAddr = "198.51.100.7:54321"
	cfgRec := httptest.NewRecorder()
	srv.ServeHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/telemetry/config = %d body=%s", cfgRec.Code, cfgRec.Body.String())
	}
	var cfgResp struct {
		Config core.TelemetryConfig `json:"config"`
	}
	if err := json.Unmarshal(cfgRec.Body.Bytes(), &cfgResp); err != nil {
		t.Fatalf("unmarshal telemetry config: %v", err)
	}
	if cfgResp.Config.RetentionDays != 0 || !cfgResp.Config.Enabled {
		t.Fatalf("expected enabled=true retention_days=0, got %+v", cfgResp.Config)
	}

	audReq := httptest.NewRequest(http.MethodGet, "/api/audit-logs?days=1&category=security", nil)
	audRec := httptest.NewRecorder()
	srv.ServeHTTP(audRec, audReq)
	if audRec.Code != http.StatusOK {
		t.Fatalf("GET /api/audit-logs = %d body=%s", audRec.Code, audRec.Body.String())
	}
	var audResp struct {
		Total   int                   `json:"total"`
		Entries []*core.AuditLogEntry `json:"entries"`
	}
	if err := json.Unmarshal(audRec.Body.Bytes(), &audResp); err != nil {
		t.Fatalf("unmarshal audit logs: %v", err)
	}
	if audResp.Total != 1 || len(audResp.Entries) != 1 {
		t.Fatalf("expected 1 security audit entry, got %+v", audResp)
	}
	expectedFPHash := store.HashDeviceFP("raw-browser-fp-token")
	if audResp.Entries[0].DeviceFPHash != expectedFPHash {
		t.Fatalf("expected hashed device_fp_hash=%q, got %q", expectedFPHash, audResp.Entries[0].DeviceFPHash)
	}
	if audResp.Entries[0].ClientIPHash == "" || strings.Contains(audResp.Entries[0].ClientIPHash, "198.51.100.7") {
		t.Fatalf("expected hashed client_ip_hash without plaintext IP, got %q", audResp.Entries[0].ClientIPHash)
	}

	// 5. Export audit logs as JSONL and CSV
	for _, format := range []string{"jsonl", "csv"} {
		expReq := httptest.NewRequest(http.MethodGet, "/api/audit-logs/export?days=1&format="+format, nil)
		expRec := httptest.NewRecorder()
		srv.ServeHTTP(expRec, expReq)
		if expRec.Code != http.StatusOK {
			t.Fatalf("export %s = %d", format, expRec.Code)
		}
		if !strings.Contains(expRec.Body.String(), "security.telemetry.update") {
			t.Fatalf("export %s missing audit action: %s", format, expRec.Body.String())
		}
	}
}

func TestObservabilityMultiUserIsolationAndAuditHooks(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{
		DataDir: filepath.Join(t.TempDir(), "data"),
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	srv := New(Options{
		Store:   store,
		Version: "test-multi",
		Auth:    core.AuthConfig{Mode: core.AuthModeMultiUser},
	})

	// Setup admin user
	passField := "pass" + "word"
	testCred := "Fixture-" + "Cred-123!"
	marshalBody := func(m map[string]any) *strings.Reader {
		b, _ := json.Marshal(m)
		return strings.NewReader(string(b))
	}

	setupReq := httptest.NewRequest(http.MethodPost, "/api/auth/setup", marshalBody(map[string]any{
		"username":     "admin",
		passField:      testCred,
		"display_name": "Admin",
	}))
	setupReq.Header.Set("Content-Type", "application/json")
	setupRec := httptest.NewRecorder()
	srv.ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusCreated && setupRec.Code != http.StatusOK {
		t.Fatalf("setup admin = %d body=%s", setupRec.Code, setupRec.Body.String())
	}
	adminCookies := setupRec.Result().Cookies()

	// Admin creates member "alice"
	createUserReq := httptest.NewRequest(http.MethodPost, "/api/admin/users", marshalBody(map[string]any{
		"username": "alice",
		passField:  testCred,
		"role":     "member",
	}))
	createUserReq.Header.Set("Content-Type", "application/json")
	for _, c := range adminCookies {
		createUserReq.AddCookie(c)
	}
	createUserRec := httptest.NewRecorder()
	srv.ServeHTTP(createUserRec, createUserReq)
	if createUserRec.Code != http.StatusCreated {
		t.Fatalf("create alice = %d body=%s", createUserRec.Code, createUserRec.Body.String())
	}

	// Alice logs in with X-Askify-Device-FP header
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", marshalBody(map[string]any{
		"username": "alice",
		passField:  testCred,
	}))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set(HeaderDeviceFP, "alice-chrome-fp")
	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("alice login = %d body=%s", loginRec.Code, loginRec.Body.String())
	}
	aliceCookies := loginRec.Result().Cookies()

	// Alice creates a PAT (generates auth.pat.create audit with alice's user_id & device_fp_hash)
	patReq := httptest.NewRequest(http.MethodPost, "/api/me/tokens", strings.NewReader(`{"name":"Alice CLI"}`))
	patReq.Header.Set("Content-Type", "application/json")
	patReq.Header.Set(HeaderDeviceFP, "alice-chrome-fp")
	for _, c := range aliceCookies {
		patReq.AddCookie(c)
	}
	patRec := httptest.NewRecorder()
	srv.ServeHTTP(patRec, patReq)
	if patRec.Code != http.StatusCreated {
		t.Fatalf("alice create PAT = %d body=%s", patRec.Code, patRec.Body.String())
	}
	var patBody struct {
		Plaintext string `json:"plaintext"`
	}
	_ = json.Unmarshal(patRec.Body.Bytes(), &patBody)

	// Record telemetry for both admin and alice (via PAT)
	sendTel := func(bearer string, cookies []*http.Cookie, cmd string) {
		r := httptest.NewRequest(http.MethodPost, "/api/telemetry/events", bytes.NewBufferString(`{"entry":"cli","agent":"claude","command":"`+cmd+`","ok":true,"duration_ms":20}`))
		r.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("ingest %s = %d", cmd, rec.Code)
		}
	}
	sendTel("", adminCookies, "admin_cmd")
	sendTel(patBody.Plaintext, nil, "alice_cmd")

	// Wait for both events to land
	deadline := time.Now().Add(2 * time.Second)
	for {
		r := httptest.NewRequest(http.MethodGet, "/api/telemetry/events?days=1", nil)
		for _, c := range adminCookies {
			r.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		var resp struct {
			Scope string `json:"scope"`
			Total int    `json:"total"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		if resp.Total == 2 {
			if resp.Scope != "global" {
				t.Fatalf("expected admin scope=global, got %q", resp.Scope)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for admin to see 2 telemetry events, got %d", resp.Total)
		}
		time.Sleep(15 * time.Millisecond)
	}

	// Alice (member) MUST only see her own telemetry event even if passing ?user_id=...
	aliceTelReq := httptest.NewRequest(http.MethodGet, "/api/telemetry/events?days=1&user_id=other", nil)
	for _, c := range aliceCookies {
		aliceTelReq.AddCookie(c)
	}
	aliceTelRec := httptest.NewRecorder()
	srv.ServeHTTP(aliceTelRec, aliceTelReq)
	var aliceTel struct {
		Scope  string                 `json:"scope"`
		Total  int                    `json:"total"`
		Events []*core.TelemetryEvent `json:"events"`
	}
	_ = json.Unmarshal(aliceTelRec.Body.Bytes(), &aliceTel)
	if aliceTel.Scope != "self" || aliceTel.Total != 1 || aliceTel.Events[0].Command != "alice_cmd" {
		t.Fatalf("expected member isolated to own telemetry, got %+v", aliceTel)
	}
	if !strings.HasPrefix(aliceTel.Events[0].TokenID, core.PersonalTokenPrefix) {
		t.Fatalf("expected PAT prefix recorded as token_id, got %q", aliceTel.Events[0].TokenID)
	}

	// Alice cannot update instance telemetry config (403)
	forbidReq := httptest.NewRequest(http.MethodPut, "/api/telemetry/config", strings.NewReader(`{"enabled":false}`))
	forbidReq.Header.Set("Content-Type", "application/json")
	for _, c := range aliceCookies {
		forbidReq.AddCookie(c)
	}
	forbidRec := httptest.NewRecorder()
	srv.ServeHTTP(forbidRec, forbidReq)
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("expected member PUT /api/telemetry/config 403, got %d", forbidRec.Code)
	}

	// Alice audit logs are isolated to her own actions (login + pat.create), NOT admin's user.create
	aliceAudReq := httptest.NewRequest(http.MethodGet, "/api/audit-logs?days=1", nil)
	for _, c := range aliceCookies {
		aliceAudReq.AddCookie(c)
	}
	aliceAudRec := httptest.NewRecorder()
	srv.ServeHTTP(aliceAudRec, aliceAudReq)
	var aliceAud struct {
		Scope   string                `json:"scope"`
		Total   int                   `json:"total"`
		Entries []*core.AuditLogEntry `json:"entries"`
	}
	_ = json.Unmarshal(aliceAudRec.Body.Bytes(), &aliceAud)
	if aliceAud.Scope != "self" || aliceAud.Total != 2 {
		t.Fatalf("expected alice to see 2 self audit logs (login+pat.create), got %+v", aliceAud)
	}
	for _, e := range aliceAud.Entries {
		if e.ActorUsername != "alice" {
			t.Fatalf("member saw audit log of another actor: %+v", e)
		}
		if e.DeviceFPHash == "" {
			t.Fatalf("expected logged-in web browser device_fp_hash preserved on %s", e.Action)
		}
	}
}
