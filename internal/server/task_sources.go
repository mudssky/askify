package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/tasksource"
	"github.com/mudssky/agent-bench/internal/core"
)

func (s *Server) publishTaskSourceSyncRequest(sourceID string, full bool) {
	if s.store == nil {
		return
	}
	s.store.Bus().Publish(core.Event{
		Type: core.EventTaskSourceSyncRequested,
		SyncRequest: &core.TaskSourceSyncRequest{
			SourceID: strings.TrimSpace(sourceID),
			Full:     full,
		},
		Timestamp: time.Now().UTC(),
	})
}

func (s *Server) handleListTaskSources(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"sources":         []tasksource.SourceSummary{},
			"supported_kinds": []core.TaskSourceKind{},
			"default_mapping": tasksource.DefaultBoardMapping(),
			"configured":      false,
		})
		return
	}
	list := s.taskSources.List()
	writeJSON(w, http.StatusOK, map[string]any{
		"sources":         list,
		"supported_kinds": s.taskSources.SupportedKinds(),
		"default_mapping": tasksource.DefaultBoardMapping(),
		"configured":      true,
	})
}

func (s *Server) handleCreateTaskSource(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	var input tasksource.SourceUpsertInput
	if err := decodeJSONBody(r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	summary, err := s.taskSources.Upsert(input)
	if err != nil {
		writeTaskSourceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, summary)
}

func (s *Server) handleUpdateTaskSource(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSONError(w, http.StatusBadRequest, "task source id is required")
		return
	}
	var input tasksource.SourceUpsertInput
	if err := decodeJSONBody(r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	input.ID = id
	summary, err := s.taskSources.Upsert(input)
	if err != nil {
		writeTaskSourceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleDeleteTaskSource(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.taskSources.Delete(id); err != nil {
		writeTaskSourceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      id,
	})
}

func (s *Server) handleTestTaskSource(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	var input tasksource.SourceUpsertInput
	if err := decodeJSONBody(r, &input); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.taskSources.TestConnection(r.Context(), input)
	if err != nil {
		if errors.Is(err, tasksource.ErrInvalidSource) || errors.Is(err, tasksource.ErrUnsupportedKind) {
			writeJSON(w, http.StatusBadRequest, res)
			return
		}
		// 远端实例连通失败/鉴权失败返回 200 + ok:false，便于前端直接展示友好诊断信息
		writeJSON(w, http.StatusOK, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncTaskSource(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	full := r.URL.Query().Get("full") == "1" || strings.EqualFold(r.URL.Query().Get("full"), "true")
	res, err := s.taskSources.SyncOne(r.Context(), id, full)
	if err != nil {
		if errors.Is(err, tasksource.ErrSourceNotFound) || errors.Is(err, tasksource.ErrUnsupportedKind) {
			writeTaskSourceError(w, err)
			return
		}
		writeJSON(w, http.StatusBadGateway, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncAllTaskSources(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	s.publishTaskSourceSyncRequest("", false)
	agg := s.taskSources.SyncAll(r.Context())
	writeJSON(w, http.StatusOK, agg)
}

func (s *Server) handleCleanTaskSource(w http.ResponseWriter, r *http.Request) {
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	var input tasksource.CleanSourceInput
	if r.Body != nil {
		_ = decodeJSONBody(r, &input)
	}
	res, err := s.taskSources.Clean(r.Context(), id, input)
	if err != nil {
		if errors.Is(err, tasksource.ErrSourceNotFound) || errors.Is(err, tasksource.ErrInvalidSource) || errors.Is(err, tasksource.ErrUnsupportedKind) {
			writeTaskSourceError(w, err)
			return
		}
		writeJSON(w, http.StatusBadGateway, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeTaskSourceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, tasksource.ErrSourceNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, tasksource.ErrInvalidSource), errors.Is(err, tasksource.ErrUnsupportedKind):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}
