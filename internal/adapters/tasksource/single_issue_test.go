package tasksource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func TestSingleIssueRefreshAcrossProviders(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

	t.Run("gitlab", func(t *testing.T) {
		var hitGetIssue, hitNotes, hitList bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v4/issues":
				hitList = true
				_, _ = w.Write([]byte(`[]`))
			case "/api/v4/projects/team/app/issues/641":
				hitGetIssue = true
				_, _ = w.Write([]byte(`{
					"id": 9641,
					"iid": 641,
					"project_id": 417,
					"title": "已更新的单条 GitLab 工单",
					"description": "最新正文内容",
					"state": "closed",
					"labels": ["P0"],
					"web_url": "https://gitlab.example.com/team/app/-/issues/641",
					"references": {"full": "team/app#641"},
					"author": {"username": "alice"},
					"assignee": {"username": "bob"},
					"created_at": "2026-10-01T10:00:00Z",
					"updated_at": "2026-12-21T09:00:00Z",
					"closed_at": "2026-12-21T09:00:00Z",
					"user_notes_count": 1
				}`))
			case "/api/v4/projects/417/issues/641/notes":
				hitNotes = true
				_, _ = w.Write([]byte(`[
					{
						"id": 1001,
						"body": "最新评论内容",
						"system": false,
						"author": {"username": "bob"},
						"created_at": "2026-12-21T09:00:00Z"
					}
				]`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		p := NewGitLabProvider(GitLabProviderOptions{DisableRetries: true})
		cfg := core.TaskSourceConfig{
			ID:      "gl-single",
			Name:    "GitLab Single",
			Kind:    core.TaskSourceGitLab,
			BaseURL: srv.URL,
			Token:   "glpat-single-test",
		}
		payload, err := p.Sync(context.Background(), cfg, SyncCursor{
			TargetExternalID: "team/app#641",
			ExistingHashes:   map[string]string{"task_json:p417-i100": "old-hash"},
			Now:              now,
		})
		if err != nil {
			t.Fatalf("GitLab single issue sync failed: %v", err)
		}
		if hitList || !hitGetIssue || !hitNotes {
			t.Fatalf("expected GetIssue+Notes without list: list=%v get=%v notes=%v", hitList, hitGetIssue, hitNotes)
		}
		if len(payload.UpsertTasks) != 1 || payload.UpsertTasks[0].Task.ExternalID != "team/app#641" || !payload.UpsertTasks[0].Task.Archived {
			t.Fatalf("unexpected GitLab single task payload: %+v", payload.UpsertTasks)
		}
		if len(payload.DeletedTaskDirs) != 0 || len(payload.DeletedTaskDocs) != 0 {
			t.Fatalf("single issue refresh must never delete unrelated tasks: dirs=%v docs=%v", payload.DeletedTaskDirs, payload.DeletedTaskDocs)
		}
	})

	t.Run("gitea", func(t *testing.T) {
		var hitGetIssue, hitComments bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v1/version":
				_, _ = w.Write([]byte(`{"version":"1.22.0"}`))
			case "/api/v1/repos/acme/web/issues/73":
				hitGetIssue = true
				_, _ = w.Write([]byte(`{
					"id": 730,
					"number": 73,
					"title": "Gitea 单条工单",
					"body": "正文",
					"state": "open",
					"labels": [{"name":"in_progress"}],
					"html_url": "https://gitea.example.com/acme/web/issues/73",
					"user": {"login": "alice"},
					"comments": 1,
					"created_at": "2026-11-01T10:00:00Z",
					"updated_at": "2026-12-21T08:00:00Z"
				}`))
			case "/api/v1/repos/acme/web/issues/73/comments":
				hitComments = true
				_, _ = w.Write([]byte(`[
					{
						"id": 91,
						"body": "最新 Gitea 评论",
						"user": {"login": "bob"},
						"created_at": "2026-12-21T08:00:00Z"
					}
				]`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		p := NewGiteaProvider(GiteaProviderOptions{})
		cfg := core.TaskSourceConfig{
			ID:      "gt-single",
			Name:    "Gitea Single",
			Kind:    core.TaskSourceGitea,
			BaseURL: srv.URL,
			Token:   "gt-single-test",
		}
		payload, err := p.Sync(context.Background(), cfg, SyncCursor{
			TargetExternalID: "acme/web#73",
			ExistingHashes:   map[string]string{"task_json:acme-web-i1": "keep-me"},
			Now:              now,
		})
		if err != nil {
			t.Fatalf("Gitea single issue sync failed: %v", err)
		}
		if !hitGetIssue || !hitComments {
			t.Fatalf("expected Gitea GetIssue+Comments: get=%v comments=%v", hitGetIssue, hitComments)
		}
		if len(payload.UpsertTasks) != 1 || payload.UpsertTasks[0].Task.ExternalID != "acme/web#73" || payload.UpsertTasks[0].Task.Status != "in_progress" {
			t.Fatalf("unexpected Gitea single task payload: %+v", payload.UpsertTasks)
		}
		if len(payload.DeletedTaskDirs) != 0 {
			t.Fatalf("single issue refresh must not delete unrelated tasks: %v", payload.DeletedTaskDirs)
		}
	})

	t.Run("github", func(t *testing.T) {
		var hitGetIssue, hitComments bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v3/repos/octo/cli/issues/19":
				hitGetIssue = true
				_, _ = w.Write([]byte(`{
					"id": 1900,
					"number": 19,
					"title": "GitHub 单条工单",
					"body": "正文内容",
					"state": "open",
					"labels": [{"name":"P1"}],
					"html_url": "https://github.com/octo/cli/issues/19",
					"user": {"login": "octodev"},
					"comments": 1,
					"created_at": "2026-11-10T10:00:00Z",
					"updated_at": "2026-12-21T07:00:00Z"
				}`))
			case "/api/v3/repos/octo/cli/issues/19/comments":
				hitComments = true
				_, _ = w.Write([]byte(`[
					{
						"id": 501,
						"body": "最新 GitHub 评论",
						"user": {"login": "reviewer"},
						"created_at": "2026-12-21T07:00:00Z"
					}
				]`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		p := NewGitHubProvider(GitHubProviderOptions{})
		cfg := core.TaskSourceConfig{
			ID:      "gh-single",
			Name:    "GitHub Single",
			Kind:    core.TaskSourceGitHub,
			BaseURL: srv.URL,
			Token:   "gh-single-test",
		}
		payload, err := p.Sync(context.Background(), cfg, SyncCursor{
			TargetExternalID: "octo/cli#19",
			ExistingHashes:   map[string]string{"task_json:octo-cli-i1": "keep-me"},
			Now:              now,
		})
		if err != nil {
			t.Fatalf("GitHub single issue sync failed: %v", err)
		}
		if !hitGetIssue || !hitComments {
			t.Fatalf("expected GitHub Get+Comments: get=%v comments=%v", hitGetIssue, hitComments)
		}
		if len(payload.UpsertTasks) != 1 || payload.UpsertTasks[0].Task.ExternalID != "octo/cli#19" || payload.UpsertTasks[0].Task.Priority != "P1" {
			t.Fatalf("unexpected GitHub single task payload: %+v", payload.UpsertTasks)
		}
		if len(payload.DeletedTaskDirs) != 0 {
			t.Fatalf("single issue refresh must not delete unrelated tasks: %v", payload.DeletedTaskDirs)
		}
		hasCommentsDoc := false
		for _, d := range payload.UpsertDocs {
			if strings.HasSuffix(d.RelPath, "/comments.md") && strings.Contains(d.Content, "最新 GitHub 评论") {
				hasCommentsDoc = true
			}
		}
		if !hasCommentsDoc {
			t.Fatalf("expected comments.md with latest comment, got docs=%+v", payload.UpsertDocs)
		}
	})
}

func TestSingleIssueDeletedUpstreamCleanup(t *testing.T) {
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)

	t.Run("gitlab 404 issue with 200 project removes local projection", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v4/projects/team/app/issues/641":
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"404 Issue Not Found"}`))
			case "/api/v4/projects/team/app":
				_, _ = w.Write([]byte(`{"id":417,"path_with_namespace":"team/app"}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer srv.Close()

		p := NewGitLabProvider(GitLabProviderOptions{DisableRetries: true})
		cfg := core.TaskSourceConfig{
			ID:      "gl-del",
			Name:    "GitLab Del",
			Kind:    core.TaskSourceGitLab,
			BaseURL: srv.URL,
			Token:   "glpat-del-test",
		}
		payload, err := p.Sync(context.Background(), cfg, SyncCursor{
			TargetExternalID: "team/app#641",
			Now:              now,
		})
		if err != nil {
			t.Fatalf("expected clean deletion payload on confirmed 404, got err=%v", err)
		}
		if len(payload.DeletedTaskDirs) != 1 || payload.DeletedTaskDirs[0] != "p417-i641" {
			t.Fatalf("expected DeletedTaskDirs=[p417-i641], got %v", payload.DeletedTaskDirs)
		}
		if len(payload.DeletedTaskDocs) != 2 {
			t.Fatalf("expected 2 deleted task docs, got %v", payload.DeletedTaskDocs)
		}
	})

	t.Run("gitlab 404 on both issue and project returns error without deleting", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		p := NewGitLabProvider(GitLabProviderOptions{DisableRetries: true})
		cfg := core.TaskSourceConfig{
			ID:      "gl-missing-proj",
			Name:    "GitLab Missing",
			Kind:    core.TaskSourceGitLab,
			BaseURL: srv.URL,
			Token:   "glpat-del-test",
		}
		if _, err := p.Sync(context.Background(), cfg, SyncCursor{
			TargetExternalID: "team/app#641",
			TargetRelDir:     "p417-i641",
			Now:              now,
		}); err == nil {
			t.Fatalf("expected error when project itself is 404/inaccessible")
		}
	})

	t.Run("github 410 gone removes local projection without extra repo check", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/api/v3/repos/octo/cli/issues/19" {
				w.WriteHeader(http.StatusGone)
				_, _ = w.Write([]byte(`{"message":"This issue was deleted"}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()

		p := NewGitHubProvider(GitHubProviderOptions{})
		cfg := core.TaskSourceConfig{
			ID:      "gh-del",
			Name:    "GitHub Del",
			Kind:    core.TaskSourceGitHub,
			BaseURL: srv.URL,
			Token:   "gh-del-test",
		}
		payload, err := p.Sync(context.Background(), cfg, SyncCursor{
			TargetExternalID: "octo/cli#19",
			TargetRelDir:     "octo-cli-i19",
			Now:              now,
		})
		if err != nil {
			t.Fatalf("expected clean deletion payload on GitHub 410 Gone, got err=%v", err)
		}
		if len(payload.DeletedTaskDirs) != 1 || payload.DeletedTaskDirs[0] != "octo-cli-i19" {
			t.Fatalf("expected DeletedTaskDirs=[octo-cli-i19], got %v", payload.DeletedTaskDirs)
		}
		if len(payload.DeletedExternalIDs) != 1 || payload.DeletedExternalIDs[0] != "octo/cli#19" {
			t.Fatalf("expected DeletedExternalIDs=[octo/cli#19], got %v", payload.DeletedExternalIDs)
		}
	})

	t.Run("deleted_external_ids removes sibling rule copies on same platform and host", func(t *testing.T) {
		reg := workspace.NewRegistry(nil)
		defer reg.Close()

		seed := func(wsID, host string) {
			_, err := reg.SyncExternal(workspace.SyncPayload{
				Workspace: workspace.SyncWorkspaceMeta{
					ID:          wsID,
					Name:        wsID,
					Kind:        workspace.FrameworkGitLab,
					DataDirName: "gitlab",
					SourceHost:  host,
					SourceMode:  "external",
				},
				UpsertTasks: []workspace.SyncTaskRecord{
					{
						Task: workspace.TaskNode{
							SourceKind:  "gitlab",
							ExternalID:  "team/app#641",
							DirName:     "p417-i641",
							RelDir:      "p417-i641",
							ID:          "9641",
							Name:        "team/app#641",
							Title:       "将被删除的工单",
							Status:      "planning",
							Docs:        []string{"p417-i641/issue.md"},
							SourceHost:  host,
						},
					},
				},
				UpsertDocs: []workspace.SyncedDoc{
					{Kind: "task", TaskRelDir: "p417-i641", RelPath: "p417-i641/issue.md", Content: "body"},
				},
			})
			if err != nil {
				t.Fatalf("seed %s: %v", wsID, err)
			}
		}
		seed("src-rule-a", "edge-a")
		seed("src-rule-b", "edge-a")
		seed("src-other-inst", "edge-other")

		res, err := reg.SyncExternal(workspace.SyncPayload{
			Workspace: workspace.SyncWorkspaceMeta{
				ID:          "src-rule-a",
				Name:        "src-rule-a",
				Kind:        workspace.FrameworkGitLab,
				DataDirName: "gitlab",
				SourceHost:  "edge-a",
				SourceMode:  "external",
			},
			DeletedTaskDirs:    []string{"p417-i641"},
			DeletedTaskDocs:    []string{"p417-i641/issue.md"},
			DeletedExternalIDs: []string{"team/app#641"},
		})
		if err != nil {
			t.Fatalf("delete sync failed: %v", err)
		}
		if res.TasksDeleted != 2 {
			t.Fatalf("expected 2 sibling copies deleted, got %d (changed=%v)", res.TasksDeleted, res.ChangedWorkspaceIDs)
		}
		if listB, err := reg.ListTasks("src-rule-b", workspace.TaskFilter{}); err != nil || listB.Total != 0 {
			t.Fatalf("expected src-rule-b cleaned, got total=%d err=%v", listB.Total, err)
		}
		if listOther, err := reg.ListTasks("src-other-inst", workspace.TaskFilter{}); err != nil || listOther.Total != 1 {
			t.Fatalf("expected different host untouched, got total=%d err=%v", listOther.Total, err)
		}
	})
}
