package tasksource

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func TestGitLabProviderSyncPaginationDedupCommentsAndIncremental(t *testing.T) {
	const secretToken = "glpat-super-secret-example-token"
	var notesCalls atomic.Int32
	var sawUpdatedAfter atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":7,"username":"devuser","name":"Dev User"}`))
			return

		case "/api/v4/issues":
			q := r.URL.Query()
			scope := q.Get("scope")
			state := q.Get("state")
			page := q.Get("page")
			if q.Get("updated_after") != "" {
				sawUpdatedAfter.Store(true)
			}

			// 模拟增量调用：仅返回 1 条被更新的 Issue
			if state == "all" && q.Get("updated_after") != "" {
				if scope == "assigned_to_me" {
					_, _ = w.Write([]byte(`[
						{
							"id": 1001,
							"iid": 42,
							"project_id": 10,
							"title": "修复登录页白屏（已更新）",
							"description": "## 复现步骤\n1. 打开首页",
							"state": "opened",
							"labels": ["bug", "qa-hold", "fire"],
							"web_url": "https://gitlab.example.com/team/app/-/issues/42",
							"references": {"full": "team/app#42"},
							"author": {"username": "alice"},
							"assignees": [{"username": "devuser"}],
							"milestone": {"title": "v2.0"},
							"user_notes_count": 2,
							"created_at": "2026-12-10T08:00:00Z",
							"updated_at": "2026-12-20T11:30:00Z"
						}
					]`))
				} else {
					_, _ = w.Write([]byte(`[]`))
				}
				return
			}

			if state == "closed" {
				if scope == "assigned_to_me" {
					_, _ = w.Write([]byte(`[
						{
							"id": 1003,
							"iid": 39,
							"project_id": 10,
							"title": "已完成的历史问题",
							"description": "已修复上线",
							"state": "closed",
							"labels": ["ops"],
							"web_url": "https://gitlab.example.com/team/app/-/issues/39",
							"references": {"full": "team/app#39"},
							"author": {"username": "devuser"},
							"assignees": [{"username": "devuser"}],
							"user_notes_count": 0,
							"created_at": "2026-12-01T08:00:00Z",
							"updated_at": "2026-12-12T10:00:00Z",
							"closed_at": "2026-12-12T10:00:00Z"
						}
					]`))
				} else {
					_, _ = w.Write([]byte(`[]`))
				}
				return
			}

			// state == "opened"
			if scope == "assigned_to_me" {
				if page == "" || page == "1" {
					w.Header().Set("X-Next-Page", "2")
					w.Header().Set("X-Total", "2")
					_, _ = w.Write([]byte(`[
						{
							"id": 1001,
							"iid": 42,
							"project_id": 10,
							"title": "修复登录页白屏",
							"description": "首次同步正文",
							"state": "opened",
							"labels": ["bug", "coding", "fire"],
							"web_url": "https://gitlab.example.com/team/app/-/issues/42",
							"references": {"full": "team/app#42"},
							"author": {"username": "alice"},
							"assignees": [{"username": "devuser"}],
							"milestone": {"title": "v2.0"},
							"user_notes_count": 2,
							"created_at": "2026-12-10T08:00:00Z",
							"updated_at": "2026-12-19T10:00:00Z"
						}
					]`))
					return
				}
				_, _ = w.Write([]byte(`[
					{
						"id": 1002,
						"iid": 43,
						"project_id": 10,
						"title": "跨分页第二条任务",
						"description": "第二页正文",
						"state": "opened",
						"labels": ["feat"],
						"web_url": "https://gitlab.example.com/team/app/-/issues/43",
						"references": {"full": "team/app#43"},
						"author": {"username": "bob"},
						"assignees": [{"username": "devuser"}],
						"user_notes_count": 0,
						"created_at": "2026-12-11T08:00:00Z",
						"updated_at": "2026-12-18T10:00:00Z"
					}
				]`))
				return
			}

			if scope == "created_by_me" {
				// 1001 与 assigned_to_me 重复，验证合并去重；1004 为我创建但未指派给我
				_, _ = w.Write([]byte(`[
					{
						"id": 1001,
						"iid": 42,
						"project_id": 10,
						"title": "修复登录页白屏（旧副本）",
						"description": "旧副本不应覆盖新副本",
						"state": "opened",
						"labels": ["bug"],
						"web_url": "https://gitlab.example.com/team/app/-/issues/42",
						"references": {"full": "team/app#42"},
						"author": {"username": "alice"},
						"user_notes_count": 2,
						"created_at": "2026-12-10T08:00:00Z",
						"updated_at": "2026-12-18T10:00:00Z"
					},
					{
						"id": 1004,
						"iid": 50,
						"project_id": 11,
						"title": "我创建的架构提案",
						"description": "提案内容",
						"state": "opened",
						"labels": ["design"],
						"web_url": "https://gitlab.example.com/team/core/-/issues/50",
						"references": {"full": "team/core#50"},
						"author": {"username": "devuser"},
						"user_notes_count": 0,
						"created_at": "2026-12-15T08:00:00Z",
						"updated_at": "2026-12-19T12:00:00Z"
					}
				]`))
				return
			}

		case "/api/v4/projects/10/issues/42/notes":
			notesCalls.Add(1)
			_, _ = w.Write([]byte(`[
				{
					"id": 9001,
					"body": "added ~bug label",
					"system": true,
					"author": {"username": "alice"},
					"created_at": "2026-12-10T08:05:00Z"
				},
				{
					"id": 9002,
					"body": "确认在深色模式下必现，已定位到首帧底色。",
					"system": false,
					"author": {"username": "bob"},
					"created_at": "2026-12-19T09:30:00Z"
				}
			]`))
			return
		}

		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	wsReg := workspace.NewRegistry(nil)
	defer wsReg.Close()

	var savedConfigs []core.TaskSourceConfig
	fixedNow := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	mgr := NewManager(ManagerOptions{
		Workspaces: wsReg,
		Providers:  []Provider{NewGitLabProvider(GitLabProviderOptions{DisableRetries: true})},
		OnSave: func(cfgs []core.TaskSourceConfig) error {
			savedConfigs = cfgs
			return nil
		},
		Now: func() time.Time { return fixedNow },
	})

	// 1. 测试连接
	testRes, err := mgr.TestConnection(context.Background(), SourceUpsertInput{
		Kind:    core.TaskSourceGitLab,
		BaseURL: srv.URL,
		Token:   secretToken,
	})
	if err != nil || !testRes.OK || testRes.Username != "devuser" || testRes.PreviewCount != 2 {
		t.Fatalf("unexpected test connection result: res=%+v err=%v", testRes, err)
	}

	// 2. 新增配置（带自定义标签映射）
	summary, err := mgr.Upsert(SourceUpsertInput{
		Name:    "Example GitLab",
		Kind:    core.TaskSourceGitLab,
		BaseURL: srv.URL,
		Token:   secretToken,
		Mapping: core.TaskBoardMappingConfig{
			StatusLabels: core.TaskStatusLabelMap{
				InProgress: []string{"coding"},
				Blocked:    []string{"qa-hold"},
			},
			PriorityLabels: core.TaskPriorityLabelMap{
				P0: []string{"fire"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Upsert source failed: %v", err)
	}
	if !summary.HasToken || len(savedConfigs) != 1 || savedConfigs[0].Token != secretToken {
		t.Fatalf("token persistence check failed: summary=%+v saved=%d", summary, len(savedConfigs))
	}

	// 校验对外脱敏 JSON 绝不包含明文 Token
	rawJSON, _ := json.Marshal(mgr.List())
	if strings.Contains(string(rawJSON), secretToken) {
		t.Fatalf("redacted List() JSON leaked secret token: %s", string(rawJSON))
	}

	// 3. 编辑名称时留空 Token 应自动保留原 Token
	updatedSummary, err := mgr.Upsert(SourceUpsertInput{
		ID:      summary.ID,
		Name:    "Example GitLab Renamed",
		Kind:    core.TaskSourceGitLab,
		BaseURL: srv.URL,
		Mapping: summary.Mapping,
	})
	if err != nil || !updatedSummary.HasToken || savedConfigs[0].Token != secretToken {
		t.Fatalf("editing without token should preserve existing token: err=%v summary=%+v", err, updatedSummary)
	}

	// 4. 首次全量同步
	syncRes, err := mgr.SyncOne(context.Background(), summary.ID, false)
	if err != nil {
		t.Fatalf("first SyncOne failed: %v", err)
	}
	// 应去重合并出 4 条任务（1001, 1002, 1004 活跃 + 1003 已关闭归档）
	if syncRes.Result.TasksUpserted != 4 {
		t.Fatalf("expected 4 deduplicated tasks upserted, got %+v", syncRes.Result)
	}
	if notesCalls.Load() != 1 {
		t.Fatalf("expected 1 notes API call for issue #42, got %d", notesCalls.Load())
	}

	// 校验自定义标签映射与正文/评论文档投影
	allActive := false
	activeList, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Archived: &allActive})
	if err != nil || activeList.Total != 3 {
		t.Fatalf("expected 3 active gitlab issues, got total=%d err=%v", activeList.Total, err)
	}
	var issue42 *workspace.TaskNode
	for _, tk := range activeList.Tasks {
		if tk.ExternalID == "team/app#42" {
			issue42 = tk
			break
		}
	}
	if issue42 == nil {
		t.Fatalf("expected team/app#42 in active tasks")
	}
	if issue42.Status != "in_progress" || issue42.Priority != "P0" || issue42.Milestone != "v2.0" {
		t.Fatalf("custom mapping mismatch on issue #42: %+v", issue42)
	}
	if len(issue42.Docs) != 2 {
		t.Fatalf("expected issue.md + comments.md docs, got %v", issue42.Docs)
	}

	issueDoc, err := wsReg.ReadDocument(summary.WorkspaceID, "task", issue42.Docs[0])
	if err != nil || !strings.Contains(issueDoc.Content, "首次同步正文") {
		t.Fatalf("unexpected issue.md content: doc=%+v err=%v", issueDoc, err)
	}
	commentsDoc, err := wsReg.ReadDocument(summary.WorkspaceID, "task", issue42.Docs[1])
	if err != nil || !strings.Contains(commentsDoc.Content, "深色模式下必现") || strings.Contains(commentsDoc.Content, "added ~bug label") {
		t.Fatalf("comments.md should include human note and exclude system note: doc=%+v err=%v", commentsDoc, err)
	}

	// 5. 第二次增量同步（使用 updated_after）：验证 #42 状态因 qa-hold 变为 blocked 且标题更新
	fixedNow = fixedNow.Add(5 * time.Minute)
	incRes, err := mgr.SyncOne(context.Background(), summary.ID, false)
	if err != nil {
		t.Fatalf("incremental SyncOne failed: %v", err)
	}
	if !sawUpdatedAfter.Load() {
		t.Fatalf("expected incremental sync to pass updated_after query parameter")
	}
	if incRes.Result.TasksUpserted != 1 {
		t.Fatalf("expected 1 updated task in incremental sync, got %+v", incRes.Result)
	}
	afterList, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Query: "team/app#42"})
	if err != nil || afterList.Total != 1 || afterList.Tasks[0].Status != "blocked" {
		t.Fatalf("expected issue #42 status updated to blocked, got %+v err=%v", afterList, err)
	}

	// 6. 清理已关闭任务（prune_closed）应仅移除归档任务 #39，保留 3 条活跃任务
	cleanRes, err := mgr.Clean(context.Background(), summary.ID, CleanSourceInput{Mode: "prune_closed"})
	if err != nil {
		t.Fatalf("Clean(prune_closed) failed: %v", err)
	}
	if cleanRes.TasksDeleted != 1 {
		t.Fatalf("expected 1 archived task pruned, got %+v", cleanRes)
	}
	onlyArch := true
	archAfter, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Archived: &onlyArch})
	if err != nil || archAfter.Total != 0 {
		t.Fatalf("expected 0 archived tasks after prune, got total=%d err=%v", archAfter.Total, err)
	}

	// 7. 清空全部投影并触发全量重同步
	clearRes, err := mgr.Clean(context.Background(), summary.ID, CleanSourceInput{Mode: "clear_all", Resync: true})
	if err != nil || clearRes.SyncResult == nil || clearRes.SyncResult.Result.TasksUpserted != 4 {
		t.Fatalf("Clean(clear_all, resync) failed: res=%+v err=%v", clearRes, err)
	}

	// 8. scope=all 未指定项目或群组时必须被护栏拦截
	if _, err := mgr.Upsert(SourceUpsertInput{
		Name:    "Unsafe All Scope",
		Kind:    core.TaskSourceGitLab,
		BaseURL: srv.URL,
		Token:   secretToken,
		Scopes:  []string{"all"},
	}); err == nil {
		t.Fatalf("expected scope=all without project_ids/group_ids to be rejected")
	}

	// 9. 删除数据源应清理工作区投影
	if err := mgr.Delete(summary.ID); err != nil {
		t.Fatalf("Delete source failed: %v", err)
	}
	if wsReg.Count() != 0 {
		t.Fatalf("expected workspace projection deleted after removing source, got count=%d", wsReg.Count())
	}
}

func TestGitLabProviderErrorHandlingAndNoTokenLeak(t *testing.T) {
	const secretToken = "glpat-do-not-leak-me"

	for _, tc := range []struct {
		name       string
		statusCode int
		wantSubstr string
	}{
		{"unauthorized", http.StatusUnauthorized, "401"},
		{"rate_limited", http.StatusTooManyRequests, "429"},
		{"server_error", http.StatusInternalServerError, "500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(`{"error":"mock failure"}`))
			}))
			defer srv.Close()

			p := NewGitLabProvider(GitLabProviderOptions{DisableRetries: true})
			res, err := p.TestConnection(context.Background(), core.TaskSourceConfig{
				ID:      "gl-err",
				Name:    "Broken GitLab",
				Kind:    core.TaskSourceGitLab,
				BaseURL: srv.URL,
				Token:   secretToken,
			})
			if err == nil || res.OK {
				t.Fatalf("expected error for HTTP %d, got res=%+v err=%v", tc.statusCode, res, err)
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantSubstr, err.Error())
			}
			if strings.Contains(err.Error(), secretToken) || strings.Contains(res.Message, secretToken) {
				t.Fatalf("error output leaked secret token!")
			}
		})
	}
}

func TestSummarizeDescriptionStripsHTMLCommentsAndTags(t *testing.T) {
	raw := "<!-- sync:start:v1 -->\n\n> **当前状态**：待处理\n\n<details>\n<summary>修改状态</summary>\n<!-- sync:list -->\n- [ ] 处理中\n</details>"
	got := summarizeDescription(raw, 120)
	if strings.Contains(got, "<!--") || strings.Contains(got, "<details>") || strings.Contains(got, "<summary>") {
		t.Fatalf("expected HTML comments and tags stripped from summary, got %q", got)
	}
	if !strings.Contains(got, "当前状态") {
		t.Fatalf("expected summary to retain readable text, got %q", got)
	}
}
