package desktop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestIdleReleaseSchedulerScheduleCancelAndStop(t *testing.T) {
	t.Parallel()
	sched := NewIdleReleaseScheduler()
	var fired atomic.Int32

	// 1. 排程后及时取消，不得误触发
	sched.Schedule(40*time.Millisecond, func() {
		fired.Add(1)
	})
	if !sched.HasPending() {
		t.Fatalf("expected pending timer after Schedule")
	}
	sched.Cancel()
	if sched.HasPending() {
		t.Fatalf("expected no pending timer after Cancel")
	}
	time.Sleep(70 * time.Millisecond)
	if fired.Load() != 0 {
		t.Fatalf("cancelled timer must not fire, got %d", fired.Load())
	}

	// 2. 连续重排只触发最后一次世代
	var lastGen atomic.Int32
	sched.Schedule(35*time.Millisecond, func() {
		lastGen.Store(1)
		fired.Add(1)
	})
	sched.Schedule(35*time.Millisecond, func() {
		lastGen.Store(2)
		fired.Add(1)
	})
	time.Sleep(85 * time.Millisecond)
	if fired.Load() != 1 || lastGen.Load() != 2 {
		t.Fatalf("expected only latest scheduled callback (gen=2) to fire once, got fired=%d gen=%d", fired.Load(), lastGen.Load())
	}

	// 3. Stop 后不再接受新排程
	sched.Stop()
	sched.Schedule(10*time.Millisecond, func() {
		fired.Add(1)
	})
	time.Sleep(40 * time.Millisecond)
	if fired.Load() != 1 {
		t.Fatalf("stopped scheduler must ignore further schedules, got fired=%d", fired.Load())
	}
}

func TestDesktopAntiFlashSoftNavAndMemoryPolicyEndpoints(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cacheDir := filepath.Join(t.TempDir(), "cache")
	t.Setenv("ASKIFY_CACHE_DIR", cacheDir)
	t.Setenv("ASKIFY_DESKTOP_MODE", "remote")

	var mainReadyCalls atomic.Int32
	var policyChangedCalls atomic.Int32
	var releasedTarget atomic.Value

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    t.TempDir(),
		Version:    "test-v2.2",
		OnMainReady: func() {
			mainReadyCalls.Add(1)
		},
		OnMemoryPolicyChanged: func() {
			policyChangedCalls.Add(1)
		},
		OnReleaseMemory: func(target string) {
			releasedTarget.Store(target)
		},
	})
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = ctrl.Shutdown(context.Background())
	})

	// 默认策略核验：默认 keep（不释放）、弹窗默认不回收、默认皮肤 sheet
	snap := ctrl.Snapshot()
	if snap.Theme != core.DesktopThemeSheet {
		t.Fatalf("expected default theme=sheet, got %q", snap.Theme)
	}
	if snap.BackgroundMemoryMode != core.BackgroundMemoryKeep {
		t.Fatalf("expected default background_memory_mode=keep, got %q", snap.BackgroundMemoryMode)
	}
	if snap.IdleReleaseMinutes != core.DefaultDesktopIdleReleaseMins {
		t.Fatalf("expected default idle_release_minutes=%d, got %d", core.DefaultDesktopIdleReleaseMins, snap.IdleReleaseMinutes)
	}
	if snap.PopupIdleRelease {
		t.Fatalf("expected default popup_idle_release=false")
	}
	if got := ctrl.PopupReleaseDelay(); got != 0 {
		t.Fatalf("expected default popup release delay=0, got %v", got)
	}

	gw := ctrl.GatewayURL()
	client := &http.Client{Timeout: 5 * time.Second}

	// 1. POST /_desktop/api/main/ready 触发 OnMainReady
	req, _ := http.NewRequest(http.MethodPost, gw+"/_desktop/api/main/ready", bytes.NewBufferString("{}"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST main/ready: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || mainReadyCalls.Load() != 1 {
		t.Fatalf("expected main/ready 200 and 1 callback, got status=%d calls=%d", resp.StatusCode, mainReadyCalls.Load())
	}

	// 2. POST /_desktop/api/prefs 热更新主题与后台内存策略并持久化
	prefsBody := `{"theme":"darkroom","background_memory_mode":"idle","idle_release_minutes":15,"popup_idle_release":true}`
	req, _ = http.NewRequest(http.MethodPost, gw+"/_desktop/api/prefs", bytes.NewBufferString(prefsBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("POST prefs: %v", err)
	}
	var updated Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		_ = resp.Body.Close()
		t.Fatalf("decode prefs snapshot: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on prefs update, got %d", resp.StatusCode)
	}
	if updated.Theme != core.DesktopThemeDarkroom ||
		updated.BackgroundMemoryMode != core.BackgroundMemoryIdle ||
		updated.IdleReleaseMinutes != 15 ||
		!updated.PopupIdleRelease {
		t.Fatalf("unexpected updated snapshot: %+v", updated)
	}
	if policyChangedCalls.Load() != 1 {
		t.Fatalf("expected OnMemoryPolicyChanged called once, got %d", policyChangedCalls.Load())
	}
	// 验证配置已落盘
	persistedCfg, err := core.LoadLayeredConfig(cfgPath, "", func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadLayeredConfig: %v", err)
	}
	if persistedCfg.Desktop.EffectiveTheme() != core.DesktopThemeDarkroom ||
		persistedCfg.Desktop.EffectiveBackgroundMemoryMode() != core.BackgroundMemoryIdle ||
		persistedCfg.Desktop.EffectiveIdleReleaseMinutes() != 15 ||
		!persistedCfg.Desktop.EffectivePopupIdleRelease() {
		t.Fatalf("persisted desktop config mismatch: %+v", persistedCfg.Desktop)
	}

	// 非法策略值必须返回 400
	badReq, _ := http.NewRequest(http.MethodPost, gw+"/_desktop/api/prefs", bytes.NewBufferString(`{"background_memory_mode":"invalid"}`))
	badReq.Header.Set("Content-Type", "application/json")
	badResp, err := client.Do(badReq)
	if err != nil {
		t.Fatalf("POST invalid prefs: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid background_memory_mode, got %d", badResp.StatusCode)
	}

	// 3. GET /_desktop/api/events SSE 软导航事件接收验证
	sseCtx, sseCancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, gw+"/_desktop/api/events", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("GET /_desktop/api/events: %v", err)
	}
	defer sseResp.Body.Close()
	reader := bufio.NewReader(sseResp.Body)
	// 等待握手帧 event: ready
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			t.Fatalf("read SSE ready frame failed: %v", readErr)
		}
		if strings.TrimSpace(line) == "" {
			break
		}
	}
	if !ctrl.HasActiveDesktopClients() {
		t.Fatalf("expected active desktop SSE client after handshake")
	}
	delivered := ctrl.PublishDesktopEvent(DesktopClientEvent{
		Type:   "desktop.focus_item",
		ItemID: "ask-soft-42",
	})
	if delivered != 1 {
		t.Fatalf("expected 1 delivered SSE client, got %d", delivered)
	}

	var gotData string
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			t.Fatalf("read SSE desktop event failed: %v", readErr)
		}
		if strings.HasPrefix(line, "data: ") {
			gotData = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
			break
		}
	}
	var gotEv DesktopClientEvent
	if err := json.Unmarshal([]byte(gotData), &gotEv); err != nil {
		t.Fatalf("unmarshal SSE desktop event: %v (raw=%q)", err, gotData)
	}
	if gotEv.Type != "desktop.focus_item" || gotEv.ItemID != "ask-soft-42" {
		t.Fatalf("unexpected desktop soft nav event: %+v", gotEv)
	}

	// 4. POST /_desktop/api/memory/release 触发宿主释放回调并更新状态
	ctrl.SetMainWindowState(WindowStateHidden)
	ctrl.SetPopupWindowState(WindowStateReleased)
	relReq, _ := http.NewRequest(http.MethodPost, gw+"/_desktop/api/memory/release", bytes.NewBufferString(`{"target":"popup"}`))
	relReq.Header.Set("Content-Type", "application/json")
	relResp, err := client.Do(relReq)
	if err != nil {
		t.Fatalf("POST memory/release: %v", err)
	}
	var relSnap Snapshot
	if err := json.NewDecoder(relResp.Body).Decode(&relSnap); err != nil {
		_ = relResp.Body.Close()
		t.Fatalf("decode memory release snapshot: %v", err)
	}
	_ = relResp.Body.Close()
	if relResp.StatusCode != http.StatusOK || releasedTarget.Load() != "popup" {
		t.Fatalf("expected memory release target=popup, got status=%d target=%v", relResp.StatusCode, releasedTarget.Load())
	}
	if relSnap.MainWindowState != WindowStateHidden || relSnap.PopupWindowState != WindowStateReleased {
		t.Fatalf("unexpected window lifecycle states: main=%q popup=%q", relSnap.MainWindowState, relSnap.PopupWindowState)
	}

	// 5. 验证 idle / aggressive / keep 模式下弹窗回收时长自适应
	if got := ctrl.PopupReleaseDelay(); got != time.Duration(core.DefaultPopupIdleReleaseMinutes)*time.Minute {
		t.Fatalf("expected idle popup release delay=%v, got %v", time.Duration(core.DefaultPopupIdleReleaseMinutes)*time.Minute, got)
	}

	aggressiveReq, _ := http.NewRequest(http.MethodPost, gw+"/_desktop/api/prefs", bytes.NewBufferString(`{"background_memory_mode":"aggressive","popup_idle_release":true}`))
	aggressiveReq.Header.Set("Content-Type", "application/json")
	aggressiveResp, err := client.Do(aggressiveReq)
	if err != nil {
		t.Fatalf("POST aggressive prefs: %v", err)
	}
	_ = aggressiveResp.Body.Close()
	if aggressiveResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on aggressive prefs update, got %d", aggressiveResp.StatusCode)
	}
	if got := ctrl.PopupReleaseDelay(); got != time.Duration(core.DefaultPopupAggressiveReleaseSeconds)*time.Second {
		t.Fatalf("expected aggressive popup release delay=%v, got %v", time.Duration(core.DefaultPopupAggressiveReleaseSeconds)*time.Second, got)
	}

	keepReq, _ := http.NewRequest(http.MethodPost, gw+"/_desktop/api/prefs", bytes.NewBufferString(`{"background_memory_mode":"keep","popup_idle_release":false}`))
	keepReq.Header.Set("Content-Type", "application/json")
	keepResp, err := client.Do(keepReq)
	if err != nil {
		t.Fatalf("POST keep prefs: %v", err)
	}
	_ = keepResp.Body.Close()
	if keepResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on keep prefs update, got %d", keepResp.StatusCode)
	}
	if got := ctrl.PopupReleaseDelay(); got != 0 {
		t.Fatalf("expected keep mode with popup_idle_release=false to disable popup release, got %v", got)
	}
}

func TestDesktopConfigPopupIdleReleaseFollowsModeWhenUnset(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		cfg  core.DesktopConfig
		want bool
	}{
		{
			name: "zero value defaults to keep and keeps popup resident",
			cfg:  core.DesktopConfig{},
			want: false,
		},
		{
			name: "idle without explicit popup flag releases popup",
			cfg:  core.DesktopConfig{BackgroundMemoryMode: core.BackgroundMemoryIdle},
			want: true,
		},
		{
			name: "aggressive without explicit popup flag releases popup",
			cfg:  core.DesktopConfig{BackgroundMemoryMode: core.BackgroundMemoryAggressive},
			want: true,
		},
		{
			name: "browser_only without explicit popup flag releases popup",
			cfg:  core.DesktopConfig{BackgroundMemoryMode: core.BackgroundMemoryBrowserOnly},
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.cfg.EffectivePopupIdleRelease(); got != tc.want {
				t.Fatalf("EffectivePopupIdleRelease() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRequestMainWindowActionResizeDirections(t *testing.T) {
	t.Parallel()

	var received []string
	ctrl := NewController(Options{
		OnMainWindowAction: func(action string) error {
			received = append(received, action)
			return nil
		},
	})

	validActions := []string{
		"resize:n-resize",
		"resize:ne-resize",
		"resize:e-resize",
		"resize:se-resize",
		"resize:s-resize",
		"resize:sw-resize",
		"resize:w-resize",
		"resize:nw-resize",
	}
	for _, act := range validActions {
		if err := ctrl.RequestMainWindowAction(act); err != nil {
			t.Fatalf("RequestMainWindowAction(%q) unexpected error: %v", act, err)
		}
	}
	if len(received) != len(validActions) {
		t.Fatalf("expected %d resize actions forwarded, got %d", len(validActions), len(received))
	}

	if err := ctrl.RequestMainWindowAction("resize:diagonal"); err == nil {
		t.Fatalf("expected invalid resize direction to return error")
	}
}
