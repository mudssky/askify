package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrAlreadyDecided 表示目标条目已处于终态，不能重复提交初次决策。
var ErrAlreadyDecided = errors.New("item already decided")

// StoreOptions 配置 Store 的持久化后端、初始模式与可选回调。
type StoreOptions struct {
	DataDir    string
	Repository Repository
	Mode       ModeConfig
	Notifier   Notifier
	OnModeSave func(ModeConfig) error
	Now        func() time.Time
}

// Store 是 askify 唯一的写盘与状态真源：
// - 通过 Repository 接口持久化（V1.0 默认内置纯 Go SQLite WAL + FTS5，保留未来扩展 PostgreSQL 的口子）；
// - 维护内存状态机、每条目的等待广播通道与 SSE EventBus；
// - 写操作先落盘再更新内存并广播，保证重启后历史完整可回看。
type Store struct {
	mu               sync.RWMutex
	repo             Repository
	ownsRepo         bool
	items            map[string]*Item
	artifacts        map[string]*StandaloneArtifact
	waiters          map[string]chan struct{}
	timeoutTimers    map[string]*time.Timer
	seqByDay         map[string]int
	artifactSeqByDay map[string]int
	notices          []*Notice
	noticeSeq        int64
	mode             ModeConfig
	bus              *EventBus
	notifier         Notifier
	onModeSave       func(ModeConfig) error
	now              func() time.Time
	closed           bool
}

// NewStore 初始化持久化仓库（默认 SQLite）并加载全部历史记录。
func NewStore(opts StoreOptions) (*Store, error) {
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}

	repo := opts.Repository
	ownsRepo := false
	if repo == nil {
		if err := os.MkdirAll(dataDir, 0o700); err != nil {
			return nil, fmt.Errorf("create data dir %s: %w", dataDir, err)
		}
		sqliteRepo, err := NewSQLiteRepository(filepath.Join(dataDir, DBFileName))
		if err != nil {
			return nil, err
		}
		repo = sqliteRepo
		ownsRepo = true
	}

	mode := opts.Mode
	if !mode.DefaultMode.IsValid() {
		mode = DefaultModeConfig()
	}
	if mode.AutoReply == "" {
		mode.AutoReply = DefaultModeConfig().AutoReply
	}
	if mode.ProjectModes == nil {
		mode.ProjectModes = map[string]RoutingMode{}
	}
	if !mode.Queue.Order.IsValid() {
		mode.Queue = DefaultQueueConfig()
	}
	if mode.Queue.ProjectPriorities == nil {
		mode.Queue.ProjectPriorities = map[string]ItemPriority{}
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	s := &Store{
		repo:             repo,
		ownsRepo:         ownsRepo,
		items:            make(map[string]*Item),
		artifacts:        make(map[string]*StandaloneArtifact),
		waiters:          make(map[string]chan struct{}),
		timeoutTimers:    make(map[string]*time.Timer),
		seqByDay:         make(map[string]int),
		artifactSeqByDay: make(map[string]int),
		mode:             mode.Clone(),
		bus:              NewEventBus(),
		notifier:         opts.Notifier,
		onModeSave:       opts.OnModeSave,
		now:              nowFn,
	}

	if err := s.loadInitial(dataDir); err != nil {
		if ownsRepo {
			_ = repo.Close()
		}
		return nil, err
	}
	s.reschedulePendingTimeouts()
	return s, nil
}

// Close 释放 Store 拥有的异步超时定时器与底层数据库连接。
func (s *Store) Close() error {
	s.mu.Lock()
	s.closed = true
	for id, timer := range s.timeoutTimers {
		timer.Stop()
		delete(s.timeoutTimers, id)
	}
	s.mu.Unlock()
	if s.ownsRepo && s.repo != nil {
		return s.repo.Close()
	}
	return nil
}

// Bus 返回 SSE 事件总线，供 HTTP 层订阅。
func (s *Store) Bus() *EventBus {
	return s.bus
}

// DBDriver 返回当前持久化驱动标识（如 "sqlite"）。
func (s *Store) DBDriver() string {
	if s.repo == nil {
		return "unknown"
	}
	return s.repo.Driver()
}

// StoragePath 返回底层数据库落盘路径描述。
func (s *Store) StoragePath() string {
	if s.repo == nil {
		return ""
	}
	return s.repo.Location()
}

func (s *Store) loadInitial(dataDir string) error {
	loaded, err := s.repo.LoadAll()
	if err != nil {
		return err
	}
	// 若数据库为空且存在早期版本的 items.jsonl，自动做一次平滑迁入。
	if len(loaded) == 0 && dataDir != "" {
		legacyPath := filepath.Join(dataDir, "items.jsonl")
		if legacyItems, importErr := readLegacyJSONL(legacyPath); importErr == nil && len(legacyItems) > 0 {
			for _, it := range legacyItems {
				if err := s.repo.UpsertItem(it); err != nil {
					return fmt.Errorf("migrate legacy item %s: %w", it.ID, err)
				}
				loaded = append(loaded, it)
			}
		}
	}

	for _, item := range loaded {
		cp := item.Clone()
		s.items[cp.ID] = cp
		s.trackIDSequence(cp.ID)
	}

	loadedArtifacts, err := s.repo.LoadAllArtifacts()
	if err != nil {
		return err
	}
	for _, a := range loadedArtifacts {
		cp := a.Clone()
		s.artifacts[cp.ID] = cp
		s.trackArtifactIDSequence(cp.ID)
	}
	return nil
}

func readLegacyJSONL(path string) ([]*Item, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	byID := make(map[string]*Item)
	var order []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item Item
		if json.Unmarshal([]byte(line), &item) != nil || item.ID == "" {
			continue
		}
		if _, exists := byID[item.ID]; !exists {
			order = append(order, item.ID)
		}
		cp := item
		byID[item.ID] = &cp
	}
	out := make([]*Item, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, scanner.Err()
}

func (s *Store) trackIDSequence(id string) {
	// 识别 ask-YYYYMMDD-NNN 格式，确保进程重启后不与历史 ID 冲突。
	parts := strings.Split(id, "-")
	if len(parts) != 3 || parts[0] != ItemIDPrefix {
		return
	}
	day := parts[1]
	seq, err := strconv.Atoi(parts[2])
	if err != nil {
		return
	}
	if seq > s.seqByDay[day] {
		s.seqByDay[day] = seq
	}
}

func (s *Store) nextIDLocked(now time.Time) string {
	day := now.UTC().Format("20060102")
	for {
		s.seqByDay[day]++
		id := fmt.Sprintf("%s-%s-%03d", ItemIDPrefix, day, s.seqByDay[day])
		if _, exists := s.items[id]; !exists {
			return id
		}
	}
}

// CreateItem 校验输入、分配可读 ID 与资产 ID、评估三态路由策略、写入数据库并广播事件。
func (s *Store) CreateItem(req CreateItemRequest) (*Item, error) {
	if !req.Kind.IsValid() {
		return nil, fmt.Errorf("%w: invalid kind %q", ErrInvalidInput, req.Kind)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", ErrInvalidInput)
	}

	candidates, err := normalizeCandidates(req.Candidates)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	var askSpec *AskSpec
	if req.Kind == KindAsk {
		var askErr error
		askSpec, askErr = normalizeAskSpec(req.Ask, title, req.RequireHuman, now)
		if askErr != nil {
			return nil, askErr
		}
	}

	project := strings.TrimSpace(req.Project)

	if req.Priority != "" && !req.Priority.IsValid() {
		return nil, fmt.Errorf("%w: invalid priority %q", ErrInvalidInput, req.Priority)
	}

	s.mu.Lock()
	priority := resolvePriority(req.Priority, req.Kind, project, s.mode.Queue)
	item := &Item{
		ID:           s.nextIDLocked(now),
		Kind:         req.Kind,
		Title:        title,
		Summary:      req.Summary,
		Project:      project,
		Host:         strings.TrimSpace(req.Host),
		Source:       strings.TrimSpace(req.Source),
		SessionKey:   strings.TrimSpace(req.SessionKey),
		Batch:        strings.TrimSpace(req.Batch),
		Status:       StatusPending,
		Priority:     priority,
		RequireHuman: req.RequireHuman,
		Candidates:   candidates,
		Ask:          askSpec,
		Session:      cloneSession(req.Session),
		TaskRef:      NormalizeTaskRef(req.TaskRef),
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if item.Source == "" {
		item.Source = "cli"
	}

	if autoFB := EvaluateAutoResponse(item, s.mode, now); autoFB != nil {
		item.Status = autoFB.Decision
		item.Feedback = autoFB
	}

	if err := s.repo.UpsertItem(item); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[item.ID] = item
	if item.Status == StatusPending {
		s.waiters[item.ID] = make(chan struct{})
		s.scheduleAskTimeoutLocked(item, now)
	}
	out := item.Clone()
	notifier := s.notifier
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemCreated,
		Item:      out.Clone(),
		Timestamp: now,
	})

	if out.Status == StatusPending && notifier != nil {
		s.triggerNotifyAsync(notifier, out.Clone())
	}

	return out, nil
}

func normalizeCandidates(in []Candidate) ([]Candidate, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]Candidate, len(in))
	usedAssetIDs := make(map[string]bool)
	assetCounter := 0

	for i, c := range in {
		cp := c
		cp.ID = strings.TrimSpace(cp.ID)
		if cp.ID == "" {
			cp.ID = fmt.Sprintf("opt-%d", i+1)
		}
		cp.Label = strings.TrimSpace(cp.Label)
		if cp.Label == "" {
			cp.Label = cp.ID
		}
		if cp.RefType == "" {
			cp.RefType = InferRefType(cp.Ref)
		}
		if !cp.RefType.IsValid() {
			return nil, fmt.Errorf("%w: candidate %q has invalid ref_type %q", ErrInvalidInput, cp.ID, cp.RefType)
		}

		switch cp.RefType {
		case RefBlob:
			trimmed := strings.TrimSpace(cp.Ref)
			if trimmed == "" || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\`) {
				return nil, fmt.Errorf("%w: candidate %q invalid blob ref %q", ErrInvalidInput, cp.ID, cp.Ref)
			}
			cp.Ref = trimmed
			cp.AssetID = trimmed
		case RefURL:
			if err := ValidateURLRef(cp.Ref); err != nil {
				return nil, fmt.Errorf("candidate %q: %w", cp.ID, err)
			}
			cp.Ref = strings.TrimSpace(cp.Ref)
		case RefPath:
			trimmed := strings.TrimSpace(cp.Ref)
			if trimmed == "" {
				return nil, fmt.Errorf("%w: candidate %q path ref is empty", ErrInvalidInput, cp.ID)
			}
			absPath, err := filepath.Abs(trimmed)
			if err != nil {
				return nil, fmt.Errorf("%w: candidate %q resolve path: %v", ErrInvalidInput, cp.ID, err)
			}
			cp.Ref = filepath.Clean(absPath)
			cp.AssetID = strings.TrimSpace(cp.AssetID)
			if cp.AssetID == "" || usedAssetIDs[cp.AssetID] {
				for {
					assetCounter++
					candAsset := fmt.Sprintf("a%d", assetCounter)
					if !usedAssetIDs[candAsset] {
						cp.AssetID = candAsset
						break
					}
				}
			}
			usedAssetIDs[cp.AssetID] = true
		case RefInline:
			cp.AssetID = ""
		}

		out[i] = cp
	}
	return out, nil
}

// SubmitFeedback 为指定 pending 条目提交结构化决策回执，落盘、广播并立刻唤醒所有阻塞等待者。
func (s *Store) SubmitFeedback(id string, fb Feedback) (*Item, error) {
	if !fb.Decision.IsTerminal() {
		return nil, fmt.Errorf("%w: feedback decision must be terminal (approved/changes_requested/answered/dismissed), got %q", ErrInvalidInput, fb.Decision)
	}
	if strings.TrimSpace(fb.AnsweredBy) == "" {
		fb.AnsweredBy = "human"
	}

	now := s.now().UTC()
	if fb.DecidedAt.IsZero() {
		fb.DecidedAt = now
	}

	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if item.Status.IsTerminal() {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s is already %s", ErrAlreadyDecided, id, item.Status)
	}

	next := item.Clone()
	fbCopy := fb
	if fbCopy.SelectedOptions != nil {
		fbCopy.SelectedOptions = append([]string(nil), fbCopy.SelectedOptions...)
	}
	if fbCopy.Answers != nil {
		fbCopy.Answers = cloneQuestionAnswers(fbCopy.Answers)
	}
	if fbCopy.Attachments != nil {
		fbCopy.Attachments = cloneMediaSlice(fbCopy.Attachments)
	}
	if fbCopy.Starred != nil {
		fbCopy.Starred = append([]string(nil), fbCopy.Starred...)
	}
	if fbCopy.Eliminated != nil {
		fbCopy.Eliminated = append([]string(nil), fbCopy.Eliminated...)
	}
	next.Status = fb.Decision
	next.Feedback = &fbCopy
	next.Draft = nil
	if next.Ask != nil {
		next.Ask.AutoDecideAt = nil
	}
	next.UpdatedAt = now

	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[id] = next
	s.cancelAskTimeoutLocked(id)

	if ch, waiting := s.waiters[id]; waiting {
		close(ch)
		delete(s.waiters, id)
	}
	out := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
	return out, nil
}

// EscalateItem 供主 Agent（supervisor 模式）将难以自动拍板的 pending 条目升级转交人工。
func (s *Store) EscalateItem(id, by, note string) (*Item, error) {
	now := s.now().UTC()
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if item.Status.IsTerminal() {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s is already %s", ErrAlreadyDecided, id, item.Status)
	}

	next := item.Clone()
	next.Escalated = true
	next.RequireHuman = true
	if next.Ask != nil {
		next.Ask.AutoDecideAt = nil
		next.Ask.TimeoutPaused = true
	}
	if strings.TrimSpace(by) != "" && strings.TrimSpace(note) != "" {
		next.EscalateNote = fmt.Sprintf("[%s] %s", strings.TrimSpace(by), strings.TrimSpace(note))
	} else if strings.TrimSpace(note) != "" {
		next.EscalateNote = strings.TrimSpace(note)
	} else if strings.TrimSpace(by) != "" {
		next.EscalateNote = fmt.Sprintf("由 %s 升级转人工处理", strings.TrimSpace(by))
	}
	next.UpdatedAt = now

	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[id] = next
	s.cancelAskTimeoutLocked(id)
	out := next.Clone()
	notifier := s.notifier
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
	if notifier != nil {
		s.triggerNotifyAsync(notifier, out.Clone())
	}
	return out, nil
}

// PauseItemTimeout 在用户开始交互或显式点击暂停时中止异步超时倒计时，
// 清空 AutoDecideAt、置 TimeoutPaused=true 并经 SSE 同步到所有已连接的客户端，确保绝不抢答。
func (s *Store) PauseItemTimeout(id string) (*Item, error) {
	now := s.now().UTC()
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if item.Status.IsTerminal() || item.Ask == nil {
		out := item.Clone()
		s.mu.Unlock()
		return out, nil
	}
	if item.Ask.AutoDecideAt == nil && item.Ask.TimeoutPaused {
		out := item.Clone()
		s.mu.Unlock()
		return out, nil
	}
	next := item.Clone()
	next.Ask.AutoDecideAt = nil
	next.Ask.TimeoutPaused = true
	next.UpdatedAt = now
	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[id] = next
	s.cancelAskTimeoutLocked(id)
	out := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
	return out, nil
}

// SaveItemDraft 保存用户在弹窗或主窗作答到一半时的未提交草稿（同时隐式暂停异步超时倒计时），
// 支撑桌面弹窗点击「展开主窗」时无缝接力，零丢失已答进度与逐题 Note。
func (s *Store) SaveItemDraft(id string, draft AskDraft) (*Item, error) {
	now := s.now().UTC()
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if item.Status.IsTerminal() {
		out := item.Clone()
		s.mu.Unlock()
		return out, nil
	}
	next := item.Clone()
	draftCopy := draft.Clone()
	draftCopy.UpdatedAt = now
	if draftCopy.CurrentIndex < 0 {
		draftCopy.CurrentIndex = 0
	}
	next.Draft = draftCopy
	if next.Ask != nil && (next.Ask.AutoDecideAt != nil || !next.Ask.TimeoutPaused) {
		next.Ask.AutoDecideAt = nil
		next.Ask.TimeoutPaused = true
	}
	next.UpdatedAt = now
	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[id] = next
	s.cancelAskTimeoutLocked(id)
	out := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
	return out, nil
}

func (s *Store) cancelAskTimeoutLocked(id string) {
	if timer, ok := s.timeoutTimers[id]; ok {
		timer.Stop()
		delete(s.timeoutTimers, id)
	}
}

func (s *Store) scheduleAskTimeoutLocked(item *Item, now time.Time) {
	if s.closed || item == nil || item.Status != StatusPending || item.RequireHuman || item.Ask == nil {
		return
	}
	if item.Ask.TimeoutPaused || item.Ask.AutoDecideAt == nil {
		return
	}
	s.cancelAskTimeoutLocked(item.ID)
	delay := item.Ask.AutoDecideAt.Sub(now)
	if delay < 0 {
		delay = 0
	}
	itemID := item.ID
	expectedDeadline := *item.Ask.AutoDecideAt
	s.timeoutTimers[itemID] = time.AfterFunc(delay, func() {
		s.executeAskTimeout(itemID, expectedDeadline)
	})
}

func (s *Store) reschedulePendingTimeouts() {
	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.items {
		if item.Status == StatusPending {
			s.scheduleAskTimeoutLocked(item, now)
		}
	}
}

func (s *Store) executeAskTimeout(id string, expectedDeadline time.Time) {
	now := s.now().UTC()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	delete(s.timeoutTimers, id)
	item, ok := s.items[id]
	if !ok || item.Status.IsTerminal() || item.RequireHuman || item.Ask == nil {
		s.mu.Unlock()
		return
	}
	if item.Ask.TimeoutPaused || item.Ask.AutoDecideAt == nil || !item.Ask.AutoDecideAt.Equal(expectedDeadline) {
		s.mu.Unlock()
		return
	}
	fb := BuildTimeoutAutoFeedback(item, now)
	if fb == nil {
		s.mu.Unlock()
		return
	}
	next := item.Clone()
	next.Status = fb.Decision
	next.Feedback = fb
	next.Draft = nil
	next.Ask.AutoDecideAt = nil
	next.UpdatedAt = now
	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return
	}
	s.items[id] = next
	if ch, waiting := s.waiters[id]; waiting {
		close(ch)
		delete(s.waiters, id)
	}
	out := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
}

// Wait 阻塞等待指定条目离开 pending 状态；若已处于终态则立即返回。
func (s *Store) Wait(ctx context.Context, id string) (*Item, error) {
	s.mu.Lock()
	item, ok := s.items[id]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if item.Status.IsTerminal() {
		out := item.Clone()
		s.mu.Unlock()
		return out, nil
	}
	ch, exists := s.waiters[id]
	if !exists {
		ch = make(chan struct{})
		s.waiters[id] = ch
	}
	s.mu.Unlock()

	select {
	case <-ch:
		s.mu.RLock()
		done := s.items[id].Clone()
		s.mu.RUnlock()
		return done, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// GetItem 按 ID 返回条目副本。
func (s *Store) GetItem(id string) (*Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[id]
	if !ok {
		return nil, false
	}
	return item.Clone(), true
}

// ListItems 按过滤条件、全文检索关键词（SQLite FTS5）与队列优先级策略返回条目列表。
func (s *Store) ListItems(filter ListFilter) []*Item {
	var searchHits map[string]bool
	if q := strings.TrimSpace(filter.Query); q != "" {
		if hits, err := s.repo.SearchItemIDs(q); err == nil {
			searchHits = hits
		} else {
			searchHits = map[string]bool{}
		}
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	statusFilter := strings.TrimSpace(strings.ToLower(filter.Status))
	projectFilter := strings.TrimSpace(filter.Project)
	hostFilter := strings.TrimSpace(filter.Host)
	kindFilter := strings.TrimSpace(strings.ToLower(filter.Kind))
	sessionFilter := strings.TrimSpace(filter.SessionKey)
	batchFilter := strings.TrimSpace(filter.Batch)
	queueCfg := s.mode.Queue

	result := make([]*Item, 0, len(s.items))
	for _, item := range s.items {
		if searchHits != nil && !searchHits[item.ID] {
			continue
		}
		if statusFilter != "" && statusFilter != "all" {
			if statusFilter == "done" {
				if !item.Status.IsTerminal() {
					continue
				}
			} else if string(item.Status) != statusFilter {
				continue
			}
		}
		if projectFilter != "" && item.Project != projectFilter {
			continue
		}
		if hostFilter != "" && item.Host != hostFilter {
			continue
		}
		if kindFilter != "" && string(item.Kind) != kindFilter {
			continue
		}
		if sessionFilter != "" && item.SessionKey != sessionFilter {
			continue
		}
		if batchFilter != "" && item.Batch != batchFilter {
			continue
		}
		if filter.UncollectedOnly && item.CollectedAt != nil {
			continue
		}
		result = append(result, item.Clone())
	}

	SortItems(result, queueCfg)
	return result
}

// CollectItems 拉取所有已完成（终态）且尚未消费过的回执条目；
// 当 markCollected 为 true 时，原子写入 CollectedAt 消费游标，避免 Agent 下次重复读取历史回执。
func (s *Store) CollectItems(filter ListFilter, markCollected bool) ([]*Item, error) {
	now := s.now().UTC()
	projectFilter := strings.TrimSpace(filter.Project)
	sessionFilter := strings.TrimSpace(filter.SessionKey)
	batchFilter := strings.TrimSpace(filter.Batch)
	hostFilter := strings.TrimSpace(filter.Host)

	s.mu.Lock()
	defer s.mu.Unlock()

	var matched []*Item
	for _, item := range s.items {
		if !item.Status.IsTerminal() {
			continue
		}
		if item.CollectedAt != nil {
			continue
		}
		if projectFilter != "" && item.Project != projectFilter {
			continue
		}
		if sessionFilter != "" && item.SessionKey != sessionFilter {
			continue
		}
		if batchFilter != "" && item.Batch != batchFilter {
			continue
		}
		if hostFilter != "" && item.Host != hostFilter {
			continue
		}
		matched = append(matched, item)
	}

	sort.Slice(matched, func(i, j int) bool {
		return compareTimeAsc(matched[i], matched[j])
	})

	out := make([]*Item, 0, len(matched))
	for _, item := range matched {
		if markCollected {
			next := item.Clone()
			ts := now
			next.CollectedAt = &ts
			if err := s.repo.UpsertItem(next); err != nil {
				return nil, err
			}
			s.items[next.ID] = next
			out = append(out, next.Clone())
		} else {
			out = append(out, item.Clone())
		}
	}
	return out, nil
}

const maxNoticeHistory = 50

// CreateNotice 创建一条单向非阻塞通知：写入内存环形缓冲并通过 SSE 广播 notice.created，
// 不进入审阅 pending 队列，不影响 pending_count 统计。
func (s *Store) CreateNotice(req CreateNoticeRequest) (*Notice, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: notice title is required", ErrInvalidInput)
	}
	level := NoticeLevel(strings.ToLower(strings.TrimSpace(string(req.Level))))
	if level == "" {
		level = NoticeInfo
	}
	if !level.IsValid() {
		return nil, fmt.Errorf("%w: invalid notice level %q (want info|success|warn|error)", ErrInvalidInput, req.Level)
	}
	linkURL := strings.TrimSpace(req.URL)
	if linkURL != "" {
		if err := ValidateURLRef(linkURL); err != nil {
			return nil, err
		}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "cli"
	}

	now := s.now().UTC()

	s.mu.Lock()
	s.noticeSeq++
	n := &Notice{
		ID:        fmt.Sprintf("nt-%s-%03d", now.Format("20060102"), s.noticeSeq),
		Title:     title,
		Body:      strings.TrimSpace(req.Body),
		Level:     level,
		Project:   strings.TrimSpace(req.Project),
		Host:      strings.TrimSpace(req.Host),
		Source:    source,
		URL:       linkURL,
		CreatedAt: now,
	}
	s.notices = append(s.notices, n)
	if len(s.notices) > maxNoticeHistory {
		s.notices = s.notices[len(s.notices)-maxNoticeHistory:]
	}
	cloned := n.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventNoticeCreated,
		Notice:    cloned.Clone(),
		Timestamp: now,
	})
	return cloned, nil
}

// ListNotices 按时间倒序返回最近的单向非阻塞通知（默认返回全部环形缓冲条目）。
func (s *Store) ListNotices(limit int) []*Notice {
	s.mu.RLock()
	defer s.mu.RUnlock()

	total := len(s.notices)
	if total == 0 {
		return []*Notice{}
	}
	if limit <= 0 || limit > total {
		limit = total
	}
	out := make([]*Notice, 0, limit)
	for i := total - 1; i >= total-limit; i-- {
		out = append(out, s.notices[i].Clone())
	}
	return out
}

// GetUserPreferences 按 user_id 返回服务端持久化的跨端用户偏好（不存在时 Exists=false）。
func (s *Store) GetUserPreferences(userID string) (*UserPreferencesRecord, error) {
	if s.repo == nil {
		uid, err := NormalizePreferenceUserID(userID)
		if err != nil {
			return nil, err
		}
		return &UserPreferencesRecord{UserID: uid, Exists: false, Version: 0}, nil
	}
	return s.repo.GetUserPreferences(userID)
}

// UpdateUserPreferences 按 user_id 持久化用户偏好（merge=true 表示 PATCH 分区合并），
// 落盘成功后通过 SSE 广播 preferences.updated 事件，驱动所有已打开的浏览器与桌面端实时同步。
func (s *Store) UpdateUserPreferences(userID string, payload json.RawMessage, merge bool) (*UserPreferencesRecord, error) {
	if s.repo == nil {
		return nil, fmt.Errorf("%w: preferences repository unavailable", ErrInvalidInput)
	}
	now := s.now().UTC()
	rec, err := s.repo.UpsertUserPreferences(userID, payload, merge, now)
	if err != nil {
		return nil, err
	}
	s.bus.Publish(Event{
		Type:        EventPreferencesUpdated,
		Preferences: rec.Clone(),
		Timestamp:   now,
	})
	return rec.Clone(), nil
}

func (s *Store) trackArtifactIDSequence(id string) {
	parts := strings.Split(id, "-")
	if len(parts) != 3 || parts[0] != "art" {
		return
	}
	day := parts[1]
	seq, err := strconv.Atoi(parts[2])
	if err != nil {
		return
	}
	if seq > s.artifactSeqByDay[day] {
		s.artifactSeqByDay[day] = seq
	}
}

func (s *Store) nextArtifactIDLocked(now time.Time) string {
	day := now.UTC().Format("20060102")
	for {
		s.artifactSeqByDay[day]++
		id := fmt.Sprintf("art-%s-%03d", day, s.artifactSeqByDay[day])
		if _, exists := s.artifacts[id]; !exists {
			return id
		}
	}
}

// CreateArtifact 创建独立直推产物（非阻塞、不占待审红点），落盘并广播 artifact.created 事件。
func (s *Store) CreateArtifact(req CreateArtifactRequest) (*StandaloneArtifact, error) {
	refType := req.RefType
	if refType == "" {
		if strings.TrimSpace(req.Content) != "" {
			refType = RefInline
		} else if strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.Ref)), "http://") ||
			strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.Ref)), "https://") {
			refType = RefURL
		} else {
			refType = RefBlob
		}
	}
	if !refType.IsValid() {
		return nil, fmt.Errorf("%w: invalid artifact ref_type %q", ErrInvalidInput, refType)
	}
	ref := strings.TrimSpace(req.Ref)
	content := req.Content
	switch refType {
	case RefBlob:
		if ref == "" {
			return nil, fmt.Errorf("%w: blob ref is required", ErrInvalidInput)
		}
	case RefURL:
		if err := ValidateURLRef(ref); err != nil {
			return nil, err
		}
	case RefInline:
		if strings.TrimSpace(content) == "" && ref != "" {
			content = ref
			ref = ""
		}
		if strings.TrimSpace(content) == "" {
			return nil, fmt.Errorf("%w: inline artifact content is empty", ErrInvalidInput)
		}
	case RefPath:
		if ref == "" {
			return nil, fmt.Errorf("%w: path ref is required", ErrInvalidInput)
		}
	}

	filename := strings.TrimSpace(req.Filename)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = filename
	}
	if title == "" && refType == RefURL {
		title = ref
	}
	if title == "" {
		return nil, fmt.Errorf("%w: artifact title is required", ErrInvalidInput)
	}

	mime := strings.TrimSpace(req.Mime)
	isArchive := refType == RefBlob && strings.HasPrefix(ref, "d-")
	kind := NormalizeArtifactKind(req.Kind, filename, mime, refType, isArchive)
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "cli"
	}

	now := s.now().UTC()
	s.mu.Lock()
	id := s.nextArtifactIDLocked(now)
	a := &StandaloneArtifact{
		ID:          id,
		Title:       title,
		Description: strings.TrimSpace(req.Description),
		Kind:        kind,
		RefType:     refType,
		Ref:         ref,
		Content:     content,
		Filename:    filename,
		Mime:        mime,
		Size:        req.Size,
		Project:     strings.TrimSpace(req.Project),
		Host:        strings.TrimSpace(req.Host),
		Source:      source,
		Tags:        NormalizeArtifactTags(req.Tags),
		Pinned:      req.Pinned,
		Final:       req.Final,
		TaskRef:     NormalizeTaskRef(req.TaskRef),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if len(req.Meta) > 0 {
		a.Meta = make(map[string]string, len(req.Meta))
		for k, v := range req.Meta {
			a.Meta[k] = v
		}
	}
	if err := s.repo.UpsertArtifact(a); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.artifacts[a.ID] = a
	cloned := a.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactCreated,
		Artifact:   cloned.Clone(),
		ArtifactID: cloned.ID,
		Timestamp:  now,
	})
	return cloned, nil
}

// UpdateArtifact 更新独立直推产物的标题、描述、标签、项目或置顶状态。
func (s *Store) UpdateArtifact(id string, req UpdateArtifactRequest) (*StandaloneArtifact, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	now := s.now().UTC()

	s.mu.Lock()
	existing, ok := s.artifacts[target]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	next := existing.Clone()
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: artifact title cannot be empty", ErrInvalidInput)
		}
		next.Title = t
	}
	if req.Description != nil {
		next.Description = strings.TrimSpace(*req.Description)
	}
	if req.Project != nil {
		next.Project = strings.TrimSpace(*req.Project)
	}
	if req.Tags != nil {
		next.Tags = NormalizeArtifactTags(*req.Tags)
	}
	if req.Pinned != nil {
		next.Pinned = *req.Pinned
	}
	if req.Final != nil {
		next.Final = *req.Final
	}
	if req.ClearTaskRef {
		next.TaskRef = nil
	} else if req.TaskRef != nil {
		next.TaskRef = NormalizeTaskRef(req.TaskRef)
	}
	next.UpdatedAt = now
	if err := s.repo.UpsertArtifact(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.artifacts[target] = next
	cloned := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactUpdated,
		Artifact:   cloned.Clone(),
		ArtifactID: cloned.ID,
		Timestamp:  now,
	})
	return cloned, nil
}

// DeleteArtifact 删除单条独立直推产物记录并广播 artifact.deleted 事件。
func (s *Store) DeleteArtifact(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	if _, ok := s.artifacts[target]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	if err := s.repo.DeleteArtifact(target); err != nil {
		s.mu.Unlock()
		return err
	}
	delete(s.artifacts, target)
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactDeleted,
		ArtifactID: target,
		Timestamp:  now,
	})
	return nil
}

// UpdateItemTaskRef 为已有审阅/提问条目补绑、改绑或解绑任务引用（ref 为 nil 或空表示解绑）。
func (s *Store) UpdateItemTaskRef(id string, ref *TaskRef) (*Item, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, fmt.Errorf("%w: item id is empty", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	existing, ok := s.items[target]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: item %s", ErrNotFound, target)
	}
	next := existing.Clone()
	next.TaskRef = NormalizeTaskRef(ref)
	next.UpdatedAt = now
	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[target] = next
	cloned := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      cloned.Clone(),
		Timestamp: now,
	})
	return cloned, nil
}

// ListTaskLinks 聚合指定任务/Issue 名下全部关联的 Ask/Push 条目与产物条目（按时间降序）。
func (s *Store) ListTaskLinks(query *TaskRef, resolver ArtifactBlobResolver, metaResolver ArtifactTaskMetaResolver) TaskLinksResult {
	norm := NormalizeTaskRef(query)
	if norm == nil {
		return TaskLinksResult{
			Items:     []*Item{},
			Artifacts: []ArtifactEntry{},
		}
	}
	s.mu.RLock()
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		standalone = append(standalone, a.Clone())
	}
	allItems := make([]*Item, 0, len(s.items))
	var linkedItems []*Item
	for _, it := range s.items {
		cp := it.Clone()
		allItems = append(allItems, cp)
		if TaskRefMatches(cp.TaskRef, norm) {
			linkedItems = append(linkedItems, cp)
		}
	}
	s.mu.RUnlock()

	sort.SliceStable(linkedItems, func(i, j int) bool {
		if !linkedItems[i].CreatedAt.Equal(linkedItems[j].CreatedAt) {
			return linkedItems[i].CreatedAt.After(linkedItems[j].CreatedAt)
		}
		return linkedItems[i].ID > linkedItems[j].ID
	})
	if linkedItems == nil {
		linkedItems = []*Item{}
	}

	artRes := BuildArtifactList(standalone, allItems, ArtifactFilter{
		TaskRef:          norm,
		Dedup:            true,
		Limit:            200,
		TaskMetaResolver: metaResolver,
	}, resolver)

	return TaskLinksResult{
		TaskRef:   norm,
		Items:     linkedItems,
		Artifacts: artRes.Artifacts,
	}
}

// ListArtifacts 统一查询独立直推产物与审阅/提问投影产物（支持按 blob_id 去重聚合与多维筛选）。
func (s *Store) ListArtifacts(filter ArtifactFilter, resolver ArtifactBlobResolver) ArtifactListResult {
	s.mu.RLock()
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		standalone = append(standalone, a.Clone())
	}
	items := make([]*Item, 0, len(s.items))
	for _, it := range s.items {
		items = append(items, it.Clone())
	}
	s.mu.RUnlock()

	return BuildArtifactList(standalone, items, filter, resolver)
}

// GetArtifact 按产物 ID、standalone_id、occurrence_id 或 blob_id 获取单条产物聚合详情。
func (s *Store) GetArtifact(id string, dedup bool, resolver ArtifactBlobResolver) (*ArtifactEntry, bool) {
	s.mu.RLock()
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		standalone = append(standalone, a.Clone())
	}
	items := make([]*Item, 0, len(s.items))
	for _, it := range s.items {
		items = append(items, it.Clone())
	}
	s.mu.RUnlock()

	return FindArtifact(standalone, items, id, dedup, resolver)
}

// SortItems 按队列策略对条目切片原地排序，供 Store 与前端/测试共享统一排序语义。
func SortItems(items []*Item, q QueueConfig) {
	if !q.Order.IsValid() {
		q.Order = QueuePriorityFIFO
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		aPending := a.Status == StatusPending
		bPending := b.Status == StatusPending
		if aPending != bPending {
			return aPending
		}
		if !aPending && !bPending {
			ta, tb := a.UpdatedAt, b.UpdatedAt
			if ta.IsZero() {
				ta = a.CreatedAt
			}
			if tb.IsZero() {
				tb = b.CreatedAt
			}
			if !ta.Equal(tb) {
				return ta.After(tb)
			}
			return a.ID > b.ID
		}

		switch q.Order {
		case QueuePriorityFIFO, QueuePriorityLIFO:
			wa := effectiveQueueWeight(a, q)
			wb := effectiveQueueWeight(b, q)
			if wa != wb {
				return wa > wb
			}
			if q.Order == QueuePriorityFIFO {
				return compareTimeAsc(a, b)
			}
			return compareTimeDesc(a, b)
		case QueueFIFO:
			return compareTimeAsc(a, b)
		case QueueLIFO:
			return compareTimeDesc(a, b)
		default:
			return compareTimeAsc(a, b)
		}
	})
}

func resolvePriority(explicit ItemPriority, kind ItemKind, project string, q QueueConfig) ItemPriority {
	if explicit.IsValid() {
		return explicit
	}
	if project != "" && q.ProjectPriorities != nil {
		if pp, ok := q.ProjectPriorities[project]; ok && pp.IsValid() {
			return pp
		}
	}
	if q.BoostAsk && kind == KindAsk {
		return PriorityHigh
	}
	return PriorityNormal
}

func effectiveQueueWeight(item *Item, q QueueConfig) int {
	p := item.Priority
	if !p.IsValid() {
		p = PriorityNormal
	}
	w := p.Weight()
	if q.BoostEscalated && item.Escalated {
		w += 10
	}
	return w
}

func compareTimeAsc(a, b *Item) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	return a.ID < b.ID
}

func compareTimeDesc(a, b *Item) bool {
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.ID > b.ID
}

// GetMode 返回当前生效的决策路由模式配置副本。
func (s *Store) GetMode() ModeConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mode.Clone()
}

// SetMode 更新决策路由策略与队列配置、触发可选持久化回调并向前端广播 mode.changed 事件。
func (s *Store) SetMode(next ModeConfig) (ModeConfig, error) {
	if !next.DefaultMode.IsValid() {
		return ModeConfig{}, fmt.Errorf("%w: invalid default_mode %q", ErrInvalidInput, next.DefaultMode)
	}
	for proj, pm := range next.ProjectModes {
		if strings.TrimSpace(proj) == "" {
			return ModeConfig{}, fmt.Errorf("%w: empty project key in project_modes", ErrInvalidInput)
		}
		if !pm.IsValid() {
			return ModeConfig{}, fmt.Errorf("%w: invalid project mode %q for %q", ErrInvalidInput, pm, proj)
		}
	}
	if strings.TrimSpace(next.AutoReply) == "" {
		next.AutoReply = DefaultModeConfig().AutoReply
	}
	if next.Queue.Order == "" {
		next.Queue.Order = QueuePriorityFIFO
	}
	if !next.Queue.Order.IsValid() {
		return ModeConfig{}, fmt.Errorf("%w: invalid queue order %q", ErrInvalidInput, next.Queue.Order)
	}
	for proj, pp := range next.Queue.ProjectPriorities {
		if strings.TrimSpace(proj) == "" {
			return ModeConfig{}, fmt.Errorf("%w: empty project key in project_priorities", ErrInvalidInput)
		}
		if !pp.IsValid() {
			return ModeConfig{}, fmt.Errorf("%w: invalid project priority %q for %q", ErrInvalidInput, pp, proj)
		}
	}
	for cue, asset := range next.Sounds {
		if strings.TrimSpace(cue) == "" {
			return ModeConfig{}, fmt.Errorf("%w: empty sound cue key", ErrInvalidInput)
		}
		src := strings.ToLower(strings.TrimSpace(asset.Source))
		switch src {
		case "", "builtin":
			// 内置合成预设，无需额外校验
		case "blob":
			bid := strings.TrimSpace(asset.BlobID)
			if bid == "" || strings.Contains(bid, "..") || strings.ContainsAny(bid, `/\`) {
				return ModeConfig{}, fmt.Errorf("%w: invalid sound blob_id %q for %q", ErrInvalidInput, asset.BlobID, cue)
			}
		case "url":
			if err := ValidateURLRef(asset.URL); err != nil {
				return ModeConfig{}, fmt.Errorf("sound %q: %w", cue, err)
			}
		default:
			return ModeConfig{}, fmt.Errorf("%w: invalid sound source %q for %q", ErrInvalidInput, asset.Source, cue)
		}
	}

	clean := next.Clone()
	now := s.now().UTC()

	s.mu.Lock()
	// 兼容旧客户端 PUT /api/mode 未携带 popup_routing 字段时保留既有服务端弹窗路由配置
	if clean.PopupRouting.Mode == "" && strings.TrimSpace(clean.PopupRouting.ActiveDeviceID) == "" {
		clean.PopupRouting = s.mode.PopupRouting
	} else if !clean.PopupRouting.Mode.IsValid() {
		clean.PopupRouting.Mode = PopupRoutingFollowActive
	}
	if s.onModeSave != nil {
		if err := s.onModeSave(clean.Clone()); err != nil {
			s.mu.Unlock()
			return ModeConfig{}, err
		}
	}
	s.mode = clean
	out := s.mode.Clone()
	s.mu.Unlock()

	modeCopy := out.Clone()
	s.bus.Publish(Event{
		Type:      EventModeChanged,
		Mode:      &modeCopy,
		Timestamp: now,
	})
	return out, nil
}

// GetDesktopPopupRouting 返回当前持久化的多桌面端弹窗路由策略。
func (s *Store) GetDesktopPopupRouting() DesktopPopupRoutingConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg := s.mode.PopupRouting
	cfg.Mode = cfg.EffectiveMode()
	return cfg
}

// SetDesktopPopupRouting 原子更新并持久化多桌面端弹窗路由策略（如切换模式或指定活跃接管设备）。
func (s *Store) SetDesktopPopupRouting(next DesktopPopupRoutingConfig) (DesktopPopupRoutingConfig, error) {
	if !next.Mode.IsValid() {
		return DesktopPopupRoutingConfig{}, fmt.Errorf("%w: invalid popup routing mode %q", ErrInvalidInput, next.Mode)
	}
	now := s.now().UTC()
	next.ActiveDeviceID = strings.TrimSpace(next.ActiveDeviceID)
	next.ActiveDeviceName = strings.TrimSpace(next.ActiveDeviceName)
	next.UpdatedAt = now.Format(time.RFC3339)

	s.mu.Lock()
	updatedMode := s.mode.Clone()
	updatedMode.PopupRouting = next
	if s.onModeSave != nil {
		if err := s.onModeSave(updatedMode.Clone()); err != nil {
			s.mu.Unlock()
			return DesktopPopupRoutingConfig{}, err
		}
	}
	s.mode = updatedMode
	s.mu.Unlock()
	return next, nil
}

func cloneSession(src *SessionContext) *SessionContext {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Turns != nil {
		cp.Turns = make([]SessionTurn, len(src.Turns))
		copy(cp.Turns, src.Turns)
	}
	return &cp
}

func (s *Store) triggerNotifyAsync(notifier Notifier, item *Item) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = notifier.NotifyPending(ctx, item)
	}()
}
