package core

import (
	"testing"
	"time"
)

func TestQuietHoursActiveAndSuppression(t *testing.T) {
	t.Parallel()
	qh := QuietHoursConfig{
		Enabled:      true,
		Start:        "23:00",
		End:          "08:00",
		Timezone:     "UTC",
		AllowUrgent:  true,
		SummaryOnEnd: true,
	}
	if err := ValidateQuietHoursConfig(qh); err != nil {
		t.Fatalf("ValidateQuietHoursConfig unexpected err: %v", err)
	}

	at2330 := time.Date(2026, 12, 22, 23, 30, 0, 0, time.UTC)
	at0759 := time.Date(2026, 12, 23, 7, 59, 0, 0, time.UTC)
	at0800 := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	at1400 := time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)

	if !qh.IsActiveAt(at2330) {
		t.Fatal("expected 23:30 to be inside overnight quiet hours")
	}
	if !qh.IsActiveAt(at0759) {
		t.Fatal("expected 07:59 to be inside overnight quiet hours")
	}
	if qh.IsActiveAt(at0800) {
		t.Fatal("expected 08:00 end boundary to be outside quiet hours")
	}
	if qh.IsActiveAt(at1400) {
		t.Fatal("expected 14:00 to be outside quiet hours")
	}

	if !qh.ShouldSuppressNotice(NoticeInfo, at2330) {
		t.Fatal("expected info notice to be suppressed during quiet hours")
	}
	if qh.ShouldSuppressNotice(NoticeError, at2330) {
		t.Fatal("expected error notice to bypass quiet hours when allow_urgent=true")
	}

	qhNoBypass := qh
	qhNoBypass.AllowUrgent = false
	if !qhNoBypass.ShouldSuppressNotice(NoticeError, at2330) {
		t.Fatal("expected error notice to be suppressed when allow_urgent=false")
	}

	normalItem := &Item{Priority: PriorityNormal}
	urgentItem := &Item{Priority: PriorityUrgent}
	escalatedItem := &Item{Priority: PriorityNormal, Escalated: true}
	if !qh.ShouldSuppressItem(normalItem, at2330) {
		t.Fatal("expected normal item to be suppressed during quiet hours")
	}
	if qh.ShouldSuppressItem(urgentItem, at2330) {
		t.Fatal("expected urgent item to bypass quiet hours")
	}
	if qh.ShouldSuppressItem(escalatedItem, at2330) {
		t.Fatal("expected escalated item to bypass quiet hours")
	}

	// 同日区间测试（12:00-14:00）
	lunch := QuietHoursConfig{Enabled: true, Start: "12:00", End: "14:00", Timezone: "UTC"}
	if !lunch.IsActiveAt(time.Date(2026, 12, 22, 12, 30, 0, 0, time.UTC)) {
		t.Fatal("expected 12:30 inside daytime quiet hours")
	}
	if lunch.IsActiveAt(time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)) {
		t.Fatal("expected 14:00 outside daytime quiet hours")
	}

	// 非法输入校验
	if err := ValidateQuietHoursConfig(QuietHoursConfig{Enabled: true, Start: "25:00", End: "08:00"}); err == nil {
		t.Fatal("expected error for invalid start clock")
	}
	if err := ValidateQuietHoursConfig(QuietHoursConfig{Enabled: true, Start: "23:00", End: "23:00"}); err == nil {
		t.Fatal("expected error for identical start/end when enabled")
	}
	if err := ValidateQuietHoursConfig(QuietHoursConfig{Enabled: true, Start: "23:00", End: "08:00", Timezone: "Mars/Olympus"}); err == nil {
		t.Fatal("expected error for invalid timezone")
	}
}

func TestStoreNoticePersistenceFoldingCooldownAndQuietHours(t *testing.T) {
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

	evCh, unsub := store.Bus().Subscribe(32)
	defer unsub()

	// 1. 显式 dedupe_key：首次创建 -> 30s 内折叠（冷却期抑制弹窗）-> 90s 后再折叠（解除冷却恢复弹窗）
	n1, err := store.CreateNotice(CreateNoticeRequest{
		Title:     "CI 构建失败",
		Body:      "run #1",
		Level:     NoticeWarn,
		Project:   "askify",
		Source:    "ci",
		DedupeKey: "ci:askify:main",
	})
	if err != nil {
		t.Fatalf("CreateNotice #1: %v", err)
	}
	if n1.OccurrenceCount != 1 || n1.Read {
		t.Fatalf("unexpected initial notice: %+v", n1)
	}
	ev1 := <-evCh
	if ev1.Type != EventNoticeCreated || ev1.SuppressAlert || ev1.NoticeUnreadCount == nil || *ev1.NoticeUnreadCount != 1 {
		t.Fatalf("unexpected ev1: %+v", ev1)
	}

	// 先标为已读，确认折叠后会重新唤醒为未读
	if _, unread, err := store.MarkNoticeRead(n1.ID, true); err != nil || unread != 0 {
		t.Fatalf("MarkNoticeRead failed: unread=%d err=%v", unread, err)
	}
	evRead := <-evCh
	if evRead.Type != EventNoticeRead || evRead.NoticeUnreadCount == nil || *evRead.NoticeUnreadCount != 0 {
		t.Fatalf("unexpected evRead: %+v", evRead)
	}

	// 30 秒后同 dedupe_key 到来：应折叠为 occurrence_count=2，标回未读，且 suppress_alert=true（60s 冷却）
	now = now.Add(30 * time.Second)
	n2, err := store.CreateNotice(CreateNoticeRequest{
		Title:     "CI 构建失败",
		Body:      "run #2",
		Level:     NoticeWarn,
		Project:   "askify",
		Source:    "ci",
		DedupeKey: "ci:askify:main",
	})
	if err != nil {
		t.Fatalf("CreateNotice #2: %v", err)
	}
	if n2.ID != n1.ID || n2.OccurrenceCount != 2 || n2.Body != "run #2" || n2.Read {
		t.Fatalf("expected folded notice, got: %+v", n2)
	}
	ev2 := <-evCh
	if ev2.Type != EventNoticeUpdated || !ev2.SuppressAlert || ev2.NoticeUnreadCount == nil || *ev2.NoticeUnreadCount != 1 {
		t.Fatalf("expected suppressed updated event, got: %+v", ev2)
	}

	// 再过 65 秒（距首次提醒已 95s > 60s）：应继续折叠为 count=3 且恢复正常弹窗（suppress_alert=false）
	now = now.Add(65 * time.Second)
	n3, err := store.CreateNotice(CreateNoticeRequest{
		Title:     "CI 构建失败",
		Body:      "run #3",
		Level:     NoticeWarn,
		Project:   "askify",
		Source:    "ci",
		DedupeKey: "ci:askify:main",
	})
	if err != nil {
		t.Fatalf("CreateNotice #3: %v", err)
	}
	if n3.ID != n1.ID || n3.OccurrenceCount != 3 {
		t.Fatalf("expected occurrence_count=3, got: %+v", n3)
	}
	ev3 := <-evCh
	if ev3.Type != EventNoticeUpdated || ev3.SuppressAlert {
		t.Fatalf("expected non-suppressed updated event after cooldown, got: %+v", ev3)
	}

	// 2. 未传 dedupe_key 时：10 分钟内同 (source, project, title) 自动折叠；超过 10 分钟另起新条
	a1, err := store.CreateNotice(CreateNoticeRequest{
		Title:   "同步完成",
		Body:    "batch 1",
		Project: "askify",
		Source:  "cli",
	})
	if err != nil {
		t.Fatalf("CreateNotice auto #1: %v", err)
	}
	<-evCh

	now = now.Add(5 * time.Minute)
	a2, err := store.CreateNotice(CreateNoticeRequest{
		Title:   "同步完成",
		Body:    "batch 2",
		Project: "askify",
		Source:  "cli",
	})
	if err != nil {
		t.Fatalf("CreateNotice auto #2: %v", err)
	}
	<-evCh
	if a2.ID != a1.ID || a2.OccurrenceCount != 2 {
		t.Fatalf("expected auto-fold within 10m, got a1=%s a2=%s count=%d", a1.ID, a2.ID, a2.OccurrenceCount)
	}

	now = now.Add(11 * time.Minute)
	a3, err := store.CreateNotice(CreateNoticeRequest{
		Title:   "同步完成",
		Body:    "batch 3",
		Project: "askify",
		Source:  "cli",
	})
	if err != nil {
		t.Fatalf("CreateNotice auto #3: %v", err)
	}
	<-evCh
	if a3.ID == a1.ID || a3.OccurrenceCount != 1 {
		t.Fatalf("expected new notice after 10m window, got a1=%s a3=%s count=%d", a1.ID, a3.ID, a3.OccurrenceCount)
	}

	// 3. 免打扰时段验证：开启 23:00-08:00 UTC，推进时钟至 23:15 UTC
	mode := store.GetMode()
	mode.QuietHours = QuietHoursConfig{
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
	<-evCh // mode.changed

	now = time.Date(2026, 12, 22, 23, 15, 0, 0, time.UTC)
	quietNotice, err := store.CreateNotice(CreateNoticeRequest{
		Title: "夜间巡检完成",
		Level: NoticeInfo,
	})
	if err != nil {
		t.Fatalf("CreateNotice quiet: %v", err)
	}
	if !quietNotice.Deferred {
		t.Fatal("expected quiet-hour info notice to be marked deferred=true")
	}
	evQuiet := <-evCh
	if !evQuiet.SuppressAlert {
		t.Fatal("expected quiet-hour info notice event to set suppress_alert=true")
	}

	urgentNotice, err := store.CreateNotice(CreateNoticeRequest{
		Title: "线上服务宕机",
		Level: NoticeError,
	})
	if err != nil {
		t.Fatalf("CreateNotice urgent during quiet: %v", err)
	}
	if urgentNotice.Deferred {
		t.Fatal("expected error notice with allow_urgent=true not to be deferred")
	}
	evUrgent := <-evCh
	if evUrgent.SuppressAlert {
		t.Fatal("expected error notice with allow_urgent=true not to suppress alert")
	}

	// 4. 关闭并重启 Store，验证 SQLite 完整持久化恢复、过滤分页与全部已读/清理
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	reopened, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("reopen NewStore: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	res := reopened.QueryNotices(NoticeListFilter{Limit: 10})
	if res.Total != 5 || res.UnreadCount != 5 {
		t.Fatalf("expected 5 persisted unread notices after restart, got total=%d unread=%d", res.Total, res.UnreadCount)
	}
	errOnly := reopened.QueryNotices(NoticeListFilter{Level: NoticeError, Query: "宕机"})
	if errOnly.Total != 1 || errOnly.Notices[0].ID != urgentNotice.ID {
		t.Fatalf("unexpected filtered query result: %+v", errOnly)
	}

	changed, unread, err := reopened.MarkAllNoticesRead(NoticeListFilter{Level: NoticeWarn})
	if err != nil || changed != 1 || unread != 4 {
		t.Fatalf("MarkAllNoticesRead(warn) unexpected: changed=%d unread=%d err=%v", changed, unread, err)
	}
	removed, unread, err := reopened.ClearNotices(true)
	if err != nil || removed != 1 || unread != 4 {
		t.Fatalf("ClearNotices(readOnly) unexpected: removed=%d unread=%d err=%v", removed, unread, err)
	}
}

func TestReadyNoticeDigestsArePerOwner(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 23, 30, 0, 0, time.UTC)
	s, err := NewStore(StoreOptions{DataDir: t.TempDir(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for owner, end := range map[string]string{"alice": "08:00", "bob": "09:00"} {
		mode := DefaultModeConfig()
		mode.QuietHours = QuietHoursConfig{Enabled: true, Start: "23:00", End: end, Timezone: "UTC", SummaryOnEnd: true}
		if _, err := s.SetModeForUser(owner, mode, false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateNotice(CreateNoticeRequest{Title: "night", OwnerUserID: owner}); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.ConsumeReadyNoticeDigests(now); len(got) != 0 {
		t.Fatal("early digest")
	}
	for i, owner := range []string{"alice", "bob"} {
		at := now.Add(time.Duration(9+i) * time.Hour)
		got := s.ConsumeReadyNoticeDigests(at)
		if len(got) != 1 || len(got[owner]) != 1 || got[owner][0].OwnerUserID != owner {
			t.Fatalf("wrong digest for %s: %v", owner, got)
		}
		if len(s.ConsumeReadyNoticeDigests(at)) != 0 {
			t.Fatal("duplicate digest")
		}
	}
}
