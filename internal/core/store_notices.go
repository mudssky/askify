package core

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (s *Store) trackNoticeIDSequence(id string) {
	parts := strings.Split(id, "-")
	if len(parts) != 3 || parts[0] != "nt" {
		return
	}
	day := parts[1]
	seq, err := strconv.Atoi(parts[2])
	if err != nil {
		return
	}
	if seq > s.noticeSeqByDay[day] {
		s.noticeSeqByDay[day] = seq
	}
}

func (s *Store) nextNoticeIDLocked(now time.Time) string {
	day := now.UTC().Format("20060102")
	for {
		s.noticeSeqByDay[day]++
		id := fmt.Sprintf("nt-%s-%03d", day, s.noticeSeqByDay[day])
		exists := false
		for _, n := range s.notices {
			if n.ID == id {
				exists = true
				break
			}
		}
		if !exists {
			return id
		}
	}
}

func (s *Store) countUnreadNoticesLocked() int {
	unread := 0
	for _, n := range s.notices {
		if n != nil && !n.Read {
			unread++
		}
	}
	return unread
}

// CreateNotice 创建或折叠单向非阻塞通知：持久化至 SQLite 并通过 SSE 广播 notice.created / notice.updated，
// 不进入审阅 pending 队列，不影响 pending_count 统计。
func (s *Store) CreateNotice(req CreateNoticeRequest) (*Notice, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return nil, fmt.Errorf("%w: notice title is required", ErrInvalidInput)
	}
	level := NoticeLevel(strings.ToLower(strings.TrimSpace(string(req.Level))))
	if level == "" {
		level = NoticeInfo
	}
	if !level.IsValid() {
		return nil, fmt.Errorf("%w: invalid notice level %q (want info|success|warn|error)", ErrInvalidInput, req.Level)
	}
	linkURL := strings.TrimSpace(req.URL)
	if linkURL != "" {
		if err := ValidateURLRef(linkURL); err != nil {
			return nil, err
		}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "cli"
	}
	project := strings.TrimSpace(req.Project)
	host := strings.TrimSpace(req.Host)
	body := strings.TrimSpace(req.Body)
	dedupeKey, groupKey, explicitDedupe := BuildNoticeGroupKey(req.DedupeKey, source, project, title)

	now := s.now().UTC()

	s.mu.Lock()
	ownerID := strings.TrimSpace(req.OwnerUserID)
	quietSuppressed := s.getModeForUserLocked(ownerID).QuietHours.ShouldSuppressNotice(level, now)

	// 查找可折叠的既有通知（仅在同归属用户内折叠，绝不跨用户合并）：
	// - 显式 dedupe_key：匹配最新一条同 groupKey；
	// - 未显式指定 dedupe_key：仅匹配最近 DefaultNoticeAutoMergeWindow（10 分钟）内同 (source, project, title)。
	matchIdx := -1
	for i, cand := range slices.Backward(s.notices) {
		if cand == nil || cand.GroupKey != groupKey || strings.TrimSpace(cand.OwnerUserID) != ownerID {
			continue
		}
		if explicitDedupe || now.Sub(cand.LastSeenAt) <= DefaultNoticeAutoMergeWindow {
			matchIdx = i
			break
		}
	}

	var (
		evType        EventType
		result        *Notice
		suppressAlert bool
		opErr         error
	)

	input := noticeWriteInput{
		ownerUserID:     ownerID,
		title:           title,
		body:            body,
		level:           level,
		project:         project,
		host:            host,
		source:          source,
		linkURL:         linkURL,
		dedupeKey:       dedupeKey,
		groupKey:        groupKey,
		quietSuppressed: quietSuppressed,
		now:             now,
	}
	if matchIdx >= 0 {
		result, suppressAlert, opErr = s.foldNoticeLocked(matchIdx, input)
		evType = EventNoticeUpdated
	} else {
		result, suppressAlert, opErr = s.insertNoticeLocked(input)
		evType = EventNoticeCreated
	}
	if opErr != nil {
		s.mu.Unlock()
		return nil, opErr
	}

	unread := s.countUnreadNoticesForUserLocked(ownerID)
	localSuppressor := s.shouldSuppressLocalAlert
	s.mu.Unlock()

	if !suppressAlert && localSuppressor != nil && localSuppressor(now) {
		suppressAlert = true
	}

	s.bus.Publish(Event{
		Type:              evType,
		OwnerUserID:       result.OwnerUserID,
		Notice:            result.Clone(),
		NoticeID:          result.ID,
		NoticeUnreadCount: &unread,
		SuppressAlert:     suppressAlert,
		Timestamp:         now,
	})
	return result, nil
}

// ConsumeReadyNoticeDigests 按归属取出免打扰已结束的未读通知。
// Deferred 本身就是已持久化的窗口标记，重启或错过一次定时检查也不丢失汇总。
func (s *Store) ConsumeReadyNoticeDigests(now time.Time) map[string][]*Notice {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make(map[string][]*Notice)
	ready := make(map[string]bool)
	for i, n := range s.notices {
		if n == nil || n.Read || !n.Deferred {
			continue
		}
		owner := n.OwnerUserID
		if _, ok := ready[owner]; !ok {
			qh := s.getModeForUserLocked(owner).QuietHours
			ready[owner] = qh.SummaryOnEnd && !qh.IsActiveAt(now)
		}
		if !ready[owner] {
			continue
		}
		updated := n.Clone()
		updated.Deferred = false
		if s.repo != nil {
			if err := s.repo.UpsertNotice(updated); err != nil {
				continue
			}
		}
		s.notices[i] = updated
		out[owner] = append(out[owner], updated.Clone())
	}
	return out
}

type noticeWriteInput struct {
	ownerUserID     string
	title           string
	body            string
	level           NoticeLevel
	project         string
	host            string
	source          string
	linkURL         string
	dedupeKey       string
	groupKey        string
	quietSuppressed bool
	now             time.Time
}

func (s *Store) foldNoticeLocked(matchIdx int, in noticeWriteInput) (*Notice, bool, error) {
	updated := s.notices[matchIdx].Clone()
	updated.Title = in.title
	updated.Body = in.body
	updated.Level = in.level
	if in.project != "" {
		updated.Project = in.project
	}
	if in.host != "" {
		updated.Host = in.host
	}
	if in.source != "" {
		updated.Source = in.source
	}
	if in.linkURL != "" {
		updated.URL = in.linkURL
	}
	if in.dedupeKey != "" {
		updated.DedupeKey = in.dedupeKey
	}
	updated.OccurrenceCount = max(updated.OccurrenceCount+1, 2)
	updated.Read = false
	updated.ReadAt = nil
	updated.LastSeenAt = in.now

	cooldownSuppressed := updated.LastAlertAt != nil && in.now.Sub(*updated.LastAlertAt) < DefaultNoticeAlertCooldown
	suppressAlert := in.quietSuppressed || cooldownSuppressed
	if in.quietSuppressed {
		updated.Deferred = true
	} else if !suppressAlert {
		t := in.now
		updated.LastAlertAt = &t
		updated.Deferred = false
	}

	if s.repo != nil {
		if err := s.repo.UpsertNotice(updated); err != nil {
			return nil, false, err
		}
	}
	// 移除旧位置并追加到队尾，保持 s.notices 按 last_seen_at 升序排列
	s.notices = append(s.notices[:matchIdx], s.notices[matchIdx+1:]...)
	s.notices = append(s.notices, updated)
	return updated.Clone(), suppressAlert, nil
}

func (s *Store) insertNoticeLocked(in noticeWriteInput) (*Notice, bool, error) {
	n := &Notice{
		ID:              s.nextNoticeIDLocked(in.now),
		OwnerUserID:     in.ownerUserID,
		Title:           in.title,
		Body:            in.body,
		Level:           in.level,
		Project:         in.project,
		Host:            in.host,
		Source:          in.source,
		URL:             in.linkURL,
		DedupeKey:       in.dedupeKey,
		GroupKey:        in.groupKey,
		OccurrenceCount: 1,
		Read:            false,
		Deferred:        in.quietSuppressed,
		CreatedAt:       in.now,
		LastSeenAt:      in.now,
	}
	suppressAlert := in.quietSuppressed
	if !suppressAlert {
		t := in.now
		n.LastAlertAt = &t
	}
	if s.repo != nil {
		if err := s.repo.UpsertNotice(n); err != nil {
			return nil, false, err
		}
	}
	s.notices = append(s.notices, n)
	if len(s.notices) > maxNoticeHistory {
		overflow := len(s.notices) - maxNoticeHistory
		dropped := s.notices[:overflow]
		s.notices = s.notices[overflow:]
		if s.repo != nil {
			for _, old := range dropped {
				_ = s.repo.DeleteNotice(old.ID)
			}
		}
	}
	return n.Clone(), suppressAlert, nil
}

// ListNotices 按最近发生时间倒序返回最近的单向非阻塞通知。
func (s *Store) ListNotices(limit int) []*Notice {
	res := s.QueryNotices(NoticeListFilter{Limit: limit})
	return res.Notices
}

// QueryNotices 按多维过滤条件与分页参数倒序查询通知收件箱，并返回总数与全局未读数。
func (s *Store) QueryNotices(filter NoticeListFilter) NoticeListResult {
	s.mu.RLock()
	defer s.mu.RUnlock()

	unread := s.countUnreadNoticesForUserLocked(filter.OwnerUserID)
	matched := make([]*Notice, 0, len(s.notices))
	for _, n := range slices.Backward(s.notices) {
		if matchesNoticeFilter(n, filter) {
			matched = append(matched, n.Clone())
		}
	}
	total := len(matched)
	limit := filter.Limit
	if limit <= 0 {
		limit = DefaultNoticeListLimit
	}
	limit = min(limit, MaxNoticeListLimit)
	offset := max(filter.Offset, 0)
	if offset >= total {
		return NoticeListResult{
			Notices:     []*Notice{},
			Total:       total,
			UnreadCount: unread,
			Count:       0,
			Limit:       limit,
			Offset:      offset,
		}
	}
	end := min(offset+limit, total)
	page := matched[offset:end]
	return NoticeListResult{
		Notices:     page,
		Total:       total,
		UnreadCount: unread,
		Count:       len(page),
		Limit:       limit,
		Offset:      offset,
	}
}

// UnreadNoticeCount 返回当前未读通知总数。
func (s *Store) UnreadNoticeCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.countUnreadNoticesLocked()
}

// MarkNoticeRead 标记单条通知为已读或未读，持久化并广播 notice.read 事件。
func (s *Store) MarkNoticeRead(id string, read bool) (*Notice, int, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, 0, fmt.Errorf("%w: notice id is required", ErrInvalidInput)
	}
	now := s.now().UTC()

	s.mu.Lock()
	idx := -1
	for i, n := range s.notices {
		if n != nil && n.ID == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return nil, 0, fmt.Errorf("%w: notice %s", ErrNotFound, target)
	}
	updated := s.notices[idx].Clone()
	updated.Read = read
	if read {
		t := now
		updated.ReadAt = &t
		updated.Deferred = false
	} else {
		updated.ReadAt = nil
	}
	if s.repo != nil {
		if err := s.repo.UpsertNotice(updated); err != nil {
			s.mu.Unlock()
			return nil, 0, err
		}
	}
	s.notices[idx] = updated
	unread := s.countUnreadNoticesForUserLocked(updated.OwnerUserID)
	cloned := updated.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:              EventNoticeRead,
		OwnerUserID:       cloned.OwnerUserID,
		Notice:            cloned.Clone(),
		NoticeID:          cloned.ID,
		NoticeUnreadCount: &unread,
		Timestamp:         now,
	})
	return cloned, unread, nil
}

// MarkAllNoticesRead 批量将符合条件的未读通知标记为已读，持久化并广播 notice.read 事件。
func (s *Store) MarkAllNoticesRead(filter NoticeListFilter) (int, int, error) {
	now := s.now().UTC()
	unreadOnly := true
	filter.Unread = &unreadOnly

	s.mu.Lock()
	changed := 0
	for i, n := range s.notices {
		if n == nil || n.Read || !matchesNoticeFilter(n, filter) {
			continue
		}
		updated := n.Clone()
		updated.Read = true
		t := now
		updated.ReadAt = &t
		updated.Deferred = false
		if s.repo != nil {
			if err := s.repo.UpsertNotice(updated); err != nil {
				s.mu.Unlock()
				return changed, s.countUnreadNoticesLocked(), err
			}
		}
		s.notices[i] = updated
		changed++
	}
	unread := s.countUnreadNoticesLocked()
	s.mu.Unlock()

	if changed > 0 {
		s.bus.Publish(Event{
			Type:              EventNoticeRead,
			NoticeUnreadCount: &unread,
			Timestamp:         now,
		})
	}
	return changed, unread, nil
}

// DeleteNotice 删除单条通知并广播 notice.deleted 事件。
func (s *Store) DeleteNotice(id string) (int, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return 0, fmt.Errorf("%w: notice id is required", ErrInvalidInput)
	}
	now := s.now().UTC()

	s.mu.Lock()
	idx := -1
	for i, n := range s.notices {
		if n != nil && n.ID == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return 0, fmt.Errorf("%w: notice %s", ErrNotFound, target)
	}
	if s.repo != nil {
		if err := s.repo.DeleteNotice(target); err != nil && !errors.Is(err, ErrNotFound) {
			s.mu.Unlock()
			return 0, err
		}
	}
	deletedOwner := s.notices[idx].OwnerUserID
	s.notices = append(s.notices[:idx], s.notices[idx+1:]...)
	unread := s.countUnreadNoticesForUserLocked(deletedOwner)
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:              EventNoticeDeleted,
		OwnerUserID:       deletedOwner,
		NoticeID:          target,
		NoticeUnreadCount: &unread,
		Timestamp:         now,
	})
	return unread, nil
}

// ClearNotices 批量清空通知（readOnly=true 时仅清理已读通知）并广播 notice.deleted 事件。
func (s *Store) ClearNotices(readOnly bool) (int, int, error) {
	now := s.now().UTC()

	s.mu.Lock()
	if s.repo != nil {
		if _, err := s.repo.DeleteNotices(readOnly); err != nil {
			s.mu.Unlock()
			return 0, s.countUnreadNoticesLocked(), err
		}
	}
	kept := make([]*Notice, 0, len(s.notices))
	removed := 0
	for _, n := range s.notices {
		if n == nil {
			continue
		}
		if !readOnly || n.Read {
			removed++
			continue
		}
		kept = append(kept, n)
	}
	s.notices = kept
	unread := s.countUnreadNoticesLocked()
	s.mu.Unlock()

	if removed > 0 {
		s.bus.Publish(Event{
			Type:              EventNoticeDeleted,
			NoticeUnreadCount: &unread,
			Timestamp:         now,
		})
	}
	return removed, unread, nil
}
