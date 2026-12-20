package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/server"
)

func TestEvaluatePopupDecisionMatrix(t *testing.T) {
	routingFollowOther := &core.DesktopPopupRoutingSnapshot{
		Mode:              core.PopupRoutingFollowActive,
		EffectiveDeviceID: "dev-other",
	}
	routingFollowSelf := &core.DesktopPopupRoutingSnapshot{
		Mode:              core.PopupRoutingFollowActive,
		EffectiveDeviceID: "dev-self",
	}
	routingSingleOther := &core.DesktopPopupRoutingSnapshot{
		Mode:           core.PopupRoutingSingleDevice,
		ActiveDeviceID: "dev-other",
	}
	routingMute := &core.DesktopPopupRoutingSnapshot{
		Mode: core.PopupRoutingMuteAll,
	}

	cases := []struct {
		name   string
		in     PopupDecisionInput
		allow  bool
		reason string
	}{
		{
			name:   "force test popup always allowed",
			in:     PopupDecisionInput{Force: true, DNDActive: true, ScreenLocked: true, Routing: routingMute},
			allow:  true,
			reason: "force",
		},
		{
			name:   "local DND blocks popup even when owner",
			in:     PopupDecisionInput{Mode: core.DesktopModeRemote, SelfDeviceID: "dev-self", DNDActive: true, Routing: routingFollowSelf},
			allow:  false,
			reason: "dnd",
		},
		{
			name:   "screen locked blocks popup",
			in:     PopupDecisionInput{Mode: core.DesktopModeRemote, SelfDeviceID: "dev-self", ScreenLocked: true, Routing: routingFollowSelf},
			allow:  false,
			reason: "locked",
		},
		{
			name:   "follow_active blocks non-active device",
			in:     PopupDecisionInput{Mode: core.DesktopModeRemote, SelfDeviceID: "dev-self", Routing: routingFollowOther},
			allow:  false,
			reason: "other_device",
		},
		{
			name:   "follow_active allows active device",
			in:     PopupDecisionInput{Mode: core.DesktopModeRemote, SelfDeviceID: "dev-self", Routing: routingFollowSelf},
			allow:  true,
			reason: "allowed",
		},
		{
			name:   "single_device blocks non-owner",
			in:     PopupDecisionInput{Mode: core.DesktopModeRemote, SelfDeviceID: "dev-self", Routing: routingSingleOther},
			allow:  false,
			reason: "other_device",
		},
		{
			name:   "mute_all blocks everyone",
			in:     PopupDecisionInput{Mode: core.DesktopModeRemote, SelfDeviceID: "dev-self", Routing: routingMute},
			allow:  false,
			reason: "mute_all",
		},
		{
			name:   "local standalone mode allows when unlocked and not DND",
			in:     PopupDecisionInput{Mode: core.DesktopModeLocal, SelfDeviceID: "dev-self", Routing: routingMute},
			allow:  true,
			reason: "local",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := EvaluatePopupDecision(tc.in)
			if got.Allow != tc.allow || got.Reason != tc.reason {
				t.Fatalf("got %+v, want allow=%v reason=%q", got, tc.allow, tc.reason)
			}
		})
	}
}

func TestControllerDNDLockAndMultiDeviceClaimEndToEnd(t *testing.T) {
	srvDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: srvDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()
	remoteSrv := httptest.NewServer(server.New(server.Options{Store: store}))
	defer remoteSrv.Close()

	// 另一台远端桌面端先注册并设为 single_device 锁定者
	hbBody := `{"device_id":"dev-other","name":"other-desktop","os":"windows"}`
	resp, err := http.Post(remoteSrv.URL+"/api/desktop/devices/heartbeat", "application/json", bytes.NewBufferString(hbBody))
	if err != nil {
		t.Fatalf("seed other device heartbeat: %v", err)
	}
	_ = resp.Body.Close()
	putReq, _ := http.NewRequest(http.MethodPut, remoteSrv.URL+"/api/desktop/popup-routing", bytes.NewBufferString(
		`{"mode":"single_device","active_device_id":"dev-other"}`,
	))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("seed single_device routing: %v", err)
	}
	_ = putResp.Body.Close()

	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.json")
	cfg := core.DefaultConfig()
	cfg.Server = remoteSrv.URL
	cfg.Desktop.Mode = core.DesktopModeRemote
	cfg.Desktop.GatewayPort = 0
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	var popupCount atomic.Int32
	var locked atomic.Bool

	ctrl := NewController(Options{
		ConfigPath: cfgPath,
		DataDir:    cfgDir,
		OnPopup: func(ev PopupEvent) {
			popupCount.Add(1)
		},
	})
	ctrl.SetScreenLockChecker(func() bool { return locked.Load() })

	ctx := context.Background()
	if err := ctrl.Start(ctx); err != nil {
		t.Fatalf("ctrl.Start: %v", err)
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = ctrl.Shutdown(shutCtx)
	}()

	// 1. 主动心跳同步远端路由（此时锁定在 dev-other）
	if _, err := ctrl.SendHeartbeat(ctx); err != nil {
		t.Fatalf("SendHeartbeat: %v", err)
	}
	snap := ctrl.Snapshot()
	if snap.DeviceID == "" || snap.IsPopupOwner {
		t.Fatalf("expected generated DeviceID and IsPopupOwner=false while locked to dev-other, got %+v", snap)
	}

	// 新建条目不应在本机弹窗
	ctrl.handleWatcherItemCreated(&core.Item{ID: "it-1", Title: "不应弹出"})
	if popupCount.Load() != 0 {
		t.Fatalf("expected 0 popups while another device owns popup")
	}

	// 2. 通过本地回环网关一键「本机接管弹窗」
	gwURL := ctrl.GatewayURL()
	claimReq, _ := http.NewRequest(http.MethodPost, gwURL+"/_desktop/api/popup-routing", bytes.NewBufferString(`{"claim_self":true}`))
	claimReq.Header.Set("Origin", gwURL)
	claimReq.Header.Set("Content-Type", "application/json")
	claimResp, err := http.DefaultClient.Do(claimReq)
	if err != nil || claimResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /_desktop/api/popup-routing claim_self failed: err=%v resp=%v", err, claimResp)
	}
	var claimedSnap Snapshot
	_ = json.NewDecoder(claimResp.Body).Decode(&claimedSnap)
	_ = claimResp.Body.Close()
	if !claimedSnap.IsPopupOwner {
		t.Fatalf("expected IsPopupOwner=true after claim_self, got %+v", claimedSnap)
	}

	ctrl.handleWatcherItemCreated(&core.Item{ID: "it-2", Title: "应当弹出"})
	if popupCount.Load() != 1 {
		t.Fatalf("expected 1 popup after claiming ownership, got %d", popupCount.Load())
	}

	// 3. 开启本机勿扰模式（60 分钟）：不再弹出，且持久化到 config.json
	dndReq, _ := http.NewRequest(http.MethodPost, gwURL+"/_desktop/api/dnd", bytes.NewBufferString(`{"enabled":true,"duration_minutes":60}`))
	dndReq.Header.Set("Origin", gwURL)
	dndReq.Header.Set("Content-Type", "application/json")
	dndResp, err := http.DefaultClient.Do(dndReq)
	if err != nil || dndResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /_desktop/api/dnd failed: err=%v resp=%v", err, dndResp)
	}
	_ = dndResp.Body.Close()

	ctrl.handleWatcherItemCreated(&core.Item{ID: "it-3", Title: "勿扰期间不弹"})
	if popupCount.Load() != 1 {
		t.Fatalf("expected popup suppressed during DND, got %d", popupCount.Load())
	}

	// 关闭勿扰并模拟系统锁屏：同样静默不弹
	if err := ctrl.SetDND(false, 0); err != nil {
		t.Fatalf("SetDND(false): %v", err)
	}
	locked.Store(true)
	ctrl.handleWatcherItemCreated(&core.Item{ID: "it-4", Title: "锁屏期间不弹"})
	if popupCount.Load() != 1 {
		t.Fatalf("expected popup suppressed while screen locked, got %d", popupCount.Load())
	}
}
