package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func TestMultiUserEndToEndIsolationAnonymousShareAndDisableRevocation(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	wsReg, err := workspace.NewRegistryWithDB(filepath.Join(dataDir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	// Seed pre-existing single-user legacy data before turning on multi-user
	legacyItem, err := store.CreateItem(core.CreateItemRequest{Kind: core.KindAsk, Title: "Legacy Pre-Team Ask"})
	if err != nil {
		t.Fatalf("CreateItem legacy: %v", err)
	}
	if _, err := wsReg.CreateBuiltinWorkspace(workspace.CreateBuiltinWorkspaceRequest{
		ID:   "legacy-proj",
		Name: "Legacy Builtin Project",
	}); err != nil {
		t.Fatalf("CreateBuiltinWorkspace legacy: %v", err)
	}

	srv := New(Options{
		Store:      store,
		Workspaces: wsReg,
		Version:    "test",
		Auth: core.AuthConfig{
			Mode: core.AuthModeMultiUser,
		},
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// 1. /api/health reports multi-user & needs_setup=true without leaking pending counts
	resp, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	var health map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&health)
	_ = resp.Body.Close()
	if health["auth_mode"] != "multi-user" || health["needs_setup"] != true || health["pending_count"].(float64) != 0 {
		t.Fatalf("unexpected unauthenticated health: %+v", health)
	}

	// Unauthenticated /api/items must return 401
	unauthResp, err := http.Get(ts.URL + "/api/items")
	if err != nil {
		t.Fatalf("GET /api/items unauth: %v", err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthenticated /api/items, got %d", unauthResp.StatusCode)
	}

	// 2. Setup first admin Alice (claims legacy item + legacy builtin workspace)
	aliceJar, _ := cookiejar.New(nil)
	aliceClient := &http.Client{Jar: aliceJar}
	aliceSetupBody, _ := json.Marshal(map[string]string{
		"username":     "alice",
		"display_name": "Alice",
		"password":     strings.Repeat("a", 10),
	})
	setupRes, err := aliceClient.Post(ts.URL+"/api/auth/setup", "application/json", bytes.NewReader(aliceSetupBody))
	if err != nil || setupRes.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/auth/setup failed: status=%v err=%v", setupRes.StatusCode, err)
	}
	_ = setupRes.Body.Close()

	// Alice sees claimed legacy item
	aliceItemsResp, err := aliceClient.Get(ts.URL + "/api/items")
	if err != nil {
		t.Fatalf("GET /api/items alice: %v", err)
	}
	var aliceItems struct {
		Items []core.Item `json:"items"`
	}
	_ = json.NewDecoder(aliceItemsResp.Body).Decode(&aliceItems)
	_ = aliceItemsResp.Body.Close()
	if len(aliceItems.Items) != 1 || aliceItems.Items[0].ID != legacyItem.ID {
		t.Fatalf("alice expected claimed legacy item, got %+v", aliceItems.Items)
	}

	// 3. Alice creates invite -> Bob registers -> Bob creates personal PAT
	invRes, err := aliceClient.Post(ts.URL+"/api/admin/invites", "application/json",
		strings.NewReader(`{"role":"member","note":"dev team","max_uses":2}`))
	if err != nil || invRes.StatusCode != http.StatusCreated {
		t.Fatalf("create invite failed: err=%v", err)
	}
	var invPayload struct {
		Invite core.UserInvite `json:"invite"`
	}
	_ = json.NewDecoder(invRes.Body).Decode(&invPayload)
	_ = invRes.Body.Close()

	bobJar, _ := cookiejar.New(nil)
	bobClient := &http.Client{Jar: bobJar}
	regBody, _ := json.Marshal(map[string]string{
		"invite_code":  invPayload.Invite.Code,
		"username":     "bob",
		"display_name": "Bob",
		"password":     strings.Repeat("b", 10),
	})
	regRes, err := bobClient.Post(ts.URL+"/api/auth/register", "application/json", bytes.NewReader(regBody))
	if err != nil || regRes.StatusCode != http.StatusCreated {
		t.Fatalf("register bob failed: err=%v status=%v", err, regRes.StatusCode)
	}
	var bobReg struct {
		User core.UserSummary `json:"user"`
	}
	_ = json.NewDecoder(regRes.Body).Decode(&bobReg)
	_ = regRes.Body.Close()

	patRes, err := bobClient.Post(ts.URL+"/api/me/tokens", "application/json",
		strings.NewReader(`{"name":"Bob CLI"}`))
	if err != nil || patRes.StatusCode != http.StatusCreated {
		t.Fatalf("create bob PAT failed: err=%v", err)
	}
	var bobPAT core.CreatedPersonalAccessToken
	_ = json.NewDecoder(patRes.Body).Decode(&bobPAT)
	_ = patRes.Body.Close()
	if !strings.HasPrefix(bobPAT.Plaintext, core.PersonalTokenPrefix) {
		t.Fatalf("unexpected PAT prefix: %q", bobPAT.Plaintext)
	}

	// 4. Hard isolation: Bob creates his own Ask via PAT; Bob cannot see Alice's item or builtin workspace
	createBobReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/items",
		strings.NewReader(`{"kind":"ask","title":"Bob Private Ask"}`))
	createBobReq.Header.Set("Authorization", "Bearer "+bobPAT.Plaintext)
	createBobReq.Header.Set("Content-Type", "application/json")
	createBobResp, err := http.DefaultClient.Do(createBobReq)
	if err != nil || createBobResp.StatusCode != http.StatusCreated {
		t.Fatalf("bob PAT create item failed: err=%v status=%v", err, createBobResp.StatusCode)
	}
	_ = createBobResp.Body.Close()

	// Bob listing /api/items sees only 1 item (his own)
	bobItemsResp, err := bobClient.Get(ts.URL + "/api/items")
	if err != nil {
		t.Fatalf("bob GET /api/items: %v", err)
	}
	var bobItems struct {
		Items []core.Item `json:"items"`
	}
	_ = json.NewDecoder(bobItemsResp.Body).Decode(&bobItems)
	_ = bobItemsResp.Body.Close()
	if len(bobItems.Items) != 1 || bobItems.Items[0].Title != "Bob Private Ask" {
		t.Fatalf("bob should only see own item, got %+v", bobItems.Items)
	}

	// Bob probing Alice's item by ID gets 404
	probeResp, _ := bobClient.Get(ts.URL + "/api/items/" + legacyItem.ID)
	_ = probeResp.Body.Close()
	if probeResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when bob probes alice item, got %d", probeResp.StatusCode)
	}

	// Bob cannot access /api/admin/users (403)
	adminProbe, _ := bobClient.Get(ts.URL + "/api/admin/users")
	_ = adminProbe.Body.Close()
	if adminProbe.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for member accessing /api/admin/users, got %d", adminProbe.StatusCode)
	}

	// Bob does NOT see Alice's legacy builtin workspace
	bobWSResp, _ := bobClient.Get(ts.URL + "/api/workspaces")
	var bobWS struct {
		Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	}
	_ = json.NewDecoder(bobWSResp.Body).Decode(&bobWS)
	_ = bobWSResp.Body.Close()
	if len(bobWS.Workspaces) != 0 {
		t.Fatalf("bob should not see alice builtin workspaces, got %+v", bobWS.Workspaces)
	}

	// 5. Public share domain /api/share/{code} still works 100% anonymously in multi-user mode!
	shareCreateRes, err := aliceClient.Post(ts.URL+"/api/shares", "application/json",
		strings.NewReader(`{"target_kind":"ask","target_id":"`+legacyItem.ID+`","mode":"vote"}`))
	if err != nil || shareCreateRes.StatusCode != http.StatusCreated {
		t.Fatalf("alice create share failed: err=%v status=%v", err, shareCreateRes.StatusCode)
	}
	var createdShare struct {
		ShortCode string `json:"short_code"`
	}
	_ = json.NewDecoder(shareCreateRes.Body).Decode(&createdShare)
	_ = shareCreateRes.Body.Close()

	anonShareResp, err := http.Get(ts.URL + "/api/share/" + createdShare.ShortCode)
	if err != nil || anonShareResp.StatusCode != http.StatusOK {
		t.Fatalf("anonymous visitor must access public share in multi-user mode: status=%v err=%v", anonShareResp.StatusCode, err)
	}
	_ = anonShareResp.Body.Close()

	// 6. Admin disables Bob -> Bob's session Cookie AND PAT immediately return 401
	disableReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/admin/users/"+bobReg.User.ID,
		strings.NewReader(`{"disabled":true}`))
	disableReq.Header.Set("Content-Type", "application/json")
	disableResp, err := aliceClient.Do(disableReq)
	if err != nil || disableResp.StatusCode != http.StatusOK {
		t.Fatalf("disable bob failed: err=%v status=%v", err, disableResp.StatusCode)
	}
	_ = disableResp.Body.Close()

	revokedSessResp, _ := bobClient.Get(ts.URL + "/api/items")
	_ = revokedSessResp.Body.Close()
	if revokedSessResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for disabled bob session, got %d", revokedSessResp.StatusCode)
	}

	revokedPATReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/items", nil)
	revokedPATReq.Header.Set("Authorization", "Bearer "+bobPAT.Plaintext)
	revokedPATResp, _ := http.DefaultClient.Do(revokedPATReq)
	_ = revokedPATResp.Body.Close()
	if revokedPATResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for disabled bob PAT, got %d", revokedPATResp.StatusCode)
	}
}

func TestDingTalkOAuthWebAndDesktopLoopbackFlow(t *testing.T) {
	t.Parallel()
	// Mock DingTalk Open Platform v2 API
	mockDing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/oauth2/userAccessToken":
			writeJSON(w, http.StatusOK, map[string]string{"accessToken": "dt_tok_xyz"})
		case "/v1.0/contact/users/me":
			if r.Header.Get("x-acs-dingtalk-access-token") != "dt_tok_xyz" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			writeJSON(w, http.StatusOK, core.DingTalkProfile{
				UnionID: "union_ding_001",
				OpenID:  "open_ding_001",
				Nick:    "WangWu",
				Email:   "wangwu@company.com",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mockDing.Close)

	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := New(Options{
		Store:   store,
		Version: "test",
		Auth: core.AuthConfig{
			Mode: core.AuthModeMultiUser,
			DingTalk: core.DingTalkAuthConfig{
				ClientID:     "ding_app_id",
				ClientSecret: "ding_app_secret",
			},
		},
	})
	srv.dingTalk.apiBaseURL = mockDing.URL
	srv.dingTalk.authBaseURL = "https://login.dingtalk.com/oauth2/auth"

	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// Reject non-loopback desktop_callback (SSRF/open-redirect protection)
	badRes, _ := noRedirect.Get(ts.URL + "/api/auth/dingtalk/start?desktop_callback=" + url.QueryEscape("https://evil.example.com/_desktop/auth/callback"))
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on non-loopback desktop_callback, got %d", badRes.StatusCode)
	}

	// Valid desktop loopback start -> extract state -> callback -> redirects to loopback with PAT
	desktopCB := "http://127.0.0.1:41999/_desktop/auth/callback"
	startRes, err := noRedirect.Get(ts.URL + "/api/auth/dingtalk/start?desktop_callback=" + url.QueryEscape(desktopCB))
	if err != nil || startRes.StatusCode != http.StatusFound {
		t.Fatalf("dingtalk start failed: status=%v err=%v", startRes.StatusCode, err)
	}
	loc, _ := url.Parse(startRes.Header.Get("Location"))
	_ = startRes.Body.Close()
	state := loc.Query().Get("state")
	if state == "" {
		t.Fatalf("expected non-empty oauth state")
	}

	cbRes, err := noRedirect.Get(ts.URL + "/api/auth/dingtalk/callback?authCode=fake_code&state=" + url.QueryEscape(state))
	if err != nil || cbRes.StatusCode != http.StatusFound {
		t.Fatalf("dingtalk callback failed: status=%v err=%v", cbRes.StatusCode, err)
	}
	cbLoc, _ := url.Parse(cbRes.Header.Get("Location"))
	_ = cbRes.Body.Close()
	pat := cbLoc.Query().Get("token")
	if !strings.HasPrefix(pat, core.PersonalTokenPrefix) || cbLoc.Query().Get("username") != "wangwu" {
		t.Fatalf("unexpected desktop callback redirect: %s", cbLoc.String())
	}

	// Verify minted PAT authenticates /api/me
	meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+pat)
	meResp, err := http.DefaultClient.Do(meReq)
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/me with DingTalk PAT failed: status=%v err=%v", meResp.StatusCode, err)
	}
	_ = meResp.Body.Close()
}

func TestDingTalkOAuthCorpIDEnforcement(t *testing.T) {
	t.Parallel()
	var returnedCorpID string
	mockDing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/oauth2/userAccessToken":
			writeJSON(w, http.StatusOK, map[string]string{
				"accessToken": "dt_tok_corp",
				"corpId":      returnedCorpID,
			})
		case "/v1.0/contact/users/me":
			writeJSON(w, http.StatusOK, core.DingTalkProfile{
				UnionID: "union_corp_001",
				Nick:    "CorpUser",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockDing.Close()

	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := New(Options{
		Store:   store,
		Version: "test",
		Auth: core.AuthConfig{
			Mode: core.AuthModeMultiUser,
			DingTalk: core.DingTalkAuthConfig{
				ClientID:     "ding_app_id",
				ClientSecret: "ding_app_secret",
				CorpID:       "ding_expected_corp",
			},
		},
	})
	srv.dingTalk.apiBaseURL = mockDing.URL
	srv.dingTalk.authBaseURL = mockDing.URL + "/oauth2/auth"
	ts := httptest.NewServer(srv)
	defer ts.Close()

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	runCallback := func() *http.Response {
		t.Helper()
		startRes, err := noRedirect.Get(ts.URL + "/api/auth/dingtalk/start")
		if err != nil || startRes.StatusCode != http.StatusFound {
			t.Fatalf("dingtalk start failed: status=%v err=%v", startRes.StatusCode, err)
		}
		loc, _ := url.Parse(startRes.Header.Get("Location"))
		_ = startRes.Body.Close()
		if loc.Query().Get("scope") != "openid corpid" || loc.Query().Get("corpId") != "ding_expected_corp" {
			t.Fatalf("expected corpid scope & corpId in authorize URL, got %s", loc.String())
		}
		cbRes, err := noRedirect.Get(ts.URL + "/api/auth/dingtalk/callback?authCode=code1&state=" + url.QueryEscape(loc.Query().Get("state")))
		if err != nil {
			t.Fatalf("dingtalk callback failed: %v", err)
		}
		return cbRes
	}

	// 1. Mismatched corpId must be rejected and must not set session cookie.
	returnedCorpID = "ding_other_corp"
	badResp := runCallback()
	badLoc := badResp.Header.Get("Location")
	badCookies := badResp.Cookies()
	_ = badResp.Body.Close()
	if !strings.Contains(badLoc, "auth_error=dingtalk_token_failed") || len(badCookies) > 0 {
		t.Fatalf("expected corpId mismatch rejection, loc=%q cookies=%d", badLoc, len(badCookies))
	}

	// 2. Matching corpId succeeds and issues session cookie.
	returnedCorpID = "ding_expected_corp"
	okResp := runCallback()
	okLoc := okResp.Header.Get("Location")
	okCookies := okResp.Cookies()
	_ = okResp.Body.Close()
	if okLoc != "/" || len(okCookies) == 0 {
		t.Fatalf("expected corpId match success, loc=%q cookies=%d", okLoc, len(okCookies))
	}
}

func TestDingTalkBindAndUnbindForExistingUser(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := t.Context()
	testLocalCred := "test-" + strings.Repeat("a", 10)
	admin, err := store.Auth().CreateUser(ctx, core.CreateUserInput{
		Username:    "owner",
		DisplayName: "Owner",
		Password:    testLocalCred,
		Role:        core.UserRoleAdmin,
	})
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	member, err := store.Auth().CreateUser(ctx, core.CreateUserInput{
		Username:    "teammate",
		DisplayName: "Teammate",
		Password:    testLocalCred,
		Role:        core.UserRoleMember,
	})
	if err != nil {
		t.Fatalf("CreateUser teammate: %v", err)
	}
	dtOnly, _, err := store.Auth().FindOrCreateDingTalkUser(ctx, core.DingTalkProfile{
		UnionID: "union_only_dt",
		OpenID:  "open_only_dt",
		Nick:    "DTOnly",
	}, core.DingTalkAuthConfig{})
	if err != nil {
		t.Fatalf("FindOrCreateDingTalkUser dtOnly: %v", err)
	}

	activeUnionID := "union_owner_bind"
	fakeDT := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/oauth2/userAccessToken":
			writeJSON(w, http.StatusOK, map[string]any{"accessToken": "dt_bind_tok"})
		case "/v1.0/contact/users/me":
			writeJSON(w, http.StatusOK, map[string]any{
				"unionId": activeUnionID,
				"openId":  "open_" + activeUnionID,
				"nick":    "OwnerDT",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fakeDT.Close)

	srv := New(Options{
		Store:   store,
		Version: "test-dt-bind",
		Auth: core.AuthConfig{
			Mode: core.AuthModeMultiUser,
			DingTalk: core.DingTalkAuthConfig{
				ClientID:     "dt_client_bind",
				ClientSecret: "dt_secret_bind",
			},
		},
	})
	srv.dingTalk.apiBaseURL = fakeDT.URL
	srv.dingTalk.authBaseURL = "https://login.dingtalk.com/oauth2/auth"
	ts := httptest.NewServer(srv.handler)
	t.Cleanup(ts.Close)

	ownerPAT, err := store.Auth().CreatePersonalToken(ctx, admin.ID, "owner-cli", nil)
	if err != nil {
		t.Fatalf("CreatePersonalToken owner: %v", err)
	}
	memberPAT, err := store.Auth().CreatePersonalToken(ctx, member.ID, "member-cli", nil)
	if err != nil {
		t.Fatalf("CreatePersonalToken member: %v", err)
	}
	dtOnlyPAT, err := store.Auth().CreatePersonalToken(ctx, dtOnly.ID, "dtonly-cli", nil)
	if err != nil {
		t.Fatalf("CreatePersonalToken dtOnly: %v", err)
	}

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	startBind := func(pat string) string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/me/dingtalk/bind", strings.NewReader(`{"next":"/profile"}`))
		req.Header.Set("Authorization", "Bearer "+pat)
		req.Header.Set("Content-Type", "application/json")
		res, err := noRedirect.Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("start bind failed: status=%v err=%v", res.StatusCode, err)
		}
		defer func() { _ = res.Body.Close() }()
		var payload struct {
			AuthorizeURL string `json:"authorize_url"`
		}
		if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
			t.Fatalf("decode authorize_url: %v", err)
		}
		parsed, err := url.Parse(payload.AuthorizeURL)
		if err != nil {
			t.Fatalf("parse authorize_url: %v", err)
		}
		return parsed.Query().Get("state")
	}

	// 1. Existing password-only admin binds DingTalk -> redirects to /profile?dingtalk_bind=ok, no extra user created.
	state := startBind(ownerPAT.Plaintext)
	cbRes, err := noRedirect.Get(ts.URL + "/api/auth/dingtalk/callback?authCode=code_bind&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatalf("bind callback: %v", err)
	}
	cbLoc := cbRes.Header.Get("Location")
	_ = cbRes.Body.Close()
	if cbRes.StatusCode != http.StatusFound || cbLoc != "/profile?dingtalk_bind=ok" {
		t.Fatalf("expected bind success redirect, status=%d loc=%q", cbRes.StatusCode, cbLoc)
	}
	users, _ := store.Auth().ListUsers(ctx)
	if len(users) != 3 {
		t.Fatalf("bind must not create duplicate user, got %d users", len(users))
	}
	refreshedOwner, _ := store.Auth().GetUserByID(ctx, admin.ID)
	if refreshedOwner.DingTalkUnionID != "union_owner_bind" || refreshedOwner.Role != core.UserRoleAdmin {
		t.Fatalf("owner not properly bound: %+v", refreshedOwner)
	}

	// 2. Another user trying to bind the same DingTalk unionId is rejected with dingtalk_already_bound.
	state2 := startBind(memberPAT.Plaintext)
	cbConflict, err := noRedirect.Get(ts.URL + "/api/auth/dingtalk/callback?authCode=code_bind2&state=" + url.QueryEscape(state2))
	if err != nil {
		t.Fatalf("conflict bind callback: %v", err)
	}
	conflictLoc := cbConflict.Header.Get("Location")
	_ = cbConflict.Body.Close()
	if conflictLoc != "/profile?dingtalk_bind_error=dingtalk_already_bound" {
		t.Fatalf("expected conflict redirect, got %q", conflictLoc)
	}

	// 3. Passwordless DingTalk-only user cannot unbind (anti-lockout -> 403).
	unbindBlockedReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/me/dingtalk", http.NoBody)
	unbindBlockedReq.Header.Set("Authorization", "Bearer "+dtOnlyPAT.Plaintext)
	unbindBlockedRes, err := noRedirect.Do(unbindBlockedReq)
	if err != nil {
		t.Fatalf("unbind passwordless: %v", err)
	}
	_ = unbindBlockedRes.Body.Close()
	if unbindBlockedRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for passwordless unbind, got %d", unbindBlockedRes.StatusCode)
	}

	// 4. Owner with local password can unbind cleanly -> dingtalk_bound becomes false.
	unbindReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/me/dingtalk", http.NoBody)
	unbindReq.Header.Set("Authorization", "Bearer "+ownerPAT.Plaintext)
	unbindRes, err := noRedirect.Do(unbindReq)
	if err != nil || unbindRes.StatusCode != http.StatusOK {
		t.Fatalf("owner unbind failed: status=%v err=%v", unbindRes.StatusCode, err)
	}
	var unbindBody struct {
		User core.UserSummary `json:"user"`
	}
	if err := json.NewDecoder(unbindRes.Body).Decode(&unbindBody); err != nil {
		t.Fatalf("decode unbind body: %v", err)
	}
	_ = unbindRes.Body.Close()
	if unbindBody.User.DingTalkBound {
		t.Fatalf("expected dingtalk_bound=false after unbind, got %+v", unbindBody.User)
	}
}

func TestFirstRunSetupWizardAndPasswordTokenExchange(t *testing.T) {
	t.Parallel()
	t.Run("choose multi-user mode then exchange password for device PAT", func(t *testing.T) {
		store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		t.Cleanup(func() { _ = store.Close() })

		var savedAuth core.AuthConfig
		srv := New(Options{
			Store:           store,
			Version:         "test-wizard",
			NeedsModeChoice: true,
			OnAuthSave: func(auth core.AuthConfig, _ string) error {
				savedAuth = auth.Clone()
				return nil
			},
		})
		ts := httptest.NewServer(srv)
		t.Cleanup(ts.Close)

		// 1. Status & health report needs_mode_choice=true; /api/items returns 401
		stResp, err := http.Get(ts.URL + "/api/auth/status")
		if err != nil {
			t.Fatalf("GET /api/auth/status: %v", err)
		}
		var st authStatusResponse
		_ = json.NewDecoder(stResp.Body).Decode(&st)
		_ = stResp.Body.Close()
		if !st.NeedsModeChoice || !st.NeedsSetup || st.AuthMode != "setup" {
			t.Fatalf("unexpected initial setup status: %+v", st)
		}

		unauthItems, _ := http.Get(ts.URL + "/api/items")
		_ = unauthItems.Body.Close()
		if unauthItems.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 on /api/items before mode init, got %d", unauthItems.StatusCode)
		}

		// 2. Choose multi-user mode and create initial admin
		jar, _ := cookiejar.New(nil)
		client := &http.Client{Jar: jar}
		initBody, _ := json.Marshal(map[string]string{
			"mode":         "multi-user",
			"username":     "founder",
			"display_name": "Founder Admin",
			"password":     strings.Repeat("f", 10),
		})
		initResp, err := client.Post(ts.URL+"/api/auth/init-mode", "application/json", bytes.NewReader(initBody))
		if err != nil || initResp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /api/auth/init-mode multi-user failed: err=%v status=%v", err, initResp.StatusCode)
		}
		_ = initResp.Body.Close()
		if savedAuth.Mode != core.AuthModeMultiUser {
			t.Fatalf("expected OnAuthSave mode=multi-user, got %+v", savedAuth)
		}

		// 3. Re-calling init-mode must return 409 Conflict
		dupResp, _ := client.Post(ts.URL+"/api/auth/init-mode", "application/json", bytes.NewReader(initBody))
		_ = dupResp.Body.Close()
		if dupResp.StatusCode != http.StatusConflict {
			t.Fatalf("expected 409 on duplicate init-mode, got %d", dupResp.StatusCode)
		}

		// 4. Cookie works immediately without server restart
		itemsResp, err := client.Get(ts.URL + "/api/items")
		if err != nil || itemsResp.StatusCode != http.StatusOK {
			t.Fatalf("expected authenticated /api/items after init-mode, status=%v err=%v", itemsResp.StatusCode, err)
		}
		_ = itemsResp.Body.Close()

		// 5. Desktop/CLI password-to-PAT exchange via POST /api/auth/token
		tokBody, _ := json.Marshal(map[string]string{
			"username":    "founder",
			"password":    strings.Repeat("f", 10),
			"device_name": "My Test Desktop",
		})
		tokResp, err := http.Post(ts.URL+"/api/auth/token", "application/json", bytes.NewReader(tokBody))
		if err != nil || tokResp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /api/auth/token failed: status=%v err=%v", tokResp.StatusCode, err)
		}
		var exchanged authExchangeTokenResponse
		_ = json.NewDecoder(tokResp.Body).Decode(&exchanged)
		_ = tokResp.Body.Close()
		if !strings.HasPrefix(exchanged.Plaintext, core.PersonalTokenPrefix) || exchanged.User.Username != "founder" {
			t.Fatalf("unexpected exchanged PAT payload: %+v", exchanged)
		}

		meReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/me", nil)
		meReq.Header.Set("Authorization", "Bearer "+exchanged.Plaintext)
		meResp, err := http.DefaultClient.Do(meReq)
		if err != nil || meResp.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/me with exchanged PAT failed: status=%v err=%v", meResp.StatusCode, err)
		}
		_ = meResp.Body.Close()
	})

	t.Run("choose single-user mode sets cookie and persists token", func(t *testing.T) {
		store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
		if err != nil {
			t.Fatalf("NewStore: %v", err)
		}
		t.Cleanup(func() { _ = store.Close() })

		var savedAuth core.AuthConfig
		var savedToken string
		srv := New(Options{
			Store:           store,
			Version:         "test-wizard-single",
			NeedsModeChoice: true,
			OnAuthSave: func(auth core.AuthConfig, singleTok string) error {
				savedAuth = auth.Clone()
				savedToken = singleTok
				return nil
			},
		})
		ts := httptest.NewServer(srv)
		t.Cleanup(ts.Close)

		jar, _ := cookiejar.New(nil)
		client := &http.Client{Jar: jar}
		initResp, err := client.Post(ts.URL+"/api/auth/init-mode", "application/json", strings.NewReader(`{"mode":"single"}`))
		if err != nil || initResp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /api/auth/init-mode single failed: err=%v status=%v", err, initResp.StatusCode)
		}
		var initPayload authInitModeResponse
		_ = json.NewDecoder(initResp.Body).Decode(&initPayload)
		_ = initResp.Body.Close()
		if initPayload.AuthMode != "token" || initPayload.Token == "" || savedAuth.Mode != core.AuthModeSingle || savedToken != initPayload.Token {
			t.Fatalf("unexpected single init result: payload=%+v savedAuth=%+v savedToken=%q", initPayload, savedAuth, savedToken)
		}

		// Cookie set by init-mode grants immediate access to /api/items
		okResp, err := client.Get(ts.URL + "/api/items")
		if err != nil || okResp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 with single auth cookie, status=%v err=%v", okResp.StatusCode, err)
		}
		_ = okResp.Body.Close()

		// Unauthenticated request without cookie/token is rejected with 401
		unauthResp, _ := http.Get(ts.URL + "/api/items")
		_ = unauthResp.Body.Close()
		if unauthResp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 without single token, got %d", unauthResp.StatusCode)
		}
	})
}

func TestMultiUserAvatarUploadSessionsAndStats(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	blobs, err := blob.NewLocalStore(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	srv := New(Options{
		Store:   store,
		Blobs:   blobs,
		Version: "test-profile",
		Auth:    core.AuthConfig{Mode: core.AuthModeMultiUser},
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	aliceCred := strings.Repeat("a", 10)
	jar1, _ := cookiejar.New(nil)
	client1 := &http.Client{Jar: jar1}
	setupBody, _ := json.Marshal(map[string]string{
		"username":     "alice",
		"display_name": "Alice Admin",
		"password":     aliceCred,
	})
	resp, err := client1.Post(ts.URL+"/api/auth/setup", "application/json", bytes.NewReader(setupBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup alice failed: status=%v err=%v", resp.StatusCode, err)
	}
	var setupOut authUserResponse
	_ = json.NewDecoder(resp.Body).Decode(&setupOut)
	_ = resp.Body.Close()

	// Create a second web session for Alice so we can verify current-session marking & revoking.
	jar2, _ := cookiejar.New(nil)
	client2 := &http.Client{Jar: jar2}
	loginBody, _ := json.Marshal(map[string]string{
		"username": "alice",
		"password": aliceCred,
	})
	loginResp, err := client2.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(loginBody))
	if err != nil || loginResp.StatusCode != http.StatusOK {
		t.Fatalf("second login failed: status=%v err=%v", loginResp.StatusCode, err)
	}
	_ = loginResp.Body.Close()

	// Create one pending item owned by Alice to check /api/me stats.
	_, err = store.CreateItem(core.CreateItemRequest{
		OwnerUserID: setupOut.User.ID,
		Kind:        core.KindAsk,
		Title:       "Alice pending item",
		Ask: &core.AskSpec{
			Options: []core.AskOption{{Key: "ok", Label: "OK"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	// 1. Update preset avatar via PATCH /api/me and reject invalid schemes.
	badPatchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/me", strings.NewReader(`{"avatar_url":"javascript:alert(1)"}`))
	badPatchReq.Header.Set("Content-Type", "application/json")
	badPatchResp, err := client1.Do(badPatchReq)
	if err != nil || badPatchResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid avatar_url, got status=%v err=%v", badPatchResp.StatusCode, err)
	}
	_ = badPatchResp.Body.Close()

	presetPatchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/me", strings.NewReader(`{"avatar_url":"preset:bauhaus:alice-seed"}`))
	presetPatchReq.Header.Set("Content-Type", "application/json")
	presetPatchResp, err := client1.Do(presetPatchReq)
	if err != nil || presetPatchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH preset avatar failed: status=%v err=%v", presetPatchResp.StatusCode, err)
	}
	var presetOut authUserResponse
	_ = json.NewDecoder(presetPatchResp.Body).Decode(&presetOut)
	_ = presetPatchResp.Body.Close()
	if presetOut.User.AvatarURL != "preset:bauhaus:alice-seed" {
		t.Fatalf("expected preset avatar_url, got %q", presetOut.User.AvatarURL)
	}

	// 2. Reject non-image avatar upload.
	badUploadResp, err := client1.Post(ts.URL+"/api/me/avatar", "text/plain", strings.NewReader("not an image"))
	if err != nil || badUploadResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-image upload, got status=%v err=%v", badUploadResp.StatusCode, err)
	}
	_ = badUploadResp.Body.Close()

	// 3. Upload a valid PNG via multipart/form-data and verify GET /api/users/{id}/avatar.
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 34, G: 139, B: 230, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	var mpBody bytes.Buffer
	mw := multipart.NewWriter(&mpBody)
	part, err := mw.CreateFormFile("file", "avatar.png")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = part.Write(pngBuf.Bytes())
	_ = mw.Close()

	upResp, err := client1.Post(ts.URL+"/api/me/avatar", mw.FormDataContentType(), &mpBody)
	if err != nil || upResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/me/avatar failed: status=%v err=%v", upResp.StatusCode, err)
	}
	var upOut authUserResponse
	_ = json.NewDecoder(upResp.Body).Decode(&upOut)
	_ = upResp.Body.Close()
	if !strings.HasPrefix(upOut.User.AvatarURL, "/api/users/"+setupOut.User.ID+"/avatar?v=") {
		t.Fatalf("unexpected uploaded avatar_url: %q", upOut.User.AvatarURL)
	}

	getAvResp, err := client1.Get(ts.URL + upOut.User.AvatarURL)
	if err != nil || getAvResp.StatusCode != http.StatusOK {
		t.Fatalf("GET uploaded avatar failed: status=%v err=%v", getAvResp.StatusCode, err)
	}
	if ct := getAvResp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("expected image/png, got %q", ct)
	}
	if cc := getAvResp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("expected immutable cache control for versioned avatar, got %q", cc)
	}
	_ = getAvResp.Body.Close()

	// 4. Verify GET /api/me stats & GET /api/me/sessions + revoking the other session.
	meResp, err := client1.Get(ts.URL + "/api/me")
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/me failed: status=%v err=%v", meResp.StatusCode, err)
	}
	var mePayload struct {
		User  core.UserSummary `json:"user"`
		Stats struct {
			PendingItems   int `json:"pending_items"`
			ReviewedItems  int `json:"reviewed_items"`
			ActiveSessions int `json:"active_sessions"`
		} `json:"stats"`
	}
	_ = json.NewDecoder(meResp.Body).Decode(&mePayload)
	_ = meResp.Body.Close()
	if mePayload.Stats.PendingItems != 1 || mePayload.Stats.ActiveSessions != 2 {
		t.Fatalf("unexpected /api/me stats: %+v", mePayload.Stats)
	}

	sessResp, err := client1.Get(ts.URL + "/api/me/sessions")
	if err != nil || sessResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/me/sessions failed: status=%v err=%v", sessResp.StatusCode, err)
	}
	var sessOut struct {
		Sessions []core.UserSession `json:"sessions"`
	}
	_ = json.NewDecoder(sessResp.Body).Decode(&sessOut)
	_ = sessResp.Body.Close()
	if len(sessOut.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessOut.Sessions))
	}
	var currentCount int
	var otherSessionID string
	for _, s := range sessOut.Sessions {
		if s.Current {
			currentCount++
		} else {
			otherSessionID = s.ID
		}
	}
	if currentCount != 1 || otherSessionID == "" {
		t.Fatalf("expected exactly 1 current session and 1 other session, got %+v", sessOut.Sessions)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/me/sessions/"+otherSessionID, nil)
	delResp, err := client1.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /api/me/sessions failed: status=%v err=%v", delResp.StatusCode, err)
	}
	_ = delResp.Body.Close()

	// client2 should now be unauthorized, while client1 remains valid.
	c2Check, _ := client2.Get(ts.URL + "/api/me")
	_ = c2Check.Body.Close()
	if c2Check.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected revoked session to return 401, got %d", c2Check.StatusCode)
	}
	c1Check, _ := client1.Get(ts.URL + "/api/me")
	_ = c1Check.Body.Close()
	if c1Check.StatusCode != http.StatusOK {
		t.Fatalf("expected current session to remain 200, got %d", c1Check.StatusCode)
	}
}

func TestMultiUserPerUserModeAndAdminGuard(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := New(Options{
		Store:   store,
		Version: "test-mode-scope",
		Auth:    core.AuthConfig{Mode: core.AuthModeMultiUser},
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	aliceCred := strings.Repeat("a", 10)
	bobCred := strings.Repeat("b", 10)

	aliceJar, _ := cookiejar.New(nil)
	aliceClient := &http.Client{Jar: aliceJar}
	setupBody, _ := json.Marshal(map[string]string{
		"username":     "alice",
		"display_name": "Alice Admin",
		"password":     aliceCred,
	})
	resp, err := aliceClient.Post(ts.URL+"/api/auth/setup", "application/json", bytes.NewReader(setupBody))
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("setup alice failed: status=%v err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	createBobBody, _ := json.Marshal(map[string]string{
		"username":     "bob",
		"display_name": "Bob Member",
		"password":     bobCred,
		"role":         string(core.UserRoleMember),
	})
	cbResp, err := aliceClient.Post(ts.URL+"/api/admin/users", "application/json", bytes.NewReader(createBobBody))
	if err != nil || cbResp.StatusCode != http.StatusCreated {
		t.Fatalf("create bob failed: status=%v err=%v", cbResp.StatusCode, err)
	}
	_ = cbResp.Body.Close()

	bobJar, _ := cookiejar.New(nil)
	bobClient := &http.Client{Jar: bobJar}
	bobLoginBody, _ := json.Marshal(map[string]string{
		"username": "bob",
		"password": bobCred,
	})
	blResp, err := bobClient.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(bobLoginBody))
	if err != nil || blResp.StatusCode != http.StatusOK {
		t.Fatalf("bob login failed: status=%v err=%v", blResp.StatusCode, err)
	}
	_ = blResp.Body.Close()

	// 1. Alice (admin) sets instance-level AutoSnapshotLocalFiles=true and her own default_mode=manual.
	aliceModeReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/mode", strings.NewReader(`{
		"default_mode": "manual",
		"auto_snapshot_local_files": true,
		"quiet_hours": {"enabled": false, "start": "23:00", "end": "08:00"}
	}`))
	aliceModeReq.Header.Set("Content-Type", "application/json")
	amResp, err := aliceClient.Do(aliceModeReq)
	if err != nil || amResp.StatusCode != http.StatusOK {
		t.Fatalf("alice PUT /api/mode failed: status=%v err=%v", amResp.StatusCode, err)
	}
	_ = amResp.Body.Close()

	// 2. Bob (member) sets his own default_mode=auto and quiet_hours.enabled=true,
	// and attempts to turn off instance-level auto_snapshot_local_files=false.
	bobModeReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/mode", strings.NewReader(`{
		"default_mode": "auto",
		"auto_snapshot_local_files": false,
		"quiet_hours": {"enabled": true, "start": "22:00", "end": "07:00"}
	}`))
	bobModeReq.Header.Set("Content-Type", "application/json")
	bmResp, err := bobClient.Do(bobModeReq)
	if err != nil || bmResp.StatusCode != http.StatusOK {
		t.Fatalf("bob PUT /api/mode failed: status=%v err=%v", bmResp.StatusCode, err)
	}
	var bobSaved core.ModeConfig
	_ = json.NewDecoder(bmResp.Body).Decode(&bobSaved)
	_ = bmResp.Body.Close()
	if bobSaved.DefaultMode != core.ModeAuto || !bobSaved.QuietHours.Enabled {
		t.Fatalf("expected bob's personal mode saved, got %+v", bobSaved)
	}
	if !bobSaved.AutoSnapshotLocalFiles {
		t.Fatalf("non-admin bob must not override instance-level auto_snapshot_local_files")
	}

	// 3. Alice's mode must remain completely unaffected by Bob's changes.
	aliceGetResp, err := aliceClient.Get(ts.URL + "/api/mode")
	if err != nil || aliceGetResp.StatusCode != http.StatusOK {
		t.Fatalf("alice GET /api/mode failed: status=%v err=%v", aliceGetResp.StatusCode, err)
	}
	var aliceMode core.ModeConfig
	_ = json.NewDecoder(aliceGetResp.Body).Decode(&aliceMode)
	_ = aliceGetResp.Body.Close()
	if aliceMode.DefaultMode != core.ModeManual || aliceMode.QuietHours.Enabled || !aliceMode.AutoSnapshotLocalFiles {
		t.Fatalf("alice's mode was polluted by bob: %+v", aliceMode)
	}

	// 4. Desktop popup routing is also isolated per user.
	bobPopupReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/desktop/popup-routing", strings.NewReader(`{"mode":"mute_all"}`))
	bobPopupReq.Header.Set("Content-Type", "application/json")
	bpResp, err := bobClient.Do(bobPopupReq)
	if err != nil || bpResp.StatusCode != http.StatusOK {
		t.Fatalf("bob PUT popup-routing failed: status=%v err=%v", bpResp.StatusCode, err)
	}
	_ = bpResp.Body.Close()

	alicePopupResp, err := aliceClient.Get(ts.URL + "/api/desktop/devices")
	if err != nil || alicePopupResp.StatusCode != http.StatusOK {
		t.Fatalf("alice GET popup-routing failed: status=%v err=%v", alicePopupResp.StatusCode, err)
	}
	var alicePopup core.DesktopPopupRoutingSnapshot
	_ = json.NewDecoder(alicePopupResp.Body).Decode(&alicePopup)
	_ = alicePopupResp.Body.Close()
	if alicePopup.Mode == core.PopupRoutingMuteAll {
		t.Fatalf("bob's popup routing polluted alice: %+v", alicePopup)
	}
}
