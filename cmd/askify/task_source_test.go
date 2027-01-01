package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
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

	// 模拟中心 askify 服务端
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

	// 1. askify task-source test
	var testOut, testErr bytes.Buffer
	if err := runCLI([]string{"task-source", "test", "--config", cfgPath}, cliIO{out: &testOut, err: &testErr}); err != nil {
		t.Fatalf("task-source test failed: %v (out=%s err=%s)", err, testOut.String(), testErr.String())
	}
	if !strings.Contains(testOut.String(), "edgeuser") || strings.Contains(testOut.String(), glToken) {
		t.Fatalf("unexpected test output: %s", testOut.String())
	}

	// 2. 首次 askify task-source sync：推送 1 条任务 + 1 篇 issue.md 到中心服务端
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

func TestParseDailyScheduleAndNextSlotTime(t *testing.T) {
	t.Parallel()
	slots, err := parseDailySchedule("17:30, 09:00, 13:30, 09:00, 20:00")
	if err != nil {
		t.Fatalf("parseDailySchedule failed: %v", err)
	}
	if got := formatDailySlots(slots); got != "09:00,13:30,17:30,20:00" {
		t.Fatalf("unexpected sorted deduplicated slots: %q", got)
	}
	if _, err := parseDailySchedule("25:00"); err == nil {
		t.Fatalf("expected invalid hour to fail")
	}

	shanghai, err := loadScheduleLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("loadScheduleLocation(Asia/Shanghai): %v", err)
	}

	// 日内：10:15 之后应命中当日 13:30
	nowMid := time.Date(2026, 12, 20, 10, 15, 0, 0, shanghai)
	nextMid := nextDailySlotTime(nowMid, slots, shanghai)
	if nextMid.Format("2006-01-02 15:04") != "2026-12-20 13:30" {
		t.Fatalf("expected 2026-12-20 13:30, got %s", nextMid.Format("2006-01-02 15:04"))
	}

	// 晚间：21:00 之后应顺延至次日 09:00
	nowLate := time.Date(2026, 12, 20, 21, 0, 0, 0, shanghai)
	nextLate := nextDailySlotTime(nowLate, slots, shanghai)
	if nextLate.Format("2006-01-02 15:04") != "2026-12-21 09:00" {
		t.Fatalf("expected 2026-12-21 09:00, got %s", nextLate.Format("2006-01-02 15:04"))
	}
}

func TestEdgeTaskSourceWatchSSEWakeupEndToEnd(t *testing.T) {
	t.Parallel()
	const glToken = "glpat-watch-wakeup-token"

	mockGitLab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != glToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v4/issues" && r.URL.Query().Get("state") != "closed" {
			_, _ = w.Write([]byte(`[
				{
					"id": 901,
					"iid": 33,
					"project_id": 55,
					"title": "SSE 唤醒即时同步验证",
					"description": "点网页增量同步即可唤醒边缘节点",
					"state": "opened",
					"labels": ["doing"],
					"web_url": "https://gitlab.example.com/team/app/-/issues/33",
					"references": {"full": "team/app#33"},
					"author": {"username": "alice"},
					"assignees": [{"username": "alice"}],
					"user_notes_count": 0,
					"created_at": "2026-12-20T08:00:00Z",
					"updated_at": "2026-12-20T12:00:00Z"
				}
			]`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer mockGitLab.Close()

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

	edgeDir := t.TempDir()
	cfgPath := filepath.Join(edgeDir, "config.json")
	enabled := true
	cfg := core.DefaultConfig()
	cfg.Server = centerSrv.URL
	cfg.TaskSources = []core.TaskSourceConfig{
		{
			ID:      "edge-gl",
			Name:    "Edge GitLab",
			Kind:    core.TaskSourceGitLab,
			Enabled: &enabled,
			BaseURL: mockGitLab.URL,
			Token:   glToken,
			Scopes:  []string{"assigned_to_me"},
		},
	}
	if err := core.SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	watchCtx, cancelWatch := context.WithCancel(context.Background())
	defer cancelWatch()

	doneCh := make(chan edgeTaskSourceSyncSummary, 2)
	loopErrCh := make(chan error, 1)
	go func() {
		loopErrCh <- runEdgeTaskSourceWatchLoop(watchCtx, edgeWatchOptions{
			configFlag: cfgPath,
			dataDir:    edgeDir,
			quiet:      true,
			onRoundDone: func(reason string, summary edgeTaskSourceSyncSummary, err error) {
				if err == nil && strings.Contains(reason, "sse") {
					doneCh <- summary
				}
			},
		})
	}()

	// 给 SSE 连接建立留出短窗口后，模拟网页点击顶栏「增量同步」按钮 POST /api/workspaces/sync
	time.Sleep(150 * time.Millisecond)
	resp, err := http.Post(centerSrv.URL+"/api/workspaces/sync", "application/json", bytes.NewBufferString(`{}`))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/workspaces/sync failed: err=%v resp=%v", err, resp)
	}
	_ = resp.Body.Close()

	select {
	case summary := <-doneCh:
		if summary.SourcesSynced != 1 || summary.TasksUpserted != 1 {
			t.Fatalf("unexpected SSE-triggered sync summary: %+v", summary)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for edge watcher to react to SSE task_source.sync_requested")
	}

	// 验证任务已落地中心 SQLite
	listRes, err := wsReg.ListTasks(workspace.AllWorkspacesID, workspace.TaskFilter{Sources: []string{"gitlab"}})
	if err != nil || listRes.Total != 1 || listRes.Tasks[0].ExternalID != "team/app#33" {
		t.Fatalf("expected SSE-synced issue on center server, got %+v err=%v", listRes, err)
	}

	cancelWatch()
	if err := <-loopErrCh; err != nil {
		t.Fatalf("watch loop exit error: %v", err)
	}
}

func TestParseEdgeSyncSince(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

	ts, err := parseEdgeSyncSince("2026-12-14", 0, now)
	if err != nil || ts.Format(time.RFC3339) != "2026-12-14T00:00:00Z" {
		t.Fatalf("date-only since failed: ts=%v err=%v", ts, err)
	}

	ts, err = parseEdgeSyncSince("2026-12-14T08:30:00+08:00", 0, now)
	if err != nil || ts.Format(time.RFC3339) != "2026-12-14T00:30:00Z" {
		t.Fatalf("RFC3339 since failed: ts=%v err=%v", ts, err)
	}

	ts, err = parseEdgeSyncSince("", 7, now)
	if err != nil || ts.Format(time.RFC3339) != "2026-12-14T10:00:00Z" {
		t.Fatalf("lookback-days failed: ts=%v err=%v", ts, err)
	}

	if _, err := parseEdgeSyncSince("bad-date", 0, now); err == nil {
		t.Fatalf("expected error for invalid --since")
	}
}
