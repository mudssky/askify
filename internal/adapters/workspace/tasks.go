package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type rawTaskJSON struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Status      string          `json:"status"`
	Priority    string          `json:"priority"`
	Scope       string          `json:"scope"`
	Assignee    string          `json:"assignee"`
	Parent      string          `json:"parent"`
	Branch      string          `json:"branch"`
	CreatedAt   string          `json:"createdAt"`
	CompletedAt string          `json:"completedAt"`
	Repos       json.RawMessage `json:"repos"`
}

func (r *Registry) loadTasks(ws *discoveredWorkspace) ([]*TaskNode, int) {
	var active []*TaskNode
	seenDirs := map[string]bool{}
	archivedCount := 0

	var taskRoots []string
	if ws.fernflowDir != "" {
		taskRoots = append(taskRoots, filepath.Join(ws.fernflowDir, "tasks"))
		archivedCount += countArchivedTasks(filepath.Join(ws.fernflowDir, "archive"))
	}
	if ws.trellisDir != "" {
		taskRoots = append(taskRoots, filepath.Join(ws.trellisDir, "tasks"))
	}

	for _, tasksDir := range taskRoots {
		entries, err := os.ReadDir(tasksDir)
		if err != nil {
			continue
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
				archivedCount += countArchivedTasks(full)
				continue
			}
			if seenDirs[name] {
				continue
			}
			node, ok := parseTaskDir(full, name)
			if !ok {
				continue
			}
			seenDirs[name] = true
			active = append(active, node)
		}
	}

	sort.Slice(active, func(i, j int) bool {
		if active[i].Status != active[j].Status {
			return statusRank(active[i].Status) < statusRank(active[j].Status)
		}
		if active[i].Priority != active[j].Priority {
			return priorityRank(active[i].Priority) < priorityRank(active[j].Priority)
		}
		if active[i].CreatedAt != active[j].CreatedAt {
			return active[i].CreatedAt > active[j].CreatedAt
		}
		return active[i].DirName < active[j].DirName
	})

	return active, archivedCount
}

func countArchivedTasks(dir string) int {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return 0
	}
	count := 0
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && d.Name() == "task.json" {
			count++
		}
		return nil
	})
	return count
}

func parseTaskDir(dirPath, dirName string) (*TaskNode, bool) {
	taskJSONPath := filepath.Join(dirPath, "task.json")
	info, err := os.Lstat(taskJSONPath)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, false
	}
	rawBytes, err := os.ReadFile(taskJSONPath)
	if err != nil {
		return nil, false
	}
	var raw rawTaskJSON
	if err := json.Unmarshal(rawBytes, &raw); err != nil {
		return nil, false
	}

	id := strings.TrimSpace(raw.ID)
	if id == "" {
		id = dirName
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
		status = "planning"
	}

	docs := collectTaskDocs(dirPath, dirName)
	return &TaskNode{
		DirName:     dirName,
		ID:          id,
		Name:        name,
		Title:       title,
		Description: strings.TrimSpace(raw.Description),
		Status:      status,
		Priority:    strings.ToUpper(strings.TrimSpace(raw.Priority)),
		Scope:       strings.TrimSpace(raw.Scope),
		Assignee:    strings.TrimSpace(raw.Assignee),
		Parent:      strings.TrimSpace(raw.Parent),
		Repos:       parseTaskRepos(raw.Repos),
		Branch:      strings.TrimSpace(raw.Branch),
		CreatedAt:   strings.TrimSpace(raw.CreatedAt),
		CompletedAt: strings.TrimSpace(raw.CompletedAt),
		Docs:        docs,
	}, true
}

func collectTaskDocs(dirPath, dirName string) []string {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil
	}
	preferred := map[string]int{
		"prd.md":       1,
		"design.md":    2,
		"implement.md": 3,
		"review.md":    4,
	}
	var docs []string
	for _, entry := range entries {
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if strings.HasSuffix(strings.ToLower(entry.Name()), ".md") {
			docs = append(docs, filepath.ToSlash(filepath.Join(dirName, entry.Name())))
		}
	}
	sort.Slice(docs, func(i, j int) bool {
		bi := strings.ToLower(filepath.Base(docs[i]))
		bj := strings.ToLower(filepath.Base(docs[j]))
		ri, okI := preferred[bi]
		rj, okJ := preferred[bj]
		if okI && okJ && ri != rj {
			return ri < rj
		}
		if okI != okJ {
			return okI
		}
		return bi < bj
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
					out = append(out, strings.TrimSpace(v))
					break
				}
			}
		}
		return out
	}
	return nil
}

func buildTaskTreeAndStats(tasks []*TaskNode, archivedCount int) ([]*TaskNode, TaskStats) {
	stats := TaskStats{
		Total:      len(tasks) + archivedCount,
		Active:     len(tasks),
		Archived:   archivedCount,
		ByStatus:   map[string]int{},
		ByPriority: map[string]int{},
	}

	// 克隆浅节点用于挂接树形 children，避免破坏扁平列表或引入引用副作用。
	byKey := map[string]*TaskNode{}
	cloned := make([]*TaskNode, 0, len(tasks))
	for _, t := range tasks {
		stats.ByStatus[t.Status]++
		prio := t.Priority
		if prio == "" {
			prio = "NONE"
		}
		stats.ByPriority[prio]++

		cp := *t
		cp.Children = nil
		cloned = append(cloned, &cp)
		byKey[cp.DirName] = &cp
		if _, exists := byKey[cp.ID]; !exists {
			byKey[cp.ID] = &cp
		}
		if _, exists := byKey[cp.Name]; !exists {
			byKey[cp.Name] = &cp
		}
	}

	var roots []*TaskNode
	for _, node := range cloned {
		parentKey := strings.TrimSpace(node.Parent)
		if parentKey == "" {
			roots = append(roots, node)
			continue
		}
		parentNode, ok := byKey[parentKey]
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
