package tasksource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	gitlab "gitlab.com/gitlab-org/api/client-go/v3"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

const (
	gitlabPageSize       = 100
	gitlabMaxPagesPerReq = 20
	gitlabMaxNotePages   = 10
	gitlabDefaultTimeout = 20 * time.Second
)

// GitLabProviderOptions 配置 GitLab Provider 的 HTTP 客户端与测试选项。
type GitLabProviderOptions struct {
	HTTPClient     *http.Client
	DisableRetries bool
}

// GitLabProvider 使用 GitLab 官方 Go SDK v3 对接通用 GitLab REST API v4（兼容 gitlab.com 与任意自托管实例）。
type GitLabProvider struct {
	httpClient     *http.Client
	disableRetries bool
}

// NewGitLabProvider 创建通用 GitLab Issues 只读任务源 Provider。
func NewGitLabProvider(opts ...GitLabProviderOptions) *GitLabProvider {
	p := &GitLabProvider{}
	if len(opts) > 0 {
		p.httpClient = opts[0].HTTPClient
		p.disableRetries = opts[0].DisableRetries
	}
	return p
}

// Kind 返回平台类型 gitlab。
func (p *GitLabProvider) Kind() core.TaskSourceKind {
	return core.TaskSourceGitLab
}

func (p *GitLabProvider) newClient(cfg core.TaskSourceConfig) (*gitlab.Client, string, error) {
	baseURL := cfg.NormalizedBaseURL()
	if baseURL == "" {
		return nil, "", errors.New("invalid base_url: must be a valid http:// or https:// URL")
	}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		return nil, "", errors.New("gitlab access token is required")
	}

	httpClient := p.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: gitlabDefaultTimeout}
	}

	clientOpts := []gitlab.ClientOptionFunc{
		gitlab.WithBaseURL(baseURL),
		gitlab.WithHTTPClient(httpClient),
	}
	if p.disableRetries {
		clientOpts = append(clientOpts, gitlab.WithoutRetries())
	}

	client, err := gitlab.NewClient(token, clientOpts...)
	if err != nil {
		return nil, "", fmt.Errorf("init gitlab client: %w", err)
	}

	host := ""
	if u, parseErr := url.Parse(baseURL); parseErr == nil {
		host = u.Host
	}
	return client, host, nil
}

// TestConnection 校验 GitLab 实例可达性与 Token 有效性，返回当前认证用户与可见 Issue 预览计数。
func (p *GitLabProvider) TestConnection(ctx context.Context, cfg core.TaskSourceConfig) (TestResult, error) {
	client, _, err := p.newClient(cfg)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, err
	}

	user, resp, err := client.Users.CurrentUser(gitlab.WithContext(ctx))
	if err != nil {
		msg := formatGitLabError(err, resp)
		return TestResult{OK: false, Message: msg}, errors.New(msg)
	}

	scopes := cfg.EffectiveScopes()
	firstScope := scopes[0]
	state := "opened"
	var labelsOpt *gitlab.LabelOptions
	if len(cfg.FilterLabels) > 0 {
		lo := gitlab.LabelOptions(cfg.FilterLabels)
		labelsOpt = &lo
	}

	previewCount := 0
	if len(cfg.ProjectIDs) > 0 {
		issues, listResp, listErr := client.Issues.ListProjectIssues(
			strings.TrimSpace(cfg.ProjectIDs[0]),
			&gitlab.ListProjectIssuesOptions{
				ListOptions: gitlab.ListOptions{Page: 1, PerPage: 1},
				Scope:       new(firstScope),
				State:       new(state),
				Labels:      labelsOpt,
			},
			gitlab.WithContext(ctx),
		)
		if listErr != nil {
			msg := formatGitLabError(listErr, listResp)
			return TestResult{OK: false, Username: user.Username, Message: msg}, errors.New(msg)
		}
		previewCount = extractPreviewCount(listResp, len(issues))
	} else if len(cfg.GroupIDs) > 0 {
		issues, listResp, listErr := client.Issues.ListGroupIssues(
			strings.TrimSpace(cfg.GroupIDs[0]),
			&gitlab.ListGroupIssuesOptions{
				ListOptions: gitlab.ListOptions{Page: 1, PerPage: 1},
				Scope:       new(firstScope),
				State:       new(state),
				Labels:      labelsOpt,
			},
			gitlab.WithContext(ctx),
		)
		if listErr != nil {
			msg := formatGitLabError(listErr, listResp)
			return TestResult{OK: false, Username: user.Username, Message: msg}, errors.New(msg)
		}
		previewCount = extractPreviewCount(listResp, len(issues))
	} else {
		issues, listResp, listErr := client.Issues.ListIssues(
			&gitlab.ListIssuesOptions{
				ListOptions: gitlab.ListOptions{Page: 1, PerPage: 1},
				Scope:       new(firstScope),
				State:       new(state),
				Labels:      labelsOpt,
			},
			gitlab.WithContext(ctx),
		)
		if listErr != nil {
			msg := formatGitLabError(listErr, listResp)
			return TestResult{OK: false, Username: user.Username, Message: msg}, errors.New(msg)
		}
		previewCount = extractPreviewCount(listResp, len(issues))
	}

	displayUser := strings.TrimSpace(user.Username)
	if displayUser == "" {
		displayUser = strings.TrimSpace(user.Name)
	}
	return TestResult{
		OK:           true,
		Username:     displayUser,
		PreviewCount: previewCount,
		Message:      fmt.Sprintf("已认证为 @%s，当前范围可见至少 %d 条打开中的 Issue", displayUser, previewCount),
	}, nil
}

// Sync 按配置的 scopes（默认 assigned_to_me + created_by_me 合并去重）拉取 GitLab Issues，
// 投影任务元数据、issue.md 正文与 comments.md 讨论评论为标准 workspace.SyncPayload。
func (p *GitLabProvider) Sync(ctx context.Context, cfg core.TaskSourceConfig, cursor SyncCursor) (workspace.SyncPayload, error) {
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
	wsName := strings.TrimSpace(cfg.Name)
	if wsName == "" {
		wsName = host
	}
	if wsName == "" {
		wsName = wsID
	}

	payload := workspace.SyncPayload{
		Workspace: workspace.SyncWorkspaceMeta{
			ID:          wsID,
			Name:        wsName,
			ExplicitID:  true,
			Kind:        workspace.FrameworkGitLab,
			DataDirName: "gitlab",
			SourceHost:  host,
			SourceMode:  "external",
		},
	}

	issuesByKey := map[string]*gitlab.Issue{}
	scopes := cfg.EffectiveScopes()
	includeClosedDays := cfg.EffectiveIncludeClosedDays()
	targetExtID := strings.TrimSpace(cursor.TargetExternalID)
	isSingleTarget := targetExtID != ""
	isIncremental := !cursor.UpdatedAfter.IsZero() || isSingleTarget

	emitProgress := func(phase, message string, current, total int) {
		if cursor.OnProgress != nil {
			cursor.OnProgress(phase, message, current, total)
		}
	}

	if isSingleTarget {
		// 单条工单强制刷新：直接拉取目标 Issue 与评论，跳过 ExistingHashes 避免旧缓存阻断修复，且绝不删除其他工单。
		cursor.ExistingHashes = nil
		repoPath, iid, parseErr := parseTargetExternalID(targetExtID)
		if parseErr != nil {
			return workspace.SyncPayload{}, parseErr
		}
		emitProgress("fetching", fmt.Sprintf("正在拉取 GitLab 工单 %s…", targetExtID), 0, 1)
		iss, resp, fetchErr := client.Issues.GetIssue(repoPath, iid, gitlab.WithContext(ctx))
		if fetchErr != nil {
			if resp != nil && (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone) {
				// 二次校验所属项目仍存在且当前 Token 有访问权限，避免将权限失效误判为工单删除
				proj, projResp, projErr := client.Projects.GetProject(repoPath, nil, gitlab.WithContext(ctx))
				if projErr == nil && proj != nil && (projResp == nil || projResp.StatusCode == http.StatusOK) {
					relDir := strings.TrimSpace(cursor.TargetRelDir)
					if relDir == "" && proj.ID > 0 {
						relDir = fmt.Sprintf("p%d-i%d", proj.ID, iid)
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
			return workspace.SyncPayload{}, errors.New(formatGitLabError(fetchErr, resp))
		}
		if iss != nil {
			issuesByKey[gitlabIssueDedupKey(iss)] = iss
		}
	} else {
		type queryPass struct {
			state        string
			updatedAfter *time.Time
		}
		var passes []queryPass
		if isIncremental {
			// 增量模式一次拉取 state=all + updated_after，能准确捕获新建、修改和刚关闭的 Issue。
			ua := cursor.UpdatedAfter.UTC()
			st := "all"
			if includeClosedDays <= 0 {
				st = "opened"
			}
			passes = append(passes, queryPass{state: st, updatedAfter: &ua})
		} else {
			passes = append(passes, queryPass{state: "opened"})
			if includeClosedDays > 0 {
				cutoff := now.AddDate(0, 0, -includeClosedDays).UTC()
				passes = append(passes, queryPass{state: "closed", updatedAfter: &cutoff})
			}
		}

		var labelsOpt *gitlab.LabelOptions
		if len(cfg.FilterLabels) > 0 {
			lo := gitlab.LabelOptions(cfg.FilterLabels)
			labelsOpt = &lo
		}

		emitProgress("fetching", "正在连接 GitLab 拉取 Issue 列表…", 0, 0)
		for _, pass := range passes {
			for _, scope := range scopes {
				fetched, fetchErr := p.fetchIssuesForScope(ctx, client, cfg, scope, pass.state, pass.updatedAfter, labelsOpt)
				if fetchErr != nil {
					return workspace.SyncPayload{}, fetchErr
				}
				for _, iss := range fetched {
					if iss == nil {
						continue
					}
					key := gitlabIssueDedupKey(iss)
					if existing, ok := issuesByKey[key]; ok {
						// 合并去重时保留更新时间更新的那份快照
						if issueUpdatedAt(iss).After(issueUpdatedAt(existing)) {
							issuesByKey[key] = iss
						}
						continue
					}
					issuesByKey[key] = iss
				}
				emitProgress("fetching", fmt.Sprintf("已拉取 %d 条 Issue（状态 %s）…", len(issuesByKey), pass.state), len(issuesByKey), 0)
			}
		}
	}

	// 按 key 排序保证输出稳定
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
		emitProgress("comments", fmt.Sprintf("正在同步正文与评论（0/%d）…", totalIssues), 0, totalIssues)
	}

	for idx, k := range keys {
		iss := issuesByKey[k]
		if idx == totalIssues-1 || time.Since(lastProgressAt) >= 350*time.Millisecond {
			lastProgressAt = time.Now()
			emitProgress("comments", fmt.Sprintf("正在处理 Issue 正文与评论（%d/%d）…", idx+1, totalIssues), idx+1, totalIssues)
		}
		relDir := gitlabIssueRelDir(iss)
		seenTaskRelDirs[relDir] = true

		labels := cleanGitLabLabels(iss.Labels)
		status, archived := ResolveStatus(iss.State, labels, cfg.Mapping)
		priority := ResolvePriority(labels, cfg.Mapping)

		externalID := gitlabExternalID(iss)
		externalURL := SanitizeExternalURL(iss.WebURL)
		author := ""
		if iss.Author != nil {
			author = firstNonEmptyStr(iss.Author.Username, iss.Author.Name)
		}
		assignee := gitlabIssueAssignee(iss)
		milestone := ""
		if iss.Milestone != nil {
			milestone = strings.TrimSpace(iss.Milestone.Title)
		}

		createdStr := formatOptionalTime(iss.CreatedAt)
		updatedStr := formatOptionalTime(iss.UpdatedAt)
		closedStr := formatOptionalTime(iss.ClosedAt)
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

		mtimeNs := issueUpdatedAt(iss).UnixNano()
		if mtimeNs <= 0 {
			mtimeNs = now.UnixNano()
		}

		issueDocRel := relDir + "/issue.md"
		commentsDocRel := relDir + "/comments.md"
		seenDocRelPaths[issueDocRel] = true

		// 构造 issue.md 正文
		issueMarkdown := renderGitLabIssueMarkdown(iss, externalID, externalURL, author, assignee, milestone, labels, status)
		issueDocHash := sha256HexString(issueMarkdown)

		// 决定是否拉取或复用 comments.md
		docPaths := []string{issueDocRel}
		var commentsMarkdown string
		var commentsHash string
		hasCommentsDoc := false

		// 只有在评论数 > 0 且首次或任务本身发生变化时才拉取评论，减少 API 调用
		taskMetaFingerprint := buildGitLabMetaFingerprint(iss, status, priority, archived, labels, issueDocHash)
		prevTaskHash := ""
		if cursor.ExistingHashes != nil {
			prevTaskHash = cursor.ExistingHashes["task_json:"+relDir]
		}
		prevCommentsHash := ""
		if cursor.ExistingHashes != nil {
			prevCommentsHash = cursor.ExistingHashes["task_doc:"+commentsDocRel]
		}

		if iss.UserNotesCount > 0 {
			if prevTaskHash != "" && prevTaskHash == taskMetaFingerprint && prevCommentsHash != "" {
				// 未变更且已有评论文档：保留引用，无需重新拉取远端 notes
				hasCommentsDoc = true
				seenDocRelPaths[commentsDocRel] = true
				docPaths = append(docPaths, commentsDocRel)
			} else if iss.ProjectID > 0 && iss.IID > 0 {
				notes, notesErr := p.fetchIssueNotes(ctx, client, iss.ProjectID, iss.IID, cfg.IncludeSystemNotes)
				if notesErr == nil && len(notes) > 0 {
					commentsMarkdown = renderGitLabCommentsMarkdown(iss, externalID, notes)
					commentsHash = sha256HexString(commentsMarkdown)
					hasCommentsDoc = true
					seenDocRelPaths[commentsDocRel] = true
					docPaths = append(docPaths, commentsDocRel)
				}
			}
		}

		// 若 issue.md 发生变更或尚不存在则写入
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

		// 如果原先有 comments.md 但本轮评论已被清空（全被过滤或删除），清理旧评论文档
		if !hasCommentsDoc && prevCommentsHash != "" {
			payload.DeletedTaskDocs = append(payload.DeletedTaskDocs, commentsDocRel)
		}

		if prevTaskHash != taskMetaFingerprint || (hasCommentsDoc && prevCommentsHash != commentsHash && commentsHash != "") {
			descSummary := summarizeDescription(iss.Description, 240)
			node := workspace.TaskNode{
				SourceKind:   string(core.TaskSourceGitLab),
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
				Repos:        gitlabIssueRepos(externalID, externalURL),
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

	// 全量同步时清理已离开拉取范围的陈旧 Issue 与文档（增量同步不做删除避免误删未改动项）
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

func (p *GitLabProvider) fetchIssuesForScope(
	ctx context.Context,
	client *gitlab.Client,
	cfg core.TaskSourceConfig,
	scope string,
	state string,
	updatedAfter *time.Time,
	labels *gitlab.LabelOptions,
) ([]*gitlab.Issue, error) {
	var all []*gitlab.Issue

	// 1. 按指定项目拉取
	if len(cfg.ProjectIDs) > 0 {
		for _, rawPID := range cfg.ProjectIDs {
			pid := strings.TrimSpace(rawPID)
			if pid == "" {
				continue
			}
			var page int64 = 1
			for pIdx := 0; pIdx < gitlabMaxPagesPerReq; pIdx++ {
				issues, resp, err := client.Issues.ListProjectIssues(
					pid,
					&gitlab.ListProjectIssuesOptions{
						ListOptions:  gitlab.ListOptions{Page: page, PerPage: gitlabPageSize},
						Scope:        new(scope),
						State:        new(state),
						Labels:       labels,
						OrderBy:      new("updated_at"),
						Sort:         new("desc"),
						UpdatedAfter: updatedAfter,
					},
					gitlab.WithContext(ctx),
				)
				if err != nil {
					return nil, errors.New(formatGitLabError(err, resp))
				}
				all = append(all, issues...)
				if resp == nil || resp.NextPage == 0 || len(issues) == 0 {
					break
				}
				page = resp.NextPage
			}
		}
		return all, nil
	}

	// 2. 按指定群组拉取
	if len(cfg.GroupIDs) > 0 {
		for _, rawGID := range cfg.GroupIDs {
			gid := strings.TrimSpace(rawGID)
			if gid == "" {
				continue
			}
			var page int64 = 1
			for pIdx := 0; pIdx < gitlabMaxPagesPerReq; pIdx++ {
				issues, resp, err := client.Issues.ListGroupIssues(
					gid,
					&gitlab.ListGroupIssuesOptions{
						ListOptions:  gitlab.ListOptions{Page: page, PerPage: gitlabPageSize},
						Scope:        new(scope),
						State:        new(state),
						Labels:       labels,
						OrderBy:      new("updated_at"),
						Sort:         new("desc"),
						UpdatedAfter: updatedAfter,
					},
					gitlab.WithContext(ctx),
				)
				if err != nil {
					return nil, errors.New(formatGitLabError(err, resp))
				}
				all = append(all, issues...)
				if resp == nil || resp.NextPage == 0 || len(issues) == 0 {
					break
				}
				page = resp.NextPage
			}
		}
		return all, nil
	}

	// 3. 全局拉取（默认 assigned_to_me / created_by_me）
	var page int64 = 1
	for pIdx := 0; pIdx < gitlabMaxPagesPerReq; pIdx++ {
		issues, resp, err := client.Issues.ListIssues(
			&gitlab.ListIssuesOptions{
				ListOptions:  gitlab.ListOptions{Page: page, PerPage: gitlabPageSize},
				Scope:        new(scope),
				State:        new(state),
				Labels:       labels,
				OrderBy:      new("updated_at"),
				Sort:         new("desc"),
				UpdatedAfter: updatedAfter,
			},
			gitlab.WithContext(ctx),
		)
		if err != nil {
			return nil, errors.New(formatGitLabError(err, resp))
		}
		all = append(all, issues...)
		if resp == nil || resp.NextPage == 0 || len(issues) == 0 {
			break
		}
		page = resp.NextPage
	}
	return all, nil
}

func (p *GitLabProvider) fetchIssueNotes(
	ctx context.Context,
	client *gitlab.Client,
	projectID int64,
	issueIID int64,
	includeSystem bool,
) ([]*gitlab.Note, error) {
	var out []*gitlab.Note
	var page int64 = 1
	for pIdx := 0; pIdx < gitlabMaxNotePages; pIdx++ {
		notes, resp, err := client.Notes.ListIssueNotes(
			projectID,
			issueIID,
			&gitlab.ListIssueNotesOptions{
				ListOptions: gitlab.ListOptions{Page: page, PerPage: gitlabPageSize},
				OrderBy:     new("created_at"),
				Sort:        new("asc"),
			},
			gitlab.WithContext(ctx),
		)
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			if n == nil {
				continue
			}
			if n.System && !includeSystem {
				continue
			}
			if strings.TrimSpace(n.Body) == "" {
				continue
			}
			out = append(out, n)
		}
		if resp == nil || resp.NextPage == 0 || len(notes) == 0 {
			break
		}
		page = resp.NextPage
	}
	return out, nil
}

func formatGitLabError(err error, resp *gitlab.Response) string {
	if resp != nil && resp.Response != nil {
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return "GitLab 鉴权失败（HTTP 401）：请检查 Personal Access Token 是否有效或已过期"
		case http.StatusForbidden:
			return "GitLab 权限不足（HTTP 403）：Token 需要至少具备 read_api 权限"
		case http.StatusTooManyRequests:
			return "GitLab API 触发限流（HTTP 429）：请稍后重试或调大轮询间隔"
		default:
			if resp.StatusCode >= 500 {
				return fmt.Sprintf("GitLab 服务端异常（HTTP %d）：实例暂时不可用", resp.StatusCode)
			}
			return fmt.Sprintf("GitLab API 请求失败（HTTP %d）", resp.StatusCode)
		}
	}
	return fmt.Sprintf("无法连接 GitLab 实例：%v", err)
}

func extractPreviewCount(resp *gitlab.Response, fallbackLen int) int {
	if resp != nil && resp.TotalItems > 0 {
		return int(resp.TotalItems)
	}
	return fallbackLen
}

func gitlabIssueDedupKey(iss *gitlab.Issue) string {
	if iss.ID > 0 {
		return fmt.Sprintf("id:%d", iss.ID)
	}
	return fmt.Sprintf("p:%d:i:%d", iss.ProjectID, iss.IID)
}

func gitlabIssueRelDir(iss *gitlab.Issue) string {
	if iss.ProjectID > 0 && iss.IID > 0 {
		return fmt.Sprintf("p%d-i%d", iss.ProjectID, iss.IID)
	}
	return fmt.Sprintf("id-%d", iss.ID)
}

func gitlabExternalID(iss *gitlab.Issue) string {
	if iss.References != nil {
		if full := strings.TrimSpace(iss.References.Full); full != "" {
			return full
		}
		if rel := strings.TrimSpace(iss.References.Relative); rel != "" {
			return rel
		}
		if short := strings.TrimSpace(iss.References.Short); short != "" {
			return short
		}
	}
	if iss.IID > 0 {
		return fmt.Sprintf("#%d", iss.IID)
	}
	return fmt.Sprintf("#%d", iss.ID)
}

func gitlabIssueRepos(externalID, externalURL string) []string {
	if idx := strings.Index(externalID, "#"); idx > 0 {
		if repo := strings.TrimSpace(externalID[:idx]); repo != "" {
			return []string{repo}
		}
	}
	if u, err := url.Parse(strings.TrimSpace(externalURL)); err == nil && u.Path != "" {
		if idx := strings.Index(u.Path, "/-/issues/"); idx > 0 {
			if repo := strings.Trim(u.Path[:idx], "/"); repo != "" {
				return []string{repo}
			}
		}
	}
	return nil
}

func gitlabIssueAssignee(iss *gitlab.Issue) string {
	for _, a := range iss.Assignees {
		if a != nil {
			if name := firstNonEmptyStr(a.Username, a.Name); name != "" {
				return name
			}
		}
	}
	if iss.Assignee != nil {
		return firstNonEmptyStr(iss.Assignee.Username, iss.Assignee.Name)
	}
	return ""
}

func cleanGitLabLabels(labels gitlab.Labels) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range labels {
		lb := strings.TrimSpace(raw)
		if lb == "" {
			continue
		}
		k := strings.ToLower(lb)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, lb)
	}
	return out
}

func issueUpdatedAt(iss *gitlab.Issue) time.Time {
	if iss.UpdatedAt != nil && !iss.UpdatedAt.IsZero() {
		return iss.UpdatedAt.UTC()
	}
	if iss.ClosedAt != nil && !iss.ClosedAt.IsZero() {
		return iss.ClosedAt.UTC()
	}
	if iss.CreatedAt != nil && !iss.CreatedAt.IsZero() {
		return iss.CreatedAt.UTC()
	}
	return time.Time{}
}

func formatOptionalTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

var (
	reHTMLComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	reHTMLTag     = regexp.MustCompile(`</?[a-zA-Z][a-zA-Z0-9-]*(?:\s+[^<>]*)?>`)
)

func summarizeDescription(raw string, maxRunes int) string {
	cleaned := reHTMLComment.ReplaceAllString(raw, "\n")
	cleaned = reHTMLTag.ReplaceAllString(cleaned, " ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}
	// 取前几行非空摘要，去掉明显 Markdown 标题符号
	lines := strings.Split(cleaned, "\n")
	var parts []string
	for _, ln := range lines {
		s := strings.TrimSpace(strings.TrimLeft(ln, "#>-* "))
		if s == "" {
			continue
		}
		parts = append(parts, s)
		if len(parts) >= 3 {
			break
		}
	}
	joined := strings.Join(parts, " ")
	runes := []rune(joined)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return joined
}

func renderGitLabIssueMarkdown(
	iss *gitlab.Issue,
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
	fmt.Fprintf(&b, "| GitLab 状态 | `%s`（看板映射：`%s`） |\n", iss.State, mappedStatus)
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
	if ts := formatOptionalTime(iss.CreatedAt); ts != "" {
		fmt.Fprintf(&b, "| 创建时间 | `%s` |\n", ts)
	}
	if ts := formatOptionalTime(iss.UpdatedAt); ts != "" {
		fmt.Fprintf(&b, "| 更新时间 | `%s` |\n", ts)
	}
	if ts := formatOptionalTime(iss.ClosedAt); ts != "" {
		fmt.Fprintf(&b, "| 关闭时间 | `%s` |\n", ts)
	}
	if externalURL != "" {
		fmt.Fprintf(&b, "| 原始链接 | [%s](%s) |\n", externalURL, externalURL)
	}
	b.WriteString("\n---\n\n")

	body := strings.TrimSpace(iss.Description)
	if body == "" {
		b.WriteString("_（该 Issue 暂无正文描述）_\n")
	} else {
		b.WriteString(body)
		b.WriteString("\n")
	}
	return b.String()
}

func renderGitLabCommentsMarkdown(iss *gitlab.Issue, externalID string, notes []*gitlab.Note) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s 讨论评论（共 %d 条）\n\n", externalID, len(notes))
	for idx, n := range notes {
		author := firstNonEmptyStr(n.Author.Username, n.Author.Name, "unknown")
		ts := formatOptionalTime(n.CreatedAt)
		tag := ""
		if n.System {
			tag = " · 系统动态"
		}
		fmt.Fprintf(&b, "## #%d @%s", idx+1, author)
		if ts != "" {
			fmt.Fprintf(&b, " · `%s`", ts)
		}
		b.WriteString(tag)
		b.WriteString("\n\n")
		b.WriteString(strings.TrimSpace(n.Body))
		b.WriteString("\n\n---\n\n")
	}
	return b.String()
}

func buildGitLabMetaFingerprint(
	iss *gitlab.Issue,
	status, priority string,
	archived bool,
	labels []string,
	issueDocHash string,
) string {
	parts := []string{
		strconv.FormatInt(iss.ID, 10),
		iss.State,
		status,
		priority,
		strconv.FormatBool(archived),
		strings.TrimSpace(iss.Title),
		formatOptionalTime(iss.UpdatedAt),
		formatOptionalTime(iss.ClosedAt),
		strconv.FormatInt(iss.UserNotesCount, 10),
		gitlabIssueAssignee(iss),
		strings.Join(labels, ","),
		issueDocHash,
	}
	return sha256HexString(strings.Join(parts, "|"))
}

func sha256HexString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
