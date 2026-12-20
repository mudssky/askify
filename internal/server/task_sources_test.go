package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/tasksource"
	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func TestTaskSourcesHTTPCrudSyncSSEAndRedaction(t *testing.T) {
	const secretToken = "glpat-http-test-secret"

	mockGitLab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":1,"username":"tester"}`))
		case "/api/v4/issues":
			if r.URL.Query().Get("state") == "closed" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			w.Header().Set("X-Total", "1")
			_, _ = w.Write([]byte(`[
				{
					"id": 501,
					"iid": 9,
					"project_id": 22,
					"title": "看板多源集成验证",
					"description": "正文内容",
					"state": "opened",
					"labels": ["bug", "doing"],
					"web_url": "https://gitlab.example.com/demo/app/-/issues/9",
					"references": {"full": "demo/app#9"},
					"author": {"username": "tester"},
					"assignees": [{"username": "tester"}],
					"user_notes_count": 0,
					"created_at": "2026-12-19T08:00:00Z",
					"updated_at": "2026-12-20T10:00:00Z"
				}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGitLab.Close()

	tmpDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: tmpDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	wsReg := workspace.NewRegistry(nil)
	defer wsReg.Close()

	cfgPath := filepath.Join(tmpDir, "config.json")
	mgr := tasksource.NewManager(tasksource.ManagerOptions{
		Workspaces: wsReg,
		Providers:  []tasksource.Provider{tasksource.NewGitLabProvider(tasksource.GitLabProviderOptions{DisableRetries: true})},
		OnSave: func(updated []core.TaskSourceConfig) error {
			cfg := core.DefaultConfig()
			cfg.TaskSources = updated
			return core.SaveConfig(cfgPath, cfg)
		},
	})

	srv := New(Options{
		Store:       store,
		Workspaces:  wsReg,
		TaskSources: mgr,
	})

	// 订阅 SSE 总线以验证同步过程中广播 sync_progress 与 workspace.updated
	evCh, unsub := store.Bus().Subscribe(32)
	defer unsub()

	// 1. 测试连接
	testReq := httptest.NewRequest(http.MethodPost, "/api/task-sources/test", bytes.NewBufferString(
		`{"kind":"gitlab","base_url":"`+mockGitLab.URL+`","token":"`+secretToken+`"}`,
	))
	testRec := httptest.NewRecorder()
	srv.ServeHTTP(testRec, testReq)
	if testRec.Code != http.StatusOK {
		t.Fatalf("POST /api/task-sources/test status=%d body=%s", testRec.Code, testRec.Body.String())
	}
	var testResp tasksource.TestResult
	if err := json.Unmarshal(testRec.Body.Bytes(), &testResp); err != nil || !testResp.OK || testResp.Username != "tester" {
		t.Fatalf("unexpected test response: %+v err=%v", testResp, err)
	}

	// 2. 新增数据源
	createReq := httptest.NewRequest(http.MethodPost, "/api/task-sources", bytes.NewBufferString(
		`{"name":"Demo GitLab","kind":"gitlab","base_url":"`+mockGitLab.URL+`","token":"`+secretToken+`"}`,
	))
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/task-sources status=%d body=%s", createRec.Code, createRec.Body.String())
	}
	if strings.Contains(createRec.Body.String(), secretToken) {
		t.Fatalf("create response leaked secret token")
	}
	var created tasksource.SourceSummary
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil || created.ID == "" || !created.HasToken {
		t.Fatalf("unexpected created summary: %+v err=%v", created, err)
	}

	// 3. 立即同步并校验 SSE 广播
	syncReq := httptest.NewRequest(http.MethodPost, "/api/task-sources/"+created.ID+"/sync", nil)
	syncRec := httptest.NewRecorder()
	srv.ServeHTTP(syncRec, syncReq)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("POST /api/task-sources/{id}/sync status=%d body=%s", syncRec.Code, syncRec.Body.String())
	}

	gotProgress := false
	gotWorkspaceUpdate := false
	deadline := time.After(2 * time.Second)
	for !(gotProgress && gotWorkspaceUpdate) {
		select {
		case ev := <-evCh:
			if ev.Type == core.EventTaskSourceSyncProgress && ev.SyncProgress != nil {
				gotProgress = true
			}
			if ev.Type == core.EventWorkspaceUpdated && ev.Workspace != nil && ev.Workspace.TasksUpserted == 1 {
				gotWorkspaceUpdate = true
			}
		case <-deadline:
			t.Fatalf("expected both sync_progress and workspace.updated SSE events (gotProgress=%v gotWorkspaceUpdate=%v)", gotProgress, gotWorkspaceUpdate)
		}
	}

	// 验证 GET /api/workspaces/sync/progress 返回最近完成的进度项
	progReq := httptest.NewRequest(http.MethodGet, "/api/workspaces/sync/progress", nil)
	progRec := httptest.NewRecorder()
	srv.ServeHTTP(progRec, progReq)
	if progRec.Code != http.StatusOK || !strings.Contains(progRec.Body.String(), created.ID) {
		t.Fatalf("GET /api/workspaces/sync/progress unexpected: status=%d body=%s", progRec.Code, progRec.Body.String())
	}

	// 4. 在全局工作区任务接口按多维条件查询刚同步的 GitLab Issue
	tasksReq := httptest.NewRequest(http.MethodGet, "/api/workspaces/__all__/tasks?sources=gitlab&labels=bug&statuses=in_progress", nil)
	tasksRec := httptest.NewRecorder()
	srv.ServeHTTP(tasksRec, tasksReq)
	if tasksRec.Code != http.StatusOK {
		t.Fatalf("GET /api/workspaces/__all__/tasks status=%d body=%s", tasksRec.Code, tasksRec.Body.String())
	}
	var taskList workspace.TaskListResult
	if err := json.Unmarshal(tasksRec.Body.Bytes(), &taskList); err != nil || taskList.Total != 1 || taskList.Tasks[0].ExternalID != "demo/app#9" {
		t.Fatalf("unexpected filtered task list: %+v err=%v", taskList, err)
	}

	// 5. GET /api/task-sources 脱敏校验
	listReq := httptest.NewRequest(http.MethodGet, "/api/task-sources", nil)
	listRec := httptest.NewRecorder()
	srv.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK || strings.Contains(listRec.Body.String(), secretToken) {
		t.Fatalf("GET /api/task-sources failed or leaked token: status=%d", listRec.Code)
	}

	// 6. 删除数据源应清理投影
	delReq := httptest.NewRequest(http.MethodDelete, "/api/task-sources/"+created.ID, nil)
	delRec := httptest.NewRecorder()
	srv.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/task-sources/{id} status=%d body=%s", delRec.Code, delRec.Body.String())
	}
	if wsReg.Count() != 0 {
		t.Fatalf("expected workspace projection cleaned after delete, got count=%d", wsReg.Count())
	}
}
