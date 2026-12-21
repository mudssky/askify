package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func newTestBuiltinServer(t *testing.T) (*Server, *workspace.Registry) {
	t.Helper()
	dir := t.TempDir()
	st, err := core.NewStore(core.StoreOptions{DataDir: dir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg, err := workspace.NewRegistryWithDB(filepath.Join(dir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close() })

	srv := New(Options{Store: st, Workspaces: reg})
	return srv, reg
}

func doJSONReq(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode json: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestBuiltinHTTPAndMCPEndToEnd(t *testing.T) {
	srv, reg := newTestBuiltinServer(t)

	// 1. 创建内置工作区
	rec := doJSONReq(t, srv, http.MethodPost, "/api/builtin/workspaces", map[string]any{
		"id":          "native-ws",
		"name":        "原生项目",
		"description": "测试项目",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create workspace status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. 创建路线图与里程碑
	rec = doJSONReq(t, srv, http.MethodPost, "/api/builtin/workspaces/native-ws/roadmaps", map[string]any{
		"id":                "v1",
		"title":             "V1 规划",
		"checkpoint_policy": "milestone",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create roadmap status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSONReq(t, srv, http.MethodPost, "/api/builtin/workspaces/native-ws/roadmaps/v1/milestones", map[string]any{
		"id":         "m1",
		"title":      "M1",
		"checkpoint": "inherit",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create milestone status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. 创建任务与多文档
	rec = doJSONReq(t, srv, http.MethodPost, "/api/builtin/workspaces/native-ws/tasks", map[string]any{
		"title":     "实现 API",
		"status":    "in_progress",
		"priority":  "P1",
		"roadmap":   "v1",
		"milestone": "m1",
		"docs": []map[string]any{
			{"path": "prd.md", "title": "PRD", "content": "# PRD"},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", rec.Code, rec.Body.String())
	}
	var detail workspace.BuiltinTaskDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode task detail: %v", err)
	}
	if detail.Task == nil || detail.Task.ID == "" || len(detail.Docs) != 1 {
		t.Fatalf("unexpected task detail: %+v", detail)
	}

	// 4. PUT / GET / DELETE 命名文档
	rec = doJSONReq(t, srv, http.MethodPut, "/api/builtin/tasks/"+detail.Task.ID+"/docs/design.md", map[string]any{
		"title":   "架构设计",
		"content": "# Design v1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("put doc status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSONReq(t, srv, http.MethodGet, "/api/builtin/tasks/"+detail.Task.ID+"/docs", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list docs status=%d body=%s", rec.Code, rec.Body.String())
	}
	var docsResp struct {
		Docs []workspace.BuiltinTaskDoc `json:"docs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &docsResp); err != nil || len(docsResp.Docs) != 2 {
		t.Fatalf("expected 2 docs, got err=%v count=%d", err, len(docsResp.Docs))
	}

	// 5. PATCH 任务状态与归档
	rec = doJSONReq(t, srv, http.MethodPatch, "/api/builtin/tasks/"+detail.Task.ID, map[string]any{
		"status":   "completed",
		"archived": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch task status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 6. 外部只读工作区写入应返回 403 Forbidden
	if _, err := reg.SyncRemote(workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:         "ro-local",
			Name:       "ReadOnly Local",
			Kind:       workspace.FrameworkFernFlow,
			SourceMode: "local",
		},
	}); err != nil {
		t.Fatalf("SyncRemote ro-local: %v", err)
	}
	rec = doJSONReq(t, srv, http.MethodPost, "/api/builtin/workspaces/ro-local/tasks", map[string]any{
		"title": "blocked write",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on readonly workspace, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 7. MCP 调用 agent_bench_task_create & agent_bench_task_list
	mcpReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "agent_bench_task_create",
			"arguments": map[string]any{
				"workspace_id": "native-ws",
				"title":        "MCP 创建的任务",
				"priority":     "P2",
			},
		},
	}
	rec = doJSONReq(t, srv, http.MethodPost, "/mcp", mcpReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("mcp task_create status=%d body=%s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("mcp task_create returned error: %s", rec.Body.String())
	}

	// 8. 虚拟分区 __builtin__ 总览可见 2 个任务
	rec = doJSONReq(t, srv, http.MethodGet, "/api/workspaces/__builtin__/overview", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("builtin overview status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ov workspace.Overview
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if ov.TaskStats.Total != 2 {
		t.Fatalf("expected 2 builtin tasks in __builtin__ overview, got %d", ov.TaskStats.Total)
	}
}
