package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mudssky/agent-bench/internal/adapters/tasksource"
	"github.com/mudssky/agent-bench/internal/core"
)

type edgeTaskSourceSyncItem struct {
	SourceID      string `json:"source_id"`
	SourceName    string `json:"source_name"`
	WorkspaceID   string `json:"workspace_id"`
	Skipped       bool   `json:"skipped,omitempty"`
	TasksUpserted int    `json:"tasks_upserted"`
	TasksDeleted  int    `json:"tasks_deleted"`
	DocsUpserted  int    `json:"docs_upserted"`
	DocsDeleted   int    `json:"docs_deleted"`
	Error         string `json:"error,omitempty"`
}

type edgeTaskSourceSyncSummary struct {
	SourcesSynced  int                      `json:"sources_synced"`
	SourcesSkipped int                      `json:"sources_skipped"`
	SourcesFailed  int                      `json:"sources_failed"`
	TasksUpserted  int                      `json:"tasks_upserted"`
	TasksDeleted   int                      `json:"tasks_deleted"`
	DocsUpserted   int                      `json:"docs_upserted"`
	DocsDeleted    int                      `json:"docs_deleted"`
	ElapsedMs      int64                    `json:"elapsed_ms"`
	Items          []edgeTaskSourceSyncItem `json:"items"`
}

func runTaskSource(args []string, ioSet cliIO) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(ioSet.out, `用法:
  abench task-source sync [--id SOURCE_ID] [--full] [--interval 2h] [--config PATH] [--server URL] [--token TOKEN] [--quiet] [--json]
    在边缘工作机（如仅可访问内网 GitLab 的跳板机/办公机）读取本机 config.json 中的 task_sources，
    先向中心 agent-bench 服务端拉取哈希表，再按 updated_after + 内容哈希增量拉取外部 Issue 与评论并推送至中心库。

  abench task-source watch [--id SOURCE_ID] [--schedule "09:00,11:00,13:30,15:30,17:30,20:00"] [--tz Asia/Shanghai] [--config PATH] [--server URL] [--token TOKEN] [--quiet]
    轻量常驻边缘采集守护模式：单向订阅中心服务端 /api/events SSE，在网页/桌面端点击「增量同步」时毫秒级唤醒执行一次增量同步，
    并按 --schedule 指定的白天时间点自动低频定时同步（每轮自动热重载本机 config.json，支持并发去重合并）。

  abench task-source test [--id SOURCE_ID] [--config PATH] [--json]
    校验本机 config.json 中配置的外部任务源连通性与 Token 权限（绝不输出明文 Token）。

  abench task-source list [--config PATH] [--json]
    列出本机 config.json 中已配置的外部任务源脱敏摘要。`)
		return nil
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "sync":
		return runTaskSourceSync(args[1:], ioSet)
	case "watch":
		return runTaskSourceWatch(args[1:], ioSet)
	case "test":
		return runTaskSourceTest(args[1:], ioSet)
	case "list":
		return runTaskSourceList(args[1:], ioSet)
	default:
		return fmt.Errorf("unknown task-source subcommand %q (want: sync, watch, test, list)", sub)
	}
}

func runTaskSourceList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task-source list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var configFlag string
	var jsonFlag bool
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{"config": true})); err != nil {
		return err
	}

	cfg, err := loadTaskSourceCLIConfig(configFlag)
	if err != nil {
		return err
	}

	type redactedItem struct {
		ID         string   `json:"id"`
		Name       string   `json:"name"`
		Kind       string   `json:"kind"`
		Enabled    bool     `json:"enabled"`
		BaseURL    string   `json:"base_url"`
		HasToken   bool     `json:"has_token"`
		Scopes     []string `json:"scopes"`
		ProjectIDs []string `json:"project_ids,omitempty"`
		GroupIDs   []string `json:"group_ids,omitempty"`
	}
	items := make([]redactedItem, 0, len(cfg.TaskSources))
	for _, s := range cfg.TaskSources {
		items = append(items, redactedItem{
			ID:         s.ID,
			Name:       s.Name,
			Kind:       string(s.Kind),
			Enabled:    s.EffectiveEnabled(),
			BaseURL:    s.NormalizedBaseURL(),
			HasToken:   resolveEdgeSourceToken(s.Token) != "",
			Scopes:     s.EffectiveScopes(),
			ProjectIDs: s.ProjectIDs,
			GroupIDs:   s.GroupIDs,
		})
	}
	if jsonFlag {
		return writePrettyJSON(ioSet.out, items)
	}
	if len(items) == 0 {
		fmt.Fprintln(ioSet.out, "未在本机 config.json 中找到 task_sources 配置。")
		return nil
	}
	for _, it := range items {
		state := "enabled"
		if !it.Enabled {
			state = "disabled"
		}
		fmt.Fprintf(ioSet.out, "%-16s  %-8s  %-8s  %s  (%s)\n", it.ID, it.Kind, state, it.BaseURL, it.Name)
	}
	return nil
}

func runTaskSourceTest(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task-source test", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)
	var configFlag, idFlag string
	var jsonFlag bool
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&idFlag, "id", "", "仅测试指定 ID 的任务源")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{"config": true, "id": true})); err != nil {
		return err
	}

	cfg, err := loadTaskSourceCLIConfig(configFlag)
	if err != nil {
		return err
	}
	sources, err := selectEdgeTaskSources(cfg.TaskSources, idFlag, true)
	if err != nil {
		return err
	}

	providers := defaultEdgeProviders()
	type testEntry struct {
		ID     string                `json:"id"`
		Name   string                `json:"name"`
		Result tasksource.TestResult `json:"result"`
	}
	results := make([]testEntry, 0, len(sources))
	hadErr := false

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, src := range sources {
		p, ok := providers[src.Kind]
		if !ok {
			hadErr = true
			results = append(results, testEntry{
				ID:     src.ID,
				Name:   src.Name,
				Result: tasksource.TestResult{OK: false, Message: fmt.Sprintf("unsupported source kind %q", src.Kind)},
			})
			continue
		}
		resolved := src.Clone()
		resolved.Token = resolveEdgeSourceToken(src.Token)
		res, tErr := p.TestConnection(ctx, resolved)
		if tErr != nil || !res.OK {
			hadErr = true
		}
		results = append(results, testEntry{ID: src.ID, Name: src.Name, Result: res})
	}

	if jsonFlag {
		_ = writePrettyJSON(ioSet.out, results)
	} else {
		for _, r := range results {
			mark := "OK"
			if !r.Result.OK {
				mark = "FAIL"
			}
			fmt.Fprintf(ioSet.out, "[%s] %s (%s): %s\n", mark, r.ID, r.Name, r.Result.Message)
		}
	}
	if hadErr {
		return errors.New("one or more task source connection checks failed")
	}
	return nil
}

func runTaskSourceSync(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task-source sync", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag       string
		tokenFlag        string
		configFlag       string
		dataDirFlag      string
		idFlag           string
		issueFlag        string
		intervalFlag     string
		sinceFlag        string
		lookbackDaysFlag int
		fullFlag         bool
		quietFlag        bool
		jsonFlag         bool
	)
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "中心服务端鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "本机配置文件路径")
	fs.StringVar(&dataDirFlag, "data-dir", "", "本地游标存储目录（默认 ~/.local/share/agent-bench）")
	fs.StringVar(&idFlag, "id", "", "仅同步指定 ID 的任务源")
	fs.StringVar(&issueFlag, "issue", "", "可选：仅强制刷新单条外部工单（如 owner/repo#42）")
	fs.StringVar(&intervalFlag, "interval", "", "可选定时轮询间隔（如 3m、5m）；留空执行一次即退出")
	fs.StringVar(&sinceFlag, "since", "", "可选回看起始时间（RFC3339 或 YYYY-MM-DD），覆盖默认游标")
	fs.IntVar(&lookbackDaysFlag, "lookback-days", 0, "可选相对回看天数（如 7 表示最近 7 天，与 --since 二选一）")
	fs.BoolVar(&fullFlag, "full", false, "忽略本地增量游标，强制全量对齐并清理远端已移除项")
	fs.BoolVar(&quietFlag, "quiet", false, "静默模式：无错误时不输出普通日志")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出同步统计")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "data-dir": true, "id": true, "issue": true, "interval": true, "since": true, "lookback-days": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	sinceOverride, err := parseEdgeSyncSince(sinceFlag, lookbackDaysFlag, time.Now().UTC())
	if err != nil {
		return err
	}

	var interval time.Duration
	if strings.TrimSpace(intervalFlag) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(intervalFlag))
		if err != nil || d < 30*time.Second {
			return errors.New("invalid --interval: must be a duration >= 30s (e.g. 3m, 5m)")
		}
		interval = d
	}

	cfg, err := loadTaskSourceCLIConfig(configFlag)
	if err != nil {
		return err
	}
	sources, err := selectEdgeTaskSources(cfg.TaskSources, idFlag, false)
	if err != nil {
		return err
	}

	dataDir := strings.TrimSpace(dataDirFlag)
	if dataDir == "" {
		dataDir = core.DefaultDataDir()
	}
	cursorPath := filepath.Join(dataDir, "task-source-cursors.json")
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	providers := defaultEdgeProviders()

	runOnce := func(ctx context.Context, forceFull bool, since time.Time, targetExternalID string, targetRelDir string) (edgeTaskSourceSyncSummary, error) {
		return syncEdgeTaskSourcesOnce(ctx, client, providers, sources, cursorPath, forceFull, since, targetExternalID, targetRelDir)
	}

	if interval == 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		summary, syncErr := runOnce(ctx, fullFlag, sinceOverride, strings.TrimSpace(issueFlag), "")
		if jsonFlag {
			_ = writePrettyJSON(ioSet.out, summary)
		} else if !quietFlag {
			printEdgeSyncSummary(ioSet.out, summary)
		}
		return syncErr
	}

	// 常驻定时采集模式（类似 agentsview publisher）
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if !quietFlag && !jsonFlag {
		fmt.Fprintf(ioSet.err, "agent-bench edge task-source collector started (%d source(s), interval=%s, server=%s)\n",
			len(sources), interval, client.baseURL)
	}

	first := true
	for {
		roundCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		roundSince := time.Time{}
		if first {
			roundSince = sinceOverride
		} else if lookbackDaysFlag > 0 {
			roundSince = time.Now().UTC().AddDate(0, 0, -lookbackDaysFlag)
		}
		summary, syncErr := runOnce(roundCtx, first && fullFlag, roundSince, "", "")
		cancel()
		first = false

		if jsonFlag {
			_ = writePrettyJSON(ioSet.out, summary)
		} else if !quietFlag {
			printEdgeSyncSummary(ioSet.out, summary)
		}
		if syncErr != nil && !quietFlag {
			fmt.Fprintf(ioSet.err, "warning: edge sync error: %v\n", syncErr)
		}

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func parseEdgeSyncSince(sinceRaw string, lookbackDays int, now time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(sinceRaw)
	if trimmed != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
			return parsed.UTC(), nil
		}
		if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
			return parsed.UTC(), nil
		}
		return time.Time{}, fmt.Errorf("invalid --since %q (expected RFC3339 or YYYY-MM-DD)", trimmed)
	}
	if lookbackDays < 0 {
		return time.Time{}, errors.New("invalid --lookback-days: must be >= 0")
	}
	if lookbackDays > 0 {
		if lookbackDays > 3650 {
			lookbackDays = 3650
		}
		return now.UTC().AddDate(0, 0, -lookbackDays), nil
	}
	return time.Time{}, nil
}

func syncEdgeTaskSourcesOnce(
	ctx context.Context,
	client *apiClient,
	providers map[core.TaskSourceKind]tasksource.Provider,
	sources []core.TaskSourceConfig,
	cursorPath string,
	forceFull bool,
	sinceOverride time.Time,
	targetExternalID string,
	targetRelDir string,
) (edgeTaskSourceSyncSummary, error) {
	start := time.Now()
	cursors := loadEdgeSourceCursors(cursorPath)
	cursorsDirty := false
	host := currentHostname()

	summary := edgeTaskSourceSyncSummary{
		Items: make([]edgeTaskSourceSyncItem, 0, len(sources)),
	}
	var firstErr error

	for _, rawSrc := range sources {
		src := rawSrc.Clone()
		src.Token = resolveEdgeSourceToken(rawSrc.Token)
		wsID := src.WorkspaceID()
		item := edgeTaskSourceSyncItem{
			SourceID:    src.ID,
			SourceName:  src.Name,
			WorkspaceID: wsID,
		}

		provider, ok := providers[src.Kind]
		if !ok {
			item.Error = fmt.Sprintf("unsupported source kind %q", src.Kind)
			summary.SourcesFailed++
			summary.Items = append(summary.Items, item)
			if firstErr == nil {
				firstErr = errors.New(item.Error)
			}
			continue
		}

		targetExtID := strings.TrimSpace(targetExternalID)
		// 1. 拉取中心服务端已保存的哈希指纹表（单条工单强制刷新时跳过哈希比对，确保完整覆盖状态与评论）
		var existingHashes map[string]string
		existsOnServer := false
		if targetExtID == "" {
			if h, hErr := client.fetchWorkspaceHashes(ctx, wsID, "", true); hErr == nil && h != nil {
				existingHashes = h.Hashes
				existsOnServer = h.Exists
			}
		}

		var updatedAfter time.Time
		if targetExtID == "" && !forceFull && existsOnServer {
			if !sinceOverride.IsZero() {
				updatedAfter = sinceOverride.UTC()
			} else if rawTs := strings.TrimSpace(cursors[src.ID]); rawTs != "" {
				if parsed, pErr := time.Parse(time.RFC3339Nano, rawTs); pErr == nil {
					updatedAfter = parsed
				}
			}
		}

		now := time.Now().UTC()
		runID := fmt.Sprintf("edge-%s-%d", src.ID, now.UnixNano())
		reportProgress := func(phase, msg string, current, total, tasksUpserted, docsUpserted int, errMsg string) {
			client.reportSyncProgressBestEffort(ctx, core.SyncProgressEvent{
				RunID:         runID,
				SourceID:      src.ID,
				SourceName:    src.Name,
				WorkspaceID:   wsID,
				Host:          host,
				Phase:         phase,
				Message:       msg,
				Current:       current,
				Total:         total,
				TasksUpserted: tasksUpserted,
				DocsUpserted:  docsUpserted,
				Error:         errMsg,
			})
		}

		initMsg := "正在连接外部源拉取任务…"
		if targetExtID != "" {
			initMsg = fmt.Sprintf("正在刷新工单 %s…", targetExtID)
		}
		reportProgress("fetching", initMsg, 0, 0, 0, 0, "")
		payload, err := provider.Sync(ctx, src, tasksource.SyncCursor{
			UpdatedAfter:     updatedAfter,
			TargetExternalID: targetExtID,
			TargetRelDir:     strings.TrimSpace(targetRelDir),
			ExistingHashes:   existingHashes,
			Now:              now,
			OnProgress: func(phase, message string, current, total int) {
				reportProgress(phase, message, current, total, 0, 0, "")
			},
		})
		if err != nil {
			item.Error = err.Error()
			summary.SourcesFailed++
			summary.Items = append(summary.Items, item)
			reportProgress("error", "拉取失败", 0, 0, 0, 0, err.Error())
			if firstErr == nil {
				firstErr = fmt.Errorf("source %s: %w", src.ID, err)
			}
			continue
		}

		// 标注采集宿主并保留外部源工作区类型（Kind=gitlab）
		if host != "" {
			payload.Workspace.SourceHost = host
		}

		if existsOnServer && !payload.HasChanges() {
			item.Skipped = true
			summary.SourcesSkipped++
			summary.Items = append(summary.Items, item)
			cursors[src.ID] = now.Add(-2 * time.Second).Format(time.RFC3339)
			cursorsDirty = true
			reportProgress("done", "已是最新（无新增变动）", 1, 1, 0, 0, "")
			continue
		}

		reportProgress("pushing", fmt.Sprintf("正在推送至中心库（任务 %d / 文档 %d）…", len(payload.UpsertTasks), len(payload.UpsertDocs)), 0, 0, len(payload.UpsertTasks), len(payload.UpsertDocs), "")
		wsRes, pushErr := client.pushWorkspaceSync(ctx, payload)
		if pushErr != nil {
			item.Error = pushErr.Error()
			summary.SourcesFailed++
			summary.Items = append(summary.Items, item)
			reportProgress("error", "推送中心库失败", 0, 0, 0, 0, pushErr.Error())
			if firstErr == nil {
				firstErr = fmt.Errorf("push source %s: %w", src.ID, pushErr)
			}
			continue
		}

		item.TasksUpserted = wsRes.TasksUpserted
		item.TasksDeleted = wsRes.TasksDeleted
		item.DocsUpserted = wsRes.DocsUpserted
		item.DocsDeleted = wsRes.DocsDeleted
		summary.SourcesSynced++
		summary.TasksUpserted += wsRes.TasksUpserted
		summary.TasksDeleted += wsRes.TasksDeleted
		summary.DocsUpserted += wsRes.DocsUpserted
		summary.DocsDeleted += wsRes.DocsDeleted
		summary.Items = append(summary.Items, item)

		if targetExtID == "" {
			cursors[src.ID] = now.Add(-2 * time.Second).Format(time.RFC3339)
			cursorsDirty = true
		}
		doneMsg := fmt.Sprintf("同步完成（任务 +%d / 文档 +%d）", wsRes.TasksUpserted, wsRes.DocsUpserted)
		if targetExtID != "" {
			if wsRes.TasksDeleted > 0 {
				doneMsg = fmt.Sprintf("工单 %s 已在远端删除，已从本地看板移除", targetExtID)
			} else {
				doneMsg = fmt.Sprintf("已刷新工单 %s", targetExtID)
			}
		} else if wsRes.TasksDeleted > 0 && wsRes.TasksUpserted == 0 {
			doneMsg = fmt.Sprintf("同步完成（已清理移除项 %d）", wsRes.TasksDeleted)
		}
		reportProgress("done", doneMsg, 1, 1, wsRes.TasksUpserted, wsRes.DocsUpserted, "")
	}

	if cursorsDirty {
		_ = saveEdgeSourceCursors(cursorPath, cursors)
	}
	summary.ElapsedMs = time.Since(start).Milliseconds()
	return summary, firstErr
}

func defaultEdgeProviders() map[core.TaskSourceKind]tasksource.Provider {
	gl := tasksource.NewGitLabProvider()
	gt := tasksource.NewGiteaProvider()
	gh := tasksource.NewGitHubProvider()
	return map[core.TaskSourceKind]tasksource.Provider{
		gl.Kind(): gl,
		gt.Kind(): gt,
		gh.Kind(): gh,
	}
}

func loadTaskSourceCLIConfig(configFlag string) (core.Config, error) {
	cfgPath := strings.TrimSpace(configFlag)
	if cfgPath == "" {
		cfgPath = filepath.Join(core.DefaultConfigDir(), "config.json")
	}
	wd, _ := os.Getwd()
	projectCfg := ""
	if wd != "" {
		projectCfg = core.FindProjectConfigPath(wd)
	}
	return core.LoadLayeredConfig(cfgPath, projectCfg, os.Getenv)
}

func selectEdgeTaskSources(all []core.TaskSourceConfig, idFlag string, includeDisabled bool) ([]core.TaskSourceConfig, error) {
	targetID := strings.TrimSpace(idFlag)
	var out []core.TaskSourceConfig
	for _, s := range all {
		if strings.TrimSpace(s.ID) == "" {
			continue
		}
		if targetID != "" {
			if s.ID == targetID {
				out = append(out, s)
			}
			continue
		}
		if includeDisabled || s.EffectiveEnabled() {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		if targetID != "" {
			return nil, fmt.Errorf("task source %q not found in local config.json", targetID)
		}
		return nil, errors.New("no enabled task_sources found in local config.json")
	}
	return out, nil
}

// resolveEdgeSourceToken 支持直接 Token 字符串、env:VAR_NAME 或 file:/abs/path 间接读取密钥，
// 避免在明文配置中硬编码敏感凭据。
func resolveEdgeSourceToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "env:") {
		return strings.TrimSpace(os.Getenv(strings.TrimSpace(strings.TrimPrefix(trimmed, "env:"))))
	}
	if strings.HasPrefix(trimmed, "file:") {
		path := strings.TrimSpace(strings.TrimPrefix(trimmed, "file:"))
		if path != "" {
			if data, err := os.ReadFile(path); err == nil {
				return strings.TrimSpace(string(data))
			}
		}
		return ""
	}
	return trimmed
}

func loadEdgeSourceCursors(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(data, &out)
	return out
}

func saveEdgeSourceCursors(path string, cursors map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cursors, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func printEdgeSyncSummary(w interface{ Write([]byte) (int, error) }, s edgeTaskSourceSyncSummary) {
	if s.SourcesSynced == 0 && s.SourcesFailed == 0 && s.SourcesSkipped > 0 {
		fmt.Fprintf(w, "up-to-date: %d task source(s) unchanged in %dms (0 uploaded)\n", s.SourcesSkipped, s.ElapsedMs)
		return
	}
	fmt.Fprintf(w, "synced %d task source(s) (%d unchanged, %d failed) in %dms (tasks +%d/-%d, docs +%d/-%d)\n",
		s.SourcesSynced, s.SourcesSkipped, s.SourcesFailed, s.ElapsedMs,
		s.TasksUpserted, s.TasksDeleted, s.DocsUpserted, s.DocsDeleted,
	)
	for _, it := range s.Items {
		if it.Error != "" {
			fmt.Fprintf(w, "  [error] %s (%s): %s\n", it.SourceID, it.SourceName, it.Error)
		}
	}
}
