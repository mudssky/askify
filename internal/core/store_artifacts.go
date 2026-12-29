package core

import (
	"fmt"
	"maps"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (s *Store) trackArtifactIDSequence(id string) {
	parts := strings.Split(id, "-")
	if len(parts) != 3 || parts[0] != "art" {
		return
	}
	day := parts[1]
	seq, err := strconv.Atoi(parts[2])
	if err != nil {
		return
	}
	if seq > s.artifactSeqByDay[day] {
		s.artifactSeqByDay[day] = seq
	}
}

func (s *Store) nextArtifactIDLocked(now time.Time) string {
	day := now.UTC().Format("20060102")
	for {
		s.artifactSeqByDay[day]++
		id := fmt.Sprintf("art-%s-%03d", day, s.artifactSeqByDay[day])
		if _, exists := s.artifacts[id]; !exists {
			return id
		}
	}
}

func resolveArtifactRefType(req CreateArtifactRequest) RefType {
	if req.RefType != "" {
		return req.RefType
	}
	trimmedRef := strings.ToLower(strings.TrimSpace(req.Ref))
	switch {
	case strings.TrimSpace(req.Content) != "":
		return RefInline
	case strings.HasPrefix(trimmedRef, "http://") || strings.HasPrefix(trimmedRef, "https://"):
		return RefURL
	default:
		return RefBlob
	}
}

func validateArtifactRef(refType RefType, rawRef, rawContent string) (string, string, error) {
	ref := strings.TrimSpace(rawRef)
	content := rawContent
	switch refType {
	case RefBlob:
		if ref == "" {
			return "", "", fmt.Errorf("%w: blob ref is required", ErrInvalidInput)
		}
	case RefURL:
		if err := ValidateURLRef(ref); err != nil {
			return "", "", err
		}
	case RefInline:
		if strings.TrimSpace(content) == "" && ref != "" {
			content = ref
			ref = ""
		}
		if strings.TrimSpace(content) == "" {
			return "", "", fmt.Errorf("%w: inline artifact content is empty", ErrInvalidInput)
		}
	case RefPath:
		if ref == "" {
			return "", "", fmt.Errorf("%w: path ref is required", ErrInvalidInput)
		}
		ref = filepath.Clean(ref)
	}
	return ref, content, nil
}

// CreateArtifact 创建独立直推产物（非阻塞、不占待审红点），落盘并广播 artifact.created 事件。
func (s *Store) CreateArtifact(req CreateArtifactRequest) (*StandaloneArtifact, error) {
	refType := resolveArtifactRefType(req)
	if !refType.IsValid() {
		return nil, fmt.Errorf("%w: invalid artifact ref_type %q", ErrInvalidInput, refType)
	}
	ref, content, err := validateArtifactRef(refType, req.Ref, req.Content)
	if err != nil {
		return nil, err
	}

	filename := strings.TrimSpace(req.Filename)
	if filename == "" && refType == RefPath {
		if base := filepath.Base(ref); base != "" && base != "." && base != string(filepath.Separator) {
			filename = base
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = filename
	}
	if title == "" && refType == RefURL {
		title = ref
	}
	if title == "" {
		return nil, fmt.Errorf("%w: artifact title is required", ErrInvalidInput)
	}

	mime := strings.TrimSpace(req.Mime)
	isArchive := refType == RefBlob && strings.HasPrefix(ref, "d-")
	kind := NormalizeArtifactKind(req.Kind, filename, mime, refType, isArchive)
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "cli"
	}

	folderPath, err := NormalizeArtifactFolderPath(req.FolderPath)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	s.mu.Lock()
	id := s.nextArtifactIDLocked(now)
	a := &StandaloneArtifact{
		ID:          id,
		OwnerUserID: strings.TrimSpace(req.OwnerUserID),
		Title:       title,
		Description: strings.TrimSpace(req.Description),
		Kind:        kind,
		RefType:     refType,
		Ref:         ref,
		Content:     content,
		Filename:    filename,
		Mime:        mime,
		Size:        req.Size,
		Project:     strings.TrimSpace(req.Project),
		FolderPath:  folderPath,
		Host:        strings.TrimSpace(req.Host),
		Source:      source,
		Tags:        NormalizeArtifactTags(req.Tags),
		Pinned:      req.Pinned,
		Final:       req.Final,
		Revision:    1,
		TaskRef:     NormalizeTaskRef(req.TaskRef),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if len(req.Meta) > 0 {
		a.Meta = maps.Clone(req.Meta)
	}
	if err := s.repo.UpsertArtifact(a); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if folderPath != "" {
		if err := s.ensureArtifactFoldersForUserLocked(a.OwnerUserID, folderPath, now); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	s.artifacts[a.ID] = a
	cloned := a.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:        EventArtifactCreated,
		OwnerUserID: cloned.OwnerUserID,
		Artifact:    cloned.Clone(),
		ArtifactID:  cloned.ID,
		Timestamp:   now,
	})
	return cloned, nil
}

// GetStandaloneArtifact 按 ID 获取独立产物记录。
func (s *Store) GetStandaloneArtifact(id string) (*StandaloneArtifact, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a, ok := s.artifacts[strings.TrimSpace(id)]
	if !ok || a == nil {
		return nil, false
	}
	return a.Clone(), true
}

// ConvertArtifactToBlob 将本地路径型独立产物转存为持久化 Blob 引用，防止临时文件清理后失效。
func (s *Store) ConvertArtifactToBlob(source *StandaloneArtifact, blobID, filename, mime string, size int64) (*StandaloneArtifact, error) {
	if source == nil {
		return nil, fmt.Errorf("%w: snapshot source is required", ErrInvalidInput)
	}
	target := strings.TrimSpace(source.ID)
	bid := strings.TrimSpace(blobID)
	if target == "" || bid == "" {
		return nil, fmt.Errorf("%w: artifact id and blob_id are required", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	existing, ok := s.artifacts[target]
	if !ok || existing == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	// 上传在锁外进行，不能以旧文件的快照覆盖用户刚替换的新版本。
	if existing.RefType != RefPath || existing.Ref != source.Ref || existing.Revision != source.Revision {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: artifact content changed during snapshot", ErrConflict)
	}
	next := existing.Clone()
	next.RefType = RefBlob
	next.Ref = bid
	if strings.TrimSpace(filename) != "" {
		next.Filename = strings.TrimSpace(filename)
	}
	if strings.TrimSpace(mime) != "" {
		next.Mime = strings.TrimSpace(mime)
	}
	if size > 0 {
		next.Size = size
	}
	next.UpdatedAt = now
	if err := s.repo.UpsertArtifact(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.artifacts[target] = next
	cloned := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactUpdated,
		Artifact:   cloned.Clone(),
		ArtifactID: cloned.ID,
		Timestamp:  now,
	})
	return cloned, nil
}

func normalizeReplaceArtifactSource(req ReplaceArtifactContentRequest) (RefType, string, string, error) {
	refType := req.RefType
	ref := strings.TrimSpace(req.Ref)
	content := req.Content
	if refType == "" {
		switch {
		case strings.TrimSpace(content) != "":
			refType = RefInline
		case strings.HasPrefix(strings.ToLower(ref), "http://") || strings.HasPrefix(strings.ToLower(ref), "https://"):
			refType = RefURL
		default:
			refType = RefBlob
		}
	}
	switch refType {
	case RefBlob, RefURL, RefPath:
		if ref == "" {
			return "", "", "", fmt.Errorf("%w: ref is required for ref_type %q", ErrInvalidInput, refType)
		}
		return refType, ref, "", nil
	case RefInline:
		if strings.TrimSpace(content) == "" {
			return "", "", "", fmt.Errorf("%w: content is required for inline artifact", ErrInvalidInput)
		}
		return refType, "", content, nil
	default:
		return "", "", "", fmt.Errorf("%w: invalid ref_type %q", ErrInvalidInput, refType)
	}
}

func applyReplacedArtifactFields(next *StandaloneArtifact, req ReplaceArtifactContentRequest, refType RefType, ref, content string) {
	next.RefType = refType
	next.Ref = ref
	next.Content = content

	filename := strings.TrimSpace(req.Filename)
	mime := strings.TrimSpace(req.Mime)
	switch refType {
	case RefInline:
		if filename != "" {
			next.Filename = filename
		}
		if mime != "" {
			next.Mime = mime
		} else {
			next.Mime = "text/plain; charset=utf-8"
		}
		next.Size = int64(len(content))
	case RefURL:
		next.Filename = filename
		next.Mime = mime
		next.Size = max(0, req.Size)
	default:
		if filename != "" {
			next.Filename = filename
		}
		if mime != "" {
			next.Mime = mime
		}
		if req.Size > 0 {
			next.Size = req.Size
		}
	}

	isArchive := refType == RefBlob && strings.HasPrefix(ref, "d-")
	next.Kind = NormalizeArtifactKind(req.Kind, next.Filename, next.Mime, refType, isArchive)
	if title := strings.TrimSpace(req.Title); title != "" {
		next.Title = title
	}
	if desc := strings.TrimSpace(req.Description); desc != "" {
		next.Description = desc
	}
}

// ReplaceArtifactContent 原地替换独立产物的内容载体与文件元信息，保留 ID、目录、置顶、定稿、任务关联与既有分享链接状态。
func (s *Store) ReplaceArtifactContent(id string, req ReplaceArtifactContentRequest) (*StandaloneArtifact, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	refType, ref, content, err := normalizeReplaceArtifactSource(req)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	s.mu.Lock()
	existing, ok := s.artifacts[target]
	if !ok || existing == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	next := existing.Clone()
	applyReplacedArtifactFields(next, req, refType, ref, content)
	next.Revision = max(1, existing.Revision) + 1
	next.UpdatedAt = now

	if err := s.repo.UpsertArtifact(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.artifacts[target] = next
	cloned := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:        EventArtifactUpdated,
		OwnerUserID: cloned.OwnerUserID,
		Artifact:    cloned.Clone(),
		ArtifactID:  cloned.ID,
		Timestamp:   now,
	})
	return cloned, nil
}

// UpdateArtifact 更新独立直推产物的标题、描述、标签、项目或置顶状态。
func (s *Store) UpdateArtifact(id string, req UpdateArtifactRequest) (*StandaloneArtifact, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	now := s.now().UTC()

	s.mu.Lock()
	existing, ok := s.artifacts[target]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	next := existing.Clone()
	if req.Title != nil {
		t := strings.TrimSpace(*req.Title)
		if t == "" {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: artifact title cannot be empty", ErrInvalidInput)
		}
		next.Title = t
	}
	if req.Description != nil {
		next.Description = strings.TrimSpace(*req.Description)
	}
	if req.Project != nil {
		next.Project = strings.TrimSpace(*req.Project)
	}
	if req.FolderPath != nil {
		fp, err := NormalizeArtifactFolderPath(*req.FolderPath)
		if err != nil {
			s.mu.Unlock()
			return nil, err
		}
		next.FolderPath = fp
	}
	if req.Tags != nil {
		next.Tags = NormalizeArtifactTags(*req.Tags)
	}
	if req.Pinned != nil {
		next.Pinned = *req.Pinned
	}
	if req.Final != nil {
		next.Final = *req.Final
	}
	if req.ClearTaskRef {
		next.TaskRef = nil
	} else if req.TaskRef != nil {
		next.TaskRef = NormalizeTaskRef(req.TaskRef)
	}
	next.UpdatedAt = now
	if err := s.repo.UpsertArtifact(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if next.FolderPath != "" {
		if err := s.ensureArtifactFoldersForUserLocked(next.OwnerUserID, next.FolderPath, now); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	s.artifacts[target] = next
	cloned := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactUpdated,
		Artifact:   cloned.Clone(),
		ArtifactID: cloned.ID,
		Timestamp:  now,
	})
	return cloned, nil
}

// DeleteArtifact 删除单条独立直推产物记录并广播 artifact.deleted 事件。
func (s *Store) DeleteArtifact(id string) error {
	target := strings.TrimSpace(id)
	if target == "" {
		return fmt.Errorf("%w: artifact id is empty", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	existing, ok := s.artifacts[target]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	ownerID := existing.OwnerUserID
	if err := s.repo.DeleteArtifact(target); err != nil {
		s.mu.Unlock()
		return err
	}
	delete(s.artifacts, target)
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:        EventArtifactDeleted,
		OwnerUserID: ownerID,
		ArtifactID:  target,
		Timestamp:   now,
	})
	return nil
}

// UpdateItemTaskRef 为已有审阅/提问条目补绑、改绑或解绑任务引用（ref 为 nil 或空表示解绑）。
func (s *Store) UpdateItemTaskRef(id string, ref *TaskRef) (*Item, error) {
	target := strings.TrimSpace(id)
	if target == "" {
		return nil, fmt.Errorf("%w: item id is empty", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	existing, ok := s.items[target]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: item %s", ErrNotFound, target)
	}
	next := existing.Clone()
	next.TaskRef = NormalizeTaskRef(ref)
	next.UpdatedAt = now
	if err := s.repo.UpsertItem(next); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.items[target] = next
	cloned := next.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventItemUpdated,
		Item:      cloned.Clone(),
		Timestamp: now,
	})
	return cloned, nil
}

// ListTaskLinks 聚合指定任务/Issue 名下全部关联的 Ask/Push 条目与产物条目（按时间降序）。
func (s *Store) ListTaskLinks(query *TaskRef, resolver ArtifactBlobResolver, metaResolver ArtifactTaskMetaResolver) TaskLinksResult {
	norm := NormalizeTaskRef(query)
	if norm == nil {
		return TaskLinksResult{
			Items:     []*Item{},
			Artifacts: []ArtifactEntry{},
		}
	}
	s.mu.RLock()
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		standalone = append(standalone, a.Clone())
	}
	allItems := make([]*Item, 0, len(s.items))
	var linkedItems []*Item
	for _, it := range s.items {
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

// ListArtifacts 统一查询独立直推产物与审阅/提问投影产物（支持按 blob_id 去重聚合与多维筛选）。
func (s *Store) ListArtifacts(filter ArtifactFilter, resolver ArtifactBlobResolver) ArtifactListResult {
	s.mu.RLock()
	standalone, items := s.artifactSourcesLocked(filter.OwnerUserID)
	knownFolders := make([]string, 0, len(s.artifactFolders))
	for _, f := range s.artifactFolders {
		if f != nil && OwnerMatches(f.OwnerUserID, filter.OwnerUserID) {
			knownFolders = append(knownFolders, f.Path)
		}
	}
	s.mu.RUnlock()

	filter.KnownFolders = knownFolders
	return BuildArtifactList(standalone, items, filter, resolver)
}

func (s *Store) ensureArtifactFoldersLocked(cleanPath string, now time.Time) error {
	for _, anc := range ArtifactFolderAncestors(cleanPath) {
		if _, exists := s.artifactFolders[anc]; exists {
			continue
		}
		f := &ArtifactFolder{
			Path:      anc,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := s.repo.UpsertArtifactFolder(f); err != nil {
			return err
		}
		s.artifactFolders[anc] = f
	}
	return nil
}

// ListArtifactFolders 返回全部已注册虚拟目录（含空目录与独立产物引用的各级目录，按路径升序）。
func (s *Store) ListArtifactFolders() []ArtifactFolder {
	s.mu.RLock()
	seen := make(map[string]ArtifactFolder, len(s.artifactFolders))
	for p, f := range s.artifactFolders {
		if f != nil {
			seen[p] = *f
		}
	}
	for _, a := range s.artifacts {
		if a == nil || a.FolderPath == "" {
			continue
		}
		for _, anc := range ArtifactFolderAncestors(a.FolderPath) {
			if _, ok := seen[anc]; !ok {
				seen[anc] = ArtifactFolder{
					Path:      anc,
					CreatedAt: a.CreatedAt,
					UpdatedAt: a.UpdatedAt,
				}
			}
		}
	}
	s.mu.RUnlock()

	out := make([]ArtifactFolder, 0, len(seen))
	for _, f := range seen {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Path < out[j].Path
	})
	return out
}

// CreateArtifactFolder 创建持久化虚拟目录（自动补齐各级父目录，支持空目录留存）。
func (s *Store) CreateArtifactFolder(rawPath string) (*ArtifactFolder, error) {
	cleanPath, err := NormalizeArtifactFolderPath(rawPath)
	if err != nil {
		return nil, err
	}
	if cleanPath == "" {
		return nil, fmt.Errorf("%w: folder path is required", ErrInvalidInput)
	}
	now := s.now().UTC()
	s.mu.Lock()
	if err := s.ensureArtifactFoldersLocked(cleanPath, now); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	cp := *s.artifactFolders[cleanPath]
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventArtifactUpdated,
		Timestamp: now,
	})
	return &cp, nil
}

func (s *Store) collectFolderSubtreeLocked(root string) ([]string, []*StandaloneArtifact) {
	prefix := root + "/"
	var folders []string
	for p := range s.artifactFolders {
		if p == root || strings.HasPrefix(p, prefix) {
			folders = append(folders, p)
		}
	}
	sort.Strings(folders)
	var arts []*StandaloneArtifact
	for _, a := range s.artifacts {
		if a == nil || a.FolderPath == "" {
			continue
		}
		if a.FolderPath == root || strings.HasPrefix(a.FolderPath, prefix) {
			arts = append(arts, a)
		}
	}
	return folders, arts
}

func (s *Store) cleanupRenamedFoldersLocked(oldFolders []string, newPath string) error {
	keepAnc := make(map[string]struct{})
	for _, anc := range ArtifactFolderAncestors(newPath) {
		keepAnc[anc] = struct{}{}
	}
	for _, src := range oldFolders {
		if _, keep := keepAnc[src]; keep {
			continue
		}
		if err := s.repo.DeleteArtifactFolder(src); err != nil {
			return err
		}
		delete(s.artifactFolders, src)
	}
	return nil
}

// RenameArtifactFolder 级联重命名虚拟目录及其子目录与归属产物的逻辑路径（底层 Blob 零拷贝）。
func (s *Store) RenameArtifactFolder(oldRaw, newRaw string) (int, int, error) {
	oldPath, err := NormalizeArtifactFolderPath(oldRaw)
	if err != nil {
		return 0, 0, err
	}
	newPath, err := NormalizeArtifactFolderPath(newRaw)
	if err != nil {
		return 0, 0, err
	}
	if oldPath == "" || newPath == "" {
		return 0, 0, fmt.Errorf("%w: both source and target folder paths are required", ErrInvalidInput)
	}
	if oldPath == newPath {
		return 0, 0, nil
	}
	if strings.HasPrefix(newPath, oldPath+"/") {
		return 0, 0, fmt.Errorf("%w: cannot move folder into its own descendant", ErrInvalidInput)
	}

	now := s.now().UTC()
	s.mu.Lock()
	affectedFolders, affectedArtifacts := s.collectFolderSubtreeLocked(oldPath)
	if len(affectedFolders) == 0 && len(affectedArtifacts) == 0 {
		s.mu.Unlock()
		return 0, 0, fmt.Errorf("%w: folder %s", ErrNotFound, oldPath)
	}
	if err := s.ensureArtifactFoldersLocked(newPath, now); err != nil {
		s.mu.Unlock()
		return 0, 0, err
	}

	movedFolders := 0
	for _, src := range affectedFolders {
		dst := newPath + src[len(oldPath):]
		if err := s.ensureArtifactFoldersLocked(dst, now); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		movedFolders++
	}

	movedArtifacts := 0
	for _, a := range affectedArtifacts {
		next := a.Clone()
		next.FolderPath = newPath + a.FolderPath[len(oldPath):]
		next.UpdatedAt = now
		if err := s.repo.UpsertArtifact(next); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		if err := s.ensureArtifactFoldersLocked(next.FolderPath, now); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		s.artifacts[next.ID] = next
		movedArtifacts++
	}

	if err := s.cleanupRenamedFoldersLocked(affectedFolders, newPath); err != nil {
		s.mu.Unlock()
		return 0, 0, err
	}
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventArtifactUpdated,
		Timestamp: now,
	})
	return movedFolders, movedArtifacts, nil
}

// DeleteArtifactFolder 删除虚拟目录及其子目录记录，并将目录内独立产物安全移回未归类（绝不删除底层产物与 Blob）。
func (s *Store) DeleteArtifactFolder(rawPath string) (int, int, error) {
	target, err := NormalizeArtifactFolderPath(rawPath)
	if err != nil {
		return 0, 0, err
	}
	if target == "" {
		return 0, 0, fmt.Errorf("%w: folder path is required", ErrInvalidInput)
	}

	now := s.now().UTC()
	s.mu.Lock()
	affectedFolders, affectedArtifacts := s.collectFolderSubtreeLocked(target)
	if len(affectedFolders) == 0 && len(affectedArtifacts) == 0 {
		s.mu.Unlock()
		return 0, 0, fmt.Errorf("%w: folder %s", ErrNotFound, target)
	}

	movedArtifacts := 0
	for _, a := range affectedArtifacts {
		next := a.Clone()
		next.FolderPath = ""
		next.UpdatedAt = now
		if err := s.repo.UpsertArtifact(next); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		s.artifacts[next.ID] = next
		movedArtifacts++
	}

	removedFolders := 0
	for _, p := range affectedFolders {
		if err := s.repo.DeleteArtifactFolder(p); err != nil {
			s.mu.Unlock()
			return 0, 0, err
		}
		delete(s.artifactFolders, p)
		removedFolders++
	}
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:      EventArtifactUpdated,
		Timestamp: now,
	})
	return removedFolders, movedArtifacts, nil
}

// GetArtifact 按产物 ID、standalone_id、occurrence_id 或 blob_id 获取单条产物聚合详情。
func (s *Store) GetArtifact(id string, dedup bool, resolver ArtifactBlobResolver) (*ArtifactEntry, bool) {
	return s.GetArtifactForUser("", id, dedup, resolver)
}

// GetArtifactForUser 在归属过滤后再按 Blob 聚合，避免混入其他成员的元信息或引用。
// 精确查找不走列表分页，旧产物也能按 ID 查询。
func (s *Store) GetArtifactForUser(ownerUserID, id string, dedup bool, resolver ArtifactBlobResolver) (*ArtifactEntry, bool) {
	s.mu.RLock()
	standalone, items := s.artifactSourcesLocked(ownerUserID)
	s.mu.RUnlock()
	return FindArtifact(standalone, items, id, dedup, resolver)
}

func (s *Store) artifactSourcesLocked(ownerUserID string) ([]*StandaloneArtifact, []*Item) {
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		if OwnerMatches(a.OwnerUserID, ownerUserID) {
			standalone = append(standalone, a.Clone())
		}
	}
	items := make([]*Item, 0, len(s.items))
	for _, it := range s.items {
		if OwnerMatches(it.OwnerUserID, ownerUserID) {
			items = append(items, it.Clone())
		}
	}
	return standalone, items
}
