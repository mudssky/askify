package tasksource

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func TestGitHubProviderSyncLinkPaginationPRFilterCommentsAndIncremental(t *testing.T) {
	const secretToken = "ghp_secret_token_never_leak_98765"

	var sawSince atomic.Bool
	var commentsHits atomic.Int32
	var srvURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")

		// WithEnterpriseURLs mounts REST v3 under /api/v3/
		path := strings.TrimPrefix(r.URL.Path, "/api/v3")
		switch path {
		case "/user":
			_, _ = w.Write([]byte(`{"id":42,"login":"octodev","name":"Octo Dev"}`))
			return

		case "/issues":
			q := r.URL.Query()
			filter := q.Get("filter")
			state := q.Get("state")
			page := q.Get("page")
			since := q.Get("since")
			if since != "" {
				sawSince.Store(true)
			}

			// Incremental pass
			if state == "all" && since != "" {
				if filter == "assigned" && (page == "" || page == "1") {
					_, _ = w.Write([]byte(`[
						{
							"id":9001,"number":101,"title":"支持 GitHub Issues（已阻塞）",
							"body":"等待 API 权限","state":"open","comments":1,
							"html_url":"https://github.com/acme/bench/issues/101",
							"repository":{"full_name":"acme/bench"},
							"user":{"login":"maintainer"},
							"assignees":[{"login":"octodev"}],
							"labels":[{"name":"blocked"},{"name":"p0"}],
							"created_at":"2026-12-18T08:00:00Z",
							"updated_at":"2026-12-20T14:00:00Z"
						}
					]`))
					return
				}
				_, _ = w.Write([]byte(`[]`))
				return
			}

			// Open issues with Link pagination + PR entry to verify IsPullRequest() filtering
			if state == "open" {
				if filter == "assigned" {
					if page == "" || page == "1" {
						// TestConnection uses per_page=30 and shouldn't loop; Sync uses pageSize=1 and follows Link
						if q.Get("per_page") == "1" {
							w.Header().Set("Link", fmt.Sprintf(`<%s/api/v3/issues?filter=assigned&state=open&per_page=1&page=2>; rel="next"`, srvURL))
						}
						_, _ = w.Write([]byte(`[
							{
								"id":9001,"number":101,"title":"支持 GitHub Issues",
								"body":"正文描述内容","state":"open","comments":1,
								"html_url":"https://github.com/acme/bench/issues/101",
								"repository":{"full_name":"acme/bench"},
								"user":{"login":"maintainer"},
								"assignees":[{"login":"octodev"}],
								"labels":[{"name":"in-progress"},{"name":"P1"}],
								"milestone":{"title":"M2"},
								"created_at":"2026-12-18T08:00:00Z",
								"updated_at":"2026-12-20T09:00:00Z"
							},
							{
								"id":9999,"number":200,"title":"PR should be ignored",
								"state":"open",
								"html_url":"https://github.com/acme/bench/pull/200",
								"pull_request":{"url":"https://api.github.com/repos/acme/bench/pulls/200"},
								"repository":{"full_name":"acme/bench"}
							}
						]`))
						return
					}
					if page == "2" {
						_, _ = w.Write([]byte(`[
							{
								"id":9002,"number":102,"title":"分页第二页 Issue",
								"body":"第二页正文","state":"open","comments":0,
								"html_url":"https://github.com/acme/bench/issues/102",
								"repository":{"full_name":"acme/bench"},
								"user":{"login":"octodev"},
								"assignees":[{"login":"octodev"}],
								"labels":[{"name":"todo"}],
								"created_at":"2026-12-19T08:00:00Z",
								"updated_at":"2026-12-20T08:30:00Z"
							}
						]`))
						return
					}
				}
				if filter == "created" && (page == "" || page == "1") {
					// Overlaps with #101 (older) + unique #103
					_, _ = w.Write([]byte(`[
						{
							"id":9001,"number":101,"title":"支持 GitHub Issues（旧）",
							"state":"open","comments":1,
							"html_url":"https://github.com/acme/bench/issues/101",
							"repository":{"full_name":"acme/bench"},
							"created_at":"2026-12-18T08:00:00Z",
							"updated_at":"2026-12-19T01:00:00Z"
						},
						{
							"id":9003,"number":103,"title":"我创建的纯 Issue",
							"body":"创建于另一仓库","state":"open","comments":0,
							"html_url":"https://github.com/acme/docs/issues/103",
							"repository_url":"https://api.github.com/repos/acme/docs",
							"user":{"login":"octodev"},
							"created_at":"2026-12-19T12:00:00Z",
							"updated_at":"2026-12-20T07:00:00Z"
						}
					]`))
					return
				}
			}

			// Closed pass
			if state == "closed" && filter == "assigned" && (page == "" || page == "1") {
				_, _ = w.Write([]byte(`[
					{
						"id":9004,"number":88,"title":"已关闭历史 Issue",
						"body":"已解决","state":"closed","comments":0,
						"html_url":"https://github.com/acme/bench/issues/88",
						"repository":{"full_name":"acme/bench"},
						"user":{"login":"octodev"},
						"assignees":[{"login":"octodev"}],
						"created_at":"2026-12-10T08:00:00Z",
						"updated_at":"2026-12-16T08:00:00Z",
						"closed_at":"2026-12-16T08:00:00Z"
					}
				]`))
				return
			}

			_, _ = w.Write([]byte(`[]`))
			return

		case "/repos/acme/bench/issues/101/comments":
			commentsHits.Add(1)
			_, _ = w.Write([]byte(`[
				{"id":801,"body":"LGTM，请补充限流测试","user":{"login":"reviewer"},"created_at":"2026-12-20T09:15:00Z"}
			]`))
			return

		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	wsReg := workspace.NewRegistry(nil)
	defer wsReg.Close()

	fixedNow := time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)
	provider := NewGitHubProvider(GitHubProviderOptions{PageSize: 1})
	mgr := NewManager(ManagerOptions{
		Workspaces: wsReg,
		Providers:  []Provider{provider},
		Now:        func() time.Time { return fixedNow },
	})

	// 1. TestConnection filters out PR #200 in preview count
	testRes, err := mgr.TestConnection(context.Background(), SourceUpsertInput{
		Name:    "GitHub Enterprise",
		Kind:    core.TaskSourceGitHub,
		BaseURL: srv.URL,
		Token:   secretToken,
	})
	if err != nil || !testRes.OK || testRes.Username != "octodev" || testRes.PreviewCount != 1 {
		t.Fatalf("unexpected GitHub TestConnection: res=%+v err=%v", testRes, err)
	}

	// 2. Upsert & redact token
	summary, err := mgr.Upsert(SourceUpsertInput{
		Name:    "GitHub Enterprise",
		Kind:    core.TaskSourceGitHub,
		BaseURL: srv.URL,
		Token:   secretToken,
	})
	if err != nil {
		t.Fatalf("Upsert github source: %v", err)
	}
	rawJSON, _ := json.Marshal(summary)
	if strings.Contains(string(rawJSON), secretToken) {
		t.Fatalf("summary leaked plaintext github token")
	}

	// 3. Full sync: 3 open (#101, #102 from page 2, #103 from created) + 1 closed (#88), PR #200 excluded
	res, err := mgr.SyncOne(context.Background(), summary.ID, true)
	if err != nil {
		t.Fatalf("SyncOne full github failed: %v", err)
	}
	if res.Result.TasksUpserted != 4 {
		t.Fatalf("expected 4 pure github issues (3 open + 1 closed), got %+v", res.Result)
	}

	ov, err := wsReg.Overview(summary.WorkspaceID, 90)
	if err != nil {
		t.Fatalf("Overview: %v", err)
	}
	if ov.Workspace.Kind != workspace.FrameworkGitHub {
		t.Fatalf("expected workspace kind github, got %q", ov.Workspace.Kind)
	}
	if ov.TaskStats.Active != 3 || ov.TaskStats.Archived != 1 {
		t.Fatalf("expected 3 active + 1 archived, got %+v", ov.TaskStats)
	}

	// Verify #101 docs & #103 repo extraction from repository_url
	listed101, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Query: "acme/bench#101"})
	if err != nil || listed101.Total != 1 {
		t.Fatalf("ListTasks acme/bench#101: total=%d err=%v", listed101.Total, err)
	}
	t101 := listed101.Tasks[0]
	if t101.SourceKind != "github" || t101.Status != "in_progress" || t101.Priority != "P1" || len(t101.Docs) != 2 {
		t.Fatalf("unexpected task101: %+v", t101)
	}
	commentsDoc, err := wsReg.ReadDocument(summary.WorkspaceID, "task", t101.Docs[1])
	if err != nil || !strings.Contains(commentsDoc.Content, "LGTM，请补充限流测试") {
		t.Fatalf("ReadDoc comments.md failed: err=%v doc=%+v", err, commentsDoc)
	}
	if commentsHits.Load() != 1 {
		t.Fatalf("expected 1 comment request, got %d", commentsHits.Load())
	}

	listed103, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Repos: []string{"acme/docs"}})
	if err != nil || listed103.Total != 1 || listed103.Tasks[0].ExternalID != "acme/docs#103" {
		t.Fatalf("expected repo filter acme/docs to match #103, got total=%d tasks=%+v err=%v", listed103.Total, listed103.Tasks, err)
	}

	// 4. Incremental sync
	fixedNow = fixedNow.Add(15 * time.Minute)
	incRes, err := mgr.SyncOne(context.Background(), summary.ID, false)
	if err != nil {
		t.Fatalf("incremental SyncOne github failed: %v", err)
	}
	if !sawSince.Load() || incRes.Result.TasksUpserted != 1 {
		t.Fatalf("expected incremental since sync to update 1 issue, sawSince=%v res=%+v", sawSince.Load(), incRes.Result)
	}
	afterList, err := wsReg.ListTasks(summary.WorkspaceID, workspace.TaskFilter{Query: "acme/bench#101"})
	if err != nil || afterList.Total != 1 || afterList.Tasks[0].Status != "blocked" || afterList.Tasks[0].Priority != "P0" {
		t.Fatalf("expected #101 updated to blocked/P0, got %+v err=%v", afterList.Tasks, err)
	}
}

func TestGitHubProviderRateLimitAndRepoScoped(t *testing.T) {
	const secretToken = "ghp_ultra_secret_token_000"

	// Rate limit (403 with X-RateLimit-Remaining: 0)
	t.Run("rate_limit", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-RateLimit-Limit", "5000")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(10*time.Minute).Unix(), 10))
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"API rate limit exceeded for ` + secretToken + `"}`))
		}))
		defer srv.Close()

		p := NewGitHubProvider()
		res, err := p.TestConnection(context.Background(), core.TaskSourceConfig{
			ID:      "gh-rl",
			Name:    "Rate Limited GH",
			Kind:    core.TaskSourceGitHub,
			BaseURL: srv.URL,
			Token:   secretToken,
		})
		if err == nil || res.OK {
			t.Fatalf("expected rate limit error, got res=%+v err=%v", res, err)
		}
		if !strings.Contains(res.Message, "速率限制") && !strings.Contains(res.Message, "403") {
			t.Fatalf("expected rate limit diagnostic, got %q", res.Message)
		}
		if strings.Contains(res.Message, secretToken) || strings.Contains(err.Error(), secretToken) {
			t.Fatalf("rate limit error leaked token: %q", res.Message)
		}
	})

	// Unauthorized (401)
	t.Run("unauthorized", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
		}))
		defer srv.Close()

		p := NewGitHubProvider()
		res, err := p.TestConnection(context.Background(), core.TaskSourceConfig{
			ID:      "gh-401",
			Name:    "Bad GH",
			Kind:    core.TaskSourceGitHub,
			BaseURL: srv.URL,
			Token:   secretToken,
		})
		if err == nil || res.OK || !strings.Contains(res.Message, "401") {
			t.Fatalf("expected 401 diagnostic, got res=%+v err=%v", res, err)
		}
	})

	// Repo-scoped fetch + Default SupportedKinds check
	t.Run("repo_scoped_and_supported_kinds", func(t *testing.T) {
		var hitRepo atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			path := strings.TrimPrefix(r.URL.Path, "/api/v3")
			switch path {
			case "/user":
				_, _ = w.Write([]byte(`{"id":1,"login":"octodev"}`))
			case "/repos/org/tool/issues":
				hitRepo.Store(true)
				if r.URL.Query().Get("state") == "open" {
					_, _ = w.Write([]byte(`[
						{"id":501,"number":7,"title":"Repo Issue","state":"open","html_url":"https://github.com/org/tool/issues/7","created_at":"2026-12-20T01:00:00Z","updated_at":"2026-12-20T02:00:00Z"},
						{"id":502,"number":8,"title":"Repo PR","state":"open","html_url":"https://github.com/org/tool/pull/8","pull_request":{"url":"https://api.github.com/repos/org/tool/pulls/8"}}
					]`))
					return
				}
				_, _ = w.Write([]byte(`[]`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		defaultMgr := NewManager(ManagerOptions{})
		kinds := defaultMgr.SupportedKinds()
		if len(kinds) != 3 || kinds[0] != core.TaskSourceGitLab || kinds[1] != core.TaskSourceGitea || kinds[2] != core.TaskSourceGitHub {
			t.Fatalf("expected default manager to register gitlab/gitea/github, got %+v", kinds)
		}

		p := NewGitHubProvider()
		payload, err := p.Sync(context.Background(), core.TaskSourceConfig{
			ID:         "gh-repo",
			Name:       "Org Tool",
			Kind:       core.TaskSourceGitHub,
			BaseURL:    srv.URL,
			Token:      secretToken,
			Scopes:     []string{"all"},
			ProjectIDs: []string{"org/tool"},
		}, SyncCursor{Now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatalf("repo-scoped github Sync failed: %v", err)
		}
		if !hitRepo.Load() || len(payload.UpsertTasks) != 1 || payload.UpsertTasks[0].Task.ExternalID != "org/tool#7" {
			t.Fatalf("expected 1 pure repo issue org/tool#7, hit=%v tasks=%+v", hitRepo.Load(), payload.UpsertTasks)
		}
	})

	// Global Search.Issues supplement for issues opened in external public repositories
	t.Run("search_external_public_repos_and_dedup", func(t *testing.T) {
		q := buildGitHubSearchQuery("created_by_me", "octodev", "open", []string{"bug", "p1"}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
		if !strings.Contains(q, "is:issue") || !strings.Contains(q, "author:octodev") || !strings.Contains(q, "is:open") ||
			!strings.Contains(q, `label:"bug"`) || !strings.Contains(q, "updated:>=2026-12-01T00:00:00Z") {
			t.Fatalf("unexpected search query: %q", q)
		}

		var sawSearch atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			path := strings.TrimPrefix(r.URL.Path, "/api/v3")
			switch path {
			case "/user":
				_, _ = w.Write([]byte(`{"id":42,"login":"octodev"}`))
			case "/issues":
				_, _ = w.Write([]byte(`[]`))
			case "/search/issues":
				sawSearch.Store(true)
				qParam := r.URL.Query().Get("q")
				if strings.Contains(qParam, "author:octodev") && strings.Contains(qParam, "is:open") {
					_, _ = w.Write([]byte(`{
						"total_count": 2,
						"incomplete_results": false,
						"items": [
							{
								"id": 7701,
								"number": 595,
								"title": "External OSS Issue",
								"body": "Submitted to external repo",
								"state": "open",
								"comments": 0,
								"html_url": "https://github.com/external-org/oss-tool/issues/595",
								"repository_url": "https://api.github.com/repos/external-org/oss-tool",
								"user": {"login": "octodev"},
								"labels": [{"name": "bug"}],
								"created_at": "2026-12-10T08:00:00Z",
								"updated_at": "2026-12-20T09:00:00Z"
							},
							{
								"id": 7702,
								"number": 12,
								"title": "External PR ignored",
								"state": "open",
								"html_url": "https://github.com/external-org/oss-tool/pull/12",
								"pull_request": {"url": "https://api.github.com/repos/external-org/oss-tool/pulls/12"}
							}
						]
					}`))
					return
				}
				_, _ = w.Write([]byte(`{"total_count":0,"incomplete_results":false,"items":[]}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		p := NewGitHubProvider()
		testRes, err := p.TestConnection(context.Background(), core.TaskSourceConfig{
			ID:      "gh-pub",
			Name:    "GitHub Public",
			Kind:    core.TaskSourceGitHub,
			BaseURL: srv.URL,
			Token:   secretToken,
			Scopes:  []string{"created_by_me"},
		})
		if err != nil || !testRes.OK || testRes.PreviewCount != 2 {
			t.Fatalf("expected TestConnection fallback to Search total_count=2, got res=%+v err=%v", testRes, err)
		}

		payload, err := p.Sync(context.Background(), core.TaskSourceConfig{
			ID:      "gh-pub",
			Name:    "GitHub Public",
			Kind:    core.TaskSourceGitHub,
			BaseURL: srv.URL,
			Token:   secretToken,
			Scopes:  []string{"assigned_to_me", "created_by_me"},
		}, SyncCursor{Now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatalf("Sync with Search.Issues failed: %v", err)
		}
		if !sawSearch.Load() || len(payload.UpsertTasks) != 1 {
			t.Fatalf("expected 1 external public issue from Search.Issues, sawSearch=%v tasks=%+v", sawSearch.Load(), payload.UpsertTasks)
		}
		got := payload.UpsertTasks[0].Task
		if got.ExternalID != "external-org/oss-tool#595" || len(got.Repos) != 1 || got.Repos[0] != "external-org/oss-tool" {
			t.Fatalf("unexpected external issue metadata: %+v", got)
		}
	})
}
