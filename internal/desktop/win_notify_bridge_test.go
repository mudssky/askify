package desktop

import (
	"bytes"
	"context"
	"encoding/json"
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

type fakeWinNotifyProvider struct {
	mu           sync.Mutex
	status       WindowsNotifyProviderStatus
	items        []core.WindowsCapturedNotification
	removed      []uint32
	opened       bool
	reqCount     int
	activatedApp string
}

func (f *fakeWinNotifyProvider) ProbeStatus() WindowsNotifyProviderStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeWinNotifyProvider) RequestAccess(_ context.Context) (WindowsNotifyAccessStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqCount++
	f.status.AccessStatus = WinNotifyAccessAllowed
	return WinNotifyAccessAllowed, nil
}

func (f *fakeWinNotifyProvider) RegisterPackage(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status.PackageFullName = "Mudssky.Askify_0.4.0.0_x64__registered"
	return f.status.PackageFullName, nil
}

func (f *fakeWinNotifyProvider) UnregisterPackage(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status.Packaged = false
	f.status.PackageFullName = ""
	f.status.AccessStatus = WinNotifyAccessUnpackaged
	return nil
}

func (f *fakeWinNotifyProvider) ListNotifications(_ context.Context) ([]core.WindowsCapturedNotification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]core.WindowsCapturedNotification, len(f.items))
	copy(out, f.items)
	return out, nil
}

func (f *fakeWinNotifyProvider) RemoveNotification(id uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, id)
	return nil
}

func (f *fakeWinNotifyProvider) OpenSettings(_ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opened = true
	return nil
}

func (f *fakeWinNotifyProvider) ActivateApp(appID, appName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if appID != "" {
		f.activatedApp = appID
	} else {
		f.activatedApp = appName
	}
	return nil
}

func TestWindowsNotifyBridgeLifecyclePrivacyAndGatewayAPI(t *testing.T) {
	t.Parallel()
	// 启动一个远端中心服务端，验证「默认仅本机消费、显式白名单才转发、验证码绝不转发」红线
	remoteStore, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = remoteStore.Close() }()
	remoteSrv := httptest.NewServer(server.New(server.Options{
		Store: remoteStore,
		Token: "hub-secret-token",
	}))
	defer remoteSrv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.json")
	initCfg := core.DefaultConfig()
	initCfg.Server = remoteSrv.URL
	initCfg.Token = "hub-secret-token"
	initCfg.Desktop.Mode = core.DesktopModeRemote
	initCfg.Desktop.GatewayPort = 0
	if err := core.SaveConfig(cfgPath, initCfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	provider := &fakeWinNotifyProvider{
		status: WindowsNotifyProviderStatus{
			Supported:       true,
			Packaged:        true,
			PackageFullName: "Mudssky.Askify_0.4.0.0_x64__test",
			AccessStatus:    WinNotifyAccessUnspecified,
		},
		items: []core.WindowsCapturedNotification{
			{ID: 100, AppID: "com.old.app", AppName: "OldApp", Title: "历史存量通知"},
		},
	}

	popupsCh := make(chan PopupEvent, 16)
	ctrl := NewController(Options{
		ConfigPath:        cfgPath,
		DataDir:           t.TempDir(),
		WinNotifyProvider: provider,
		OnPopup: func(ev PopupEvent) {
			popupsCh <- ev
		},
	})
	if err := ctrl.Start(context.Background()); err != nil {
		t.Fatalf("Controller.Start: %v", err)
	}
	defer func() { _ = ctrl.Shutdown(context.Background()) }()

	gwURL := ctrl.GatewayURL()
	client := &http.Client{Timeout: 5 * time.Second}

	// 1. 初始状态：默认关闭、尚未授权
	resp, err := client.Get(gwURL + "/_desktop/api/windows-notify")
	if err != nil {
		t.Fatalf("GET windows-notify: %v", err)
	}
	var st WindowsNotifyBridgeStatus
	_ = json.NewDecoder(resp.Body).Decode(&st)
	_ = resp.Body.Close()
	if !st.Supported || !st.Packaged || st.Running || st.Config.Enabled {
		t.Fatalf("unexpected initial status: %+v", st)
	}

	// 2. 通过网关 API 请求权限并开启白名单模式（Slack 仅本机接管，GitHub 允许同步中心服）
	reqAccess, _ := http.NewRequest(http.MethodPost, gwURL+"/_desktop/api/windows-notify/request-access", bytes.NewBufferString(`{}`))
	reqAccess.Header.Set("Origin", gwURL)
	reqAccess.Header.Set("Content-Type", "application/json")
	accResp, err := client.Do(reqAccess)
	if err != nil {
		t.Fatalf("request-access: %v", err)
	}
	if accResp.StatusCode != http.StatusOK {
		t.Fatalf("request-access unexpected status %d", accResp.StatusCode)
	}
	_ = accResp.Body.Close()

	localOnly := false
	cfgBody, _ := json.Marshal(core.WindowsNotifyBridgeConfig{
		Enabled:            true,
		Mode:               core.WinNotifyModeWhitelist,
		AllowedApps:        []string{"Slack", "GitHub"},
		SyncToNoticeCenter: &localOnly,
		ForwardToHubApps:   []string{"GitHub"},
	})
	putReq, _ := http.NewRequest(http.MethodPut, gwURL+"/_desktop/api/windows-notify/config", bytes.NewReader(cfgBody))
	putReq.Header.Set("Origin", gwURL)
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := client.Do(putReq)
	if err != nil {
		t.Fatalf("PUT windows-notify/config: %v", err)
	}
	var updatedSt WindowsNotifyBridgeStatus
	_ = json.NewDecoder(putResp.Body).Decode(&updatedSt)
	_ = putResp.Body.Close()
	if !updatedSt.Running || !updatedSt.Config.Enabled || updatedSt.AccessStatus != WinNotifyAccessAllowed {
		t.Fatalf("expected bridge running after access+enable, got %+v", updatedSt)
	}

	// 验证存量通知(ID=100)仅被 seed 发现、不会弹窗轰炸
	time.Sleep(150 * time.Millisecond)
	select {
	case ev := <-popupsCh:
		t.Fatalf("did not expect popup for pre-existing seeded notification: %+v", ev)
	default:
	}

	// 3. 模拟捕获 3 条不同通知：
	// (a) Slack 普通通知：白名单接管 + 仅本机弹窗 + 不上传中心服
	// (b) GitHub 普通通知：白名单接管 + 本机弹窗 + 显式同步到中心服
	// (c) GitHub 2FA 验证码通知：白名单接管 + 脱敏正文 + 绝不上传中心服
	bridge := ctrl.ensureWinNotifyBridge()
	r1 := bridge.ProcessCaptured(context.Background(), core.WindowsCapturedNotification{
		ID:      101,
		AppName: "Slack",
		Title:   "设计评审",
		Body:    "三点开会",
	}, false)
	if !r1.TakenOver || r1.Forwarded || r1.Redacted {
		t.Fatalf("unexpected Slack decision: %+v", r1)
	}

	r2 := bridge.ProcessCaptured(context.Background(), core.WindowsCapturedNotification{
		ID:      102,
		AppName: "GitHub",
		Title:   "PR #42 merged",
		Body:    "All checks passed",
	}, false)
	if !r2.TakenOver || !r2.Forwarded || r2.Redacted {
		t.Fatalf("unexpected GitHub normal decision: %+v", r2)
	}

	r3 := bridge.ProcessCaptured(context.Background(), core.WindowsCapturedNotification{
		ID:      103,
		AppName: "GitHub",
		Title:   "Your verification code is 629104",
		Body:    "Enter OTP 629104 to sign in",
	}, false)
	if !r3.TakenOver || !r3.Redacted || r3.Forwarded {
		t.Fatalf("expected GitHub OTP redacted and NOT forwarded: %+v", r3)
	}
	if strings.Contains(r3.Title, "629104") || strings.Contains(r3.Body, "629104") {
		t.Fatalf("OTP digits leaked in recent record: %+v", r3)
	}

	// 应收到 3 次本机浮窗事件
	for i := range 3 {
		select {
		case <-popupsCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for local popup #%d", i+1)
		}
	}

	// 原生操作中心应移除 101/102/103（未移除存量 100）
	provider.mu.Lock()
	removedCopy := append([]uint32(nil), provider.removed...)
	provider.mu.Unlock()
	if len(removedCopy) != 3 {
		t.Fatalf("expected 3 removed original notifications, got %v", removedCopy)
	}

	// 中心服务端应只收到 1 条通知（仅 GitHub PR #42；Slack 未在转发白名单，OTP 被强制拦截）
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if remoteStore.QueryNotices(core.NoticeListFilter{}).Total >= 1 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	hubNotices := remoteStore.QueryNotices(core.NoticeListFilter{Limit: 10})
	if hubNotices.Total != 1 || hubNotices.Notices[0].Title != "PR #42 merged" {
		t.Fatalf("expected strictly 1 forwarded notice (PR #42 merged), got %+v", hubNotices.Notices)
	}

	// 4. 关闭总开关后瞬间停止监听
	offBody, _ := json.Marshal(core.WindowsNotifyBridgeConfig{Enabled: false, Mode: core.WinNotifyModeWhitelist})
	offReq, _ := http.NewRequest(http.MethodPut, gwURL+"/_desktop/api/windows-notify/config", bytes.NewReader(offBody))
	offReq.Header.Set("Origin", gwURL)
	offReq.Header.Set("Content-Type", "application/json")
	offResp, err := client.Do(offReq)
	if err != nil {
		t.Fatalf("disable windows-notify: %v", err)
	}
	var offSt WindowsNotifyBridgeStatus
	_ = json.NewDecoder(offResp.Body).Decode(&offSt)
	_ = offResp.Body.Close()
	if offSt.Running || offSt.Config.Enabled {
		t.Fatalf("expected bridge stopped immediately when disabled, got %+v", offSt)
	}

	// 5. 即便总开关关闭且本机开启勿扰，手动模拟测试仍应以 Force=true 触发本地浮窗预览且不外传中心服
	// 先排空前面第 3 步经远端回传的异步通知事件
	for len(popupsCh) > 0 {
		<-popupsCh
	}
	if err := ctrl.SetDND(true, time.Hour); err != nil {
		t.Fatalf("SetDND: %v", err)
	}
	simRec, _ := ctrl.SimulateWindowsNotification(context.Background(), core.WindowsCapturedNotification{
		ID:      201,
		AppName: "Slack",
		Title:   "安全登录验证码 998877",
		Body:    "验证码 998877",
	})
	if !simRec.TakenOver || !simRec.Redacted || simRec.Forwarded {
		t.Fatalf("expected simulated OTP preview taken over & redacted locally, got %+v", simRec)
	}
	select {
	case ev := <-popupsCh:
		if !ev.Force || ev.Body != core.RedactedSensitivePlaceholder {
			t.Fatalf("expected Force=true redacted popup for simulation, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for simulated popup under DND")
	}

	// 6. 验证默认 SyncToNoticeCenter=true 时非敏感模拟通知会写入中心通知记录、自动提取链接，且不会在发起本机触发二次弹窗
	simNormalRec, _ := ctrl.SimulateWindowsNotification(context.Background(), core.WindowsCapturedNotification{
		ID:      202,
		AppID:   "Chrome",
		AppName: "Google Chrome",
		Title:   "DSH 部署完成",
		Body:    "查看详情 https://dsh.example.com/builds/42",
	})
	if !simNormalRec.TakenOver || simNormalRec.Redacted || !simNormalRec.Forwarded {
		t.Fatalf("expected non-sensitive simulated notice taken over & forwarded by default, got %+v", simNormalRec)
	}
	select {
	case ev := <-popupsCh:
		if ev.SourceAppID != "Chrome" || ev.URL != "https://dsh.example.com/builds/42" {
			t.Fatalf("expected SourceAppID=Chrome and extracted URL, got %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for simulated normal popup")
	}
	syncDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(syncDeadline) {
		if remoteStore.QueryNotices(core.NoticeListFilter{}).Total >= 2 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if remoteStore.QueryNotices(core.NoticeListFilter{}).Total != 2 {
		t.Fatalf("expected 2 total notices after default sync, got %d", remoteStore.QueryNotices(core.NoticeListFilter{}).Total)
	}
	// 确认发起本机不会因 SSE 回传再次弹出重复浮窗
	select {
	case dupEv := <-popupsCh:
		t.Fatalf("did not expect duplicate popup on originating host after SSE echo, got %+v", dupEv)
	case <-time.After(150 * time.Millisecond):
	}

	// 7. 验证 /_desktop/api/windows-notify/activate 路由可触发来源应用激活
	actReq, _ := http.NewRequest(http.MethodPost, gwURL+"/_desktop/api/windows-notify/activate", bytes.NewBufferString(`{"app_id":"Chrome","app_name":"Google Chrome"}`))
	actReq.Header.Set("Origin", gwURL)
	actReq.Header.Set("Content-Type", "application/json")
	actResp, err := client.Do(actReq)
	if err != nil {
		t.Fatalf("activate app request: %v", err)
	}
	_ = actResp.Body.Close()
	if actResp.StatusCode != http.StatusOK {
		t.Fatalf("activate app status = %d, want 200", actResp.StatusCode)
	}
	provider.mu.Lock()
	gotAct := provider.activatedApp
	provider.mu.Unlock()
	if gotAct != "Chrome" {
		t.Fatalf("expected activatedApp=Chrome, got %q", gotAct)
	}
}

type fakeEventWinNotifyProvider struct {
	fakeWinNotifyProvider
	subErr     error
	onChange   func(WindowsNotifyChangeEvent)
	unsubCount int
	byIDCalls  int
	listCalls  int
	byIDItems  map[uint32]core.WindowsCapturedNotification
}

func (f *fakeEventWinNotifyProvider) ListNotifications(ctx context.Context) ([]core.WindowsCapturedNotification, error) {
	f.mu.Lock()
	f.listCalls++
	f.mu.Unlock()
	return f.fakeWinNotifyProvider.ListNotifications(ctx)
}

func (f *fakeEventWinNotifyProvider) SubscribeNotifications(_ context.Context, onChange func(WindowsNotifyChangeEvent)) (func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subErr != nil {
		return nil, f.subErr
	}
	f.onChange = onChange
	return func() {
		f.mu.Lock()
		f.unsubCount++
		f.onChange = nil
		f.mu.Unlock()
	}, nil
}

func (f *fakeEventWinNotifyProvider) GetNotificationByID(_ context.Context, id uint32) (core.WindowsCapturedNotification, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byIDCalls++
	n, ok := f.byIDItems[id]
	return n, ok, nil
}

func TestWindowsNotifyBridgeEventDrivenSubscription(t *testing.T) {
	t.Parallel()
	popupsCh := make(chan PopupEvent, 8)
	ctrl := NewController(Options{
		ConfigPath: filepath.Join(t.TempDir(), "config.json"),
		DataDir:    t.TempDir(),
		OnPopup:    func(ev PopupEvent) { popupsCh <- ev },
	})

	provider := &fakeEventWinNotifyProvider{
		fakeWinNotifyProvider: fakeWinNotifyProvider{
			status: WindowsNotifyProviderStatus{
				Supported:       true,
				Packaged:        true,
				PackageFullName: "Mudssky.Askify_0.4.2.0_x64__test",
				AccessStatus:    WinNotifyAccessAllowed,
			},
		},
		byIDItems: map[uint32]core.WindowsCapturedNotification{
			501: {
				ID:      501,
				AppID:   "Orca",
				AppName: "Orca",
				Title:   "Agent 任务完成",
				Body:    "PR 已生成",
			},
		},
	}

	cfg := core.DefaultWindowsNotifyBridgeConfig()
	cfg.Enabled = true
	cfg.Mode = core.WinNotifyModeWhitelist
	cfg.AllowedApps = []string{"Orca"}

	bridge := newWinNotifyBridge(ctrl, provider, cfg)
	ctx := t.Context()
	bridge.Start(ctx)

	// 等待事件订阅就绪（listen_mode=event）
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if bridge.Status().ListenMode == "event" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := bridge.Status().ListenMode; got != "event" {
		t.Fatalf("expected listen_mode=event, got %q", got)
	}

	// 主动推送 Added 事件：应走 GetNotificationByID 单条直取并立即弹浮窗，不再触发额外 ListNotifications
	provider.mu.Lock()
	cb := provider.onChange
	listBefore := provider.listCalls
	provider.mu.Unlock()
	if cb == nil {
		t.Fatal("expected non-nil onChange callback")
	}
	cb(WindowsNotifyChangeEvent{Added: true, NotificationID: 501})

	select {
	case ev := <-popupsCh:
		if ev.Title != "Agent 任务完成" || ev.SourceAppName != "Orca" {
			t.Fatalf("unexpected event-driven popup: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event-driven popup")
	}

	provider.mu.Lock()
	byIDCalls := provider.byIDCalls
	listAfter := provider.listCalls
	provider.mu.Unlock()
	if byIDCalls != 1 || listAfter != listBefore {
		t.Fatalf("expected O(1) GetNotificationByID=1 and no extra ListNotifications (%d -> %d), got byID=%d", listBefore, listAfter, byIDCalls)
	}

	// Removed 事件不应触发弹窗
	cb(WindowsNotifyChangeEvent{Added: false, NotificationID: 501})
	select {
	case ev := <-popupsCh:
		t.Fatalf("did not expect popup on Removed event: %+v", ev)
	case <-time.After(80 * time.Millisecond):
	}

	// Stop 应立刻触发 unsubscribe 释放 COM 事件令牌
	bridge.Stop()
	provider.mu.Lock()
	unsubCount := provider.unsubCount
	provider.mu.Unlock()
	if unsubCount != 1 {
		t.Fatalf("expected unsubscribe called once on Stop, got %d", unsubCount)
	}
}
