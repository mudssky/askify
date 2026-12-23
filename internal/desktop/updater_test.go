package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
)

func TestDesktopPopupReadyAndSelfUpdateFlow(t *testing.T) {
	// 1. 准备带 releases 目录的模拟远端控制面
	releasesDir := t.TempDir()
	newBin := append([]byte{'M', 'Z'}, bytes.Repeat([]byte("NEW-DESKTOP-EXE!"), 256)...)
	newSum := sha256.Sum256(newBin)
	newSHA := hex.EncodeToString(newSum[:])
	if err := os.WriteFile(
		filepath.Join(releasesDir, "askify-desktop-windows-amd64.exe"),
		newBin,
		0o644,
	); err != nil {
		t.Fatalf("write new release binary: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(releasesDir, "manifest.json"),
		[]byte(`{"version":"0.2.2","notes":"测试自动更新替换"}`),
		0o644,
	); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	remoteStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = remoteStore.Close() })

	srv := server.New(server.Options{
		Store:       remoteStore,
		Token:       "tok-update",
		Version:     "0.2.2",
		ReleasesDir: releasesDir,
	})
	remoteTS := httptest.NewServer(srv)
	t.Cleanup(remoteTS.Close)

	// 2. 构造本地假“当前运行中桌面可执行文件”
	exeDir := t.TempDir()
	fakeExe := filepath.Join(exeDir, "askify-desktop-windows-amd64.exe")
	oldBin := append([]byte{'M', 'Z'}, bytes.Repeat([]byte("OLD-DESKTOP-EXE!"), 256)...)
	if err := os.WriteFile(fakeExe, oldBin, 0o755); err != nil {
		t.Fatalf("write fake old exe: %v", err)
	}

	cfg := core.DefaultConfig()
	cfg.Server = remoteTS.URL
	cfg.Token = "tok-update"
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.CacheDir = filepath.Join(t.TempDir(), "cache")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	readyCh := make(chan string, 2)
	var restartCalled atomic.Bool
	spawnCh := make(chan []string, 2)

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		Version:    "0.2.0-dev",
		OnPopupReady: func(id string, width, height int) {
			readyCh <- fmt.Sprintf("%s:%dx%d", id, width, height)
		},
		OnRequestRestart: func() {
			restartCalled.Store(true)
		},
	})
	// 注入测试用假可执行路径与平台，避免改写 go test 自身进程
	ctrl.mu.Lock()
	ctrl.selfExePath = fakeExe
	ctrl.selfOS = "windows"
	ctrl.selfArch = "amd64"
	ctrl.minReleaseBytes = 128
	ctrl.selfSHA256 = ""
	ctrl.spawnRestart = func(exePath string, args []string) error {
		spawnCh <- append([]string{exePath}, args...)
		return nil
	}
	ctrl.initSelfBinaryInfo()
	ctrl.mu.Unlock()

	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	gw := ctrl.GatewayURL()
	postJSON := func(path, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, gw+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", gw)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 3. 验证 /_desktop/api/popup/ready 回调触发 OnPopupReady（含可选宽高）
	readyResp := postJSON("/_desktop/api/popup/ready", `{"id":"test-123","width":640,"height":520}`)
	_ = readyResp.Body.Close()
	if readyResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for popup/ready, got %d", readyResp.StatusCode)
	}
	select {
	case gotReady := <-readyCh:
		if gotReady != "test-123:640x520" {
			t.Fatalf("unexpected popup ready payload: %q", gotReady)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnPopupReady")
	}

	// 4. POST /_desktop/api/update/check 应识别出可更新版本
	checkResp := postJSON("/_desktop/api/update/check", `{}`)
	var snap Snapshot
	if err := json.NewDecoder(checkResp.Body).Decode(&snap); err != nil {
		t.Fatalf("decode check snapshot: %v", err)
	}
	_ = checkResp.Body.Close()
	if checkResp.StatusCode != http.StatusOK || snap.Update.Status != UpdateStatusAvailable || snap.Update.LatestSHA256 != newSHA {
		t.Fatalf("expected available update, got status=%d %+v", checkResp.StatusCode, snap.Update)
	}

	// 5. POST /_desktop/api/update/apply 下载校验、原子替换 fakeExe、保留 .old 并带 --wait-pid 拉起新进程
	applyResp := postJSON("/_desktop/api/update/apply", `{}`)
	_ = applyResp.Body.Close()
	if applyResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for update/apply, got %d", applyResp.StatusCode)
	}

	select {
	case spawned := <-spawnCh:
		if len(spawned) == 0 || spawned[0] != fakeExe || !slices.Contains(spawned, "--wait-pid") {
			t.Fatalf("unexpected spawn args: %+v", spawned)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for update spawn; latest state=%+v", ctrl.Snapshot().Update)
	}

	// 等待 300ms 延迟触发的 OnRequestRestart
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !restartCalled.Load() {
		time.Sleep(25 * time.Millisecond)
	}
	if !restartCalled.Load() {
		t.Fatal("expected OnRequestRestart to be called after update apply")
	}

	gotNewBytes, err := os.ReadFile(fakeExe)
	if err != nil || !bytes.Equal(gotNewBytes, newBin) {
		t.Fatalf("replaced executable content mismatch: err=%v len=%d", err, len(gotNewBytes))
	}
	gotOldBytes, err := os.ReadFile(fakeExe + ".old")
	if err != nil || !bytes.Equal(gotOldBytes, oldBin) {
		t.Fatalf("backup .old executable content mismatch: err=%v len=%d", err, len(gotOldBytes))
	}

	// 6. 模拟新进程启动后的校验：SHA-256 一致 -> up_to_date
	ctrl.mu.Lock()
	ctrl.selfSHA256 = newSHA
	ctrl.updateState.Status = UpdateStatusIdle
	ctrl.mu.Unlock()
	st, err := ctrl.CheckForUpdate(context.Background())
	if err != nil || st.Status != UpdateStatusUpToDate {
		t.Fatalf("expected up_to_date after applying update, got err=%v st=%+v", err, st)
	}
}

func TestDesktopRestartSelfAndGatewayEndpoint(t *testing.T) {
	if got := stripRestartArgs([]string{"--minimized", "--wait-pid", "99", "--mode=remote", "-minimized=true"}, true); !slices.Equal(got, []string{"--mode=remote"}) {
		t.Fatalf("stripRestartArgs mismatch: got %+v", got)
	}

	fakeExe := filepath.Join(t.TempDir(), "askify-desktop")
	if err := os.WriteFile(fakeExe, []byte("stub"), 0o755); err != nil {
		t.Fatalf("write stub exe: %v", err)
	}

	cfg := core.DefaultConfig()
	cfg.Desktop.Mode = core.DesktopModeLocal
	cfg.Desktop.CacheDir = filepath.Join(t.TempDir(), "cache")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	var restartCalled atomic.Bool
	spawnCh := make(chan []string, 2)
	notifyCh := make(chan NotificationEvent, 2)

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		Version:    "0.2.0-dev",
		OnNotify: func(ev NotificationEvent) {
			notifyCh <- ev
		},
		OnRequestRestart: func() {
			restartCalled.Store(true)
		},
	})
	ctrl.mu.Lock()
	ctrl.selfExePath = fakeExe
	ctrl.spawnRestart = func(exePath string, args []string) error {
		spawnCh <- append([]string{exePath}, args...)
		return nil
	}
	ctrl.mu.Unlock()

	// 本地通知回调即使在未连远端/无弹窗时也能送达
	ctrl.SendLocalNotification("askify-update-test", "测试标题", "测试内容")
	select {
	case ev := <-notifyCh:
		if ev.ID != "askify-update-test" || ev.Title != "测试标题" {
			t.Fatalf("unexpected local notification: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for SendLocalNotification")
	}

	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() { _ = ctrl.Shutdown(context.Background()) })

	gw := ctrl.GatewayURL()
	req, err := http.NewRequest(http.MethodPost, gw+"/_desktop/api/restart", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", gw)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /_desktop/api/restart: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 from /_desktop/api/restart, got %d", resp.StatusCode)
	}

	select {
	case spawned := <-spawnCh:
		if len(spawned) == 0 || spawned[0] != fakeExe || !slices.Contains(spawned, "--wait-pid") {
			t.Fatalf("unexpected restart spawn args: %+v", spawned)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RestartSelf spawn")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !restartCalled.Load() {
		time.Sleep(20 * time.Millisecond)
	}
	if !restartCalled.Load() {
		t.Fatal("expected OnRequestRestart to fire after RestartSelf")
	}
}

func TestSyncMacOSBundleInfoPlist(t *testing.T) {
	tmp := t.TempDir()
	appBundle := filepath.Join(tmp, "Askify.app")
	macosDir := filepath.Join(appBundle, "Contents", "MacOS")
	if err := os.MkdirAll(macosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(macosDir, "askify")
	if err := os.WriteFile(exePath, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(appBundle, "Contents", "Info.plist")
	samplePlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>CFBundleShortVersionString</key>
  <string>0.2.0</string>
  <key>CFBundleVersion</key>
  <string>0.2.0</string>
</dict>
</plist>
`
	if err := os.WriteFile(plistPath, []byte(samplePlist), 0o644); err != nil {
		t.Fatal(err)
	}

	gotBundle, updated := syncMacOSBundleInfoPlist(exePath, "0.3.0-dev-abc1234-190500")
	if !updated || gotBundle != appBundle {
		t.Fatalf("expected updated=true bundle=%q, got updated=%v bundle=%q", appBundle, updated, gotBundle)
	}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if strings.Contains(content, "<string>0.2.0</string>") {
		t.Fatalf("expected old version replaced, got:\n%s", content)
	}
	if strings.Count(content, "<string>0.3.0-dev-abc1234-190500</string>") != 2 {
		t.Fatalf("expected both plist version fields updated, got:\n%s", content)
	}

	// 非 .app 路径应静默跳过
	plainExe := filepath.Join(tmp, "askify-desktop-darwin-arm64")
	if b, ok := syncMacOSBundleInfoPlist(plainExe, "0.4.0"); ok || b != "" {
		t.Fatalf("expected non-bundle binary skipped, got bundle=%q ok=%v", b, ok)
	}
}

func TestIsUpdateCheckDue(t *testing.T) {
	now := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)
	if !isUpdateCheckDue("", now) {
		t.Fatal("empty lastCheckedAt should be due")
	}
	if !isUpdateCheckDue("invalid-ts", now) {
		t.Fatal("invalid timestamp should be due")
	}
	if isUpdateCheckDue(now.Add(-10*time.Minute).Format(time.RFC3339), now) {
		t.Fatal("10m ago should not be due for 30m interval")
	}
	if !isUpdateCheckDue(now.Add(-31*time.Minute).Format(time.RFC3339), now) {
		t.Fatal("31m ago should be due for 30m interval")
	}
}
