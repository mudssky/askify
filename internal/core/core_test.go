package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStoreLifecycleAndJSONLReplay(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	now := base

	store, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	evCh, unsub := store.Bus().Subscribe(16)
	defer unsub()

	created, err := store.CreateItem(CreateItemRequest{
		Kind:    KindVisual,
		Title:   "改前 vs 改后",
		Project: "demo",
		Candidates: []Candidate{
			{ID: "before", Label: "改前", RefType: RefPath, Ref: filepath.Join(dir, "before.png")},
			{ID: "after", Label: "改后", RefType: RefURL, Ref: "http://127.0.0.1:5173/preview"},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}
	if created.ID != "ask-20261219-001" {
		t.Fatalf("unexpected id: %s", created.ID)
	}
	if created.Status != StatusPending {
		t.Fatalf("expected pending, got %s", created.Status)
	}
	if created.Candidates[0].AssetID != "a1" {
		t.Fatalf("expected path candidate to receive asset_id a1, got %q", created.Candidates[0].AssetID)
	}
	if created.Candidates[1].AssetID != "" {
		t.Fatalf("url candidate should not get asset_id, got %q", created.Candidates[1].AssetID)
	}

	select {
	case ev := <-evCh:
		if ev.Type != EventItemCreated || ev.Item.ID != created.ID {
			t.Fatalf("unexpected created event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for created event")
	}

	// 并发测试 Wait 唤醒
	var wg sync.WaitGroup
	wg.Add(1)
	var waited *Item
	var waitErr error
	go func() {
		defer wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		waited, waitErr = store.Wait(ctx, created.ID)
	}()

	time.Sleep(30 * time.Millisecond)
	now = base.Add(2 * time.Minute)

	updated, err := store.SubmitFeedback(created.ID, Feedback{
		Decision: StatusChangesRequested,
		Winner:   "after",
		Comment:  "按钮间距再收紧 4px",
	})
	if err != nil {
		t.Fatalf("SubmitFeedback failed: %v", err)
	}
	if updated.Status != StatusChangesRequested || updated.Feedback.AnsweredBy != "human" {
		t.Fatalf("unexpected updated item: %+v", updated)
	}

	wg.Wait()
	if waitErr != nil || waited == nil || waited.Status != StatusChangesRequested {
		t.Fatalf("Wait did not wake cleanly: item=%+v err=%v", waited, waitErr)
	}

	// 重复提交应拒绝
	if _, err := store.SubmitFeedback(created.ID, Feedback{Decision: StatusApproved}); !errors.Is(err, ErrAlreadyDecided) {
		t.Fatalf("expected ErrAlreadyDecided, got %v", err)
	}

	// 重启新 Store 验证 JSONL 回放与 ID 续号
	reloaded, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return base.Add(3 * time.Minute) },
	})
	if err != nil {
		t.Fatalf("reload NewStore failed: %v", err)
	}
	got, ok := reloaded.GetItem(created.ID)
	if !ok || got.Status != StatusChangesRequested || got.Feedback.Comment != "按钮间距再收紧 4px" {
		t.Fatalf("replayed item mismatch: ok=%v item=%+v", ok, got)
	}

	second, err := reloaded.CreateItem(CreateItemRequest{
		Kind:  KindMarkdown,
		Title: "第二条记录",
	})
	if err != nil {
		t.Fatalf("second CreateItem failed: %v", err)
	}
	if second.ID != "ask-20261219-002" {
		t.Fatalf("expected sequence continuation ask-20261219-002, got %s", second.ID)
	}
}

func TestResponderThreeStatesAndEscapeHatch(t *testing.T) {
	dir := t.TempDir()
	mode := DefaultModeConfig()
	mode.DefaultMode = ModeAuto
	mode.AutoReply = "自动放行继续开发"
	mode.ProjectModes = map[string]RoutingMode{
		"prod-deploy": ModeManual,
		"multi-agent": ModeSupervisor,
	}

	store, err := NewStore(StoreOptions{
		DataDir: dir,
		Mode:    mode,
	})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	// 1. auto 模式下 ask 选中 recommended 项
	askAuto, err := store.CreateItem(CreateItemRequest{
		Kind:    KindAsk,
		Title:   "选哪种鉴权？",
		Project: "normal-app",
		Ask: &AskSpec{
			Options: []AskOption{
				{Key: "cookie", Label: "自动种 Cookie", Recommended: true},
				{Key: "token", Label: "手动粘贴"},
			},
			AllowFreeText: true,
		},
	})
	if err != nil {
		t.Fatalf("create auto ask failed: %v", err)
	}
	if askAuto.Status != StatusAnswered || askAuto.Feedback == nil || askAuto.Feedback.AnsweredBy != "auto-rule" {
		t.Fatalf("expected auto-rule answered, got %+v", askAuto)
	}
	if askAuto.Feedback == nil || len(askAuto.Feedback.Answers["q1"].Selected) != 1 || askAuto.Feedback.Answers["q1"].Selected[0] != "cookie" {
		t.Fatalf("expected recommended option cookie, got %+v", askAuto.Feedback)
	}

	// 2. 安全逃生舱：require_human=true 即使在 auto 模式也必须停留 pending
	dangerous, err := store.CreateItem(CreateItemRequest{
		Kind:         KindAsk,
		Title:        "是否强制重置生产数据库？",
		Project:      "normal-app",
		RequireHuman: true,
	})
	if err != nil {
		t.Fatalf("create require_human item failed: %v", err)
	}
	if dangerous.Status != StatusPending {
		t.Fatalf("require_human item must remain pending even in auto mode, got %s", dangerous.Status)
	}

	// 3. 项目覆盖为 manual：停留 pending
	manualProj, err := store.CreateItem(CreateItemRequest{
		Kind:    KindVisual,
		Title:   "发布前验收",
		Project: "prod-deploy",
	})
	if err != nil {
		t.Fatalf("create manual project item failed: %v", err)
	}
	if manualProj.Status != StatusPending {
		t.Fatalf("manual project override should stay pending, got %s", manualProj.Status)
	}

	// 4. 项目覆盖为 supervisor：保持 pending，可由主 Agent 升级转人工或代答
	supItem, err := store.CreateItem(CreateItemRequest{
		Kind:    KindAsk,
		Title:   "子 Agent 询问接口拆分",
		Project: "multi-agent",
	})
	if err != nil {
		t.Fatalf("create supervisor item failed: %v", err)
	}
	if supItem.Status != StatusPending {
		t.Fatalf("supervisor item should stay pending, got %s", supItem.Status)
	}

	esc, err := store.EscalateItem(supItem.ID, "agent:supervisor", "涉及对外契约变更，需真人拍板")
	if err != nil {
		t.Fatalf("EscalateItem failed: %v", err)
	}
	if !esc.Escalated || !esc.RequireHuman || esc.Status != StatusPending {
		t.Fatalf("unexpected escalated state: %+v", esc)
	}
}

func TestQueuePrioritySortingAndAutoBoost(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	tick := 0
	nextTime := func() time.Time {
		tick++
		return base.Add(time.Duration(tick) * time.Second)
	}

	mode := DefaultModeConfig()
	mode.Queue.ProjectPriorities = map[string]ItemPriority{
		"focus-app": PriorityHigh,
	}

	store, err := NewStore(StoreOptions{
		DataDir: dir,
		Mode:    mode,
		Now:     nextTime,
	})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	// 按时间顺序依次入队
	lowItem, _ := store.CreateItem(CreateItemRequest{Kind: KindMarkdown, Title: "低优报告", Priority: PriorityLow})
	normalFirst, _ := store.CreateItem(CreateItemRequest{Kind: KindVisual, Title: "普通截图-早"})
	askAutoHigh, _ := store.CreateItem(CreateItemRequest{Kind: KindAsk, Title: "阻塞提问(自动high)"})
	projHigh, _ := store.CreateItem(CreateItemRequest{Kind: KindVisual, Title: "重点项目(项目默认high)", Project: "focus-app"})
	normalSecond, _ := store.CreateItem(CreateItemRequest{Kind: KindVisual, Title: "普通截图-晚"})
	urgentItem, _ := store.CreateItem(CreateItemRequest{Kind: KindVisual, Title: "紧急缺陷", Priority: PriorityUrgent})

	if askAutoHigh.Priority != PriorityHigh {
		t.Fatalf("expected ask to auto-boost to high, got %s", askAutoHigh.Priority)
	}
	if projHigh.Priority != PriorityHigh {
		t.Fatalf("expected focus-app item to inherit high, got %s", projHigh.Priority)
	}

	// 将最晚的普通项由主 Agent 升级转人工，开启 boost_escalated 应自动置顶
	if _, err := store.EscalateItem(normalSecond.ID, "agent:lead", "转人工"); err != nil {
		t.Fatalf("escalate failed: %v", err)
	}

	// 默认 priority_fifo：escalated(normalSecond) > urgent > askAutoHigh(早) > projHigh(晚) > normalFirst > lowItem
	got := store.ListItems(ListFilter{Status: "pending"})
	wantIDs := []string{
		normalSecond.ID,
		urgentItem.ID,
		askAutoHigh.ID,
		projHigh.ID,
		normalFirst.ID,
		lowItem.ID,
	}
	if len(got) != len(wantIDs) {
		t.Fatalf("len mismatch: got %d want %d", len(got), len(wantIDs))
	}
	for i, wid := range wantIDs {
		if got[i].ID != wid {
			t.Fatalf("priority_fifo index %d: got %s (%s), want %s", i, got[i].ID, got[i].Title, wid)
		}
	}

	// 切换为 pure FIFO，忽略优先级，完全按创建时间升序
	mode.Queue.Order = QueueFIFO
	if _, err := store.SetMode(mode); err != nil {
		t.Fatalf("SetMode FIFO failed: %v", err)
	}
	fifoGot := store.ListItems(ListFilter{Status: "pending"})
	if fifoGot[0].ID != lowItem.ID || fifoGot[len(fifoGot)-1].ID != urgentItem.ID {
		t.Fatalf("expected FIFO order from lowItem to urgentItem, got first=%s last=%s", fifoGot[0].ID, fifoGot[len(fifoGot)-1].ID)
	}
}

func TestValidateURLRefSecurity(t *testing.T) {
	valid := []string{"http://127.0.0.1:5173/demo", "https://example.com/a/b?x=1"}
	for _, u := range valid {
		if err := ValidateURLRef(u); err != nil {
			t.Fatalf("expected valid url %q, got %v", u, err)
		}
	}
	invalid := []string{"javascript:alert(1)", "file:///etc/passwd", "data:text/html,<h1>x</h1>", "ftp://example.com/a", ""}
	for _, u := range invalid {
		if err := ValidateURLRef(u); err == nil {
			t.Fatalf("expected dangerous url %q to be rejected", u)
		}
	}
}

func TestConfigPersistenceAndNtfyDoorbell(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	tok, err := GenerateToken()
	if err != nil || len(tok) != 64 {
		t.Fatalf("GenerateToken invalid: len=%d err=%v", len(tok), err)
	}

	cfg := DefaultConfig()
	cfg.Token = tok
	cfg.Mode.DefaultMode = ModeSupervisor
	cfg.Mode.Queue.AutoAdvance = false
	if err := SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config failed: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions for config containing token, got %o", info.Mode().Perm())
	}

	loaded, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if loaded.Token != tok || loaded.Mode.DefaultMode != ModeSupervisor || loaded.Mode.Queue.AutoAdvance {
		t.Fatalf("loaded config mismatch: %+v", loaded)
	}

	// 测试 ntfy 门铃异步触发
	var gotTitle, gotClick, gotAuth string
	done := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTitle = r.Header.Get("Title")
		gotClick = r.Header.Get("Click")
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		select {
		case done <- struct{}{}:
		default:
		}
	}))
	defer srv.Close()

	store, err := NewStore(StoreOptions{
		DataDir:  t.TempDir(),
		Notifier: NewNtfyNotifier(srv.URL, "secret-ntfy", "http://127.0.0.1:4173"),
	})
	if err != nil {
		t.Fatalf("NewStore with notifier failed: %v", err)
	}
	item, err := store.CreateItem(CreateItemRequest{Kind: KindAsk, Title: "需要人工确认"})
	if err != nil {
		t.Fatalf("CreateItem failed: %v", err)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ntfy webhook call")
	}
	if gotTitle != "[askify] 需要人工确认" || gotAuth != "Bearer secret-ntfy" || gotClick != "http://127.0.0.1:4173/?item="+item.ID {
		t.Fatalf("unexpected ntfy headers: title=%q click=%q auth=%q", gotTitle, gotClick, gotAuth)
	}
	_ = store.Close()
}

func TestSQLiteSearchAndLayeredConfig(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	if store.DBDriver() != "sqlite" {
		t.Fatalf("expected sqlite driver, got %s", store.DBDriver())
	}

	_, err = store.CreateItem(CreateItemRequest{
		Kind:    KindVisual,
		Title:   "播放器首页暗色皮肤验收",
		Project: "apps/melo",
		Host:    "linux-dev-01",
		Candidates: []Candidate{
			{ID: "opt-1", Label: "深灰暗房", RefType: RefBlob, Ref: "sha256-abc123"},
		},
	})
	if err != nil {
		t.Fatalf("create visual failed: %v", err)
	}
	_, err = store.CreateItem(CreateItemRequest{
		Kind:    KindAsk,
		Title:   "RustFS S3 bucket naming confirmation",
		Project: "infra/storage",
		Host:    "mac-mini",
	})
	if err != nil {
		t.Fatalf("create ask failed: %v", err)
	}

	// 中文子串搜索
	zhHits := store.ListItems(ListFilter{Status: "all", Query: "暗色皮肤"})
	if len(zhHits) != 1 || zhHits[0].Host != "linux-dev-01" {
		t.Fatalf("expected 1 Chinese search hit, got %+v", zhHits)
	}
	// 英文 FTS5 前缀搜索
	enHits := store.ListItems(ListFilter{Status: "all", Query: "RustFS"})
	if len(enHits) != 1 || enHits[0].Host != "mac-mini" {
		t.Fatalf("expected 1 English FTS hit, got %+v", enHits)
	}
	// Host 过滤
	hostHits := store.ListItems(ListFilter{Status: "all", Host: "mac-mini"})
	if len(hostHits) != 1 || hostHits[0].Project != "infra/storage" {
		t.Fatalf("expected 1 host hit, got %+v", hostHits)
	}

	// 测试纯标准库多层配置合并：默认 < 全局 < 项目 < 环境变量
	cfgDir := t.TempDir()
	globalCfg := filepath.Join(cfgDir, "global.json")
	projectCfg := filepath.Join(cfgDir, ".askify.json")
	_ = os.WriteFile(globalCfg, []byte(`{
		"server": "http://10.0.0.1:4173",
		"storage": { "max_file_mb": 30, "s3": { "endpoint": "http://127.0.0.1:9000", "bucket": "bench" } },
		"mode": { "default_mode": "manual", "queue": { "auto_advance": false } }
	}`), 0o600)
	_ = os.WriteFile(projectCfg, []byte(`{
		"storage": { "max_file_mb": 64 },
		"mode": { "default_mode": "supervisor" }
	}`), 0o600)

	envMap := map[string]string{
		"ASKIFY_S3_ACCESS_KEY": "ak-demo",
		"ASKIFY_S3_SECRET_KEY": "sk-demo",
		"ASKIFY_TOKEN":         "env-token",
	}
	merged, err := LoadLayeredConfig(globalCfg, projectCfg, func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("LoadLayeredConfig failed: %v", err)
	}
	if merged.Server != "http://10.0.0.1:4173" || merged.Token != "env-token" {
		t.Fatalf("unexpected server/token merge: %+v", merged)
	}
	if merged.Storage.MaxFileMB != 64 || merged.Storage.EffectiveDriver() != "s3" || !merged.Storage.S3.EffectiveForcePathStyle() {
		t.Fatalf("unexpected storage merge: %+v", merged.Storage)
	}
	if merged.Mode.DefaultMode != ModeSupervisor || merged.Mode.Queue.AutoAdvance {
		t.Fatalf("expected project mode=supervisor and preserved global auto_advance=false, got %+v", merged.Mode)
	}

	// 验证自定义音效配置校验（合法 blob / 拒绝非法路径穿越与危险 URL scheme）
	goodMode := DefaultModeConfig()
	goodMode.Sounds = map[string]SoundAsset{
		"incoming": {Source: "blob", BlobID: "f-0123456789abcdef", Filename: "ding.mp3"},
		"clear":    {Source: "builtin", Preset: "arcade"},
	}
	if _, err := store.SetMode(goodMode); err != nil {
		t.Fatalf("SetMode with valid sounds failed: %v", err)
	}
	badBlobMode := DefaultModeConfig()
	badBlobMode.Sounds = map[string]SoundAsset{
		"incoming": {Source: "blob", BlobID: "../etc/passwd"},
	}
	if _, err := store.SetMode(badBlobMode); err == nil {
		t.Fatal("expected traversal sound blob_id to be rejected")
	}
	badURLMode := DefaultModeConfig()
	badURLMode.Sounds = map[string]SoundAsset{
		"incoming": {Source: "url", URL: "javascript:alert(1)"},
	}
	if _, err := store.SetMode(badURLMode); err == nil {
		t.Fatal("expected dangerous sound URL scheme to be rejected")
	}
}

func TestDesktopConfigAndDefaultCacheDir(t *testing.T) {
	customCache := filepath.Join(t.TempDir(), "custom-cache")
	t.Setenv("ASKIFY_CACHE_DIR", customCache)
	if got := DefaultCacheDir(); got != customCache {
		t.Fatalf("DefaultCacheDir() = %q, want %q", got, customCache)
	}

	cfgDir := t.TempDir()
	globalPath := filepath.Join(cfgDir, "config.json")
	projectPath := filepath.Join(cfgDir, ".askify.json")
	rawGlobal := `{
		"server": "http://127.0.0.1:4173",
		"desktop": {
			"mode": "remote",
			"cache_max_mb": 4096,
			"notify_enabled": false,
			"close_to_tray": false,
			"ask_popup_position": "top-center",
			"notify_popup_position": "bottom-left",
			"local_listen": "127.0.0.1:5173"
		}
	}`
	if err := os.WriteFile(globalPath, []byte(rawGlobal), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}
	rawProject := `{
		"desktop": {
			"mode": "local"
		}
	}`
	if err := os.WriteFile(projectPath, []byte(rawProject), 0o600); err != nil {
		t.Fatalf("write project config: %v", err)
	}

	envMap := map[string]string{
		"ASKIFY_CACHE_MAX_MB":         "1024",
		"ASKIFY_DESKTOP_LOCAL_LISTEN": "127.0.0.1:6173",
	}
	cfg, err := LoadLayeredConfig(globalPath, projectPath, func(k string) string { return envMap[k] })
	if err != nil {
		t.Fatalf("LoadLayeredConfig failed: %v", err)
	}
	if cfg.Desktop.Mode != DesktopModeLocal {
		t.Fatalf("desktop.mode = %q, want local", cfg.Desktop.Mode)
	}
	if cfg.Desktop.CacheMaxMB != 1024 {
		t.Fatalf("desktop.cache_max_mb = %d, want 1024", cfg.Desktop.CacheMaxMB)
	}
	if cfg.Desktop.EffectiveNotifyEnabled() {
		t.Fatal("expected notify_enabled=false to be preserved")
	}
	if cfg.Desktop.EffectiveCloseToTray() {
		t.Fatal("expected close_to_tray=false to be preserved")
	}
	if cfg.Desktop.LocalListen != "127.0.0.1:6173" {
		t.Fatalf("desktop.local_listen = %q, want 127.0.0.1:6173", cfg.Desktop.LocalListen)
	}
	if cfg.Desktop.EffectiveAskPopupPosition() != PopupPosTopCenter {
		t.Fatalf("ask_popup_position = %q, want top-center", cfg.Desktop.EffectiveAskPopupPosition())
	}
	if cfg.Desktop.EffectiveNotifyPopupPosition() != PopupPosBottomLeft {
		t.Fatalf("notify_popup_position = %q, want bottom-left", cfg.Desktop.EffectiveNotifyPopupPosition())
	}
	defDesktop := DefaultDesktopConfig()
	if defDesktop.EffectiveAskPopupPosition() != PopupPosCenter || defDesktop.EffectiveNotifyPopupPosition() != DefaultNotifyPopupPosition() {
		t.Fatalf("unexpected default desktop popup positions: %+v", defDesktop)
	}

	// SaveConfig -> LoadConfig round-trip 保留 desktop 配置
	roundTripPath := filepath.Join(cfgDir, "saved.json")
	if err := SaveConfig(roundTripPath, cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	loaded, err := LoadConfig(roundTripPath)
	if err != nil {
		t.Fatalf("LoadConfig failed: %v", err)
	}
	if loaded.Desktop.Mode != DesktopModeLocal || loaded.Desktop.CacheMaxMB != 1024 || loaded.Desktop.EffectiveCloseToTray() {
		t.Fatalf("round-trip desktop config mismatch: %+v", loaded.Desktop)
	}
}

func TestStoreNoticesAndDesktopPopupConfig(t *testing.T) {
	store, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	// 校验空标题、非法级别与危险 URL 均被拒绝
	if _, err := store.CreateNotice(CreateNoticeRequest{Title: "   "}); err == nil {
		t.Fatal("expected empty title to fail")
	}
	if _, err := store.CreateNotice(CreateNoticeRequest{Title: "x", Level: "fatal"}); err == nil {
		t.Fatal("expected invalid level to fail")
	}
	if _, err := store.CreateNotice(CreateNoticeRequest{Title: "x", URL: "javascript:alert(1)"}); err == nil {
		t.Fatal("expected dangerous URL scheme to fail")
	}

	// 写入超过 50 条验证环形缓冲淘汰与倒序输出
	for i := 1; i <= 55; i++ {
		if _, err := store.CreateNotice(CreateNoticeRequest{
			Title: fmt.Sprintf("notice-%02d", i),
			Level: NoticeInfo,
		}); err != nil {
			t.Fatalf("CreateNotice #%d failed: %v", i, err)
		}
	}
	all := store.ListNotices(0)
	if len(all) != 50 {
		t.Fatalf("expected ring buffer cap 50, got %d", len(all))
	}
	if all[0].Title != "notice-55" || all[49].Title != "notice-06" {
		t.Fatalf("unexpected ring order: first=%q last=%q", all[0].Title, all[49].Title)
	}

	// DesktopConfig popup 默认值与合并
	def := DefaultDesktopConfig()
	if def.EffectivePopupMode() != PopupModeBackground || def.EffectiveNotifyPopupPosition() != DefaultNotifyPopupPosition() {
		t.Fatalf("unexpected default popup config: %+v", def)
	}
	var merged DesktopConfig
	mergeDesktop(&merged, DesktopConfig{PopupMode: PopupModeAlways, NotifyPopupPosition: PopupPosBottomRight})
	if merged.EffectivePopupMode() != PopupModeAlways || merged.EffectiveNotifyPopupPosition() != PopupPosBottomRight {
		t.Fatalf("unexpected merged popup config: %+v", merged)
	}
}

func TestUserPreferencesPersistenceMergeAndIsolation(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	// 1. 首次读取不存在时返回 Exists=false、UserID=default
	initRec, err := store.GetUserPreferences("")
	if err != nil {
		t.Fatalf("GetUserPreferences failed: %v", err)
	}
	if initRec.Exists || initRec.UserID != DefaultUserID || initRec.Version != 0 {
		t.Fatalf("unexpected initial preferences record: %+v", initRec)
	}

	// 2. PUT 整包写入并验证 SSE 广播
	evCh, unsub := store.Bus().Subscribe(4)
	defer unsub()

	putRec, err := store.UpdateUserPreferences("", json.RawMessage(`{"appearance":{"themeMode":"sepia","fontScale":110},"sound":{"volume":0.8,"onIncoming":true},"submitShortcut":"enter"}`), false)
	if err != nil {
		t.Fatalf("UpdateUserPreferences PUT failed: %v", err)
	}
	if !putRec.Exists || putRec.Version != 1 || putRec.UserID != DefaultUserID {
		t.Fatalf("unexpected PUT record: %+v", putRec)
	}
	select {
	case ev := <-evCh:
		if ev.Type != EventPreferencesUpdated || ev.Preferences == nil || ev.Preferences.Version != 1 {
			t.Fatalf("unexpected SSE event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for preferences.updated SSE event")
	}

	// 3. PATCH 局部更新应保留其他顶层键与嵌套子键并递增 version
	patchRec, err := store.UpdateUserPreferences(DefaultUserID, json.RawMessage(`{"sound":{"volume":0.95}}`), true)
	if err != nil {
		t.Fatalf("UpdateUserPreferences PATCH failed: %v", err)
	}
	if patchRec.Version != 2 {
		t.Fatalf("expected version 2 after PATCH, got %d", patchRec.Version)
	}
	var merged map[string]any
	if err := json.Unmarshal(patchRec.Preferences, &merged); err != nil {
		t.Fatalf("unmarshal merged preferences: %v", err)
	}
	soundMap, _ := merged["sound"].(map[string]any)
	if soundMap["volume"] != 0.95 || soundMap["onIncoming"] != true {
		t.Fatalf("expected nested merge for sound, got %+v", soundMap)
	}
	if merged["submitShortcut"] != "enter" {
		t.Fatalf("expected submitShortcut preserved, got %+v", merged["submitShortcut"])
	}

	// 4. 多用户隔离：写入 user-b 不影响 default
	if _, err := store.UpdateUserPreferences("user-b", json.RawMessage(`{"appearance":{"themeMode":"darkroom"}}`), false); err != nil {
		t.Fatalf("UpdateUserPreferences user-b failed: %v", err)
	}
	defAgain, err := store.GetUserPreferences(DefaultUserID)
	if err != nil {
		t.Fatalf("GetUserPreferences default failed: %v", err)
	}
	if defAgain.Version != 2 || !strings.Contains(string(defAgain.Preferences), `"sepia"`) {
		t.Fatalf("expected default preferences isolated from user-b: %+v", defAgain)
	}

	// 5. 非法 JSON 载荷（数组 / null）应报错拒绝
	if _, err := store.UpdateUserPreferences(DefaultUserID, json.RawMessage(`[1,2,3]`), false); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for array payload, got %v", err)
	}
	if _, err := store.UpdateUserPreferences(DefaultUserID, json.RawMessage(`null`), true); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for null payload, got %v", err)
	}

	// 6. 重启 Store 后仍可从 SQLite 完整恢复
	_ = store.Close()
	store2, err := NewStore(StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("reopen store failed: %v", err)
	}
	defer func() { _ = store2.Close() }()
	restored, err := store2.GetUserPreferences(DefaultUserID)
	if err != nil || !restored.Exists || restored.Version != 2 {
		t.Fatalf("expected restored preferences after reopen, got rec=%+v err=%v", restored, err)
	}
}

func TestRichAskMultiStepTimeoutPauseDraftAndDiscuss(t *testing.T) {
	store, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	// 1. 携带 Compare 但未传 Options 时，应自动生成默认「验收通过 / 打回修改」二元选项
	cmpItem, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "导航栏视觉修复验收",
		Ask: &AskSpec{
			Compare: &AskCompare{
				Before: &MediaAsset{RefType: RefBlob, Ref: "f-before", Label: "before.png"},
				After:  &MediaAsset{RefType: RefBlob, Ref: "f-after", Label: "after.png"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem compare ask failed: %v", err)
	}
	if len(cmpItem.Ask.Options) != 2 || cmpItem.Ask.Options[0].Key != "approved" || !cmpItem.Ask.Options[0].Recommended {
		t.Fatalf("expected auto acceptance options, got %+v", cmpItem.Ask.Options)
	}
	if cmpItem.Ask.Compare.Before.Kind != "image" || cmpItem.Ask.Compare.After.Kind != "image" {
		t.Fatalf("expected inferred image kind for compare assets, got %+v", cmpItem.Ask.Compare)
	}

	// 2. 异构多题连问 + 异步超时自动放行（1s 后自动按推荐项放行并唤醒 Wait）
	multiItem, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "登录改版连问",
		Ask: &AskSpec{
			TimeoutSeconds: 1,
			OnTimeout:      AskOnTimeoutAutoRecommended,
			Questions: []AskQuestion{
				{
					ID:       "auth",
					Header:   "认证",
					Question: "选用哪种认证？",
					Options: []AskOption{
						{Key: "session", Label: "Session"},
						{Key: "jwt", Label: "JWT", Recommended: true},
					},
				},
				{
					ID:       "ui",
					Header:   "原型",
					Question: "采用哪套原型？",
					Options: []AskOption{
						{Key: "a", Label: "卡片版", Preview: &MediaAsset{RefType: RefBlob, Ref: "f-a", Label: "a.png"}},
						{Key: "b", Label: "分栏版", Recommended: true, Preview: &MediaAsset{RefType: RefBlob, Ref: "d-b", Label: "index.html"}},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem multi ask failed: %v", err)
	}
	if multiItem.Ask.AutoDecideAt == nil {
		t.Fatal("expected AutoDecideAt to be scheduled")
	}
	if multiItem.Ask.Questions[1].Options[0].Preview.Kind != "image" || multiItem.Ask.Questions[1].Options[1].Preview.Kind != "html" {
		t.Fatalf("unexpected inferred preview kinds: %+v", multiItem.Ask.Questions[1].Options)
	}

	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	autoDone, err := store.Wait(waitCtx, multiItem.ID)
	if err != nil {
		t.Fatalf("Wait for timeout_auto failed: %v", err)
	}
	if autoDone.Status != StatusTimeoutAuto || autoDone.Feedback == nil || autoDone.Feedback.AnsweredBy != "timeout" {
		t.Fatalf("expected timeout_auto feedback, got status=%s fb=%+v", autoDone.Status, autoDone.Feedback)
	}
	if gotAuth := autoDone.Feedback.Answers["auth"].Selected; len(gotAuth) != 1 || gotAuth[0] != "jwt" {
		t.Fatalf("expected recommended jwt for auth, got %+v", gotAuth)
	}
	if gotUI := autoDone.Feedback.Answers["ui"].Selected; len(gotUI) != 1 || gotUI[0] != "b" {
		t.Fatalf("expected recommended b for ui, got %+v", gotUI)
	}

	// 3. 人工暂停超时 + 保存弹窗切主窗草稿 + 回到对话聊聊（discuss）
	pauseItem, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "测试暂停超时与草稿接力",
		Ask: &AskSpec{
			TimeoutSeconds: 1,
			OnTimeout:      AskOnTimeoutAutoRecommended,
			Options: []AskOption{
				{Key: "a", Label: "方案 A", Recommended: true},
				{Key: "b", Label: "方案 B"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem pause ask failed: %v", err)
	}
	draftSaved, err := store.SaveItemDraft(pauseItem.ID, AskDraft{
		CurrentIndex: 0,
		Answers: map[string]QuestionAnswer{
			"q1": {Selected: []string{"b"}, Note: "先等等，我想聊聊"},
		},
	})
	if err != nil {
		t.Fatalf("SaveItemDraft failed: %v", err)
	}
	if !draftSaved.Ask.TimeoutPaused || draftSaved.Ask.AutoDecideAt != nil || draftSaved.Draft == nil {
		t.Fatalf("expected SaveItemDraft to pause timeout and persist draft, got %+v", draftSaved)
	}
	time.Sleep(1200 * time.Millisecond)
	stillPending, _ := store.GetItem(pauseItem.ID)
	if stillPending.Status != StatusPending {
		t.Fatalf("paused item should remain pending after timeout window, got %s", stillPending.Status)
	}

	discussed, err := store.SubmitFeedback(pauseItem.ID, Feedback{
		Decision: StatusDiscuss,
		Comment:  "选项前提不对，回聊天窗口讨论",
	})
	if err != nil {
		t.Fatalf("SubmitFeedback discuss failed: %v", err)
	}
	if discussed.Status != StatusDiscuss || discussed.Draft != nil {
		t.Fatalf("expected discuss terminal status and cleared draft, got %+v", discussed)
	}

	// 4. --require-human 红线：即使传了 timeout_seconds 也绝不设置 AutoDecideAt
	guardItem, err := store.CreateItem(CreateItemRequest{
		Kind:         KindAsk,
		Title:        "删除历史数据确认",
		RequireHuman: true,
		Ask: &AskSpec{
			TimeoutSeconds: 1,
			OnTimeout:      AskOnTimeoutAutoRecommended,
			Options:        []AskOption{{Key: "yes", Label: "确认", Recommended: true}},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem guard ask failed: %v", err)
	}
	if guardItem.Ask.AutoDecideAt != nil {
		t.Fatalf("require_human item must never schedule AutoDecideAt, got %v", guardItem.Ask.AutoDecideAt)
	}
}
