package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

func (s *Server) artifactBlobResolver(ctx context.Context) core.ArtifactBlobResolver {
	if s.blobs == nil {
		return nil
	}
	return func(blobID string) (core.ArtifactBlobMeta, bool) {
		meta, err := s.blobs.Stat(ctx, blobID)
		if err != nil || meta == nil {
			return core.ArtifactBlobMeta{}, false
		}
		return core.ArtifactBlobMeta{
			Filename:  meta.Filename,
			Mime:      meta.ContentType,
			Size:      meta.Size,
			IsArchive: meta.Kind == blob.KindArchive,
		}, true
	}
}

func splitCSVQuery(values []string) []string {
	var out []string
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			if t := strings.TrimSpace(part); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func parseArtifactTimeBound(raw string, endOfDay bool) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if len(s) == 10 && s[4] == '-' && s[7] == '-' {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil, err
		}
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	return nil, errors.New("expected YYYY-MM-DD or RFC3339 timestamp")
}

func parseBoolDefault(raw string, def bool) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

type createArtifactResponse struct {
	*core.StandaloneArtifact
	PreviewURL   string `json:"preview_url,omitempty"`
	WorkbenchURL string `json:"workbench_url"`
}

func buildArtifactCreateResponse(a *core.StandaloneArtifact) createArtifactResponse {
	previewURL := ""
	switch a.RefType {
	case core.RefBlob:
		if a.Ref != "" {
			if strings.HasPrefix(a.Ref, "d-") && !strings.HasSuffix(a.Ref, "/") {
				previewURL = "/api/blobs/" + a.Ref + "/"
			} else {
				previewURL = "/api/blobs/" + a.Ref
			}
		}
	case core.RefURL:
		previewURL = a.Ref
	}
	return createArtifactResponse{
		StandaloneArtifact: a,
		PreviewURL:         previewURL,
		WorkbenchURL:       "/?tab=artifacts&artifact=" + a.ID,
	}
}

// handleListArtifacts 统一返回独立直推产物与审阅/提问投影产物列表及 facets 聚合计数。
func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	since, err := parseArtifactTimeBound(q.Get("since"), false)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid since: "+err.Error())
		return
	}
	until, err := parseArtifactTimeBound(q.Get("until"), true)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid until: "+err.Error())
		return
	}

	limit := 200
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if v, convErr := strconv.Atoi(rawLimit); convErr == nil && v > 0 {
			limit = v
		}
	}
	offset := 0
	if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
		if v, convErr := strconv.Atoi(rawOffset); convErr == nil && v >= 0 {
			offset = v
		}
	}

	var queryTaskRef *core.TaskRef
	if tid, wsID, extRef := strings.TrimSpace(q.Get("task_id")), strings.TrimSpace(q.Get("workspace_id")), strings.TrimSpace(q.Get("external_ref")); tid != "" || extRef != "" {
		queryTaskRef = s.enrichTaskRef(&core.TaskRef{
			WorkspaceID: wsID,
			TaskID:      tid,
			ExternalRef: extRef,
		})
	}

	filter := core.ArtifactFilter{
		Kinds:            splitCSVQuery(q["kind"]),
		SourceGroups:     splitCSVQuery(q["source_group"]),
		Projects:         splitCSVQuery(q["project"]),
		Tags:             splitCSVQuery(q["tag"]),
		Adopted:          splitCSVQuery(q["adopted"]),
		Roadmaps:         splitCSVQuery(q["roadmap"]),
		Milestones:       splitCSVQuery(q["milestone"]),
		TaskRef:          queryTaskRef,
		Query:            strings.TrimSpace(q.Get("q")),
		Since:            since,
		Until:            until,
		PinnedOnly:       parseBoolDefault(q.Get("pinned"), false),
		FinalOnly:        parseBoolDefault(q.Get("final"), false),
		Dedup:            parseBoolDefault(q.Get("dedup"), true),
		Sort:             strings.TrimSpace(q.Get("sort")),
		Limit:            limit,
		Offset:           offset,
		TaskMetaResolver: s.artifactTaskMetaResolver(),
	}

	res := s.store.ListArtifacts(filter, s.artifactBlobResolver(r.Context()))
	writeJSON(w, http.StatusOK, res)
}

// handleCreateArtifact 创建独立非阻塞产物记录（支持 blob/url/inline），自动补全 Blob 元信息。
func (s *Server) handleCreateArtifact(w http.ResponseWriter, r *http.Request) {
	var req core.CreateArtifactRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.RefType == "" && strings.TrimSpace(req.Content) == "" && strings.TrimSpace(req.Ref) != "" {
		lower := strings.ToLower(strings.TrimSpace(req.Ref))
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			req.RefType = core.RefURL
		} else {
			req.RefType = core.RefBlob
		}
	}
	if req.RefType == core.RefBlob && s.blobs != nil && strings.TrimSpace(req.Ref) != "" {
		if meta, err := s.blobs.Stat(r.Context(), strings.TrimSpace(req.Ref)); err == nil && meta != nil {
			if strings.TrimSpace(req.Filename) == "" {
				req.Filename = meta.Filename
			}
			if strings.TrimSpace(req.Mime) == "" {
				req.Mime = meta.ContentType
			}
			if req.Size <= 0 {
				req.Size = meta.Size
			}
			if strings.TrimSpace(req.Kind) == "" && meta.Kind == blob.KindArchive {
				req.Kind = core.ArtifactKindHTML
			}
		}
	}

	req.TaskRef = s.enrichTaskRef(req.TaskRef)
	if strings.TrimSpace(req.Project) == "" && req.TaskRef != nil && req.TaskRef.WorkspaceID != "" {
		req.Project = req.TaskRef.WorkspaceID
	}

	created, err := s.store.CreateArtifact(req)
	if err != nil {
		if errors.Is(err, core.ErrInvalidInput) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, buildArtifactCreateResponse(created))
}

// handleGetArtifact 按产物 ID、standalone_id、occurrence_id 或 blob_id 查询单条聚合详情。
func (s *Server) handleGetArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	dedup := parseBoolDefault(r.URL.Query().Get("dedup"), true)
	entry, ok := s.store.GetArtifact(id, dedup, s.artifactBlobResolver(r.Context()))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "artifact not found")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// handleUpdateArtifact 更新独立产物的标题、说明、标签、项目或置顶状态。
func (s *Server) handleUpdateArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req core.UpdateArtifactRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.ClearTaskRef && req.TaskRef != nil {
		req.TaskRef = s.enrichTaskRef(req.TaskRef)
	}
	updated, err := s.store.UpdateArtifact(id, req)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, buildArtifactCreateResponse(updated))
}

// handleDeleteArtifact 删除单条独立直推产物记录。
func (s *Server) handleDeleteArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := s.store.DeleteArtifact(id); err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      id,
	})
}
