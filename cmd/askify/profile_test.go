package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mudssky/askify/internal/core"
)

func TestCLIProfileManagementAndCrossInstanceRouting(t *testing.T) {
	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.json")
	t.Setenv("ASKIFY_CONFIG_DIR", cfgDir)
	t.Setenv("ASKIFY_SERVER", "")
	t.Setenv("ASKIFY_TOKEN", "")
	t.Setenv("ASKIFY_PROFILE", "")

	var homeAuth, workAuth string
	homeTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		homeAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"ok":true,"version":"home-1"}`))
		case "/api/items":
			_, _ = w.Write([]byte(`{"items":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer homeTS.Close()

	workTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"ok":true,"version":"work-1"}`))
		case "/api/items":
			_, _ = w.Write([]byte(`{"items":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer workTS.Close()

	run := func(args ...string) (string, error) {
		var out, errBuf bytes.Buffer
		err := runCLI(args, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
		return out.String(), err
	}

	// 1. 新增两个档案（家里 & 公司），家里设为默认
	if _, err := run("profile", "add", "home", "--server", homeTS.URL, "--token", "tok-home", "--label", "家里", "--use"); err != nil {
		t.Fatalf("profile add home: %v", err)
	}
	if _, err := run("profile", "add", "work", "--server", workTS.URL, "--token", "tok-work", "--label", "公司"); err != nil {
		t.Fatalf("profile add work: %v", err)
	}

	// 2. list --json 脱敏不返回明文 token
	listOut, err := run("profile", "list", "--json")
	if err != nil {
		t.Fatalf("profile list: %v", err)
	}
	if strings.Contains(listOut, "tok-home") || strings.Contains(listOut, "tok-work") {
		t.Fatalf("profile list leaked plaintext token:\n%s", listOut)
	}
	if !strings.Contains(listOut, `"active_profile": "home"`) || !strings.Contains(listOut, `"label": "公司"`) {
		t.Fatalf("unexpected profile list json:\n%s", listOut)
	}

	// 3. 不指定 --profile -> 走默认 home 实例
	if _, err := run("list", "--status", "pending"); err != nil {
		t.Fatalf("default list failed: %v", err)
	}
	if homeAuth != "Bearer tok-home" {
		t.Fatalf("expected default list to hit home with tok-home, got %q", homeAuth)
	}

	// 4. 在子命令前/后传 --profile（支持中文别名 "公司"）-> 精准切到公司实例
	workAuth = ""
	if _, err := run("--profile", "公司", "list", "--status", "pending"); err != nil {
		t.Fatalf("root --profile list failed: %v", err)
	}
	if workAuth != "Bearer tok-work" {
		t.Fatalf("expected --profile 公司 to hit work with tok-work, got %q", workAuth)
	}

	workAuth = ""
	if _, err := run("list", "--status", "pending", "--profile", "work"); err != nil {
		t.Fatalf("trailing --profile list failed: %v", err)
	}
	if workAuth != "Bearer tok-work" {
		t.Fatalf("expected trailing --profile work to hit work, got %q", workAuth)
	}

	// 5. 未知 profile 立即报错并提示可用列表
	_, err = run("list", "--profile", "corp")
	if err == nil || !strings.Contains(err.Error(), "home [家里]") || !strings.Contains(err.Error(), "work [公司]") {
		t.Fatalf("expected self-guiding unknown profile error, got: %v", err)
	}

	// 6. 切换默认档案与删除档案
	if _, err := run("profile", "use", "公司"); err != nil {
		t.Fatalf("profile use: %v", err)
	}
	cfg, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ActiveProfile != "work" || cfg.Server != workTS.URL {
		t.Fatalf("expected active_profile=work after use, got %+v", cfg)
	}
	if _, err := run("profile", "remove", "work"); err != nil {
		t.Fatalf("profile remove: %v", err)
	}
	cfg, err = core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := cfg.Profiles["work"]; exists {
		t.Fatalf("expected work profile deleted, got %+v", cfg.Profiles)
	}
}
