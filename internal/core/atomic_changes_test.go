package core

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newAtomicTestStore(t *testing.T) (*Store, *SQLiteRepository) {
	t.Helper()
	s, err := NewStore(StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	repo, ok := s.repo.(*SQLiteRepository)
	if !ok {
		t.Fatal("expected SQLite")
	}
	return s, repo
}

func TestAtomicShareSignoff(t *testing.T) {
	t.Parallel()
	s, repo := newAtomicTestStore(t)
	item, err := s.CreateItem(CreateItemRequest{Kind: KindAsk, Title: "Pick", Ask: &AskSpec{Options: []AskOption{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}}}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.CreateShareLink(CreateShareLinkRequest{TargetID: item.ID, Mode: ShareModeSignoff, DelegateDecision: true})
	if err != nil {
		t.Fatal(err)
	}
	code := result.Link.ShortCode
	submit := func(i int) error {
		_, err := s.SubmitShareVote(SubmitShareVoteRequest{ShareCode: code, VoterSeed: strconv.Itoa(i), OptionKey: "a"})
		return err
	}
	// 在写入投票与锁后让条目落盘失败，检查三个对象都回到原状态。
	if _, err := repo.db.Exec("CREATE TRIGGER fail_decision BEFORE UPDATE ON items BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	if err := submit(0); err == nil {
		t.Fatal("expected write failure")
	}
	if _, err := repo.db.Exec("DROP TRIGGER fail_decision"); err != nil {
		t.Fatal(err)
	}
	if votes, err := repo.LoadAllShareVotes(); err != nil || len(votes) != 0 {
		t.Fatalf("partial vote: %v %v", votes, err)
	}
	if links, err := repo.LoadAllShareLinks(); err != nil || len(links) != 1 || links[0].LockedAt != nil {
		t.Fatalf("partial lock: %v %v", links, err)
	}
	if it, _ := s.GetItem(item.ID); it.Status != StatusPending {
		t.Fatal("premature decision")
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			if err := submit(i); err == nil {
				wins.Add(1)
			} else if !errors.Is(err, ErrShareInactive) {
				t.Errorf("submit: %v", err)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 || len(s.ListItemShareVotes(item.ID)) != 1 {
		t.Fatalf("wins: %d", wins.Load())
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if got, err := s.Wait(ctx, item.ID); err != nil || got.Status != StatusAnswered || got.Feedback.AnsweredBy == "" {
		t.Fatalf("missing receipt: %v", err)
	}
}

func TestConcurrentVisitsPreserveRevocation(t *testing.T) {
	t.Parallel()
	s, _ := newAtomicTestStore(t)
	res, err := s.CreateShareLink(CreateShareLinkRequest{TargetKind: ShareTargetTask, TargetID: "task"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var count atomic.Int32
	for i := range 32 {
		wg.Go(func() {
			if _, err := s.RecordShareVisitDetailed(res.Link.ShortCode, "Browser", strconv.Itoa(i), ""); err == nil {
				count.Add(1)
			} else if !errors.Is(err, ErrShareInactive) {
				t.Error(err)
			}
		})
		if i == 15 {
			wg.Go(func() {
				if _, err := s.RevokeShareLink(res.Link.ID); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	current, _ := s.GetShareLinkByID(res.Link.ID)
	if current.RevokedAt == nil || current.VisitCount != int(count.Load()) {
		t.Fatalf("revoked=%v visits=%d successes=%d", current.RevokedAt, current.VisitCount, count.Load())
	}
}

func TestCollectItemsRollback(t *testing.T) {
	t.Parallel()
	s, repo := newAtomicTestStore(t)
	for _, title := range []string{"first", "second"} {
		item, err := s.CreateItem(CreateItemRequest{Kind: KindAsk, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SubmitFeedback(item.ID, Feedback{Decision: StatusAnswered}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.db.Exec("CREATE TRIGGER fail_collect BEFORE UPDATE ON items WHEN NEW.title='second' BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CollectItems(ListFilter{}, true); err == nil {
		t.Fatal("expected write failure")
	}
	if _, err := repo.db.Exec("DROP TRIGGER fail_collect"); err != nil {
		t.Fatal(err)
	}
	items, err := repo.LoadAll()
	if err != nil || len(items) != 2 || items[0].CollectedAt != nil || items[1].CollectedAt != nil {
		t.Fatalf("partial collect: %v", err)
	}
	if again, err := s.CollectItems(ListFilter{}, true); err != nil || len(again) != 2 {
		t.Fatalf("retry: %v", err)
	}
}

func TestAskTimeoutRetryAndPause(t *testing.T) {
	t.Parallel()
	s, repo := newAtomicTestStore(t)
	s.timeoutRetryBase = 20 * time.Millisecond
	if _, err := repo.db.Exec("CREATE TRIGGER fail_timeout BEFORE UPDATE ON items WHEN NEW.status = 'timeout_auto' BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range 2 {
		item, err := s.CreateItem(CreateItemRequest{Kind: KindAsk, Title: "Pick", Ask: &AskSpec{TimeoutSeconds: 3600, OnTimeout: AskOnTimeoutAutoFirst, Options: []AskOption{{Key: "a", Label: "A"}}}})
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.cancelAskTimeoutLocked(item.ID)
		s.mu.Unlock()
		s.executeAskTimeout(item.ID, *item.Ask.AutoDecideAt, 0)
		ids = append(ids, item.ID)
	}
	// 在解除失败注入前先暂停 ids[1]，消除高并发下重试定时器抢跑的竞态窗口。
	if _, err := s.PauseItemTimeout(ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.Exec("DROP TRIGGER fail_timeout"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if done, err := s.Wait(ctx, ids[0]); err != nil || done.Status != StatusTimeoutAuto {
		t.Fatalf("timeout retry: %v", err)
	}
	if pending, _ := s.GetItem(ids[1]); pending.Status != StatusPending || !pending.Ask.TimeoutPaused {
		t.Fatal("retry ignored pause")
	}
}

func TestSnapshotRejectsStaleRevision(t *testing.T) {
	t.Parallel()
	s, _ := newAtomicTestStore(t)
	a, err := s.CreateArtifact(CreateArtifactRequest{Title: "note", RefType: RefPath, Ref: "old.txt"})
	if err != nil {
		t.Fatal(err)
	}
	newer, err := s.ReplaceArtifactContent(a.ID, ReplaceArtifactContentRequest{RefType: RefPath, Ref: a.Ref})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConvertArtifactToBlob(a, "old-blob", "old.txt", "text/plain", 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale snapshot: %v", err)
	}
	if got, _ := s.GetStandaloneArtifact(a.ID); got.Ref != newer.Ref || got.Revision != newer.Revision {
		t.Fatal("newer content lost")
	}
}
