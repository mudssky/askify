package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestDesktopDevicesFollowActiveDNDLockAndSingleDeviceRouting(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	srv := New(Options{Store: store})
	evCh, unsub := store.Bus().Subscribe(8)
	defer unsub()

	postHB := func(body string) core.DesktopPopupRoutingSnapshot {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/desktop/devices/heartbeat", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("heartbeat status=%d body=%s", rec.Code, rec.Body.String())
		}
		var snap core.DesktopPopupRoutingSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatalf("decode heartbeat snapshot: %v", err)
		}
		return snap
	}

	t1 := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	t2 := time.Now().UTC().Add(-10 * time.Second).Format(time.RFC3339)

	// 1. 两台桌面端先后心跳（默认 follow_active）：最近活跃的 dev-laptop 胜出
	postHB(`{"device_id":"dev-office","name":"office-pc","os":"windows","last_active_at":"` + t1 + `"}`)
	snap := postHB(`{"device_id":"dev-laptop","name":"home-laptop","os":"darwin","last_active_at":"` + t2 + `"}`)
	if snap.Mode != core.PopupRoutingFollowActive || snap.EffectiveDeviceID != "dev-laptop" || len(snap.Devices) != 2 {
		t.Fatalf("expected follow_active -> dev-laptop, got %+v", snap)
	}

	// 2. home-laptop 开启本机勿扰（DND）：follow_active 自动回落到未勿扰的 office-pc
	snap = postHB(`{"device_id":"dev-laptop","name":"home-laptop","os":"darwin","last_active_at":"` + t2 + `","dnd_active":true}`)
	if snap.EffectiveDeviceID != "dev-office" {
		t.Fatalf("expected follow_active fallback to dev-office when laptop is DND, got %+v", snap)
	}

	// 3. office-pc 锁屏：两台均不可弹，effective_device_id 为空
	snap = postHB(`{"device_id":"dev-office","name":"office-pc","os":"windows","last_active_at":"` + t1 + `","locked":true}`)
	if snap.EffectiveDeviceID != "" {
		t.Fatalf("expected no effective device when all online devices are DND/locked, got %+v", snap)
	}

	// 4. 手动切换为 single_device 并指定 dev-laptop，校验持久化与 SSE 广播
	putReq := httptest.NewRequest(http.MethodPut, "/api/desktop/popup-routing", bytes.NewBufferString(
		`{"mode":"single_device","active_device_id":"dev-laptop"}`,
	))
	putRec := httptest.NewRecorder()
	srv.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/desktop/popup-routing status=%d body=%s", putRec.Code, putRec.Body.String())
	}
	var routed core.DesktopPopupRoutingSnapshot
	if err := json.Unmarshal(putRec.Body.Bytes(), &routed); err != nil {
		t.Fatalf("decode routing response: %v", err)
	}
	if routed.Mode != core.PopupRoutingSingleDevice || routed.EffectiveDeviceID != "dev-laptop" || routed.EffectiveDeviceName != "home-laptop" {
		t.Fatalf("unexpected single_device routing: %+v", routed)
	}

	// 验证至少收到 desktop_routing.changed SSE 事件
	gotRoutingEv := false
	deadline := time.After(time.Second)
drain:
	for {
		select {
		case ev := <-evCh:
			if ev.Type == core.EventDesktopRoutingChanged && ev.DesktopRouting != nil {
				gotRoutingEv = true
				break drain
			}
		case <-deadline:
			break drain
		}
	}
	if !gotRoutingEv {
		t.Fatalf("expected desktop_routing.changed SSE broadcast")
	}

	// 5. PUT /api/mode 未携带 popup_routing 时不能意外清空服务端已保存的路由策略
	_, err = store.SetMode(core.ModeConfig{
		DefaultMode: core.ModeManual,
		AutoReply:   "ok",
		Queue:       core.DefaultQueueConfig(),
	})
	if err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if persisted := store.GetDesktopPopupRouting(); persisted.Mode != core.PopupRoutingSingleDevice || persisted.ActiveDeviceID != "dev-laptop" {
		t.Fatalf("SetMode without popup_routing clobbered saved routing: %+v", persisted)
	}
}
