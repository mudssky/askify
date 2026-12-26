package core

import (
	"strings"
	"time"
)

// 认证模式常量：
// - single（默认）：单人免鉴权（loopback）或单一共享 Token，保持零配置开箱体验；
// - multi-user：团队多用户模式，支持内置账号、钉钉 OAuth 2.0 与个人 PAT，按 user_id 硬隔离。
const (
	AuthModeSingle    = "single"
	AuthModeMultiUser = "multi-user"

	DefaultAuthSessionDays = 30
	MinAuthSessionDays     = 1
	MaxAuthSessionDays     = 365
)

// DingTalkAuthConfig 配置钉钉开放平台 OAuth 2.0 扫码/一键登录（纯标准库 HTTP，零重型 SDK）。
type DingTalkAuthConfig struct {
	Enabled      *bool    `json:"enabled,omitempty"`
	ClientID     string   `json:"client_id,omitempty"`
	ClientSecret string   `json:"client_secret,omitempty"`
	RedirectURL  string   `json:"redirect_url,omitempty"`
	CorpID       string   `json:"corp_id,omitempty"`
	AutoCreate   *bool    `json:"auto_create,omitempty"`
	AdminUnions  []string `json:"admin_unions,omitempty"`
}

// IsConfigured 判断钉钉 OAuth 是否具备必要凭据且处于启用状态。
func (d DingTalkAuthConfig) IsConfigured() bool {
	if d.Enabled != nil && !*d.Enabled {
		return false
	}
	return strings.TrimSpace(d.ClientID) != "" && strings.TrimSpace(d.ClientSecret) != ""
}

// EffectiveAutoCreate 返回首次钉钉登录是否自动创建普通成员账号（默认 true）。
func (d DingTalkAuthConfig) EffectiveAutoCreate() bool {
	if d.AutoCreate == nil {
		return true
	}
	return *d.AutoCreate
}

// EffectiveRedirectURL 返回钉钉 OAuth 回调 URL；未显式填写时自动按 publicURL 推导。
func (d DingTalkAuthConfig) EffectiveRedirectURL(publicURL string) string {
	if raw := strings.TrimSpace(d.RedirectURL); raw != "" {
		return raw
	}
	base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
	if base == "" {
		return ""
	}
	return base + "/api/auth/dingtalk/callback"
}

// Clone 深拷贝 DingTalkAuthConfig。
func (d DingTalkAuthConfig) Clone() DingTalkAuthConfig {
	cp := d
	if d.Enabled != nil {
		b := *d.Enabled
		cp.Enabled = &b
	}
	if d.AutoCreate != nil {
		b := *d.AutoCreate
		cp.AutoCreate = &b
	}
	if d.AdminUnions != nil {
		cp.AdminUnions = append([]string(nil), d.AdminUnions...)
	}
	return cp
}

// AuthConfig 控制服务端身份认证模式与登录提供方。
type AuthConfig struct {
	Mode                   string             `json:"mode,omitempty"`
	SessionDays            int                `json:"session_days,omitempty"`
	BootstrapAdminUsername string             `json:"bootstrap_admin_username,omitempty"`
	BootstrapAdminPassword string             `json:"bootstrap_admin_password,omitempty"`
	DingTalk               DingTalkAuthConfig `json:"dingtalk,omitzero"`
}

// EffectiveMode 返回规范化后的认证模式（默认 single）。
func (a AuthConfig) EffectiveMode() string {
	switch strings.ToLower(strings.TrimSpace(a.Mode)) {
	case AuthModeMultiUser, "multi", "team":
		return AuthModeMultiUser
	default:
		return AuthModeSingle
	}
}

// IsMultiUser 判断是否启用了多用户团队模式。
func (a AuthConfig) IsMultiUser() bool {
	return a.EffectiveMode() == AuthModeMultiUser
}

// EffectiveSessionTTL 返回 Web 会话 Cookie 有效期（默认 30 天）。
func (a AuthConfig) EffectiveSessionTTL() time.Duration {
	days := a.SessionDays
	if days < MinAuthSessionDays {
		days = DefaultAuthSessionDays
	}
	if days > MaxAuthSessionDays {
		days = MaxAuthSessionDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// Clone 深拷贝 AuthConfig。
func (a AuthConfig) Clone() AuthConfig {
	cp := a
	cp.DingTalk = a.DingTalk.Clone()
	return cp
}
