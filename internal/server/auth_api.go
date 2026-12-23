package server

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mudssky/askify/internal/blob"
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
		resCode := core.AuditResultFailed
		if errors.Is(err, core.ErrForbidden) {
			resCode = core.AuditResultDenied
		}
		s.recordAuditWithActor(
			RequestIdentity{Username: strings.TrimSpace(req.Username), AuthSource: "password"},
			s.extractRequestClientMeta(r),
			core.AuditCategoryAuth, "auth.login", resCode, "user", strings.TrimSpace(req.Username),
			"password login failed", map[string]any{"reason": err.Error()},
		)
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
	s.recordAuditWithActor(
		RequestIdentity{UserID: u.ID, Username: u.Username, Role: u.Role, AuthSource: "session"},
		s.extractRequestClientMeta(r),
		core.AuditCategoryAuth, "auth.login", core.AuditResultSuccess, "user", u.ID,
		"password login succeeded", nil,
	)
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
	activeCnt := countActiveTokens(tokens)
	sessions, _ := s.authRepo.ListUserSessions(r.Context(), u.ID, s.sessionCookieFromRequest(r))
	allItems := s.store.ListItems(core.ListFilter{OwnerUserID: u.ID})
	pendingCount, reviewedCount := 0, 0
	for _, it := range allItems {
		switch {
		case it.Status == core.StatusPending:
			pendingCount++
		case it.Status.IsTerminal():
			reviewedCount++
		}
	}
	desktopSnap := s.desktopRoutingSnapshotForUser(u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_mode":   core.AuthModeMultiUser,
		"auth_source": id.AuthSource,
		"user":        u.Summary(activeCnt),
		"stats": map[string]int{
			"pending_items":   pendingCount,
			"reviewed_items":  reviewedCount,
			"active_tokens":   activeCnt,
			"active_sessions": len(sessions),
			"online_devices":  len(desktopSnap.Devices),
		},
	})
}

func countActiveTokens(tokens []core.PersonalAccessToken) int {
	n := 0
	for _, tok := range tokens {
		if tok.RevokedAt == nil {
			n++
		}
	}
	return n
}

func (s *Server) sessionCookieFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	c, err := r.Cookie(core.SessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return ""
	}
	return strings.TrimSpace(c.Value)
}

const maxAvatarUploadBytes = 2 << 20 // 2 MiB

func sanitizeAvatarURLInput(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 512 {
		return "", errors.New("avatar_url is too long")
	}
	if strings.HasPrefix(trimmed, "preset:") {
		parts := strings.SplitN(trimmed, ":", 3)
		if len(parts) != 3 {
			return "", errors.New("invalid preset avatar format")
		}
		switch parts[1] {
		case "monogram", "bauhaus", "orbit", "identicon":
		default:
			return "", errors.New("unsupported preset avatar style")
		}
		seed := strings.TrimSpace(parts[2])
		if seed == "" || len(seed) > 128 {
			return "", errors.New("invalid preset avatar seed")
		}
		return "preset:" + parts[1] + ":" + seed, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || strings.TrimSpace(parsed.Host) == "" {
		return "", errors.New("avatar_url must be empty, preset:<style>:<seed>, or an https URL")
	}
	return trimmed, nil
}

func readAvatarUploadBytes(r *http.Request) ([]byte, error) {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(maxAvatarUploadBytes + (64 << 10)); err != nil {
			return nil, errors.New("failed to parse multipart avatar upload")
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			return nil, errors.New("missing multipart field 'file'")
		}
		defer func() { _ = file.Close() }()
		return readLimitedAvatarBytes(file)
	}
	return readLimitedAvatarBytes(r.Body)
}

func readLimitedAvatarBytes(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxAvatarUploadBytes+1))
	if err != nil {
		return nil, errors.New("failed to read avatar body")
	}
	if len(data) == 0 {
		return nil, errors.New("avatar file is empty")
	}
	if int64(len(data)) > maxAvatarUploadBytes {
		return nil, errors.New("avatar exceeds 2MB limit")
	}
	return data, nil
}

func detectAvatarImageType(data []byte) (mimeType, ext string, ok bool) {
	detected := http.DetectContentType(data)
	switch detected {
	case "image/png":
		return "image/png", ".png", true
	case "image/jpeg":
		return "image/jpeg", ".jpg", true
	case "image/webp":
		return "image/webp", ".webp", true
	default:
		return "", "", false
	}
}

func extractAvatarBlobID(userID, avatarURL string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(avatarURL))
	if err != nil {
		return "", false
	}
	expectedPath := "/api/users/" + strings.TrimSpace(userID) + "/avatar"
	if parsed.Path != expectedPath {
		return "", false
	}
	blobID := strings.TrimSpace(parsed.Query().Get("v"))
	if blobID == "" || blob.ValidateBlobID(blobID) != nil {
		return "", false
	}
	return blobID, true
}

type updateMeRequest struct {
	DisplayName     *string `json:"display_name,omitempty"`
	AvatarURL       *string `json:"avatar_url,omitempty"`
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
	var cleanAvatar *string
	if req.AvatarURL != nil {
		v, err := sanitizeAvatarURLInput(*req.AvatarURL)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		cleanAvatar = &v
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
		AvatarURL:   cleanAvatar,
		NewPassword: req.NewPassword,
	})
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	tokens, _ := s.authRepo.ListPersonalTokens(r.Context(), updated.ID)
	writeJSON(w, http.StatusOK, authUserResponse{
		User: updated.Summary(countActiveTokens(tokens)),
	})
}

func (s *Server) handleUploadMyAvatar(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob storage is not available")
		return
	}
	id, _ := identityFromRequest(r)
	data, err := readAvatarUploadBytes(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	mimeType, ext, ok := detectAvatarImageType(data)
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "avatar must be PNG, JPEG, or WebP")
		return
	}
	meta, err := s.blobs.PutFile(
		r.Context(),
		"avatar-"+id.UserID+ext,
		mimeType,
		bytes.NewReader(data),
		maxAvatarUploadBytes,
	)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	avatarURL := "/api/users/" + id.UserID + "/avatar?v=" + url.QueryEscape(meta.ID)
	updated, _, err := s.authRepo.UpdateUser(r.Context(), id.UserID, core.UpdateUserInput{
		AvatarURL: &avatarURL,
	})
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	tokens, _ := s.authRepo.ListPersonalTokens(r.Context(), updated.ID)
	writeJSON(w, http.StatusOK, authUserResponse{
		User: updated.Summary(countActiveTokens(tokens)),
	})
}

func (s *Server) handleGetUserAvatar(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() || s.blobs == nil {
		http.NotFound(w, r)
		return
	}
	targetID := strings.TrimSpace(r.PathValue("id"))
	if targetID == "" {
		http.NotFound(w, r)
		return
	}
	u, err := s.authRepo.GetUserByID(r.Context(), targetID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	blobID, ok := extractAvatarBlobID(u.ID, u.AvatarURL)
	if !ok {
		http.NotFound(w, r)
		return
	}
	rc, contentType, _, err := s.blobs.Open(r.Context(), blobID, "")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = rc.Close() }()
	if contentType == "" {
		contentType = "image/png"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.TrimSpace(r.URL.Query().Get("v")) == blobID {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "private, no-cache")
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, rc)
	}
}

func (s *Server) handleListMySessions(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSON(w, http.StatusOK, map[string]any{"sessions": []core.UserSession{}})
		return
	}
	id, _ := identityFromRequest(r)
	sessions, err := s.authRepo.ListUserSessions(r.Context(), id.UserID, s.sessionCookieFromRequest(r))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if sessions == nil {
		sessions = []core.UserSession{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleRevokeMySession(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	id, _ := identityFromRequest(r)
	sessID := strings.TrimSpace(r.PathValue("id"))
	if err := s.authRepo.RevokeUserSession(r.Context(), id.UserID, sessID); err != nil {
		writeAuthRepoError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.session.revoke", "session", sessID, "revoked personal session", nil)
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true, "id": sessID})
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.pat.create", "pat", created.Token.ID, "created personal access token", map[string]any{
		"token_id":     created.Token.ID,
		"token_prefix": created.Token.Prefix,
		"token_name":   created.Token.Name,
	})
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.pat.revoke", "pat", tokID, "revoked personal access token", nil)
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.user.create", "user", u.ID, "admin created user "+u.Username, map[string]any{
		"username": u.Username,
		"role":     string(u.Role),
	})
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.user.update", "user", uid, "admin updated user "+updated.Username, map[string]any{
		"username":       updated.Username,
		"role":           string(updated.Role),
		"disabled":       updated.Disabled,
		"password_reset": req.NewPassword != nil && strings.TrimSpace(*req.NewPassword) != "",
		"revoked":        revoked,
	})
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.user.revoke", "user", uid, "admin revoked all sessions and PATs for user", nil)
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.invite.create", "invite", inv.ID, "admin created invite link", map[string]any{
		"role":     string(inv.Role),
		"max_uses": inv.MaxUses,
	})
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
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.invite.revoke", "invite", invID, "admin revoked invite link", nil)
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
