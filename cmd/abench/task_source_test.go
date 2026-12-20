package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
	"github.com/mudssky/agent-bench/internal/server"
)

func TestEdgeTaskSourceSyncAndTestEndToEnd(t *testing.T) {
	const glToken = "glpat-edge-collector-token"
	var sawUpdatedAfter atomic.Bool

	mockGitLab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != glToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":1,"username":"edgeuser"}`))
		case "/api/v4/projects/team%2Fapp/issues", "/api/v4/projects/team/app/issues":
			q := r.URL.Query()
			if q.Get("updated_after") != "" {
				sawUpdatedAfter.Store(true)
				// 第二次增量轮询模拟无变更
				_, _ = w.Write([]byte(`[]`))
				return
			}
			if q.Get("state") == "closed" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			w.Header().Set("X-Total", "1")
			_, _ = w.Write([]byte(`[
				{
					"id": 701,
					"iid": 15,
					"project_id": 88,
					"title": "边缘采集推送验证",
					"description": "来自边缘机器的只读同步正文",
					"state": "opened",
					"labels": ["bug", "doing"],
					"web_url": "https://gitlab.example.com/team/app/-/issues/15",
					"references": {"full": "team/app#15"},
					"author": {"username": "edgeuser"},
					"assignees": [{"username": "edgeuser"}],
					"user_notes_count": 0,
					"created_at": "2026-12-19T08:00:00Z",
					"updated_at": "2026-12-20T11:00:00Z"
				}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGitLab.Close()

	// 模拟中心 agent-bench 服务端
	centerDir := t.TempDir()
	centerStore, err := core.NewStore(core.StoreOptions{DataDir: centerDir})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer centerStore.Close()
	wsReg := workspace.NewRegistry(nil)
	defer wsReg.Close()

	centerSrv := httptest.NewServer(server.New(server.Options{
		Store:      centerStore,
		Workspaces: wsReg,
	}))
	defer centerSrv.Close()

	// 写入边缘工作机 config.json（使用 env: 间接引用 Token 验证零硬编码）
	t.Setenv("TEST_EDGE_GL_TOKEN", glToken)
	edgeDir := t.TempDir()
	cfgPath := filepath.Join(edgeDir, "config.json")
	enabled := true
	cfg := core.DefaultConfig()
	cfg.Server = centerSrv.URL
	cfg.TaskSources = []core.TaskSourceConfig{
		{
			ID:         "corp-gl",
			Name:       "Edge GitLab",
			Kind:       core.TaskSourceGitLab,
			Enabled:    &enabled,
			BaseURL:    mockGitLab.URL,
			Token:      "env:TEST_EDGE_GL_TOKEN",
			Scopes:     []string{"all"},
			ProjectIDs: []string{"team/app"},
		},
	}
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// 1. abench task-source test
	var testOut, testErr bytes.Buffer
	if err := runCLI([]string{"task-source", "test", "--config", cfgPath}, cliIO{out: &testOut, err: &testErr}); err != nil {
		t.Fatalf("task-source test failed: %v (out=%s err=%s)", err, testOut.String(), testErr.String())
	}
	if !strings.Contains(testOut.String(), "edgeuser") || strings.Contains(testOut.String(), glToken) {
		t.Fatalf("unexpected test output: %s", testOut.String())
	}

	// 2. 首次 abench task-source sync：推送 1 条任务 + 1 篇 issue.md 到中心服务端
	var syncOut, syncErr bytes.Buffer
	if err := runCLI([]string{
		"task-source", "sync",
		"--config", cfgPath,
		"--data-dir", edgeDir,
		"--json",
	}, cliIO{out: &syncOut, err: &syncErr}); err != nil {
		t.Fatalf("first task-source sync failed: %v (out=%s err=%s)", err, syncOut.String(), syncErr.String())
	}
	var firstSummary edgeTaskSourceSyncSummary
	if err := json.Unmarshal(syncOut.Bytes(), &firstSummary); err != nil {
		t.Fatalf("decode first sync json: %v", err)
	}
	if firstSummary.SourcesSynced != 1 || firstSummary.TasksUpserted != 1 || firstSummary.DocsUpserted != 1 {
		t.Fatalf("unexpected first sync summary: %+v", firstSummary)
	}

	// 验证中心 SQLite 可通过全局 __all__ + sources=gitlab 检索到该 Issue
	listRes, err := wsReg.ListTasks(workspace.AllWorkspacesID, workspace.TaskFilter{
		Sources: []string{"gitlab"},
		Labels:  []string{"bug"},
	})
	if err != nil || listRes.Total != 1 || listRes.Tasks[0].ExternalID != "team/app#15" {
		t.Fatalf("expected synced gitlab issue on center server, got %+v err=%v", listRes, err)
	}

	// 3. 第二次增量同步：携带 updated_after 且无变动时自动跳过 POST
	syncOut.Reset()
	syncErr.Reset()
	if err := runCLI([]string{
		"task-source", "sync",
		"--config", cfgPath,
		"--data-dir", edgeDir,
		"--json",
	}, cliIO{out: &syncOut, err: &syncErr}); err != nil {
		t.Fatalf("second task-source sync failed: %v", err)
	}
	if !sawUpdatedAfter.Load() {
		t.Fatalf("expected second edge sync to pass updated_after cursor")
	}
	var secondSummary edgeTaskSourceSyncSummary
	if err := json.Unmarshal(syncOut.Bytes(), &secondSummary); err != nil {
		t.Fatalf("decode second sync json: %v", err)
	}
	if secondSummary.SourcesSkipped != 1 || secondSummary.SourcesSynced != 0 {
		t.Fatalf("expected second sync skipped when unchanged, got %+v", secondSummary)
	}
}
