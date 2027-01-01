package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/core"
)

func TestInboundWebhookAuthAndMultiFormatAdapters(t *testing.T) {
	t.Parallel()
	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	const mainToken = "main-control-plane-token"
	srv := New(Options{
		Store:     store,
		Token:     mainToken,
		PublicURL: "http://askify.example.com",
	})
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// 1. 通过主控制面 API 创建独立只写 Inbound Webhook Token
	createReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/notifications/inbound", bytes.NewBufferString(`{
		"name": "Ops Monitor",
		"default_source": "ops-bot",
		"default_project": "infra"
	}`))
	createReq.Header.Set("Authorization", "Bearer "+mainToken)
	createReq.Header.Set("Content-Type", "application/json")
	createResp, err := http.DefaultClient.Do(createReq)
	if err != nil {
		t.Fatalf("create inbound token: %v", err)
	}
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("unexpected create status %d", createResp.StatusCode)
	}
	var created struct {
		Token  core.InboundWebhookTokenView `json:"token"`
		Secret string                       `json:"secret"`
	}
	if err := json.NewDecoder(createResp.Body).Decode(&created); err != nil {
		t.Fatalf("decode created token: %v", err)
	}
	if !strings.HasPrefix(created.Secret, "whk_") || created.Token.TokenPreview == created.Secret {
		t.Fatalf("unexpected token response: %+v", created)
	}

	// 2. 用主控制面 Token 调 Inbound Webhook 必须拒绝（权限严格隔离）
	badReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/webhooks/notify", bytes.NewBufferString(`{"title":"blocked"}`))
	badReq.Header.Set("Authorization", "Bearer "+mainToken)
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("bad webhook req: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when using main token on webhook endpoint, got %d", badResp.StatusCode)
	}

	// 3. 标准通用 JSON（路径承载 Token）
	jsonResp, err := http.Post(ts.URL+"/api/webhooks/notify/"+created.Secret, "application/json", bytes.NewBufferString(`{
		"title": "磁盘告警",
		"body": "/data 使用率 88%",
		"level": "warn",
		"dedupe_key": "disk:node-1"
	}`))
	if err != nil {
		t.Fatalf("generic json webhook: %v", err)
	}
	_ = jsonResp.Body.Close()
	if jsonResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for generic json, got %d", jsonResp.StatusCode)
	}

	// 4. ntfy 兼容协议（POST /api/webhooks/ntfy/{topic} + Headers）
	ntfyReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/webhooks/ntfy/homelab", strings.NewReader("RustFS 备份完成"))
	ntfyReq.Header.Set("Authorization", "Bearer "+created.Secret)
	ntfyReq.Header.Set("Title", "夜间备份")
	ntfyReq.Header.Set("Priority", "5")
	ntfyReq.Header.Set("Click", "http://askify.example.com")
	ntfyResp, err := http.DefaultClient.Do(ntfyReq)
	if err != nil {
		t.Fatalf("ntfy inbound webhook: %v", err)
	}
	_ = ntfyResp.Body.Close()
	if ntfyResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for ntfy inbound, got %d", ntfyResp.StatusCode)
	}

	// 5. Gatus 载荷自动识别
	gatusResp, err := http.Post(ts.URL+"/api/webhooks/notify/"+created.Secret, "application/json", bytes.NewBufferString(`{
		"endpoint": {"name": "askify", "group": "core", "url": "http://askify.example.com/api/health"},
		"alert": {"description": "health check failed"},
		"result": {"success": false, "status": 503, "errors": ["status != 200"]},
		"resolved": false
	}`))
	if err != nil {
		t.Fatalf("gatus inbound: %v", err)
	}
	_ = gatusResp.Body.Close()
	if gatusResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for gatus, got %d", gatusResp.StatusCode)
	}

	// 6. Alertmanager 批量告警自动识别
	amResp, err := http.Post(ts.URL+"/api/webhooks/notify/"+created.Secret, "application/json", bytes.NewBufferString(`{
		"status": "firing",
		"alerts": [
			{"status":"firing","labels":{"alertname":"HighCPU","severity":"critical","service":"api"},"annotations":{"summary":"API CPU > 95%"}},
			{"status":"resolved","labels":{"alertname":"HighMem","severity":"warning","service":"db"},"annotations":{"summary":"DB 内存恢复"}}
		]
	}`))
	if err != nil {
		t.Fatalf("alertmanager inbound: %v", err)
	}
	_ = amResp.Body.Close()
	if amResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for alertmanager, got %d", amResp.StatusCode)
	}

	// 7. GitHub workflow_run 自动识别
	ghReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/webhooks/notify/"+created.Secret, bytes.NewBufferString(`{
		"repository": {"full_name": "mudssky/askify", "name": "askify", "html_url": "https://github.com/mudssky/askify"},
		"workflow_run": {"name": "CI", "conclusion": "failure", "html_url": "https://github.com/mudssky/askify/actions/runs/1"}
	}`))
	ghReq.Header.Set("X-GitHub-Event", "workflow_run")
	ghResp, err := http.DefaultClient.Do(ghReq)
	if err != nil {
		t.Fatalf("github inbound: %v", err)
	}
	_ = ghResp.Body.Close()
	if ghResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for github, got %d", ghResp.StatusCode)
	}

	// 共计应创建 1(json) + 1(ntfy) + 1(gatus) + 2(alertmanager) + 1(github) = 6 条通知
	listed := store.QueryNotices(core.NoticeListFilter{Limit: 20})
	if listed.Total != 6 {
		t.Fatalf("expected 6 notices from webhooks, got %d", listed.Total)
	}
}

func TestSmartSingleExternalOnlyRoutingAndQuietHoursDigest(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)
	store, err := core.NewStore(core.StoreOptions{
		DataDir: t.TempDir(),
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	var externalHits atomic.Int32
	deliveredCh := make(chan core.OutboundMessage, 10)
	sinkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg core.OutboundMessage
		_ = json.NewDecoder(r.Body).Decode(&msg)
		externalHits.Add(1)
		deliveredCh <- msg
		w.WriteHeader(http.StatusOK)
	}))
	defer sinkSrv.Close()

	srv := New(Options{
		Store:     store,
		PublicURL: "http://askify.example.com",
		Notifications: core.NotificationHubConfig{
			DeliveryPolicy: core.DeliverySmartSingle,
			Outbound: []core.OutboundChannelConfig{
				{
					ID:      "out-sink",
					Name:    "Test Sink",
					Type:    core.OutboundTypeWebhook,
					Enabled: true,
					URL:     sinkSrv.URL,
					Secret:  "top-secret",
					Events:  []string{core.OutboundEventItemCreated, core.OutboundEventNoticeCreated},
				},
			},
		},
	})
	srv.notifications.now = func() time.Time { return now }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.StartNotificationHub(ctx)

	// 1. smart_single + 有活跃在线桌面端：仅走桌面端，不推外部渠道
	srv.desktopDevices.heartbeat(desktopHeartbeatRequest{
		DeviceID: "dev-1",
		Name:     "Desktop-A",
		Locked:   false,
	}, now)
	if status := srv.notifications.RoutingStatus(now); status.EffectiveTarget != "desktop" {
		t.Fatalf("expected effective_target=desktop when desktop active, got %+v", status)
	}
	if _, err := store.CreateNotice(core.CreateNoticeRequest{Title: "在线时不推外部"}); err != nil {
		t.Fatalf("CreateNotice online: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if externalHits.Load() != 0 {
		t.Fatalf("expected 0 external deliveries while desktop active in smart_single, got %d", externalHits.Load())
	}

	// 2. 桌面端锁屏后：smart_single 自动接力推往外部渠道
	srv.desktopDevices.heartbeat(desktopHeartbeatRequest{
		DeviceID: "dev-1",
		Name:     "Desktop-A",
		Locked:   true,
	}, now)
	if status := srv.notifications.RoutingStatus(now); status.EffectiveTarget != "external" {
		t.Fatalf("expected effective_target=external when desktop locked, got %+v", status)
	}
	if _, err := store.CreateNotice(core.CreateNoticeRequest{Title: "离席自动转外部"}); err != nil {
		t.Fatalf("CreateNotice locked: %v", err)
	}
	select {
	case msg := <-deliveredCh:
		if !strings.Contains(msg.Title, "离席自动转外部") {
			t.Fatalf("unexpected external msg: %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for smart_single failover delivery")
	}

	// 3. external_only 模式：Askify 本机 SSE 携带 SuppressAlert=true，且照常推外部渠道
	evCh, unsub := store.Bus().Subscribe(16)
	defer unsub()
	if err := srv.notifications.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		cfg.DeliveryPolicy = core.DeliveryExternalOnly
		return nil
	}); err != nil {
		t.Fatalf("switch to external_only: %v", err)
	}
	if _, err := store.CreateNotice(core.CreateNoticeRequest{Title: "仅外部渠道提醒"}); err != nil {
		t.Fatalf("CreateNotice external_only: %v", err)
	}
	ev := <-evCh
	if !ev.SuppressAlert {
		t.Fatal("expected local SSE SuppressAlert=true in external_only mode")
	}
	select {
	case msg := <-deliveredCh:
		if !strings.Contains(msg.Title, "仅外部渠道提醒") {
			t.Fatalf("unexpected external_only msg: %+v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for external_only delivery")
	}

	// 4. 免打扰结束汇总测试：进入 23:00-08:00 UTC，发 2 条普通通知不实时外推，08:01 UTC 触发 1 条轻量汇总
	mode := store.GetMode()
	mode.QuietHours = core.QuietHoursConfig{
		Enabled:      true,
		Start:        "23:00",
		End:          "08:00",
		Timezone:     "UTC",
		AllowUrgent:  true,
		SummaryOnEnd: true,
	}
	if _, err := store.SetMode(mode); err != nil {
		t.Fatalf("SetMode quiet hours: %v", err)
	}

	now = time.Date(2026, 12, 22, 23, 30, 0, 0, time.UTC)
	srv.notifications.CheckQuietHoursDigest(ctx, now) // 标记进入免打扰
	if _, err := store.CreateNotice(core.CreateNoticeRequest{Title: "夜间任务 1", Body: "敏感正文 A"}); err != nil {
		t.Fatalf("CreateNotice quiet #1: %v", err)
	}
	if _, err := store.CreateNotice(core.CreateNoticeRequest{Title: "夜间任务 2", Body: "敏感正文 B", Level: core.NoticeWarn}); err != nil {
		t.Fatalf("CreateNotice quiet #2: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	select {
	case unexpected := <-deliveredCh:
		t.Fatalf("expected no real-time delivery during quiet hours, got: %+v", unexpected)
	default:
	}

	// 推进到 08:01 UTC 免打扰结束：应发 1 条不含敏感正文的汇总
	now = time.Date(2026, 12, 23, 8, 1, 0, 0, time.UTC)
	if !srv.notifications.CheckQuietHoursDigest(ctx, now) {
		t.Fatal("expected CheckQuietHoursDigest to trigger digest on quiet hours end")
	}
	select {
	case digest := <-deliveredCh:
		if digest.Event != "quiet_hours.digest" || strings.Contains(digest.Body, "敏感正文") || !strings.Contains(digest.Body, "2 条未读通知") {
			t.Fatalf("unexpected digest message: %+v", digest)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for quiet hours end digest")
	}

	// 5. 测试端点校验（传 id 留空 secret 自动回填既有密钥）
	ts := httptest.NewServer(srv)
	defer ts.Close()
	testResp, err := http.Post(ts.URL+"/api/notifications/outbound/test", "application/json", bytes.NewBufferString(`{
		"id": "out-sink",
		"name": "Test Sink",
		"type": "webhook",
		"url": "`+sinkSrv.URL+`"
	}`))
	if err != nil {
		t.Fatalf("POST outbound test: %v", err)
	}
	defer testResp.Body.Close()
	var testRes core.OutboundDeliveryResult
	if err := json.NewDecoder(testResp.Body).Decode(&testRes); err != nil {
		t.Fatalf("decode test result: %v", err)
	}
	if !testRes.OK {
		t.Fatalf("expected outbound test ok, got %+v", testRes)
	}
}
