package workspace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	// ErrBuiltinReadOnly 表示目标工作区并非内置可写工作区（本地 FernFlow/Trellis 与外部 Issue 源严格只读）。
	ErrBuiltinReadOnly = errors.New("workspace is read-only (only builtin workspaces support write operations)")
	// ErrAlreadyExists 表示待创建的内置工作区、路线图或里程碑 ID 已存在。
	ErrAlreadyExists = errors.New("resource already exists")
	// ErrNotFound 表示请求的内置路线图、里程碑、任务或文档不存在。
	ErrNotFound = errors.New("resource not found")
	// ErrInvalidInput 表示请求参数未通过 Schema 校验。
	ErrInvalidInput = errors.New("invalid input")
)

var validSlugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// BuiltinTaskDocInput 表示创建或写入内置任务 Markdown 文档时的输入负载。
type BuiltinTaskDocInput struct {
	Path    string `json:"path"`
	Title   string `json:"title,omitempty"`
	Content string `json:"content"`
}

// BuiltinTaskDoc 表示已落盘的一篇内置任务 Markdown 文档。
type BuiltinTaskDoc struct {
	WorkspaceID string `json:"workspace_id"`
	TaskID      string `json:"task_id"`
	Path        string `json:"path"`     // 任务内文档名，如 prd.md
	RelPath     string `json:"rel_path"` // ws_docs 完整相对路径，如 tsk-20261221-001/prd.md
	Title       string `json:"title"`
	Content     string `json:"content"`
	SizeBytes   int64  `json:"size_bytes"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// BuiltinTaskDetail 表示单条任务的完整详情（含任务元数据与全部关联文档）。
type BuiltinTaskDetail struct {
	Task *TaskNode        `json:"task"`
	Docs []BuiltinTaskDoc `json:"docs"`
}

// CreateBuiltinWorkspaceRequest 创建内置原生可写工作区的请求负载。
type CreateBuiltinWorkspaceRequest struct {
	OwnerUserID string `json:"-"`
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

// UpdateBuiltinWorkspaceRequest 更新内置工作区显示名与简介。
type UpdateBuiltinWorkspaceRequest struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// CreateBuiltinRoadmapRequest 创建内置路线图的请求负载。
type CreateBuiltinRoadmapRequest struct {
	ID               string              `json:"id"`
	Title            string              `json:"title"`
	Description      string              `json:"description,omitempty"`
	Status           string              `json:"status,omitempty"`            // active | completed | archived
	Naming           string              `json:"naming,omitempty"`            // version | phase | custom
	CheckpointPolicy string              `json:"checkpoint_policy,omitempty"` // task | milestone | release | manual
	DocMarkdown      string              `json:"doc_markdown,omitempty"`
	ExternalRef      *RoadmapExternalRef `json:"external_ref,omitempty"`
}

// UpdateBuiltinRoadmapRequest 更新内置路线图字段。
type UpdateBuiltinRoadmapRequest struct {
	Title            *string             `json:"title,omitempty"`
	Description      *string             `json:"description,omitempty"`
	Status           *string             `json:"status,omitempty"`
	Naming           *string             `json:"naming,omitempty"`
	CheckpointPolicy *string             `json:"checkpoint_policy,omitempty"`
	DocMarkdown      *string             `json:"doc_markdown,omitempty"`
	ExternalRef      *RoadmapExternalRef `json:"external_ref,omitempty"`
	ClearExternalRef bool                `json:"clear_external_ref,omitempty"`
}

// CreateBuiltinMilestoneRequest 在指定路线图下创建里程碑。
type CreateBuiltinMilestoneRequest struct {
	ID            string              `json:"id"`
	Title         string              `json:"title"`
	TargetVersion string              `json:"target_version,omitempty"`
	DueDate       string              `json:"due_date,omitempty"` // YYYY-MM-DD
	Description   string              `json:"description,omitempty"`
	Acceptance    string              `json:"acceptance,omitempty"`
	Status        string              `json:"status,omitempty"`     // planned | active | completed
	Checkpoint    string              `json:"checkpoint,omitempty"` // inherit | required | skip
	IsBaseline    bool                `json:"is_baseline,omitempty"`
	SortOrder     *int                `json:"sort_order,omitempty"`
	ExternalRef   *RoadmapExternalRef `json:"external_ref,omitempty"`
}

// UpdateBuiltinMilestoneRequest 更新指定里程碑字段。
type UpdateBuiltinMilestoneRequest struct {
	Title            *string             `json:"title,omitempty"`
	TargetVersion    *string             `json:"target_version,omitempty"`
	DueDate          *string             `json:"due_date,omitempty"`
	Description      *string             `json:"description,omitempty"`
	Acceptance       *string             `json:"acceptance,omitempty"`
	Status           *string             `json:"status,omitempty"`
	Checkpoint       *string             `json:"checkpoint,omitempty"`
	IsBaseline       *bool               `json:"is_baseline,omitempty"`
	SortOrder        *int                `json:"sort_order,omitempty"`
	ExternalRef      *RoadmapExternalRef `json:"external_ref,omitempty"`
	ClearExternalRef bool                `json:"clear_external_ref,omitempty"`
}

// CreateBuiltinTaskRequest 创建内置任务（支持多文档与可选自动创建工作区）。
type CreateBuiltinTaskRequest struct {
	WorkspaceID         string                `json:"workspace_id,omitempty"`
	AutoCreateWorkspace bool                  `json:"auto_create_workspace,omitempty"`
	Title               string                `json:"title"`
	Description         string                `json:"description,omitempty"`
	Status              string                `json:"status,omitempty"`   // planning | in_progress | review | blocked | completed | cancelled
	Priority            string                `json:"priority,omitempty"` // P0 | P1 | P2 | P3
	Roadmap             string                `json:"roadmap,omitempty"`
	Milestone           string                `json:"milestone,omitempty"`
	Parent              string                `json:"parent,omitempty"`
	DependsOn           []string              `json:"depends_on,omitempty"`
	Checkpoint          string                `json:"checkpoint,omitempty"` // inherit | required | skip
	Labels              []string              `json:"labels,omitempty"`
	Creator             string                `json:"creator,omitempty"`
	Assignee            string                `json:"assignee,omitempty"`
	Repos               []string              `json:"repos,omitempty"`
	Branch              string                `json:"branch,omitempty"`
	ExternalRef         *RoadmapExternalRef   `json:"external_ref,omitempty"`
	Docs                []BuiltinTaskDocInput `json:"docs,omitempty"`
}

// UpdateBuiltinTaskRequest 更新内置任务字段或归档状态。
type UpdateBuiltinTaskRequest struct {
	Title            *string             `json:"title,omitempty"`
	Description      *string             `json:"description,omitempty"`
	Status           *string             `json:"status,omitempty"`
	Priority         *string             `json:"priority,omitempty"`
	Roadmap          *string             `json:"roadmap,omitempty"`
	Milestone        *string             `json:"milestone,omitempty"`
	Parent           *string             `json:"parent,omitempty"`
	DependsOn        *[]string           `json:"depends_on,omitempty"`
	Checkpoint       *string             `json:"checkpoint,omitempty"`
	Labels           *[]string           `json:"labels,omitempty"`
	Assignee         *string             `json:"assignee,omitempty"`
	Repos            *[]string           `json:"repos,omitempty"`
	Branch           *string             `json:"branch,omitempty"`
	Archived         *bool               `json:"archived,omitempty"`
	ExternalRef      *RoadmapExternalRef `json:"external_ref,omitempty"`
	ClearExternalRef bool                `json:"clear_external_ref,omitempty"`
}

// ResolveMilestoneCheckpoint 根据路线图策略与里程碑自身覆盖项，推导该里程碑最终是否需要检查点验收。
func ResolveMilestoneCheckpoint(policy, msCheckpoint string, isBaseline bool) string {
	if isBaseline {
		return "none"
	}
	switch strings.ToLower(strings.TrimSpace(msCheckpoint)) {
	case "required", "review":
		return "required"
	case "skip", "none":
		return "none"
	}
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "milestone":
		return "required"
	default:
		return "none"
	}
}

// ResolveTaskCheckpoint 按「Task > Milestone > Roadmap.checkpoint_policy」三层规则推导单任务是否需要停下人工验收。
func ResolveTaskCheckpoint(policy, msCheckpoint, taskCheckpoint string, isBaseline bool) string {
	switch strings.ToLower(strings.TrimSpace(taskCheckpoint)) {
	case "required", "review":
		return "required"
	case "skip", "none":
		return "none"
	}
	if isBaseline {
		return "none"
	}
	if strings.EqualFold(strings.TrimSpace(policy), "task") {
		if strings.EqualFold(strings.TrimSpace(msCheckpoint), "skip") || strings.EqualFold(strings.TrimSpace(msCheckpoint), "none") {
			return "none"
		}
		return "required"
	}
	return "none"
}

func validateBuiltinSlug(raw string, label string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", fmt.Errorf("%w: %s is required", ErrInvalidInput, label)
	}
	if strings.HasPrefix(s, "__") || !validSlugRE.MatchString(s) {
		return "", fmt.Errorf("%w: %s %q must match ^[a-z0-9][a-z0-9_-]{0,63}$", ErrInvalidInput, label, raw)
	}
	return s, nil
}

func normalizeBuiltinTaskStatus(raw string, defaultVal string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = defaultVal
	}
	switch s {
	case "planning", "in_progress", "review", "blocked", "completed", "cancelled":
		return s, nil
	default:
		return "", fmt.Errorf("%w: invalid task status %q (must be planning|in_progress|review|blocked|completed|cancelled)", ErrInvalidInput, raw)
	}
}

func normalizeBuiltinPriority(raw string, defaultVal string) (string, error) {
	p := strings.ToUpper(strings.TrimSpace(raw))
	if p == "" {
		p = defaultVal
	}
	switch p {
	case "P0", "P1", "P2", "P3":
		return p, nil
	default:
		return "", fmt.Errorf("%w: invalid priority %q (must be P0|P1|P2|P3)", ErrInvalidInput, raw)
	}
}

func normalizeBuiltinRoadmapStatus(raw string, defaultVal string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = defaultVal
	}
	switch s {
	case "active", "completed", "archived":
		return s, nil
	default:
		return "", fmt.Errorf("%w: invalid roadmap status %q (must be active|completed|archived)", ErrInvalidInput, raw)
	}
}

func normalizeBuiltinRoadmapNaming(raw string, defaultVal string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = defaultVal
	}
	switch s {
	case "version", "phase", "custom":
		return s, nil
	default:
		return "", fmt.Errorf("%w: invalid roadmap naming %q (must be version|phase|custom)", ErrInvalidInput, raw)
	}
}

func normalizeBuiltinCheckpointPolicy(raw string, defaultVal string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = defaultVal
	}
	switch s {
	case "task", "milestone", "release", "manual":
		return s, nil
	default:
		return "", fmt.Errorf("%w: invalid checkpoint_policy %q (must be task|milestone|release|manual)", ErrInvalidInput, raw)
	}
}

func normalizeBuiltinMilestoneStatus(raw string, defaultVal string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = defaultVal
	}
	switch s {
	case "planned", "active", "completed":
		return s, nil
	default:
		return "", fmt.Errorf("%w: invalid milestone status %q (must be planned|active|completed)", ErrInvalidInput, raw)
	}
}

func normalizeBuiltinCheckpointOverride(raw string, defaultVal string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		s = defaultVal
	}
	switch s {
	case "inherit", "required", "skip":
		return s, nil
	case "review":
		return "required", nil
	case "none":
		return "skip", nil
	default:
		return "", fmt.Errorf("%w: invalid checkpoint %q (must be inherit|required|skip)", ErrInvalidInput, raw)
	}
}

func normalizeDueDate(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", fmt.Errorf("%w: invalid due_date %q (must be YYYY-MM-DD)", ErrInvalidInput, raw)
	}
	return s, nil
}

func normalizeStringList(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(vals))
	out := make([]string, 0, len(vals))
	for _, raw := range vals {
		v := strings.TrimSpace(raw)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func normalizeTaskDocName(raw string) (string, error) {
	s := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	if s == "" || strings.HasPrefix(s, "/") || strings.Contains(s, "\x00") {
		return "", fmt.Errorf("%w: invalid doc path %q", ErrInvalidInput, raw)
	}
	cleaned := path.Clean(s)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", fmt.Errorf("%w: invalid doc path %q", ErrInvalidInput, raw)
	}
	if !strings.HasSuffix(strings.ToLower(cleaned), ".md") {
		if strings.Contains(path.Base(cleaned), ".") {
			return "", fmt.Errorf("%w: task doc %q must end with .md", ErrInvalidInput, raw)
		}
		cleaned += ".md"
	}
	return cleaned, nil
}

func contentSHA256(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func extractMarkdownSummary(content string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		out = append(out, trimmed)
		if len(out) >= 3 || len(strings.Join(out, " ")) >= 200 {
			break
		}
	}
	summary := strings.TrimSpace(strings.Join(out, " "))
	if len([]rune(summary)) > 240 {
		summary = string([]rune(summary)[:240]) + "…"
	}
	return summary
}

func isBuiltinWorkspaceSummary(ws *WorkspaceSummary) bool {
	if ws == nil {
		return false
	}
	return ws.Kind == FrameworkBuiltin || strings.EqualFold(ws.SourceMode, "builtin")
}

func (s *Store) requireBuiltinWorkspaceLocked(workspaceID string) (*WorkspaceSummary, error) {
	ws, err := s.getWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	if !isBuiltinWorkspaceSummary(ws) {
		return nil, fmt.Errorf("%w: workspace %q has kind=%s", ErrBuiltinReadOnly, ws.ID, ws.Kind)
	}
	return ws, nil
}

func (s *Store) nextSequenceLocked(tx *sql.Tx, prefix string) (int, error) {
	var seq int
	err := tx.QueryRow(`SELECT seq FROM ws_sequences WHERE prefix = ?`, prefix).Scan(&seq)
	if err == sql.ErrNoRows {
		seq = 1
		if _, err := tx.Exec(`INSERT INTO ws_sequences (prefix, seq) VALUES (?, ?)`, prefix, seq); err != nil {
			return 0, err
		}
		return seq, nil
	}
	if err != nil {
		return 0, err
	}
	seq++
	if _, err := tx.Exec(`UPDATE ws_sequences SET seq = ? WHERE prefix = ?`, seq, prefix); err != nil {
		return 0, err
	}
	return seq, nil
}

// CreateBuiltinWorkspace 创建内置原生可写工作区（kind=builtin）。
func (s *Store) CreateBuiltinWorkspace(req CreateBuiltinWorkspaceRequest, now time.Time) (*WorkspaceSummary, error) {
	id, err := validateBuiltinSlug(req.ID, "workspace id")
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = id
	}
	desc := strings.TrimSpace(req.Description)
	ts := now.UTC().Format(time.RFC3339)

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.getWorkspaceLocked(id); err == nil {
		return nil, fmt.Errorf("%w: workspace %q already exists", ErrAlreadyExists, id)
	} else if !errors.Is(err, ErrWorkspaceNotFound) {
		return nil, err
	}

	if _, err := s.db.Exec(`
		INSERT INTO ws_workspaces (id, owner_user_id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, '', '', ?, 'builtin', '', 'builtin', ?, ?, ?)
	`, id, strings.TrimSpace(req.OwnerUserID), name, desc, string(FrameworkBuiltin), ts, ts, ts); err != nil {
		return nil, fmt.Errorf("insert builtin workspace: %w", err)
	}
	return s.getWorkspaceLocked(id)
}

// UpdateBuiltinWorkspace 更新内置工作区名称或简介。
func (s *Store) UpdateBuiltinWorkspace(workspaceID string, req UpdateBuiltinWorkspaceRequest, now time.Time) (*WorkspaceSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	name := ws.Name
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: workspace name cannot be empty", ErrInvalidInput)
		}
		name = trimmed
	}
	desc := ws.Description
	if req.Description != nil {
		desc = strings.TrimSpace(*req.Description)
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := s.db.Exec(`
		UPDATE ws_workspaces
		SET name = ?, description = ?, updated_at = ?, last_synced_at = ?
		WHERE id = ?
	`, name, desc, ts, ts, ws.ID); err != nil {
		return nil, err
	}
	return s.getWorkspaceLocked(ws.ID)
}

// DeleteBuiltinWorkspace 删除内置工作区及其名下全部路线图、任务与文档（严禁删除只读工作区）。
func (s *Store) DeleteBuiltinWorkspace(workspaceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	deleteQueries := []string{
		`DELETE FROM ws_file_state WHERE workspace_id = ?`,
		`DELETE FROM ws_docs WHERE workspace_id = ?`,
		`DELETE FROM ws_roadmaps WHERE workspace_id = ?`,
		`DELETE FROM ws_specs WHERE workspace_id = ?`,
		`DELETE FROM ws_tasks WHERE workspace_id = ?`,
		`DELETE FROM ws_events WHERE workspace_id = ?`,
		`DELETE FROM ws_workspaces WHERE id = ?`,
	}
	for _, q := range deleteQueries {
		if _, err := tx.Exec(q, ws.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

func (s *Store) getRawRoadmapLocked(workspaceID, roadmapID string) (*Roadmap, error) {
	var rm Roadmap
	var wsKind, extRefJSON, milestonesJSON string
	err := s.db.QueryRow(`
		SELECT r.workspace_id, COALESCE(w.name, r.workspace_id), COALESCE(w.kind, ''),
		       r.id, r.slug, r.title, r.description, r.status, r.scope,
		       r.naming, r.checkpoint_policy, r.created_at, r.updated_at, r.external_ref_json,
		       r.doc_path, r.doc_summary, r.milestones_json
		FROM ws_roadmaps r
		LEFT JOIN ws_workspaces w ON w.id = r.workspace_id
		WHERE r.workspace_id = ? AND r.id = ?
	`, workspaceID, roadmapID).Scan(
		&rm.WorkspaceID, &rm.WorkspaceName, &wsKind,
		&rm.ID, &rm.Slug, &rm.Title, &rm.Description, &rm.Status, &rm.Scope,
		&rm.Naming, &rm.CheckpointPolicy, &rm.CreatedAt, &rm.UpdatedAt, &extRefJSON,
		&rm.DocPath, &rm.DocSummary, &milestonesJSON,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("%w: roadmap %q", ErrNotFound, roadmapID)
		}
		return nil, err
	}
	if strings.EqualFold(wsKind, string(FrameworkBuiltin)) {
		rm.SourceKind = string(FrameworkBuiltin)
	} else {
		rm.SourceKind = string(FrameworkFernFlow)
	}
	rm.Schema = 1
	if strings.TrimSpace(extRefJSON) != "" {
		var ref RoadmapExternalRef
		if json.Unmarshal([]byte(extRefJSON), &ref) == nil {
			rm.ExternalRef = sanitizeExternalRef(&ref)
		}
	}
	if strings.TrimSpace(milestonesJSON) != "" {
		var ms []RoadmapMilestone
		if json.Unmarshal([]byte(milestonesJSON), &ms) == nil {
			rm.Milestones = ms
		}
	}
	return &rm, nil
}

func (s *Store) getHydratedRoadmapLocked(workspaceID, roadmapID string) (*Roadmap, error) {
	raw, err := s.getRawRoadmapLocked(workspaceID, roadmapID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.queryAllTasksForRoadmapsLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	hydrated := hydrateLocalRoadmaps([]Roadmap{*raw}, tasks)
	if len(hydrated) == 0 {
		return raw, nil
	}
	return &hydrated[0], nil
}

func (s *Store) saveRoadmapLocked(tx *sql.Tx, rm *Roadmap, docMarkdown *string, now time.Time) error {
	ts := now.UTC().Format(time.RFC3339)
	rm.UpdatedAt = ts
	if rm.CreatedAt == "" {
		rm.CreatedAt = ts
	}
	if rm.Slug == "" {
		rm.Slug = rm.ID
	}

	if docMarkdown != nil {
		trimmed := strings.TrimSpace(*docMarkdown)
		docRelPath := fmt.Sprintf("roadmaps/%s.md", rm.ID)
		if trimmed == "" {
			if _, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'roadmap' AND rel_path = ?`, rm.WorkspaceID, docRelPath); err != nil {
				return err
			}
			rm.DocPath = ""
			rm.DocSummary = ""
		} else {
			hash := contentSHA256(*docMarkdown)
			if _, err := tx.Exec(`
				INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
				VALUES (?, 'roadmap', ?, '', ?, ?, ?, ?, ?, ?)
				ON CONFLICT(workspace_id, kind, rel_path) DO UPDATE SET
					title = excluded.title,
					content = excluded.content,
					size_bytes = excluded.size_bytes,
					content_hash = excluded.content_hash,
					mtime_ns = excluded.mtime_ns,
					updated_at = excluded.updated_at
			`, rm.WorkspaceID, docRelPath, rm.Title, *docMarkdown, int64(len(*docMarkdown)), hash, now.UnixNano(), ts); err != nil {
				return err
			}
			rm.DocPath = docRelPath
			rm.DocSummary = extractMarkdownSummary(*docMarkdown)
		}
	}

	var extRefJSON string
	if ref := sanitizeExternalRef(rm.ExternalRef); ref != nil {
		if b, err := json.Marshal(ref); err == nil {
			extRefJSON = string(b)
		}
	}
	msPayload := make([]RoadmapMilestone, 0, len(rm.Milestones))
	for _, ms := range rm.Milestones {
		cp := ms
		cp.ResolvedTasks = nil
		cp.MissingTasks = nil
		cp.EffectiveCheckpoint = ""
		msPayload = append(msPayload, cp)
	}
	sort.SliceStable(msPayload, func(i, j int) bool {
		if msPayload[i].SortOrder != msPayload[j].SortOrder {
			return msPayload[i].SortOrder < msPayload[j].SortOrder
		}
		return msPayload[i].CreatedAt < msPayload[j].CreatedAt
	})
	msBytes, err := json.Marshal(msPayload)
	if err != nil {
		return err
	}
	hash := contentSHA256(rm.Title + "|" + rm.Description + "|" + rm.Status + "|" + rm.CheckpointPolicy + "|" + string(msBytes))

	if _, err := tx.Exec(`
		INSERT INTO ws_roadmaps (
			workspace_id, id, slug, title, description, status, scope,
			naming, checkpoint_policy, created_at, updated_at, external_ref_json,
			doc_path, doc_summary, milestones_json, content_hash, mtime_ns
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, id) DO UPDATE SET
			slug = excluded.slug,
			title = excluded.title,
			description = excluded.description,
			status = excluded.status,
			scope = excluded.scope,
			naming = excluded.naming,
			checkpoint_policy = excluded.checkpoint_policy,
			updated_at = excluded.updated_at,
			external_ref_json = excluded.external_ref_json,
			doc_path = excluded.doc_path,
			doc_summary = excluded.doc_summary,
			milestones_json = excluded.milestones_json,
			content_hash = excluded.content_hash,
			mtime_ns = excluded.mtime_ns
	`, rm.WorkspaceID, rm.ID, rm.Slug, rm.Title, rm.Description, rm.Status, rm.Scope,
		rm.Naming, rm.CheckpointPolicy, rm.CreatedAt, rm.UpdatedAt, extRefJSON,
		rm.DocPath, rm.DocSummary, string(msBytes), hash, now.UnixNano()); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, rm.WorkspaceID)
	return err
}

// CreateBuiltinRoadmap 在指定内置工作区下创建路线图。
func (s *Store) CreateBuiltinRoadmap(workspaceID string, req CreateBuiltinRoadmapRequest, now time.Time) (*Roadmap, error) {
	rmID, err := validateBuiltinSlug(req.ID, "roadmap id")
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: roadmap title is required", ErrInvalidInput)
	}
	status, err := normalizeBuiltinRoadmapStatus(req.Status, "active")
	if err != nil {
		return nil, err
	}
	naming, err := normalizeBuiltinRoadmapNaming(req.Naming, "version")
	if err != nil {
		return nil, err
	}
	policy, err := normalizeBuiltinCheckpointPolicy(req.CheckpointPolicy, "milestone")
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	if _, err := s.getRawRoadmapLocked(ws.ID, rmID); err == nil {
		return nil, fmt.Errorf("%w: roadmap %q already exists in workspace %q", ErrAlreadyExists, rmID, ws.ID)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	rm := &Roadmap{
		WorkspaceID:      ws.ID,
		WorkspaceName:    ws.Name,
		SourceKind:       string(FrameworkBuiltin),
		Schema:           1,
		ID:               rmID,
		Slug:             rmID,
		Title:            title,
		Description:      strings.TrimSpace(req.Description),
		Status:           status,
		Naming:           naming,
		CheckpointPolicy: policy,
		ExternalRef:      sanitizeExternalRef(req.ExternalRef),
		Milestones:       []RoadmapMilestone{},
	}
	var docPtr *string
	if strings.TrimSpace(req.DocMarkdown) != "" {
		doc := req.DocMarkdown
		docPtr = &doc
	}
	if err := s.saveRoadmapLocked(tx, rm, docPtr, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return s.getHydratedRoadmapLocked(ws.ID, rmID)
}

// GetBuiltinRoadmap 获取单条路线图（含水合里程碑与任务）。
func (s *Store) GetBuiltinRoadmap(workspaceID, roadmapID string) (*Roadmap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.getWorkspaceLocked(workspaceID); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmapLocked(workspaceID, strings.TrimSpace(roadmapID))
}

// UpdateBuiltinRoadmap 更新内置路线图元信息与文档。
func (s *Store) UpdateBuiltinRoadmap(workspaceID, roadmapID string, req UpdateBuiltinRoadmapRequest, now time.Time) (*Roadmap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmapLocked(ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return nil, err
	}

	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return nil, fmt.Errorf("%w: roadmap title cannot be empty", ErrInvalidInput)
		}
		rm.Title = t
	}
	if req.Description != nil {
		rm.Description = strings.TrimSpace(*req.Description)
	}
	if req.Status != nil {
		st, err := normalizeBuiltinRoadmapStatus(*req.Status, rm.Status)
		if err != nil {
			return nil, err
		}
		rm.Status = st
	}
	if req.Naming != nil {
		n, err := normalizeBuiltinRoadmapNaming(*req.Naming, rm.Naming)
		if err != nil {
			return nil, err
		}
		rm.Naming = n
	}
	if req.CheckpointPolicy != nil {
		p, err := normalizeBuiltinCheckpointPolicy(*req.CheckpointPolicy, rm.CheckpointPolicy)
		if err != nil {
			return nil, err
		}
		rm.CheckpointPolicy = p
	}
	if req.ClearExternalRef {
		rm.ExternalRef = nil
	} else if req.ExternalRef != nil {
		rm.ExternalRef = sanitizeExternalRef(req.ExternalRef)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := s.saveRoadmapLocked(tx, rm, req.DocMarkdown, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return s.getHydratedRoadmapLocked(ws.ID, rm.ID)
}

// DeleteBuiltinRoadmap 删除内置路线图并解绑归属该路线图的任务（不删除任务本身）。
func (s *Store) DeleteBuiltinRoadmap(workspaceID, roadmapID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return err
	}
	rm, err := s.getRawRoadmapLocked(ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.Exec(`DELETE FROM ws_roadmaps WHERE workspace_id = ? AND id = ?`, ws.ID, rm.ID); err != nil {
		return err
	}
	if rm.DocPath != "" {
		if _, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'roadmap' AND rel_path = ?`, ws.ID, rm.DocPath); err != nil {
			return err
		}
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`UPDATE ws_tasks SET roadmap = '', milestone = '', updated_at = ? WHERE workspace_id = ? AND roadmap = ?`, ts, ws.ID, rm.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, ws.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

// CreateBuiltinMilestone 在内置路线图下新建里程碑。
func (s *Store) CreateBuiltinMilestone(workspaceID, roadmapID string, req CreateBuiltinMilestoneRequest, now time.Time) (*Roadmap, error) {
	msID, err := validateBuiltinSlug(req.ID, "milestone id")
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: milestone title is required", ErrInvalidInput)
	}
	status, err := normalizeBuiltinMilestoneStatus(req.Status, "planned")
	if err != nil {
		return nil, err
	}
	checkpoint, err := normalizeBuiltinCheckpointOverride(req.Checkpoint, "inherit")
	if err != nil {
		return nil, err
	}
	dueDate, err := normalizeDueDate(req.DueDate)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmapLocked(ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return nil, err
	}
	maxOrder := 0
	for _, existing := range rm.Milestones {
		if existing.ID == msID {
			return nil, fmt.Errorf("%w: milestone %q already exists in roadmap %q", ErrAlreadyExists, msID, rm.ID)
		}
		if existing.SortOrder > maxOrder {
			maxOrder = existing.SortOrder
		}
	}
	order := maxOrder + 10
	if req.SortOrder != nil {
		order = *req.SortOrder
	}
	ts := now.UTC().Format(time.RFC3339)
	rm.Milestones = append(rm.Milestones, RoadmapMilestone{
		ID:            msID,
		Title:         title,
		TargetVersion: strings.TrimSpace(req.TargetVersion),
		DueDate:       dueDate,
		Description:   strings.TrimSpace(req.Description),
		Acceptance:    strings.TrimSpace(req.Acceptance),
		Status:        status,
		Checkpoint:    checkpoint,
		IsBaseline:    req.IsBaseline,
		SortOrder:     order,
		ExternalRef:   sanitizeExternalRef(req.ExternalRef),
		CreatedAt:     ts,
		UpdatedAt:     ts,
	})

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := s.saveRoadmapLocked(tx, rm, nil, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return s.getHydratedRoadmapLocked(ws.ID, rm.ID)
}

// UpdateBuiltinMilestone 更新内置里程碑字段。
func (s *Store) UpdateBuiltinMilestone(workspaceID, roadmapID, milestoneID string, req UpdateBuiltinMilestoneRequest, now time.Time) (*Roadmap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmapLocked(ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return nil, err
	}
	targetIdx := -1
	for i := range rm.Milestones {
		if rm.Milestones[i].ID == strings.TrimSpace(milestoneID) {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return nil, fmt.Errorf("%w: milestone %q", ErrNotFound, milestoneID)
	}
	ms := rm.Milestones[targetIdx]
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return nil, fmt.Errorf("%w: milestone title cannot be empty", ErrInvalidInput)
		}
		ms.Title = t
	}
	if req.TargetVersion != nil {
		ms.TargetVersion = strings.TrimSpace(*req.TargetVersion)
	}
	if req.DueDate != nil {
		d, err := normalizeDueDate(*req.DueDate)
		if err != nil {
			return nil, err
		}
		ms.DueDate = d
	}
	if req.Description != nil {
		ms.Description = strings.TrimSpace(*req.Description)
	}
	if req.Acceptance != nil {
		ms.Acceptance = strings.TrimSpace(*req.Acceptance)
	}
	if req.Status != nil {
		st, err := normalizeBuiltinMilestoneStatus(*req.Status, ms.Status)
		if err != nil {
			return nil, err
		}
		ms.Status = st
	}
	if req.Checkpoint != nil {
		cp, err := normalizeBuiltinCheckpointOverride(*req.Checkpoint, ms.Checkpoint)
		if err != nil {
			return nil, err
		}
		ms.Checkpoint = cp
	}
	if req.IsBaseline != nil {
		ms.IsBaseline = *req.IsBaseline
	}
	if req.SortOrder != nil {
		ms.SortOrder = *req.SortOrder
	}
	if req.ClearExternalRef {
		ms.ExternalRef = nil
	} else if req.ExternalRef != nil {
		ms.ExternalRef = sanitizeExternalRef(req.ExternalRef)
	}
	ms.UpdatedAt = now.UTC().Format(time.RFC3339)
	rm.Milestones[targetIdx] = ms

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := s.saveRoadmapLocked(tx, rm, nil, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return s.getHydratedRoadmapLocked(ws.ID, rm.ID)
}

// DeleteBuiltinMilestone 删除里程碑并解绑归属该里程碑的任务。
func (s *Store) DeleteBuiltinMilestone(workspaceID, roadmapID, milestoneID string, now time.Time) (*Roadmap, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.requireBuiltinWorkspaceLocked(workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmapLocked(ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return nil, err
	}
	targetID := strings.TrimSpace(milestoneID)
	next := make([]RoadmapMilestone, 0, len(rm.Milestones))
	found := false
	for _, ms := range rm.Milestones {
		if ms.ID == targetID {
			found = true
			continue
		}
		next = append(next, ms)
	}
	if !found {
		return nil, fmt.Errorf("%w: milestone %q", ErrNotFound, milestoneID)
	}
	rm.Milestones = next

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if err := s.saveRoadmapLocked(tx, rm, nil, now); err != nil {
		return nil, err
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`UPDATE ws_tasks SET milestone = '', updated_at = ? WHERE workspace_id = ? AND roadmap = ? AND milestone = ?`, ts, ws.ID, rm.ID, targetID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return s.getHydratedRoadmapLocked(ws.ID, rm.ID)
}

func (s *Store) validateTaskRoadmapMilestoneLocked(workspaceID, roadmapID, milestoneID string) error {
	rmID := strings.TrimSpace(roadmapID)
	msID := strings.TrimSpace(milestoneID)
	if msID != "" && rmID == "" {
		return fmt.Errorf("%w: roadmap is required when milestone is specified", ErrInvalidInput)
	}
	if rmID == "" {
		return nil
	}
	rm, err := s.getRawRoadmapLocked(workspaceID, rmID)
	if err != nil {
		return fmt.Errorf("%w: roadmap %q not found in workspace %q", ErrInvalidInput, rmID, workspaceID)
	}
	if msID != "" {
		found := false
		for _, ms := range rm.Milestones {
			if ms.ID == msID {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: milestone %q not found in roadmap %q", ErrInvalidInput, msID, rmID)
		}
	}
	return nil
}

func (s *Store) hydrateSingleTaskCheckpointLocked(task *TaskNode) {
	if task == nil {
		return
	}
	policy := ""
	msCheckpoint := ""
	isBaseline := false
	if strings.TrimSpace(task.Roadmap) != "" {
		if rm, err := s.getRawRoadmapLocked(task.WorkspaceID, task.Roadmap); err == nil {
			policy = rm.CheckpointPolicy
			if strings.TrimSpace(task.Milestone) != "" {
				for _, ms := range rm.Milestones {
					if ms.ID == task.Milestone {
						msCheckpoint = ms.Checkpoint
						isBaseline = ms.IsBaseline
						break
					}
				}
			}
		}
	}
	task.EffectiveCheckpoint = ResolveTaskCheckpoint(policy, msCheckpoint, task.Checkpoint, isBaseline)
}

func (s *Store) listTaskDocsLocked(workspaceID, taskID string) ([]BuiltinTaskDoc, error) {
	rows, err := s.db.Query(`
		SELECT rel_path, title, content, size_bytes, updated_at
		FROM ws_docs
		WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?
		ORDER BY CASE WHEN rel_path = ? THEN 0 ELSE 1 END, rel_path ASC
	`, workspaceID, taskID, taskID+"/prd.md")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	prefix := taskID + "/"
	out := []BuiltinTaskDoc{}
	for rows.Next() {
		var d BuiltinTaskDoc
		if err := rows.Scan(&d.RelPath, &d.Title, &d.Content, &d.SizeBytes, &d.UpdatedAt); err != nil {
			return nil, err
		}
		d.WorkspaceID = workspaceID
		d.TaskID = taskID
		d.Path = strings.TrimPrefix(d.RelPath, prefix)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) syncTaskDocsColumnLocked(tx *sql.Tx, workspaceID, taskID string, ts string) ([]string, error) {
	docs, err := func() ([]string, error) {
		rows, qErr := tx.QueryContext(context.Background(), `
			SELECT rel_path
			FROM ws_docs
			WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?
			ORDER BY CASE WHEN rel_path = ? THEN 0 ELSE 1 END, rel_path ASC
		`, workspaceID, taskID, taskID+"/prd.md")
		if qErr != nil {
			return nil, qErr
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var p string
			if scanErr := rows.Scan(&p); scanErr == nil {
				out = append(out, p)
			}
		}
		return out, rows.Err()
	}()
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`
		UPDATE ws_tasks SET docs_json = ?, updated_at = ?
		WHERE workspace_id = ? AND rel_dir = ?
	`, marshalStringSliceJSON(docs), ts, workspaceID, taskID); err != nil {
		return nil, err
	}
	return docs, nil
}

func (s *Store) getTaskByIDLocked(taskID string) (*TaskNode, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	row := s.db.QueryRow(`
		SELECT `+taskSelectColumns+`
		FROM ws_tasks t
		LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
		WHERE t.id = ?
		ORDER BY CASE WHEN LOWER(COALESCE(w.kind, '')) = 'builtin' THEN 0 ELSE 1 END, t.updated_at DESC
		LIMIT 1
	`, id)
	node, err := scanTaskRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: task %q", ErrNotFound, id)
		}
		return nil, err
	}
	s.hydrateSingleTaskCheckpointLocked(node)
	return node, nil
}

// CreateBuiltinTask 在指定内置工作区下创建任务（分配全局唯一 tsk-YYYYMMDD-NNN）并写入多篇初始文档。
func (s *Store) CreateBuiltinTask(workspaceID string, req CreateBuiltinTaskRequest, now time.Time) (*BuiltinTaskDetail, error) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" {
		wsID = strings.TrimSpace(req.WorkspaceID)
	}
	wsID, err := validateBuiltinSlug(wsID, "workspace id")
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: task title is required", ErrInvalidInput)
	}
	status, err := normalizeBuiltinTaskStatus(req.Status, "planning")
	if err != nil {
		return nil, err
	}
	priority, err := normalizeBuiltinPriority(req.Priority, "P2")
	if err != nil {
		return nil, err
	}
	checkpoint, err := normalizeBuiltinCheckpointOverride(req.Checkpoint, "inherit")
	if err != nil {
		return nil, err
	}

	normDocs := make([]BuiltinTaskDocInput, 0, len(req.Docs))
	seenDoc := map[string]bool{}
	for _, d := range req.Docs {
		name, err := normalizeTaskDocName(d.Path)
		if err != nil {
			return nil, err
		}
		if seenDoc[name] {
			continue
		}
		seenDoc[name] = true
		normDocs = append(normDocs, BuiltinTaskDocInput{
			Path:    name,
			Title:   strings.TrimSpace(d.Title),
			Content: d.Content,
		})
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	ws, err := s.getWorkspaceLocked(wsID)
	if errors.Is(err, ErrWorkspaceNotFound) {
		if !req.AutoCreateWorkspace {
			return nil, fmt.Errorf("%w: workspace %q does not exist (create it first or pass auto_create_workspace)", ErrWorkspaceNotFound, wsID)
		}
		ts := now.UTC().Format(time.RFC3339)
		if _, insErr := s.db.Exec(`
			INSERT INTO ws_workspaces (id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at)
			VALUES (?, ?, '', '', '', ?, 'builtin', '', 'builtin', ?, ?, ?)
		`, wsID, wsID, string(FrameworkBuiltin), ts, ts, ts); insErr != nil {
			return nil, insErr
		}
		ws, err = s.getWorkspaceLocked(wsID)
	}
	if err != nil {
		return nil, err
	}
	if !isBuiltinWorkspaceSummary(ws) {
		return nil, fmt.Errorf("%w: workspace %q has kind=%s", ErrBuiltinReadOnly, ws.ID, ws.Kind)
	}

	roadmapID := strings.TrimSpace(req.Roadmap)
	milestoneID := strings.TrimSpace(req.Milestone)
	if err := s.validateTaskRoadmapMilestoneLocked(ws.ID, roadmapID, milestoneID); err != nil {
		return nil, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	datePrefix := "tsk-" + now.UTC().Format("20060102")
	seq, err := s.nextSequenceLocked(tx, datePrefix)
	if err != nil {
		return nil, err
	}
	taskID := fmt.Sprintf("%s-%03d", datePrefix, seq)
	ts := now.UTC().Format(time.RFC3339)
	completedAt := ""
	if status == "completed" {
		completedAt = ts
	}

	var extID, extURL, extRefJSON string
	if ref := sanitizeExternalRef(req.ExternalRef); ref != nil {
		extID = ref.Ref
		extURL = ref.URL
		if b, err := json.Marshal(ref); err == nil {
			extRefJSON = string(b)
		}
	}

	labels := normalizeStringList(req.Labels)
	dependsOn := normalizeStringList(req.DependsOn)
	repos := normalizeStringList(req.Repos)

	docPaths := make([]string, 0, len(normDocs))
	for _, d := range normDocs {
		relPath := taskID + "/" + d.Path
		docPaths = append(docPaths, relPath)
		docTitle := d.Title
		if docTitle == "" {
			docTitle = d.Path
		}
		if _, err := tx.Exec(`
			INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
			VALUES (?, 'task', ?, ?, ?, ?, ?, ?, ?, ?)
		`, ws.ID, relPath, taskID, docTitle, d.Content, int64(len(d.Content)), contentSHA256(d.Content), now.UnixNano(), ts); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(docPaths, func(i, j int) bool {
		if docPaths[i] == taskID+"/prd.md" {
			return true
		}
		if docPaths[j] == taskID+"/prd.md" {
			return false
		}
		return docPaths[i] < docPaths[j]
	})

	if _, err := tx.Exec(`
		INSERT INTO ws_tasks (
			workspace_id, rel_dir, dir_name, archived, archive_month,
			id, name, title, description, status, priority, scope,
			author, assignee, roadmap, milestone, checkpoint,
			labels_json, parent, depends_on_json, repos_json, branch,
			source_kind, external_id, external_url, external_ref_json,
			created_at, updated_at, completed_at, docs_json, source_host, content_hash, mtime_ns
		) VALUES (?, ?, ?, 0, '', ?, ?, ?, ?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?)
	`, ws.ID, taskID, taskID,
		taskID, taskID, title, strings.TrimSpace(req.Description), status, priority,
		strings.TrimSpace(req.Creator), strings.TrimSpace(req.Assignee), roadmapID, milestoneID, checkpoint,
		marshalStringSliceJSON(labels), strings.TrimSpace(req.Parent), marshalStringSliceJSON(dependsOn), marshalStringSliceJSON(repos), strings.TrimSpace(req.Branch),
		string(FrameworkBuiltin), extID, extURL, extRefJSON,
		ts, ts, completedAt, marshalStringSliceJSON(docPaths), contentSHA256(taskID+"|"+title), now.UnixNano()); err != nil {
		return nil, fmt.Errorf("insert builtin task: %w", err)
	}

	if _, err := tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, ws.ID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil

	node, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return nil, err
	}
	docs, err := s.listTaskDocsLocked(ws.ID, taskID)
	if err != nil {
		return nil, err
	}
	return &BuiltinTaskDetail{Task: node, Docs: docs}, nil
}

// GetTaskByID 按全局任务 ID 读取任务详情及其全部文档（支持内置与已同步任务）。
func (s *Store) GetTaskByID(taskID string) (*BuiltinTaskDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return nil, err
	}
	docs, err := s.listTaskDocsLocked(node.WorkspaceID, node.RelDir)
	if err != nil {
		return nil, err
	}
	return &BuiltinTaskDetail{Task: node, Docs: docs}, nil
}

// UpdateBuiltinTask 更新内置任务元信息、状态、检查点或归档状态。
func (s *Store) UpdateBuiltinTask(taskID string, req UpdateBuiltinTaskRequest, now time.Time) (*BuiltinTaskDetail, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireBuiltinWorkspaceLocked(cur.WorkspaceID); err != nil {
		return nil, err
	}

	title := cur.Title
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return nil, fmt.Errorf("%w: task title cannot be empty", ErrInvalidInput)
		}
		title = t
	}
	desc := cur.Description
	if req.Description != nil {
		desc = strings.TrimSpace(*req.Description)
	}
	status := cur.Status
	if req.Status != nil {
		st, err := normalizeBuiltinTaskStatus(*req.Status, cur.Status)
		if err != nil {
			return nil, err
		}
		status = st
	}
	priority := cur.Priority
	if req.Priority != nil {
		p, err := normalizeBuiltinPriority(*req.Priority, cur.Priority)
		if err != nil {
			return nil, err
		}
		priority = p
	}
	roadmapID := cur.Roadmap
	if req.Roadmap != nil {
		roadmapID = strings.TrimSpace(*req.Roadmap)
		if roadmapID == "" && req.Milestone == nil {
			// 清空 roadmap 时顺带清空 milestone，避免孤立引用
			cur.Milestone = ""
		}
	}
	milestoneID := cur.Milestone
	if req.Milestone != nil {
		milestoneID = strings.TrimSpace(*req.Milestone)
	}
	if err := s.validateTaskRoadmapMilestoneLocked(cur.WorkspaceID, roadmapID, milestoneID); err != nil {
		return nil, err
	}

	parent := cur.Parent
	if req.Parent != nil {
		p := strings.TrimSpace(*req.Parent)
		if p == cur.ID {
			return nil, fmt.Errorf("%w: task cannot be its own parent", ErrInvalidInput)
		}
		parent = p
	}
	dependsOn := cur.DependsOn
	if req.DependsOn != nil {
		dependsOn = normalizeStringList(*req.DependsOn)
	}
	checkpoint := cur.Checkpoint
	if req.Checkpoint != nil {
		cp, err := normalizeBuiltinCheckpointOverride(*req.Checkpoint, "inherit")
		if err != nil {
			return nil, err
		}
		checkpoint = cp
	}
	labels := cur.Labels
	if req.Labels != nil {
		labels = normalizeStringList(*req.Labels)
	}
	assignee := cur.Assignee
	if req.Assignee != nil {
		assignee = strings.TrimSpace(*req.Assignee)
	}
	repos := cur.Repos
	if req.Repos != nil {
		repos = normalizeStringList(*req.Repos)
	}
	branch := cur.Branch
	if req.Branch != nil {
		branch = strings.TrimSpace(*req.Branch)
	}

	extRef := cur.ExternalRef
	extID := cur.ExternalID
	extURL := cur.ExternalURL
	if req.ClearExternalRef {
		extRef = nil
		extID = ""
		extURL = ""
	} else if req.ExternalRef != nil {
		extRef = sanitizeExternalRef(req.ExternalRef)
		if extRef != nil {
			extID = extRef.Ref
			extURL = extRef.URL
		} else {
			extID = ""
			extURL = ""
		}
	}
	var extRefJSON string
	if extRef != nil {
		if b, err := json.Marshal(extRef); err == nil {
			extRefJSON = string(b)
		}
	}

	ts := now.UTC().Format(time.RFC3339)
	completedAt := cur.CompletedAt
	if status == "completed" && completedAt == "" {
		completedAt = ts
	} else if status != "completed" {
		completedAt = ""
	}

	archived := cur.Archived
	archiveMonth := cur.ArchiveMonth
	if req.Archived != nil {
		archived = *req.Archived
		if archived && archiveMonth == "" {
			archiveMonth = now.UTC().Format("2006-01")
		} else if !archived {
			archiveMonth = ""
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.Exec(`
		UPDATE ws_tasks SET
			title = ?, description = ?, status = ?, priority = ?,
			roadmap = ?, milestone = ?, checkpoint = ?,
			parent = ?, depends_on_json = ?, labels_json = ?,
			assignee = ?, repos_json = ?, branch = ?,
			external_id = ?, external_url = ?, external_ref_json = ?,
			archived = ?, archive_month = ?, completed_at = ?, updated_at = ?, mtime_ns = ?
		WHERE workspace_id = ? AND rel_dir = ?
	`, title, desc, status, priority,
		roadmapID, milestoneID, checkpoint,
		parent, marshalStringSliceJSON(dependsOn), marshalStringSliceJSON(labels),
		assignee, marshalStringSliceJSON(repos), branch,
		extID, extURL, extRefJSON,
		boolToInt(archived), archiveMonth, completedAt, ts, now.UnixNano(),
		cur.WorkspaceID, cur.RelDir); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, cur.WorkspaceID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil

	node, err := s.getTaskByIDLocked(cur.ID)
	if err != nil {
		return nil, err
	}
	docs, err := s.listTaskDocsLocked(cur.WorkspaceID, cur.RelDir)
	if err != nil {
		return nil, err
	}
	return &BuiltinTaskDetail{Task: node, Docs: docs}, nil
}

// DeleteBuiltinTask 物理删除内置任务及其全部文档。
func (s *Store) DeleteBuiltinTask(taskID string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return "", err
	}
	if _, err := s.requireBuiltinWorkspaceLocked(cur.WorkspaceID); err != nil {
		return "", err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND task_rel_dir = ?`, cur.WorkspaceID, cur.RelDir); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`DELETE FROM ws_tasks WHERE workspace_id = ? AND rel_dir = ?`, cur.WorkspaceID, cur.RelDir); err != nil {
		return "", err
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, cur.WorkspaceID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	tx = nil
	return cur.WorkspaceID, nil
}

// ListBuiltinTaskDocs 列出任务名下的全部文档。
func (s *Store) ListBuiltinTaskDocs(taskID string) ([]BuiltinTaskDoc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return nil, err
	}
	return s.listTaskDocsLocked(cur.WorkspaceID, cur.RelDir)
}

// GetBuiltinTaskDoc 读取任务的指定命名文档（如 prd.md）。
func (s *Store) GetBuiltinTaskDoc(taskID, docName string) (*BuiltinTaskDoc, error) {
	normName, err := normalizeTaskDocName(docName)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return nil, err
	}
	relPath := cur.RelDir + "/" + normName
	var doc BuiltinTaskDoc
	err = s.db.QueryRow(`
		SELECT rel_path, title, content, size_bytes, updated_at
		FROM ws_docs
		WHERE workspace_id = ? AND kind = 'task' AND rel_path = ?
	`, cur.WorkspaceID, relPath).Scan(&doc.RelPath, &doc.Title, &doc.Content, &doc.SizeBytes, &doc.UpdatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	doc.WorkspaceID = cur.WorkspaceID
	doc.TaskID = cur.ID
	doc.Path = normName
	return &doc, nil
}

// PutBuiltinTaskDoc 创建或覆写内置任务的一篇命名 Markdown 文档。
func (s *Store) PutBuiltinTaskDoc(taskID, docName, title, content string, now time.Time) (*BuiltinTaskDoc, error) {
	normName, err := normalizeTaskDocName(docName)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireBuiltinWorkspaceLocked(cur.WorkspaceID); err != nil {
		return nil, err
	}
	relPath := cur.RelDir + "/" + normName
	docTitle := strings.TrimSpace(title)
	if docTitle == "" {
		docTitle = normName
	}
	ts := now.UTC().Format(time.RFC3339)

	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.Exec(`
		INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
		VALUES (?, 'task', ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(workspace_id, kind, rel_path) DO UPDATE SET
			title = excluded.title,
			content = excluded.content,
			size_bytes = excluded.size_bytes,
			content_hash = excluded.content_hash,
			mtime_ns = excluded.mtime_ns,
			updated_at = excluded.updated_at
	`, cur.WorkspaceID, relPath, cur.RelDir, docTitle, content, int64(len(content)), contentSHA256(content), now.UnixNano(), ts); err != nil {
		return nil, err
	}
	if _, err := s.syncTaskDocsColumnLocked(tx, cur.WorkspaceID, cur.RelDir, ts); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, cur.WorkspaceID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return &BuiltinTaskDoc{
		WorkspaceID: cur.WorkspaceID,
		TaskID:      cur.ID,
		Path:        normName,
		RelPath:     relPath,
		Title:       docTitle,
		Content:     content,
		SizeBytes:   int64(len(content)),
		UpdatedAt:   ts,
	}, nil
}

// DeleteBuiltinTaskDoc 删除内置任务的一篇命名文档。
func (s *Store) DeleteBuiltinTaskDoc(taskID, docName string, now time.Time) (string, error) {
	normName, err := normalizeTaskDocName(docName)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.getTaskByIDLocked(taskID)
	if err != nil {
		return "", err
	}
	if _, err := s.requireBuiltinWorkspaceLocked(cur.WorkspaceID); err != nil {
		return "", err
	}
	relPath := cur.RelDir + "/" + normName
	ts := now.UTC().Format(time.RFC3339)

	tx, err := s.db.Begin()
	if err != nil {
		return "", err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	res, err := tx.Exec(`DELETE FROM ws_docs WHERE workspace_id = ? AND kind = 'task' AND rel_path = ?`, cur.WorkspaceID, relPath)
	if err != nil {
		return "", err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return "", os.ErrNotExist
	}
	if _, err := s.syncTaskDocsColumnLocked(tx, cur.WorkspaceID, cur.RelDir, ts); err != nil {
		return "", err
	}
	if _, err := tx.Exec(`UPDATE ws_workspaces SET updated_at = ?, last_synced_at = ? WHERE id = ?`, ts, ts, cur.WorkspaceID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	tx = nil
	return cur.WorkspaceID, nil
}

// ---------------------------------------------------------------------------
// Registry 包装方法：统一落盘并广播 workspace.updated SSE 刷新事件
// ---------------------------------------------------------------------------

func (r *Registry) notifyBuiltinChanged(wsID string, tasksUpserted, tasksDeleted, docsUpserted, docsDeleted int) {
	if r == nil {
		return
	}
	res := SyncResult{
		WorkspacesSynced:    1,
		TasksUpserted:       tasksUpserted,
		TasksDeleted:        tasksDeleted,
		DocsUpserted:        docsUpserted,
		DocsDeleted:         docsDeleted,
		ChangedWorkspaceIDs: []string{wsID},
	}
	// 即使仅改工作区/路线图元信息，也确保前端实时刷新
	if !res.HasChanges() {
		res.WorkspacesCreated = 1
	}
	r.notifyChanged(res, "builtin", "")
}

// ClaimLegacyBuiltinWorkspaces 将历史未归属的内置工作区归属到首个管理员。
func (r *Registry) ClaimLegacyBuiltinWorkspaces(adminUserID string) error {
	if r == nil || r.store == nil {
		return nil
	}
	return r.store.ClaimLegacyBuiltinWorkspaces(adminUserID)
}

func (r *Registry) CreateBuiltinWorkspace(req CreateBuiltinWorkspaceRequest) (*WorkspaceSummary, error) {
	ws, err := r.store.CreateBuiltinWorkspace(req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(ws.ID, 0, 0, 0, 0)
	return ws, nil
}

func (r *Registry) UpdateBuiltinWorkspace(workspaceID string, req UpdateBuiltinWorkspaceRequest) (*WorkspaceSummary, error) {
	ws, err := r.store.UpdateBuiltinWorkspace(workspaceID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(ws.ID, 0, 0, 0, 0)
	return ws, nil
}

func (r *Registry) DeleteBuiltinWorkspace(workspaceID string) error {
	if err := r.store.DeleteBuiltinWorkspace(workspaceID); err != nil {
		return err
	}
	r.notifyBuiltinChanged(workspaceID, 0, 1, 0, 0)
	return nil
}

func (r *Registry) CreateBuiltinRoadmap(workspaceID string, req CreateBuiltinRoadmapRequest) (*Roadmap, error) {
	rm, err := r.store.CreateBuiltinRoadmap(workspaceID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(rm.WorkspaceID, 0, 0, 0, 0)
	return rm, nil
}

func (r *Registry) GetBuiltinRoadmap(workspaceID, roadmapID string) (*Roadmap, error) {
	return r.store.GetBuiltinRoadmap(workspaceID, roadmapID)
}

func (r *Registry) UpdateBuiltinRoadmap(workspaceID, roadmapID string, req UpdateBuiltinRoadmapRequest) (*Roadmap, error) {
	rm, err := r.store.UpdateBuiltinRoadmap(workspaceID, roadmapID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(rm.WorkspaceID, 0, 0, 0, 0)
	return rm, nil
}

func (r *Registry) DeleteBuiltinRoadmap(workspaceID, roadmapID string) error {
	if err := r.store.DeleteBuiltinRoadmap(workspaceID, roadmapID, r.now()); err != nil {
		return err
	}
	r.notifyBuiltinChanged(workspaceID, 0, 0, 0, 0)
	return nil
}

func (r *Registry) CreateBuiltinMilestone(workspaceID, roadmapID string, req CreateBuiltinMilestoneRequest) (*Roadmap, error) {
	rm, err := r.store.CreateBuiltinMilestone(workspaceID, roadmapID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(rm.WorkspaceID, 0, 0, 0, 0)
	return rm, nil
}

func (r *Registry) UpdateBuiltinMilestone(workspaceID, roadmapID, milestoneID string, req UpdateBuiltinMilestoneRequest) (*Roadmap, error) {
	rm, err := r.store.UpdateBuiltinMilestone(workspaceID, roadmapID, milestoneID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(rm.WorkspaceID, 0, 0, 0, 0)
	return rm, nil
}

func (r *Registry) DeleteBuiltinMilestone(workspaceID, roadmapID, milestoneID string) (*Roadmap, error) {
	rm, err := r.store.DeleteBuiltinMilestone(workspaceID, roadmapID, milestoneID, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(rm.WorkspaceID, 0, 0, 0, 0)
	return rm, nil
}

func (r *Registry) CreateBuiltinTask(workspaceID string, req CreateBuiltinTaskRequest) (*BuiltinTaskDetail, error) {
	detail, err := r.store.CreateBuiltinTask(workspaceID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(detail.Task.WorkspaceID, 1, 0, len(detail.Docs), 0)
	return detail, nil
}

func (r *Registry) GetTaskByID(taskID string) (*BuiltinTaskDetail, error) {
	return r.store.GetTaskByID(taskID)
}

func (r *Registry) UpdateBuiltinTask(taskID string, req UpdateBuiltinTaskRequest) (*BuiltinTaskDetail, error) {
	detail, err := r.store.UpdateBuiltinTask(taskID, req, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(detail.Task.WorkspaceID, 1, 0, 0, 0)
	return detail, nil
}

func (r *Registry) DeleteBuiltinTask(taskID string) error {
	wsID, err := r.store.DeleteBuiltinTask(taskID, r.now())
	if err != nil {
		return err
	}
	r.notifyBuiltinChanged(wsID, 0, 1, 0, 0)
	return nil
}

func (r *Registry) ListBuiltinTaskDocs(taskID string) ([]BuiltinTaskDoc, error) {
	return r.store.ListBuiltinTaskDocs(taskID)
}

func (r *Registry) GetBuiltinTaskDoc(taskID, docName string) (*BuiltinTaskDoc, error) {
	return r.store.GetBuiltinTaskDoc(taskID, docName)
}

func (r *Registry) PutBuiltinTaskDoc(taskID, docName, title, content string) (*BuiltinTaskDoc, error) {
	doc, err := r.store.PutBuiltinTaskDoc(taskID, docName, title, content, r.now())
	if err != nil {
		return nil, err
	}
	r.notifyBuiltinChanged(doc.WorkspaceID, 0, 0, 1, 0)
	return doc, nil
}

func (r *Registry) DeleteBuiltinTaskDoc(taskID, docName string) error {
	wsID, err := r.store.DeleteBuiltinTaskDoc(taskID, docName, r.now())
	if err != nil {
		return err
	}
	r.notifyBuiltinChanged(wsID, 0, 0, 0, 1)
	return nil
}
