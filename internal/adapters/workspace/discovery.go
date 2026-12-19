package workspace

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/core"
)

const (
	maxDocReadBytes = 2 * 1024 * 1024 // 单篇文档只读上限 2MB
	maxSubScanDepth = 2               // 最多向下扫描 2 层子仓（覆盖 agents/x、infra/x、apps/x）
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
	name        string
	relPath     string
	rootPath    string // 经 EvalSymlinks 解析后的真实工作区根目录
	kind        FrameworkKind
	fernflowDir string // 非空表示存在真实 .fernflow 数据根
	trellisDir  string // 非空表示存在真实 .trellis 数据根
}

func (w *discoveredWorkspace) primaryDataDir() (string, string) {
	if w.fernflowDir != "" {
		return w.fernflowDir, ".fernflow"
	}
	return w.trellisDir, ".trellis"
}

// Registry 维护只读工作区挂载列表并提供实时只读观测查询。
type Registry struct {
	mounts []core.WorkspaceMount
	now    func() time.Time
}

// NewRegistry 创建只读工作区观测注册表。
func NewRegistry(mounts []core.WorkspaceMount) *Registry {
	return &Registry{
		mounts: append([]core.WorkspaceMount(nil), mounts...),
		now:    time.Now,
	}
}

// SetNowForTest 允许测试注入固定时间点以确定性校验过期与时间窗逻辑。
func (r *Registry) SetNowForTest(fn func() time.Time) {
	if fn != nil {
		r.now = fn
	}
}

// Count 返回当前可发现的工作区数量。
func (r *Registry) Count() int {
	return len(r.discover())
}

// List 返回全部已发现工作区的轻量概览。
func (r *Registry) List() []WorkspaceSummary {
	found := r.discover()
	out := make([]WorkspaceSummary, 0, len(found))
	for _, ws := range found {
		out = append(out, r.summarize(ws))
	}
	return out
}

// Overview 返回指定工作区的完整观测快照（任务树、Spec 体检、Telemetry 报表）。
func (r *Registry) Overview(workspaceID string, days int) (*Overview, error) {
	ws, ok := r.findByID(workspaceID)
	if !ok {
		return nil, ErrWorkspaceNotFound
	}
	if days < 0 {
		days = 90
	}

	activeTasks, archivedCount := r.loadTasks(ws)
	tree, stats := buildTaskTreeAndStats(activeTasks, archivedCount)
	events := r.loadTelemetryEvents(ws)
	telemetry := computeTelemetryReport(events, days, r.now())
	specs := r.loadSpecReport(ws, events, r.now())

	summary := r.buildSummary(ws, stats.Active, stats.Archived, specs.Summary.Total, len(events))
	return &Overview{
		Workspace: summary,
		TaskStats: stats,
		TaskTree:  tree,
		Tasks:     activeTasks,
		Specs:     specs,
		Telemetry: telemetry,
	}, nil
}

// Events 返回指定工作区经过过滤后的原始脱敏事件列表（按时间倒序）。
func (r *Registry) Events(workspaceID string, filter EventFilter) ([]TelemetryEvent, int, error) {
	ws, ok := r.findByID(workspaceID)
	if !ok {
		return nil, 0, ErrWorkspaceNotFound
	}
	all := r.loadTelemetryEvents(ws)
	filtered := filterTelemetryEvents(all, filter, r.now())
	total := len(filtered)
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	return filtered, total, nil
}

// ReadDocument 安全读取指定工作区内的单篇任务文档或 Spec 文档（严格只读、拒绝路径穿越与符号链接逃逸）。
func (r *Registry) ReadDocument(workspaceID, kind, relPath string) (*DocResponse, error) {
	ws, ok := r.findByID(workspaceID)
	if !ok {
		return nil, ErrWorkspaceNotFound
	}

	cleaned := strings.TrimSpace(relPath)
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, "\\") || strings.Contains(cleaned, "\x00") {
		return nil, ErrInvalidDocPath
	}
	norm := filepath.Clean(cleaned)
	if norm == "." || norm == ".." || strings.HasPrefix(norm, "..") || filepath.IsAbs(norm) {
		return nil, ErrInvalidDocPath
	}
	if !strings.HasSuffix(strings.ToLower(norm), ".md") {
		return nil, ErrInvalidDocPath
	}

	var allowedBases []string
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "task":
		if ws.fernflowDir != "" {
			allowedBases = append(allowedBases, filepath.Join(ws.fernflowDir, "tasks"))
		}
		if ws.trellisDir != "" {
			allowedBases = append(allowedBases, filepath.Join(ws.trellisDir, "tasks"))
		}
	case "spec":
		if ws.fernflowDir != "" {
			allowedBases = append(allowedBases, filepath.Join(ws.fernflowDir, "spec"))
		}
		if ws.trellisDir != "" {
			allowedBases = append(allowedBases, filepath.Join(ws.trellisDir, "spec"))
		}
	default:
		return nil, ErrInvalidDocPath
	}

	for _, base := range allowedBases {
		realBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			continue
		}
		target := filepath.Join(realBase, norm)
		info, err := os.Lstat(target)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return nil, ErrInvalidDocPath
		}
		realTarget, err := filepath.EvalSymlinks(target)
		if err != nil || !isWithinDir(realBase, realTarget) {
			return nil, ErrInvalidDocPath
		}

		f, err := os.Open(realTarget)
		if err != nil {
			return nil, err
		}
		defer f.Close()

		data, err := io.ReadAll(io.LimitReader(f, maxDocReadBytes+1))
		if err != nil {
			return nil, err
		}
		truncated := false
		if int64(len(data)) > maxDocReadBytes {
			data = data[:maxDocReadBytes]
			truncated = true
		}
		content := string(data)
		if truncated {
			content += "\n\n> 文档超过 2MB 仅展示前段内容。"
		}
		title := extractMarkdownTitle(content, filepath.Base(norm))
		return &DocResponse{
			WorkspaceID: ws.id,
			Kind:        strings.ToLower(strings.TrimSpace(kind)),
			RelPath:     filepath.ToSlash(norm),
			Title:       title,
			Content:     content,
			SizeBytes:   info.Size(),
		}, nil
	}

	return nil, os.ErrNotExist
}

func (r *Registry) findByID(id string) (*discoveredWorkspace, bool) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, false
	}
	for _, ws := range r.discover() {
		if ws.id == target {
			return ws, true
		}
	}
	return nil, false
}

func (r *Registry) discover() []*discoveredWorkspace {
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
			name:        displayName,
			relPath:     relPath,
			rootPath:    realRoot,
			kind:        kind,
			fernflowDir: ffDir,
			trellisDir:  trDir,
		})
	}

	for _, mount := range r.mounts {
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
			r.scanSubWorkspaces(realMount, realMount, 1, func(subPath, rel string) {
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

func (r *Registry) scanSubWorkspaces(mountRoot, dir string, depth int, visit func(subPath, rel string)) {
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
		r.scanSubWorkspaces(mountRoot, full, depth+1, visit)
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
	for _, sub := range []string{"tasks", "spec", ".runtime"} {
		subPath := filepath.Join(candidate, sub)
		if subInfo, err := os.Lstat(subPath); err == nil && subInfo.IsDir() && subInfo.Mode()&os.ModeSymlink == 0 {
			return candidate
		}
	}
	return ""
}

func (r *Registry) summarize(ws *discoveredWorkspace) WorkspaceSummary {
	activeTasks, archivedCount := r.loadTasks(ws)
	events := r.loadTelemetryEvents(ws)
	specs := r.loadSpecReport(ws, events, r.now())
	return r.buildSummary(ws, len(activeTasks), archivedCount, specs.Summary.Total, len(events))
}

func (r *Registry) buildSummary(ws *discoveredWorkspace, activeTasks, archivedTasks, specCount, eventCount int) WorkspaceSummary {
	_, dirName := ws.primaryDataDir()
	return WorkspaceSummary{
		ID:            ws.id,
		Name:          ws.name,
		RelPath:       ws.relPath,
		Kind:          ws.kind,
		DataDirName:   dirName,
		HasTasks:      activeTasks > 0 || archivedTasks > 0,
		HasSpecs:      specCount > 0,
		HasTelemetry:  eventCount > 0,
		ActiveTasks:   activeTasks,
		ArchivedTasks: archivedTasks,
		SpecCount:     specCount,
		EventCount:    eventCount,
	}
}

func isWithinDir(baseDir, targetPath string) bool {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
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
