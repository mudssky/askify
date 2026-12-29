package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

const (
	shareVoterCookieName = "askify_voter_id"
	//nolint:gosec // G101: HTTP cookie name prefix, not a hardcoded credential
	sharePassCookiePrefix     = "askify_share_pass_"
	shareMaxUnlockAttemptsMin = 10
	shareMaxVotesPerMin       = 25
	shareJSONKeySummary       = "summary"
	shareJSONKeyDeleted       = "deleted"
)

type shareLimiterEntry struct {
	limiter  *rate.Limiter
	limit    int
	window   time.Duration
	lastSeen time.Time
}

// shareRateLimiter 基于 golang.org/x/time/rate 为公开分享接口提供按 IP + 短码令牌桶限流（防暴力撞安全码与批量刷票）。
type shareRateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*shareLimiterEntry
}

func newShareRateLimiter() *shareRateLimiter {
	return &shareRateLimiter{
		buckets: make(map[string]*shareLimiterEntry),
	}
}

func (l *shareRateLimiter) allow(key string, limit int, window time.Duration, now time.Time) bool {
	if l == nil || limit <= 0 || window <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	ent, ok := l.buckets[key]
	if !ok || ent.limit != limit || ent.window != window {
		interval := max(window/time.Duration(limit), time.Nanosecond)
		ent = &shareLimiterEntry{
			limiter:  rate.NewLimiter(rate.Every(interval), limit),
			limit:    limit,
			window:   window,
			lastSeen: now,
		}
		l.buckets[key] = ent
	}
	ent.lastSeen = now
	allowed := ent.limiter.AllowN(now, 1)

	// 简单防内存增长：桶过多时清理长时间未活跃的限流桶。
	if len(l.buckets) > 2048 {
		staleBefore := now.Add(-window * 2)
		for k, item := range l.buckets {
			if item.lastSeen.Before(staleBefore) {
				delete(l.buckets, k)
			}
		}
	}
	return allowed
}

func shareClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, _ := strings.Cut(xff, ","); strings.TrimSpace(first) != "" {
			return strings.TrimSpace(first)
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

func sharePassCookieName(shortCode string) string {
	return sharePassCookiePrefix + shortCode
}

func (s *Server) buildShareBaseURL(r *http.Request, shortCode string) string {
	if s.publicURL != "" {
		return s.publicURL + "/s/" + url.PathEscape(shortCode)
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		return "/s/" + url.PathEscape(shortCode)
	}
	return scheme + "://" + host + "/s/" + url.PathEscape(shortCode)
}

func buildShareDirectURL(baseURL, passcode string) string {
	if strings.TrimSpace(passcode) == "" {
		return baseURL
	}
	return baseURL + "#code=" + url.QueryEscape(strings.TrimSpace(passcode))
}

type shareLinkWithURL struct {
	*core.ShareLink
	ShareURL    string                   `json:"share_url"`
	DirectURL   string                   `json:"direct_url,omitempty"`
	Passcode    string                   `json:"passcode,omitempty"`
	TargetTitle string                   `json:"target_title,omitempty"`
	Status      string                   `json:"status,omitempty"`
	Analytics   *core.ShareLinkAnalytics `json:"analytics,omitempty"`
}

// --- 管理端接口（严格受主工作台 authMiddleware Token 保护） ---

func (s *Server) requireOwnedShareLink(w http.ResponseWriter, r *http.Request, shareID string) (*core.ShareLink, bool) {
	link, ok := s.store.GetShareLinkByID(shareID)
	if !ok || !core.OwnerMatches(link.OwnerUserID, s.ownerScopeFromRequest(r)) {
		writeJSONError(w, http.StatusNotFound, "share link not found")
		return nil, false
	}
	return link, true
}

func (s *Server) handleCreateShareLink(w http.ResponseWriter, r *http.Request) {
	var req core.CreateShareLinkRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ownerScope := s.ownerScopeFromRequest(r)
	if req.TargetKind == core.ShareTargetTask {
		if status, msg := s.validateTaskShareRequest(ownerScope, req.TargetID); status != 0 {
			writeJSONError(w, status, msg)
			return
		}
	}
	req.OwnerUserID = ownerScope
	res, err := s.store.CreateShareLink(req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryShare, "share.create", "share_link", res.Link.ID, fmt.Sprintf("created %s share link for %s:%s", res.Link.Mode, res.Link.TargetKind, res.Link.TargetID), map[string]any{
		"short_code":        res.Link.ShortCode,
		"target_kind":       string(res.Link.TargetKind),
		"target_id":         res.Link.TargetID,
		auditMetaMode:       string(res.Link.Mode),
		"delegate_decision": res.Link.DelegateDecision,
		"has_passcode":      res.Link.HasPasscode,
		"one_time_lock":     res.Link.OneTimeLock,
	})
	writeJSON(w, http.StatusCreated, s.decorateShareLink(r.Context(), r, res.Link, res.Passcode, time.Now().UTC()))
}

func (s *Server) handleListShareLinks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := core.ShareTargetKind(strings.TrimSpace(q.Get("target_kind")))
	targetID := strings.TrimSpace(q.Get("target_id"))
	statusFilter := strings.ToLower(strings.TrimSpace(q.Get("status")))
	modeFilter := strings.ToLower(strings.TrimSpace(q.Get("mode")))
	keyword := strings.ToLower(strings.TrimSpace(q.Get("q")))

	ownerScope := s.ownerScopeFromRequest(r)
	now := time.Now().UTC()
	links := s.store.ListShareLinksForUser(ownerScope, kind, targetID)
	out := make([]shareLinkWithURL, 0, len(links))
	for _, l := range links {
		if modeFilter != "" && modeFilter != shareFilterAll && string(l.Mode) != modeFilter {
			continue
		}
		decorated := s.decorateShareLink(r.Context(), r, l, "", now)
		if !matchesShareStatusFilter(decorated.Status, statusFilter) {
			continue
		}
		if keyword != "" && !matchesShareKeyword(decorated, keyword) {
			continue
		}
		out = append(out, decorated)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shares":   out,
		"overview": s.store.GetShareCenterOverviewForUser(ownerScope),
	})
}

func matchesShareStatusFilter(status, filter string) bool {
	if filter == "" || filter == shareFilterAll {
		return true
	}
	if filter == "inactive" {
		return status != shareStatusActive
	}
	return status == filter
}

func matchesShareKeyword(item shareLinkWithURL, keyword string) bool {
	hay := strings.ToLower(strings.Join([]string{
		item.TargetTitle,
		item.TargetID,
		item.ShortCode,
		item.SignoffLabel,
	}, " "))
	return strings.Contains(hay, keyword)
}

func (s *Server) handleListItemShares(w http.ResponseWriter, r *http.Request) {
	itemID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedItem(w, r, itemID); !ok {
		return
	}
	now := time.Now().UTC()
	links := s.store.ListShareLinksForUser(s.ownerScopeFromRequest(r), core.ShareTargetAsk, itemID)
	out := make([]shareLinkWithURL, 0, len(links))
	for _, l := range links {
		out = append(out, s.decorateShareLink(r.Context(), r, l, "", now))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shares":            out,
		shareJSONKeySummary: s.store.GetItemShareSummary(itemID),
	})
}

func (s *Server) handleGetItemShareSummary(w http.ResponseWriter, r *http.Request) {
	itemID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedItem(w, r, itemID); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.store.GetItemShareSummary(itemID))
}

func (s *Server) handleListItemShareVotes(w http.ResponseWriter, r *http.Request) {
	itemID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedItem(w, r, itemID); !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		shareJSONKeySummary: s.store.GetItemShareSummary(itemID),
		"votes":             s.store.ListItemShareVotes(itemID),
	})
}

func (s *Server) handleListShareVotesByShare(w http.ResponseWriter, r *http.Request) {
	shareID := strings.TrimSpace(r.PathValue("id"))
	link, ok := s.requireOwnedShareLink(w, r, shareID)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"share":             link,
		shareJSONKeySummary: s.store.GetItemShareSummary(link.TargetID),
		"votes":             s.store.ListShareVotesByShareID(shareID),
	})
}

func (s *Server) handleRevokeShareLink(w http.ResponseWriter, r *http.Request) {
	shareID := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedShareLink(w, r, shareID); !ok {
		return
	}
	link, err := s.store.RevokeShareLink(shareID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryShare, "share.revoke", "share_link", link.ID, fmt.Sprintf("revoked share link %s", link.ShortCode), map[string]any{
		"short_code":  link.ShortCode,
		"target_kind": string(link.TargetKind),
		"target_id":   link.TargetID,
	})
	writeJSON(w, http.StatusOK, link)
}

func (s *Server) handleListVoterDeviceAliases(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"devices": s.store.ListVoterDeviceAliases(),
	})
}

func (s *Server) handleUpsertVoterDeviceAlias(w http.ResponseWriter, r *http.Request) {
	fpHash := strings.TrimSpace(r.PathValue("fpHash"))
	var body struct {
		Alias     string `json:"alias"`
		Note      string `json:"note"`
		UASummary string `json:"ua_summary"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	rec, err := s.store.UpsertVoterDeviceAlias(fpHash, body.Alias, body.Note, body.UASummary)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": rec})
}

func (s *Server) handleDeleteVoterDeviceAlias(w http.ResponseWriter, r *http.Request) {
	fpHash := strings.TrimSpace(r.PathValue("fpHash"))
	if err := s.store.DeleteVoterDeviceAlias(fpHash); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{shareJSONKeyDeleted: true})
}

// --- 公开分享域接口（严格与主工作台 Token 域隔离，仅暴露白名单脱敏字段与受控媒体） ---

func (s *Server) handlePublicSharePage(w http.ResponseWriter, r *http.Request) {
	if len(s.shareHTML) > 0 {
		serveHTMLWithETag(w, r, s.shareHTML, s.shareETag)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>Askify Share</title><body style="font-family:system-ui;padding:32px"><h1>Askify 公开分享页</h1><p>未嵌入前端 share.html 构建产物，请先执行前端构建。</p></body></html>`))
}

// publicShareMeta 公开页头部可见的最小元信息（绝不含盐值、密码哈希或主机信息）。
type publicShareMeta struct {
	ShortCode             string               `json:"short_code"`
	TargetKind            core.ShareTargetKind `json:"target_kind"`
	Mode                  core.ShareMode       `json:"mode"`
	Shell                 core.ShareShell      `json:"shell,omitempty"`
	SignoffLabel          string               `json:"signoff_label,omitempty"`
	HasPasscode           bool                 `json:"has_passcode"`
	Unlocked              bool                 `json:"unlocked"`
	InactiveReason        string               `json:"inactive_reason,omitempty"`
	OneTimeLock           bool                 `json:"one_time_lock"`
	DelegateDecision      bool                 `json:"delegate_decision"`
	AllowRevote           bool                 `json:"allow_revote"`
	ShowResultsBeforeVote bool                 `json:"show_results_before_vote"`
	MaxVisits             int                  `json:"max_visits"`
	VisitCount            int                  `json:"visit_count"`
	RemainingVisits       int                  `json:"remaining_visits"`
	ExpiresAt             *time.Time           `json:"expires_at,omitempty"`
}

// publicMediaAsset 公开分享页专用的脱敏媒体引用（严禁回传本机绝对路径 ref 或私有 blob_id）。
type publicMediaAsset struct {
	AssetID string `json:"asset_id"`
	Kind    string `json:"kind"`
	Label   string `json:"label,omitempty"`
	Mime    string `json:"mime,omitempty"`
	URL     string `json:"url,omitempty"`
	Content string `json:"content,omitempty"`
}

type publicAskOption struct {
	Key         string             `json:"key"`
	Label       string             `json:"label"`
	Desc        string             `json:"desc,omitempty"`
	Recommended bool               `json:"recommended,omitempty"`
	Previews    []publicMediaAsset `json:"previews,omitempty"`
}

type publicAskCompare struct {
	Before *publicMediaAsset `json:"before,omitempty"`
	After  *publicMediaAsset `json:"after,omitempty"`
}

type publicAskQuestion struct {
	ID            string             `json:"id"`
	Header        string             `json:"header,omitempty"`
	Question      string             `json:"question"`
	MultiSelect   bool               `json:"multi_select,omitempty"`
	AllowFreeText bool               `json:"allow_free_text"`
	Options       []publicAskOption  `json:"options,omitempty"`
	Attachments   []publicMediaAsset `json:"attachments,omitempty"`
	Compare       *publicAskCompare  `json:"compare,omitempty"`
}

type publicCandidate struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Kind    string `json:"kind"`
	Mime    string `json:"mime,omitempty"`
	URL     string `json:"url,omitempty"`
	Content string `json:"content,omitempty"`
	Note    string `json:"note,omitempty"`
}

// publicShareItem 白名单脱敏后的公开审阅条目：物理剥离 host、session 对话、project、source、本地路径等敏感信息。
type publicShareItem struct {
	ID          string               `json:"id"`
	Kind        core.ItemKind        `json:"kind"`
	Status      core.ItemStatus      `json:"status,omitempty"`
	Title       string               `json:"title"`
	Summary     string               `json:"summary,omitempty"`
	Questions   []publicAskQuestion  `json:"questions,omitempty"`
	Candidates  []publicCandidate    `json:"candidates,omitempty"`
	Attachments []publicMediaAsset   `json:"attachments,omitempty"`
	Compare     *publicAskCompare    `json:"compare,omitempty"`
	Decision    *publicDecisionRecap `json:"decision,omitempty"`
}

type publicSharePayload struct {
	Share    publicShareMeta           `json:"share"`
	Item     *publicShareItem          `json:"item,omitempty"`
	Artifact *publicShareArtifact      `json:"artifact,omitempty"`
	Compare  *publicShareCompareBundle `json:"compare,omitempty"`
	Task     *publicShareTask          `json:"task,omitempty"`
	Summary  *core.ShareVoteSummary    `json:"summary,omitempty"`
	MyVote   *core.ShareVote           `json:"my_vote,omitempty"`
}

// 旧版持久化记录可能没有归属。多用户实例不能把未知归属当成全局读取权限。
func (s *Server) publicShareLink(code string) (*core.ShareLink, bool) {
	link, ok := s.store.GetShareLinkByCode(code)
	if !ok || (s.isMultiUser() && strings.TrimSpace(link.OwnerUserID) == "") {
		return nil, false
	}
	return link, true
}

func (s *Server) isShareUnlocked(r *http.Request, link *core.ShareLink) bool {
	if link == nil || !link.HasPasscode {
		return true
	}
	c, err := r.Cookie(sharePassCookieName(link.ShortCode))
	if err != nil {
		return false
	}
	return s.store.VerifySharePassCookie(link, c.Value)
}

func shareVisitorSeed(r *http.Request) string {
	if c, err := r.Cookie(shareVoterCookieName); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func (s *Server) handlePublicShareGet(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	link, ok := s.publicShareLink(code)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "share link not found")
		return
	}

	now := time.Now().UTC()
	reason := link.InactiveReason(now)
	unlocked := s.isShareUnlocked(r, link)

	// 仅在链接有效、已解锁且非预览爬虫时递增 PV 并记录真实访客 UV 与客户端摘要（避免微信/钉钉抓取消耗次数）。
	refresh := r.URL.Query().Get("count") == "0"
	// 限次链接只允许已计次的访客免计次刷新；其他请求按新访问处理。
	if refresh && reason != "" {
		reason = s.store.ShareFollowupReason(link, shareVisitorSeed(r))
	} else if reason == "" && unlocked && (!refresh || (link.MaxVisits > 0 && !s.store.HasRecentShareVisit(link.ID, shareVisitorSeed(r)))) {
		visitorSeed := ""
		if !core.IsLinkPreviewCrawler(r.UserAgent()) {
			visitorSeed = ensureShareVisitorCookie(w, r)
		}
		updated, err := s.store.RecordShareVisitDetailed(code, r.UserAgent(), visitorSeed, shareClientIP(r))
		if err != nil {
			if !errors.Is(err, core.ErrShareInactive) || updated == nil {
				writeStoreError(w, err)
				return
			}
			// 另一访客可能抢先用完最后一次额度，不能继续使用旧快照。
			reason = updated.InactiveReason(time.Now().UTC())
		}
		link = updated
	}

	remaining := 0
	if link.MaxVisits > 0 {
		remaining = max(0, link.MaxVisits-link.VisitCount)
	}

	meta := publicShareMeta{
		ShortCode:             link.ShortCode,
		TargetKind:            link.TargetKind,
		Mode:                  link.Mode,
		Shell:                 link.Shell.Effective(),
		SignoffLabel:          link.SignoffLabel,
		HasPasscode:           link.HasPasscode,
		Unlocked:              unlocked,
		InactiveReason:        reason,
		OneTimeLock:           link.OneTimeLock,
		DelegateDecision:      link.DelegateDecision,
		AllowRevote:           link.AllowRevote,
		ShowResultsBeforeVote: link.ShowResultsBeforeVote,
		MaxVisits:             link.MaxVisits,
		VisitCount:            link.VisitCount,
		RemainingVisits:       remaining,
		ExpiresAt:             link.ExpiresAt,
	}

	payload := publicSharePayload{Share: meta}
	// 未解锁或已失效（被吊销/过期/耗尽次数）时绝不吐出任何条目内容；
	// 若是拍板完成后自动锁定（reason == "locked"）且已解锁，允许继续展示只读结果与统计。
	canReadBody := unlocked && (reason == "" || reason == "locked")
	if !canReadBody {
		writeJSON(w, http.StatusOK, payload)
		return
	}

	s.populatePublicShareBody(r, link, reason, &payload)
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handlePublicShareUnlock(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	ip := shareClientIP(r)
	if !s.shareLimiter.allow("unlock:"+code+":"+ip, shareMaxUnlockAttemptsMin, time.Minute, time.Now()) {
		writeJSONError(w, http.StatusTooManyRequests, "too many passcode attempts, please retry later")
		return
	}

	link, ok := s.publicShareLink(code)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "share link not found")
		return
	}
	if reason := link.InactiveReason(time.Now().UTC()); reason != "" && reason != "locked" {
		writeJSONError(w, http.StatusGone, "share link is "+reason)
		return
	}

	var body struct {
		Passcode string `json:"passcode"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !core.VerifySharePasscode(link, body.Passcode) {
		writeJSONError(w, http.StatusForbidden, "invalid passcode")
		return
	}

	cookieVal := s.store.SignSharePassCookie(link)
	//nolint:gosec // G124: Secure dynamically mirrors TLS/X-Forwarded-Proto to keep LAN HTTP functional
	http.SetCookie(w, &http.Cookie{
		Name:     sharePassCookieName(link.ShortCode),
		Value:    cookieVal,
		Path:     "/api/share/" + link.ShortCode,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		MaxAge:   7 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"unlocked": true})
}

func (s *Server) handlePublicShareVote(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	ip := shareClientIP(r)
	if !s.shareLimiter.allow("vote:"+code+":"+ip, shareMaxVotesPerMin, time.Minute, time.Now()) {
		writeJSONError(w, http.StatusTooManyRequests, "too many vote submissions, please slow down")
		return
	}

	link, ok := s.publicShareLink(code)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "share link not found")
		return
	}
	if !s.isShareUnlocked(r, link) {
		writeJSONError(w, http.StatusForbidden, "passcode unlock required")
		return
	}

	var body core.SubmitShareVoteRequest
	if err := decodeJSONBody(r, &body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	var voterSeed string
	if c, err := r.Cookie(shareVoterCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		voterSeed = strings.TrimSpace(c.Value)
	} else {
		buf := make([]byte, 16)
		_, _ = rand.Read(buf)
		voterSeed = hex.EncodeToString(buf)
		//nolint:gosec // G124: Secure dynamically mirrors TLS/X-Forwarded-Proto to keep LAN HTTP functional
		http.SetCookie(w, &http.Cookie{
			Name:     shareVoterCookieName,
			Value:    voterSeed,
			Path:     "/api/share/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
			MaxAge:   90 * 24 * 3600,
		})
	}

	body.ShareCode = code
	body.VoterSeed = voterSeed
	body.ClientIP = ip
	body.UserAgent = r.UserAgent()

	res, err := s.store.SubmitShareVote(body)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrShareInactive):
			writeJSONError(w, http.StatusGone, err.Error())
		case errors.Is(err, core.ErrAlreadyVoted):
			writeJSONError(w, http.StatusConflict, err.Error())
		default:
			writeStoreError(w, err)
		}
		return
	}

	// 若为拍板模式或触发了「让渡选择权」唤醒 Agent，记录只追加高敏感审计轨迹
	s.recordPublicShareVoteAudit(r, code, res)

	// 对外返回前脱敏：不暴露所有者私有设备别名。
	publicVote := res.Vote.Clone()
	publicVote.DeviceAlias = ""
	writeJSON(w, http.StatusOK, &core.SubmitShareVoteResult{
		Vote:             publicVote,
		UpdatedExisting:  res.UpdatedExisting,
		LinkLocked:       res.LinkLocked,
		DelegatedToAgent: res.DelegatedToAgent,
		Summary:          sanitizePublicSummary(res.Summary),
	})
}

func (s *Server) recordPublicShareVoteAudit(r *http.Request, code string, res *core.SubmitShareVoteResult) {
	if !res.DelegatedToAgent && (res.Vote == nil || res.Vote.Role != "signoff") {
		return
	}
	action := "share.signoff"
	summary := "public share signoff submitted"
	if res.DelegatedToAgent {
		action = "share.delegate_decision"
		summary = "delegated decision finalized via share link"
	}
	actorName := "guest"
	if res.Vote != nil && strings.TrimSpace(res.Vote.VoterLabel) != "" {
		actorName = strings.TrimSpace(res.Vote.VoterLabel)
	}
	cm := s.extractRequestClientMeta(r)
	if res.Vote != nil && res.Vote.DeviceFPHash != "" {
		cm.DeviceFPHash = res.Vote.DeviceFPHash
	}
	ownerUID := ""
	if link, ok := s.publicShareLink(code); ok && link != nil {
		ownerUID = link.OwnerUserID
	}
	s.recordAuditWithActor(
		RequestIdentity{
			UserID:     ownerUID,
			Username:   actorName,
			AuthSource: "share_token",
		},
		cm,
		core.AuditCategoryShare,
		action,
		core.AuditResultSuccess,
		"item",
		res.Vote.ItemID,
		summary,
		map[string]any{
			"share_id":           res.Vote.ShareID,
			"short_code":         code,
			"vote_id":            res.Vote.ID,
			"voter_label":        actorName,
			"delegated_to_agent": res.DelegatedToAgent,
			"link_locked":        res.LinkLocked,
			"updated_existing":   res.UpdatedExisting,
		},
	)
}

func (s *Server) findGuestExistingVote(r *http.Request, link *core.ShareLink, itemID string) *core.ShareVote {
	c, err := r.Cookie(shareVoterCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return nil
	}
	voterSeed := strings.TrimSpace(c.Value)
	// 通过校验同一个 share_id + voter_key_hash 查找当前浏览器自己的投票。
	votes := s.store.ListShareVotesByShareID(link.ID)
	for _, v := range votes {
		if v.ItemID != itemID {
			continue
		}
		if matchesShareVoterCookie(link.Salt, voterSeed, v.VoterKeyHash) {
			cp := v.Clone()
			cp.DeviceAlias = ""
			return cp
		}
	}
	return nil
}

func matchesShareVoterCookie(salt, voterSeed, voterKeyHash string) bool {
	if voterSeed == "" || voterKeyHash == "" {
		return false
	}
	return core.MatchVoterKeyHash(salt, voterSeed, voterKeyHash)
}

func sanitizePublicSummary(sum *core.ShareVoteSummary) *core.ShareVoteSummary {
	if sum == nil {
		return nil
	}
	cp := *sum
	if sum.LatestSignoff != nil {
		s := *sum.LatestSignoff
		s.DeviceAlias = ""
		cp.LatestSignoff = &s
	}
	return &cp
}

func shareProxyMediaURL(shortCode string, refType core.RefType, assetID, ref string) string {
	switch refType {
	case core.RefURL:
		return ref
	case core.RefBlob, core.RefPath:
		if assetID != "" {
			return "/api/share/" + url.PathEscape(shortCode) + "/media/" + url.PathEscape(assetID)
		}
		return ""
	default:
		return ""
	}
}

func toPublicMediaAsset(shortCode string, m core.MediaAsset) publicMediaAsset {
	aid := m.AssetID
	if aid == "" && m.RefType == core.RefBlob {
		aid = m.Ref
	}
	pm := publicMediaAsset{
		AssetID: aid,
		Kind:    m.Kind,
		Label:   m.Label,
		Mime:    m.Mime,
		URL:     shareProxyMediaURL(shortCode, m.RefType, aid, m.Ref),
	}
	if m.RefType == core.RefInline {
		pm.Content = m.Content
	}
	return pm
}

func toPublicAskCompare(shortCode string, cmp *core.AskCompare) *publicAskCompare {
	if cmp == nil {
		return nil
	}
	out := &publicAskCompare{}
	if cmp.Before != nil {
		pm := toPublicMediaAsset(shortCode, *cmp.Before)
		out.Before = &pm
	}
	if cmp.After != nil {
		pm := toPublicMediaAsset(shortCode, *cmp.After)
		out.After = &pm
	}
	return out
}

func toPublicAskOptions(shortCode string, opts []core.AskOption) []publicAskOption {
	res := make([]publicAskOption, 0, len(opts))
	for _, o := range opts {
		po := publicAskOption{
			Key:         o.Key,
			Label:       o.Label,
			Desc:        o.Desc,
			Recommended: o.Recommended,
		}
		if o.Preview != nil {
			po.Previews = append(po.Previews, toPublicMediaAsset(shortCode, *o.Preview))
		}
		for _, p := range o.Previews {
			po.Previews = append(po.Previews, toPublicMediaAsset(shortCode, p))
		}
		res = append(res, po)
	}
	return res
}

func toPublicAskQuestions(shortCode string, it *core.Item) []publicAskQuestion {
	if it.Ask == nil {
		return nil
	}
	if len(it.Ask.Questions) == 0 {
		if len(it.Ask.Options) == 0 {
			return nil
		}
		return []publicAskQuestion{{
			ID:            "q1",
			Question:      it.Title,
			MultiSelect:   it.Ask.MultiSelect,
			AllowFreeText: it.Ask.AllowFreeText,
			Options:       toPublicAskOptions(shortCode, it.Ask.Options),
		}}
	}
	out := make([]publicAskQuestion, 0, len(it.Ask.Questions))
	for idx, q := range it.Ask.Questions {
		qid := strings.TrimSpace(q.ID)
		if qid == "" {
			qid = fmt.Sprintf("q%d", idx+1)
		}
		pq := publicAskQuestion{
			ID:            qid,
			Header:        q.Header,
			Question:      q.Question,
			MultiSelect:   q.MultiSelect,
			AllowFreeText: q.AllowFreeText,
			Options:       toPublicAskOptions(shortCode, q.Options),
			Compare:       toPublicAskCompare(shortCode, q.Compare),
		}
		for _, att := range q.Attachments {
			pq.Attachments = append(pq.Attachments, toPublicMediaAsset(shortCode, att))
		}
		out = append(out, pq)
	}
	return out
}

func buildPublicShareItem(shortCode string, it *core.Item) *publicShareItem {
	if it == nil {
		return nil
	}
	out := &publicShareItem{
		ID:      it.ID,
		Kind:    it.Kind,
		Status:  it.Status,
		Title:   it.Title,
		Summary: it.Summary,
	}
	for _, c := range it.Candidates {
		aid := c.AssetID
		if aid == "" && c.RefType == core.RefBlob {
			aid = c.Ref
		}
		pc := publicCandidate{
			ID:    c.ID,
			Label: c.Label,
			Kind:  string(it.Kind),
			URL:   shareProxyMediaURL(shortCode, c.RefType, aid, c.Ref),
			Note:  c.Note,
		}
		if c.RefType == core.RefInline {
			pc.Content = c.Ref
		}
		out.Candidates = append(out.Candidates, pc)
	}
	if it.Ask != nil {
		for _, att := range it.Ask.Attachments {
			out.Attachments = append(out.Attachments, toPublicMediaAsset(shortCode, att))
		}
		out.Compare = toPublicAskCompare(shortCode, it.Ask.Compare)
		out.Questions = toPublicAskQuestions(shortCode, it)
	}
	return out
}

// handlePublicShareMedia 为公开分享页提供严格受控的媒体代理：
// 仅允许读取绑定在当前未过期/未吊销且已解锁的分享目标上的资产，彻底杜绝越权枚举其他 Blob 或本地文件。
func (s *Server) handlePublicShareMedia(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	assetID := strings.TrimSpace(r.PathValue("assetId"))
	subPath := r.PathValue("subpath")

	link, ok := s.publicShareLink(code)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "share link not found")
		return
	}
	if reason := s.store.ShareFollowupReason(link, shareVisitorSeed(r)); reason != "" && reason != "locked" {
		writeJSONError(w, http.StatusGone, "share link is "+reason)
		return
	}
	if !s.isShareUnlocked(r, link) {
		writeJSONError(w, http.StatusForbidden, "passcode unlock required")
		return
	}
	refType, refVal, matched := s.resolveSharedAsset(r.Context(), link, assetID)
	if !matched {
		writeJSONError(w, http.StatusNotFound, "asset not part of shared target")
		return
	}
	switch refType {
	case core.RefBlob:
		s.servePublicShareBlob(w, r, refVal, subPath)
	case core.RefPath:
		servePublicSharePath(w, r, refVal, subPath)
	default:
		writeJSONError(w, http.StatusNotFound, "unsupported shared asset type")
	}
}

func (s *Server) servePublicShareBlob(w http.ResponseWriter, r *http.Request, blobID, subPath string) {
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}
	meta, err := s.blobs.Stat(r.Context(), blobID)
	if err != nil {
		writeBlobError(w, err)
		return
	}
	if meta.Kind == blob.KindArchive && subPath == "" && !strings.HasSuffix(r.URL.Path, "/") {
		//nolint:gosec // G710: same-origin trailing slash redirect for HTML archive relative paths
		http.Redirect(w, r, r.URL.Path+"/", http.StatusFound)
		return
	}
	rc, contentType, size, err := s.blobs.Open(r.Context(), blobID, subPath)
	if err != nil {
		writeBlobError(w, err)
		return
	}
	defer func() { _ = rc.Close() }()
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if rs, ok := rc.(io.ReadSeeker); ok {
		name := subPath
		if name == "" {
			name = meta.Filename
		}
		if name == "" {
			name = blobID
		}
		http.ServeContent(w, r, name, time.Time{}, rs)
		return
	}
	if size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, rc)
}

func servePublicSharePath(w http.ResponseWriter, r *http.Request, refVal, subPath string) {
	targetPath, redirectToDir, status, err := resolveSafeAssetPath(refVal, subPath)
	if err != nil {
		writeJSONError(w, status, err.Error())
		return
	}
	if redirectToDir && !strings.HasSuffix(r.URL.Path, "/") {
		//nolint:gosec // G710: same-origin trailing slash redirect for HTML dir relative paths
		http.Redirect(w, r, r.URL.Path+"/", http.StatusFound)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, targetPath)
}

func matchSharedMedia(m *core.MediaAsset, assetID string) (core.RefType, string, bool) {
	if m == nil {
		return "", "", false
	}
	if m.AssetID == assetID || (m.RefType == core.RefBlob && m.Ref == assetID) {
		return m.RefType, m.Ref, true
	}
	return "", "", false
}

func findAssetInMediaSlice(list []core.MediaAsset, assetID string) (core.RefType, string, bool) {
	for i := range list {
		if rt, rv, ok := matchSharedMedia(&list[i], assetID); ok {
			return rt, rv, true
		}
	}
	return "", "", false
}

func findAssetInCompare(cmp *core.AskCompare, assetID string) (core.RefType, string, bool) {
	if cmp == nil {
		return "", "", false
	}
	if rt, rv, ok := matchSharedMedia(cmp.Before, assetID); ok {
		return rt, rv, true
	}
	return matchSharedMedia(cmp.After, assetID)
}

func findAssetInOptions(opts []core.AskOption, assetID string) (core.RefType, string, bool) {
	for i := range opts {
		if rt, rv, ok := matchSharedMedia(opts[i].Preview, assetID); ok {
			return rt, rv, true
		}
		if rt, rv, ok := findAssetInMediaSlice(opts[i].Previews, assetID); ok {
			return rt, rv, true
		}
	}
	return "", "", false
}

func findSharedItemAsset(item *core.Item, assetID string) (core.RefType, string, bool) {
	if item == nil || assetID == "" {
		return "", "", false
	}
	for i := range item.Candidates {
		c := &item.Candidates[i]
		if c.AssetID == assetID || (c.RefType == core.RefBlob && c.Ref == assetID) {
			return c.RefType, c.Ref, true
		}
	}
	if item.Ask == nil {
		return "", "", false
	}
	if rt, rv, ok := findAssetInCompare(item.Ask.Compare, assetID); ok {
		return rt, rv, true
	}
	if rt, rv, ok := findAssetInMediaSlice(item.Ask.Attachments, assetID); ok {
		return rt, rv, true
	}
	if rt, rv, ok := findAssetInOptions(item.Ask.Options, assetID); ok {
		return rt, rv, true
	}
	for i := range item.Ask.Questions {
		q := &item.Ask.Questions[i]
		if rt, rv, ok := findAssetInCompare(q.Compare, assetID); ok {
			return rt, rv, true
		}
		if rt, rv, ok := findAssetInMediaSlice(q.Attachments, assetID); ok {
			return rt, rv, true
		}
		if rt, rv, ok := findAssetInOptions(q.Options, assetID); ok {
			return rt, rv, true
		}
	}
	return "", "", false
}
