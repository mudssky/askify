package main

import (
	"bytes"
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
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func runWorkspace(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench workspace create <ID> [--name NAME] [--desc DESC] [--json]
    在 agent-bench 内置任务系统中创建原生可写工作区。

  abench workspace list [--kind builtin|fernflow|trellis|gitlab|github|gitea] [--json]
    列出当前已纳管与内置工作区。

  abench workspace update <ID> [--name NAME] [--desc DESC] [--json]
    更新内置工作区名称或简介。

  abench workspace delete <ID> [--json]
    删除内置工作区及其名下路线图、任务与文档（严格拒绝删除外部只读工作区）。

  abench workspace sync [PATH] [--id ID] [--name NAME] [--no-sub] [--quiet] [--server URL] [--token TOKEN] [--json]
    扫描本机目录（省略 PATH 时自动向上定位最近 .fernflow / .trellis 工作区根）中的任务、Spec 与运行期事件，
    按内容哈希增量同步到中心 agent-bench 服务端（无变更时直接跳过 POST，无需常驻守护进程）。

  abench workspace hook-snippet [agent|git]
    输出可即拷即用的非阻塞自动同步 Hook 模板（Claude Code PostToolUse Hook / Git post-commit·post-merge·post-checkout）。`)
		return nil
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "create", "new":
		return runWorkspaceCreate(args[1:], ioSet)
	case "list", "ls":
		return runWorkspaceList(args[1:], ioSet)
	case "update", "edit":
		return runWorkspaceUpdate(args[1:], ioSet)
	case "delete", "rm":
		return runWorkspaceDelete(args[1:], ioSet)
	case "sync":
		return runWorkspaceSync(args[1:], ioSet)
	case "hook-snippet":
		return runWorkspaceHookSnippet(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown workspace subcommand %q (want: create, list, update, delete, sync, hook-snippet)", sub)
	}
}

func runWorkspaceSync(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("workspace sync", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		idFlag     string
		nameFlag   string
		noSubFlag  bool
		quietFlag  bool
		jsonFlag   bool
	)
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&idFlag, "id", "", "显式指定工作区 ID（用于跨机无 Git remote 时强制合并）")
	fs.StringVar(&nameFlag, "name", "", "覆盖工作区显示名")
	fs.BoolVar(&noSubFlag, "no-sub", false, "仅同步当前目录本身，不自动扫描下级子仓")
	fs.BoolVar(&quietFlag, "quiet", false, "静默模式：无错误时不输出普通日志（适合 Hook 触发）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出同步统计")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "id": true, "name": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	var absPath string
	if fs.NArg() > 0 {
		var err error
		absPath, err = filepath.Abs(strings.TrimSpace(fs.Arg(0)))
		if err != nil {
			return err
		}
	} else {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		if nearest := workspace.FindNearestWorkspaceRoot(wd); nearest != "" {
			absPath = nearest
		} else {
			absPath = wd
		}
	}

	scanSub := !noSubFlag
	mounts := []core.WorkspaceMount{{
		ID:      strings.TrimSpace(idFlag),
		Name:    strings.TrimSpace(nameFlag),
		Path:    absPath,
		ScanSub: &scanSub,
	}}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	start := time.Now()
	host := currentHostname()
	candidates, err := workspace.BuildRemoteSyncCandidates(mounts, host, func(wsID, repoKey string, explicitID bool) (*workspace.WorkspaceHashes, error) {
		return client.fetchWorkspaceHashes(ctx, wsID, repoKey, explicitID)
	})
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		if quietFlag && !jsonFlag {
			return nil
		}
		return errors.New("no .fernflow or .trellis workspaces found under " + absPath)
	}

	var total workspace.SyncResult
	skipped := 0
	for _, cand := range candidates {
		if !cand.NeedsUpload() {
			skipped++
			continue
		}
		res, err := client.pushWorkspaceSync(ctx, cand.Payload)
		if err != nil {
			return fmt.Errorf("sync workspace %s: %w", cand.Payload.Workspace.ID, err)
		}
		total.WorkspacesSynced += res.WorkspacesSynced
		total.WorkspacesCreated += res.WorkspacesCreated
		total.TasksUpserted += res.TasksUpserted
		total.TasksDeleted += res.TasksDeleted
		total.SpecsUpserted += res.SpecsUpserted
		total.SpecsDeleted += res.SpecsDeleted
		total.DocsUpserted += res.DocsUpserted
		total.DocsDeleted += res.DocsDeleted
		total.EventsInserted += res.EventsInserted
		total.ChangedWorkspaceIDs = append(total.ChangedWorkspaceIDs, res.ChangedWorkspaceIDs...)
	}
	total.ElapsedMs = time.Since(start).Milliseconds()

	if jsonFlag {
		return writePrettyJSON(ioSet.out, total)
	}
	if quietFlag {
		return nil
	}
	if total.WorkspacesSynced == 0 && skipped > 0 {
		fmt.Fprintf(ioSet.out, "up-to-date: %d workspace(s) unchanged in %dms (0 uploaded)\n", skipped, total.ElapsedMs)
		return nil
	}
	if skipped > 0 {
		fmt.Fprintf(ioSet.out, "synced %d workspace(s), %d unchanged in %dms (tasks +%d/-%d, specs +%d/-%d, docs +%d/-%d, events +%d)\n",
			total.WorkspacesSynced, skipped, total.ElapsedMs,
			total.TasksUpserted, total.TasksDeleted,
			total.SpecsUpserted, total.SpecsDeleted,
			total.DocsUpserted, total.DocsDeleted,
			total.EventsInserted,
		)
		return nil
	}
	fmt.Fprintf(ioSet.out, "synced %d workspace(s) in %dms (tasks +%d/-%d, specs +%d/-%d, docs +%d/-%d, events +%d)\n",
		total.WorkspacesSynced, total.ElapsedMs,
		total.TasksUpserted, total.TasksDeleted,
		total.SpecsUpserted, total.SpecsDeleted,
		total.DocsUpserted, total.DocsDeleted,
		total.EventsInserted,
	)
	return nil
}

// syncNearestWorkspaceBestEffort 在配置开启 sync_on_push 时，随 abench ask/push 顺手执行一次
// 有超时保护的静默增量同步；任何错误都不会阻塞或影响主命令返回。
func syncNearestWorkspaceBestEffort(client *apiClient) {
	if client == nil || !client.syncOnPush {
		return
	}
	wd, err := os.Getwd()
	if err != nil || wd == "" {
		return
	}
	root := workspace.FindNearestWorkspaceRoot(wd)
	if root == "" {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	scanSub := false
	mounts := []core.WorkspaceMount{{
		Path:    root,
		ScanSub: &scanSub,
	}}
	candidates, err := workspace.BuildRemoteSyncCandidates(mounts, currentHostname(), func(wsID, repoKey string, explicitID bool) (*workspace.WorkspaceHashes, error) {
		return client.fetchWorkspaceHashes(ctx, wsID, repoKey, explicitID)
	})
	if err != nil {
		return
	}
	for _, cand := range candidates {
		if !cand.NeedsUpload() {
			continue
		}
		_, _ = client.pushWorkspaceSync(ctx, cand.Payload)
	}
}

func runWorkspaceHookSnippet(args []string, ioSet cliIO) error {
	target := "all"
	if len(args) > 0 {
		arg := strings.ToLower(strings.TrimSpace(args[0]))
		switch arg {
		case "-h", "--help":
			fmt.Fprintln(ioSet.out, `用法:
  abench workspace hook-snippet [agent|git]

  无参数时同时输出 Agent (Claude Code PostToolUse) 与 Git Hooks 模板。
  所有模板均采用异步非阻塞 + 静默失败策略，不会拖慢 Agent 工具调用或 Git 提交。`)
			return nil
		case "agent", "git", "all":
			target = arg
		default:
			return fmt.Errorf("unknown hook-snippet target %q (want: agent, git)", arg)
		}
	}

	if target == "all" || target == "agent" {
		fmt.Fprintln(ioSet.out, `# 1) Claude Code / Agent PostToolUse Hook (~/.claude/settings.json 或 .claude/settings.json)
#    仅在执行任务写入命令 (create/update/archive/restore/link) 后异步触发增量同步，不阻塞主对话：
{
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash -c 'payload=$(cat); echo \"$payload\" | grep -qE \"(task\\.py|fernflow|trellis).*(create|update|archive|restore|link|finish)\" && command -v abench >/dev/null 2>&1 && (nohup abench workspace sync --no-sub --quiet >/dev/null 2>&1 &); exit 0'",
            "timeout": 5
          }
        ]
      }
    ]
  }
}`)
	}

	if target == "all" {
		fmt.Fprintln(ioSet.out)
	}

	if target == "all" || target == "git" {
		fmt.Fprintln(ioSet.out, `# 2) Git Hooks (.git/hooks/post-commit, post-merge, post-checkout 或全局 core.hooksPath)
#    在提交、拉取合并或切分支后后台异步增量同步，立即返回不卡住 git：
#!/usr/bin/env sh
if command -v abench >/dev/null 2>&1; then
  (abench workspace sync --no-sub --quiet >/dev/null 2>&1 &)
fi
exit 0`)
	}
	return nil
}

func (c *apiClient) fetchWorkspaceHashes(ctx context.Context, workspaceID, repoKey string, explicitID bool) (*workspace.WorkspaceHashes, error) {
	endpoint := c.baseURL + "/api/workspaces/" + url.PathEscape(workspaceID) + "/hashes"
	q := url.Values{}
	if strings.TrimSpace(repoKey) != "" {
		q.Set("repo_key", strings.TrimSpace(repoKey))
	}
	if explicitID {
		q.Set("explicit_id", "1")
	}
	if encoded := q.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var out workspace.WorkspaceHashes
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8*1024*1024)).Decode(&out); err != nil {
		return nil, err
	}
	if out.Hashes == nil {
		out.Hashes = map[string]string{}
	}
	return &out, nil
}

func (c *apiClient) pushWorkspaceSync(ctx context.Context, payload workspace.SyncPayload) (workspace.SyncResult, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return workspace.SyncResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/workspaces/sync", bytes.NewReader(body))
	if err != nil {
		return workspace.SyncResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return workspace.SyncResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return workspace.SyncResult{}, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		Result workspace.SyncResult `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&out); err != nil {
		return workspace.SyncResult{}, err
	}
	return out.Result, nil
}
