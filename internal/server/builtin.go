package server

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func (s *Server) writeBuiltinError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, workspace.ErrBuiltinReadOnly):
		writeJSONError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, workspace.ErrAlreadyExists):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, workspace.ErrWorkspaceNotFound), errors.Is(err, os.ErrNotExist):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, workspace.ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func (s *Server) requireWorkspaces(w http.ResponseWriter) bool {
	if s.workspaces == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "workspace registry unavailable")
		return false
	}
	return true
}

func (s *Server) requireOwnedBuiltinWorkspace(w http.ResponseWriter, r *http.Request, wsID string) bool {
	if !s.isMultiUser() {
		return true
	}
	ownerScope := s.ownerScopeFromRequest(r)
	for _, ws := range s.workspaces.List() {
		if ws.ID == wsID {
			if ws.Kind == workspace.FrameworkBuiltin && !core.OwnerMatches(ws.OwnerUserID, ownerScope) {
				writeJSONError(w, http.StatusNotFound, "workspace not found")
				return false
			}
			return true
		}
	}
	return true
}

func (s *Server) handleCreateBuiltinWorkspace(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	var req workspace.CreateBuiltinWorkspaceRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	req.OwnerUserID = s.ownerScopeFromRequest(r)
	ws, err := s.workspaces.CreateBuiltinWorkspace(req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"workspace": ws})
}

func (s *Server) handleUpdateBuiltinWorkspace(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	if !s.requireOwnedBuiltinWorkspace(w, r, wsID) { //nolint:contextcheck // workspace.Registry 本地查询不透传 ctx
		return
	}
	var req workspace.UpdateBuiltinWorkspaceRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	ws, err := s.workspaces.UpdateBuiltinWorkspace(wsID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": ws})
}

func (s *Server) handleDeleteBuiltinWorkspace(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	if !s.requireOwnedBuiltinWorkspace(w, r, wsID) { //nolint:contextcheck // workspace.Registry 本地查询不透传 ctx
		return
	}
	if err := s.workspaces.DeleteBuiltinWorkspace(wsID); err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": wsID})
}

func (s *Server) handleCreateBuiltinRoadmap(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	var req workspace.CreateBuiltinRoadmapRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	rm, err := s.workspaces.CreateBuiltinRoadmap(wsID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"roadmap": rm})
}

func (s *Server) handleGetBuiltinRoadmap(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	rmID := strings.TrimSpace(r.PathValue("roadmapId"))
	rm, err := s.workspaces.GetBuiltinRoadmap(wsID, rmID)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roadmap": rm})
}

func (s *Server) handleUpdateBuiltinRoadmap(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	rmID := strings.TrimSpace(r.PathValue("roadmapId"))
	var req workspace.UpdateBuiltinRoadmapRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	rm, err := s.workspaces.UpdateBuiltinRoadmap(wsID, rmID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roadmap": rm})
}

func (s *Server) handleDeleteBuiltinRoadmap(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	rmID := strings.TrimSpace(r.PathValue("roadmapId"))
	if err := s.workspaces.DeleteBuiltinRoadmap(wsID, rmID); err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "workspace_id": wsID, "id": rmID})
}

func (s *Server) handleCreateBuiltinMilestone(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	rmID := strings.TrimSpace(r.PathValue("roadmapId"))
	var req workspace.CreateBuiltinMilestoneRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	rm, err := s.workspaces.CreateBuiltinMilestone(wsID, rmID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"roadmap": rm})
}

func (s *Server) handleUpdateBuiltinMilestone(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	rmID := strings.TrimSpace(r.PathValue("roadmapId"))
	msID := strings.TrimSpace(r.PathValue("milestoneId"))
	var req workspace.UpdateBuiltinMilestoneRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	rm, err := s.workspaces.UpdateBuiltinMilestone(wsID, rmID, msID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roadmap": rm})
}

func (s *Server) handleDeleteBuiltinMilestone(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	rmID := strings.TrimSpace(r.PathValue("roadmapId"))
	msID := strings.TrimSpace(r.PathValue("milestoneId"))
	rm, err := s.workspaces.DeleteBuiltinMilestone(wsID, rmID, msID)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"roadmap": rm})
}

func (s *Server) handleCreateBuiltinTask(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	wsID := strings.TrimSpace(r.PathValue("id"))
	var req workspace.CreateBuiltinTaskRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	detail, err := s.workspaces.CreateBuiltinTask(wsID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (s *Server) handleGetBuiltinTask(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	detail, err := s.workspaces.GetTaskByID(taskID)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleUpdateBuiltinTask(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	var req workspace.UpdateBuiltinTaskRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	detail, err := s.workspaces.UpdateBuiltinTask(taskID, req)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleDeleteBuiltinTask(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	if err := s.workspaces.DeleteBuiltinTask(taskID); err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": taskID})
}

func (s *Server) handleListBuiltinTaskDocs(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	docs, err := s.workspaces.ListBuiltinTaskDocs(taskID)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	if docs == nil {
		docs = []workspace.BuiltinTaskDoc{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"docs": docs})
}

func (s *Server) handleGetBuiltinTaskDoc(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	docPath := strings.TrimSpace(r.PathValue("docPath"))
	doc, err := s.workspaces.GetBuiltinTaskDoc(taskID, docPath)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"doc": doc})
}

type putBuiltinTaskDocRequest struct {
	Title   string `json:"title,omitempty"`
	Content string `json:"content"`
}

func (s *Server) handlePutBuiltinTaskDoc(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	docPath := strings.TrimSpace(r.PathValue("docPath"))
	var req putBuiltinTaskDocRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	doc, err := s.workspaces.PutBuiltinTaskDoc(taskID, docPath, req.Title, req.Content)
	if err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"doc": doc})
}

func (s *Server) handleDeleteBuiltinTaskDoc(w http.ResponseWriter, r *http.Request) {
	if !s.requireWorkspaces(w) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("taskId"))
	docPath := strings.TrimSpace(r.PathValue("docPath"))
	if err := s.workspaces.DeleteBuiltinTaskDoc(taskID, docPath); err != nil {
		s.writeBuiltinError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "task_id": taskID, "path": docPath})
}
