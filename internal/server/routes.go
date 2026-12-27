package server

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// registerRoutes 基于 chi/v5 按物理安全鉴权域挂载全部 HTTP 路由，彻底取代全局前缀白名单：
// 1. 健康检查与公开分享必需静态构建资产（免主 Token）；
// 2. 公开分享域（/s/{code}、/api/share/{code}*）：独立短码/安全码隔离；
// 3. Webhook 独立令牌域（/api/webhooks/*）：只写作用域令牌隔离；
// 4. 主工作台 Token 域（r.Group + requireTokenMiddleware）：/api/*、/mcp、SPA 主页面。
func (s *Server) registerRoutes() {
	r := s.router
	authGuard := s.authMiddleware()

	// 1. 探活、公开认证入口与公开页必需静态资产（免主 Token）
	r.Group(func(pub chi.Router) {
		getAndHead(pub, "/api/health", s.handleHealth)
		getAndHead(pub, "/assets/*", s.handleWebUI)
		getAndHead(pub, "/favicon.svg", s.handleWebUI)
		getAndHead(pub, "/favicon.ico", s.handleWebUI)
		getAndHead(pub, "/apple-touch-icon.png", s.handleWebUI)
		getAndHead(pub, "/manifest.webmanifest", s.handleWebUI)
		s.registerPublicAuthRoutes(pub)
	})

	// 2. 公开分享域（免主 Token，走独立分享短码与安全码校验，多用户模式下匿名访客同样 100% 可用）
	s.registerPublicShareRoutes(r)

	// 3. Webhook 独立令牌域（免主 Token，走只写 whk_* / topic 鉴权）
	s.registerWebhookRoutes(r)

	// 4. 主工作台认证域（单人模式校验主 Token，多用户模式校验个人 PAT 或 Web Session）
	r.Group(func(authed chi.Router) {
		authed.Use(authGuard)
		s.registerProtectedAuthRoutes(authed)
		s.registerCoreAPIRoutes(authed)
		s.registerMCPRoutes(authed)
		getAndHead(authed, "/", s.handleWebUI)
		getAndHead(authed, "/popup.html", s.handleWebUI)
		getAndHead(authed, "/share.html", s.handleWebUI)
		getAndHead(authed, "/index.html", s.handleWebUI)
	})

	// 未命中明确路由时仍强制经由认证中间件（防止未授权探查 /api/*，多用户浏览器深链由 SPA 接管登录态）
	r.NotFound(authGuard(http.HandlerFunc(s.handleWebUI)).ServeHTTP)
	r.MethodNotAllowed(authGuard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	})).ServeHTTP)
}

func (s *Server) registerPublicAuthRoutes(pub chi.Router) {
	pub.Route("/api/auth", func(ar chi.Router) {
		ar.Get("/status", s.handleAuthStatus)
		ar.Post("/init-mode", s.handleAuthInitMode)
		ar.Post("/setup", s.handleAuthSetup)
		ar.Post("/login", s.handleAuthLogin)
		ar.Post("/token", s.handleAuthExchangeToken)
		ar.Post("/logout", s.handleAuthLogout)
		ar.Get("/invite/{code}", s.handleAuthGetInvite)
		ar.Post("/register", s.handleAuthRegister)
		ar.Get("/dingtalk/start", s.handleDingTalkStart)
		ar.Get("/dingtalk/callback", s.handleDingTalkCallback)
	})
}

func (s *Server) registerProtectedAuthRoutes(r chi.Router) {
	r.Route("/api/me", func(mr chi.Router) {
		mr.Get("/", s.handleGetMe)
		mr.Patch("/", s.handleUpdateMe)
		mr.Post("/avatar", s.handleUploadMyAvatar)
		mr.Get("/sessions", s.handleListMySessions)
		mr.Delete("/sessions/{id}", s.handleRevokeMySession)
		mr.Get("/tokens", s.handleListMyTokens)
		mr.Post("/tokens", s.handleCreateMyToken)
		mr.Delete("/tokens/{id}", s.handleRevokeMyToken)
		mr.Post("/dingtalk/bind", s.handleMeStartDingTalkBind)
		mr.Delete("/dingtalk", s.handleMeUnbindDingTalk)
	})
	getAndHead(r, "/api/users/{id}/avatar", s.handleGetUserAvatar)
	r.Route("/api/admin", func(ar chi.Router) {
		ar.Get("/users", s.handleAdminListUsers)
		ar.Post("/users", s.handleAdminCreateUser)
		ar.Post("/users/import", s.handleAdminImportUsers)
		ar.Patch("/users/{id}", s.handleAdminUpdateUser)
		ar.Post("/users/{id}/revoke", s.handleAdminRevokeUser)
		ar.Get("/invites", s.handleAdminListInvites)
		ar.Post("/invites", s.handleAdminCreateInvite)
		ar.Delete("/invites/{id}", s.handleAdminRevokeInvite)
	})
}

func getAndHead(r chi.Router, pattern string, fn http.HandlerFunc) {
	r.Get(pattern, fn)
	r.Head(pattern, fn)
}

// withWildcardParam 将 chi 的通配段 `/*` 写入 Go 1.22 标准 `r.PathValue(name)`，
// 使既有 handler 零改写即可继续复用标准库 `r.PathValue(...)`。
func withWildcardParam(name string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.SetPathValue(name, chi.URLParam(r, "*"))
		next(w, r)
	}
}

func (s *Server) registerPublicShareRoutes(r chi.Router) {
	r.Group(func(pub chi.Router) {
		getAndHead(pub, "/s/{code}", s.handlePublicSharePage)
		getAndHead(pub, "/s/{code}/", s.handlePublicSharePage)
		pub.Route("/api/share/{code}", func(sr chi.Router) {
			sr.Get("/", s.handlePublicShareGet)
			sr.Post("/unlock", s.handlePublicShareUnlock)
			sr.Post("/vote", s.handlePublicShareVote)
			getAndHead(sr, "/media/{assetId}", s.handlePublicShareMedia)
			getAndHead(sr, "/media/{assetId}/*", withWildcardParam("subpath", s.handlePublicShareMedia))
		})
	})
}

func (s *Server) registerWebhookRoutes(r chi.Router) {
	// 通知中枢：独立只写 Inbound Webhook 接入端点。
	r.Route("/api/webhooks", func(wr chi.Router) {
		wr.Post("/notify", s.handleInboundWebhookNotify)
		wr.Post("/notify/{token}", s.handleInboundWebhookNotify)
		wr.Post("/ntfy/{topic}", s.handleInboundWebhookNtfy)
	})
}

func (s *Server) registerCoreAPIRoutes(r chi.Router) {
	// 审阅队列、事件流、模式与跨端用户偏好。
	r.Route("/api/items", func(ir chi.Router) {
		ir.Get("/", s.handleListItems)
		ir.Post("/", s.handleCreateItem)
		ir.Post("/collect", s.handleCollectItems)
		ir.Get("/{id}", s.handleGetItem)
		ir.Post("/{id}/feedback", s.handleSubmitFeedback)
		ir.Post("/{id}/escalate", s.handleEscalateItem)
		ir.Post("/{id}/pause-timeout", s.handlePauseItemTimeout)
		ir.Put("/{id}/draft", s.handleSaveItemDraft)
		ir.Patch("/{id}/task-ref", s.handleUpdateItemTaskRef)
		ir.Get("/{id}/wait", s.handleWaitItem)
		ir.Get("/{id}/shares", s.handleListItemShares)
		ir.Get("/{id}/share-summary", s.handleGetItemShareSummary)
		ir.Get("/{id}/share-votes", s.handleListItemShareVotes)
	})
	r.Get("/api/tasks/links", s.handleGetTaskLinks)
	r.Get("/api/events", s.handleEvents)
	r.Get("/api/mode", s.handleGetMode)
	r.Put("/api/mode", s.handleSetMode)
	r.Get("/api/preferences", s.handleGetPreferences)
	r.Put("/api/preferences", s.handlePutPreferences)
	r.Patch("/api/preferences", s.handlePatchPreferences)

	s.registerNotificationAdminRoutes(r)
	s.registerArtifactAndAssetRoutes(r)
	s.registerWorkspaceAndTaskRoutes(r)
	s.registerDesktopAndShareAdminRoutes(r)
	s.registerObservabilityRoutes(r)
}

func (s *Server) registerObservabilityRoutes(r chi.Router) {
	r.Route("/api/telemetry", func(tr chi.Router) {
		tr.Post("/events", s.handleIngestTelemetryEvent)
		tr.Get("/events", s.handleListTelemetryEvents)
		tr.Get("/summary", s.handleGetTelemetrySummary)
		tr.Get("/config", s.handleGetTelemetryConfig)
		tr.Put("/config", s.handleUpdateTelemetryConfig)
	})
	r.Route("/api/audit-logs", func(ar chi.Router) {
		ar.Get("/", s.handleListAuditLogs)
		ar.Get("/export", s.handleExportAuditLogs)
	})
}

func (s *Server) registerNotificationAdminRoutes(r chi.Router) {
	r.Route("/api/notices", func(nr chi.Router) {
		nr.Get("/", s.handleListNotices)
		nr.Post("/", s.handleCreateNotice)
		nr.Delete("/", s.handleClearNotices)
		nr.Post("/read-all", s.handleMarkAllNoticesRead)
		nr.Post("/{id}/read", s.handleMarkNoticeRead)
		nr.Delete("/{id}", s.handleDeleteNotice)
	})

	r.Route("/api/notifications", func(nr chi.Router) {
		nr.Get("/config", s.handleGetNotificationConfig)
		nr.Put("/delivery", s.handleUpdateDeliveryPolicy)
		nr.Post("/inbound", s.handleCreateInboundToken)
		nr.Put("/inbound/{id}", s.handleUpdateInboundToken)
		nr.Post("/inbound/{id}/rotate", s.handleRotateInboundToken)
		nr.Delete("/inbound/{id}", s.handleDeleteInboundToken)
		nr.Post("/outbound", s.handleCreateOutboundChannel)
		nr.Put("/outbound/{id}", s.handleUpdateOutboundChannel)
		nr.Delete("/outbound/{id}", s.handleDeleteOutboundChannel)
		nr.Post("/outbound/test", s.handleTestOutboundChannel)
	})
}

func (s *Server) registerArtifactAndAssetRoutes(r chi.Router) {
	// 统一产物管理中心（独立非阻塞直推 + 审阅/提问自动归集 + 按 blob_id 去重聚合与多维筛选）。
	r.Route("/api/artifacts", func(ar chi.Router) {
		ar.Get("/", s.handleListArtifacts)
		ar.Post("/", s.handleCreateArtifact)
		ar.Get("/{id}", s.handleGetArtifact)
		getAndHead(ar, "/{id}/download", s.handleArtifactDownload)
		getAndHead(ar, "/{id}/raw", s.handleArtifactRaw)
		getAndHead(ar, "/{id}/raw/*", withWildcardParam("subpath", s.handleArtifactRaw))
		ar.Post("/{id}/snapshot", s.handleSnapshotArtifact)
		ar.Put("/{id}/content", s.handleReplaceArtifactContent)
		ar.Patch("/{id}", s.handleUpdateArtifact)
		ar.Delete("/{id}", s.handleDeleteArtifact)
	})

	// 产物虚拟目录管理（SQLite 逻辑目录 CRUD，支持空目录与零拷贝级联重命名）。
	r.Route("/api/artifact-folders", func(fr chi.Router) {
		fr.Get("/", s.handleListArtifactFolders)
		fr.Post("/", s.handleCreateArtifactFolder)
		fr.Patch("/", s.handleRenameArtifactFolder)
		fr.Delete("/", s.handleDeleteArtifactFolder)
	})

	// 上传资产通道（支持 S3/RustFS 预签名直传、服务端本地目录上传与受控读取）。
	r.Route("/api/blobs", func(br chi.Router) {
		br.Post("/", s.handleBlobUpload)
		br.Post("/presign", s.handleBlobPresign)
		br.Post("/complete", s.handleBlobComplete)
		getAndHead(br, "/{blobId}", s.handleBlobRead)
		getAndHead(br, "/{blobId}/*", withWildcardParam("subpath", s.handleBlobRead))
	})

	// 受控只读本地资产代理（可选 --local-ref 模式，支持单文件与静态 HTML 目录子资源）。
	getAndHead(r, "/api/assets/{itemId}/{assetId}", s.handleAsset)
	getAndHead(r, "/api/assets/{itemId}/{assetId}/*", withWildcardParam("subpath", s.handleAsset))
}

func (s *Server) registerWorkspaceAndTaskRoutes(r chi.Router) {
	// FernFlow / Trellis 多仓工作区只读观测与增量同步接口（SQLite 投影）。
	r.Route("/api/workspaces", func(wr chi.Router) {
		wr.Get("/", s.handleListWorkspaces)
		wr.Get("/mounts", s.handleGetWorkspaceMounts)
		wr.Put("/mounts", s.handlePutWorkspaceMounts)
		wr.Post("/sync", s.handleSyncWorkspaces)
		wr.Get("/sync/progress", s.handleGetWorkspaceSyncProgress)
		wr.Post("/sync/progress", s.handlePostWorkspaceSyncProgress)
		wr.Delete("/{id}", s.handleDeleteWorkspace)
		wr.Get("/{id}/hashes", s.handleWorkspaceHashes)
		wr.Get("/{id}/overview", s.handleWorkspaceOverview)
		wr.Get("/{id}/roadmaps", s.handleWorkspaceRoadmaps)
		wr.Get("/{id}/tasks", s.handleWorkspaceTasks)
		wr.Get("/{id}/events", s.handleWorkspaceEvents)
		wr.Get("/{id}/doc", s.handleWorkspaceDoc)
	})

	// 内置原生可写任务、路线图、里程碑与多文档系统（严格与只读采集源隔离）。
	r.Route("/api/builtin", func(br chi.Router) {
		br.Post("/workspaces", s.handleCreateBuiltinWorkspace)
		br.Patch("/workspaces/{id}", s.handleUpdateBuiltinWorkspace)
		br.Delete("/workspaces/{id}", s.handleDeleteBuiltinWorkspace)
		br.Post("/workspaces/{id}/roadmaps", s.handleCreateBuiltinRoadmap)
		br.Get("/workspaces/{id}/roadmaps/{roadmapId}", s.handleGetBuiltinRoadmap)
		br.Patch("/workspaces/{id}/roadmaps/{roadmapId}", s.handleUpdateBuiltinRoadmap)
		br.Delete("/workspaces/{id}/roadmaps/{roadmapId}", s.handleDeleteBuiltinRoadmap)
		br.Post("/workspaces/{id}/roadmaps/{roadmapId}/milestones", s.handleCreateBuiltinMilestone)
		br.Patch("/workspaces/{id}/roadmaps/{roadmapId}/milestones/{milestoneId}", s.handleUpdateBuiltinMilestone)
		br.Delete("/workspaces/{id}/roadmaps/{roadmapId}/milestones/{milestoneId}", s.handleDeleteBuiltinMilestone)
		br.Post("/workspaces/{id}/tasks", s.handleCreateBuiltinTask)
		br.Get("/tasks/{taskId}", s.handleGetBuiltinTask)
		br.Patch("/tasks/{taskId}", s.handleUpdateBuiltinTask)
		br.Delete("/tasks/{taskId}", s.handleDeleteBuiltinTask)
		br.Get("/tasks/{taskId}/docs", s.handleListBuiltinTaskDocs)
		br.Get("/tasks/{taskId}/docs/*", withWildcardParam("docPath", s.handleGetBuiltinTaskDoc))
		br.Put("/tasks/{taskId}/docs/*", withWildcardParam("docPath", s.handlePutBuiltinTaskDoc))
		br.Delete("/tasks/{taskId}/docs/*", withWildcardParam("docPath", s.handleDeleteBuiltinTaskDoc))
	})

	// 外部只读任务源（GitLab / GitHub / Gitea 等）管理、连通测试与手动同步接口。
	r.Route("/api/task-sources", func(tr chi.Router) {
		tr.Get("/", s.handleListTaskSources)
		tr.Post("/", s.handleCreateTaskSource)
		tr.Post("/test", s.handleTestTaskSource)
		tr.Post("/sync", s.handleSyncAllTaskSources)
		tr.Put("/{id}", s.handleUpdateTaskSource)
		tr.Delete("/{id}", s.handleDeleteTaskSource)
		tr.Post("/{id}/sync", s.handleSyncTaskSource)
		tr.Post("/{id}/clean", s.handleCleanTaskSource)
	})
}

func (s *Server) registerDesktopAndShareAdminRoutes(r chi.Router) {
	// 桌面端自更新产物分发与多桌面端弹窗路由协调接口。
	r.Route("/api/desktop", func(dr chi.Router) {
		dr.Get("/release", s.handleDesktopReleaseLatest)
		getAndHead(dr, "/release/download/{filename}", s.handleDesktopReleaseDownload)
		dr.Post("/devices/heartbeat", s.handleDesktopDeviceHeartbeat)
		dr.Get("/devices", s.handleListDesktopDevices)
		dr.Put("/popup-routing", s.handleUpdateDesktopPopupRouting)
	})

	// 可分享 Ask 投票与全形态只读分享链接、访问统计与安全治理（主 Token 鉴权）。
	r.Route("/api/shares", func(sr chi.Router) {
		sr.Post("/", s.handleCreateShareLink)
		sr.Get("/", s.handleListShareLinks)
		sr.Post("/batch-revoke", s.handleBatchRevokeShareLinks)
		sr.Post("/{id}/revoke", s.handleRevokeShareLink)
		sr.Post("/{id}/renew", s.handleRenewShareLink)
		sr.Get("/{id}/analytics", s.handleGetShareAnalytics)
		sr.Get("/{id}/votes", s.handleListShareVotesByShare)
	})
	r.Route("/api/share-devices", func(dr chi.Router) {
		dr.Get("/", s.handleListVoterDeviceAliases)
		dr.Put("/{fpHash}", s.handleUpsertVoterDeviceAlias)
		dr.Delete("/{fpHash}", s.handleDeleteVoterDeviceAlias)
	})
}

func (s *Server) registerMCPRoutes(r chi.Router) {
	// Streamable HTTP MCP 端点（由 mcp.go 实现，后续迁至官方 go-sdk）。
	r.Post("/mcp", s.handleMCPPost)
	r.Get("/mcp", s.handleMCPGet)
}
