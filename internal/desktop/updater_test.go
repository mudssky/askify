package desktop

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestCompareSemVerAndReleaseNewer(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"0.7.0", "0.6.9", 1, true},
		{"v0.7.0", "0.7.0", 0, true},
		{"0.7.0", "0.7.0-dev-abc123", 1, true},
		{"0.7.0-rc.1", "0.7.0", -1, true},
		{"0.7.0", "0.8.0-dev", -1, true},
		{"1.0.0", "0.99.99", 1, true},
		{"dev", "0.7.0", 0, false},
	}
	for _, tc := range cases {
		got, ok := compareSemVer(tc.a, tc.b)
		if ok != tc.ok || got != tc.want {
			t.Errorf("compareSemVer(%q, %q) = (%d, %v), want (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}

	ghRel := DesktopReleaseInfo{
		Available: true,
		Source:    "github",
		Version:   "0.7.0",
		SHA256:    strings.Repeat("a", 64),
	}
	if !isReleaseNewer(ghRel, "0.6.1", strings.Repeat("b", 64)) {
		t.Fatal("0.7.0 should be newer than 0.6.1")
	}
	if isReleaseNewer(ghRel, "0.7.0", strings.Repeat("b", 64)) {
		t.Fatal("0.7.0 macOS archive with different SHA should NOT re-trigger update when version is already 0.7.0")
	}
	if isReleaseNewer(ghRel, "0.8.0-dev", strings.Repeat("b", 64)) {
		t.Fatal("0.7.0 should NOT downgrade 0.8.0-dev")
	}
}

func buildTestMacOSAppTarGz(t *testing.T, machOBin []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	hdr := &tar.Header{
		Name:     "Askify.app/Contents/MacOS/Askify",
		Mode:     0o755,
		Size:     int64(len(machOBin)),
		Typeflag: tar.TypeReg,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatalf("tar WriteHeader: %v", err)
	}
	if _, err := tw.Write(machOBin); err != nil {
		t.Fatalf("tar Write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

func TestDesktopGitHubFallbackAndMacOSTarGzSelfUpdate(t *testing.T) {
	t.Parallel()
	// 1. 构造模拟远端控制面（未配置 ReleasesDir，返回 available=false）
	remoteStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = remoteStore.Close() })

	srv := server.New(server.Options{
		Store:   remoteStore,
		Token:   "secret-selfhosted-token",
		Version: "0.7.0",
	})
	remoteTS := httptest.NewServer(srv)
	t.Cleanup(remoteTS.Close)

	// 2. 构造模拟 GitHub Releases API + SHA256SUMS.txt + macOS .app.tar.gz 资产
	newMachO := append([]byte{0xcf, 0xfa, 0xed, 0xfe}, bytes.Repeat([]byte("MACOS-NEW-BIN!"), 128)...)
	archiveBytes := buildTestMacOSAppTarGz(t, newMachO)
	archiveSum := sha256.Sum256(archiveBytes)
	archiveSHA := hex.EncodeToString(archiveSum[:])

	var leakedAuth atomic.Bool
	var ghHits atomic.Int32
	var ghTS *httptest.Server
	ghTS = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
			leakedAuth.Store(true)
		}
		switch r.URL.Path {
		case "/repos/mudssky/askify/releases/latest":
			ghHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v0.7.0",
				"published_at": "2026-12-23T08:00:00Z",
				"body":         "## v0.7.0\n- Dual DB migration & GitHub auto-updater",
				"assets": []map[string]any{
					{
						"name":                 "askify-desktop-darwin-arm64.app.tar.gz",
						"size":                 len(archiveBytes),
						"browser_download_url": ghTS.URL + "/download/askify-desktop-darwin-arm64.app.tar.gz",
					},
					{
						"name":                 "SHA256SUMS.txt",
						"size":                 120,
						"browser_download_url": ghTS.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/download/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  askify-desktop-darwin-arm64.app.tar.gz\n", archiveSHA)
		case "/download/askify-desktop-darwin-arm64.app.tar.gz":
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ghTS.Close)

	// 3. 构造模拟本地 Askify.app/Contents/MacOS/Askify 与 Info.plist
	appDir := filepath.Join(t.TempDir(), "Askify.app")
	macosDir := filepath.Join(appDir, "Contents", "MacOS")
	if err := os.MkdirAll(macosDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(macosDir, "Askify")
	oldMachO := append([]byte{0xcf, 0xfa, 0xed, 0xfe}, bytes.Repeat([]byte("MACOS-OLD-BIN!"), 128)...)
	if err := os.WriteFile(fakeExe, oldMachO, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := core.DefaultConfig()
	cfg.Server = remoteTS.URL
	cfg.Token = "secret-selfhosted-token"
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.CacheDir = filepath.Join(t.TempDir(), "cache")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	var restartCalled atomic.Bool
	spawnCh := make(chan []string, 2)
	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		Version:    "0.6.1",
		OnRequestRestart: func() {
			restartCalled.Store(true)
		},
	})
	ctrl.mu.Lock()
	ctrl.selfExePath = fakeExe
	ctrl.selfOS = "darwin"
	ctrl.selfArch = "arm64"
	ctrl.minReleaseBytes = 128
	ctrl.selfSHA256 = ""
	ctrl.githubReleaseAPIURL = ghTS.URL + "/repos/mudssky/askify/releases/latest"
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

	// 4. 默认 auto 模式：远端服务端无包 -> 自动回落 GitHub Releases
	st, err := ctrl.CheckForUpdate(context.Background())
	if err != nil {
		t.Fatalf("CheckForUpdate(auto): %v", err)
	}
	if st.Status != UpdateStatusAvailable || st.Source != "github" || st.LatestVersion != "0.7.0" || st.LatestSHA256 != archiveSHA {
		t.Fatalf("expected github fallback available v0.7.0, got %+v", st)
	}

	// 5. 下载 .app.tar.gz -> 校验 SHA256 -> 提取 Mach-O -> 原子替换 -> 拉起重启
	if _, err := ctrl.StartApplyUpdate(); err != nil {
		t.Fatalf("StartApplyUpdate: %v", err)
	}
	select {
	case spawned := <-spawnCh:
		if len(spawned) == 0 || spawned[0] != fakeExe || !slices.Contains(spawned, "--wait-pid") {
			t.Fatalf("unexpected spawn args: %+v", spawned)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for macOS update spawn; state=%+v", ctrl.Snapshot().Update)
	}

	if leakedAuth.Load() {
		t.Fatal("SECURITY VIOLATION: self-hosted Bearer token was leaked to GitHub Releases!")
	}
	gotBin, err := os.ReadFile(fakeExe)
	if err != nil || !bytes.Equal(gotBin, newMachO) {
		t.Fatalf("extracted macOS binary mismatch: err=%v len=%d", err, len(gotBin))
	}
	// defer 清理临时压缩包在 spawn 回调返回后异步完成，短轮询避免高并发调度竞态。
	cleanupDeadline := time.Now().Add(2 * time.Second)
	for {
		_, statErr := os.Stat(fakeExe + ".download.tmp")
		if os.IsNotExist(statErr) {
			break
		}
		if time.Now().After(cleanupDeadline) {
			t.Fatalf("expected temporary archive cleaned up, stat err=%v", statErr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 6. 模拟重启后版本号已变为 0.7.0：再次检查应返回 up_to_date（不会因为 .app.tar.gz 哈希不同而循环更新）
	ctrl.mu.Lock()
	ctrl.version = "0.7.0"
	ctrl.updateState.Status = UpdateStatusIdle
	ctrl.mu.Unlock()
	st2, err := ctrl.CheckForUpdate(context.Background())
	if err != nil || st2.Status != UpdateStatusUpToDate || st2.Source != "github" {
		t.Fatalf("expected up_to_date for v0.7.0, got err=%v st=%+v", err, st2)
	}

	// 7. 切到仅自托管服务端（server）模式：不应再访问 GitHub，返回 unavailable
	hitsBefore := ghHits.Load()
	serverOnly := core.UpdateSourceServer
	if err := ctrl.UpdatePrefs(PrefsPatch{UpdateSource: &serverOnly}); err != nil {
		t.Fatalf("UpdatePrefs(server): %v", err)
	}
	if ctrl.Snapshot().UpdateSource != core.UpdateSourceServer {
		t.Fatalf("expected snapshot update_source=server, got %q", ctrl.Snapshot().UpdateSource)
	}
	st3, err := ctrl.CheckForUpdate(context.Background())
	if err != nil || st3.Status != UpdateStatusUnavailable {
		t.Fatalf("expected unavailable in server-only mode, got err=%v st=%+v", err, st3)
	}
	if ghHits.Load() != hitsBefore {
		t.Fatal("server-only mode must not contact GitHub API")
	}
}

func buildTestWindowsZipArchive(t *testing.T, entryName string, binBytes []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(entryName)
	if err != nil {
		t.Fatalf("zip create %s: %v", entryName, err)
	}
	if _, err := w.Write(binBytes); err != nil {
		t.Fatalf("zip write %s: %v", entryName, err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestDesktopUpdaterPrefersWindowsZipAndFallsBackToExe(t *testing.T) {
	t.Parallel()

	// 1. 资产匹配：优先选 -portable.zip，其次回退历史 .zip，仅有 .exe 时回退 .exe
	allAssets := []githubReleaseAsset{
		{Name: "askify-desktop-windows-amd64.exe", BrowserDownloadURL: "https://example.invalid/raw.exe"},
		{Name: "askify-desktop-windows-amd64.zip", BrowserDownloadURL: "https://example.invalid/packed.zip"},
		{Name: "askify-desktop-windows-amd64-portable.zip", BrowserDownloadURL: "https://example.invalid/portable.zip"},
		{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://example.invalid/SHA256SUMS.txt"},
	}
	pickedPortable, sumsPortable := matchGitHubDesktopAsset(allAssets, "windows", "amd64")
	if pickedPortable == nil || pickedPortable.Name != "askify-desktop-windows-amd64-portable.zip" || sumsPortable == nil {
		t.Fatalf("expected -portable.zip preferred, got picked=%+v sums=%+v", pickedPortable, sumsPortable)
	}
	bothAssets := []githubReleaseAsset{allAssets[0], allAssets[1], allAssets[3]}
	picked, sums := matchGitHubDesktopAsset(bothAssets, "windows", "amd64")
	if picked == nil || picked.Name != "askify-desktop-windows-amd64.zip" || sums == nil {
		t.Fatalf("expected .zip preferred over .exe, got picked=%+v sums=%+v", picked, sums)
	}
	exeOnly, _ := matchGitHubDesktopAsset(bothAssets[:1], "windows", "amd64")
	if exeOnly == nil || exeOnly.Name != "askify-desktop-windows-amd64.exe" {
		t.Fatalf("expected fallback to .exe when .zip absent, got %+v", exeOnly)
	}

	// 2. 端到端测试：下载 .zip -> 校验 SHA-256 -> 流式提取 PE 可执行文件 -> 原位替换 -> 清理临时包 -> 重启后不再循环提示
	newPE := append([]byte{'M', 'Z', 0x90, 0x00}, bytes.Repeat([]byte("ASKIFY-WIN-V0716!"), 128)...)
	zipBytes := buildTestWindowsZipArchive(t, "askify-desktop-windows-amd64.exe", newPE)
	zipSum := sha256.Sum256(zipBytes)
	zipSHA := hex.EncodeToString(zipSum[:])

	var ghTS *httptest.Server
	ghTS = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mudssky/askify/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v0.7.16",
				"published_at": "2026-12-27T08:00:00Z",
				"body":         "## v0.7.16\n- Windows zip fast updater",
				"assets": []map[string]any{
					{
						"name":                 "askify-desktop-windows-amd64.exe",
						"size":                 len(newPE),
						"browser_download_url": ghTS.URL + "/download/askify-desktop-windows-amd64.exe",
					},
					{
						"name":                 "askify-desktop-windows-amd64.zip",
						"size":                 len(zipBytes),
						"browser_download_url": ghTS.URL + "/download/askify-desktop-windows-amd64.zip",
					},
					{
						"name":                 "SHA256SUMS.txt",
						"size":                 128,
						"browser_download_url": ghTS.URL + "/download/SHA256SUMS.txt",
					},
				},
			})
		case "/download/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  askify-desktop-windows-amd64.zip\n", zipSHA)
		case "/download/askify-desktop-windows-amd64.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ghTS.Close)

	fakeExe := filepath.Join(t.TempDir(), "askify-desktop-windows-amd64.exe")
	oldPE := append([]byte{'M', 'Z', 0x90, 0x00}, bytes.Repeat([]byte("ASKIFY-WIN-OLD!!"), 128)...)
	if err := os.WriteFile(fakeExe, oldPE, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := core.DefaultConfig()
	cfg.Desktop.Mode = core.DesktopModeLocal
	cfg.Desktop.UpdateSource = core.UpdateSourceGitHub
	cfg.Desktop.CacheDir = filepath.Join(t.TempDir(), "cache")
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	spawnCh := make(chan []string, 2)
	ctrl := NewController(Options{
		ConfigPath:       cfgPath,
		DataDir:          t.TempDir(),
		Version:          "0.7.15",
		OnRequestRestart: func() {},
	})
	ctrl.mu.Lock()
	ctrl.selfExePath = fakeExe
	ctrl.selfOS = "windows"
	ctrl.selfArch = "amd64"
	ctrl.minReleaseBytes = 64
	ctrl.selfSHA256 = ""
	ctrl.githubReleaseAPIURL = ghTS.URL + "/repos/mudssky/askify/releases/latest"
	ctrl.spawnRestart = func(exe string, args []string) error {
		spawnCh <- append([]string{exe}, args...)
		return nil
	}
	ctrl.initSelfBinaryInfo()
	ctrl.mu.Unlock()

	st, err := ctrl.CheckForUpdate(context.Background())
	if err != nil || st.Status != UpdateStatusAvailable || st.Filename != "askify-desktop-windows-amd64.zip" {
		t.Fatalf("expected available .zip update, got err=%v st=%+v", err, st)
	}

	if _, err := ctrl.StartApplyUpdate(); err != nil {
		t.Fatalf("StartApplyUpdate: %v", err)
	}
	select {
	case spawned := <-spawnCh:
		if len(spawned) == 0 || spawned[0] != fakeExe || !slices.Contains(spawned, "--wait-pid") {
			t.Fatalf("unexpected spawn args: %+v", spawned)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for windows zip update spawn; state=%+v", ctrl.Snapshot().Update)
	}

	gotBin, err := os.ReadFile(fakeExe)
	if err != nil || !bytes.Equal(gotBin, newPE) {
		t.Fatalf("extracted Windows PE binary mismatch: err=%v len=%d", err, len(gotBin))
	}
	if _, err := os.Stat(fakeExe + ".download.tmp"); !os.IsNotExist(err) {
		t.Fatalf("expected temporary zip archive cleaned up, stat err=%v", err)
	}

	// 升级到 0.7.16 后再次检查必须返回 up_to_date，绝不因 .zip 与 .exe 哈希不同而循环更新
	ctrl.mu.Lock()
	ctrl.version = "0.7.16"
	ctrl.updateState.Status = UpdateStatusIdle
	ctrl.mu.Unlock()
	st2, err := ctrl.CheckForUpdate(context.Background())
	if err != nil || st2.Status != UpdateStatusUpToDate {
		t.Fatalf("expected up_to_date after updating to 0.7.16, got err=%v st=%+v", err, st2)
	}

	// 3. 非法 zip（不含 .exe）必须安全拒绝
	badZip := buildTestWindowsZipArchive(t, "readme.txt", []byte("not an exe"))
	badPath := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(badPath, badZip, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractWindowsZipBinary(badPath, filepath.Join(t.TempDir(), "out.exe"), fakeExe, "windows", 64); err == nil {
		t.Fatal("expected zip without .exe to be rejected")
	}
}
