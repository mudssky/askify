package core

import (
	"path/filepath"
	"testing"
	"time"
)

func TestShareVisitAnalyticsAndPersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	store, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	item, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "Pick visual direction",
		Ask: &AskSpec{
			Options: []AskOption{
				{Key: "a", Label: "Warm Paper"},
				{Key: "b", Label: "Darkroom"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	created, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind: ShareTargetAsk,
		TargetID:   item.ID,
		Mode:       ShareModeVote,
	})
	if err != nil {
		t.Fatalf("CreateShareLink: %v", err)
	}
	code := created.Link.ShortCode

	// 爬虫预览必须被跳过，不增加 PV/UV
	if _, err := store.RecordShareVisitDetailed(code, "WeChatURL/1.0", "bot-seed", "10.0.0.1"); err != nil {
		t.Fatalf("crawler visit: %v", err)
	}
	if a := store.GetShareLinkAnalytics(created.Link.ID); a.PV != 0 || a.UV != 0 {
		t.Fatalf("expected 0 PV/UV after crawler, got %+v", a)
	}

	// 同一个手机访客刷新 2 次 -> PV=2, UV=1
	iosUA := "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 MicroMessenger/8.0"
	if _, err := store.RecordShareVisitDetailed(code, iosUA, "visitor-1", "10.0.0.2"); err != nil {
		t.Fatalf("visit 1: %v", err)
	}
	now = now.Add(time.Minute)
	if _, err := store.RecordShareVisitDetailed(code, iosUA, "visitor-1", "10.0.0.2"); err != nil {
		t.Fatalf("visit 2: %v", err)
	}
	// 第二个桌面访客访问 1 次 -> PV=3, UV=2
	now = now.Add(time.Minute)
	macUA := "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"
	if _, err := store.RecordShareVisitDetailed(code, macUA, "visitor-2", "10.0.0.3"); err != nil {
		t.Fatalf("visit 3: %v", err)
	}

	// 1 人完成投票 -> 转化率 50%
	if _, err := store.SubmitShareVote(SubmitShareVoteRequest{
		ShareCode: code,
		VoterSeed: "visitor-1",
		OptionKey: "a",
		UserAgent: iosUA,
	}); err != nil {
		t.Fatalf("SubmitShareVote: %v", err)
	}

	ana := store.GetShareLinkAnalytics(created.Link.ID)
	if ana.PV != 3 || ana.UV != 2 || ana.VoteCount != 1 || ana.ConversionRate != 50 {
		t.Fatalf("unexpected analytics: %+v", ana)
	}
	if ana.MobileVisits != 2 || ana.DesktopVisits != 1 {
		t.Fatalf("unexpected device counts: mobile=%d desktop=%d", ana.MobileVisits, ana.DesktopVisits)
	}

	overview := store.GetShareCenterOverview()
	if overview.TotalPV != 3 || overview.TotalUV != 2 || overview.TotalVotes != 1 || overview.MobilePercent != 67 || overview.DesktopPercent != 33 {
		t.Fatalf("unexpected overview: %+v", overview)
	}

	_ = store.Close()

	// 重启后从 SQLite 恢复，PV/UV/设备分布应保持一致
	reloaded, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	defer func() { _ = reloaded.Close() }()

	ana2 := reloaded.GetShareLinkAnalytics(created.Link.ID)
	if ana2.PV != 3 || ana2.UV != 2 || ana2.MobileVisits != 2 || ana2.DesktopVisits != 1 {
		t.Fatalf("reloaded analytics mismatch: %+v", ana2)
	}
}

func TestShareCompareArtifactRenewAndBatchRevoke(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	store, err := NewStore(StoreOptions{
		DataDir: filepath.Join(t.TempDir(), "data"),
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	a1, err := store.CreateArtifact(CreateArtifactRequest{
		Title:   "Prototype A",
		Kind:    ArtifactKindHTML,
		RefType: RefInline,
		Content: "<h1>A</h1>",
	})
	if err != nil {
		t.Fatalf("CreateArtifact 1: %v", err)
	}
	a2, err := store.CreateArtifact(CreateArtifactRequest{
		Title:   "Prototype B",
		Kind:    ArtifactKindHTML,
		RefType: RefInline,
		Content: "<h1>B</h1>",
	})
	if err != nil {
		t.Fatalf("CreateArtifact 2: %v", err)
	}

	// 单产物只读分享
	artShare, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind: ShareTargetArtifact,
		TargetID:   a1.ID,
		TTLSeconds: 60,
	})
	if err != nil {
		t.Fatalf("create artifact share: %v", err)
	}
	if artShare.Link.Mode != ShareModeView {
		t.Fatalf("expected artifact share mode=view, got %s", artShare.Link.Mode)
	}

	// 对比快照要求至少 2 个有效产物
	if _, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind:         ShareTargetCompare,
		CompareArtifactIDs: []string{a1.ID},
	}); err == nil {
		t.Fatal("expected error for <2 compare artifacts")
	}

	cmpShare, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind:         ShareTargetCompare,
		Title:              "A vs B",
		CompareArtifactIDs: []string{a1.ID, a2.ID},
		TTLSeconds:         60,
	})
	if err != nil {
		t.Fatalf("create compare share: %v", err)
	}
	if cmpShare.Link.Mode != ShareModeView || len(cmpShare.Link.CompareArtifactIDs) != 2 {
		t.Fatalf("unexpected compare share: %+v", cmpShare.Link)
	}

	// 过期后一键续期恢复生效
	now = now.Add(2 * time.Minute)
	if reason := artShare.Link.InactiveReason(now); reason != "expired" {
		t.Fatalf("expected expired, got %q", reason)
	}
	ttl := 3600
	renewed, err := store.RenewShareLink(artShare.Link.ID, RenewShareLinkRequest{TTLSeconds: &ttl})
	if err != nil {
		t.Fatalf("RenewShareLink: %v", err)
	}
	if reason := renewed.InactiveReason(now); reason != "" {
		t.Fatalf("expected active after renew, got %q", reason)
	}

	// 批量吊销
	revoked, err := store.BatchRevokeShareLinks([]string{artShare.Link.ID, cmpShare.Link.ID})
	if err != nil {
		t.Fatalf("BatchRevokeShareLinks: %v", err)
	}
	if len(revoked) != 2 {
		t.Fatalf("expected 2 revoked, got %v", revoked)
	}
	// 已吊销链接不允许续期
	if _, err := store.RenewShareLink(artShare.Link.ID, RenewShareLinkRequest{TTLSeconds: &ttl}); err == nil {
		t.Fatal("expected error renewing revoked link")
	}
}

func TestModeShareDefaultsPersistence(t *testing.T) {
	t.Parallel()
	store, err := NewStore(StoreOptions{})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	initial := store.GetMode()
	if initial.ShareDefaults == nil {
		t.Fatal("expected default share_defaults to be populated")
	}
	if initial.ShareDefaults.ReadonlyMaxVisits != 0 || initial.ShareDefaults.ReadonlyTTLSeconds != 365*24*3600 {
		t.Fatalf("unexpected readonly defaults: %+v", initial.ShareDefaults)
	}
	if initial.ShareDefaults.InteractiveTTLSeconds != 7*24*3600 || initial.ShareDefaults.InteractiveMaxVisits != 0 {
		t.Fatalf("unexpected interactive defaults: %+v", initial.ShareDefaults)
	}

	// 显式设置 0（永久/不限）与 false 时必须原样保留，且负数自动归零
	custom := initial.Clone()
	custom.ShareDefaults = &ShareDefaultsConfig{
		UsePasscode:           true,
		InteractiveTTLSeconds: 86400,
		InteractiveMaxVisits:  -5,
		ReadonlyTTLSeconds:    0,
		ReadonlyMaxVisits:     0,
		OneTimeLock:           false,
		DelegateDecision:      true,
		ShowResultsBeforeVote: true,
		IncludeDecision:       false,
		SignoffLabel:          "  客户验收  ",
	}
	updated, err := store.SetMode(custom)
	if err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	sd := updated.ShareDefaults
	if sd == nil || !sd.UsePasscode || sd.InteractiveMaxVisits != 0 || sd.ReadonlyTTLSeconds != 0 || sd.OneTimeLock || sd.IncludeDecision || sd.SignoffLabel != "客户验收" {
		t.Fatalf("unexpected saved share_defaults: %+v", sd)
	}

	// 兼容旧客户端：PUT /api/mode 未携带 share_defaults 时保留现有服务端配置
	legacy := updated.Clone()
	legacy.ShareDefaults = nil
	preserved, err := store.SetMode(legacy)
	if err != nil {
		t.Fatalf("SetMode legacy: %v", err)
	}
	if preserved.ShareDefaults == nil || !preserved.ShareDefaults.UsePasscode || preserved.ShareDefaults.SignoffLabel != "客户验收" {
		t.Fatalf("expected legacy update to preserve share_defaults, got %+v", preserved.ShareDefaults)
	}
}

func TestLimitedVisitFollowupExpires(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	s, err := NewStore(StoreOptions{DataDir: t.TempDir(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	res, err := s.CreateShareLink(CreateShareLinkRequest{TargetKind: ShareTargetTask, TargetID: "demo", MaxVisits: 1})
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.RecordShareVisitDetailed(res.Link.ShortCode, "Browser", "visitor", "")
	if err != nil {
		t.Fatal(err)
	}
	if s.ShareFollowupReason(link, "visitor") != "" || s.ShareFollowupReason(link, "other") == "" {
		t.Fatal("unexpected visitor scope")
	}
	now = now.Add(15 * time.Minute)
	if s.ShareFollowupReason(link, "visitor") == "" {
		t.Fatal("expired follow-up was accepted")
	}
}
