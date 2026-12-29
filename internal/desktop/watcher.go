package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

type eventWatcher struct {
	onPendingCount   func(int)
	onItemCreated    func(*core.Item)
	onNotice         func(*core.Notice)
	onDesktopRouting func(*core.DesktopPopupRoutingSnapshot)
	onLocale         func(string)

	mu          sync.Mutex
	gen         uint64
	cancel      context.CancelFunc
	done        chan struct{}
	notifiedIDs map[string]struct{}
}

func newEventWatcher(
	onPendingCount func(int),
	onItemCreated func(*core.Item),
	onNotice func(*core.Notice),
	onDesktopRouting func(*core.DesktopPopupRoutingSnapshot),
	onLocale func(string),
) *eventWatcher {
	return &eventWatcher{
		onPendingCount:   onPendingCount,
		onItemCreated:    onItemCreated,
		onNotice:         onNotice,
		onDesktopRouting: onDesktopRouting,
		onLocale:         onLocale,
		notifiedIDs:      make(map[string]struct{}),
	}
}

// Restart 停止旧的 SSE 监听会话并针对新上游重启后台监听。
func (w *eventWatcher) Restart(targetURL, token string) {
	w.Stop()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	w.mu.Lock()
	// 显式切换上游或账号时，条目 ID 可能重复。网络重连在 runLoop 内，不经过这里。
	clear(w.notifiedIDs)
	w.gen++
	gen := w.gen
	w.cancel = cancel
	w.done = done
	w.mu.Unlock()

	go func() {
		defer close(done)
		w.runLoop(ctx, gen, targetURL, token)
	}()
}

// Stop 取消当前 SSE 监听会话并等待退出。
func (w *eventWatcher) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	done := w.done
	w.cancel = nil
	w.done = nil
	w.gen++
	w.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (w *eventWatcher) isCurrent(gen uint64) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.gen == gen
}

func (w *eventWatcher) markNotified(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.notifiedIDs[id]; exists {
		return false
	}
	// 防止长驻进程无限增长，超出上限后做轻量裁剪。
	if len(w.notifiedIDs) > 4096 {
		w.notifiedIDs = make(map[string]struct{}, 256)
	}
	w.notifiedIDs[id] = struct{}{}
	return true
}

func (w *eventWatcher) runLoop(ctx context.Context, gen uint64, targetURL, token string) {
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
	apiClient := &http.Client{Timeout: 8 * time.Second}

	backoff := time.Second
	const maxBackoff = 15 * time.Second

	for {
		if ctx.Err() != nil || !w.isCurrent(gen) {
			return
		}

		connected, err := w.streamOnce(ctx, gen, streamClient, apiClient, targetURL, token)
		if ctx.Err() != nil || !w.isCurrent(gen) {
			return
		}
		if connected {
			backoff = time.Second
		} else {
			_ = err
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

func (w *eventWatcher) streamOnce(
	ctx context.Context,
	gen uint64,
	streamClient *http.Client,
	apiClient *http.Client,
	targetURL string,
	token string,
) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/events", nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := streamClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("sse status %d", resp.StatusCode)
	}

	pendingIDs := make(map[string]struct{})
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var eventName string
	var dataLines []string
	gotHello := false

	dispatch := func() {
		if eventName == "" && len(dataLines) == 0 {
			return
		}
		evType := eventName
		rawData := strings.Join(dataLines, "\n")
		eventName = ""
		dataLines = nil

		if !w.isCurrent(gen) {
			return
		}

		switch evType {
		case "hello":
			gotHello = true
			if ids, syncErr := fetchPendingIDs(ctx, apiClient, targetURL, token); syncErr == nil {
				pendingIDs = ids
				// 历史存量待办仅更新计数，不补发通知轰炸用户。
				for id := range pendingIDs {
					w.markNotified(id)
				}
				if w.onPendingCount != nil {
					w.onPendingCount(len(pendingIDs))
				}
			}
			if w.onLocale != nil {
				if lang := fetchPreferencesLocale(ctx, apiClient, targetURL, token); lang != "" {
					w.onLocale(NormalizeLocale(lang))
				}
			}
		case string(core.EventItemCreated), string(core.EventItemUpdated):
			var ev core.Event
			if jsonErr := json.Unmarshal([]byte(rawData), &ev); jsonErr != nil || ev.Item == nil {
				return
			}
			it := ev.Item
			prevCount := len(pendingIDs)
			if it.Status == core.StatusPending {
				pendingIDs[it.ID] = struct{}{}
			} else {
				delete(pendingIDs, it.ID)
			}
			if len(pendingIDs) != prevCount && w.onPendingCount != nil {
				w.onPendingCount(len(pendingIDs))
			}
			if evType == string(core.EventItemCreated) && it.Status == core.StatusPending {
				if w.markNotified(it.ID) && !ev.SuppressAlert && w.onItemCreated != nil {
					w.onItemCreated(it)
				}
			}
		case string(core.EventNoticeCreated), string(core.EventNoticeUpdated):
			var ev core.Event
			if jsonErr := json.Unmarshal([]byte(rawData), &ev); jsonErr != nil || ev.Notice == nil {
				return
			}
			n := ev.Notice
			if ev.SuppressAlert {
				return
			}
			key := fmt.Sprintf("notice:%s:%d", n.ID, n.OccurrenceCount)
			if n.ID != "" && w.markNotified(key) && w.onNotice != nil {
				w.onNotice(n)
			}
		case string(core.EventDesktopRoutingChanged):
			var ev core.Event
			if jsonErr := json.Unmarshal([]byte(rawData), &ev); jsonErr != nil || ev.DesktopRouting == nil {
				return
			}
			if w.onDesktopRouting != nil {
				w.onDesktopRouting(ev.DesktopRouting)
			}
		case string(core.EventPreferencesUpdated):
			if w.onLocale == nil {
				return
			}
			var ev core.Event
			if jsonErr := json.Unmarshal([]byte(rawData), &ev); jsonErr != nil || ev.Preferences == nil {
				return
			}
			if lang := extractLanguageFromRawJSON(ev.Preferences.Preferences); lang != "" {
				w.onLocale(NormalizeLocale(lang))
			}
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
	return gotHello, scanner.Err()
}

func fetchPendingIDs(ctx context.Context, client *http.Client, targetURL, token string) (map[string]struct{}, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/items?status=pending", nil)
	if err != nil {
		return nil, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list pending items status %d", resp.StatusCode)
	}
	var payload struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	res := make(map[string]struct{}, len(payload.Items))
	for _, it := range payload.Items {
		if it.ID != "" {
			res[it.ID] = struct{}{}
		}
	}
	return res, nil
}

func fetchPreferencesLocale(ctx context.Context, client *http.Client, targetURL, token string) string {
	//nolint:gosec // G704: targetURL is the desktop client's own configured Askify control plane endpoint
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/preferences", http.NoBody)
	if err != nil {
		return ""
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	//nolint:gosec // G704: targetURL is the desktop client's own configured Askify control plane endpoint
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var payload struct {
		Exists      bool            `json:"exists"`
		Preferences json.RawMessage `json:"preferences"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil || !payload.Exists {
		return ""
	}
	return extractLanguageFromRawJSON(payload.Preferences)
}

func extractLanguageFromRawJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var prefs struct {
		Language string `json:"language"`
	}
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return ""
	}
	return strings.TrimSpace(prefs.Language)
}

func buildNotificationEvent(it *core.Item) NotificationEvent {
	prefix := "待审阅"
	switch it.Kind {
	case core.KindAsk:
		prefix = "Agent 提问"
	case core.KindPrototype:
		prefix = "交互原型"
	case core.KindVisual:
		prefix = "视觉验收"
	case core.KindMarkdown:
		prefix = "文档审阅"
	}
	title := prefix
	if it.Project != "" {
		title = fmt.Sprintf("%s · %s", prefix, it.Project)
	}
	body := strings.TrimSpace(it.Title)
	if body == "" {
		body = strings.TrimSpace(it.Summary)
	}
	if body == "" {
		body = "有新的待处理条目"
	}
	return NotificationEvent{
		ID:       it.ID,
		ItemID:   it.ID,
		Title:    title,
		Body:     body,
		Project:  it.Project,
		Kind:     it.Kind,
		Priority: it.Priority,
	}
}

func buildNoticeNotificationEvent(n *core.Notice) NotificationEvent {
	prefix := "通知"
	switch n.Level {
	case core.NoticeSuccess:
		prefix = "已完成"
	case core.NoticeWarn:
		prefix = "警告"
	case core.NoticeError:
		prefix = "错误"
	}
	title := strings.TrimSpace(n.Title)
	if title == "" {
		title = prefix
	} else if n.Project != "" {
		title = fmt.Sprintf("[%s] %s", n.Project, title)
	}
	body := strings.TrimSpace(n.Body)
	if body == "" {
		body = title
	}
	return NotificationEvent{
		ID:      n.ID,
		Title:   title,
		Body:    body,
		Project: n.Project,
		Level:   n.Level,
	}
}

func buildItemPopupEvent(it *core.Item) PopupEvent {
	title := strings.TrimSpace(it.Title)
	if title == "" {
		title = "有新的待审阅条目"
	}
	createdAt := it.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return PopupEvent{
		Kind:      PopupKindItem,
		ID:        it.ID,
		ItemID:    it.ID,
		ItemKind:  it.Kind,
		Title:     title,
		Body:      strings.TrimSpace(it.Summary),
		Project:   it.Project,
		Priority:  it.Priority,
		CreatedAt: createdAt,
	}
}

func buildNoticePopupEvent(n *core.Notice) PopupEvent {
	createdAt := n.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	level := n.Level
	if !level.IsValid() {
		level = core.NoticeInfo
	}
	return PopupEvent{
		Kind:      PopupKindNotice,
		ID:        n.ID,
		Title:     strings.TrimSpace(n.Title),
		Body:      strings.TrimSpace(n.Body),
		Level:     level,
		Project:   n.Project,
		URL:       n.URL,
		CreatedAt: createdAt,
	}
}
