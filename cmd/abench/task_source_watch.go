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
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/mudssky/agent-bench/internal/adapters/tasksource"
	"github.com/mudssky/agent-bench/internal/core"
)

type dailySlot struct {
	hour   int
	minute int
}

type edgeSyncTrigger struct {
	sourceID   string
	externalID string
	relDir     string
	full       bool
	since      time.Time
	reason     string
}

type edgeWatchOptions struct {
	serverFlag   string
	tokenFlag    string
	configFlag   string
	dataDir      string
	idFilter     string
	schedule     []dailySlot
	loc          *time.Location
	syncOnStart  bool
	quiet        bool
	providers    map[core.TaskSourceKind]tasksource.Provider
	onRoundDone  func(reason string, summary edgeTaskSourceSyncSummary, err error)
	out          io.Writer
	errOut       io.Writer
}

func runTaskSourceWatch(args []string, ioSet cliIO) error {
	fs := flag.NewFlagSet("task-source watch", flag.ContinueOnError)
	fs.SetOutput(ioSet.err)

	var (
		serverFlag   string
		tokenFlag    string
		configFlag   string
		dataDirFlag  string
		idFlag       string
		scheduleFlag string
		tzFlag       string
		syncOnStart  bool
		quietFlag    bool
	)
	fs.StringVar(&serverFlag, "server", "", "中心服务端地址")
	fs.StringVar(&tokenFlag, "token", "", "中心服务端鉴权 Token")
	fs.StringVar(&configFlag, "config", "", "本机配置文件路径")
	fs.StringVar(&dataDirFlag, "data-dir", "", "本地游标存储目录（默认 ~/.local/share/agent-bench）")
	fs.StringVar(&idFlag, "id", "", "仅采集指定 ID 的任务源")
	fs.StringVar(&scheduleFlag, "schedule", "", "每日定时同步时间点列表（HH:MM 逗号分隔，如 09:00,11:00,13:30,15:30,17:30,20:00）；留空仅监听手动 SSE 唤醒")
	fs.StringVar(&tzFlag, "tz", "Local", "定时日程使用的 IANA 时区（如 Asia/Shanghai，默认系统本地时区）")
	fs.BoolVar(&syncOnStart, "sync-on-start", false, "启动后立即执行一次增量同步（默认仅按 SSE 唤醒与日程触发）")
	fs.BoolVar(&quietFlag, "quiet", false, "静默模式：仅输出错误")

	normalized := reorderFlagArgs(args, map[string]bool{
		"server": true, "token": true, "config": true, "data-dir": true,
		"id": true, "schedule": true, "tz": true,
	})
	if err := fs.Parse(normalized); err != nil {
		return err
	}

	slots, err := parseDailySchedule(scheduleFlag)
	if err != nil {
		return err
	}
	loc, err := loadScheduleLocation(tzFlag)
	if err != nil {
		return err
	}

	// 启动前快速校验配置至少存在一个启用源，避免拼错路径静默空转
	cfg, err := loadTaskSourceCLIConfig(configFlag)
	if err != nil {
		return err
	}
	if _, err := selectEdgeTaskSources(cfg.TaskSources, idFlag, false); err != nil {
		return err
	}

	dataDir := strings.TrimSpace(dataDirFlag)
	if dataDir == "" {
		dataDir = core.DefaultDataDir()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return runEdgeTaskSourceWatchLoop(ctx, edgeWatchOptions{
		serverFlag:  serverFlag,
		tokenFlag:   tokenFlag,
		configFlag:  configFlag,
		dataDir:     dataDir,
		idFilter:    strings.TrimSpace(idFlag),
		schedule:    slots,
		loc:         loc,
		syncOnStart: syncOnStart,
		quiet:       quietFlag,
		providers:   defaultEdgeProviders(),
		out:         ioSet.out,
		errOut:      ioSet.err,
	})
}

func runEdgeTaskSourceWatchLoop(ctx context.Context, opts edgeWatchOptions) error {
	client := newAPIClient(opts.serverFlag, opts.tokenFlag, opts.configFlag)
	cursorPath := filepath.Join(opts.dataDir, "task-source-cursors.json")
	providers := opts.providers
	if providers == nil {
		providers = defaultEdgeProviders()
	}
	out := opts.out
	if out == nil {
		out = io.Discard
	}
	errOut := opts.errOut
	if errOut == nil {
		errOut = io.Discard
	}
	loc := opts.loc
	if loc == nil {
		loc = time.Local
	}

	// 单 worker + 合并队列：同一时间绝不并发重入同步，同步期间收到多次点击自动合并为一次补跑。
	var (
		trigMu  sync.Mutex
		pending *edgeSyncTrigger
	)
	wakeCh := make(chan struct{}, 1)

	enqueue := func(t edgeSyncTrigger) {
		trigMu.Lock()
		if pending == nil {
			cp := t
			pending = &cp
		} else {
			if t.full {
				pending.full = true
				pending.since = time.Time{}
				pending.externalID = ""
				pending.relDir = ""
			} else if !pending.full && !t.since.IsZero() {
				if pending.since.IsZero() || t.since.Before(pending.since) {
					pending.since = t.since
				}
			}
			// 若连续触发不同单源，合并为全源同步
			if pending.sourceID != t.sourceID {
				pending.sourceID = ""
				pending.externalID = ""
				pending.relDir = ""
			} else if pending.externalID != t.externalID {
				// 同一源下若混合不同单条或广义同步，回退为该源正常增量同步以免遗漏
				pending.externalID = ""
				pending.relDir = ""
			} else if pending.relDir == "" && t.relDir != "" {
				pending.relDir = t.relDir
			}
			pending.reason = pending.reason + "+" + t.reason
		}
		trigMu.Unlock()
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	}

	takePending := func() (edgeSyncTrigger, bool) {
		trigMu.Lock()
		defer trigMu.Unlock()
		if pending == nil {
			return edgeSyncTrigger{}, false
		}
		t := *pending
		pending = nil
		return t, true
	}

	if !opts.quiet {
		schedText := "manual SSE only"
		if len(opts.schedule) > 0 {
			schedText = fmt.Sprintf("%s (%s)", formatDailySlots(opts.schedule), loc.String())
		}
		fmt.Fprintf(errOut, "agent-bench edge watcher started (server=%s, schedule=%s)\n", client.baseURL, schedText)
	}

	var wg sync.WaitGroup

	// 1. SSE 监听协程：订阅中心服务端 /api/events，接收 task_source.sync_requested 毫秒级唤醒
	wg.Add(1)
	go func() {
		defer wg.Done()
		watchServerSyncEvents(ctx, client, opts.quiet, errOut, func(req core.TaskSourceSyncRequest) {
			if opts.idFilter != "" && req.SourceID != "" && req.SourceID != opts.idFilter {
				return
			}
			var parsedSince time.Time
			if !req.Full && strings.TrimSpace(req.Since) != "" {
				if ts, err := parseEdgeSyncSince(req.Since, 0, time.Now().UTC()); err == nil {
					parsedSince = ts
				}
			}
			enqueue(edgeSyncTrigger{
				sourceID:   req.SourceID,
				externalID: strings.TrimSpace(req.ExternalID),
				relDir:     strings.TrimSpace(req.RelDir),
				full:       req.Full,
				since:      parsedSince,
				reason:     "sse",
			})
		})
	}()

	// 2. 日程定时协程：按指定时区的白天时间点低频触发
	if len(opts.schedule) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				now := time.Now().In(loc)
				nextAt := nextDailySlotTime(now, opts.schedule, loc)
				wait := time.Until(nextAt)
				if wait < time.Second {
					wait = time.Second
				}
				if !opts.quiet {
					fmt.Fprintf(errOut, "next scheduled edge sync at %s\n", nextAt.Format("2006-01-02 15:04:05 MST"))
				}
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
					enqueue(edgeSyncTrigger{reason: "schedule"})
				}
			}
		}()
	}

	if opts.syncOnStart {
		enqueue(edgeSyncTrigger{reason: "startup"})
	}

	// 3. 单执行 worker 循环（每轮自动热重载 config.json，修改映射/项目无需重启进程）
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return nil
		case <-wakeCh:
			for {
				if ctx.Err() != nil {
					wg.Wait()
					return nil
				}
				trig, ok := takePending()
				if !ok {
					break
				}
				cfg, cfgErr := loadTaskSourceCLIConfig(opts.configFlag)
				if cfgErr != nil {
					fmt.Fprintf(errOut, "edge sync (%s) config error: %v\n", trig.reason, cfgErr)
					if opts.onRoundDone != nil {
						opts.onRoundDone(trig.reason, edgeTaskSourceSyncSummary{}, cfgErr)
					}
					continue
				}
				targetID := opts.idFilter
				if targetID == "" {
					targetID = trig.sourceID
				}
				sources, selErr := selectEdgeTaskSources(cfg.TaskSources, targetID, false)
				if selErr != nil {
					if !opts.quiet {
						fmt.Fprintf(errOut, "edge sync (%s) skipped: %v\n", trig.reason, selErr)
					}
					if opts.onRoundDone != nil {
						opts.onRoundDone(trig.reason, edgeTaskSourceSyncSummary{}, selErr)
					}
					continue
				}

				roundCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
				summary, syncErr := syncEdgeTaskSourcesOnce(roundCtx, client, providers, sources, cursorPath, trig.full, trig.since, trig.externalID, trig.relDir)
				cancel()

				if !opts.quiet {
					fmt.Fprintf(out, "[%s] (%s) ", time.Now().In(loc).Format("15:04:05"), trig.reason)
					printEdgeSyncSummary(out, summary)
				}
				if syncErr != nil {
					fmt.Fprintf(errOut, "edge sync (%s) error: %v\n", trig.reason, syncErr)
				}
				if opts.onRoundDone != nil {
					opts.onRoundDone(trig.reason, summary, syncErr)
				}
			}
		}
	}
}

func watchServerSyncEvents(
	ctx context.Context,
	client *apiClient,
	quiet bool,
	errOut io.Writer,
	onTrigger func(core.TaskSourceSyncRequest),
) {
	streamClient := &http.Client{
		Transport: &http.Transport{
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ResponseHeaderTimeout: 10 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		},
		Timeout: 0, // SSE 长连接严禁设置总超时
	}

	backoff := 2 * time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		connected, err := streamSyncEventsOnce(ctx, streamClient, client.baseURL, client.token, onTrigger)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = 2 * time.Second
		} else if err != nil && !quiet {
			fmt.Fprintf(errOut, "edge SSE disconnected (%v), reconnecting in %s\n", err, backoff)
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func streamSyncEventsOnce(
	ctx context.Context,
	httpClient *http.Client,
	baseURL, token string,
	onTrigger func(core.TaskSourceSyncRequest),
) (bool, error) {
	evURL := strings.TrimRight(baseURL, "/") + "/api/events?role=edge&host=" + url.QueryEscape(currentHostname())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, evURL, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("sse HTTP %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var eventName string
	var dataLines []string
	connected := false

	dispatch := func() {
		if eventName == "" && len(dataLines) == 0 {
			return
		}
		evType := eventName
		rawData := strings.Join(dataLines, "\n")
		eventName = ""
		dataLines = nil

		if evType == "hello" {
			connected = true
			return
		}
		if evType != string(core.EventTaskSourceSyncRequested) {
			return
		}
		var ev core.Event
		if json.Unmarshal([]byte(rawData), &ev) != nil {
			return
		}
		var reqPayload core.TaskSourceSyncRequest
		if ev.SyncRequest != nil {
			reqPayload = *ev.SyncRequest
		}
		if onTrigger != nil {
			onTrigger(reqPayload)
		}
	}

	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			dispatch()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	dispatch()
	return connected, scanner.Err()
}

// parseDailySchedule 解析逗号分隔的 HH:MM 每日同步时间点列表并按先后去重排序。
func parseDailySchedule(raw string) ([]dailySlot, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	seen := map[int]bool{}
	var slots []dailySlot
	for _, part := range strings.Split(trimmed, ",") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		pieces := strings.Split(tok, ":")
		if len(pieces) != 2 {
			return nil, fmt.Errorf("invalid --schedule slot %q (want HH:MM, e.g. 09:00,13:30)", tok)
		}
		h, err1 := strconv.Atoi(strings.TrimSpace(pieces[0]))
		m, err2 := strconv.Atoi(strings.TrimSpace(pieces[1]))
		if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
			return nil, fmt.Errorf("invalid --schedule time %q (hour 0-23, minute 0-59)", tok)
		}
		key := h*60 + m
		if seen[key] {
			continue
		}
		seen[key] = true
		slots = append(slots, dailySlot{hour: h, minute: m})
	}
	sort.Slice(slots, func(i, j int) bool {
		if slots[i].hour != slots[j].hour {
			return slots[i].hour < slots[j].hour
		}
		return slots[i].minute < slots[j].minute
	})
	return slots, nil
}

func loadScheduleLocation(tz string) (*time.Location, error) {
	name := strings.TrimSpace(tz)
	if name == "" || strings.EqualFold(name, "local") {
		return time.Local, nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, errors.New("invalid --tz timezone: " + err.Error())
	}
	return loc, nil
}

// nextDailySlotTime 计算给定当前时刻之后的最近一次每日日程触发时刻（支持跨日与指定时区）。
func nextDailySlotTime(now time.Time, slots []dailySlot, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	cur := now.In(loc)
	y, mo, d := cur.Date()
	for _, sl := range slots {
		cand := time.Date(y, mo, d, sl.hour, sl.minute, 0, 0, loc)
		if cand.After(cur) {
			return cand
		}
	}
	// 当日所有时间点均已过，顺延至次日首个时间点
	first := slots[0]
	nextDay := cur.AddDate(0, 0, 1)
	ny, nmo, nd := nextDay.Date()
	return time.Date(ny, nmo, nd, first.hour, first.minute, 0, 0, loc)
}

func formatDailySlots(slots []dailySlot) string {
	parts := make([]string, 0, len(slots))
	for _, s := range slots {
		parts = append(parts, fmt.Sprintf("%02d:%02d", s.hour, s.minute))
	}
	return strings.Join(parts, ",")
}
