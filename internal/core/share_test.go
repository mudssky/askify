package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSharePasscodeAndCrawlerHelpers(t *testing.T) {
	for range 50 {
		code := GenerateSharePasscode(4)
		if len(code) != 4 {
			t.Fatalf("expected 4-char passcode, got %q", code)
		}
		if strings.ContainsAny(code, "01oOilI") {
			t.Fatalf("passcode %q contains ambiguous character", code)
		}
	}

	if !IsLinkPreviewCrawler("Mozilla/5.0 (compatible; DingTalkBot/1.0)") {
		t.Fatal("expected DingTalkBot to be recognized as preview crawler")
	}
	if IsLinkPreviewCrawler("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Mobile MicroMessenger/8.0") {
		t.Fatal("expected real iOS WeChat user agent NOT to be treated as crawler")
	}
	if got := SummarizeUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Mobile MicroMessenger/8.0"); got != "iOS WeChat" {
		t.Fatalf("SummarizeUserAgent = %q, want iOS WeChat", got)
	}
}

func TestShareVotingIsolationRevoteSignoffAndDeviceAliasPersistence(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	store, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	it, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "官网首屏选型",
		Ask: &AskSpec{
			Options: []AskOption{
				{Key: "s1", Label: "方案 S1"},
				{Key: "s2", Label: "方案 S2"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	// 1. 创建带自动提取码的普通投票链接
	res, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind:   ShareTargetAsk,
		TargetID:     it.ID,
		Mode:         ShareModeVote,
		AutoPasscode: true,
		MaxVisits:    5,
		TTLSeconds:   3600,
	})
	if err != nil {
		t.Fatalf("CreateShareLink: %v", err)
	}
	if !res.Link.HasPasscode || len(res.Passcode) != 4 {
		t.Fatalf("expected auto 4-char passcode, got has=%v code=%q", res.Link.HasPasscode, res.Passcode)
	}
	if !VerifySharePasscode(res.Link, strings.ToUpper(res.Passcode)) {
		t.Fatal("expected case-insensitive passcode verification to succeed")
	}
	if VerifySharePasscode(res.Link, "zzzz") && !strings.EqualFold(res.Passcode, "zzzz") {
		t.Fatal("expected wrong passcode to fail")
	}

	// 爬虫预览不消耗访问次数，真实访客消耗 1 次
	if _, err := store.RecordShareVisit(res.Link.ShortCode, "Slackbot-LinkExpanding 1.0"); err != nil {
		t.Fatalf("crawler visit: %v", err)
	}
	afterCrawler, _ := store.GetShareLinkByCode(res.Link.ShortCode)
	if afterCrawler.VisitCount != 0 {
		t.Fatalf("crawler should not increment visit count, got %d", afterCrawler.VisitCount)
	}
	if _, err := store.RecordShareVisit(res.Link.ShortCode, "Mozilla/5.0 Chrome/130.0"); err != nil {
		t.Fatalf("human visit: %v", err)
	}
	afterHuman, _ := store.GetShareLinkByCode(res.Link.ShortCode)
	if afterHuman.VisitCount != 1 {
		t.Fatalf("expected visit count 1, got %d", afterHuman.VisitCount)
	}

	// 2. 访客投票与改票覆盖，且绝不触碰原 Ask 的 pending 状态
	v1, err := store.SubmitShareVote(SubmitShareVoteRequest{
		ShareCode:  res.Link.ShortCode,
		VoterSeed:  "cookie-alice",
		DeviceFP:   "fp-alice-mac",
		VoterLabel: "小陈",
		OptionKey:  "s1",
		Note:       "暖纸好看",
		UserAgent:  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari/605.1.15",
	})
	if err != nil {
		t.Fatalf("SubmitShareVote v1: %v", err)
	}
	if v1.UpdatedExisting || v1.DelegatedToAgent {
		t.Fatalf("unexpected v1 flags: %+v", v1)
	}

	// 同一访客改票为 s2：总票数保持 1，不重复计数
	v1Revote, err := store.SubmitShareVote(SubmitShareVoteRequest{
		ShareCode: res.Link.ShortCode,
		VoterSeed: "cookie-alice",
		DeviceFP:  "fp-alice-mac",
		OptionKey: "s2",
		Note:      "改投 S2",
	})
	if err != nil {
		t.Fatalf("SubmitShareVote revote: %v", err)
	}
	if !v1Revote.UpdatedExisting || v1Revote.Summary.TotalVotes != 1 {
		t.Fatalf("expected overwrite revote with total=1, got updated=%v total=%d", v1Revote.UpdatedExisting, v1Revote.Summary.TotalVotes)
	}
	if curItem, _ := store.GetItem(it.ID); curItem.Status != StatusPending {
		t.Fatalf("normal vote MUST NOT mutate real Ask status, got %s", curItem.Status)
	}

	// 3. 标记匿名设备别名并验证跨重加载持久化
	alias, err := store.UpsertVoterDeviceAlias(v1.Vote.DeviceFPHash, "陈产品 · Mac", "设计评审", "macOS Safari")
	if err != nil || alias == nil || alias.Alias != "陈产品 · Mac" {
		t.Fatalf("UpsertVoterDeviceAlias failed: alias=%+v err=%v", alias, err)
	}
	votes := store.ListItemShareVotes(it.ID)
	if len(votes) != 1 || votes[0].DeviceAlias != "陈产品 · Mac" {
		t.Fatalf("expected enriched device alias on vote list, got %+v", votes)
	}

	// 4. 创建免密一次性拍板链接 + 显式让渡选择权
	oneTime := true
	signoffRes, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind:       ShareTargetAsk,
		TargetID:         it.ID,
		Mode:             ShareModeSignoff,
		SignoffLabel:     "产品确认",
		OneTimeLock:      &oneTime,
		DelegateDecision: true,
	})
	if err != nil {
		t.Fatalf("CreateShareLink signoff: %v", err)
	}
	if signoffRes.Link.HasPasscode {
		t.Fatal("expected password-free signoff link by default")
	}

	signoffVote, err := store.SubmitShareVote(SubmitShareVoteRequest{
		ShareCode:  signoffRes.Link.ShortCode,
		VoterSeed:  "cookie-pm",
		DeviceFP:   "fp-pm-iphone",
		VoterLabel: "阿琳",
		OptionKey:  "s1",
		Note:       "定 S1 推进",
		UserAgent:  "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) MicroMessenger/8.0",
	})
	if err != nil {
		t.Fatalf("SubmitShareVote signoff: %v", err)
	}
	if !signoffVote.LinkLocked || !signoffVote.DelegatedToAgent {
		t.Fatalf("expected one-time lock & delegated wakeup, got %+v", signoffVote)
	}
	if curItem, _ := store.GetItem(it.ID); curItem.Status != StatusAnswered || curItem.Feedback == nil || !strings.HasPrefix(curItem.Feedback.AnsweredBy, "share_signoff:") {
		t.Fatalf("expected delegated signoff to answer real Ask, got status=%s fb=%+v", curItem.Status, curItem.Feedback)
	}

	// 一次性拍板锁定后，二次提交必须被拒绝
	if _, err := store.SubmitShareVote(SubmitShareVoteRequest{
		ShareCode: signoffRes.Link.ShortCode,
		VoterSeed: "cookie-other",
		OptionKey: "s2",
	}); !errors.Is(err, ErrShareInactive) {
		t.Fatalf("expected ErrShareInactive after one-time lock, got %v", err)
	}

	// 5. 关闭并重启 Store 验证 SQLite 持久化与别名关联完整保留
	if err := store.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}
	store2, err := NewStore(StoreOptions{
		DataDir: dir,
		Now:     func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewStore reload: %v", err)
	}
	t.Cleanup(func() { _ = store2.Close() })

	reloadedVotes := store2.ListItemShareVotes(it.ID)
	if len(reloadedVotes) != 2 {
		t.Fatalf("expected 2 persisted votes after reload, got %d", len(reloadedVotes))
	}
	reloadedSummary := store2.GetItemShareSummary(it.ID)
	if reloadedSummary.LatestSignoff == nil || reloadedSummary.LatestSignoff.SignoffLabel != "产品确认" {
		t.Fatalf("expected persisted signoff summary after reload, got %+v", reloadedSummary.LatestSignoff)
	}
	if !store2.VerifySharePassCookie(res.Link, store.SignSharePassCookie(res.Link)) {
		t.Fatal("expected HMAC pass cookie to remain valid across restart via persisted instance salt")
	}
}
