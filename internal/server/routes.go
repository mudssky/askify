package server

// registerRoutes 按鉴权边界与业务领域分组挂载全部 HTTP 路由：
// 1. 公开分享域（/s/{code}、/api/share/{code}*）：独立短码/安全码隔离；
// 2. Webhook 独立令牌域（/api/webhooks/*）：只写作用域令牌隔离；
// 3. 主工作台 Token 域（/api/*）：主控面核心 API、通知中心、产物库、工作区、分享治理；
// 4. MCP 协议域（/mcp）：Streamable HTTP MCP 端点；
// 5. 前端 SPA 静态托管域（/）。
// 此分组与后续 chi/v5 物理子路由（r.Group / r.Route）保持 1:1 映射。
func (s *Server) registerRoutes() {
	s.registerPublicShareRoutes()
	s.registerWebhookRoutes()
	s.registerCoreAPIRoutes()
	s.registerMCPRoutes()
	s.registerWebUIRoutes()
}

func (s *Server) registerPublicShareRoutes() {
	s.mux.HandleFunc("GET /s/{code}", s.handlePublicSharePage)
	s.mux.HandleFunc("GET /s/{code}/", s.handlePublicSharePage)
	s.mux.HandleFunc("GET /api/share/{code}", s.handlePublicShareGet)
	s.mux.HandleFunc("POST /api/share/{code}/unlock", s.handlePublicShareUnlock)
	s.mux.HandleFunc("POST /api/share/{code}/vote", s.handlePublicShareVote)
	s.mux.HandleFunc("GET /api/share/{code}/media/{assetId}", s.handlePublicShareMedia)
	s.mux.HandleFunc("GET /api/share/{code}/media/{assetId}/{subpath...}", s.handlePublicShareMedia)
}

func (s *Server) registerWebhookRoutes() {
	// 通知中枢：独立只写 Inbound Webhook 接入端点。
	s.mux.HandleFunc("POST /api/webhooks/notify", s.handleInboundWebhookNotify)
	s.mux.HandleFunc("POST /api/webhooks/notify/{token}", s.handleInboundWebhookNotify)
	s.mux.HandleFunc("POST /api/webhooks/ntfy/{topic}", s.handleInboundWebhookNtfy)
}

func (s *Server) registerCoreAPIRoutes() {
	// 核心健康检查、审阅队列、事件流、模式与跨端用户偏好。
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
	s.mux.HandleFunc("GET /api/events", s.handleEvents)
	s.mux.HandleFunc("GET /api/mode", s.handleGetMode)
	s.mux.HandleFunc("PUT /api/mode", s.handleSetMode)
	s.mux.HandleFunc("GET /api/preferences", s.handleGetPreferences)
	s.mux.HandleFunc("PUT /api/preferences", s.handlePutPreferences)
	s.mux.HandleFunc("PATCH /api/preferences", s.handlePatchPreferences)

	s.registerNotificationAdminRoutes()
	s.registerArtifactAndAssetRoutes()
	s.registerWorkspaceAndTaskRoutes()
	s.registerDesktopAndShareAdminRoutes()
}

func (s *Server) registerNotificationAdminRoutes() {
	s.mux.HandleFunc("GET /api/notices", s.handleListNotices)
	s.mux.HandleFunc("POST /api/notices", s.handleCreateNotice)
	s.mux.HandleFunc("POST /api/notices/read-all", s.handleMarkAllNoticesRead)
	s.mux.HandleFunc("POST /api/notices/{id}/read", s.handleMarkNoticeRead)
	s.mux.HandleFunc("DELETE /api/notices/{id}", s.handleDeleteNotice)
	s.mux.HandleFunc("DELETE /api/notices", s.handleClearNotices)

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
}

func (s *Server) registerArtifactAndAssetRoutes() {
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
}

func (s *Server) registerWorkspaceAndTaskRoutes() {
	// FernFlow / Trellis 多仓工作区只读观测与增量同步接口（SQLite 投影）。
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

	// 外部只读任务源（GitLab / GitHub / Gitea 等）管理、连通测试与手动同步接口。
	s.mux.HandleFunc("GET /api/task-sources", s.handleListTaskSources)
	s.mux.HandleFunc("POST /api/task-sources", s.handleCreateTaskSource)
	s.mux.HandleFunc("PUT /api/task-sources/{id}", s.handleUpdateTaskSource)
	s.mux.HandleFunc("DELETE /api/task-sources/{id}", s.handleDeleteTaskSource)
	s.mux.HandleFunc("POST /api/task-sources/test", s.handleTestTaskSource)
	s.mux.HandleFunc("POST /api/task-sources/sync", s.handleSyncAllTaskSources)
	s.mux.HandleFunc("POST /api/task-sources/{id}/sync", s.handleSyncTaskSource)
	s.mux.HandleFunc("POST /api/task-sources/{id}/clean", s.handleCleanTaskSource)
}

func (s *Server) registerDesktopAndShareAdminRoutes() {
	// 桌面端自更新产物分发与多桌面端弹窗路由协调接口。
	s.mux.HandleFunc("GET /api/desktop/release", s.handleDesktopReleaseLatest)
	s.mux.HandleFunc("GET /api/desktop/release/download/{filename}", s.handleDesktopReleaseDownload)
	s.mux.HandleFunc("POST /api/desktop/devices/heartbeat", s.handleDesktopDeviceHeartbeat)
	s.mux.HandleFunc("GET /api/desktop/devices", s.handleListDesktopDevices)
	s.mux.HandleFunc("PUT /api/desktop/popup-routing", s.handleUpdateDesktopPopupRouting)

	// 可分享 Ask 投票与全形态只读分享链接、访问统计与安全治理（主 Token 鉴权）。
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
}

func (s *Server) registerMCPRoutes() {
	// Streamable HTTP MCP 端点（由 mcp.go 实现，后续迁至官方 go-sdk）。
	s.mux.HandleFunc("POST /mcp", s.handleMCPPost)
	s.mux.HandleFunc("GET /mcp", s.handleMCPGet)
}

func (s *Server) registerWebUIRoutes() {
	// 前端 SPA 静态托管。
	s.mux.HandleFunc("/", s.handleWebUI)
}
