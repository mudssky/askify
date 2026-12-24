package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/core"
)

const (
	defaultDingTalkAuthURL = "https://login.dingtalk.com/oauth2/auth"
	defaultDingTalkAPIBase = "https://api.dingtalk.com"
	oauthStateTTL          = 10 * time.Minute
)

type oauthPendingState struct {
	nextPath        string
	desktopCallback string
	bindUserID      string
	expiresAt       time.Time
}

// dingTalkOAuthManager 管理钉钉 OAuth 2.0 一次性防 CSRF state 与标准 HTTP 交换逻辑。
type dingTalkOAuthManager struct {
	mu          sync.Mutex
	states      map[string]oauthPendingState
	authBaseURL string
	apiBaseURL  string
	httpClient  *http.Client
}

func newDingTalkOAuthManager() *dingTalkOAuthManager {
	return &dingTalkOAuthManager{
		states:      make(map[string]oauthPendingState),
		authBaseURL: defaultDingTalkAuthURL,
		apiBaseURL:  defaultDingTalkAPIBase,
		httpClient:  &http.Client{Timeout: 12 * time.Second},
	}
}

func (m *dingTalkOAuthManager) issueState(nextPath, desktopCallback, bindUserID string, now time.Time) (string, error) {
	state, err := core.GenerateOpaqueToken("dts_")
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range m.states {
		if now.After(v.expiresAt) {
			delete(m.states, k)
		}
	}
	m.states[state] = oauthPendingState{
		nextPath:        nextPath,
		desktopCallback: desktopCallback,
		bindUserID:      strings.TrimSpace(bindUserID),
		expiresAt:       now.Add(oauthStateTTL),
	}
	return state, nil
}

func (m *dingTalkOAuthManager) consumeState(state string, now time.Time) (oauthPendingState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.states[strings.TrimSpace(state)]
	if !ok {
		return oauthPendingState{}, false
	}
	delete(m.states, strings.TrimSpace(state))
	if now.After(entry.expiresAt) {
		return oauthPendingState{}, false
	}
	return entry, true
}

func (s *Server) effectiveDingTalkRedirectURL(r *http.Request) string {
	cfg := s.currentAuthConfig()
	if u := cfg.DingTalk.EffectiveRedirectURL(s.publicURL); u != "" {
		return u
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return ""
	}
	return scheme + "://" + host + "/api/auth/dingtalk/callback"
}

func sanitizeNextPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") {
		return "/"
	}
	return trimmed
}

// validateDesktopLoopbackCallback 严格校验桌面端 OAuth 回调地址必须为本机回环 http://127.0.0.1:<port>/_desktop/auth/callback。
func validateDesktopLoopbackCallback(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", true
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "http" || parsed.Path != "/_desktop/auth/callback" {
		return "", false
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", false
	}
	return parsed.String(), true
}

func (m *dingTalkOAuthManager) buildAuthorizeURL(cfg core.DingTalkAuthConfig, redirectURI, state string) string {
	q := url.Values{}
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("client_id", strings.TrimSpace(cfg.ClientID))
	q.Set("scope", "openid")
	q.Set("state", state)
	q.Set("prompt", "consent")
	if corpID := strings.TrimSpace(cfg.CorpID); corpID != "" {
		q.Set("scope", "openid corpid")
		q.Set("org_type", "management")
		q.Set("corpId", corpID)
	}
	return m.authBaseURL + "?" + q.Encode()
}

func appendQueryParam(rawPath, key, value string) string {
	target := sanitizeNextPath(rawPath)
	parsed, err := url.Parse(target)
	if err != nil {
		return "/" + "?" + url.Values{key: []string{value}}.Encode()
	}
	q := parsed.Query()
	q.Set(key, value)
	parsed.RawQuery = q.Encode()
	return parsed.String()
}

func (s *Server) handleDingTalkStart(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentAuthConfig()
	if !s.isMultiUser() || !cfg.DingTalk.IsConfigured() {
		writeJSONError(w, http.StatusNotFound, "dingtalk oauth is not enabled")
		return
	}
	redirectURI := s.effectiveDingTalkRedirectURL(r)
	if redirectURI == "" {
		writeJSONError(w, http.StatusInternalServerError, "dingtalk redirect_url could not be determined")
		return
	}
	desktopCB, ok := validateDesktopLoopbackCallback(r.URL.Query().Get("desktop_callback"))
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "invalid desktop_callback: must be http://127.0.0.1:<port>/_desktop/auth/callback")
		return
	}
	nextPath := sanitizeNextPath(r.URL.Query().Get("next"))
	state, err := s.dingTalk.issueState(nextPath, desktopCB, "", time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.Redirect(w, r, s.dingTalk.buildAuthorizeURL(cfg.DingTalk, redirectURI, state), http.StatusFound)
}

type dingTalkBindStartRequest struct {
	Next string `json:"next,omitempty"`
}

// handleMeStartDingTalkBind 为当前已登录成员生成钉钉 OAuth 绑定跳转链接（POST 防 CSRF，同时兼容网页与桌面端）。
func (s *Server) handleMeStartDingTalkBind(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentAuthConfig()
	if !s.isMultiUser() || !cfg.DingTalk.IsConfigured() {
		writeJSONError(w, http.StatusNotFound, "dingtalk oauth is not enabled")
		return
	}
	id, ok := identityFromRequest(r)
	if !ok || strings.TrimSpace(id.UserID) == "" {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	u, err := s.authRepo.GetUserByID(r.Context(), id.UserID)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	if u.Disabled {
		writeJSONError(w, http.StatusForbidden, "account is disabled")
		return
	}
	if strings.TrimSpace(u.DingTalkUnionID) != "" {
		writeJSONError(w, http.StatusConflict, "dingtalk account is already bound")
		return
	}
	redirectURI := s.effectiveDingTalkRedirectURL(r)
	if redirectURI == "" {
		writeJSONError(w, http.StatusInternalServerError, "dingtalk redirect_url could not be determined")
		return
	}

	var req dingTalkBindStartRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	nextPath := sanitizeNextPath(req.Next)
	if strings.TrimSpace(req.Next) == "" {
		nextPath = "/profile"
	}
	state, err := s.dingTalk.issueState(nextPath, "", u.ID, time.Now().UTC())
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authorize_url": s.dingTalk.buildAuthorizeURL(cfg.DingTalk, redirectURI, state),
	})
}

// handleMeUnbindDingTalk 解绑当前已登录成员的钉钉账号（要求账号已设本地密码以防锁死）。
func (s *Server) handleMeUnbindDingTalk(w http.ResponseWriter, r *http.Request) {
	if !s.isMultiUser() {
		writeJSONError(w, http.StatusBadRequest, "multi-user auth mode is not enabled")
		return
	}
	id, ok := identityFromRequest(r)
	if !ok || strings.TrimSpace(id.UserID) == "" {
		writeJSONError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	updated, err := s.authRepo.UnbindDingTalkIdentity(r.Context(), id.UserID)
	if err != nil {
		writeAuthRepoError(w, err)
		return
	}
	tokens, _ := s.authRepo.ListPersonalTokens(r.Context(), updated.ID)
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.dingtalk.unbind", "user", updated.ID, "user unbound dingtalk identity", nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": updated.Summary(countActiveTokens(tokens)),
	})
}

func (s *Server) redirectDingTalkCallbackError(w http.ResponseWriter, r *http.Request, pending oauthPendingState, errCode string) {
	if pending.bindUserID != "" {
		http.Redirect(w, r, appendQueryParam(pending.nextPath, "dingtalk_bind_error", errCode), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/?auth_error="+url.QueryEscape(errCode), http.StatusFound)
}

func (s *Server) finishDingTalkBindCallback(w http.ResponseWriter, r *http.Request, pending oauthPendingState, profile core.DingTalkProfile) {
	updated, err := s.authRepo.BindDingTalkIdentity(r.Context(), pending.bindUserID, profile)
	if err != nil {
		errCode := "dingtalk_bind_failed"
		if errors.Is(err, core.ErrConflict) {
			errCode = "dingtalk_already_bound"
		} else if errors.Is(err, core.ErrForbidden) {
			errCode = "account_disabled_or_uninvited"
		}
		s.redirectDingTalkCallbackError(w, r, pending, errCode)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryAuth, "auth.dingtalk.bind", "user", updated.ID, "user bound dingtalk identity", nil)
	http.Redirect(w, r, appendQueryParam(pending.nextPath, "dingtalk_bind", "ok"), http.StatusFound)
}

func (s *Server) finishDingTalkLoginCallback(w http.ResponseWriter, r *http.Request, cfg core.AuthConfig, pending oauthPendingState, profile core.DingTalkProfile) {
	user, created, err := s.authRepo.FindOrCreateDingTalkUser(r.Context(), profile, cfg.DingTalk)
	if err != nil {
		codeKey := "dingtalk_login_failed"
		if errors.Is(err, core.ErrForbidden) {
			codeKey = "account_disabled_or_uninvited"
		}
		s.redirectDingTalkCallbackError(w, r, pending, codeKey)
		return
	}
	if created && user.Role == core.UserRoleAdmin {
		s.claimAllLegacyData(user.ID)
	}

	if pending.desktopCallback != "" {
		pat, err := s.authRepo.CreatePersonalToken(r.Context(), user.ID, "Askify Desktop (DingTalk)", nil)
		if err != nil {
			s.redirectDingTalkCallbackError(w, r, pending, "desktop_token_failed")
			return
		}
		cbURL, _ := url.Parse(pending.desktopCallback)
		q := cbURL.Query()
		q.Set("token", pat.Plaintext)
		q.Set("username", user.Username)
		q.Set("display_name", user.DisplayName)
		cbURL.RawQuery = q.Encode()
		http.Redirect(w, r, cbURL.String(), http.StatusFound)
		return
	}

	rawSess, _, err := s.authRepo.CreateSession(r.Context(), user.ID, r.UserAgent(), cfg.EffectiveSessionTTL())
	if err != nil {
		s.redirectDingTalkCallbackError(w, r, pending, "session_create_failed")
		return
	}
	s.setSessionCookie(w, r, rawSess)
	http.Redirect(w, r, pending.nextPath, http.StatusFound)
}

func (s *Server) handleDingTalkCallback(w http.ResponseWriter, r *http.Request) {
	cfg := s.currentAuthConfig()
	if !s.isMultiUser() || !cfg.DingTalk.IsConfigured() {
		writeJSONError(w, http.StatusNotFound, "dingtalk oauth is not enabled")
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("authCode"))
	if code == "" {
		code = strings.TrimSpace(r.URL.Query().Get("code"))
	}
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	pending, ok := s.dingTalk.consumeState(state, time.Now().UTC())
	if !ok || code == "" {
		http.Redirect(w, r, "/?auth_error=dingtalk_invalid_state", http.StatusFound)
		return
	}

	accessToken, err := s.dingTalk.exchangeAuthCode(r.Context(), cfg.DingTalk, code)
	if err != nil {
		s.redirectDingTalkCallbackError(w, r, pending, "dingtalk_token_failed")
		return
	}
	profile, err := s.dingTalk.fetchUserProfile(r.Context(), accessToken)
	if err != nil {
		s.redirectDingTalkCallbackError(w, r, pending, "dingtalk_profile_failed")
		return
	}

	if pending.bindUserID != "" {
		s.finishDingTalkBindCallback(w, r, pending, profile)
		return
	}
	s.finishDingTalkLoginCallback(w, r, cfg, pending, profile)
}

func (m *dingTalkOAuthManager) exchangeAuthCode(ctx context.Context, cfg core.DingTalkAuthConfig, authCode string) (string, error) {
	bodyBytes, err := json.Marshal(map[string]string{
		"clientId":     strings.TrimSpace(cfg.ClientID),
		"clientSecret": strings.TrimSpace(cfg.ClientSecret),
		"code":         authCode,
		"grantType":    "authorization_code",
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		strings.TrimRight(m.apiBaseURL, "/")+"/v1.0/oauth2/userAccessToken",
		bytes.NewReader(bodyBytes),
	)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("dingtalk token exchange http %d: %s", resp.StatusCode, string(raw))
	}
	var parsed struct {
		AccessToken string `json:"accessToken"`
		CorpID      string `json:"corpId"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || strings.TrimSpace(parsed.AccessToken) == "" {
		return "", errors.New("dingtalk token exchange empty accessToken")
	}
	if expectedCorp := strings.TrimSpace(cfg.CorpID); expectedCorp != "" {
		if actualCorp := strings.TrimSpace(parsed.CorpID); actualCorp == "" || actualCorp != expectedCorp {
			return "", errors.New("dingtalk corpId mismatch")
		}
	}
	return strings.TrimSpace(parsed.AccessToken), nil
}

func (m *dingTalkOAuthManager) fetchUserProfile(ctx context.Context, accessToken string) (core.DingTalkProfile, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		strings.TrimRight(m.apiBaseURL, "/")+"/v1.0/contact/users/me",
		http.NoBody,
	)
	if err != nil {
		return core.DingTalkProfile{}, err
	}
	req.Header.Set("X-Acs-Dingtalk-Access-Token", accessToken)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return core.DingTalkProfile{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return core.DingTalkProfile{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return core.DingTalkProfile{}, fmt.Errorf("dingtalk profile http %d: %s", resp.StatusCode, string(raw))
	}
	var profile core.DingTalkProfile
	if err := json.Unmarshal(raw, &profile); err != nil || strings.TrimSpace(profile.UnionID) == "" {
		return core.DingTalkProfile{}, errors.New("dingtalk profile missing unionId")
	}
	return profile, nil
}
