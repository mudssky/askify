package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIHealthcheckPrecedenceAndContainerFallback(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("ASKIFY_CONFIG_DIR", cfgDir)
	t.Setenv("ASKIFY_SERVER", "")
	t.Setenv("ASKIFY_TOKEN", "")
	t.Setenv("ASKIFY_PROFILE", "")
	t.Setenv("ASKIFY_LISTEN", "")

	makeHealthServer := func(tag string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/health" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"version":"` + tag + `"}`))
		}))
	}

	cfgServer := makeHealthServer("from-config")
	defer cfgServer.Close()
	envServer := makeHealthServer("from-env")
	defer envServer.Close()
	flagServer := makeHealthServer("from-flag")
	defer flagServer.Close()
	urlServer := makeHealthServer("from-url")
	defer urlServer.Close()
	profileServer := makeHealthServer("from-profile")
	defer profileServer.Close()

	run := func(args ...string) (string, string, error) {
		var out, errBuf bytes.Buffer
		err := runCLI(args, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
		return out.String(), errBuf.String(), err
	}

	// 0. --help 准确说明 --url / --server / --config 解析顺序
	_, helpErr, err := run("healthcheck", "--help")
	if err == nil {
		// flag.ErrHelp 会由 flag 包返回，也可能被上层吞掉；只要帮助文本写入 stderr 即可
		_ = err
	}
	if !strings.Contains(helpErr, "-url") || !strings.Contains(helpErr, "-server") || !strings.Contains(helpErr, "-config") {
		t.Fatalf("expected healthcheck --help to describe url/server/config flags, got:\n%s", helpErr)
	}

	// 1. 仅配置客户端 config.json 中的 server 时，healthcheck 自动探测远端
	cfgJSON := `{"server":"` + cfgServer.URL + `","profiles":{"work":{"label":"公司","server":"` + profileServer.URL + `"}}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	out1, _, err := run("healthcheck", "--json")
	if err != nil {
		t.Fatalf("healthcheck from config failed: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(out1), &parsed); err != nil || parsed["version"] != "from-config" || parsed["url"] != cfgServer.URL+"/api/health" {
		t.Fatalf("unexpected healthcheck config output: %s (err=%v)", out1, err)
	}

	// 1b. --profile 可指定命名档案探活
	outProf, _, err := run("healthcheck", "--profile", "公司", "--json")
	if err != nil || !strings.Contains(outProf, `"from-profile"`) {
		t.Fatalf("expected --profile to hit profile server, out=%s err=%v", outProf, err)
	}

	// 2. ASKIFY_SERVER 覆盖 config.json
	t.Setenv("ASKIFY_SERVER", envServer.URL)
	out2, _, err := run("healthcheck", "--json")
	if err != nil || !strings.Contains(out2, `"from-env"`) {
		t.Fatalf("expected ASKIFY_SERVER to win, out=%s err=%v", out2, err)
	}

	// 3. --server 覆盖 ASKIFY_SERVER
	out3, _, err := run("healthcheck", "--server", flagServer.URL, "--json")
	if err != nil || !strings.Contains(out3, `"from-flag"`) {
		t.Fatalf("expected --server to win, out=%s err=%v", out3, err)
	}

	// 4. --url 最高优先级覆盖 --server
	out4, _, err := run("healthcheck", "--server", flagServer.URL, "--url", urlServer.URL+"/api/health", "--json")
	if err != nil || !strings.Contains(out4, `"from-url"`) {
		t.Fatalf("expected --url to win, out=%s err=%v", out4, err)
	}

	// 5. 失败时错误信息包含实际探测 URL
	_, _, failErr := run("healthcheck", "--url", "http://127.0.0.1:1/api/health", "--timeout", "300ms")
	if failErr == nil || !strings.Contains(failErr.Error(), "http://127.0.0.1:1/api/health") {
		t.Fatalf("expected error to include probed url, got: %v", failErr)
	}

	// 6. 容器无客户端 server 配置时，自动按 ASKIFY_LISTEN 回退本机回环
	emptyCfgDir := t.TempDir()
	t.Setenv("ASKIFY_CONFIG_DIR", emptyCfgDir)
	t.Setenv("ASKIFY_SERVER", "")
	addr := strings.TrimPrefix(cfgServer.URL, "http://")
	t.Setenv("ASKIFY_LISTEN", addr)
	out5, _, err := run("healthcheck")
	if err != nil || strings.TrimSpace(out5) != "ok" {
		t.Fatalf("expected container ASKIFY_LISTEN fallback ok, out=%q err=%v", out5, err)
	}
}
