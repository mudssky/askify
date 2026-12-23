package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func TestMultiUserEndToEndIsolationAnonymousShareAndDisableRevocation(t *testing.T) {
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

func TestFirstRunSetupWizardAndPasswordTokenExchange(t *testing.T) {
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
