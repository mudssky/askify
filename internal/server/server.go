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
	"path"
	"strconv"
	"strings"
	"time"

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
	TaskSources         *tasksource.Manager
	MaxFileBytes        int64
	MaxArchiveBytes     int64
	Token               string
	Version             string
	WebFS               fs.FS
	ReleasesDir         string
	PublicURL           string
	Notifications       core.NotificationHubConfig
	OnNotificationsSave func(core.NotificationHubConfig) error
}

// Server 承载 askify 单一控制面（REST + SSE + 受控资产与 Blob 存储 + 工作区只读观测 + 外部任务源同步 + /mcp + 嵌入 WebUI）。
type Server struct {
	store           *core.Store
	blobs           blob.Store
	workspaces      *workspace.Registry
	taskSources     *tasksource.Manager
	maxFileBytes    int64
	maxArchiveBytes int64
	token           string
	version         string
	bootID          string
	uiHash          string
	indexHTML       []byte
	indexETag       string
	popupHTML       []byte
	popupETag       string
	shareHTML       []byte
	shareETag       string
	webFS           fs.FS
	releasesDir     string
	releaseHashes   releaseHashCache
	desktopDevices  *desktopDeviceRegistry
	notifications   *notificationHub
	syncProgress    *syncProgressHub
	shareLimiter    *shareRateLimiter
	publicURL       string
	mux             *http.ServeMux
	handler         http.Handler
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

	s := &Server{
		store:           opts.Store,
		blobs:           opts.Blobs,
		workspaces:      opts.Workspaces,
		taskSources:     opts.TaskSources,
		maxFileBytes:    maxFile,
		maxArchiveBytes: maxArchive,
		token:           strings.TrimSpace(opts.Token),
		version:         ver,
		bootID:          fmt.Sprintf("%d", time.Now().UTC().UnixNano()),
		uiHash:          uiHash,
		indexHTML:       indexHTML,
		indexETag:       indexETag,
		popupHTML:       popupHTML,
		popupETag:       popupETag,
		shareHTML:       shareHTML,
		shareETag:       shareETag,
		webFS:           opts.WebFS,
		releasesDir:     strings.TrimSpace(opts.ReleasesDir),
		desktopDevices:  newDesktopDeviceRegistry(),
		syncProgress:    newSyncProgressHub(),
		shareLimiter:    newShareRateLimiter(),
		publicURL:       strings.TrimRight(strings.TrimSpace(opts.PublicURL), "/"),
		mux:             http.NewServeMux(),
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

	s.registerRoutes()
	s.handler = authMiddleware(s.token, s.mux)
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

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/items", s.handleListItems)
	s.mux.HandleFunc("POST /api/items", s.handleCreateItem)
	s.mux.HandleFunc("POST /api/items/collect", s.handleCollectItems)
	s.mux.HandleFunc("GET /api/items/{id}", s.handleGetItem)
	s.mux.HandleFunc("POST /api/items/{id}/feedback", s.handleSubmitFeedback)
	s.mux.HandleFunc("POST /api/items/{id}/escalate", s.handleEscalateItem)
	s.mux.HandleFunc("POST /api/items/{id}/pause-timeout", s.handlePauseItemTimeout)
	s.mux.HandleFunc("PUT /api/items/{id}/draft", s.handleSaveItemDraft)
	s.mux.HandleFunc("PATCH /api/items/{id}/task-ref", s.handleUpdateItemTaskRef)
	s.mux.HandleFunc("GET /api/items/{id}/wait", s.handleWaitItem)
	s.mux.HandleFunc("GET /api/tasks/links", s.handleGetTaskLinks)
	s.mux.HandleFunc("GET /api/notices", s.handleListNotices)
	s.mux.HandleFunc("POST /api/notices", s.handleCreateNotice)
	s.mux.HandleFunc("POST /api/notices/read-all", s.handleMarkAllNoticesRead)
	s.mux.HandleFunc("POST /api/notices/{id}/read", s.handleMarkNoticeRead)
	s.mux.HandleFunc("DELETE /api/notices/{id}", s.handleDeleteNotice)
	s.mux.HandleFunc("DELETE /api/notices", s.handleClearNotices)

	// 通知中枢：独立只写 Inbound Webhook 与多渠道 Outbound / 投递路由管理接口。
	s.mux.HandleFunc("POST /api/webhooks/notify", s.handleInboundWebhookNotify)
	s.mux.HandleFunc("POST /api/webhooks/notify/{token}", s.handleInboundWebhookNotify)
	s.mux.HandleFunc("POST /api/webhooks/ntfy/{topic}", s.handleInboundWebhookNtfy)
	s.mux.HandleFunc("GET /api/notifications/config", s.handleGetNotificationConfig)
	s.mux.HandleFunc("PUT /api/notifications/delivery", s.handleUpdateDeliveryPolicy)
	s.mux.HandleFunc("POST /api/notifications/inbound", s.handleCreateInboundToken)
	s.mux.HandleFunc("PUT /api/notifications/inbound/{id}", s.handleUpdateInboundToken)
	s.mux.HandleFunc("POST /api/notifications/inbound/{id}/rotate", s.handleRotateInboundToken)
	s.mux.HandleFunc("DELETE /api/notifications/inbound/{id}", s.handleDeleteInboundToken)
	s.mux.HandleFunc("POST /api/notifications/outbound", s.handleCreateOutboundChannel)
	s.mux.HandleFunc("PUT /api/notifications/outbound/{id}", s.handleUpdateOutboundChannel)
	s.mux.HandleFunc("DELETE /api/notifications/outbound/{id}", s.handleDeleteOutboundChannel)
	s.mux.HandleFunc("POST /api/notifications/outbound/test", s.handleTestOutboundChannel)
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/mode", s.handleGetMode)
	s.mux.HandleFunc("PUT /api/mode", s.handleSetMode)
	s.mux.HandleFunc("GET /api/preferences", s.handleGetPreferences)
	s.mux.HandleFunc("PUT /api/preferences", s.handlePutPreferences)
	s.mux.HandleFunc("PATCH /api/preferences", s.handlePatchPreferences)

	// 统一产物管理中心（独立非阻塞直推 + 审阅/提问自动归集 + 按 blob_id 去重聚合与多维筛选）。
	s.mux.HandleFunc("GET /api/artifacts", s.handleListArtifacts)
	s.mux.HandleFunc("POST /api/artifacts", s.handleCreateArtifact)
	s.mux.HandleFunc("GET /api/artifacts/{id}", s.handleGetArtifact)
	s.mux.HandleFunc("GET /api/artifacts/{id}/raw", s.handleArtifactRaw)
	s.mux.HandleFunc("GET /api/artifacts/{id}/raw/{subpath...}", s.handleArtifactRaw)
	s.mux.HandleFunc("POST /api/artifacts/{id}/snapshot", s.handleSnapshotArtifact)
	s.mux.HandleFunc("PATCH /api/artifacts/{id}", s.handleUpdateArtifact)
	s.mux.HandleFunc("DELETE /api/artifacts/{id}", s.handleDeleteArtifact)

	// 上传资产通道（支持 S3/RustFS 预签名直传、服务端本地目录上传与受控读取）。
	s.mux.HandleFunc("POST /api/blobs/presign", s.handleBlobPresign)
	s.mux.HandleFunc("POST /api/blobs/complete", s.handleBlobComplete)
	s.mux.HandleFunc("POST /api/blobs", s.handleBlobUpload)
	s.mux.HandleFunc("GET /api/blobs/{blobId}", s.handleBlobRead)
	s.mux.HandleFunc("GET /api/blobs/{blobId}/{subpath...}", s.handleBlobRead)

	// 受控只读本地资产代理（可选 --local-ref 模式，支持单文件与静态 HTML 目录子资源）。
	s.mux.HandleFunc("GET /api/assets/{itemId}/{assetId}", s.handleAsset)
	s.mux.HandleFunc("GET /api/assets/{itemId}/{assetId}/{subpath...}", s.handleAsset)

	// V1.1 FernFlow / Trellis 多仓工作区只读观测与增量同步接口（SQLite 投影）。
	s.mux.HandleFunc("GET /api/workspaces", s.handleListWorkspaces)
	s.mux.HandleFunc("POST /api/workspaces/sync", s.handleSyncWorkspaces)
	s.mux.HandleFunc("GET /api/workspaces/sync/progress", s.handleGetWorkspaceSyncProgress)
	s.mux.HandleFunc("POST /api/workspaces/sync/progress", s.handlePostWorkspaceSyncProgress)
	s.mux.HandleFunc("GET /api/workspaces/{id}/hashes", s.handleWorkspaceHashes)
	s.mux.HandleFunc("GET /api/workspaces/{id}/overview", s.handleWorkspaceOverview)
	s.mux.HandleFunc("GET /api/workspaces/{id}/roadmaps", s.handleWorkspaceRoadmaps)
	s.mux.HandleFunc("GET /api/workspaces/{id}/tasks", s.handleWorkspaceTasks)
	s.mux.HandleFunc("GET /api/workspaces/{id}/events", s.handleWorkspaceEvents)
	s.mux.HandleFunc("GET /api/workspaces/{id}/doc", s.handleWorkspaceDoc)

	// 内置原生可写任务、路线图、里程碑与多文档系统（严格与只读采集源隔离）。
	s.mux.HandleFunc("POST /api/builtin/workspaces", s.handleCreateBuiltinWorkspace)
	s.mux.HandleFunc("PATCH /api/builtin/workspaces/{id}", s.handleUpdateBuiltinWorkspace)
	s.mux.HandleFunc("DELETE /api/builtin/workspaces/{id}", s.handleDeleteBuiltinWorkspace)
	s.mux.HandleFunc("POST /api/builtin/workspaces/{id}/roadmaps", s.handleCreateBuiltinRoadmap)
	s.mux.HandleFunc("GET /api/builtin/workspaces/{id}/roadmaps/{roadmapId}", s.handleGetBuiltinRoadmap)
	s.mux.HandleFunc("PATCH /api/builtin/workspaces/{id}/roadmaps/{roadmapId}", s.handleUpdateBuiltinRoadmap)
	s.mux.HandleFunc("DELETE /api/builtin/workspaces/{id}/roadmaps/{roadmapId}", s.handleDeleteBuiltinRoadmap)
	s.mux.HandleFunc("POST /api/builtin/workspaces/{id}/roadmaps/{roadmapId}/milestones", s.handleCreateBuiltinMilestone)
	s.mux.HandleFunc("PATCH /api/builtin/workspaces/{id}/roadmaps/{roadmapId}/milestones/{milestoneId}", s.handleUpdateBuiltinMilestone)
	s.mux.HandleFunc("DELETE /api/builtin/workspaces/{id}/roadmaps/{roadmapId}/milestones/{milestoneId}", s.handleDeleteBuiltinMilestone)
	s.mux.HandleFunc("POST /api/builtin/workspaces/{id}/tasks", s.handleCreateBuiltinTask)
	s.mux.HandleFunc("GET /api/builtin/tasks/{taskId}", s.handleGetBuiltinTask)
	s.mux.HandleFunc("PATCH /api/builtin/tasks/{taskId}", s.handleUpdateBuiltinTask)
	s.mux.HandleFunc("DELETE /api/builtin/tasks/{taskId}", s.handleDeleteBuiltinTask)
	s.mux.HandleFunc("GET /api/builtin/tasks/{taskId}/docs", s.handleListBuiltinTaskDocs)
	s.mux.HandleFunc("GET /api/builtin/tasks/{taskId}/docs/{docPath...}", s.handleGetBuiltinTaskDoc)
	s.mux.HandleFunc("PUT /api/builtin/tasks/{taskId}/docs/{docPath...}", s.handlePutBuiltinTaskDoc)
	s.mux.HandleFunc("DELETE /api/builtin/tasks/{taskId}/docs/{docPath...}", s.handleDeleteBuiltinTaskDoc)

	// 外部只读任务源（GitLab 等）管理、连通测试与手动同步接口（Token 仅落盘服务端、状态返回脱敏摘要）。
	s.mux.HandleFunc("GET /api/task-sources", s.handleListTaskSources)
	s.mux.HandleFunc("POST /api/task-sources", s.handleCreateTaskSource)
	s.mux.HandleFunc("PUT /api/task-sources/{id}", s.handleUpdateTaskSource)
	s.mux.HandleFunc("DELETE /api/task-sources/{id}", s.handleDeleteTaskSource)
	s.mux.HandleFunc("POST /api/task-sources/test", s.handleTestTaskSource)
	s.mux.HandleFunc("POST /api/task-sources/sync", s.handleSyncAllTaskSources)
	s.mux.HandleFunc("POST /api/task-sources/{id}/sync", s.handleSyncTaskSource)
	s.mux.HandleFunc("POST /api/task-sources/{id}/clean", s.handleCleanTaskSource)

	// 桌面端自更新产物分发与多桌面端弹窗路由协调接口。
	s.mux.HandleFunc("GET /api/desktop/release", s.handleDesktopReleaseLatest)
	s.mux.HandleFunc("GET /api/desktop/release/download/{filename}", s.handleDesktopReleaseDownload)
	s.mux.HandleFunc("POST /api/desktop/devices/heartbeat", s.handleDesktopDeviceHeartbeat)
	s.mux.HandleFunc("GET /api/desktop/devices", s.handleListDesktopDevices)
	s.mux.HandleFunc("PUT /api/desktop/popup-routing", s.handleUpdateDesktopPopupRouting)

	// 可分享 Ask 投票与全形态只读分享链接、访问统计与安全治理：管理端接口（强制主 Token 鉴权）+ 公开分享域（独立短码/安全码隔离）。
	s.mux.HandleFunc("POST /api/shares", s.handleCreateShareLink)
	s.mux.HandleFunc("GET /api/shares", s.handleListShareLinks)
	s.mux.HandleFunc("POST /api/shares/batch-revoke", s.handleBatchRevokeShareLinks)
	s.mux.HandleFunc("POST /api/shares/{id}/revoke", s.handleRevokeShareLink)
	s.mux.HandleFunc("POST /api/shares/{id}/renew", s.handleRenewShareLink)
	s.mux.HandleFunc("GET /api/shares/{id}/analytics", s.handleGetShareAnalytics)
	s.mux.HandleFunc("GET /api/shares/{id}/votes", s.handleListShareVotesByShare)
	s.mux.HandleFunc("GET /api/items/{id}/shares", s.handleListItemShares)
	s.mux.HandleFunc("GET /api/items/{id}/share-summary", s.handleGetItemShareSummary)
	s.mux.HandleFunc("GET /api/items/{id}/share-votes", s.handleListItemShareVotes)
	s.mux.HandleFunc("GET /api/share-devices", s.handleListVoterDeviceAliases)
	s.mux.HandleFunc("PUT /api/share-devices/{fpHash}", s.handleUpsertVoterDeviceAlias)
	s.mux.HandleFunc("DELETE /api/share-devices/{fpHash}", s.handleDeleteVoterDeviceAlias)

	s.mux.HandleFunc("GET /s/{code}", s.handlePublicSharePage)
	s.mux.HandleFunc("GET /s/{code}/", s.handlePublicSharePage)
	s.mux.HandleFunc("GET /api/share/{code}", s.handlePublicShareGet)
	s.mux.HandleFunc("POST /api/share/{code}/unlock", s.handlePublicShareUnlock)
	s.mux.HandleFunc("POST /api/share/{code}/vote", s.handlePublicShareVote)
	s.mux.HandleFunc("GET /api/share/{code}/media/{assetId}", s.handlePublicShareMedia)
	s.mux.HandleFunc("GET /api/share/{code}/media/{assetId}/{subpath...}", s.handlePublicShareMedia)

	// Streamable HTTP MCP 端点（由 mcp.go 实现）。
	s.mux.HandleFunc("POST /mcp", s.handleMCPPost)
	s.mux.HandleFunc("GET /mcp", s.handleMCPGet)

	// 前端 SPA 静态托管。
	s.mux.HandleFunc("/", s.handleWebUI)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	mode := s.store.GetMode()
	pending := len(s.store.ListItems(core.ListFilter{Status: string(core.StatusPending)}))
	blobDriver := "none"
	directUpload := false
	if s.blobs != nil {
		blobDriver = s.blobs.Driver()
		if du, ok := s.blobs.(blob.DirectUploader); ok && du.DirectUploadEnabled() {
			directUpload = true
		}
	}
	workspaceCount := 0
	if s.workspaces != nil {
		workspaceCount = s.workspaces.Count()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"version":             s.version,
		"boot_id":             s.bootID,
		"ui_hash":             s.uiHash,
		"mode":                mode.DefaultMode,
		"queue_order":         mode.Queue.Order,
		"pending_count":       pending,
		"unread_notice_count": s.store.UnreadNoticeCount(),
		"auth_required":       s.token != "",
		"db_driver":           s.store.DBDriver(),
		"blob_driver":         blobDriver,
		"direct_upload":       directUpload,
		"workspace_count":     workspaceCount,
	})
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	uncollected := q.Get("uncollected") == "1" || strings.EqualFold(q.Get("uncollected"), "true")
	items := s.store.ListItems(core.ListFilter{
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
		SessionKey: req.SessionKey,
		Batch:      req.Batch,
		Project:    req.Project,
		Host:       req.Host,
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
	req.TaskRef = s.enrichTaskRef(req.TaskRef)
	if strings.TrimSpace(req.Project) == "" && req.TaskRef != nil && req.TaskRef.WorkspaceID != "" {
		req.Project = req.TaskRef.WorkspaceID
	}
	item, err := s.store.CreateItem(req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	item, ok := s.store.GetItem(id)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "item not found")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleSubmitFeedback(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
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
	item, err := s.store.PauseItemTimeout(id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleSaveItemDraft(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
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

	ch, unsub := s.store.Bus().Subscribe(64)
	defer unsub()

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("role")), "edge") {
		unregEdge := s.syncProgress.registerEdgeClient(r.URL.Query().Get("host"))
		defer unregEdge()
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
	writeJSON(w, http.StatusOK, s.store.GetMode())
}

func (s *Server) handleSetMode(w http.ResponseWriter, r *http.Request) {
	var next core.ModeConfig
	if err := decodeJSONBody(r, &next); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	updated, err := s.store.SetMode(next)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// resolvePreferenceUserID 返回当前请求归属的用户标识。
// 单人模式默认返回 core.DefaultUserID；V3 引入多用户认证后在此读取认证上下文即可平滑隔离。
func resolvePreferenceUserID(_ *http.Request) string {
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
	case errors.Is(err, core.ErrAlreadyDecided):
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
