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

func TestGiteaProviderSyncDedupPaginationCommentsAndIncremental(t *testing.T) {
	const secretToken = "gt-secret-token-never-leak-12345"

	var sawSince atomic.Bool
	var commentsHits atomic.Int32
	var issue10Updated atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "token "+secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")

		switch r.URL.Path {
		case "/api/v1/user":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice","full_name":"Alice Dev"}`))
			return

		case "/api/v1/repos/issues/search":
			q := r.URL.Query()
			state := q.Get("state")
			page := q.Get("page")
			assignedBy := q.Get("assigned_by")
			createdBy := q.Get("created_by")
			since := q.Get("since")
			if since != "" {
				sawSince.Store(true)
			}

			// TestConnection preview check
			if q.Get("limit") == "20" && state == "open" {
				w.Header().Set("X-Total-Count", "2")
				_, _ = w.Write([]byte(`[
					{"id":101,"number":10,"title":"Issue 10","state":"open","html_url":"https://gitea.example.com/team/app/issues/10","repository":{"id":7,"owner":"team","name":"app","full_name":"team/app"}}
				]`))
				return
			}

			// Incremental sync pass (state=all + since)
			if state == "all" && since != "" {
				if assignedBy == "alice" && page == "1" {
					issue10Updated.Store(true)
					_, _ = w.Write([]byte(`[
						{
							"id":101,"number":10,"title":"修复 Gitea 同步任务（已阻塞）",
							"body":"等待上游修复","state":"open","comments":1,
							"html_url":"https://gitea.example.com/team/app/issues/10",
							"user":{"login":"bob"},
							"assignees":[{"login":"alice"}],
							"labels":[{"name":"blocked"},{"name":"urgent"}],
							"created_at":"2026-12-18T08:00:00Z",
							"updated_at":"2026-12-20T12:00:00Z",
							"repository":{"id":7,"owner":"team","name":"app","full_name":"team/app"}
						}
					]`))
					return
				}
				_, _ = w.Write([]byte(`[]`))
				return
			}

			// Full sync: open issues with 2-page pagination (PageSize=1 in test)
			if state == "open" {
				if assignedBy == "alice" {
					if page == "1" {
						_, _ = w.Write([]byte(`[
							{
								"id":101,"number":10,"title":"修复 Gitea 同步任务",
								"body":"<!-- hidden -->正文描述第一行\n\n详情内容","state":"open","comments":1,
								"html_url":"https://gitea.example.com/team/app/issues/10",
								"user":{"login":"bob"},
								"assignees":[{"login":"alice"}],
								"labels":[{"name":"in-progress"},{"name":"P1"}],
								"milestone":{"title":"v1.2"},
								"created_at":"2026-12-18T08:00:00Z",
								"updated_at":"2026-12-20T09:00:00Z",
								"repository":{"id":7,"owner":"team","name":"app","full_name":"team/app"}
							}
						]`))
						return
					}
					if page == "2" {
						// Include a PR entry to ensure belt-and-suspenders PR filtering skips it
						_, _ = w.Write([]byte(`[
							{
								"id":199,"number":99,"title":"Draft PR should be skipped",
								"state":"open","pull_request":{"merged":false},
								"html_url":"https://gitea.example.com/team/app/pulls/99",
								"repository":{"id":7,"owner":"team","name":"app","full_name":"team/app"}
							}
						]`))
						return
					}
					_, _ = w.Write([]byte(`[]`))
					return
				}
				if createdBy == "alice" {
					if page == "1" {
						// #10 overlaps with assigned_to_me (older snapshot, should dedup cleanly); #11 is unique
						_, _ = w.Write([]byte(`[
							{
								"id":101,"number":10,"title":"修复 Gitea 同步任务（旧）",
								"state":"open","comments":1,
								"html_url":"https://gitea.example.com/team/app/issues/10",
								"created_at":"2026-12-18T08:00:00Z",
								"updated_at":"2026-12-19T09:00:00Z",
								"repository":{"id":7,"owner":"team","name":"app","full_name":"team/app"}
							}
						]`))
						return
					}
					if page == "2" {
						_, _ = w.Write([]byte(`[
							{
								"id":102,"number":11,"title":"新增 Forgejo 看板指标",
								"body":"需要展示评论数","state":"open","comments":0,
								"html_url":"https://gitea.example.com/team/web/issues/11",
								"user":{"login":"alice"},
								"labels":[{"name":"todo"}],
								"created_at":"2026-12-19T10:00:00Z",
								"updated_at":"2026-12-20T08:00:00Z",
								"repository":{"id":8,"owner":"team","name":"web","full_name":"team/web"}
							}
						]`))
						return
					}
					_, _ = w.Write([]byte(`[]`))
					return
				}
			}

			// Closed issues pass
			if state == "closed" && assignedBy == "alice" && page == "1" {
				_, _ = w.Write([]byte(`[
					{
						"id":103,"number":12,"title":"已完成历史工单",
						"body":"已关闭","state":"closed","comments":0,
						"html_url":"https://gitea.example.com/team/app/issues/12",
						"user":{"login":"alice"},
						"assignees":[{"login":"alice"}],
						"created_at":"2026-12-10T08:00:00Z",
						"updated_at":"2026-12-15T10:00:00Z",
						"closed_at":"2026-12-15T10:00:00Z",
						"repository":{"id":7,"owner":"team","name":"app","full_name":"team/app"}
					}
				]`))
				return
			}

			_, _ = w.Write([]byte(`[]`))
			return

		case "/api/v1/repos/team/app/issues/10/comments":
			commentsHits.Add(1)
			if r.URL.Query().Get("page") == "2" {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_, _ = w.Write([]byte(`[
				{"id":501,"body":"已复现该问题","user":{"login":"bob"},"created_at":"2026-12-20T09:10:00Z"},
				{"id":502,"body":"准备提交修复","user":{"login":"alice"},"created_at":"2026-12-20T09:20:00Z"}
			]`))
			return

		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
		}
	}))
	defer srv.Close()

	wsReg := workspace.NewRegistry(nil)
	defer wsReg.Close()

	fixedNow := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	provider := NewGiteaProvider(GiteaProviderOptions{PageSize: 1})
	mgr := NewManager(ManagerOptions{
		Workspaces: wsReg,
		Providers:  []Provider{provider},
		Now:        func() time.Time { return fixedNow },
	})

	// 1. TestConnection
	testRes, err := mgr.TestConnection(context.Background(), SourceUpsertInput{
		Name:    "Self-hosted Gitea",
		Kind:    core.TaskSourceGitea,
		BaseURL: srv.URL,
		Token:   secretToken,
	})
	if err != nil || !testRes.OK || testRes.Username != "alice" || testRes.PreviewCount != 2 {
		t.Fatalf("unexpected Gitea TestConnection: res=%+v err=%v", testRes, err)
	}

	// 2. Upsert and check supported kinds & redacted token
	summary, err := mgr.Upsert(SourceUpsertInput{
		Name:    "Self-hosted Gitea",
		Kind:    core.TaskSourceGitea,
		BaseURL: srv.URL,
		Token:   secretToken,
		Mapping: core.TaskBoardMappingConfig{
			StatusLabels: core.TaskStatusLabelMap{
				Blocked: []string{"blocked"},
			},
			PriorityLabels: core.TaskPriorityLabelMap{
				P0: []string{"urgent"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Upsert gitea source: %v", err)
	}
	rawJSON, _ := json.Marshal(summary)
	if strings.Contains(string(rawJSON), secretToken) {
		t.Fatalf("summary leaked plaintext gitea token")
	}

	// 3. Full sync: 2 active (#10, #11) + 1 archived (#12), PR #99 filtered out
	res, err := mgr.SyncOne(context.Background(), summary.ID, true)
	if err != nil {
		t.Fatalf("SyncOne full gitea failed: %v", err)
	}
	if res.Result.TasksUpserted != 3 {
		t.Fatalf("expected 3 upserted gitea tasks (2 open + 1 closed, PR skipped), got %+v", res.Result)
	}

	ov, err := wsReg.Overview(summary.WorkspaceID, 90)
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if ov.Workspace.Kind != workspace.FrameworkGitea {
		t.Fatalf("expected workspace kind gitea, got %q", ov.Workspace.Kind)
	}
	if ov.TaskStats.Active != 2 || ov.TaskStats.Archived != 1 {
		t.Fatalf("expected 2 active + 1 archived, got %+v", ov.TaskStats)
	}

	// Verify issue.md and comments.md projected for team/app#10
	listed, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Query: "team/app#10"})
	if err != nil || listed.Total != 1 {
		t.Fatalf("ListTasks team/app#10: total=%d err=%v", listed.Total, err)
	}
	task10 := listed.Tasks[0]
	if task10.SourceKind != "gitea" || task10.Status != "in_progress" || task10.Priority != "P1" {
		t.Fatalf("unexpected task10 mapping: %+v", task10)
	}
	if len(task10.Repos) != 1 || task10.Repos[0] != "team/app" {
		t.Fatalf("expected repo team/app, got %+v", task10.Repos)
	}
	if strings.Contains(task10.Description, "<!--") {
		t.Fatalf("expected HTML comments stripped from summary, got %q", task10.Description)
	}
	if len(task10.Docs) != 2 {
		t.Fatalf("expected issue.md + comments.md, got %+v", task10.Docs)
	}
	commentsDoc, err := wsReg.ReadDocument(summary.WorkspaceID, "task", task10.Docs[1])
	if err != nil || !strings.Contains(commentsDoc.Content, "已复现该问题") || !strings.Contains(commentsDoc.Content, "准备提交修复") {
		t.Fatalf("ReadDoc comments.md failed: err=%v doc=%+v", err, commentsDoc)
	}
	if commentsHits.Load() != 2 {
		t.Fatalf("expected 2 comment pages fetched (page 1 + empty page 2), got %d", commentsHits.Load())
	}

	// 4. Incremental sync (passes since, updates #10 to blocked + P0)
	fixedNow = fixedNow.Add(10 * time.Minute)
	incRes, err := mgr.SyncOne(context.Background(), summary.ID, false)
	if err != nil {
		t.Fatalf("incremental SyncOne failed: %v", err)
	}
	if !sawSince.Load() || !issue10Updated.Load() {
		t.Fatalf("expected incremental sync to pass since and fetch updated #10")
	}
	if incRes.Result.TasksUpserted != 1 {
		t.Fatalf("expected 1 updated task in incremental sync, got %+v", incRes.Result)
	}
	afterList, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Query: "team/app#10"})
	if err != nil || afterList.Total != 1 || afterList.Tasks[0].Status != "blocked" || afterList.Tasks[0].Priority != "P0" {
		t.Fatalf("expected #10 updated to blocked/P0, got %+v err=%v", afterList.Tasks, err)
	}
}

func TestGiteaProviderRepoScopedAndErrorRedaction(t *testing.T) {
	const secretToken = "gt-ultra-secret-999"

	for _, tc := range []struct {
		name       string
		statusCode int
		wantSubstr string
	}{
		{"unauthorized", http.StatusUnauthorized, "401"},
		{"forbidden", http.StatusForbidden, "403"},
		{"rate_limited", http.StatusTooManyRequests, "429"},
		{"server_error", http.StatusInternalServerError, "500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(`{"message":"error with ` + secretToken + `"}`))
			}))
			defer srv.Close()

			p := NewGiteaProvider()
			res, err := p.TestConnection(context.Background(), core.TaskSourceConfig{
				ID:      "gt-err",
				Name:    "Broken Gitea",
				Kind:    core.TaskSourceGitea,
				BaseURL: srv.URL,
				Token:   secretToken,
			})
			if err == nil || res.OK {
				t.Fatalf("expected failure for HTTP %d, got res=%+v err=%v", tc.statusCode, res, err)
			}
			if !strings.Contains(res.Message, tc.wantSubstr) {
				t.Fatalf("expected %q in error message, got %q", tc.wantSubstr, res.Message)
			}
			if strings.Contains(res.Message, secretToken) || strings.Contains(err.Error(), secretToken) {
				t.Fatalf("error message leaked token: %q", res.Message)
			}
		})
	}

	// Repo-scoped fetch via /api/v1/repos/acme/demo/issues
	var hitRepoEndpoint atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/user":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice"}`))
		case "/api/v1/repos/acme/demo/issues":
			hitRepoEndpoint.Store(true)
			if r.URL.Query().Get("state") == "open" {
				_, _ = w.Write([]byte(`[{"id":701,"number":5,"title":"Scoped Repo Issue","state":"open","html_url":"https://gitea.example.com/acme/demo/issues/5","created_at":"2026-12-20T01:00:00Z","updated_at":"2026-12-20T02:00:00Z"}]`))
				return
			}
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := NewGiteaProvider()
	payload, err := p.Sync(context.Background(), core.TaskSourceConfig{
		ID:         "gt-repo",
		Name:       "Acme Repo",
		Kind:       core.TaskSourceGitea,
		BaseURL:    srv.URL,
		Token:      secretToken,
		Scopes:     []string{"all"},
		ProjectIDs: []string{"acme/demo"},
	}, SyncCursor{Now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("repo-scoped Sync failed: %v", err)
	}
	if !hitRepoEndpoint.Load() || len(payload.UpsertTasks) != 1 {
		t.Fatalf("expected 1 repo-scoped task, hit=%v tasks=%+v", hitRepoEndpoint.Load(), payload.UpsertTasks)
	}
	if payload.UpsertTasks[0].Task.ExternalID != "acme/demo#5" {
		t.Fatalf("expected external_id acme/demo#5, got %q", payload.UpsertTasks[0].Task.ExternalID)
	}
}
