package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/adapters/tasksource"
	"github.com/mudssky/askify/internal/core"
)

func (s *Server) publishTaskSourceSyncRequest(sourceID string, full bool, since string, externalID string, relDir string) {
	if s.store == nil {
		return
	}
	s.store.Bus().Publish(core.Event{
		Type: core.EventTaskSourceSyncRequested,
		SyncRequest: &core.TaskSourceSyncRequest{
			SourceID:   strings.TrimSpace(sourceID),
			Full:       full,
			Since:      strings.TrimSpace(since),
			ExternalID: strings.TrimSpace(externalID),
			RelDir:     strings.TrimSpace(relDir),
		},
		Timestamp: time.Now().UTC(),
	})
}

func parseSyncOptions(full bool, sinceRaw string, lookbackDays int, now time.Time) (tasksource.SyncOptions, string, error) {
	if full {
		return tasksource.SyncOptions{Full: true}, "", nil
	}
	trimmed := strings.TrimSpace(sinceRaw)
	if trimmed != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
			utc := parsed.UTC()
			return tasksource.SyncOptions{Since: utc}, utc.Format(time.RFC3339), nil
		}
		if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
			utc := parsed.UTC()
			return tasksource.SyncOptions{Since: utc}, utc.Format(time.RFC3339), nil
		}
		return tasksource.SyncOptions{}, "", fmt.Errorf("invalid since timestamp %q (expected RFC3339 or YYYY-MM-DD)", trimmed)
	}
	if lookbackDays < 0 {
		return tasksource.SyncOptions{}, "", errors.New("lookback_days must be >= 0")
	}
	if lookbackDays > 0 {
		if lookbackDays > 3650 {
			lookbackDays = 3650
		}
		since := now.UTC().AddDate(0, 0, -lookbackDays)
		return tasksource.SyncOptions{Since: since}, since.Format(time.RFC3339), nil
	}
	return tasksource.SyncOptions{}, "", nil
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
	if !s.requireAdmin(w, r) {
		return
	}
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
	s.recordAuditFromRequest(r, core.AuditCategorySecurity, "security.task_source.create", "task_source", summary.ID, "created external task source "+summary.Name, map[string]any{
		auditMetaKind: string(summary.Kind),
		auditMetaName: summary.Name,
	})
	writeJSON(w, http.StatusCreated, summary)
}

const workspaceSourceModeExternal = "external"

func (s *Server) handleUpdateTaskSource(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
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
	if s.store != nil {
		s.store.Bus().Publish(core.Event{
			Type: core.EventWorkspaceUpdated,
			Workspace: &core.WorkspaceUpdate{
				WorkspaceIDs: []string{"src-" + summary.ID},
				SourceMode:   workspaceSourceModeExternal,
			},
			Timestamp: time.Now().UTC(),
		})
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleDeleteTaskSource(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.taskSources == nil {
		writeJSONError(w, http.StatusNotFound, "task source manager is not configured")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.taskSources.Delete(id); err != nil {
		writeTaskSourceError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategorySecurity, "security.task_source.delete", "task_source", id, "deleted external task source", nil)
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
	q := r.URL.Query()
	full := q.Get("full") == "1" || strings.EqualFold(q.Get("full"), "true")
	sinceRaw := strings.TrimSpace(q.Get("since"))
	lookbackDays := 0
	if rawDays := strings.TrimSpace(q.Get("lookback_days")); rawDays != "" {
		v, err := strconv.Atoi(rawDays)
		if err != nil || v < 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid lookback_days query parameter")
			return
		}
		lookbackDays = v
	}
	var body struct {
		Full         bool   `json:"full,omitempty"`
		Since        string `json:"since,omitempty"`
		LookbackDays int    `json:"lookback_days,omitempty"`
	}
	if r.Body != nil {
		_ = decodeJSONBody(r, &body)
	}
	if body.Full {
		full = true
	}
	if sinceRaw == "" && strings.TrimSpace(body.Since) != "" {
		sinceRaw = strings.TrimSpace(body.Since)
	}
	if lookbackDays == 0 && body.LookbackDays > 0 {
		lookbackDays = body.LookbackDays
	}
	syncOpts, _, err := parseSyncOptions(full, sinceRaw, lookbackDays, time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.taskSources.SyncOneWithOptions(r.Context(), id, syncOpts)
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
	q := r.URL.Query()
	full := q.Get("full") == "1" || strings.EqualFold(q.Get("full"), "true")
	sinceRaw := strings.TrimSpace(q.Get("since"))
	lookbackDays := 0
	if rawDays := strings.TrimSpace(q.Get("lookback_days")); rawDays != "" {
		v, err := strconv.Atoi(rawDays)
		if err != nil || v < 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid lookback_days query parameter")
			return
		}
		lookbackDays = v
	}
	syncOpts, sinceStr, err := parseSyncOptions(full, sinceRaw, lookbackDays, time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.publishTaskSourceSyncRequest("", syncOpts.Full, sinceStr, "", "")
	agg := s.taskSources.SyncAllWithOptions(r.Context(), syncOpts)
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
