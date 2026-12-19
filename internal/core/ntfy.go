package core

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Notifier 定义新待审条目进入 pending（或被主 Agent 升级转人工）时的异步提醒接口。
type Notifier interface {
	NotifyPending(ctx context.Context, item *Item) error
}

// NtfyNotifier 通过标准 HTTP POST 向 ntfy 主题发送带直达链接的门铃通知。
// 门铃与工作台队列解耦：仅做提醒，绝不阻塞状态机写入。
type NtfyNotifier struct {
	Endpoint  string
	Token     string
	PublicURL string
	Client    *http.Client
}

// NewNtfyNotifier 构造一个 ntfy 门铃通知器；当 endpoint 为空时返回 nil。
func NewNtfyNotifier(endpoint, token, publicURL string) *NtfyNotifier {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil
	}
	return &NtfyNotifier{
		Endpoint:  endpoint,
		Token:     strings.TrimSpace(token),
		PublicURL: strings.TrimRight(strings.TrimSpace(publicURL), "/"),
		Client:    &http.Client{Timeout: 5 * time.Second},
	}
}

// NotifyPending 发送一条指向对应条目的轻量门铃提醒。
func (n *NtfyNotifier) NotifyPending(ctx context.Context, item *Item) error {
	if n == nil || n.Endpoint == "" || item == nil {
		return nil
	}
	title := fmt.Sprintf("[agent-bench] %s", item.Title)
	if item.Escalated {
		title = fmt.Sprintf("[agent-bench · 转人工] %s", item.Title)
	}

	bodyParts := []string{fmt.Sprintf("ID: %s | 类型: %s", item.ID, item.Kind)}
	if item.Project != "" {
		bodyParts = append(bodyParts, fmt.Sprintf("项目: %s", item.Project))
	}
	if item.EscalateNote != "" {
		bodyParts = append(bodyParts, fmt.Sprintf("升级说明: %s", item.EscalateNote))
	} else if item.Summary != "" {
		summary := item.Summary
		if len(summary) > 160 {
			summary = summary[:160] + "..."
		}
		bodyParts = append(bodyParts, summary)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.Endpoint, strings.NewReader(strings.Join(bodyParts, "\n")))
	if err != nil {
		return fmt.Errorf("build ntfy request: %w", err)
	}
	req.Header.Set("Title", title)
	req.Header.Set("Tags", "bell,agent-bench")
	if n.PublicURL != "" {
		req.Header.Set("Click", fmt.Sprintf("%s/?item=%s", n.PublicURL, item.ID))
	}
	if n.Token != "" {
		req.Header.Set("Authorization", "Bearer "+n.Token)
	}

	client := n.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send ntfy notification: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("ntfy returned status %d", resp.StatusCode)
	}
	return nil
}
