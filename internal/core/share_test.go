package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSharePasscodeAndCrawlerHelpers(t *testing.T) {
	t.Parallel()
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

func TestCreateShareLinkReadonlyEnforcement(t *testing.T) {
	t.Parallel()
	store, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	// 1. Task 分享即使请求 vote / signoff 也必须收敛为只读 view
	for _, requested := range []ShareMode{ShareModeVote, ShareModeSignoff, ""} {
		res, createErr := store.CreateShareLink(CreateShareLinkRequest{
			TargetKind: ShareTargetTask,
			TargetID:   "task-demo-1",
			Mode:       requested,
		})
		if createErr != nil {
			t.Fatalf("CreateShareLink task (%q): %v", requested, createErr)
		}
		if res.Link.Mode != ShareModeView {
			t.Fatalf("task share mode(%q) = %q, want %q", requested, res.Link.Mode, ShareModeView)
		}
	}

	// 2. 纯自由文本 / 单选项 Ask 强制只读
	freeTextItem, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "请补充背景说明",
		Ask:   &AskSpec{AllowFreeText: true},
	})
	if err != nil {
		t.Fatalf("CreateItem freeText: %v", err)
	}
	singleOptItem, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "仅单个确认项",
		Ask: &AskSpec{
			Options: []AskOption{{Key: "ok", Label: "知道了"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem singleOpt: %v", err)
	}
	for _, itemID := range []string{freeTextItem.ID, singleOptItem.ID} {
		for _, requested := range []ShareMode{ShareModeVote, ShareModeSignoff, ""} {
			res, createErr := store.CreateShareLink(CreateShareLinkRequest{
				TargetKind: ShareTargetAsk,
				TargetID:   itemID,
				Mode:       requested,
			})
			if createErr != nil {
				t.Fatalf("CreateShareLink non-choice %s (%q): %v", itemID, requested, createErr)
			}
			if res.Link.Mode != ShareModeView {
				t.Fatalf("non-choice ask %s mode(%q) = %q, want view", itemID, requested, res.Link.Mode)
			}
		}
	}

	// 3. 多题中任一题包含 >= 2 选项时允许 vote / signoff；终态后强制回退为 view
	multiQItem, err := store.CreateItem(CreateItemRequest{
		Kind:  KindAsk,
		Title: "多题选型",
		Ask: &AskSpec{
			Questions: []AskQuestion{
				{ID: "q1", Question: "补充说明", AllowFreeText: true},
				{ID: "q2", Question: "视觉方向", Options: []AskOption{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateItem multiQ: %v", err)
	}
	voteRes, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind: ShareTargetAsk,
		TargetID:   multiQItem.ID,
		Mode:       ShareModeSignoff,
	})
	if err != nil {
		t.Fatalf("CreateShareLink multiQ signoff: %v", err)
	}
	if voteRes.Link.Mode != ShareModeSignoff {
		t.Fatalf("pending multiQ signoff mode = %q, want signoff", voteRes.Link.Mode)
	}

	if _, err := store.SubmitFeedback(multiQItem.ID, Feedback{
		Decision:   StatusApproved,
		AnsweredBy: "owner",
	}); err != nil {
		t.Fatalf("SubmitFeedback: %v", err)
	}
	terminalRes, err := store.CreateShareLink(CreateShareLinkRequest{
		TargetKind: ShareTargetAsk,
		TargetID:   multiQItem.ID,
		Mode:       ShareModeVote,
	})
	if err != nil {
		t.Fatalf("CreateShareLink terminal ask: %v", err)
	}
	if terminalRes.Link.Mode != ShareModeView {
		t.Fatalf("terminal ask vote mode = %q, want view", terminalRes.Link.Mode)
	}
}

func TestShareOwnerAfterRestartAndBoundVote(t *testing.T) {
	t.Parallel()
	opts := StoreOptions{DataDir: t.TempDir()}
	store, err := NewStore(opts)
	if err != nil {
		t.Fatal(err)
	}
	create := func(owner string) *Item {
		t.Helper()
		item, err := store.CreateItem(CreateItemRequest{
			Kind: KindAsk, Title: "Pick", OwnerUserID: owner,
			Ask: &AskSpec{Options: []AskOption{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	a, b := create("alice"), create("bob")
	link, err := store.CreateShareLink(CreateShareLinkRequest{TargetID: a.ID, OwnerUserID: a.OwnerUserID, Mode: ShareModeSignoff, DelegateDecision: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = NewStore(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	loaded, ok := store.GetShareLinkByCode(link.Link.ShortCode)
	if !ok || loaded.OwnerUserID != a.OwnerUserID {
		t.Fatal("lost share owner")
	}
	vote := SubmitShareVoteRequest{ShareCode: loaded.ShortCode, ItemID: b.ID, VoterSeed: "guest", OptionKey: "a"}
	if _, err := store.SubmitShareVote(vote); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("wrong target: %v", err)
	}
	if item, _ := store.GetItem(b.ID); item.Status != StatusPending || len(store.ListShareVotesByShareID(loaded.ID)) > 0 {
		t.Fatal("wrong target changed state")
	}
	vote.ItemID = ""
	if res, err := store.SubmitShareVote(vote); err != nil || !res.DelegatedToAgent {
		t.Fatalf("valid vote: %v", err)
	}
}
