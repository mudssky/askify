package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mudssky/askify/internal/adapters/tasksource"
	"github.com/mudssky/askify/internal/adapters/workspace"
	"github.com/mudssky/askify/internal/blob"
	"github.com/mudssky/askify/internal/core"
)

// Options 配置 HTTP 控制面服务。
type Options struct {
	Store               *core.Store
	Blobs               blob.Store
	Workspaces          *workspace.Registry
	OnWorkspacesSave    func([]core.WorkspaceMount) error
	WorkspacesFromEnv   bool
	TaskSources         *tasksource.Manager
	MaxFileBytes        int64
	MaxArchiveBytes     int64
	Token               string
	Version             string
	WebFS               fs.FS
	ReleasesDir         string
	PublicURL           string
	Auth                core.AuthConfig
	AuthRepo            core.AuthRepository
	NeedsModeChoice     bool
	OnAuthSave          func(auth core.AuthConfig, singleToken string) error
	Notifications       core.NotificationHubConfig
	OnNotificationsSave func(core.NotificationHubConfig) error
}

// Server 承载 askify 单一控制面（REST + SSE + 受控资产与 Blob 存储 + 工作区只读观测 + 外部任务源同步 + /mcp + 嵌入 WebUI）。
type Server struct {
	store             *core.Store
	blobs             blob.Store
	artifactMeta      artifactMetaCache
	workspaces        *workspace.Registry
	onWorkspacesSave  func([]core.WorkspaceMount) error
	workspacesFromEnv bool
	taskSources       *tasksource.Manager
	maxFileBytes      int64
	maxArchiveBytes   int64
	authMu            sync.RWMutex
	token             string
	authCfg           core.AuthConfig
	needsModeChoice   bool
	onAuthSave        func(auth core.AuthConfig, singleToken string) error
	authRepo          core.AuthRepository
	dingTalk          *dingTalkOAuthManager
	version           string
	bootID            string
	uiHash            string
	indexHTML         []byte
	indexETag         string
	popupHTML         []byte
	popupETag         string
	shareHTML         []byte
	shareETag         string
	webFS             fs.FS
	releasesDir       string
	releaseHashes     releaseHashCache
	desktopDevices    *desktopDeviceRegistry
	notifications     *notificationHub
	syncProgress      *syncProgressHub
	shareLimiter      *shareRateLimiter
	publicURL         string
	uiClientsMu       sync.RWMutex
	uiClients         map[string]int
	mcpHandler        http.Handler
	mcpServersMu      sync.Mutex
	mcpServers        map[uint8]*mcp.Server
	router            chi.Router
	handler           http.Handler
}

// New 创建并装配全部路由与安全中间件。
func New(opts Options) *Server {
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}
	maxFile, maxArchive := defaultBlobLimits(core.DefaultConfig().Storage)
	if opts.MaxFileBytes > 0 {
		maxFile = opts.MaxFileBytes
	}
	if opts.MaxArchiveBytes > 0 {
		maxArchive = opts.MaxArchiveBytes
	}

	var (
		uiHash    string
		indexHTML []byte
		indexETag string
		popupHTML []byte
		popupETag string
		shareHTML []byte
		shareETag string
	)
	if opts.WebFS != nil {
		if b, err := fs.ReadFile(opts.WebFS, "index.html"); err == nil {
			indexHTML = b
			sum := sha256.Sum256(b)
			indexETag = hex.EncodeToString(sum[:8])
		}
		if b, err := fs.ReadFile(opts.WebFS, "popup.html"); err == nil {
			popupHTML = b
			sum := sha256.Sum256(b)
			popupETag = hex.EncodeToString(sum[:8])
		}
		if b, err := fs.ReadFile(opts.WebFS, "share.html"); err == nil {
			shareHTML = b
			sum := sha256.Sum256(b)
			shareETag = hex.EncodeToString(sum[:8])
		}
		if len(indexHTML) > 0 || len(popupHTML) > 0 || len(shareHTML) > 0 {
			h := sha256.New()
			h.Write(indexHTML)
			if len(popupHTML) > 0 {
				h.Write([]byte{0})
				h.Write(popupHTML)
			}
			if len(shareHTML) > 0 {
				h.Write([]byte{0})
				h.Write(shareHTML)
			}
			uiHash = hex.EncodeToString(h.Sum(nil)[:6])
		}
	}

	authRepo := opts.AuthRepo
	if authRepo == nil && opts.Store != nil {
		if a := opts.Store.Auth(); a != nil {
			authRepo = a
		}
	}

	s := &Server{
		store:             opts.Store,
		blobs:             opts.Blobs,
		workspaces:        opts.Workspaces,
		onWorkspacesSave:  opts.OnWorkspacesSave,
		workspacesFromEnv: opts.WorkspacesFromEnv,
		taskSources:       opts.TaskSources,
		maxFileBytes:      maxFile,
		maxArchiveBytes:   maxArchive,
		token:             strings.TrimSpace(opts.Token),
		authCfg:           opts.Auth.Clone(),
		needsModeChoice:   opts.NeedsModeChoice && authRepo != nil,
		onAuthSave:        opts.OnAuthSave,
		authRepo:          authRepo,
		dingTalk:          newDingTalkOAuthManager(),
		version:           ver,
		bootID:            strconv.FormatInt(time.Now().UTC().UnixNano(), 10),
		uiHash:            uiHash,
		indexHTML:         indexHTML,
		indexETag:         indexETag,
		popupHTML:         popupHTML,
		popupETag:         popupETag,
		shareHTML:         shareHTML,
		shareETag:         shareETag,
		webFS:             opts.WebFS,
		releasesDir:       strings.TrimSpace(opts.ReleasesDir),
		desktopDevices:    newDesktopDeviceRegistry(),
		syncProgress:      newSyncProgressHub(),
		shareLimiter:      newShareRateLimiter(),
		publicURL:         strings.TrimRight(strings.TrimSpace(opts.PublicURL), "/"),
		uiClients:         make(map[string]int),
		router:            chi.NewRouter(),
	}
	s.notifications = newNotificationHub(
		opts.Notifications,
		opts.PublicURL,
		opts.Store,
		s.desktopDevices,
		opts.OnNotificationsSave,
	)

	if s.taskSources != nil {
		s.taskSources.SetOnProgress(func(ev core.SyncProgressEvent) {
			s.recordAndPublishSyncProgress(ev)
		})
	}

	if s.workspaces != nil && s.store != nil {
		s.workspaces.SetOnChanged(func(res workspace.SyncResult, sourceMode, sourceHost string) {
			ids := append([]string(nil), res.ChangedWorkspaceIDs...)
			if ids == nil {
				ids = []string{}
			}
			s.store.Bus().Publish(core.Event{
				Type: core.EventWorkspaceUpdated,
				Workspace: &core.WorkspaceUpdate{
					WorkspaceIDs:   ids,
					SourceMode:     sourceMode,
					SourceHost:     sourceHost,
					TasksUpserted:  res.TasksUpserted,
					TasksDeleted:   res.TasksDeleted,
					SpecsUpserted:  res.SpecsUpserted,
					SpecsDeleted:   res.SpecsDeleted,
					DocsUpserted:   res.DocsUpserted,
					DocsDeleted:    res.DocsDeleted,
					EventsInserted: res.EventsInserted,
				},
				Timestamp: time.Now().UTC(),
			})
		})
	}

	s.bootstrapMultiUserAdmin()
	s.initMCP()
	s.registerRoutes()
	s.handler = s.router
	return s
}

// ServeHTTP 实现 http.Handler 接口。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// StartNotificationHub 启动后台多渠道外推分发与免打扰结束汇总循环。
func (s *Server) StartNotificationHub(ctx context.Context) {
	if s.notifications != nil {
		s.notifications.Start(ctx)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	mode := s.store.GetMode()
	pending := 0
	unreadNotices := 0
	workspaceCount := 0
	needsSetup := false
	needsChoice := s.isModeChoicePending()

	switch {
	case needsChoice:
		needsSetup = true
	case s.isMultiUser():
		hasUsers, _ := s.authRepo.HasAnyUsers(r.Context())
		needsSetup = !hasUsers
		if id, ok := s.resolveMultiUserIdentity(r); ok {
			mode = s.store.GetModeForUser(id.UserID)
			pending = len(s.store.ListItems(core.ListFilter{
				OwnerUserID: id.UserID,
				Status:      string(core.StatusPending),
			}))
			unreadNotices = s.store.UnreadNoticeCountForUser(id.UserID)
			workspaceCount = len(s.visibleWorkspacesForIdentity(id))
		}
	default:
		pending = len(s.store.ListItems(core.ListFilter{Status: string(core.StatusPending)}))
		unreadNotices = s.store.UnreadNoticeCount()
		if s.workspaces != nil {
			workspaceCount = s.workspaces.Count()
		}
	}

	blobDriver := "none"
	directUpload := false
	if s.blobs != nil {
		blobDriver = s.blobs.Driver()
		if du, ok := s.blobs.(blob.DirectUploader); ok && du.DirectUploadEnabled() {
			directUpload = true
		}
	}
	payload := map[string]any{
		"ok":                  true,
		"version":             s.version,
		"boot_id":             s.bootID,
		"ui_hash":             s.uiHash,
		"mode":                mode.DefaultMode,
		"queue_order":         mode.Queue.Order,
		"pending_count":       pending,
		"unread_notice_count": unreadNotices,
		"auth_required":       needsChoice || s.isMultiUser() || s.currentToken() != "",
		"auth_mode":           s.authModeLabel(),
		"needs_setup":         needsSetup,
		"needs_mode_choice":   needsChoice,
		"db_driver":           s.store.DBDriver(),
		"blob_driver":         blobDriver,
		"direct_upload":       directUpload,
		"workspace_count":     workspaceCount,
	}
	if !s.isMultiUser() {
		payload["active_ui_clients"] = s.activeUIClientCount("")
	} else if id, ok := s.resolveMultiUserIdentity(r); ok {
		payload["active_ui_clients"] = s.activeUIClientCount(id.UserID)
	}
	if providers := s.authProviders(); len(providers) > 0 {
		payload["auth_providers"] = providers
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) requireOwnedItem(w http.ResponseWriter, r *http.Request, id string) (*core.Item, bool) {
	item, ok := s.store.GetItemForUser(s.ownerScopeFromRequest(r), id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "item not found")
		return nil, false
	}
	return item, true
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	uncollected := q.Get("uncollected") == "1" || strings.EqualFold(q.Get("uncollected"), "true")
	items := s.store.ListItems(core.ListFilter{
		OwnerUserID:     s.ownerScopeFromRequest(r),
		Status:          q.Get("status"),
		Project:         q.Get("project"),
		Host:            q.Get("host"),
		Kind:            q.Get("kind"),
		SessionKey:      q.Get("session_key"),
		Batch:           q.Get("batch"),
		UncollectedOnly: uncollected,
		Query:           q.Get("q"),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"count": len(items),
	})
}

type collectItemsRequest struct {
	SessionKey string `json:"session_key,omitempty"`
	Batch      string `json:"batch,omitempty"`
	Project    string `json:"project,omitempty"`
	Host       string `json:"host,omitempty"`
	Peek       bool   `json:"peek,omitempty"`
}

// handleCollectItems 供 Agent 延迟批量拉取已完成且尚未消费过的回执（默认写入 collected_at 游标，peek=true 时只读不标记）。
func (s *Server) handleCollectItems(w http.ResponseWriter, r *http.Request) {
	var req collectItemsRequest
	if r.Body != nil {
		if err := decodeJSONBody(r, &req); err != nil && !errors.Is(err, io.EOF) {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	items, err := s.store.CollectItems(core.ListFilter{
		OwnerUserID: s.ownerScopeFromRequest(r),
		SessionKey:  req.SessionKey,
		Batch:       req.Batch,
		Project:     req.Project,
		Host:        req.Host,
	}, !req.Peek)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"count": len(items),
	})
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	var req core.CreateItemRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.OwnerUserID = s.ownerScopeFromRequest(r)
	req.TaskRef = s.enrichTaskRef(req.TaskRef)
	if strings.TrimSpace(req.Project) == "" && req.TaskRef != nil && req.TaskRef.WorkspaceID != "" {
		req.Project = req.TaskRef.WorkspaceID
	}
	item, err := s.store.CreateItem(req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("X-Askify-Active-Clients", strconv.Itoa(s.activeUIClientCount(req.OwnerUserID)))
	writeJSON(w, http.StatusCreated, s.withItemReviewURL(r, item))
}

func (s *Server) registerUIClient(ownerScope string) func() {
	scope := strings.TrimSpace(ownerScope)
	s.uiClientsMu.Lock()
	if s.uiClients == nil {
		s.uiClients = make(map[string]int)
	}
	s.uiClients[scope]++
	s.uiClientsMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			s.uiClientsMu.Lock()
			if cur := s.uiClients[scope]; cur <= 1 {
				delete(s.uiClients, scope)
			} else {
				s.uiClients[scope] = cur - 1
			}
			s.uiClientsMu.Unlock()
		})
	}
}

func (s *Server) activeUIClientCount(ownerScope string) int {
	scope := strings.TrimSpace(ownerScope)
	s.uiClientsMu.RLock()
	defer s.uiClientsMu.RUnlock()
	if scope != "" {
		return s.uiClients[scope]
	}
	total := 0
	for _, n := range s.uiClients {
		total += n
	}
	return total
}

func (s *Server) itemReviewURL(r *http.Request, id string) string {
	itemID := strings.TrimSpace(id)
	if itemID == "" {
		return ""
	}
	base := strings.TrimRight(strings.TrimSpace(s.publicURL), "/")
	if base == "" && r != nil {
		if host := strings.TrimSpace(r.Host); host != "" {
			scheme := "http"
			if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
				scheme = "https"
			}
			base = scheme + "://" + host
		}
	}
	if base == "" {
		return ""
	}
	return fmt.Sprintf("%s/?item=%s", base, url.QueryEscape(itemID))
}

func (s *Server) withItemReviewURL(r *http.Request, item *core.Item) *core.Item {
	if item == nil {
		return nil
	}
	u := s.itemReviewURL(r, item.ID)
	if u == "" || item.ReviewURL == u {
		return item
	}
	cp := item.Clone()
	cp.ReviewURL = u
	return cp
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	item, ok := s.requireOwnedItem(w, r, id)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleSubmitFeedback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.requireOwnedItem(w, r, id); !ok {
		return
	}
	var fb core.Feedback
	if err := decodeJSONBody(r, &fb); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.store.SubmitFeedback(id, fb)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

type escalateRequest struct {
	By   string `json:"by,omitempty"`
	Note string `json:"note,omitempty"`
}

func (s *Server) handleEscalateItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.requireOwnedItem(w, r, id); !ok {
		return
	}
	var req escalateRequest
	if r.Body != nil {
		_ = decodeJSONBody(r, &req)
	}
	item, err := s.store.EscalateItem(id, req.By, req.Note)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handlePauseItemTimeout(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.requireOwnedItem(w, r, id); !ok {
		return
	}
	item, err := s.store.PauseItemTimeout(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleSaveItemDraft(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.requireOwnedItem(w, r, id); !ok {
		return
	}
	var draft core.AskDraft
	if err := decodeJSONBody(r, &draft); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	item, err := s.store.SaveItemDraft(id, draft)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleWaitItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.requireOwnedItem(w, r, id); !ok {
		return
	}
	ctx := r.Context()

	if rawTimeout := strings.TrimSpace(r.URL.Query().Get("timeout")); rawTimeout != "" && rawTimeout != "0" {
		dur, err := time.ParseDuration(rawTimeout)
		if err != nil || dur < 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid timeout duration (e.g. 30s, 5m, 0)")
			return
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, dur)
		defer cancel()
	}

	item, err := s.store.Wait(ctx, id)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeJSONError(w, http.StatusRequestTimeout, "wait timed out")
			return
		}
		if errors.Is(err, context.Canceled) {
			return
		}
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ownerScope := s.ownerScopeFromRequest(r)
	ch, unsub := s.store.Bus().SubscribeForUser(ownerScope, 64)
	defer unsub()

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("role")), "edge") {
		unregEdge := s.syncProgress.registerEdgeClient(r.URL.Query().Get("host"))
		defer unregEdge()
	} else {
		unregUI := s.registerUIClient(ownerScope)
		defer unregUI()
	}

	// 立即下发短重连间隔与 hello 握手帧，方便前端检测服务重启/前端构建变更并自动补齐状态。
	helloPayload, _ := json.Marshal(map[string]string{
		"boot_id": s.bootID,
		"ui_hash": s.uiHash,
	})
	_, _ = fmt.Fprintf(w, "retry: 1500\nevent: hello\ndata: %s\n\n", helloPayload)
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload)
			flusher.Flush()
		}
	}
}

func (s *Server) handleGetMode(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.GetModeForUser(s.ownerScopeFromRequest(r)))
}

func (s *Server) handleSetMode(w http.ResponseWriter, r *http.Request) {
	var next core.ModeConfig
	if err := decodeJSONBody(r, &next); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	ownerID := s.ownerScopeFromRequest(r)
	isAdmin := !s.isMultiUser()
	if id, ok := identityFromRequest(r); ok && id.Role == core.UserRoleAdmin {
		isAdmin = true
	}
	updated, err := s.store.SetModeForUser(ownerID, next, isAdmin)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// resolvePreferenceUserID 返回当前请求归属的用户标识：
// 单人模式返回 core.DefaultUserID；多用户模式自动读取认证上下文中的 UserID 实现按人隔离。
func resolvePreferenceUserID(r *http.Request) string {
	if id, ok := identityFromRequest(r); ok && id.UserID != "" {
		return id.UserID
	}
	return core.DefaultUserID
}

func (s *Server) handleGetPreferences(w http.ResponseWriter, r *http.Request) {
	userID := resolvePreferenceUserID(r)
	rec, err := s.store.GetUserPreferences(userID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handlePutPreferences(w http.ResponseWriter, r *http.Request) {
	s.handleUpsertPreferences(w, r, false)
}

func (s *Server) handlePatchPreferences(w http.ResponseWriter, r *http.Request) {
	s.handleUpsertPreferences(w, r, true)
}

func (s *Server) handleUpsertPreferences(w http.ResponseWriter, r *http.Request, merge bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 512*1024))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "failed to read preferences body")
		return
	}
	// 同时兼容直接传顶层对象 {...} 与包装体 {"preferences": {...}} 两种形态。
	payload := json.RawMessage(bytes.TrimSpace(body))
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(payload, &wrapper); err != nil || wrapper == nil {
		writeJSONError(w, http.StatusBadRequest, "preferences body must be a JSON object")
		return
	}
	if len(wrapper) == 1 {
		if inner, ok := wrapper["preferences"]; ok {
			payload = inner
		}
	}
	userID := resolvePreferenceUserID(r)
	rec, err := s.store.UpdateUserPreferences(userID, payload, merge)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleWebUI(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSONError(w, http.StatusNotFound, "api route not found")
		return
	}
	if s.webFS == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>askify</title><body style="font-family:system-ui;padding:32px;color:#131518"><h1>askify 控制面运行中</h1><p>未嵌入前端静态构建产物（web/dist）。请执行前端构建后重新编译。</p></body></html>`))
		return
	}

	reqPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if reqPath == "" || reqPath == "index.html" {
		if len(s.indexHTML) == 0 {
			writeJSONError(w, http.StatusNotFound, "web ui index.html not found")
			return
		}
		serveHTMLWithETag(w, r, s.indexHTML, s.indexETag)
		return
	}
	if reqPath == "popup.html" && len(s.popupHTML) > 0 {
		serveHTMLWithETag(w, r, s.popupHTML, s.popupETag)
		return
	}

	// 检查精确静态资源文件；未命中时回落至预压缩 .gz 副本，最后回落至 SPA 入口 index.html。
	if f, err := s.webFS.Open(reqPath); err == nil {
		info, statErr := f.Stat()
		_ = f.Close()
		if statErr == nil && !info.IsDir() {
			setStaticCacheControl(w, reqPath)
			http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			return
		}
	}
	if !strings.HasSuffix(reqPath, ".gz") {
		if gzBytes, err := fs.ReadFile(s.webFS, reqPath+".gz"); err == nil {
			servePrecompressedAsset(w, r, reqPath, gzBytes)
			return
		}
	}

	if len(s.indexHTML) == 0 {
		writeJSONError(w, http.StatusNotFound, "web ui index.html not found")
		return
	}
	serveHTMLWithETag(w, r, s.indexHTML, s.indexETag)
}

func setStaticCacheControl(w http.ResponseWriter, reqPath string) {
	switch {
	case strings.HasPrefix(reqPath, "assets/"):
		// Vite 产出的 /assets/* 均带内容哈希，允许浏览器与桌面网关强缓存 1 年。
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasSuffix(strings.ToLower(reqPath), ".html"):
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
}

func servePrecompressedAsset(w http.ResponseWriter, r *http.Request, reqPath string, gzBytes []byte) {
	setStaticCacheControl(w, reqPath)
	w.Header().Set("Content-Type", contentTypeForStaticPath(reqPath))
	w.Header().Add("Vary", "Accept-Encoding")

	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(gzBytes)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			//nolint:gosec // G705: serves read-only precompressed build artifact from embed.FS
			_, _ = w.Write(gzBytes)
		}
		return
	}

	// 兼容不携带 Accept-Encoding: gzip 的极简客户端：现场透明解压返回明文。
	gr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "invalid embedded gzip asset")
		return
	}
	defer func() { _ = gr.Close() }()
	plain, err := io.ReadAll(gr)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "decompress embedded asset failed")
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(plain)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		//nolint:gosec // G705: serves read-only embedded build artifact from embed.FS
		_, _ = w.Write(plain)
	}
}

func contentTypeForStaticPath(reqPath string) string {
	ext := strings.ToLower(path.Ext(reqPath))
	switch ext {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func acceptsGzip(headerVal string) bool {
	for part := range strings.SplitSeq(headerVal, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, params, hasParams := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		if !hasParams {
			return true
		}
		qZero := false
		for param := range strings.SplitSeq(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q <= 0 {
					qZero = true
				}
			}
		}
		if !qZero {
			return true
		}
	}
	return false
}

func serveHTMLWithETag(w http.ResponseWriter, r *http.Request, data []byte, etag string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if etag != "" {
		quoted := `"` + etag + `"`
		w.Header().Set("ETag", quoted)
		if etagMatches(r.Header.Get("If-None-Match"), quoted) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func etagMatches(headerVal, target string) bool {
	if headerVal == "" || target == "" {
		return false
	}
	for _, part := range strings.Split(headerVal, ",") {
		cand := strings.TrimSpace(part)
		if cand == "*" {
			return true
		}
		cand = strings.TrimPrefix(cand, "W/")
		if cand == target {
			return true
		}
	}
	return false
}

func decodeJSONBody(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	limited := io.LimitReader(r.Body, 4*1024*1024)
	dec := json.NewDecoder(limited)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid json payload: %w", err)
	}
	return nil
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, core.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, core.ErrInvalidInput):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, core.ErrAlreadyDecided), errors.Is(err, core.ErrConflict):
		writeJSONError(w, http.StatusConflict, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
