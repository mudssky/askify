package workspace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	maxSyncedDocBytes = 512 * 1024 // 单篇同步进 SQLite 的 Markdown 上限 512KB（超长保留截断提示）
	maxSubScanDepth   = 2          // 最多向下扫描 2 层子仓（覆盖 agents/x、infra/x、apps/x）
)

var (
	// ErrWorkspaceNotFound 表示请求的工作区 ID 不存在。
	ErrWorkspaceNotFound = errors.New("workspace not found")
	// ErrInvalidDocPath 表示请求的文档路径非法或越出允许边界。
	ErrInvalidDocPath = errors.New("invalid document path")
)

var ignoredScanDirs = map[string]bool{
	".git":         true,
	".hg":          true,
	".svn":         true,
	".fernflow":    true,
	".trellis":     true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"reference":    true,
	"archive":      true,
	"forks":        true,
	"live":         true,
	".venv":        true,
	"__pycache__":  true,
}

type discoveredWorkspace struct {
	id          string
	explicitID  bool
	name        string
	relPath     string
	rootPath    string
	repoKey     string
	kind        FrameworkKind
	fernflowDir string
	trellisDir  string
}

func (w *discoveredWorkspace) primaryDataDir() (string, string) {
	if w.fernflowDir != "" {
		return w.fernflowDir, ".fernflow"
	}
	return w.trellisDir, ".trellis"
}

// ChangeCallback 在工作区同步产生实质增量变更时触发（用于广播 SSE 刷新事件）。
type ChangeCallback func(res SyncResult, sourceMode, sourceHost string)

// Registry 协调本地只读挂载目录增量扫描、跨机 CLI 增量推送与底层工作区仓储（SQLite / PostgreSQL）。
type Registry struct {
	mounts    []core.WorkspaceMount
	store     Repository
	syncMu    sync.Mutex
	cbMu      sync.RWMutex
	onChanged ChangeCallback
	hostName  string
	now       func() time.Time
	synced    bool
}

// NewRegistry 创建内存 SQLite 投影的观测注册表（适合单测与临时只读预览）。
func NewRegistry(mounts []core.WorkspaceMount) *Registry {
	st, err := NewStore(":memory:")
	if err != nil {
		panic(fmt.Sprintf("init in-memory workspace sqlite: %v", err))
	}
	return NewRegistryWithRepository(st, mounts)
}

// NewRegistryWithDB 打开持久化 SQLite 投影库（<dataDir>/workspaces.db）并绑定可选本地只读挂载目录。
// 即使 mounts 为空也返回可用实例，以便接收跨机 CLI（askify workspace sync）推送的远端工作区。
func NewRegistryWithDB(dbPath string, mounts []core.WorkspaceMount) (*Registry, error) {
	st, err := NewStore(dbPath)
	if err != nil {
		return nil, err
	}
	return NewRegistryWithRepository(st, mounts), nil
}

// NewRegistryWithPostgres 连接 PostgreSQL 数据库并初始化工作区观测台注册表。
func NewRegistryWithPostgres(dsn string, mounts []core.WorkspaceMount) (*Registry, error) {
	st, err := NewPostgresStore(dsn)
	if err != nil {
		return nil, err
	}
	return NewRegistryWithRepository(st, mounts), nil
}

// NewRegistryWithPostgresDB 复用已迁移就绪的 PostgreSQL *sql.DB 连接池创建工作区观测台注册表。
func NewRegistryWithPostgresDB(db *sql.DB, location string, mounts []core.WorkspaceMount) (*Registry, error) {
	st, err := NewPostgresStoreWithDB(db, location)
	if err != nil {
		return nil, err
	}
	return NewRegistryWithRepository(st, mounts), nil
}

// NewRegistryWithRepository 基于任意 workspace.Repository 实现构造观测台注册表。
func NewRegistryWithRepository(repo Repository, mounts []core.WorkspaceMount) *Registry {
	h, _ := os.Hostname()
	return &Registry{
		mounts:   append([]core.WorkspaceMount(nil), mounts...),
		store:    repo,
		hostName: strings.TrimSpace(h),
		now:      time.Now,
	}
}

// DBDriver 返回底层工作区仓储的驱动标识（如 "sqlite" / "postgres"）。
func (r *Registry) DBDriver() string {
	if r == nil || r.store == nil {
		return "unknown"
	}
	return r.store.Driver()
}

// StorageLocation 返回底层工作区仓储的人类可读位置描述（已脱敏口令）。
func (r *Registry) StorageLocation() string {
	if r == nil || r.store == nil {
		return ""
	}
	return r.store.Location()
}

// Close 关闭底层 SQLite 投影库连接。
func (r *Registry) Close() error {
	if r == nil || r.store == nil {
		return nil
	}
	return r.store.Close()
}

// SetNowForTest 允许测试注入固定时间点以确定性校验过期与时间窗逻辑。
func (r *Registry) SetNowForTest(fn func() time.Time) {
	if fn != nil {
		r.now = fn
	}
}

// SetOnChanged 注册同步产生实质变更时的回调（空同步不会触发）。
func (r *Registry) SetOnChanged(fn ChangeCallback) {
	if r == nil {
		return
	}
	r.cbMu.Lock()
	r.onChanged = fn
	r.cbMu.Unlock()
}

func (r *Registry) notifyChanged(res SyncResult, sourceMode, sourceHost string) {
	if r == nil || !res.HasChanges() {
		return
	}
	r.cbMu.RLock()
	fn := r.onChanged
	r.cbMu.RUnlock()
	if fn != nil {
		fn(res, sourceMode, sourceHost)
	}
}

func cloneMounts(src []core.WorkspaceMount) []core.WorkspaceMount {
	if len(src) == 0 {
		return []core.WorkspaceMount{}
	}
	out := make([]core.WorkspaceMount, len(src))
	for i, m := range src {
		cp := m
		if m.ScanSub != nil {
			v := *m.ScanSub
			cp.ScanSub = &v
		}
		out[i] = cp
	}
	return out
}

// Mounts 返回当前已配置的本地工作区挂载目录副本。
func (r *Registry) Mounts() []core.WorkspaceMount {
	if r == nil {
		return []core.WorkspaceMount{}
	}
	r.syncMu.Lock()
	defer r.syncMu.Unlock()
	return cloneMounts(r.mounts)
}

// SetMounts 动态更新本地只读挂载目录并立即执行一次全量对齐扫描（包括清理已移除挂载对应的本地工作区投影，保留 builtin / remote / external）。
func (r *Registry) SetMounts(mounts []core.WorkspaceMount) (SyncResult, error) {
	if r == nil {
		return SyncResult{}, nil
	}
	r.syncMu.Lock()
	r.mounts = cloneMounts(mounts)
	r.synced = false
	r.syncMu.Unlock()
	return r.syncLocal(true)
}

// StartBackgroundSync 启动轻量后台定时增量同步；动态新增本地挂载后也会自动开始定时刷新。
func (r *Registry) StartBackgroundSync(ctx context.Context, interval time.Duration) {
	if r == nil {
		return
	}
	if interval <= 0 {
		interval = 2 * time.Minute
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if len(r.Mounts()) == 0 {
					continue
				}
				_, _ = r.SyncLocal()
			}
		}
	}()
}

func (r *Registry) ensureInitialSync() {
	r.syncMu.Lock()
	already := r.synced || len(r.mounts) == 0
	r.syncMu.Unlock()
	if already {
		return
	}
	_, _ = r.SyncLocal()
}

// SyncLocal 对全部本地只读挂载目录执行一次增量同步（按 size + mtime_ns 跳过未改动文件）。
func (r *Registry) SyncLocal() (SyncResult, error) {
	return r.syncLocal(false)
}

func (r *Registry) syncLocal(pruneWhenEmpty bool) (SyncResult, error) {
	start := time.Now()
	var total SyncResult

	r.syncMu.Lock()
	found := discoverWorkspaces(r.mounts)
	activeLocalIDs := make(map[string]bool, len(found))
	changedSet := map[string]bool{}

	for _, ws := range found {
		resolvedID, _, err := r.store.ResolveWorkspaceID(ws.id, ws.repoKey, ws.explicitID)
		if err != nil {
			r.syncMu.Unlock()
			return total, err
		}
		if resolvedID != "" {
			ws.id = resolvedID
		}
		activeLocalIDs[ws.id] = true
		existing, err := r.store.LoadFileState(ws.id)
		if err != nil {
			r.syncMu.Unlock()
			return total, err
		}
		payload := scanWorkspaceIncremental(ws, r.hostName, "local", existing, nil, r.now())
		res, err := r.store.ApplySync(payload, r.now())
		if err != nil {
			r.syncMu.Unlock()
			return total, err
		}
		mergeSyncResult(&total, res, changedSet)
	}

	if len(r.mounts) > 0 || pruneWhenEmpty {
		prunedIDs, err := r.store.PruneLocalWorkspaces(activeLocalIDs)
		if err != nil {
			r.syncMu.Unlock()
			return total, err
		}
		total.WorkspacesDeleted += len(prunedIDs)
		appendUniqueWorkspaceIDs(&total.ChangedWorkspaceIDs, changedSet, prunedIDs)
	}

	r.synced = true
	r.syncMu.Unlock()

	total.ElapsedMs = time.Since(start).Milliseconds()
	r.notifyChanged(total, "local", r.hostName)
	return total, nil
}

func mergeSyncResult(total *SyncResult, res SyncResult, changedSet map[string]bool) {
	total.WorkspacesSynced += res.WorkspacesSynced
	total.WorkspacesCreated += res.WorkspacesCreated
	total.TasksUpserted += res.TasksUpserted
	total.TasksDeleted += res.TasksDeleted
	total.SpecsUpserted += res.SpecsUpserted
	total.SpecsDeleted += res.SpecsDeleted
	total.RoadmapsUpserted += res.RoadmapsUpserted
	total.RoadmapsDeleted += res.RoadmapsDeleted
	total.DocsUpserted += res.DocsUpserted
	total.DocsDeleted += res.DocsDeleted
	total.EventsInserted += res.EventsInserted
	appendUniqueWorkspaceIDs(&total.ChangedWorkspaceIDs, changedSet, res.ChangedWorkspaceIDs)
}

func appendUniqueWorkspaceIDs(dst *[]string, seen map[string]bool, ids []string) {
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			*dst = append(*dst, id)
		}
	}
}

// SyncRemote 接收跨机 CLI（askify workspace sync / askify task-source sync）推送的增量批次并落盘 SQLite。
func (r *Registry) SyncRemote(payload SyncPayload) (SyncResult, error) {
	mode := "remote"
	switch payload.Workspace.Kind {
	case FrameworkGitLab, FrameworkGitea, FrameworkGitHub:
		mode = "external"
	}
	return r.syncPayloadWithMode(payload, mode)
}

// SyncExternal 接收外部任务源 Provider（如 GitLab / Gitea / GitHub）产出的只读投影批次并落盘 SQLite。
func (r *Registry) SyncExternal(payload SyncPayload) (SyncResult, error) {
	return r.syncPayloadWithMode(payload, "external")
}

func (r *Registry) syncPayloadWithMode(payload SyncPayload, sourceMode string) (SyncResult, error) {
	start := time.Now()
	if strings.TrimSpace(payload.Workspace.ID) == "" {
		return SyncResult{}, errors.New("workspace.id is required")
	}
	payload.Workspace.SourceMode = sourceMode
	for _, doc := range payload.UpsertDocs {
		if _, _, err := validateDocQuery(doc.Kind, doc.RelPath); err != nil {
			return SyncResult{}, fmt.Errorf("invalid synced doc %s:%s: %w", doc.Kind, doc.RelPath, err)
		}
	}
	res, err := r.store.ApplySync(payload, r.now())
	res.ElapsedMs = time.Since(start).Milliseconds()
	if err == nil {
		r.notifyChanged(res, sourceMode, strings.TrimSpace(payload.Workspace.SourceHost))
	}
	return res, err
}

// DeleteWorkspace 删除指定工作区及其在 SQLite 中投影的全部任务、Spec、文档与状态记录。
func (r *Registry) DeleteWorkspace(workspaceID string) (bool, error) {
	if r == nil || r.store == nil {
		return false, nil
	}
	deleted, err := r.store.DeleteWorkspace(workspaceID)
	if err != nil {
		return false, err
	}
	if deleted {
		r.notifyChanged(SyncResult{
			WorkspacesSynced:    1,
			TasksDeleted:        1,
			ChangedWorkspaceIDs: []string{strings.TrimSpace(workspaceID)},
		}, "external", "")
	}
	return deleted, nil
}

// PruneArchivedTasks 清理指定工作区的历史已归档任务与关联文档并广播 SSE 刷新。
func (r *Registry) PruneArchivedTasks(workspaceID, olderThanDate string) (int, int, error) {
	if r == nil || r.store == nil {
		return 0, 0, nil
	}
	tasksDel, docsDel, err := r.store.PruneArchivedTasks(workspaceID, olderThanDate)
	if err != nil {
		return 0, 0, err
	}
	if tasksDel > 0 || docsDel > 0 {
		r.notifyChanged(SyncResult{
			WorkspacesSynced:    1,
			TasksDeleted:        tasksDel,
			DocsDeleted:         docsDel,
			ChangedWorkspaceIDs: []string{strings.TrimSpace(workspaceID)},
		}, "external", "")
	}
	return tasksDel, docsDel, nil
}

// GetHashes 返回工作区已同步的内容哈希表，供跨机 CLI 计算增量差集。
func (r *Registry) GetHashes(workspaceID string) (*WorkspaceHashes, error) {
	r.ensureInitialSync()
	return r.store.GetHashes(workspaceID)
}

// GetHashesWithRepoKey 支持结合 repo_key 归一化定位目标工作区并返回已同步哈希表。
func (r *Registry) GetHashesWithRepoKey(workspaceID, repoKey string, explicitID bool) (*WorkspaceHashes, error) {
	r.ensureInitialSync()
	return r.store.GetHashesWithRepoKey(workspaceID, repoKey, explicitID)
}

// Count 返回当前已同步（含本地与跨机）的工作区总数。
func (r *Registry) Count() int {
	r.ensureInitialSync()
	return r.store.CountWorkspaces()
}

// List 返回全部工作区的轻量概览。
func (r *Registry) List() []WorkspaceSummary {
	r.ensureInitialSync()
	list, err := r.store.ListWorkspaces()
	if err != nil || list == nil {
		return []WorkspaceSummary{}
	}
	return list
}

// Overview 返回指定工作区的完整观测快照（任务树、归档月索引、路线图、Spec 体检、Telemetry 报表）。
func (r *Registry) Overview(workspaceID string, days int) (*Overview, error) {
	r.ensureInitialSync()
	return r.store.Overview(workspaceID, days, r.now())
}

// Roadmaps 返回指定工作区（含聚合视角）的本地 FernFlow 路线图与外部 Milestone 自动投影列表。
func (r *Registry) Roadmaps(workspaceID string) ([]Roadmap, error) {
	r.ensureInitialSync()
	return r.store.Roadmaps(workspaceID)
}

// ListTasks 从 SQLite 按活跃/归档、月份、状态与关键字（含正文）查询任务列表。
func (r *Registry) ListTasks(workspaceID string, filter TaskFilter) (*TaskListResult, error) {
	r.ensureInitialSync()
	return r.store.ListTasks(workspaceID, filter)
}

// Events 返回指定工作区经过过滤后的原始脱敏事件列表（按时间倒序）。
func (r *Registry) Events(workspaceID string, filter EventFilter) ([]TelemetryEvent, int, error) {
	r.ensureInitialSync()
	return r.store.ListEvents(workspaceID, filter, r.now())
}

// ReadDocument 安全读取指定工作区已同步到 SQLite 的 Markdown 文档正文。
func (r *Registry) ReadDocument(workspaceID, kind, relPath string) (*DocResponse, error) {
	r.ensureInitialSync()
	return r.store.ReadDocument(workspaceID, kind, relPath)
}

// RemoteSyncCandidate 封装跨机增量扫描结果以及服务端是否已注册该工作区。
type RemoteSyncCandidate struct {
	Payload        SyncPayload
	ExistsOnServer bool
}

// NeedsUpload 判断是否需要向中心服务端发送 POST 写请求（服务端尚未注册或存在任意增量变更时为 true）。
func (c RemoteSyncCandidate) NeedsUpload() bool {
	return !c.ExistsOnServer || c.Payload.HasChanges()
}

// BuildRemoteSyncPayloads 供跨机 CLI（askify workspace sync）扫描本地工作区并与服务端哈希表比对，
// 仅产出发生新增/变更/删除的增量同步批次（支持多仓自动发现）。
func BuildRemoteSyncPayloads(
	mounts []core.WorkspaceMount,
	sourceHost string,
	fetchHashes func(workspaceID string) (map[string]string, error),
) ([]SyncPayload, error) {
	cands, err := BuildRemoteSyncCandidates(mounts, sourceHost, func(wsID, _ string, _ bool) (*WorkspaceHashes, error) {
		if fetchHashes == nil {
			return nil, nil
		}
		h, err := fetchHashes(wsID)
		if err != nil {
			return nil, err
		}
		return &WorkspaceHashes{
			WorkspaceID: wsID,
			Exists:      len(h) > 0,
			Hashes:      h,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]SyncPayload, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.Payload)
	}
	return out, nil
}

// BuildRemoteSyncCandidates 支持携带 repo_key 与服务端归一化后的 canonical workspace_id 计算增量差集。
func BuildRemoteSyncCandidates(
	mounts []core.WorkspaceMount,
	sourceHost string,
	fetchHashes func(workspaceID, repoKey string, explicitID bool) (*WorkspaceHashes, error),
) ([]RemoteSyncCandidate, error) {
	found := discoverWorkspaces(mounts)
	now := time.Now()
	out := make([]RemoteSyncCandidate, 0, len(found))
	for _, ws := range found {
		var remoteHashes map[string]string
		existsOnServer := false
		if fetchHashes != nil {
			if h, err := fetchHashes(ws.id, ws.repoKey, ws.explicitID); err == nil && h != nil {
				remoteHashes = h.Hashes
				existsOnServer = h.Exists
				if !ws.explicitID && strings.TrimSpace(h.WorkspaceID) != "" {
					ws.id = strings.TrimSpace(h.WorkspaceID)
				}
			}
		}
		payload := scanWorkspaceIncremental(ws, sourceHost, "remote", nil, remoteHashes, now)
		out = append(out, RemoteSyncCandidate{
			Payload:        payload,
			ExistsOnServer: existsOnServer,
		})
	}
	return out, nil
}

// FindNearestWorkspaceRoot 从起始目录向上查找最近的可用 .fernflow / .trellis 工作区根目录。
// 遇到用户主目录（$HOME）时不再越级向上（若 $HOME 本身不是有效工作区则停止）。
func FindNearestWorkspaceRoot(startDir string) string {
	absStart, err := filepath.Abs(strings.TrimSpace(startDir))
	if err != nil {
		return ""
	}
	homeDir, _ := os.UserHomeDir()
	if homeDir != "" {
		homeDir = filepath.Clean(homeDir)
	}

	dir := filepath.Clean(absStart)
	for {
		if detectUsableFrameworkDir(dir, ".fernflow") != "" || detectUsableFrameworkDir(dir, ".trellis") != "" {
			return dir
		}
		if homeDir != "" && dir == homeDir {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// scanWorkspaceIncremental 对单个已发现工作区执行增量扫描：
// - local 模式优先按 (size_bytes, mtime_ns) 快速跳过未变更文件；
// - remote 模式按内容 SHA-256 与服务端 remoteHashes 比对，仅上传新增或改动文件；
// - 无论哪种模式，都会精准计算已从磁盘删除的条目列表以便中心 SQLite 清理。
func scanWorkspaceIncremental(
	ws *discoveredWorkspace,
	sourceHost string,
	sourceMode string,
	existingLocal map[string]FileStateEntry,
	remoteHashes map[string]string,
	now time.Time,
) SyncPayload {
	_, dirName := ws.primaryDataDir()
	payload := SyncPayload{
		Workspace: SyncWorkspaceMeta{
			ID:          ws.id,
			Name:        ws.name,
			RelPath:     ws.relPath,
			RepoKey:     ws.repoKey,
			ExplicitID:  ws.explicitID,
			Kind:        ws.kind,
			DataDirName: dirName,
			SourceHost:  sourceHost,
			SourceMode:  sourceMode,
		},
	}

	seenKeys := map[string]bool{}
	staleCutoff := now.AddDate(0, 0, -defaultSpecStaleDays)

	// taskJSONParserVersion 在 task.json 解析规则升级时递增，保证存量任务文件自动增量重解析一次。
	const taskJSONParserVersion = "v3:"
	const roadmapJSONParserVersion = "v1:"

	isUnchangedLocal := func(kind, rel string, size, mtime int64) (FileStateEntry, bool) {
		if existingLocal == nil {
			return FileStateEntry{}, false
		}
		prev, ok := existingLocal[fileStateKey(kind, rel)]
		if !ok {
			return FileStateEntry{}, false
		}
		if kind == "task_json" && !strings.HasPrefix(prev.ContentHash, taskJSONParserVersion) {
			return FileStateEntry{}, false
		}
		if kind == "roadmap_json" && !strings.HasPrefix(prev.ContentHash, roadmapJSONParserVersion) {
			return FileStateEntry{}, false
		}
		return prev, prev.SizeBytes == size && prev.MtimeNs == mtime && prev.ContentHash != ""
	}

	isUnchangedRemote := func(kind, rel, hash string) bool {
		if remoteHashes == nil {
			return false
		}
		prevHash, ok := remoteHashes[fileStateKey(kind, rel)]
		return ok && prevHash == hash
	}

	// 1. 扫描所有活跃任务与归档任务（含各自目录下的 Markdown 文档）
	taskCands := discoverTaskCandidates(ws)
	for _, cand := range taskCands {
		docCands := collectTaskDocCandidates(cand)
		docRelPaths := make([]string, 0, len(docCands))
		taskDocsChanged := false

		for _, dc := range docCands {
			docRelPaths = append(docRelPaths, dc.relPath)
			key := fileStateKey("task_doc", dc.relPath)
			seenKeys[key] = true

			size := dc.info.Size()
			mtime := dc.info.ModTime().UnixNano()
			if _, unchanged := isUnchangedLocal("task_doc", dc.relPath, size, mtime); unchanged {
				continue
			}
			content, hash, ok := readDocCappedAndHash(dc.absPath)
			if !ok {
				continue
			}
			if isUnchangedRemote("task_doc", dc.relPath, hash) {
				continue
			}
			taskDocsChanged = true
			payload.UpsertDocs = append(payload.UpsertDocs, SyncedDoc{
				Kind:        "task",
				RelPath:     dc.relPath,
				TaskRelDir:  dc.taskRelDir,
				Title:       extractMarkdownTitle(content, filepath.Base(dc.relPath)),
				Content:     content,
				SizeBytes:   size,
				ContentHash: hash,
				MtimeNs:     mtime,
			})
			payload.UpsertFileStates = append(payload.UpsertFileStates, FileStateEntry{
				FileKind:    "task_doc",
				RelPath:     dc.relPath,
				SizeBytes:   size,
				MtimeNs:     mtime,
				ContentHash: hash,
			})
		}

		// 检查该任务是否之前有文档被删除（若删除需更新 ws_tasks.docs_json）
		if existingLocal != nil && !taskDocsChanged {
			prefix := "task_doc:" + cand.relDir + "/"
			for k := range existingLocal {
				if strings.HasPrefix(k, prefix) && !seenKeys[k] {
					taskDocsChanged = true
					break
				}
			}
		}

		taskJSONPath := filepath.Join(cand.absDir, "task.json")
		tInfo, ok := isRegularNonSymlink(taskJSONPath)
		if !ok {
			continue
		}
		tKey := fileStateKey("task_json", cand.relDir)
		seenKeys[tKey] = true

		tSize := tInfo.Size()
		tMtime := tInfo.ModTime().UnixNano()
		if !taskDocsChanged {
			if _, unchanged := isUnchangedLocal("task_json", cand.relDir, tSize, tMtime); unchanged {
				continue
			}
		}

		rawBytes, err := os.ReadFile(taskJSONPath)
		if err != nil {
			continue
		}
		// 把 docRelPaths 与解析版本号并入任务哈希，保证增删文档或解析器升级时本地/远端同步都能刷新任务字段。
		tHash := taskJSONParserVersion + sha256Hex(append(append([]byte{}, rawBytes...), []byte("\n"+strings.Join(docRelPaths, "|"))...))
		if isUnchangedRemote("task_json", cand.relDir, tHash) {
			continue
		}

		node, parsed := parseTaskBytes(rawBytes, cand, docRelPaths, tInfo.ModTime(), ws.kind)
		if !parsed {
			continue
		}
		payload.UpsertTasks = append(payload.UpsertTasks, SyncTaskRecord{
			Task:        node,
			ContentHash: tHash,
			MtimeNs:     tMtime,
		})
		payload.UpsertFileStates = append(payload.UpsertFileStates, FileStateEntry{
			FileKind:    "task_json",
			RelPath:     cand.relDir,
			SizeBytes:   tSize,
			MtimeNs:     tMtime,
			ContentHash: tHash,
		})
	}

	// 2. 扫描 Spec 目录（元信息 + Markdown 正文同步进 SQLite）
	var specRoots []string
	if ws.fernflowDir != "" {
		specRoots = append(specRoots, filepath.Join(ws.fernflowDir, "spec"))
	}
	if ws.trellisDir != "" {
		specRoots = append(specRoots, filepath.Join(ws.trellisDir, "spec"))
	}
	seenSpecs := map[string]bool{}
	for _, specRoot := range specRoots {
		info, err := os.Lstat(specRoot)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		_ = filepath.WalkDir(specRoot, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && d.Name() != "." {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
				return nil
			}
			rel, err := filepath.Rel(specRoot, path)
			if err != nil {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			if seenSpecs[relSlash] {
				return nil
			}
			seenSpecs[relSlash] = true

			key := fileStateKey("spec_doc", relSlash)
			seenKeys[key] = true

			fInfo, ok := isRegularNonSymlink(path)
			if !ok {
				return nil
			}
			size := fInfo.Size()
			mtime := fInfo.ModTime().UnixNano()
			if _, unchanged := isUnchangedLocal("spec_doc", relSlash, size, mtime); unchanged {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			hash := sha256Hex(raw)
			if isUnchangedRemote("spec_doc", relSlash, hash) {
				return nil
			}

			specMeta := inspectSpecBytes(raw, size, relSlash, staleCutoff)
			docContent := capDocBytes(raw)
			payload.UpsertSpecs = append(payload.UpsertSpecs, SyncSpecRecord{
				Spec:        specMeta,
				ContentHash: hash,
				MtimeNs:     mtime,
			})
			payload.UpsertDocs = append(payload.UpsertDocs, SyncedDoc{
				Kind:        "spec",
				RelPath:     relSlash,
				Title:       specMeta.Title,
				Content:     docContent,
				SizeBytes:   size,
				ContentHash: hash,
				MtimeNs:     mtime,
			})
			payload.UpsertFileStates = append(payload.UpsertFileStates, FileStateEntry{
				FileKind:    "spec_doc",
				RelPath:     relSlash,
				SizeBytes:   size,
				MtimeNs:     mtime,
				ContentHash: hash,
			})
			return nil
		})
	}

	// 2b. 扫描 FernFlow Roadmap 目录（.fernflow/roadmaps/<slug>/{roadmap.json,roadmap.md}）
	roadmapCands := discoverRoadmapCandidates(ws)
	for _, cand := range roadmapCands {
		docRelPath := ""
		mdContent := ""
		mdChanged := false

		if cand.hasMD {
			docRelPath = filepath.ToSlash(cand.slug + "/roadmap.md")
			docKey := fileStateKey("roadmap_doc", docRelPath)
			seenKeys[docKey] = true

			if mdInfo, ok := isRegularNonSymlink(cand.mdPath); ok {
				mdSize := mdInfo.Size()
				mdMtime := mdInfo.ModTime().UnixNano()
				if _, unchanged := isUnchangedLocal("roadmap_doc", docRelPath, mdSize, mdMtime); !unchanged {
					if content, hash, ok := readDocCappedAndHash(cand.mdPath); ok {
						mdContent = content
						if !isUnchangedRemote("roadmap_doc", docRelPath, hash) {
							mdChanged = true
							payload.UpsertDocs = append(payload.UpsertDocs, SyncedDoc{
								Kind:        "roadmap",
								RelPath:     docRelPath,
								Title:       extractMarkdownTitle(content, cand.slug),
								Content:     content,
								SizeBytes:   mdSize,
								ContentHash: hash,
								MtimeNs:     mdMtime,
							})
							payload.UpsertFileStates = append(payload.UpsertFileStates, FileStateEntry{
								FileKind:    "roadmap_doc",
								RelPath:     docRelPath,
								SizeBytes:   mdSize,
								MtimeNs:     mdMtime,
								ContentHash: hash,
							})
						}
					}
				}
			}
		} else if existingLocal != nil {
			// 若 roadmap.md 刚被删除，强制重解析 roadmap.json 以清空旧 doc_section/doc_summary
			if _, hadMD := existingLocal[fileStateKey("roadmap_doc", filepath.ToSlash(cand.slug+"/roadmap.md"))]; hadMD {
				mdChanged = true
			}
		}

		rInfo, ok := isRegularNonSymlink(cand.jsonPath)
		if !ok {
			continue
		}
		rKey := fileStateKey("roadmap_json", cand.slug)
		seenKeys[rKey] = true

		rSize := rInfo.Size()
		rMtime := rInfo.ModTime().UnixNano()
		if !mdChanged {
			if _, unchanged := isUnchangedLocal("roadmap_json", cand.slug, rSize, rMtime); unchanged {
				continue
			}
		}

		rawBytes, err := os.ReadFile(cand.jsonPath)
		if err != nil {
			continue
		}
		if cand.hasMD && mdContent == "" {
			if content, _, ok := readDocCappedAndHash(cand.mdPath); ok {
				mdContent = content
			}
		}
		rHash := roadmapJSONParserVersion + sha256Hex(append(append([]byte{}, rawBytes...), []byte("\n"+mdContent)...))
		if isUnchangedRemote("roadmap_json", cand.slug, rHash) {
			continue
		}

		rm, parsed := parseRoadmapBytes(rawBytes, mdContent, cand.slug, docRelPath)
		if !parsed {
			continue
		}
		payload.UpsertRoadmaps = append(payload.UpsertRoadmaps, SyncRoadmapRecord{
			Roadmap:     rm,
			ContentHash: rHash,
			MtimeNs:     rMtime,
		})
		payload.UpsertFileStates = append(payload.UpsertFileStates, FileStateEntry{
			FileKind:    "roadmap_json",
			RelPath:     cand.slug,
			SizeBytes:   rSize,
			MtimeNs:     rMtime,
			ContentHash: rHash,
		})
	}

	// 3. 扫描运行期 Telemetry 事件日志（events-YYYY-MM.jsonl）
	var runtimeDirs []struct {
		dir    string
		prefix string
	}
	if ws.fernflowDir != "" {
		runtimeDirs = append(runtimeDirs, struct {
			dir    string
			prefix string
		}{filepath.Join(ws.fernflowDir, ".runtime"), "fernflow/"})
	}
	if ws.trellisDir != "" {
		runtimeDirs = append(runtimeDirs,
			struct {
				dir    string
				prefix string
			}{filepath.Join(ws.trellisDir, ".runtime", "fernflow"), "trellis-ff/"},
			struct {
				dir    string
				prefix string
			}{filepath.Join(ws.trellisDir, ".runtime"), "trellis/"},
		)
	}

	seenEventIDs := map[string]bool{}
	for _, rt := range runtimeDirs {
		entries, err := os.ReadDir(rt.dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			if !eventFileRe.MatchString(entry.Name()) {
				continue
			}
			rel := rt.prefix + entry.Name()
			key := fileStateKey("event_file", rel)
			seenKeys[key] = true

			full := filepath.Join(rt.dir, entry.Name())
			fInfo, ok := isRegularNonSymlink(full)
			if !ok {
				continue
			}
			size := fInfo.Size()
			mtime := fInfo.ModTime().UnixNano()
			if _, unchanged := isUnchangedLocal("event_file", rel, size, mtime); unchanged {
				continue
			}
			raw, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			hash := sha256Hex(raw)
			if isUnchangedRemote("event_file", rel, hash) {
				continue
			}
			for _, ev := range parseEventsJSONLBytes(raw) {
				if ev.EventID != "" {
					if seenEventIDs[ev.EventID] {
						continue
					}
					seenEventIDs[ev.EventID] = true
				}
				payload.UpsertEvents = append(payload.UpsertEvents, ev)
			}
			payload.UpsertFileStates = append(payload.UpsertFileStates, FileStateEntry{
				FileKind:    "event_file",
				RelPath:     rel,
				SizeBytes:   size,
				MtimeNs:     mtime,
				ContentHash: hash,
			})
		}
	}

	// 4. 计算已从磁盘移除的文件，供中心库精准清理
	checkDeleted := func(fileKind, relPath string) {
		key := fileStateKey(fileKind, relPath)
		if seenKeys[key] {
			return
		}
		switch fileKind {
		case "task_json":
			payload.DeletedTaskDirs = append(payload.DeletedTaskDirs, relPath)
		case "task_doc":
			payload.DeletedTaskDocs = append(payload.DeletedTaskDocs, relPath)
		case "spec_doc":
			payload.DeletedSpecPaths = append(payload.DeletedSpecPaths, relPath)
			payload.DeletedSpecDocs = append(payload.DeletedSpecDocs, relPath)
		case "roadmap_json":
			payload.DeletedRoadmapIDs = append(payload.DeletedRoadmapIDs, relPath)
		case "roadmap_doc":
			payload.DeletedRoadmapDocs = append(payload.DeletedRoadmapDocs, relPath)
		case "event_file":
			payload.DeletedEventFiles = append(payload.DeletedEventFiles, relPath)
		}
	}
	if existingLocal != nil {
		for _, prev := range existingLocal {
			checkDeleted(prev.FileKind, prev.RelPath)
		}
	} else if remoteHashes != nil {
		for k := range remoteHashes {
			if idx := strings.Index(k, ":"); idx > 0 {
				checkDeleted(k[:idx], k[idx+1:])
			}
		}
	}

	return payload
}

func discoverWorkspaces(mounts []core.WorkspaceMount) []*discoveredWorkspace {
	var result []*discoveredWorkspace
	seenRealPaths := map[string]bool{}
	usedIDs := map[string]int{}

	addCandidate := func(rootPath, name, relPath, explicitID string) {
		realRoot, err := filepath.EvalSymlinks(rootPath)
		if err != nil {
			return
		}
		if seenRealPaths[realRoot] {
			return
		}
		ffDir := detectUsableFrameworkDir(realRoot, ".fernflow")
		trDir := detectUsableFrameworkDir(realRoot, ".trellis")
		if ffDir == "" && trDir == "" {
			return
		}
		seenRealPaths[realRoot] = true

		kind := FrameworkFernFlow
		if ffDir != "" && trDir != "" {
			kind = FrameworkHybrid
		} else if trDir != "" {
			if _, err := os.Stat(filepath.Join(trDir, "fernflow.json")); err == nil {
				kind = FrameworkHybrid
			} else {
				kind = FrameworkTrellis
			}
		}

		displayName := strings.TrimSpace(name)
		if displayName == "" {
			displayName = filepath.Base(realRoot)
		}
		baseID := slugifyID(explicitID)
		if baseID == "" {
			if relPath != "" && relPath != "." {
				baseID = slugifyID(relPath)
			} else {
				baseID = slugifyID(displayName)
			}
		}
		if baseID == "" {
			baseID = "workspace"
		}
		id := baseID
		if count := usedIDs[baseID]; count > 0 {
			id = fmt.Sprintf("%s-%d", baseID, count+1)
		}
		usedIDs[baseID]++

		result = append(result, &discoveredWorkspace{
			id:          id,
			explicitID:  strings.TrimSpace(explicitID) != "",
			name:        displayName,
			relPath:     relPath,
			rootPath:    realRoot,
			repoKey:     DetectGitRepoKey(realRoot),
			kind:        kind,
			fernflowDir: ffDir,
			trellisDir:  trDir,
		})
	}

	for _, mount := range mounts {
		rawPath := strings.TrimSpace(mount.Path)
		if rawPath == "" {
			continue
		}
		absPath, err := filepath.Abs(rawPath)
		if err != nil {
			continue
		}
		realMount, err := filepath.EvalSymlinks(absPath)
		if err != nil {
			continue
		}
		info, err := os.Stat(realMount)
		if err != nil || !info.IsDir() {
			continue
		}

		mountName := strings.TrimSpace(mount.Name)
		if mountName == "" {
			mountName = filepath.Base(realMount)
		}
		addCandidate(realMount, mountName, ".", mount.ID)

		if mount.EffectiveScanSub() {
			scanSubWorkspaces(realMount, realMount, 1, func(subPath, rel string) {
				addCandidate(subPath, rel, rel, "")
			})
		}
	}

	sort.Slice(result, func(i, j int) bool {
		if result[i].relPath == "." && result[j].relPath != "." {
			return true
		}
		if result[i].relPath != "." && result[j].relPath == "." {
			return false
		}
		return result[i].name < result[j].name
	})
	return result
}

func scanSubWorkspaces(mountRoot, dir string, depth int, visit func(subPath, rel string)) {
	if depth > maxSubScanDepth {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || ignoredScanDirs[name] {
			continue
		}
		full := filepath.Join(dir, name)
		info, err := os.Lstat(full)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		rel, err := filepath.Rel(mountRoot, full)
		if err != nil {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		if detectUsableFrameworkDir(full, ".fernflow") != "" || detectUsableFrameworkDir(full, ".trellis") != "" {
			visit(full, relSlash)
			continue
		}
		scanSubWorkspaces(mountRoot, full, depth+1, visit)
	}
}

// detectUsableFrameworkDir 检查目录下是否存在有效的 .fernflow / .trellis 数据根。
// 对齐 FernFlow v0.4.0 约定：仅包含 .gitignore 与备份目录的空骨架不算有效工作区。
func detectUsableFrameworkDir(rootPath, dirName string) string {
	candidate := filepath.Join(rootPath, dirName)
	info, err := os.Lstat(candidate)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	for _, sub := range []string{"tasks", "spec", "roadmaps", ".runtime", "archive"} {
		subPath := filepath.Join(candidate, sub)
		if subInfo, err := os.Lstat(subPath); err == nil && subInfo.IsDir() && subInfo.Mode()&os.ModeSymlink == 0 {
			return candidate
		}
	}
	return ""
}

func readDocCappedAndHash(absPath string) (string, string, bool) {
	f, err := os.Open(absPath)
	if err != nil {
		return "", "", false
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxSyncedDocBytes+1))
	if err != nil {
		return "", "", false
	}
	hash := sha256Hex(data)
	return capDocBytes(data), hash, true
}

func capDocBytes(data []byte) string {
	if len(data) <= maxSyncedDocBytes {
		return string(data)
	}
	return string(data[:maxSyncedDocBytes]) + "\n\n> 文档超过 512KB，同步预览仅保留前段内容。"
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func slugifyID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func extractMarkdownTitle(content, fallback string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") {
			title := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			if title != "" {
				return title
			}
		}
	}
	return fallback
}
