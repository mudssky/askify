package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/adapters/tasksource"
	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func TestTaskSourcesHTTPCrudSyncSSEAndRedaction(t *testing.T) {
	t.Parallel()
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

func TestWorkspaceSyncScopeAndLookbackOptions(t *testing.T) {
	t.Parallel()
	var issueCalls atomic.Int32
	var lastUpdatedAfter atomic.Value
	lastUpdatedAfter.Store("")

	mockGitLab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":1,"username":"tester"}`))
		case "/api/v4/issues":
			issueCalls.Add(1)
			lastUpdatedAfter.Store(r.URL.Query().Get("updated_after"))
			if r.URL.Query().Get("state") == "closed" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[
				{
					"id": 701,
					"iid": 11,
					"project_id": 30,
					"title": "按范围与回看窗口同步",
					"description": "body",
					"state": "opened",
					"labels": ["doing"],
					"web_url": "https://gitlab.example.com/demo/app/-/issues/11",
					"references": {"full": "demo/app#11"},
					"author": {"username": "alice"},
					"assignee": {"username": "tester"},
					"created_at": "2026-12-10T10:00:00Z",
					"updated_at": "2026-12-20T10:00:00Z",
					"user_notes_count": 0
				}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGitLab.Close()

	store, err := core.NewStore(core.StoreOptions{DataDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	wsReg := workspace.NewRegistry(nil)
	defer wsReg.Close()

	mgr := tasksource.NewManager(tasksource.ManagerOptions{
		Workspaces: wsReg,
		Providers:  []tasksource.Provider{tasksource.NewGitLabProvider(tasksource.GitLabProviderOptions{DisableRetries: true})},
	})
	created, err := mgr.Upsert(tasksource.SourceUpsertInput{
		Name:    "GitLab Demo",
		Kind:    core.TaskSourceGitLab,
		BaseURL: mockGitLab.URL,
		Token:   "glpat-scope-test",
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}

	srv := New(Options{
		Store:       store,
		Workspaces:  wsReg,
		TaskSources: mgr,
	})

	subCh, unsub := store.Bus().Subscribe(32)
	defer unsub()

	// 1. scope=local 仅扫描本地工作区，绝不调用外部源，也不广播边缘 SSE 唤醒
	localReq := httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"local"}`))
	localRec := httptest.NewRecorder()
	srv.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusOK {
		t.Fatalf("scope=local status=%d body=%s", localRec.Code, localRec.Body.String())
	}
	if issueCalls.Load() != 0 {
		t.Fatalf("expected 0 external issue calls on scope=local, got %d", issueCalls.Load())
	}
	select {
	case ev := <-subCh:
		if ev.Type == core.EventTaskSourceSyncRequested {
			t.Fatalf("scope=local should not broadcast task_source.sync_requested")
		}
	default:
	}

	// 2. 首次按 src-<id> 同步单个服务端源（无投影时自动首次全量），再按 since 回看覆盖游标
	initReq := httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"external","source_id":"`+created.WorkspaceID+`"}`))
	initRec := httptest.NewRecorder()
	srv.ServeHTTP(initRec, initReq)
	if initRec.Code != http.StatusOK || issueCalls.Load() == 0 {
		t.Fatalf("initial single-source sync failed: status=%d calls=%d body=%s", initRec.Code, issueCalls.Load(), initRec.Body.String())
	}

	lookbackSince := "2026-12-14T00:00:00Z"
	sinceReq := httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"external","source_id":"`+created.WorkspaceID+`","since":"`+lookbackSince+`"}`))
	sinceRec := httptest.NewRecorder()
	srv.ServeHTTP(sinceRec, sinceReq)
	if sinceRec.Code != http.StatusOK {
		t.Fatalf("single-source since sync status=%d body=%s", sinceRec.Code, sinceRec.Body.String())
	}
	if got := lastUpdatedAfter.Load().(string); got != lookbackSince {
		t.Fatalf("expected provider updated_after=%q, got %q", lookbackSince, got)
	}

	// 3. 指定非服务端托管的边缘源 src-edge-demo 时，仅广播带去前缀 source_id 与 since 的 SSE 唤醒指令
	edgeReq := httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"external","source_id":"src-edge-demo","since":"2026-12-01"}`))
	edgeRec := httptest.NewRecorder()
	srv.ServeHTTP(edgeRec, edgeReq)
	if edgeRec.Code != http.StatusOK {
		t.Fatalf("edge source sync status=%d body=%s", edgeRec.Code, edgeRec.Body.String())
	}
	foundEdgeSSE := false
	for !foundEdgeSSE {
		select {
		case ev := <-subCh:
			if ev.Type == core.EventTaskSourceSyncRequested && ev.SyncRequest != nil {
				if ev.SyncRequest.SourceID != "edge-demo" || ev.SyncRequest.Since != "2026-12-01T00:00:00Z" || ev.SyncRequest.Full {
					t.Fatalf("unexpected edge sync SSE payload: %+v", ev.SyncRequest)
				}
				foundEdgeSSE = true
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for edge task_source.sync_requested SSE")
		}
	}

	// 4. 非法 scope 与非法 since 均返回 400
	badScopeRec := httptest.NewRecorder()
	srv.ServeHTTP(badScopeRec, httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"invalid"}`)))
	if badScopeRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid scope, got %d", badScopeRec.Code)
	}
	badSinceRec := httptest.NewRecorder()
	srv.ServeHTTP(badSinceRec, httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"external","since":"not-a-date"}`)))
	if badSinceRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid since, got %d", badSinceRec.Code)
	}

	// 5. external_id 缺少 source_id 时返回 400；携带边缘源 source_id 时通过 SSE 精确透传 external_id
	missingSrcRec := httptest.NewRecorder()
	srv.ServeHTTP(missingSrcRec, httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"external","external_id":"demo/app#99"}`)))
	if missingSrcRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when external_id has no source_id, got %d", missingSrcRec.Code)
	}

	edgeSingleRec := httptest.NewRecorder()
	srv.ServeHTTP(edgeSingleRec, httptest.NewRequest(http.MethodPost, "/api/workspaces/sync", bytes.NewBufferString(`{"scope":"external","source_id":"src-edge-demo","external_id":"demo/app#99"}`)))
	if edgeSingleRec.Code != http.StatusOK {
		t.Fatalf("edge single issue sync status=%d body=%s", edgeSingleRec.Code, edgeSingleRec.Body.String())
	}
	foundSingleSSE := false
	for !foundSingleSSE {
		select {
		case ev := <-subCh:
			if ev.Type == core.EventTaskSourceSyncRequested && ev.SyncRequest != nil {
				if ev.SyncRequest.SourceID != "edge-demo" || ev.SyncRequest.ExternalID != "demo/app#99" || ev.SyncRequest.Full {
					t.Fatalf("unexpected edge single issue SSE payload: %+v", ev.SyncRequest)
				}
				foundSingleSSE = true
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for edge single issue SSE")
		}
	}
}
