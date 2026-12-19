package server

import (
	"errors"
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
