package desktop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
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
	t.Setenv("ASKIFY_CACHE_DIR", cacheDir)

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
		Project: "askify",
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
	if r1.StatusCode != http.StatusOK || r1.Header.Get("X-Askify-Cache") != "MISS" || !bytes.Equal(b1, filePayload) {
		t.Fatalf("file blob 1 unexpected: status=%d cache=%q len=%d", r1.StatusCode, r1.Header.Get("X-Askify-Cache"), len(b1))
	}

	r2, err := http.Get(ctrl.GatewayURL() + "/api/blobs/" + fileMeta.ID)
	if err != nil {
		t.Fatalf("GET file blob 2: %v", err)
	}
	_ = r2.Body.Close()
	if r2.Header.Get("X-Askify-Cache") != "HIT" {
		t.Fatalf("file blob 2 cache header = %q, want HIT", r2.Header.Get("X-Askify-Cache"))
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
	if dJS.StatusCode != http.StatusOK || dJS.Header.Get("X-Askify-Cache") != "MISS" {
		t.Fatalf("archive subfile unexpected: status=%d cache=%q", dJS.StatusCode, dJS.Header.Get("X-Askify-Cache"))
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
	t.Setenv("ASKIFY_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))

	// 先构造一个外部运行的本机服务端，模拟用户已手动运行 askify serve。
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

	// 校验 setup 页面可正常渲染、不包含 Wails 专有绑定，且包含四档后台内存模式入口。
	setupResp, err := http.Get(ctrlB.SetupURL())
	if err != nil {
		t.Fatalf("GET /_desktop/setup: %v", err)
	}
	setupHTML, _ := io.ReadAll(setupResp.Body)
	_ = setupResp.Body.Close()
	setupText := string(setupHTML)
	if setupResp.StatusCode != http.StatusOK || strings.Contains(strings.ToLower(setupText), "wails") {
		t.Fatalf("unexpected setup page: status=%d", setupResp.StatusCode)
	}
	for _, want := range []string{`id="bgMemoryModeSelect"`, `value="keep"`, `value="idle"`, `value="aggressive"`, `value="browser_only"`} {
		if !strings.Contains(setupText, want) {
			t.Fatalf("setup page missing background memory control %q", want)
		}
	}
}

func TestDesktopPopupAPIsAndNoticeWatcher(t *testing.T) {
	t.Setenv("ASKIFY_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))

	remoteTS, remoteStore, _ := startMockRemoteServer(t, "tok-popup-secret")
	cfg := core.DefaultConfig()
	cfg.Server = remoteTS.URL
	cfg.Token = "tok-popup-secret"
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	popupCh := make(chan PopupEvent, 8)
	openMainCh := make(chan string, 4)
	dismissCh := make(chan struct{}, 4)

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		OnPopup: func(ev PopupEvent) {
			popupCh <- ev
		},
		OnOpenMain: func(itemID string) {
			openMainCh <- itemID
		},
		OnDismissPopup: func() {
			dismissCh <- struct{}{}
		},
	})
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	gw := ctrl.GatewayURL()

	// 1. GET /_desktop/api/status 不泄露明文 Token，并返回默认 popup 策略。
	statusResp, err := http.Get(gw + "/_desktop/api/status")
	if err != nil {
		t.Fatalf("GET /_desktop/api/status: %v", err)
	}
	statusBody, _ := io.ReadAll(statusResp.Body)
	_ = statusResp.Body.Close()
	if statusResp.StatusCode != http.StatusOK {
		t.Fatalf("status HTTP %d: %s", statusResp.StatusCode, string(statusBody))
	}
	if strings.Contains(string(statusBody), "tok-popup-secret") {
		t.Fatalf("status leaked secret token: %s", string(statusBody))
	}
	var snap Snapshot
	if err := json.Unmarshal(statusBody, &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if snap.PopupMode != core.PopupModeBackground ||
		snap.AskPopupPosition != core.PopupPosCenter ||
		snap.NotifyPopupPosition != core.DefaultNotifyPopupPosition() ||
		snap.CacheMaxMB != core.DefaultDesktopCacheMaxMB {
		t.Fatalf("unexpected default popup snapshot: %+v", snap)
	}

	// 2. POST /_desktop/api/prefs 更新并持久化分场景位置与 cache_max_mb，非法值返回 400。
	postJSON := func(path, body, origin string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, gw+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s failed: %v", path, err)
		}
		return resp
	}

	badPrefs := postJSON("/_desktop/api/prefs", `{"popup_mode":"invalid"}`, gw)
	_ = badPrefs.Body.Close()
	if badPrefs.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid popup_mode, got %d", badPrefs.StatusCode)
	}
	badCache := postJSON("/_desktop/api/prefs", `{"cache_max_mb":16}`, gw)
	_ = badCache.Body.Close()
	if badCache.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range cache_max_mb, got %d", badCache.StatusCode)
	}

	okPrefs := postJSON("/_desktop/api/prefs", `{"popup_mode":"always","ask_popup_position":"center-left","notify_popup_position":"bottom-right","cache_max_mb":512}`, gw)
	_ = okPrefs.Body.Close()
	if okPrefs.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for valid prefs, got %d", okPrefs.StatusCode)
	}
	reloaded, err := core.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig after prefs: %v", err)
	}
	if reloaded.Desktop.PopupMode != core.PopupModeAlways ||
		reloaded.Desktop.AskPopupPosition != core.PopupPosCenterLeft ||
		reloaded.Desktop.NotifyPopupPosition != core.PopupPosBottomRight ||
		reloaded.Desktop.CacheMaxMB != 512 {
		t.Fatalf("persisted desktop popup prefs mismatch: %+v", reloaded.Desktop)
	}
	if snapAfterPrefs := ctrl.Snapshot(); snapAfterPrefs.CacheMaxMB != 512 || snapAfterPrefs.Cache.MaxBytes != 512*1024*1024 {
		t.Fatalf("live cache max_bytes not updated: %+v", snapAfterPrefs)
	}

	clearResp := postJSON("/_desktop/api/cache/clear", `{}`, gw)
	_ = clearResp.Body.Close()
	if clearResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for /_desktop/api/cache/clear, got %d", clearResp.StatusCode)
	}

	// 3. POST /_desktop/api/test-popup 支持提问预览（kind=ask）与单向通知（kind=notify），且 GET /_desktop/api/popup-event 可读回。
	askTestResp := postJSON("/_desktop/api/test-popup", `{"kind":"ask"}`, gw)
	_ = askTestResp.Body.Close()
	if askTestResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for ask test-popup, got %d", askTestResp.StatusCode)
	}
	select {
	case ev := <-popupCh:
		if ev.Kind != PopupKindTest || ev.ItemKind != core.KindAsk || !ev.Force || len(ev.Options) != 3 {
			t.Fatalf("unexpected ask test popup event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ask test popup callback")
	}

	testResp := postJSON("/_desktop/api/test-popup", `{"kind":"notify"}`, gw)
	_ = testResp.Body.Close()
	if testResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for notify test-popup, got %d", testResp.StatusCode)
	}
	select {
	case ev := <-popupCh:
		if ev.Kind != PopupKindTest || ev.ItemKind != "" || !ev.Force {
			t.Fatalf("unexpected notify test popup event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for notify test popup callback")
	}

	evResp, err := http.Get(gw + "/_desktop/api/popup-event")
	if err != nil {
		t.Fatalf("GET /_desktop/api/popup-event: %v", err)
	}
	var latest PopupEvent
	_ = json.NewDecoder(evResp.Body).Decode(&latest)
	_ = evResp.Body.Close()
	if evResp.StatusCode != http.StatusOK || latest.Kind != PopupKindTest {
		t.Fatalf("unexpected latest popup event: status=%d ev=%+v", evResp.StatusCode, latest)
	}

	// 4. POST /_desktop/api/open-main 与 /_desktop/api/dismiss-popup 触发宿主回调。
	openResp := postJSON("/_desktop/api/open-main", `{"item_id":"ask-demo-1"}`, gw)
	_ = openResp.Body.Close()
	if openResp.StatusCode != http.StatusOK {
		t.Fatalf("open-main status = %d", openResp.StatusCode)
	}
	select {
	case id := <-openMainCh:
		if id != "ask-demo-1" {
			t.Fatalf("openMain itemID = %q, want ask-demo-1", id)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for openMain callback")
	}

	dismissResp := postJSON("/_desktop/api/dismiss-popup", `{}`, gw)
	_ = dismissResp.Body.Close()
	if dismissResp.StatusCode != http.StatusOK {
		t.Fatalf("dismiss-popup status = %d", dismissResp.StatusCode)
	}
	select {
	case <-dismissCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for dismissPopup callback")
	}

	// 5. 启用自定义通知浮窗后，上游推送 notice.created -> SSE watcher 触发 OnPopup（不增加 pending_count）。
	customChannel := core.NoticeChannelCustom
	if err := ctrl.UpdatePrefs(PrefsPatch{NoticeChannel: &customChannel}); err != nil {
		t.Fatalf("UpdatePrefs notice_channel=custom: %v", err)
	}
	// 给 SSE 连接建立留出短窗口后发送单向通知。
	time.Sleep(150 * time.Millisecond)
	notice, err := remoteStore.CreateNotice(core.CreateNoticeRequest{
		Title:   "构建完成",
		Body:    "CI 流水线已全部通过",
		Level:   core.NoticeSuccess,
		Project: "demo-repo",
	})
	if err != nil {
		t.Fatalf("CreateNotice: %v", err)
	}
	select {
	case ev := <-popupCh:
		if ev.Kind != PopupKindNotice || ev.ID != notice.ID || ev.Level != core.NoticeSuccess {
			t.Fatalf("unexpected notice popup event: %+v", ev)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for notice.created popup event")
	}
	if snapAfter := ctrl.Snapshot(); snapAfter.PendingCount != 0 {
		t.Fatalf("notice should not affect pending_count, got %d", snapAfter.PendingCount)
	}
}

func TestMainWindowActionAndWindowStateSSE(t *testing.T) {
	t.Parallel()
	actionCh := make(chan string, 8)
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		OnMainWindowAction: func(action string) error {
			actionCh <- action
			return nil
		},
	})
	ctrl.SetFramelessMain(true)
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	gw := ctrl.GatewayURL()
	snap := ctrl.Snapshot()
	if !snap.FramelessMain || snap.Platform == "" || snap.MainWindowMaximised {
		t.Fatalf("unexpected initial frameless snapshot: %+v", snap)
	}

	// 1. 订阅 /_desktop/api/events 验证 desktop.window_state 广播。
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, gw+"/_desktop/api/events", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /_desktop/api/events: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()

	sseCh := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			sseCh <- sc.Text()
		}
	}()

	// 等待初始 event: ready，确保订阅完成。
	deadline := time.After(2 * time.Second)
	for {
		select {
		case line := <-sseCh:
			if strings.HasPrefix(line, "event: ready") {
				goto subscribed
			}
		case <-deadline:
			t.Fatal("timed out waiting for desktop SSE subscription")
		}
	}
subscribed:
	ctrl.SetMainWindowMaximised(true)
	if !ctrl.Snapshot().MainWindowMaximised {
		t.Fatal("expected MainWindowMaximised=true in snapshot")
	}

	foundWindowState := false
	deadline2 := time.After(2 * time.Second)
	for !foundWindowState {
		select {
		case line := <-sseCh:
			if strings.Contains(line, `"type":"desktop.window_state"`) && strings.Contains(line, `"maximised":true`) {
				foundWindowState = true
			}
		case <-deadline2:
			t.Fatal("timed out waiting for desktop.window_state SSE event")
		}
	}

	// 2. 合法窗口动作触发 OnMainWindowAction 回调。
	postWindow := func(body string, origin string) *http.Response {
		req, err := http.NewRequest(http.MethodPost, gw+"/_desktop/api/main/window", strings.NewReader(body))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST /_desktop/api/main/window: %v", err)
		}
		return resp
	}

	for _, act := range []string{"minimise", "toggle_maximise", "drag", "reload", "rebuild", "close"} {
		resp := postWindow(`{"action":"`+act+`"}`, gw)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("action %q status = %d, want 200", act, resp.StatusCode)
		}
		select {
		case got := <-actionCh:
			if got != act {
				t.Fatalf("got action %q, want %q", got, act)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for action %q", act)
		}
	}

	// 3. 非法动作返回 400，跨源 Origin 返回 403。
	badResp := postWindow(`{"action":"explode"}`, gw)
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid action status = %d, want 400", badResp.StatusCode)
	}
	csrfResp := postWindow(`{"action":"close"}`, "https://evil.example")
	_ = csrfResp.Body.Close()
	if csrfResp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", csrfResp.StatusCode)
	}
}

func TestDesktopControllerExplicitConfigOverrides(t *testing.T) {
	t.Parallel()
	remoteSrv, _, _ := startMockRemoteServer(t, "override-secret")

	cfg := core.DefaultConfig()
	cfg.Server = "http://127.0.0.1:1"
	cfg.Token = "file-secret"
	cfg.Desktop.Mode = core.DesktopModeLocal
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ctrl := NewController(Options{
		ConfigPath:     cfgPath,
		DataDir:        t.TempDir(),
		ModeOverride:   "remote",
		ServerOverride: remoteSrv.URL,
		TokenOverride:  "override-secret",
	})
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	snap := ctrl.Snapshot()
	if snap.State != StateConnected || snap.Mode != core.DesktopModeRemote || snap.TargetURL != remoteSrv.URL {
		t.Fatalf("expected explicit overrides to connect remote %s, got %+v", remoteSrv.URL, snap)
	}
}

func TestWatcherResetsNotificationIDsOnSwitch(t *testing.T) {
	t.Parallel()
	backend := httptest.NewServer(http.NotFoundHandler())
	defer backend.Close()
	w := newEventWatcher(nil, nil, nil, nil, nil)
	defer w.Stop()
	const id = "ask-20261229-001"
	for _, account := range []string{"one", "two"} {
		w.Restart(backend.URL, account)
		if !w.markNotified(id) || w.markNotified(id) {
			t.Fatal("expected exactly one notification per account")
		}
	}
}
