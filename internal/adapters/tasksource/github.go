package tasksource

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/v93/github"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

const (
	githubPageSize        = 100
	githubMaxPagesPerReq  = 20
	githubMaxCommentPages = 10
	githubDefaultTimeout  = 20 * time.Second
)

// GitHubProviderOptions 配置 GitHub Provider 的 HTTP 客户端与分页参数。
type GitHubProviderOptions struct {
	HTTPClient *http.Client
	PageSize   int
	MaxPages   int
}

// GitHubProvider 使用官方 Go SDK（github.com/google/go-github/v93）对接 GitHub.com 与 GitHub Enterprise。
type GitHubProvider struct {
	httpClient *http.Client
	pageSize   int
	maxPages   int
}

// NewGitHubProvider 创建通用 GitHub Issues 只读任务源 Provider。
func NewGitHubProvider(opts ...GitHubProviderOptions) *GitHubProvider {
	p := &GitHubProvider{
		pageSize: githubPageSize,
		maxPages: githubMaxPagesPerReq,
	}
	if len(opts) > 0 {
		p.httpClient = opts[0].HTTPClient
		if opts[0].PageSize > 0 {
			p.pageSize = opts[0].PageSize
		}
		if opts[0].MaxPages > 0 {
			p.maxPages = opts[0].MaxPages
		}
	}
	return p
}

// Kind 返回平台类型 github。
func (p *GitHubProvider) Kind() core.TaskSourceKind {
	return core.TaskSourceGitHub
}

func (p *GitHubProvider) newClient(cfg core.TaskSourceConfig) (*github.Client, string, error) {
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, "", errors.New("github access token is required")
	}

	rawBase := strings.TrimSpace(cfg.BaseURL)
	if rawBase == "" {
		rawBase = "https://api.github.com"
	}
	baseURL := (core.TaskSourceConfig{BaseURL: rawBase}).NormalizedBaseURL()
	if baseURL == "" {
		return nil, "", errors.New("invalid base_url: must be a valid http:// or https:// URL")
	}

	httpClient := p.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: githubDefaultTimeout}
	}

	clientOpts := []github.ClientOptionsFunc{
		github.WithHTTPClient(httpClient),
		github.WithAuthToken(token),
		github.WithMaxSecondaryRateLimitRetryAfterDuration(0),
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, "", fmt.Errorf("invalid base_url: %w", err)
	}
	host := strings.ToLower(strings.TrimSpace(u.Host))
	isPublicGitHub := host == "github.com" || host == "www.github.com" || host == "api.github.com"
	if !isPublicGitHub {
		clientOpts = append(clientOpts, github.WithEnterpriseURLs(baseURL, baseURL))
	} else {
		host = "github.com"
	}

	client, err := github.NewClient(clientOpts...)
	if err != nil {
		return nil, "", fmt.Errorf("init github client: %s", redactTokenText(err.Error(), token))
	}
	return client, host, nil
}

// TestConnection 校验 GitHub 实例连通性与 Token 有效性，返回当前认证用户名与纯 Issue 预览计数。
func (p *GitHubProvider) TestConnection(ctx context.Context, cfg core.TaskSourceConfig) (TestResult, error) {
	client, _, err := p.newClient(cfg)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, err
	}

	user, resp, err := client.Users.Get(ctx, "")
	if err != nil {
		msg := formatGitHubError(err, resp, cfg.Token)
		return TestResult{OK: false, Message: msg}, errors.New(msg)
	}
	username := firstNonEmptyStr(user.GetLogin(), user.GetName())

	scopes := cfg.EffectiveScopes()
	firstScope := scopes[0]
	previewCount := 0

	if len(cfg.ProjectIDs) > 0 {
		owner, repo, ok := splitOwnerRepo(cfg.ProjectIDs[0])
		if !ok {
			msg := fmt.Sprintf("无效仓库格式 %q：GitHub 需填写 owner/repo 形式", cfg.ProjectIDs[0])
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		opts := &github.IssueListByRepoOptions{
			State:       "open",
			Labels:      append([]string(nil), cfg.FilterLabels...),
			ListOptions: github.ListOptions{Page: 1, PerPage: 30},
		}
		applyGitHubRepoScope(opts, firstScope, username)
		issues, listResp, listErr := client.Issues.ListByRepo(ctx, owner, repo, opts)
		if listErr != nil {
			msg := formatGitHubError(listErr, listResp, cfg.Token)
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		previewCount = countPureGitHubIssues(issues)
	} else if len(cfg.GroupIDs) > 0 {
		org := strings.TrimSpace(cfg.GroupIDs[0])
		issues, listResp, listErr := client.Issues.ListByOrg(ctx, org, &github.IssueListByOrgOptions{
			Filter:      mapGitHubIssueFilter(firstScope),
			State:       "open",
			Labels:      append([]string(nil), cfg.FilterLabels...),
			ListOptions: github.ListOptions{Page: 1, PerPage: 30},
		})
		if listErr != nil {
			msg := formatGitHubError(listErr, listResp, cfg.Token)
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		previewCount = countPureGitHubIssues(issues)
	} else {
		issues, listResp, listErr := client.Issues.ListAllIssues(ctx, &github.ListAllIssuesOptions{
			Filter:      mapGitHubIssueFilter(firstScope),
			State:       "open",
			Labels:      append([]string(nil), cfg.FilterLabels...),
			ListOptions: github.ListOptions{Page: 1, PerPage: 30},
		})
		if listErr != nil {
			msg := formatGitHubError(listErr, listResp, cfg.Token)
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		previewCount = countPureGitHubIssues(issues)
		if previewCount == 0 && username != "" {
			if q := buildGitHubSearchQuery(firstScope, username, "open", cfg.FilterLabels, time.Time{}); q != "" {
				searchRes, _, sErr := client.Search.Issues(ctx, q, &github.SearchOptions{
					Sort:        "updated",
					Order:       "desc",
					ListOptions: github.ListOptions{Page: 1, PerPage: 1},
				})
				if sErr == nil && searchRes != nil && searchRes.GetTotal() > 0 {
					previewCount = searchRes.GetTotal()
				}
			}
		}
	}

	return TestResult{
		OK:           true,
		Username:     username,
		PreviewCount: previewCount,
		Message:      fmt.Sprintf("已认证为 @%s，当前首屏可见 %d 条打开状态纯 Issue", username, previewCount),
	}, nil
}

// Sync 增量或全量同步 GitHub Issues（默认合并「指派给我 + 我创建的」并自动过滤 Pull Request）。
func (p *GitHubProvider) Sync(ctx context.Context, cfg core.TaskSourceConfig, cursor SyncCursor) (workspace.SyncPayload, error) {
	client, host, err := p.newClient(cfg)
	if err != nil {
		return workspace.SyncPayload{}, err
	}

	now := cursor.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	wsID := cfg.WorkspaceID()
	if wsID == "" {
		return workspace.SyncPayload{}, errors.New("task source id is required")
	}
	wsName := firstNonEmptyStr(cfg.Name, host, wsID)

	payload := workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:          wsID,
			Name:        wsName,
			ExplicitID:  true,
			Kind:        workspace.FrameworkGitHub,
			DataDirName: "github",
			SourceHost:  host,
			SourceMode:  "external",
		},
	}

	scopes := cfg.EffectiveScopes()
	targetExtID := strings.TrimSpace(cursor.TargetExternalID)
	isSingleTarget := targetExtID != ""
	hasUserScoped := false
	for _, sc := range scopes {
		if sc == "assigned_to_me" || sc == "created_by_me" {
			hasUserScoped = true
			break
		}
	}
	needMe := !isSingleTarget && hasUserScoped && (len(cfg.ProjectIDs) > 0 || (len(cfg.ProjectIDs) == 0 && len(cfg.GroupIDs) == 0))
	username := ""
	if needMe {
		user, resp, uErr := client.Users.Get(ctx, "")
		if uErr != nil {
			return workspace.SyncPayload{}, errors.New(formatGitHubError(uErr, resp, cfg.Token))
		}
		username = firstNonEmptyStr(user.GetLogin(), user.GetName())
	}

	includeClosedDays := cfg.EffectiveIncludeClosedDays()
	isIncremental := !cursor.UpdatedAfter.IsZero() || isSingleTarget

	emitProgress := func(phase, message string, current, total int) {
		if cursor.OnProgress != nil {
			cursor.OnProgress(phase, message, current, total)
		}
	}

	issuesByKey := map[string]githubFetchedItem{}

	if isSingleTarget {
		cursor.ExistingHashes = nil
		repoPath, issueNum, parseErr := parseTargetExternalID(targetExtID)
		if parseErr != nil {
			return workspace.SyncPayload{}, parseErr
		}
		owner, repo, splitErr := parseOwnerRepoPath(repoPath)
		if splitErr != nil {
			return workspace.SyncPayload{}, splitErr
		}
		emitProgress("fetching", fmt.Sprintf("正在拉取 GitHub 工单 %s…", targetExtID), 0, 1)
		iss, resp, fetchErr := client.Issues.Get(ctx, owner, repo, int(issueNum))
		if fetchErr != nil {
			if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone) {
				confirmedDeleted := resp.StatusCode == http.StatusGone
				if !confirmedDeleted {
					_, repoResp, repoErr := client.Repositories.Get(ctx, owner, repo)
					confirmedDeleted = repoErr == nil && (repoResp == nil || repoResp.StatusCode == http.StatusOK)
				}
				if confirmedDeleted {
					repoFull := owner + "/" + repo
					relDir := strings.TrimSpace(cursor.TargetRelDir)
					if relDir == "" {
						relDir = githubIssueRelDir(&github.Issue{Number: github.Ptr(int(issueNum))}, repoFull)
					}
					if relDir != "" {
						emitProgress("fetching", fmt.Sprintf("工单 %s 已在远端删除，正在清理本地投影…", targetExtID), 1, 1)
						payload.DeletedTaskDirs = []string{relDir}
						payload.DeletedTaskDocs = []string{relDir + "/issue.md", relDir + "/comments.md"}
						payload.DeletedExternalIDs = []string{targetExtID}
						return payload, nil
					}
				}
			}
			return workspace.SyncPayload{}, errors.New(formatGitHubError(fetchErr, resp, cfg.Token))
		}
		if iss != nil && !iss.IsPullRequest() {
			repoFull := owner + "/" + repo
			issuesByKey[githubIssueDedupKey(iss, repoFull)] = githubFetchedItem{
				issue:    iss,
				repoFull: repoFull,
			}
		}
	} else {
		type queryPass struct {
			state string
			since time.Time
		}
		var passes []queryPass
		if isIncremental {
			st := "all"
			if includeClosedDays <= 0 {
				st = "open"
			}
			passes = append(passes, queryPass{state: st, since: cursor.UpdatedAfter.UTC()})
		} else {
			passes = append(passes, queryPass{state: "open"})
			if includeClosedDays > 0 {
				passes = append(passes, queryPass{
					state: "closed",
					since: now.AddDate(0, 0, -includeClosedDays).UTC(),
				})
			}
		}

		emitProgress("fetching", "正在连接 GitHub 拉取 Issue 列表…", 0, 0)
		for _, pass := range passes {
			for _, scope := range scopes {
				fetched, fetchErr := p.fetchIssuesForScope(ctx, client, cfg, scope, username, pass.state, pass.since)
				if fetchErr != nil {
					return workspace.SyncPayload{}, fetchErr
				}
				for _, rec := range fetched {
					if rec.issue == nil || rec.issue.IsPullRequest() {
						continue
					}
					key := githubIssueDedupKey(rec.issue, rec.repoFull)
					if existing, ok := issuesByKey[key]; ok {
						if githubIssueUpdatedAt(rec.issue).After(githubIssueUpdatedAt(existing.issue)) {
							issuesByKey[key] = rec
						}
						continue
					}
					issuesByKey[key] = rec
				}
				emitProgress("fetching", fmt.Sprintf("已拉取 %d 条 GitHub Issue（状态 %s）…", len(issuesByKey), pass.state), len(issuesByKey), 0)
			}
		}
	}

	keys := make([]string, 0, len(issuesByKey))
	for k := range issuesByKey {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	seenTaskRelDirs := map[string]bool{}
	seenDocRelPaths := map[string]bool{}
	totalIssues := len(keys)
	lastProgressAt := time.Time{}
	if totalIssues > 0 {
		emitProgress("comments", fmt.Sprintf("正在同步 GitHub 正文与评论（0/%d）…", totalIssues), 0, totalIssues)
	}

	for idx, k := range keys {
		rec := issuesByKey[k]
		iss := rec.issue
		repoFull := rec.repoFull
		if idx == totalIssues-1 || time.Since(lastProgressAt) >= 350*time.Millisecond {
			lastProgressAt = time.Now()
			emitProgress("comments", fmt.Sprintf("正在处理 GitHub 正文与评论（%d/%d）…", idx+1, totalIssues), idx+1, totalIssues)
		}

		relDir := githubIssueRelDir(iss, repoFull)
		seenTaskRelDirs[relDir] = true

		labels := cleanGitHubLabels(iss.Labels)
		status, archived := ResolveStatus(iss.GetState(), labels, cfg.Mapping)
		priority := ResolvePriority(labels, cfg.Mapping)

		externalID := githubExternalID(iss, repoFull)
		externalURL := SanitizeExternalURL(iss.GetHTMLURL())
		author := ""
		if u := iss.GetUser(); u != nil {
			author = firstNonEmptyStr(u.GetLogin(), u.GetName())
		}
		assignee := githubIssueAssignee(iss)
		milestone := ""
		if m := iss.GetMilestone(); m != nil {
			milestone = strings.TrimSpace(m.GetTitle())
		}

		createdStr := formatGitHubTimestamp(iss.CreatedAt)
		updatedStr := formatGitHubTimestamp(iss.UpdatedAt)
		closedStr := formatGitHubTimestamp(iss.ClosedAt)
		if updatedStr == "" {
			updatedStr = firstNonEmptyStr(closedStr, createdStr)
		}

		archiveMonth := ""
		if archived {
			for _, ts := range []string{closedStr, updatedStr, createdStr} {
				if len(ts) >= 7 {
					archiveMonth = ts[:7]
					break
				}
			}
		}

		mtimeNs := githubIssueUpdatedAt(iss).UnixNano()
		if mtimeNs <= 0 {
			mtimeNs = now.UnixNano()
		}

		issueDocRel := relDir + "/issue.md"
		commentsDocRel := relDir + "/comments.md"
		seenDocRelPaths[issueDocRel] = true

		issueMarkdown := renderGitHubIssueMarkdown(iss, externalID, externalURL, author, assignee, milestone, labels, status)
		issueDocHash := sha256HexString(issueMarkdown)

		docPaths := []string{issueDocRel}
		var commentsMarkdown string
		var commentsHash string
		hasCommentsDoc := false

		taskMetaFingerprint := buildGitHubMetaFingerprint(iss, status, priority, archived, labels, issueDocHash)
		prevTaskHash := ""
		prevCommentsHash := ""
		if cursor.ExistingHashes != nil {
			prevTaskHash = cursor.ExistingHashes["task_json:"+relDir]
			prevCommentsHash = cursor.ExistingHashes["task_doc:"+commentsDocRel]
		}

		if iss.GetComments() > 0 {
			if prevTaskHash != "" && prevTaskHash == taskMetaFingerprint && prevCommentsHash != "" {
				hasCommentsDoc = true
				seenDocRelPaths[commentsDocRel] = true
				docPaths = append(docPaths, commentsDocRel)
			} else if owner, repo, ok := splitOwnerRepo(repoFull); ok && iss.GetNumber() > 0 {
				comments, cErr := p.fetchIssueComments(ctx, client, owner, repo, iss.GetNumber())
				if cErr == nil && len(comments) > 0 {
					commentsMarkdown = renderGitHubCommentsMarkdown(externalID, comments)
					commentsHash = sha256HexString(commentsMarkdown)
					hasCommentsDoc = true
					seenDocRelPaths[commentsDocRel] = true
					docPaths = append(docPaths, commentsDocRel)
				}
			}
		}

		if cursor.ExistingHashes == nil || cursor.ExistingHashes["task_doc:"+issueDocRel] != issueDocHash {
			payload.UpsertDocs = append(payload.UpsertDocs, workspace.SyncedDoc{
				Kind:        "task",
				RelPath:     issueDocRel,
				TaskRelDir:  relDir,
				Title:       strings.TrimSpace(iss.GetTitle()),
				Content:     issueMarkdown,
				SizeBytes:   int64(len(issueMarkdown)),
				ContentHash: issueDocHash,
				MtimeNs:     mtimeNs,
			})
			payload.UpsertFileStates = append(payload.UpsertFileStates, workspace.FileStateEntry{
				FileKind:    "task_doc",
				RelPath:     issueDocRel,
				SizeBytes:   int64(len(issueMarkdown)),
				MtimeNs:     mtimeNs,
				ContentHash: issueDocHash,
			})
		}

		if hasCommentsDoc && commentsMarkdown != "" && (cursor.ExistingHashes == nil || prevCommentsHash != commentsHash) {
			payload.UpsertDocs = append(payload.UpsertDocs, workspace.SyncedDoc{
				Kind:        "task",
				RelPath:     commentsDocRel,
				TaskRelDir:  relDir,
				Title:       fmt.Sprintf("%s · 讨论评论", externalID),
				Content:     commentsMarkdown,
				SizeBytes:   int64(len(commentsMarkdown)),
				ContentHash: commentsHash,
				MtimeNs:     mtimeNs,
			})
			payload.UpsertFileStates = append(payload.UpsertFileStates, workspace.FileStateEntry{
				FileKind:    "task_doc",
				RelPath:     commentsDocRel,
				SizeBytes:   int64(len(commentsMarkdown)),
				MtimeNs:     mtimeNs,
				ContentHash: commentsHash,
			})
		}

		if !hasCommentsDoc && prevCommentsHash != "" {
			payload.DeletedTaskDocs = append(payload.DeletedTaskDocs, commentsDocRel)
		}

		if prevTaskHash != taskMetaFingerprint || (hasCommentsDoc && prevCommentsHash != commentsHash && commentsHash != "") {
			descSummary := summarizeDescription(iss.GetBody(), 240)
			var repos []string
			if repoFull != "" {
				repos = []string{repoFull}
			}
			node := workspace.TaskNode{
				SourceKind:   string(core.TaskSourceGitHub),
				ExternalID:   externalID,
				ExternalURL:  externalURL,
				DirName:      relDir,
				RelDir:       relDir,
				ArchiveMonth: archiveMonth,
				ID:           strconv.FormatInt(iss.GetID(), 10),
				Name:         externalID,
				Title:        strings.TrimSpace(iss.GetTitle()),
				Description:  descSummary,
				Status:       status,
				Priority:     priority,
				Author:       author,
				Assignee:     assignee,
				Milestone:    milestone,
				Labels:       labels,
				Repos:        repos,
				CreatedAt:    createdStr,
				UpdatedAt:    updatedStr,
				CompletedAt:  closedStr,
				Docs:         docPaths,
				SourceHost:   host,
				Archived:     archived,
			}
			payload.UpsertTasks = append(payload.UpsertTasks, workspace.SyncTaskRecord{
				Task:        node,
				ContentHash: taskMetaFingerprint,
				MtimeNs:     mtimeNs,
			})
			payload.UpsertFileStates = append(payload.UpsertFileStates, workspace.FileStateEntry{
				FileKind:    "task_json",
				RelPath:     relDir,
				SizeBytes:   int64(len(taskMetaFingerprint)),
				MtimeNs:     mtimeNs,
				ContentHash: taskMetaFingerprint,
			})
		}
	}

	if !isIncremental && cursor.ExistingHashes != nil {
		for k := range cursor.ExistingHashes {
			if strings.HasPrefix(k, "task_json:") {
				relDir := strings.TrimPrefix(k, "task_json:")
				if !seenTaskRelDirs[relDir] {
					payload.DeletedTaskDirs = append(payload.DeletedTaskDirs, relDir)
				}
			} else if strings.HasPrefix(k, "task_doc:") {
				relPath := strings.TrimPrefix(k, "task_doc:")
				if !seenDocRelPaths[relPath] {
					payload.DeletedTaskDocs = append(payload.DeletedTaskDocs, relPath)
				}
			}
		}
		sort.Strings(payload.DeletedTaskDirs)
		sort.Strings(payload.DeletedTaskDocs)
	}

	return payload, nil
}

type githubFetchedItem struct {
	issue    *github.Issue
	repoFull string
}

func (p *GitHubProvider) fetchIssuesForScope(
	ctx context.Context,
	client *github.Client,
	cfg core.TaskSourceConfig,
	scope string,
	username string,
	state string,
	since time.Time,
) ([]githubFetchedItem, error) {
	var all []githubFetchedItem

	// 1. 按指定 owner/repo 拉取
	if len(cfg.ProjectIDs) > 0 {
		for _, rawRepo := range cfg.ProjectIDs {
			owner, repo, ok := splitOwnerRepo(rawRepo)
			if !ok {
				return nil, fmt.Errorf("无效 GitHub 仓库路径 %q：需采用 owner/repo 格式", rawRepo)
			}
			fullName := owner + "/" + repo
			page := 1
			for pages := 0; pages < p.maxPages; pages++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				opts := &github.IssueListByRepoOptions{
					State:       state,
					Labels:      append([]string(nil), cfg.FilterLabels...),
					Sort:        "updated",
					Direction:   "desc",
					Since:       since,
					ListOptions: github.ListOptions{Page: page, PerPage: p.pageSize},
				}
				applyGitHubRepoScope(opts, scope, username)
				issues, resp, err := client.Issues.ListByRepo(ctx, owner, repo, opts)
				if err != nil {
					return nil, errors.New(formatGitHubError(err, resp, cfg.Token))
				}
				for _, iss := range issues {
					if iss == nil || iss.IsPullRequest() {
						continue
					}
					all = append(all, githubFetchedItem{
						issue:    iss,
						repoFull: firstNonEmptyStr(githubExtractRepoFullName(iss), fullName),
					})
				}
				if resp == nil || resp.NextPage == 0 {
					break
				}
				page = resp.NextPage
			}
		}
	}

	// 2. 按指定组织拉取
	if len(cfg.GroupIDs) > 0 {
		for _, rawOrg := range cfg.GroupIDs {
			org := strings.TrimSpace(rawOrg)
			if org == "" {
				continue
			}
			page := 1
			for pages := 0; pages < p.maxPages; pages++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				opts := &github.IssueListByOrgOptions{
					Filter:      mapGitHubIssueFilter(scope),
					State:       state,
					Labels:      append([]string(nil), cfg.FilterLabels...),
					Sort:        "updated",
					Direction:   "desc",
					Since:       since,
					ListOptions: github.ListOptions{Page: page, PerPage: p.pageSize},
				}
				issues, resp, err := client.Issues.ListByOrg(ctx, org, opts)
				if err != nil {
					return nil, errors.New(formatGitHubError(err, resp, cfg.Token))
				}
				for _, iss := range issues {
					if iss == nil || iss.IsPullRequest() {
						continue
					}
					all = append(all, githubFetchedItem{
						issue:    iss,
						repoFull: githubExtractRepoFullName(iss),
					})
				}
				if resp == nil || resp.NextPage == 0 {
					break
				}
				page = resp.NextPage
			}
		}
	}

	if len(cfg.ProjectIDs) > 0 || len(cfg.GroupIDs) > 0 {
		return all, nil
	}

	// 3. 全局拉取（当前用户可访问的全部仓库）
	page := 1
	for pages := 0; pages < p.maxPages; pages++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		opts := &github.ListAllIssuesOptions{
			Filter:      mapGitHubIssueFilter(scope),
			State:       state,
			Labels:      append([]string(nil), cfg.FilterLabels...),
			Sort:        "updated",
			Direction:   "desc",
			Since:       since,
			ListOptions: github.ListOptions{Page: page, PerPage: p.pageSize},
		}
		issues, resp, err := client.Issues.ListAllIssues(ctx, opts)
		if err != nil {
			return nil, errors.New(formatGitHubError(err, resp, cfg.Token))
		}
		for _, iss := range issues {
			if iss == nil || iss.IsPullRequest() {
				continue
			}
			all = append(all, githubFetchedItem{
				issue:    iss,
				repoFull: githubExtractRepoFullName(iss),
			})
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
		page = resp.NextPage
	}

	// 4. 补充通过 GitHub Search API 拉取跨外部公开/第三方仓库中「我创建的 / 指派给我的」纯 Issue，
	//    弥补 GET /issues 仅覆盖个人/组织/协作者仓库的限制。
	if username != "" {
		if q := buildGitHubSearchQuery(scope, username, state, cfg.FilterLabels, since); q != "" {
			searchPerPage := p.pageSize
			if searchPerPage > 100 {
				searchPerPage = 100
			}
			searchMaxPages := p.maxPages
			if searchMaxPages > 10 {
				searchMaxPages = 10
			}
			sPage := 1
			for pages := 0; pages < searchMaxPages; pages++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				res, resp, err := client.Search.Issues(ctx, q, &github.SearchOptions{
					Sort:        "updated",
					Order:       "desc",
					ListOptions: github.ListOptions{Page: sPage, PerPage: searchPerPage},
				})
				if err != nil {
					// 兼容未开放 /search/issues 的精简代理或旧版实例：404 静默降级，不阻断主列表同步
					if resp != nil && resp.StatusCode == http.StatusNotFound {
						break
					}
					return nil, errors.New(formatGitHubError(err, resp, cfg.Token))
				}
				if res != nil {
					for _, iss := range res.Issues {
						if iss == nil || iss.IsPullRequest() {
							continue
						}
						all = append(all, githubFetchedItem{
							issue:    iss,
							repoFull: githubExtractRepoFullName(iss),
						})
					}
				}
				if resp == nil || resp.NextPage == 0 {
					break
				}
				sPage = resp.NextPage
			}
		}
	}
	return all, nil
}

func buildGitHubSearchQuery(scope, username, state string, labels []string, since time.Time) string {
	user := strings.TrimSpace(username)
	if user == "" {
		return ""
	}
	var qualifier string
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "assigned_to_me":
		qualifier = "assignee:" + user
	case "created_by_me":
		qualifier = "author:" + user
	default:
		return ""
	}
	parts := []string{"is:issue", qualifier}
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "open":
		parts = append(parts, "is:open")
	case "closed":
		parts = append(parts, "is:closed")
	}
	for _, raw := range labels {
		lb := strings.TrimSpace(raw)
		if lb != "" {
			parts = append(parts, fmt.Sprintf("label:%q", lb))
		}
	}
	if !since.IsZero() {
		parts = append(parts, "updated:>="+since.UTC().Format(time.RFC3339))
	}
	return strings.Join(parts, " ")
}

func (p *GitHubProvider) fetchIssueComments(ctx context.Context, client *github.Client, owner, repo string, number int) ([]*github.IssueComment, error) {
	var out []*github.IssueComment
	page := 1
	for pages := 0; pages < githubMaxCommentPages; pages++ {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		comments, resp, err := client.Issues.ListComments(ctx, owner, repo, number, &github.IssueListCommentsOptions{
			ListOptions: github.ListOptions{Page: page, PerPage: p.pageSize},
		})
		if err != nil {
			return out, err
		}
		for _, c := range comments {
			if c == nil || strings.TrimSpace(c.GetBody()) == "" {
				continue
			}
			out = append(out, c)
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
		page = resp.NextPage
	}
	return out, nil
}

func mapGitHubIssueFilter(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "assigned_to_me":
		return "assigned"
	case "created_by_me":
		return "created"
	case "all":
		return "all"
	default:
		return "assigned"
	}
}

func applyGitHubRepoScope(opts *github.IssueListByRepoOptions, scope, username string) {
	if opts == nil || username == "" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "assigned_to_me":
		opts.Assignee = username
	case "created_by_me":
		opts.Creator = username
	}
}

func countPureGitHubIssues(issues []*github.Issue) int {
	n := 0
	for _, iss := range issues {
		if iss != nil && !iss.IsPullRequest() {
			n++
		}
	}
	return n
}

func githubExtractRepoFullName(iss *github.Issue) string {
	if iss == nil {
		return ""
	}
	if repo := iss.GetRepository(); repo != nil {
		if full := strings.Trim(strings.TrimSpace(repo.GetFullName()), "/"); full != "" {
			return full
		}
		if owner := repo.GetOwner(); owner != nil && owner.GetLogin() != "" && repo.GetName() != "" {
			return owner.GetLogin() + "/" + repo.GetName()
		}
	}
	for _, rawURL := range []string{iss.GetRepositoryURL(), iss.GetHTMLURL(), iss.GetURL()} {
		if parsed := parseRepoFromIssueURL(rawURL); parsed != "" {
			return parsed
		}
	}
	return ""
}

func githubIssueDedupKey(iss *github.Issue, repoFull string) string {
	if id := iss.GetID(); id > 0 {
		return fmt.Sprintf("id:%d", id)
	}
	return fmt.Sprintf("r:%s:i:%d", strings.ToLower(repoFull), iss.GetNumber())
}

func githubIssueRelDir(iss *github.Issue, repoFull string) string {
	if repoFull != "" && iss.GetNumber() > 0 {
		return fmt.Sprintf("gh-%s-i%d", sanitizeRelDirSlug(repoFull), iss.GetNumber())
	}
	if id := iss.GetID(); id > 0 {
		return fmt.Sprintf("gh-id-%d", id)
	}
	return fmt.Sprintf("gh-i%d", iss.GetNumber())
}

func githubExternalID(iss *github.Issue, repoFull string) string {
	if repoFull != "" && iss.GetNumber() > 0 {
		return fmt.Sprintf("%s#%d", repoFull, iss.GetNumber())
	}
	if num := iss.GetNumber(); num > 0 {
		return fmt.Sprintf("#%d", num)
	}
	return fmt.Sprintf("#%d", iss.GetID())
}

func githubIssueAssignee(iss *github.Issue) string {
	for _, a := range iss.Assignees {
		if a != nil {
			if name := firstNonEmptyStr(a.GetLogin(), a.GetName()); name != "" {
				return name
			}
		}
	}
	if a := iss.GetAssignee(); a != nil {
		return firstNonEmptyStr(a.GetLogin(), a.GetName())
	}
	return ""
}

func cleanGitHubLabels(labels []*github.Label) []string {
	seen := map[string]bool{}
	var out []string
	for _, lb := range labels {
		if lb == nil {
			continue
		}
		name := strings.TrimSpace(lb.GetName())
		if name == "" {
			continue
		}
		k := strings.ToLower(name)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, name)
	}
	return out
}

func formatGitHubTimestamp(ts *github.Timestamp) string {
	if ts == nil || ts.Time.IsZero() {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

func githubIssueUpdatedAt(iss *github.Issue) time.Time {
	if iss.UpdatedAt != nil && !iss.UpdatedAt.Time.IsZero() {
		return iss.UpdatedAt.Time.UTC()
	}
	if iss.ClosedAt != nil && !iss.ClosedAt.Time.IsZero() {
		return iss.ClosedAt.Time.UTC()
	}
	if iss.CreatedAt != nil && !iss.CreatedAt.Time.IsZero() {
		return iss.CreatedAt.Time.UTC()
	}
	return time.Time{}
}

func renderGitHubIssueMarkdown(
	iss *github.Issue,
	externalID, externalURL, author, assignee, milestone string,
	labels []string,
	mappedStatus string,
) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(strings.TrimSpace(iss.GetTitle()))
	b.WriteString("\n\n")

	b.WriteString("| 字段 | 值 |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| 编号 | `%s` |\n", externalID)
	fmt.Fprintf(&b, "| GitHub 状态 | `%s`（看板映射：`%s`） |\n", iss.GetState(), mappedStatus)
	if author != "" {
		fmt.Fprintf(&b, "| 创建者 | `@%s` |\n", author)
	}
	if assignee != "" {
		fmt.Fprintf(&b, "| 负责人 | `@%s` |\n", assignee)
	}
	if milestone != "" {
		fmt.Fprintf(&b, "| 里程碑 | %s |\n", milestone)
	}
	if len(labels) > 0 {
		fmt.Fprintf(&b, "| 标签 | %s |\n", strings.Join(labels, ", "))
	}
	if ts := formatGitHubTimestamp(iss.CreatedAt); ts != "" {
		fmt.Fprintf(&b, "| 创建时间 | `%s` |\n", ts)
	}
	if ts := formatGitHubTimestamp(iss.UpdatedAt); ts != "" {
		fmt.Fprintf(&b, "| 更新时间 | `%s` |\n", ts)
	}
	if ts := formatGitHubTimestamp(iss.ClosedAt); ts != "" {
		fmt.Fprintf(&b, "| 关闭时间 | `%s` |\n", ts)
	}
	if externalURL != "" {
		fmt.Fprintf(&b, "| 原始链接 | [%s](%s) |\n", externalURL, externalURL)
	}
	b.WriteString("\n---\n\n")

	body := strings.TrimSpace(iss.GetBody())
	if body == "" {
		b.WriteString("_（该 Issue 暂无正文描述）_\n")
	} else {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

func renderGitHubCommentsMarkdown(externalID string, comments []*github.IssueComment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s 讨论评论（共 %d 条）\n\n", externalID, len(comments))
	for idx, c := range comments {
		author := "unknown"
		if u := c.GetUser(); u != nil {
			author = firstNonEmptyStr(u.GetLogin(), u.GetName(), "unknown")
		}
		ts := formatGitHubTimestamp(c.CreatedAt)
		fmt.Fprintf(&b, "## #%d @%s", idx+1, author)
		if ts != "" {
			fmt.Fprintf(&b, " · `%s`", ts)
		}
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(c.GetBody()))
		b.WriteString("\n\n---\n\n")
	}
	return b.String()
}

func buildGitHubMetaFingerprint(
	iss *github.Issue,
	status, priority string,
	archived bool,
	labels []string,
	issueDocHash string,
) string {
	parts := []string{
		strconv.FormatInt(iss.GetID(), 10),
		iss.GetState(),
		status,
		priority,
		strconv.FormatBool(archived),
		strings.TrimSpace(iss.GetTitle()),
		formatGitHubTimestamp(iss.UpdatedAt),
		formatGitHubTimestamp(iss.ClosedAt),
		strconv.Itoa(iss.GetComments()),
		githubIssueAssignee(iss),
		strings.Join(labels, ","),
		issueDocHash,
	}
	return sha256HexString(strings.Join(parts, "|"))
}

func formatGitHubError(err error, resp *github.Response, token string) string {
	var rlErr *github.RateLimitError
	if errors.As(err, &rlErr) {
		reset := ""
		if !rlErr.Rate.Reset.Time.IsZero() {
			reset = fmt.Sprintf("（预计 %s 恢复）", rlErr.Rate.Reset.Time.UTC().Format(time.RFC3339))
		}
		return fmt.Sprintf("GitHub API 触发速率限制（403/429 Rate Limit）%s：请稍后重试或调大轮询间隔", reset)
	}
	var abuseErr *github.AbuseRateLimitError
	if errors.As(err, &abuseErr) {
		return "GitHub API 触发二级限流（Secondary Rate Limit）：请稍后重试或调大轮询间隔"
	}
	if resp != nil && resp.Response != nil {
		code := resp.StatusCode
		switch code {
		case http.StatusUnauthorized:
			return "GitHub 认证失败（401 Unauthorized）：请检查 Personal Access Token 是否有效或已过期"
		case http.StatusForbidden:
			return "GitHub 权限不足或触发限流（403 Forbidden）：请确认 Token 具备 Issues / Metadata 只读权限"
		case http.StatusNotFound:
			return "GitHub 资源未找到（404 Not Found）：请检查实例地址或 owner/repo 路径是否正确"
		case http.StatusTooManyRequests:
			return "GitHub 接口触发限流（429 Too Many Requests）：请稍后重试或调大轮询间隔"
		default:
			if code >= 500 {
				return fmt.Sprintf("GitHub 服务端异常（HTTP %d）：请稍后重试", code)
			}
		}
	}
	if err == nil {
		return "未知 GitHub 请求错误"
	}
	return fmt.Sprintf("无法连接 GitHub 实例：%s", redactTokenText(err.Error(), token))
}
