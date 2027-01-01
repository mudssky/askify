package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func TestTaskAskArtifactBindingAndRoadmapCascadeHTTP(t *testing.T) {
	t.Parallel()
	srv, reg := newTestBuiltinServer(t)

	// 1. 准备内置工作区 + 路线图 + 里程碑 + 任务
	if _, err := reg.CreateBuiltinWorkspace(workspace.CreateBuiltinWorkspaceRequest{
		ID:   "atlas",
		Name: "Atlas",
	}); err != nil {
		t.Fatalf("CreateBuiltinWorkspace: %v", err)
	}
	if _, err := reg.CreateBuiltinRoadmap("atlas", workspace.CreateBuiltinRoadmapRequest{
		ID:    "v1",
		Title: "V1",
	}); err != nil {
		t.Fatalf("CreateBuiltinRoadmap: %v", err)
	}
	if _, err := reg.CreateBuiltinMilestone("atlas", "v1", workspace.CreateBuiltinMilestoneRequest{
		ID:    "m1",
		Title: "M1",
	}); err != nil {
		t.Fatalf("CreateBuiltinMilestone: %v", err)
	}
	createdTask, err := reg.CreateBuiltinTask("atlas", workspace.CreateBuiltinTaskRequest{
		Title:     "实现检索打分器",
		Roadmap:   "v1",
		Milestone: "m1",
	})
	if err != nil {
		t.Fatalf("CreateBuiltinTask: %v", err)
	}
	taskID := createdTask.Task.ID

	// 2. 创建 Ask 时仅传 task_id，服务端应自动补全 kind / workspace_id / title / project
	rec := doJSONReq(t, srv, http.MethodPost, "/api/items", map[string]any{
		"kind":  "ask",
		"title": "确认打分公式",
		"task_ref": map[string]any{
			"task_id": taskID,
		},
		"ask": map[string]any{
			"options": []map[string]any{{"key": "ok", "label": "确认"}},
			"attachments": []map[string]any{
				{"kind": "markdown", "label": "spec.md", "ref_type": "inline", "content": "# Spec"},
			},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create ask status=%d body=%s", rec.Code, rec.Body.String())
	}
	var askItem core.Item
	if err := json.Unmarshal(rec.Body.Bytes(), &askItem); err != nil {
		t.Fatalf("decode askItem: %v", err)
	}
	if askItem.TaskRef == nil || askItem.TaskRef.WorkspaceID != "atlas" || askItem.TaskRef.Title != "实现检索打分器" || askItem.TaskRef.Kind != core.TaskRefKindBuiltin {
		t.Fatalf("expected auto-enriched task_ref, got %+v", askItem.TaskRef)
	}

	// 3. 创建独立产物并绑定同一任务 + 事后标定稿
	rec = doJSONReq(t, srv, http.MethodPost, "/api/artifacts", map[string]any{
		"title":    "架构图定稿",
		"ref_type": "inline",
		"content":  "# Diagram",
		"task_ref": map[string]any{"task_id": taskID},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create artifact status=%d body=%s", rec.Code, rec.Body.String())
	}
	var artResp struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &artResp); err != nil {
		t.Fatalf("decode artResp: %v", err)
	}
	rec = doJSONReq(t, srv, http.MethodPatch, "/api/artifacts/"+artResp.ID, map[string]any{
		"final": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch artifact final status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 4. 创建一条未绑定的 Ask 并事后通过 PATCH /api/items/{id}/task-ref 补绑
	rec = doJSONReq(t, srv, http.MethodPost, "/api/items", map[string]any{
		"kind":  "ask",
		"title": "事后补绑的提问",
		"ask":   map[string]any{"options": []map[string]any{{"key": "y", "label": "是"}}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create unbound ask status=%d body=%s", rec.Code, rec.Body.String())
	}
	var lateAsk core.Item
	if err := json.Unmarshal(rec.Body.Bytes(), &lateAsk); err != nil {
		t.Fatalf("decode lateAsk: %v", err)
	}
	rec = doJSONReq(t, srv, http.MethodPatch, "/api/items/"+lateAsk.ID+"/task-ref", map[string]any{
		"task": taskID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch item task-ref status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 5. GET /api/tasks/links 聚合验证
	rec = doJSONReq(t, srv, http.MethodGet, "/api/tasks/links?task_id="+taskID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get task links status=%d body=%s", rec.Code, rec.Body.String())
	}
	var links core.TaskLinksResult
	if err := json.Unmarshal(rec.Body.Bytes(), &links); err != nil {
		t.Fatalf("decode links: %v", err)
	}
	if len(links.Items) != 2 || len(links.Artifacts) != 2 {
		t.Fatalf("expected 2 items and 2 artifacts, got items=%d artifacts=%d", len(links.Items), len(links.Artifacts))
	}

	// 6. GET /api/artifacts?roadmap=v1&milestone=m1 级联筛选验证
	rec = doJSONReq(t, srv, http.MethodGet, "/api/artifacts?roadmap=v1&milestone=m1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list cascaded artifacts status=%d body=%s", rec.Code, rec.Body.String())
	}
	var artList core.ArtifactListResult
	if err := json.Unmarshal(rec.Body.Bytes(), &artList); err != nil {
		t.Fatalf("decode artList: %v", err)
	}
	if artList.Total != 2 {
		t.Fatalf("expected 2 cascaded artifacts, got %d", artList.Total)
	}
}
