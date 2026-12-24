package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestBrowserOpenPolicyAndGuardrails(t *testing.T) {
	t.Parallel()

	t.Run("default never does not open", func(t *testing.T) {
		t.Parallel()
		called := false
		res := maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-1", browserOpenOptions{
			policy: core.BrowserOpenNever,
			isHeadlessFn: func(func(string) string) (bool, string) {
				return false, ""
			},
			openFn: func(string) error {
				called = true
				return nil
			},
		})
		if called || res.Opened || res.Reason != "policy_never" {
			t.Fatalf("expected policy_never skip, got called=%v res=%+v", called, res)
		}
	})

	t.Run("no-open flag overrides always policy", func(t *testing.T) {
		t.Parallel()
		called := false
		res := maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-1", browserOpenOptions{
			policy:         core.BrowserOpenAlways,
			explicitNoOpen: true,
			isHeadlessFn: func(func(string) string) (bool, string) {
				return false, ""
			},
			openFn: func(string) error {
				called = true
				return nil
			},
		})
		if called || res.Opened || res.Reason != "disabled_by_flag" {
			t.Fatalf("expected disabled_by_flag, got called=%v res=%+v", called, res)
		}
	})

	t.Run("rejects unsafe url schemes", func(t *testing.T) {
		t.Parallel()
		for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd", "http://127.0.0.1:4173/\nfoo", ""} {
			called := false
			res := maybeOpenBrowser(bad, browserOpenOptions{
				explicitOpen: true,
				isHeadlessFn: func(func(string) string) (bool, string) { return false, "" },
				openFn:       func(string) error { called = true; return nil },
			})
			if called || res.Opened || res.Reason != "invalid_url" {
				t.Fatalf("expected invalid_url for %q, got called=%v res=%+v", bad, called, res)
			}
		}
	})

	t.Run("ssh and ci environments auto-suppress even when explicit open", func(t *testing.T) {
		t.Parallel()
		for _, envMap := range []map[string]string{
			{"SSH_CONNECTION": "10.0.0.1 54321 10.0.0.2 22", "DISPLAY": ":0"},
			{"CI": "true", "DISPLAY": ":0"},
		} {
			called := false
			res := maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-1", browserOpenOptions{
				explicitOpen: true,
				env:          func(k string) string { return envMap[k] },
				openFn:       func(string) error { called = true; return nil },
			})
			if called || res.Opened || !strings.HasPrefix(res.Reason, "headless:") {
				t.Fatalf("expected headless suppression for %+v, got called=%v res=%+v", envMap, called, res)
			}
		}
	})

	t.Run("when_no_client skips when active client online and enforces cooldown", func(t *testing.T) {
		t.Parallel()
		cacheDir := t.TempDir()
		now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		var openedURLs []string

		opts := browserOpenOptions{
			policy:       core.BrowserOpenWhenNoClient,
			cooldown:     60 * time.Second,
			cooldownDir:  cacheDir,
			isHeadlessFn: func(func(string) string) (bool, string) { return false, "" },
			nowFn:        func() time.Time { return now },
			openFn: func(u string) error {
				openedURLs = append(openedURLs, u)
				return nil
			},
		}

		// 1. Active client online -> skip
		opts.activeClients = 1
		res := maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-1", opts)
		if res.Opened || res.Reason != "active_client_online" {
			t.Fatalf("expected active_client_online, got %+v", res)
		}

		// 2. Zero active clients -> open once
		opts.activeClients = 0
		res = maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-2", opts)
		if !res.Opened || len(openedURLs) != 1 {
			t.Fatalf("expected first open to succeed, got res=%+v urls=%v", res, openedURLs)
		}

		// 3. Second call within cooldown -> skip
		now = now.Add(20 * time.Second)
		res = maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-3", opts)
		if res.Opened || res.Reason != "cooldown" {
			t.Fatalf("expected cooldown skip, got %+v", res)
		}

		// 4. Explicit --open bypasses cooldown
		opts.explicitOpen = true
		res = maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-4", opts)
		if !res.Opened || len(openedURLs) != 2 {
			t.Fatalf("expected explicit --open to bypass cooldown, got res=%+v urls=%v", res, openedURLs)
		}

		// 5. After cooldown expires -> opens again
		opts.explicitOpen = false
		now = now.Add(65 * time.Second)
		res = maybeOpenBrowser("http://127.0.0.1:4173/?item=ask-5", opts)
		if !res.Opened || len(openedURLs) != 3 {
			t.Fatalf("expected open after cooldown expiry, got res=%+v urls=%v", res, openedURLs)
		}
	})
}

func TestAskAndPushReturnReviewURLAndRespectActiveSSEClient(t *testing.T) {
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	srv := server.New(server.Options{Store: store, Version: "test"})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// Stub browser open hooks cleanly (restored on cleanup).
	origOpen := browserOpenFunc
	origHeadless := browserHeadlessCheck
	origCooldownDir := browserCooldownDir
	t.Cleanup(func() {
		browserOpenFunc = origOpen
		browserHeadlessCheck = origHeadless
		browserCooldownDir = origCooldownDir
	})

	var (
		mu         sync.Mutex
		openedURLs []string
	)
	browserOpenFunc = func(raw string) error {
		mu.Lock()
		openedURLs = append(openedURLs, raw)
		mu.Unlock()
		return nil
	}
	browserHeadlessCheck = func(func(string) string) (bool, string) { return false, "" }
	browserCooldownDir = func() string { return t.TempDir() }

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := core.DefaultConfig()
	cfg.Server = ts.URL
	cfg.BrowserOpen = core.BrowserOpenNever
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// 1. Default policy (never): returns review_url in JSON, does NOT open browser.
	var out, errBuf bytes.Buffer
	err = runAsk([]string{
		"--config", cfgPath,
		"--no-wait",
		"--no-session",
		"-o", "a:方案 A",
		"-o", "b:方案 B",
		"采用哪种策略？",
	}, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
	if err != nil {
		t.Fatalf("runAsk default never failed: %v (stderr=%s)", err, errBuf.String())
	}
	var item core.Item
	if err := json.Unmarshal(out.Bytes(), &item); err != nil {
		t.Fatalf("unmarshal item: %v (%s)", err, out.String())
	}
	wantPrefix := ts.URL + "/?item=" + item.ID
	if item.ReviewURL != wantPrefix {
		t.Fatalf("expected review_url=%q, got %q", wantPrefix, item.ReviewURL)
	}
	mu.Lock()
	if len(openedURLs) != 0 {
		mu.Unlock()
		t.Fatalf("expected 0 browser opens under default never policy, got %v", openedURLs)
	}
	mu.Unlock()

	// 2. Switch config to when_no_client and connect a live UI SSE stream -> must NOT open browser!
	cfg.BrowserOpen = core.BrowserOpenWhenNoClient
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig when_no_client: %v", err)
	}

	sseCtx, cancelSSE := context.WithCancel(context.Background())
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/events", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		cancelSSE()
		t.Fatalf("connect SSE: %v", err)
	}
	// Read first chunk (hello frame) so the server has definitely registered the UI client.
	helloBuf := make([]byte, 256)
	if _, err := sseResp.Body.Read(helloBuf); err != nil && err != io.EOF {
		cancelSSE()
		_ = sseResp.Body.Close()
		t.Fatalf("read SSE hello: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	err = runAsk([]string{
		"--config", cfgPath,
		"--no-wait",
		"--no-session",
		"-o", "yes:是",
		"-o", "no:否",
		"在线客户端抑制测试",
	}, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
	if err != nil {
		cancelSSE()
		_ = sseResp.Body.Close()
		t.Fatalf("runAsk with SSE online failed: %v", err)
	}
	mu.Lock()
	if len(openedURLs) != 0 {
		mu.Unlock()
		cancelSSE()
		_ = sseResp.Body.Close()
		t.Fatalf("expected 0 browser opens while UI SSE connected, got %v", openedURLs)
	}
	mu.Unlock()

	// 3. Close UI SSE stream, wait briefly for unregister, then when_no_client SHOULD open once!
	cancelSSE()
	_ = sseResp.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		resp, hErr := http.Get(ts.URL + "/api/health")
		if hErr == nil {
			var h struct {
				ActiveUIClients int `json:"active_ui_clients"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&h)
			_ = resp.Body.Close()
			if h.ActiveUIClients == 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}

	out.Reset()
	errBuf.Reset()
	err = runPush([]string{
		"--config", cfgPath,
		"--title", "无客户端时自动打开测试",
		"--markdown", "# hello",
	}, cliIO{in: strings.NewReader(""), out: &out, err: &errBuf})
	if err != nil {
		t.Fatalf("runPush when_no_client failed: %v", err)
	}
	var pushed core.Item
	if err := json.Unmarshal(out.Bytes(), &pushed); err != nil {
		t.Fatalf("unmarshal pushed: %v", err)
	}
	if pushed.ReviewURL == "" {
		t.Fatalf("expected pushed review_url to be populated")
	}
	mu.Lock()
	if len(openedURLs) != 1 || openedURLs[0] != pushed.ReviewURL {
		mu.Unlock()
		t.Fatalf("expected 1 browser open for %q, got %v", pushed.ReviewURL, openedURLs)
	}
	mu.Unlock()

	// 4. askify open --print-only prints item URL without invoking browser.
	out.Reset()
	errBuf.Reset()
	err = runOpen([]string{"--config", cfgPath, "--print-only", pushed.ID}, cliIO{
		in: strings.NewReader(""), out: &out, err: &errBuf,
	})
	if err != nil {
		t.Fatalf("runOpen --print-only failed: %v", err)
	}
	if got := strings.TrimSpace(out.String()); got != pushed.ReviewURL {
		t.Fatalf("expected open --print-only=%q, got %q", pushed.ReviewURL, got)
	}

	// 5. Mutually exclusive --open and --no-open rejected cleanly.
	err = runAsk([]string{"--config", cfgPath, "--open", "--no-open", "bad"}, cliIO{
		in: strings.NewReader(""), out: &bytes.Buffer{}, err: &bytes.Buffer{},
	})
	if err == nil || !strings.Contains(err.Error(), "--open") {
		t.Fatalf("expected error on --open + --no-open, got %v", err)
	}
}
