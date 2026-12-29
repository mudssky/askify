package tasksource

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

var (
	// ErrSourceNotFound 表示请求的外部任务源 ID 不存在。
	ErrSourceNotFound = errors.New("task source not found")
	// ErrInvalidSource 表示外部任务源配置参数非法。
	ErrInvalidSource = errors.New("invalid task source config")
	// ErrUnsupportedKind 表示尚未启用的外部任务源平台类型。
	ErrUnsupportedKind = errors.New("unsupported task source kind")
)

// SourceSummary 对外返回的脱敏任务源配置与同步状态摘要（严禁包含明文 Token）。
type SourceSummary struct {
	ID                  string                      `json:"id"`
	Name                string                      `json:"name"`
	Kind                core.TaskSourceKind         `json:"kind"`
	Enabled             bool                        `json:"enabled"`
	BaseURL             string                      `json:"base_url"`
	HasToken            bool                        `json:"has_token"`
	Scopes              []string                    `json:"scopes"`
	ProjectIDs          []string                    `json:"project_ids,omitempty"`
	GroupIDs            []string                    `json:"group_ids,omitempty"`
	FilterLabels        []string                    `json:"filter_labels,omitempty"`
	IncludeClosedDays   int                         `json:"include_closed_days"`
	IncludeSystemNotes  bool                        `json:"include_system_notes"`
	PollIntervalSeconds int                         `json:"poll_interval_seconds"`
	Mapping             core.TaskBoardMappingConfig `json:"mapping"`
	WorkspaceID         string                      `json:"workspace_id"`
	LastSyncedAt        string                      `json:"last_synced_at,omitempty"`
	LastError           string                      `json:"last_error,omitempty"`
	SyncedTasks         int                         `json:"synced_tasks"`
	Syncing             bool                        `json:"syncing"`
}

// SourceUpsertInput 表示新增或更新外部任务源的请求参数。
// 更新时若 Token 留空且 ClearToken 为 false，自动沿用服务端已保存的原 Token。
type SourceUpsertInput struct {
	ID                  string                      `json:"id,omitempty"`
	Name                string                      `json:"name"`
	Kind                core.TaskSourceKind         `json:"kind"`
	Enabled             *bool                       `json:"enabled,omitempty"`
	BaseURL             string                      `json:"base_url"`
	Token               string                      `json:"token,omitempty"`
	ClearToken          bool                        `json:"clear_token,omitempty"`
	Scopes              []string                    `json:"scopes,omitempty"`
	ProjectIDs          []string                    `json:"project_ids,omitempty"`
	GroupIDs            []string                    `json:"group_ids,omitempty"`
	FilterLabels        []string                    `json:"filter_labels,omitempty"`
	IncludeClosedDays   *int                        `json:"include_closed_days,omitempty"`
	IncludeSystemNotes  bool                        `json:"include_system_notes,omitempty"`
	PollIntervalSeconds *int                        `json:"poll_interval_seconds,omitempty"`
	Mapping             core.TaskBoardMappingConfig `json:"mapping,omitempty"`
}

// SyncSourceResult 返回单次外部任务源同步的结果统计。
type SyncSourceResult struct {
	SourceID string               `json:"source_id"`
	Result   workspace.SyncResult `json:"result"`
	Summary  SourceSummary        `json:"summary"`
	Error    string               `json:"error,omitempty"`
}

// CleanSourceInput 指定清理外部任务源本地投影数据的模式。
type CleanSourceInput struct {
	Mode          string `json:"mode"`                      // "prune_closed"（清理已关闭项）或 "clear_all"（清空全部投影）
	OlderThanDays int    `json:"older_than_days,omitempty"` // 仅 prune_closed 生效；<=0 表示清理全部已关闭项
	Resync        bool   `json:"resync,omitempty"`          // 清理完成后是否立即触发一次全量重同步
}

// CleanSourceResult 返回清理外部任务源本地投影的结果统计。
type CleanSourceResult struct {
	SourceID     string            `json:"source_id"`
	Mode         string            `json:"mode"`
	TasksDeleted int               `json:"tasks_deleted"`
	DocsDeleted  int               `json:"docs_deleted"`
	Summary      SourceSummary     `json:"summary"`
	SyncResult   *SyncSourceResult `json:"sync_result,omitempty"`
}

// SyncAllResult 返回全量外部任务源同步的汇总统计。
type SyncAllResult struct {
	SourcesSynced int                `json:"sources_synced"`
	TasksUpserted int                `json:"tasks_upserted"`
	TasksDeleted  int                `json:"tasks_deleted"`
	DocsUpserted  int                `json:"docs_upserted"`
	DocsDeleted   int                `json:"docs_deleted"`
	ElapsedMs     int64              `json:"elapsed_ms"`
	Results       []SyncSourceResult `json:"results"`
}

type sourceRuntimeState struct {
	cancel        context.CancelFunc
	lastSyncedAt  time.Time
	lastCursorAt  time.Time
	lastError     string
	syncedTasks   int
	syncing       bool
	mappingDigest string
}

// ManagerOptions 配置外部任务源管理器。
type ManagerOptions struct {
	Sources    []core.TaskSourceConfig
	Workspaces *workspace.Registry
	Providers  []Provider
	OnSave     func([]core.TaskSourceConfig) error
	OnProgress func(core.SyncProgressEvent)
	Now        func() time.Time
}

// Manager 统一管理所有外部任务源的配置持久化、脱敏摘要、单源/全量增量同步与后台定时轮询。
type Manager struct {
	// 只串行化投影落盘与源删除，不占用网络拉取时间，也不跨回调持有 mu。
	projectionMu sync.Mutex
	mu           sync.RWMutex
	sources      []core.TaskSourceConfig
	states       map[string]*sourceRuntimeState
	providers    map[core.TaskSourceKind]Provider
	workspaces   *workspace.Registry
	onSave       func([]core.TaskSourceConfig) error
	onProgress   func(core.SyncProgressEvent)
	now          func() time.Time
}

// NewManager 初始化外部任务源管理器（默认自动注册 GitLab / Gitea / GitHub Provider，若调用方未显式传入）。
func NewManager(opts ManagerOptions) *Manager {
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	m := &Manager{
		sources:    make([]core.TaskSourceConfig, 0, len(opts.Sources)),
		states:     map[string]*sourceRuntimeState{},
		providers:  map[core.TaskSourceKind]Provider{},
		workspaces: opts.Workspaces,
		onSave:     opts.OnSave,
		onProgress: opts.OnProgress,
		now:        nowFn,
	}
	if len(opts.Providers) == 0 {
		m.RegisterProvider(NewGitLabProvider())
		m.RegisterProvider(NewGiteaProvider())
		m.RegisterProvider(NewGitHubProvider())
	} else {
		for _, p := range opts.Providers {
			m.RegisterProvider(p)
		}
	}
	for _, src := range opts.Sources {
		cp := normalizeSourceConfig(src)
		if cp.ID == "" {
			continue
		}
		m.sources = append(m.sources, cp)
		m.states[cp.ID] = &sourceRuntimeState{
			mappingDigest: mappingDigest(cp),
		}
	}
	return m
}

// SetOnProgress 绑定或更新同步进度回调（供中心服务端将直连源进度实时广播给 SSE 前端）。
func (m *Manager) SetOnProgress(fn func(core.SyncProgressEvent)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.onProgress = fn
	m.mu.Unlock()
}

func (m *Manager) emitProgress(ev core.SyncProgressEvent) {
	if m == nil {
		return
	}
	m.mu.RLock()
	fn := m.onProgress
	m.mu.RUnlock()
	if fn != nil {
		fn(ev)
	}
}

// RegisterProvider 注册或替换指定平台的任务源 Provider（如 gitlab / gitea / github）。
func (m *Manager) RegisterProvider(p Provider) {
	if m == nil || p == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.providers[p.Kind()] = p
}

// SupportedKinds 返回当前服务端已注册实现的平台类型列表。
func (m *Manager) SupportedKinds() []core.TaskSourceKind {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]core.TaskSourceKind, 0, len(m.providers))
	for _, k := range []core.TaskSourceKind{core.TaskSourceGitLab, core.TaskSourceGitea, core.TaskSourceGitHub} {
		if _, ok := m.providers[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// List 返回全部已配置外部任务源的脱敏摘要（绝不暴露明文 Token）。
func (m *Manager) List() []SourceSummary {
	m.mu.RLock()
	defer m.mu.RUnlock()

	wsCounts := m.readWorkspaceTaskCountsLocked()
	out := make([]SourceSummary, 0, len(m.sources))
	for _, src := range m.sources {
		out = append(out, m.buildSummaryLocked(src, wsCounts))
	}
	return out
}

// DisabledWorkspaceIDs 返回当前已暂停（enabled=false）外部任务源对应的工作区 ID 集合，
// 用于在任务页隐藏未启用来源同时保留其本地 SQLite 缓存以便重新开启后秒恢复。
func (m *Manager) DisabledWorkspaceIDs() map[string]bool {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	var disabled map[string]bool
	for _, src := range m.sources {
		if src.EffectiveEnabled() {
			continue
		}
		if wsID := src.WorkspaceID(); wsID != "" {
			if disabled == nil {
				disabled = make(map[string]bool)
			}
			disabled[wsID] = true
		}
	}
	return disabled
}

// Upsert 新增或更新外部任务源并持久化到 config.json。
func (m *Manager) Upsert(input SourceUpsertInput) (SourceSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	kind := core.TaskSourceKind(strings.ToLower(strings.TrimSpace(string(input.Kind))))
	if !kind.IsValid() {
		return SourceSummary{}, fmt.Errorf("%w: unknown source kind %q", ErrInvalidSource, input.Kind)
	}
	if _, ok := m.providers[kind]; !ok {
		return SourceSummary{}, fmt.Errorf("%w: provider %q is not yet enabled", ErrUnsupportedKind, kind)
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		return SourceSummary{}, fmt.Errorf("%w: name is required", ErrInvalidSource)
	}

	id := strings.TrimSpace(input.ID)
	existingIdx := -1
	if id != "" {
		for i := range m.sources {
			if m.sources[i].ID == id {
				existingIdx = i
				break
			}
		}
	}
	if id == "" {
		id = generateSourceID(kind)
	}

	token := strings.TrimSpace(input.Token)
	if existingIdx >= 0 && token == "" && !input.ClearToken {
		token = m.sources[existingIdx].Token
	}

	cfg := normalizeSourceConfig(core.TaskSourceConfig{
		ID:                  id,
		Name:                name,
		Kind:                kind,
		Enabled:             input.Enabled,
		BaseURL:             input.BaseURL,
		Token:               token,
		Scopes:              input.Scopes,
		ProjectIDs:          input.ProjectIDs,
		GroupIDs:            input.GroupIDs,
		FilterLabels:        input.FilterLabels,
		IncludeClosedDays:   input.IncludeClosedDays,
		IncludeSystemNotes:  input.IncludeSystemNotes,
		PollIntervalSeconds: input.PollIntervalSeconds,
		Mapping:             input.Mapping,
	})
	if cfg.NormalizedBaseURL() == "" {
		return SourceSummary{}, fmt.Errorf("%w: base_url must be a valid http:// or https:// URL", ErrInvalidSource)
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return SourceSummary{}, fmt.Errorf("%w: access token is required", ErrInvalidSource)
	}
	if err := validateScopeConstraints(cfg); err != nil {
		return SourceSummary{}, err
	}

	nextSources := make([]core.TaskSourceConfig, len(m.sources))
	for i := range m.sources {
		nextSources[i] = m.sources[i].Clone()
	}
	if existingIdx >= 0 {
		nextSources[existingIdx] = cfg.Clone()
	} else {
		nextSources = append(nextSources, cfg.Clone())
	}

	if m.onSave != nil {
		if err := m.onSave(cloneSourceSlice(nextSources)); err != nil {
			return SourceSummary{}, fmt.Errorf("persist task sources: %w", err)
		}
	}

	m.sources = nextSources
	st := m.states[cfg.ID]
	if st == nil {
		st = &sourceRuntimeState{}
		m.states[cfg.ID] = st
	}
	// 如果映射规则、范围或地址改动，清空增量游标以便下次同步按新规则全量重投影。
	newDigest := mappingDigest(cfg)
	if st.mappingDigest != newDigest {
		st.lastCursorAt = time.Time{}
		st.mappingDigest = newDigest
	}

	wsCounts := m.readWorkspaceTaskCountsLocked()
	return m.buildSummaryLocked(cfg, wsCounts), nil
}

// Delete 删除指定外部任务源、持久化配置并清理对应 SQLite 投影数据。
func (m *Manager) Delete(id string) error {
	m.projectionMu.Lock()
	defer m.projectionMu.Unlock()
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return ErrSourceNotFound
	}

	m.mu.Lock()
	idx := -1
	var removed core.TaskSourceConfig
	for i := range m.sources {
		if m.sources[i].ID == targetID {
			idx = i
			removed = m.sources[i].Clone()
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return ErrSourceNotFound
	}

	nextSources := make([]core.TaskSourceConfig, 0, len(m.sources)-1)
	for i := range m.sources {
		if i != idx {
			nextSources = append(nextSources, m.sources[i].Clone())
		}
	}
	if m.onSave != nil {
		if err := m.onSave(cloneSourceSlice(nextSources)); err != nil {
			m.mu.Unlock()
			return fmt.Errorf("persist task sources: %w", err)
		}
	}
	m.sources = nextSources
	if st := m.states[targetID]; st != nil && st.cancel != nil {
		st.cancel()
	}
	delete(m.states, targetID)
	ws := m.workspaces
	m.mu.Unlock()

	if ws != nil && removed.WorkspaceID() != "" {
		if _, err := ws.DeleteWorkspace(removed.WorkspaceID()); err != nil {
			return fmt.Errorf("remove source projection: %w", err)
		}
	}
	return nil
}

// TestConnection 测试指定配置（或已保存源 ID 的当前凭据）与外部平台的连通性。
func (m *Manager) TestConnection(ctx context.Context, input SourceUpsertInput) (TestResult, error) {
	m.mu.RLock()
	kind := core.TaskSourceKind(strings.ToLower(strings.TrimSpace(string(input.Kind))))
	token := strings.TrimSpace(input.Token)
	if token == "" && strings.TrimSpace(input.ID) != "" && !input.ClearToken {
		for _, src := range m.sources {
			if src.ID == strings.TrimSpace(input.ID) {
				token = src.Token
				if kind == "" {
					kind = src.Kind
				}
				break
			}
		}
	}
	provider, ok := m.providers[kind]
	m.mu.RUnlock()

	if !kind.IsValid() {
		return TestResult{OK: false, Message: "不支持的数据源平台类型"}, fmt.Errorf("%w: %q", ErrInvalidSource, input.Kind)
	}
	if !ok {
		return TestResult{OK: false, Message: "该平台暂未启用"}, fmt.Errorf("%w: %q", ErrUnsupportedKind, kind)
	}

	cfg := normalizeSourceConfig(core.TaskSourceConfig{
		ID:                  strings.TrimSpace(input.ID),
		Name:                strings.TrimSpace(input.Name),
		Kind:                kind,
		BaseURL:             input.BaseURL,
		Token:               token,
		Scopes:              input.Scopes,
		ProjectIDs:          input.ProjectIDs,
		GroupIDs:            input.GroupIDs,
		FilterLabels:        input.FilterLabels,
		IncludeClosedDays:   input.IncludeClosedDays,
		IncludeSystemNotes:  input.IncludeSystemNotes,
		PollIntervalSeconds: input.PollIntervalSeconds,
		Mapping:             input.Mapping,
	})
	if cfg.NormalizedBaseURL() == "" {
		return TestResult{OK: false, Message: "实例地址必须是合法的 http:// 或 https:// URL"}, ErrInvalidSource
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return TestResult{OK: false, Message: "请填写有效的 Access Token"}, ErrInvalidSource
	}
	if err := validateScopeConstraints(cfg); err != nil {
		return TestResult{OK: false, Message: err.Error()}, err
	}

	return provider.TestConnection(ctx, cfg)
}

// Clean 清理指定外部任务源的本地 SQLite 投影数据（支持清理历史已关闭任务，或清空全部后按需全量重同步）。
func (m *Manager) Clean(ctx context.Context, id string, input CleanSourceInput) (CleanSourceResult, error) {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return CleanSourceResult{}, ErrSourceNotFound
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode == "" {
		mode = "prune_closed"
	}
	if mode != "prune_closed" && mode != "clear_all" {
		return CleanSourceResult{}, fmt.Errorf("%w: unsupported clean mode %q", ErrInvalidSource, input.Mode)
	}

	m.mu.Lock()
	var cfg core.TaskSourceConfig
	found := false
	for _, src := range m.sources {
		if src.ID == targetID {
			cfg = src.Clone()
			found = true
			break
		}
	}
	if !found {
		m.mu.Unlock()
		return CleanSourceResult{}, ErrSourceNotFound
	}
	ws := m.workspaces
	now := m.now().UTC()
	m.mu.Unlock()

	out := CleanSourceResult{
		SourceID: cfg.ID,
		Mode:     mode,
	}

	if ws != nil && cfg.WorkspaceID() != "" {
		if mode == "clear_all" {
			// 先读取清理前的数量便于反馈
			prevCounts := 0
			for _, w := range ws.List() {
				if w.ID == cfg.WorkspaceID() {
					prevCounts = w.ActiveTasks + w.ArchivedTasks
					break
				}
			}
			deleted, err := ws.DeleteWorkspace(cfg.WorkspaceID())
			if err != nil {
				return out, err
			}
			if deleted {
				out.TasksDeleted = prevCounts
			}
			m.mu.Lock()
			if st := m.states[cfg.ID]; st != nil {
				st.lastCursorAt = time.Time{}
				st.syncedTasks = 0
				st.lastError = ""
			}
			m.mu.Unlock()
		} else {
			cutoffDate := ""
			if input.OlderThanDays > 0 {
				cutoffDate = now.AddDate(0, 0, -input.OlderThanDays).Format("2006-01-02")
			}
			tDel, dDel, err := ws.PruneArchivedTasks(cfg.WorkspaceID(), cutoffDate)
			if err != nil {
				return out, err
			}
			out.TasksDeleted = tDel
			out.DocsDeleted = dDel
		}
	}

	if input.Resync {
		syncRes, syncErr := m.SyncOne(ctx, cfg.ID, true)
		out.SyncResult = &syncRes
		out.Summary = syncRes.Summary
		if syncErr != nil {
			return out, syncErr
		}
		return out, nil
	}

	m.mu.Lock()
	wsCounts := m.readWorkspaceTaskCountsLocked()
	if st := m.states[cfg.ID]; st != nil {
		st.syncedTasks = wsCounts[cfg.WorkspaceID()]
	}
	out.Summary = m.buildSummaryLocked(cfg, wsCounts)
	m.mu.Unlock()
	return out, nil
}

func validateScopeConstraints(cfg core.TaskSourceConfig) error {
	for _, sc := range cfg.EffectiveScopes() {
		if sc == "all" && len(cfg.ProjectIDs) == 0 && len(cfg.GroupIDs) == 0 {
			return fmt.Errorf("%w: 拉取「全部 Issue (all)」时请至少指定一个项目或群组，避免全实例拉取触发限流", ErrInvalidSource)
		}
	}
	return nil
}

// SyncOptions 描述单次外部任务源同步的范围与回看起始时间。
type SyncOptions struct {
	Full             bool      // true 表示忽略增量游标执行完整对账（仍按哈希跳过未变动项）
	Since            time.Time // 非零且 !Full 时，覆盖默认游标从该时间点起回看同步
	TargetExternalID string    // 可选：仅拉取并强制刷新单条外部工单（如 owner/repo#42）
	TargetRelDir     string    // 可选：目标工单的本地投影 rel_dir（远端删除时用于清理）
}

// ResolveSourceID 按任务源 ID 或对应工作区 ID（src-<id>）查找服务端托管的外部任务源。
func (m *Manager) ResolveSourceID(idOrWorkspaceID string) (string, bool) {
	if m == nil {
		return "", false
	}
	target := strings.TrimSpace(idOrWorkspaceID)
	if target == "" {
		return "", false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, src := range m.sources {
		if src.ID == target || src.WorkspaceID() == target {
			return src.ID, true
		}
	}
	return "", false
}

// SyncOne 立即同步单个外部任务源并写入中心工作区 SQLite 投影（自动触发 workspace.updated SSE）。
func (m *Manager) SyncOne(ctx context.Context, id string, forceFull bool) (SyncSourceResult, error) {
	return m.SyncOneWithOptions(ctx, id, SyncOptions{Full: forceFull})
}

// SyncOneWithOptions 按指定回看窗口或全量模式立即同步单个外部任务源。
func (m *Manager) SyncOneWithOptions(ctx context.Context, id string, opts SyncOptions) (SyncSourceResult, error) {
	targetID := strings.TrimSpace(id)
	if targetID == "" {
		return SyncSourceResult{}, ErrSourceNotFound
	}

	m.mu.Lock()
	var cfg core.TaskSourceConfig
	found := false
	for _, src := range m.sources {
		if src.ID == targetID || src.WorkspaceID() == targetID {
			cfg = src.Clone()
			found = true
			break
		}
	}
	if !found {
		m.mu.Unlock()
		return SyncSourceResult{}, ErrSourceNotFound
	}
	provider, ok := m.providers[cfg.Kind]
	if !ok {
		m.mu.Unlock()
		return SyncSourceResult{}, fmt.Errorf("%w: %s", ErrUnsupportedKind, cfg.Kind)
	}
	st := m.states[cfg.ID]
	if st == nil {
		st = &sourceRuntimeState{}
		m.states[cfg.ID] = st
	}
	if st.syncing {
		wsCounts := m.readWorkspaceTaskCountsLocked()
		summary := m.buildSummaryLocked(cfg, wsCounts)
		m.mu.Unlock()
		return SyncSourceResult{SourceID: cfg.ID, Summary: summary}, nil
	}
	syncCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	st.cancel = cancel
	st.syncing = true
	cursorAt := st.lastCursorAt
	if opts.Full {
		cursorAt = time.Time{}
	} else if !opts.Since.IsZero() {
		cursorAt = opts.Since.UTC()
	}
	ws := m.workspaces
	now := m.now().UTC()
	m.mu.Unlock()

	targetExtID := strings.TrimSpace(opts.TargetExternalID)
	var existingHashes map[string]string
	if ws != nil && targetExtID == "" {
		if h, err := ws.GetHashes(cfg.WorkspaceID()); err == nil && h != nil && h.Exists {
			existingHashes = h.Hashes
		} else {
			// 服务端尚无该工作区记录，强制做一次全量拉取
			cursorAt = time.Time{}
		}
	}

	runID := fmt.Sprintf("srv-%s-%d", cfg.ID, now.UnixNano())
	initMsg := "正在拉取远端任务…"
	if targetExtID != "" {
		initMsg = fmt.Sprintf("正在刷新工单 %s…", targetExtID)
	}
	m.emitProgress(core.SyncProgressEvent{
		RunID:       runID,
		SourceID:    cfg.ID,
		SourceName:  cfg.Name,
		WorkspaceID: cfg.WorkspaceID(),
		Host:        "server",
		Phase:       "fetching",
		Message:     initMsg,
	})

	payload, syncErr := provider.Sync(syncCtx, cfg, SyncCursor{
		UpdatedAfter:     cursorAt,
		TargetExternalID: targetExtID,
		TargetRelDir:     strings.TrimSpace(opts.TargetRelDir),
		ExistingHashes:   existingHashes,
		Now:              now,
		OnProgress: func(phase, message string, current, total int) {
			m.emitProgress(core.SyncProgressEvent{
				RunID:       runID,
				SourceID:    cfg.ID,
				SourceName:  cfg.Name,
				WorkspaceID: cfg.WorkspaceID(),
				Host:        "server",
				Phase:       phase,
				Message:     message,
				Current:     current,
				Total:       total,
			})
		},
	})

	var wsRes workspace.SyncResult
	if syncErr == nil && ws != nil {
		m.emitProgress(core.SyncProgressEvent{
			RunID:       runID,
			SourceID:    cfg.ID,
			SourceName:  cfg.Name,
			WorkspaceID: cfg.WorkspaceID(),
			Host:        "server",
			Phase:       "pushing",
			Message:     "正在写入中心投影库…",
		})
		m.projectionMu.Lock()
		if syncErr = syncCtx.Err(); syncErr == nil {
			wsRes, syncErr = ws.SyncExternal(payload)
		}
		m.projectionMu.Unlock()
	}

	if syncErr != nil {
		m.emitProgress(core.SyncProgressEvent{
			RunID:       runID,
			SourceID:    cfg.ID,
			SourceName:  cfg.Name,
			WorkspaceID: cfg.WorkspaceID(),
			Host:        "server",
			Phase:       "error",
			Message:     "同步失败",
			Error:       syncErr.Error(),
		})
	} else {
		msg := "已是最新（无变动）"
		if targetExtID != "" && wsRes.TasksDeleted > 0 {
			msg = fmt.Sprintf("工单 %s 已在远端删除，已从本地看板移除", targetExtID)
		} else if wsRes.TasksUpserted > 0 || wsRes.DocsUpserted > 0 {
			msg = fmt.Sprintf("同步完成（任务 +%d / 文档 +%d）", wsRes.TasksUpserted, wsRes.DocsUpserted)
		} else if wsRes.TasksDeleted > 0 {
			msg = fmt.Sprintf("同步完成（已清理移除项 %d）", wsRes.TasksDeleted)
		}
		m.emitProgress(core.SyncProgressEvent{
			RunID:         runID,
			SourceID:      cfg.ID,
			SourceName:    cfg.Name,
			WorkspaceID:   cfg.WorkspaceID(),
			Host:          "server",
			Phase:         "done",
			Message:       msg,
			TasksUpserted: wsRes.TasksUpserted,
			DocsUpserted:  wsRes.DocsUpserted,
		})
	}

	m.mu.Lock()
	// 同名源可能已被删除并重新创建；旧调用不能改写新源的状态及游标。
	if m.states[cfg.ID] != st {
		m.mu.Unlock()
		return SyncSourceResult{SourceID: cfg.ID}, ErrSourceNotFound
	}
	st.cancel = nil
	st.syncing = false
	if syncErr != nil {
		st.lastError = syncErr.Error()
	} else {
		st.lastError = ""
		st.lastSyncedAt = now
		// 单条工单刷新不推进整源增量游标，避免跳过同时间窗口内其他工单的更新
		if targetExtID == "" {
			// 留出 2 秒重叠窗口，防止时钟轻微漂移遗漏边界更新
			st.lastCursorAt = now.Add(-2 * time.Second)
		}
	}
	wsCounts := m.readWorkspaceTaskCountsLocked()
	if c, ok := wsCounts[cfg.WorkspaceID()]; ok {
		st.syncedTasks = c
	}
	summary := m.buildSummaryLocked(cfg, wsCounts)
	m.mu.Unlock()

	out := SyncSourceResult{
		SourceID: cfg.ID,
		Result:   wsRes,
		Summary:  summary,
	}
	if syncErr != nil {
		out.Error = syncErr.Error()
	}
	return out, syncErr
}

// SyncAll 同步全部已启用的外部任务源（与工作区顶栏「增量同步」联动）。
func (m *Manager) SyncAll(ctx context.Context) SyncAllResult {
	return m.SyncAllWithOptions(ctx, SyncOptions{})
}

// SyncAllWithOptions 按指定回看窗口或全量模式同步全部已启用的外部任务源。
func (m *Manager) SyncAllWithOptions(ctx context.Context, opts SyncOptions) SyncAllResult {
	start := time.Now()
	m.mu.RLock()
	var ids []string
	for _, src := range m.sources {
		if src.EffectiveEnabled() {
			ids = append(ids, src.ID)
		}
	}
	m.mu.RUnlock()

	agg := SyncAllResult{
		Results: make([]SyncSourceResult, 0, len(ids)),
	}
	for _, id := range ids {
		res, err := m.SyncOneWithOptions(ctx, id, opts)
		agg.Results = append(agg.Results, res)
		if err == nil {
			agg.SourcesSynced++
			agg.TasksUpserted += res.Result.TasksUpserted
			agg.TasksDeleted += res.Result.TasksDeleted
			agg.DocsUpserted += res.Result.DocsUpserted
			agg.DocsDeleted += res.Result.DocsDeleted
		}
	}
	agg.ElapsedMs = time.Since(start).Milliseconds()
	return agg
}

// StartBackgroundSync 在中心服务进程内启动轻量定时调度器，按每个数据源各自的轮询间隔自动增量同步。
func (m *Manager) StartBackgroundSync(ctx context.Context) {
	if m == nil {
		return
	}
	go func() {
		// 启动后延迟 3 秒做一次初始同步，避免阻塞主服务启动端口监听
		initTimer := time.NewTimer(3 * time.Second)
		defer initTimer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-initTimer.C:
			m.syncDueSources(ctx)
		}

		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.syncDueSources(ctx)
			}
		}
	}()
}

func (m *Manager) syncDueSources(ctx context.Context) {
	now := m.now().UTC()
	m.mu.RLock()
	var dueIDs []string
	for _, src := range m.sources {
		if !src.EffectiveEnabled() {
			continue
		}
		st := m.states[src.ID]
		if st != nil && st.syncing {
			continue
		}
		intervalSec := src.EffectivePollIntervalSeconds()
		if intervalSec <= 0 {
			// 显式设为 0 表示仅手动触发同步，不走后台定时轮询
			continue
		}
		interval := time.Duration(intervalSec) * time.Second
		if st == nil || st.lastSyncedAt.IsZero() || now.Sub(st.lastSyncedAt) >= interval {
			dueIDs = append(dueIDs, src.ID)
		}
	}
	m.mu.RUnlock()

	for _, id := range dueIDs {
		if ctx.Err() != nil {
			return
		}
		_, _ = m.SyncOne(ctx, id, false)
	}
}

func (m *Manager) readWorkspaceTaskCountsLocked() map[string]int {
	counts := map[string]int{}
	if m.workspaces == nil {
		return counts
	}
	for _, ws := range m.workspaces.List() {
		counts[ws.ID] = ws.ActiveTasks + ws.ArchivedTasks
	}
	return counts
}

func (m *Manager) buildSummaryLocked(src core.TaskSourceConfig, wsCounts map[string]int) SourceSummary {
	st := m.states[src.ID]
	wsID := src.WorkspaceID()
	syncedTasks := wsCounts[wsID]
	lastSyncedAt := ""
	lastError := ""
	syncing := false
	if st != nil {
		if !st.lastSyncedAt.IsZero() {
			lastSyncedAt = st.lastSyncedAt.UTC().Format(time.RFC3339)
		}
		lastError = st.lastError
		syncing = st.syncing
		if syncedTasks == 0 && st.syncedTasks > 0 {
			syncedTasks = st.syncedTasks
		}
	}
	return SourceSummary{
		ID:                  src.ID,
		Name:                src.Name,
		Kind:                src.Kind,
		Enabled:             src.EffectiveEnabled(),
		BaseURL:             src.NormalizedBaseURL(),
		HasToken:            strings.TrimSpace(src.Token) != "",
		Scopes:              src.EffectiveScopes(),
		ProjectIDs:          append([]string(nil), src.ProjectIDs...),
		GroupIDs:            append([]string(nil), src.GroupIDs...),
		FilterLabels:        append([]string(nil), src.FilterLabels...),
		IncludeClosedDays:   src.EffectiveIncludeClosedDays(),
		IncludeSystemNotes:  src.IncludeSystemNotes,
		PollIntervalSeconds: src.EffectivePollIntervalSeconds(),
		Mapping:             src.Mapping.Clone(),
		WorkspaceID:         wsID,
		LastSyncedAt:        lastSyncedAt,
		LastError:           lastError,
		SyncedTasks:         syncedTasks,
		Syncing:             syncing,
	}
}

func normalizeSourceConfig(src core.TaskSourceConfig) core.TaskSourceConfig {
	cp := src.Clone()
	cp.ID = sanitizeSourceID(cp.ID)
	cp.Name = strings.TrimSpace(cp.Name)
	cp.Kind = core.TaskSourceKind(strings.ToLower(strings.TrimSpace(string(cp.Kind))))
	if cp.Kind == core.TaskSourceGitHub && strings.TrimSpace(cp.BaseURL) == "" {
		cp.BaseURL = "https://github.com"
	}
	cp.BaseURL = cp.NormalizedBaseURL()
	cp.Token = strings.TrimSpace(cp.Token)
	cp.Scopes = cp.EffectiveScopes()
	cp.ProjectIDs = cleanAliasSlice(cp.ProjectIDs)
	cp.GroupIDs = cleanAliasSlice(cp.GroupIDs)
	cp.FilterLabels = cleanAliasSlice(cp.FilterLabels)
	closedDays := cp.EffectiveIncludeClosedDays()
	cp.IncludeClosedDays = &closedDays
	pollSec := cp.EffectivePollIntervalSeconds()
	cp.PollIntervalSeconds = &pollSec
	enabled := cp.EffectiveEnabled()
	cp.Enabled = &enabled
	return cp
}

func sanitizeSourceID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func generateSourceID(kind core.TaskSourceKind) string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%s-%s", kind, hex.EncodeToString(buf))
}

func cloneSourceSlice(in []core.TaskSourceConfig) []core.TaskSourceConfig {
	out := make([]core.TaskSourceConfig, 0, len(in))
	for _, s := range in {
		out = append(out, s.Clone())
	}
	return out
}

func mappingDigest(src core.TaskSourceConfig) string {
	parts := []string{
		src.BaseURL,
		strings.Join(src.Scopes, ","),
		strings.Join(src.ProjectIDs, ","),
		strings.Join(src.GroupIDs, ","),
		strings.Join(src.FilterLabels, ","),
		fmt.Sprintf("%d:%v", src.EffectiveIncludeClosedDays(), src.IncludeSystemNotes),
		strings.Join(src.Mapping.StatusLabels.Todo, ","),
		strings.Join(src.Mapping.StatusLabels.InProgress, ","),
		strings.Join(src.Mapping.StatusLabels.Blocked, ","),
		strings.Join(src.Mapping.StatusLabels.Completed, ","),
		strings.Join(src.Mapping.PriorityLabels.P0, ","),
		strings.Join(src.Mapping.PriorityLabels.P1, ","),
		strings.Join(src.Mapping.PriorityLabels.P2, ","),
		strings.Join(src.Mapping.PriorityLabels.P3, ","),
	}
	return sha256HexString(strings.Join(parts, "|"))
}
