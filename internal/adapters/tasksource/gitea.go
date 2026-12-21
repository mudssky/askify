package tasksource

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"code.gitea.io/sdk/gitea"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

const (
	giteaPageSize        = 50
	giteaMaxPagesPerReq  = 20
	giteaMaxCommentPages = 10
	giteaDefaultTimeout  = 20 * time.Second
)

// GiteaProviderOptions 配置 Gitea/Forgejo Provider 的 HTTP 客户端与分页参数。
type GiteaProviderOptions struct {
	HTTPClient *http.Client
	PageSize   int
	MaxPages   int
}

// GiteaProvider 使用官方 Go SDK（code.gitea.io/sdk/gitea）对接自托管 Gitea / Forgejo 实例。
type GiteaProvider struct {
	httpClient *http.Client
	pageSize   int
	maxPages   int
}

// NewGiteaProvider 创建通用 Gitea / Forgejo Issues 只读任务源 Provider。
func NewGiteaProvider(opts ...GiteaProviderOptions) *GiteaProvider {
	p := &GiteaProvider{
		pageSize: giteaPageSize,
		maxPages: giteaMaxPagesPerReq,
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

// Kind 返回平台类型 gitea。
func (p *GiteaProvider) Kind() core.TaskSourceKind {
	return core.TaskSourceGitea
}

func (p *GiteaProvider) newClient(ctx context.Context, cfg core.TaskSourceConfig) (*gitea.Client, string, error) {
	baseURL := cfg.NormalizedBaseURL()
	if baseURL == "" {
		return nil, "", errors.New("invalid base_url: must be a valid http:// or https:// URL")
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, "", errors.New("gitea access token is required")
	}

	httpClient := p.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: giteaDefaultTimeout}
	}

	// SetGiteaVersion("") 跳过额外 /api/v1/version 探测，兼容 Forgejo 版本串及测试 mock 服务。
	client, err := gitea.NewClient(
		baseURL,
		gitea.SetToken(token),
		gitea.SetHTTPClient(httpClient),
		gitea.SetContext(ctx),
		gitea.SetGiteaVersion(""),
	)
	if err != nil {
		return nil, "", fmt.Errorf("init gitea client: %s", redactTokenText(err.Error(), token))
	}

	host := ""
	if u, parseErr := url.Parse(baseURL); parseErr == nil {
		host = u.Host
	}
	return client, host, nil
}

// TestConnection 校验 Gitea/Forgejo 实例可达性与 Token 有效性，返回当前认证用户名与可见 Issue 预览数。
func (p *GiteaProvider) TestConnection(ctx context.Context, cfg core.TaskSourceConfig) (TestResult, error) {
	client, _, err := p.newClient(ctx, cfg)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, err
	}

	user, resp, err := client.GetMyUserInfo()
	if err != nil {
		msg := formatGiteaError(err, resp, cfg.Token)
		return TestResult{OK: false, Message: msg}, errors.New(msg)
	}
	username := ""
	if user != nil {
		username = firstNonEmptyStr(user.UserName, user.FullName)
	}

	scopes := cfg.EffectiveScopes()
	firstScope := scopes[0]
	opt := gitea.ListIssueOption{
		ListOptions: gitea.ListOptions{Page: 1, PageSize: 20},
		State:       gitea.StateOpen,
		Type:        gitea.IssueTypeIssue,
		Labels:      append([]string(nil), cfg.FilterLabels...),
	}
	applyGiteaScope(&opt, firstScope, username)

	previewCount := 0
	if len(cfg.ProjectIDs) > 0 {
		owner, repo, ok := splitOwnerRepo(cfg.ProjectIDs[0])
		if !ok {
			msg := fmt.Sprintf("无效仓库格式 %q：Gitea 需填写 owner/repo 形式", cfg.ProjectIDs[0])
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		issues, listResp, listErr := client.ListRepoIssues(owner, repo, opt)
		if listErr != nil {
			msg := formatGiteaError(listErr, listResp, cfg.Token)
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		previewCount = extractGiteaPreviewCount(listResp, issues)
	} else {
		if len(cfg.GroupIDs) > 0 {
			opt.Owner = strings.TrimSpace(cfg.GroupIDs[0])
		}
		issues, listResp, listErr := client.ListIssues(opt)
		if listErr != nil {
			msg := formatGiteaError(listErr, listResp, cfg.Token)
			return TestResult{OK: false, Username: username, Message: msg}, errors.New(msg)
		}
		previewCount = extractGiteaPreviewCount(listResp, issues)
	}

	return TestResult{
		OK:           true,
		Username:     username,
		PreviewCount: previewCount,
		Message:      fmt.Sprintf("已认证为 @%s，当前范围可见 %d 条打开状态 Issue", username, previewCount),
	}, nil
}

// Sync 增量或全量同步 Gitea/Forgejo Issue（默认合并「指派给我 + 我创建的」并去重），投影正文与评论为 Markdown。
func (p *GiteaProvider) Sync(ctx context.Context, cfg core.TaskSourceConfig, cursor SyncCursor) (workspace.SyncPayload, error) {
	client, host, err := p.newClient(ctx, cfg)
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
			Kind:        workspace.FrameworkGitea,
			DataDirName: "gitea",
			SourceHost:  host,
			SourceMode:  "external",
		},
	}

	scopes := cfg.EffectiveScopes()
	targetExtID := strings.TrimSpace(cursor.TargetExternalID)
	isSingleTarget := targetExtID != ""
	needMe := false
	if !isSingleTarget {
		for _, sc := range scopes {
			if sc == "assigned_to_me" || sc == "created_by_me" {
				needMe = true
				break
			}
		}
	}

	username := ""
	if needMe {
		user, resp, uErr := client.GetMyUserInfo()
		if uErr != nil {
			return workspace.SyncPayload{}, errors.New(formatGiteaError(uErr, resp, cfg.Token))
		}
		if user != nil {
			username = firstNonEmptyStr(user.UserName, user.FullName)
		}
	}

	includeClosedDays := cfg.EffectiveIncludeClosedDays()
	isIncremental := !cursor.UpdatedAfter.IsZero() || isSingleTarget

	emitProgress := func(phase, message string, current, total int) {
		if cursor.OnProgress != nil {
			cursor.OnProgress(phase, message, current, total)
		}
	}

	issuesByKey := map[string]giteaFetchedItem{}

	if isSingleTarget {
		cursor.ExistingHashes = nil
		repoPath, issueIdx, parseErr := parseTargetExternalID(targetExtID)
		if parseErr != nil {
			return workspace.SyncPayload{}, parseErr
		}
		owner, repo, splitErr := parseOwnerRepoPath(repoPath)
		if splitErr != nil {
			return workspace.SyncPayload{}, splitErr
		}
		emitProgress("fetching", fmt.Sprintf("正在拉取 Gitea 工单 %s…", targetExtID), 0, 1)
		iss, resp, fetchErr := client.GetIssue(owner, repo, issueIdx)
		if fetchErr != nil {
			if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone) {
				_, repoResp, repoErr := client.GetRepo(owner, repo)
				if repoErr == nil && (repoResp == nil || repoResp.StatusCode == http.StatusOK) {
					repoFull := owner + "/" + repo
					relDir := strings.TrimSpace(cursor.TargetRelDir)
					if relDir == "" {
						relDir = giteaIssueRelDir(&gitea.Issue{Index: issueIdx}, repoFull)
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
			return workspace.SyncPayload{}, errors.New(formatGiteaError(fetchErr, resp, cfg.Token))
		}
		if iss != nil && iss.PullRequest == nil {
			repoFull := owner + "/" + repo
			issuesByKey[giteaIssueDedupKey(iss, repoFull)] = giteaFetchedItem{
				issue:    iss,
				repoFull: repoFull,
			}
		}
	} else {
		type queryPass struct {
			state gitea.StateType
			since time.Time
		}
		var passes []queryPass
		if isIncremental {
			st := gitea.StateAll
			if includeClosedDays <= 0 {
				st = gitea.StateOpen
			}
			passes = append(passes, queryPass{state: st, since: cursor.UpdatedAfter.UTC()})
		} else {
			passes = append(passes, queryPass{state: gitea.StateOpen})
			if includeClosedDays > 0 {
				passes = append(passes, queryPass{
					state: gitea.StateClosed,
					since: now.AddDate(0, 0, -includeClosedDays).UTC(),
				})
			}
		}

		emitProgress("fetching", "正在连接 Gitea 拉取 Issue 列表…", 0, 0)
		for _, pass := range passes {
			for _, scope := range scopes {
				fetched, fetchErr := p.fetchIssuesForScope(ctx, client, cfg, scope, username, pass.state, pass.since)
				if fetchErr != nil {
					return workspace.SyncPayload{}, fetchErr
				}
				for _, rec := range fetched {
					if rec.issue == nil || rec.issue.PullRequest != nil {
						continue
					}
					key := giteaIssueDedupKey(rec.issue, rec.repoFull)
					if existing, ok := issuesByKey[key]; ok {
						if giteaIssueUpdatedAt(rec.issue).After(giteaIssueUpdatedAt(existing.issue)) {
							issuesByKey[key] = rec
						}
						continue
					}
					issuesByKey[key] = rec
				}
				emitProgress("fetching", fmt.Sprintf("已拉取 %d 条 Gitea Issue（状态 %s）…", len(issuesByKey), pass.state), len(issuesByKey), 0)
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
		emitProgress("comments", fmt.Sprintf("正在同步 Gitea 正文与评论（0/%d）…", totalIssues), 0, totalIssues)
	}

	for idx, k := range keys {
		rec := issuesByKey[k]
		iss := rec.issue
		repoFull := rec.repoFull
		if idx == totalIssues-1 || time.Since(lastProgressAt) >= 350*time.Millisecond {
			lastProgressAt = time.Now()
			emitProgress("comments", fmt.Sprintf("正在处理 Gitea 正文与评论（%d/%d）…", idx+1, totalIssues), idx+1, totalIssues)
		}

		relDir := giteaIssueRelDir(iss, repoFull)
		seenTaskRelDirs[relDir] = true

		labels := cleanGiteaLabels(iss.Labels)
		status, archived := ResolveStatus(string(iss.State), labels, cfg.Mapping)
		priority := ResolvePriority(labels, cfg.Mapping)

		externalID := giteaExternalID(iss, repoFull)
		externalURL := SanitizeExternalURL(iss.HTMLURL)
		author := ""
		if iss.Poster != nil {
			author = firstNonEmptyStr(iss.Poster.UserName, iss.Poster.FullName)
		}
		if author == "" {
			author = strings.TrimSpace(iss.OriginalAuthor)
		}
		assignee := giteaIssueAssignee(iss)
		milestone := ""
		if iss.Milestone != nil {
			milestone = strings.TrimSpace(iss.Milestone.Title)
		}

		createdStr := formatValueTime(iss.Created)
		updatedStr := formatValueTime(iss.Updated)
		closedStr := formatOptionalTime(iss.Closed)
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

		mtimeNs := giteaIssueUpdatedAt(iss).UnixNano()
		if mtimeNs <= 0 {
			mtimeNs = now.UnixNano()
		}

		issueDocRel := relDir + "/issue.md"
		commentsDocRel := relDir + "/comments.md"
		seenDocRelPaths[issueDocRel] = true

		issueMarkdown := renderGiteaIssueMarkdown(iss, externalID, externalURL, author, assignee, milestone, labels, status)
		issueDocHash := sha256HexString(issueMarkdown)

		docPaths := []string{issueDocRel}
		var commentsMarkdown string
		var commentsHash string
		hasCommentsDoc := false

		taskMetaFingerprint := buildGiteaMetaFingerprint(iss, status, priority, archived, labels, issueDocHash)
		prevTaskHash := ""
		prevCommentsHash := ""
		if cursor.ExistingHashes != nil {
			prevTaskHash = cursor.ExistingHashes["task_json:"+relDir]
			prevCommentsHash = cursor.ExistingHashes["task_doc:"+commentsDocRel]
		}

		if iss.Comments > 0 {
			if prevTaskHash != "" && prevTaskHash == taskMetaFingerprint && prevCommentsHash != "" {
				hasCommentsDoc = true
				seenDocRelPaths[commentsDocRel] = true
				docPaths = append(docPaths, commentsDocRel)
			} else if owner, repo, ok := splitOwnerRepo(repoFull); ok && iss.Index > 0 {
				comments, cErr := p.fetchIssueComments(ctx, client, owner, repo, iss.Index)
				if cErr == nil && len(comments) > 0 {
					commentsMarkdown = renderGiteaCommentsMarkdown(externalID, comments)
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
				Title:       strings.TrimSpace(iss.Title),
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
			descSummary := summarizeDescription(iss.Body, 240)
			var repos []string
			if repoFull != "" {
				repos = []string{repoFull}
			}
			node := workspace.TaskNode{
				SourceKind:   string(core.TaskSourceGitea),
				ExternalID:   externalID,
				ExternalURL:  externalURL,
				DirName:      relDir,
				RelDir:       relDir,
				ArchiveMonth: archiveMonth,
				ID:           strconv.FormatInt(iss.ID, 10),
				Name:         externalID,
				Title:        strings.TrimSpace(iss.Title),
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

type giteaFetchedItem struct {
	issue    *gitea.Issue
	repoFull string
}

func (p *GiteaProvider) fetchIssuesForScope(
	ctx context.Context,
	client *gitea.Client,
	cfg core.TaskSourceConfig,
	scope string,
	username string,
	state gitea.StateType,
	since time.Time,
) ([]giteaFetchedItem, error) {
	var all []giteaFetchedItem

	buildOpt := func(page int) gitea.ListIssueOption {
		opt := gitea.ListIssueOption{
			ListOptions: gitea.ListOptions{Page: page, PageSize: p.pageSize},
			State:       state,
			Type:        gitea.IssueTypeIssue,
			Labels:      append([]string(nil), cfg.FilterLabels...),
			Since:       since,
		}
		applyGiteaScope(&opt, scope, username)
		return opt
	}

	// 1. 按指定 owner/repo 拉取
	if len(cfg.ProjectIDs) > 0 {
		for _, rawRepo := range cfg.ProjectIDs {
			owner, repo, ok := splitOwnerRepo(rawRepo)
			if !ok {
				return nil, fmt.Errorf("无效 Gitea 仓库路径 %q：需采用 owner/repo 格式", rawRepo)
			}
			fullName := owner + "/" + repo
			for page := 1; page <= p.maxPages; page++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				issues, resp, err := client.ListRepoIssues(owner, repo, buildOpt(page))
				if err != nil {
					return nil, errors.New(formatGiteaError(err, resp, cfg.Token))
				}
				for _, iss := range issues {
					if iss == nil || iss.PullRequest != nil {
						continue
					}
					all = append(all, giteaFetchedItem{
						issue:    iss,
						repoFull: firstNonEmptyStr(giteaExtractRepoFullName(iss), fullName),
					})
				}
				if len(issues) < p.pageSize {
					break
				}
			}
		}
	}

	// 2. 按指定组织/Owner 拉取
	if len(cfg.GroupIDs) > 0 {
		for _, rawOwner := range cfg.GroupIDs {
			owner := strings.TrimSpace(rawOwner)
			if owner == "" {
				continue
			}
			for page := 1; page <= p.maxPages; page++ {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				opt := buildOpt(page)
				opt.Owner = owner
				issues, resp, err := client.ListIssues(opt)
				if err != nil {
					return nil, errors.New(formatGiteaError(err, resp, cfg.Token))
				}
				for _, iss := range issues {
					if iss == nil || iss.PullRequest != nil {
						continue
					}
					all = append(all, giteaFetchedItem{
						issue:    iss,
						repoFull: giteaExtractRepoFullName(iss),
					})
				}
				if len(issues) < p.pageSize {
					break
				}
			}
		}
	}

	if len(cfg.ProjectIDs) > 0 || len(cfg.GroupIDs) > 0 {
		return all, nil
	}

	// 3. 全局搜索拉取
	for page := 1; page <= p.maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		issues, resp, err := client.ListIssues(buildOpt(page))
		if err != nil {
			return nil, errors.New(formatGiteaError(err, resp, cfg.Token))
		}
		for _, iss := range issues {
			if iss == nil || iss.PullRequest != nil {
				continue
			}
			all = append(all, giteaFetchedItem{
				issue:    iss,
				repoFull: giteaExtractRepoFullName(iss),
			})
		}
		if len(issues) < p.pageSize {
			break
		}
	}
	return all, nil
}

func (p *GiteaProvider) fetchIssueComments(ctx context.Context, client *gitea.Client, owner, repo string, index int64) ([]*gitea.Comment, error) {
	var out []*gitea.Comment
	seen := map[int64]bool{}
	for page := 1; page <= giteaMaxCommentPages; page++ {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		comments, _, err := client.ListIssueComments(owner, repo, index, gitea.ListIssueCommentOptions{
			ListOptions: gitea.ListOptions{Page: page, PageSize: p.pageSize},
		})
		if err != nil {
			return out, err
		}
		added := 0
		for _, c := range comments {
			if c == nil {
				continue
			}
			if c.ID > 0 {
				if seen[c.ID] {
					continue
				}
				seen[c.ID] = true
			}
			added++
			if strings.TrimSpace(c.Body) == "" {
				continue
			}
			out = append(out, c)
		}
		if added == 0 || len(comments) < p.pageSize {
			break
		}
	}
	return out, nil
}

func applyGiteaScope(opt *gitea.ListIssueOption, scope, username string) {
	if opt == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "assigned_to_me":
		if username != "" {
			opt.AssignedBy = username
		}
	case "created_by_me":
		if username != "" {
			opt.CreatedBy = username
		}
	}
}

func extractGiteaPreviewCount(resp *gitea.Response, issues []*gitea.Issue) int {
	if resp != nil && resp.Header != nil {
		if raw := strings.TrimSpace(resp.Header.Get("X-Total-Count")); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
				return n
			}
		}
	}
	count := 0
	for _, iss := range issues {
		if iss != nil && iss.PullRequest == nil {
			count++
		}
	}
	return count
}

func giteaExtractRepoFullName(iss *gitea.Issue) string {
	if iss == nil {
		return ""
	}
	if iss.Repository != nil {
		if full := strings.Trim(strings.TrimSpace(iss.Repository.FullName), "/"); full != "" {
			return full
		}
		owner := strings.TrimSpace(iss.Repository.Owner)
		name := strings.TrimSpace(iss.Repository.Name)
		if owner != "" && name != "" {
			return owner + "/" + name
		}
	}
	for _, rawURL := range []string{iss.HTMLURL, iss.URL} {
		if repo := parseRepoFromIssueURL(rawURL); repo != "" {
			return repo
		}
	}
	return ""
}

func giteaIssueDedupKey(iss *gitea.Issue, repoFull string) string {
	if iss.ID > 0 {
		return fmt.Sprintf("id:%d", iss.ID)
	}
	return fmt.Sprintf("r:%s:i:%d", strings.ToLower(repoFull), iss.Index)
}

func giteaIssueRelDir(iss *gitea.Issue, repoFull string) string {
	if repoFull != "" && iss.Index > 0 {
		return fmt.Sprintf("gt-%s-i%d", sanitizeRelDirSlug(repoFull), iss.Index)
	}
	if iss.ID > 0 {
		return fmt.Sprintf("gt-id-%d", iss.ID)
	}
	return fmt.Sprintf("gt-i%d", iss.Index)
}

func giteaExternalID(iss *gitea.Issue, repoFull string) string {
	if repoFull != "" && iss.Index > 0 {
		return fmt.Sprintf("%s#%d", repoFull, iss.Index)
	}
	if iss.Index > 0 {
		return fmt.Sprintf("#%d", iss.Index)
	}
	return fmt.Sprintf("#%d", iss.ID)
}

func giteaIssueAssignee(iss *gitea.Issue) string {
	for _, a := range iss.Assignees {
		if a != nil {
			if name := firstNonEmptyStr(a.UserName, a.FullName); name != "" {
				return name
			}
		}
	}
	return ""
}

func cleanGiteaLabels(labels []*gitea.Label) []string {
	seen := map[string]bool{}
	var out []string
	for _, lb := range labels {
		if lb == nil {
			continue
		}
		name := strings.TrimSpace(lb.Name)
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

func giteaIssueUpdatedAt(iss *gitea.Issue) time.Time {
	if !iss.Updated.IsZero() {
		return iss.Updated.UTC()
	}
	if iss.Closed != nil && !iss.Closed.IsZero() {
		return iss.Closed.UTC()
	}
	if !iss.Created.IsZero() {
		return iss.Created.UTC()
	}
	return time.Time{}
}

func renderGiteaIssueMarkdown(
	iss *gitea.Issue,
	externalID, externalURL, author, assignee, milestone string,
	labels []string,
	mappedStatus string,
) string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(strings.TrimSpace(iss.Title))
	b.WriteString("\n\n")

	b.WriteString("| 字段 | 值 |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| 编号 | `%s` |\n", externalID)
	fmt.Fprintf(&b, "| Gitea 状态 | `%s`（看板映射：`%s`） |\n", iss.State, mappedStatus)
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
	if ts := formatValueTime(iss.Created); ts != "" {
		fmt.Fprintf(&b, "| 创建时间 | `%s` |\n", ts)
	}
	if ts := formatValueTime(iss.Updated); ts != "" {
		fmt.Fprintf(&b, "| 更新时间 | `%s` |\n", ts)
	}
	if ts := formatOptionalTime(iss.Closed); ts != "" {
		fmt.Fprintf(&b, "| 关闭时间 | `%s` |\n", ts)
	}
	if externalURL != "" {
		fmt.Fprintf(&b, "| 原始链接 | [%s](%s) |\n", externalURL, externalURL)
	}
	b.WriteString("\n---\n\n")

	body := strings.TrimSpace(iss.Body)
	if body == "" {
		b.WriteString("_（该 Issue 暂无正文描述）_\n")
	} else {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

func renderGiteaCommentsMarkdown(externalID string, comments []*gitea.Comment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s 讨论评论（共 %d 条）\n\n", externalID, len(comments))
	for idx, c := range comments {
		author := "unknown"
		if c.Poster != nil {
			author = firstNonEmptyStr(c.Poster.UserName, c.Poster.FullName, "unknown")
		} else if orig := strings.TrimSpace(c.OriginalAuthor); orig != "" {
			author = orig
		}
		ts := formatValueTime(c.Created)
		fmt.Fprintf(&b, "## #%d @%s", idx+1, author)
		if ts != "" {
			fmt.Fprintf(&b, " · `%s`", ts)
		}
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(c.Body))
		b.WriteString("\n\n---\n\n")
	}
	return b.String()
}

func buildGiteaMetaFingerprint(
	iss *gitea.Issue,
	status, priority string,
	archived bool,
	labels []string,
	issueDocHash string,
) string {
	parts := []string{
		strconv.FormatInt(iss.ID, 10),
		string(iss.State),
		status,
		priority,
		strconv.FormatBool(archived),
		strings.TrimSpace(iss.Title),
		formatValueTime(iss.Updated),
		formatOptionalTime(iss.Closed),
		strconv.Itoa(iss.Comments),
		giteaIssueAssignee(iss),
		strings.Join(labels, ","),
		issueDocHash,
	}
	return sha256HexString(strings.Join(parts, "|"))
}

func formatGiteaError(err error, resp *gitea.Response, token string) string {
	if resp != nil && resp.Response != nil {
		code := resp.StatusCode
		switch code {
		case http.StatusUnauthorized:
			return "Gitea 认证失败（401 Unauthorized）：请检查 Access Token 是否有效或已过期"
		case http.StatusForbidden:
			return "Gitea 权限不足（403 Forbidden）：请确认 Token 具备 read:issue 与 read:user 权限"
		case http.StatusNotFound:
			return "Gitea 资源未找到（404 Not Found）：请检查实例地址或 owner/repo 路径是否正确"
		case http.StatusTooManyRequests:
			return "Gitea 接口触发限流（429 Too Many Requests）：请稍后重试或调大轮询间隔"
		default:
			if code >= 500 {
				return fmt.Sprintf("Gitea 服务端异常（HTTP %d）：请稍后重试", code)
			}
		}
	}
	if err == nil {
		return "未知 Gitea 请求错误"
	}
	return fmt.Sprintf("无法连接 Gitea 实例：%s", redactTokenText(err.Error(), token))
}

func formatValueTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func splitOwnerRepo(raw string) (string, string, bool) {
	trimmed := strings.Trim(strings.TrimSpace(raw), "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 {
		return "", "", false
	}
	owner := strings.TrimSpace(parts[0])
	repo := strings.TrimSpace(parts[1])
	if owner == "" || repo == "" {
		return "", "", false
	}
	return owner, repo, true
}

func parseRepoFromIssueURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Path == "" {
		return ""
	}
	p := strings.Trim(u.Path, "/")
	// 支持 /api/v1/repos/{owner}/{repo}/issues/{n}、/repos/{owner}/{repo}/issues/{n} 或 /{owner}/{repo}/issues/{n}
	if idx := strings.Index(p, "/repos/"); idx >= 0 {
		rest := p[idx+len("/repos/"):]
		segs := strings.Split(rest, "/")
		if len(segs) >= 2 && segs[0] != "" && segs[1] != "" {
			return segs[0] + "/" + segs[1]
		}
	}
	if strings.HasPrefix(p, "repos/") {
		segs := strings.Split(strings.TrimPrefix(p, "repos/"), "/")
		if len(segs) >= 2 && segs[0] != "" && segs[1] != "" {
			return segs[0] + "/" + segs[1]
		}
	}
	if idx := strings.Index(p, "/issues/"); idx > 0 {
		prefix := strings.Trim(p[:idx], "/")
		if strings.Count(prefix, "/") == 1 {
			return prefix
		}
	}
	return ""
}

var reSlugUnsafe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func sanitizeRelDirSlug(repoFull string) string {
	cleaned := strings.ToLower(strings.TrimSpace(repoFull))
	cleaned = strings.ReplaceAll(cleaned, "/", "-")
	cleaned = reSlugUnsafe.ReplaceAllString(cleaned, "-")
	cleaned = strings.Trim(cleaned, "-.")
	if cleaned == "" {
		return "repo"
	}
	if len(cleaned) > 64 {
		sum := sha256HexString(repoFull)
		cleaned = cleaned[:48] + "-" + sum[:12]
	}
	return cleaned
}

func redactTokenText(msg, token string) string {
	t := strings.TrimSpace(token)
	if t != "" {
		msg = strings.ReplaceAll(msg, t, "[REDACTED]")
	}
	return msg
}
