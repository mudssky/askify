package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mudssky/askify/internal/adapters/tasksource"
	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
)

func createSyntheticFernFlowRepo(t *testing.T, root string) {
	t.Helper()
	taskDir := filepath.Join(root, ".fernflow", "tasks", "12-22-demo-task")
	if err := os.MkdirAll(taskDir, 0o755); err != nil {
		t.Fatalf("mkdir taskDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(taskDir, "task.json"), []byte(`{"id":"12-22-demo-task","title":"Demo Local Task","status":"in_progress","priority":"P1"}`), 0o644); err != nil {
		t.Fatalf("write task.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(taskDir, "prd.md"), []byte("# Demo Local Task\n"), 0o644); err != nil {
		t.Fatalf("write prd.md: %v", err)
	}
}

func TestWorkspaceMountsCRUDAndRemoteDelete(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	wsReg, err := workspace.NewRegistryWithDB(filepath.Join(dataDir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	// 预先创建一个内置项目与一条跨机推送的 remote 工作区，确保清理本地挂载时不会误伤它们。
	if _, err := wsReg.CreateBuiltinWorkspace(workspace.CreateBuiltinWorkspaceRequest{
		ID:   "my-builtin",
		Name: "My Builtin Project",
	}); err != nil {
		t.Fatalf("CreateBuiltinWorkspace: %v", err)
	}
	if _, err := wsReg.SyncRemote(workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:         "remote-repo",
			Name:       "Remote Repo",
			Kind:       workspace.FrameworkFernFlow,
			SourceMode: "remote",
			SourceHost: "devbox",
		},
	}); err != nil {
		t.Fatalf("SyncRemote: %v", err)
	}

	var savedMounts []core.WorkspaceMount
	srv := New(Options{
		Store:      store,
		Workspaces: wsReg,
		OnWorkspacesSave: func(updated []core.WorkspaceMount) error {
			savedMounts = append([]core.WorkspaceMount(nil), updated...)
			return nil
		},
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	// 1. 初始 GET /api/workspaces/mounts 返回空挂载
	resp, err := http.Get(ts.URL + "/api/workspaces/mounts")
	if err != nil {
		t.Fatalf("GET mounts: %v", err)
	}
	var mountsResp struct {
		Mounts      []core.WorkspaceMount `json:"mounts"`
		Configured  bool                  `json:"configured"`
		Editable    bool                  `json:"editable"`
		EnvOverride bool                  `json:"env_override"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&mountsResp); err != nil {
		t.Fatalf("decode GET mounts: %v", err)
	}
	_ = resp.Body.Close()
	if !mountsResp.Configured || !mountsResp.Editable || len(mountsResp.Mounts) != 0 {
		t.Fatalf("unexpected initial mounts response: %+v", mountsResp)
	}

	// 2. 传入不存在路径应返回 400
	badReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/workspaces/mounts", bytes.NewBufferString(`{"mounts":[{"path":"/nonexistent/askify/path/12345"}]}`))
	badReq.Header.Set("Content-Type", "application/json")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("PUT invalid mounts: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing directory, got %d", badResp.StatusCode)
	}

	// 3. 添加合法本地 FernFlow 仓库挂载
	repoDir := filepath.Join(t.TempDir(), "local-repo")
	createSyntheticFernFlowRepo(t, repoDir)

	putBody, _ := json.Marshal(map[string]any{
		"mounts": []map[string]any{
			{"name": "Local Demo", "path": repoDir},
		},
	})
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/workspaces/mounts", bytes.NewReader(putBody))
	putReq.Header.Set("Content-Type", "application/json")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("PUT valid mounts: %v", err)
	}
	var putOut struct {
		Mounts     []core.WorkspaceMount        `json:"mounts"`
		Result     workspace.SyncResult         `json:"result"`
		Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	}
	if err := json.NewDecoder(putResp.Body).Decode(&putOut); err != nil {
		t.Fatalf("decode PUT mounts: %v", err)
	}
	_ = putResp.Body.Close()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", putResp.StatusCode)
	}
	if len(savedMounts) != 1 || savedMounts[0].Path != repoDir {
		t.Fatalf("expected OnWorkspacesSave called with repoDir, got %+v", savedMounts)
	}
	var foundLocalID string
	for _, ws := range putOut.Workspaces {
		if ws.SourceMode == "local" {
			foundLocalID = ws.ID
		}
	}
	if foundLocalID == "" {
		t.Fatalf("expected discovered local workspace in response, got %+v", putOut.Workspaces)
	}

	// 4. DELETE /api/workspaces/{id} 应拒绝删除 builtin 与 local 挂载工作区，允许删除 remote 工作区
	for _, forbiddenID := range []string{"my-builtin", foundLocalID} {
		delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/workspaces/"+forbiddenID, nil)
		delResp, err := http.DefaultClient.Do(delReq)
		if err != nil {
			t.Fatalf("DELETE %s: %v", forbiddenID, err)
		}
		_ = delResp.Body.Close()
		if delResp.StatusCode != http.StatusBadRequest {
			t.Fatalf("expected 400 deleting %s, got %d", forbiddenID, delResp.StatusCode)
		}
	}

	delRemoteReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/workspaces/remote-repo", nil)
	delRemoteResp, err := http.DefaultClient.Do(delRemoteReq)
	if err != nil {
		t.Fatalf("DELETE remote-repo: %v", err)
	}
	_ = delRemoteResp.Body.Close()
	if delRemoteResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 deleting remote-repo, got %d", delRemoteResp.StatusCode)
	}

	// 5. 清空本地挂载应自动清理 local 工作区投影，但保留 builtin 项目
	clearReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/workspaces/mounts", bytes.NewBufferString(`{"mounts":[]}`))
	clearReq.Header.Set("Content-Type", "application/json")
	clearResp, err := http.DefaultClient.Do(clearReq)
	if err != nil {
		t.Fatalf("PUT clear mounts: %v", err)
	}
	var clearOut struct {
		Mounts     []core.WorkspaceMount        `json:"mounts"`
		Result     workspace.SyncResult         `json:"result"`
		Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	}
	if err := json.NewDecoder(clearResp.Body).Decode(&clearOut); err != nil {
		t.Fatalf("decode clear mounts: %v", err)
	}
	_ = clearResp.Body.Close()
	if clearResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 clearing mounts, got %d", clearResp.StatusCode)
	}
	if len(savedMounts) != 0 || clearOut.Result.WorkspacesDeleted != 1 {
		t.Fatalf("expected 1 local workspace pruned and 0 saved mounts, got deleted=%d saved=%d", clearOut.Result.WorkspacesDeleted, len(savedMounts))
	}
	if len(clearOut.Workspaces) != 1 || clearOut.Workspaces[0].ID != "my-builtin" {
		t.Fatalf("expected only my-builtin remaining, got %+v", clearOut.Workspaces)
	}
}

func TestDisabledExternalTaskSourceHiddenFromWorkspacesList(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	store, err := core.NewStore(core.StoreOptions{DataDir: dataDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	wsReg, err := workspace.NewRegistryWithDB(filepath.Join(dataDir, "workspaces.db"), nil)
	if err != nil {
		t.Fatalf("NewRegistryWithDB: %v", err)
	}
	t.Cleanup(func() { _ = wsReg.Close() })

	// 预先同步一条外部任务源对应的工作区投影
	if _, err := wsReg.SyncExternal(workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:         "src-gl-demo",
			Name:       "GitLab Demo",
			Kind:       workspace.FrameworkGitLab,
			SourceMode: "external",
		},
	}); err != nil {
		t.Fatalf("SyncExternal: %v", err)
	}

	enabledTrue := true
	mgr := tasksource.NewManager(tasksource.ManagerOptions{
		Sources: []core.TaskSourceConfig{
			{
				ID:      "gl-demo",
				Name:    "GitLab Demo",
				Kind:    core.TaskSourceGitLab,
				Enabled: &enabledTrue,
				BaseURL: "https://gitlab.example.com",
				Token:   "secret-token",
				Scopes:  []string{"assigned"},
			},
		},
		Workspaces: wsReg,
	})

	srv := New(Options{
		Store:       store,
		Workspaces:  wsReg,
		TaskSources: mgr,
	})
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	listIDs := func() []string {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/workspaces")
		if err != nil {
			t.Fatalf("GET /api/workspaces: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out struct {
			Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode workspaces: %v", err)
		}
		ids := make([]string, 0, len(out.Workspaces))
		for _, ws := range out.Workspaces {
			ids = append(ids, ws.ID)
		}
		return ids
	}

	// 启用时应可见
	if got := listIDs(); len(got) != 1 || got[0] != "src-gl-demo" {
		t.Fatalf("expected src-gl-demo visible when enabled, got %v", got)
	}

	// 暂停外部源后应立即隐藏（但保留投影）
	disableReq, _ := http.NewRequest(
		http.MethodPut,
		ts.URL+"/api/task-sources/gl-demo",
		bytes.NewBufferString(`{"name":"GitLab Demo","kind":"gitlab","enabled":false,"base_url":"https://gitlab.example.com","scopes":["assigned"]}`),
	)
	disableReq.Header.Set("Content-Type", "application/json")
	disableResp, err := http.DefaultClient.Do(disableReq)
	if err != nil {
		t.Fatalf("PUT disable source: %v", err)
	}
	_ = disableResp.Body.Close()
	if disableResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 disabling source, got %d", disableResp.StatusCode)
	}
	if got := listIDs(); len(got) != 0 {
		t.Fatalf("expected disabled external source hidden from /api/workspaces, got %v", got)
	}

	// 重新启用后秒恢复展示
	enableReq, _ := http.NewRequest(
		http.MethodPut,
		ts.URL+"/api/task-sources/gl-demo",
		bytes.NewBufferString(`{"name":"GitLab Demo","kind":"gitlab","enabled":true,"base_url":"https://gitlab.example.com","scopes":["assigned"]}`),
	)
	enableReq.Header.Set("Content-Type", "application/json")
	enableResp, err := http.DefaultClient.Do(enableReq)
	if err != nil {
		t.Fatalf("PUT enable source: %v", err)
	}
	_ = enableResp.Body.Close()
	if enableResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 enabling source, got %d", enableResp.StatusCode)
	}
	if got := listIDs(); len(got) != 1 || got[0] != "src-gl-demo" {
		t.Fatalf("expected re-enabled external source restored in /api/workspaces, got %v", got)
	}
}
