package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

// 只缓存列表展示所需的轻量元信息，不缓存权限判断或下载响应。
// 同一内容可能以不同文件名重传，短 TTL 限制旧名称的可见时间。
type artifactMetaCache struct {
	mu      sync.Mutex
	entries map[string]cachedArtifactMeta
}

type cachedArtifactMeta struct {
	meta  core.ArtifactBlobMeta
	until time.Time
}

func (c *artifactMetaCache) get(id string) (core.ArtifactBlobMeta, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[id]
	return v.meta, ok && time.Now().Before(v.until)
}

func (c *artifactMetaCache) put(id string, meta core.ArtifactBlobMeta) {
	const maxEntries = 4096
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]cachedArtifactMeta)
	}
	if len(c.entries) >= maxEntries {
		// 缓存只影响回源次数，满时以常数开销淘汰一条，避免每次插入扫描所有条目。
		for key := range c.entries {
			delete(c.entries, key)
			break
		}
	}
	c.entries[id] = cachedArtifactMeta{meta: meta, until: time.Now().Add(time.Minute)}
}

func (s *Server) artifactBlobResolver(ctx context.Context) core.ArtifactBlobResolver {
	if s.blobs == nil {
		return nil
	}
	remote := s.blobs.Driver() == "s3"
	return func(blobID string) (core.ArtifactBlobMeta, bool) {
		baseID, _, _ := strings.Cut(strings.TrimSpace(blobID), "/")
		if remote {
			if cached, ok := s.artifactMeta.get(baseID); ok {
				return cached, true
			}
		}
		meta, err := s.blobs.Stat(ctx, baseID)
		if err != nil || meta == nil {
			return core.ArtifactBlobMeta{}, false
		}
		out := core.ArtifactBlobMeta{
			Filename:  meta.Filename,
			Mime:      meta.ContentType,
			Size:      meta.Size,
			IsArchive: meta.Kind == blob.KindArchive,
		}
		if remote {
			s.artifactMeta.put(baseID, out)
		}
		return out, true
	}
}

func splitCSVQuery(values []string) []string {
	var out []string
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			if t := strings.TrimSpace(part); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

func parseArtifactTimeBound(raw string, endOfDay bool) (*time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if len(s) == 10 && s[4] == '-' && s[7] == '-' {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil, err
		}
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		u := t.UTC()
		return &u, nil
	}
	return nil, errors.New("expected YYYY-MM-DD or RFC3339 timestamp")
}

func parseBoolDefault(raw string, def bool) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

type createArtifactResponse struct {
	*core.StandaloneArtifact
	PreviewURL   string `json:"preview_url,omitempty"`
	WorkbenchURL string `json:"workbench_url"`
}

func buildArtifactCreateResponse(a *core.StandaloneArtifact) createArtifactResponse {
	previewURL := ""
	switch a.RefType {
	case core.RefBlob:
		if a.Ref != "" {
			if strings.HasPrefix(a.Ref, "d-") && !strings.Contains(a.Ref, "/") {
				previewURL = "/api/blobs/" + a.Ref + "/"
			} else {
				previewURL = "/api/blobs/" + a.Ref
			}
		}
	case core.RefPath:
		if a.ID != "" && a.Ref != "" {
			previewURL = "/api/artifacts/" + a.ID + "/raw"
		}
	case core.RefURL:
		previewURL = a.Ref
	}
	return createArtifactResponse{
		StandaloneArtifact: a,
		PreviewURL:         previewURL,
		WorkbenchURL:       "/?tab=artifacts&artifact=" + a.ID,
	}
}

// handleListArtifacts 统一返回独立直推产物与审阅/提问投影产物列表及 facets 聚合计数。
func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	since, err := parseArtifactTimeBound(q.Get("since"), false)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid since: "+err.Error())
		return
	}
	until, err := parseArtifactTimeBound(q.Get("until"), true)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid until: "+err.Error())
		return
	}

	limit := 200
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if v, convErr := strconv.Atoi(rawLimit); convErr == nil && v > 0 {
			limit = v
		}
	}
	offset := 0
	if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
		if v, convErr := strconv.Atoi(rawOffset); convErr == nil && v >= 0 {
			offset = v
		}
	}

	var queryTaskRef *core.TaskRef
	if tid, wsID, extRef := strings.TrimSpace(q.Get("task_id")), strings.TrimSpace(q.Get("workspace_id")), strings.TrimSpace(q.Get("external_ref")); tid != "" || extRef != "" {
		queryTaskRef = s.enrichTaskRef(&core.TaskRef{
			WorkspaceID: wsID,
			TaskID:      tid,
			ExternalRef: extRef,
		})
	}

	folderParam := strings.TrimSpace(q.Get("folder"))
	if folderParam == "" {
		folderParam = strings.TrimSpace(q.Get("folder_path"))
	}

	filter := core.ArtifactFilter{
		OwnerUserID:      s.ownerScopeFromRequest(r),
		Kinds:            splitCSVQuery(q["kind"]),
		SourceGroups:     splitCSVQuery(q["source_group"]),
		Projects:         splitCSVQuery(q["project"]),
		Tags:             splitCSVQuery(q["tag"]),
		Adopted:          splitCSVQuery(q["adopted"]),
		Roadmaps:         splitCSVQuery(q["roadmap"]),
		Milestones:       splitCSVQuery(q["milestone"]),
		FolderPath:       folderParam,
		FolderExact:      parseBoolDefault(q.Get("folder_exact"), false),
		TaskRef:          queryTaskRef,
		Query:            strings.TrimSpace(q.Get("q")),
		Since:            since,
		Until:            until,
		PinnedOnly:       parseBoolDefault(q.Get("pinned"), false),
		FinalOnly:        parseBoolDefault(q.Get("final"), false),
		Dedup:            parseBoolDefault(q.Get("dedup"), true),
		Sort:             strings.TrimSpace(q.Get("sort")),
		Limit:            limit,
		Offset:           offset,
		TaskMetaResolver: s.artifactTaskMetaResolver(),
	}

	res := s.store.ListArtifacts(filter, s.artifactBlobResolver(r.Context()))
	writeJSON(w, http.StatusOK, res)
}

// snapshotLocalPathToBlob 将本机单文件或静态目录打包上传至服务端 Blob/OSS 存储。
func (s *Server) snapshotLocalPathToBlob(ctx context.Context, localPath string) (*blob.Meta, error) {
	if s.blobs == nil {
		return nil, errors.New("blob store not configured")
	}
	clean := filepath.Clean(strings.TrimSpace(localPath))
	if clean == "" || clean == "." {
		return nil, fmt.Errorf("%w: empty local path", core.ErrInvalidInput)
	}
	realPath, err := filepath.EvalSymlinks(clean)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: local path does not exist: %s", core.ErrInvalidInput, clean)
		}
		return nil, fmt.Errorf("%w: cannot access local path: %w", core.ErrInvalidInput, err)
	}
	info, err := os.Stat(realPath) // #nosec G703 -- realPath already cleaned and symlink-resolved by caller
	if err != nil {
		return nil, fmt.Errorf("%w: stat local path failed: %w", core.ErrInvalidInput, err)
	}
	if info.IsDir() {
		limit := s.maxArchiveBytes
		if limit <= 0 {
			limit = 50 * 1024 * 1024
		}
		var buf bytes.Buffer
		if _, _, err := blob.PackDirectoryTarGz(realPath, &buf, limit); err != nil {
			return nil, err
		}
		return s.blobs.PutArchive(ctx, filepath.Base(realPath), &buf, limit)
	}

	f, err := os.Open(realPath) // #nosec G304,G703 -- realPath already validated via EvalSymlinks and os.Stat
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	header := make([]byte, 512)
	n, readErr := f.Read(header)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, readErr
	}
	if _, seekErr := f.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	filename := filepath.Base(realPath)
	ct := blob.DetectContentType(filename, header[:n])
	limit := s.maxFileBytes
	if limit <= 0 {
		limit = 20 * 1024 * 1024
	}
	return s.blobs.PutFile(ctx, filename, ct, f, limit)
}

func inferArtifactRefType(req *core.CreateArtifactRequest) {
	if req.RefType != "" || strings.TrimSpace(req.Content) != "" || strings.TrimSpace(req.Ref) == "" {
		return
	}
	trimmedRef := strings.TrimSpace(req.Ref)
	lower := strings.ToLower(trimmedRef)
	switch {
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		req.RefType = core.RefURL
	case strings.HasPrefix(trimmedRef, "f-") || strings.HasPrefix(trimmedRef, "d-"):
		req.RefType = core.RefBlob
	case filepath.IsAbs(trimmedRef):
		req.RefType = core.RefPath
	default:
		if _, statErr := os.Stat(trimmedRef); statErr == nil {
			req.RefType = core.RefPath
		} else {
			req.RefType = core.RefBlob
		}
	}
}

func applyBlobMetaToArtifactRequest(req *core.CreateArtifactRequest, meta *blob.Meta) {
	if meta == nil {
		return
	}
	if strings.TrimSpace(req.Filename) == "" && strings.TrimSpace(meta.Filename) != "" {
		req.Filename = meta.Filename
	}
	if strings.TrimSpace(req.Mime) == "" && strings.TrimSpace(meta.ContentType) != "" {
		req.Mime = meta.ContentType
	}
	if req.Size <= 0 && meta.Size > 0 {
		req.Size = meta.Size
	}
	if strings.TrimSpace(req.Kind) == "" && meta.Kind == blob.KindArchive {
		req.Kind = core.ArtifactKindHTML
	}
}

func (s *Server) prepareLocalPathArtifact(ctx context.Context, req *core.CreateArtifactRequest) error {
	cleanPath := filepath.Clean(strings.TrimSpace(req.Ref))
	if cleanPath == "" || cleanPath == "." {
		return fmt.Errorf("%w: ref path is required when ref_type=path", core.ErrInvalidInput)
	}
	info, err := os.Stat(cleanPath) // #nosec G703 -- explicit user-provided local artifact path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w: local path does not exist: %s", core.ErrInvalidInput, cleanPath)
		}
		return fmt.Errorf("%w: cannot stat local path: %w", core.ErrInvalidInput, err)
	}
	req.Ref = cleanPath
	if strings.TrimSpace(req.Filename) == "" {
		req.Filename = filepath.Base(cleanPath)
	}
	if info.IsDir() {
		if strings.TrimSpace(req.Kind) == "" {
			req.Kind = core.ArtifactKindHTML
		}
	} else {
		if req.Size <= 0 {
			req.Size = info.Size()
		}
		if strings.TrimSpace(req.Mime) == "" {
			req.Mime = blob.DetectContentType(req.Filename, nil)
		}
	}

	// 若显式请求 snapshot 或服务端开启了本地文件自动转存策略，透明上传为 Blob 快照。
	if (req.Snapshot || s.store.GetMode().AutoSnapshotLocalFiles) && s.blobs != nil {
		meta, snapErr := s.snapshotLocalPathToBlob(ctx, cleanPath)
		if snapErr != nil {
			return snapErr
		}
		req.RefType = core.RefBlob
		req.Ref = meta.ID
		applyBlobMetaToArtifactRequest(req, meta)
	}
	return nil
}

// prepareCreateArtifactRequest 统一补全独立产物请求的 ref_type、本地路径校验、可选快照转存及 Blob 元信息。
func (s *Server) prepareCreateArtifactRequest(ctx context.Context, req *core.CreateArtifactRequest) error {
	inferArtifactRefType(req)
	if req.RefType == core.RefPath {
		if err := s.prepareLocalPathArtifact(ctx, req); err != nil {
			return err
		}
	}
	if req.RefType == core.RefBlob && s.blobs != nil && strings.TrimSpace(req.Ref) != "" {
		baseID, _, _ := strings.Cut(strings.TrimSpace(req.Ref), "/")
		if meta, err := s.blobs.Stat(ctx, baseID); err == nil && meta != nil {
			applyBlobMetaToArtifactRequest(req, meta)
		}
	}
	return nil
}

// handleCreateArtifact 创建独立非阻塞产物记录（支持 blob/path/url/inline），自动补全 Blob 元信息或按策略转存快照。
func (s *Server) handleCreateArtifact(w http.ResponseWriter, r *http.Request) {
	var req core.CreateArtifactRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.prepareCreateArtifactRequest(r.Context(), &req); err != nil {
		switch {
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, blob.ErrTooLarge):
			writeJSONError(w, http.StatusRequestEntityTooLarge, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	req.OwnerUserID = s.ownerScopeFromRequest(r)
	req.TaskRef = s.enrichTaskRef(req.TaskRef)
	if strings.TrimSpace(req.Project) == "" && req.TaskRef != nil && req.TaskRef.WorkspaceID != "" {
		req.Project = req.TaskRef.WorkspaceID
	}

	created, err := s.store.CreateArtifact(req)
	if err != nil {
		if errors.Is(err, core.ErrInvalidInput) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, buildArtifactCreateResponse(created))
}

func (s *Server) requireOwnedStandaloneArtifact(w http.ResponseWriter, r *http.Request, id string) (*core.StandaloneArtifact, bool) {
	a, ok := s.store.GetStandaloneArtifact(id)
	if !ok || !core.OwnerMatches(a.OwnerUserID, s.ownerScopeFromRequest(r)) {
		writeJSONError(w, http.StatusNotFound, "artifact not found")
		return nil, false
	}
	return a, true
}

// handleGetArtifact 按产物 ID、standalone_id、occurrence_id 或 blob_id 查询单条聚合详情。
func (s *Server) handleGetArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	dedup := parseBoolDefault(r.URL.Query().Get("dedup"), true)
	ownerScope := s.ownerScopeFromRequest(r)
	entry, ok := s.store.GetArtifactForUser(ownerScope, id, dedup, s.artifactBlobResolver(r.Context()))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "artifact not found")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// handleReplaceArtifactContent 原地重推替换独立产物的内容载体，保留 ID、文件夹、任务关联与既有分享链接状态。
func (s *Server) handleReplaceArtifactContent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedStandaloneArtifact(w, r, id); !ok {
		return
	}
	var req core.ReplaceArtifactContentRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	prep := core.CreateArtifactRequest{
		RefType:  req.RefType,
		Ref:      req.Ref,
		Content:  req.Content,
		Filename: req.Filename,
		Mime:     req.Mime,
		Size:     req.Size,
		Kind:     req.Kind,
		Snapshot: req.Snapshot,
	}
	if err := s.prepareCreateArtifactRequest(r.Context(), &prep); err != nil {
		switch {
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, blob.ErrTooLarge):
			writeJSONError(w, http.StatusRequestEntityTooLarge, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	req.RefType = prep.RefType
	req.Ref = prep.Ref
	req.Content = prep.Content
	req.Filename = prep.Filename
	req.Mime = prep.Mime
	req.Size = prep.Size
	req.Kind = prep.Kind

	updated, err := s.store.ReplaceArtifactContent(id, req)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, buildArtifactCreateResponse(updated))
}

// handleUpdateArtifact 更新独立产物的标题、说明、标签、项目或置顶状态。
func (s *Server) handleUpdateArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedStandaloneArtifact(w, r, id); !ok {
		return
	}
	var req core.UpdateArtifactRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !req.ClearTaskRef && req.TaskRef != nil {
		req.TaskRef = s.enrichTaskRef(req.TaskRef)
	}
	updated, err := s.store.UpdateArtifact(id, req)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, buildArtifactCreateResponse(updated))
}

// handleDeleteArtifact 删除单条独立直推产物记录。
func (s *Server) handleDeleteArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if _, ok := s.requireOwnedStandaloneArtifact(w, r, id); !ok {
		return
	}
	if err := s.store.DeleteArtifact(id); err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.recordAuditFromRequest(r, core.AuditCategoryDestructive, "destructive.artifact.delete", "artifact", id, "deleted standalone artifact", nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
		"id":      id,
	})
}

// handleArtifactRaw 受控只读代理已登记为 ref_type=path 的独立产物本地文件或静态 HTML 目录。
// 复用 resolveSafeAssetPath 严格阻止目录穿越与符号链接逃逸。
func (s *Server) handleArtifactRaw(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	subPath := r.PathValue("subpath")

	a, ok := s.requireOwnedStandaloneArtifact(w, r, id)
	if !ok {
		return
	}
	if a.RefType != core.RefPath || strings.TrimSpace(a.Ref) == "" {
		writeJSONError(w, http.StatusBadRequest, "artifact is not a local path reference")
		return
	}

	targetPath, redirectToDir, status, err := resolveSafeAssetPath(a.Ref, subPath)
	if err != nil {
		writeJSONError(w, status, err.Error())
		return
	}
	if redirectToDir && !strings.HasSuffix(r.URL.Path, "/") {
		// 仅使用服务端生成的规范路径补尾斜杠，避免外部 Host 跳转
		http.Redirect(w, r, "/api/artifacts/"+a.ID+"/raw/", http.StatusFound)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, targetPath) // #nosec G703 -- targetPath strictly validated by resolveSafeAssetPath
}

// handleSnapshotArtifact 将一条 ref_type=path 的独立产物按需转存为持久化的 Blob/OSS 快照。
func (s *Server) handleSnapshotArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	a, ok := s.requireOwnedStandaloneArtifact(w, r, id)
	if !ok {
		return
	}
	if a.RefType == core.RefBlob {
		writeJSON(w, http.StatusOK, buildArtifactCreateResponse(a))
		return
	}
	if a.RefType != core.RefPath || strings.TrimSpace(a.Ref) == "" {
		writeJSONError(w, http.StatusBadRequest, "only local path artifacts can be snapshotted")
		return
	}
	if s.blobs == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "blob store not configured")
		return
	}

	meta, err := s.snapshotLocalPathToBlob(r.Context(), a.Ref)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, blob.ErrTooLarge):
			writeJSONError(w, http.StatusRequestEntityTooLarge, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	updated, err := s.store.ConvertArtifactToBlob(a, meta.ID, meta.Filename, meta.ContentType, meta.Size)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, buildArtifactCreateResponse(updated))
}

// handleListArtifactFolders 返回当前用户的全部虚拟目录列表（含空目录与产物关联目录）。
func (s *Server) handleListArtifactFolders(w http.ResponseWriter, r *http.Request) {
	folders := s.store.ListArtifactFoldersForUser(s.ownerScopeFromRequest(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"folders": folders,
	})
}

// handleCreateArtifactFolder 创建持久化虚拟目录（支持多级路径自动建父目录）。
func (s *Server) handleCreateArtifactFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	folder, err := s.store.CreateArtifactFolderForUser(s.ownerScopeFromRequest(r), req.Path)
	if err != nil {
		if errors.Is(err, core.ErrInvalidInput) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, folder)
}

// handleRenameArtifactFolder 级联重命名虚拟目录及其子目录与归属产物的逻辑路径。
func (s *Server) handleRenameArtifactFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	movedFolders, movedArtifacts, err := s.store.RenameArtifactFolderForUser(s.ownerScopeFromRequest(r), req.From, req.To)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	toNorm, _ := core.NormalizeArtifactFolderPath(req.To)
	fromNorm, _ := core.NormalizeArtifactFolderPath(req.From)
	writeJSON(w, http.StatusOK, map[string]any{
		"from":            fromNorm,
		"to":              toNorm,
		"moved_folders":   movedFolders,
		"moved_artifacts": movedArtifacts,
	})
}

// handleDeleteArtifactFolder 删除虚拟目录（及其子目录），并将原目录内产物安全移回未归类。
func (s *Server) handleDeleteArtifactFolder(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("path"))
	if target == "" && r.ContentLength > 0 {
		var req struct {
			Path string `json:"path"`
		}
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		target = req.Path
	}
	removedFolders, movedArtifacts, err := s.store.DeleteArtifactFolderForUser(s.ownerScopeFromRequest(r), target)
	if err != nil {
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeJSONError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, core.ErrInvalidInput):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	norm, _ := core.NormalizeArtifactFolderPath(target)
	s.recordAuditFromRequest(r, core.AuditCategoryDestructive, "destructive.artifact_folder.delete", "artifact_folder", norm, "deleted artifact folder", map[string]any{
		"removed_folders": removedFolders,
		"moved_artifacts": movedArtifacts,
	})
	type deleteFolderResponse struct {
		Path           string `json:"path"`
		RemovedFolders int    `json:"removed_folders"`
		MovedArtifacts int    `json:"moved_artifacts"`
	}
	writeJSON(w, http.StatusOK, deleteFolderResponse{
		Path:           norm,
		RemovedFolders: removedFolders,
		MovedArtifacts: movedArtifacts,
	})
}
