package core

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// DeliveryPolicy 控制 Askify 桌面端与外部通知渠道之间的协同投递策略。
type DeliveryPolicy string

const (
	// DeliverySmartSingle 默认策略：检测到有活跃在线 Askify 桌面端（未锁屏、未勿扰）时仅走桌面端弹窗，
	// 不重复推外部渠道；所有桌面端离线/锁屏/勿扰时自动接力推送到已启用的外部渠道。
	DeliverySmartSingle DeliveryPolicy = "smart_single"
	// DeliveryExternalOnly 仅外部渠道提醒：存在已启用外部渠道时，Askify 本机静默入库不弹窗不响铃；
	// 若无任何已启用外部渠道，自动回退到 Askify 本机提醒防止漏消息。
	DeliveryExternalOnly DeliveryPolicy = "external_only"
	// DeliveryBroadcast 全渠道同时发送：Askify 桌面端与匹配的外部渠道同时触发。
	DeliveryBroadcast DeliveryPolicy = "broadcast"
)

// IsValid 判断投递策略取值是否合法。
func (p DeliveryPolicy) IsValid() bool {
	switch p {
	case DeliverySmartSingle, DeliveryExternalOnly, DeliveryBroadcast:
		return true
	default:
		return false
	}
}

// InboundWebhookFormat 定义 Inbound Webhook 载荷解析器类型。
type InboundWebhookFormat string

const (
	InboundFormatAuto         InboundWebhookFormat = "auto"
	InboundFormatJSON         InboundWebhookFormat = "json"
	InboundFormatNtfy         InboundWebhookFormat = "ntfy"
	InboundFormatGitHub       InboundWebhookFormat = "github"
	InboundFormatGitea        InboundWebhookFormat = "gitea"
	InboundFormatGatus        InboundWebhookFormat = "gatus"
	InboundFormatAlertmanager InboundWebhookFormat = "alertmanager"
)

// IsValid 判断进站格式标识是否合法。
func (f InboundWebhookFormat) IsValid() bool {
	switch f {
	case InboundFormatAuto, InboundFormatJSON, InboundFormatNtfy,
		InboundFormatGitHub, InboundFormatGitea, InboundFormatGatus, InboundFormatAlertmanager:
		return true
	default:
		return false
	}
}

// InboundWebhookToken 描述一枚独立的只写通知进站 Webhook 令牌（与全局 ASKIFY_TOKEN 隔离）。
type InboundWebhookToken struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Enabled        bool                 `json:"enabled"`
	Token          string               `json:"token"`
	DefaultSource  string               `json:"default_source,omitempty"`
	DefaultProject string               `json:"default_project,omitempty"`
	DefaultFormat  InboundWebhookFormat `json:"default_format,omitempty"`
	CreatedAt      string               `json:"created_at,omitempty"`
	UpdatedAt      string               `json:"updated_at,omitempty"`
	LastUsedAt     string               `json:"last_used_at,omitempty"`
}

// Clone 返回 InboundWebhookToken 的深拷贝。
func (t InboundWebhookToken) Clone() InboundWebhookToken {
	return t
}

// InboundWebhookTokenView 是返回给前端的脱敏令牌摘要（不包含完整明文 Token）。
type InboundWebhookTokenView struct {
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Enabled        bool                 `json:"enabled"`
	HasToken       bool                 `json:"has_token"`
	TokenPreview   string               `json:"token_preview,omitempty"`
	DefaultSource  string               `json:"default_source,omitempty"`
	DefaultProject string               `json:"default_project,omitempty"`
	DefaultFormat  InboundWebhookFormat `json:"default_format"`
	CreatedAt      string               `json:"created_at,omitempty"`
	UpdatedAt      string               `json:"updated_at,omitempty"`
	LastUsedAt     string               `json:"last_used_at,omitempty"`
}

// RedactedView 将令牌转换为脱敏视图。
func (t InboundWebhookToken) RedactedView() InboundWebhookTokenView {
	fmtKind := t.DefaultFormat
	if !fmtKind.IsValid() {
		fmtKind = InboundFormatAuto
	}
	return InboundWebhookTokenView{
		ID:             t.ID,
		Name:           t.Name,
		Enabled:        t.Enabled,
		HasToken:       strings.TrimSpace(t.Token) != "",
		TokenPreview:   maskTokenPreview(t.Token),
		DefaultSource:  t.DefaultSource,
		DefaultProject: t.DefaultProject,
		DefaultFormat:  fmtKind,
		CreatedAt:      t.CreatedAt,
		UpdatedAt:      t.UpdatedAt,
		LastUsedAt:     t.LastUsedAt,
	}
}

// OutboundChannelType 定义外部通知渠道类型。
type OutboundChannelType string

const (
	OutboundTypeDingTalk OutboundChannelType = "dingtalk"
	OutboundTypeWebhook  OutboundChannelType = "webhook"
	OutboundTypeNtfy     OutboundChannelType = "ntfy"
)

// IsValid 判断外部渠道类型是否受支持。
func (t OutboundChannelType) IsValid() bool {
	switch t {
	case OutboundTypeDingTalk, OutboundTypeWebhook, OutboundTypeNtfy:
		return true
	default:
		return false
	}
}

// OutboundEventType 枚举可订阅的外推事件类型。
const (
	OutboundEventItemCreated   = "item.created"
	OutboundEventNoticeCreated = "notice.created"
)

// OutboundChannelConfig 描述一条出站通知渠道（钉钉群机器人 / 通用 JSON Webhook / ntfy）。
type OutboundChannelConfig struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Type      OutboundChannelType `json:"type"`
	Enabled   bool                `json:"enabled"`
	URL       string              `json:"url"`
	Secret    string              `json:"secret,omitempty"`
	Headers   map[string]string   `json:"headers,omitempty"`
	Events    []string            `json:"events,omitempty"`
	Levels    []NoticeLevel       `json:"levels,omitempty"`
	Projects  []string            `json:"projects,omitempty"`
	CreatedAt string              `json:"created_at,omitempty"`
	UpdatedAt string              `json:"updated_at,omitempty"`
}

// Clone 返回 OutboundChannelConfig 的深拷贝。
func (c OutboundChannelConfig) Clone() OutboundChannelConfig {
	cp := c
	if c.Headers != nil {
		cp.Headers = make(map[string]string, len(c.Headers))
		maps.Copy(cp.Headers, c.Headers)
	}
	if c.Events != nil {
		cp.Events = append([]string(nil), c.Events...)
	}
	if c.Levels != nil {
		cp.Levels = append([]NoticeLevel(nil), c.Levels...)
	}
	if c.Projects != nil {
		cp.Projects = append([]string(nil), c.Projects...)
	}
	return cp
}

// OutboundChannelView 是返回给前端的脱敏出站渠道摘要（绝不回传 Secret 明文）。
type OutboundChannelView struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Type      OutboundChannelType `json:"type"`
	Enabled   bool                `json:"enabled"`
	URL       string              `json:"url"`
	HasSecret bool                `json:"has_secret"`
	Headers   map[string]string   `json:"headers,omitempty"`
	Events    []string            `json:"events"`
	Levels    []NoticeLevel       `json:"levels,omitempty"`
	Projects  []string            `json:"projects,omitempty"`
	CreatedAt string              `json:"created_at,omitempty"`
	UpdatedAt string              `json:"updated_at,omitempty"`
}

// RedactedView 将出站渠道转换为脱敏视图。
func (c OutboundChannelConfig) RedactedView() OutboundChannelView {
	cp := c.Clone()
	events := cp.Events
	if len(events) == 0 {
		events = []string{OutboundEventItemCreated, OutboundEventNoticeCreated}
	}
	return OutboundChannelView{
		ID:        cp.ID,
		Name:      cp.Name,
		Type:      cp.Type,
		Enabled:   cp.Enabled,
		URL:       cp.URL,
		HasSecret: strings.TrimSpace(cp.Secret) != "",
		Headers:   cp.Headers,
		Events:    events,
		Levels:    cp.Levels,
		Projects:  cp.Projects,
		CreatedAt: cp.CreatedAt,
		UpdatedAt: cp.UpdatedAt,
	}
}

// MatchesEvent 判断渠道是否订阅了指定事件类型（未配置 Events 时默认全选）。
func (c OutboundChannelConfig) MatchesEvent(ev string) bool {
	if len(c.Events) == 0 {
		return true
	}
	return slices.Contains(c.Events, ev)
}

// MatchesLevel 判断渠道是否允许指定通知级别（未配置 Levels 时默认全部级别）。
func (c OutboundChannelConfig) MatchesLevel(level NoticeLevel) bool {
	if len(c.Levels) == 0 {
		return true
	}
	return slices.Contains(c.Levels, level)
}

// MatchesProject 判断渠道是否匹配指定项目（未配置 Projects 时默认全部项目）。
func (c OutboundChannelConfig) MatchesProject(project string) bool {
	if len(c.Projects) == 0 {
		return true
	}
	p := strings.TrimSpace(project)
	for _, allow := range c.Projects {
		if strings.EqualFold(strings.TrimSpace(allow), p) {
			return true
		}
	}
	return false
}

// NotificationHubConfig 聚合全局投递路由策略、进站 Webhook 令牌与出站通知渠道。
type NotificationHubConfig struct {
	DeliveryPolicy DeliveryPolicy          `json:"delivery_policy,omitempty"`
	InboundTokens  []InboundWebhookToken   `json:"inbound_tokens,omitempty"`
	Outbound       []OutboundChannelConfig `json:"outbound,omitempty"`
}

// DefaultNotificationHubConfig 返回默认通知中枢配置（默认 smart_single 智能单点）。
func DefaultNotificationHubConfig() NotificationHubConfig {
	return NotificationHubConfig{
		DeliveryPolicy: DeliverySmartSingle,
	}
}

// EffectiveDeliveryPolicy 返回合法的投递策略（缺省回退 smart_single）。
func (c NotificationHubConfig) EffectiveDeliveryPolicy() DeliveryPolicy {
	if c.DeliveryPolicy.IsValid() {
		return c.DeliveryPolicy
	}
	return DeliverySmartSingle
}

// HasEnabledOutbound 判断是否存在至少 1 个启用中的外部通知渠道。
func (c NotificationHubConfig) HasEnabledOutbound() bool {
	for _, ch := range c.Outbound {
		if ch.Enabled && strings.TrimSpace(ch.URL) != "" {
			return true
		}
	}
	return false
}

// EnabledOutboundCount 返回启用中的外部通知渠道数量。
func (c NotificationHubConfig) EnabledOutboundCount() int {
	n := 0
	for _, ch := range c.Outbound {
		if ch.Enabled && strings.TrimSpace(ch.URL) != "" {
			n++
		}
	}
	return n
}

// Clone 返回 NotificationHubConfig 的深拷贝。
func (c NotificationHubConfig) Clone() NotificationHubConfig {
	out := NotificationHubConfig{
		DeliveryPolicy: c.EffectiveDeliveryPolicy(),
	}
	if len(c.InboundTokens) > 0 {
		out.InboundTokens = make([]InboundWebhookToken, len(c.InboundTokens))
		for i, t := range c.InboundTokens {
			out.InboundTokens[i] = t.Clone()
		}
	}
	if len(c.Outbound) > 0 {
		out.Outbound = make([]OutboundChannelConfig, len(c.Outbound))
		for i, ch := range c.Outbound {
			out.Outbound[i] = ch.Clone()
		}
	}
	return out
}

// NormalizeNotificationHubConfig 规范化投递策略、默认事件与默认格式字段。
func NormalizeNotificationHubConfig(cfg NotificationHubConfig) NotificationHubConfig {
	out := cfg.Clone()
	out.DeliveryPolicy = out.EffectiveDeliveryPolicy()
	for i := range out.InboundTokens {
		if !out.InboundTokens[i].DefaultFormat.IsValid() {
			out.InboundTokens[i].DefaultFormat = InboundFormatAuto
		}
	}
	for i := range out.Outbound {
		if len(out.Outbound[i].Events) == 0 {
			out.Outbound[i].Events = []string{OutboundEventItemCreated, OutboundEventNoticeCreated}
		}
	}
	return out
}

// ValidateOutboundChannel 校验单条出站通知渠道配置是否合法。
func ValidateOutboundChannel(ch OutboundChannelConfig) error {
	if strings.TrimSpace(ch.Name) == "" {
		return fmt.Errorf("%w: outbound channel name is required", ErrInvalidInput)
	}
	if !ch.Type.IsValid() {
		return fmt.Errorf("%w: invalid outbound channel type %q (want dingtalk|webhook|ntfy)", ErrInvalidInput, ch.Type)
	}
	rawURL := strings.TrimSpace(ch.URL)
	if rawURL == "" {
		return fmt.Errorf("%w: outbound channel url is required", ErrInvalidInput)
	}
	if err := ValidateURLRef(rawURL); err != nil {
		return fmt.Errorf("%w: invalid outbound channel url: %w", ErrInvalidInput, err)
	}
	for _, ev := range ch.Events {
		if ev != OutboundEventItemCreated && ev != OutboundEventNoticeCreated {
			return fmt.Errorf("%w: invalid outbound event %q", ErrInvalidInput, ev)
		}
	}
	for _, lv := range ch.Levels {
		if !lv.IsValid() {
			return fmt.Errorf("%w: invalid outbound level %q", ErrInvalidInput, lv)
		}
	}
	for k := range ch.Headers {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "\r\n:") {
			return fmt.Errorf("%w: invalid custom header name %q", ErrInvalidInput, k)
		}
	}
	return nil
}

// GenerateWebhookToken 生成独立只写 Inbound Webhook 令牌（格式：whk_<32位十六进制>）。
func GenerateWebhookToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate webhook token: %w", err)
	}
	return "whk_" + hex.EncodeToString(buf), nil
}

// GenerateHubRecordID 生成简短唯一配置记录 ID（如 in-xxxxxxxx 或 out-xxxxxxxx）。
func GenerateHubRecordID(prefix string) string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(buf)
}

func maskTokenPreview(tok string) string {
	s := strings.TrimSpace(tok)
	if s == "" {
		return ""
	}
	if len(s) <= 10 {
		return s[:min(4, len(s))] + "••••"
	}
	return s[:8] + "••••" + s[len(s)-4:]
}

// ValidateInboundToken 校验进站 Webhook 令牌基础字段合法性。
func ValidateInboundToken(tok InboundWebhookToken) error {
	if strings.TrimSpace(tok.Name) == "" {
		return fmt.Errorf("%w: inbound webhook token name is required", ErrInvalidInput)
	}
	if tok.DefaultFormat != "" && !tok.DefaultFormat.IsValid() {
		return fmt.Errorf("%w: invalid default_format %q", ErrInvalidInput, tok.DefaultFormat)
	}
	if strings.TrimSpace(tok.Token) == "" {
		return errors.New("inbound webhook token secret is empty")
	}
	return nil
}
