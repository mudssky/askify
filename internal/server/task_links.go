package server

import (
	"net/http"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

// enrichTaskRef 利用已注册的工作区索引自动补全 TaskRef 的 kind / workspace_id / title / external_ref / url。
// 例如 Agent 仅传 --task tsk-20261221-002 时，无需手填 workspace_id 与标题。
func (s *Server) enrichTaskRef(ref *core.TaskRef) *core.TaskRef {
	norm := core.NormalizeTaskRef(ref)
	if norm == nil || s.workspaces == nil || norm.TaskID == "" {
		return norm
	}
	detail, err := s.workspaces.GetTaskByID(norm.TaskID)
	if err != nil || detail == nil || detail.Task == nil {
		return norm
	}
	node := detail.Task
	enriched := norm.Clone()
	if enriched.WorkspaceID == "" {
		enriched.WorkspaceID = strings.TrimSpace(node.WorkspaceID)
	}
	if enriched.Title == "" {
		enriched.Title = strings.TrimSpace(node.Title)
	}
	if src := strings.TrimSpace(node.SourceKind); src != "" && (enriched.Kind == "" || enriched.Kind == core.TaskRefKindFernFlow) {
		enriched.Kind = src
	}
	if enriched.ExternalRef == "" {
		if node.ExternalRef != nil && strings.TrimSpace(node.ExternalRef.Ref) != "" {
			enriched.ExternalRef = strings.TrimSpace(node.ExternalRef.Ref)
		} else if strings.TrimSpace(node.ExternalID) != "" {
			enriched.ExternalRef = strings.TrimSpace(node.ExternalID)
		}
	}
	if enriched.URL == "" {
		if node.ExternalRef != nil && strings.TrimSpace(node.ExternalRef.URL) != "" {
			enriched.URL = strings.TrimSpace(node.ExternalRef.URL)
		} else if strings.TrimSpace(node.ExternalURL) != "" {
			enriched.URL = strings.TrimSpace(node.ExternalURL)
		}
	}
	return core.NormalizeTaskRef(enriched)
}

// artifactTaskMetaResolver 返回带单请求缓存的 TaskRef -> (Roadmap, Milestone) 反查函数。
func (s *Server) artifactTaskMetaResolver() core.ArtifactTaskMetaResolver {
	if s.workspaces == nil {
		return nil
	}
	type cacheEntry struct {
		meta core.ArtifactTaskMeta
		ok   bool
	}
	cache := make(map[string]cacheEntry)
	return func(ref *core.TaskRef) (core.ArtifactTaskMeta, bool) {
		if ref == nil || strings.TrimSpace(ref.TaskID) == "" {
			return core.ArtifactTaskMeta{}, false
		}
		key := strings.ToLower(strings.TrimSpace(ref.WorkspaceID) + "/" + strings.TrimSpace(ref.TaskID))
		if cached, seen := cache[key]; seen {
			return cached.meta, cached.ok
		}
		detail, err := s.workspaces.GetTaskByID(ref.TaskID)
		if err != nil || detail == nil || detail.Task == nil {
			cache[key] = cacheEntry{}
			return core.ArtifactTaskMeta{}, false
		}
		meta := core.ArtifactTaskMeta{
			Roadmap:   strings.TrimSpace(detail.Task.Roadmap),
			Milestone: strings.TrimSpace(detail.Task.Milestone),
		}
		ok := meta.Roadmap != "" || meta.Milestone != ""
		cache[key] = cacheEntry{meta: meta, ok: ok}
		return meta, ok
	}
}

type updateItemTaskRefRequest struct {
	TaskRef *core.TaskRef `json:"task_ref,omitempty"`
	Task    string        `json:"task,omitempty"`
	Issue   string        `json:"issue,omitempty"`
	Clear   bool          `json:"clear,omitempty"`
}

func resolveTaskRefInput(ref *core.TaskRef, taskStr, issueStr string) *core.TaskRef {
	if ref != nil && !ref.IsEmpty() {
		return ref
	}
	if strings.TrimSpace(taskStr) != "" {
		return core.ParseTaskRefString(taskStr, false)
	}
	if strings.TrimSpace(issueStr) != "" {
		return core.ParseTaskRefString(issueStr, true)
	}
	return nil
}

// handleUpdateItemTaskRef 支持对已有 Ask / Push 条目事后补绑、改绑或解绑任务/Issue。
func (s *Server) handleUpdateItemTaskRef(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedItem(w, r, id); !ok {
		return
	}
	var req updateItemTaskRefRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var targetRef *core.TaskRef
	if !req.Clear {
		targetRef = s.enrichTaskRef(resolveTaskRefInput(req.TaskRef, req.Task, req.Issue))
	}
	item, err := s.store.UpdateItemTaskRef(id, targetRef)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleGetTaskLinks 聚合返回某个任务或外部 Issue 名下关联的全部 Ask 决策与产物时间线。
func (s *Server) handleGetTaskLinks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	queryRef := &core.TaskRef{
		Kind:        strings.TrimSpace(q.Get("kind")),
		WorkspaceID: strings.TrimSpace(q.Get("workspace_id")),
		TaskID:      strings.TrimSpace(q.Get("task_id")),
		ExternalRef: strings.TrimSpace(q.Get("external_ref")),
		URL:         strings.TrimSpace(q.Get("url")),
	}
	if queryRef.IsEmpty() {
		writeJSONError(w, http.StatusBadRequest, "task_id, external_ref, or url is required")
		return
	}
	enriched := s.enrichTaskRef(queryRef)
	res := s.store.GetTaskLinksForUser(s.ownerScopeFromRequest(r), enriched, s.artifactBlobResolver(r.Context()), s.artifactTaskMetaResolver())
	writeJSON(w, http.StatusOK, res)
}
