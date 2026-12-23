package server

import (
	"context"
	"net/http"
	"strings"

	"github.com/mudssky/askify/internal/core"
)

type identityContextKey struct{}

// RequestIdentity 表示当前 HTTP / MCP 请求已校验通过的身份主体。
type RequestIdentity struct {
	UserID      string        `json:"user_id"`
	Username    string        `json:"username"`
	DisplayName string        `json:"display_name"`
	AvatarURL   string        `json:"avatar_url,omitempty"`
	Role        core.UserRole `json:"role"`
	AuthSource  string        `json:"auth_source"` // "single" | "session" | "pat"
	TokenID     string        `json:"token_id,omitempty"`
}

func withIdentity(ctx context.Context, id RequestIdentity) context.Context {
	return context.WithValue(ctx, identityContextKey{}, id)
}

func identityFromContext(ctx context.Context) (RequestIdentity, bool) {
	if ctx == nil {
		return RequestIdentity{}, false
	}
	id, ok := ctx.Value(identityContextKey{}).(RequestIdentity)
	return id, ok && id.UserID != ""
}

func identityFromRequest(r *http.Request) (RequestIdentity, bool) {
	if r == nil {
		return RequestIdentity{}, false
	}
	return identityFromContext(r.Context())
}

func (s *Server) currentAuthState() (bool, core.AuthConfig, string) {
	if s == nil {
		return false, core.AuthConfig{}, ""
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	return s.needsModeChoice, s.authCfg.Clone(), s.token
}

func (s *Server) currentAuthConfig() core.AuthConfig {
	_, cfg, _ := s.currentAuthState()
	return cfg
}

func (s *Server) currentToken() string {
	_, _, tok := s.currentAuthState()
	return tok
}

func (s *Server) isModeChoicePending() bool {
	if s == nil {
		return false
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	return s.needsModeChoice
}

func (s *Server) isMultiUser() bool {
	if s == nil || s.authRepo == nil {
		return false
	}
	needsChoice, cfg, _ := s.currentAuthState()
	return !needsChoice && cfg.IsMultiUser()
}

// ownerScopeFromRequest 返回当前请求在多用户模式下的隔离归属 ID；
// 单人模式下返回空字符串，保持全量可见与 100% 向后兼容。
func (s *Server) ownerScopeFromRequest(r *http.Request) string {
	if !s.isMultiUser() {
		return ""
	}
	if id, ok := identityFromRequest(r); ok {
		return id.UserID
	}
	return ""
}

func (s *Server) ownerScopeFromContext(ctx context.Context) string {
	if !s.isMultiUser() {
		return ""
	}
	if id, ok := identityFromContext(ctx); ok {
		return id.UserID
	}
	return ""
}

// requireAdmin 在多用户模式下校验调用方是否具备 admin 角色；单人模式恒放行。
func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !s.isMultiUser() {
		return true
	}
	id, ok := identityFromRequest(r)
	if !ok || id.Role != core.UserRoleAdmin {
		writeJSONError(w, http.StatusForbidden, "admin permission required")
		return false
	}
	return true
}

func (s *Server) authModeLabel() string {
	needsChoice, cfg, tok := s.currentAuthState()
	if needsChoice {
		return "setup"
	}
	if cfg.IsMultiUser() && s.authRepo != nil {
		return core.AuthModeMultiUser
	}
	if tok != "" {
		return "token"
	}
	return "none"
}

func (s *Server) authProviders() []string {
	if !s.isMultiUser() {
		return nil
	}
	cfg := s.currentAuthConfig()
	providers := []string{"password"}
	if cfg.DingTalk.IsConfigured() {
		providers = append(providers, "dingtalk")
	}
	return providers
}

func extractBearerOrHeaderToken(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		const prefix = "Bearer "
		if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
			if tok := strings.TrimSpace(auth[len(prefix):]); tok != "" {
				return tok
			}
		}
	}
	return strings.TrimSpace(r.Header.Get(core.AuthHeaderName))
}

func (s *Server) resolveMultiUserIdentity(r *http.Request) (RequestIdentity, bool) {
	if s.authRepo == nil {
		return RequestIdentity{}, false
	}
	if rawTok := extractBearerOrHeaderToken(r); rawTok != "" {
		u, err := s.authRepo.ValidatePersonalToken(r.Context(), rawTok)
		if err == nil && u != nil && !u.Disabled {
			tokPrefix := rawTok
			if maxPrefix := len(core.PersonalTokenPrefix) + 6; len(tokPrefix) > maxPrefix {
				tokPrefix = tokPrefix[:maxPrefix]
			}
			return RequestIdentity{
				UserID:      u.ID,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				AvatarURL:   u.AvatarURL,
				Role:        u.Role,
				AuthSource:  "pat",
				TokenID:     tokPrefix,
			}, true
		}
		return RequestIdentity{}, false
	}
	if c, err := r.Cookie(core.SessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		u, vErr := s.authRepo.ValidateSession(r.Context(), c.Value)
		if vErr == nil && u != nil && !u.Disabled {
			return RequestIdentity{
				UserID:      u.ID,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				AvatarURL:   u.AvatarURL,
				Role:        u.Role,
				AuthSource:  "session",
			}, true
		}
	}
	return RequestIdentity{}, false
}

// authMiddleware 按请求实时模式统一保护主工作台路由：
//   - 开局未初始化模式（needsModeChoice）：API/MCP 返回 401，浏览器 SPA 放行渲染模式选择向导；
//   - 单人模式：沿用单 Token 鉴权并注入默认管理员身份；
//   - 多用户模式：校验个人 PAT 或 Web Session Cookie；API/MCP 未登录返回 401 JSON，
//     浏览器访问 SPA 路由时放行前端外壳以渲染登录/初始化/邀请注册界面。
func (s *Server) authMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			needsChoice, cfg, tok := s.currentAuthState()
			if needsChoice {
				if isAPIRoute(r.URL.Path) {
					writeJSON(w, http.StatusUnauthorized, struct {
						Error           string `json:"error"`
						AuthMode        string `json:"auth_mode"`
						NeedsModeChoice bool   `json:"needs_mode_choice"`
					}{
						Error:           "setup required: choose single or multi-user mode in web UI",
						AuthMode:        "setup",
						NeedsModeChoice: true,
					})
					return
				}
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					s.handleWebUI(w, r)
					return
				}
				writeJSONError(w, http.StatusUnauthorized, "setup required")
				return
			}

			if cfg.IsMultiUser() && s.authRepo != nil {
				if id, ok := s.resolveMultiUserIdentity(r); ok {
					ctx := withIdentity(r.Context(), id)
					ctx = withClientMeta(ctx, s.extractRequestClientMeta(r))
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				if isAPIRoute(r.URL.Path) {
					writeJSON(w, http.StatusUnauthorized, struct {
						Error    string `json:"error"`
						AuthMode string `json:"auth_mode"`
					}{
						Error:    "unauthorized: sign in or provide a personal access token",
						AuthMode: core.AuthModeMultiUser,
					})
					return
				}
				// 浏览器访问 SPA 页面时渲染前端应用（由前端呈现登录/初始化/邀请页）
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					s.handleWebUI(w, r)
					return
				}
				writeJSONError(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			requireTokenMiddleware(tok)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id := RequestIdentity{
					UserID:      core.DefaultUserID,
					Username:    core.DefaultUserID,
					DisplayName: core.DefaultUserID,
					Role:        core.UserRoleAdmin,
					AuthSource:  "single",
				}
				ctx := withIdentity(r.Context(), id)
				ctx = withClientMeta(ctx, s.extractRequestClientMeta(r))
				next.ServeHTTP(w, r.WithContext(ctx))
			})).ServeHTTP(w, r)
		})
	}
}

func isAPIRoute(p string) bool {
	return strings.HasPrefix(p, "/api/") || p == "/mcp"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, rawToken string) {
	ttl := s.currentAuthConfig().EffectiveSessionTTL()
	//nolint:gosec // G124: Secure 动态跟随 TLS / X-Forwarded-Proto 以兼容内网 HTTP 与反代 HTTPS
	http.SetCookie(w, &http.Cookie{
		Name:     core.SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		MaxAge:   int(ttl.Seconds()),
	})
}

func setSingleAuthCookie(w http.ResponseWriter, r *http.Request, token string) {
	//nolint:gosec // G124: Secure 动态跟随 TLS / X-Forwarded-Proto 以兼容内网 HTTP 与反代 HTTPS
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		MaxAge:   30 * 24 * 3600,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	//nolint:gosec // G124: Secure 动态跟随 TLS / X-Forwarded-Proto
	http.SetCookie(w, &http.Cookie{
		Name:     core.SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		MaxAge:   -1,
	})
}

// claimAllLegacyData 在首个管理员创建后，将历史单人数据迁移认领到该管理员名下。
func (s *Server) claimAllLegacyData(adminUserID string) {
	if s.store != nil {
		_ = s.store.ClaimLegacyData(adminUserID)
	}
	if s.workspaces != nil {
		_ = s.workspaces.ClaimLegacyBuiltinWorkspaces(adminUserID)
	}
}

// bootstrapMultiUserAdmin 当服务端以多用户模式首次启动且提供了启动环境变量管理员凭据时，自动建号并认领历史数据。
func (s *Server) bootstrapMultiUserAdmin() {
	if !s.isMultiUser() {
		return
	}
	ctx := context.Background()
	hasUsers, err := s.authRepo.HasAnyUsers(ctx)
	if err != nil || hasUsers {
		return
	}
	u := strings.TrimSpace(s.authCfg.BootstrapAdminUsername)
	p := s.authCfg.BootstrapAdminPassword
	if u == "" || p == "" {
		return
	}
	created, err := s.authRepo.CreateUser(ctx, core.CreateUserInput{
		Username:    u,
		DisplayName: u,
		Password:    p,
		Role:        core.UserRoleAdmin,
	})
	if err == nil && created != nil {
		s.claimAllLegacyData(created.ID)
	}
}

// disconnectUserEverywhere 禁用或强制下线成员时，立即断开其所有 SSE 流并移除桌面在线设备状态。
func (s *Server) disconnectUserEverywhere(userID string) {
	if userID == "" {
		return
	}
	if s.store != nil {
		s.store.Bus().DisconnectUser(userID)
	}
	if s.desktopDevices != nil {
		s.desktopDevices.removeUser(userID)
	}
}
