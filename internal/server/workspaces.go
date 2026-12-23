package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func (s *Server) visibleWorkspaces() []workspace.WorkspaceSummary {
	if s.workspaces == nil {
		return []workspace.WorkspaceSummary{}
	}
	list := s.workspaces.List()
	if s.taskSources == nil {
		return list
	}
	disabled := s.taskSources.DisabledWorkspaceIDs()
	if len(disabled) == 0 {
		return list
	}
	out := make([]workspace.WorkspaceSummary, 0, len(list))
	for _, ws := range list {
		if disabled[ws.ID] {
			continue
		}
		out = append(out, ws)
	}
	return out
}

// visibleWorkspacesForIdentity 按多用户隔离边界过滤工作区列表：
// - 单人模式：返回全部可见工作区；
// - 多用户模式：builtin 工作区严格按 OwnerUserID 归属隔离；本地挂载/外部源仅管理员可见，避免新成员工作区被他人仓库污染。
func (s *Server) visibleWorkspacesForIdentity(id RequestIdentity) []workspace.WorkspaceSummary {
	all := s.visibleWorkspaces()
	if !s.isMultiUser() {
		return all
	}
	out := make([]workspace.WorkspaceSummary, 0, len(all))
	for _, ws := range all {
		if ws.Kind == workspace.FrameworkBuiltin {
			if core.OwnerMatches(ws.OwnerUserID, id.UserID) {
				out = append(out, ws)
			}
			continue
		}
		if id.Role == core.UserRoleAdmin {
			out = append(out, ws)
		}
	}
	return out
}

func (s *Server) visibleWorkspacesForRequest(r *http.Request) []workspace.WorkspaceSummary {
	id, _ := identityFromRequest(r)
	return s.visibleWorkspacesForIdentity(id)
}

type workspaceListResponse struct {
	Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	Count      int                          `json:"count"`
}

type workspaceMountsResponse struct {
	Mounts      []core.WorkspaceMount `json:"mounts"`
	Configured  bool                  `json:"configured"`
	Editable    bool                  `json:"editable"`
	EnvOverride bool                  `json:"env_override"`
}

type updateWorkspaceMountsResponse struct {
	Mounts     []core.WorkspaceMount        `json:"mounts"`
	Result     workspace.SyncResult         `json:"result"`
	Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
}

type deleteWorkspaceResponse struct {
	Deleted    bool                         `json:"deleted"`
	ID         string                       `json:"id"`
	Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	list := s.visibleWorkspacesForRequest(r) //nolint:contextcheck // workspace.Registry 为本地 SQLite 投影接口，不透传请求 context
	writeJSON(w, http.StatusOK, workspaceListResponse{
		Workspaces: list,
		Count:      len(list),
	})
}

func (s *Server) handleGetWorkspaceMounts(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSON(w, http.StatusOK, workspaceMountsResponse{
			Mounts:      []core.WorkspaceMount{},
			Configured:  false,
			Editable:    false,
			EnvOverride: s.workspacesFromEnv,
		})
		return
	}
	id, _ := identityFromRequest(r)
	editable := !s.isMultiUser() || id.Role == core.UserRoleAdmin
	mounts := s.workspaces.Mounts()
	if !editable {
		mounts = []core.WorkspaceMount{}
	}
	writeJSON(w, http.StatusOK, workspaceMountsResponse{
		Mounts:      mounts,
		Configured:  true,
		Editable:    editable,
		EnvOverride: s.workspacesFromEnv,
	})
}

type updateWorkspaceMountsRequest struct {
	Mounts []core.WorkspaceMount `json:"mounts"`
}

func (s *Server) handlePutWorkspaceMounts(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	var req updateWorkspaceMountsRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	cleaned := make([]core.WorkspaceMount, 0, len(req.Mounts))
	seen := make(map[string]bool, len(req.Mounts))
	for _, m := range req.Mounts {
		rawPath := strings.TrimSpace(m.Path)
		if rawPath == "" {
			writeJSONError(w, http.StatusBadRequest, "workspace mount path is required")
			return
		}
		absPath, err := filepath.Abs(rawPath)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid workspace mount path: "+rawPath)
			return
		}
		info, err := os.Stat(absPath)
		if err != nil || !info.IsDir() {
			writeJSONError(w, http.StatusBadRequest, "workspace mount path is not an accessible directory: "+absPath)
			return
		}
		if seen[absPath] {
			continue
		}
		seen[absPath] = true
		item := core.WorkspaceMount{
			ID:   strings.TrimSpace(m.ID),
			Name: strings.TrimSpace(m.Name),
			Path: absPath,
		}
		if m.ScanSub != nil {
			v := *m.ScanSub
			item.ScanSub = &v
		}
		cleaned = append(cleaned, item)
	}

	if s.onWorkspacesSave != nil {
		if err := s.onWorkspacesSave(cleaned); err != nil {
			writeJSONError(w, http.StatusInternalServerError, "failed to persist workspace mounts: "+err.Error())
			return
		}
	}
	res, err := s.workspaces.SetMounts(cleaned) //nolint:contextcheck // workspace.Registry 本地扫描与落盘不透传请求 context
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updateWorkspaceMountsResponse{
		Mounts:     s.workspaces.Mounts(),
		Result:     res,
		Workspaces: s.visibleWorkspaces(), //nolint:contextcheck // workspace.Registry 为本地 SQLite 投影接口，不透传请求 context
	})
}

func (s *Server) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	if wsID == "" {
		writeJSONError(w, http.StatusBadRequest, "workspace id is required")
		return
	}
	var target *workspace.WorkspaceSummary
	for _, ws := range s.workspaces.List() { //nolint:contextcheck // workspace.Registry 为本地 SQLite 投影接口，不透传请求 context
		if ws.ID == wsID {
			cp := ws
			target = &cp
			break
		}
	}
	if target == nil {
		writeJSONError(w, http.StatusNotFound, "workspace not found")
		return
	}
	if target.Kind == workspace.FrameworkBuiltin {
		writeJSONError(w, http.StatusBadRequest, "built-in workspace must be deleted via /api/builtin/workspaces/{id}")
		return
	}
	if target.Kind == workspace.FrameworkGitLab || target.Kind == workspace.FrameworkGitea || target.Kind == workspace.FrameworkGitHub {
		writeJSONError(w, http.StatusBadRequest, "external task source workspace must be managed via /api/task-sources")
		return
	}
	if target.SourceMode == "local" {
		writeJSONError(w, http.StatusBadRequest, "local mounted workspace must be removed via /api/workspaces/mounts")
		return
	}
	deleted, err := s.workspaces.DeleteWorkspace(wsID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryDestructive, "destructive.workspace.delete", "workspace", wsID, "deleted workspace "+target.Name, map[string]any{
		auditMetaName: target.Name,
		auditMetaKind: string(target.Kind),
	})
	writeJSON(w, http.StatusOK, deleteWorkspaceResponse{
		Deleted:    deleted,
		ID:         wsID,
		Workspaces: s.visibleWorkspaces(), //nolint:contextcheck // workspace.Registry 为本地 SQLite 投影接口，不透传请求 context
	})
}

type workspaceSyncTriggerRequest struct {
	Scope        string `json:"scope,omitempty"`         // "all" (默认) | "local" | "external"
	SourceID     string `json:"source_id,omitempty"`     // 指定单个外部源 ID 或工作区 ID（src-<id>）
	ExternalID   string `json:"external_id,omitempty"`   // 可选：仅强制刷新单条外部工单（如 owner/repo#42）
	RelDir       string `json:"rel_dir,omitempty"`       // 可选：目标工单的本地投影 rel_dir（404 删除时精准清理）
	Full         bool   `json:"full,omitempty"`          // true 表示忽略游标执行全量校准
	Since        string `json:"since,omitempty"`         // RFC3339 或 YYYY-MM-DD 起始回看时间
	LookbackDays int    `json:"lookback_days,omitempty"` // 相对回看天数（当 since 为空且 !full 时生效）
}

// handleSyncWorkspaces 处理两类增量同步请求：
// 1. 空请求体或未提供 workspace.id：按 scope（local / external / all）触发本地扫描、服务端外部源同步与/或边缘采集器唤醒；
// 2. 携带 SyncPayload（含 workspace.id）：接收跨机 CLI（askify workspace sync）推送的增量批次并落盘 SQLite。
func (s *Server) handleSyncWorkspaces(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	var raw []byte
	if r.Body != nil {
		var err error
		raw, err = io.ReadAll(io.LimitReader(r.Body, 32*1024*1024))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "failed to read sync body")
			return
		}
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "{}" {
		s.handleWorkspaceTriggerSync(w, r, workspaceSyncTriggerRequest{})
		return
	}

	var payload workspace.SyncPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid sync payload: "+err.Error())
		return
	}
	if strings.TrimSpace(payload.Workspace.ID) == "" {
		var req workspaceSyncTriggerRequest
		_ = json.Unmarshal(raw, &req)
		s.handleWorkspaceTriggerSync(w, r, req)
		return
	}

	res, err := s.workspaces.SyncRemote(payload)
	if err != nil {
		if errors.Is(err, workspace.ErrInvalidDocPath) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":   "remote",
		"result": res,
	})
}

func (s *Server) handleWorkspaceTriggerSync(w http.ResponseWriter, r *http.Request, req workspaceSyncTriggerRequest) {
	q := r.URL.Query()
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = strings.ToLower(strings.TrimSpace(q.Get("scope")))
	}
	sourceID := strings.TrimSpace(req.SourceID)
	if sourceID == "" {
		sourceID = strings.TrimSpace(q.Get("source_id"))
	}
	externalID := strings.TrimSpace(req.ExternalID)
	if externalID == "" {
		externalID = strings.TrimSpace(q.Get("external_id"))
	}
	relDir := strings.TrimSpace(req.RelDir)
	if relDir == "" {
		relDir = strings.TrimSpace(q.Get("rel_dir"))
	}
	if externalID != "" && sourceID == "" {
		writeJSONError(w, http.StatusBadRequest, "source_id is required when external_id is specified")
		return
	}
	if scope == "" {
		if sourceID != "" || externalID != "" {
			scope = "external"
		} else {
			scope = "all"
		}
	}
	switch scope {
	case "all", "local", "external":
	default:
		writeJSONError(w, http.StatusBadRequest, "invalid scope: must be one of all, local, external")
		return
	}

	full := req.Full || q.Get("full") == "1" || strings.EqualFold(q.Get("full"), "true")
	sinceRaw := strings.TrimSpace(req.Since)
	if sinceRaw == "" {
		sinceRaw = strings.TrimSpace(q.Get("since"))
	}
	lookbackDays := req.LookbackDays
	if lookbackDays == 0 {
		if rawDays := strings.TrimSpace(q.Get("lookback_days")); rawDays != "" {
			v, err := strconv.Atoi(rawDays)
			if err != nil || v < 0 {
				writeJSONError(w, http.StatusBadRequest, "invalid lookback_days query parameter")
				return
			}
			lookbackDays = v
		}
	}

	syncOpts, sinceStr, err := parseSyncOptions(full, sinceRaw, lookbackDays, time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if externalID != "" {
		syncOpts.TargetExternalID = externalID
		syncOpts.TargetRelDir = relDir
		syncOpts.Full = false
		syncOpts.Since = time.Time{}
		sinceStr = ""
	}

	var res workspace.SyncResult
	edgeCount := 0
	includeLocal := scope == "all" || scope == "local"
	includeExternal := scope == "all" || scope == "external"

	if includeLocal {
		localRes, localErr := s.workspaces.SyncLocal()
		if localErr != nil {
			writeJSONError(w, http.StatusInternalServerError, localErr.Error())
			return
		}
		res = localRes
	}

	if includeExternal {
		if sourceID != "" {
			if resolvedID, ok := s.taskSources.ResolveSourceID(sourceID); ok {
				oneRes, oneErr := s.taskSources.SyncOneWithOptions(r.Context(), resolvedID, syncOpts)
				res.WorkspacesSynced += oneRes.Result.WorkspacesSynced
				res.TasksUpserted += oneRes.Result.TasksUpserted
				res.TasksDeleted += oneRes.Result.TasksDeleted
				res.DocsUpserted += oneRes.Result.DocsUpserted
				res.DocsDeleted += oneRes.Result.DocsDeleted
				res.ElapsedMs += oneRes.Result.ElapsedMs
				if oneErr != nil {
					writeJSON(w, http.StatusBadGateway, map[string]any{
						"error":       oneErr.Error(),
						"mode":        scope,
						"scope":       scope,
						"source_id":   resolvedID,
						"external_id": externalID,
						"result":      res,
						"workspaces":  s.visibleWorkspaces(), //nolint:contextcheck // workspace.Registry 为本地 SQLite 投影接口，不透传请求 context
					})
					return
				}
			} else {
				edgeSourceID := strings.TrimPrefix(sourceID, "src-")
				edgeCount = s.notifyEdgeCollectorsQueued(edgeSourceID, syncOpts.Full, sinceStr, externalID, relDir)
			}
		} else {
			edgeCount = s.notifyEdgeCollectorsQueued("", syncOpts.Full, sinceStr, "", "")
			if s.taskSources != nil {
				extRes := s.taskSources.SyncAllWithOptions(r.Context(), syncOpts)
				res.WorkspacesSynced += extRes.SourcesSynced
				res.TasksUpserted += extRes.TasksUpserted
				res.TasksDeleted += extRes.TasksDeleted
				res.DocsUpserted += extRes.DocsUpserted
				res.DocsDeleted += extRes.DocsDeleted
				res.ElapsedMs += extRes.ElapsedMs
			}
		}
	}

	mode := "local"
	if scope == "external" {
		mode = "external"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":          mode,
		"scope":         scope,
		"source_id":     sourceID,
		"external_id":   externalID,
		"full":          syncOpts.Full,
		"since":         sinceStr,
		"result":        res,
		"workspaces":    s.visibleWorkspaces(), //nolint:contextcheck // workspace.Registry 为本地 SQLite 投影接口，不透传请求 context
		"edge_notified": edgeCount > 0,
		"edge_count":    edgeCount,
	})
}

func (s *Server) handleWorkspaceHashes(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := r.PathValue("id")
	q := r.URL.Query()
	repoKey := strings.TrimSpace(q.Get("repo_key"))
	explicitID := q.Get("explicit_id") == "1" || strings.EqualFold(q.Get("explicit_id"), "true")
	hashes, err := s.workspaces.GetHashesWithRepoKey(wsID, repoKey, explicitID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hashes)
}

func (s *Server) handleWorkspaceOverview(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := r.PathValue("id")
	days := 90
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			days = n
		}
	}
	ov, err := s.workspaces.Overview(wsID, days)
	if err != nil {
		if errors.Is(err, workspace.ErrWorkspaceNotFound) {
			writeJSONError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleWorkspaceRoadmaps(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := r.PathValue("id")
	roadmaps, err := s.workspaces.Roadmaps(wsID)
	if err != nil {
		if errors.Is(err, workspace.ErrWorkspaceNotFound) {
			writeJSONError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"roadmaps": roadmaps,
		"count":    len(roadmaps),
	})
}

func parseMultiQueryParam(q map[string][]string, keys ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, key := range keys {
		for _, raw := range q[key] {
			for _, part := range strings.Split(raw, ",") {
				v := strings.TrimSpace(part)
				if v == "" || seen[v] {
					continue
				}
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

func (s *Server) handleWorkspaceTasks(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := r.PathValue("id")
	q := r.URL.Query()

	var archivedPtr *bool
	if raw := strings.TrimSpace(q.Get("archived")); raw != "" {
		v := raw == "1" || strings.EqualFold(raw, "true")
		archivedPtr = &v
	}
	limit := 100
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	offset := 0
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}

	res, err := s.workspaces.ListTasks(wsID, workspace.TaskFilter{
		Archived:   archivedPtr,
		Month:      q.Get("month"),
		Status:     q.Get("status"),
		Statuses:   parseMultiQueryParam(q, "statuses", "status"),
		Sources:    parseMultiQueryParam(q, "sources", "source"),
		Priorities: parseMultiQueryParam(q, "priorities", "priority"),
		Labels:     parseMultiQueryParam(q, "labels", "label"),
		Assignees:  parseMultiQueryParam(q, "assignees", "assignee"),
		Repos:      parseMultiQueryParam(q, "repos", "repo"),
		Milestones: parseMultiQueryParam(q, "milestones", "milestone"),
		TimeField:  q.Get("time_field"),
		Since:      q.Get("since"),
		Until:      q.Get("until"),
		Sort:       q.Get("sort"),
		Query:      q.Get("q"),
		Limit:      limit,
		Offset:     offset,
	})
	if err != nil {
		if errors.Is(err, workspace.ErrWorkspaceNotFound) {
			writeJSONError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleWorkspaceEvents(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := r.PathValue("id")
	q := r.URL.Query()
	days := 90
	if raw := strings.TrimSpace(q.Get("days")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			days = n
		}
	}
	limit := 100
	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	offset := 0
	if raw := strings.TrimSpace(q.Get("offset")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			offset = n
		}
	}
	onlyFail := q.Get("only_fail") == "1" || strings.EqualFold(q.Get("only_fail"), "true")

	events, total, err := s.workspaces.Events(wsID, workspace.EventFilter{
		Days:     days,
		Action:   q.Get("action"),
		OnlyFail: onlyFail,
		Query:    q.Get("q"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		if errors.Is(err, workspace.ErrWorkspaceNotFound) {
			writeJSONError(w, http.StatusNotFound, "workspace not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events": events,
		"total":  total,
		"count":  len(events),
	})
}

func (s *Server) handleWorkspaceDoc(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusNotFound, "workspace observer is not configured")
		return
	}
	wsID := r.PathValue("id")
	q := r.URL.Query()
	kind := q.Get("kind")
	relPath := q.Get("path")

	doc, err := s.workspaces.ReadDocument(wsID, kind, relPath)
	if err != nil {
		switch {
		case errors.Is(err, workspace.ErrWorkspaceNotFound), errors.Is(err, os.ErrNotExist):
			writeJSONError(w, http.StatusNotFound, "document not found")
		case errors.Is(err, workspace.ErrInvalidDocPath):
			writeJSONError(w, http.StatusForbidden, "invalid or forbidden document path")
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, doc)
}
