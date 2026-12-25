package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultListenAddr                    = "127.0.0.1:4173"
	DefaultMaxFileMB                     = 20
	DefaultMaxArchiveMB                  = 50
	DefaultDesktopCacheMaxMB             = 2048
	MinDesktopCacheMaxMB                 = 64
	MaxDesktopCacheMaxMB                 = 65536
	DefaultDesktopGatewayPort            = 41740
	DefaultDesktopIdleReleaseMins        = 5
	MinDesktopIdleReleaseMins            = 1
	MaxDesktopIdleReleaseMins            = 120
	DefaultPopupIdleReleaseMinutes       = 3
	DefaultPopupAggressiveReleaseSeconds = 30
)

// DesktopTheme 记录桌面端最近生效的皮肤名称，用于原生窗体底色与防白屏对齐。
type DesktopTheme string

const (
	DesktopThemeSheet    DesktopTheme = "sheet"
	DesktopThemeSepia    DesktopTheme = "sepia"
	DesktopThemeDarkroom DesktopTheme = "darkroom"
)

func (t DesktopTheme) IsValid() bool {
	switch t {
	case DesktopThemeSheet, DesktopThemeSepia, DesktopThemeDarkroom:
		return true
	default:
		return false
	}
}

// ThemeGroundRGB 返回对应皮肤的主窗口外框底色 RGB（与 tokens.css --askify-ground 对齐）。
func ThemeGroundRGB(theme DesktopTheme) (uint8, uint8, uint8) {
	switch theme {
	case DesktopThemeSepia:
		return 241, 236, 226 // #f1ece2
	case DesktopThemeDarkroom:
		return 14, 16, 19 // #0e1013
	default:
		return 243, 246, 248 // #f3f6f8
	}
}

// ThemePopupRGB 返回对应皮肤的置顶弹窗表面底色 RGB（与 tokens.css --askify-surface 对齐）。
func ThemePopupRGB(theme DesktopTheme) (uint8, uint8, uint8) {
	switch theme {
	case DesktopThemeSepia:
		return 253, 251, 246 // #fdfbf6
	case DesktopThemeDarkroom:
		return 21, 24, 29 // #15181d
	default:
		return 255, 255, 255 // #ffffff
	}
}

// DesktopBackgroundMemoryMode 控制主窗最小化/关闭到托盘后的后台 WebView 内存策略。
// 默认保持 keep（常驻不释放，确保秒开体验）；内存吃紧或希望降低常驻占用的设备可按需切到 idle 或 aggressive。
type DesktopBackgroundMemoryMode string

const (
	BackgroundMemoryKeep       DesktopBackgroundMemoryMode = "keep"
	BackgroundMemoryIdle       DesktopBackgroundMemoryMode = "idle"
	BackgroundMemoryAggressive DesktopBackgroundMemoryMode = "aggressive"
)

func (m DesktopBackgroundMemoryMode) IsValid() bool {
	switch m {
	case BackgroundMemoryKeep, BackgroundMemoryIdle, BackgroundMemoryAggressive:
		return true
	default:
		return false
	}
}

// DesktopUpdateSource 控制桌面端自动更新检查与下载来源。
// 默认 auto：优先检查当前自托管服务端的 /api/desktop/release，若单机模式或服务端未托管更新包则自动回落到 GitHub Releases。
type DesktopUpdateSource string

const (
	UpdateSourceAuto   DesktopUpdateSource = "auto"
	UpdateSourceGitHub DesktopUpdateSource = "github"
	UpdateSourceServer DesktopUpdateSource = "server"
)

func (s DesktopUpdateSource) IsValid() bool {
	switch s {
	case UpdateSourceAuto, UpdateSourceGitHub, UpdateSourceServer:
		return true
	default:
		return false
	}
}

// DesktopMode 控制桌面客户端的默认连接策略。
type DesktopMode string

const (
	DesktopModeAuto   DesktopMode = "auto"
	DesktopModeRemote DesktopMode = "remote"
	DesktopModeLocal  DesktopMode = "local"
)

func (m DesktopMode) IsValid() bool {
	switch m {
	case DesktopModeAuto, DesktopModeRemote, DesktopModeLocal:
		return true
	default:
		return false
	}
}

// DesktopPopupMode 控制桌面端独立置顶弹窗的触发策略。
type DesktopPopupMode string

const (
	PopupModeBackground DesktopPopupMode = "background"
	PopupModeAlways     DesktopPopupMode = "always"
	PopupModeOff        DesktopPopupMode = "off"
)

func (m DesktopPopupMode) IsValid() bool {
	switch m {
	case PopupModeBackground, PopupModeAlways, PopupModeOff:
		return true
	default:
		return false
	}
}

// DesktopPopupPosition 控制桌面端独立置顶弹窗在屏幕工作区的九宫格定位。
type DesktopPopupPosition string

const (
	PopupPosTopLeft      DesktopPopupPosition = "top-left"
	PopupPosTopCenter    DesktopPopupPosition = "top-center"
	PopupPosTopRight     DesktopPopupPosition = "top-right"
	PopupPosCenterLeft   DesktopPopupPosition = "center-left"
	PopupPosCenter       DesktopPopupPosition = "center"
	PopupPosCenterRight  DesktopPopupPosition = "center-right"
	PopupPosBottomLeft   DesktopPopupPosition = "bottom-left"
	PopupPosBottomCenter DesktopPopupPosition = "bottom-center"
	PopupPosBottomRight  DesktopPopupPosition = "bottom-right"
)

func (p DesktopPopupPosition) IsValid() bool {
	switch p {
	case PopupPosTopLeft, PopupPosTopCenter, PopupPosTopRight,
		PopupPosCenterLeft, PopupPosCenter, PopupPosCenterRight,
		PopupPosBottomLeft, PopupPosBottomCenter, PopupPosBottomRight:
		return true
	default:
		return false
	}
}

// DefaultNotifyPopupPosition 返回贴合当前操作系统通知习惯的默认单向通知浮窗位置。
func DefaultNotifyPopupPosition() DesktopPopupPosition {
	if runtime.GOOS == "windows" {
		return PopupPosBottomRight
	}
	return PopupPosTopRight
}

// DesktopLargeWindowTarget 控制需要大画布查看待办时的打开载体。
type DesktopLargeWindowTarget string

const (
	LargeWindowDesktopMax    DesktopLargeWindowTarget = "desktop_max"
	LargeWindowDesktopNormal DesktopLargeWindowTarget = "desktop_normal"
	LargeWindowBrowser       DesktopLargeWindowTarget = "browser"
)

func (t DesktopLargeWindowTarget) IsValid() bool {
	switch t {
	case LargeWindowDesktopMax, LargeWindowDesktopNormal, LargeWindowBrowser:
		return true
	default:
		return false
	}
}

// DesktopWindowSplitPolicy 控制新待办来袭时小弹窗与大窗/浏览器的分流策略。
type DesktopWindowSplitPolicy string

const (
	WindowSplitSmart       DesktopWindowSplitPolicy = "smart"
	WindowSplitAlwaysLarge DesktopWindowSplitPolicy = "always_large"
	WindowSplitAlwaysSmall DesktopWindowSplitPolicy = "always_small"
)

func (p DesktopWindowSplitPolicy) IsValid() bool {
	switch p {
	case WindowSplitSmart, WindowSplitAlwaysLarge, WindowSplitAlwaysSmall:
		return true
	default:
		return false
	}
}

// DesktopWindowInterruptMode 控制新待办到达时的打断方式（直接弹出或先托盘轻通知）。
type DesktopWindowInterruptMode string

const (
	WindowInterruptDirect     DesktopWindowInterruptMode = "direct"
	WindowInterruptToastFirst DesktopWindowInterruptMode = "toast_first"
	WindowInterruptUrgentOnly DesktopWindowInterruptMode = "urgent_only"
)

func (m DesktopWindowInterruptMode) IsValid() bool {
	switch m {
	case WindowInterruptDirect, WindowInterruptToastFirst, WindowInterruptUrgentOnly:
		return true
	default:
		return false
	}
}

// DesktopWindowMotionStyle 控制桌面弹窗与主窗的入场动效风格（GPU 合成层，不逐帧重排）。
type DesktopWindowMotionStyle string

const (
	WindowMotionTray   DesktopWindowMotionStyle = "tray"
	WindowMotionCenter DesktopWindowMotionStyle = "center"
	WindowMotionNone   DesktopWindowMotionStyle = "none"
)

func (s DesktopWindowMotionStyle) IsValid() bool {
	switch s {
	case WindowMotionTray, WindowMotionCenter, WindowMotionNone:
		return true
	default:
		return false
	}
}

// DesktopConfig 定义 V2 桌面壳连接、本地缓存、系统托盘、独立弹窗、设备身份、勿扰模式与可选低内存行为配置。
type DesktopConfig struct {
	Mode                 DesktopMode                 `json:"mode,omitempty"`
	DeviceID             string                      `json:"device_id,omitempty"`
	DeviceName           string                      `json:"device_name,omitempty"`
	DNDEnabled           *bool                       `json:"dnd_enabled,omitempty"`
	DNDUntil             string                      `json:"dnd_until,omitempty"`
	CacheDir             string                      `json:"cache_dir,omitempty"`
	CacheMaxMB           int                         `json:"cache_max_mb,omitempty"`
	NotifyEnabled        *bool                       `json:"notify_enabled,omitempty"`
	CloseToTray          *bool                       `json:"close_to_tray,omitempty"`
	PopupMode            DesktopPopupMode            `json:"popup_mode,omitempty"`
	AskPopupPosition     DesktopPopupPosition        `json:"ask_popup_position,omitempty"`
	NotifyPopupPosition  DesktopPopupPosition        `json:"notify_popup_position,omitempty"`
	LargeWindowTarget    DesktopLargeWindowTarget    `json:"large_window_target,omitempty"`
	WindowSplitPolicy    DesktopWindowSplitPolicy    `json:"window_split_policy,omitempty"`
	WindowInterruptMode  DesktopWindowInterruptMode  `json:"window_interrupt_mode,omitempty"`
	WindowMotionStyle    DesktopWindowMotionStyle    `json:"window_motion_style,omitempty"`
	Theme                DesktopTheme                `json:"theme,omitempty"`
	BackgroundMemoryMode DesktopBackgroundMemoryMode `json:"background_memory_mode,omitempty"`
	IdleReleaseMinutes   int                         `json:"idle_release_minutes,omitempty"`
	PopupIdleRelease     *bool                       `json:"popup_idle_release,omitempty"`
	LocalListen          string                      `json:"local_listen,omitempty"`
	// GatewayPort 指定桌面端本地回环网关首选端口（默认 41740），用于保住 WebView2 跨重启 HTTP 缓存；占用时自动回退随机端口。
	GatewayPort int `json:"gateway_port,omitempty"`
	// UpdateSource 指定桌面端自动更新源（auto / github / server，默认 auto）。
	UpdateSource DesktopUpdateSource `json:"update_source,omitempty"`
	// WindowsNotifyBridge 保存 Windows 桌面端系统通知接管、应用白/黑名单与隐私脱敏配置（仅本机生效）。
	WindowsNotifyBridge WindowsNotifyBridgeConfig `json:"windows_notify_bridge,omitzero"`
}

// EffectiveDNDActive 判断本机勿扰模式在给定时刻是否仍处于生效状态（支持持续勿扰与定时截止自动恢复）。
func (d DesktopConfig) EffectiveDNDActive(now time.Time) bool {
	if d.DNDEnabled == nil || !*d.DNDEnabled {
		return false
	}
	untilStr := strings.TrimSpace(d.DNDUntil)
	if untilStr == "" {
		return true
	}
	until, err := time.Parse(time.RFC3339, untilStr)
	if err != nil {
		return true
	}
	return now.Before(until)
}

// EffectiveDeviceName 返回本机在多设备列表中的展示名（未自定义时默认取主机名）。
func (d DesktopConfig) EffectiveDeviceName() string {
	if s := strings.TrimSpace(d.DeviceName); s != "" {
		return s
	}
	if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSpace(h)
	}
	return "desktop-" + runtime.GOOS
}

// GenerateDeviceID 生成匿名且稳定的桌面设备唯一标识（dev-<16位随机十六进制>）。
func GenerateDeviceID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "dev-" + hex.EncodeToString(buf)
}

func (d DesktopConfig) EffectiveNotifyEnabled() bool {
	if d.NotifyEnabled == nil {
		return true
	}
	return *d.NotifyEnabled
}

func (d DesktopConfig) EffectiveCloseToTray() bool {
	if d.CloseToTray == nil {
		return true
	}
	return *d.CloseToTray
}

func (d DesktopConfig) EffectivePopupMode() DesktopPopupMode {
	if d.PopupMode.IsValid() {
		return d.PopupMode
	}
	return PopupModeBackground
}

// EffectiveAskPopupPosition 返回提问与待审条目的弹窗位置（默认居中，便于立刻专注决策）。
func (d DesktopConfig) EffectiveAskPopupPosition() DesktopPopupPosition {
	if d.AskPopupPosition.IsValid() {
		return d.AskPopupPosition
	}
	return PopupPosCenter
}

// EffectiveNotifyPopupPosition 返回单向通知的弹窗位置（未配置时贴合系统习惯）。
func (d DesktopConfig) EffectiveNotifyPopupPosition() DesktopPopupPosition {
	if d.NotifyPopupPosition.IsValid() {
		return d.NotifyPopupPosition
	}
	return DefaultNotifyPopupPosition()
}

func (d DesktopConfig) EffectiveCacheMaxMB() int {
	if d.CacheMaxMB <= 0 {
		return DefaultDesktopCacheMaxMB
	}
	return d.CacheMaxMB
}

func (d DesktopConfig) CacheMaxBytes() int64 {
	return int64(d.EffectiveCacheMaxMB()) * 1024 * 1024
}

func (d DesktopConfig) EffectiveCacheDir() string {
	if s := strings.TrimSpace(d.CacheDir); s != "" {
		return s
	}
	return DefaultCacheDir()
}

func (d DesktopConfig) EffectiveLocalListen() string {
	if s := strings.TrimSpace(d.LocalListen); s != "" {
		return s
	}
	return DefaultListenAddr
}

// EffectiveGatewayPort 返回桌面本地回环网关首选端口（非法值自动回退 41740）。
func (d DesktopConfig) EffectiveGatewayPort() int {
	if d.GatewayPort >= 1 && d.GatewayPort <= 65535 {
		return d.GatewayPort
	}
	return DefaultDesktopGatewayPort
}

// EffectiveUpdateSource 返回生效的桌面端自动更新源（非法或空值默认 auto）。
func (d DesktopConfig) EffectiveUpdateSource() DesktopUpdateSource {
	if d.UpdateSource.IsValid() {
		return d.UpdateSource
	}
	return UpdateSourceAuto
}

// EffectiveTheme 返回最近同步的有效皮肤，非法或空值默认 sheet。
func (d DesktopConfig) EffectiveTheme() DesktopTheme {
	if d.Theme.IsValid() {
		return d.Theme
	}
	return DesktopThemeSheet
}

// EffectiveBackgroundMemoryMode 返回后台内存策略（默认 keep，确保日常秒开体验）。
func (d DesktopConfig) EffectiveBackgroundMemoryMode() DesktopBackgroundMemoryMode {
	if d.BackgroundMemoryMode.IsValid() {
		return d.BackgroundMemoryMode
	}
	return BackgroundMemoryKeep
}

// EffectiveIdleReleaseMinutes 返回 idle 模式的闲置释放分钟数（默认 5 分钟）。
func (d DesktopConfig) EffectiveIdleReleaseMinutes() int {
	if d.IdleReleaseMinutes >= MinDesktopIdleReleaseMins && d.IdleReleaseMinutes <= MaxDesktopIdleReleaseMins {
		return d.IdleReleaseMinutes
	}
	return DefaultDesktopIdleReleaseMins
}

// EffectivePopupIdleRelease 返回置顶弹窗隐藏后是否闲置自动销毁。
// 若未显式配置，则随主窗策略联动：keep 默认 false（零延迟复用），idle / aggressive 默认 true（确保双 WebView 均能释放以回收共享 WebView2 底座）。
func (d DesktopConfig) EffectivePopupIdleRelease() bool {
	if d.PopupIdleRelease == nil {
		return d.EffectiveBackgroundMemoryMode() != BackgroundMemoryKeep
	}
	return *d.PopupIdleRelease
}

// EffectiveLargeWindowTarget 返回富内容或大窗路由时的打开载体（默认桌面端自动最大化大窗）。
func (d DesktopConfig) EffectiveLargeWindowTarget() DesktopLargeWindowTarget {
	if d.LargeWindowTarget.IsValid() {
		return d.LargeWindowTarget
	}
	return LargeWindowDesktopMax
}

// EffectiveWindowSplitPolicy 返回大小窗分流策略（默认 smart：极简纯文字小窗、富内容直开大窗）。
func (d DesktopConfig) EffectiveWindowSplitPolicy() DesktopWindowSplitPolicy {
	if d.WindowSplitPolicy.IsValid() {
		return d.WindowSplitPolicy
	}
	return WindowSplitSmart
}

// EffectiveWindowInterruptMode 返回新待办打断方式（默认 direct：配动效平滑弹出）。
func (d DesktopConfig) EffectiveWindowInterruptMode() DesktopWindowInterruptMode {
	if d.WindowInterruptMode.IsValid() {
		return d.WindowInterruptMode
	}
	return WindowInterruptDirect
}

// EffectiveWindowMotionStyle 返回窗口入场动效风格（默认 tray：托盘角投影舒展）。
func (d DesktopConfig) EffectiveWindowMotionStyle() DesktopWindowMotionStyle {
	if d.WindowMotionStyle.IsValid() {
		return d.WindowMotionStyle
	}
	return WindowMotionTray
}

func DefaultDesktopConfig() DesktopConfig {
	notify := true
	closeToTray := true
	popupIdleRelease := false
	notifyPos := DefaultNotifyPopupPosition()
	return DesktopConfig{
		Mode:                 DesktopModeAuto,
		CacheMaxMB:           DefaultDesktopCacheMaxMB,
		NotifyEnabled:        &notify,
		CloseToTray:          &closeToTray,
		PopupMode:            PopupModeBackground,
		AskPopupPosition:     PopupPosCenter,
		NotifyPopupPosition:  notifyPos,
		LargeWindowTarget:    LargeWindowDesktopMax,
		WindowSplitPolicy:    WindowSplitSmart,
		WindowInterruptMode:  WindowInterruptDirect,
		WindowMotionStyle:    WindowMotionTray,
		Theme:                DesktopThemeSheet,
		BackgroundMemoryMode: BackgroundMemoryKeep,
		IdleReleaseMinutes:   DefaultDesktopIdleReleaseMins,
		PopupIdleRelease:     &popupIdleRelease,
		LocalListen:          DefaultListenAddr,
		GatewayPort:          DefaultDesktopGatewayPort,
		WindowsNotifyBridge:  DefaultWindowsNotifyBridgeConfig(),
	}
}

// S3Config 定义 S3 兼容对象存储连接参数（兼容 RustFS、阿里云 OSS、MinIO、Cloudflare R2）。
type S3Config struct {
	Endpoint string `json:"endpoint,omitempty"`
	// PublicEndpoint 可选：当 CLI 所在工作机访问 RustFS/OSS 的地址与服务端内网地址不同时指定，留空复用 Endpoint。
	PublicEndpoint string `json:"public_endpoint,omitempty"`
	Region         string `json:"region,omitempty"`
	Bucket         string `json:"bucket,omitempty"`
	AccessKey      string `json:"access_key,omitempty"`
	SecretKey      string `json:"secret_key,omitempty"`
	Prefix         string `json:"prefix,omitempty"`
	ForcePathStyle *bool  `json:"force_path_style,omitempty"`
	// DirectUpload 控制 S3 模式下是否默认签发 Presigned PUT URL 让 CLI 直传对象存储（默认 true）。
	DirectUpload *bool `json:"direct_upload,omitempty"`
}

// EffectiveForcePathStyle 返回是否使用 path-style 请求（默认 true，原生契合 RustFS / MinIO；
// 阿里云 OSS 等虚拟主机风格可显式设为 false）。
func (s S3Config) EffectiveForcePathStyle() bool {
	if s.ForcePathStyle == nil {
		return true
	}
	return *s.ForcePathStyle
}

// EffectiveDirectUpload 返回 S3 模式下是否默认启用 CLI 预签名直传（默认 true）。
func (s S3Config) EffectiveDirectUpload() bool {
	if s.DirectUpload == nil {
		return true
	}
	return *s.DirectUpload
}

// IsConfigured 判断 S3 参数是否完整可用。
func (s S3Config) IsConfigured() bool {
	return strings.TrimSpace(s.Endpoint) != "" &&
		strings.TrimSpace(s.Bucket) != "" &&
		strings.TrimSpace(s.AccessKey) != "" &&
		strings.TrimSpace(s.SecretKey) != ""
}

// StorageConfig 控制文件上传与资产落盘策略。
type StorageConfig struct {
	// Driver 取值 "local"（默认，服务端本地 blobs 目录）或 "s3"（RustFS / 阿里云 OSS 等）。
	// 留空时若 S3 参数完整则自动选择 "s3"，否则回落 "local"。
	Driver       string   `json:"driver,omitempty"`
	MaxFileMB    int      `json:"max_file_mb,omitempty"`
	MaxArchiveMB int      `json:"max_archive_mb,omitempty"`
	S3           S3Config `json:"s3,omitempty"`
}

// EffectiveDriver 返回最终生效的存储后端驱动。
func (s StorageConfig) EffectiveDriver() string {
	d := strings.ToLower(strings.TrimSpace(s.Driver))
	if d == "s3" || d == "local" {
		return d
	}
	if s.S3.IsConfigured() {
		return "s3"
	}
	return "local"
}

// MaxFileBytes 返回单文件默认上传字节阈值。
func (s StorageConfig) MaxFileBytes() int64 {
	mb := s.MaxFileMB
	if mb <= 0 {
		mb = DefaultMaxFileMB
	}
	return int64(mb) * 1024 * 1024
}

// MaxArchiveBytes 返回 HTML 原型目录打包上传字节阈值。
func (s StorageConfig) MaxArchiveBytes() int64 {
	mb := s.MaxArchiveMB
	if mb <= 0 {
		mb = DefaultMaxArchiveMB
	}
	return int64(mb) * 1024 * 1024
}

// WorkspaceMount 声明只读观测的工作区根目录（用于 V1.1 FernFlow / Trellis 观测台）。
type WorkspaceMount struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Path    string `json:"path"`
	ScanSub *bool  `json:"scan_sub,omitempty"` // 是否自动发现下级 1-2 层带 .fernflow/.trellis 的子仓（默认 true）
}

// EffectiveScanSub 返回是否自动扫描子仓（默认 true）。
func (w WorkspaceMount) EffectiveScanSub() bool {
	if w.ScanSub == nil {
		return true
	}
	return *w.ScanSub
}

// ParseWorkspaceSpecs 解析环境变量或 CLI 传入的工作区声明（格式：`name=/abs/path` 或 `/abs/path`，逗号/分号分隔）。
func ParseWorkspaceSpecs(raw string) []WorkspaceMount {
	var mounts []WorkspaceMount
	for _, token := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n'
	}) {
		spec := strings.TrimSpace(token)
		if spec == "" {
			continue
		}
		var name, p string
		if idx := strings.Index(spec, "="); idx > 0 {
			name = strings.TrimSpace(spec[:idx])
			p = strings.TrimSpace(spec[idx+1:])
		} else {
			p = spec
		}
		if p == "" {
			continue
		}
		mounts = append(mounts, WorkspaceMount{
			Name: name,
			Path: p,
		})
	}
	return mounts
}

// BrowserOpenPolicy 控制纯 CLI 场景（askify ask / push）创建审阅项后的浏览器自动打开策略。
// 默认 never（绝不主动弹浏览器抢焦点），仅按用户显式配置或 CLI --open 开关触发。
type BrowserOpenPolicy string

const (
	BrowserOpenNever        BrowserOpenPolicy = "never"
	BrowserOpenWhenNoClient BrowserOpenPolicy = "when_no_client"
	BrowserOpenAlways       BrowserOpenPolicy = "always"
)

func (p BrowserOpenPolicy) IsValid() bool {
	switch p {
	case BrowserOpenNever, BrowserOpenWhenNoClient, BrowserOpenAlways:
		return true
	default:
		return false
	}
}

// ParseBrowserOpenPolicy 解析并归一化浏览器打开策略（空值返回 BrowserOpenNever）。
func ParseBrowserOpenPolicy(raw string) (BrowserOpenPolicy, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return BrowserOpenNever, true
	}
	switch v {
	case "never", "off", "false", "0", "none":
		return BrowserOpenNever, true
	case "when_no_client", "when-no-client", "smart", "auto":
		return BrowserOpenWhenNoClient, true
	case "always", "on", "true", "1":
		return BrowserOpenAlways, true
	default:
		return BrowserOpenNever, false
	}
}

// Config 保存 askify 的持久化配置（存储在 config.json）。
// 配置分层零外部库实现：默认值 < 全局 config.json < 可选项目 .askify.json < ASKIFY_* 环境变量 < CLI 参数。
type Config struct {
	Listen        string                   `json:"listen,omitempty"`
	Server        string                   `json:"server,omitempty"`
	Token         string                   `json:"token,omitempty"`
	Profile       string                   `json:"profile,omitempty"`
	ActiveProfile string                   `json:"active_profile,omitempty"`
	Profiles      map[string]ServerProfile `json:"profiles,omitempty"`
	PublicURL     string                   `json:"public_url,omitempty"`
	SyncOnPush    bool                     `json:"sync_on_push,omitempty"`
	BrowserOpen   BrowserOpenPolicy        `json:"browser_open,omitempty"`
	Database      DatabaseConfig           `json:"database,omitzero"`
	Auth          AuthConfig               `json:"auth,omitzero"`
	Workspaces    []WorkspaceMount         `json:"workspaces,omitempty"`
	TaskSources   []TaskSourceConfig       `json:"task_sources,omitempty"`
	TaskBoard     TaskBoardMappingConfig   `json:"task_board,omitzero"`
	Notifications NotificationHubConfig    `json:"notifications,omitzero"`
	Storage       StorageConfig            `json:"storage,omitzero"`
	Desktop       DesktopConfig            `json:"desktop,omitzero"`
	Mode          ModeConfig               `json:"mode"`
}

// EffectiveBrowserOpen 返回最终生效的 CLI 浏览器打开策略（默认 never，避免强制弹窗打断工作流）。
func (c Config) EffectiveBrowserOpen() BrowserOpenPolicy {
	if p, ok := ParseBrowserOpenPolicy(string(c.BrowserOpen)); ok {
		return p
	}
	return BrowserOpenNever
}

// DefaultConfig 返回带默认监听地址、默认存储阈值与默认人工路由模式的配置。
func DefaultConfig() Config {
	return Config{
		Listen:        DefaultListenAddr,
		Notifications: DefaultNotificationHubConfig(),
		Storage: StorageConfig{
			MaxFileMB:    DefaultMaxFileMB,
			MaxArchiveMB: DefaultMaxArchiveMB,
		},
		Desktop: DefaultDesktopConfig(),
		Mode:    DefaultModeConfig(),
	}
}

// LoadConfig 从指定路径读取配置文件；文件不存在时返回默认配置且不报错。
func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()
	flags, err := mergeConfigFile(&cfg, path)
	if err != nil {
		return cfg, err
	}
	_ = applyResolvedProfile(&cfg, flags, configLayerFlags{}, configLayerFlags{})
	normalizeConfig(&cfg)
	return cfg, nil
}

// LoadLayeredConfig 按「默认值 < 全局配置 < 项目级 .askify.json < 环境变量」顺序分层合并配置，
// 纯标准库实现，不引入 Viper/Koanf 等重型依赖。
func LoadLayeredConfig(globalPath, projectPath string, getenv func(string) string) (Config, error) {
	cfg := DefaultConfig()
	var globalFlags, projectFlags configLayerFlags
	if globalPath != "" {
		var err error
		globalFlags, err = mergeConfigFile(&cfg, globalPath)
		if err != nil {
			return cfg, err
		}
	}
	if projectPath != "" {
		var err error
		projectFlags, err = mergeConfigFile(&cfg, projectPath)
		if err != nil {
			return cfg, err
		}
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	envFlags := applyEnvOverrides(&cfg, getenv)
	if err := applyResolvedProfile(&cfg, globalFlags, projectFlags, envFlags); err != nil {
		return cfg, err
	}
	normalizeConfig(&cfg)
	return cfg, nil
}

// FindProjectConfigPath 从起始目录向上查找可选的项目级 .askify.json（遇 .git 根目录即停）。
func FindProjectConfigPath(startDir string) string {
	dir := filepath.Clean(startDir)
	for {
		cand := filepath.Join(dir, ProjectConfigFile)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func mergeConfigFile(dst *Config, path string) (configLayerFlags, error) {
	var flags configLayerFlags
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return flags, nil
		}
		return flags, fmt.Errorf("read config %s: %w", path, err)
	}
	// 用原始 map 检查哪些字段实际出现在本层文件中，确保下层非零默认值不会被上层缺省零值覆盖。
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return flags, fmt.Errorf("parse config %s: %w", path, err)
	}
	var layer Config
	if err := json.Unmarshal(data, &layer); err != nil {
		return flags, fmt.Errorf("decode config %s: %w", path, err)
	}

	if _, ok := raw["listen"]; ok && layer.Listen != "" {
		dst.Listen = layer.Listen
	}
	mergeConfigConnFields(dst, &layer, raw, &flags)
	if _, ok := raw["public_url"]; ok && layer.PublicURL != "" {
		dst.PublicURL = layer.PublicURL
	}
	if _, ok := raw["sync_on_push"]; ok {
		dst.SyncOnPush = layer.SyncOnPush
	}
	if _, ok := raw["browser_open"]; ok {
		if p, valid := ParseBrowserOpenPolicy(string(layer.BrowserOpen)); valid {
			dst.BrowserOpen = p
		}
	}
	if _, ok := raw["database"]; ok {
		mergeDatabaseConfig(&dst.Database, layer.Database)
	}
	if rawAuth, ok := raw["auth"]; ok {
		mergeAuthConfig(&dst.Auth, layer.Auth, rawAuth)
	}
	if _, ok := raw["workspaces"]; ok {
		dst.Workspaces = append([]WorkspaceMount(nil), layer.Workspaces...)
	}
	if _, ok := raw["task_sources"]; ok {
		dst.TaskSources = make([]TaskSourceConfig, 0, len(layer.TaskSources))
		for _, src := range layer.TaskSources {
			dst.TaskSources = append(dst.TaskSources, src.Clone())
		}
	}
	if _, ok := raw["task_board"]; ok {
		dst.TaskBoard = layer.TaskBoard.Clone()
	}
	if _, ok := raw["notifications"]; ok {
		dst.Notifications = NormalizeNotificationHubConfig(layer.Notifications)
	}
	if _, ok := raw["storage"]; ok {
		mergeStorage(&dst.Storage, layer.Storage)
	}
	if rawDesktop, ok := raw["desktop"]; ok {
		mergeDesktop(&dst.Desktop, layer.Desktop, rawDesktop)
	}
	if rawMode, ok := raw["mode"]; ok {
		mergeMode(&dst.Mode, layer.Mode, rawMode)
	}
	return flags, nil
}

func mergeDesktop(dst *DesktopConfig, src DesktopConfig, rawDesktop json.RawMessage) {
	if src.Mode != "" {
		dst.Mode = src.Mode
	}
	if strings.TrimSpace(src.DeviceID) != "" {
		dst.DeviceID = strings.TrimSpace(src.DeviceID)
	}
	if strings.TrimSpace(src.DeviceName) != "" {
		dst.DeviceName = strings.TrimSpace(src.DeviceName)
	}
	if src.DNDEnabled != nil {
		b := *src.DNDEnabled
		dst.DNDEnabled = &b
		dst.DNDUntil = strings.TrimSpace(src.DNDUntil)
	} else if strings.TrimSpace(src.DNDUntil) != "" {
		dst.DNDUntil = strings.TrimSpace(src.DNDUntil)
	}
	if src.CacheDir != "" {
		dst.CacheDir = src.CacheDir
	}
	if src.CacheMaxMB > 0 {
		dst.CacheMaxMB = src.CacheMaxMB
	}
	if src.NotifyEnabled != nil {
		b := *src.NotifyEnabled
		dst.NotifyEnabled = &b
	}
	if src.CloseToTray != nil {
		b := *src.CloseToTray
		dst.CloseToTray = &b
	}
	if src.PopupMode.IsValid() {
		dst.PopupMode = src.PopupMode
	}
	if src.AskPopupPosition.IsValid() {
		dst.AskPopupPosition = src.AskPopupPosition
	}
	if src.NotifyPopupPosition.IsValid() {
		dst.NotifyPopupPosition = src.NotifyPopupPosition
	}
	if src.Theme.IsValid() {
		dst.Theme = src.Theme
	}
	if src.BackgroundMemoryMode.IsValid() {
		dst.BackgroundMemoryMode = src.BackgroundMemoryMode
	}
	if src.IdleReleaseMinutes >= MinDesktopIdleReleaseMins && src.IdleReleaseMinutes <= MaxDesktopIdleReleaseMins {
		dst.IdleReleaseMinutes = src.IdleReleaseMinutes
	}
	if src.PopupIdleRelease != nil {
		b := *src.PopupIdleRelease
		dst.PopupIdleRelease = &b
	}
	if src.LocalListen != "" {
		dst.LocalListen = src.LocalListen
	}
	if src.GatewayPort >= 1 && src.GatewayPort <= 65535 {
		dst.GatewayPort = src.GatewayPort
	}
	var fields map[string]json.RawMessage
	if len(rawDesktop) > 0 && json.Unmarshal(rawDesktop, &fields) == nil {
		if _, ok := fields["windows_notify_bridge"]; ok {
			dst.WindowsNotifyBridge = src.WindowsNotifyBridge.Clone()
		}
	}
}

func mergeStorage(dst *StorageConfig, src StorageConfig) {
	if src.Driver != "" {
		dst.Driver = src.Driver
	}
	if src.MaxFileMB > 0 {
		dst.MaxFileMB = src.MaxFileMB
	}
	if src.MaxArchiveMB > 0 {
		dst.MaxArchiveMB = src.MaxArchiveMB
	}
	if src.S3.Endpoint != "" {
		dst.S3.Endpoint = src.S3.Endpoint
	}
	if src.S3.PublicEndpoint != "" {
		dst.S3.PublicEndpoint = src.S3.PublicEndpoint
	}
	if src.S3.Region != "" {
		dst.S3.Region = src.S3.Region
	}
	if src.S3.Bucket != "" {
		dst.S3.Bucket = src.S3.Bucket
	}
	if src.S3.AccessKey != "" {
		dst.S3.AccessKey = src.S3.AccessKey
	}
	if src.S3.SecretKey != "" {
		dst.S3.SecretKey = src.S3.SecretKey
	}
	if src.S3.Prefix != "" {
		dst.S3.Prefix = src.S3.Prefix
	}
	if src.S3.ForcePathStyle != nil {
		v := *src.S3.ForcePathStyle
		dst.S3.ForcePathStyle = &v
	}
	if src.S3.DirectUpload != nil {
		v := *src.S3.DirectUpload
		dst.S3.DirectUpload = &v
	}
}

func mergeMode(dst *ModeConfig, src ModeConfig, rawMode json.RawMessage) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(rawMode, &fields) != nil {
		return
	}
	if _, ok := fields["default_mode"]; ok && src.DefaultMode.IsValid() {
		dst.DefaultMode = src.DefaultMode
	}
	if _, ok := fields["auto_reply"]; ok && src.AutoReply != "" {
		dst.AutoReply = src.AutoReply
	}
	if _, ok := fields["auto_pick_recommended"]; ok {
		dst.AutoPickRecommended = src.AutoPickRecommended
	}
	if _, ok := fields["project_modes"]; ok {
		if dst.ProjectModes == nil {
			dst.ProjectModes = map[string]RoutingMode{}
		}
		for k, v := range src.ProjectModes {
			dst.ProjectModes[k] = v
		}
	}
	if rawQueue, ok := fields["queue"]; ok {
		var qFields map[string]json.RawMessage
		if json.Unmarshal(rawQueue, &qFields) == nil {
			if _, ok := qFields["order"]; ok && src.Queue.Order.IsValid() {
				dst.Queue.Order = src.Queue.Order
			}
			if _, ok := qFields["auto_advance"]; ok {
				dst.Queue.AutoAdvance = src.Queue.AutoAdvance
			}
			if _, ok := qFields["boost_escalated"]; ok {
				dst.Queue.BoostEscalated = src.Queue.BoostEscalated
			}
			if _, ok := qFields["boost_ask"]; ok {
				dst.Queue.BoostAsk = src.Queue.BoostAsk
			}
			if _, ok := qFields["project_priorities"]; ok {
				if dst.Queue.ProjectPriorities == nil {
					dst.Queue.ProjectPriorities = map[string]ItemPriority{}
				}
				for k, v := range src.Queue.ProjectPriorities {
					dst.Queue.ProjectPriorities[k] = v
				}
			}
		}
	}
	if _, ok := fields["sounds"]; ok {
		if dst.Sounds == nil {
			dst.Sounds = map[string]SoundAsset{}
		}
		for k, v := range src.Sounds {
			dst.Sounds[k] = v
		}
	}
	if _, ok := fields["popup_routing"]; ok {
		if src.PopupRouting.Mode.IsValid() {
			dst.PopupRouting.Mode = src.PopupRouting.Mode
		}
		dst.PopupRouting.ActiveDeviceID = strings.TrimSpace(src.PopupRouting.ActiveDeviceID)
		dst.PopupRouting.ActiveDeviceName = strings.TrimSpace(src.PopupRouting.ActiveDeviceName)
		dst.PopupRouting.UpdatedAt = strings.TrimSpace(src.PopupRouting.UpdatedAt)
	}
	if rawQuiet, ok := fields["quiet_hours"]; ok {
		mergeQuietHours(&dst.QuietHours, src.QuietHours, rawQuiet)
	}
}

func mergeQuietHours(dst *QuietHoursConfig, src QuietHoursConfig, raw json.RawMessage) {
	var qFields map[string]json.RawMessage
	if json.Unmarshal(raw, &qFields) != nil {
		return
	}
	if _, ok := qFields["enabled"]; ok {
		dst.Enabled = src.Enabled
	}
	if _, ok := qFields["start"]; ok && strings.TrimSpace(src.Start) != "" {
		dst.Start = strings.TrimSpace(src.Start)
	}
	if _, ok := qFields["end"]; ok && strings.TrimSpace(src.End) != "" {
		dst.End = strings.TrimSpace(src.End)
	}
	if _, ok := qFields["timezone"]; ok {
		dst.Timezone = strings.TrimSpace(src.Timezone)
	}
	if _, ok := qFields["allow_urgent"]; ok {
		dst.AllowUrgent = src.AllowUrgent
	}
	if _, ok := qFields["summary_on_end"]; ok {
		dst.SummaryOnEnd = src.SummaryOnEnd
	}
}

func applyEnvOverrides(cfg *Config, getenv func(string) string) configLayerFlags {
	var flags configLayerFlags
	setStr := func(suffix string, dst *string) bool {
		if v := strings.TrimSpace(getenv(EnvKey(suffix))); v != "" {
			*dst = v
			return true
		}
		return false
	}
	setStr("LISTEN", &cfg.Listen)
	if setStr("SERVER", &cfg.Server) {
		flags.setServer = true
	}
	if setStr("TOKEN", &cfg.Token) {
		flags.setToken = true
	}
	if setStr("PROFILE", &cfg.Profile) {
		flags.setProfile = true
		flags.profileVal = cfg.Profile
	}
	setStr("PUBLIC_URL", &cfg.PublicURL)
	if v := strings.TrimSpace(getenv(EnvKey("SYNC_ON_PUSH"))); v != "" {
		cfg.SyncOnPush = strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes")
	}
	if v := strings.TrimSpace(getenv(EnvKey("BROWSER_OPEN"))); v != "" {
		if p, ok := ParseBrowserOpenPolicy(v); ok {
			cfg.BrowserOpen = p
		}
	} else if v := strings.TrimSpace(getenv(EnvKey("OPEN_BROWSER"))); v != "" {
		if p, ok := ParseBrowserOpenPolicy(v); ok {
			cfg.BrowserOpen = p
		}
	}
	if v := strings.TrimSpace(getenv(EnvKey("WORKSPACES"))); v != "" {
		if mounts := ParseWorkspaceSpecs(v); len(mounts) > 0 {
			cfg.Workspaces = mounts
		}
	}
	applyDatabaseEnvOverrides(&cfg.Database, getenv)
	applyAuthEnvOverrides(&cfg.Auth, getenv)
	applyStorageEnvOverrides(&cfg.Storage, getenv)
	applyDesktopEnvOverrides(&cfg.Desktop, getenv)
	return flags
}

func applyStorageEnvOverrides(st *StorageConfig, getenv func(string) string) {
	setStr := func(suffix string, dst *string) {
		if v := strings.TrimSpace(getenv(EnvKey(suffix))); v != "" {
			*dst = v
		}
	}
	setStr("STORAGE_DRIVER", &st.Driver)
	setStr("S3_ENDPOINT", &st.S3.Endpoint)
	setStr("S3_PUBLIC_ENDPOINT", &st.S3.PublicEndpoint)
	setStr("S3_REGION", &st.S3.Region)
	setStr("S3_BUCKET", &st.S3.Bucket)
	setStr("S3_ACCESS_KEY", &st.S3.AccessKey)
	setStr("S3_SECRET_KEY", &st.S3.SecretKey)
	setStr("S3_PREFIX", &st.S3.Prefix)

	if v := strings.TrimSpace(getenv(EnvKey("S3_PATH_STYLE"))); v != "" {
		b := strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes")
		st.S3.ForcePathStyle = &b
	}
	if v := strings.TrimSpace(getenv(EnvKey("S3_DIRECT_UPLOAD"))); v != "" {
		b := strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes")
		st.S3.DirectUpload = &b
	}
	if v := strings.TrimSpace(getenv(EnvKey("MAX_FILE_MB"))); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			st.MaxFileMB = n
		}
	}
	if v := strings.TrimSpace(getenv(EnvKey("MAX_ARCHIVE_MB"))); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			st.MaxArchiveMB = n
		}
	}
}

func applyDesktopEnvOverrides(d *DesktopConfig, getenv func(string) string) {
	if v := strings.TrimSpace(getenv(EnvKey("DESKTOP_MODE"))); v != "" {
		m := DesktopMode(strings.ToLower(v))
		if m.IsValid() {
			d.Mode = m
		}
	}
	if v := strings.TrimSpace(getenv(EnvKey("CACHE_DIR"))); v != "" {
		d.CacheDir = v
	}
	if v := strings.TrimSpace(getenv(EnvKey("CACHE_MAX_MB"))); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			d.CacheMaxMB = n
		}
	}
	if v := strings.TrimSpace(getenv(EnvKey("DESKTOP_LOCAL_LISTEN"))); v != "" {
		d.LocalListen = v
	}
	if v := strings.TrimSpace(getenv(EnvKey("DESKTOP_GATEWAY_PORT"))); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 65535 {
			d.GatewayPort = n
		}
	}
}

func normalizeConfig(cfg *Config) {
	if cfg.Listen == "" {
		cfg.Listen = DefaultListenAddr
	}
	if cfg.BrowserOpen != "" {
		if p, ok := ParseBrowserOpenPolicy(string(cfg.BrowserOpen)); ok {
			cfg.BrowserOpen = p
		} else {
			cfg.BrowserOpen = BrowserOpenNever
		}
	}
	if cfg.Storage.MaxFileMB <= 0 {
		cfg.Storage.MaxFileMB = DefaultMaxFileMB
	}
	if cfg.Storage.MaxArchiveMB <= 0 {
		cfg.Storage.MaxArchiveMB = DefaultMaxArchiveMB
	}
	if !cfg.Desktop.Mode.IsValid() {
		cfg.Desktop.Mode = DesktopModeAuto
	}
	if cfg.Desktop.CacheMaxMB <= 0 {
		cfg.Desktop.CacheMaxMB = DefaultDesktopCacheMaxMB
	}
	if cfg.Desktop.LocalListen == "" {
		cfg.Desktop.LocalListen = DefaultListenAddr
	}
	if cfg.Desktop.GatewayPort <= 0 || cfg.Desktop.GatewayPort > 65535 {
		cfg.Desktop.GatewayPort = DefaultDesktopGatewayPort
	}
	cfg.Desktop.WindowsNotifyBridge = cfg.Desktop.WindowsNotifyBridge.Clone()
	if !cfg.Mode.DefaultMode.IsValid() {
		cfg.Mode.DefaultMode = ModeManual
	}
	if cfg.Mode.AutoReply == "" {
		cfg.Mode.AutoReply = DefaultModeConfig().AutoReply
	}
	if cfg.Mode.ProjectModes == nil {
		cfg.Mode.ProjectModes = map[string]RoutingMode{}
	}
	if !cfg.Mode.Queue.Order.IsValid() {
		cfg.Mode.Queue = DefaultQueueConfig()
	}
	if cfg.Mode.Queue.ProjectPriorities == nil {
		cfg.Mode.Queue.ProjectPriorities = map[string]ItemPriority{}
	}
	if cfg.Mode.Sounds == nil {
		cfg.Mode.Sounds = map[string]SoundAsset{}
	}
	if !cfg.Mode.PopupRouting.Mode.IsValid() {
		cfg.Mode.PopupRouting.Mode = PopupRoutingFollowActive
	}
	cfg.Mode.QuietHours = NormalizeQuietHoursConfig(cfg.Mode.QuietHours)
	cfg.Notifications = NormalizeNotificationHubConfig(cfg.Notifications)
}

// SaveConfig 将配置以 0600 权限原子写入磁盘，避免 Token 或 S3 Secret 泄露或半写损坏。
func SaveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("mkdir config dir: %w", err)
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	raw = append(raw, '\n')

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// GenerateToken 生成 32 字节（64 位十六进制）高熵随机鉴权 Token。
func GenerateToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
