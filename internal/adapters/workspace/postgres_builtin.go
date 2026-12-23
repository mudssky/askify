//go:build !nopostgres

package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	pggen "github.com/mudssky/askify/internal/storage/postgres/generated"
)

func (s *PostgresStore) requireBuiltinWorkspace(ctx context.Context, workspaceID string) (*WorkspaceSummary, error) {
	ws, err := s.getWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if !isBuiltinWorkspaceSummary(ws) {
		return nil, fmt.Errorf("%w: workspace %q has kind=%s", ErrBuiltinReadOnly, ws.ID, ws.Kind)
	}
	return ws, nil
}

// CreateBuiltinWorkspace 在 PostgreSQL 中创建内置原生可写工作区（kind=builtin）。
func (s *PostgresStore) CreateBuiltinWorkspace(req CreateBuiltinWorkspaceRequest, now time.Time) (*WorkspaceSummary, error) {
	id, err := validateBuiltinSlug(req.ID, "workspace id")
	if err != nil {
		return nil, err
	}
	name := firstNonEmpty(strings.TrimSpace(req.Name), id)
	desc := strings.TrimSpace(req.Description)
	ts := now.UTC().Format(time.RFC3339)
	ctx := context.Background()

	if _, err := s.getWorkspace(ctx, id); err == nil {
		return nil, fmt.Errorf("%w: workspace %q already exists", ErrAlreadyExists, id)
	} else if !errors.Is(err, ErrWorkspaceNotFound) {
		return nil, err
	}

	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO ws_workspaces (id, owner_user_id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, '', '', $5, 'builtin', '', 'builtin', $6, $7, $8)
	`, id, strings.TrimSpace(req.OwnerUserID), name, desc, string(FrameworkBuiltin), ts, ts, ts); err != nil {
		return nil, fmt.Errorf("insert builtin workspace: %w", err)
	}
	return s.getWorkspace(ctx, id)
}

// UpdateBuiltinWorkspace 更新内置工作区名称或简介。
func (s *PostgresStore) UpdateBuiltinWorkspace(workspaceID string, req UpdateBuiltinWorkspaceRequest, now time.Time) (*WorkspaceSummary, error) {
	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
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
	if _, err := s.db.ExecContext(ctx, `
		UPDATE ws_workspaces
		SET name = $1, description = $2, updated_at = $3, last_synced_at = $4
		WHERE id = $5
	`, name, desc, ts, ts, ws.ID); err != nil {
		return nil, err
	}
	return s.getWorkspace(ctx, ws.ID)
}

// DeleteBuiltinWorkspace 删除内置工作区及其名下全部路线图、任务与文档。
func (s *PostgresStore) DeleteBuiltinWorkspace(workspaceID string) error {
	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := deleteWorkspaceTablesPG(ctx, tx, ws.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) getRawRoadmap(ctx context.Context, workspaceID, roadmapID string) (*Roadmap, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT r.workspace_id, COALESCE(w.name, r.workspace_id), COALESCE(w.kind, ''),
		       r.id, r.slug, r.title, r.description, r.status, r.scope,
		       r.naming, r.checkpoint_policy, r.created_at, r.updated_at, r.external_ref_json,
		       r.doc_path, r.doc_summary, r.milestones_json::text
		FROM ws_roadmaps r
		LEFT JOIN ws_workspaces w ON w.id = r.workspace_id
		WHERE r.workspace_id = $1 AND r.id = $2
	`, workspaceID, roadmapID)
	rm, err := scanRoadmapRowPG(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: roadmap %q", ErrNotFound, roadmapID)
		}
		return nil, err
	}
	return rm, nil
}

func (s *PostgresStore) getHydratedRoadmap(ctx context.Context, workspaceID, roadmapID string) (*Roadmap, error) {
	raw, err := s.getRawRoadmap(ctx, workspaceID, roadmapID)
	if err != nil {
		return nil, err
	}
	tasks, err := s.queryAllTasksForRoadmaps(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	hydrated := hydrateLocalRoadmaps([]Roadmap{*raw}, tasks)
	if len(hydrated) == 0 {
		return raw, nil
	}
	return &hydrated[0], nil
}

func saveRoadmapDocPG(ctx context.Context, tx *sql.Tx, rm *Roadmap, docMarkdown string, ts string, now time.Time) error {
	docRelPath := fmt.Sprintf("roadmaps/%s.md", rm.ID)
	if strings.TrimSpace(docMarkdown) == "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'roadmap' AND rel_path = $2`, rm.WorkspaceID, docRelPath); err != nil {
			return err
		}
		rm.DocPath = ""
		rm.DocSummary = ""
		return nil
	}
	hash := contentSHA256(docMarkdown)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
		VALUES ($1, 'roadmap', $2, '', $3, $4, $5, $6, $7, $8)
		ON CONFLICT(workspace_id, kind, rel_path) DO UPDATE SET
			title = EXCLUDED.title,
			content = EXCLUDED.content,
			size_bytes = EXCLUDED.size_bytes,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns,
			updated_at = EXCLUDED.updated_at
	`, rm.WorkspaceID, docRelPath, rm.Title, docMarkdown, int64(len(docMarkdown)), hash, now.UnixNano(), ts); err != nil {
		return err
	}
	rm.DocPath = docRelPath
	rm.DocSummary = extractMarkdownSummary(docMarkdown)
	return nil
}

func (s *PostgresStore) saveRoadmapPG(ctx context.Context, tx *sql.Tx, rm *Roadmap, docMarkdown *string, now time.Time) error {
	ts := now.UTC().Format(time.RFC3339)
	rm.UpdatedAt = ts
	if rm.CreatedAt == "" {
		rm.CreatedAt = ts
	}
	if rm.Slug == "" {
		rm.Slug = rm.ID
	}

	if docMarkdown != nil {
		if err := saveRoadmapDocPG(ctx, tx, rm, *docMarkdown, ts, now); err != nil {
			return err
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

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ws_roadmaps (
			workspace_id, id, slug, title, description, status, scope,
			naming, checkpoint_policy, created_at, updated_at, external_ref_json,
			doc_path, doc_summary, milestones_json, content_hash, mtime_ns
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::jsonb, $16, $17)
		ON CONFLICT(workspace_id, id) DO UPDATE SET
			slug = EXCLUDED.slug,
			title = EXCLUDED.title,
			description = EXCLUDED.description,
			status = EXCLUDED.status,
			scope = EXCLUDED.scope,
			naming = EXCLUDED.naming,
			checkpoint_policy = EXCLUDED.checkpoint_policy,
			updated_at = EXCLUDED.updated_at,
			external_ref_json = EXCLUDED.external_ref_json,
			doc_path = EXCLUDED.doc_path,
			doc_summary = EXCLUDED.doc_summary,
			milestones_json = EXCLUDED.milestones_json,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns
	`, rm.WorkspaceID, rm.ID, rm.Slug, rm.Title, rm.Description, rm.Status, rm.Scope,
		rm.Naming, rm.CheckpointPolicy, rm.CreatedAt, rm.UpdatedAt, extRefJSON,
		rm.DocPath, rm.DocSummary, string(msBytes), hash, now.UnixNano()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, ts, ts, rm.WorkspaceID)
	return err
}

// CreateBuiltinRoadmap 在指定内置工作区下创建路线图。
func (s *PostgresStore) CreateBuiltinRoadmap(workspaceID string, req CreateBuiltinRoadmapRequest, now time.Time) (*Roadmap, error) {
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

	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if _, err := s.getRawRoadmap(ctx, ws.ID, rmID); err == nil {
		return nil, fmt.Errorf("%w: roadmap %q already exists in workspace %q", ErrAlreadyExists, rmID, ws.ID)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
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
	if err := s.saveRoadmapPG(ctx, tx, rm, docPtr, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmap(ctx, ws.ID, rmID)
}

// GetBuiltinRoadmap 获取单条路线图（含水合里程碑与任务）。
func (s *PostgresStore) GetBuiltinRoadmap(workspaceID, roadmapID string) (*Roadmap, error) {
	ctx := context.Background()
	if _, err := s.getWorkspace(ctx, workspaceID); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmap(ctx, workspaceID, strings.TrimSpace(roadmapID))
}

// UpdateBuiltinRoadmap 更新内置路线图元信息与文档。
func (s *PostgresStore) UpdateBuiltinRoadmap(workspaceID, roadmapID string, req UpdateBuiltinRoadmapRequest, now time.Time) (*Roadmap, error) {
	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmap(ctx, ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return nil, err
	}
	if err := applyRoadmapUpdateFields(rm, req); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := s.saveRoadmapPG(ctx, tx, rm, req.DocMarkdown, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmap(ctx, ws.ID, rm.ID)
}

func applyRoadmapUpdateFields(rm *Roadmap, req UpdateBuiltinRoadmapRequest) error {
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return fmt.Errorf("%w: roadmap title cannot be empty", ErrInvalidInput)
		}
		rm.Title = t
	}
	if req.Description != nil {
		rm.Description = strings.TrimSpace(*req.Description)
	}
	if req.Status != nil {
		st, err := normalizeBuiltinRoadmapStatus(*req.Status, rm.Status)
		if err != nil {
			return err
		}
		rm.Status = st
	}
	if req.Naming != nil {
		n, err := normalizeBuiltinRoadmapNaming(*req.Naming, rm.Naming)
		if err != nil {
			return err
		}
		rm.Naming = n
	}
	if req.CheckpointPolicy != nil {
		p, err := normalizeBuiltinCheckpointPolicy(*req.CheckpointPolicy, rm.CheckpointPolicy)
		if err != nil {
			return err
		}
		rm.CheckpointPolicy = p
	}
	if req.ClearExternalRef {
		rm.ExternalRef = nil
	} else if req.ExternalRef != nil {
		rm.ExternalRef = sanitizeExternalRef(req.ExternalRef)
	}
	return nil
}

// DeleteBuiltinRoadmap 删除内置路线图并解绑归属该路线图的任务。
func (s *PostgresStore) DeleteBuiltinRoadmap(workspaceID, roadmapID string, now time.Time) error {
	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	rm, err := s.getRawRoadmap(ctx, ws.ID, strings.TrimSpace(roadmapID))
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if _, err := tx.ExecContext(ctx, `DELETE FROM ws_roadmaps WHERE workspace_id = $1 AND id = $2`, ws.ID, rm.ID); err != nil {
		return err
	}
	if rm.DocPath != "" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'roadmap' AND rel_path = $2`, ws.ID, rm.DocPath); err != nil {
			return err
		}
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `UPDATE ws_tasks SET roadmap = '', milestone = '', updated_at = $1 WHERE workspace_id = $2 AND roadmap = $3`, ts, ws.ID, rm.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, ts, ts, ws.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateBuiltinMilestone 在内置路线图下新建里程碑。
func (s *PostgresStore) CreateBuiltinMilestone(workspaceID, roadmapID string, req CreateBuiltinMilestoneRequest, now time.Time) (*Roadmap, error) {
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

	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmap(ctx, ws.ID, strings.TrimSpace(roadmapID))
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := s.saveRoadmapPG(ctx, tx, rm, nil, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmap(ctx, ws.ID, rm.ID)
}

// UpdateBuiltinMilestone 更新内置里程碑字段。
func (s *PostgresStore) UpdateBuiltinMilestone(workspaceID, roadmapID, milestoneID string, req UpdateBuiltinMilestoneRequest, now time.Time) (*Roadmap, error) {
	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmap(ctx, ws.ID, strings.TrimSpace(roadmapID))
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
	if err := applyMilestoneUpdateFields(&ms, req, now); err != nil {
		return nil, err
	}
	rm.Milestones[targetIdx] = ms

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := s.saveRoadmapPG(ctx, tx, rm, nil, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmap(ctx, ws.ID, rm.ID)
}

func applyMilestoneUpdateFields(ms *RoadmapMilestone, req UpdateBuiltinMilestoneRequest, now time.Time) error {
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return fmt.Errorf("%w: milestone title cannot be empty", ErrInvalidInput)
		}
		ms.Title = t
	}
	if req.TargetVersion != nil {
		ms.TargetVersion = strings.TrimSpace(*req.TargetVersion)
	}
	if req.DueDate != nil {
		d, err := normalizeDueDate(*req.DueDate)
		if err != nil {
			return err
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
			return err
		}
		ms.Status = st
	}
	if req.Checkpoint != nil {
		cp, err := normalizeBuiltinCheckpointOverride(*req.Checkpoint, ms.Checkpoint)
		if err != nil {
			return err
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
	return nil
}

// DeleteBuiltinMilestone 删除里程碑并解绑归属该里程碑的任务。
func (s *PostgresStore) DeleteBuiltinMilestone(workspaceID, roadmapID, milestoneID string, now time.Time) (*Roadmap, error) {
	ctx := context.Background()
	ws, err := s.requireBuiltinWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	rm, err := s.getRawRoadmap(ctx, ws.ID, strings.TrimSpace(roadmapID))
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if err := s.saveRoadmapPG(ctx, tx, rm, nil, now); err != nil {
		return nil, err
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `UPDATE ws_tasks SET milestone = '', updated_at = $1 WHERE workspace_id = $2 AND roadmap = $3 AND milestone = $4`, ts, ws.ID, rm.ID, targetID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.getHydratedRoadmap(ctx, ws.ID, rm.ID)
}

func (s *PostgresStore) validateTaskRoadmapMilestone(ctx context.Context, workspaceID, roadmapID, milestoneID string) error {
	rmID := strings.TrimSpace(roadmapID)
	msID := strings.TrimSpace(milestoneID)
	if msID != "" && rmID == "" {
		return fmt.Errorf("%w: roadmap is required when milestone is specified", ErrInvalidInput)
	}
	if rmID == "" {
		return nil
	}
	rm, err := s.getRawRoadmap(ctx, workspaceID, rmID)
	if err != nil {
		return fmt.Errorf("%w: roadmap %q not found in workspace %q", ErrInvalidInput, rmID, workspaceID)
	}
	if msID != "" {
		for _, ms := range rm.Milestones {
			if ms.ID == msID {
				return nil
			}
		}
		return fmt.Errorf("%w: milestone %q not found in roadmap %q", ErrInvalidInput, msID, rmID)
	}
	return nil
}

func (s *PostgresStore) hydrateSingleTaskCheckpoint(ctx context.Context, task *TaskNode) {
	if task == nil {
		return
	}
	if strings.TrimSpace(task.Roadmap) == "" {
		task.EffectiveCheckpoint = ResolveTaskCheckpoint("", "", task.Checkpoint, false)
		return
	}
	rm, err := s.getRawRoadmap(ctx, task.WorkspaceID, task.Roadmap)
	if err != nil {
		task.EffectiveCheckpoint = ResolveTaskCheckpoint("", "", task.Checkpoint, false)
		return
	}
	msCheckpoint := ""
	isBaseline := false
	if strings.TrimSpace(task.Milestone) != "" {
		for _, ms := range rm.Milestones {
			if ms.ID == task.Milestone {
				msCheckpoint = ms.Checkpoint
				isBaseline = ms.IsBaseline
				break
			}
		}
	}
	task.EffectiveCheckpoint = ResolveTaskCheckpoint(rm.CheckpointPolicy, msCheckpoint, task.Checkpoint, isBaseline)
}

func (s *PostgresStore) listTaskDocs(ctx context.Context, workspaceID, taskID string) ([]BuiltinTaskDoc, error) {
	rows, err := s.q.ListTaskDocs(ctx, pggen.ListTaskDocsParams{
		WorkspaceID: workspaceID,
		TaskRelDir:  taskID,
	})
	if err != nil {
		return nil, err
	}
	prefix := taskID + "/"
	out := make([]BuiltinTaskDoc, 0, len(rows))
	for _, r := range rows {
		out = append(out, BuiltinTaskDoc{
			WorkspaceID: workspaceID,
			TaskID:      taskID,
			Path:        strings.TrimPrefix(r.RelPath, prefix),
			RelPath:     r.RelPath,
			Title:       r.Title,
			Content:     r.Content,
			SizeBytes:   r.SizeBytes,
			UpdatedAt:   r.UpdatedAt,
		})
	}
	return out, nil
}

func (s *PostgresStore) syncTaskDocsColumnPG(ctx context.Context, tx *sql.Tx, workspaceID, taskID, ts string) error {
	rows, err := s.q.WithTx(tx).ListTaskDocs(ctx, pggen.ListTaskDocsParams{
		WorkspaceID: workspaceID,
		TaskRelDir:  taskID,
	})
	if err != nil {
		return err
	}
	docs := make([]string, 0, len(rows))
	for _, r := range rows {
		docs = append(docs, r.RelPath)
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE ws_tasks SET docs_json = $1::jsonb, updated_at = $2
		WHERE workspace_id = $3 AND rel_dir = $4
	`, marshalStringSliceJSON(docs), ts, workspaceID, taskID)
	return err
}

func (s *PostgresStore) getTaskByID(ctx context.Context, taskID string) (*TaskNode, error) {
	id := strings.TrimSpace(taskID)
	if id == "" {
		return nil, fmt.Errorf("%w: task id is required", ErrInvalidInput)
	}
	row := s.db.QueryRowContext(ctx, `
		SELECT `+taskSelectColumns+`
		FROM ws_tasks t
		LEFT JOIN ws_workspaces w ON w.id = t.workspace_id
		WHERE t.id = $1
		ORDER BY CASE WHEN LOWER(COALESCE(w.kind, '')) = 'builtin' THEN 0 ELSE 1 END, t.updated_at DESC
		LIMIT 1
	`, id)
	node, err := scanTaskRowPG(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: task %q", ErrNotFound, id)
		}
		return nil, err
	}
	s.hydrateSingleTaskCheckpoint(ctx, node)
	return node, nil
}

type validatedBuiltinTaskInput struct {
	wsID       string
	title      string
	status     string
	priority   string
	checkpoint string
	docs       []BuiltinTaskDocInput
}

// CreateBuiltinTask 在指定内置工作区下创建任务并写入多篇初始文档。
func (s *PostgresStore) CreateBuiltinTask(workspaceID string, req CreateBuiltinTaskRequest, now time.Time) (*BuiltinTaskDetail, error) {
	in, err := validateCreateBuiltinTaskInput(workspaceID, req)
	if err != nil {
		return nil, err
	}

	ctx := context.Background()
	ws, err := s.ensureOrGetBuiltinWorkspacePG(ctx, in.wsID, req.AutoCreateWorkspace, now)
	if err != nil {
		return nil, err
	}
	roadmapID := strings.TrimSpace(req.Roadmap)
	milestoneID := strings.TrimSpace(req.Milestone)
	if err := s.validateTaskRoadmapMilestone(ctx, ws.ID, roadmapID, milestoneID); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	datePrefix := "tsk-" + now.UTC().Format("20060102")
	seq, err := s.q.WithTx(tx).NextSequence(ctx, datePrefix)
	if err != nil {
		return nil, err
	}
	taskID := fmt.Sprintf("%s-%03d", datePrefix, seq)
	ts := now.UTC().Format(time.RFC3339)
	completedAt := ""
	if in.status == pgStatusCompleted {
		completedAt = ts
	}
	extID, extURL, extRefJSON := encodeTaskExternalRef(req.ExternalRef)

	docPaths := make([]string, 0, len(in.docs))
	for _, d := range in.docs {
		relPath := taskID + "/" + d.Path
		docPaths = append(docPaths, relPath)
		docTitle := firstNonEmpty(d.Title, d.Path)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
			VALUES ($1, 'task', $2, $3, $4, $5, $6, $7, $8, $9)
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

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ws_tasks (
			workspace_id, rel_dir, dir_name, archived, archive_month,
			id, name, title, description, status, priority, scope,
			author, assignee, roadmap, milestone, checkpoint,
			labels_json, parent, depends_on_json, repos_json, branch,
			source_kind, external_id, external_url, external_ref_json,
			created_at, updated_at, completed_at, docs_json, source_host, content_hash, mtime_ns
		) VALUES ($1, $2, $3, FALSE, '', $4, $5, $6, $7, $8, $9, '', $10, $11, $12, $13, $14, $15::jsonb, $16, $17::jsonb, $18::jsonb, $19, $20, $21, $22, $23, $24, $25, $26, $27::jsonb, '', $28, $29)
	`, ws.ID, taskID, taskID,
		taskID, taskID, in.title, strings.TrimSpace(req.Description), in.status, in.priority,
		strings.TrimSpace(req.Creator), strings.TrimSpace(req.Assignee), roadmapID, milestoneID, in.checkpoint,
		marshalStringSliceJSON(normalizeStringList(req.Labels)), strings.TrimSpace(req.Parent),
		marshalStringSliceJSON(normalizeStringList(req.DependsOn)), marshalStringSliceJSON(normalizeStringList(req.Repos)), strings.TrimSpace(req.Branch),
		string(FrameworkBuiltin), extID, extURL, extRefJSON,
		ts, ts, completedAt, marshalStringSliceJSON(docPaths), contentSHA256(taskID+"|"+in.title), now.UnixNano()); err != nil {
		return nil, fmt.Errorf("insert builtin task: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, ts, ts, ws.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	node, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	docs, err := s.listTaskDocs(ctx, ws.ID, taskID)
	if err != nil {
		return nil, err
	}
	return &BuiltinTaskDetail{Task: node, Docs: docs}, nil
}

func validateCreateBuiltinTaskInput(workspaceID string, req CreateBuiltinTaskRequest) (validatedBuiltinTaskInput, error) {
	var out validatedBuiltinTaskInput
	wsID, err := validateBuiltinSlug(firstNonEmpty(strings.TrimSpace(workspaceID), strings.TrimSpace(req.WorkspaceID)), "workspace id")
	if err != nil {
		return out, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return out, fmt.Errorf("%w: task title is required", ErrInvalidInput)
	}
	status, err := normalizeBuiltinTaskStatus(req.Status, "planning")
	if err != nil {
		return out, err
	}
	priority, err := normalizeBuiltinPriority(req.Priority, "P2")
	if err != nil {
		return out, err
	}
	checkpoint, err := normalizeBuiltinCheckpointOverride(req.Checkpoint, "inherit")
	if err != nil {
		return out, err
	}
	normDocs := make([]BuiltinTaskDocInput, 0, len(req.Docs))
	seenDoc := map[string]bool{}
	for _, d := range req.Docs {
		name, err := normalizeTaskDocName(d.Path)
		if err != nil {
			return out, err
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
	return validatedBuiltinTaskInput{
		wsID:       wsID,
		title:      title,
		status:     status,
		priority:   priority,
		checkpoint: checkpoint,
		docs:       normDocs,
	}, nil
}

func (s *PostgresStore) ensureOrGetBuiltinWorkspacePG(ctx context.Context, wsID string, autoCreate bool, now time.Time) (*WorkspaceSummary, error) {
	ws, err := s.getWorkspace(ctx, wsID)
	if errors.Is(err, ErrWorkspaceNotFound) {
		if !autoCreate {
			return nil, fmt.Errorf("%w: workspace %q does not exist (create it first or pass auto_create_workspace)", ErrWorkspaceNotFound, wsID)
		}
		ts := now.UTC().Format(time.RFC3339)
		if _, insErr := s.db.ExecContext(ctx, `
			INSERT INTO ws_workspaces (id, name, description, rel_path, repo_key, kind, data_dir_name, source_host, source_mode, last_synced_at, created_at, updated_at)
			VALUES ($1, $2, '', '', '', $3, 'builtin', '', 'builtin', $4, $5, $6)
		`, wsID, wsID, string(FrameworkBuiltin), ts, ts, ts); insErr != nil {
			return nil, insErr
		}
		ws, err = s.getWorkspace(ctx, wsID)
	}
	if err != nil {
		return nil, err
	}
	if !isBuiltinWorkspaceSummary(ws) {
		return nil, fmt.Errorf("%w: workspace %q has kind=%s", ErrBuiltinReadOnly, ws.ID, ws.Kind)
	}
	return ws, nil
}

func encodeTaskExternalRef(ref *RoadmapExternalRef) (string, string, string) {
	clean := sanitizeExternalRef(ref)
	if clean == nil {
		return "", "", ""
	}
	var extRefJSON string
	if b, err := json.Marshal(clean); err == nil {
		extRefJSON = string(b)
	}
	return clean.Ref, clean.URL, extRefJSON
}

// GetTaskByID 按全局任务 ID 读取任务详情及其全部文档。
func (s *PostgresStore) GetTaskByID(taskID string) (*BuiltinTaskDetail, error) {
	ctx := context.Background()
	node, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	docs, err := s.listTaskDocs(ctx, node.WorkspaceID, node.RelDir)
	if err != nil {
		return nil, err
	}
	return &BuiltinTaskDetail{Task: node, Docs: docs}, nil
}

// UpdateBuiltinTask 更新内置任务元信息、状态、检查点或归档状态。
func (s *PostgresStore) UpdateBuiltinTask(taskID string, req UpdateBuiltinTaskRequest, now time.Time) (*BuiltinTaskDetail, error) {
	ctx := context.Background()
	cur, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireBuiltinWorkspace(ctx, cur.WorkspaceID); err != nil {
		return nil, err
	}
	next, err := resolveTaskUpdateState(cur, req, now)
	if err != nil {
		return nil, err
	}
	if err := s.validateTaskRoadmapMilestone(ctx, cur.WorkspaceID, next.roadmapID, next.milestoneID); err != nil {
		return nil, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if _, err := tx.ExecContext(ctx, `
		UPDATE ws_tasks SET
			title = $1, description = $2, status = $3, priority = $4,
			roadmap = $5, milestone = $6, checkpoint = $7,
			parent = $8, depends_on_json = $9::jsonb, labels_json = $10::jsonb,
			assignee = $11, repos_json = $12::jsonb, branch = $13,
			external_id = $14, external_url = $15, external_ref_json = $16,
			archived = $17, archive_month = $18, completed_at = $19, updated_at = $20, mtime_ns = $21
		WHERE workspace_id = $22 AND rel_dir = $23
	`, next.title, next.desc, next.status, next.priority,
		next.roadmapID, next.milestoneID, next.checkpoint,
		next.parent, marshalStringSliceJSON(next.dependsOn), marshalStringSliceJSON(next.labels),
		next.assignee, marshalStringSliceJSON(next.repos), next.branch,
		next.extID, next.extURL, next.extRefJSON,
		next.archived, next.archiveMonth, next.completedAt, next.ts, now.UnixNano(),
		cur.WorkspaceID, cur.RelDir); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, next.ts, next.ts, cur.WorkspaceID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	node, err := s.getTaskByID(ctx, cur.ID)
	if err != nil {
		return nil, err
	}
	docs, err := s.listTaskDocs(ctx, cur.WorkspaceID, cur.RelDir)
	if err != nil {
		return nil, err
	}
	return &BuiltinTaskDetail{Task: node, Docs: docs}, nil
}

type resolvedTaskUpdate struct {
	title        string
	desc         string
	status       string
	priority     string
	roadmapID    string
	milestoneID  string
	parent       string
	dependsOn    []string
	checkpoint   string
	labels       []string
	assignee     string
	repos        []string
	branch       string
	extID        string
	extURL       string
	extRefJSON   string
	archived     bool
	archiveMonth string
	completedAt  string
	ts           string
}

func resolveTaskUpdateState(cur *TaskNode, req UpdateBuiltinTaskRequest, now time.Time) (resolvedTaskUpdate, error) {
	st := resolvedTaskUpdate{
		title:        cur.Title,
		desc:         cur.Description,
		status:       cur.Status,
		priority:     cur.Priority,
		roadmapID:    cur.Roadmap,
		milestoneID:  cur.Milestone,
		parent:       cur.Parent,
		dependsOn:    cur.DependsOn,
		checkpoint:   cur.Checkpoint,
		labels:       cur.Labels,
		assignee:     cur.Assignee,
		repos:        cur.Repos,
		branch:       cur.Branch,
		extID:        cur.ExternalID,
		extURL:       cur.ExternalURL,
		archived:     cur.Archived,
		archiveMonth: cur.ArchiveMonth,
		completedAt:  cur.CompletedAt,
		ts:           now.UTC().Format(time.RFC3339),
	}
	if cur.ExternalRef != nil {
		if b, err := json.Marshal(cur.ExternalRef); err == nil {
			st.extRefJSON = string(b)
		}
	}
	if err := applyTaskCoreUpdates(&st, cur, req); err != nil {
		return st, err
	}
	applyTaskMetaUpdates(&st, req, now)
	return st, nil
}

func applyTaskCoreUpdates(st *resolvedTaskUpdate, cur *TaskNode, req UpdateBuiltinTaskRequest) error {
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			return fmt.Errorf("%w: task title cannot be empty", ErrInvalidInput)
		}
		st.title = t
	}
	if req.Description != nil {
		st.desc = strings.TrimSpace(*req.Description)
	}
	if req.Status != nil {
		v, err := normalizeBuiltinTaskStatus(*req.Status, cur.Status)
		if err != nil {
			return err
		}
		st.status = v
	}
	if req.Priority != nil {
		v, err := normalizeBuiltinPriority(*req.Priority, cur.Priority)
		if err != nil {
			return err
		}
		st.priority = v
	}
	if req.Parent != nil {
		p := strings.TrimSpace(*req.Parent)
		if p == cur.ID {
			return fmt.Errorf("%w: task cannot be its own parent", ErrInvalidInput)
		}
		st.parent = p
	}
	if req.Checkpoint != nil {
		cp, err := normalizeBuiltinCheckpointOverride(*req.Checkpoint, "inherit")
		if err != nil {
			return err
		}
		st.checkpoint = cp
	}
	return nil
}

func applyTaskMetaUpdates(st *resolvedTaskUpdate, req UpdateBuiltinTaskRequest, now time.Time) {
	if req.Roadmap != nil {
		st.roadmapID = strings.TrimSpace(*req.Roadmap)
		if st.roadmapID == "" && req.Milestone == nil {
			st.milestoneID = ""
		}
	}
	if req.Milestone != nil {
		st.milestoneID = strings.TrimSpace(*req.Milestone)
	}
	if req.DependsOn != nil {
		st.dependsOn = normalizeStringList(*req.DependsOn)
	}
	if req.Labels != nil {
		st.labels = normalizeStringList(*req.Labels)
	}
	if req.Assignee != nil {
		st.assignee = strings.TrimSpace(*req.Assignee)
	}
	if req.Repos != nil {
		st.repos = normalizeStringList(*req.Repos)
	}
	if req.Branch != nil {
		st.branch = strings.TrimSpace(*req.Branch)
	}
	if req.ClearExternalRef {
		st.extID, st.extURL, st.extRefJSON = "", "", ""
	} else if req.ExternalRef != nil {
		st.extID, st.extURL, st.extRefJSON = encodeTaskExternalRef(req.ExternalRef)
	}
	if st.status == pgStatusCompleted && st.completedAt == "" {
		st.completedAt = st.ts
	} else if st.status != pgStatusCompleted {
		st.completedAt = ""
	}
	if req.Archived != nil {
		st.archived = *req.Archived
		if st.archived && st.archiveMonth == "" {
			st.archiveMonth = now.UTC().Format("2006-01")
		} else if !st.archived {
			st.archiveMonth = ""
		}
	}
}

// DeleteBuiltinTask 物理删除内置任务及其全部文档。
func (s *PostgresStore) DeleteBuiltinTask(taskID string, now time.Time) (string, error) {
	ctx := context.Background()
	cur, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return "", err
	}
	if _, err := s.requireBuiltinWorkspace(ctx, cur.WorkspaceID); err != nil {
		return "", err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if _, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'task' AND task_rel_dir = $2`, cur.WorkspaceID, cur.RelDir); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ws_tasks WHERE workspace_id = $1 AND rel_dir = $2`, cur.WorkspaceID, cur.RelDir); err != nil {
		return "", err
	}
	ts := now.UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, ts, ts, cur.WorkspaceID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return cur.WorkspaceID, nil
}

// ListBuiltinTaskDocs 列出任务名下的全部文档。
func (s *PostgresStore) ListBuiltinTaskDocs(taskID string) ([]BuiltinTaskDoc, error) {
	ctx := context.Background()
	cur, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	return s.listTaskDocs(ctx, cur.WorkspaceID, cur.RelDir)
}

// GetBuiltinTaskDoc 读取任务的指定命名文档。
func (s *PostgresStore) GetBuiltinTaskDoc(taskID, docName string) (*BuiltinTaskDoc, error) {
	normName, err := normalizeTaskDocName(docName)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	cur, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	row, err := s.q.GetTaskDoc(ctx, pggen.GetTaskDocParams{
		WorkspaceID: cur.WorkspaceID,
		RelPath:     cur.RelDir + "/" + normName,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return &BuiltinTaskDoc{
		WorkspaceID: cur.WorkspaceID,
		TaskID:      cur.ID,
		Path:        normName,
		RelPath:     row.RelPath,
		Title:       row.Title,
		Content:     row.Content,
		SizeBytes:   row.SizeBytes,
		UpdatedAt:   row.UpdatedAt,
	}, nil
}

// PutBuiltinTaskDoc 创建或覆写内置任务的一篇命名 Markdown 文档。
func (s *PostgresStore) PutBuiltinTaskDoc(taskID, docName, title, content string, now time.Time) (*BuiltinTaskDoc, error) {
	normName, err := normalizeTaskDocName(docName)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	cur, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireBuiltinWorkspace(ctx, cur.WorkspaceID); err != nil {
		return nil, err
	}
	relPath := cur.RelDir + "/" + normName
	docTitle := firstNonEmpty(strings.TrimSpace(title), normName)
	ts := now.UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO ws_docs (workspace_id, kind, rel_path, task_rel_dir, title, content, size_bytes, content_hash, mtime_ns, updated_at)
		VALUES ($1, 'task', $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT(workspace_id, kind, rel_path) DO UPDATE SET
			title = EXCLUDED.title,
			content = EXCLUDED.content,
			size_bytes = EXCLUDED.size_bytes,
			content_hash = EXCLUDED.content_hash,
			mtime_ns = EXCLUDED.mtime_ns,
			updated_at = EXCLUDED.updated_at
	`, cur.WorkspaceID, relPath, cur.RelDir, docTitle, content, int64(len(content)), contentSHA256(content), now.UnixNano(), ts); err != nil {
		return nil, err
	}
	if err := s.syncTaskDocsColumnPG(ctx, tx, cur.WorkspaceID, cur.RelDir, ts); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, ts, ts, cur.WorkspaceID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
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
func (s *PostgresStore) DeleteBuiltinTaskDoc(taskID, docName string, now time.Time) (string, error) {
	normName, err := normalizeTaskDocName(docName)
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	cur, err := s.getTaskByID(ctx, taskID)
	if err != nil {
		return "", err
	}
	if _, err := s.requireBuiltinWorkspace(ctx, cur.WorkspaceID); err != nil {
		return "", err
	}
	relPath := cur.RelDir + "/" + normName
	ts := now.UTC().Format(time.RFC3339)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = tx.Rollback()
	}()
	res, err := tx.ExecContext(ctx, `DELETE FROM ws_docs WHERE workspace_id = $1 AND kind = 'task' AND rel_path = $2`, cur.WorkspaceID, relPath)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", os.ErrNotExist
	}
	if err := s.syncTaskDocsColumnPG(ctx, tx, cur.WorkspaceID, cur.RelDir, ts); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ws_workspaces SET updated_at = $1, last_synced_at = $2 WHERE id = $3`, ts, ts, cur.WorkspaceID); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return cur.WorkspaceID, nil
}
