package core

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	DeviceClassMobile  = "mobile"
	DeviceClassDesktop = "desktop"
)

// ShareVisit 表示单次真实访客打开分享链接的轻量统计事件（已排除聊天预览爬虫）。
type ShareVisit struct {
	ID            string    `json:"id"`
	ShareID       string    `json:"share_id"`
	VisitorFPHash string    `json:"visitor_fp_hash"`
	UASummary     string    `json:"ua_summary,omitempty"`
	DeviceClass   string    `json:"device_class"` // mobile | desktop
	VisitedAt     time.Time `json:"visited_at"`
}

// Clone 深拷贝 ShareVisit。
func (v *ShareVisit) Clone() *ShareVisit {
	if v == nil {
		return nil
	}
	cp := *v
	return &cp
}

// ShareDeviceBucket 表示客户端/终端分布统计桶。
type ShareDeviceBucket struct {
	Label   string `json:"label"`
	Count   int    `json:"count"`
	Percent int    `json:"percent"`
}

// ShareLinkAnalytics 汇总单条分享链接的 PV、UV、投票转化率与设备分布。
type ShareLinkAnalytics struct {
	ShareID        string              `json:"share_id"`
	PV             int                 `json:"pv"`
	UV             int                 `json:"uv"`
	VoteCount      int                 `json:"vote_count"`
	ConversionRate int                 `json:"conversion_rate"`
	MobileVisits   int                 `json:"mobile_visits"`
	DesktopVisits  int                 `json:"desktop_visits"`
	TopClients     []ShareDeviceBucket `json:"top_clients,omitempty"`
	LastVisitedAt  *time.Time          `json:"last_visited_at,omitempty"`
}

// ShareCenterOverview 汇总全站分享链接的总览指标，供分享管理中心顶部概览卡渲染。
type ShareCenterOverview struct {
	TotalLinks         int                 `json:"total_links"`
	ActiveLinks        int                 `json:"active_links"`
	TotalPV            int                 `json:"total_pv"`
	TotalUV            int                 `json:"total_uv"`
	TotalVotes         int                 `json:"total_votes"`
	MobilePercent      int                 `json:"mobile_percent"`
	DesktopPercent     int                 `json:"desktop_percent"`
	ClientDistribution []ShareDeviceBucket `json:"client_distribution,omitempty"`
}

// RenewShareLinkRequest 定义单条分享链接的续期/放宽配额请求。
type RenewShareLinkRequest struct {
	TTLSeconds *int  `json:"ttl_seconds,omitempty"`
	MaxVisits  *int  `json:"max_visits,omitempty"`
	Unlock     *bool `json:"unlock,omitempty"`
}

// ClassifyDeviceClass 根据 User-Agent 识别移动端与桌面端。
func ClassifyDeviceClass(ua string) string {
	low := strings.ToLower(strings.TrimSpace(ua))
	switch {
	case strings.Contains(low, "iphone"),
		strings.Contains(low, "ipad"),
		strings.Contains(low, "android"),
		strings.Contains(low, "mobile"),
		strings.Contains(low, "harmonyos"):
		return DeviceClassMobile
	default:
		return DeviceClassDesktop
	}
}

// RecordShareVisitDetailed 递增分享链接 PV 并写入一条真实访客访问记录（用于 UV 与设备分布统计）。
// 聊天软件预览爬虫会自动跳过，不消耗配额也不污染 PV/UV。
func (s *Store) RecordShareVisitDetailed(code, userAgent, visitorSeed, clientIP string) (*ShareLink, error) {
	if IsLinkPreviewCrawler(userAgent) {
		l, ok := s.GetShareLinkByCode(code)
		if !ok {
			return nil, fmt.Errorf("%w: share link", ErrNotFound)
		}
		return l, nil
	}

	s.mu.Lock()
	id, ok := s.shareCodeIndex[strings.TrimSpace(code)]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: share link", ErrNotFound)
	}
	l := s.shareLinks[id]
	if l == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: share link", ErrNotFound)
	}
	now := s.now().UTC()
	if reason := l.InactiveReason(now); reason != "" {
		cp := l.Clone()
		s.mu.Unlock()
		return cp, fmt.Errorf("%w: %s", ErrShareInactive, reason)
	}
	cp := l.Clone()
	cp.VisitCount++
	cp.UpdatedAt = now
	visit := buildShareVisitRecord(cp.ID, s.shareInstanceSalt, userAgent, visitorSeed, clientIP, now)
	if err := s.repo.CommitChanges(StoreChanges{Link: cp, Visit: visit}); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.shareLinks[cp.ID] = cp.Clone()
	if visit != nil {
		s.shareVisits = append(s.shareVisits, visit.Clone())
	}
	s.mu.Unlock()
	return cp.Clone(), nil
}

func buildShareVisitRecord(shareID, instanceSalt, userAgent, visitorSeed, clientIP string, now time.Time) *ShareVisit {
	idSuffix, err := randomHex(6)
	if err != nil {
		return nil
	}
	uaSummary := SummarizeUserAgent(userAgent)
	seed := strings.TrimSpace(visitorSeed)
	if seed == "" {
		seed = strings.TrimSpace(clientIP) + "|" + uaSummary
	}

	return &ShareVisit{
		ID:            "vst-" + idSuffix,
		ShareID:       shareID,
		VisitorFPHash: visitorFingerprint(instanceSalt, seed),
		UASummary:     uaSummary,
		DeviceClass:   ClassifyDeviceClass(userAgent),
		VisitedAt:     now,
	}
}

func visitorFingerprint(salt, seed string) string {
	sum := sha256.Sum256([]byte("visit:" + salt + ":" + seed))
	return hex.EncodeToString(sum[:16])
}

// ShareFollowupReason 仅用于已打开页面的媒体、投票及结果刷新，不授予新的计次访问。
func (s *Store) ShareFollowupReason(link *ShareLink, visitorSeed string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.shareFollowupReasonLocked(link, visitorSeed, s.now().UTC())
}

func (s *Store) shareFollowupReasonLocked(link *ShareLink, visitorSeed string, now time.Time) string {
	reason := link.InactiveReason(now)
	if reason == "max_visits_reached" && s.hasRecentVisitLocked(link.ID, visitorSeed, now) {
		return ""
	}
	return reason
}

// HasRecentShareVisit 判断限次链接的结果刷新是否属于已计次的页面。
func (s *Store) HasRecentShareVisit(shareID, visitorSeed string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasRecentVisitLocked(shareID, visitorSeed, s.now().UTC())
}

func (s *Store) hasRecentVisitLocked(shareID, visitorSeed string, now time.Time) bool {
	visitorSeed = strings.TrimSpace(visitorSeed)
	if visitorSeed == "" {
		return false
	}
	// 访问记录按时间升序载入、追加。只接受同链接、同一访客最近 15 分钟的计次记录。
	fp := visitorFingerprint(s.shareInstanceSalt, visitorSeed)
	for _, v := range slices.Backward(s.shareVisits) {
		if now.Sub(v.VisitedAt) >= 15*time.Minute {
			break
		}
		if v.ShareID == shareID && v.VisitorFPHash == fp && !v.VisitedAt.After(now) {
			return true
		}
	}
	return false
}

// RenewShareLink 对未吊销的分享链接延长有效期、调整访问上限或解除一次性锁定。
func (s *Store) RenewShareLink(id string, req RenewShareLinkRequest) (*ShareLink, error) {
	s.mu.Lock()
	l, ok := s.shareLinks[strings.TrimSpace(id)]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: share link %s", ErrNotFound, id)
	}
	if l.RevokedAt != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: revoked share link cannot be renewed", ErrInvalidInput)
	}
	now := s.now().UTC()
	cp := l.Clone()
	if req.TTLSeconds != nil {
		if *req.TTLSeconds <= 0 {
			cp.ExpiresAt = nil
		} else {
			t := now.Add(time.Duration(*req.TTLSeconds) * time.Second)
			cp.ExpiresAt = &t
		}
	} else {
		// 默认一键续期 +24h（从当前时刻起算）
		t := now.Add(24 * time.Hour)
		cp.ExpiresAt = &t
	}
	if req.MaxVisits != nil {
		cp.MaxVisits = max(0, *req.MaxVisits)
	}
	if req.Unlock != nil && *req.Unlock {
		cp.LockedAt = nil
	}
	cp.UpdatedAt = now
	if err := s.repo.UpsertShareLink(cp); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.shareLinks[cp.ID] = cp.Clone()
	s.mu.Unlock()
	s.publishShareEvent(cp.TargetID)
	return cp.Clone(), nil
}

// BatchRevokeShareLinks 批量吊销多条分享链接，返回实际吊销的链接 ID 列表。
func (s *Store) BatchRevokeShareLinks(ids []string) ([]string, error) {
	cleanIDs := normalizeUniqueIDs(ids)
	if len(cleanIDs) == 0 {
		return []string{}, nil
	}
	revoked := make([]string, 0, len(cleanIDs))
	for _, id := range cleanIDs {
		if _, err := s.RevokeShareLink(id); err == nil {
			revoked = append(revoked, id)
		}
	}
	return revoked, nil
}

// GetShareLinkAnalytics 计算单条分享链接的 PV、UV、投票转化率与客户端分布。
func (s *Store) GetShareLinkAnalytics(shareID string) *ShareLinkAnalytics {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.computeLinkAnalyticsLocked(strings.TrimSpace(shareID))
}

func (s *Store) computeLinkAnalyticsLocked(sid string) *ShareLinkAnalytics {
	out := &ShareLinkAnalytics{ShareID: sid}
	if l := s.shareLinks[sid]; l != nil {
		out.PV = l.VisitCount
	}

	uvSet := make(map[string]struct{})
	clientCounts := make(map[string]int)
	visitRows := 0
	for _, v := range s.shareVisits {
		if v.ShareID != sid {
			continue
		}
		visitRows++
		if v.VisitorFPHash != "" {
			uvSet[v.VisitorFPHash] = struct{}{}
		}
		if v.DeviceClass == DeviceClassMobile {
			out.MobileVisits++
		} else {
			out.DesktopVisits++
		}
		if label := strings.TrimSpace(v.UASummary); label != "" {
			clientCounts[label]++
		}
		if out.LastVisitedAt == nil || v.VisitedAt.After(*out.LastVisitedAt) {
			ts := v.VisitedAt
			out.LastVisitedAt = &ts
		}
	}
	if visitRows > out.PV {
		out.PV = visitRows
	}
	out.UV = len(uvSet)
	if out.UV == 0 && out.PV > 0 {
		out.UV = out.PV
	}

	for _, vote := range s.shareVotes {
		if vote.ShareID == sid {
			out.VoteCount++
		}
	}
	if out.UV > 0 && out.VoteCount > 0 {
		rate := (out.VoteCount*100 + out.UV/2) / out.UV
		out.ConversionRate = min(100, rate)
	}
	out.TopClients = rankDeviceBuckets(clientCounts, visitRows, 6)
	return out
}

// GetShareCenterOverview 汇总全站所有分享链接的 PV / UV / 投票与设备占比。
func (s *Store) GetShareCenterOverview() *ShareCenterOverview {
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := s.now().UTC()
	out := &ShareCenterOverview{
		TotalLinks: len(s.shareLinks),
		TotalVotes: len(s.shareVotes),
	}

	for _, l := range s.shareLinks {
		out.TotalPV += l.VisitCount
		if l.InactiveReason(now) == "" {
			out.ActiveLinks++
		}
	}

	uvSet := make(map[string]struct{})
	clientCounts := make(map[string]int)
	mobile := 0
	desktop := 0
	for _, v := range s.shareVisits {
		if v.VisitorFPHash != "" {
			uvSet[v.VisitorFPHash] = struct{}{}
		}
		if v.DeviceClass == DeviceClassMobile {
			mobile++
		} else {
			desktop++
		}
		if label := strings.TrimSpace(v.UASummary); label != "" {
			clientCounts[label]++
		}
	}
	if len(s.shareVisits) > out.TotalPV {
		out.TotalPV = len(s.shareVisits)
	}
	out.TotalUV = len(uvSet)
	totalClassified := mobile + desktop
	if totalClassified > 0 {
		out.MobilePercent = (mobile*100 + totalClassified/2) / totalClassified
		out.DesktopPercent = 100 - out.MobilePercent
	}
	out.ClientDistribution = rankDeviceBuckets(clientCounts, totalClassified, 6)
	return out
}

// ListShareVisits 返回单条分享链接最近的真实访客访问记录（按时间倒序）。
func (s *Store) ListShareVisits(shareID string, limit int) []*ShareVisit {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sid := strings.TrimSpace(shareID)
	out := make([]*ShareVisit, 0)
	for _, v := range slices.Backward(s.shareVisits) {
		if v.ShareID != sid {
			continue
		}
		out = append(out, v.Clone())
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func rankDeviceBuckets(counts map[string]int, total, limit int) []ShareDeviceBucket {
	if len(counts) == 0 || total <= 0 {
		return nil
	}
	out := make([]ShareDeviceBucket, 0, len(counts))
	for label, count := range counts {
		pct := (count*100 + total/2) / total
		out = append(out, ShareDeviceBucket{
			Label:   label,
			Count:   count,
			Percent: pct,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
