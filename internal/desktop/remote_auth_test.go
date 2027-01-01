package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestDesktopProbeAndPasswordLoginToMultiUserServer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// 1. Multi-user remote server with initial admin user
	teamStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore team: %v", err)
	}
	t.Cleanup(func() { _ = teamStore.Close() })
	teamPass := strings.Repeat("p", 10)
	if _, err := teamStore.Auth().CreateUser(ctx, core.CreateUserInput{
		Username:    "alice",
		DisplayName: "Alice Team",
		Password:    teamPass,
		Role:        core.UserRoleAdmin,
	}); err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	teamSrv := httptest.NewServer(server.New(server.Options{
		Store:   teamStore,
		Version: "team-v1",
		Auth: core.AuthConfig{
			Mode: core.AuthModeMultiUser,
		},
	}))
	t.Cleanup(teamSrv.Close)

	// 2. Single-user token remote server
	soloStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore solo: %v", err)
	}
	t.Cleanup(func() { _ = soloStore.Close() })
	soloSrv := httptest.NewServer(server.New(server.Options{
		Store:   soloStore,
		Version: "solo-v1",
		Token:   strings.Repeat("s", 16),
	}))
	t.Cleanup(soloSrv.Close)

	// 3. Fresh uninitialized self-hosted server (needs_mode_choice=true)
	freshStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore fresh: %v", err)
	}
	t.Cleanup(func() { _ = freshStore.Close() })
	freshSrv := httptest.NewServer(server.New(server.Options{
		Store:           freshStore,
		Version:         "fresh-v1",
		NeedsModeChoice: true,
	}))
	t.Cleanup(freshSrv.Close)

	// Start desktop controller in local mode
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := core.DefaultConfig()
	cfg.Desktop.Mode = core.DesktopModeLocal
	cfg.Desktop.LocalListen = "127.0.0.1:0"
	cfg.Desktop.GatewayPort = 0
	cfg.Desktop.CacheDir = filepath.Join(tmp, "cache")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    filepath.Join(tmp, "data"),
		Version:    "desktop-test",
	})
	if err := ctrl.Start(ctx); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })
	gwURL := ctrl.GatewayURL()

	// Probe all three server modes via /_desktop/api/probe
	probeCases := []struct {
		name           string
		url            string
		wantMode       string
		wantModeChoice bool
		wantReachable  bool
	}{
		{"multi-user", teamSrv.URL, core.AuthModeMultiUser, false, true},
		{"single-token", soloSrv.URL, "token", false, true},
		{"fresh-setup", freshSrv.URL, "setup", true, true},
	}
	for _, tc := range probeCases {
		body, _ := json.Marshal(map[string]string{"server": tc.url})
		resp, err := http.Post(gwURL+"/_desktop/api/probe", "application/json", bytes.NewReader(body))
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("probe %s failed: err=%v status=%v", tc.name, err, resp.StatusCode)
		}
		var probed RemoteProbeResult
		_ = json.NewDecoder(resp.Body).Decode(&probed)
		_ = resp.Body.Close()
		if probed.Reachable != tc.wantReachable || probed.AuthMode != tc.wantMode || probed.NeedsModeChoice != tc.wantModeChoice {
			t.Fatalf("probe %s mismatch: got %+v", tc.name, probed)
		}
	}

	// Wrong password must fail with 401
	badLogin, _ := json.Marshal(map[string]any{
		"server":       teamSrv.URL,
		"username":     "alice",
		"password":     strings.Repeat("w", 10),
		"profile_name": "company",
		"activate":     true,
	})
	badResp, err := http.Post(gwURL+"/_desktop/api/auth/password-login", "application/json", bytes.NewReader(badLogin))
	if err != nil {
		t.Fatalf("bad password-login request: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", badResp.StatusCode)
	}

	// Valid password login mints PAT, saves named profile "company", and activates connection
	okLogin, _ := json.Marshal(map[string]any{
		"server":       teamSrv.URL,
		"username":     "alice",
		"password":     teamPass,
		"profile_name": "company",
		"label":        "Company Team",
		"activate":     true,
	})
	okResp, err := http.Post(gwURL+"/_desktop/api/auth/password-login", "application/json", bytes.NewReader(okLogin))
	if err != nil || okResp.StatusCode != http.StatusOK {
		t.Fatalf("password-login failed: err=%v status=%v", err, okResp.StatusCode)
	}
	var loginRes PasswordLoginResult
	_ = json.NewDecoder(okResp.Body).Decode(&loginRes)
	_ = okResp.Body.Close()
	if loginRes.ProfileName != "company" || loginRes.User == nil || loginRes.User.Username != "alice" || loginRes.Status.ActiveProfile != "company" {
		t.Fatalf("unexpected password-login result: %+v", loginRes)
	}

	// Gateway proxy now authenticates /api/me on teamSrv using minted PAT
	meResp, err := http.Get(gwURL + "/api/me")
	if err != nil || meResp.StatusCode != http.StatusOK {
		t.Fatalf("proxied GET /api/me failed: err=%v status=%v", err, meResp.StatusCode)
	}
	var mePayload struct {
		AuthMode   string           `json:"auth_mode"`
		AuthSource string           `json:"auth_source"`
		User       core.UserSummary `json:"user"`
	}
	_ = json.NewDecoder(meResp.Body).Decode(&mePayload)
	_ = meResp.Body.Close()
	if mePayload.AuthMode != core.AuthModeMultiUser || mePayload.AuthSource != "pat" || mePayload.User.Username != "alice" {
		t.Fatalf("unexpected proxied /api/me payload: %+v", mePayload)
	}
}

func TestGatewayDingTalkStartInjectsCallbackAndRedirects(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	var capturedDesktopCB string
	fakePAT := core.PersonalTokenPrefix + strings.Repeat("t", 24)

	remoteSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"version":"0.7.2","auth_mode":"multi-user"}`))
		case "/api/auth/dingtalk/start":
			capturedDesktopCB = r.URL.Query().Get("desktop_callback")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(remoteSrv.Close)

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := core.DefaultConfig()
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Server = remoteSrv.URL
	cfg.Token = fakePAT
	cfg.ActiveProfile = "team"
	cfg.Profiles = map[string]core.ServerProfile{
		"team": {
			Label:  "Team Server",
			Server: remoteSrv.URL,
			Token:  fakePAT,
		},
	}
	cfg.Desktop.LocalListen = "127.0.0.1:0"
	cfg.Desktop.GatewayPort = 0
	cfg.Desktop.CacheDir = filepath.Join(tmp, "cache")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    filepath.Join(tmp, "data"),
		Version:    "desktop-test",
	})
	if err := ctrl.Start(ctx); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	gwURL := ctrl.GatewayURL()

	// 1. Proxied GET /api/auth/dingtalk/start without desktop_callback must auto-inject loopback callback + redirect=1.
	resp, err := http.Get(gwURL + "/api/auth/dingtalk/start?next=/")
	if err != nil {
		t.Fatalf("GET /api/auth/dingtalk/start: %v", err)
	}
	_ = resp.Body.Close()

	parsedCB, err := url.Parse(capturedDesktopCB)
	if err != nil {
		t.Fatalf("invalid captured desktop_callback %q: %v", capturedDesktopCB, err)
	}
	if !strings.HasPrefix(capturedDesktopCB, gwURL+"/_desktop/auth/callback?") {
		t.Fatalf("expected desktop_callback on gateway %s, got %q", gwURL, capturedDesktopCB)
	}
	if parsedCB.Query().Get("server") != remoteSrv.URL ||
		parsedCB.Query().Get("profile") != "team" ||
		parsedCB.Query().Get("label") != "Team Server" ||
		parsedCB.Query().Get("redirect") != "1" {
		t.Fatalf("unexpected injected desktop_callback query: %s", parsedCB.RawQuery)
	}

	// 2. Callback with redirect=1 must publish desktop.auth_updated event and redirect 302 to "/".
	evCh, unsub := ctrl.SubscribeDesktopEvents()
	defer unsub()

	noRedirect := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	cbQ := parsedCB.Query()
	cbQ.Set("token", fakePAT)
	cbQ.Set("username", "alice")
	cbURL := gwURL + "/_desktop/auth/callback?" + cbQ.Encode()

	cbResp, err := noRedirect.Get(cbURL)
	if err != nil {
		t.Fatalf("GET /_desktop/auth/callback: %v", err)
	}
	_ = cbResp.Body.Close()
	if cbResp.StatusCode != http.StatusFound || cbResp.Header.Get("Location") != "/" {
		t.Fatalf("expected 302 -> /, got status=%d location=%q", cbResp.StatusCode, cbResp.Header.Get("Location"))
	}

	select {
	case ev := <-evCh:
		if ev.Type != "desktop.auth_updated" {
			t.Fatalf("expected desktop.auth_updated event, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for desktop.auth_updated event")
	}
}
