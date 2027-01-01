package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	DataDir        string
	Repository     Repository
	AuthRepo       AuthRepository
	Mode           ModeConfig
	OnModeSave     func(ModeConfig) error
	Now            func() time.Time
	AskTimeoutUnit time.Duration // 仅用于测试加速，非正值时默认使用 time.Second
}

type authRepositoryProvider interface {
	AuthRepository() AuthRepository
}

// Store 是 askify 唯一的写盘与状态真源：
// - 通过 Repository 接口持久化（默认内置纯 Go SQLite，亦可无感切换 PostgreSQL）；
// - 维护内存状态机、每条目的等待广播通道与 SSE EventBus；
// - 写操作先落盘再更新内存并广播，保证重启后历史完整可回看。
type Store struct {
	mu                       sync.RWMutex
	repo                     Repository
	authRepo                 AuthRepository
	ownsRepo                 bool
	items                    map[string]*Item
	artifacts                map[string]*StandaloneArtifact
	artifactFolders          map[string]*ArtifactFolder
	waiters                  map[string]chan struct{}
	timeoutTimers            map[string]*time.Timer
	seqByDay                 map[string]int
	artifactSeqByDay         map[string]int
	noticeSeqByDay           map[string]int
	notices                  []*Notice
	shareLinks               map[string]*ShareLink
	shareCodeIndex           map[string]string
	shareVotes               map[string]*ShareVote
	shareVisits              []*ShareVisit
	deviceAliases            map[string]*VoterDeviceAlias
	shareInstanceSalt        string
	telemetryCfg             TelemetryConfig
	telemetryQueue           chan TelemetryEvent
	telemetryDone            chan struct{}
	mode                     ModeConfig
	userModes                map[string]ModeConfig
	bus                      *EventBus
	onModeSave               func(ModeConfig) error
	shouldSuppressLocalAlert func(time.Time) bool
	now                      func() time.Time
	timeoutUnit              time.Duration
	timeoutRetryBase         time.Duration
	closed                   bool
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
	mode.QuietHours = NormalizeQuietHoursConfig(mode.QuietHours)
	mode.ShareDefaults = NormalizeShareDefaultsConfig(mode.ShareDefaults)
	mode.MCPToolGroups = NormalizeMCPToolGroupsConfig(mode.MCPToolGroups)

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	timeoutUnit := opts.AskTimeoutUnit
	if timeoutUnit <= 0 {
		timeoutUnit = time.Second
	}

	s := &Store{
		repo:             repo,
		authRepo:         opts.AuthRepo,
		ownsRepo:         ownsRepo,
		items:            make(map[string]*Item),
		artifacts:        make(map[string]*StandaloneArtifact),
		artifactFolders:  make(map[string]*ArtifactFolder),
		waiters:          make(map[string]chan struct{}),
		timeoutTimers:    make(map[string]*time.Timer),
		seqByDay:         make(map[string]int),
		artifactSeqByDay: make(map[string]int),
		noticeSeqByDay:   make(map[string]int),
		shareLinks:       make(map[string]*ShareLink),
		shareCodeIndex:   make(map[string]string),
		shareVotes:       make(map[string]*ShareVote),
		deviceAliases:    make(map[string]*VoterDeviceAlias),
		mode:             mode.Clone(),
		userModes:        make(map[string]ModeConfig),
		telemetryCfg:     NormalizeTelemetryConfig(DefaultTelemetryConfig(), IsTelemetryDisabledByEnv(os.Getenv)),
		telemetryQueue:   make(chan TelemetryEvent, 512),
		telemetryDone:    make(chan struct{}),
		bus:              NewEventBus(),
		onModeSave:       opts.OnModeSave,
		now:              nowFn,
		timeoutUnit:      timeoutUnit,
		timeoutRetryBase: time.Second,
	}

	if err := s.loadInitial(dataDir); err != nil {
		if ownsRepo {
			_ = repo.Close()
		}
		return nil, err
	}
	s.startTelemetryWorker()
	s.reschedulePendingTimeouts()
	return s, nil
}

// Close 释放 Store 拥有的异步超时定时器、遥测后台队列与底层数据库连接。
func (s *Store) Close() error {
	s.mu.Lock()
	alreadyClosed := s.closed
	s.closed = true
	for id, timer := range s.timeoutTimers {
		timer.Stop()
		delete(s.timeoutTimers, id)
	}
	s.mu.Unlock()
	if !alreadyClosed {
		s.stopTelemetryWorker()
	}
	if s.ownsRepo && s.repo != nil {
		return s.repo.Close()
	}
	return nil
}

// Bus 返回 SSE 事件总线，供 HTTP 层订阅。
func (s *Store) Bus() *EventBus {
	return s.bus
}

// SetLocalAlertSuppressor 注入外部投递路由对本机提醒的静默判定（例如「仅外部渠道」模式下 Askify 仅静默入库不弹窗）。
func (s *Store) SetLocalAlertSuppressor(fn func(time.Time) bool) {
	s.mu.Lock()
	s.shouldSuppressLocalAlert = fn
	s.mu.Unlock()
}

// DBDriver 返回当前持久化驱动标识（如 "sqlite"）。
func (s *Store) DBDriver() string {
	if s.repo == nil {
		return "unknown"
	}
	return s.repo.Driver()
}

// StoragePath 返回底层数据库落盘路径或脱敏连接描述。
func (s *Store) StoragePath() string {
	if s.repo == nil {
		return ""
	}
	return s.repo.Location()
}

// Auth 返回与当前 Store 绑定的多用户认证仓储（无持久化驱动时返回 nil）。
func (s *Store) Auth() AuthRepository {
	if s == nil {
		return nil
	}
	if s.authRepo != nil {
		return s.authRepo
	}
	if p, ok := s.repo.(authRepositoryProvider); ok {
		return p.AuthRepository()
	}
	return nil
}

func (s *Store) loadInitial(_ string) error {
	if err := s.loadInitialCoreData(); err != nil {
		return err
	}
	return s.loadInitialShareData()
}

func (s *Store) loadInitialCoreData() error {
	loaded, err := s.repo.LoadAll()
	if err != nil {
		return err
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

	loadedFolders, err := s.repo.LoadAllArtifactFolders()
	if err != nil {
		return err
	}
	for _, f := range loadedFolders {
		if f == nil || f.Path == "" {
			continue
		}
		cp := *f
		s.artifactFolders[ScopedFolderKey(cp.OwnerUserID, cp.Path)] = &cp
	}

	loadedNotices, err := s.repo.LoadAllNotices()
	if err != nil {
		return err
	}
	for _, n := range loadedNotices {
		cp := n.Clone()
		s.notices = append(s.notices, cp)
		s.trackNoticeIDSequence(cp.ID)
	}
	return nil
}

func (s *Store) loadInitialShareData() error {
	defaultSalt, err := randomHex(32)
	if err != nil {
		return fmt.Errorf("generate share instance salt: %w", err)
	}
	instSalt, err := s.repo.GetOrCreateShareMeta("instance_share_salt", defaultSalt)
	if err != nil {
		return err
	}
	s.shareInstanceSalt = instSalt
	s.loadTelemetryConfig()

	loadedLinks, err := s.repo.LoadAllShareLinks()
	if err != nil {
		return err
	}
	for _, l := range loadedLinks {
		cp := l.Clone()
		s.shareLinks[cp.ID] = cp
		s.shareCodeIndex[cp.ShortCode] = cp.ID
	}

	loadedVotes, err := s.repo.LoadAllShareVotes()
	if err != nil {
		return err
	}
	for _, v := range loadedVotes {
		cp := v.Clone()
		s.shareVotes[cp.ID] = cp
	}

	loadedAliases, err := s.repo.LoadAllDeviceAliases()
	if err != nil {
		return err
	}
	for _, a := range loadedAliases {
		cp := a.Clone()
		s.deviceAliases[cp.DeviceFPHash] = cp
	}

	loadedVisits, err := s.repo.LoadAllShareVisits()
	if err != nil {
		return err
	}
	for _, v := range loadedVisits {
		if v != nil {
			s.shareVisits = append(s.shareVisits, v.Clone())
		}
	}
	return nil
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
		if s.timeoutUnit > 0 && s.timeoutUnit != time.Second && askSpec != nil && askSpec.AutoDecideAt != nil && askSpec.TimeoutSeconds > 0 {
			at := now.UTC().Add(time.Duration(askSpec.TimeoutSeconds) * s.timeoutUnit)
			askSpec.AutoDecideAt = &at
		}
	}

	project := strings.TrimSpace(req.Project)

	if req.Priority != "" && !req.Priority.IsValid() {
		return nil, fmt.Errorf("%w: invalid priority %q", ErrInvalidInput, req.Priority)
	}

	s.mu.Lock()
	ownerUID := strings.TrimSpace(req.OwnerUserID)
	effectiveMode := s.getModeForUserLocked(ownerUID)
	priority := resolvePriority(req.Priority, req.Kind, project, effectiveMode.Queue)
	item := &Item{
		ID:           s.nextIDLocked(now),
		OwnerUserID:  ownerUID,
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

	if autoFB := EvaluateAutoResponse(item, effectiveMode, now); autoFB != nil {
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
	localSuppressor := s.shouldSuppressLocalAlert
	suppressAlert := out.Status == StatusPending &&
		(effectiveMode.QuietHours.ShouldSuppressItem(out, now) || (localSuppressor != nil && localSuppressor(now)))
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:          EventItemCreated,
		OwnerUserID:   out.OwnerUserID,
		Item:          out.Clone(),
		SuppressAlert: suppressAlert,
		Timestamp:     now,
	})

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
			if !isValidCandidateBlobRef(trimmed) {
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
				return nil, fmt.Errorf("%w: candidate %q resolve path: %w", ErrInvalidInput, cp.ID, err)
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

func isValidCandidateBlobRef(trimmed string) bool {
	if trimmed == "" || strings.Contains(trimmed, "..") || strings.Contains(trimmed, `\`) {
		return false
	}
	baseID, sub, hasSlash := strings.Cut(trimmed, "/")
	if !hasSlash {
		return true
	}
	if !strings.HasPrefix(baseID, "d-") || sub == "" || strings.HasPrefix(sub, "/") || strings.HasSuffix(sub, "/") {
		return false
	}
	for part := range strings.SplitSeq(sub, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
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

	next := itemWithFeedback(item, fb, now)
	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.installDecisionLocked(next)
	out := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
	return out, nil
}

func itemWithFeedback(item *Item, fb Feedback, now time.Time) *Item {
	next := item.Clone()
	fbCopy := fb
	if fbCopy.Answers != nil {
		fbCopy.Answers = cloneQuestionAnswers(fbCopy.Answers)
	}
	if fbCopy.Attachments != nil {
		fbCopy.Attachments = cloneMediaSlice(fbCopy.Attachments)
	}
	if len(fbCopy.Annotations) > 0 {
		fbCopy.Annotations = NormalizeImageAnnotations(fbCopy.Annotations)
	} else if len(fbCopy.Answers) > 0 {
		var merged []ImageAnnotation
		for _, ans := range fbCopy.Answers {
			if len(ans.Annotations) > 0 {
				merged = append(merged, ans.Annotations...)
			}
		}
		fbCopy.Annotations = NormalizeImageAnnotations(merged)
	}
	if fbCopy.Starred != nil {
		fbCopy.Starred = append([]string(nil), fbCopy.Starred...)
	}
	if fbCopy.Eliminated != nil {
		fbCopy.Eliminated = append([]string(nil), fbCopy.Eliminated...)
	}
	if fbCopy.Data != nil {
		fbCopy.Data = RedactFeedbackData(fbCopy.Data)
	}
	next.Status = fb.Decision
	next.Feedback = &fbCopy
	next.Draft = nil
	if next.Ask != nil {
		next.Ask.AutoDecideAt = nil
	}
	next.UpdatedAt = now

	return next
}

// 仅在事务提交成功后安装终态并唤醒等待者。
func (s *Store) installDecisionLocked(next *Item) {
	id := next.ID
	s.items[id] = next
	s.cancelAskTimeoutLocked(id)

	if ch, waiting := s.waiters[id]; waiting {
		close(ch)
		delete(s.waiters, id)
	}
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
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      out.Clone(),
		Timestamp: now,
	})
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
		s.executeAskTimeout(itemID, expectedDeadline, 0)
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

func (s *Store) executeAskTimeout(id string, expectedDeadline time.Time, attempt int) {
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
		// 瞬时写入失败时保留原截止时间；重试仍经过暂停、人工决策和关闭检查。
		const maxRetries = 5
		if attempt < maxRetries {
			retryBase := s.timeoutRetryBase
			if retryBase <= 0 {
				retryBase = time.Second
			}
			s.timeoutTimers[id] = time.AfterFunc(retryBase<<attempt, func() {
				s.executeAskTimeout(id, expectedDeadline, attempt+1)
			})
		}
		s.mu.Unlock()
		slog.Error("persist ask timeout failed", "item_id", id, "attempt", attempt+1, "retry", attempt < maxRetries, "error", err)
		return
	}
	s.installDecisionLocked(next)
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
	return s.GetItemForUser("", id)
}

// GetItemForUser 只返回当前用户可见的条目，归属不匹配时按不存在处理。
func (s *Store) GetItemForUser(ownerUserID, id string) (*Item, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	item, ok := s.items[id]
	if !ok || !OwnerMatches(item.OwnerUserID, ownerUserID) {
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
	queueCfg := s.getModeForUserReadLocked(filter.OwnerUserID).Queue

	result := make([]*Item, 0, len(s.items))
	for _, item := range s.items {
		if !OwnerMatches(item.OwnerUserID, filter.OwnerUserID) {
			continue
		}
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
		if !OwnerMatches(item.OwnerUserID, filter.OwnerUserID) || !item.Status.IsTerminal() {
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
		next := item.Clone()
		if markCollected {
			ts := now
			next.CollectedAt = &ts
		}
		out = append(out, next)
	}
	if markCollected && len(out) > 0 {
		if err := s.repo.CommitChanges(StoreChanges{Items: out}); err != nil {
			return nil, err
		}
		for _, next := range out {
			s.items[next.ID] = next.Clone()
		}
	}
	return out, nil
}

const maxNoticeHistory = 2000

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

const userModePrefKeyPrefix = "mode:"

func isScopedMultiUserID(userID string) (string, bool) {
	uid := strings.TrimSpace(userID)
	if uid == "" || uid == DefaultUserID {
		return "", false
	}
	return uid, true
}

func validateAndNormalizeModeInput(next ModeConfig) (ModeConfig, error) {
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
	clean.QuietHours = NormalizeQuietHoursConfig(clean.QuietHours)
	if err := ValidateQuietHoursConfig(clean.QuietHours); err != nil {
		return ModeConfig{}, err
	}
	return clean, nil
}

func (s *Store) mergeInstanceModeFieldsLocked(base ModeConfig) ModeConfig {
	out := base.Clone()
	out.AutoSnapshotLocalFiles = s.mode.AutoSnapshotLocalFiles
	out.MCPToolGroups = NormalizeMCPToolGroupsConfig(s.mode.MCPToolGroups)
	return out
}

func (s *Store) defaultUserModeLocked() ModeConfig {
	return s.mergeInstanceModeFieldsLocked(DefaultModeConfig())
}

func (s *Store) loadUserModeFromRepo(uid string) (ModeConfig, bool) {
	if s.repo == nil {
		return ModeConfig{}, false
	}
	rec, err := s.repo.GetUserPreferences(userModePrefKeyPrefix + uid)
	if err != nil || rec == nil || !rec.Exists || len(rec.Preferences) == 0 {
		return ModeConfig{}, false
	}
	var loaded ModeConfig
	if err := json.Unmarshal(rec.Preferences, &loaded); err != nil {
		return ModeConfig{}, false
	}
	if !loaded.DefaultMode.IsValid() {
		loaded.DefaultMode = ModeManual
	}
	if strings.TrimSpace(loaded.AutoReply) == "" {
		loaded.AutoReply = DefaultModeConfig().AutoReply
	}
	if loaded.ProjectModes == nil {
		loaded.ProjectModes = map[string]RoutingMode{}
	}
	if !loaded.Queue.Order.IsValid() {
		loaded.Queue = DefaultQueueConfig()
	}
	if loaded.Queue.ProjectPriorities == nil {
		loaded.Queue.ProjectPriorities = map[string]ItemPriority{}
	}
	if !loaded.PopupRouting.Mode.IsValid() {
		loaded.PopupRouting.Mode = PopupRoutingFollowActive
	}
	loaded.QuietHours = NormalizeQuietHoursConfig(loaded.QuietHours)
	loaded.ShareDefaults = NormalizeShareDefaultsConfig(loaded.ShareDefaults)
	return loaded, true
}

// getModeForUserReadLocked 在持有 s.mu.RLock 或 s.mu.Lock 时安全读取用户专属模式配置。
func (s *Store) getModeForUserReadLocked(userID string) ModeConfig {
	uid, scoped := isScopedMultiUserID(userID)
	if !scoped {
		return s.mode.Clone()
	}
	if cached, ok := s.userModes[uid]; ok {
		return s.mergeInstanceModeFieldsLocked(cached)
	}
	if loaded, ok := s.loadUserModeFromRepo(uid); ok {
		return s.mergeInstanceModeFieldsLocked(loaded)
	}
	return s.defaultUserModeLocked()
}

// getModeForUserLocked 在持有 s.mu.Lock 时读取并缓存用户专属模式配置。
func (s *Store) getModeForUserLocked(userID string) ModeConfig {
	uid, scoped := isScopedMultiUserID(userID)
	if !scoped {
		return s.mode.Clone()
	}
	if cached, ok := s.userModes[uid]; ok {
		return s.mergeInstanceModeFieldsLocked(cached)
	}
	if loaded, ok := s.loadUserModeFromRepo(uid); ok {
		s.userModes[uid] = loaded.Clone()
		return s.mergeInstanceModeFieldsLocked(loaded)
	}
	return s.defaultUserModeLocked()
}

// GetMode 返回当前生效的决策路由模式配置副本。
func (s *Store) GetMode() ModeConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mode.Clone()
}

// GetModeForUser 按用户返回隔离的决策路由、免打扰与桌面弹窗策略；
// 单人模式（userID 为空或 default）退回实例全局 s.mode，保持 100% 兼容。
func (s *Store) GetModeForUser(userID string) ModeConfig {
	uid, scoped := isScopedMultiUserID(userID)
	if !scoped {
		return s.GetMode()
	}
	s.mu.RLock()
	if cached, ok := s.userModes[uid]; ok {
		out := s.mergeInstanceModeFieldsLocked(cached)
		s.mu.RUnlock()
		return out
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getModeForUserLocked(uid)
}

// SetMode 更新决策路由策略与队列配置、触发可选持久化回调并向前端广播 mode.changed 事件。
func (s *Store) SetMode(next ModeConfig) (ModeConfig, error) {
	clean, err := validateAndNormalizeModeInput(next)
	if err != nil {
		return ModeConfig{}, err
	}
	now := s.now().UTC()

	s.mu.Lock()
	// 兼容旧客户端 PUT /api/mode 未携带 popup_routing 字段时保留既有服务端弹窗路由配置
	if clean.PopupRouting.Mode == "" && strings.TrimSpace(clean.PopupRouting.ActiveDeviceID) == "" {
		clean.PopupRouting = s.mode.PopupRouting
	} else if !clean.PopupRouting.Mode.IsValid() {
		clean.PopupRouting.Mode = PopupRoutingFollowActive
	}
	// 兼容旧客户端 PUT /api/mode 未携带 share_defaults 字段时保留既有分享默认策略
	if clean.ShareDefaults == nil {
		clean.ShareDefaults = NormalizeShareDefaultsConfig(s.mode.ShareDefaults)
	} else {
		clean.ShareDefaults = NormalizeShareDefaultsConfig(clean.ShareDefaults)
	}
	// 兼容旧客户端 PUT /api/mode 未携带 mcp_tool_groups 字段时保留既有 MCP 工具分组开关
	if clean.MCPToolGroups == nil {
		clean.MCPToolGroups = NormalizeMCPToolGroupsConfig(s.mode.MCPToolGroups)
	} else {
		clean.MCPToolGroups = NormalizeMCPToolGroupsConfig(clean.MCPToolGroups)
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

// SetModeForUser 按用户独立持久化审阅路由、队列、免打扰与分享默认策略；
// 实例级字段（AutoSnapshotLocalFiles、MCPToolGroups）仅在 isAdmin=true 时允许修改并落盘。
func (s *Store) SetModeForUser(userID string, next ModeConfig, isAdmin bool) (ModeConfig, error) {
	uid, scoped := isScopedMultiUserID(userID)
	if !scoped {
		return s.SetMode(next)
	}
	clean, err := validateAndNormalizeModeInput(next)
	if err != nil {
		return ModeConfig{}, err
	}
	now := s.now().UTC()

	s.mu.Lock()
	prev := s.getModeForUserLocked(uid)
	if clean.PopupRouting.Mode == "" && strings.TrimSpace(clean.PopupRouting.ActiveDeviceID) == "" {
		clean.PopupRouting = prev.PopupRouting
	} else if !clean.PopupRouting.Mode.IsValid() {
		clean.PopupRouting.Mode = PopupRoutingFollowActive
	}
	if clean.ShareDefaults == nil {
		clean.ShareDefaults = NormalizeShareDefaultsConfig(prev.ShareDefaults)
	} else {
		clean.ShareDefaults = NormalizeShareDefaultsConfig(clean.ShareDefaults)
	}

	// 实例级配置收口：仅管理员可改，普通成员沿用当前实例策略
	if isAdmin {
		inst := s.mode.Clone()
		inst.AutoSnapshotLocalFiles = clean.AutoSnapshotLocalFiles
		if clean.MCPToolGroups != nil {
			inst.MCPToolGroups = NormalizeMCPToolGroupsConfig(clean.MCPToolGroups)
		}
		if s.onModeSave != nil {
			if saveErr := s.onModeSave(inst.Clone()); saveErr != nil {
				s.mu.Unlock()
				return ModeConfig{}, saveErr
			}
		}
		s.mode = inst
	}
	clean = s.mergeInstanceModeFieldsLocked(clean)

	if s.repo != nil {
		encoded, encErr := json.Marshal(clean)
		if encErr != nil {
			s.mu.Unlock()
			return ModeConfig{}, encErr
		}
		if _, saveErr := s.repo.UpsertUserPreferences(userModePrefKeyPrefix+uid, encoded, false, now); saveErr != nil {
			s.mu.Unlock()
			return ModeConfig{}, saveErr
		}
	}
	s.userModes[uid] = clean.Clone()
	out := clean.Clone()
	s.mu.Unlock()

	modeCopy := out.Clone()
	s.bus.Publish(Event{
		Type:        EventModeChanged,
		OwnerUserID: uid,
		Mode:        &modeCopy,
		Timestamp:   now,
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

// GetDesktopPopupRoutingForUser 返回指定用户的多桌面端弹窗路由策略。
func (s *Store) GetDesktopPopupRoutingForUser(userID string) DesktopPopupRoutingConfig {
	cfg := s.GetModeForUser(userID).PopupRouting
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

// SetDesktopPopupRoutingForUser 按用户独立持久化多桌面端弹窗路由策略。
func (s *Store) SetDesktopPopupRoutingForUser(userID string, next DesktopPopupRoutingConfig) (DesktopPopupRoutingConfig, error) {
	uid, scoped := isScopedMultiUserID(userID)
	if !scoped {
		return s.SetDesktopPopupRouting(next)
	}
	if !next.Mode.IsValid() {
		return DesktopPopupRoutingConfig{}, fmt.Errorf("%w: invalid popup routing mode %q", ErrInvalidInput, next.Mode)
	}
	now := s.now().UTC()
	next.ActiveDeviceID = strings.TrimSpace(next.ActiveDeviceID)
	next.ActiveDeviceName = strings.TrimSpace(next.ActiveDeviceName)
	next.UpdatedAt = now.Format(time.RFC3339)

	s.mu.Lock()
	updatedMode := s.getModeForUserLocked(uid)
	updatedMode.PopupRouting = next
	if s.repo != nil {
		encoded, encErr := json.Marshal(updatedMode)
		if encErr != nil {
			s.mu.Unlock()
			return DesktopPopupRoutingConfig{}, encErr
		}
		if _, saveErr := s.repo.UpsertUserPreferences(userModePrefKeyPrefix+uid, encoded, false, now); saveErr != nil {
			s.mu.Unlock()
			return DesktopPopupRoutingConfig{}, saveErr
		}
	}
	s.userModes[uid] = updatedMode.Clone()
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
