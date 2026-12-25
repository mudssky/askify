package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mudssky/askify/internal/adapters/tasksource"
	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
	"github.com/mudssky/askify/internal/session"
	"github.com/mudssky/askify/web"
)

// version defaults to the dev channel and is overridden at release build time via -ldflags "-X main.version=...".
var version = "0.7.10-dev"

type stringSliceFlag []string

func (s *stringSliceFlag) String() string {
	return strings.Join(*s, ",")
}

func (s *stringSliceFlag) Set(value string) error {
	*s = append(*s, value)
	return nil
}

type cliIO struct {
	in  io.Reader
	out io.Writer
	err io.Writer
}

func main() {
	ioSet := cliIO{in: os.Stdin, out: os.Stdout, err: os.Stderr}
	if err := runCLI(os.Args[1:], ioSet); err != nil {
		fmt.Fprintf(os.Stderr, "askify error: %v\n", err)
		os.Exit(1)
	}
}

func runCLI(args []string, ioSet cliIO) error {
	startedAt := time.Now()
	root := newRootCmd(ioSet)
	root.SetArgs(args)
	err := root.Execute()
	reportCLITelemetry(args, time.Since(startedAt), err)
	return err
}

func runServe(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		listenFlag    string
		dataDirFlag   string
		configFlag    string
		tokenFlag     string
		publicURLFlag string
		workspaceFlag stringSliceFlag
		openFlag      bool
	)
	fs.StringVar(&listenFlag, "listen", "", "监听地址（默认 127.0.0.1:4173，跨 Tailscale 可用 0.0.0.0:4173）")
	fs.StringVar(&dataDirFlag, "data-dir", "", "数据存储目录（默认 XDG 数据目录）")
	fs.StringVar(&configFlag, "config", "", "配置文件路径（默认 ~/.config/askify/config.json）")
	fs.StringVar(&tokenFlag, "token", "", "覆盖访问 Token（非 loopback 自动生成并持久化）")
	fs.StringVar(&publicURLFlag, "public-url", "", "可选外部直达基址（用于外部通知点击跳转）")
	fs.Var(&workspaceFlag, "workspace", "只读观测工作区根目录，格式 [name=]/abs/path（可重复传入）")
	fs.BoolVar(&openFlag, "open", false, "启动后显式使用本机浏览器打开工作台（默认关闭，不自动弹窗）")

	if err := fs.Parse(args); err != nil {
		return err
	}

	cfgPath := resolveConfigPath(configFlag)
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}
	cfg, err := core.LoadLayeredConfig(cfgPath, projCfg, os.Getenv)
	if err != nil {
		return err
	}

	if listenFlag != "" {
		cfg.Listen = listenFlag
	}
	if cfg.Listen == "" {
		cfg.Listen = core.DefaultListenAddr
	}
	if publicURLFlag != "" {
		cfg.PublicURL = publicURLFlag
	}
	if len(workspaceFlag) > 0 {
		var cliMounts []core.WorkspaceMount
		for _, spec := range workspaceFlag {
			cliMounts = append(cliMounts, core.ParseWorkspaceSpecs(spec)...)
		}
		if len(cliMounts) > 0 {
			cfg.Workspaces = cliMounts
		}
	}

	needAuth := !server.IsLoopbackListen(cfg.Listen)
	activeToken := strings.TrimSpace(tokenFlag)
	if activeToken == "" && needAuth {
		activeToken = strings.TrimSpace(cfg.Token)
	}
	tokenGenerated := false

	publicBase := cfg.PublicURL
	if publicBase == "" {
		publicBase = listenToBaseURL(cfg.Listen)
	}

	dataDir := dataDirFlag
	if dataDir == "" {
		dataDir = core.DefaultDataDir()
	}

	store, wsRegistry, closeDBs, err := initServerDatabases(dataDir, cfg, cfgPath)
	if err != nil {
		return err
	}
	defer closeDBs()

	needsModeChoice := false
	if needAuth && activeToken == "" && strings.TrimSpace(cfg.Auth.Mode) == "" {
		hasUsers := false
		if authRepo := store.Auth(); authRepo != nil {
			hasUsers, _ = authRepo.HasAnyUsers(context.Background())
		}
		if hasUsers {
			cfg.Auth.Mode = core.AuthModeMultiUser
		} else {
			needsModeChoice = true
		}
	}
	if needAuth && !needsModeChoice && !cfg.Auth.IsMultiUser() && activeToken == "" {
		generated, genErr := core.GenerateToken()
		if genErr != nil {
			return genErr
		}
		activeToken = generated
		cfg.Token = generated
		tokenGenerated = true
		if saveErr := core.SaveConfig(cfgPath, cfg); saveErr != nil {
			fmt.Fprintf(ioSet.err, "warning: failed to persist generated token to %s: %v\n", cfgPath, saveErr)
		}
	}

	blobStore, err := initBlobStore(dataDir, cfg.Storage)
	if err != nil {
		return err
	}

	webFS, err := web.DistFS()
	if err != nil {
		return fmt.Errorf("load embedded web assets: %w", err)
	}

	var bootSync workspace.SyncResult
	if len(cfg.Workspaces) > 0 {
		if res, syncErr := wsRegistry.SyncLocal(); syncErr != nil {
			fmt.Fprintf(ioSet.err, "warning: initial workspace sync failed: %v\n", syncErr)
		} else {
			bootSync = res
		}
	}

	taskSourceMgr := tasksource.NewManager(tasksource.ManagerOptions{
		Sources:    cfg.TaskSources,
		Workspaces: wsRegistry,
		OnSave: func(updated []core.TaskSourceConfig) error {
			latest, loadErr := core.LoadConfig(cfgPath)
			if loadErr != nil {
				latest = core.DefaultConfig()
			}
			latest.TaskSources = updated
			return core.SaveConfig(cfgPath, latest)
		},
	})

	releasesDir := strings.TrimSpace(os.Getenv("ASKIFY_RELEASES_DIR"))
	if releasesDir == "" {
		releasesDir = filepath.Join(dataDir, "releases")
	}

	workspacesFromEnv := len(workspaceFlag) > 0 || strings.TrimSpace(os.Getenv(core.EnvKey("WORKSPACES"))) != ""
	srv := server.New(server.Options{
		Store:             store,
		Blobs:             blobStore,
		Workspaces:        wsRegistry,
		WorkspacesFromEnv: workspacesFromEnv,
		OnWorkspacesSave: func(updated []core.WorkspaceMount) error {
			latest, loadErr := core.LoadConfig(cfgPath)
			if loadErr != nil {
				latest = core.DefaultConfig()
			}
			latest.Workspaces = updated
			return core.SaveConfig(cfgPath, latest)
		},
		TaskSources:     taskSourceMgr,
		MaxFileBytes:    cfg.Storage.MaxFileBytes(),
		MaxArchiveBytes: cfg.Storage.MaxArchiveBytes(),
		Token:           activeToken,
		Auth:            cfg.Auth,
		NeedsModeChoice: needsModeChoice,
		OnAuthSave: func(updated core.AuthConfig, singleToken string) error {
			latest, loadErr := core.LoadConfig(cfgPath)
			if loadErr != nil {
				latest = core.DefaultConfig()
			}
			latest.Auth = updated
			if strings.TrimSpace(singleToken) != "" {
				latest.Token = strings.TrimSpace(singleToken)
			}
			return core.SaveConfig(cfgPath, latest)
		},
		Version:       version,
		WebFS:         webFS,
		ReleasesDir:   releasesDir,
		PublicURL:     publicBase,
		Notifications: cfg.Notifications,
		OnNotificationsSave: func(updated core.NotificationHubConfig) error {
			latest, loadErr := core.LoadConfig(cfgPath)
			if loadErr != nil {
				latest = core.DefaultConfig()
			}
			latest.Notifications = updated
			return core.SaveConfig(cfgPath, latest)
		},
	})

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.Listen, err)
	}

	httpServer := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Fprintf(ioSet.err, "askify %s listening on http://%s\n", version, ln.Addr().String())
	fmt.Fprintf(ioSet.err, "  db:     %s (%s)\n", store.StoragePath(), store.DBDriver())
	fmt.Fprintf(ioSet.err, "  blobs:  %s (max_file=%dMB, max_archive=%dMB)\n",
		blobStore.Driver(), cfg.Storage.MaxFileMB, cfg.Storage.MaxArchiveMB)
	if du, ok := blobStore.(blob.DirectUploader); ok && du.DirectUploadEnabled() {
		fmt.Fprintf(ioSet.err, "  upload: direct presigned PUT (S3/RustFS)\n")
	}
	fmt.Fprintf(ioSet.err, "  config: %s\n", cfgPath)
	fmt.Fprintf(ioSet.err, "  mode:   %s (queue=%s, auto_advance=%v)\n",
		cfg.Mode.DefaultMode, cfg.Mode.Queue.Order, cfg.Mode.Queue.AutoAdvance)
	switch {
	case needsModeChoice:
		fmt.Fprintf(ioSet.err, "  auth:   setup required (open %s/ to choose single or multi-user mode)\n", strings.TrimRight(publicBase, "/"))
		fmt.Fprintf(ioSet.err, "  open:   %s/\n", strings.TrimRight(publicBase, "/"))
	case cfg.Auth.IsMultiUser():
		fmt.Fprintf(ioSet.err, "  auth:   multi-user (dingtalk=%v)\n", cfg.Auth.DingTalk.IsConfigured())
		fmt.Fprintf(ioSet.err, "  open:   %s/\n", strings.TrimRight(publicBase, "/"))
	case activeToken != "":
		if tokenGenerated {
			fmt.Fprintf(ioSet.err, "  auth:   enabled (generated token persisted to %s)\n", cfgPath)
		} else {
			fmt.Fprintf(ioSet.err, "  auth:   enabled (non-loopback or --token)\n")
		}
		fmt.Fprintf(ioSet.err, "  open:   %s/\n", strings.TrimRight(publicBase, "/"))
	default:
		fmt.Fprintf(ioSet.err, "  auth:   disabled (loopback only)\n")
		fmt.Fprintf(ioSet.err, "  open:   http://%s/\n", ln.Addr().String())
	}
	if wsRegistry != nil {
		fmt.Fprintf(ioSet.err, "  ws:     %d workspace(s) synced in %dms (%s: %s, docs +%d, tasks +%d, events +%d)\n",
			wsRegistry.Count(), bootSync.ElapsedMs, wsRegistry.DBDriver(), wsRegistry.StorageLocation(), bootSync.DocsUpserted, bootSync.TasksUpserted, bootSync.EventsInserted)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	wsRegistry.StartBackgroundSync(ctx, 2*time.Minute)
	taskSourceMgr.StartBackgroundSync(ctx)
	srv.StartNotificationHub(ctx)

	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.Serve(ln)
	}()

	if openFlag {
		openTarget := strings.TrimRight(publicBase, "/") + "/"
		if activeToken == "" && !cfg.Auth.IsMultiUser() && !needsModeChoice {
			openTarget = fmt.Sprintf("http://%s/", ln.Addr().String())
		}
		res := maybeOpenBrowser(openTarget, browserOpenOptions{explicitOpen: true})
		emitBrowserOpenOutcome(ioSet.err, openTarget, res, true)
	}

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func runAsk(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag        string
		tokenFlag         string
		configFlag        string
		jsonSpecFlag      string
		questionFlag      string
		summaryFlag       string
		projectFlag       string
		sourceFlag        string
		priorityFlag      string
		batchFlag         string
		sessionKeyFlag    string
		optionsFlag       stringSliceFlag
		filesFlag         stringSliceFlag
		beforeFlag        string
		afterFlag         string
		multiSelect       bool
		allowText         bool
		requireHuman      bool
		noWait            bool
		timeoutFlag       string
		autoTimeoutFlag   string
		onTimeoutFlag     string
		localRefFlag      bool
		serveAssets       bool
		serveHostFlag     string
		forceUpload       bool
		sessionFlag       string
		agentFlag         string
		noSession         bool
		sessionTurns      int
		taskFlag          string
		issueFlag         string
		shareModeFlag     string
		shareLabelFlag    string
		sharePasscodeFlag string
		shareTTLFlag      string
		shareMaxVisits    int
		shareOneTime      bool
		shareDelegate     bool
		openFlag          bool
		noOpenFlag        bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&jsonSpecFlag, "json", "", "从 JSON 文件或标准输入（-）读取结构化连问与富媒体 Ask 定义")
	fs.StringVar(&jsonSpecFlag, "spec", "", "同 --json")
	fs.StringVar(&questionFlag, "question", "", "提问标题（也可直接作为位置参数）")
	fs.StringVar(&summaryFlag, "summary", "", "补充背景说明（支持 Markdown）")
	fs.StringVar(&projectFlag, "project", "", "所属项目名")
	fs.StringVar(&taskFlag, "task", "", "关联内置或本地任务 ID（如 tsk-20261221-001 或 ws/task）")
	fs.StringVar(&issueFlag, "issue", "", "关联外部 Issue 编号或链接（如 owner/repo#42 或 Issue URL）")
	fs.StringVar(&sourceFlag, "source", "cli", "来源标识（如 claude-code / codex / cli）")
	fs.StringVar(&priorityFlag, "priority", "", "队列优先级（urgent|high|normal|low）")
	fs.StringVar(&batchFlag, "batch", "", "可选批次标签（便于 askify wait/collect --batch 批量回收）")
	fs.StringVar(&sessionKeyFlag, "session-key", "", "覆盖自动推导的会话绑定键")
	fs.Var(&optionsFlag, "o", "选项，格式 key:标签 或 key:标签|说明（可重复传入）")
	fs.Var(&optionsFlag, "option", "同 -o")
	fs.Var(&filesFlag, "file", "附带的异构媒体文件或静态 HTML 目录（图片/HTML/Markdown/视频/3D 模型，可重复传入）")
	fs.StringVar(&beforeFlag, "before", "", "改前对比图路径或 URL")
	fs.StringVar(&afterFlag, "after", "", "改后对比图路径或 URL")
	fs.BoolVar(&multiSelect, "multi", false, "是否允许多选")
	fs.BoolVar(&allowText, "allow-text", true, "是否允许自由文本补充（默认开启）")
	fs.BoolVar(&requireHuman, "require-human", false, "强制真人确认（即使在 auto 模式或配置超时也必须等待真人）")
	fs.BoolVar(&noWait, "no-wait", false, "只推送不等待回执（配合后台 askify wait 实现异步并行）")
	fs.StringVar(&timeoutFlag, "timeout", "0", "等待超时（如 10m、30s，0 表示无限等待；若搭配 --on-timeout 自动放行则用作服务端倒计时）")
	fs.StringVar(&autoTimeoutFlag, "auto-timeout", "0", "服务端无人响应自动放行倒计时（如 3m、5m）")
	fs.StringVar(&onTimeoutFlag, "on-timeout", "", "超时策略（wait | auto_recommended | auto_first）")
	fs.BoolVar(&localRefFlag, "local-ref", false, "仅记录本地路径引用而不上传（同机超大文件场景）")
	fs.BoolVar(&serveAssets, "serve-assets", false, "在 CLI 进程内临时起 HTTP Range 文件服务托管大文件（审完自动关闭）")
	fs.StringVar(&serveHostFlag, "serve-host", "", "配合 --serve-assets 显式指定通告主机 IP")
	fs.BoolVar(&forceUpload, "force-upload", false, "忽略单文件默认上传体积保护阈值强行上传")
	fs.StringVar(&sessionFlag, "session", "", "显式指定会话文件或会话 ID")
	fs.StringVar(&agentFlag, "agent", "", "提示来源 Agent（claude|codex|omp|pi|dsh|zcode）")
	fs.BoolVar(&noSession, "no-session", false, "禁用自动附带最近 Agent 会话上下文")
	fs.IntVar(&sessionTurns, "session-turns", 6, "自动摘取最近多少轮会话上下文")
	fs.StringVar(&shareModeFlag, "share", "", "创建 Ask 后顺手生成公开分享链接（vote|signoff）")
	fs.StringVar(&shareLabelFlag, "share-label", "", "拍板场景标签（如 产品确认 / 设计定稿）")
	fs.StringVar(&sharePasscodeFlag, "share-passcode", "", "可选安全码（留空免密；auto 自动生成 4 位提取码）")
	fs.StringVar(&shareTTLFlag, "share-ttl", "24h", "分享链接有效期（如 1h / 24h / 7d / 0）")
	fs.IntVar(&shareMaxVisits, "share-max-visits", 0, "分享链接访问次数兜底上限（0 不限）")
	fs.BoolVar(&shareOneTime, "share-onetime", false, "拍板 1 次后自动锁定链接")
	fs.BoolVar(&shareDelegate, "share-delegate", false, "拍板后直接让渡选择权唤醒 Agent")
	fs.BoolVar(&openFlag, "open", false, "创建后显式尝试用本机浏览器打开审阅链接（覆盖默认 never 策略）")
	fs.BoolVar(&noOpenFlag, "no-open", false, "禁止自动打开浏览器（覆盖配置与环境变量）")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "json": true, "spec": true,
		"question": true, "summary": true, flagNameProject: true, "task": true, "issue": true,
		"source": true, flagNamePriority: true,
		"batch": true, "session-key": true, "o": true, "option": true, "file": true,
		"before": true, "after": true, "timeout": true, "auto-timeout": true, "on-timeout": true,
		"serve-host": true, "session": true, "agent": true, "session-turns": true,
		"share": true, "share-label": true, "share-passcode": true, "share-ttl": true, "share-max-visits": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if openFlag && noOpenFlag {
		return errors.New("--open 与 --no-open 不能同时指定")
	}

	req := core.CreateItemRequest{
		Kind:         core.KindAsk,
		Title:        strings.TrimSpace(questionFlag),
		Summary:      summaryFlag,
		Project:      projectFlag,
		Host:         currentHostname(),
		Source:       sourceFlag,
		SessionKey:   strings.TrimSpace(sessionKeyFlag),
		Batch:        strings.TrimSpace(batchFlag),
		Priority:     core.ItemPriority(priorityFlag),
		RequireHuman: requireHuman,
		TaskRef:      resolveCLITaskRef(taskFlag, issueFlag),
		Ask: &core.AskSpec{
			MultiSelect:   multiSelect,
			AllowFreeText: allowText,
			OnTimeout:     strings.TrimSpace(onTimeoutFlag),
		},
	}

	baseDir, _ := os.Getwd()
	var jsonAutoTimeoutSec int
	if strings.TrimSpace(jsonSpecFlag) != "" {
		spec, specDir, err := readAskJSONInput(jsonSpecFlag, ioSet.in)
		if err != nil {
			return err
		}
		if specDir != "" {
			baseDir = specDir
		}
		if req.Title == "" {
			req.Title = strings.TrimSpace(spec.Title)
			if req.Title == "" {
				req.Title = strings.TrimSpace(spec.Question)
			}
		}
		if req.Summary == "" {
			req.Summary = spec.Summary
		}
		if req.Project == "" {
			req.Project = spec.Project
		}
		if req.Source == "cli" && strings.TrimSpace(spec.Source) != "" {
			req.Source = strings.TrimSpace(spec.Source)
		}
		if req.Priority == "" && strings.TrimSpace(spec.Priority) != "" {
			req.Priority = core.ItemPriority(strings.TrimSpace(spec.Priority))
		}
		if req.Batch == "" {
			req.Batch = strings.TrimSpace(spec.Batch)
		}
		if req.SessionKey == "" {
			req.SessionKey = strings.TrimSpace(spec.SessionKey)
		}
		if !req.RequireHuman && spec.RequireHuman {
			req.RequireHuman = true
		}
		if !noWait && spec.Wait != nil && !*spec.Wait {
			noWait = true
		}
		if spec.MultiSelect {
			req.Ask.MultiSelect = true
		}
		if spec.AllowFreeText != nil {
			req.Ask.AllowFreeText = *spec.AllowFreeText
		}
		if req.Ask.OnTimeout == "" {
			req.Ask.OnTimeout = strings.TrimSpace(spec.OnTimeout)
		}
		if spec.AutoTimeoutSeconds > 0 {
			jsonAutoTimeoutSec = spec.AutoTimeoutSeconds
		} else if spec.TimeoutSeconds > 0 {
			jsonAutoTimeoutSec = spec.TimeoutSeconds
		}
		if spec.Compare != nil {
			cmp, err := spec.Compare.toAskCompare(baseDir)
			if err != nil {
				return fmt.Errorf("ask JSON %w", err)
			}
			req.Ask.Compare = cmp
		}
		if len(spec.Attachments) > 0 {
			for i := range spec.Attachments {
				m, err := spec.Attachments[i].toMediaAsset(baseDir)
				if err != nil {
					return fmt.Errorf("ask JSON attachments[%d]: %w", i, err)
				}
				req.Ask.Attachments = append(req.Ask.Attachments, *m)
			}
		}
		if len(spec.Options) > 0 {
			for i, rawOpt := range spec.Options {
				opt, err := rawOpt.toAskOption(i, baseDir)
				if err != nil {
					return fmt.Errorf("ask JSON %w", err)
				}
				req.Ask.Options = append(req.Ask.Options, opt)
			}
		}
		if len(spec.Questions) > 0 {
			for i, rawQ := range spec.Questions {
				q, err := rawQ.toAskQuestion(i, baseDir)
				if err != nil {
					return fmt.Errorf("ask JSON %w", err)
				}
				req.Ask.Questions = append(req.Ask.Questions, q)
			}
			if req.Title == "" {
				req.Title = req.Ask.Questions[0].Question
				if req.Title == "" {
					req.Title = req.Ask.Questions[0].Header
				}
			}
		}
	}

	if req.Title == "" && fs.NArg() > 0 {
		req.Title = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if req.Title == "" {
		return errors.New("ask requires a question or --json spec (hint: run \"askify guide ask\")")
	}

	for i, raw := range optionsFlag {
		req.Ask.Options = append(req.Ask.Options, parseAskOption(raw, len(req.Ask.Options)+i+1))
	}

	if strings.TrimSpace(beforeFlag) != "" || strings.TrimSpace(afterFlag) != "" {
		cmpIn := &askCompareInput{}
		if strings.TrimSpace(beforeFlag) != "" {
			b := askMediaInput{File: strings.TrimSpace(beforeFlag), Label: "改前 Before"}
			cmpIn.Before = &b
		}
		if strings.TrimSpace(afterFlag) != "" {
			a := askMediaInput{File: strings.TrimSpace(afterFlag), Label: "改后 After"}
			cmpIn.After = &a
		}
		cmp, err := cmpIn.toAskCompare(baseDir)
		if err != nil {
			return err
		}
		req.Ask.Compare = cmp
	}

	for _, f := range filesFlag {
		mIn := askMediaInput{File: strings.TrimSpace(f)}
		m, err := mIn.toMediaAsset(baseDir)
		if err != nil {
			return err
		}
		req.Ask.Attachments = append(req.Ask.Attachments, *m)
	}

	waitTimeout, err := parseOptionalDuration(timeoutFlag)
	if err != nil {
		return err
	}
	autoTimeout, err := parseOptionalDuration(autoTimeoutFlag)
	if err != nil {
		return err
	}
	autoTimeoutSec := int(autoTimeout.Seconds())
	if autoTimeoutSec == 0 {
		if jsonAutoTimeoutSec > 0 {
			autoTimeoutSec = jsonAutoTimeoutSec
		} else if waitTimeout > 0 && req.Ask.OnTimeout != "" && req.Ask.OnTimeout != core.AskOnTimeoutWait {
			autoTimeoutSec = int(waitTimeout.Seconds())
			waitTimeout = 0
		}
	}
	if autoTimeoutSec > 0 {
		req.Ask.TimeoutSeconds = autoTimeoutSec
		if req.Ask.OnTimeout == "" {
			req.Ask.OnTimeout = core.AskOnTimeoutAutoRecommended
		}
	}
	if waitTimeout > 0 && autoTimeoutSec > 0 && int(waitTimeout.Seconds()) <= autoTimeoutSec {
		waitTimeout = time.Duration(autoTimeoutSec+30) * time.Second
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx := context.Background()

	assetSrv, forceWait, assetErr := prepareAskLocalAssets(
		ctx,
		client,
		req.Ask,
		serveAssets,
		serveHostFlag,
		localRefFlag,
		forceUpload,
		ioSet.err,
	)
	if assetErr != nil {
		return assetErr
	}
	if assetSrv != nil {
		defer assetSrv.Close()
	}
	if forceWait {
		noWait = false
	}

	var sessCtx *core.SessionContext
	if !noSession {
		sessCtx = session.Resolve(ctx, session.Options{
			Explicit:  sessionFlag,
			AgentHint: agentFlag,
			MaxTurns:  sessionTurns,
		})
		if sessCtx != nil && req.Source == "cli" && sessCtx.Agent != "" {
			req.Source = sessCtx.Agent
		}
	}
	req.Session = sessCtx

	if req.SessionKey == "" {
		req.SessionKey = session.ResolveKey(session.Options{
			Explicit:  sessionFlag,
			AgentHint: agentFlag,
		})
	}

	item, activeClients, err := client.createItemWithMeta(ctx, req)
	if err != nil {
		return err
	}
	syncNearestWorkspaceBestEffort(client)

	reviewURL := item.ReviewURL
	if strings.TrimSpace(reviewURL) == "" {
		reviewURL = client.itemPreviewURL(item.ID)
		item.ReviewURL = reviewURL
	}
	if !item.Status.IsTerminal() {
		openRes := maybeOpenBrowser(reviewURL, browserOpenOptions{
			policy:         client.browserOpen,
			explicitOpen:   openFlag,
			explicitNoOpen: noOpenFlag,
			activeClients:  activeClients,
		})
		emitBrowserOpenOutcome(ioSet.err, reviewURL, openRes, openFlag)
	}

	var shareResp *cliShareLinkResp
	if strings.TrimSpace(shareModeFlag) != "" {
		shareReq, sErr := buildShareCreateReq(shareCreateOptions{
			targetKind: string(core.ShareTargetAsk),
			targetID:   item.ID,
			mode:       shareModeFlag,
			label:      shareLabelFlag,
			passcode:   sharePasscodeFlag,
			maxVisits:  shareMaxVisits,
			ttl:        shareTTLFlag,
			oneTime:    shareOneTime,
			delegate:   shareDelegate,
		})
		if sErr != nil {
			return sErr
		}
		shareResp, err = client.createShareLink(ctx, shareReq)
		if err != nil {
			return fmt.Errorf("item %s created, but create share link failed: %w", item.ID, err)
		}
		fmt.Fprintf(ioSet.err, "share link (%s): %s\n", shareResp.Mode, shareResp.DirectURL)
		if shareResp.Passcode != "" {
			fmt.Fprintf(ioSet.err, "share passcode: %s (base: %s)\n", shareResp.Passcode, shareResp.ShareURL)
		}
	}

	if noWait || item.Status.IsTerminal() {
		if shareResp != nil {
			return writePrettyJSON(ioSet.out, map[string]any{
				"item":  item,
				"share": shareResp,
			})
		}
		return writePrettyJSON(ioSet.out, item)
	}

	fmt.Fprintf(ioSet.err, "waiting for answer on %s (%s)\n", item.ID, formatTerminalLink(ioSet.err, reviewURL, reviewURL))
	done, err := client.waitItem(ctx, item.ID, waitTimeout)
	if err != nil {
		return err
	}
	if strings.TrimSpace(done.ReviewURL) == "" {
		done.ReviewURL = reviewURL
	}
	return writePrettyJSON(ioSet.out, done)
}

func parseAskOption(raw string, index int) core.AskOption {
	s := strings.TrimSpace(raw)
	recommended := false

	if strings.HasSuffix(s, "*") {
		recommended = true
		s = strings.TrimSpace(strings.TrimSuffix(s, "*"))
	}
	lower := strings.ToLower(s)
	if strings.Contains(s, "（推荐）") || strings.Contains(s, "(推荐)") || strings.Contains(lower, "(recommended)") {
		recommended = true
	}

	key := fmt.Sprintf("opt-%d", index)
	rest := s
	if idx := strings.Index(s, ":"); idx > 0 {
		key = strings.TrimSpace(s[:idx])
		rest = strings.TrimSpace(s[idx+1:])
	}

	label := rest
	desc := ""
	if pipe := strings.Index(rest, "|"); pipe >= 0 {
		label = strings.TrimSpace(rest[:pipe])
		desc = strings.TrimSpace(rest[pipe+1:])
	}
	if label == "" {
		label = key
	}
	return core.AskOption{
		Key:         key,
		Label:       label,
		Desc:        desc,
		Recommended: recommended,
	}
}

type pushManifest struct {
	Kind         core.ItemKind     `json:"kind,omitempty"`
	Title        string            `json:"title,omitempty"`
	Summary      string            `json:"summary,omitempty"`
	Project      string            `json:"project,omitempty"`
	Source       string            `json:"source,omitempty"`
	Priority     core.ItemPriority `json:"priority,omitempty"`
	RequireHuman bool              `json:"require_human,omitempty"`
	Candidates   []core.Candidate  `json:"candidates,omitempty"`
}

func runPush(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("push", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag     string
		tokenFlag      string
		configFlag     string
		titleFlag      string
		summaryFlag    string
		kindFlag       string
		projectFlag    string
		sourceFlag     string
		priorityFlag   string
		beforeFlag     string
		afterFlag      string
		manifestFlag   string
		markdownFlag   string
		urlsFlag       stringSliceFlag
		filesFlag      stringSliceFlag
		entryFlag      string
		bundleSingle   bool
		requireHuman   bool
		waitFlag       bool
		timeoutFlag    string
		localRefFlag   bool
		serveAssets    bool
		serveHostFlag  string
		forceUpload    bool
		hostFlag       string
		batchFlag      string
		sessionKeyFlag string
		attachSession  bool
		sessionFlag    string
		agentFlag      string
		sessionTurns   int
		openFlag       bool
		noOpenFlag     bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&titleFlag, "title", "", "条目标题")
	fs.StringVar(&summaryFlag, "summary", "", "背景说明（支持 Markdown）")
	fs.StringVar(&kindFlag, "kind", "", "条目类型（visual|prototype|markdown，默认自动推断）")
	fs.StringVar(&projectFlag, "project", "", "所属项目名")
	fs.StringVar(&hostFlag, "host", "", "覆盖来源机器名（默认自动读取当前主机名）")
	fs.StringVar(&sourceFlag, "source", "cli", "来源标识")
	fs.StringVar(&batchFlag, "batch", "", "可选批次标签（便于 askify wait/collect --batch 批量回收）")
	fs.StringVar(&sessionKeyFlag, "session-key", "", "覆盖自动推导的会话绑定键")
	fs.StringVar(&priorityFlag, "priority", "", "队列优先级（urgent|high|normal|low）")
	fs.StringVar(&beforeFlag, "before", "", "改前截图路径或 URL")
	fs.StringVar(&afterFlag, "after", "", "改后截图路径或 URL")
	fs.StringVar(&manifestFlag, "manifest", "", "多方案 JSON 清单路径")
	fs.StringVar(&markdownFlag, "markdown", "", "Markdown 文件路径或内联文本")
	fs.Var(&urlsFlag, "url", "待展示/对比的 http(s) URL（可重复传入）")
	fs.Var(&filesFlag, "file", "待展示/对比的本地文件路径或静态 HTML 目录（可重复传入）")
	fs.StringVar(&entryFlag, "entry", "", "目录归档的非根入口页相对路径（如 lessons/0001-raft.html）")
	fs.BoolVar(&bundleSingle, "bundle-single", false, "将 HTML 引用的本地相对 CSS/JS/图片轻量内联为便携单文件后上传")
	fs.BoolVar(&requireHuman, "require-human", false, "强制真人确认")
	fs.BoolVar(&waitFlag, "wait", false, "阻塞等待反馈回执")
	fs.StringVar(&timeoutFlag, "timeout", "0", "等待超时（如 10m、30s，0 表示无限等待）")
	fs.BoolVar(&localRefFlag, "local-ref", false, "仅记录本地路径引用而不上传（仅限 CLI 与服务端同机且超大文件场景）")
	fs.BoolVar(&serveAssets, "serve-assets", false, "在 CLI 进程内临时起 HTTP Range 文件服务托管大文件（自动开启 --wait，审完即退）")
	fs.StringVar(&serveHostFlag, "serve-host", "", "覆盖 --serve-assets 对外宣告的 IP/域名（默认自动识别 Tailscale/局域网 IP）")
	fs.BoolVar(&forceUpload, "force-upload", false, "跳过默认单文件/目录体积阈值保护强制上传")
	fs.BoolVar(&attachSession, "attach-session", false, "附带当前 Agent 最近会话上下文")
	fs.StringVar(&sessionFlag, "session", "", "显式指定会话文件或会话 ID（自动开启附带）")
	fs.StringVar(&agentFlag, "agent", "", "提示来源 Agent（claude|codex|omp|pi|dsh|zcode）")
	fs.IntVar(&sessionTurns, "session-turns", 6, "摘取最近多少轮会话上下文")
	fs.BoolVar(&openFlag, "open", false, "创建后显式尝试用本机浏览器打开审阅链接（覆盖默认 never 策略）")
	fs.BoolVar(&noOpenFlag, "no-open", false, "禁止自动打开浏览器（覆盖配置与环境变量）")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "title": true, "summary": true,
		"kind": true, "project": true, "host": true, "source": true, "batch": true,
		"session-key": true, "priority": true, "before": true, "after": true,
		"manifest": true, "markdown": true, "url": true, "file": true, "entry": true, "timeout": true,
		"serve-host": true, "session": true, "agent": true, "session-turns": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if openFlag && noOpenFlag {
		return errors.New("--open 与 --no-open 不能同时指定")
	}

	req := core.CreateItemRequest{
		Source: sourceFlag,
	}

	if manifestFlag != "" {
		raw, err := os.ReadFile(manifestFlag)
		if err != nil {
			return fmt.Errorf("read manifest %s: %w", manifestFlag, err)
		}
		var m pushManifest
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("parse manifest %s: %w", manifestFlag, err)
		}
		manifestDir := filepath.Dir(manifestFlag)
		for i := range m.Candidates {
			c := &m.Candidates[i]
			if c.RefType == "" {
				c.RefType = core.InferRefType(c.Ref)
			}
			if c.RefType == core.RefPath && !filepath.IsAbs(c.Ref) {
				if abs, absErr := filepath.Abs(filepath.Join(manifestDir, c.Ref)); absErr == nil {
					c.Ref = abs
				}
			}
		}
		req.Kind = m.Kind
		req.Title = m.Title
		req.Summary = m.Summary
		req.Project = m.Project
		if m.Source != "" {
			req.Source = m.Source
		}
		req.Priority = m.Priority
		req.RequireHuman = m.RequireHuman
		req.Candidates = append(req.Candidates, m.Candidates...)
	}

	if titleFlag != "" {
		req.Title = titleFlag
	}
	if summaryFlag != "" {
		req.Summary = summaryFlag
	}
	if projectFlag != "" {
		req.Project = projectFlag
	}
	if priorityFlag != "" {
		req.Priority = core.ItemPriority(priorityFlag)
	}
	if requireHuman {
		req.RequireHuman = true
	}

	if beforeFlag != "" {
		req.Candidates = append(req.Candidates, makeCandidate("before", "改前", beforeFlag))
	}
	if afterFlag != "" {
		req.Candidates = append(req.Candidates, makeCandidate("after", "改后", afterFlag))
	}
	for _, u := range urlsFlag {
		req.Candidates = append(req.Candidates, core.Candidate{
			ID:      fmt.Sprintf("opt-%d", len(req.Candidates)+1),
			Label:   labelFromRef(u, len(req.Candidates)+1),
			RefType: core.RefURL,
			Ref:     strings.TrimSpace(u),
		})
	}
	for _, f := range filesFlag {
		req.Candidates = append(req.Candidates, makeCandidate(
			fmt.Sprintf("opt-%d", len(req.Candidates)+1),
			labelFromRef(f, len(req.Candidates)+1),
			f,
		))
	}
	if markdownFlag != "" {
		if info, statErr := os.Stat(markdownFlag); statErr == nil && !info.IsDir() {
			abs, _ := filepath.Abs(markdownFlag)
			req.Candidates = append(req.Candidates, core.Candidate{
				ID:      fmt.Sprintf("md-%d", len(req.Candidates)+1),
				Label:   filepath.Base(abs),
				RefType: core.RefPath,
				Ref:     abs,
			})
		} else {
			req.Candidates = append(req.Candidates, core.Candidate{
				ID:      fmt.Sprintf("md-%d", len(req.Candidates)+1),
				Label:   "Markdown 文档",
				RefType: core.RefInline,
				Ref:     markdownFlag,
			})
		}
		if req.Kind == "" {
			req.Kind = core.KindMarkdown
		}
	}

	if kindFlag != "" {
		req.Kind = core.ItemKind(kindFlag)
	}
	if req.Kind == "" {
		req.Kind = inferPushKind(req.Candidates)
	}
	if req.Title == "" {
		return errors.New("push requires --title (or title inside --manifest)")
	}

	timeout, err := parseOptionalDuration(timeoutFlag)
	if err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	req.Host = strings.TrimSpace(hostFlag)
	if req.Host == "" {
		req.Host = currentHostname()
	}
	req.Batch = strings.TrimSpace(batchFlag)
	req.SessionKey = strings.TrimSpace(sessionKeyFlag)
	if req.SessionKey == "" {
		req.SessionKey = session.ResolveKey(session.Options{
			Explicit:  sessionFlag,
			AgentHint: agentFlag,
		})
	}

	// 资产提供策略（三选一，清晰分层）：
	// 1. --serve-assets：超大素材（3D/录屏/目录）在 CLI 进程内临时起 HTTP Range 服务，审完自动退出，0 常驻进程；
	// 2. --local-ref：同机只记受控本地路径引用；
	// 3. 默认上传模式：上传到中心服务端或预签名直传 RustFS/OSS，离机永久可回看。
	if serveAssets {
		var localIndices []int
		var localPaths []string
		for i, c := range req.Candidates {
			if c.RefType == core.RefPath {
				localIndices = append(localIndices, i)
				localPaths = append(localPaths, c.Ref)
			}
		}
		if len(localPaths) > 0 {
			advHost := detectAdvertiseHost(serveHostFlag, client.baseURL)
			assetSrv, urls, srvErr := startEphemeralAssetServer(advHost, localPaths)
			if srvErr != nil {
				return fmt.Errorf("start ephemeral asset server: %w", srvErr)
			}
			defer assetSrv.Close()
			for idx, candIdx := range localIndices {
				c := &req.Candidates[candIdx]
				if c.Note == "" {
					c.Note = filepath.Base(c.Ref)
				}
				c.RefType = core.RefURL
				c.Ref = urls[idx]
				c.AssetID = ""
			}
			waitFlag = true
			fmt.Fprintf(ioSet.err, "serving %d ephemeral asset(s) at %s (auto-stops after review)\n", len(localPaths), assetSrv.baseURL)
		}
	} else if !localRefFlag {
		for i := range req.Candidates {
			c := &req.Candidates[i]
			if c.RefType != core.RefPath {
				continue
			}
			ref, meta, upErr := client.uploadLocalPathWithOptions(ctx, c.Ref, entryFlag, bundleSingle, forceUpload)
			if upErr != nil {
				return fmt.Errorf("upload candidate %q (%s): %w", c.Label, c.Ref, upErr)
			}
			if c.Note == "" {
				c.Note = filepath.Base(c.Ref)
			}
			c.RefType = core.RefBlob
			c.Ref = ref
			c.AssetID = ref
			if meta != nil && meta.Kind == blob.KindArchive && req.Kind == "" {
				req.Kind = core.KindPrototype
			}
		}
	}

	if attachSession || strings.TrimSpace(sessionFlag) != "" {
		if sc := session.Resolve(ctx, session.Options{
			Explicit:  sessionFlag,
			AgentHint: agentFlag,
			MaxTurns:  sessionTurns,
		}); sc != nil {
			req.Session = sc
			if req.Source == "cli" && sc.Agent != "" {
				req.Source = sc.Agent
			}
		}
	}
	item, activeClients, err := client.createItemWithMeta(ctx, req)
	if err != nil {
		return err
	}
	syncNearestWorkspaceBestEffort(client)

	reviewURL := item.ReviewURL
	if strings.TrimSpace(reviewURL) == "" {
		reviewURL = client.itemPreviewURL(item.ID)
		item.ReviewURL = reviewURL
	}
	if !item.Status.IsTerminal() {
		openRes := maybeOpenBrowser(reviewURL, browserOpenOptions{
			policy:         client.browserOpen,
			explicitOpen:   openFlag,
			explicitNoOpen: noOpenFlag,
			activeClients:  activeClients,
		})
		emitBrowserOpenOutcome(ioSet.err, reviewURL, openRes, openFlag)
	}

	if !waitFlag || item.Status.IsTerminal() {
		fmt.Fprintf(ioSet.err, "pushed %s -> %s\n", item.ID, formatTerminalLink(ioSet.err, reviewURL, reviewURL))
		return writePrettyJSON(ioSet.out, item)
	}

	fmt.Fprintf(ioSet.err, "waiting for review on %s (%s)\n", item.ID, formatTerminalLink(ioSet.err, reviewURL, reviewURL))
	done, err := client.waitItem(ctx, item.ID, timeout)
	if err != nil {
		return err
	}
	if strings.TrimSpace(done.ReviewURL) == "" {
		done.ReviewURL = reviewURL
	}
	return writePrettyJSON(ioSet.out, done)
}

func runNotify(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("notify", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag    string
		tokenFlag     string
		configFlag    string
		titleFlag     string
		bodyFlag      string
		levelFlag     string
		projectFlag   string
		hostFlag      string
		sourceFlag    string
		urlFlag       string
		dedupeKeyFlag string
		jsonFlag      bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&titleFlag, "title", "", "通知标题（也可直接作为位置参数）")
	fs.StringVar(&bodyFlag, "m", "", "通知正文说明")
	fs.StringVar(&bodyFlag, "body", "", "同 -m")
	fs.StringVar(&levelFlag, "level", "info", "通知级别（info|success|warn|error）")
	fs.StringVar(&projectFlag, "project", "", "所属项目名")
	fs.StringVar(&hostFlag, "host", "", "覆盖来源机器名（默认读取当前主机名）")
	fs.StringVar(&sourceFlag, "source", "cli", "来源标识")
	fs.StringVar(&urlFlag, "url", "", "可选外部跳转链接（仅允许 http/https）")
	fs.StringVar(&dedupeKeyFlag, "dedupe-key", "", "可选折叠去重键（同 key 多次推送自动合并计数并防刷屏）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 格式输出通知回执")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "title": true,
		"m": true, "body": true, "level": true, "project": true,
		"host": true, "source": true, "url": true, "dedupe-key": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	title := strings.TrimSpace(titleFlag)
	if title == "" && fs.NArg() > 0 {
		title = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if title == "" {
		return errors.New("notify requires a title (hint: askify notify \"构建完成\" -m \"说明\" --level success)")
	}

	host := strings.TrimSpace(hostFlag)
	if host == "" {
		host = currentHostname()
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	notice, err := client.createNotice(ctx, core.CreateNoticeRequest{
		Title:     title,
		Body:      strings.TrimSpace(bodyFlag),
		Level:     core.NoticeLevel(strings.ToLower(strings.TrimSpace(levelFlag))),
		Project:   strings.TrimSpace(projectFlag),
		Host:      host,
		Source:    strings.TrimSpace(sourceFlag),
		URL:       strings.TrimSpace(urlFlag),
		DedupeKey: strings.TrimSpace(dedupeKeyFlag),
	})
	if err != nil {
		return err
	}
	if jsonFlag {
		return writePrettyJSON(ioSet.out, notice)
	}
	fmt.Fprintf(ioSet.out, "notified %s [%s] %s\n", notice.ID, notice.Level, notice.Title)
	return nil
}

func makeCandidate(id, label, ref string) core.Candidate {
	refType := core.InferRefType(ref)
	cleanRef := strings.TrimSpace(ref)
	if refType == core.RefPath {
		if abs, err := filepath.Abs(cleanRef); err == nil {
			cleanRef = abs
		}
	}
	return core.Candidate{
		ID:      id,
		Label:   label,
		RefType: refType,
		Ref:     cleanRef,
	}
}

func labelFromRef(ref string, index int) string {
	trimmed := strings.TrimSpace(ref)
	if core.InferRefType(trimmed) == core.RefURL {
		return fmt.Sprintf("预览 %d", index)
	}
	base := filepath.Base(trimmed)
	if base == "." || base == "/" || base == "" {
		return fmt.Sprintf("方案 %d", index)
	}
	return base
}

func inferPushKind(cands []core.Candidate) core.ItemKind {
	if len(cands) == 0 {
		return core.KindMarkdown
	}
	for _, c := range cands {
		lower := strings.ToLower(strings.TrimSpace(c.Ref))
		if c.RefType == core.RefInline || strings.HasSuffix(lower, ".md") {
			return core.KindMarkdown
		}
		if c.RefType == core.RefURL || strings.HasSuffix(lower, ".html") || strings.HasSuffix(lower, ".htm") {
			return core.KindPrototype
		}
		if c.RefType == core.RefPath {
			if info, err := os.Stat(c.Ref); err == nil && info.IsDir() {
				return core.KindPrototype
			}
		}
	}
	return core.KindVisual
}

func runList(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag      string
		tokenFlag       string
		configFlag      string
		statusFlag      string
		projectFlag     string
		hostFlag        string
		kindFlag        string
		batchFlag       string
		sessionKeyFlag  string
		mineFlag        bool
		uncollectedFlag bool
		queryFlag       string
		jsonFlag        bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&statusFlag, "status", "pending", "状态筛选（pending|done|all|approved|changes_requested|answered|dismissed）")
	fs.StringVar(&projectFlag, "project", "", "按项目筛选")
	fs.StringVar(&hostFlag, "host", "", "按来源机器名筛选")
	fs.StringVar(&kindFlag, "kind", "", "按类型筛选")
	fs.StringVar(&batchFlag, "batch", "", "按批次标签筛选")
	fs.StringVar(&sessionKeyFlag, "session-key", "", "按会话绑定键筛选")
	fs.BoolVar(&mineFlag, "mine", false, "仅显示当前 Agent 会话推送的条目")
	fs.BoolVar(&uncollectedFlag, "uncollected", false, "仅显示尚未被 collect 消费的条目")
	fs.StringVar(&queryFlag, "q", "", "全文检索关键词（匹配标题、批注、项目、主机与会话上下文）")
	fs.BoolVar(&jsonFlag, "json", false, "以 JSON 输出")

	if err := fs.Parse(args); err != nil {
		return err
	}

	sKey := strings.TrimSpace(sessionKeyFlag)
	if sKey == "" && mineFlag {
		sKey = session.ResolveKey(session.Options{})
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	items, err := client.listItems(context.Background(), core.ListFilter{
		Status:          statusFlag,
		Project:         projectFlag,
		Host:            hostFlag,
		Kind:            kindFlag,
		SessionKey:      sKey,
		Batch:           batchFlag,
		UncollectedOnly: uncollectedFlag,
		Query:           queryFlag,
	})
	if err != nil {
		return err
	}

	if jsonFlag {
		return writePrettyJSON(ioSet.out, map[string]any{"items": items, "count": len(items)})
	}

	if len(items) == 0 {
		fmt.Fprintln(ioSet.out, "(empty)")
		return nil
	}
	for _, it := range items {
		prio := string(it.Priority)
		if prio == "" {
			prio = "normal"
		}
		esc := ""
		if it.Escalated {
			esc = " [ESCALATED]"
		}
		proj := it.Project
		if proj == "" {
			proj = "-"
		}
		fmt.Fprintf(ioSet.out, "%s\t%-9s\t%-6s\t%-10s\t%-12s\t%s%s\n",
			it.ID, it.Status, prio, it.Kind, proj, it.Title, esc)
	}
	return nil
}

func runWait(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag     string
		tokenFlag      string
		configFlag     string
		timeoutFlag    string
		batchFlag      string
		sessionKeyFlag string
		allPendingFlag bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&timeoutFlag, "timeout", "0", "等待超时（如 10m、30s，0 表示无限等待）")
	fs.StringVar(&batchFlag, "batch", "", "按批次标签免 ID 批量等待")
	fs.StringVar(&sessionKeyFlag, "session-key", "", "覆盖自动推导的会话绑定键")
	fs.BoolVar(&allPendingFlag, "all", false, "等待队列中全部 pending 条目（不限定当前会话）")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "timeout": true,
		"batch": true, "session-key": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	timeout, err := parseOptionalDuration(timeoutFlag)
	if err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx := context.Background()
	ids := fs.Args()

	// 零参数免输 ID 模式：按 --batch 或当前会话 session_key 自动定位全部待审项并发等待。
	autoMode := len(ids) == 0
	var filterSessionKey string
	if autoMode {
		if !allPendingFlag && strings.TrimSpace(batchFlag) == "" {
			filterSessionKey = strings.TrimSpace(sessionKeyFlag)
			if filterSessionKey == "" {
				filterSessionKey = session.ResolveKey(session.Options{})
			}
		}
		pending, listErr := client.listItems(ctx, core.ListFilter{
			Status:     string(core.StatusPending),
			SessionKey: filterSessionKey,
			Batch:      batchFlag,
		})
		if listErr != nil {
			return listErr
		}
		if len(pending) == 0 {
			// 若用户在 Agent 调用 wait 前已经全部答完，直接通过 collect 顺手返回未消费回执，避免空等或扑空。
			collected, colErr := client.collectItems(ctx, filterSessionKey, batchFlag, "", "", false)
			if colErr != nil {
				return colErr
			}
			return writePrettyJSON(ioSet.out, collected)
		}
		for _, it := range pending {
			ids = append(ids, it.ID)
		}
		fmt.Fprintf(ioSet.err, "waiting for %d item(s): %s\n", len(ids), strings.Join(ids, ", "))
	}

	if !autoMode && len(ids) == 1 {
		done, err := client.waitItem(ctx, ids[0], timeout)
		if err != nil {
			return err
		}
		return writePrettyJSON(ioSet.out, done)
	}

	// 多 ID 或零参数自动批量模式：并发等待全部离开 pending 后按顺序输出 JSON 数组。
	type waitResult struct {
		idx  int
		item *core.Item
		err  error
	}
	ch := make(chan waitResult, len(ids))
	for i, id := range ids {
		go func(index int, itemID string) {
			it, wErr := client.waitItem(ctx, itemID, timeout)
			ch <- waitResult{idx: index, item: it, err: wErr}
		}(i, id)
	}
	results := make([]*core.Item, len(ids))
	for range ids {
		res := <-ch
		if res.err != nil {
			return fmt.Errorf("wait %s: %w", ids[res.idx], res.err)
		}
		results[res.idx] = res.item
	}
	if autoMode {
		// 顺手消费已读游标，防止后续 askify collect 重复返回同一批结果。
		_, _ = client.collectItems(ctx, filterSessionKey, batchFlag, "", "", false)
	}
	return writePrettyJSON(ioSet.out, results)
}

func runCollect(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("collect", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag     string
		tokenFlag      string
		configFlag     string
		batchFlag      string
		projectFlag    string
		hostFlag       string
		sessionKeyFlag string
		allFlag        bool
		peekFlag       bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&batchFlag, "batch", "", "按批次标签拉取未消费回执")
	fs.StringVar(&projectFlag, "project", "", "按项目筛选")
	fs.StringVar(&hostFlag, "host", "", "按来源机器名筛选")
	fs.StringVar(&sessionKeyFlag, "session-key", "", "覆盖自动推导的会话绑定键")
	fs.BoolVar(&allFlag, "all", false, "拉取所有会话的未消费回执（不限定当前会话）")
	fs.BoolVar(&peekFlag, "peek", false, "仅查看不标记已读游标")

	if err := fs.Parse(args); err != nil {
		return err
	}

	sKey := strings.TrimSpace(sessionKeyFlag)
	if !allFlag && strings.TrimSpace(batchFlag) == "" && sKey == "" {
		sKey = session.ResolveKey(session.Options{})
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	items, err := client.collectItems(context.Background(), sKey, batchFlag, projectFlag, hostFlag, peekFlag)
	if err != nil {
		return err
	}
	return writePrettyJSON(ioSet.out, map[string]any{
		"items": items,
		"count": len(items),
	})
}

func runFeedback(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("feedback", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag string
		tokenFlag  string
		configFlag string
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("feedback requires <item-id>")
	}
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	item, err := client.getItem(context.Background(), fs.Arg(0))
	if err != nil {
		return err
	}
	return writePrettyJSON(ioSet.out, item)
}

func runReply(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("reply", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag   string
		tokenFlag    string
		configFlag   string
		decisionFlag string
		winnerFlag   string
		commentFlag  string
		byFlag       string
		optionsFlag  stringSliceFlag
		escalateFlag bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&decisionFlag, "decision", "", "决策结论（approved|changes_requested|answered|dismissed）")
	fs.StringVar(&winnerFlag, "winner", "", "胜出方案 ID")
	fs.StringVar(&commentFlag, "m", "", "文字批注或回答内容")
	fs.StringVar(&commentFlag, "comment", "", "同 -m")
	fs.StringVar(&byFlag, "by", "human", "回复者标识（如 human / agent:supervisor）")
	fs.Var(&optionsFlag, "option", "选中的 Ask 选项 key（可重复传入）")
	fs.BoolVar(&escalateFlag, "escalate", false, "将条目升级转人工处理（供主 Agent 托管模式使用）")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "decision": true,
		"winner": true, "m": true, "comment": true, "by": true, "option": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return errors.New("reply requires <item-id>")
	}

	id := fs.Arg(0)
	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx := context.Background()

	if escalateFlag {
		updated, err := client.escalateItem(ctx, id, byFlag, commentFlag)
		if err != nil {
			return err
		}
		return writePrettyJSON(ioSet.out, updated)
	}

	decision := core.ItemStatus(strings.TrimSpace(decisionFlag))
	if decision == "" {
		if len(optionsFlag) > 0 {
			decision = core.StatusAnswered
		} else {
			decision = core.StatusApproved
		}
	}

	var answers map[string]core.QuestionAnswer
	if len(optionsFlag) > 0 {
		answers = map[string]core.QuestionAnswer{
			"q1": {Selected: optionsFlag},
		}
	}

	updated, err := client.submitFeedback(ctx, id, core.Feedback{
		Decision:   decision,
		AnsweredBy: byFlag,
		Winner:     winnerFlag,
		Answers:    answers,
		Comment:    commentFlag,
	})
	if err != nil {
		return err
	}
	return writePrettyJSON(ioSet.out, updated)
}

func runMode(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("mode", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag      string
		tokenFlag       string
		configFlag      string
		projectFlag     string
		autoReplyFlag   string
		autoPickFlag    string
		queueOrderFlag  string
		autoAdvanceFlag string
		boostAskFlag    string
		boostEscFlag    string
		projPrioFlags   stringSliceFlag
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.StringVar(&projectFlag, "project", "", "仅覆盖指定项目的路由模式")
	fs.StringVar(&autoReplyFlag, "auto-reply", "", "全自动模式下的默认答复文本")
	fs.StringVar(&autoPickFlag, "auto-pick-recommended", "", "全自动模式下是否自动勾选推荐项（true|false）")
	fs.StringVar(&queueOrderFlag, "queue-order", "", "队列排序策略（priority_fifo|priority_lifo|fifo|lifo）")
	fs.StringVar(&autoAdvanceFlag, "auto-advance", "", "处理完当前条目后是否自动切入下一条（true|false）")
	fs.StringVar(&boostAskFlag, "boost-ask", "", "阻塞 ask 提问是否自动给 high 优先级（true|false）")
	fs.StringVar(&boostEscFlag, "boost-escalated", "", "升级转人工条目是否自动置顶（true|false）")
	fs.Var(&projPrioFlags, "project-priority", "设置项目默认优先级，格式 project=urgent|high|normal|low（可重复传入）")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "project": true,
		"auto-reply": true, "auto-pick-recommended": true, "queue-order": true,
		"auto-advance": true, "boost-ask": true, "boost-escalated": true, "project-priority": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	ctx := context.Background()
	current, err := client.getMode(ctx)
	if err != nil {
		return err
	}

	changed := false
	if fs.NArg() > 0 {
		nextMode := core.RoutingMode(strings.TrimSpace(fs.Arg(0)))
		if !nextMode.IsValid() {
			return fmt.Errorf("invalid routing mode %q (want manual|auto|supervisor)", nextMode)
		}
		if projectFlag != "" {
			if current.ProjectModes == nil {
				current.ProjectModes = map[string]core.RoutingMode{}
			}
			current.ProjectModes[projectFlag] = nextMode
		} else {
			current.DefaultMode = nextMode
		}
		changed = true
	}
	if autoReplyFlag != "" {
		current.AutoReply = autoReplyFlag
		changed = true
	}
	if autoPickFlag != "" {
		val, err := parseStrictBool(autoPickFlag, "--auto-pick-recommended")
		if err != nil {
			return err
		}
		current.AutoPickRecommended = val
		changed = true
	}
	if queueOrderFlag != "" {
		current.Queue.Order = core.QueueOrder(strings.TrimSpace(queueOrderFlag))
		changed = true
	}
	if autoAdvanceFlag != "" {
		val, err := parseStrictBool(autoAdvanceFlag, "--auto-advance")
		if err != nil {
			return err
		}
		current.Queue.AutoAdvance = val
		changed = true
	}
	if boostAskFlag != "" {
		val, err := parseStrictBool(boostAskFlag, "--boost-ask")
		if err != nil {
			return err
		}
		current.Queue.BoostAsk = val
		changed = true
	}
	if boostEscFlag != "" {
		val, err := parseStrictBool(boostEscFlag, "--boost-escalated")
		if err != nil {
			return err
		}
		current.Queue.BoostEscalated = val
		changed = true
	}
	for _, spec := range projPrioFlags {
		parts := strings.SplitN(spec, "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" {
			return fmt.Errorf("invalid --project-priority %q (expected project=priority)", spec)
		}
		if current.Queue.ProjectPriorities == nil {
			current.Queue.ProjectPriorities = map[string]core.ItemPriority{}
		}
		current.Queue.ProjectPriorities[strings.TrimSpace(parts[0])] = core.ItemPriority(strings.TrimSpace(parts[1]))
		changed = true
	}

	if !changed {
		return writePrettyJSON(ioSet.out, current)
	}
	updated, err := client.setMode(ctx, current)
	if err != nil {
		return err
	}
	return writePrettyJSON(ioSet.out, updated)
}

func runMCP(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag          string
		tokenFlag           string
		configFlag          string
		uploadLocalPathsFlg bool
	)
	fs.StringVar(&serverFlag, "server", "", "服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "配置文件路径")
	fs.BoolVar(&uploadLocalPathsFlg, "upload-local-paths", false, "即使连接本机回环也自动上传本地文件路径为 Blob（连接远端服务端时默认自动开启）")

	if err := fs.Parse(args); err != nil {
		return err
	}

	client := newAPIClient(serverFlag, tokenFlag, configFlag)
	scanner := bufio.NewScanner(ioSet.in)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	ctx := context.Background()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		payload, rewriteErr := rewriteMCPPayloadForRemote(ctx, client, []byte(line), uploadLocalPathsFlg)
		if rewriteErr != nil {
			fmt.Fprintln(ioSet.out, encodeJSONRPCError(extractJSONRPCID([]byte(line)), -32000, rewriteErr.Error()))
			continue
		}
		body, status, err := client.forwardMCP(ctx, payload)
		if err != nil {
			fmt.Fprintln(ioSet.out, encodeJSONRPCError(extractJSONRPCID([]byte(line)), -32000, err.Error()))
			continue
		}
		if status == http.StatusAccepted || len(bytesTrimSpace(body)) == 0 {
			continue
		}
		fmt.Fprintln(ioSet.out, string(bytesTrimSpace(body)))
	}
	return scanner.Err()
}

func bytesTrimSpace(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func parseOptionalDuration(raw string) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "0" {
		return 0, nil
	}
	dur, err := time.ParseDuration(s)
	if err != nil || dur < 0 {
		return 0, fmt.Errorf("invalid timeout %q (examples: 30s, 5m, 0)", raw)
	}
	return dur, nil
}

func parseStrictBool(raw, flagName string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q for %s (use true or false)", raw, flagName)
	}
}

func writePrettyJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// reorderFlagArgs 将混排在位置参数后的 flag 移到前面，使 `askify ask "问题" -o a:A` 这类自然语法被 Go flag 包正确解析。
func reorderFlagArgs(args []string, valueFlags map[string]bool) []string {
	var flagsPart []string
	var posPart []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			posPart = append(posPart, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			flagsPart = append(flagsPart, arg)
			if !strings.Contains(arg, "=") {
				name := strings.TrimLeft(arg, "-")
				if valueFlags[name] && i+1 < len(args) {
					i++
					flagsPart = append(flagsPart, args[i])
				}
			}
		} else {
			posPart = append(posPart, arg)
		}
	}
	return append(flagsPart, posPart...)
}

func initBlobStore(dataDir string, cfg core.StorageConfig) (blob.Store, error) {
	return blob.NewFromConfig(dataDir, cfg)
}

func currentHostname() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(h)
}

func runHealthcheck(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		urlFlag     string
		serverFlag  string
		tokenFlag   string
		configFlag  string
		timeoutFlag string
		asJSON      bool
	)
	fs.StringVar(&urlFlag, "url", "", "完整健康检查端点 URL（最高优先级，如 http://127.0.0.1:4173/api/health）")
	fs.StringVar(&serverFlag, shareFlagSrv, "", "服务端基址（自动拼接 /api/health，优先级低于 --url，高于环境变量与配置文件）")
	fs.StringVar(&tokenFlag, shareFlagTok, "", "可选鉴权 Token（用于兼容全局/档案标志透传）")
	fs.StringVar(&configFlag, shareFlagCfg, "", "配置文件路径（默认 ~/.config/askify/config.json）")
	fs.StringVar(&timeoutFlag, "timeout", "3s", "探测超时时间")
	fs.BoolVar(&asJSON, "json", false, "以 JSON 格式输出探测目标与健康检查响应")
	if err := fs.Parse(reorderFlagArgs(args, map[string]bool{
		"url":        true,
		shareFlagSrv: true,
		shareFlagTok: true,
		shareFlagCfg: true,
		"timeout":    true,
	})); err != nil {
		return err
	}

	timeout, err := time.ParseDuration(strings.TrimSpace(timeoutFlag))
	if err != nil || timeout <= 0 {
		return fmt.Errorf("invalid timeout %q", timeoutFlag)
	}

	targetURL, err := resolveHealthcheckTargetURL(urlFlag, serverFlag, configFlag)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return fmt.Errorf("healthcheck %s: %w", targetURL, err)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return fmt.Errorf("healthcheck %s failed: %w", targetURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck %s returned HTTP %d", targetURL, resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return fmt.Errorf("read healthcheck %s response: %w", targetURL, err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("decode healthcheck %s response: %w", targetURL, err)
	}
	okVal, _ := payload["ok"].(bool)
	if !okVal {
		return fmt.Errorf("healthcheck %s reported ok=false", targetURL)
	}
	if asJSON {
		payload["url"] = targetURL
		return writePrettyJSON(ioSet.out, payload)
	}
	fmt.Fprintln(ioSet.out, "ok")
	return nil
}

// resolveHealthcheckTargetURL 统一按 `--url > --server / --profile > ASKIFY_SERVER / ASKIFY_PROFILE > 配置 server > ASKIFY_LISTEN 本机回环`
// 推导健康检查端点，同时保障容器内无客户端 server 配置时继续探测本机监听端口。
func resolveHealthcheckTargetURL(urlFlag, serverFlag, configFlag string) (string, error) {
	if explicitURL := strings.TrimSpace(urlFlag); explicitURL != "" {
		return explicitURL, nil
	}
	if explicitServer := strings.TrimSpace(serverFlag); explicitServer != "" {
		base, err := core.NormalizeProfileServer(explicitServer)
		if err != nil {
			return "", err
		}
		return base + "/api/health", nil
	}
	wd, _ := os.Getwd()
	projCfg := ""
	if wd != "" {
		projCfg = core.FindProjectConfigPath(wd)
	}
	cfg, err := core.LoadLayeredConfig(resolveConfigPath(configFlag), projCfg, os.Getenv)
	if err != nil {
		if errors.Is(err, core.ErrProfileNotFound) {
			return "", err
		}
		cfg = core.DefaultConfig()
	}
	if strings.TrimSpace(cfg.Server) != "" {
		base, normErr := core.NormalizeProfileServer(cfg.Server)
		if normErr == nil {
			return base + "/api/health", nil
		}
	}
	return defaultHealthcheckURL(os.Getenv("ASKIFY_LISTEN")), nil
}

func defaultHealthcheckURL(listenAddr string) string {
	addr := strings.TrimSpace(listenAddr)
	if addr == "" {
		addr = core.DefaultListenAddr
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || strings.TrimSpace(port) == "" {
		port = "4173"
	}
	return fmt.Sprintf("http://127.0.0.1:%s/api/health", port)
}
