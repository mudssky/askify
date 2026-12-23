package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/core"
)

type authUserResponse struct {
	User core.UserSummary `json:"user"`
}

type authStatusResponse struct {
	AuthMode            string            `json:"auth_mode"`
	Providers           []string          `json:"auth_providers,omitempty"`
	NeedsSetup          bool              `json:"needs_setup"`
	NeedsModeChoice     bool              `json:"needs_mode_choice"`
	DingTalkEnabled     bool              `json:"dingtalk_enabled"`
	DingTalkRedirectURL string            `json:"dingtalk_redirect_url,omitempty"`
	Authenticated       bool              `json:"authenticated"`
	User                *core.UserSummary `json:"user,omitempty"`
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	needsChoice, cfg, tok := s.currentAuthState()
	if needsChoice {
		writeJSON(w, http.StatusOK, authStatusResponse{
			AuthMode:        "setup",
			NeedsSetup:      true,
			NeedsModeChoice: true,
			Authenticated:   false,
		})
		return
	}
	if !cfg.IsMultiUser() || s.authRepo == nil {
		writeJSON(w, http.StatusOK, authStatusResponse{
			AuthMode:      s.authModeLabel(),
			NeedsSetup:    false,
			Authenticated: tok == "" || hasValidCredentials(r, tok),
		})
		return
	}
	hasUsers, _ := s.authRepo.HasAnyUsers(r.Context())
	resp := authStatusResponse{
		AuthMode:        core.AuthModeMultiUser,
		Providers:       s.authProviders(),
		NeedsSetup:      !hasUsers,
		DingTalkEnabled: cfg.DingTalk.IsConfigured(),
	}
	if id, ok := s.resolveMultiUserIdentity(r); ok {
		resp.Authenticated = true
		if u, err := s.authRepo.GetUserByID(r.Context(), id.UserID); err == nil {
			summary := u.Summary(0)
			resp.User = &summary
			if u.Role == core.UserRoleAdmin && resp.DingTalkEnabled {
				resp.DingTalkRedirectURL = s.effectiveDingTalkRedirectURL(r)
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

type authInitModeRequest struct {
	Mode        string `json:"mode"` // "multi-user" | "single"
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Password    string `json:"password,omitempty"`
	Token       string `json:"token,omitempty"`
}

type authInitModeResponse struct {
	AuthMode string            `json:"auth_mode"`
	User     *core.UserSummary `json:"user,omitempty"`
	Token    string            `json:"token,omitempty"`
}

// handleAuthInitMode 处理全新自托管实例的开局一次性模式选择（类 New API，初始化后即永久锁定）。
func (s *Server) handleAuthInitMode(w http.ResponseWriter, r *http.Request) {
	if !s.isModeChoicePending() {
		writeJSONError(w, http.StatusConflict, "instance mode is already initialized")
		return
	}
	var req authInitModeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case core.AuthModeMultiUser, "multi", "team":
		s.initModeMultiUser(w, r, req)
	case core.AuthModeSingle:
		s.initModeSingle(w, r, req)
	default:
		writeJSONError(w, http.StatusBadRequest, "mode must be 'multi-user' or 'single'")
	}
}

func (s *Server) initModeMultiUser(w http.ResponseWriter, r *http.Request, req authInitModeRequest) {
	if s.authRepo == nil {
		writeJSONError(w, http.StatusInternalServerError, "auth repository is unavailable")
		return
	}
	s.authMu.Lock()
	if !s.needsModeChoice {
		s.authMu.Unlock()
		writeJSONError(w, http.StatusConflict, "instance mode is already initialized")
		return
	}
	created, err := s.authRepo.CreateUser(r.Context(), core.CreateUserInput{
		Username:    req.Username,
		DisplayName: req.DisplayName,
		Password:    req.Password,
		Role:        core.UserRoleAdmin,
	})
	if err != nil {
		s.authMu.Unlock()
		writeAuthRepoError(w, err)
		return
	}
	nextCfg := s.authCfg.Clone()
	nextCfg.Mode = core.AuthModeMultiUser
	if s.onAuthSave != nil {
		if saveErr := s.onAuthSave(nextCfg, ""); saveErr != nil {
			s.authMu.Unlock()
			writeJSONError(w, http.StatusInternalServerError, "failed to persist auth config: "+saveErr.Error())
			return
		}
	}
	s.authCfg = nextCfg
	s.needsModeChoice = false
	ttl := s.authCfg.EffectiveSessionTTL()
	s.authMu.Unlock()

	s.claimAllLegacyData(created.ID)
	rawSess, _, err := s.authRepo.CreateSession(r.Context(), created.ID, r.UserAgent(), ttl)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setSessionCookie(w, r, rawSess)
	summary := created.Summary(0)
	writeJSON(w, http.StatusCreated, authInitModeResponse{
		AuthMode: core.AuthModeMultiUser,
		User:     &summary,
	})
}

func (s *Server) initModeSingle(w http.ResponseWriter, r *http.Request, req authInitModeRequest) {
	tok := strings.TrimSpace(req.Token)
	if tok != "" && len(tok) < 8 {
		writeJSONError(w, http.StatusBadRequest, "custom token must be at least 8 characters")
		return
	}
	if tok == "" {
		generated, err := core.GenerateToken()
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		tok = generated
	}

	s.authMu.Lock()
	if !s.needsModeChoice {
		s.authMu.Unlock()
		writeJSONError(w, http.StatusConflict, "instance mode is already initialized")
		return
	}
	nextCfg := s.authCfg.Clone()
	nextCfg.Mode = core.AuthModeSingle
	if s.onAuthSave != nil {
		if saveErr := s.onAuthSave(nextCfg, tok); saveErr != nil {
			s.authMu.Unlock()
			writeJSONError(w, http.StatusInternalServerError, "failed to persist auth config: "+saveErr.Error())
			return
		}
	}
	s.authCfg = nextCfg
	s.token = tok
	s.needsModeChoice = false
	s.authMu.Unlock()

	setSingleAuthCookie(w, r, tok)
	writeJSON(w, http.StatusCreated, authInitModeResponse{
		AuthMode: "token",
		Token:    tok,
	})
}

type authExchangeTokenRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name,omitempty"`
}

type authExchangeTokenResponse struct {
	Token     core.PersonalAccessToken `json:"token"`
	Plaintext string                   `json:"plaintext"`
	User      core.UserSummary         `json:"user"`
}

// handleAuthExchangeToken 允许桌面端与 CLI 在多用户模式下凭用户名密码直接签发个人设备 PAT。
func (s *Server) handleAuthExchangeToken(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	var req authExchangeTokenRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.authRepo.AuthenticatePassword(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, core.ErrForbidden) {
			writeJSONError(w, http.StatusForbidden, "account is disabled")
			return
		}
		writeJSONError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	deviceName := strings.TrimSpace(req.DeviceName)
	if deviceName == "" {
		deviceName = "Askify Desktop"
	}
	created, err := s.authRepo.CreatePersonalToken(r.Context(), u.ID, deviceName, nil)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, authExchangeTokenResponse{
		Token:     created.Token,
		Plaintext: created.Plaintext,
		User:      u.Summary(0),
	})
}

type authSetupRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name,omitempty"`
	Password    string `json:"password"`
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	hasUsers, err := s.authRepo.HasAnyUsers(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if hasUsers {
		writeJSONError(w, http.StatusConflict, "initial admin already exists")
		return
	}
	var req authSetupRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.authRepo.CreateUser(r.Context(), core.CreateUserInput{
		Username:    req.Username,
		DisplayName: req.DisplayName,
		Password:    req.Password,
		Role:        core.UserRoleAdmin,
	})
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	s.claimAllLegacyData(created.ID) //nolint:contextcheck // workspace.Registry 认领接口为本地 SQLite 操作，不透传请求 ctx

	rawSess, _, err := s.authRepo.CreateSession(r.Context(), created.ID, r.UserAgent(), s.currentAuthConfig().EffectiveSessionTTL())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setSessionCookie(w, r, rawSess)
	writeJSON(w, http.StatusCreated, authUserResponse{
		User: created.Summary(0),
	})
}

type authLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	var req authLoginRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.authRepo.AuthenticatePassword(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, core.ErrForbidden) {
			writeJSONError(w, http.StatusForbidden, "account is disabled")
			return
		}
		writeJSONError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	rawSess, _, err := s.authRepo.CreateSession(r.Context(), u.ID, r.UserAgent(), s.currentAuthConfig().EffectiveSessionTTL())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setSessionCookie(w, r, rawSess)
	writeJSON(w, http.StatusOK, authUserResponse{
		User: u.Summary(0),
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if s.isMultiUser() {
		if c, err := r.Cookie(core.SessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
			_ = s.authRepo.DeleteSession(r.Context(), c.Value)
		}
		s.clearSessionCookie(w, r)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthGetInvite(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusNotFound, "multi-user auth mode is not enabled")
		return
	}
	code := strings.TrimSpace(r.PathValue("code"))
	inv, err := s.authRepo.GetInviteByCode(r.Context(), code)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false})
		return
	}
	usable := inv.IsUsable(time.Now().UTC())
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":      usable,
		"role":       inv.Role,
		"note":       inv.Note,
		"expires_at": inv.ExpiresAt,
	})
}

type authRegisterRequest struct {
	InviteCode  string `json:"invite_code"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name,omitempty"`
	Password    string `json:"password"`
}

func (s *Server) handleAuthRegister(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	var req authRegisterRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := s.authRepo.RegisterWithInvite(r.Context(), req.InviteCode, req.Username, req.DisplayName, req.Password)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	rawSess, _, err := s.authRepo.CreateSession(r.Context(), created.ID, r.UserAgent(), s.currentAuthConfig().EffectiveSessionTTL())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setSessionCookie(w, r, rawSess)
	writeJSON(w, http.StatusCreated, authUserResponse{
		User: created.Summary(0),
	})
}

// --- 当前登录用户自助接口（/api/me/*） ---

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSON(w, http.StatusOK, map[string]any{
			"auth_mode": s.authModeLabel(),
			"user":      nil,
		})
		return
	}
	id, _ := identityFromRequest(r)
	u, err := s.authRepo.GetUserByID(r.Context(), id.UserID)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	tokens, _ := s.authRepo.ListPersonalTokens(r.Context(), u.ID)
	activeCnt := 0
	for _, tok := range tokens {
		if tok.RevokedAt == nil {
			activeCnt++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_mode":   core.AuthModeMultiUser,
		"auth_source": id.AuthSource,
		"user":        u.Summary(activeCnt),
	})
}

type updateMeRequest struct {
	DisplayName     *string `json:"display_name,omitempty"`
	CurrentPassword string  `json:"current_password,omitempty"`
	NewPassword     *string `json:"new_password,omitempty"`
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	id, _ := identityFromRequest(r)
	var req updateMeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.NewPassword != nil {
		cur, err := s.authRepo.GetUserByID(r.Context(), id.UserID)
		if err != nil {
			writeAuthRepoError(w, err)
			return
		}
		if cur.PasswordHash != "" && !core.VerifyPassword(cur.PasswordHash, req.CurrentPassword) {
			writeJSONError(w, http.StatusUnauthorized, "current password is incorrect")
			return
		}
	}
	updated, _, err := s.authRepo.UpdateUser(r.Context(), id.UserID, core.UpdateUserInput{
		DisplayName: req.DisplayName,
		NewPassword: req.NewPassword,
	})
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, authUserResponse{
		User: updated.Summary(0),
	})
}

func (s *Server) handleListMyTokens(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSON(w, http.StatusOK, map[string]any{"tokens": []core.PersonalAccessToken{}})
		return
	}
	id, _ := identityFromRequest(r)
	tokens, err := s.authRepo.ListPersonalTokens(r.Context(), id.UserID)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

type createPersonalTokenRequest struct {
	Name          string `json:"name"`
	ExpiresInDays int    `json:"expires_in_days,omitempty"`
}

func (s *Server) handleCreateMyToken(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	id, _ := identityFromRequest(r)
	var req createPersonalTokenRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	var exp *time.Time
	if req.ExpiresInDays > 0 {
		t := time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour)
		exp = &t
	}
	created, err := s.authRepo.CreatePersonalToken(r.Context(), id.UserID, req.Name, exp)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleRevokeMyToken(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	id, _ := identityFromRequest(r)
	tokID := strings.TrimSpace(r.PathValue("id"))
	if err := s.authRepo.RevokePersonalToken(r.Context(), id.UserID, tokID); err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": tokID})
}

// --- 管理员成员、邀请与批量导入接口（/api/admin/*） ---

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSON(w, http.StatusOK, map[string]any{"users": []core.UserSummary{}})
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	users, err := s.authRepo.ListUsers(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

type adminCreateUserRequest struct {
	Username        string        `json:"username"`
	DisplayName     string        `json:"display_name,omitempty"`
	Password        string        `json:"password,omitempty"`
	Role            core.UserRole `json:"role,omitempty"`
	DingTalkUnionID string        `json:"dingtalk_union_id,omitempty"`
	DingTalkOpenID  string        `json:"dingtalk_open_id,omitempty"`
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var req adminCreateUserRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	u, err := s.authRepo.CreateUser(r.Context(), core.CreateUserInput{
		Username:        req.Username,
		DisplayName:     req.DisplayName,
		Password:        req.Password,
		Role:            req.Role,
		DingTalkUnionID: req.DingTalkUnionID,
		DingTalkOpenID:  req.DingTalkOpenID,
	})
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, authUserResponse{User: u.Summary(0)})
}

type adminUpdateUserRequest struct {
	DisplayName *string        `json:"display_name,omitempty"`
	Role        *core.UserRole `json:"role,omitempty"`
	Disabled    *bool          `json:"disabled,omitempty"`
	NewPassword *string        `json:"new_password,omitempty"`
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	uid := strings.TrimSpace(r.PathValue("id"))
	var req adminUpdateUserRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, revoked, err := s.authRepo.UpdateUser(r.Context(), uid, core.UpdateUserInput{
		DisplayName: req.DisplayName,
		Role:        req.Role,
		Disabled:    req.Disabled,
		NewPassword: req.NewPassword,
	})
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	if revoked {
		s.disconnectUserEverywhere(uid)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":    updated.Summary(0),
		"revoked": revoked,
	})
}

func (s *Server) handleAdminRevokeUser(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	uid := strings.TrimSpace(r.PathValue("id"))
	if err := s.authRepo.RevokeUserAccess(r.Context(), uid); err != nil {
		writeAuthRepoError(w, err)
		return
	}
	s.disconnectUserEverywhere(uid)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": uid})
}

type adminImportUsersRequest struct {
	Users          []core.ImportUserRecord `json:"users"`
	UpdateExisting bool                    `json:"update_existing,omitempty"`
}

func (s *Server) handleAdminImportUsers(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var req adminImportUsersRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Users) == 0 {
		writeJSONError(w, http.StatusBadRequest, "users list is empty")
		return
	}
	res, disabledIDs := s.authRepo.ImportUsers(r.Context(), req.Users, req.UpdateExisting)
	for _, uid := range disabledIDs {
		s.disconnectUserEverywhere(uid)
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminListInvites(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSON(w, http.StatusOK, map[string]any{"invites": []core.UserInvite{}})
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	invites, err := s.authRepo.ListInvites(r.Context())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": invites})
}

type adminCreateInviteRequest struct {
	Role          core.UserRole `json:"role,omitempty"`
	Note          string        `json:"note,omitempty"`
	MaxUses       int           `json:"max_uses,omitempty"`
	ExpiresInDays int           `json:"expires_in_days,omitempty"`
}

func (s *Server) handleAdminCreateInvite(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	id, _ := identityFromRequest(r)
	var req adminCreateInviteRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	days := req.ExpiresInDays
	if days <= 0 {
		days = 7
	}
	maxUses := req.MaxUses
	if maxUses == 0 {
		maxUses = 1
	}
	inv, err := s.authRepo.CreateInvite(r.Context(), id.UserID, req.Role, req.Note, maxUses, time.Duration(days)*24*time.Hour)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inv})
}

func (s *Server) handleAdminRevokeInvite(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	invID := strings.TrimSpace(r.PathValue("id"))
	if err := s.authRepo.RevokeInvite(r.Context(), invID); err != nil {
		writeAuthRepoError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": invID})
}

func writeAuthRepoError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, core.ErrConflict):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, core.ErrForbidden):
		writeJSONError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, core.ErrUnauthorized):
		writeJSONError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, core.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}
