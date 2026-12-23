package server

import (
	"context"
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	webhookRateLimitWindow = time.Minute
	webhookRateLimitMax    = 60
)

// notificationHub 统一管理通知中枢配置、Inbound 独立令牌校验/限流、Outbound 智能单点路由分发与免打扰结束汇总。
type notificationHub struct {
	mu             sync.RWMutex
	cfg            core.NotificationHubConfig
	publicURL      string
	store          *core.Store
	desktopDevices *desktopDeviceRegistry
	onSave         func(core.NotificationHubConfig) error
	httpClient     *http.Client
	now            func() time.Time

	rateMu      sync.Mutex
	rateBuckets map[string][]time.Time

	digestMu       sync.Mutex
	wasQuietActive bool
}

func newNotificationHub(
	initial core.NotificationHubConfig,
	publicURL string,
	store *core.Store,
	devices *desktopDeviceRegistry,
	onSave func(core.NotificationHubConfig) error,
) *notificationHub {
	h := &notificationHub{
		cfg:            core.NormalizeNotificationHubConfig(initial),
		publicURL:      strings.TrimRight(strings.TrimSpace(publicURL), "/"),
		store:          store,
		desktopDevices: devices,
		onSave:         onSave,
		httpClient:     &http.Client{Timeout: 8 * time.Second},
		now:            time.Now,
		rateBuckets:    map[string][]time.Time{},
	}
	if store != nil {
		store.SetLocalAlertSuppressor(h.ShouldSuppressLocalAlert)
		h.wasQuietActive = store.GetMode().QuietHours.IsActiveAt(h.now())
	}
	return h
}

// Start 启动后台事件监听与免打扰结束汇总协程（生命周期绑定 ctx）。
func (h *notificationHub) Start(ctx context.Context) {
	if h == nil || h.store == nil {
		return
	}
	evCh, unsub := h.store.Bus().Subscribe(64)
	go func() {
		defer unsub()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case ev, open := <-evCh:
				if !open {
					return
				}
				h.HandleEvent(ctx, ev)
			case <-ticker.C:
				h.CheckQuietHoursDigest(ctx, h.now())
			}
		}
	}()
}

// Config 返回当前配置的深拷贝。
func (h *notificationHub) Config() core.NotificationHubConfig {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg.Clone()
}

// ShouldSuppressLocalAlert 判断 Askify 本机弹窗与音效是否应因「仅外部渠道」策略静默。
// 安全兜底：只有当策略为 external_only 且存在至少 1 个启用外部渠道时才静默本地提醒，避免消息双边落空。
func (h *notificationHub) ShouldSuppressLocalAlert(_ time.Time) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cfg.EffectiveDeliveryPolicy() == core.DeliveryExternalOnly && h.cfg.HasEnabledOutbound()
}

// NotificationRoutingStatus 描述当前时刻的实时投递态势，供设置页透明展示。
type NotificationRoutingStatus struct {
	DeliveryPolicy       core.DeliveryPolicy `json:"delivery_policy"`
	ActiveDesktopCount   int                 `json:"active_desktop_count"`
	EnabledOutboundCount int                 `json:"enabled_outbound_count"`
	EffectiveTarget      string              `json:"effective_target"` // "desktop" | "external" | "both"
	PublicURL            string              `json:"public_url,omitempty"`
}

func (h *notificationHub) RoutingStatus(now time.Time) NotificationRoutingStatus {
	const (
		targetDesktop  = "desktop"
		targetExternal = "external"
		targetBoth     = "both"
	)
	h.mu.RLock()
	policy := h.cfg.EffectiveDeliveryPolicy()
	enabledOutbound := h.cfg.EnabledOutboundCount()
	pubURL := h.publicURL
	h.mu.RUnlock()

	activeDesktop := h.activeDesktopCount(now)
	target := targetDesktop
	switch policy {
	case core.DeliveryBroadcast:
		if enabledOutbound > 0 {
			target = targetBoth
		}
	case core.DeliveryExternalOnly:
		if enabledOutbound > 0 {
			target = targetExternal
		}
	default: // smart_single
		if enabledOutbound > 0 && activeDesktop == 0 {
			target = targetExternal
		}
	}

	return NotificationRoutingStatus{
		DeliveryPolicy:       policy,
		ActiveDesktopCount:   activeDesktop,
		EnabledOutboundCount: enabledOutbound,
		EffectiveTarget:      target,
		PublicURL:            pubURL,
	}
}

func (h *notificationHub) activeDesktopCount(now time.Time) int {
	return h.activeDesktopCountForUser("", now)
}

func (h *notificationHub) activeDesktopCountForUser(ownerID string, now time.Time) int {
	if h.desktopDevices == nil || h.store == nil {
		return 0
	}
	routingCfg := h.store.GetDesktopPopupRoutingForUser(ownerID)
	if routingCfg.EffectiveMode() == core.PopupRoutingMuteAll {
		return 0
	}
	return h.desktopDevices.activeOnlineCountForUser(ownerID, now)
}

func (h *notificationHub) shouldDeliverExternal(now time.Time) bool {
	return h.shouldDeliverExternalForUser("", now)
}

func (h *notificationHub) shouldDeliverExternalForUser(ownerID string, now time.Time) bool {
	h.mu.RLock()
	policy := h.cfg.EffectiveDeliveryPolicy()
	hasOutbound := h.cfg.HasEnabledOutbound()
	h.mu.RUnlock()
	if !hasOutbound {
		return false
	}
	switch policy {
	case core.DeliveryBroadcast, core.DeliveryExternalOnly:
		return true
	default: // DeliverySmartSingle：有活跃桌面端则仅走桌面端，无活跃桌面端则自动接力外部渠道
		return h.activeDesktopCountForUser(ownerID, now) == 0
	}
}

func eventOwnerUserID(ev core.Event) string {
	if uid := strings.TrimSpace(ev.OwnerUserID); uid != "" {
		return uid
	}
	if ev.Item != nil && strings.TrimSpace(ev.Item.OwnerUserID) != "" {
		return strings.TrimSpace(ev.Item.OwnerUserID)
	}
	if ev.Notice != nil && strings.TrimSpace(ev.Notice.OwnerUserID) != "" {
		return strings.TrimSpace(ev.Notice.OwnerUserID)
	}
	return ""
}

// HandleEvent 消费 Store 事件总线并按免打扰、折叠冷却与投递策略执行异步外部推送。
func (h *notificationHub) HandleEvent(ctx context.Context, ev core.Event) {
	if h == nil || h.store == nil {
		return
	}
	now := ev.Timestamp
	if now.IsZero() {
		now = h.now().UTC()
	}
	ownerID := eventOwnerUserID(ev)
	mode := h.store.GetModeForUser(ownerID)

	switch ev.Type {
	case core.EventItemCreated:
		if ev.Item == nil || ev.Item.Status != core.StatusPending {
			return
		}
		if mode.QuietHours.ShouldSuppressItem(ev.Item, now) {
			return
		}
		if !h.shouldDeliverExternalForUser(ownerID, now) {
			return
		}
		msg := core.BuildItemOutboundMessage(ev.Item, h.publicURL)
		h.dispatchToMatchingChannels(ctx, core.OutboundEventItemCreated, msg)

	case core.EventNoticeCreated, core.EventNoticeUpdated:
		if ev.Notice == nil {
			return
		}
		// 处于免打扰时段且未触发紧急穿透：等待结束时统一汇总，不实时外推
		if ev.Notice.Deferred || mode.QuietHours.ShouldSuppressNotice(ev.Notice.Level, now) {
			return
		}
		// 折叠冷却期内（非因 external_only 本机静默引起的抑制）：跳过重复外推防刷屏
		if ev.Type == core.EventNoticeUpdated && ev.SuppressAlert && !h.ShouldSuppressLocalAlert(now) {
			return
		}
		if !h.shouldDeliverExternalForUser(ownerID, now) {
			return
		}
		msg := core.BuildNoticeOutboundMessage(ev.Notice, h.publicURL)
		h.dispatchToMatchingChannels(ctx, core.OutboundEventNoticeCreated, msg)
	default:
		return
	}
}

// CheckQuietHoursDigest 检测免打扰时段是否刚刚结束，若开启 SummaryOnEnd 且存在推迟未读通知则推送一条轻量汇总。
func (h *notificationHub) CheckQuietHoursDigest(ctx context.Context, now time.Time) bool {
	if h == nil || h.store == nil {
		return false
	}
	qh := h.store.GetMode().QuietHours
	activeNow := qh.IsActiveAt(now)

	h.digestMu.Lock()
	justEnded := h.wasQuietActive && !activeNow
	h.wasQuietActive = activeNow
	h.digestMu.Unlock()

	if !justEnded || !qh.SummaryOnEnd {
		return false
	}
	deferred := h.store.ConsumeDeferredUnreadNotices()
	if len(deferred) == 0 {
		return false
	}
	if !h.shouldDeliverExternal(now) {
		return false
	}
	msg := core.BuildQuietDigestOutboundMessage(deferred, h.publicURL, now)
	h.dispatchDigestToEnabledChannels(ctx, msg)
	return true
}

func (h *notificationHub) dispatchToMatchingChannels(ctx context.Context, eventType string, msg core.OutboundMessage) {
	h.mu.RLock()
	channels := make([]core.OutboundChannelConfig, 0, len(h.cfg.Outbound))
	for _, ch := range h.cfg.Outbound {
		if !ch.Enabled || strings.TrimSpace(ch.URL) == "" {
			continue
		}
		if !ch.MatchesEvent(eventType) || !ch.MatchesLevel(msg.Level) || !ch.MatchesProject(msg.Project) {
			continue
		}
		channels = append(channels, ch.Clone())
	}
	client := h.httpClient
	h.mu.RUnlock()

	for _, ch := range channels {
		channel := ch
		go func() {
			sendCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			_ = core.DeliverOutbound(sendCtx, client, channel, msg)
		}()
	}
}

func (h *notificationHub) dispatchDigestToEnabledChannels(ctx context.Context, msg core.OutboundMessage) {
	h.mu.RLock()
	channels := make([]core.OutboundChannelConfig, 0, len(h.cfg.Outbound))
	for _, ch := range h.cfg.Outbound {
		if ch.Enabled && strings.TrimSpace(ch.URL) != "" && ch.MatchesEvent(core.OutboundEventNoticeCreated) {
			channels = append(channels, ch.Clone())
		}
	}
	client := h.httpClient
	h.mu.RUnlock()

	for _, ch := range channels {
		channel := ch
		go func() {
			sendCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			_ = core.DeliverOutbound(sendCtx, client, channel, msg)
		}()
	}
}

// MatchInboundToken 使用常量时间比对校验只写 Webhook Token，并刷新最近使用时间。
func (h *notificationHub) MatchInboundToken(rawToken string) (core.InboundWebhookToken, bool) {
	candidate := strings.TrimSpace(rawToken)
	if candidate == "" {
		return core.InboundWebhookToken{}, false
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.cfg.InboundTokens {
		tok := &h.cfg.InboundTokens[i]
		if !tok.Enabled || strings.TrimSpace(tok.Token) == "" {
			continue
		}
		if len(candidate) == len(tok.Token) && subtle.ConstantTimeCompare([]byte(candidate), []byte(tok.Token)) == 1 {
			tok.LastUsedAt = h.now().UTC().Format(time.RFC3339)
			return tok.Clone(), true
		}
	}
	return core.InboundWebhookToken{}, false
}

// AllowWebhookRequest 按令牌维度执行轻量滑窗限流（每分钟最多 60 次），防止失控监控告警风暴。
func (h *notificationHub) AllowWebhookRequest(tokenID string) bool {
	now := h.now()
	cutoff := now.Add(-webhookRateLimitWindow)

	h.rateMu.Lock()
	defer h.rateMu.Unlock()
	bucket := h.rateBuckets[tokenID]
	kept := bucket[:0]
	for _, ts := range bucket {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= webhookRateLimitMax {
		h.rateBuckets[tokenID] = kept
		return false
	}
	h.rateBuckets[tokenID] = append(kept, now)
	return true
}

func (h *notificationHub) mutateConfig(fn func(*core.NotificationHubConfig) error) error {
	h.mu.Lock()
	next := h.cfg.Clone()
	if err := fn(&next); err != nil {
		h.mu.Unlock()
		return err
	}
	next = core.NormalizeNotificationHubConfig(next)
	onSave := h.onSave
	if onSave != nil {
		if err := onSave(next.Clone()); err != nil {
			h.mu.Unlock()
			return err
		}
	}
	h.cfg = next
	h.mu.Unlock()
	return nil
}

func (h *notificationHub) FindOutboundSecret(id string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, ch := range h.cfg.Outbound {
		if ch.ID == id {
			return ch.Secret
		}
	}
	return ""
}

func (h *notificationHub) DeleteInboundToken(id string) error {
	return h.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		idx := slices.IndexFunc(cfg.InboundTokens, func(t core.InboundWebhookToken) bool { return t.ID == id })
		if idx < 0 {
			return core.ErrNotFound
		}
		cfg.InboundTokens = slices.Delete(cfg.InboundTokens, idx, idx+1)
		return nil
	})
}

func (h *notificationHub) DeleteOutboundChannel(id string) error {
	return h.mutateConfig(func(cfg *core.NotificationHubConfig) error {
		idx := slices.IndexFunc(cfg.Outbound, func(c core.OutboundChannelConfig) bool { return c.ID == id })
		if idx < 0 {
			return core.ErrNotFound
		}
		cfg.Outbound = slices.Delete(cfg.Outbound, idx, idx+1)
		return nil
	})
}
