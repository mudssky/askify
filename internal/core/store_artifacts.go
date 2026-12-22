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

	now := s.now().UTC()
	s.mu.Lock()
	id := s.nextArtifactIDLocked(now)
	a := &StandaloneArtifact{
		ID:          id,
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
		Host:        strings.TrimSpace(req.Host),
		Source:      source,
		Tags:        NormalizeArtifactTags(req.Tags),
		Pinned:      req.Pinned,
		Final:       req.Final,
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
	s.artifacts[a.ID] = a
	cloned := a.Clone()
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactCreated,
		Artifact:   cloned.Clone(),
		ArtifactID: cloned.ID,
		Timestamp:  now,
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
func (s *Store) ConvertArtifactToBlob(id, blobID, filename, mime string, size int64) (*StandaloneArtifact, error) {
	target := strings.TrimSpace(id)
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
	if _, ok := s.artifacts[target]; !ok {
		s.mu.Unlock()
		return fmt.Errorf("%w: artifact %s", ErrNotFound, target)
	}
	if err := s.repo.DeleteArtifact(target); err != nil {
		s.mu.Unlock()
		return err
	}
	delete(s.artifacts, target)
	s.mu.Unlock()

	s.bus.Publish(Event{
		Type:       EventArtifactDeleted,
		ArtifactID: target,
		Timestamp:  now,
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
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		standalone = append(standalone, a.Clone())
	}
	items := make([]*Item, 0, len(s.items))
	for _, it := range s.items {
		items = append(items, it.Clone())
	}
	s.mu.RUnlock()

	return BuildArtifactList(standalone, items, filter, resolver)
}

// GetArtifact 按产物 ID、standalone_id、occurrence_id 或 blob_id 获取单条产物聚合详情。
func (s *Store) GetArtifact(id string, dedup bool, resolver ArtifactBlobResolver) (*ArtifactEntry, bool) {
	s.mu.RLock()
	standalone := make([]*StandaloneArtifact, 0, len(s.artifacts))
	for _, a := range s.artifacts {
		standalone = append(standalone, a.Clone())
	}
	items := make([]*Item, 0, len(s.items))
	for _, it := range s.items {
		items = append(items, it.Clone())
	}
	s.mu.RUnlock()

	return FindArtifact(standalone, items, id, dedup, resolver)
}
