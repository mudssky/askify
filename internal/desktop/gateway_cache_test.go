package desktop

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
)

func reserveFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func TestGatewayPreferredPortAndFallback(t *testing.T) {
	t.Setenv("ABENCH_DESKTOP_MODE", "")
	t.Setenv("ABENCH_SERVER", "")
	t.Setenv("ABENCH_TOKEN", "")
	t.Setenv("ABENCH_DESKTOP_GATEWAY_PORT", "")

	preferredPort := reserveFreePort(t)
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := core.DefaultConfig()
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.CacheDir = filepath.Join(tmp, "cache1")
	cfg.Desktop.GatewayPort = preferredPort
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ctrl1 := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    filepath.Join(tmp, "data1"),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := ctrl1.Start(ctx); err != nil {
		t.Fatalf("ctrl1.Start: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = ctrl1.Shutdown(shutCtx)
	}()

	wantURL := fmt.Sprintf("http://127.0.0.1:%d", preferredPort)
	if got := ctrl1.GatewayURL(); got != wantURL {
		t.Fatalf("ctrl1.GatewayURL() = %q, want %q", got, wantURL)
	}

	// 同端口已被 ctrl1 占用时，第二个控制器必须自动回退随机回环端口，不启动失败
	cfgPath2 := filepath.Join(tmp, "config2.json")
	cfg.Desktop.CacheDir = filepath.Join(tmp, "cache2")
	if err := core.SaveConfig(cfgPath2, cfg); err != nil {
		t.Fatalf("SaveConfig 2: %v", err)
	}
	ctrl2 := NewController(Options{
		ConfigPath: cfgPath2,
		DataDir:    filepath.Join(tmp, "data2"),
	})
	if err := ctrl2.Start(ctx); err != nil {
		t.Fatalf("ctrl2.Start fallback failed: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = ctrl2.Shutdown(shutCtx)
	}()

	if got := ctrl2.GatewayURL(); got == "" || got == wantURL || !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Fatalf("ctrl2 expected fallback loopback port distinct from %q, got %q", wantURL, got)
	}
}

func TestGatewayCachesRemoteFrontendAssets(t *testing.T) {
	t.Setenv("ABENCH_DESKTOP_MODE", "")
	t.Setenv("ABENCH_SERVER", "")
	t.Setenv("ABENCH_TOKEN", "")
	t.Setenv("ABENCH_DESKTOP_GATEWAY_PORT", "")

	var assetHits atomic.Int32
	stopSSE := make(chan struct{})
	var closeStopOnce func()
	{
		var closed atomic.Bool
		closeStopOnce = func() {
			if closed.CompareAndSwap(false, true) {
				close(stopSSE)
			}
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"blob_driver":"local"}`))
		case "/api/events":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-stopSSE:
			}
		case "/assets/popup-123456.js":
			assetHits.Add(1)
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			_, _ = w.Write([]byte(`console.log("cached-popup-asset")`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer func() {
		closeStopOnce()
		upstream.CloseClientConnections()
		upstream.Close()
	}()

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := core.DefaultConfig()
	cfg.Server = upstream.URL
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.CacheDir = filepath.Join(tmp, "cache")
	cfg.Desktop.GatewayPort = reserveFreePort(t)
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    filepath.Join(tmp, "data"),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := ctrl.Start(ctx); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = ctrl.Shutdown(shutCtx)
	}()

	gw := ctrl.GatewayURL()

	// 1. 首次请求回源并写入 DiskCache -> MISS + immutable
	resp1, err := http.Get(gw + "/assets/popup-123456.js")
	if err != nil {
		t.Fatalf("first asset GET: %v", err)
	}
	body1, _ := io.ReadAll(resp1.Body)
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("first asset status = %d, want 200", resp1.StatusCode)
	}
	if got := resp1.Header.Get("X-ABench-Cache"); got != "MISS" {
		t.Fatalf("first X-ABench-Cache = %q, want MISS", got)
	}
	if got := resp1.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("first Cache-Control = %q, want immutable", got)
	}
	if string(body1) != `console.log("cached-popup-asset")` {
		t.Fatalf("unexpected body1: %q", string(body1))
	}

	// 2. 再次请求（即使断开远端上游也应离线命中 DiskCache）-> HIT + 0 次额外回源
	closeStopOnce()
	upstream.CloseClientConnections()
	upstream.Close()
	resp2, err := http.Get(gw + "/assets/popup-123456.js")
	if err != nil {
		t.Fatalf("second asset GET: %v", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("second asset status = %d, want 200", resp2.StatusCode)
	}
	if got := resp2.Header.Get("X-ABench-Cache"); got != "HIT" {
		t.Fatalf("second X-ABench-Cache = %q, want HIT", got)
	}
	if got := resp2.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("second Cache-Control = %q, want immutable", got)
	}
	if string(body2) != string(body1) {
		t.Fatalf("body2 mismatch: %q", string(body2))
	}
	if hits := assetHits.Load(); hits != 1 {
		t.Fatalf("expected exactly 1 upstream fetch, got %d", hits)
	}
}

func TestGatewayPopupDragEndpoint(t *testing.T) {
	t.Setenv("ABENCH_DESKTOP_MODE", "")
	t.Setenv("ABENCH_SERVER", "")
	t.Setenv("ABENCH_TOKEN", "")
	t.Setenv("ABENCH_DESKTOP_GATEWAY_PORT", "")

	var dragCalls atomic.Int32
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")
	cfg := core.DefaultConfig()
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.CacheDir = filepath.Join(tmp, "cache")
	cfg.Desktop.GatewayPort = reserveFreePort(t)
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    filepath.Join(tmp, "data"),
		OnDragPopup: func() {
			dragCalls.Add(1)
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := ctrl.Start(ctx); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	defer func() {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer shutCancel()
		_ = ctrl.Shutdown(shutCtx)
	}()

	req, _ := http.NewRequest(http.MethodPost, ctrl.GatewayURL()+"/_desktop/api/popup/drag", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", ctrl.GatewayURL())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /_desktop/api/popup/drag: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if dragCalls.Load() != 1 {
		t.Fatalf("expected OnDragPopup called once, got %d", dragCalls.Load())
	}
}

