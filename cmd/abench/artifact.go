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

	"github.com/mudssky/agent-bench/internal/blob"
	"github.com/mudssky/agent-bench/internal/core"
)

type artifactCreateResult struct {
	core.StandaloneArtifact
	PreviewURL   string `json:"preview_url,omitempty"`
	WorkbenchURL string `json:"workbench_url"`
}

func (c *apiClient) createArtifact(ctx context.Context, req core.CreateArtifactRequest) (*artifactCreateResult, error) {
	var out artifactCreateResult
	if err := c.doJSON(ctx, http.MethodPost, "/api/artifacts", req, &out); err != nil {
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
	case "list", "ls":
		return runArtifactList(rest, ioSet)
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
		return fmt.Errorf("unknown artifact subcommand %q (expected push|list|delete)", sub)
	}
}

func printArtifactUsage(w io.Writer) {
	fmt.Fprintln(w, `abench artifact — 统一产物管理中心 CLI（非阻塞直推、检索与管理，不占待审红点）

用法:
  abench artifact push [PATH|URL] [--file PATH | --url URL | --inline TEXT | --stdin]
                       [--title TITLE] [--desc DESC] [--project NAME] [--tags a,b]
                       [--kind KIND] [--pinned] [--force-upload] [--json]
  abench share         <PATH|URL> [同 artifact push 参数]
  abench artifact list [--kind KIND] [--source-group standalone|review|note]
                       [--project NAME] [--tag TAG] [--adopted adopted|rejected|pending|standalone]
                       [--q KEYWORD] [--pinned] [--flat] [--limit N] [--json]
  abench artifact delete <artifact-id>`)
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
	fs.StringVar(&projectFlag, "project", "", "所属项目名")
	fs.StringVar(&hostFlag, "host", "", "覆盖来源主机名（默认读取本机主机名）")
	fs.StringVar(&sourceFlag, "source", "cli", "来源标识")
	fs.StringVar(&kindFlag, "kind", "", "显式产物类型（image|html|markdown|code|pdf|table|office|video|audio|model|url|file）")
	fs.Var(&tagsFlags, "tag", "产物标签（可重复传入或逗号分隔）")
	fs.Var(&tagsFlags, "tags", "同 --tag")
	fs.BoolVar(&pinnedFlag, "pinned", false, "置顶该产物")
	fs.BoolVar(&forceUploadFlag, "force-upload", false, "忽略本地去重强制上传")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出结果")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "file": true,
		"url": true, "inline": true, "title": true, "desc": true,
		"description": true, "project": true, "host": true, "source": true,
		"kind": true, "tag": true, "tags": true,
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
		Host:        host,
		Source:      strings.TrimSpace(sourceFlag),
		Tags:        core.NormalizeArtifactTags(tagsFlags),
		Pinned:      pinnedFlag,
	}

	switch {
	case strings.TrimSpace(fileFlag) != "":
		absPath, err := filepath.Abs(strings.TrimSpace(fileFlag))
		if err != nil {
			return fmt.Errorf("resolve path %q: %w", fileFlag, err)
		}
		meta, err := client.uploadLocalPath(ctx, absPath, forceUploadFlag)
		if err != nil {
			return fmt.Errorf("upload artifact %s: %w", fileFlag, err)
		}
		req.RefType = core.RefBlob
		req.Ref = meta.ID
		req.Filename = meta.Filename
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

	created, err := client.createArtifact(ctx, req)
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
			"preview_url":   fullPreview,
			"workbench_url": fullWorkbench,
			"created_at":    created.CreatedAt,
		}
		return writePrettyJSON(ioSet.out, out)
	}

	fmt.Fprintf(ioSet.out, "已推送产物 %s (%s)\n", created.ID, created.Kind)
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
		serverFlag      string
		tokenFlag       string
		configFlag      string
		kindFlags       stringSliceFlag
		sourceFlags     stringSliceFlag
		projectFlags    stringSliceFlag
		tagFlags        stringSliceFlag
		adoptedFlags    stringSliceFlag
		queryFlag       string
		pinnedFlag      bool
		flatFlag        bool
		sortFlag        string
		limitFlag       int
		jsonFlag        bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.Var(&kindFlags, "kind", "按类型筛选（可多次传入或逗号分隔）")
	fs.Var(&sourceFlags, "source-group", "按来源分组筛选（standalone|review|note）")
	fs.Var(&projectFlags, "project", "按项目筛选")
	fs.Var(&tagFlags, "tag", "按标签筛选")
	fs.Var(&adoptedFlags, "adopted", "按采纳态筛选（adopted|rejected|pending|standalone）")
	fs.StringVar(&queryFlag, "q", "", "关键词检索")
	fs.BoolVar(&pinnedFlag, "pinned", false, "仅查看置顶产物")
	fs.BoolVar(&flatFlag, "flat", false, "关闭 blob_id 去重聚合，逐次展开引用")
	fs.StringVar(&sortFlag, "sort", "newest", "排序方式（newest|oldest|size_desc|refs_desc）")
	fs.IntVar(&limitFlag, "limit", 50, "返回最大条数")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "kind": true,
		"source-group": true, "project": true, "tag": true, "adopted": true,
		"q": true, "sort": true, "limit": true,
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
	if strings.TrimSpace(queryFlag) != "" {
		q.Set("q", strings.TrimSpace(queryFlag))
	}
	if pinnedFlag {
		q.Set("pinned", "true")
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
