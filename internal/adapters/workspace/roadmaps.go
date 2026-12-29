package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type rawRoadmapMilestone struct {
	ID            string              `json:"id"`
	Title         string              `json:"title"`
	TargetVersion string              `json:"target_version"`
	DueDate       string              `json:"due_date"`
	Description   string              `json:"description"`
	Acceptance    string              `json:"acceptance"`
	Checkpoint    string              `json:"checkpoint"`
	ExternalRef   *RoadmapExternalRef `json:"external_ref"`
	Tasks         []string            `json:"tasks"`
}

type rawRoadmapJSON struct {
	Schema           int                   `json:"schema"`
	ID               string                `json:"id"`
	Title            string                `json:"title"`
	Description      string                `json:"description"`
	Status           string                `json:"status"`
	Scope            string                `json:"scope"`
	Naming           string                `json:"naming"`
	CheckpointPolicy string                `json:"checkpoint_policy"`
	CreatedAt        string                `json:"createdAt"`
	CreatedAt2       string                `json:"created_at"`
	ExternalRef      *RoadmapExternalRef   `json:"external_ref"`
	Milestones       []rawRoadmapMilestone `json:"milestones"`
}

type roadmapDirCandidate struct {
	slug     string
	absDir   string
	jsonPath string
	mdPath   string
	hasMD    bool
}

// discoverRoadmapCandidates 扫描 <fernflowDir>/roadmaps/<slug>/roadmap.json 与
// <trellisDir>/roadmaps/<slug>/roadmap.json（兼容 FernFlow trellis:reuse 模式，跳过符号链接与隐藏目录）。
// 当两者均存在同名 slug 时优先保留 .fernflow；对不含 roadmaps/ 目录的工作区安全返回空切片。
func discoverRoadmapCandidates(ws *discoveredWorkspace) []roadmapDirCandidate {
	if ws == nil {
		return nil
	}
	var roots []string
	if ws.fernflowDir != "" {
		roots = append(roots, filepath.Join(ws.fernflowDir, "roadmaps"))
	}
	if ws.trellisDir != "" {
		roots = append(roots, filepath.Join(ws.trellisDir, "roadmaps"))
	}
	if len(roots) == 0 {
		return nil
	}

	seenSlug := make(map[string]bool)
	var out []roadmapDirCandidate
	for _, roadmapsRoot := range roots {
		info, err := os.Lstat(roadmapsRoot)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		entries, err := os.ReadDir(roadmapsRoot)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			slug := entry.Name()
			if strings.HasPrefix(slug, ".") || seenSlug[slug] {
				continue
			}
			absDir := filepath.Join(roadmapsRoot, slug)
			dInfo, err := os.Lstat(absDir)
			if err != nil || !dInfo.IsDir() || dInfo.Mode()&os.ModeSymlink != 0 {
				continue
			}
			jsonPath := filepath.Join(absDir, "roadmap.json")
			if _, ok := isRegularNonSymlink(jsonPath); !ok {
				continue
			}
			mdPath := filepath.Join(absDir, "roadmap.md")
			_, hasMD := isRegularNonSymlink(mdPath)
			seenSlug[slug] = true
			out = append(out, roadmapDirCandidate{
				slug:     slug,
				absDir:   absDir,
				jsonPath: jsonPath,
				mdPath:   mdPath,
				hasMD:    hasMD,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].slug < out[j].slug
	})
	return out
}

// parseRoadmapBytes 解析 FernFlow roadmap-v1 JSON 并合并 roadmap.md 按 ## <milestone_id> 锚定的正文说明。
func parseRoadmapBytes(rawBytes []byte, mdContent, slug, docRelPath string) (Roadmap, bool) {
	var raw rawRoadmapJSON
	if err := json.Unmarshal(rawBytes, &raw); err != nil {
		return Roadmap{}, false
	}
	id := firstNonEmpty(raw.ID, slug)
	title := firstNonEmpty(raw.Title, id)
	if id == "" || title == "" {
		return Roadmap{}, false
	}
	schema := raw.Schema
	if schema <= 0 {
		schema = 1
	}
	status := strings.ToLower(strings.TrimSpace(raw.Status))
	if status == "" {
		status = "active"
	}
	naming := strings.ToLower(strings.TrimSpace(raw.Naming))
	if naming == "" {
		naming = "custom"
	}
	checkpointPolicy := strings.ToLower(strings.TrimSpace(raw.CheckpointPolicy))
	if checkpointPolicy == "" {
		checkpointPolicy = "milestone"
	}

	milestoneIDs := make(map[string]bool, len(raw.Milestones))
	for _, m := range raw.Milestones {
		if mid := strings.TrimSpace(m.ID); mid != "" {
			milestoneIDs[mid] = true
		}
	}
	docSummary, sections := parseRoadmapMarkdownSections(mdContent, milestoneIDs)

	milestones := make([]RoadmapMilestone, 0, len(raw.Milestones))
	seenMS := map[string]bool{}
	for _, m := range raw.Milestones {
		mid := strings.TrimSpace(m.ID)
		if mid == "" || seenMS[mid] {
			continue
		}
		seenMS[mid] = true
		mTitle := firstNonEmpty(m.Title, mid)
		seenTasks := map[string]bool{}
		var refs []string
		for _, ref := range m.Tasks {
			cleaned := strings.TrimSpace(ref)
			if cleaned == "" || seenTasks[cleaned] {
				continue
			}
			seenTasks[cleaned] = true
			refs = append(refs, cleaned)
		}
		milestones = append(milestones, RoadmapMilestone{
			ID:            mid,
			Title:         mTitle,
			TargetVersion: strings.TrimSpace(m.TargetVersion),
			DueDate:       strings.TrimSpace(m.DueDate),
			Description:   strings.TrimSpace(m.Description),
			Acceptance:    strings.TrimSpace(m.Acceptance),
			Checkpoint:    strings.ToLower(strings.TrimSpace(m.Checkpoint)),
			ExternalRef:   sanitizeExternalRef(m.ExternalRef),
			TaskRefs:      refs,
			DocSection:    sections[mid],
		})
	}

	return Roadmap{
		SourceKind:       string(FrameworkFernFlow),
		Projected:        false,
		Schema:           schema,
		ID:               id,
		Slug:             firstNonEmpty(slug, id),
		Title:            title,
		Description:      strings.TrimSpace(raw.Description),
		Status:           status,
		Scope:            strings.TrimSpace(raw.Scope),
		Naming:           naming,
		CheckpointPolicy: checkpointPolicy,
		CreatedAt:        firstNonEmpty(raw.CreatedAt, raw.CreatedAt2),
		ExternalRef:      sanitizeExternalRef(raw.ExternalRef),
		DocPath:          strings.TrimSpace(docRelPath),
		DocSummary:       docSummary,
		Milestones:       milestones,
		MilestoneCount:   len(milestones),
	}, true
}

func sanitizeExternalRef(ref *RoadmapExternalRef) *RoadmapExternalRef {
	if ref == nil {
		return nil
	}
	clean := &RoadmapExternalRef{
		Provider:     strings.ToLower(strings.TrimSpace(ref.Provider)),
		Kind:         strings.ToLower(strings.TrimSpace(ref.Kind)),
		Ref:          strings.TrimSpace(ref.Ref),
		URL:          strings.TrimSpace(ref.URL),
		CloseOnMerge: ref.CloseOnMerge,
	}
	if clean.Provider == "" && clean.Kind == "" && clean.Ref == "" && clean.URL == "" {
		return nil
	}
	return clean
}

// parseRoadmapMarkdownSections 从 roadmap.md 中提取：
// 1. 每个里程碑锚点（## <milestone_id>）对应的 Markdown 正文；
// 2. 位于非里程碑章节（如「## 目标与范围」）的概览摘要。
func parseRoadmapMarkdownSections(md string, milestoneIDs map[string]bool) (string, map[string]string) {
	sections := map[string]string{}
	if strings.TrimSpace(md) == "" {
		return "", sections
	}
	normalized := strings.ReplaceAll(md, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var (
		inFence       bool
		currentKey    string // "" 表示顶部 intro，milestone id 表示里程碑正文，"_other:<heading>" 表示其他章节
		currentHeader string
		buf           []string
		overviewParts []string
	)

	flush := func() {
		body := strings.TrimSpace(strings.Join(buf, "\n"))
		if body == "" {
			buf = nil
			return
		}
		switch {
		case currentKey == "":
			// 跳过仅包含一级标题 # Title 的头部
			cleaned := stripLeadingH1(body)
			if cleaned != "" {
				overviewParts = append(overviewParts, cleaned)
			}
		case milestoneIDs[currentKey]:
			sections[currentKey] = body
		default:
			if strings.Contains(currentHeader, "目标") || strings.Contains(strings.ToLower(currentHeader), "goal") || strings.Contains(strings.ToLower(currentHeader), "overview") || strings.Contains(strings.ToLower(currentHeader), "scope") {
				overviewParts = append(overviewParts, body)
			}
		}
		buf = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			buf = append(buf, line)
			continue
		}
		if !inFence && strings.HasPrefix(trimmed, "## ") {
			flush()
			heading := strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			currentHeader = heading
			if milestoneIDs[heading] {
				currentKey = heading
			} else {
				currentKey = "_other:" + heading
			}
			continue
		}
		buf = append(buf, line)
	}
	flush()

	return strings.TrimSpace(strings.Join(overviewParts, "\n\n")), sections
}

func stripLeadingH1(s string) string {
	lines := strings.Split(s, "\n")
	idx := 0
	for idx < len(lines) {
		t := strings.TrimSpace(lines[idx])
		if t == "" || strings.HasPrefix(t, "# ") {
			idx++
			continue
		}
		break
	}
	return strings.TrimSpace(strings.Join(lines[idx:], "\n"))
}

func isTaskCompletedForRoadmap(t *TaskNode) bool {
	if t == nil {
		return false
	}
	if t.Archived {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(t.Status)) {
	case "completed", "done", "closed", "cancelled":
		return true
	default:
		return false
	}
}

func isTaskInProgressForRoadmap(t *TaskNode) bool {
	if t == nil || t.Archived {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(t.Status)) {
	case "in_progress", "doing", "review":
		return true
	default:
		return false
	}
}

func computeMilestoneStats(ms *RoadmapMilestone) {
	total := len(ms.ResolvedTasks)
	completed := 0
	inProgress := 0
	archived := 0
	hasBlocked := false

	for _, t := range ms.ResolvedTasks {
		if t.Archived {
			archived++
		}
		if isTaskCompletedForRoadmap(t) {
			completed++
		} else if strings.EqualFold(strings.TrimSpace(t.Status), "blocked") {
			hasBlocked = true
		} else if isTaskInProgressForRoadmap(t) {
			inProgress++
		}
	}

	ms.TotalTasks = total
	ms.CompletedTasks = completed
	ms.InProgressTasks = inProgress
	ms.ArchivedTasks = archived
	ms.IsBaseline = ms.IsBaseline || (total > 0 && archived == total)

	switch {
	case total == 0:
		if strings.TrimSpace(ms.Status) == "" {
			ms.Status = "empty"
		}
	case completed == total:
		ms.Status = "completed"
	case hasBlocked:
		ms.Status = "blocked"
	case inProgress > 0 || completed > 0:
		ms.Status = "in_progress"
	default:
		if strings.TrimSpace(ms.Status) == "" || ms.Status == "empty" {
			ms.Status = "planning"
		}
	}
}

// hydrateLocalRoadmaps 将本地 FernFlow Roadmap 与工作区全部任务（含活跃与已归档基线）关联水合，
// 计算每个里程碑的完成进度、状态、缺失任务与归档基线标记。
func hydrateLocalRoadmaps(rawRoadmaps []Roadmap, allTasks []*TaskNode) []Roadmap {
	if len(rawRoadmaps) == 0 {
		return nil
	}

	byKey := make(map[string]*TaskNode, len(allTasks)*3)
	byWSRoadmapMS := map[string][]*TaskNode{}

	for _, t := range allTasks {
		if t == nil {
			continue
		}
		wsID := strings.TrimSpace(t.WorkspaceID)
		register := func(k string) {
			k = strings.TrimSpace(k)
			if k == "" {
				return
			}
			full := scopedTaskKey(wsID, k)
			// 活跃任务优先于同名归档任务（正常不会并存，防御性兜底）
			if prev, exists := byKey[full]; !exists || (prev.Archived && !t.Archived) {
				byKey[full] = t
			}
		}
		register(t.DirName)
		register(t.RelDir)
		register(t.ID)

		rmID := strings.TrimSpace(t.Roadmap)
		msID := strings.TrimSpace(t.Milestone)
		if rmID != "" && msID != "" {
			bucket := wsID + "\x00" + rmID + "\x00" + msID
			byWSRoadmapMS[bucket] = append(byWSRoadmapMS[bucket], t)
		}
	}

	out := make([]Roadmap, 0, len(rawRoadmaps))
	for _, rm := range rawRoadmaps {
		cp := rm
		cp.Milestones = make([]RoadmapMilestone, 0, len(rm.Milestones))
		totalTasks := 0
		completedTasks := 0
		archivedTasks := 0

		for _, ms := range rm.Milestones {
			msc := ms
			seenTaskKey := map[string]bool{}
			resolved := make([]*TaskNode, 0, len(ms.TaskRefs))
			var missing []string

			addResolved := func(node *TaskNode) {
				if node == nil {
					return
				}
				tk := scopedTaskKey(node.WorkspaceID, firstNonEmpty(node.RelDir, node.DirName, node.ID))
				if seenTaskKey[tk] {
					return
				}
				seenTaskKey[tk] = true
				nodeCopy := *node
				nodeCopy.Children = nil
				if strings.TrimSpace(nodeCopy.Milestone) == "" {
					nodeCopy.Milestone = ms.ID
				}
				if strings.TrimSpace(nodeCopy.Roadmap) == "" {
					nodeCopy.Roadmap = rm.ID
				}
				resolved = append(resolved, &nodeCopy)
			}

			for _, ref := range ms.TaskRefs {
				node := byKey[scopedTaskKey(rm.WorkspaceID, ref)]
				if node == nil {
					missing = append(missing, ref)
					continue
				}
				addResolved(node)
			}
			// 补充那些在 task.json 中声明了该 roadmap + milestone、但尚未写入 roadmap.json tasks[] 的任务
			extraBucket := strings.TrimSpace(rm.WorkspaceID) + "\x00" + strings.TrimSpace(rm.ID) + "\x00" + strings.TrimSpace(ms.ID)
			for _, extra := range byWSRoadmapMS[extraBucket] {
				addResolved(extra)
			}

			msc.ResolvedTasks = resolved
			msc.MissingTasks = missing
			computeMilestoneStats(&msc)
			msc.EffectiveCheckpoint = ResolveMilestoneCheckpoint(rm.CheckpointPolicy, msc.Checkpoint, msc.IsBaseline)
			for _, t := range msc.ResolvedTasks {
				t.EffectiveCheckpoint = ResolveTaskCheckpoint(rm.CheckpointPolicy, msc.Checkpoint, t.Checkpoint, msc.IsBaseline)
			}
			totalTasks += msc.TotalTasks
			completedTasks += msc.CompletedTasks
			archivedTasks += msc.ArchivedTasks
			cp.Milestones = append(cp.Milestones, msc)
		}

		cp.MilestoneCount = len(cp.Milestones)
		cp.TotalTasks = totalTasks
		cp.CompletedTasks = completedTasks
		cp.ArchivedTasks = archivedTasks
		if cp.SourceKind == "" {
			cp.SourceKind = string(FrameworkFernFlow)
		}
		out = append(out, cp)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].WorkspaceName != out[j].WorkspaceName {
			return out[i].WorkspaceName < out[j].WorkspaceName
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func isExternalSourceKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case string(FrameworkGitLab), string(FrameworkGitea), string(FrameworkGitHub):
		return true
	default:
		return false
	}
}

func externalGroupDisplayName(t *TaskNode) (groupKey, displayTitle string) {
	src := strings.ToLower(strings.TrimSpace(t.SourceKind))
	extID := strings.TrimSpace(t.ExternalID)
	if idx := strings.Index(extID, "#"); idx > 0 {
		repoPath := strings.TrimSpace(extID[:idx])
		if repoPath != "" {
			return src + ":" + strings.ToLower(repoPath), repoPath
		}
	}
	if len(t.Repos) > 0 && strings.TrimSpace(t.Repos[0]) != "" {
		r := strings.TrimSpace(t.Repos[0])
		return src + ":" + strings.ToLower(r), r
	}
	wsName := firstNonEmpty(t.WorkspaceName, t.WorkspaceID, src)
	return src + ":" + strings.ToLower(wsName), wsName
}

func sourceBrandLabel(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "gitlab":
		return "GitLab"
	case "gitea":
		return "Gitea"
	case "github":
		return "GitHub"
	default:
		return kind
	}
}

// projectExternalRoadmaps 将外部任务源（GitLab / Gitea / GitHub）中携带 Milestone 的已去重任务
// 自动聚合投影为只读虚拟路线图（阶段一零新增外部 API 轮询，保持只读不反写边界）。
func projectExternalRoadmaps(allTasks []*TaskNode) []Roadmap {
	type msBucket struct {
		name  string
		tasks []*TaskNode
	}
	type projGroup struct {
		key           string
		title         string
		workspaceID   string
		workspaceName string
		sourceKind    string
		milestones    map[string]*msBucket
	}

	groups := map[string]*projGroup{}
	for _, t := range allTasks {
		if t == nil || !isExternalSourceKind(t.SourceKind) {
			continue
		}
		msName := strings.TrimSpace(t.Milestone)
		if msName == "" {
			continue
		}
		gKey, gTitle := externalGroupDisplayName(t)
		grp, ok := groups[gKey]
		if !ok {
			grp = &projGroup{
				key:           gKey,
				title:         gTitle,
				workspaceID:   t.WorkspaceID,
				workspaceName: firstNonEmpty(t.WorkspaceName, gTitle),
				sourceKind:    strings.ToLower(strings.TrimSpace(t.SourceKind)),
				milestones:    map[string]*msBucket{},
			}
			groups[gKey] = grp
		}
		msKey := strings.ToLower(msName)
		mb, ok := grp.milestones[msKey]
		if !ok {
			mb = &msBucket{name: msName}
			grp.milestones[msKey] = mb
		}
		cp := *t
		cp.Children = nil
		mb.tasks = append(mb.tasks, &cp)
	}

	if len(groups) == 0 {
		return nil
	}

	out := make([]Roadmap, 0, len(groups))
	for _, grp := range groups {
		msList := make([]RoadmapMilestone, 0, len(grp.milestones))
		totalTasks := 0
		completedTasks := 0
		archivedTasks := 0

		for _, mb := range grp.milestones {
			sort.Slice(mb.tasks, func(i, j int) bool {
				if mb.tasks[i].Archived != mb.tasks[j].Archived {
					return !mb.tasks[i].Archived
				}
				ri := statusRank(mb.tasks[i].Status)
				rj := statusRank(mb.tasks[j].Status)
				if ri != rj {
					return ri < rj
				}
				return mb.tasks[i].UpdatedAt > mb.tasks[j].UpdatedAt
			})

			ms := RoadmapMilestone{
				ID:            mb.name,
				Title:         mb.name,
				ResolvedTasks: mb.tasks,
			}
			computeMilestoneStats(&ms)
			totalTasks += ms.TotalTasks
			completedTasks += ms.CompletedTasks
			archivedTasks += ms.ArchivedTasks
			msList = append(msList, ms)
		}

		// 活跃里程碑优先于已完成/纯归档里程碑，内部按名称自然序排列
		sort.Slice(msList, func(i, j int) bool {
			doneI := msList[i].Status == "completed"
			doneJ := msList[j].Status == "completed"
			if doneI != doneJ {
				return !doneI
			}
			return msList[i].Title < msList[j].Title
		})

		status := "active"
		if totalTasks > 0 && completedTasks == totalTasks {
			status = "completed"
		}
		brand := sourceBrandLabel(grp.sourceKind)
		out = append(out, Roadmap{
			WorkspaceID:      grp.workspaceID,
			WorkspaceName:    grp.workspaceName,
			SourceKind:       grp.sourceKind,
			Projected:        true,
			Schema:           1,
			ID:               "ext-" + slugifyID(grp.key),
			Slug:             slugifyID(grp.key),
			Title:            grp.title + " · " + brand + " Milestones",
			Description:      "由已同步的 " + brand + " Issues 按 Milestone 字段自动聚合投影（只读，不反写远端平台）。",
			Status:           status,
			Naming:           "custom",
			CheckpointPolicy: "manual",
			Milestones:       msList,
			MilestoneCount:   len(msList),
			TotalTasks:       totalTasks,
			CompletedTasks:   completedTasks,
			ArchivedTasks:    archivedTasks,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].SourceKind != out[j].SourceKind {
			return out[i].SourceKind < out[j].SourceKind
		}
		return out[i].Title < out[j].Title
	})
	return out
}
