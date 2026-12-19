package desktop

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/server"
)

func buildTestTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", name, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	var buf bytes.Buffer
	if _, _, err := blob.PackDirectoryTarGz(dir, &buf, 1024*1024); err != nil {
		t.Fatalf("PackDirectoryTarGz: %v", err)
	}
	return buf.Bytes()
}

func startMockRemoteServer(t *testing.T, token string) (*httptest.Server, *core.Store, blob.Store) {
	t.Helper()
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

	srv := server.New(server.Options{
		Store:   store,
		Blobs:   blobs,
		Token:   token,
		Version: "test-1.0",
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})
	return ts, store, blobs
}

func TestDesktopRemoteProxyCacheOfflineRangeSSEAndCSRF(t *testing.T) {
	const secretToken = "tok-remote-secret-123"
	remoteTS, remoteStore, remoteBlobs := startMockRemoteServer(t, secretToken)

	// 预先放一条历史待办，验证 watcher 启动时不应对历史存量补发系统通知。
	if _, err := remoteStore.CreateItem(core.CreateItemRequest{
		Kind:  core.KindVisual,
		Title: "历史待审项",
	}); err != nil {
		t.Fatalf("create backlog item: %v", err)
	}

	// 上传单文件 blob 与 HTML tar.gz 目录归档 blob。
	filePayload := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	fileMeta, err := remoteBlobs.PutFile(context.Background(), "demo.bin", "application/octet-stream", bytes.NewReader(filePayload), 1024*1024)
	if err != nil {
		t.Fatalf("PutFile: %v", err)
	}
	tarBytes := buildTestTarGz(t, map[string]string{
		"index.html": "<html><body>proto-v1</body></html>",
		"app.js":     "console.log('proto-js');",
	})
	archMeta, err := remoteBlobs.PutArchive(context.Background(), "proto.tar.gz", bytes.NewReader(tarBytes), 1024*1024)
	if err != nil {
		t.Fatalf("PutArchive: %v", err)
	}

	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.json")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	t.Setenv("ABENCH_CACHE_DIR", cacheDir)

	cfg := core.DefaultConfig()
	cfg.Server = remoteTS.URL
	cfg.Token = secretToken
	cfg.Desktop.Mode = core.DesktopModeRemote
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	var (
		mu             sync.Mutex
		pendingHistory []int
		notified       []NotificationEvent
		notifyCh       = make(chan NotificationEvent, 4)
	)
	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		OnPendingCount: func(n int) {
			mu.Lock()
			pendingHistory = append(pendingHistory, n)
			mu.Unlock()
		},
		OnNotify: func(ev NotificationEvent) {
			mu.Lock()
			notified = append(notified, ev)
			mu.Unlock()
			select {
			case notifyCh <- ev:
			default:
			}
		},
	})
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("Controller.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = ctrl.Shutdown(context.Background())
	})

	snap := ctrl.Snapshot()
	if snap.State != StateConnected || snap.Mode != core.DesktopModeRemote {
		t.Fatalf("expected connected remote state, got %+v", snap)
	}
	if ctrl.InitialURL() != ctrl.GatewayURL()+"/" {
		t.Fatalf("unexpected InitialURL: %s", ctrl.InitialURL())
	}

	// 1. 验证网关自动注入 Bearer Token，无需客户端携带 Token。
	resp, err := http.Get(ctrl.GatewayURL() + "/api/mode")
	if err != nil {
		t.Fatalf("GET /api/mode via gateway: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/mode status = %d, want 200", resp.StatusCode)
	}

	// 2. 验证 /_desktop/status 不泄露明文 Token。
	stResp, err := http.Get(ctrl.GatewayURL() + "/_desktop/status")
	if err != nil {
		t.Fatalf("GET /_desktop/status: %v", err)
	}
	stBody, _ := io.ReadAll(stResp.Body)
	_ = stResp.Body.Close()
	if strings.Contains(string(stBody), secretToken) {
		t.Fatalf("/_desktop/status leaked raw token: %s", string(stBody))
	}

	// 3. 验证 SSE 透传与 Watcher 新条目原生通知回调。
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ctrl.GatewayURL()+"/api/events", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /api/events via gateway: %v", err)
	}
	defer sseResp.Body.Close()

	helloReceived := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), "event: hello") {
				helloReceived <- true
				return
			}
		}
	}()
	select {
	case <-helloReceived:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSE hello frame through desktop gateway")
	}

	// 等待 watcher 同步完历史待办（约几十毫秒）后再创建一条新待办。
	time.Sleep(150 * time.Millisecond)
	newItem, err := remoteStore.CreateItem(core.CreateItemRequest{
		Kind:    core.KindAsk,
		Title:   "需要确认桌面缓存上限",
		Project: "agent-bench",
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	select {
	case ev := <-notifyCh:
		if ev.ItemID != newItem.ID || !strings.Contains(ev.Body, "桌面缓存上限") {
			t.Fatalf("unexpected notification event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for watcher OnNotify callback")
	}
	mu.Lock()
	if len(notified) != 1 {
		t.Fatalf("expected only 1 notification (no backlog spam), got %d: %+v", len(notified), notified)
	}
	mu.Unlock()

	// 4. 验证单文件 f-* 缓存 MISS -> HIT，以及目录归档 d-* 的 302 跳转 + 子资源缓存。
	r1, err := http.Get(ctrl.GatewayURL() + "/api/blobs/" + fileMeta.ID)
	if err != nil {
		t.Fatalf("GET file blob 1: %v", err)
	}
	b1, _ := io.ReadAll(r1.Body)
	_ = r1.Body.Close()
	if r1.StatusCode != http.StatusOK || r1.Header.Get("X-Abench-Cache") != "MISS" || !bytes.Equal(b1, filePayload) {
		t.Fatalf("file blob 1 unexpected: status=%d cache=%q len=%d", r1.StatusCode, r1.Header.Get("X-Abench-Cache"), len(b1))
	}

	r2, err := http.Get(ctrl.GatewayURL() + "/api/blobs/" + fileMeta.ID)
	if err != nil {
		t.Fatalf("GET file blob 2: %v", err)
	}
	_ = r2.Body.Close()
	if r2.Header.Get("X-Abench-Cache") != "HIT" {
		t.Fatalf("file blob 2 cache header = %q, want HIT", r2.Header.Get("X-Abench-Cache"))
	}

	noRedirectClient := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	dBare, err := noRedirectClient.Get(ctrl.GatewayURL() + "/api/blobs/" + archMeta.ID)
	if err != nil {
		t.Fatalf("GET archive bare root: %v", err)
	}
	_ = dBare.Body.Close()
	if dBare.StatusCode != http.StatusFound || !strings.HasSuffix(dBare.Header.Get("Location"), "/api/blobs/"+archMeta.ID+"/") {
		t.Fatalf("archive bare root expected 302 redirect, got status=%d loc=%q", dBare.StatusCode, dBare.Header.Get("Location"))
	}

	dIdx, err := http.Get(ctrl.GatewayURL() + "/api/blobs/" + archMeta.ID + "/")
	if err != nil {
		t.Fatalf("GET archive index: %v", err)
	}
	dIdxBody, _ := io.ReadAll(dIdx.Body)
	_ = dIdx.Body.Close()
	if dIdx.StatusCode != http.StatusOK || !strings.Contains(string(dIdxBody), "proto-v1") {
		t.Fatalf("archive index unexpected: status=%d body=%q", dIdx.StatusCode, string(dIdxBody))
	}

	dJS, err := http.Get(ctrl.GatewayURL() + "/api/blobs/" + archMeta.ID + "/app.js")
	if err != nil {
		t.Fatalf("GET archive subfile: %v", err)
	}
	_ = dJS.Body.Close()
	if dJS.StatusCode != http.StatusOK || dJS.Header.Get("X-Abench-Cache") != "MISS" {
		t.Fatalf("archive subfile unexpected: status=%d cache=%q", dJS.StatusCode, dJS.Header.Get("X-Abench-Cache"))
	}

	// 5. 断开远端上游，验证已缓存的 f-* 与 d-* 仍离线可读且支持 Range 206。
	// 注意：watcher 持有上游 /api/events 长连接，需先主动断开上游连接再 Close，避免 httptest.Server.Close 阻塞。
	sseCancel()
	remoteTS.CloseClientConnections()
	remoteTS.Close()

	rangeReq, _ := http.NewRequest(http.MethodGet, ctrl.GatewayURL()+"/api/blobs/"+fileMeta.ID, nil)
	rangeReq.Header.Set("Range", "bytes=0-9")
	rangeResp, err := http.DefaultClient.Do(rangeReq)
	if err != nil {
		t.Fatalf("offline Range request failed: %v", err)
	}
	rangeBody, _ := io.ReadAll(rangeResp.Body)
	_ = rangeResp.Body.Close()
	if rangeResp.StatusCode != http.StatusPartialContent || string(rangeBody) != "0123456789" {
		t.Fatalf("offline Range unexpected: status=%d body=%q", rangeResp.StatusCode, string(rangeBody))
	}

	offlineIdx, err := http.Get(ctrl.GatewayURL() + "/api/blobs/" + archMeta.ID + "/")
	if err != nil {
		t.Fatalf("offline archive index failed: %v", err)
	}
	offlineIdxBody, _ := io.ReadAll(offlineIdx.Body)
	_ = offlineIdx.Body.Close()
	if offlineIdx.StatusCode != http.StatusOK || !strings.Contains(string(offlineIdxBody), "proto-v1") {
		t.Fatalf("offline archive index unexpected: status=%d body=%q", offlineIdx.StatusCode, string(offlineIdxBody))
	}

	// 6. 验证 /_desktop/* 写接口 CSRF 防护（跨源拒绝 + 同源允许清空缓存）。
	evilReq, _ := http.NewRequest(http.MethodPost, ctrl.GatewayURL()+"/_desktop/cache/clear", strings.NewReader(`{}`))
	evilReq.Header.Set("Content-Type", "application/json")
	evilReq.Header.Set("Origin", "https://evil.example")
	evilResp, err := http.DefaultClient.Do(evilReq)
	if err != nil {
		t.Fatalf("evil CSRF request error: %v", err)
	}
	_ = evilResp.Body.Close()
	if evilResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin POST, got %d", evilResp.StatusCode)
	}

	clearReq, _ := http.NewRequest(http.MethodPost, ctrl.GatewayURL()+"/_desktop/cache/clear", strings.NewReader(`{}`))
	clearReq.Header.Set("Content-Type", "application/json")
	clearReq.Header.Set("Origin", ctrl.GatewayURL())
	clearResp, err := http.DefaultClient.Do(clearReq)
	if err != nil {
		t.Fatalf("same-origin cache clear failed: %v", err)
	}
	_ = clearResp.Body.Close()
	if clearResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for same-origin cache clear, got %d", clearResp.StatusCode)
	}
	if stats := ctrl.CacheStats(); stats.EntryCount != 0 {
		t.Fatalf("expected 0 entries after clear, got %+v", stats)
	}
}

func TestDesktopLocalEmbeddedAttachAndHotSwitch(t *testing.T) {
	t.Setenv("ABENCH_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))

	// 先构造一个外部运行的本机服务端，模拟用户已手动运行 abench serve。
	existingTS, _, _ := startMockRemoteServer(t, "")
	existingAddr := strings.TrimPrefix(existingTS.URL, "http://")

	// 场景 A：本机模式探测到已有控制面 -> attached 复用，不产生双写。
	cfgA := core.DefaultConfig()
	cfgA.Desktop.Mode = core.DesktopModeLocal
	cfgA.Desktop.LocalListen = existingAddr
	cfgPathA := filepath.Join(t.TempDir(), "config-a.json")
	if err := core.SaveConfig(cfgPathA, cfgA); err != nil {
		t.Fatalf("SaveConfig A: %v", err)
	}

	ctrlA := NewController(Options{
		ConfigPath: cfgPathA,
		DataDir:    t.TempDir(),
	})
	if err := ctrlA.Start(context.Background()); err != nil {
		t.Fatalf("ctrlA Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrlA.Shutdown(context.Background()) })

	snapA := ctrlA.Snapshot()
	if snapA.State != StateConnected || snapA.Mode != core.DesktopModeLocal || snapA.LocalKind != LocalKindAttached {
		t.Fatalf("expected local attached mode, got %+v", snapA)
	}

	// 场景 B：空配置（auto 模式，指向一个空闲端口）-> 自动启动内嵌服务端，并热切换到远端再切回本机。
	cfgB := core.DefaultConfig()
	cfgB.Desktop.Mode = core.DesktopModeAuto
	cfgB.Desktop.LocalListen = "127.0.0.1:0"
	cfgPathB := filepath.Join(t.TempDir(), "config-b.json")
	if err := core.SaveConfig(cfgPathB, cfgB); err != nil {
		t.Fatalf("SaveConfig B: %v", err)
	}

	ctrlB := NewController(Options{
		ConfigPath: cfgPathB,
		DataDir:    t.TempDir(),
	})
	if err := ctrlB.Start(context.Background()); err != nil {
		t.Fatalf("ctrlB Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrlB.Shutdown(context.Background()) })

	snapB := ctrlB.Snapshot()
	if snapB.State != StateConnected || snapB.Mode != core.DesktopModeLocal || snapB.LocalKind != LocalKindEmbedded {
		t.Fatalf("expected local embedded mode, got %+v", snapB)
	}

	// 热切到远端模式。
	remoteTS, _, _ := startMockRemoteServer(t, "tok-hot-switch")
	if err := ctrlB.SwitchToRemote(context.Background(), remoteTS.URL, "tok-hot-switch", true); err != nil {
		t.Fatalf("SwitchToRemote: %v", err)
	}
	snapB = ctrlB.Snapshot()
	if snapB.Mode != core.DesktopModeRemote || snapB.LocalKind != LocalKindNone || snapB.TargetURL != remoteTS.URL {
		t.Fatalf("unexpected snapshot after SwitchToRemote: %+v", snapB)
	}

	// 再热切回本机模式。
	if err := ctrlB.SwitchToLocal(context.Background(), true); err != nil {
		t.Fatalf("SwitchToLocal: %v", err)
	}
	snapB = ctrlB.Snapshot()
	if snapB.Mode != core.DesktopModeLocal || snapB.State != StateConnected {
		t.Fatalf("unexpected snapshot after SwitchToLocal: %+v", snapB)
	}

	// 校验 setup 页面可正常渲染且不包含任何 Wails 专有绑定。
	setupResp, err := http.Get(ctrlB.SetupURL())
	if err != nil {
		t.Fatalf("GET /_desktop/setup: %v", err)
	}
	setupHTML, _ := io.ReadAll(setupResp.Body)
	_ = setupResp.Body.Close()
	if setupResp.StatusCode != http.StatusOK || strings.Contains(strings.ToLower(string(setupHTML)), "wails") {
		t.Fatalf("unexpected setup page: status=%d", setupResp.StatusCode)
	}
}
