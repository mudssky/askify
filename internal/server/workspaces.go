package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
)

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	if s.workspaces == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"workspaces": []workspace.WorkspaceSummary{},
			"count":      0,
		})
		return
	}
	list := s.workspaces.List()
	writeJSON(w, http.StatusOK, map[string]any{
		"workspaces": list,
		"count":      len(list),
	})
}

// handleSyncWorkspaces 处理两类增量同步请求：
// 1. 空请求体或未提供 workspace.id：触发服务端本地挂载目录的即时增量扫描并落盘 SQLite；
// 2. 携带 SyncPayload：接收跨机 CLI（abench workspace sync）推送的增量批次并落盘 SQLite。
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
		// 立即广播 SSE 唤醒所有在线的边缘采集器（如内网 GitLab 采集节点），零入站端口实现一键触发。
		edgeCount := s.notifyEdgeCollectorsQueued("", false)
		res, err := s.workspaces.SyncLocal()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.taskSources != nil {
			extRes := s.taskSources.SyncAll(r.Context())
			res.WorkspacesSynced += extRes.SourcesSynced
			res.TasksUpserted += extRes.TasksUpserted
			res.TasksDeleted += extRes.TasksDeleted
			res.DocsUpserted += extRes.DocsUpserted
			res.DocsDeleted += extRes.DocsDeleted
			res.ElapsedMs += extRes.ElapsedMs
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":          "local",
			"result":        res,
			"workspaces":    s.workspaces.List(),
			"edge_notified": edgeCount > 0,
			"edge_count":    edgeCount,
		})
		return
	}

	var payload workspace.SyncPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid sync payload: "+err.Error())
		return
	}
	if strings.TrimSpace(payload.Workspace.ID) == "" {
		edgeCount := s.notifyEdgeCollectorsQueued("", false)
		res, err := s.workspaces.SyncLocal()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if s.taskSources != nil {
			extRes := s.taskSources.SyncAll(r.Context())
			res.WorkspacesSynced += extRes.SourcesSynced
			res.TasksUpserted += extRes.TasksUpserted
			res.TasksDeleted += extRes.TasksDeleted
			res.DocsUpserted += extRes.DocsUpserted
			res.DocsDeleted += extRes.DocsDeleted
			res.ElapsedMs += extRes.ElapsedMs
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":          "local",
			"result":        res,
			"workspaces":    s.workspaces.List(),
			"edge_notified": edgeCount > 0,
			"edge_count":    edgeCount,
		})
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
	onlyFail := q.Get("only_fail") == "1" || strings.EqualFold(q.Get("only_fail"), "true")

	events, total, err := s.workspaces.Events(wsID, workspace.EventFilter{
		Days:     days,
		Action:   q.Get("action"),
		OnlyFail: onlyFail,
		Query:    q.Get("q"),
		Limit:    limit,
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
