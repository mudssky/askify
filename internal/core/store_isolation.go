package core

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	scopedFolderPrefix = "u:"
	scopedFolderSep    = "::"
)

// OwnerMatches 判断记录归属 ownerUserID 是否对当前查看者 viewerUserID 可见：
// - viewerUserID 为空表示单人模式或内部无过滤调用，返回 true；
// - 多用户模式下仅当记录归属与当前用户严格一致时可见。
func OwnerMatches(ownerUserID, viewerUserID string) bool {
	viewer := strings.TrimSpace(viewerUserID)
	if viewer == "" {
		return true
	}
	return strings.TrimSpace(ownerUserID) == viewer
}

// ScopedFolderKey 计算虚拟目录在 SQLite / 内存索引中的作用域键：
// - 单人模式（ownerUserID==""）保持原路径作为键，100% 向后兼容；
// - 多用户模式按 "u:<userID>::<cleanPath>" 隔离，确保不同成员可建同名目录互不冲突。
func ScopedFolderKey(ownerUserID, cleanPath string) string {
	owner := strings.TrimSpace(ownerUserID)
	if owner == "" {
		return cleanPath
	}
	return scopedFolderPrefix + owner + scopedFolderSep + cleanPath
}

// ParseScopedFolderKey 还原作用域键中的 ownerUserID 与干净路径。
func ParseScopedFolderKey(raw string) (ownerUserID, cleanPath string) {
	if rest, ok := strings.CutPrefix(raw, scopedFolderPrefix); ok {
		if idx := strings.Index(rest, scopedFolderSep); idx > 0 {
			return rest[:idx], rest[idx+len(scopedFolderSep):]
		}
	}
	return "", raw
}

func isLegacyOwner(owner string) bool {
	trimmed := strings.TrimSpace(owner)
	return trimmed == "" || trimmed == DefaultUserID
}

// ClaimLegacyData 将历史单人数据（owner_user_id 为空或 default）平滑认领至首个管理员账号。
// 幂等操作，可重复调用。
func (s *Store) ClaimLegacyData(adminUserID string) error {
	uid := strings.TrimSpace(adminUserID)
	if uid == "" || uid == DefaultUserID {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.claimLegacyItemsLocked(uid); err != nil {
		return err
	}
	if err := s.claimLegacyNoticesLocked(uid); err != nil {
		return err
	}
	if err := s.claimLegacyArtifactsAndFoldersLocked(uid); err != nil {
		return err
	}
	if err := s.claimLegacySharesLocked(uid); err != nil {
		return err
	}
	s.claimLegacyPreferencesLocked(uid)
	return nil
}

func (s *Store) claimLegacyItemsLocked(uid string) error {
	for id, item := range s.items {
		if item == nil || !isLegacyOwner(item.OwnerUserID) {
			continue
		}
		cp := item.Clone()
		cp.OwnerUserID = uid
		if s.repo != nil {
			if err := s.repo.UpsertItem(cp); err != nil {
				return err
			}
		}
		s.items[id] = cp
	}
	return nil
}

func (s *Store) claimLegacyNoticesLocked(uid string) error {
	for i, n := range s.notices {
		if n == nil || !isLegacyOwner(n.OwnerUserID) {
			continue
		}
		cp := n.Clone()
		cp.OwnerUserID = uid
		if s.repo != nil {
			if err := s.repo.UpsertNotice(cp); err != nil {
				return err
			}
		}
		s.notices[i] = cp
	}
	return nil
}

func (s *Store) claimLegacyArtifactsAndFoldersLocked(uid string) error {
	for id, a := range s.artifacts {
		if a == nil || !isLegacyOwner(a.OwnerUserID) {
			continue
		}
		cp := a.Clone()
		cp.OwnerUserID = uid
		if s.repo != nil {
			if err := s.repo.UpsertArtifact(cp); err != nil {
				return err
			}
		}
		s.artifacts[id] = cp
	}

	legacyFolderKeys := make([]string, 0)
	for key, f := range s.artifactFolders {
		if f != nil && isLegacyOwner(f.OwnerUserID) {
			legacyFolderKeys = append(legacyFolderKeys, key)
		}
	}
	for _, oldKey := range legacyFolderKeys {
		f := s.artifactFolders[oldKey]
		if f == nil {
			continue
		}
		cp := *f
		cp.OwnerUserID = uid
		newKey := ScopedFolderKey(uid, cp.Path)
		if s.repo != nil {
			if err := s.repo.UpsertArtifactFolder(&cp); err != nil {
				return err
			}
			if oldKey != newKey {
				_ = s.repo.DeleteArtifactFolder(oldKey)
			}
		}
		delete(s.artifactFolders, oldKey)
		s.artifactFolders[newKey] = &cp
	}
	return nil
}

func (s *Store) claimLegacySharesLocked(uid string) error {
	for id, link := range s.shareLinks {
		if link == nil || !isLegacyOwner(link.OwnerUserID) {
			continue
		}
		cp := link.Clone()
		cp.OwnerUserID = uid
		if s.repo != nil {
			if err := s.repo.UpsertShareLink(cp); err != nil {
				return err
			}
		}
		s.shareLinks[id] = cp
	}
	return nil
}

func (s *Store) claimLegacyPreferencesLocked(uid string) {
	if s.repo == nil {
		return
	}
	adminPref, err := s.repo.GetUserPreferences(uid)
	if err != nil || adminPref.Exists {
		return
	}
	defPref, err := s.repo.GetUserPreferences(DefaultUserID)
	if err != nil || !defPref.Exists || len(defPref.Preferences) == 0 {
		return
	}
	_, _ = s.repo.UpsertUserPreferences(uid, defPref.Preferences, false, s.now().UTC())
}

// UnreadNoticeCountForUser 返回指定用户的未读通知总数（ownerUserID 为空时统计全量）。
func (s *Store) UnreadNoticeCountForUser(ownerUserID string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.countUnreadNoticesForUserLocked(ownerUserID)
}

func (s *Store) countUnreadNoticesForUserLocked(ownerUserID string) int {
	unread := 0
	for _, n := range s.notices {
		if n != nil && !n.Read && OwnerMatches(n.OwnerUserID, ownerUserID) {
			unread++
		}
	}
	return unread
}

// GetNotice 按 ID 获取单条通知副本（供权限核查使用）。
func (s *Store) GetNotice(id string) (*Notice, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	target := strings.TrimSpace(id)
	for _, n := range s.notices {
		if n != nil && n.ID == target {
			return n.Clone(), true
		}
	}
	return nil, false
}

// MarkAllNoticesReadForUser 将指定用户的全部未读通知标记为已读。
func (s *Store) MarkAllNoticesReadForUser(ownerUserID string) (int, error) {
	now := s.now().UTC()
	s.mu.Lock()
	changed := 0
	for i, n := range s.notices {
		if n == nil || n.Read || !OwnerMatches(n.OwnerUserID, ownerUserID) {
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
				return 0, err
			}
		}
		s.notices[i] = updated
		changed++
	}
	unread := s.countUnreadNoticesForUserLocked(ownerUserID)
	s.mu.Unlock()

	if changed > 0 {
		s.bus.Publish(Event{
			Type:              EventNoticeRead,
			OwnerUserID:       ownerUserID,
			NoticeUnreadCount: &unread,
			Timestamp:         now,
		})
	}
	return changed, nil
}

// ClearNoticesForUser 清理指定用户的通知记录（readOnly=true 仅清已读），返回删除数与剩余未读数。
func (s *Store) ClearNoticesForUser(ownerUserID string, readOnly bool) (int, int, error) {
	if strings.TrimSpace(ownerUserID) == "" {
		return s.ClearNotices(readOnly)
	}
	now := s.now().UTC()
	s.mu.Lock()
	kept := make([]*Notice, 0, len(s.notices))
	deleted := 0
	for _, n := range s.notices {
		if n == nil {
			continue
		}
		shouldDelete := OwnerMatches(n.OwnerUserID, ownerUserID) && (!readOnly || n.Read)
		if shouldDelete {
			if s.repo != nil {
				if err := s.repo.DeleteNotice(n.ID); err != nil {
					s.mu.Unlock()
					return 0, 0, err
				}
			}
			deleted++
			continue
		}
		kept = append(kept, n)
	}
	s.notices = kept
	unread := s.countUnreadNoticesForUserLocked(ownerUserID)
	s.mu.Unlock()

	if deleted > 0 {
		s.bus.Publish(Event{
			Type:              EventNoticeDeleted,
			OwnerUserID:       ownerUserID,
			NoticeUnreadCount: &unread,
			Timestamp:         now,
		})
	}
	return deleted, unread, nil
}

// ListShareLinksForUser 列出归属指定用户的分享链接（ownerUserID 为空时返回全量）。
func (s *Store) ListShareLinksForUser(ownerUserID string, targetKind ShareTargetKind, targetID string) []*ShareLink {
	all := s.ListShareLinks(targetKind, targetID)
	if strings.TrimSpace(ownerUserID) == "" {
		return all
	}
	out := make([]*ShareLink, 0, len(all))
	for _, l := range all {
		if OwnerMatches(l.OwnerUserID, ownerUserID) {
			out = append(out, l)
		}
	}
	return out
}

// GetShareCenterOverviewForUser 汇总指定用户的分享总览指标。
func (s *Store) GetShareCenterOverviewForUser(ownerUserID string) *ShareCenterOverview {
	if strings.TrimSpace(ownerUserID) == "" {
		return s.GetShareCenterOverview()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	now := s.now().UTC()
	allowedShares := make(map[string]bool)
	out := &ShareCenterOverview{}
	for _, l := range s.shareLinks {
		if !OwnerMatches(l.OwnerUserID, ownerUserID) {
			continue
		}
		allowedShares[l.ID] = true
		out.TotalLinks++
		out.TotalPV += l.VisitCount
		if l.InactiveReason(now) == "" {
			out.ActiveLinks++
		}
	}
	for _, vote := range s.shareVotes {
		if allowedShares[vote.ShareID] {
			out.TotalVotes++
		}
	}

	uvSet := make(map[string]struct{})
	clientCounts := make(map[string]int)
	mobile := 0
	desktop := 0
	visitRows := 0
	for _, v := range s.shareVisits {
		if !allowedShares[v.ShareID] {
			continue
		}
		visitRows++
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
	if visitRows > out.TotalPV {
		out.TotalPV = visitRows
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

// GetTaskLinksForUser 返回指定用户视角下的任务关联 Ask 与产物。
func (s *Store) GetTaskLinksForUser(
	ownerUserID string,
	ref *TaskRef,
	resolver ArtifactBlobResolver,
	metaResolver ArtifactTaskMetaResolver,
) TaskLinksResult {
	norm := NormalizeTaskRef(ref)
	if norm == nil {
		return TaskLinksResult{Items: []*Item{}, Artifacts: []ArtifactEntry{}}
	}
	s.mu.RLock()
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		if OwnerMatches(a.OwnerUserID, ownerUserID) {
			standalone = append(standalone, a.Clone())
		}
	}
	allItems := make([]*Item, 0, len(s.items))
	var linkedItems []*Item
	for _, it := range s.items {
		if !OwnerMatches(it.OwnerUserID, ownerUserID) {
			continue
		}
		cp := it.Clone()
		allItems = append(allItems, cp)
		if TaskRefMatches(cp.TaskRef, norm) {
			linkedItems = append(linkedItems, cp)
		}
	}
	s.mu.RUnlock()

	sort.SliceStable(linkedItems, func(i, j int) bool {
		if !linkedItems[i].CreatedAt.Equal(linkedItems[j].CreatedAt) {
			return linkedItems[i].CreatedAt.After(linkedItems[j].CreatedAt)
		}
		return linkedItems[i].ID > linkedItems[j].ID
	})
	if linkedItems == nil {
		linkedItems = []*Item{}
	}
	artRes := BuildArtifactList(standalone, allItems, ArtifactFilter{
		OwnerUserID:      ownerUserID,
		TaskRef:          norm,
		Dedup:            true,
		Limit:            200,
		TaskMetaResolver: metaResolver,
	}, resolver)
	return TaskLinksResult{
		TaskRef:   norm,
		Items:     linkedItems,
		Artifacts: artRes.Artifacts,
	}
}

// ListArtifactFoldersForUser 返回指定用户的全部虚拟目录。
func (s *Store) ListArtifactFoldersForUser(ownerUserID string) []ArtifactFolder {
	s.mu.RLock()
	defer s.mu.RUnlock()

	seen := make(map[string]ArtifactFolder)
	for _, f := range s.artifactFolders {
		if f == nil || !OwnerMatches(f.OwnerUserID, ownerUserID) {
			continue
		}
		seen[f.Path] = *f
	}
	for _, a := range s.artifacts {
		if a == nil || a.FolderPath == "" || !OwnerMatches(a.OwnerUserID, ownerUserID) {
			continue
		}
		for _, anc := range ArtifactFolderAncestors(a.FolderPath) {
			if _, ok := seen[anc]; !ok {
				seen[anc] = ArtifactFolder{
					OwnerUserID: ownerUserID,
					Path:        anc,
					CreatedAt:   a.CreatedAt,
					UpdatedAt:   a.UpdatedAt,
				}
			}
		}
	}
	out := make([]ArtifactFolder, 0, len(seen))
	for _, f := range seen {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}

func (s *Store) ensureArtifactFoldersForUserLocked(ownerUserID, cleanPath string, now time.Time) error {
	for _, anc := range ArtifactFolderAncestors(cleanPath) {
		key := ScopedFolderKey(ownerUserID, anc)
		if _, exists := s.artifactFolders[key]; exists {
			continue
		}
		f := &ArtifactFolder{
			OwnerUserID: strings.TrimSpace(ownerUserID),
			Path:        anc,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.UpsertArtifactFolder(f); err != nil {
			return err
		}
		s.artifactFolders[key] = f
	}
	return nil
}

// CreateArtifactFolderForUser 为指定用户创建虚拟目录（含父目录补齐）。
func (s *Store) CreateArtifactFolderForUser(ownerUserID, rawPath string) (*ArtifactFolder, error) {
	cleanPath, err := NormalizeArtifactFolderPath(rawPath)
	if err != nil {
		return nil, err
	}
	if cleanPath == "" {
		return nil, fmt.Errorf("%w: folder path is required", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	if err := s.ensureArtifactFoldersForUserLocked(ownerUserID, cleanPath, now); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	cp := *s.artifactFolders[ScopedFolderKey(ownerUserID, cleanPath)]
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:        EventArtifactUpdated,
		OwnerUserID: strings.TrimSpace(ownerUserID),
		Timestamp:   now,
	})
	return &cp, nil
}

// RenameArtifactFolderForUser 级联重命名指定用户的虚拟目录及名下产物逻辑路径。
func (s *Store) RenameArtifactFolderForUser(ownerUserID, oldRaw, newRaw string) (int, int, error) {
	oldPath, err := NormalizeArtifactFolderPath(oldRaw)
	if err != nil {
		return 0, 0, err
	}
	newPath, err := NormalizeArtifactFolderPath(newRaw)
	if err != nil {
		return 0, 0, err
	}
	if oldPath == "" || newPath == "" {
		return 0, 0, fmt.Errorf("%w: old_path and new_path are required", ErrInvalidInput)
	}
	if oldPath == newPath {
		return 0, 0, nil
	}
	if strings.HasPrefix(newPath, oldPath+"/") {
		return 0, 0, fmt.Errorf("%w: cannot move folder %q into its own descendant %q", ErrInvalidInput, oldPath, newPath)
	}

	now := s.now().UTC()
	s.mu.Lock()
	oldFolderKeys, affectedArtifactIDs := s.collectUserFolderSubtreeLocked(ownerUserID, oldPath)
	if len(oldFolderKeys) == 0 && len(affectedArtifactIDs) == 0 {
		s.mu.Unlock()
		return 0, 0, fmt.Errorf("%w: folder %q", ErrNotFound, oldPath)
	}
	if err := s.applyUserFolderRenameLocked(ownerUserID, oldPath, newPath, oldFolderKeys, affectedArtifactIDs, now); err != nil {
		s.mu.Unlock()
		return 0, 0, err
	}
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:        EventArtifactUpdated,
		OwnerUserID: strings.TrimSpace(ownerUserID),
		Timestamp:   now,
	})
	return len(oldFolderKeys), len(affectedArtifactIDs), nil
}

func (s *Store) collectUserFolderSubtreeLocked(ownerUserID, oldPath string) ([]string, []string) {
	prefix := oldPath + "/"
	oldFolderKeys := make([]string, 0)
	for key, f := range s.artifactFolders {
		if f != nil && OwnerMatches(f.OwnerUserID, ownerUserID) && (f.Path == oldPath || strings.HasPrefix(f.Path, prefix)) {
			oldFolderKeys = append(oldFolderKeys, key)
		}
	}
	affectedArtifactIDs := make([]string, 0)
	for id, a := range s.artifacts {
		if a != nil && OwnerMatches(a.OwnerUserID, ownerUserID) && (a.FolderPath == oldPath || strings.HasPrefix(a.FolderPath, prefix)) {
			affectedArtifactIDs = append(affectedArtifactIDs, id)
		}
	}
	return oldFolderKeys, affectedArtifactIDs
}

func (s *Store) applyUserFolderRenameLocked(
	ownerUserID, oldPath, newPath string,
	oldFolderKeys, affectedArtifactIDs []string,
	now time.Time,
) error {
	if err := s.ensureArtifactFoldersForUserLocked(ownerUserID, newPath, now); err != nil {
		return err
	}
	for _, oldKey := range oldFolderKeys {
		f := s.artifactFolders[oldKey]
		dst := newPath
		if f.Path != oldPath {
			dst = newPath + strings.TrimPrefix(f.Path, oldPath)
		}
		if err := s.ensureArtifactFoldersForUserLocked(ownerUserID, dst, now); err != nil {
			return err
		}
	}
	for _, id := range affectedArtifactIDs {
		next := s.artifacts[id].Clone()
		if next.FolderPath == oldPath {
			next.FolderPath = newPath
		} else {
			next.FolderPath = newPath + strings.TrimPrefix(next.FolderPath, oldPath)
		}
		next.UpdatedAt = now
		if err := s.repo.UpsertArtifact(next); err != nil {
			return err
		}
		if err := s.ensureArtifactFoldersForUserLocked(ownerUserID, next.FolderPath, now); err != nil {
			return err
		}
		s.artifacts[id] = next
	}
	keepSet := make(map[string]bool)
	for _, anc := range ArtifactFolderAncestors(newPath) {
		keepSet[ScopedFolderKey(ownerUserID, anc)] = true
	}
	for _, oldKey := range oldFolderKeys {
		if keepSet[oldKey] {
			continue
		}
		if err := s.repo.DeleteArtifactFolder(oldKey); err != nil {
			return err
		}
		delete(s.artifactFolders, oldKey)
	}
	return nil
}

// DeleteArtifactFolderForUser 删除指定用户的虚拟目录及子目录，将目录内产物安全移回未归类。
func (s *Store) DeleteArtifactFolderForUser(ownerUserID, rawPath string) (int, int, error) {
	target, err := NormalizeArtifactFolderPath(rawPath)
	if err != nil {
		return 0, 0, err
	}
	if target == "" {
		return 0, 0, fmt.Errorf("%w: folder path is required", ErrInvalidInput)
	}
	prefix := target + "/"
	now := s.now().UTC()
	s.mu.Lock()

	folderKeys := make([]string, 0)
	for key, f := range s.artifactFolders {
		if f == nil || !OwnerMatches(f.OwnerUserID, ownerUserID) {
			continue
		}
		if f.Path == target || strings.HasPrefix(f.Path, prefix) {
			folderKeys = append(folderKeys, key)
		}
	}
	movedIDs := make([]string, 0)
	for id, a := range s.artifacts {
		if a == nil || !OwnerMatches(a.OwnerUserID, ownerUserID) {
			continue
		}
		if a.FolderPath == target || strings.HasPrefix(a.FolderPath, prefix) {
			movedIDs = append(movedIDs, id)
		}
	}
	for _, id := range movedIDs {
		next := s.artifacts[id].Clone()
		next.FolderPath = ""
		next.UpdatedAt = now
		if err := s.repo.UpsertArtifact(next); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		s.artifacts[id] = next
	}
	for _, key := range folderKeys {
		if err := s.repo.DeleteArtifactFolder(key); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		delete(s.artifactFolders, key)
	}
	s.mu.Unlock()

	if len(folderKeys) > 0 || len(movedIDs) > 0 {
		s.bus.Publish(Event{
			Type:        EventArtifactUpdated,
			OwnerUserID: strings.TrimSpace(ownerUserID),
			Timestamp:   now,
		})
	}
	return len(folderKeys), len(movedIDs), nil
}
