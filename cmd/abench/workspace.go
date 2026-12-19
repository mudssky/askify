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
	"path/filepath"
	"strings"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/workspace"
	"github.com/mudssky/agent-bench/internal/core"
)

func runWorkspace(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench workspace sync [PATH] [--name NAME] [--no-sub] [--server URL] [--token TOKEN] [--json]
    扫描本机目录（默认当前目录）中的 .fernflow / .trellis 工作区与运行期事件，
    按内容哈希增量同步到中心 agent-bench 服务端的 SQLite 观测库（无需在本机常驻守护进程）。`)
		return nil
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "sync":
		return runWorkspaceSync(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown workspace subcommand %q (want: sync)", sub)
	}
}

func runWorkspaceSync(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("workspace sync", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag string
		tokenFlag  string
		configFlag string
		nameFlag   string
		noSubFlag  bool
		jsonFlag   bool
	)
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&nameFlag, "name", "", "覆盖工作区显示名")
	fs.BoolVar(&noSubFlag, "no-sub", false, "仅同步当前目录本身，不自动扫描下级子仓")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出同步统计")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "name": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	targetPath := "."
	if fs.NArg() > 0 {
		targetPath = strings.TrimSpace(fs.Arg(0))
	}
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		return err
	}
	scanSub := !noSubFlag
	mounts := []core.WorkspaceMount{{
		Name:    strings.TrimSpace(nameFlag),
		Path:    absPath,
		ScanSub: &scanSub,
	}}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	host := currentHostname()
	payloads, err := workspace.BuildRemoteSyncPayloads(mounts, host, func(wsID string) (map[string]string, error) {
		return client.fetchWorkspaceHashes(ctx, wsID)
	})
	if err != nil {
		return err
	}
	if len(payloads) == 0 {
		return errors.New("no .fernflow or .trellis workspaces found under " + absPath)
	}

	var total workspace.SyncResult
	start := time.Now()
	for _, p := range payloads {
		res, err := client.pushWorkspaceSync(ctx, p)
		if err != nil {
			return fmt.Errorf("sync workspace %s: %w", p.Workspace.ID, err)
		}
		total.WorkspacesSynced += res.WorkspacesSynced
		total.TasksUpserted += res.TasksUpserted
		total.TasksDeleted += res.TasksDeleted
		total.SpecsUpserted += res.SpecsUpserted
		total.SpecsDeleted += res.SpecsDeleted
		total.DocsUpserted += res.DocsUpserted
		total.DocsDeleted += res.DocsDeleted
		total.EventsInserted += res.EventsInserted
	}
	total.ElapsedMs = time.Since(start).Milliseconds()

	if jsonFlag {
		return writePrettyJSON(ioSet.out, total)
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

func (c *apiClient) fetchWorkspaceHashes(ctx context.Context, workspaceID string) (map[string]string, error) {
	endpoint := c.baseURL + "/api/workspaces/" + url.PathEscape(workspaceID) + "/hashes"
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
	return out.Hashes, nil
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
