package core

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/safehttp"
)

// OutboundMessage 描述一条统一归一化后的外部推送消息（可来源于待审 Item、单向 Notice 或免打扰结束汇总）。
type OutboundMessage struct {
	Event     string      `json:"event"`
	Title     string      `json:"title"`
	Body      string      `json:"body,omitempty"`
	Level     NoticeLevel `json:"level"`
	Project   string      `json:"project,omitempty"`
	Source    string      `json:"source,omitempty"`
	ClickURL  string      `json:"url,omitempty"`
	Timestamp time.Time   `json:"timestamp"`
	Item      *Item       `json:"item,omitempty"`
	Notice    *Notice     `json:"notice,omitempty"`
}

// OutboundDeliveryResult 记录单次测试或实际发送的诊断回执。
type OutboundDeliveryResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
}

// BuildItemOutboundMessage 将待审 Item 转为标准外部推送消息。
func BuildItemOutboundMessage(item *Item, publicURL string) OutboundMessage {
	level := NoticeInfo
	if item.Escalated || item.Priority == PriorityUrgent {
		level = NoticeError
	} else if item.Priority == PriorityHigh {
		level = NoticeWarn
	}
	title := fmt.Sprintf("[%s] %s", AppName, item.Title)
	if item.Escalated {
		title = fmt.Sprintf("[%s · 转人工] %s", AppName, item.Title)
	}
	parts := []string{fmt.Sprintf("ID: %s | 类型: %s", item.ID, item.Kind)}
	if item.Project != "" {
		parts = append(parts, "项目: "+item.Project)
	}
	if item.EscalateNote != "" {
		parts = append(parts, "升级说明: "+item.EscalateNote)
	} else if item.Summary != "" {
		parts = append(parts, truncateRunes(item.Summary, 240))
	}
	clickURL := ""
	if base := strings.TrimRight(strings.TrimSpace(publicURL), "/"); base != "" {
		clickURL = fmt.Sprintf("%s/?item=%s", base, item.ID)
	}
	return OutboundMessage{
		Event:     OutboundEventItemCreated,
		Title:     title,
		Body:      strings.Join(parts, "\n"),
		Level:     level,
		Project:   item.Project,
		Source:    item.Source,
		ClickURL:  clickURL,
		Timestamp: item.CreatedAt,
		Item:      item.Clone(),
	}
}

// BuildNoticeOutboundMessage 将单向 Notice 转为标准外部推送消息。
func BuildNoticeOutboundMessage(n *Notice, publicURL string) OutboundMessage {
	title := n.Title
	if n.OccurrenceCount > 1 {
		title = fmt.Sprintf("%s (×%d)", n.Title, n.OccurrenceCount)
	}
	if n.Project != "" {
		title = fmt.Sprintf("[%s] %s", n.Project, title)
	}
	clickURL := strings.TrimSpace(n.URL)
	if clickURL == "" {
		if base := strings.TrimRight(strings.TrimSpace(publicURL), "/"); base != "" {
			clickURL = base
		}
	}
	ts := n.LastSeenAt
	if ts.IsZero() {
		ts = n.CreatedAt
	}
	return OutboundMessage{
		Event:     OutboundEventNoticeCreated,
		Title:     title,
		Body:      truncateRunes(n.Body, 400),
		Level:     n.Level,
		Project:   n.Project,
		Source:    n.Source,
		ClickURL:  clickURL,
		Timestamp: ts,
		Notice:    n.Clone(),
	}
}

// BuildQuietDigestOutboundMessage 将免打扰期间推迟的未读通知汇总为一条不含敏感正文的轻量消息。
func BuildQuietDigestOutboundMessage(notices []*Notice, publicURL string, now time.Time) OutboundMessage {
	counts := map[NoticeLevel]int{}
	for _, n := range notices {
		if n != nil {
			counts[n.Level]++
		}
	}
	var breakdown []string
	if c := counts[NoticeError]; c > 0 {
		breakdown = append(breakdown, fmt.Sprintf("错误 %d", c))
	}
	if c := counts[NoticeWarn]; c > 0 {
		breakdown = append(breakdown, fmt.Sprintf("警告 %d", c))
	}
	if c := counts[NoticeSuccess]; c > 0 {
		breakdown = append(breakdown, fmt.Sprintf("成功 %d", c))
	}
	if c := counts[NoticeInfo]; c > 0 {
		breakdown = append(breakdown, fmt.Sprintf("信息 %d", c))
	}
	body := fmt.Sprintf("免打扰期间共有 %d 条未读通知待查看", len(notices))
	if len(breakdown) > 0 {
		body += "（" + strings.Join(breakdown, " · ") + "）"
	}
	clickURL := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	return OutboundMessage{
		Event:     "quiet_hours.digest",
		Title:     fmt.Sprintf("[%s] 免打扰结束汇总（%d 条未读）", AppName, len(notices)),
		Body:      body,
		Level:     NoticeInfo,
		Source:    AppName,
		ClickURL:  clickURL,
		Timestamp: now.UTC(),
	}
}

// NewDefaultOutboundHTTPClient 返回面向外部通知通道的默认安全出站 HTTP 客户端：
// 支持本地/内网自建 Webhook 与 ntfy，同时强制逐连接拦截链路本地与云元数据 SSRF、禁用隐式代理与重定向。
func NewDefaultOutboundHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return safehttp.New(safehttp.Config{
		Allowed:   safehttp.AllNetworks(),
		Denied:    safehttp.CloudMetadataDenied(),
		AllowHTTP: true,
		Timeout:   timeout,
	}).HTTPClient()
}

// DeliverOutbound 向指定外部渠道投递一条消息（支持钉钉机器人、通用 JSON Webhook、ntfy）。
func DeliverOutbound(
	ctx context.Context,
	client *http.Client,
	ch OutboundChannelConfig,
	msg OutboundMessage,
) OutboundDeliveryResult {
	start := time.Now()
	if client == nil {
		client = NewDefaultOutboundHTTPClient(8 * time.Second)
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	}
	if msg.Level == "" {
		msg.Level = NoticeInfo
	}

	var (
		statusCode int
		err        error
	)
	switch ch.Type {
	case OutboundTypeDingTalk:
		statusCode, err = sendDingTalk(ctx, client, ch, msg)
	case OutboundTypeWebhook:
		statusCode, err = sendGenericWebhook(ctx, client, ch, msg)
	case OutboundTypeNtfy:
		statusCode, err = sendNtfyChannel(ctx, client, ch, msg)
	default:
		err = fmt.Errorf("unsupported outbound channel type %q", ch.Type)
	}

	res := OutboundDeliveryResult{
		OK:         err == nil,
		StatusCode: statusCode,
		LatencyMS:  time.Since(start).Milliseconds(),
	}
	if err != nil {
		host := ""
		if parsed, parseErr := url.Parse(strings.TrimSpace(ch.URL)); parseErr == nil {
			host = parsed.Host
		}
		res.Error = safehttp.StripURLError(host, err).Error()
	}
	return res
}

func sendDingTalk(
	ctx context.Context,
	client *http.Client,
	ch OutboundChannelConfig,
	msg OutboundMessage,
) (int, error) {
	targetURL := strings.TrimSpace(ch.URL)
	if secret := strings.TrimSpace(ch.Secret); secret != "" {
		signed, err := signDingTalkURL(targetURL, secret, time.Now().UnixMilli())
		if err != nil {
			return 0, err
		}
		targetURL = signed
	}

	var mdLines []string
	mdLines = append(mdLines, fmt.Sprintf("### %s %s", dingTalkLevelPrefix(msg.Level), msg.Title))
	meta := []string{}
	if msg.Project != "" {
		meta = append(meta, "**项目**: "+msg.Project)
	}
	if msg.Source != "" {
		meta = append(meta, "**来源**: "+msg.Source)
	}
	if len(meta) > 0 {
		mdLines = append(mdLines, "> "+strings.Join(meta, " · "))
	}
	if strings.TrimSpace(msg.Body) != "" {
		mdLines = append(mdLines, "", msg.Body)
	}
	if strings.TrimSpace(msg.ClickURL) != "" {
		mdLines = append(mdLines, "", fmt.Sprintf("[在 %s 中查看](%s)", AppName, msg.ClickURL))
	}

	payload := map[string]any{
		"msgtype": ArtifactKindMarkdown,
		ArtifactKindMarkdown: map[string]string{
			"title": msg.Title,
			"text":  strings.Join(mdLines, "\n"),
		},
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("marshal dingtalk payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, fmt.Errorf("build dingtalk request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("send dingtalk request: %w", err)
	}
	defer resp.Body.Close()

	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("dingtalk returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw)))
	}
	var dtResp struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if len(respRaw) > 0 && json.Unmarshal(respRaw, &dtResp) == nil && dtResp.ErrCode != 0 {
		return resp.StatusCode, fmt.Errorf("dingtalk errcode %d: %s", dtResp.ErrCode, dtResp.ErrMsg)
	}
	return resp.StatusCode, nil
}

func signDingTalkURL(rawURL, secret string, tsMilli int64) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse dingtalk url: %w", err)
	}
	stringToSign := fmt.Sprintf("%d\n%s", tsMilli, secret)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(stringToSign))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	q := u.Query()
	q.Set("timestamp", strconv.FormatInt(tsMilli, 10))
	q.Set("sign", sign)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func dingTalkLevelPrefix(level NoticeLevel) string {
	switch level {
	case NoticeSuccess:
		return "[成功]"
	case NoticeWarn:
		return "[警告]"
	case NoticeError:
		return "[告警]"
	default:
		return "[通知]"
	}
}

func sendGenericWebhook(
	ctx context.Context,
	client *http.Client,
	ch OutboundChannelConfig,
	msg OutboundMessage,
) (int, error) {
	bodyBytes, err := json.Marshal(msg)
	if err != nil {
		return 0, fmt.Errorf("marshal webhook payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(ch.URL), bytes.NewReader(bodyBytes))
	if err != nil {
		return 0, fmt.Errorf("build webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("X-Askify-Event", msg.Event)
	for k, v := range ch.Headers {
		if key := strings.TrimSpace(k); key != "" {
			req.Header.Set(key, v)
		}
	}
	if secret := strings.TrimSpace(ch.Secret); secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(bodyBytes)
		req.Header.Set("X-Askify-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("send webhook request: %w", err)
	}
	defer resp.Body.Close()

	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("webhook returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw)))
	}
	return resp.StatusCode, nil
}

func sendNtfyChannel(
	ctx context.Context,
	client *http.Client,
	ch OutboundChannelConfig,
	msg OutboundMessage,
) (int, error) {
	body := msg.Body
	if strings.TrimSpace(body) == "" {
		body = msg.Title
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(ch.URL), strings.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("build ntfy request: %w", err)
	}
	req.Header.Set("Title", msg.Title)
	req.Header.Set("Tags", "bell,"+AppName)
	switch msg.Level {
	case NoticeError:
		req.Header.Set("Priority", "5")
	case NoticeWarn:
		req.Header.Set("Priority", "4")
	default:
		req.Header.Set("Priority", "3")
	}
	if strings.TrimSpace(msg.ClickURL) != "" {
		req.Header.Set("Click", strings.TrimSpace(msg.ClickURL))
	}
	if token := strings.TrimSpace(ch.Secret); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("send ntfy request: %w", err)
	}
	defer resp.Body.Close()

	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("ntfy returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respRaw)))
	}
	return resp.StatusCode, nil
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes]) + "..."
}
