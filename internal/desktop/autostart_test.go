package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeAutoStartBackend struct {
	mu          sync.Mutex
	supported   bool
	enabled     bool
	command     string
	windowsLike bool
	setErr      error
	setCalls    int
}

func (f *fakeAutoStartBackend) Supported() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.supported
}

func (f *fakeAutoStartBackend) Status(exePath string) AutoStartStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.supported {
		return AutoStartStatus{Supported: false}
	}
	if !f.enabled {
		return AutoStartStatus{Supported: true, Enabled: false}
	}
	regExe := f.command
	if f.windowsLike {
		regExe = parseWindowsAutoStartExecutable(f.command)
	}
	stale := strings.TrimSpace(exePath) != "" && !sameExecutablePath(regExe, exePath, f.windowsLike)
	return AutoStartStatus{
		Supported: true,
		Enabled:   true,
		Command:   f.command,
		PathStale: stale,
	}
}

func (f *fakeAutoStartBackend) SetEnabled(exePath string, enabled bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls++
	if f.setErr != nil {
		return f.setErr
	}
	f.enabled = enabled
	if enabled {
		if f.windowsLike {
			f.command = formatWindowsAutoStartCommand(exePath)
		} else {
			f.command = exePath
		}
	} else {
		f.command = ""
	}
	return nil
}

func TestWindowsAutoStartCommandRoundTrip(t *testing.T) {
	t.Parallel()
	exe := `C:\Program Files\Askify\askify-desktop-windows-amd64.exe`
	cmd := formatWindowsAutoStartCommand(exe)
	if cmd != `"C:\Program Files\Askify\askify-desktop-windows-amd64.exe" --minimized` {
		t.Fatalf("unexpected formatted command: %q", cmd)
	}
	got := parseWindowsAutoStartExecutable(cmd)
	if got != exe {
		t.Fatalf("expected parsed exe %q, got %q", exe, got)
	}
	if !sameExecutablePath(got, `c:/program files/askify/askify-desktop-windows-amd64.exe`, true) {
		t.Fatalf("expected Windows paths to match case-insensitively across slash styles")
	}
	if unquoted := parseWindowsAutoStartExecutable(`D:\Tools\askify.exe --minimized`); unquoted != `D:\Tools\askify.exe` {
		t.Fatalf("expected unquoted exe parsed, got %q", unquoted)
	}
}

func TestMacOSLaunchAgentPlistRoundTrip(t *testing.T) {
	t.Parallel()
	exe := "/Applications/Askify & Tools/Askify.app/Contents/MacOS/askify"
	plist := renderMacOSLaunchAgentPlist(exe)
	if !strings.Contains(plist, "<string>io.askify.desktop</string>") {
		t.Fatalf("expected label in plist, got:\n%s", plist)
	}
	if !strings.Contains(plist, "<string>--minimized</string>") {
		t.Fatalf("expected --minimized arg in plist, got:\n%s", plist)
	}
	if !strings.Contains(plist, "<key>RunAtLoad</key>") || !strings.Contains(plist, "<true/>") {
		t.Fatalf("expected RunAtLoad=true in plist, got:\n%s", plist)
	}
	if !strings.Contains(plist, "Askify &amp; Tools") {
		t.Fatalf("expected XML-escaped ampersand in plist, got:\n%s", plist)
	}
	got := parseMacOSLaunchAgentProgram(plist)
	if got != exe {
		t.Fatalf("expected parsed program %q, got %q", exe, got)
	}
	if sameExecutablePath(got, "/Users/test/Applications/Askify.app/Contents/MacOS/askify", false) {
		t.Fatal("expected different macOS paths not to match")
	}
}

func TestControllerAutoStartSyncHealsStalePath(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	ctrl := NewController(Options{
		ConfigPath: filepath.Join(tmp, "config.json"),
		DataDir:    filepath.Join(tmp, "data"),
		Version:    "0.5.0-test",
	})

	backend := &fakeAutoStartBackend{
		supported:   true,
		enabled:     true,
		windowsLike: true,
		command:     `"C:\OldDir\askify-desktop.exe" --minimized`,
	}
	ctrl.mu.Lock()
	ctrl.autoStartBackend = backend
	ctrl.selfExePath = `C:\NewDir\askify-desktop.exe`
	ctrl.mu.Unlock()

	ctrl.syncAutoStartPathIfEnabled()

	st := ctrl.AutoStartStatus()
	if !st.Supported || !st.Enabled {
		t.Fatalf("expected autostart enabled after sync, got %+v", st)
	}
	if st.PathStale {
		t.Fatalf("expected stale path to be healed, got %+v", st)
	}
	if st.Command != `"C:\NewDir\askify-desktop.exe" --minimized` {
		t.Fatalf("expected updated command, got %q", st.Command)
	}
	if backend.setCalls != 1 {
		t.Fatalf("expected exactly 1 rewrite call, got %d", backend.setCalls)
	}
}

func TestGatewayAutoStartEndpoint(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	stateEvents := make(chan Snapshot, 8)
	ctrl := NewController(Options{
		ConfigPath: filepath.Join(tmp, "config.json"),
		DataDir:    filepath.Join(tmp, "data"),
		Version:    "0.5.0-test",
		OnStateChange: func(snap Snapshot) {
			select {
			case stateEvents <- snap:
			default:
			}
		},
	})

	backend := &fakeAutoStartBackend{
		supported:   true,
		enabled:     false,
		windowsLike: true,
	}
	ctrl.mu.Lock()
	ctrl.autoStartBackend = backend
	ctrl.selfExePath = `C:\Users\demo\askify-desktop.exe`
	ctrl.mu.Unlock()
	ctrl.RefreshAutoStart()

	gw, err := newGatewayServer(ctrl)
	if err != nil {
		t.Fatalf("newGatewayServer: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = gw.shutdown(ctx)
	}()

	postAutoStart := func(body string, origin string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, gw.baseURL+"/_desktop/api/autostart", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp, buf.Bytes()
	}

	// 1. 跨源请求应被拒绝
	resp, _ := postAutoStart(`{"enabled":true}`, "https://evil.example")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin, got %d", resp.StatusCode)
	}

	// 2. 启用开机自启动
	resp, raw := postAutoStart(`{"enabled":true}`, gw.baseURL)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 enabling autostart, got %d: %s", resp.StatusCode, string(raw))
	}
	var snap Snapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if !snap.AutoStart.Supported || !snap.AutoStart.Enabled || snap.AutoStart.PathStale {
		t.Fatalf("unexpected enabled autostart snapshot: %+v", snap.AutoStart)
	}

	// 3. 关闭开机自启动
	resp, raw = postAutoStart(`{"enabled":false}`, gw.baseURL)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 disabling autostart, got %d: %s", resp.StatusCode, string(raw))
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if !snap.AutoStart.Supported || snap.AutoStart.Enabled {
		t.Fatalf("expected autostart disabled, got %+v", snap.AutoStart)
	}

	// 4. 底层写入错误返回 500
	backend.mu.Lock()
	backend.setErr = errors.New("registry denied")
	backend.mu.Unlock()
	resp, _ = postAutoStart(`{"enabled":true}`, gw.baseURL)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 on backend error, got %d", resp.StatusCode)
	}

	// 5. 不支持的平台返回 501
	backend.mu.Lock()
	backend.setErr = nil
	backend.supported = false
	backend.mu.Unlock()
	resp, _ = postAutoStart(`{"enabled":true}`, gw.baseURL)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("expected 501 on unsupported platform, got %d", resp.StatusCode)
	}
}
