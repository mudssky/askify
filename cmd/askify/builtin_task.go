package main

import (
	"context"
	"encoding/json"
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

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
)

func splitCSVFlags(values []string) []string {
	var out []string
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			if t := strings.TrimSpace(part); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func readContentOrFile(inlineVal, filePath string) (string, error) {
	if strings.TrimSpace(filePath) != "" {
		if filePath == "-" {
			b, err := io.ReadAll(os.Stdin)
			if err != nil {
				return "", err
			}
			return string(b), nil
		}
		b, err := os.ReadFile(filePath)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	return inlineVal, nil
}

func printPrettyJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// ---------------------------------------------------------------------------
// abench workspace create | list | update | delete
// ---------------------------------------------------------------------------

func runWorkspaceCreate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("workspace create", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, idFlag, nameFlag, descFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&idFlag, "id", "", "工作区 slug ID（必填，也支持位置参数）")
	fs.StringVar(&nameFlag, "name", "", "显示名称")
	fs.StringVar(&descFlag, "desc", "", "简介")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "id": true, "name": true, "desc": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	id := strings.TrimSpace(idFlag)
	if id == "" && fs.NArg() > 0 {
		id = strings.TrimSpace(fs.Arg(0))
	}
	if id == "" {
		return errors.New("workspace id is required (pass --id <slug> or positional argument)")
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Workspace *workspace.WorkspaceSummary `json:"workspace"`
	}
	if err := client.doJSON(ctx, http.MethodPost, "/api/builtin/workspaces", workspace.CreateBuiltinWorkspaceRequest{
		ID:          id,
		Name:        strings.TrimSpace(nameFlag),
		Description: strings.TrimSpace(descFlag),
	}, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Workspace)
	}
	fmt.Fprintf(ioSet.out, "created builtin workspace %s (%s)\n", resp.Workspace.ID, resp.Workspace.Name)
	return nil
}

func runWorkspaceList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("workspace list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, kindFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&kindFlag, "kind", "", "按类型过滤（builtin|fernflow|trellis|gitlab|github|gitea）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "kind": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Workspaces []workspace.WorkspaceSummary `json:"workspaces"`
	}
	if err := client.doJSON(ctx, http.MethodGet, "/api/workspaces", nil, &resp); err != nil {
		return err
	}
	filterKind := strings.ToLower(strings.TrimSpace(kindFlag))
	var out []workspace.WorkspaceSummary
	for _, ws := range resp.Workspaces {
		if filterKind != "" && strings.ToLower(string(ws.Kind)) != filterKind {
			continue
		}
		out = append(out, ws)
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, map[string]any{"workspaces": out, "count": len(out)})
	}
	if len(out) == 0 {
		fmt.Fprintln(ioSet.out, "(no workspaces)")
		return nil
	}
	for _, ws := range out {
		fmt.Fprintf(ioSet.out, "%-24s  %-10s  active=%-4d  archived=%-4d  %s\n", ws.ID, ws.Kind, ws.ActiveTasks, ws.ArchivedTasks, ws.Name)
	}
	return nil
}

func runWorkspaceUpdate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("workspace update", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, nameFlag, descFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&nameFlag, "name", "", "新显示名称")
	fs.StringVar(&descFlag, "desc", "", "新简介")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "name": true, "desc": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("workspace id is required")
	}
	wsID := strings.TrimSpace(fs.Arg(0))
	req := workspace.UpdateBuiltinWorkspaceRequest{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			v := nameFlag
			req.Name = &v
		case "desc":
			v := descFlag
			req.Description = &v
		}
	})

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Workspace *workspace.WorkspaceSummary `json:"workspace"`
	}
	if err := client.doJSON(ctx, http.MethodPatch, "/api/builtin/workspaces/"+url.PathEscape(wsID), req, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Workspace)
	}
	fmt.Fprintf(ioSet.out, "updated workspace %s (%s)\n", resp.Workspace.ID, resp.Workspace.Name)
	return nil
}

func runWorkspaceDelete(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("workspace delete", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("workspace id is required")
	}
	wsID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp map[string]any
	if err := client.doJSON(ctx, http.MethodDelete, "/api/builtin/workspaces/"+url.PathEscape(wsID), nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp)
	}
	fmt.Fprintf(ioSet.out, "deleted workspace %s\n", wsID)
	return nil
}

// ---------------------------------------------------------------------------
// abench roadmap create | list | get | update | delete
// ---------------------------------------------------------------------------

func runRoadmap(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench roadmap create --ws <WS> --id <ID> --title <TITLE> [--desc DESC] [--naming version|phase|custom] [--checkpoint-policy task|milestone|release|manual] [--doc-file PATH] [--json]
  abench roadmap list [--ws <WS>] [--json]
  abench roadmap get --ws <WS> <ROADMAP_ID> [--json]
  abench roadmap update --ws <WS> <ROADMAP_ID> [--title ...] [--desc ...] [--status active|completed|archived] [--checkpoint-policy ...] [--doc-file PATH] [--json]
  abench roadmap delete --ws <WS> <ROADMAP_ID> [--json]`)
		return nil
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "create", "new":
		return runRoadmapCreate(args[1:], ioSet)
	case "list", "ls":
		return runRoadmapList(args[1:], ioSet)
	case "get", "show":
		return runRoadmapGet(args[1:], ioSet)
	case "update", "edit":
		return runRoadmapUpdate(args[1:], ioSet)
	case "delete", "rm":
		return runRoadmapDelete(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown roadmap subcommand %q (want: create|list|get|update|delete)", sub)
	}
}

func runRoadmapCreate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("roadmap create", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag, idFlag, titleFlag, descFlag, namingFlag, policyFlag, docFlag, docFileFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "目标内置工作区 ID")
	fs.StringVar(&idFlag, "id", "", "路线图 slug ID")
	fs.StringVar(&titleFlag, "title", "", "路线图标题")
	fs.StringVar(&descFlag, "desc", "", "简介")
	fs.StringVar(&namingFlag, "naming", "version", "命名策略（version|phase|custom）")
	fs.StringVar(&policyFlag, "checkpoint-policy", "milestone", "检查点策略（task|milestone|release|manual）")
	fs.StringVar(&docFlag, "doc", "", "路线图说明 Markdown")
	fs.StringVar(&docFileFlag, "doc-file", "", "从本地文件读取路线图 Markdown")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "id": true, "title": true,
		"desc": true, "naming": true, "checkpoint-policy": true, "doc": true, "doc-file": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	wsID := strings.TrimSpace(wsFlag)
	if wsID == "" {
		return errors.New("--ws is required")
	}
	id := strings.TrimSpace(idFlag)
	if id == "" && fs.NArg() > 0 {
		id = strings.TrimSpace(fs.Arg(0))
	}
	docMD, err := readContentOrFile(docFlag, docFileFlag)
	if err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmap *workspace.Roadmap `json:"roadmap"`
	}
	if err := client.doJSON(ctx, http.MethodPost, "/api/builtin/workspaces/"+url.PathEscape(wsID)+"/roadmaps", workspace.CreateBuiltinRoadmapRequest{
		ID:               id,
		Title:            strings.TrimSpace(titleFlag),
		Description:      strings.TrimSpace(descFlag),
		Naming:           strings.TrimSpace(namingFlag),
		CheckpointPolicy: strings.TrimSpace(policyFlag),
		DocMarkdown:      docMD,
	}, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Roadmap)
	}
	fmt.Fprintf(ioSet.out, "created roadmap %s/%s (%s, policy=%s)\n", resp.Roadmap.WorkspaceID, resp.Roadmap.ID, resp.Roadmap.Title, resp.Roadmap.CheckpointPolicy)
	return nil
}

func runRoadmapList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("roadmap list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", workspace.BuiltinWorkspacesID, "工作区 ID（默认 __builtin__）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	wsID := strings.TrimSpace(wsFlag)
	if wsID == "" {
		wsID = workspace.BuiltinWorkspacesID
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmaps []workspace.Roadmap `json:"roadmaps"`
	}
	if err := client.doJSON(ctx, http.MethodGet, "/api/workspaces/"+url.PathEscape(wsID)+"/roadmaps", nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp)
	}
	if len(resp.Roadmaps) == 0 {
		fmt.Fprintln(ioSet.out, "(no roadmaps)")
		return nil
	}
	for _, rm := range resp.Roadmaps {
		fmt.Fprintf(ioSet.out, "%-22s  %-16s  [%s]  ms=%d  tasks=%d/%d  %s\n",
			rm.WorkspaceID, rm.ID, rm.CheckpointPolicy, rm.MilestoneCount, rm.CompletedTasks, rm.TotalTasks, rm.Title)
	}
	return nil
}

func runRoadmapGet(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("roadmap get", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "工作区 ID")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if strings.TrimSpace(wsFlag) == "" || fs.NArg() == 0 {
		return errors.New("--ws and <ROADMAP_ID> are required")
	}
	rmID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmap *workspace.Roadmap `json:"roadmap"`
	}
	if err := client.doJSON(ctx, http.MethodGet, "/api/builtin/workspaces/"+url.PathEscape(wsFlag)+"/roadmaps/"+url.PathEscape(rmID), nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Roadmap)
	}
	rm := resp.Roadmap
	fmt.Fprintf(ioSet.out, "%s/%s — %s (policy=%s, %d/%d tasks)\n", rm.WorkspaceID, rm.ID, rm.Title, rm.CheckpointPolicy, rm.CompletedTasks, rm.TotalTasks)
	for _, ms := range rm.Milestones {
		fmt.Fprintf(ioSet.out, "  - %-16s  %-10s  cp=%-8s  (%d/%d)  %s\n", ms.ID, ms.Status, ms.EffectiveCheckpoint, ms.CompletedTasks, ms.TotalTasks, ms.Title)
	}
	return nil
}

func runRoadmapUpdate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("roadmap update", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag, titleFlag, descFlag, statusFlag, namingFlag, policyFlag, docFlag, docFileFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "工作区 ID")
	fs.StringVar(&titleFlag, "title", "", "新标题")
	fs.StringVar(&descFlag, "desc", "", "新简介")
	fs.StringVar(&statusFlag, "status", "", "新状态（active|completed|archived）")
	fs.StringVar(&namingFlag, "naming", "", "命名策略（version|phase|custom）")
	fs.StringVar(&policyFlag, "checkpoint-policy", "", "检查点策略（task|milestone|release|manual）")
	fs.StringVar(&docFlag, "doc", "", "路线图说明 Markdown")
	fs.StringVar(&docFileFlag, "doc-file", "", "从本地文件读取路线图 Markdown")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "title": true, "desc": true,
		"status": true, "naming": true, "checkpoint-policy": true, "doc": true, "doc-file": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if strings.TrimSpace(wsFlag) == "" || fs.NArg() == 0 {
		return errors.New("--ws and <ROADMAP_ID> are required")
	}
	rmID := strings.TrimSpace(fs.Arg(0))
	req := workspace.UpdateBuiltinRoadmapRequest{}
	hasDoc := false
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "title":
			v := titleFlag
			req.Title = &v
		case "desc":
			v := descFlag
			req.Description = &v
		case "status":
			v := statusFlag
			req.Status = &v
		case "naming":
			v := namingFlag
			req.Naming = &v
		case "checkpoint-policy":
			v := policyFlag
			req.CheckpointPolicy = &v
		case "doc", "doc-file":
			hasDoc = true
		}
	})
	if hasDoc {
		docMD, err := readContentOrFile(docFlag, docFileFlag)
		if err != nil {
			return err
		}
		req.DocMarkdown = &docMD
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmap *workspace.Roadmap `json:"roadmap"`
	}
	if err := client.doJSON(ctx, http.MethodPatch, "/api/builtin/workspaces/"+url.PathEscape(wsFlag)+"/roadmaps/"+url.PathEscape(rmID), req, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Roadmap)
	}
	fmt.Fprintf(ioSet.out, "updated roadmap %s/%s\n", resp.Roadmap.WorkspaceID, resp.Roadmap.ID)
	return nil
}

func runRoadmapDelete(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("roadmap delete", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "工作区 ID")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if strings.TrimSpace(wsFlag) == "" || fs.NArg() == 0 {
		return errors.New("--ws and <ROADMAP_ID> are required")
	}
	rmID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp map[string]any
	if err := client.doJSON(ctx, http.MethodDelete, "/api/builtin/workspaces/"+url.PathEscape(wsFlag)+"/roadmaps/"+url.PathEscape(rmID), nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp)
	}
	fmt.Fprintf(ioSet.out, "deleted roadmap %s/%s\n", wsFlag, rmID)
	return nil
}

// ---------------------------------------------------------------------------
// abench milestone create | update | delete
// ---------------------------------------------------------------------------

func runMilestone(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench milestone create --ws <WS> --roadmap <RM> --id <ID> --title <TITLE> [--version VER] [--due YYYY-MM-DD] [--checkpoint inherit|required|skip] [--desc DESC] [--acceptance TEXT] [--json]
  abench milestone update --ws <WS> --roadmap <RM> <MS_ID> [--title ...] [--status planned|active|completed] [--checkpoint inherit|required|skip] [--due YYYY-MM-DD] [--json]
  abench milestone delete --ws <WS> --roadmap <RM> <MS_ID> [--json]`)
		return nil
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "create", "new":
		return runMilestoneCreate(args[1:], ioSet)
	case "update", "edit":
		return runMilestoneUpdate(args[1:], ioSet)
	case "delete", "rm":
		return runMilestoneDelete(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown milestone subcommand %q (want: create|update|delete)", sub)
	}
}

func runMilestoneCreate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("milestone create", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag, rmFlag, idFlag, titleFlag, verFlag, dueFlag, descFlag, accFlag, statusFlag, cpFlag string
	var baselineFlag, jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "工作区 ID")
	fs.StringVar(&rmFlag, "roadmap", "", "路线图 ID")
	fs.StringVar(&idFlag, "id", "", "里程碑 slug ID")
	fs.StringVar(&titleFlag, "title", "", "标题")
	fs.StringVar(&verFlag, "version", "", "目标版本（如 v0.3.0）")
	fs.StringVar(&dueFlag, "due", "", "截止日期（YYYY-MM-DD）")
	fs.StringVar(&descFlag, "desc", "", "简介")
	fs.StringVar(&accFlag, "acceptance", "", "验收标准")
	fs.StringVar(&statusFlag, "status", "planned", "状态（planned|active|completed）")
	fs.StringVar(&cpFlag, "checkpoint", "inherit", "检查点覆盖（inherit|required|skip）")
	fs.BoolVar(&baselineFlag, "baseline", false, "标记为历史基线里程碑")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "roadmap": true, "id": true,
		"title": true, "version": true, "due": true, "desc": true, "acceptance": true,
		"status": true, "checkpoint": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if strings.TrimSpace(wsFlag) == "" || strings.TrimSpace(rmFlag) == "" {
		return errors.New("--ws and --roadmap are required")
	}
	id := strings.TrimSpace(idFlag)
	if id == "" && fs.NArg() > 0 {
		id = strings.TrimSpace(fs.Arg(0))
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmap *workspace.Roadmap `json:"roadmap"`
	}
	endpoint := "/api/builtin/workspaces/" + url.PathEscape(wsFlag) + "/roadmaps/" + url.PathEscape(rmFlag) + "/milestones"
	if err := client.doJSON(ctx, http.MethodPost, endpoint, workspace.CreateBuiltinMilestoneRequest{
		ID:            id,
		Title:         strings.TrimSpace(titleFlag),
		TargetVersion: strings.TrimSpace(verFlag),
		DueDate:       strings.TrimSpace(dueFlag),
		Description:   strings.TrimSpace(descFlag),
		Acceptance:    strings.TrimSpace(accFlag),
		Status:        strings.TrimSpace(statusFlag),
		Checkpoint:    strings.TrimSpace(cpFlag),
		IsBaseline:    baselineFlag,
	}, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Roadmap)
	}
	fmt.Fprintf(ioSet.out, "created milestone %s in %s/%s\n", id, wsFlag, rmFlag)
	return nil
}

func runMilestoneUpdate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("milestone update", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag, rmFlag, titleFlag, verFlag, dueFlag, descFlag, accFlag, statusFlag, cpFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "工作区 ID")
	fs.StringVar(&rmFlag, "roadmap", "", "路线图 ID")
	fs.StringVar(&titleFlag, "title", "", "新标题")
	fs.StringVar(&verFlag, "version", "", "新版本")
	fs.StringVar(&dueFlag, "due", "", "新截止日期")
	fs.StringVar(&descFlag, "desc", "", "新简介")
	fs.StringVar(&accFlag, "acceptance", "", "新验收标准")
	fs.StringVar(&statusFlag, "status", "", "新状态")
	fs.StringVar(&cpFlag, "checkpoint", "", "新检查点覆盖")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "roadmap": true,
		"title": true, "version": true, "due": true, "desc": true, "acceptance": true,
		"status": true, "checkpoint": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if strings.TrimSpace(wsFlag) == "" || strings.TrimSpace(rmFlag) == "" || fs.NArg() == 0 {
		return errors.New("--ws, --roadmap, and <MS_ID> are required")
	}
	msID := strings.TrimSpace(fs.Arg(0))
	req := workspace.UpdateBuiltinMilestoneRequest{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "title":
			v := titleFlag
			req.Title = &v
		case "version":
			v := verFlag
			req.TargetVersion = &v
		case "due":
			v := dueFlag
			req.DueDate = &v
		case "desc":
			v := descFlag
			req.Description = &v
		case "acceptance":
			v := accFlag
			req.Acceptance = &v
		case "status":
			v := statusFlag
			req.Status = &v
		case "checkpoint":
			v := cpFlag
			req.Checkpoint = &v
		}
	})

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmap *workspace.Roadmap `json:"roadmap"`
	}
	endpoint := "/api/builtin/workspaces/" + url.PathEscape(wsFlag) + "/roadmaps/" + url.PathEscape(rmFlag) + "/milestones/" + url.PathEscape(msID)
	if err := client.doJSON(ctx, http.MethodPatch, endpoint, req, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Roadmap)
	}
	fmt.Fprintf(ioSet.out, "updated milestone %s in %s/%s\n", msID, wsFlag, rmFlag)
	return nil
}

func runMilestoneDelete(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("milestone delete", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag, rmFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "工作区 ID")
	fs.StringVar(&rmFlag, "roadmap", "", "路线图 ID")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "roadmap": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if strings.TrimSpace(wsFlag) == "" || strings.TrimSpace(rmFlag) == "" || fs.NArg() == 0 {
		return errors.New("--ws, --roadmap, and <MS_ID> are required")
	}
	msID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Roadmap *workspace.Roadmap `json:"roadmap"`
	}
	endpoint := "/api/builtin/workspaces/" + url.PathEscape(wsFlag) + "/roadmaps/" + url.PathEscape(rmFlag) + "/milestones/" + url.PathEscape(msID)
	if err := client.doJSON(ctx, http.MethodDelete, endpoint, nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Roadmap)
	}
	fmt.Fprintf(ioSet.out, "deleted milestone %s from %s/%s\n", msID, wsFlag, rmFlag)
	return nil
}

// ---------------------------------------------------------------------------
// abench task create | list | get | update | archive | delete | doc
// ---------------------------------------------------------------------------

func runTask(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench task create --ws <WS> --title <TITLE> [--auto-create-ws] [--status planning|in_progress|review|blocked|completed|cancelled] [--priority P0..P3] [--roadmap RM] [--milestone MS] [--parent ID] [--depends-on ID,...] [--checkpoint inherit|required|skip] [--label TAG] [--doc-file PATH]... [--json]
  abench task list [--ws <WS>] [--status S] [--milestone MS] [--scope active|archive|all] [-q QUERY] [--limit N] [--json]
  abench task get <TASK_ID> [--json]
  abench task update <TASK_ID> [--title ...] [--desc ...] [--status ...] [--priority ...] [--roadmap ...] [--milestone ...] [--checkpoint ...] [--archived true|false] [--json]
  abench task archive <TASK_ID> [--unarchive] [--json]
  abench task delete <TASK_ID> [--json]
  abench task doc <list|get|set|rm> ...`)
		return nil
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "create", "new":
		return runTaskCreate(args[1:], ioSet)
	case "list", "ls":
		return runTaskList(args[1:], ioSet)
	case "get", "show":
		return runTaskGet(args[1:], ioSet)
	case "update", "edit":
		return runTaskUpdate(args[1:], ioSet)
	case "archive":
		return runTaskArchive(args[1:], ioSet)
	case "delete", "rm":
		return runTaskDelete(args[1:], ioSet)
	case "doc", "docs":
		return runTaskDoc(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown task subcommand %q (want: create|list|get|update|archive|delete|doc)", sub)
	}
}

func runTaskCreate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task create", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag, tokenFlag, configFlag, wsFlag, titleFlag, descFlag string
		statusFlag, prioFlag, rmFlag, msFlag, parentFlag, cpFlag       string
		assigneeFlag, creatorFlag, branchFlag                          string
		autoWSFlag, jsonFlag                                           bool
		labelsFlag, dependsFlag, reposFlag, docFilesFlag               stringSliceFlag
	)
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", "", "目标内置工作区 ID")
	fs.BoolVar(&autoWSFlag, "auto-create-ws", false, "工作区不存在时自动创建")
	fs.StringVar(&titleFlag, "title", "", "任务标题（也支持位置参数）")
	fs.StringVar(&descFlag, "desc", "", "任务简述")
	fs.StringVar(&statusFlag, "status", "planning", "状态（planning|in_progress|review|blocked|completed|cancelled）")
	fs.StringVar(&prioFlag, "priority", "P2", "优先级（P0|P1|P2|P3）")
	fs.StringVar(&rmFlag, "roadmap", "", "关联路线图 ID")
	fs.StringVar(&msFlag, "milestone", "", "关联里程碑 ID")
	fs.StringVar(&parentFlag, "parent", "", "父任务 ID")
	fs.StringVar(&cpFlag, "checkpoint", "inherit", "检查点覆盖（inherit|required|skip）")
	fs.StringVar(&assigneeFlag, "assignee", "", "负责人")
	fs.StringVar(&creatorFlag, "creator", "", "创建者")
	fs.StringVar(&branchFlag, "branch", "", "关联分支")
	fs.Var(&labelsFlag, "label", "标签（可重复或逗号分隔）")
	fs.Var(&dependsFlag, "depends-on", "前置依赖任务 ID（可重复或逗号分隔）")
	fs.Var(&reposFlag, "repo", "关联仓库（可重复或逗号分隔）")
	fs.Var(&docFilesFlag, "doc-file", "附带本地 Markdown 文档（支持 name:path 或直接 path，可重复）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "title": true, "desc": true,
		"status": true, "priority": true, "roadmap": true, "milestone": true, "parent": true,
		"checkpoint": true, "assignee": true, "creator": true, "branch": true,
		"label": true, "depends-on": true, "repo": true, "doc-file": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	wsID := strings.TrimSpace(wsFlag)
	if wsID == "" {
		return errors.New("--ws is required")
	}
	title := strings.TrimSpace(titleFlag)
	if title == "" && fs.NArg() > 0 {
		title = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if title == "" {
		return errors.New("task title is required")
	}

	var docs []workspace.BuiltinTaskDocInput
	for _, spec := range docFilesFlag {
		docName := ""
		filePath := spec
		if idx := strings.Index(spec, ":"); idx > 0 && !strings.Contains(spec[:idx], "/") && !strings.Contains(spec[:idx], "\\") {
			docName = strings.TrimSpace(spec[:idx])
			filePath = strings.TrimSpace(spec[idx+1:])
		}
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("read doc-file %q: %w", filePath, err)
		}
		if docName == "" {
			docName = filepath.Base(filePath)
		}
		docs = append(docs, workspace.BuiltinTaskDocInput{
			Path:    docName,
			Content: string(raw),
		})
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var detail workspace.BuiltinTaskDetail
	if err := client.doJSON(ctx, http.MethodPost, "/api/builtin/workspaces/"+url.PathEscape(wsID)+"/tasks", workspace.CreateBuiltinTaskRequest{
		WorkspaceID:         wsID,
		AutoCreateWorkspace: autoWSFlag,
		Title:               title,
		Description:         strings.TrimSpace(descFlag),
		Status:              strings.TrimSpace(statusFlag),
		Priority:            strings.TrimSpace(prioFlag),
		Roadmap:             strings.TrimSpace(rmFlag),
		Milestone:           strings.TrimSpace(msFlag),
		Parent:              strings.TrimSpace(parentFlag),
		DependsOn:           splitCSVFlags(dependsFlag),
		Checkpoint:          strings.TrimSpace(cpFlag),
		Labels:              splitCSVFlags(labelsFlag),
		Assignee:            strings.TrimSpace(assigneeFlag),
		Creator:             strings.TrimSpace(creatorFlag),
		Repos:               splitCSVFlags(reposFlag),
		Branch:              strings.TrimSpace(branchFlag),
		Docs:                docs,
	}, &detail); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, &detail)
	}
	fmt.Fprintf(ioSet.out, "created task %s [%s/%s] (%s, docs=%d)\n",
		detail.Task.ID, detail.Task.WorkspaceID, detail.Task.Status, detail.Task.Title, len(detail.Docs))
	return nil
}

func runTaskList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, wsFlag, statusFlag, msFlag, scopeFlag, queryFlag string
	var limitFlag int
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&wsFlag, "ws", workspace.BuiltinWorkspacesID, "工作区 ID（默认 __builtin__）")
	fs.StringVar(&statusFlag, "status", "", "按状态筛选")
	fs.StringVar(&msFlag, "milestone", "", "按里程碑筛选")
	fs.StringVar(&scopeFlag, "scope", "active", "范围（active|archive|all）")
	fs.StringVar(&queryFlag, "q", "", "搜索关键字")
	fs.IntVar(&limitFlag, "limit", 50, "返回条数上限")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "ws": true, "status": true,
		"milestone": true, "scope": true, "q": true, "limit": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	wsID := strings.TrimSpace(wsFlag)
	if wsID == "" {
		wsID = workspace.BuiltinWorkspacesID
	}
	q := url.Values{}
	if s := strings.TrimSpace(scopeFlag); s != "" {
		q.Set("scope", s)
	}
	if s := strings.TrimSpace(statusFlag); s != "" {
		q.Set("status", s)
	}
	if s := strings.TrimSpace(msFlag); s != "" {
		q.Set("milestone", s)
	}
	if s := strings.TrimSpace(queryFlag); s != "" {
		q.Set("q", s)
	}
	if limitFlag > 0 {
		q.Set("limit", strconv.Itoa(limitFlag))
	}
	endpoint := "/api/workspaces/" + url.PathEscape(wsID) + "/tasks"
	if enc := q.Encode(); enc != "" {
		endpoint += "?" + enc
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var res workspace.TaskListResult
	if err := client.doJSON(ctx, http.MethodGet, endpoint, nil, &res); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, &res)
	}
	if len(res.Tasks) == 0 {
		fmt.Fprintln(ioSet.out, "(no tasks)")
		return nil
	}
	for _, t := range res.Tasks {
		arch := ""
		if t.Archived {
			arch = " [archived]"
		}
		fmt.Fprintf(ioSet.out, "%-18s  %-11s  %-3s  %-16s  %s%s\n", t.ID, t.Status, t.Priority, t.WorkspaceID, t.Title, arch)
	}
	return nil
}

func runTaskGet(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task get", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("<TASK_ID> is required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var detail workspace.BuiltinTaskDetail
	if err := client.doJSON(ctx, http.MethodGet, "/api/builtin/tasks/"+url.PathEscape(taskID), nil, &detail); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, &detail)
	}
	t := detail.Task
	fmt.Fprintf(ioSet.out, "%s  [%s]  (%s, ws=%s, archived=%v)\n", t.ID, t.Status, t.Priority, t.WorkspaceID, t.Archived)
	fmt.Fprintf(ioSet.out, "Title: %s\n", t.Title)
	if t.Description != "" {
		fmt.Fprintf(ioSet.out, "Desc:  %s\n", t.Description)
	}
	if t.Roadmap != "" || t.Milestone != "" {
		fmt.Fprintf(ioSet.out, "Plan:  roadmap=%s milestone=%s checkpoint=%s\n", t.Roadmap, t.Milestone, t.Checkpoint)
	}
	if len(detail.Docs) > 0 {
		fmt.Fprintf(ioSet.out, "Docs (%d):\n", len(detail.Docs))
		for _, d := range detail.Docs {
			fmt.Fprintf(ioSet.out, "  - %s (%d bytes)\n", d.Path, d.SizeBytes)
		}
	}
	return nil
}

func runTaskUpdate(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task update", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var (
		serverFlag, tokenFlag, configFlag, titleFlag, descFlag string
		statusFlag, prioFlag, rmFlag, msFlag, parentFlag       string
		cpFlag, assigneeFlag, branchFlag, archivedFlag         string
		labelsFlag, dependsFlag                                stringSliceFlag
		jsonFlag                                               bool
	)
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&titleFlag, "title", "", "新标题")
	fs.StringVar(&descFlag, "desc", "", "新简介")
	fs.StringVar(&statusFlag, "status", "", "新状态")
	fs.StringVar(&prioFlag, "priority", "", "新优先级")
	fs.StringVar(&rmFlag, "roadmap", "", "关联路线图 ID")
	fs.StringVar(&msFlag, "milestone", "", "关联里程碑 ID")
	fs.StringVar(&parentFlag, "parent", "", "父任务 ID")
	fs.StringVar(&cpFlag, "checkpoint", "", "检查点覆盖（inherit|required|skip）")
	fs.StringVar(&assigneeFlag, "assignee", "", "负责人")
	fs.StringVar(&branchFlag, "branch", "", "分支")
	fs.StringVar(&archivedFlag, "archived", "", "归档状态（true|false）")
	fs.Var(&labelsFlag, "label", "替换标签列表")
	fs.Var(&dependsFlag, "depends-on", "替换前置依赖列表")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "title": true, "desc": true,
		"status": true, "priority": true, "roadmap": true, "milestone": true, "parent": true,
		"checkpoint": true, "assignee": true, "branch": true, "archived": true,
		"label": true, "depends-on": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("<TASK_ID> is required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	req := workspace.UpdateBuiltinTaskRequest{}
	var parseErr error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "title":
			v := titleFlag
			req.Title = &v
		case "desc":
			v := descFlag
			req.Description = &v
		case "status":
			v := statusFlag
			req.Status = &v
		case "priority":
			v := prioFlag
			req.Priority = &v
		case "roadmap":
			v := rmFlag
			req.Roadmap = &v
		case "milestone":
			v := msFlag
			req.Milestone = &v
		case "parent":
			v := parentFlag
			req.Parent = &v
		case "checkpoint":
			v := cpFlag
			req.Checkpoint = &v
		case "assignee":
			v := assigneeFlag
			req.Assignee = &v
		case "branch":
			v := branchFlag
			req.Branch = &v
		case "label":
			v := splitCSVFlags(labelsFlag)
			req.Labels = &v
		case "depends-on":
			v := splitCSVFlags(dependsFlag)
			req.DependsOn = &v
		case "archived":
			b, err := strconv.ParseBool(strings.TrimSpace(archivedFlag))
			if err != nil {
				parseErr = fmt.Errorf("invalid --archived value %q: %w", archivedFlag, err)
				return
			}
			req.Archived = &b
		}
	})
	if parseErr != nil {
		return parseErr
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var detail workspace.BuiltinTaskDetail
	if err := client.doJSON(ctx, http.MethodPatch, "/api/builtin/tasks/"+url.PathEscape(taskID), req, &detail); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, &detail)
	}
	fmt.Fprintf(ioSet.out, "updated task %s [%s, archived=%v]\n", detail.Task.ID, detail.Task.Status, detail.Task.Archived)
	return nil
}

func runTaskArchive(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task archive", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var unarchiveFlag, jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&unarchiveFlag, "unarchive", false, "恢复归档")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("<TASK_ID> is required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	archived := !unarchiveFlag

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var detail workspace.BuiltinTaskDetail
	if err := client.doJSON(ctx, http.MethodPatch, "/api/builtin/tasks/"+url.PathEscape(taskID), workspace.UpdateBuiltinTaskRequest{
		Archived: &archived,
	}, &detail); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, &detail)
	}
	if archived {
		fmt.Fprintf(ioSet.out, "archived task %s\n", detail.Task.ID)
	} else {
		fmt.Fprintf(ioSet.out, "restored task %s\n", detail.Task.ID)
	}
	return nil
}

func runTaskDelete(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task delete", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("<TASK_ID> is required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp map[string]any
	if err := client.doJSON(ctx, http.MethodDelete, "/api/builtin/tasks/"+url.PathEscape(taskID), nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp)
	}
	fmt.Fprintf(ioSet.out, "deleted task %s\n", taskID)
	return nil
}

func runTaskDoc(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench task doc list <TASK_ID> [--json]
  abench task doc get <TASK_ID> <DOC_PATH> [--json]
  abench task doc set <TASK_ID> <DOC_PATH> [--title TITLE] [--content TEXT | --file PATH] [--json]
  abench task doc rm <TASK_ID> <DOC_PATH> [--json]`)
		return nil
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "list", "ls":
		return runTaskDocList(args[1:], ioSet)
	case "get", "cat":
		return runTaskDocGet(args[1:], ioSet)
	case "set", "put", "write":
		return runTaskDocSet(args[1:], ioSet)
	case "rm", "delete":
		return runTaskDocDelete(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown task doc subcommand %q (want: list|get|set|rm)", sub)
	}
}

func runTaskDocList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task doc list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{"server": true, "token": true, "config": true})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("<TASK_ID> is required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Docs []workspace.BuiltinTaskDoc `json:"docs"`
	}
	if err := client.doJSON(ctx, http.MethodGet, "/api/builtin/tasks/"+url.PathEscape(taskID)+"/docs", nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp)
	}
	if len(resp.Docs) == 0 {
		fmt.Fprintln(ioSet.out, "(no docs)")
		return nil
	}
	for _, d := range resp.Docs {
		fmt.Fprintf(ioSet.out, "%-24s  %6d bytes  %s\n", d.Path, d.SizeBytes, d.Title)
	}
	return nil
}

func runTaskDocGet(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task doc get", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{"server": true, "token": true, "config": true})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return errors.New("<TASK_ID> and <DOC_PATH> are required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	docPath := strings.TrimSpace(fs.Arg(1))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Doc *workspace.BuiltinTaskDoc `json:"doc"`
	}
	if err := client.doJSON(ctx, http.MethodGet, "/api/builtin/tasks/"+url.PathEscape(taskID)+"/docs/"+docPath, nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Doc)
	}
	fmt.Fprint(ioSet.out, resp.Doc.Content)
	if !strings.HasSuffix(resp.Doc.Content, "\n") {
		fmt.Fprintln(ioSet.out)
	}
	return nil
}

func runTaskDocSet(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task doc set", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag, titleFlag, contentFlag, fileFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&titleFlag, "title", "", "文档显示标题")
	fs.StringVar(&contentFlag, "content", "", "Markdown 内容")
	fs.StringVar(&fileFlag, "file", "", "从文件或 stdin (-) 读取 Markdown 内容")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "title": true, "content": true, "file": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return errors.New("<TASK_ID> and <DOC_PATH> are required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	docPath := strings.TrimSpace(fs.Arg(1))
	content, err := readContentOrFile(contentFlag, fileFlag)
	if err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp struct {
		Doc *workspace.BuiltinTaskDoc `json:"doc"`
	}
	if err := client.doJSON(ctx, http.MethodPut, "/api/builtin/tasks/"+url.PathEscape(taskID)+"/docs/"+docPath, map[string]any{
		"title":   strings.TrimSpace(titleFlag),
		"content": content,
	}, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp.Doc)
	}
	fmt.Fprintf(ioSet.out, "saved %s/%s (%d bytes)\n", resp.Doc.TaskID, resp.Doc.Path, resp.Doc.SizeBytes)
	return nil
}

func runTaskDocDelete(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task doc rm", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var serverFlag, tokenFlag, configFlag string
	var jsonFlag bool
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	normalized := reorderFlagArgs(args, map[string]bool{"server": true, "token": true, "config": true})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() < 2 {
		return errors.New("<TASK_ID> and <DOC_PATH> are required")
	}
	taskID := strings.TrimSpace(fs.Arg(0))
	docPath := strings.TrimSpace(fs.Arg(1))

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var resp map[string]any
	if err := client.doJSON(ctx, http.MethodDelete, "/api/builtin/tasks/"+url.PathEscape(taskID)+"/docs/"+docPath, nil, &resp); err != nil {
		return err
	}
	if jsonFlag {
		return printPrettyJSON(ioSet.out, resp)
	}
	fmt.Fprintf(ioSet.out, "deleted %s/%s\n", taskID, docPath)
	return nil
}
