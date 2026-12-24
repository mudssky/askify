package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/argon2"
)

// UserRole 标识多用户模式下的账号角色。
type UserRole string

const (
	UserRoleAdmin  UserRole = "admin"
	UserRoleMember UserRole = "member"

	// PersonalTokenPrefix 是个人访问令牌（PAT）的统一明文前缀，便于 CLI / 密钥扫描识别。
	PersonalTokenPrefix = "askify_pat_"
	// SessionCookieName 是多用户模式 Web 会话 Cookie 名称（与单人 askify_token 区分）。
	SessionCookieName = "askify_session"
)

// 多用户鉴权与管理常用错误。
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrConflict     = errors.New("conflict")
)

// IsValid 校验角色是否合法。
func (r UserRole) IsValid() bool {
	return r == UserRoleAdmin || r == UserRoleMember
}

// User 表示持久化在 SQLite 中的多用户账号记录。
type User struct {
	ID              string     `json:"id"`
	Username        string     `json:"username"`
	DisplayName     string     `json:"display_name"`
	AvatarURL       string     `json:"avatar_url,omitempty"`
	Role            UserRole   `json:"role"`
	PasswordHash    string     `json:"-"`
	DingTalkUnionID string     `json:"dingtalk_union_id,omitempty"`
	DingTalkOpenID  string     `json:"dingtalk_open_id,omitempty"`
	Disabled        bool       `json:"disabled"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	LastLoginAt     *time.Time `json:"last_login_at,omitempty"`
}

// UserSummary 是面向前端与管理员控制台的脱敏成员视图（永不暴露密码哈希）。
type UserSummary struct {
	ID               string     `json:"id"`
	Username         string     `json:"username"`
	DisplayName      string     `json:"display_name"`
	AvatarURL        string     `json:"avatar_url,omitempty"`
	Role             UserRole   `json:"role"`
	HasPassword      bool       `json:"has_password"`
	DingTalkBound    bool       `json:"dingtalk_bound"`
	Disabled         bool       `json:"disabled"`
	ActiveTokenCount int        `json:"active_token_count"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	LastLoginAt      *time.Time `json:"last_login_at,omitempty"`
}

// Summary 返回脱敏后的成员摘要。
func (u *User) Summary(activeTokens int) UserSummary {
	if u == nil {
		return UserSummary{}
	}
	return UserSummary{
		ID:               u.ID,
		Username:         u.Username,
		DisplayName:      u.DisplayName,
		AvatarURL:        u.AvatarURL,
		Role:             u.Role,
		HasPassword:      u.PasswordHash != "",
		DingTalkBound:    strings.TrimSpace(u.DingTalkUnionID) != "",
		Disabled:         u.Disabled,
		ActiveTokenCount: activeTokens,
		CreatedAt:        u.CreatedAt,
		UpdatedAt:        u.UpdatedAt,
		LastLoginAt:      u.LastLoginAt,
	}
}

// UserSession 表示 Web 登录后的服务端持久化会话。
type UserSession struct {
	ID         string    `json:"id"`
	UserID     string    `json:"user_id"`
	TokenHash  string    `json:"-"`
	UserAgent  string    `json:"user_agent,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Current    bool      `json:"current,omitempty"`
}

// PersonalAccessToken 表示成员自主签发的个人访问令牌（用于 CLI / MCP / 桌面端）。
type PersonalAccessToken struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	TokenHash  string     `json:"-"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// CreatedPersonalAccessToken 包含创建时一次性返回的明文令牌。
type CreatedPersonalAccessToken struct {
	Token     PersonalAccessToken `json:"token"`
	Plaintext string              `json:"plaintext"`
}

// CreateUserInput 是创建本地成员或初始化管理员时的输入。
type CreateUserInput struct {
	Username        string
	DisplayName     string
	Password        string
	Role            UserRole
	AvatarURL       string
	DingTalkUnionID string
	DingTalkOpenID  string
}

// UpdateUserInput 是管理员更新成员信息或成员修改个人资料时的输入。
type UpdateUserInput struct {
	DisplayName *string
	AvatarURL   *string
	Role        *UserRole
	Disabled    *bool
	NewPassword *string
}

// DingTalkProfile 表示从钉钉 /v1.0/contact/users/me 拉取的规范用户资料。
type DingTalkProfile struct {
	UnionID   string `json:"unionId"`
	OpenID    string `json:"openId"`
	Nick      string `json:"nick"`
	AvatarURL string `json:"avatarUrl"`
	Mobile    string `json:"mobile"`
	Email     string `json:"email"`
}

// UserInvite 表示管理员生成的成员邀请链接记录（支持限定角色、使用次数与过期时间）。
type UserInvite struct {
	ID              string     `json:"id"`
	Code            string     `json:"code"`
	Role            UserRole   `json:"role"`
	Note            string     `json:"note,omitempty"`
	MaxUses         int        `json:"max_uses"`
	UsedCount       int        `json:"used_count"`
	CreatedByUserID string     `json:"created_by_user_id"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// IsUsable 判断邀请码当前是否仍可用于注册。
func (inv *UserInvite) IsUsable(now time.Time) bool {
	if inv == nil || inv.RevokedAt != nil {
		return false
	}
	if inv.ExpiresAt != nil && now.After(*inv.ExpiresAt) {
		return false
	}
	if inv.MaxUses > 0 && inv.UsedCount >= inv.MaxUses {
		return false
	}
	return true
}

// ImportUserRecord 表示批量导入或外部用户同步的单条成员输入。
type ImportUserRecord struct {
	Username        string   `json:"username"`
	DisplayName     string   `json:"display_name,omitempty"`
	Role            UserRole `json:"role,omitempty"`
	Password        string   `json:"password,omitempty"`
	AvatarURL       string   `json:"avatar_url,omitempty"`
	DingTalkUnionID string   `json:"dingtalk_union_id,omitempty"`
	DingTalkOpenID  string   `json:"dingtalk_open_id,omitempty"`
	Disabled        *bool    `json:"disabled,omitempty"`
}

// AuthRepository 抽象多用户账号、Web 会话、个人 PAT 与邀请码的持久化契约。
// 业务层与 HTTP 层仅依赖本接口，后续接入 PostgreSQL (pgx/v5 + sqlc + goose) 时零改动切换。
type AuthRepository interface {
	HasAnyUsers(ctx context.Context) (bool, error)
	GetUserByID(ctx context.Context, id string) (*User, error)
	GetUserByUsername(ctx context.Context, username string) (*User, error)
	GetUserByDingTalkUnionID(ctx context.Context, unionID string) (*User, error)
	ListUsers(ctx context.Context) ([]UserSummary, error)
	CreateUser(ctx context.Context, input CreateUserInput) (*User, error)
	UpdateUser(ctx context.Context, id string, input UpdateUserInput) (*User, bool, error)
	AuthenticatePassword(ctx context.Context, username, password string) (*User, error)
	FindOrCreateDingTalkUser(ctx context.Context, profile DingTalkProfile, cfg DingTalkAuthConfig) (*User, bool, error)
	BindDingTalkIdentity(ctx context.Context, userID string, profile DingTalkProfile) (*User, error)
	UnbindDingTalkIdentity(ctx context.Context, userID string) (*User, error)
	CreateSession(ctx context.Context, userID, userAgent string, ttl time.Duration) (string, *UserSession, error)
	ValidateSession(ctx context.Context, rawToken string) (*User, error)
	DeleteSession(ctx context.Context, rawToken string) error
	ListUserSessions(ctx context.Context, userID, currentRawToken string) ([]UserSession, error)
	RevokeUserSession(ctx context.Context, userID, sessionID string) error
	RevokeUserAccess(ctx context.Context, userID string) error
	CreatePersonalToken(ctx context.Context, userID, name string, expiresAt *time.Time) (*CreatedPersonalAccessToken, error)
	ListPersonalTokens(ctx context.Context, userID string) ([]PersonalAccessToken, error)
	ValidatePersonalToken(ctx context.Context, rawToken string) (*User, error)
	RevokePersonalToken(ctx context.Context, userID, tokenID string) error
	CreateInvite(ctx context.Context, createdByUserID string, role UserRole, note string, maxUses int, ttl time.Duration) (*UserInvite, error)
	ListInvites(ctx context.Context) ([]UserInvite, error)
	GetInviteByCode(ctx context.Context, code string) (*UserInvite, error)
	RevokeInvite(ctx context.Context, inviteID string) error
	RegisterWithInvite(ctx context.Context, code, username, displayName, password string) (*User, error)
	ImportUsers(ctx context.Context, records []ImportUserRecord, updateExisting bool) (ImportUsersResult, []string)
}

// ImportUsersResult 汇总批量导入/同步的结果计数与错误明细。
type ImportUsersResult struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Skipped int      `json:"skipped"`
	Errors  []string `json:"errors,omitempty"`
}

// NormalizeUsername 规范化并校验登录用户名（允许字母、数字、点、下划线、短横线，3~48 位）。
func NormalizeUsername(raw string) (string, error) {
	u := strings.ToLower(strings.TrimSpace(raw))
	if len(u) < 2 || len(u) > 48 {
		return "", fmt.Errorf("%w: username must be 2..48 characters", ErrInvalidInput)
	}
	for _, r := range u {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			continue
		}
		return "", fmt.Errorf("%w: username contains invalid character %q", ErrInvalidInput, r)
	}
	if u == DefaultUserID {
		return "", fmt.Errorf("%w: username %q is reserved", ErrInvalidInput, u)
	}
	return u, nil
}

// DeriveUsernameFromDingTalk 根据钉钉资料生成合法的基础用户名，供首次登录自动建号使用。
func DeriveUsernameFromDingTalk(p DingTalkProfile) string {
	candidates := []string{}
	if email := strings.TrimSpace(p.Email); email != "" {
		if idx := strings.IndexByte(email, '@'); idx > 0 {
			candidates = append(candidates, email[:idx])
		}
	}
	if nick := strings.TrimSpace(p.Nick); nick != "" {
		candidates = append(candidates, nick)
	}
	for _, raw := range candidates {
		var b strings.Builder
		for _, r := range strings.ToLower(raw) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
				b.WriteRune(r)
			} else if unicode.IsSpace(r) {
				b.WriteByte('_')
			}
		}
		s := strings.Trim(b.String(), "._-")
		if len(s) >= 2 && s != DefaultUserID {
			if len(s) > 32 {
				s = s[:32]
			}
			return s
		}
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(p.UnionID)))
	return "dt_" + hex.EncodeToString(sum[:4])
}

const (
	argon2Time    uint32 = 2
	argon2Memory  uint32 = 19 * 1024 // 19 MiB（OWASP 推荐最小基线，兼顾 512m 容器内存安全）
	argon2Threads uint8  = 1
	argon2KeyLen  uint32 = 32
	argon2SaltLen        = 16
)

// HashPassword 使用 Argon2id（OWASP 推荐标准 PHC 编码格式，零 CGO，无 72 字节密码截断限制）生成密码哈希。
func HashPassword(plain string) (string, error) {
	if len(plain) < 6 {
		return "", fmt.Errorf("%w: password must be at least 6 characters", ErrInvalidInput)
	}
	if len(plain) > 256 {
		return "", fmt.Errorf("%w: password exceeds 256 bytes limit", ErrInvalidInput)
	}
	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	derived := argon2.IDKey([]byte(plain), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(derived)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argon2Memory, argon2Time, argon2Threads, b64Salt, b64Hash), nil
}

// VerifyPassword 校验明文密码与 Argon2id PHC 哈希是否匹配（常数时间比对防计时侧信道）。
func VerifyPassword(encoded, plain string) bool {
	if encoded == "" || plain == "" {
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var mem, timeCost uint32
	var threads uint8
	for kv := range strings.SplitSeq(parts[3], ",") {
		pair := strings.SplitN(kv, "=", 2)
		if len(pair) != 2 {
			return false
		}
		n, err := strconv.ParseUint(pair[1], 10, 32)
		if err != nil {
			return false
		}
		switch pair[0] {
		case "m":
			mem = uint32(n)
		case "t":
			timeCost = uint32(n)
		case "p":
			if n == 0 || n > 255 {
				return false
			}
			threads = uint8(n)
		}
	}
	if mem == 0 || timeCost == 0 || threads == 0 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false
	}
	wantHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(wantHash) == 0 {
		return false
	}
	gotHash := argon2.IDKey([]byte(plain), salt, timeCost, mem, threads, uint32(len(wantHash)))
	return subtle.ConstantTimeCompare(gotHash, wantHash) == 1
}

// HashSecretToken 计算高熵令牌（Session Cookie / PAT）的 SHA-256 十六进制摘要，数据库仅落盘摘要。
func HashSecretToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// GenerateOpaqueToken 生成带前缀的 256-bit 加密安全随机令牌。
func GenerateOpaqueToken(prefix string) (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate opaque token: %w", err)
	}
	return prefix + hex.EncodeToString(buf), nil
}

// GenerateEntityID 生成短随机实体 ID（如 usr_xxxx / pat_xxxx / ses_xxxx）。
func GenerateEntityID(prefix string) string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return prefix + hex.EncodeToString(buf)
}
