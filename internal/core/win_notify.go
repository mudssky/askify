package core

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// WindowsNotifyFilterMode 控制 Windows 系统通知接管的默认过滤策略。
type WindowsNotifyFilterMode string

const (
	// WinNotifyModeWhitelist 默认模式：仅接管用户显式加入白名单的应用，隐私最克制。
	WinNotifyModeWhitelist WindowsNotifyFilterMode = "whitelist"
	// WinNotifyModeBlacklist 全量接管模式：接管除黑名单静音应用外的全部 Windows 通知。
	WinNotifyModeBlacklist WindowsNotifyFilterMode = "blacklist"
)

// IsValid 判断 Windows 通知过滤模式是否合法。
func (m WindowsNotifyFilterMode) IsValid() bool {
	switch m {
	case WinNotifyModeWhitelist, WinNotifyModeBlacklist:
		return true
	default:
		return false
	}
}

const (
	// DefaultWinNotifyDedupeSeconds 同应用同标题高频刷屏时的默认折叠冷却窗口（秒）。
	DefaultWinNotifyDedupeSeconds = 30
	// MaxWinNotifyDedupeSeconds 允许配置的最大折叠冷却窗口（秒）。
	MaxWinNotifyDedupeSeconds = 600
	// RedactedSensitivePlaceholder 命中敏感验证码/口令规则时替代原正文的脱敏提示。
	RedactedSensitivePlaceholder = "••••••（已隐藏敏感验证码或口令内容）"
	// UnidentifiedWinAppName 当未打包 Win32 / Electron 应用的 WinRT AppInfo 返回为空时的兜底来源名。
	UnidentifiedWinAppName = "Windows Desktop App"
)

// WindowsNotifyBridgeConfig 保存本机 Windows 系统通知接管与隐私护栏配置（仅本机生效，绝不跨设备同步）。
type WindowsNotifyBridgeConfig struct {
	Enabled                bool                    `json:"enabled"`
	Mode                   WindowsNotifyFilterMode `json:"mode,omitempty"`
	AllowedApps            []string                `json:"allowed_apps,omitempty"`
	BlockedApps            []string                `json:"blocked_apps,omitempty"`
	SyncToNoticeCenter     *bool                   `json:"sync_to_notice_center,omitempty"`
	ForwardToHubApps       []string                `json:"forward_to_hub_apps,omitempty"`
	RemoveFromActionCenter *bool                   `json:"remove_from_action_center,omitempty"`
	RedactSensitive        *bool                   `json:"redact_sensitive,omitempty"`
	CustomRedactKeywords   []string                `json:"custom_redact_keywords,omitempty"`
	DedupeWindowSeconds    int                     `json:"dedupe_window_seconds,omitempty"`
}

// DefaultWindowsNotifyBridgeConfig 返回默认关闭、白名单优先、接管非敏感通知自动入通知记录且开启敏感脱敏的安全基线。
func DefaultWindowsNotifyBridgeConfig() WindowsNotifyBridgeConfig {
	syncToNoticeCenter := true
	removeOriginal := true
	redactSensitive := true
	return WindowsNotifyBridgeConfig{
		Enabled:                false,
		Mode:                   WinNotifyModeWhitelist,
		SyncToNoticeCenter:     &syncToNoticeCenter,
		RemoveFromActionCenter: &removeOriginal,
		RedactSensitive:        &redactSensitive,
		DedupeWindowSeconds:    DefaultWinNotifyDedupeSeconds,
	}
}

// EffectiveMode 返回合法生效的接管模式（缺省回退 whitelist）。
func (c WindowsNotifyBridgeConfig) EffectiveMode() WindowsNotifyFilterMode {
	if c.Mode.IsValid() {
		return c.Mode
	}
	return WinNotifyModeWhitelist
}

// EffectiveSyncToNoticeCenter 返回接管到的非敏感通知是否自动写入 Askify 通知中心与通知记录（默认 true）。
// 命中 2FA 验证码或自定义敏感词时，无论此开关如何都强制仅本机脱敏展示、绝不上传中心服。
func (c WindowsNotifyBridgeConfig) EffectiveSyncToNoticeCenter() bool {
	if c.SyncToNoticeCenter == nil {
		return true
	}
	return *c.SyncToNoticeCenter
}

// EffectiveRemoveFromActionCenter 返回接管后是否从 Windows 操作中心移除原通知（默认 true）。
func (c WindowsNotifyBridgeConfig) EffectiveRemoveFromActionCenter() bool {
	if c.RemoveFromActionCenter == nil {
		return true
	}
	return *c.RemoveFromActionCenter
}

// EffectiveRedactSensitive 返回是否开启 2FA/验证码等敏感正文脱敏（默认 true）。
func (c WindowsNotifyBridgeConfig) EffectiveRedactSensitive() bool {
	if c.RedactSensitive == nil {
		return true
	}
	return *c.RedactSensitive
}

// EffectiveDedupeWindowSeconds 返回同应用高频刷屏折叠冷却秒数（默认 30s，范围 0-600s）。
func (c WindowsNotifyBridgeConfig) EffectiveDedupeWindowSeconds() int {
	if c.DedupeWindowSeconds < 0 {
		return 0
	}
	if c.DedupeWindowSeconds == 0 {
		return DefaultWinNotifyDedupeSeconds
	}
	return min(c.DedupeWindowSeconds, MaxWinNotifyDedupeSeconds)
}

// Clone 返回 WindowsNotifyBridgeConfig 的深拷贝。
func (c WindowsNotifyBridgeConfig) Clone() WindowsNotifyBridgeConfig {
	cp := c
	if c.SyncToNoticeCenter != nil {
		v := *c.SyncToNoticeCenter
		cp.SyncToNoticeCenter = &v
	}
	if c.RemoveFromActionCenter != nil {
		v := *c.RemoveFromActionCenter
		cp.RemoveFromActionCenter = &v
	}
	if c.RedactSensitive != nil {
		v := *c.RedactSensitive
		cp.RedactSensitive = &v
	}
	cp.AllowedApps = normalizeWinAppList(c.AllowedApps)
	cp.BlockedApps = normalizeWinAppList(c.BlockedApps)
	cp.ForwardToHubApps = normalizeWinAppList(c.ForwardToHubApps)
	cp.CustomRedactKeywords = normalizeWinAppList(c.CustomRedactKeywords)
	cp.Mode = c.EffectiveMode()
	if cp.DedupeWindowSeconds <= 0 {
		cp.DedupeWindowSeconds = DefaultWinNotifyDedupeSeconds
	} else {
		cp.DedupeWindowSeconds = min(cp.DedupeWindowSeconds, MaxWinNotifyDedupeSeconds)
	}
	return cp
}

// WindowsCapturedNotification 描述一条从 Windows 操作中心捕获到的原始 Toast 通知。
type WindowsCapturedNotification struct {
	ID        uint32    `json:"id"`
	AppID     string    `json:"app_id,omitempty"`
	AppName   string    `json:"app_name"`
	Title     string    `json:"title"`
	Body      string    `json:"body,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// WindowsNotifyDecision 是隐私护栏与过滤管线对单条 Windows 通知的裁决结果。
type WindowsNotifyDecision struct {
	TakeOver       bool   `json:"take_over"`
	ForwardToHub   bool   `json:"forward_to_hub"`
	RemoveOriginal bool   `json:"remove_original"`
	Redacted       bool   `json:"redacted"`
	RedactedReason string `json:"redacted_reason,omitempty"`
	SkipReason     string `json:"skip_reason,omitempty"`
	DisplayTitle   string `json:"display_title"`
	DisplayBody    string `json:"display_body,omitempty"`
}

var (
	sensitiveKeywordHints = []string{
		"验证码",
		"动态码",
		"校验码",
		"安全码",
		"短信码",
		"登录码",
		"确认码",
		"一次性密码",
		"动态口令",
		"verification code",
		"security code",
		"passcode",
		"one-time password",
		"one time password",
		"2fa",
		"mfa",
		"otp",
		"auth code",
		"login code",
		"pin code",
	}
	sensitiveCodeDigitPattern = regexp.MustCompile(`(?i)\b\d{4,8}\b`)
)

// IsAskifySelfApp 判断捕获到的通知是否来自 Askify 自身，防止自发自收造成死循环。
func IsAskifySelfApp(appID, appName string) bool {
	check := func(raw string) bool {
		low := strings.ToLower(strings.TrimSpace(raw))
		if low == "" {
			return false
		}
		return low == AppName ||
			low == "askify desktop" ||
			strings.Contains(low, "mudssky.askify") ||
			strings.HasSuffix(low, "\\askify.exe") ||
			strings.HasSuffix(low, "\\askify-desktop.exe") ||
			strings.HasSuffix(low, "\\askify-desktop-windows-amd64.exe")
	}
	return check(appID) || check(appName)
}

// EvaluateWindowsNotification 对捕获到的 Windows 系统通知执行环路防护、黑白名单过滤、
// 敏感验证码脱敏与「默认仅本机消费、显式白名单才同步中心服」隐私裁决。
func EvaluateWindowsNotification(cfg WindowsNotifyBridgeConfig, notif WindowsCapturedNotification) WindowsNotifyDecision {
	title := strings.TrimSpace(notif.Title)
	body := strings.TrimSpace(notif.Body)
	if title == "" && body != "" {
		title = body
		body = ""
	}
	if title == "" {
		title = strings.TrimSpace(notif.AppName)
	}

	if IsAskifySelfApp(notif.AppID, notif.AppName) {
		return WindowsNotifyDecision{
			TakeOver:     false,
			SkipReason:   "self_app",
			DisplayTitle: title,
			DisplayBody:  body,
		}
	}
	if !cfg.Enabled {
		return WindowsNotifyDecision{
			TakeOver:     false,
			SkipReason:   "disabled",
			DisplayTitle: title,
			DisplayBody:  body,
		}
	}

	mode := cfg.EffectiveMode()
	// 部分未打包 Win32 / Electron 应用在 WinRT UserNotificationListener 中 AppInfo 为空，
	// 兜底用通知标题参与规则匹配，便于用户按应用名（如 Orca）精确加白。
	fallbackTitle := ""
	if strings.TrimSpace(notif.AppID) == "" && (strings.TrimSpace(notif.AppName) == "" || strings.EqualFold(strings.TrimSpace(notif.AppName), UnidentifiedWinAppName)) {
		fallbackTitle = title
	}
	if mode == WinNotifyModeWhitelist {
		if !matchesWinAppRuleWithFallback(notif.AppID, notif.AppName, fallbackTitle, cfg.AllowedApps) {
			return WindowsNotifyDecision{
				TakeOver:     false,
				SkipReason:   "not_in_whitelist",
				DisplayTitle: title,
				DisplayBody:  body,
			}
		}
	} else if matchesWinAppRuleWithFallback(notif.AppID, notif.AppName, fallbackTitle, cfg.BlockedApps) {
		return WindowsNotifyDecision{
			TakeOver:     false,
			SkipReason:   "blocked_app",
			DisplayTitle: title,
			DisplayBody:  body,
		}
	}

	displayTitle, displayBody, redacted, redactedReason := applySensitiveRedaction(
		cfg, notif.AppName, title, body,
	)

	// 强制隐私红线：命中 2FA/敏感词脱敏时绝不上传中心服；
	// 非敏感接管通知默认自动写入 Askify 通知中心与通知记录（关闭 SyncToNoticeCenter 后仅显式 ForwardToHubApps 同步）。
	forwardToHub := !redacted && (cfg.EffectiveSyncToNoticeCenter() || matchesWinAppRule(notif.AppID, notif.AppName, cfg.ForwardToHubApps))

	return WindowsNotifyDecision{
		TakeOver:       true,
		ForwardToHub:   forwardToHub,
		RemoveOriginal: cfg.EffectiveRemoveFromActionCenter(),
		Redacted:       redacted,
		RedactedReason: redactedReason,
		DisplayTitle:   displayTitle,
		DisplayBody:    displayBody,
	}
}

func applySensitiveRedaction(
	cfg WindowsNotifyBridgeConfig,
	appName, title, body string,
) (displayTitle, displayBody string, redacted bool, reason string) {
	displayTitle = title
	displayBody = body
	if !cfg.EffectiveRedactSensitive() {
		return displayTitle, displayBody, false, ""
	}
	hitReason, hit := detectSensitiveNotification(title, body, cfg.CustomRedactKeywords)
	if !hit {
		return displayTitle, displayBody, false, ""
	}
	// 若标题本身包含疑似验证码数字，则替换为通用标题；否则保留标题、隐藏正文
	if sensitiveCodeDigitPattern.MatchString(displayTitle) {
		if trimmedApp := strings.TrimSpace(appName); trimmedApp != "" {
			displayTitle = trimmedApp + " 安全验证提醒"
		} else {
			displayTitle = "安全验证提醒"
		}
	}
	return displayTitle, RedactedSensitivePlaceholder, true, hitReason
}

func detectSensitiveNotification(title, body string, customKeywords []string) (string, bool) {
	combined := strings.ToLower(title + "\n" + body)
	for _, kw := range customKeywords {
		trimmed := strings.ToLower(strings.TrimSpace(kw))
		if trimmed != "" && strings.Contains(combined, trimmed) {
			return "custom_keyword:" + trimmed, true
		}
	}
	for _, hint := range sensitiveKeywordHints {
		if strings.Contains(combined, hint) {
			return "sensitive_keyword:" + hint, true
		}
	}
	return "", false
}

func matchesWinAppRule(appID, appName string, rules []string) bool {
	return matchesWinAppRuleWithFallback(appID, appName, "", rules)
}

func matchesWinAppRuleWithFallback(appID, appName, fallbackTitle string, rules []string) bool {
	if len(rules) == 0 {
		return false
	}
	idLow := strings.ToLower(strings.TrimSpace(appID))
	nameLow := strings.ToLower(strings.TrimSpace(appName))
	titleLow := strings.ToLower(strings.TrimSpace(fallbackTitle))
	for _, rule := range rules {
		r := strings.ToLower(strings.TrimSpace(rule))
		if r == "" {
			continue
		}
		if r == "*" {
			return true
		}
		if idLow != "" && (idLow == r || strings.Contains(idLow, r)) {
			return true
		}
		if nameLow != "" && (nameLow == r || strings.Contains(nameLow, r)) {
			return true
		}
		if titleLow != "" && strings.Contains(titleLow, r) {
			return true
		}
	}
	return false
}

func normalizeWinAppList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, item := range in {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if !slices.ContainsFunc(out, func(existing string) bool {
			return strings.EqualFold(existing, trimmed)
		}) {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
