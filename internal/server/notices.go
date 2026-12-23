package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

func (s *Server) handleListNotices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := core.NoticeListFilter{
		OwnerUserID: s.ownerScopeFromRequest(r),
		Query:       strings.TrimSpace(q.Get("q")),
		Level:       core.NoticeLevel(strings.ToLower(strings.TrimSpace(q.Get("level")))),
		Source:      strings.TrimSpace(q.Get("source")),
		Project:     strings.TrimSpace(q.Get("project")),
	}
	if filter.Level != "" && !filter.Level.IsValid() {
		writeJSONError(w, http.StatusBadRequest, "invalid level filter (want info|success|warn|error)")
		return
	}
	if rawUnread := strings.ToLower(strings.TrimSpace(q.Get("unread"))); rawUnread != "" {
		switch rawUnread {
		case "1", "true", "yes":
			v := true
			filter.Unread = &v
		case "0", "false", "no":
			v := false
			filter.Unread = &v
		default:
			writeJSONError(w, http.StatusBadRequest, "invalid unread filter (want true|false)")
			return
		}
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			filter.Limit = n
		}
	}
	if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
		if n, err := strconv.Atoi(rawOffset); err == nil && n >= 0 {
			filter.Offset = n
		}
	}

	res := s.store.QueryNotices(filter)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCreateNotice(w http.ResponseWriter, r *http.Request) {
	var req core.CreateNoticeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.OwnerUserID = s.ownerScopeFromRequest(r)
	notice, err := s.store.CreateNotice(req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, notice)
}

func (s *Server) handleMarkNoticeRead(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if existing, ok := s.store.GetNotice(id); !ok || !core.OwnerMatches(existing.OwnerUserID, s.ownerScopeFromRequest(r)) {
		writeJSONError(w, http.StatusNotFound, "notice not found")
		return
	}
	readVal := true
	if r.ContentLength != 0 {
		var body struct {
			Read *bool `json:"read"`
		}
		if err := decodeJSONBody(r, &body); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		if body.Read != nil {
			readVal = *body.Read
		}
	}
	notice, unread, err := s.store.MarkNoticeRead(id, readVal)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"notice":       notice,
		"unread_count": unread,
	})
}

func (s *Server) handleMarkAllNoticesRead(w http.ResponseWriter, r *http.Request) {
	filter := core.NoticeListFilter{
		OwnerUserID: s.ownerScopeFromRequest(r),
	}
	if r.ContentLength != 0 {
		var body struct {
			Level   core.NoticeLevel `json:"level"`
			Source  string           `json:"source"`
			Project string           `json:"project"`
		}
		if err := decodeJSONBody(r, &body); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		filter.Level = core.NoticeLevel(strings.ToLower(strings.TrimSpace(string(body.Level))))
		if filter.Level != "" && !filter.Level.IsValid() {
			writeJSONError(w, http.StatusBadRequest, "invalid level filter (want info|success|warn|error)")
			return
		}
		filter.Source = strings.TrimSpace(body.Source)
		filter.Project = strings.TrimSpace(body.Project)
	}
	updated, unread, err := s.store.MarkAllNoticesRead(filter)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"updated":      updated,
		"unread_count": unread,
	})
}

func (s *Server) handleDeleteNotice(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if existing, ok := s.store.GetNotice(id); !ok || !core.OwnerMatches(existing.OwnerUserID, s.ownerScopeFromRequest(r)) {
		writeJSONError(w, http.StatusNotFound, "notice not found")
		return
	}
	unread, err := s.store.DeleteNotice(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryDestructive, "destructive.notice.delete", "notice", id, "deleted notice", nil)
	writeJSON(w, http.StatusOK, struct {
		Deleted     string `json:"deleted"`
		UnreadCount int    `json:"unread_count"`
	}{
		Deleted:     id,
		UnreadCount: unread,
	})
}

func (s *Server) handleClearNotices(w http.ResponseWriter, r *http.Request) {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("read_only")))
	readOnly := raw == "1" || raw == "true" || raw == "yes"
	removed, unread, err := s.store.ClearNoticesForUser(s.ownerScopeFromRequest(r), readOnly)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if removed > 0 {
		s.recordAuditFromRequest(r, core.AuditCategoryDestructive, "destructive.notices.clear", "notice", "bulk", fmt.Sprintf("cleared %d notices", removed), map[string]any{
			"removed":   removed,
			"read_only": readOnly,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"removed":      removed,
		"read_only":    readOnly,
		"unread_count": unread,
	})
}
