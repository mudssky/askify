package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

// WindowsNotifyAccessStatus 表示当前进程在 Windows 通知访问体系中的授权状态。
type WindowsNotifyAccessStatus string

const (
	WinNotifyAccessUnsupported WindowsNotifyAccessStatus = "unsupported"
	WinNotifyAccessUnpackaged  WindowsNotifyAccessStatus = "unpackaged"
	WinNotifyAccessUnspecified WindowsNotifyAccessStatus = "unspecified"
	WinNotifyAccessAllowed     WindowsNotifyAccessStatus = "allowed"
	WinNotifyAccessDenied      WindowsNotifyAccessStatus = "denied"
)

// WindowsNotifyProviderStatus 描述底层 Windows WinRT UserNotificationListener 的运行前提与权限快照。
type WindowsNotifyProviderStatus struct {
	Supported       bool                      `json:"supported"`
	Packaged        bool                      `json:"packaged"`
	PackageFullName string                    `json:"package_full_name,omitempty"`
	AccessStatus    WindowsNotifyAccessStatus `json:"access_status"`
	LastError       string                    `json:"last_error,omitempty"`
}

// WindowsNotifyProvider 抽象平台相关的 Windows 系统通知访问能力，保持 internal/desktop 纯 Go 跨平台可测。
type WindowsNotifyProvider interface {
	ProbeStatus() WindowsNotifyProviderStatus
	RequestAccess(ctx context.Context) (WindowsNotifyAccessStatus, error)
	RegisterPackage(ctx context.Context) (string, error)
	UnregisterPackage(ctx context.Context) error
	ListNotifications(ctx context.Context) ([]core.WindowsCapturedNotification, error)
	RemoveNotification(id uint32) error
	OpenSettings(target string) error
}

// WindowsNotifyAppActivator 为可选平台能力接口，支持点击接管浮窗时激活/前置来源 Windows 应用窗口。
type WindowsNotifyAppActivator interface {
	ActivateApp(appID, appName string) error
}

// WindowsNotifyChangeEvent 描述一次由操作系统事件回调主动推送的通知变更信号。
type WindowsNotifyChangeEvent struct {
	Added          bool
	NotificationID uint32
}

// WindowsNotifyEventSubscriber 为可选平台能力接口，通过 WinRT NotificationChanged
// 事件回调实现零轮询低功耗推送；若订阅不可用则自动回退低频轮询。
type WindowsNotifyEventSubscriber interface {
	SubscribeNotifications(ctx context.Context, onChange func(WindowsNotifyChangeEvent)) (unsubscribe func(), err error)
	GetNotificationByID(ctx context.Context, id uint32) (core.WindowsCapturedNotification, bool, error)
}

var capturedHTTPURLPattern = regexp.MustCompile(`https?://[^\s<>"'()\]\[{}]+`)

func extractFirstHTTPURL(parts ...string) string {
	for _, part := range parts {
		if m := capturedHTTPURLPattern.FindString(part); m != "" {
			return strings.TrimRight(m, ".,;:!?。，；：！？")
		}
	}
	return ""
}

// WindowsNotifyDiscoveredApp 记录近期观察到的 Windows 通知来源应用，便于在设置页一键加白/加黑。
type WindowsNotifyDiscoveredApp struct {
	AppID          string `json:"app_id,omitempty"`
	AppName        string `json:"app_name"`
	SeenCount      int    `json:"seen_count"`
	TakenOverCount int    `json:"taken_over_count"`
	SkippedCount   int    `json:"skipped_count"`
	LastSeenAt     string `json:"last_seen_at"`
}

// WindowsNotifyRecentRecord 记录最近捕获的脱敏通知审计流水（仅驻留本机内存环形缓冲，不落盘不上传）。
type WindowsNotifyRecentRecord struct {
	ID         uint32 `json:"id"`
	AppID      string `json:"app_id,omitempty"`
	AppName    string `json:"app_name"`
	Title      string `json:"title"`
	Body       string `json:"body,omitempty"`
	TakenOver  bool   `json:"taken_over"`
	Forwarded  bool   `json:"forwarded"`
	Redacted   bool   `json:"redacted"`
	Deduped    bool   `json:"deduped,omitempty"`
	SkipReason string `json:"skip_reason,omitempty"`
	CapturedAt string `json:"captured_at"`
}

// WindowsNotifyBridgeStats 统计本次桌面进程运行期间的接管与隐私拦截计数。
type WindowsNotifyBridgeStats struct {
	CapturedTotal  int `json:"captured_total"`
	TakenOverTotal int `json:"taken_over_total"`
	ForwardedTotal int `json:"forwarded_total"`
	RedactedTotal  int `json:"redacted_total"`
	DedupedTotal   int `json:"deduped_total"`
	SkippedTotal   int `json:"skipped_total"`
}

// WindowsNotifyBridgeStatus 是 GET /_desktop/api/windows-notify 返回给前端设置页的完整本机状态快照。
type WindowsNotifyBridgeStatus struct {
	Supported       bool                           `json:"supported"`
	Packaged        bool                           `json:"packaged"`
	PackageFullName string                         `json:"package_full_name,omitempty"`
	AccessStatus    WindowsNotifyAccessStatus      `json:"access_status"`
	Running         bool                           `json:"running"`
	ListenMode      string                         `json:"listen_mode,omitempty"`
	LastError       string                         `json:"last_error,omitempty"`
	Config          core.WindowsNotifyBridgeConfig `json:"config"`
	DiscoveredApps  []WindowsNotifyDiscoveredApp   `json:"discovered_apps"`
	Recent          []WindowsNotifyRecentRecord    `json:"recent"`
	Stats           WindowsNotifyBridgeStats       `json:"stats"`
}

const (
	winNotifyFallbackPollInterval   = 2 * time.Second
	winNotifyEventReconcileInterval = 30 * time.Second
	winNotifyMaxRecent              = 40
	winNotifyMaxApps                = 80
)

type winNotifyBridge struct {
	ctrl     *Controller
	provider WindowsNotifyProvider
	now      func() time.Time

	mu             sync.RWMutex
	cfg            core.WindowsNotifyBridgeConfig
	providerStatus WindowsNotifyProviderStatus
	running        bool
	listenMode     string
	seeded         bool
	seenIDs        map[uint32]struct{}
	dedupeAt       map[string]time.Time
	discoveredApps map[string]*WindowsNotifyDiscoveredApp
	recent         []WindowsNotifyRecentRecord
	stats          WindowsNotifyBridgeStats
	stopCh         chan struct{}
	doneCh         chan struct{}
}

func newWinNotifyBridge(ctrl *Controller, provider WindowsNotifyProvider, initial core.WindowsNotifyBridgeConfig) *winNotifyBridge {
	b := &winNotifyBridge{
		ctrl:           ctrl,
		provider:       provider,
		now:            time.Now,
		cfg:            initial.Clone(),
		seenIDs:        make(map[uint32]struct{}),
		dedupeAt:       make(map[string]time.Time),
		discoveredApps: make(map[string]*WindowsNotifyDiscoveredApp),
	}
	b.refreshProviderStatusLocked()
	return b
}

func (b *winNotifyBridge) refreshProviderStatusLocked() {
	if b.provider == nil {
		b.providerStatus = WindowsNotifyProviderStatus{
			Supported:    false,
			Packaged:     false,
			AccessStatus: WinNotifyAccessUnsupported,
		}
		return
	}
	b.providerStatus = b.provider.ProbeStatus()
}

// Start 按当前配置启动后台监听协程（若已运行则幂等跳过）。
func (b *winNotifyBridge) Start(ctx context.Context) {
	b.mu.Lock()
	b.refreshProviderStatusLocked()
	if b.running || b.provider == nil || !b.providerStatus.Supported || !b.cfg.Enabled {
		b.mu.Unlock()
		return
	}
	if !b.providerStatus.Packaged || b.providerStatus.AccessStatus != WinNotifyAccessAllowed {
		b.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	b.running = true
	b.seeded = false
	b.stopCh = stopCh
	b.doneCh = doneCh
	b.mu.Unlock()

	loopCtx := context.WithoutCancel(ctx)
	go b.runLoop(loopCtx, stopCh, doneCh)
}

// Stop 立即停止后台监听协程，瞬间回退 Windows 原生通知行为。
func (b *winNotifyBridge) Stop() {
	b.mu.Lock()
	if !b.running {
		b.mu.Unlock()
		return
	}
	stopCh := b.stopCh
	doneCh := b.doneCh
	b.running = false
	b.stopCh = nil
	b.doneCh = nil
	b.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	if doneCh != nil {
		<-doneCh
	}
}

// UpdateConfig 热更新接管配置，按开关状态自动启停后台监听。
func (b *winNotifyBridge) UpdateConfig(ctx context.Context, next core.WindowsNotifyBridgeConfig) WindowsNotifyBridgeStatus {
	clean := next.Clone()
	b.mu.Lock()
	b.cfg = clean
	shouldRun := clean.Enabled
	b.mu.Unlock()

	if shouldRun {
		b.Start(ctx)
	} else {
		b.Stop()
	}
	return b.Status()
}

// RequestAccess 请求用户授予 Windows 通知访问权限；授权通过且开关开启时自动启动监听。
func (b *winNotifyBridge) RequestAccess(ctx context.Context) (WindowsNotifyBridgeStatus, error) {
	if b.provider == nil {
		return b.Status(), fmt.Errorf("windows notification listener is not available on %s", runtime.GOOS)
	}
	status, err := b.provider.RequestAccess(ctx)
	b.mu.Lock()
	b.refreshProviderStatusLocked()
	if status != "" {
		b.providerStatus.AccessStatus = status
	}
	if err != nil {
		b.providerStatus.LastError = err.Error()
	} else {
		b.providerStatus.LastError = ""
	}
	enabled := b.cfg.Enabled
	b.mu.Unlock()

	if err == nil && enabled && status == WinNotifyAccessAllowed {
		b.Start(ctx)
	}
	return b.Status(), err
}

// RegisterPackage 由桌面端内置一键注册本地 Sparse Package 包身份（免外部脚本），返回注册成功的包全名。
func (b *winNotifyBridge) RegisterPackage(ctx context.Context) (string, WindowsNotifyBridgeStatus, error) {
	if b.provider == nil {
		return "", b.Status(), fmt.Errorf("windows sparse package registration is not available on %s", runtime.GOOS)
	}
	pkgFullName, err := b.provider.RegisterPackage(ctx)
	b.mu.Lock()
	b.refreshProviderStatusLocked()
	if err != nil {
		b.providerStatus.LastError = err.Error()
	} else {
		b.providerStatus.LastError = ""
		if pkgFullName != "" && b.providerStatus.PackageFullName == "" {
			b.providerStatus.PackageFullName = pkgFullName
		}
	}
	b.mu.Unlock()
	return pkgFullName, b.Status(), err
}

// UnregisterPackage 卸载本机已注册的 Sparse Package 并停止监听，回退普通非打包模式。
func (b *winNotifyBridge) UnregisterPackage(ctx context.Context) (WindowsNotifyBridgeStatus, error) {
	if b.provider == nil {
		return b.Status(), fmt.Errorf("windows sparse package unregistration is not available on %s", runtime.GOOS)
	}
	b.Stop()
	err := b.provider.UnregisterPackage(ctx)
	b.mu.Lock()
	b.refreshProviderStatusLocked()
	if err != nil {
		b.providerStatus.LastError = err.Error()
	} else {
		b.providerStatus.LastError = ""
	}
	b.mu.Unlock()
	return b.Status(), err
}

// OpenSettings 打开 Windows 系统设置页（notifications 或 developers）。
func (b *winNotifyBridge) OpenSettings(target string) error {
	if b.provider == nil {
		return fmt.Errorf("windows settings are not available on %s", runtime.GOOS)
	}
	return b.provider.OpenSettings(target)
}

// Status 返回脱敏后的完整接管状态快照。
func (b *winNotifyBridge) Status() WindowsNotifyBridgeStatus {
	b.mu.Lock()
	b.refreshProviderStatusLocked()
	st := b.providerStatus
	cfg := b.cfg.Clone()
	running := b.running
	listenMode := ""
	if running {
		listenMode = b.listenMode
	}
	stats := b.stats
	apps := make([]WindowsNotifyDiscoveredApp, 0, len(b.discoveredApps))
	for _, app := range b.discoveredApps {
		apps = append(apps, *app)
	}
	recent := make([]WindowsNotifyRecentRecord, len(b.recent))
	copy(recent, b.recent)
	b.mu.Unlock()

	sort.Slice(apps, func(i, j int) bool {
		if apps[i].LastSeenAt != apps[j].LastSeenAt {
			return apps[i].LastSeenAt > apps[j].LastSeenAt
		}
		return apps[i].AppName < apps[j].AppName
	})
	return WindowsNotifyBridgeStatus{
		Supported:       st.Supported,
		Packaged:        st.Packaged,
		PackageFullName: st.PackageFullName,
		AccessStatus:    st.AccessStatus,
		Running:         running,
		ListenMode:      listenMode,
		LastError:       st.LastError,
		Config:          cfg,
		DiscoveredApps:  apps,
		Recent:          recent,
		Stats:           stats,
	}
}

func (b *winNotifyBridge) runLoop(ctx context.Context, stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer func() {
		b.mu.Lock()
		b.listenMode = ""
		b.mu.Unlock()
		close(doneCh)
	}()

	// 启动先做一次存量快照 seed，防止回放历史旧通知轰炸桌面
	b.pollOnce(ctx)

	if sub, ok := b.provider.(WindowsNotifyEventSubscriber); ok {
		eventCh := make(chan WindowsNotifyChangeEvent, 64)
		resyncCh := make(chan struct{}, 1)

		unsub, err := sub.SubscribeNotifications(ctx, func(ev WindowsNotifyChangeEvent) {
			select {
			case eventCh <- ev:
			default:
				// 突发大量回调时合并为一次增量对账，绝不阻塞系统 RPC 回调线程
				select {
				case resyncCh <- struct{}{}:
				default:
				}
			}
		})
		if err == nil && unsub != nil {
			defer unsub()
			b.mu.Lock()
			b.listenMode = "event"
			b.mu.Unlock()

			// 30s 低频兜底对账：正常情况下完全靠 WinRT NotificationChanged 毫秒级推送，
			// 仅在 WpnUserService 重启等极端场景下由兜底对账补齐，平时零轮询唤醒。
			reconcileTicker := time.NewTicker(winNotifyEventReconcileInterval)
			defer reconcileTicker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ctx.Done():
					return
				case ev := <-eventCh:
					b.handleChangeEvent(ctx, sub, ev)
				case <-resyncCh:
					b.pollOnce(ctx)
				case <-reconcileTicker.C:
					b.pollOnce(ctx)
				}
			}
		}
	}

	b.mu.Lock()
	b.listenMode = "poll"
	b.mu.Unlock()

	ticker := time.NewTicker(winNotifyFallbackPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.pollOnce(ctx)
		}
	}
}

func (b *winNotifyBridge) handleChangeEvent(ctx context.Context, sub WindowsNotifyEventSubscriber, ev WindowsNotifyChangeEvent) {
	if !ev.Added {
		if ev.NotificationID != 0 {
			b.mu.Lock()
			delete(b.seenIDs, ev.NotificationID)
			b.mu.Unlock()
		}
		return
	}
	if ev.NotificationID == 0 {
		b.pollOnce(ctx)
		return
	}
	b.mu.Lock()
	if _, seen := b.seenIDs[ev.NotificationID]; seen {
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	notif, ok, err := sub.GetNotificationByID(fetchCtx, ev.NotificationID)
	if err != nil || !ok {
		// 若单条直取失败（极少数场景通知刚被替换/ID 尚未就绪），退回一次增量全量拉取确保不漏抓
		b.pollOnce(ctx)
		return
	}

	b.mu.Lock()
	if _, seen := b.seenIDs[notif.ID]; seen {
		b.mu.Unlock()
		return
	}
	b.seenIDs[notif.ID] = struct{}{}
	b.mu.Unlock()

	b.ProcessCaptured(ctx, notif, false)
}

func (b *winNotifyBridge) pollOnce(ctx context.Context) {
	if b.provider == nil {
		return
	}
	listCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	items, err := b.provider.ListNotifications(listCtx)
	if err != nil {
		b.mu.Lock()
		b.providerStatus.LastError = err.Error()
		b.mu.Unlock()
		return
	}

	b.mu.Lock()
	b.providerStatus.LastError = ""
	if !b.seeded {
		// 首次启动只记录存量通知 ID 和来源应用，不回放旧历史轰炸桌面
		for _, n := range items {
			b.seenIDs[n.ID] = struct{}{}
			if !core.IsAskifySelfApp(n.AppID, n.AppName) {
				b.trackDiscoveredAppLocked(n, false, false)
			}
		}
		b.seeded = true
		b.mu.Unlock()
		return
	}
	var fresh []core.WindowsCapturedNotification
	currentSet := make(map[uint32]struct{}, len(items))
	for _, n := range items {
		currentSet[n.ID] = struct{}{}
		if _, seen := b.seenIDs[n.ID]; !seen {
			b.seenIDs[n.ID] = struct{}{}
			fresh = append(fresh, n)
		}
	}
	// 防止长驻进程 seenIDs 无限膨胀
	if len(b.seenIDs) > 4096 {
		b.seenIDs = currentSet
	}
	b.mu.Unlock()

	for _, n := range fresh {
		b.ProcessCaptured(ctx, n, false)
	}
}

// ProcessCaptured 对单条捕获（或模拟测试）的 Windows 通知执行过滤、脱敏、冷却去重、本机弹窗与可选显式转发。
func (b *winNotifyBridge) ProcessCaptured(ctx context.Context, notif core.WindowsCapturedNotification, simulated bool) WindowsNotifyRecentRecord {
	now := b.now().UTC()
	if notif.CreatedAt.IsZero() {
		notif.CreatedAt = now
	}
	if strings.TrimSpace(notif.AppName) == "" {
		notif.AppName = strings.TrimSpace(notif.AppID)
	}
	if strings.TrimSpace(notif.AppName) == "" {
		notif.AppName = core.UnidentifiedWinAppName
	}

	b.mu.Lock()
	cfg := b.cfg.Clone()
	b.mu.Unlock()

	evalCfg := cfg
	if simulated {
		// 模拟预览用于让用户即点即看自绘浮窗、通知记录写入与 2FA 脱敏效果：
		// 即便总开关尚未打开或当前黑白名单未包含测试应用，也强制放行规则校验；
		// 敏感验证码脱敏红线保持不变（命中验证码仍强制仅本机脱敏预览、绝不上传中心服）。
		evalCfg = cfg.Clone()
		evalCfg.Enabled = true
		if evalCfg.EffectiveMode() == core.WinNotifyModeWhitelist {
			if appName := strings.TrimSpace(notif.AppName); appName != "" {
				evalCfg.AllowedApps = append(evalCfg.AllowedApps, appName)
			}
		} else {
			evalCfg.BlockedApps = nil
		}
	}

	decision := core.EvaluateWindowsNotification(evalCfg, notif)

	b.mu.Lock()
	deduped, rec := b.recordDecisionLocked(notif, decision, evalCfg, now, simulated)
	b.mu.Unlock()

	if !decision.TakeOver {
		return rec
	}

	if !simulated && decision.RemoveOriginal && b.provider != nil && notif.ID != 0 {
		_ = b.provider.RemoveNotification(notif.ID)
	}

	if deduped {
		return rec
	}

	capturedURL := ""
	if !decision.Redacted {
		capturedURL = extractFirstHTTPURL(decision.DisplayTitle, decision.DisplayBody)
	}

	// 本机立即以 Askify 置顶自绘浮窗展示
	if b.ctrl != nil {
		b.ctrl.ShowLocalCapturedNotice(notif.AppID, notif.AppName, decision.DisplayTitle, decision.DisplayBody, capturedURL, notif.ID, simulated)
	}

	// 强制隐私红线：命中敏感脱敏时 decision.ForwardToHub 必为 false；
	// 非敏感接管通知默认写入 Askify 通知中心与通知记录（关闭 SyncToNoticeCenter 后仅显式白名单转发）。
	if decision.ForwardToHub && b.ctrl != nil {
		b.forwardToHubAsync(ctx, notif, decision, capturedURL, simulated)
	}
	return rec
}

func (b *winNotifyBridge) recordDecisionLocked(
	notif core.WindowsCapturedNotification,
	decision core.WindowsNotifyDecision,
	cfg core.WindowsNotifyBridgeConfig,
	now time.Time,
	simulated bool,
) (bool, WindowsNotifyRecentRecord) {
	b.stats.CapturedTotal++
	deduped := false
	if !decision.TakeOver {
		b.stats.SkippedTotal++
		if decision.SkipReason != "self_app" {
			b.trackDiscoveredAppLocked(notif, false, true)
		}
	} else {
		deduped = b.recordTakeoverStatsLocked(notif, decision, cfg, now, simulated)
	}

	rec := WindowsNotifyRecentRecord{
		ID:         notif.ID,
		AppID:      notif.AppID,
		AppName:    notif.AppName,
		Title:      decision.DisplayTitle,
		Body:       decision.DisplayBody,
		TakenOver:  decision.TakeOver,
		Forwarded:  decision.TakeOver && !deduped && decision.ForwardToHub,
		Redacted:   decision.Redacted,
		Deduped:    deduped,
		SkipReason: decision.SkipReason,
		CapturedAt: now.Format(time.RFC3339),
	}
	b.recent = append([]WindowsNotifyRecentRecord{rec}, b.recent...)
	if len(b.recent) > winNotifyMaxRecent {
		b.recent = b.recent[:winNotifyMaxRecent]
	}
	return deduped, rec
}

func (b *winNotifyBridge) recordTakeoverStatsLocked(
	notif core.WindowsCapturedNotification,
	decision core.WindowsNotifyDecision,
	cfg core.WindowsNotifyBridgeConfig,
	now time.Time,
	simulated bool,
) bool {
	b.trackDiscoveredAppLocked(notif, true, false)
	if decision.Redacted {
		b.stats.RedactedTotal++
	}
	dedupeSec := cfg.EffectiveDedupeWindowSeconds()
	dedupeKey := strings.ToLower(strings.TrimSpace(notif.AppName) + "|" + strings.TrimSpace(decision.DisplayTitle))
	if !simulated && dedupeSec > 0 {
		if lastAt, ok := b.dedupeAt[dedupeKey]; ok && now.Sub(lastAt) < time.Duration(dedupeSec)*time.Second {
			b.stats.DedupedTotal++
			return true
		}
	}
	b.dedupeAt[dedupeKey] = now
	b.stats.TakenOverTotal++
	if decision.ForwardToHub {
		b.stats.ForwardedTotal++
	}
	if len(b.dedupeAt) > 1024 {
		cutoff := now.Add(-15 * time.Minute)
		for k, ts := range b.dedupeAt {
			if ts.Before(cutoff) {
				delete(b.dedupeAt, k)
			}
		}
	}
	return false
}

func (b *winNotifyBridge) trackDiscoveredAppLocked(n core.WindowsCapturedNotification, takenOver, skipped bool) {
	key := strings.ToLower(strings.TrimSpace(n.AppID))
	if key == "" {
		key = strings.ToLower(strings.TrimSpace(n.AppName))
	}
	if key == "" {
		key = strings.ToLower(core.UnidentifiedWinAppName)
	}
	nowStr := b.now().UTC().Format(time.RFC3339)
	app, ok := b.discoveredApps[key]
	if !ok {
		if len(b.discoveredApps) >= winNotifyMaxApps {
			return
		}
		app = &WindowsNotifyDiscoveredApp{
			AppID:   strings.TrimSpace(n.AppID),
			AppName: strings.TrimSpace(n.AppName),
		}
		if app.AppName == "" {
			app.AppName = app.AppID
		}
		if app.AppName == "" {
			app.AppName = core.UnidentifiedWinAppName
		}
		b.discoveredApps[key] = app
	}
	if app.AppName == "" && strings.TrimSpace(n.AppName) != "" {
		app.AppName = strings.TrimSpace(n.AppName)
	}
	app.SeenCount++
	if takenOver {
		app.TakenOverCount++
	}
	if skipped {
		app.SkippedCount++
	}
	app.LastSeenAt = nowStr
}

func (b *winNotifyBridge) forwardToHubAsync(ctx context.Context, notif core.WindowsCapturedNotification, decision core.WindowsNotifyDecision, capturedURL string, simulated bool) {
	targetURL, token, deviceName := b.ctrl.UpstreamTarget()
	if strings.TrimSpace(targetURL) == "" {
		return
	}
	dedupeKey := fmt.Sprintf("win:%s:%s", strings.ToLower(strings.TrimSpace(notif.AppName)), strings.ToLower(strings.TrimSpace(decision.DisplayTitle)))
	if simulated {
		dedupeKey = fmt.Sprintf("win-sim:%d:%d", notif.ID, time.Now().UnixMilli())
	}
	payload := core.CreateNoticeRequest{
		Title:     decision.DisplayTitle,
		Body:      decision.DisplayBody,
		Level:     core.NoticeInfo,
		Project:   strings.TrimSpace(notif.AppName),
		Host:      deviceName,
		Source:    "win-notify:" + strings.TrimSpace(notif.AppName),
		URL:       capturedURL,
		DedupeKey: dedupeKey,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	baseCtx := context.WithoutCancel(ctx)
	go func() {
		sendCtx, cancel := context.WithTimeout(baseCtx, 5*time.Second)
		defer cancel()
		req, reqErr := http.NewRequestWithContext(sendCtx, http.MethodPost, strings.TrimRight(targetURL, "/")+"/api/notices", bytes.NewReader(raw))
		if reqErr != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		client := &http.Client{Timeout: 5 * time.Second}
		resp, doErr := client.Do(req)
		if doErr == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}()
}

// UpstreamTarget 返回当前已连接的中心服务端地址、Token 与本机设备名（供显式转发白名单使用）。
func (c *Controller) UpstreamTarget() (targetURL, token, deviceName string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.targetURL, c.token, c.cfg.Desktop.EffectiveDeviceName()
}

// ShowLocalCapturedNotice 将接管到的 Windows 系统通知以 Askify 自绘置顶浮窗在本地呈现。
// 本机捕获的系统通知仅受本机勿扰/锁屏/弹窗关闭开关约束，不受跨设备远程 Ask 路由归属影响；
// 模拟测试（force=true）直接穿透前台与勿扰限制以便即时查看浮窗与脱敏效果。
func (c *Controller) ShowLocalCapturedNotice(appID, appName, title, body, noticeURL string, notifID uint32, force bool) {
	c.mu.RLock()
	motion := c.cfg.Desktop.EffectiveWindowMotionStyle()
	largeTarget := c.cfg.Desktop.EffectiveLargeWindowTarget()
	c.mu.RUnlock()

	if !force {
		if dndActive, _ := c.DNDStatus(time.Now().UTC()); dndActive {
			return
		}
		if c.IsScreenLocked() {
			return
		}
		if c.PopupMode() == core.PopupModeOff {
			return
		}
	}

	popupEv := PopupEvent{
		Kind:          PopupKindNotice,
		ID:            fmt.Sprintf("win-%d-%d", notifID, time.Now().UnixMilli()),
		Title:         title,
		Body:          body,
		Project:       strings.TrimSpace(appName),
		URL:           strings.TrimSpace(noticeURL),
		SourceAppID:   strings.TrimSpace(appID),
		SourceAppName: strings.TrimSpace(appName),
		Level:         core.NoticeInfo,
		Force:         true,
		MotionStyle:   motion,
		LargeTarget:   largeTarget,
		Platform:      runtime.GOOS,
		CreatedAt:     time.Now().UTC(),
	}
	c.mu.Lock()
	cp := popupEv
	c.latestPopup = &cp
	c.mu.Unlock()

	if c.onPopup != nil {
		c.onPopup(popupEv)
	}
}

func (c *Controller) ensureWinNotifyBridge() *winNotifyBridge {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.winNotify == nil {
		c.winNotify = newWinNotifyBridge(c, c.winNotifyProvider, c.cfg.Desktop.WindowsNotifyBridge)
	}
	return c.winNotify
}

// WindowsNotifyStatus 返回本机 Windows 系统通知接管的当前状态、配置、已发现应用与近期脱敏流水。
func (c *Controller) WindowsNotifyStatus() WindowsNotifyBridgeStatus {
	return c.ensureWinNotifyBridge().Status()
}

// UpdateWindowsNotifyConfig 更新并持久化本机 Windows 通知接管配置（仅落本机 config.json，绝不同步中心服）。
func (c *Controller) UpdateWindowsNotifyConfig(ctx context.Context, next core.WindowsNotifyBridgeConfig) (WindowsNotifyBridgeStatus, error) {
	clean := next.Clone()
	c.mu.Lock()
	c.cfg.Desktop.WindowsNotifyBridge = clean
	c.mu.Unlock()

	if err := c.persistDesktopFields(func(fileCfg *core.Config) {
		fileCfg.Desktop.WindowsNotifyBridge = clean
	}); err != nil {
		return c.WindowsNotifyStatus(), err
	}
	return c.ensureWinNotifyBridge().UpdateConfig(ctx, clean), nil
}

// RequestWindowsNotifyAccess 触发 Windows 通知访问权限申请并刷新状态。
func (c *Controller) RequestWindowsNotifyAccess(ctx context.Context) (WindowsNotifyBridgeStatus, error) {
	return c.ensureWinNotifyBridge().RequestAccess(ctx)
}

// RegisterWindowsNotifyPackage 由桌面端内置一键注册本地 Sparse Package 包身份（需重启进程生效）。
func (c *Controller) RegisterWindowsNotifyPackage(ctx context.Context) (string, WindowsNotifyBridgeStatus, error) {
	return c.ensureWinNotifyBridge().RegisterPackage(ctx)
}

// UnregisterWindowsNotifyPackage 移除本地 Sparse Package 注册并清理旁挂清单。
func (c *Controller) UnregisterWindowsNotifyPackage(ctx context.Context) (WindowsNotifyBridgeStatus, error) {
	return c.ensureWinNotifyBridge().UnregisterPackage(ctx)
}

// OpenWindowsNotifySettings 打开 Windows 系统设置页（notifications 或 developers）。
func (c *Controller) OpenWindowsNotifySettings(target string) error {
	return c.ensureWinNotifyBridge().OpenSettings(target)
}

// ActivateWindowsNotifyApp 尝试激活或切回发出被接管通知的 Windows 来源应用窗口。
func (c *Controller) ActivateWindowsNotifyApp(appID, appName string) error {
	bridge := c.ensureWinNotifyBridge()
	if bridge == nil || bridge.provider == nil {
		return errors.New("当前平台不支持激活 Windows 来源应用")
	}
	activator, ok := bridge.provider.(WindowsNotifyAppActivator)
	if !ok {
		return errors.New("当前平台未实现来源应用窗口激活")
	}
	return activator.ActivateApp(strings.TrimSpace(appID), strings.TrimSpace(appName))
}

// SimulateWindowsNotification 使用当前配置模拟一条 Windows 通知捕获，便于在设置页即时验证白/黑名单与验证码脱敏效果。
func (c *Controller) SimulateWindowsNotification(ctx context.Context, notif core.WindowsCapturedNotification) (WindowsNotifyRecentRecord, WindowsNotifyBridgeStatus) {
	bridge := c.ensureWinNotifyBridge()
	rec := bridge.ProcessCaptured(ctx, notif, true)
	return rec, bridge.Status()
}
