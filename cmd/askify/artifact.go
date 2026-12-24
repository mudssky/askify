package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

type artifactCreateResult struct {
	core.StandaloneArtifact
	PreviewURL   string `json:"preview_url,omitempty"`
	WorkbenchURL string `json:"workbench_url"`
}

const (
	flagNameProject   = "project"
	flagNameKind      = "kind"
	flagNameMilestone = "milestone"
	flagNamePriority  = "priority"
	flagNameTask      = "task"
	flagNameRoadmap   = "roadmap"
)

func resolveCLITaskRef(taskFlag, issueFlag string) *core.TaskRef {
	if s := strings.TrimSpace(taskFlag); s != "" {
		return core.ParseTaskRefString(s, false)
	}
	if s := strings.TrimSpace(issueFlag); s != "" {
		return core.ParseTaskRefString(s, true)
	}
	for _, envKey := range []string{"ASKIFY_TASK", "FERNFLOW_TASK"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return core.ParseTaskRefString(v, false)
		}
	}
	return nil
}

func (c *apiClient) createArtifact(ctx context.Context, req core.CreateArtifactRequest) (*artifactCreateResult, error) {
	var out artifactCreateResult
	if err := c.doJSON(ctx, http.MethodPost, "/api/artifacts", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) replaceArtifactContent(ctx context.Context, id string, req core.ReplaceArtifactContentRequest) (*artifactCreateResult, error) {
	var out artifactCreateResult
	if err := c.doJSON(ctx, http.MethodPut, "/api/artifacts/"+url.PathEscape(strings.TrimSpace(id))+"/content", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) listArtifacts(ctx context.Context, q url.Values) (*core.ArtifactListResult, error) {
	endpoint := "/api/artifacts"
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var out core.ArtifactListResult
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *apiClient) deleteArtifact(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/api/artifacts/"+url.PathEscape(id), nil, nil)
}

func runArtifact(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printArtifactUsage(ioSet.out)
		return nil
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	switch sub {
	case "push", "upload", "share", "add":
		return runArtifactPush(rest, ioSet)
	case "update", "replace", "repush":
		return runArtifactUpdate(rest, ioSet)
	case "list", "ls":
		return runArtifactList(rest, ioSet)
	case "download", "pull":
		return runArtifactDownload(rest, ioSet)
	case "copy", "cp":
		return runArtifactCopy(rest, ioSet)
	case "delete", "rm", "remove":
		return runArtifactDelete(rest, ioSet)
	default:
		// 便捷语法：若第一个参数本身是本地路径或 URL，直接视为 push
		if strings.HasPrefix(sub, "http://") || strings.HasPrefix(sub, "https://") {
			return runArtifactPush(args, ioSet)
		}
		if _, err := os.Stat(args[0]); err == nil {
			return runArtifactPush(args, ioSet)
		}
		printArtifactUsage(ioSet.err)
		return fmt.Errorf("unknown artifact subcommand %q (expected push|update|list|download|copy|delete)", sub)
	}
}

func printArtifactUsage(w io.Writer) {
	fmt.Fprintln(w, `askify artifact — 统一产物管理中心 CLI（非阻塞直推、原地重推、检索与管理，不占待审红点）

用法:
  askify artifact push [PATH|URL] [--file PATH | --url URL | --inline TEXT | --stdin]
                       [--replace <artifact-id>] [--title TITLE] [--desc DESC] [--project NAME]
                       [--tags a,b] [--kind KIND] [--pinned] [--force-upload] [--json]
  askify artifact update <artifact-id> [PATH|URL] [--file PATH | --url URL | --inline TEXT | --stdin]
                         [--title TITLE] [--desc DESC] [--kind KIND] [--force-upload] [--json]
  askify share         <PATH|URL> [同 artifact push 参数]
  askify artifact list [--kind KIND] [--source-group standalone|review|note]
                       [--project NAME] [--tag TAG] [--adopted adopted|rejected|pending|standalone]
                       [--q KEYWORD] [--pinned] [--flat] [--limit N] [--json]
  askify artifact download <artifact-id> [-o PATH] [--archive] [--format zip|tar.gz] [--json]
  askify artifact copy <artifact-id...> --to <profile|url> [--from PROFILE] [--folder PATH] [--share readonly] [--json]
  askify artifact delete <artifact-id>`)
}

// runArtifactUpdate 作为 `askify artifact push --replace <artifact-id>` 的直观入口：
// 提取首个位置参数作为目标产物 ID，复用同一套上传与原地替换逻辑，保留原 ID 与全部已有分享链接。
func runArtifactUpdate(args []string, ioSet cliIO) error {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			printArtifactUsage(ioSet.out)
			return nil
		}
	}
	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "file": true,
		"url": true, "inline": true, "title": true, "desc": true,
		"description": true, flagNameProject: true, "folder": true, "entry": true, flagNameTask: true, "issue": true,
		"host": true, "source": true, flagNameKind: true, "tag": true, "tags": true,
		"replace": true, "update": true,
	})
	idIdx := -1
	for i := 0; i < len(normalized); i++ {
		arg := normalized[i]
		if !strings.HasPrefix(arg, "-") {
			idIdx = i
			break
		}
		// 跳过带值 flag
		if !strings.Contains(arg, "=") && arg != "--stdin" && arg != "--bundle-single" && arg != "--pinned" && arg != "--final" && arg != "--force-upload" && arg != "--json" {
			i++
		}
	}
	if idIdx < 0 {
		return errors.New("artifact update requires <artifact-id> and a file/dir path, --url, --inline, or --stdin")
	}
	targetID := strings.TrimSpace(normalized[idIdx])
	forwarded := make([]string, 0, len(normalized)+1)
	forwarded = append(forwarded, "--replace", targetID)
	forwarded = append(forwarded, normalized[:idIdx]...)
	forwarded = append(forwarded, normalized[idIdx+1:]...)
	return runArtifactPush(forwarded, ioSet)
}

func runArtifactPush(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("artifact push", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag      string
		tokenFlag       string
		configFlag      string
		fileFlag        string
		urlFlag         string
		inlineFlag      string
		stdinFlag       bool
		titleFlag       string
		descFlag        string
		projectFlag     string
		hostFlag        string
		sourceFlag      string
		kindFlag        string
		tagsFlags       stringSliceFlag
		pinnedFlag      bool
		forceUploadFlag bool
		jsonFlag        bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&fileFlag, "file", "", "本地文件或静态原型目录路径（自动上传为 Blob）")
	fs.StringVar(&urlFlag, "url", "", "外部可访问链接（http/https）")
	fs.StringVar(&inlineFlag, "inline", "", "直接内联文本/Markdown 内容")
	fs.BoolVar(&stdinFlag, "stdin", false, "从标准输入读取内联文本内容")
	fs.StringVar(&titleFlag, "title", "", "产物标题（省略时自动使用文件名或 URL）")
	fs.StringVar(&descFlag, "desc", "", "产物简要说明")
	fs.StringVar(&descFlag, "description", "", "同 --desc")
	var (
		taskFlag         string
		issueFlag        string
		folderFlag       string
		entryFlag        string
		replaceFlag      string
		bundleSingleFlag bool
		finalFlag        bool
	)
	fs.StringVar(&replaceFlag, "replace", "", "原地重推覆盖指定产物 ID 的内容（保留 ID、归类与已有分享链接）")
	fs.StringVar(&replaceFlag, "update", "", "同 --replace")
	fs.StringVar(&projectFlag, "project", "", "所属项目名")
	fs.StringVar(&folderFlag, "folder", "", "虚拟目录路径（如 prototypes/homepage）")
	fs.StringVar(&entryFlag, "entry", "", "目录归档的非根入口页相对路径（如 lessons/0001-raft.html）")
	fs.BoolVar(&bundleSingleFlag, "bundle-single", false, "将 HTML 引用的本地相对 CSS/JS/图片轻量内联为便携单文件后上传")
	fs.StringVar(&taskFlag, "task", "", "关联内置或本地任务 ID（如 tsk-20261221-001）")
	fs.StringVar(&issueFlag, "issue", "", "关联外部 Issue 编号或链接（如 owner/repo#42）")
	fs.StringVar(&hostFlag, "host", "", "覆盖来源主机名（默认读取本机主机名）")
	fs.StringVar(&sourceFlag, "source", "cli", "来源标识")
	fs.StringVar(&kindFlag, "kind", "", "显式产物类型（image|html|markdown|code|pdf|table|office|video|audio|model|url|file）")
	fs.Var(&tagsFlags, "tag", "产物标签（可重复传入或逗号分隔）")
	fs.Var(&tagsFlags, "tags", "同 --tag")
	fs.BoolVar(&pinnedFlag, "pinned", false, "置顶该产物")
	fs.BoolVar(&finalFlag, "final", false, "标记为定稿产物")
	fs.BoolVar(&forceUploadFlag, "force-upload", false, "忽略本地去重强制上传")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出结果")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "file": true,
		"url": true, "inline": true, "title": true, "desc": true,
		"description": true, flagNameProject: true, "folder": true, "entry": true, flagNameTask: true, "issue": true,
		"host": true, "source": true, flagNameKind: true, "tag": true, "tags": true,
		"replace": true, "update": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	if fileFlag == "" && urlFlag == "" && inlineFlag == "" && !stdinFlag && fs.NArg() > 0 {
		pos := strings.TrimSpace(fs.Arg(0))
		lower := strings.ToLower(pos)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			urlFlag = pos
		} else {
			fileFlag = pos
		}
	}

	sourceCount := 0
	if strings.TrimSpace(fileFlag) != "" {
		sourceCount++
	}
	if strings.TrimSpace(urlFlag) != "" {
		sourceCount++
	}
	if strings.TrimSpace(inlineFlag) != "" || stdinFlag {
		sourceCount++
	}
	if sourceCount == 0 {
		return errors.New("artifact push requires a file/dir path, --url, --inline, or --stdin")
	}
	if sourceCount > 1 {
		return errors.New("specify only one of file path, --url, or --inline/--stdin")
	}

	host := strings.TrimSpace(hostFlag)
	if host == "" {
		host = currentHostname()
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	req := core.CreateArtifactRequest{
		Title:       strings.TrimSpace(titleFlag),
		Description: strings.TrimSpace(descFlag),
		Kind:        strings.TrimSpace(kindFlag),
		Project:     strings.TrimSpace(projectFlag),
		FolderPath:  strings.TrimSpace(folderFlag),
		Host:        host,
		Source:      strings.TrimSpace(sourceFlag),
		Tags:        core.NormalizeArtifactTags(tagsFlags),
		Pinned:      pinnedFlag,
		Final:       finalFlag,
		TaskRef:     resolveCLITaskRef(taskFlag, issueFlag),
	}

	switch {
	case strings.TrimSpace(fileFlag) != "":
		absPath, err := filepath.Abs(strings.TrimSpace(fileFlag))
		if err != nil {
			return fmt.Errorf("resolve path %q: %w", fileFlag, err)
		}
		ref, meta, err := client.uploadLocalPathWithOptions(ctx, absPath, entryFlag, bundleSingleFlag, forceUploadFlag)
		if err != nil {
			return fmt.Errorf("upload artifact %s: %w", fileFlag, err)
		}
		req.RefType = core.RefBlob
		req.Ref = ref
		req.Filename = meta.Filename
		if strings.TrimSpace(entryFlag) != "" && !bundleSingleFlag {
			req.Filename = filepath.Base(strings.TrimSpace(entryFlag))
		}
		if req.Filename == "" {
			req.Filename = filepath.Base(absPath)
		}
		req.Mime = meta.ContentType
		req.Size = meta.Size
		if req.Kind == "" && meta.Kind == blob.KindArchive {
			req.Kind = core.ArtifactKindHTML
		}
		if req.Title == "" {
			req.Title = req.Filename
		}
	case strings.TrimSpace(urlFlag) != "":
		req.RefType = core.RefURL
		req.Ref = strings.TrimSpace(urlFlag)
		if req.Title == "" {
			req.Title = req.Ref
		}
	default:
		content := inlineFlag
		if stdinFlag {
			raw, err := io.ReadAll(io.LimitReader(ioSet.in, 4*1024*1024))
			if err != nil {
				return fmt.Errorf("read stdin: %w", err)
			}
			content = string(raw)
		}
		req.RefType = core.RefInline
		req.Content = content
		if req.Title == "" {
			req.Title = "inline-artifact"
		}
		if req.Kind == "" {
			req.Kind = core.ArtifactKindMarkdown
		}
	}

	replaceID := strings.TrimSpace(replaceFlag)
	var (
		created *artifactCreateResult
		err     error
	)
	if replaceID != "" {
		created, err = client.replaceArtifactContent(ctx, replaceID, core.ReplaceArtifactContentRequest{
			RefType:     req.RefType,
			Ref:         req.Ref,
			Content:     req.Content,
			Filename:    req.Filename,
			Mime:        req.Mime,
			Size:        req.Size,
			Kind:        req.Kind,
			Title:       strings.TrimSpace(titleFlag),
			Description: strings.TrimSpace(descFlag),
		})
	} else {
		created, err = client.createArtifact(ctx, req)
	}
	if err != nil {
		return err
	}

	fullPreview := created.PreviewURL
	if strings.HasPrefix(fullPreview, "/") {
		fullPreview = client.baseURL + fullPreview
	}
	fullWorkbench := client.baseURL + created.WorkbenchURL

	if jsonFlag {
		out := map[string]any{
			"id":            created.ID,
			"title":         created.Title,
			"kind":          created.Kind,
			"ref_type":      created.RefType,
			"ref":           created.Ref,
			"filename":      created.Filename,
			"mime":          created.Mime,
			"size":          created.Size,
			"project":       created.Project,
			"tags":          created.Tags,
			"pinned":        created.Pinned,
			"revision":      max(1, created.Revision),
			"replaced":      replaceID != "",
			"preview_url":   fullPreview,
			"workbench_url": fullWorkbench,
			"created_at":    created.CreatedAt,
			"updated_at":    created.UpdatedAt,
		}
		return writePrettyJSON(ioSet.out, out)
	}

	if replaceID != "" {
		fmt.Fprintf(ioSet.out, "已原地更新产物 %s (%s · v%d)\n", created.ID, created.Kind, max(1, created.Revision))
	} else {
		fmt.Fprintf(ioSet.out, "已推送产物 %s (%s)\n", created.ID, created.Kind)
	}
	fmt.Fprintf(ioSet.out, "标题: %s\n", created.Title)
	if fullPreview != "" {
		fmt.Fprintf(ioSet.out, "直链: %s\n", fullPreview)
	}
	fmt.Fprintf(ioSet.out, "产物库: %s\n", fullWorkbench)
	return nil
}

func runArtifactList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("artifact list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag   string
		tokenFlag    string
		configFlag   string
		kindFlags    stringSliceFlag
		sourceFlags  stringSliceFlag
		projectFlags stringSliceFlag
		tagFlags     stringSliceFlag
		adoptedFlags stringSliceFlag
		queryFlag    string
		pinnedFlag   bool
		flatFlag     bool
		sortFlag     string
		limitFlag    int
		jsonFlag     bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.Var(&kindFlags, "kind", "按类型筛选（可多次传入或逗号分隔）")
	fs.Var(&sourceFlags, "source-group", "按来源分组筛选（standalone|review|note）")
	fs.Var(&projectFlags, "project", "按项目筛选")
	fs.Var(&tagFlags, "tag", "按标签筛选")
	var (
		roadmapFlags    stringSliceFlag
		milestoneFlags  stringSliceFlag
		taskFilterFlag  string
		folderFilter    string
		folderExactFlag bool
		finalOnlyFlag   bool
	)
	fs.Var(&adoptedFlags, "adopted", "按采纳态筛选（adopted|rejected|pending|standalone）")
	fs.Var(&roadmapFlags, "roadmap", "按所属路线图 ID 筛选")
	fs.Var(&milestoneFlags, "milestone", "按所属里程碑 ID 筛选")
	fs.StringVar(&taskFilterFlag, "task", "", "按关联任务 ID 筛选")
	fs.StringVar(&folderFilter, "folder", "", "按虚拟目录路径筛选（含 __unfiled__）")
	fs.BoolVar(&folderExactFlag, "folder-exact", false, "仅匹配当前层目录（不递归子目录）")
	fs.StringVar(&queryFlag, "q", "", "关键词检索")
	fs.BoolVar(&pinnedFlag, "pinned", false, "仅查看置顶产物")
	fs.BoolVar(&finalOnlyFlag, "final", false, "仅查看定稿产物")
	fs.BoolVar(&flatFlag, "flat", false, "关闭 blob_id 去重聚合，逐次展开引用")
	fs.StringVar(&sortFlag, "sort", "newest", "排序方式（newest|oldest|size_desc|refs_desc）")
	fs.IntVar(&limitFlag, "limit", 50, "返回最大条数")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, flagNameKind: true,
		"source-group": true, flagNameProject: true, "tag": true, "adopted": true,
		flagNameRoadmap: true, flagNameMilestone: true, flagNameTask: true,
		"folder": true, "q": true, "sort": true, "limit": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	q := url.Values{}
	for _, v := range kindFlags {
		q.Add("kind", v)
	}
	for _, v := range sourceFlags {
		q.Add("source_group", v)
	}
	for _, v := range projectFlags {
		q.Add("project", v)
	}
	for _, v := range tagFlags {
		q.Add("tag", v)
	}
	for _, v := range adoptedFlags {
		q.Add("adopted", v)
	}
	for _, v := range roadmapFlags {
		q.Add("roadmap", v)
	}
	for _, v := range milestoneFlags {
		q.Add("milestone", v)
	}
	if strings.TrimSpace(taskFilterFlag) != "" {
		q.Set("task_id", strings.TrimSpace(taskFilterFlag))
	}
	if strings.TrimSpace(folderFilter) != "" {
		q.Set("folder", strings.TrimSpace(folderFilter))
	}
	if folderExactFlag {
		q.Set("folder_exact", "1")
	}
	if strings.TrimSpace(queryFlag) != "" {
		q.Set("q", strings.TrimSpace(queryFlag))
	}
	if pinnedFlag {
		q.Set("pinned", "true")
	}
	if finalOnlyFlag {
		q.Set("final", "true")
	}
	if flatFlag {
		q.Set("dedup", "false")
	}
	if strings.TrimSpace(sortFlag) != "" {
		q.Set("sort", strings.TrimSpace(sortFlag))
	}
	if limitFlag > 0 {
		q.Set("limit", strconv.Itoa(limitFlag))
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := client.listArtifacts(ctx, q)
	if err != nil {
		return err
	}
	if jsonFlag {
		return writePrettyJSON(ioSet.out, res)
	}
	if len(res.Artifacts) == 0 {
		fmt.Fprintln(ioSet.out, "（当前筛选条件下暂无产物）")
		return nil
	}
	for _, art := range res.Artifacts {
		pin := ""
		if art.Pinned {
			pin = " ★"
		}
		refInfo := ""
		if art.ReferenceCount > 1 {
			refInfo = fmt.Sprintf(" [引用×%d]", art.ReferenceCount)
		}
		proj := art.Project
		if proj == "" {
			proj = "-"
		}
		fmt.Fprintf(ioSet.out, "%s\t[%s]\t(%s/%s)\t%s\t%s%s%s\n",
			art.ID, art.Kind, art.SourceGroup, art.Adopted, proj, art.Title, refInfo, pin)
	}
	fmt.Fprintf(ioSet.out, "共 %d 条（库内总计 %d 条，dedup=%v）\n", res.Total, res.Facets.TotalAll, res.Dedup)
	return nil
}

func runArtifactDelete(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("artifact delete", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		jsonFlag   bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("artifact delete requires an artifact id")
	}
	id := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := client.deleteArtifact(ctx, id); err != nil {
		return err
	}
	if jsonFlag {
		return writePrettyJSON(ioSet.out, map[string]any{"deleted": true, "id": id})
	}
	fmt.Fprintf(ioSet.out, "已删除独立产物 %s\n", id)
	return nil
}
