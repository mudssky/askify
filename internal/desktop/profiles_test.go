package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestDesktopProfilesGatewayUpsertSwitchDelete(t *testing.T) {
	t.Parallel()
	homeStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = homeStore.Close() })
	homeTS := httptest.NewServer(server.New(server.Options{
		Store:   homeStore,
		Token:   "tok-home-secret",
		Version: "0.5.0-home",
	}))
	t.Cleanup(homeTS.Close)

	workStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workStore.Close() })
	workTS := httptest.NewServer(server.New(server.Options{
		Store:   workStore,
		Token:   "tok-work-secret",
		Version: "0.5.0-work",
	}))
	t.Cleanup(workTS.Close)

	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.json")
	cfg := core.DefaultConfig()
	cfg.Server = homeTS.URL
	cfg.Token = "tok-home-secret"
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.CacheDir = filepath.Join(t.TempDir(), "cache")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		Version:    "0.5.0-test",
	})
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	gw := ctrl.GatewayURL()
	postJSON := func(path, body string) (*http.Response, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, gw+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", gw)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		defer resp.Body.Close()
		var buf strings.Builder
		var dec any
		if err := json.NewDecoder(resp.Body).Decode(&dec); err == nil {
			b, _ := json.Marshal(dec)
			buf.Write(b)
		}
		return resp, buf.String()
	}

	// 1. 通过网关新增公司实例（不立即激活）-> 自动把原 home 连接保留为 default 档案，且响应绝不泄露天机 token
	resp1, raw1 := postJSON("/_desktop/api/profiles/upsert", `{"name":"work","label":"公司","server":"`+workTS.URL+`","token":"tok-work-secret","activate":false}`)
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("upsert work failed: status=%d body=%s", resp1.StatusCode, raw1)
	}
	if strings.Contains(raw1, "tok-home-secret") || strings.Contains(raw1, "tok-work-secret") {
		t.Fatalf("profile snapshot leaked plaintext token: %s", raw1)
	}
	snap1 := ctrl.Snapshot()
	if snap1.ActiveProfile != "default" || len(snap1.Profiles) != 2 || snap1.TargetURL != homeTS.URL {
		t.Fatalf("expected default active + 2 profiles, got active=%q target=%q profiles=%+v", snap1.ActiveProfile, snap1.TargetURL, snap1.Profiles)
	}

	// 2. 通过中文别名「公司」一键热切换上游实例
	resp2, raw2 := postJSON("/_desktop/api/profiles/switch", `{"name":"公司"}`)
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("switch work failed: status=%d body=%s", resp2.StatusCode, raw2)
	}
	snap2 := ctrl.Snapshot()
	if snap2.ActiveProfile != "work" || snap2.TargetURL != workTS.URL || snap2.State != StateConnected {
		t.Fatalf("expected connected to work profile, got active=%q target=%q state=%q", snap2.ActiveProfile, snap2.TargetURL, snap2.State)
	}

	// 验证磁盘 config.json 已持久化同步 active_profile 与 profiles
	persisted, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.ActiveProfile != "work" || persisted.Server != workTS.URL || persisted.Token != "tok-work-secret" {
		t.Fatalf("unexpected persisted config after switch: active=%q server=%q token=%q", persisted.ActiveProfile, persisted.Server, persisted.Token)
	}

	// 3. 删除 default 档案
	resp3, raw3 := postJSON("/_desktop/api/profiles/delete", `{"name":"default"}`)
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("delete default failed: status=%d body=%s", resp3.StatusCode, raw3)
	}
	snap3 := ctrl.Snapshot()
	if len(snap3.Profiles) != 1 || snap3.Profiles[0].Name != "work" {
		t.Fatalf("expected only work profile left, got %+v", snap3.Profiles)
	}
}
