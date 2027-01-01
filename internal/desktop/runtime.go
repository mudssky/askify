package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/adapters/tasksource"
	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/cache"
	"github.com/mudssky/askify/internal/core"
	"github.com/mudssky/askify/internal/server"
	"github.com/mudssky/askify/web"
)

// State 描述桌面客户端当前的连接生命周期状态。
type State string

const (
	StateConnecting State = "connecting"
	StateConnected  State = "connected"
	StateSetup      State = "setup"
	StateError      State = "error"
)

// LocalKind 描述本机模式下的服务端运行形态：内嵌启动或复用已有 askify serve。
type LocalKind string

const (
	LocalKindNone     LocalKind = ""
	LocalKindEmbedded LocalKind = "embedded"
	LocalKindAttached LocalKind = "attached"
)

// Snapshot 是桌面运行时向 UI、托盘与 /_desktop/status 暴露的只读状态快照（绝不包含明文 Token）。
type Snapshot struct {
	Mode                 core.DesktopMode                  `json:"mode"`
	ConfiguredMode       core.DesktopMode                  `json:"configured_mode"`
	DeviceID             string                            `json:"device_id,omitempty"`
	DeviceName           string                            `json:"device_name,omitempty"`
	DNDActive            bool                              `json:"dnd_active"`
	DNDUntil             string                            `json:"dnd_until,omitempty"`
	ScreenLocked         bool                              `json:"screen_locked"`
	IsPopupOwner         bool                              `json:"is_popup_owner"`
	PopupRouting         *core.DesktopPopupRoutingSnapshot `json:"popup_routing,omitempty"`
	LocalKind            LocalKind                         `json:"local_kind,omitempty"`
	State                State                             `json:"state"`
	TargetURL            string                            `json:"target_url,omitempty"`
	RemoteURL            string                            `json:"remote_url,omitempty"`
	ActiveProfile        string                            `json:"active_profile,omitempty"`
	Profiles             []ProfileSummary                  `json:"profiles,omitempty"`
	HasToken             bool                              `json:"has_token"`
	GatewayURL           string                            `json:"gateway_url,omitempty"`
	PendingCount         int                               `json:"pending_count"`
	LastError            string                            `json:"last_error,omitempty"`
	Cache                cache.Stats                       `json:"cache"`
	CacheMaxMB           int                               `json:"cache_max_mb"`
	NotifyEnabled        bool                              `json:"notify_enabled"`
	NoticeChannel        core.DesktopNoticeChannel         `json:"notice_channel"`
	CloseToTray          bool                              `json:"close_to_tray"`
	PopupMode            core.DesktopPopupMode             `json:"popup_mode"`
	AskPopupPosition     core.DesktopPopupPosition         `json:"ask_popup_position"`
	NotifyPopupPosition  core.DesktopPopupPosition         `json:"notify_popup_position"`
	LargeWindowTarget    core.DesktopLargeWindowTarget     `json:"large_window_target"`
	WindowSplitPolicy    core.DesktopWindowSplitPolicy     `json:"window_split_policy"`
	WindowInterruptMode  core.DesktopWindowInterruptMode   `json:"window_interrupt_mode"`
	WindowMotionStyle    core.DesktopWindowMotionStyle     `json:"window_motion_style"`
	Theme                core.DesktopTheme                 `json:"theme"`
	BackgroundMemoryMode core.DesktopBackgroundMemoryMode  `json:"background_memory_mode"`
	IdleReleaseMinutes   int                               `json:"idle_release_minutes"`
	PopupIdleRelease     bool                              `json:"popup_idle_release"`
	MainWindowState      WindowLifecycleState              `json:"main_window_state"`
	PopupWindowState     WindowLifecycleState              `json:"popup_window_state"`
	Platform             string                            `json:"platform,omitempty"`
	Locale               string                            `json:"locale,omitempty"`
	FramelessMain        bool                              `json:"frameless_main,omitempty"`
	MainWindowMaximised  bool                              `json:"main_window_maximised,omitempty"`
	LocalListen          string                            `json:"local_listen"`
	BlobDriver           string                            `json:"blob_driver,omitempty"`
	DesktopVersion       string                            `json:"desktop_version"`
	DesktopSHA256        string                            `json:"desktop_sha256,omitempty"`
	UpdateSource         core.DesktopUpdateSource          `json:"update_source"`
	Update               UpdateState                       `json:"update"`
	AutoStart            AutoStartStatus                   `json:"auto_start"`
}

// PrefsPatch 描述一次桌面端偏好热更新请求（字段均可选）。
type PrefsPatch struct {
	NotifyEnabled        *bool                             `json:"notify_enabled,omitempty"`
	NoticeChannel        *core.DesktopNoticeChannel        `json:"notice_channel,omitempty"`
	CloseToTray          *bool                             `json:"close_to_tray,omitempty"`
	PopupMode            *core.DesktopPopupMode            `json:"popup_mode,omitempty"`
	AskPopupPosition     *core.DesktopPopupPosition        `json:"ask_popup_position,omitempty"`
	NotifyPopupPosition  *core.DesktopPopupPosition        `json:"notify_popup_position,omitempty"`
	LargeWindowTarget    *core.DesktopLargeWindowTarget    `json:"large_window_target,omitempty"`
	WindowSplitPolicy    *core.DesktopWindowSplitPolicy    `json:"window_split_policy,omitempty"`
	WindowInterruptMode  *core.DesktopWindowInterruptMode  `json:"window_interrupt_mode,omitempty"`
	WindowMotionStyle    *core.DesktopWindowMotionStyle    `json:"window_motion_style,omitempty"`
	CacheMaxMB           *int                              `json:"cache_max_mb,omitempty"`
	Theme                *core.DesktopTheme                `json:"theme,omitempty"`
	BackgroundMemoryMode *core.DesktopBackgroundMemoryMode `json:"background_memory_mode,omitempty"`
	IdleReleaseMinutes   *int                              `json:"idle_release_minutes,omitempty"`
	PopupIdleRelease     *bool                             `json:"popup_idle_release,omitempty"`
	UpdateSource         *core.DesktopUpdateSource         `json:"update_source,omitempty"`
}

// DesktopClientEvent 表示桌面壳经本地回环网关 SSE 下发给主窗前端的软导航/控制事件（零 Wails JS 绑定）。
type DesktopClientEvent struct {
	Type        string                        `json:"type"`
	ItemID      string                        `json:"item_id,omitempty"`
	Tab         string                        `json:"tab,omitempty"`
	Maximised   *bool                         `json:"maximised,omitempty"`
	MotionStyle core.DesktopWindowMotionStyle `json:"motion_style,omitempty"`
	Platform    string                        `json:"platform,omitempty"`
	Timestamp   time.Time                     `json:"timestamp"`
}

// NotificationEvent 是需要推送给操作系统原生通知的新事件（待办条目或单向通知）。
type NotificationEvent struct {
	ID       string            `json:"id,omitempty"`
	ItemID   string            `json:"item_id,omitempty"`
	Title    string            `json:"title"`
	Body     string            `json:"body"`
	Project  string            `json:"project,omitempty"`
	Kind     core.ItemKind     `json:"kind,omitempty"`
	Priority core.ItemPriority `json:"priority,omitempty"`
	Level    core.NoticeLevel  `json:"level,omitempty"`
}

// PopupKind 区分桌面置顶浮窗承载的事件类型。
type PopupKind string

const (
	PopupKindItem   PopupKind = "item"
	PopupKindNotice PopupKind = "notice"
	PopupKindTest   PopupKind = "test"
)

// PopupEvent 描述一次桌面自绘置顶弹窗的展示载荷。
type PopupEvent struct {
	Kind          PopupKind                     `json:"kind"`
	ID            string                        `json:"id"`
	ItemID        string                        `json:"item_id,omitempty"`
	ItemKind      core.ItemKind                 `json:"item_kind,omitempty"`
	Title         string                        `json:"title"`
	Body          string                        `json:"body,omitempty"`
	Level         core.NoticeLevel              `json:"level,omitempty"`
	Project       string                        `json:"project,omitempty"`
	Priority      core.ItemPriority             `json:"priority,omitempty"`
	URL           string                        `json:"url,omitempty"`
	SourceAppID   string                        `json:"source_app_id,omitempty"`
	SourceAppName string                        `json:"source_app_name,omitempty"`
	Options       []core.AskOption              `json:"options,omitempty"`
	Force         bool                          `json:"force,omitempty"`
	ToastMode     bool                          `json:"toast_mode,omitempty"`
	ExpandAction  IncomingWindowAction          `json:"expand_action,omitempty"`
	LargeTarget   core.DesktopLargeWindowTarget `json:"large_target,omitempty"`
	MotionStyle   core.DesktopWindowMotionStyle `json:"motion_style,omitempty"`
	Platform      string                        `json:"platform,omitempty"`
	CreatedAt     time.Time                     `json:"created_at"`
}

// Options 配置纯 Go 桌面运行时控制器（零 Wails 依赖）。
type Options struct {
	ConfigPath            string
	DataDir               string
	Version               string
	ModeOverride          string
	ServerOverride        string
	TokenOverride         string
	WebFS                 fs.FS
	OnPendingCount        func(count int)
	OnNotify              func(ev NotificationEvent)
	OnPopup               func(ev PopupEvent)
	OnPopupReady          func(id string, width, height int)
	OnMainReady           func()
	OnDragPopup           func()
	OnOpenMain            func(itemID string)
	OnOpenURL             func(rawURL string) error
	OnMainWindowAction    func(action string) error
	OnDismissPopup        func()
	OnReleaseMemory       func(target string)
	OnMemoryPolicyChanged func()
	OnRequestRestart      func()
	OnStateChange         func(snap Snapshot)
	WinNotifyProvider     WindowsNotifyProvider
}

type embeddedBackend struct {
	baseURL    string
	blobDriver string
	listener   net.Listener
	httpServer *http.Server
	store      *core.Store
	workspaces *workspace.Registry
	stopHub    context.CancelFunc
}

func (e *embeddedBackend) shutdown(ctx context.Context) {
	if e == nil {
		return
	}
	if e.stopHub != nil {
		e.stopHub()
	}
	if e.httpServer != nil {
		_ = e.httpServer.Shutdown(ctx)
	}
	if e.workspaces != nil {
		_ = e.workspaces.Close()
	}
	if e.store != nil {
		_ = e.store.Close()
	}
}

// Controller 统一编排桌面端本地网关、内容寻址磁盘缓存、双模式后端（远端 / 本机）与 SSE 监听器。
type Controller struct {
	cfgPath         string
	dataDir         string
	version         string
	configOverrides map[string]any
	webFS           fs.FS

	onPendingCount        func(int)
	onNotify              func(NotificationEvent)
	onPopup               func(PopupEvent)
	onPopupReady          func(string, int, int)
	onMainReady           func()
	onDragPopup           func()
	onOpenMain            func(string)
	onOpenURL             func(string) error
	onMainWindowAction    func(string) error
	onDismissPopup        func()
	onReleaseMemory       func(string)
	onMemoryPolicyChanged func()
	onRequestRestart      func()
	onStateChange         func(Snapshot)

	cache   *cache.DiskCache
	gateway *gatewayServer
	watcher *eventWatcher

	clientMu       sync.RWMutex
	desktopClients map[chan DesktopClientEvent]struct{}

	mu                   sync.RWMutex
	cfg                  core.Config
	workspacesFromEnv    bool
	mode                 core.DesktopMode
	configuredMode       core.DesktopMode
	localKind            LocalKind
	state                State
	targetURL            string
	token                string
	blobDriver           string
	lastErr              string
	pendingCount         int
	latestPopup          *PopupEvent
	mainWindowState      WindowLifecycleState
	popupWindowState     WindowLifecycleState
	uiLocale             string
	framelessMain        bool
	mainWindowMaximised  bool
	embedded             *embeddedBackend
	started              bool
	closed               bool
	selfExePath          string
	selfSHA256           string
	selfOS               string
	selfArch             string
	minReleaseBytes      int64
	spawnRestart         func(exePath string, args []string) error
	latestRelease        *DesktopReleaseInfo
	updateState          UpdateState
	updateLoopStop       chan struct{}
	githubReleaseAPIURL  string
	screenLockChecker    func() bool
	lastActiveAt         time.Time
	lastActiveReportedAt time.Time
	remoteRouting        *core.DesktopPopupRoutingSnapshot
	heartbeatStop        chan struct{}
	winNotifyProvider    WindowsNotifyProvider
	winNotify            *winNotifyBridge
	autoStartBackend     autoStartBackend
	autoStartState       AutoStartStatus
}

// NewController 创建一个新的桌面运行时控制器实例。
func NewController(opts Options) *Controller {
	cfgPath := strings.TrimSpace(opts.ConfigPath)
	if cfgPath == "" {
		cfgPath = filepath.Join(core.DefaultConfigDir(), "config.json")
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = core.DefaultDataDir()
	}
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "0.1.0-dev"
	}
	overrides := buildDesktopConfigOverrides(opts.ModeOverride, opts.ServerOverride, opts.TokenOverride)
	c := &Controller{
		cfgPath:               cfgPath,
		dataDir:               dataDir,
		version:               ver,
		configOverrides:       overrides,
		webFS:                 opts.WebFS,
		onPendingCount:        opts.OnPendingCount,
		onNotify:              opts.OnNotify,
		onPopup:               opts.OnPopup,
		onPopupReady:          opts.OnPopupReady,
		onMainReady:           opts.OnMainReady,
		onDragPopup:           opts.OnDragPopup,
		onOpenMain:            opts.OnOpenMain,
		onOpenURL:             opts.OnOpenURL,
		onMainWindowAction:    opts.OnMainWindowAction,
		onDismissPopup:        opts.OnDismissPopup,
		onReleaseMemory:       opts.OnReleaseMemory,
		onMemoryPolicyChanged: opts.OnMemoryPolicyChanged,
		onRequestRestart:      opts.OnRequestRestart,
		onStateChange:         opts.OnStateChange,
		winNotifyProvider:     opts.WinNotifyProvider,
		desktopClients:        make(map[chan DesktopClientEvent]struct{}),
		mainWindowState:       WindowStateActive,
		popupWindowState:      WindowStateReleased,
		uiLocale:              DetectSystemLocale(),
		state:                 StateConnecting,
	}
	c.initSelfBinaryInfo()
	c.autoStartBackend = defaultAutoStartBackend()
	c.RefreshAutoStart()
	return c
}

// Start 加载配置、初始化内容寻址磁盘缓存、启动本地回环网关并按配置连接远端或本机后端。
func (c *Controller) Start(ctx context.Context) error {
	c.mu.Lock()
	if c.started {
		c.mu.Unlock()
		return nil
	}
	c.started = true
	c.mu.Unlock()

	loadRes, err := core.LoadConfigWithOptions(core.ConfigLoadOptions{
		GlobalPath: c.cfgPath,
		Getenv:     os.Getenv,
		Overrides:  c.configOverrides,
	})
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	cfg := loadRes.Config

	cacheDir := cfg.Desktop.EffectiveCacheDir()
	diskCache, err := cache.NewDiskCache(cacheDir, cfg.Desktop.CacheMaxBytes())
	if err != nil {
		return fmt.Errorf("init disk cache (%s): %w", cacheDir, err)
	}

	c.mu.Lock()
	c.cfg = cfg
	c.workspacesFromEnv = loadRes.KeyOrigin("workspaces") == core.ConfigSourceEnv
	c.configuredMode = cfg.Desktop.Mode
	c.cache = diskCache
	identityGenerated := c.ensureDeviceIdentityLocked()
	devID := c.cfg.Desktop.DeviceID
	devName := c.cfg.Desktop.DeviceName
	winBridge := newWinNotifyBridge(c, c.winNotifyProvider, cfg.Desktop.WindowsNotifyBridge)
	c.winNotify = winBridge
	c.mu.Unlock()

	if identityGenerated {
		_ = c.persistDesktopFields(func(fileCfg *core.Config) {
			if strings.TrimSpace(fileCfg.Desktop.DeviceID) == "" {
				fileCfg.Desktop.DeviceID = devID
			}
			if strings.TrimSpace(fileCfg.Desktop.DeviceName) == "" {
				fileCfg.Desktop.DeviceName = devName
			}
		})
	}

	c.watcher = newEventWatcher(
		c.handleWatcherPendingCount,
		c.handleWatcherItemCreated,
		c.handleWatcherNotice,
		c.handleWatcherDesktopRouting,
		c.handleWatcherLocale,
	)

	gw, err := newGatewayServer(c)
	if err != nil {
		return fmt.Errorf("start local desktop gateway: %w", err)
	}
	c.mu.Lock()
	c.gateway = gw
	c.mu.Unlock()

	// 按配置模式决定初始后端：
	// - local: 直接走本机复用/内嵌控制面；
	// - remote: 连接配置的远端地址，未配置或失败时停留在 setup 页；
	// - auto: 若已配置远端地址则优先连远端（连不上停在 setup 页避免静默分叉出空本机库），否则自动启动本机模式。
	switch cfg.Desktop.Mode {
	case core.DesktopModeLocal:
		if err := c.connectLocal(ctx, false); err != nil {
			c.setErrorState(core.DesktopModeLocal, err.Error())
		}
	case core.DesktopModeRemote:
		if strings.TrimSpace(cfg.Server) == "" {
			c.setSetupState(core.DesktopModeRemote, "尚未配置远端服务地址，请填写地址与 Token 或切换本机模式")
		} else if err := c.connectRemote(ctx, cfg.Server, cfg.Token, false); err != nil {
			c.setSetupState(core.DesktopModeRemote, err.Error())
		}
	default: // auto
		if strings.TrimSpace(cfg.Server) != "" {
			if err := c.connectRemote(ctx, cfg.Server, cfg.Token, false); err != nil {
				c.setSetupState(core.DesktopModeRemote, err.Error())
			}
		} else {
			if err := c.connectLocal(ctx, false); err != nil {
				c.setErrorState(core.DesktopModeLocal, err.Error())
			}
		}
	}

	c.startAutoUpdateLoop()
	c.startHeartbeatLoop()
	c.syncAutoStartPathIfEnabled()
	winBridge.Start(ctx)
	return nil
}

// Shutdown 优雅停止 SSE 监听、本地网关以及可能运行中的内嵌本机服务端。
func (c *Controller) Shutdown(ctx context.Context) error {
	c.stopHeartbeatLoop()
	c.stopAutoUpdateLoop()
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	watcher := c.watcher
	gw := c.gateway
	emb := c.embedded
	winBridge := c.winNotify
	c.embedded = nil
	c.mu.Unlock()

	if winBridge != nil {
		winBridge.Stop()
	}

	if watcher != nil {
		watcher.Stop()
	}
	if gw != nil {
		_ = gw.shutdown(ctx)
	}
	if emb != nil {
		emb.shutdown(ctx)
	}
	return nil
}

// GatewayURL 返回本地回环网关根地址（例如 http://127.0.0.1:54321）。
func (c *Controller) GatewayURL() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.gateway == nil {
		return ""
	}
	return c.gateway.baseURL
}

// InitialURL 返回桌面窗口首次打开时应加载的页面地址（已连接进主工作台，否则进 /_desktop/setup）。
func (c *Controller) InitialURL() string {
	base := c.GatewayURL()
	if base == "" {
		return ""
	}
	c.mu.RLock()
	st := c.state
	c.mu.RUnlock()
	if st == StateConnected {
		return base + "/"
	}
	return base + "/_desktop/setup"
}

// SetupURL 返回内置连接与缓存配置页地址。
func (c *Controller) SetupURL() string {
	base := c.GatewayURL()
	if base == "" {
		return ""
	}
	return base + "/_desktop/setup"
}

// CloseToTray 返回当前是否启用关闭主窗口后驻留系统托盘。
func (c *Controller) CloseToTray() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveCloseToTray()
}

// NotifyEnabled 返回当前是否启用操作系统原生通知。
func (c *Controller) NotifyEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveNotifyEnabled()
}

// NoticeChannel 返回当前单向通知的桌面提醒载体（native / custom / both / off，不影响 Ask 提问弹窗）。
func (c *Controller) NoticeChannel() core.DesktopNoticeChannel {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveNoticeChannel()
}

// PopupMode 返回桌面置顶自绘弹窗的触发策略（background / always / off）。
func (c *Controller) PopupMode() core.DesktopPopupMode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectivePopupMode()
}

// AskPopupPosition 返回提问与待审条目置顶浮窗的屏幕区域。
func (c *Controller) AskPopupPosition() core.DesktopPopupPosition {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveAskPopupPosition()
}

// NotifyPopupPosition 返回单向通知置顶浮窗的屏幕区域。
func (c *Controller) NotifyPopupPosition() core.DesktopPopupPosition {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveNotifyPopupPosition()
}

// LargeWindowTarget 返回需要大画布查看待办时的打开载体（desktop_max / desktop_normal / browser）。
func (c *Controller) LargeWindowTarget() core.DesktopLargeWindowTarget {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveLargeWindowTarget()
}

// WindowSplitPolicy 返回大小窗分流策略（smart / always_large / always_small）。
func (c *Controller) WindowSplitPolicy() core.DesktopWindowSplitPolicy {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveWindowSplitPolicy()
}

// WindowInterruptMode 返回新待办打断方式（direct / toast_first / urgent_only）。
func (c *Controller) WindowInterruptMode() core.DesktopWindowInterruptMode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveWindowInterruptMode()
}

// WindowMotionStyle 返回窗口入场动效风格（tray / center / none）。
func (c *Controller) WindowMotionStyle() core.DesktopWindowMotionStyle {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveWindowMotionStyle()
}

// BuildItemBrowserURL 构造在系统默认浏览器中直达指定条目的 Web 链接（优先真实服务端地址，否则回退本地网关）。
func (c *Controller) BuildItemBrowserURL(itemID string) string {
	c.mu.RLock()
	base := strings.TrimRight(strings.TrimSpace(c.targetURL), "/")
	if base == "" && c.gateway != nil {
		base = strings.TrimRight(strings.TrimSpace(c.gateway.baseURL), "/")
	}
	c.mu.RUnlock()
	if base == "" {
		return ""
	}
	trimmedID := strings.TrimSpace(itemID)
	if trimmedID == "" {
		return base + "/"
	}
	return base + "/?item=" + url.QueryEscape(trimmedID)
}

// Locale 返回桌面端当前生效的 UI 语言（优先服务端用户偏好，兜底系统语言）。
func (c *Controller) Locale() string {
	c.mu.RLock()
	loc := strings.TrimSpace(c.uiLocale)
	c.mu.RUnlock()
	if loc == "" {
		return DetectSystemLocale()
	}
	return NormalizeLocale(loc)
}

func (c *Controller) handleWatcherLocale(locale string) {
	norm := NormalizeLocale(locale)
	c.mu.Lock()
	changed := c.uiLocale != norm
	c.uiLocale = norm
	c.mu.Unlock()
	if changed {
		c.emitStateChange()
	}
}

// Theme 返回最近同步的有效皮肤（sheet / sepia / darkroom），用于原生窗体底色对齐防白屏。
func (c *Controller) Theme() core.DesktopTheme {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveTheme()
}

// BackgroundMemoryMode 返回主窗关闭到托盘后的后台内存策略（默认 keep 不释放）。
func (c *Controller) BackgroundMemoryMode() core.DesktopBackgroundMemoryMode {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveBackgroundMemoryMode()
}

// IdleReleaseMinutes 返回 idle 模式的闲置释放分钟数。
func (c *Controller) IdleReleaseMinutes() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectiveIdleReleaseMinutes()
}

// PopupIdleRelease 返回置顶弹窗隐藏后是否自动闲置销毁（idle / aggressive 默认开启，keep 默认关闭）。
func (c *Controller) PopupIdleRelease() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg.Desktop.EffectivePopupIdleRelease()
}

// PopupReleaseDelay 返回置顶弹窗隐藏后的自动回收等待时长；返回 0 表示不自动销毁。
// aggressive 模式缩短至 30 秒，既避开连续推送抖动，又能尽快协同主窗释放共享 WebView2 底座。
func (c *Controller) PopupReleaseDelay() time.Duration {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.cfg.Desktop.EffectivePopupIdleRelease() {
		return 0
	}
	if c.cfg.Desktop.EffectiveBackgroundMemoryMode() == core.BackgroundMemoryAggressive {
		return time.Duration(core.DefaultPopupAggressiveReleaseSeconds) * time.Second
	}
	return time.Duration(core.DefaultPopupIdleReleaseMinutes) * time.Minute
}

// SetMainWindowState 更新主窗当前 WebView 生命周期状态（供状态面板与托盘展示）。
func (c *Controller) SetMainWindowState(st WindowLifecycleState) {
	c.mu.Lock()
	changed := c.mainWindowState != st
	c.mainWindowState = st
	c.mu.Unlock()
	if changed {
		c.emitStateChange()
	}
}

// SetPopupWindowState 更新置顶弹窗当前 WebView 生命周期状态。
func (c *Controller) SetPopupWindowState(st WindowLifecycleState) {
	c.mu.Lock()
	changed := c.popupWindowState != st
	c.popupWindowState = st
	c.mu.Unlock()
	if changed {
		c.emitStateChange()
	}
}

// SubscribeDesktopEvents 订阅桌面本地控制 SSE 事件流（用于软导航与防整页重载）。
func (c *Controller) SubscribeDesktopEvents() (chan DesktopClientEvent, func()) {
	ch := make(chan DesktopClientEvent, 16)
	c.clientMu.Lock()
	if c.desktopClients == nil {
		c.desktopClients = make(map[chan DesktopClientEvent]struct{})
	}
	c.desktopClients[ch] = struct{}{}
	c.clientMu.Unlock()

	unsub := func() {
		c.clientMu.Lock()
		if _, ok := c.desktopClients[ch]; ok {
			delete(c.desktopClients, ch)
			close(ch)
		}
		c.clientMu.Unlock()
	}
	return ch, unsub
}

// HasActiveDesktopClients 返回当前是否已有活跃的前端订阅着 /_desktop/api/events。
func (c *Controller) HasActiveDesktopClients() bool {
	c.clientMu.RLock()
	defer c.clientMu.RUnlock()
	return len(c.desktopClients) > 0
}

// PublishDesktopEvent 向所有已连接的本地桌面前端广播控制事件，返回成功投递数。
func (c *Controller) PublishDesktopEvent(ev DesktopClientEvent) int {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	c.clientMu.RLock()
	defer c.clientMu.RUnlock()
	delivered := 0
	for ch := range c.desktopClients {
		select {
		case ch <- ev:
			delivered++
		default:
		}
	}
	return delivered
}

// LatestPopup 返回最近一次桌面弹窗载荷的副本（尚无弹窗时返回 nil）。
func (c *Controller) LatestPopup() *PopupEvent {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.latestPopup == nil {
		return nil
	}
	cp := *c.latestPopup
	if len(cp.Options) > 0 {
		cp.Options = append([]core.AskOption(nil), cp.Options...)
	}
	return &cp
}

// TriggerTestPopup 构造并立刻触发一条强制展示的桌面测试弹窗（不受 background/off 策略限制）。
// kind 支持 "ask" / "item"（模拟单选快答卡片，按提问弹窗位置弹出）或 "notify" / ""（单向通知卡片，按通知弹窗位置弹出）。
func (c *Controller) TriggerTestPopup(kind ...string) PopupEvent {
	now := time.Now().UTC()
	target := ""
	if len(kind) > 0 {
		target = strings.ToLower(strings.TrimSpace(kind[0]))
	}
	var ev PopupEvent
	switch target {
	case "toast":
		c.mu.RLock()
		largeTarget := c.cfg.Desktop.EffectiveLargeWindowTarget()
		c.mu.RUnlock()
		expand := WindowActionOpenMain
		if largeTarget == core.LargeWindowBrowser {
			expand = WindowActionOpenBrowser
		}
		ev = PopupEvent{
			Kind:         PopupKindTest,
			ID:           fmt.Sprintf("test-toast-%d", now.UnixMilli()),
			ItemKind:     core.KindAsk,
			Title:        "托盘轻通知试演 · 零打断提醒",
			Body:         "新待办到达时先在托盘角浮现此轻通知；点击右侧按钮即按你的大窗载体配置展开处理。",
			Project:      "desktop-test",
			Priority:     core.PriorityNormal,
			Force:        true,
			ToastMode:    true,
			ExpandAction: expand,
			CreatedAt:    now,
		}
	case "ask", "item":
		ev = PopupEvent{
			Kind:     PopupKindTest,
			ID:       fmt.Sprintf("test-ask-%d", now.UnixMilli()),
			ItemKind: core.KindAsk,
			Title:    "桌面提问弹窗测试 · 快捷回复预览",
			Body:     "本条为本地模拟提问卡片（不写入队列），可直接点选下方选项或按数字键 1–3 验证位置与音效。",
			Project:  "desktop-test",
			Priority: core.PriorityHigh,
			Options: []core.AskOption{
				{Key: "ok", Label: "位置与音效刚刚好", Recommended: true},
				{Key: "move", Label: "我再微调一下位置"},
				{Key: "dismiss", Label: "关闭预览"},
			},
			Force:     true,
			CreatedAt: now,
		}
	default:
		ev = PopupEvent{
			Kind:      PopupKindTest,
			ID:        fmt.Sprintf("test-notify-%d", now.UnixMilli()),
			Title:     "askify 桌面通知弹窗测试",
			Body:      "置顶浮窗与提示音工作正常！主窗后台或失焦时，askify notify 单向消息将在此位置快速弹出。",
			Level:     core.NoticeSuccess,
			Project:   "desktop",
			Force:     true,
			CreatedAt: now,
		}
	}
	c.mu.Lock()
	ev.MotionStyle = c.cfg.Desktop.EffectiveWindowMotionStyle()
	ev.LargeTarget = c.cfg.Desktop.EffectiveLargeWindowTarget()
	ev.Platform = runtime.GOOS
	cp := ev
	if len(cp.Options) > 0 {
		cp.Options = append([]core.AskOption(nil), cp.Options...)
	}
	c.latestPopup = &cp
	c.mu.Unlock()
	if c.onPopup != nil {
		c.onPopup(ev)
	}
	return ev
}

// ErrInvalidExternalURL 表示外部链接未通过 http/https 安全协议校验。
var ErrInvalidExternalURL = errors.New("invalid external url")

// OpenItemPopup 应用户显式请求，将指定条目（通常是待审 Ask）强制以居中置顶弹窗重新打开，
// 便于重启后或从主窗切回小窗模式继续作答。
func (c *Controller) OpenItemPopup(
	itemID, title, project string,
	itemKind core.ItemKind,
	priority core.ItemPriority,
) PopupEvent {
	id := strings.TrimSpace(itemID)
	if itemKind == "" {
		itemKind = core.KindAsk
	}
	c.mu.Lock()
	ev := PopupEvent{
		Kind:        PopupKindItem,
		ID:          id,
		ItemID:      id,
		ItemKind:    itemKind,
		Title:       strings.TrimSpace(title),
		Project:     strings.TrimSpace(project),
		Priority:    priority,
		Force:       true,
		LargeTarget: c.cfg.Desktop.EffectiveLargeWindowTarget(),
		MotionStyle: c.cfg.Desktop.EffectiveWindowMotionStyle(),
		Platform:    runtime.GOOS,
		CreatedAt:   time.Now().UTC(),
	}
	cp := ev
	c.latestPopup = &cp
	c.mu.Unlock()
	if c.onPopup != nil {
		c.onPopup(ev)
	}
	return ev
}

// OpenNextPendingPopup 查询当前待审队列并优先弹出第一条待审 Ask（若无 Ask 则弹出首条待审项），
// 供托盘「弹窗处理待办」在重启后或隐藏主窗时一键唤起居中弹窗。
func (c *Controller) OpenNextPendingPopup(ctx context.Context) (PopupEvent, bool, error) {
	c.mu.RLock()
	targetURL := strings.TrimRight(strings.TrimSpace(c.targetURL), "/")
	token := strings.TrimSpace(c.token)
	state := c.state
	c.mu.RUnlock()

	if state != StateConnected || targetURL == "" {
		return PopupEvent{}, false, errors.New("desktop controller is not connected")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/items?status=pending", nil)
	if err != nil {
		return PopupEvent{}, false, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return PopupEvent{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return PopupEvent{}, false, fmt.Errorf("list pending items status %d", resp.StatusCode)
	}
	var payload struct {
		Items []*core.Item `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return PopupEvent{}, false, err
	}
	if len(payload.Items) == 0 {
		return PopupEvent{}, false, nil
	}
	chosen := payload.Items[0]
	for _, it := range payload.Items {
		if it != nil && it.Kind == core.KindAsk {
			chosen = it
			break
		}
	}
	if chosen == nil || strings.TrimSpace(chosen.ID) == "" {
		return PopupEvent{}, false, nil
	}
	if c.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly {
		if target := c.BuildItemBrowserURL(chosen.ID); target != "" {
			if err := c.RequestOpenURL(target); err == nil {
				return buildItemPopupEvent(chosen), true, nil
			}
		}
	}
	ev := c.OpenItemPopup(chosen.ID, chosen.Title, chosen.Project, chosen.Kind, chosen.Priority)
	return ev, true, nil
}

// RequestOpenMain 请求宿主外壳唤起并聚焦主工作台窗口，可选定位到指定条目 ID。
func (c *Controller) RequestOpenMain(itemID string) {
	if c.onOpenMain != nil {
		c.onOpenMain(strings.TrimSpace(itemID))
	}
}

// RequestOpenURL 校验并请求宿主外壳使用系统默认浏览器打开外部 http/https 链接。
func (c *Controller) RequestOpenURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if err := core.ValidateURLRef(trimmed); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidExternalURL, err)
	}
	if c.onOpenURL == nil {
		return errors.New("desktop browser opener is not configured")
	}
	return c.onOpenURL(trimmed)
}

// RequestDismissPopup 请求宿主外壳隐藏当前自绘浮窗。
func (c *Controller) RequestDismissPopup() {
	if c.onDismissPopup != nil {
		c.onDismissPopup()
	}
}

// RequestPopupReady 在自绘浮窗前端完成首帧渲染（并可选实测整组最大题目理想宽高）后，
// 通知宿主外壳调整尺寸、重新定位并执行 Show()，兼顾无黑屏闪烁与自适应防截断。
func (c *Controller) RequestPopupReady(id string, width, height int) {
	if c.onPopupReady != nil {
		c.onPopupReady(strings.TrimSpace(id), width, height)
	}
}

// RequestMainReady 在主窗前端完成首帧渲染后通知宿主外壳执行 Show()，消除打开瞬间白屏。
func (c *Controller) RequestMainReady() {
	if c.onMainReady != nil {
		c.onMainReady()
	}
}

// RequestReleaseMemory 触发宿主释放指定后台/闲置 WebView（target: all | main | popup），并归还 Go 空闲内存给操作系统。
func (c *Controller) RequestReleaseMemory(target string) {
	t := strings.ToLower(strings.TrimSpace(target))
	if t == "" {
		t = "all"
	}
	if c.onReleaseMemory != nil {
		c.onReleaseMemory(t)
	}
	debug.FreeOSMemory()
}

// RequestDragPopup 触发宿主外壳对当前无边框置顶浮窗发起原生窗口拖动。
func (c *Controller) RequestDragPopup() {
	if c.onDragPopup != nil {
		c.onDragPopup()
	}
}

// SetFramelessMain 记录当前桌面宿主是否以无边框融合顶栏模式运行主窗口。
func (c *Controller) SetFramelessMain(frameless bool) {
	c.mu.Lock()
	c.framelessMain = frameless
	c.mu.Unlock()
}

// SetMainWindowMaximised 更新主窗口最大化状态，并在状态变化时通过桌面 SSE 广播给前端同步按钮图标。
func (c *Controller) SetMainWindowMaximised(maximised bool) {
	c.mu.Lock()
	changed := c.mainWindowMaximised != maximised
	c.mainWindowMaximised = maximised
	c.mu.Unlock()
	if changed {
		v := maximised
		c.PublishDesktopEvent(DesktopClientEvent{
			Type:      "desktop.window_state",
			Maximised: &v,
		})
	}
}

// RequestMainWindowAction 执行前端顶栏发起的主窗口控制动作（minimise / toggle_maximise / close / drag / reload / rebuild）。
func (c *Controller) RequestMainWindowAction(action string) error {
	act := strings.ToLower(strings.TrimSpace(action))
	switch act {
	case "minimise", "toggle_maximise", "close", "drag", "reload", "rebuild",
		"resize:n-resize", "resize:ne-resize", "resize:e-resize", "resize:se-resize",
		"resize:s-resize", "resize:sw-resize", "resize:w-resize", "resize:nw-resize":
	default:
		return fmt.Errorf("unsupported main window action: %s", action)
	}
	if c.onMainWindowAction == nil {
		return nil
	}
	return c.onMainWindowAction(act)
}

// Snapshot 返回当前桌面运行时的只读状态快照。
func (c *Controller) Snapshot() Snapshot {
	now := time.Now().UTC()
	locked := c.IsScreenLocked()

	c.mu.RLock()
	gwURL := ""
	if c.gateway != nil {
		gwURL = c.gateway.baseURL
	}
	diskCache := c.cache
	mainSt := c.mainWindowState
	if mainSt == "" {
		mainSt = WindowStateActive
	}
	popupSt := c.popupWindowState
	if popupSt == "" {
		popupSt = WindowStateReleased
	}
	dndActive := c.cfg.Desktop.EffectiveDNDActive(now)
	dndUntil := ""
	if dndActive {
		dndUntil = strings.TrimSpace(c.cfg.Desktop.DNDUntil)
	}
	var routingCopy *core.DesktopPopupRoutingSnapshot
	if c.remoteRouting != nil {
		cp := *c.remoteRouting
		cp.Devices = append([]core.DesktopDeviceInfo(nil), c.remoteRouting.Devices...)
		routingCopy = &cp
	}
	selfID := strings.TrimSpace(c.cfg.Desktop.DeviceID)
	decision := EvaluatePopupDecision(PopupDecisionInput{
		Force:        false,
		Mode:         c.mode,
		SelfDeviceID: selfID,
		DNDActive:    dndActive,
		ScreenLocked: locked,
		Routing:      routingCopy,
	})
	activeProfile, profileSummaries := c.profileSummariesLocked()
	snap := Snapshot{
		Mode:                 c.mode,
		ConfiguredMode:       c.configuredMode,
		DeviceID:             selfID,
		DeviceName:           c.cfg.Desktop.EffectiveDeviceName(),
		DNDActive:            dndActive,
		DNDUntil:             dndUntil,
		ScreenLocked:         locked,
		IsPopupOwner:         decision.Allow,
		PopupRouting:         routingCopy,
		LocalKind:            c.localKind,
		State:                c.state,
		TargetURL:            c.targetURL,
		RemoteURL:            strings.TrimSpace(c.cfg.Server),
		ActiveProfile:        activeProfile,
		Profiles:             profileSummaries,
		HasToken:             strings.TrimSpace(c.cfg.Token) != "" || strings.TrimSpace(c.token) != "",
		GatewayURL:           gwURL,
		PendingCount:         c.pendingCount,
		LastError:            c.lastErr,
		CacheMaxMB:           c.cfg.Desktop.EffectiveCacheMaxMB(),
		NotifyEnabled:        c.cfg.Desktop.EffectiveNotifyEnabled(),
		NoticeChannel:        c.cfg.Desktop.EffectiveNoticeChannel(),
		CloseToTray:          c.cfg.Desktop.EffectiveCloseToTray(),
		PopupMode:            c.cfg.Desktop.EffectivePopupMode(),
		AskPopupPosition:     c.cfg.Desktop.EffectiveAskPopupPosition(),
		NotifyPopupPosition:  c.cfg.Desktop.EffectiveNotifyPopupPosition(),
		LargeWindowTarget:    c.cfg.Desktop.EffectiveLargeWindowTarget(),
		WindowSplitPolicy:    c.cfg.Desktop.EffectiveWindowSplitPolicy(),
		WindowInterruptMode:  c.cfg.Desktop.EffectiveWindowInterruptMode(),
		WindowMotionStyle:    c.cfg.Desktop.EffectiveWindowMotionStyle(),
		Theme:                c.cfg.Desktop.EffectiveTheme(),
		BackgroundMemoryMode: c.cfg.Desktop.EffectiveBackgroundMemoryMode(),
		IdleReleaseMinutes:   c.cfg.Desktop.EffectiveIdleReleaseMinutes(),
		PopupIdleRelease:     c.cfg.Desktop.EffectivePopupIdleRelease(),
		MainWindowState:      mainSt,
		PopupWindowState:     popupSt,
		Platform:             runtime.GOOS,
		Locale:               NormalizeLocale(c.uiLocale),
		FramelessMain:        c.framelessMain,
		MainWindowMaximised:  c.mainWindowMaximised,
		LocalListen:          c.cfg.Desktop.EffectiveLocalListen(),
		BlobDriver:           c.blobDriver,
		DesktopVersion:       c.version,
		DesktopSHA256:        c.selfSHA256,
		UpdateSource:         c.cfg.Desktop.EffectiveUpdateSource(),
		Update:               c.updateState,
		AutoStart:            c.autoStartState,
	}
	c.mu.RUnlock()

	if diskCache != nil {
		snap.Cache = diskCache.Stats()
	}
	return snap
}

// CacheStats 返回当前磁盘缓存实时统计。
func (c *Controller) CacheStats() cache.Stats {
	c.mu.RLock()
	diskCache := c.cache
	c.mu.RUnlock()
	if diskCache == nil {
		return cache.Stats{}
	}
	return diskCache.Stats()
}

// ClearCache 清空全部未活跃的本地磁盘缓存条目。
func (c *Controller) ClearCache() error {
	c.mu.RLock()
	diskCache := c.cache
	c.mu.RUnlock()
	if diskCache == nil {
		return nil
	}
	if err := diskCache.Clear(); err != nil {
		return err
	}
	c.emitStateChange()
	return nil
}

// SwitchToRemote 验证并热切换到指定的远端服务端地址与 Token。
// 当 keepExistingToken 为真且 rawToken 为空、且地址与已保存配置一致时，自动沿用原 Token。
func (c *Controller) SwitchToRemote(ctx context.Context, rawURL, rawToken string, saveConfig bool) error {
	normURL, err := normalizeBaseURL(rawURL)
	if err != nil {
		return err
	}
	tok := strings.TrimSpace(rawToken)
	if tok == "" {
		c.mu.RLock()
		savedURL, _ := normalizeBaseURL(c.cfg.Server)
		if savedURL == normURL && strings.TrimSpace(c.cfg.Token) != "" {
			tok = strings.TrimSpace(c.cfg.Token)
		}
		c.mu.RUnlock()
	}
	return c.connectRemote(ctx, normURL, tok, saveConfig)
}

// SwitchToLocal 热切换到本机模式（若已有 askify serve 则复用，否则启动进程内控制面）。
func (c *Controller) SwitchToLocal(ctx context.Context, saveConfig bool) error {
	return c.connectLocal(ctx, saveConfig)
}

// UpdatePrefs 更新桌面端偏好（原生通知 / 关闭驻留托盘 / 弹窗策略与双区域定位 / 本地缓存上限）并持久化到 config.json。
func (c *Controller) UpdatePrefs(patch PrefsPatch) error {
	if patch.PopupMode != nil {
		m := core.DesktopPopupMode(strings.ToLower(strings.TrimSpace(string(*patch.PopupMode))))
		if !m.IsValid() {
			return fmt.Errorf("无效的 popup_mode: %q（可选 background | always | off）", *patch.PopupMode)
		}
		patch.PopupMode = &m
	}
	if patch.AskPopupPosition != nil {
		p := core.DesktopPopupPosition(strings.ToLower(strings.TrimSpace(string(*patch.AskPopupPosition))))
		if !p.IsValid() {
			return fmt.Errorf("无效的 ask_popup_position: %q", *patch.AskPopupPosition)
		}
		patch.AskPopupPosition = &p
	}
	if patch.NotifyPopupPosition != nil {
		p := core.DesktopPopupPosition(strings.ToLower(strings.TrimSpace(string(*patch.NotifyPopupPosition))))
		if !p.IsValid() {
			return fmt.Errorf("无效的 notify_popup_position: %q", *patch.NotifyPopupPosition)
		}
		patch.NotifyPopupPosition = &p
	}
	if patch.LargeWindowTarget != nil {
		v := core.DesktopLargeWindowTarget(strings.ToLower(strings.TrimSpace(string(*patch.LargeWindowTarget))))
		if !v.IsValid() {
			return fmt.Errorf("无效的 large_window_target: %q（可选 desktop_max | desktop_normal | browser）", *patch.LargeWindowTarget)
		}
		patch.LargeWindowTarget = &v
	}
	if patch.WindowSplitPolicy != nil {
		v := core.DesktopWindowSplitPolicy(strings.ToLower(strings.TrimSpace(string(*patch.WindowSplitPolicy))))
		if !v.IsValid() {
			return fmt.Errorf("无效的 window_split_policy: %q（可选 smart | always_large | always_small）", *patch.WindowSplitPolicy)
		}
		patch.WindowSplitPolicy = &v
	}
	if patch.WindowInterruptMode != nil {
		v := core.DesktopWindowInterruptMode(strings.ToLower(strings.TrimSpace(string(*patch.WindowInterruptMode))))
		if !v.IsValid() {
			return fmt.Errorf("无效的 window_interrupt_mode: %q（可选 direct | toast_first | urgent_only）", *patch.WindowInterruptMode)
		}
		patch.WindowInterruptMode = &v
	}
	if patch.WindowMotionStyle != nil {
		v := core.DesktopWindowMotionStyle(strings.ToLower(strings.TrimSpace(string(*patch.WindowMotionStyle))))
		if !v.IsValid() {
			return fmt.Errorf("无效的 window_motion_style: %q（可选 tray | center | none）", *patch.WindowMotionStyle)
		}
		patch.WindowMotionStyle = &v
	}
	if patch.CacheMaxMB != nil {
		mb := *patch.CacheMaxMB
		if mb < core.MinDesktopCacheMaxMB || mb > core.MaxDesktopCacheMaxMB {
			return fmt.Errorf("无效的 cache_max_mb: %d（范围 %d–%d MB）", mb, core.MinDesktopCacheMaxMB, core.MaxDesktopCacheMaxMB)
		}
	}
	if patch.Theme != nil {
		t := core.DesktopTheme(strings.ToLower(strings.TrimSpace(string(*patch.Theme))))
		if !t.IsValid() {
			return fmt.Errorf("无效的 theme: %q（可选 sheet | sepia | darkroom）", *patch.Theme)
		}
		patch.Theme = &t
	}
	if patch.BackgroundMemoryMode != nil {
		m := core.DesktopBackgroundMemoryMode(strings.ToLower(strings.TrimSpace(string(*patch.BackgroundMemoryMode))))
		if !m.IsValid() {
			return fmt.Errorf("无效的 background_memory_mode: %q（可选 keep | idle | aggressive | browser_only）", *patch.BackgroundMemoryMode)
		}
		patch.BackgroundMemoryMode = &m
	}
	if patch.NoticeChannel != nil {
		ch := core.DesktopNoticeChannel(strings.ToLower(strings.TrimSpace(string(*patch.NoticeChannel))))
		if !ch.IsValid() {
			return fmt.Errorf("无效的 notice_channel: %q（可选 native | custom | both | off）", *patch.NoticeChannel)
		}
		patch.NoticeChannel = &ch
	}
	if patch.IdleReleaseMinutes != nil {
		mins := *patch.IdleReleaseMinutes
		if mins < core.MinDesktopIdleReleaseMins || mins > core.MaxDesktopIdleReleaseMins {
			return fmt.Errorf("无效的 idle_release_minutes: %d（范围 %d–%d 分钟）", mins, core.MinDesktopIdleReleaseMins, core.MaxDesktopIdleReleaseMins)
		}
	}
	if patch.UpdateSource != nil {
		src := core.DesktopUpdateSource(strings.ToLower(strings.TrimSpace(string(*patch.UpdateSource))))
		if !src.IsValid() {
			return fmt.Errorf("无效的 update_source: %q（可选 auto | github | server）", *patch.UpdateSource)
		}
		patch.UpdateSource = &src
	}

	memoryPolicyChanged := patch.BackgroundMemoryMode != nil ||
		patch.IdleReleaseMinutes != nil ||
		patch.PopupIdleRelease != nil

	c.mu.Lock()
	if patch.NotifyEnabled != nil {
		v := *patch.NotifyEnabled
		c.cfg.Desktop.NotifyEnabled = &v
	}
	if patch.NoticeChannel != nil {
		c.cfg.Desktop.NoticeChannel = *patch.NoticeChannel
	}
	if patch.CloseToTray != nil {
		v := *patch.CloseToTray
		c.cfg.Desktop.CloseToTray = &v
	}
	if patch.PopupMode != nil {
		c.cfg.Desktop.PopupMode = *patch.PopupMode
	}
	if patch.AskPopupPosition != nil {
		c.cfg.Desktop.AskPopupPosition = *patch.AskPopupPosition
	}
	if patch.NotifyPopupPosition != nil {
		c.cfg.Desktop.NotifyPopupPosition = *patch.NotifyPopupPosition
	}
	if patch.LargeWindowTarget != nil {
		c.cfg.Desktop.LargeWindowTarget = *patch.LargeWindowTarget
	}
	if patch.WindowSplitPolicy != nil {
		c.cfg.Desktop.WindowSplitPolicy = *patch.WindowSplitPolicy
	}
	if patch.WindowInterruptMode != nil {
		c.cfg.Desktop.WindowInterruptMode = *patch.WindowInterruptMode
	}
	if patch.WindowMotionStyle != nil {
		c.cfg.Desktop.WindowMotionStyle = *patch.WindowMotionStyle
	}
	var nextCacheBytes int64
	if patch.CacheMaxMB != nil {
		c.cfg.Desktop.CacheMaxMB = *patch.CacheMaxMB
		nextCacheBytes = c.cfg.Desktop.CacheMaxBytes()
	}
	if patch.Theme != nil {
		c.cfg.Desktop.Theme = *patch.Theme
	}
	if patch.BackgroundMemoryMode != nil {
		c.cfg.Desktop.BackgroundMemoryMode = *patch.BackgroundMemoryMode
	}
	if patch.IdleReleaseMinutes != nil {
		c.cfg.Desktop.IdleReleaseMinutes = *patch.IdleReleaseMinutes
	}
	if patch.PopupIdleRelease != nil {
		v := *patch.PopupIdleRelease
		c.cfg.Desktop.PopupIdleRelease = &v
	}
	if patch.UpdateSource != nil {
		c.cfg.Desktop.UpdateSource = *patch.UpdateSource
	}
	diskCache := c.cache
	cfgSnapshot := c.cfg
	c.mu.Unlock()

	if nextCacheBytes > 0 && diskCache != nil {
		diskCache.SetMaxBytes(nextCacheBytes)
	}

	if err := c.persistDesktopFields(func(fileCfg *core.Config) {
		fileCfg.Desktop.NotifyEnabled = cfgSnapshot.Desktop.NotifyEnabled
		fileCfg.Desktop.NoticeChannel = cfgSnapshot.Desktop.NoticeChannel
		fileCfg.Desktop.CloseToTray = cfgSnapshot.Desktop.CloseToTray
		fileCfg.Desktop.PopupMode = cfgSnapshot.Desktop.PopupMode
		fileCfg.Desktop.AskPopupPosition = cfgSnapshot.Desktop.AskPopupPosition
		fileCfg.Desktop.NotifyPopupPosition = cfgSnapshot.Desktop.NotifyPopupPosition
		fileCfg.Desktop.CacheMaxMB = cfgSnapshot.Desktop.CacheMaxMB
		fileCfg.Desktop.Theme = cfgSnapshot.Desktop.Theme
		fileCfg.Desktop.BackgroundMemoryMode = cfgSnapshot.Desktop.BackgroundMemoryMode
		fileCfg.Desktop.IdleReleaseMinutes = cfgSnapshot.Desktop.IdleReleaseMinutes
		fileCfg.Desktop.PopupIdleRelease = cfgSnapshot.Desktop.PopupIdleRelease
		fileCfg.Desktop.UpdateSource = cfgSnapshot.Desktop.UpdateSource
	}); err != nil {
		return err
	}
	if memoryPolicyChanged && c.onMemoryPolicyChanged != nil {
		c.onMemoryPolicyChanged()
	}
	c.emitStateChange()
	return nil
}

func (c *Controller) connectRemote(ctx context.Context, rawURL, rawToken string, saveConfig bool) error {
	normURL, err := normalizeBaseURL(rawURL)
	if err != nil {
		return err
	}
	tok := strings.TrimSpace(rawToken)

	probe, err := probeBackend(ctx, normURL, tok, 5*time.Second)
	if err != nil {
		return err
	}

	c.mu.Lock()
	oldEmb := c.embedded
	c.embedded = nil
	c.mode = core.DesktopModeRemote
	c.localKind = LocalKindNone
	c.state = StateConnected
	c.targetURL = normURL
	c.token = tok
	c.blobDriver = probe.BlobDriver
	c.lastErr = ""
	c.pendingCount = probe.PendingCount
	c.cfg.Server = normURL
	c.cfg.Token = tok
	if saveConfig {
		c.configuredMode = core.DesktopModeRemote
		c.cfg.Desktop.Mode = core.DesktopModeRemote
		if matchedKey, ok := c.cfg.FindProfileByServer(normURL); ok {
			c.cfg.ActiveProfile = matchedKey
			if p, exists := c.cfg.Profiles[matchedKey]; exists {
				p.Token = tok
				c.cfg.Profiles[matchedKey] = p
			}
		} else {
			c.cfg.ActiveProfile = ""
		}
	}
	watcher := c.watcher
	savedActiveProfile := c.cfg.ActiveProfile
	var savedProfiles map[string]core.ServerProfile
	if saveConfig && len(c.cfg.Profiles) > 0 {
		savedProfiles = maps.Clone(c.cfg.Profiles)
	}
	c.mu.Unlock()

	if oldEmb != nil {
		// 先停止指向旧内嵌服务端的 SSE 监听，避免 http.Server.Shutdown 死等长连接直至 3 秒超时。
		if watcher != nil {
			watcher.Stop()
		}
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		oldEmb.shutdown(shutCtx)
		cancel()
	}

	if saveConfig {
		_ = c.persistDesktopFields(func(fileCfg *core.Config) {
			fileCfg.Server = normURL
			fileCfg.Token = tok
			fileCfg.Desktop.Mode = core.DesktopModeRemote
			fileCfg.ActiveProfile = savedActiveProfile
			if savedProfiles != nil {
				fileCfg.Profiles = savedProfiles
			}
		})
	}

	if watcher != nil {
		watcher.Restart(normURL, tok)
	}
	go func() {
		hbCtx, cancel := context.WithTimeout(context.Background(), desktopHeartbeatHTTPTimeout)
		defer cancel()
		_, _ = c.SendHeartbeat(hbCtx)
	}()
	c.emitPendingCount(probe.PendingCount)
	c.emitStateChange()
	return nil
}

func (c *Controller) connectLocal(ctx context.Context, saveConfig bool) error {
	c.mu.RLock()
	localListen := c.cfg.Desktop.EffectiveLocalListen()
	existingEmb := c.embedded
	savedTok := strings.TrimSpace(c.cfg.Token)
	c.mu.RUnlock()

	// 若当前已经由桌面端自己拉起了内嵌服务端，直接复用。
	if existingEmb != nil {
		c.mu.Lock()
		c.mode = core.DesktopModeLocal
		c.localKind = LocalKindEmbedded
		c.state = StateConnected
		c.targetURL = existingEmb.baseURL
		c.token = ""
		c.blobDriver = existingEmb.blobDriver
		c.lastErr = ""
		if saveConfig {
			c.configuredMode = core.DesktopModeLocal
			c.cfg.Desktop.Mode = core.DesktopModeLocal
		}
		watcher := c.watcher
		c.mu.Unlock()

		if saveConfig {
			_ = c.persistDesktopFields(func(fileCfg *core.Config) {
				fileCfg.Desktop.Mode = core.DesktopModeLocal
			})
		}
		if watcher != nil {
			watcher.Restart(existingEmb.baseURL, "")
		}
		c.emitStateChange()
		return nil
	}

	// 单一控制面探测：优先检查本机默认端口是否已有外部 askify serve 在运行。
	localCandidate := listenToLocalURL(localListen)
	if probe, err := probeBackend(ctx, localCandidate, savedTok, 1200*time.Millisecond); err == nil {
		useTok := ""
		if probe.AuthRequired {
			useTok = savedTok
		}
		c.mu.Lock()
		c.mode = core.DesktopModeLocal
		c.localKind = LocalKindAttached
		c.state = StateConnected
		c.targetURL = localCandidate
		c.token = useTok
		c.blobDriver = probe.BlobDriver
		c.lastErr = ""
		c.pendingCount = probe.PendingCount
		if saveConfig {
			c.configuredMode = core.DesktopModeLocal
			c.cfg.Desktop.Mode = core.DesktopModeLocal
		}
		watcher := c.watcher
		c.mu.Unlock()

		if saveConfig {
			_ = c.persistDesktopFields(func(fileCfg *core.Config) {
				fileCfg.Desktop.Mode = core.DesktopModeLocal
			})
		}
		if watcher != nil {
			watcher.Restart(localCandidate, useTok)
		}
		c.emitPendingCount(probe.PendingCount)
		c.emitStateChange()
		return nil
	}

	// 未发现外部控制面时，在进程内直接启动标准 askify 服务端。
	emb, err := c.startEmbeddedBackend(localListen)
	if err != nil {
		return err
	}

	pending := len(emb.store.ListItems(core.ListFilter{Status: string(core.StatusPending)}))

	c.mu.Lock()
	c.embedded = emb
	c.mode = core.DesktopModeLocal
	c.localKind = LocalKindEmbedded
	c.state = StateConnected
	c.targetURL = emb.baseURL
	c.token = ""
	c.blobDriver = emb.blobDriver
	c.lastErr = ""
	c.pendingCount = pending
	if saveConfig {
		c.configuredMode = core.DesktopModeLocal
		c.cfg.Desktop.Mode = core.DesktopModeLocal
	}
	watcher := c.watcher
	c.mu.Unlock()

	if saveConfig {
		_ = c.persistDesktopFields(func(fileCfg *core.Config) {
			fileCfg.Desktop.Mode = core.DesktopModeLocal
		})
	}
	if watcher != nil {
		watcher.Restart(emb.baseURL, "")
	}
	c.emitPendingCount(pending)
	c.emitStateChange()
	return nil
}

func (c *Controller) startEmbeddedBackend(listenAddr string) (*embeddedBackend, error) {
	c.mu.RLock()
	cfg := c.cfg
	workspacesFromEnv := c.workspacesFromEnv
	cfgPath := c.cfgPath
	dataDir := c.dataDir
	ver := c.version
	webFS := c.webFS
	c.mu.RUnlock()

	if webFS == nil {
		if dist, err := web.DistFS(); err == nil {
			webFS = dist
		}
	}

	store, err := core.NewStore(core.StoreOptions{
		DataDir: dataDir,
		Mode:    cfg.Mode,
		OnModeSave: func(updated core.ModeConfig) error {
			return c.persistDesktopFields(func(fileCfg *core.Config) {
				fileCfg.Mode = updated
			})
		},
	})
	if err != nil {
		return nil, fmt.Errorf("init embedded store: %w", err)
	}

	blobStore, err := blob.NewFromConfig(dataDir, cfg.Storage)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("init embedded blob store: %w", err)
	}

	wsDBPath := filepath.Join(dataDir, "workspaces.db")
	wsRegistry, err := workspace.NewRegistryWithDB(wsDBPath, cfg.Workspaces)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("init embedded workspace registry: %w", err)
	}
	if len(cfg.Workspaces) > 0 {
		go func() {
			_, _ = wsRegistry.SyncLocal()
		}()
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

	srv := server.New(server.Options{
		Store:             store,
		Blobs:             blobStore,
		Workspaces:        wsRegistry,
		WorkspacesFromEnv: workspacesFromEnv,
		OnWorkspacesSave: func(updated []core.WorkspaceMount) error {
			return c.persistDesktopFields(func(fileCfg *core.Config) {
				fileCfg.Workspaces = updated
			})
		},
		TaskSources:     taskSourceMgr,
		MaxFileBytes:    cfg.Storage.MaxFileBytes(),
		MaxArchiveBytes: cfg.Storage.MaxArchiveBytes(),
		Token:           "", // 仅监听本机回环，免鉴权
		Version:         ver,
		WebFS:           webFS,
		PublicURL:       cfg.PublicURL,
		Notifications:   cfg.Notifications,
		OnNotificationsSave: func(updated core.NotificationHubConfig) error {
			return c.persistDesktopFields(func(fileCfg *core.Config) {
				fileCfg.Notifications = updated
			})
		},
	})

	// 优先绑定配置的 local_listen，若被其他非 askify 进程占用则自动回退到随机回环端口。
	if !server.IsLoopbackListen(listenAddr) {
		listenAddr = core.DefaultListenAddr
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			_ = wsRegistry.Close()
			_ = store.Close()
			return nil, fmt.Errorf("listen local embedded backend: %w", err)
		}
	}

	hubCtx, stopHub := context.WithCancel(context.Background())
	srv.StartNotificationHub(hubCtx)

	httpSrv := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = httpSrv.Serve(ln)
	}()

	_ = cfgPath
	return &embeddedBackend{
		baseURL:    "http://" + ln.Addr().String(),
		blobDriver: blobStore.Driver(),
		listener:   ln,
		httpServer: httpSrv,
		store:      store,
		workspaces: wsRegistry,
		stopHub:    stopHub,
	}, nil
}

func buildDesktopConfigOverrides(modeFlag, serverFlag, tokenFlag string) map[string]any {
	overrides := map[string]any{}
	if rawMode := strings.TrimSpace(modeFlag); rawMode != "" {
		m := core.DesktopMode(strings.ToLower(rawMode))
		if m.IsValid() {
			overrides["desktop.mode"] = string(m)
		}
	}
	if s := strings.TrimSpace(serverFlag); s != "" {
		overrides["server"] = s
	}
	if t := strings.TrimSpace(tokenFlag); t != "" {
		overrides["token"] = t
	}
	if len(overrides) == 0 {
		return nil
	}
	return overrides
}

func (c *Controller) persistDesktopFields(mutate func(cfg *core.Config)) error {
	latest, err := core.LoadConfig(c.cfgPath)
	if err != nil {
		latest = core.DefaultConfig()
	}
	mutate(&latest)
	return core.SaveConfig(c.cfgPath, latest)
}

func (c *Controller) setSetupState(mode core.DesktopMode, msg string) {
	c.mu.Lock()
	c.mode = mode
	c.localKind = LocalKindNone
	c.state = StateSetup
	c.targetURL = ""
	c.lastErr = msg
	watcher := c.watcher
	c.mu.Unlock()

	if watcher != nil {
		watcher.Stop()
	}
	c.emitStateChange()
}

func (c *Controller) setErrorState(mode core.DesktopMode, msg string) {
	c.mu.Lock()
	c.mode = mode
	c.state = StateError
	c.lastErr = msg
	c.mu.Unlock()
	c.emitStateChange()
}

func (c *Controller) activeUpstream() (targetURL, token, blobDriver string, localKind LocalKind, connected bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.targetURL, c.token, c.blobDriver, c.localKind, c.state == StateConnected && c.targetURL != ""
}

func (c *Controller) handleWatcherPendingCount(count int) {
	c.mu.Lock()
	changed := c.pendingCount != count
	c.pendingCount = count
	c.mu.Unlock()
	if changed {
		c.emitPendingCount(count)
		c.emitStateChange()
	}
}

func (c *Controller) handleWatcherItemCreated(it *core.Item) {
	if it == nil {
		return
	}
	c.mu.RLock()
	desktopCfg := c.cfg.Desktop
	c.mu.RUnlock()

	route := EvaluateIncomingItemWindowRoute(it, desktopCfg)
	popupEv := buildItemPopupEvent(it)
	popupEv.MotionStyle = route.MotionStyle
	popupEv.LargeTarget = route.LargeTarget
	popupEv.ExpandAction = route.ExpandAction
	popupEv.ToastMode = route.Action == WindowActionToastNotice
	popupEv.Platform = runtime.GOOS

	c.mu.Lock()
	cp := popupEv
	c.latestPopup = &cp
	c.mu.Unlock()

	// 多桌面端互斥路由 / 本机勿扰 / 系统锁屏：非活跃或静默设备仅更新待办角标，绝不弹屏也不发系统通知
	if !c.ShouldAlertNow(false).Allow {
		return
	}
	browserOnly := desktopCfg.EffectiveBackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly
	shouldSendOSNotify := c.NotifyEnabled() || (browserOnly && desktopCfg.EffectivePopupMode() != core.PopupModeOff)
	if shouldSendOSNotify && c.onNotify != nil {
		c.onNotify(buildNotificationEvent(it))
	}
	if browserOnly {
		return
	}

	switch route.Action {
	case WindowActionNone:
		return
	case WindowActionOpenBrowser:
		if target := c.BuildItemBrowserURL(it.ID); target != "" {
			if err := c.RequestOpenURL(target); err == nil {
				return
			}
		}
		// 若浏览器打开失败，优雅回退至桌面主窗或小窗
		if c.onOpenMain != nil {
			c.RequestOpenMain(it.ID)
			return
		}
		if c.onPopup != nil {
			c.onPopup(popupEv)
		}
	case WindowActionOpenMain:
		if c.onOpenMain != nil {
			c.RequestOpenMain(it.ID)
			return
		}
		if c.onPopup != nil {
			c.onPopup(popupEv)
		}
	case WindowActionToastNotice, WindowActionPopup:
		if c.onPopup != nil {
			c.onPopup(popupEv)
		}
	}
}

func (c *Controller) handleWatcherNotice(n *core.Notice) {
	if n == nil {
		return
	}
	c.mu.RLock()
	motion := c.cfg.Desktop.EffectiveWindowMotionStyle()
	largeTarget := c.cfg.Desktop.EffectiveLargeWindowTarget()
	selfDeviceName := c.cfg.Desktop.EffectiveDeviceName()
	c.mu.RUnlock()

	// 本机 Windows 系统通知接管同步写入中心通知记录后，SSE 回传到发起设备本身时跳过重复弹浮窗与系统通知，
	// 避免“本机立即弹一次 + SSE 回传再弹一次”的双重打扰与自捕获环路；WebUI 通知中心/历史记录仍实时更新。
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(n.Source)), "win-notify:") &&
		selfDeviceName != "" &&
		strings.EqualFold(strings.TrimSpace(n.Host), selfDeviceName) {
		return
	}

	popupEv := buildNoticePopupEvent(n)
	popupEv.MotionStyle = motion
	popupEv.LargeTarget = largeTarget
	popupEv.Platform = runtime.GOOS
	c.mu.Lock()
	cp := popupEv
	c.latestPopup = &cp
	c.mu.Unlock()

	if !c.ShouldAlertNow(false).Allow {
		return
	}
	channel := c.NoticeChannel()
	if channel == core.NoticeChannelOff {
		return
	}
	browserOnly := c.BackgroundMemoryMode() == core.BackgroundMemoryBrowserOnly
	if browserOnly {
		// 极简浏览器（0 WebView）模式下严守零 WebView 浮窗承诺，单向通知统一走系统原生通知
		if c.onNotify != nil {
			c.onNotify(buildNoticeNotificationEvent(n))
		}
		return
	}
	sendNative := channel == core.NoticeChannelNative || channel == core.NoticeChannelBoth
	sendCustom := channel == core.NoticeChannelCustom || channel == core.NoticeChannelBoth
	if sendNative && c.onNotify != nil {
		c.onNotify(buildNoticeNotificationEvent(n))
	}
	if sendCustom && c.PopupMode() != core.PopupModeOff && c.onPopup != nil {
		c.onPopup(popupEv)
	}
}

func (c *Controller) emitPendingCount(count int) {
	if c.onPendingCount != nil {
		c.onPendingCount(count)
	}
}

func (c *Controller) emitStateChange() {
	if c.onStateChange != nil {
		c.onStateChange(c.Snapshot())
	}
}

type probeResult struct {
	AuthRequired bool
	PendingCount int
	BlobDriver   string
}

func probeBackend(ctx context.Context, baseURL, token string, timeout time.Duration) (*probeResult, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/health", nil)
	if err != nil {
		return nil, fmt.Errorf("无效的服务地址: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接到 %s: %w", baseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("服务健康检查返回 HTTP %d", resp.StatusCode)
	}
	var health struct {
		OK           bool   `json:"ok"`
		AuthRequired bool   `json:"auth_required"`
		PendingCount int    `json:"pending_count"`
		BlobDriver   string `json:"blob_driver"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil || !health.OK {
		return nil, errors.New("目标地址不是有效的 askify 服务")
	}

	// /api/health 刻意免鉴权；若服务端启用了 Token，再探测受保护的 /api/mode 验证凭据。
	if health.AuthRequired {
		if strings.TrimSpace(token) == "" {
			return nil, errors.New("远端服务需要访问 Token，请填写 Token 后重试")
		}
		authReq, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/mode", nil)
		if err != nil {
			return nil, err
		}
		authReq.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
		authResp, err := client.Do(authReq)
		if err != nil {
			return nil, fmt.Errorf("验证访问 Token 失败: %w", err)
		}
		_ = authResp.Body.Close()
		if authResp.StatusCode == http.StatusUnauthorized || authResp.StatusCode == http.StatusForbidden {
			return nil, errors.New("访问 Token 无效或已过期，请检查后重试")
		}
		if authResp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("验证接口返回 HTTP %d", authResp.StatusCode)
		}
	}

	return &probeResult{
		AuthRequired: health.AuthRequired,
		PendingCount: health.PendingCount,
		BlobDriver:   health.BlobDriver,
	}, nil
}

func normalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("服务端地址不能为空")
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "http://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("无效的服务端地址: %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("仅支持 http:// 或 https:// 协议: %q", raw)
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func listenToLocalURL(listen string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil || port == "" {
		return "http://127.0.0.1:4173"
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
