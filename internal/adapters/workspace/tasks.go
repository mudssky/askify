package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var archiveMonthRe = regexp.MustCompile(`^\d{4}-(?:0[1-9]|1[0-2])$`)

type rawTaskMetaFernflow struct {
	Repos       json.RawMessage     `json:"repos"`
	Labels      []string            `json:"labels"`
	Tags        []string            `json:"tags"`
	Roadmap     string              `json:"roadmap"`
	Milestone   string              `json:"milestone"`
	Checkpoint  string              `json:"checkpoint"`
	Resolution  string              `json:"resolution"`
	ExternalRef *RoadmapExternalRef `json:"external_ref"`
}

type rawTaskMeta struct {
	Fernflow *rawTaskMetaFernflow `json:"fernflow"`
	Repos    json.RawMessage      `json:"repos"`
	Labels   []string             `json:"labels"`
	Tags     []string             `json:"tags"`
}

type rawTaskJSON struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Status      string          `json:"status"`
	Priority    string          `json:"priority"`
	Scope       string          `json:"scope"`
	Author      string          `json:"author"`
	Assignee    string          `json:"assignee"`
	Milestone   string          `json:"milestone"`
	Labels      []string        `json:"labels"`
	Tags        []string        `json:"tags"`
	Parent      string          `json:"parent"`
	Branch      string          `json:"branch"`
	SourceKind  string          `json:"source_kind"`
	ExternalID  string          `json:"external_id"`
	ExternalURL string          `json:"external_url"`
	CreatedAt   string          `json:"createdAt"`
	CreatedAt2  string          `json:"created_at"`
	UpdatedAt   string          `json:"updatedAt"`
	UpdatedAt2  string          `json:"updated_at"`
	CompletedAt string          `json:"completedAt"`
	Completed2  string          `json:"completed_at"`
	Repos       json.RawMessage `json:"repos"`
	Meta        *rawTaskMeta    `json:"meta"`
}

type taskDirCandidate struct {
	absDir       string
	relDir       string // e.g. "12-19-ai-hitl-workbench" or "archive/2026-12/12-13-foo"
	dirName      string // leaf dir name
	archived     bool
	archiveMonth string
}

type taskDocCandidate struct {
	absPath    string
	relPath    string // e.g. "12-19-ai-hitl-workbench/prd.md" or "archive/2026-12/12-13-foo/research/step1.md"
	taskRelDir string
	info       os.FileInfo
}

// discoverTaskCandidates 收集工作区下全部活跃任务与归档任务目录（兼容 FernFlow 与老 Trellis 按月归档布局）。
func discoverTaskCandidates(ws *discoveredWorkspace) []taskDirCandidate {
	var out []taskDirCandidate
	seenRelDir := map[string]bool{}

	addActiveRoot := func(tasksDir string) {
		entries, err := os.ReadDir(tasksDir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(tasksDir, name)
			info, err := os.Lstat(full)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if name == "archive" || name == "_archive" {
				collectArchivedCandidates(full, seenRelDir, &out)
				continue
			}
			if seenRelDir[name] {
				continue
			}
			if _, ok := isRegularNonSymlink(filepath.Join(full, "task.json")); !ok {
				continue
			}
			seenRelDir[name] = true
			out = append(out, taskDirCandidate{
				absDir:   full,
				relDir:   name,
				dirName:  name,
				archived: false,
			})
		}
	}

	if ws.fernflowDir != "" {
		addActiveRoot(filepath.Join(ws.fernflowDir, "tasks"))
		collectArchivedCandidates(filepath.Join(ws.fernflowDir, "archive"), seenRelDir, &out)
	}
	if ws.trellisDir != "" {
		addActiveRoot(filepath.Join(ws.trellisDir, "tasks"))
	}

	return out
}

func collectArchivedCandidates(archiveRoot string, seenRelDir map[string]bool, out *[]taskDirCandidate) {
	info, err := os.Lstat(archiveRoot)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	entries, err := os.ReadDir(archiveRoot)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(archiveRoot, name)
		subInfo, err := os.Lstat(full)
		if err != nil || !subInfo.IsDir() || subInfo.Mode()&os.ModeSymlink != 0 {
			continue
		}

		// 情况 A：按月分组目录（如 archive/2026-12/<task-dir>/task.json）
		if archiveMonthRe.MatchString(name) {
			monthEntries, err := os.ReadDir(full)
			if err != nil {
				continue
			}
			for _, mEntry := range monthEntries {
				leaf := mEntry.Name()
				if strings.HasPrefix(leaf, ".") {
					continue
				}
				leafPath := filepath.Join(full, leaf)
				leafInfo, err := os.Lstat(leafPath)
				if err != nil || !leafInfo.IsDir() || leafInfo.Mode()&os.ModeSymlink != 0 {
					continue
				}
				if _, ok := isRegularNonSymlink(filepath.Join(leafPath, "task.json")); !ok {
					continue
				}
				relDir := "archive/" + name + "/" + leaf
				if seenRelDir[relDir] {
					continue
				}
				seenRelDir[relDir] = true
				*out = append(*out, taskDirCandidate{
					absDir:       leafPath,
					relDir:       relDir,
					dirName:      leaf,
					archived:     true,
					archiveMonth: name,
				})
			}
			continue
		}

		// 情况 B：扁平归档目录（archive/<task-dir>/task.json）
		if _, ok := isRegularNonSymlink(filepath.Join(full, "task.json")); ok {
			relDir := "archive/" + name
			if seenRelDir[relDir] {
				continue
			}
			seenRelDir[relDir] = true
			*out = append(*out, taskDirCandidate{
				absDir:       full,
				relDir:       relDir,
				dirName:      name,
				archived:     true,
				archiveMonth: "",
			})
		}
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mergeUniqueLabels(groups ...[]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, grp := range groups {
		for _, raw := range grp {
			label := strings.TrimSpace(raw)
			if label == "" {
				continue
			}
			key := strings.ToLower(label)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, label)
		}
	}
	return out
}

func parseTaskBytes(rawBytes []byte, cand taskDirCandidate, docPaths []string, fileMtime time.Time, defaultSourceKind FrameworkKind) (TaskNode, bool) {
	var raw rawTaskJSON
	if err := json.Unmarshal(rawBytes, &raw); err != nil {
		return TaskNode{}, false
	}

	id := strings.TrimSpace(raw.ID)
	if id == "" {
		id = cand.dirName
	}
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		name = id
	}
	title := strings.TrimSpace(raw.Title)
	if title == "" {
		title = name
	}
	status := strings.ToLower(strings.TrimSpace(raw.Status))
	if status == "" {
		if cand.archived {
			status = "completed"
		} else {
			status = "planning"
		}
	}

	createdAt := firstNonEmpty(raw.CreatedAt, raw.CreatedAt2)
	completedAt := firstNonEmpty(raw.CompletedAt, raw.Completed2)
	updatedAt := firstNonEmpty(raw.UpdatedAt, raw.UpdatedAt2)
	if updatedAt == "" {
		if !fileMtime.IsZero() {
			updatedAt = fileMtime.UTC().Format(time.RFC3339)
		} else {
			updatedAt = firstNonEmpty(completedAt, createdAt)
		}
	}

	sourceKind := strings.ToLower(strings.TrimSpace(raw.SourceKind))
	if sourceKind == "" {
		sourceKind = string(defaultSourceKind)
	}

	archiveMonth := cand.archiveMonth
	if cand.archived && archiveMonth == "" {
		for _, dateStr := range []string{completedAt, updatedAt, createdAt} {
			if len(dateStr) >= 7 && archiveMonthRe.MatchString(dateStr[:7]) {
				archiveMonth = dateStr[:7]
				break
			}
		}
	}

	var metaRepos, ffRepos json.RawMessage
	var metaLabels, metaTags, ffLabels, ffTags []string
	var ffRoadmap, ffMilestone, ffCheckpoint, ffResolution, ffExtID, ffExtURL string
	if raw.Meta != nil {
		metaRepos = raw.Meta.Repos
		metaLabels = raw.Meta.Labels
		metaTags = raw.Meta.Tags
		if raw.Meta.Fernflow != nil {
			ffRepos = raw.Meta.Fernflow.Repos
			ffLabels = raw.Meta.Fernflow.Labels
			ffTags = raw.Meta.Fernflow.Tags
			ffRoadmap = strings.TrimSpace(raw.Meta.Fernflow.Roadmap)
			ffMilestone = strings.TrimSpace(raw.Meta.Fernflow.Milestone)
			ffCheckpoint = strings.TrimSpace(raw.Meta.Fernflow.Checkpoint)
			ffResolution = strings.ToLower(strings.TrimSpace(raw.Meta.Fernflow.Resolution))
			if raw.Meta.Fernflow.ExternalRef != nil {
				ffExtID = strings.TrimSpace(raw.Meta.Fernflow.ExternalRef.Ref)
				ffExtURL = strings.TrimSpace(raw.Meta.Fernflow.ExternalRef.URL)
			}
		}
	}
	if cand.archived {
		switch ffResolution {
		case "deferred", "cancelled", "superseded":
			status = ffResolution
		}
	}

	return TaskNode{
		SourceKind:   sourceKind,
		ExternalID:   firstNonEmpty(raw.ExternalID, ffExtID),
		ExternalURL:  firstNonEmpty(raw.ExternalURL, ffExtURL),
		DirName:      cand.dirName,
		RelDir:       cand.relDir,
		ArchiveMonth: archiveMonth,
		ID:           id,
		Name:         name,
		Title:        title,
		Description:  strings.TrimSpace(raw.Description),
		Status:       status,
		Priority:     strings.ToUpper(strings.TrimSpace(raw.Priority)),
		Scope:        strings.TrimSpace(raw.Scope),
		Author:       strings.TrimSpace(raw.Author),
		Assignee:     strings.TrimSpace(raw.Assignee),
		Roadmap:      ffRoadmap,
		Milestone:    firstNonEmpty(raw.Milestone, ffMilestone),
		Checkpoint:   ffCheckpoint,
		Labels:       mergeUniqueLabels(raw.Labels, raw.Tags, metaLabels, metaTags, ffLabels, ffTags),
		Parent:       strings.TrimSpace(raw.Parent),
		Repos:        mergeUniqueLabels(parseTaskRepos(raw.Repos), parseTaskRepos(ffRepos), parseTaskRepos(metaRepos)),
		Branch:       strings.TrimSpace(raw.Branch),
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
		CompletedAt:  completedAt,
		Docs:         docPaths,
		Archived:     cand.archived,
	}, true
}

// collectTaskDocCandidates 收集任务目录下（含 research/ 等一级子目录）所有 Markdown 文档。
func collectTaskDocCandidates(cand taskDirCandidate) []taskDocCandidate {
	var docs []taskDocCandidate

	walkDir := func(dirPath, subPrefix string) {
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			return
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			full := filepath.Join(dirPath, name)
			info, err := os.Lstat(full)
			if err != nil || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if info.IsDir() {
				continue
			}
			if !strings.HasSuffix(strings.ToLower(name), ".md") {
				continue
			}
			rel := cand.relDir + "/" + name
			if subPrefix != "" {
				rel = cand.relDir + "/" + subPrefix + "/" + name
			}
			docs = append(docs, taskDocCandidate{
				absPath:    full,
				relPath:    filepath.ToSlash(rel),
				taskRelDir: cand.relDir,
				info:       info,
			})
		}
	}

	walkDir(cand.absDir, "")

	// 向下扫描 1 层子目录（兼容 Trellis/FernFlow 常见的 research/*.md、notes/*.md）
	if topEntries, err := os.ReadDir(cand.absDir); err == nil {
		for _, entry := range topEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			subDir := filepath.Join(cand.absDir, name)
			info, err := os.Lstat(subDir)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				continue
			}
			walkDir(subDir, name)
		}
	}

	preferred := map[string]int{
		"prd.md":       1,
		"design.md":    2,
		"implement.md": 3,
		"review.md":    4,
	}
	sort.Slice(docs, func(i, j int) bool {
		ri := strings.TrimPrefix(docs[i].relPath, cand.relDir+"/")
		rj := strings.TrimPrefix(docs[j].relPath, cand.relDir+"/")
		topI := !strings.Contains(ri, "/")
		topJ := !strings.Contains(rj, "/")
		if topI != topJ {
			return topI
		}
		if topI {
			pi, okI := preferred[strings.ToLower(ri)]
			pj, okJ := preferred[strings.ToLower(rj)]
			if okI && okJ && pi != pj {
				return pi < pj
			}
			if okI != okJ {
				return okI
			}
		}
		return ri < rj
	})
	return docs
}

func parseTaskRepos(raw json.RawMessage) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var strList []string
	if err := json.Unmarshal(raw, &strList); err == nil {
		var out []string
		for _, s := range strList {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	}
	var objList []map[string]any
	if err := json.Unmarshal(raw, &objList); err == nil {
		var out []string
		for _, obj := range objList {
			for _, key := range []string{"path", "name", "repo", "remote"} {
				if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
					val := strings.TrimSpace(v)
					if key == "remote" {
						if norm := NormalizeGitRemoteURL(val); norm != "" {
							val = norm
						}
					}
					out = append(out, val)
					break
				}
			}
		}
		return out
	}
	return nil
}

func scopedTaskKey(workspaceID, key string) string {
	ws := strings.TrimSpace(workspaceID)
	if ws == "" {
		return key
	}
	return ws + "\x00" + key
}

func buildTaskTreeAndStats(tasks []*TaskNode, archivedCount int) ([]*TaskNode, TaskStats) {
	stats := TaskStats{
		Total:         len(tasks) + archivedCount,
		Active:        len(tasks),
		Archived:      archivedCount,
		ByStatus:      map[string]int{},
		ByPriority:    map[string]int{},
		BySource:      map[string]int{},
		ArchiveMonths: []ArchiveMonthStat{},
	}

	byKey := map[string]*TaskNode{}
	cloned := make([]*TaskNode, 0, len(tasks))
	for _, t := range tasks {
		stats.ByStatus[t.Status]++
		prio := t.Priority
		if prio == "" {
			prio = "NONE"
		}
		stats.ByPriority[prio]++
		src := strings.ToLower(strings.TrimSpace(t.SourceKind))
		if src == "" {
			src = "local"
		}
		stats.BySource[src]++

		cp := *t
		cp.Children = nil
		cloned = append(cloned, &cp)
		// 按 workspace_id 隔离父子索引，避免全局视角下不同仓库的同名任务发生误挂接。
		byKey[scopedTaskKey(cp.WorkspaceID, cp.DirName)] = &cp
		if cp.RelDir != "" {
			byKey[scopedTaskKey(cp.WorkspaceID, cp.RelDir)] = &cp
		}
		if _, exists := byKey[scopedTaskKey(cp.WorkspaceID, cp.ID)]; !exists {
			byKey[scopedTaskKey(cp.WorkspaceID, cp.ID)] = &cp
		}
		if _, exists := byKey[scopedTaskKey(cp.WorkspaceID, cp.Name)]; !exists {
			byKey[scopedTaskKey(cp.WorkspaceID, cp.Name)] = &cp
		}
	}

	roots := []*TaskNode{}
	for _, node := range cloned {
		parentKey := strings.TrimSpace(node.Parent)
		if parentKey == "" {
			roots = append(roots, node)
			continue
		}
		parentNode, ok := byKey[scopedTaskKey(node.WorkspaceID, parentKey)]
		if !ok || parentNode == node || wouldCycle(parentNode, node) {
			roots = append(roots, node)
			continue
		}
		parentNode.Children = append(parentNode.Children, node)
	}

	return roots, stats
}

func wouldCycle(parent, child *TaskNode) bool {
	if parent == child {
		return true
	}
	stack := []*TaskNode{child}
	visited := map[*TaskNode]bool{}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[cur] {
			continue
		}
		visited[cur] = true
		if cur == parent {
			return true
		}
		stack = append(stack, cur.Children...)
	}
	return false
}

func statusRank(s string) int {
	switch s {
	case "in_progress":
		return 1
	case "blocked":
		return 2
	case "planning":
		return 3
	case "review":
		return 4
	case "completed", "done":
		return 5
	default:
		return 6
	}
}

func priorityRank(p string) int {
	switch p {
	case "P0":
		return 0
	case "P1":
		return 1
	case "P2":
		return 2
	case "P3":
		return 3
	default:
		return 4
	}
}
