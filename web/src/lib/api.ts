import { t } from '../i18n'
import { collectLightweightDeviceFingerprint } from './share'
import type {
  ArtifactEntry,
  ArtifactListResult,
  ArtifactSortOrder,
  AskDraft,
  AuditLogsResponse,
  AuthInitModeResponse,
  AuthStatusResponse,
  BuiltinTaskDetail,
  BuiltinTaskDoc,
  Candidate,
  CreateArtifactPayload,
  CreatedPersonalAccessToken,
  DeliveryPolicy,
  DesktopBackgroundMemoryMode,
  DesktopCLIInstallResult,
  DesktopClientEvent,
  DesktopLargeWindowTarget,
  DesktopMCPTestResult,
  DesktopMCPWriteResult,
  DesktopNoticeChannel,
  DesktopOnboardingStatus,
  DesktopPasswordLoginResult,
  DesktopPopupEvent,
  DesktopPopupMode,
  DesktopPopupPosition,
  DesktopPopupRoutingMode,
  DesktopPopupRoutingSnapshot,
  DesktopRemoteProbeResult,
  DesktopStatus,
  DesktopUpdateSource,
  DesktopWindowInterruptMode,
  DesktopWindowMotionStyle,
  DesktopWindowSplitPolicy,
  Feedback,
  HealthStatus,
  ImportUserRecord,
  ImportUsersResult,
  InboundWebhookFormat,
  InboundWebhookTokenView,
  InviteValidationResponse,
  Item,
  MediaAsset,
  MeProfileResponse,
  ModeConfig,
  Notice,
  NoticeLevel,
  NoticeListResult,
  NotificationConfigResponse,
  OutboundChannelType,
  OutboundChannelView,
  OutboundDeliveryResult,
  PersonalAccessToken,
  ServerEvent,
  ServerHello,
  StandaloneArtifact,
  SyncedUserPreferences,
  SyncProgressEvent,
  TaskLinksResult,
  TaskRef,
  TaskSourceCleanResult,
  TaskSourceListResponse,
  TaskSourceSummary,
  TaskSourceSyncResult,
  TaskSourceTestResult,
  TaskSourceUpsertPayload,
  TelemetryConfig,
  TelemetryEventsResponse,
  TelemetrySummaryResponse,
  ThemeName,
  UpdateArtifactPayload,
  UpdateWorkspaceMountsResponse,
  UploadedBlobMeta,
  UserInvite,
  UserPreferencesRecord,
  UserRole,
  UserSession,
  UserSummary,
  WindowsNotifyBridgeConfig,
  WindowsNotifyBridgeStatus,
  WindowsNotifyRecentRecord,
  WorkspaceDocResponse,
  WorkspaceMount,
  WorkspaceMountsResponse,
  WorkspaceOverview,
  WorkspaceRoadmap,
  WorkspaceSummary,
  WorkspaceSyncResult,
  WorkspaceTaskListResult,
  WorkspaceTelemetryEvent,
} from './types'

let cachedWebDeviceFP: string | null = null

function getCachedWebDeviceFP(): string {
  if (cachedWebDeviceFP !== null) {
    return cachedWebDeviceFP
  }
  if (typeof window === 'undefined') {
    return ''
  }
  try {
    cachedWebDeviceFP = collectLightweightDeviceFingerprint()
  } catch {
    cachedWebDeviceFP = ''
  }
  return cachedWebDeviceFP
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const deviceFP = getCachedWebDeviceFP()
  const resp = await fetch(url, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...(deviceFP ? { 'X-Askify-Device-FP': deviceFP } : {}),
      ...(init?.headers ?? {}),
    },
  })

  if (!resp.ok) {
    let message = `HTTP ${resp.status}`
    try {
      const payload = (await resp.json()) as { error?: string }
      if (payload.error) {
        message = payload.error
      }
    } catch {
      // ignore non-JSON error body
    }
    throw new Error(message)
  }

  return (await resp.json()) as T
}

export async function fetchHealth(): Promise<HealthStatus> {
  return requestJSON<HealthStatus>('/api/health')
}

export async function fetchItems(
  status: string = 'all',
  query?: string,
  host?: string,
): Promise<Item[]> {
  const params = new URLSearchParams()
  if (status) {
    params.set('status', status)
  }
  if (query?.trim()) {
    params.set('q', query.trim())
  }
  if (host?.trim()) {
    params.set('host', host.trim())
  }
  const data = await requestJSON<{ items: Item[] }>(`/api/items?${params.toString()}`)
  return data.items ?? []
}

export async function fetchItem(itemId: string): Promise<Item> {
  return requestJSON<Item>(`/api/items/${encodeURIComponent(itemId)}`)
}

export interface NoticeQueryParams {
  q?: string
  level?: NoticeLevel | ''
  source?: string
  project?: string
  unread?: boolean
  limit?: number
  offset?: number
}

export async function fetchNoticeList(params: NoticeQueryParams = {}): Promise<NoticeListResult> {
  const qs = new URLSearchParams()
  if (params.q?.trim()) {
    qs.set('q', params.q.trim())
  }
  if (params.level) {
    qs.set('level', params.level)
  }
  if (params.source?.trim()) {
    qs.set('source', params.source.trim())
  }
  if (params.project?.trim()) {
    qs.set('project', params.project.trim())
  }
  if (typeof params.unread === 'boolean') {
    qs.set('unread', params.unread ? 'true' : 'false')
  }
  if (params.limit && params.limit > 0) {
    qs.set('limit', String(params.limit))
  }
  if (params.offset && params.offset > 0) {
    qs.set('offset', String(params.offset))
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : ''
  const data = await requestJSON<NoticeListResult>(`/api/notices${suffix}`)
  return {
    notices: data.notices ?? [],
    total: data.total ?? 0,
    unread_count: data.unread_count ?? 0,
    count: data.count ?? 0,
    limit: data.limit ?? params.limit ?? 50,
    offset: data.offset ?? params.offset ?? 0,
  }
}

export async function markNoticeRead(
  id: string,
  read = true,
): Promise<{ notice: Notice; unread_count: number }> {
  return requestJSON<{ notice: Notice; unread_count: number }>(
    `/api/notices/${encodeURIComponent(id)}/read`,
    {
      method: 'POST',
      body: JSON.stringify({ read }),
    },
  )
}

export async function markAllNoticesRead(params?: {
  level?: NoticeLevel | ''
  source?: string
  project?: string
}): Promise<{ updated: number; unread_count: number }> {
  const payload: Record<string, string> = {}
  if (params?.level) payload.level = params.level
  if (params?.source?.trim()) payload.source = params.source.trim()
  if (params?.project?.trim()) payload.project = params.project.trim()
  return requestJSON<{ updated: number; unread_count: number }>('/api/notices/read-all', {
    method: 'POST',
    body: Object.keys(payload).length > 0 ? JSON.stringify(payload) : undefined,
  })
}

export async function deleteNotice(id: string): Promise<{ deleted: string; unread_count: number }> {
  return requestJSON<{ deleted: string; unread_count: number }>(
    `/api/notices/${encodeURIComponent(id)}`,
    {
      method: 'DELETE',
    },
  )
}

export async function clearNotices(
  readOnly = false,
): Promise<{ removed: number; read_only: boolean; unread_count: number }> {
  const qs = readOnly ? '?read_only=true' : ''
  return requestJSON<{ removed: number; read_only: boolean; unread_count: number }>(
    `/api/notices${qs}`,
    {
      method: 'DELETE',
    },
  )
}

export interface InboundTokenInput {
  name: string
  enabled?: boolean
  default_source?: string
  default_project?: string
  default_format?: InboundWebhookFormat
}

export interface OutboundChannelInput {
  id?: string
  name: string
  type: OutboundChannelType
  enabled?: boolean
  url: string
  secret?: string
  headers?: Record<string, string>
  events?: string[]
  levels?: NoticeLevel[]
  projects?: string[]
}

export async function fetchNotificationConfig(): Promise<NotificationConfigResponse> {
  return requestJSON<NotificationConfigResponse>('/api/notifications/config')
}

export async function updateDeliveryPolicy(
  deliveryPolicy: DeliveryPolicy,
): Promise<NotificationConfigResponse> {
  return requestJSON<NotificationConfigResponse>('/api/notifications/delivery', {
    method: 'PUT',
    body: JSON.stringify({ delivery_policy: deliveryPolicy }),
  })
}

export async function createInboundToken(input: InboundTokenInput): Promise<{
  token: InboundWebhookTokenView
  secret: string
  config: NotificationConfigResponse
}> {
  return requestJSON('/api/notifications/inbound', {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export async function updateInboundToken(
  id: string,
  input: InboundTokenInput,
): Promise<{ token: InboundWebhookTokenView; config: NotificationConfigResponse }> {
  return requestJSON(`/api/notifications/inbound/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(input),
  })
}

export async function rotateInboundToken(id: string): Promise<{
  token: InboundWebhookTokenView
  secret: string
  config: NotificationConfigResponse
}> {
  return requestJSON(`/api/notifications/inbound/${encodeURIComponent(id)}/rotate`, {
    method: 'POST',
  })
}

export async function deleteInboundToken(id: string): Promise<NotificationConfigResponse> {
  return requestJSON(`/api/notifications/inbound/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}

export async function createOutboundChannel(input: OutboundChannelInput): Promise<{
  channel: OutboundChannelView
  config: NotificationConfigResponse
}> {
  return requestJSON('/api/notifications/outbound', {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export async function updateOutboundChannel(
  id: string,
  input: OutboundChannelInput,
): Promise<{ channel: OutboundChannelView; config: NotificationConfigResponse }> {
  return requestJSON(`/api/notifications/outbound/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(input),
  })
}

export async function deleteOutboundChannel(id: string): Promise<NotificationConfigResponse> {
  return requestJSON(`/api/notifications/outbound/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}

export async function testOutboundChannel(
  input: OutboundChannelInput,
): Promise<OutboundDeliveryResult> {
  return requestJSON<OutboundDeliveryResult>('/api/notifications/outbound/test', {
    method: 'POST',
    body: JSON.stringify(input),
  })
}

export interface ArtifactQueryParams {
  kinds?: string[]
  sourceGroups?: string[]
  projects?: string[]
  tags?: string[]
  adopted?: string[]
  roadmaps?: string[]
  milestones?: string[]
  folder?: string
  folderExact?: boolean
  taskId?: string
  workspaceId?: string
  externalRef?: string
  query?: string
  since?: string
  until?: string
  pinnedOnly?: boolean
  finalOnly?: boolean
  dedup?: boolean
  sort?: ArtifactSortOrder
  limit?: number
  offset?: number
}

export async function fetchArtifacts(
  params: ArtifactQueryParams = {},
): Promise<ArtifactListResult> {
  const qs = new URLSearchParams()
  if (params.kinds && params.kinds.length > 0) {
    qs.set('kind', params.kinds.join(','))
  }
  if (params.sourceGroups && params.sourceGroups.length > 0) {
    qs.set('source_group', params.sourceGroups.join(','))
  }
  if (params.projects && params.projects.length > 0) {
    qs.set('project', params.projects.join(','))
  }
  if (params.tags && params.tags.length > 0) {
    qs.set('tag', params.tags.join(','))
  }
  if (params.adopted && params.adopted.length > 0) {
    qs.set('adopted', params.adopted.join(','))
  }
  if (params.roadmaps && params.roadmaps.length > 0) {
    qs.set('roadmap', params.roadmaps.join(','))
  }
  if (params.milestones && params.milestones.length > 0) {
    qs.set('milestone', params.milestones.join(','))
  }
  if (params.folder?.trim()) {
    qs.set('folder', params.folder.trim())
  }
  if (params.folderExact) {
    qs.set('folder_exact', '1')
  }
  if (params.taskId?.trim()) {
    qs.set('task_id', params.taskId.trim())
  }
  if (params.workspaceId?.trim()) {
    qs.set('workspace_id', params.workspaceId.trim())
  }
  if (params.externalRef?.trim()) {
    qs.set('external_ref', params.externalRef.trim())
  }
  if (params.query?.trim()) {
    qs.set('q', params.query.trim())
  }
  if (params.since?.trim()) {
    qs.set('since', params.since.trim())
  }
  if (params.until?.trim()) {
    qs.set('until', params.until.trim())
  }
  if (params.pinnedOnly) {
    qs.set('pinned', '1')
  }
  if (params.finalOnly) {
    qs.set('final', '1')
  }
  if (params.dedup !== undefined) {
    qs.set('dedup', params.dedup ? '1' : '0')
  }
  if (params.sort) {
    qs.set('sort', params.sort)
  }
  if (params.limit && params.limit > 0) {
    qs.set('limit', String(params.limit))
  }
  if (params.offset && params.offset > 0) {
    qs.set('offset', String(params.offset))
  }
  const suffix = qs.toString() ? `?${qs.toString()}` : ''
  const data = await requestJSON<ArtifactListResult>(`/api/artifacts${suffix}`)
  return {
    artifacts: data.artifacts ?? [],
    total: data.total ?? 0,
    dedup: data.dedup ?? true,
    facets: {
      total_all: data.facets?.total_all ?? 0,
      total_bytes: data.facets?.total_bytes ?? 0,
      by_kind: data.facets?.by_kind ?? {},
      by_source_group: data.facets?.by_source_group ?? {},
      by_adopted: data.facets?.by_adopted ?? {},
      projects: data.facets?.projects ?? [],
      tags: data.facets?.tags ?? [],
      roadmaps: data.facets?.roadmaps ?? [],
      milestones: data.facets?.milestones ?? [],
      folders: data.facets?.folders ?? [],
      unfiled_count: data.facets?.unfiled_count ?? 0,
      review_projects: data.facets?.review_projects ?? [],
    },
  }
}

export async function createArtifactFolder(path: string): Promise<{ path: string }> {
  return requestJSON<{ path: string }>('/api/artifact-folders', {
    method: 'POST',
    body: JSON.stringify({ path }),
  })
}

export async function renameArtifactFolder(
  from: string,
  to: string,
): Promise<{ from: string; to: string; moved_folders: number; moved_artifacts: number }> {
  return requestJSON<{ from: string; to: string; moved_folders: number; moved_artifacts: number }>(
    '/api/artifact-folders',
    {
      method: 'PATCH',
      body: JSON.stringify({ from, to }),
    },
  )
}

export async function deleteArtifactFolder(
  path: string,
): Promise<{ path: string; removed_folders: number; moved_artifacts: number }> {
  return requestJSON<{ path: string; removed_folders: number; moved_artifacts: number }>(
    `/api/artifact-folders?path=${encodeURIComponent(path)}`,
    {
      method: 'DELETE',
    },
  )
}

export async function updateItemTaskRef(
  itemId: string,
  payload: { task_ref?: TaskRef; task?: string; issue?: string; clear?: boolean },
): Promise<Item> {
  return requestJSON<Item>(`/api/items/${encodeURIComponent(itemId)}/task-ref`, {
    method: 'PATCH',
    body: JSON.stringify(payload),
  })
}

export async function fetchTaskLinks(params: {
  taskId?: string
  workspaceId?: string
  externalRef?: string
  url?: string
  kind?: string
}): Promise<TaskLinksResult> {
  const qs = new URLSearchParams()
  if (params.taskId?.trim()) {
    qs.set('task_id', params.taskId.trim())
  }
  if (params.workspaceId?.trim()) {
    qs.set('workspace_id', params.workspaceId.trim())
  }
  if (params.externalRef?.trim()) {
    qs.set('external_ref', params.externalRef.trim())
  }
  if (params.url?.trim()) {
    qs.set('url', params.url.trim())
  }
  if (params.kind?.trim()) {
    qs.set('kind', params.kind.trim())
  }
  const data = await requestJSON<TaskLinksResult>(`/api/tasks/links?${qs.toString()}`)
  return {
    task_ref: data.task_ref,
    items: data.items ?? [],
    artifacts: data.artifacts ?? [],
  }
}

export async function fetchArtifact(id: string, dedup = true): Promise<ArtifactEntry> {
  const qs = dedup ? '' : '?dedup=0'
  return requestJSON<ArtifactEntry>(`/api/artifacts/${encodeURIComponent(id)}${qs}`)
}

export async function createArtifact(payload: CreateArtifactPayload): Promise<StandaloneArtifact> {
  return requestJSON<StandaloneArtifact>('/api/artifacts', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function updateArtifact(
  id: string,
  patch: UpdateArtifactPayload,
): Promise<StandaloneArtifact> {
  return requestJSON<StandaloneArtifact>(`/api/artifacts/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(patch),
  })
}

export async function replaceArtifactContent(
  id: string,
  payload: import('./types').ReplaceArtifactContentPayload,
): Promise<StandaloneArtifact> {
  return requestJSON<StandaloneArtifact>(`/api/artifacts/${encodeURIComponent(id)}/content`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
}

export async function deleteArtifact(id: string): Promise<void> {
  await requestJSON<{ deleted: boolean }>(`/api/artifacts/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}

export async function snapshotArtifact(id: string): Promise<StandaloneArtifact> {
  return requestJSON<StandaloneArtifact>(`/api/artifacts/${encodeURIComponent(id)}/snapshot`, {
    method: 'POST',
  })
}

export async function fetchDesktopOnboardingStatus(): Promise<DesktopOnboardingStatus | null> {
  try {
    const resp = await fetch('/_desktop/api/onboarding/status', {
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    if (!resp.ok) {
      return null
    }
    const contentType = (resp.headers.get('content-type') ?? '').toLowerCase()
    if (!contentType.includes('application/json')) {
      return null
    }
    return (await resp.json()) as DesktopOnboardingStatus
  } catch {
    return null
  }
}

export async function writeDesktopMCPConfig(
  client: 'claude_desktop' | 'cursor' | 'claude_code' | 'codex',
  transport?: 'http' | 'stdio',
): Promise<DesktopMCPWriteResult> {
  return requestJSON<DesktopMCPWriteResult>('/_desktop/api/onboarding/mcp-write', {
    method: 'POST',
    body: JSON.stringify({ client, ...(transport ? { transport } : {}) }),
  })
}

export async function testDesktopMCPConnection(): Promise<DesktopMCPTestResult> {
  const resp = await fetch('/_desktop/api/onboarding/mcp-test', {
    method: 'POST',
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      'Content-Type': 'application/json',
    },
    body: '{}',
  })
  return (await resp.json()) as DesktopMCPTestResult
}

export async function installDesktopCLI(): Promise<DesktopCLIInstallResult> {
  const resp = await fetch('/_desktop/api/onboarding/install-cli', {
    method: 'POST',
    credentials: 'same-origin',
    headers: {
      Accept: 'application/json',
      'Content-Type': 'application/json',
    },
    body: '{}',
  })
  return (await resp.json()) as DesktopCLIInstallResult
}

export async function testWebMCPConnection(): Promise<DesktopMCPTestResult> {
  const origin =
    typeof window !== 'undefined' && window.location?.origin
      ? window.location.origin
      : 'http://127.0.0.1:8787'
  const mcpURL = `${origin.replace(/\/$/, '')}/mcp`
  const started = performance.now()
  const callRPC = async (payload: Record<string, unknown>) => {
    const resp = await fetch('/mcp', {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json, text/event-stream',
      },
      body: JSON.stringify(payload),
    })
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status}`)
    }
    return (await resp.json()) as {
      result?: { protocolVersion?: string; tools?: unknown[] }
      error?: { message?: string }
    }
  }
  try {
    const init = await callRPC({
      jsonrpc: '2.0',
      id: 1,
      method: 'initialize',
      params: {
        protocolVersion: '2025-03-26',
        capabilities: {},
        clientInfo: { name: 'askify-web-onboarding', version: '0.4.0' },
      },
    })
    if (init.error) {
      throw new Error(init.error.message || 'initialize failed')
    }
    const list = await callRPC({
      jsonrpc: '2.0',
      id: 2,
      method: 'tools/list',
      params: {},
    })
    if (list.error) {
      throw new Error(list.error.message || 'tools/list failed')
    }
    return {
      ok: true,
      server_url: origin,
      mcp_url: mcpURL,
      latency_ms: Math.max(1, Math.round(performance.now() - started)),
      tool_count: Array.isArray(list.result?.tools) ? list.result.tools.length : 0,
      protocol_version: init.result?.protocolVersion,
    }
  } catch (err: unknown) {
    return {
      ok: false,
      server_url: origin,
      mcp_url: mcpURL,
      latency_ms: Math.max(1, Math.round(performance.now() - started)),
      error: err instanceof Error ? err.message : String(err),
    }
  }
}

export async function fetchDesktopStatus(): Promise<DesktopStatus | null> {
  try {
    const resp = await fetch('/_desktop/api/status', {
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    if (!resp.ok) {
      return null
    }
    const contentType = (resp.headers.get('content-type') ?? '').toLowerCase()
    if (!contentType.includes('application/json')) {
      return null
    }
    return (await resp.json()) as DesktopStatus
  } catch {
    return null
  }
}

export async function fetchDesktopPopupEvent(): Promise<DesktopPopupEvent | null> {
  try {
    const resp = await fetch('/_desktop/api/popup-event', {
      credentials: 'same-origin',
      headers: { Accept: 'application/json' },
    })
    if (!resp.ok) {
      return null
    }
    return (await resp.json()) as DesktopPopupEvent
  } catch {
    return null
  }
}

export async function updateDesktopPrefs(patch: {
  notify_enabled?: boolean
  notice_channel?: DesktopNoticeChannel
  close_to_tray?: boolean
  popup_mode?: DesktopPopupMode
  ask_popup_position?: DesktopPopupPosition
  notify_popup_position?: DesktopPopupPosition
  large_window_target?: DesktopLargeWindowTarget
  window_split_policy?: DesktopWindowSplitPolicy
  window_interrupt_mode?: DesktopWindowInterruptMode
  window_motion_style?: DesktopWindowMotionStyle
  cache_max_mb?: number
  theme?: ThemeName
  background_memory_mode?: DesktopBackgroundMemoryMode
  idle_release_minutes?: number
  popup_idle_release?: boolean
  update_source?: DesktopUpdateSource
}): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/prefs', {
    method: 'POST',
    body: JSON.stringify(patch),
  })
}

/**
 * 请求桌面壳使用操作系统默认浏览器打开外部 http/https 链接（规避 WKWebView / WebView2 拦截 target="_blank"）。
 */
export async function openDesktopExternalURL(url: string): Promise<boolean> {
  try {
    const resp = await fetch('/_desktop/api/open-url', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ url }),
    })
    return resp.ok
  } catch {
    return false
  }
}

/**
 * 通知桌面壳主窗前端已完成首帧绘制，可立即 Show() 窗口以消除打开瞬间白屏。
 */
export async function notifyDesktopMainReady(): Promise<void> {
  try {
    await fetch('/_desktop/api/main/ready', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({}),
    })
  } catch {
    // ignore non-desktop or legacy desktop shell
  }
}

/**
 * 手动请求桌面壳释放闲置/后台 WebView 内存并归还 Go 运行时空闲内存。
 */
export async function releaseDesktopMemory(
  target: 'all' | 'main' | 'popup' = 'popup',
): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/memory/release', {
    method: 'POST',
    body: JSON.stringify({ target }),
  })
}

/**
 * 开启或关闭当前桌面端的本机勿扰模式（durationMinutes=0 表示持续勿扰直至手动关闭）。
 */
export async function setDesktopDND(enabled: boolean, durationMinutes = 0): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/dnd', {
    method: 'POST',
    body: JSON.stringify({ enabled, duration_minutes: durationMinutes }),
  })
}

/**
 * 更新远端中心服务端的多桌面端弹窗路由策略（支持一键本机接管、自动跟随或全局静音）。
 */
export async function updateDesktopPopupRouting(payload: {
  mode?: DesktopPopupRoutingMode
  active_device_id?: string
  active_device_name?: string
  claim_self?: boolean
}): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/popup-routing', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

/**
 * 主动触发一次桌面端心跳上报并刷新最新在线桌面端列表。
 */
export async function refreshDesktopHeartbeat(): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/heartbeat', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

/**
 * 订阅桌面本地回环网关 SSE 控制通道（/_desktop/api/events），
 * 接收 desktop.focus_item / desktop.navigate_tab 等软导航事件，彻底免除点击通知时的整页白屏重载。
 */
export function subscribeDesktopEvents(onEvent: (ev: DesktopClientEvent) => void): () => void {
  let closed = false
  let es: EventSource | null = null
  let retryTimer: number | null = null

  const clearRetry = () => {
    if (retryTimer !== null) {
      window.clearTimeout(retryTimer)
      retryTimer = null
    }
  }

  const connect = () => {
    if (closed || typeof EventSource === 'undefined') {
      return
    }
    clearRetry()
    const current = new EventSource('/_desktop/api/events', { withCredentials: true })
    es = current

    const handleDesktop = (raw: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(raw.data) as DesktopClientEvent
        onEvent(parsed)
      } catch {
        // ignore malformed frame
      }
    }
    current.addEventListener('desktop', handleDesktop as EventListener)
    current.onerror = () => {
      if (closed || es !== current) {
        return
      }
      if (current.readyState === EventSource.CLOSED) {
        current.close()
        clearRetry()
        retryTimer = window.setTimeout(connect, 2500)
      }
    }
  }

  connect()
  return () => {
    closed = true
    clearRetry()
    if (es) {
      es.close()
      es = null
    }
  }
}

/**
 * 在已知运行于桌面壳网关环境下，静默同步当前有效皮肤给桌面壳（用于原生窗体底色防白屏）。
 * 若对接旧版桌面壳或网络异常则静默忽略，绝不影响前端正常交互。
 */
export async function syncDesktopThemeBestEffort(theme: ThemeName): Promise<void> {
  try {
    await fetch('/_desktop/api/prefs', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ theme }),
    })
  } catch {
    // ignore non-desktop or legacy desktop shell
  }
}

export async function connectDesktop(payload: {
  mode: 'remote' | 'local'
  server?: string
  token?: string
  save?: boolean
}): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/connect', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function switchDesktopProfile(name: string): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/profiles/switch', {
    method: 'POST',
    body: JSON.stringify({ name }),
  })
}

export async function upsertDesktopProfile(payload: {
  name: string
  label?: string
  server: string
  token?: string
  activate?: boolean
}): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/profiles/upsert', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function deleteDesktopProfile(name: string): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/profiles/delete', {
    method: 'POST',
    body: JSON.stringify({ name }),
  })
}

export async function clearDesktopCache(): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/cache/clear', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function triggerDesktopTestPopup(
  kind?: 'ask' | 'notify' | 'toast',
): Promise<DesktopPopupEvent> {
  return requestJSON<DesktopPopupEvent>('/_desktop/api/test-popup', {
    method: 'POST',
    body: JSON.stringify(kind ? { kind } : {}),
  })
}

export async function openDesktopMainWindow(
  itemId?: string,
  target?: 'desktop' | 'browser',
): Promise<void> {
  const payload: { item_id?: string; target?: 'desktop' | 'browser' } = {}
  if (itemId) {
    payload.item_id = itemId
  }
  if (target) {
    payload.target = target
  }
  await requestJSON<{ ok: boolean }>('/_desktop/api/open-main', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function dismissDesktopPopup(): Promise<void> {
  await requestJSON<{ ok: boolean }>('/_desktop/api/dismiss-popup', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function openDesktopItemPopup(
  item: Pick<Item, 'id' | 'title' | 'project' | 'kind' | 'priority'>,
): Promise<boolean> {
  try {
    const resp = await fetch('/_desktop/api/open-popup', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        item_id: item.id,
        title: item.title,
        project: item.project,
        item_kind: item.kind,
        priority: item.priority,
      }),
    })
    if (!resp.ok) {
      return false
    }
    // 严格校验桌面本地网关返回的 JSON，避免旧版桌面壳将未知 /_desktop/api/open-popup
    // 穿透至远端 SPA fallback 返回 200 text/html 造成“静默无反应”假象。
    const ct = (resp.headers.get('content-type') ?? '').toLowerCase()
    return ct.includes('application/json')
  } catch {
    return false
  }
}

export async function notifyDesktopPopupReady(
  id?: string,
  size?: { width?: number; height?: number },
): Promise<void> {
  try {
    const body: Record<string, unknown> = {}
    if (id) {
      body.id = id
    }
    if (size?.width && size.width > 0) {
      body.width = Math.round(size.width)
    }
    if (size?.height && size.height > 0) {
      body.height = Math.round(size.height)
    }
    await fetch('/_desktop/api/popup/ready', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    })
  } catch {
    // 旧版桌面壳不支持 /popup/ready 时静默忽略，由宿主兜底显现
  }
}

export async function startDesktopPopupDrag(): Promise<void> {
  try {
    await fetch('/_desktop/api/popup/drag', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({}),
    })
  } catch {
    // 非桌面环境或旧版桌面壳静默忽略
  }
}

export type DesktopMainWindowResizeAction =
  | 'resize:n-resize'
  | 'resize:ne-resize'
  | 'resize:e-resize'
  | 'resize:se-resize'
  | 'resize:s-resize'
  | 'resize:sw-resize'
  | 'resize:w-resize'
  | 'resize:nw-resize'

export type DesktopMainWindowAction =
  | 'minimise'
  | 'toggle_maximise'
  | 'close'
  | 'drag'
  | 'reload'
  | 'rebuild'
  | DesktopMainWindowResizeAction

/**
 * 触发桌面主窗原生动作（最小化/最大化切换/关闭/无边框拖动/刷新/强制重建），
 * 非桌面壳或旧版桌面壳静默返回 false。
 */
export async function triggerDesktopMainWindowAction(
  action: DesktopMainWindowAction,
): Promise<boolean> {
  try {
    const resp = await fetch('/_desktop/api/main/window', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action }),
    })
    if (!resp.ok) {
      return false
    }
    const ct = (resp.headers.get('content-type') ?? '').toLowerCase()
    return ct.includes('application/json')
  } catch {
    return false
  }
}

export async function checkDesktopUpdate(): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/update/check', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function applyDesktopUpdate(): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/update/apply', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function setDesktopAutoStart(enabled: boolean): Promise<DesktopStatus> {
  return requestJSON<DesktopStatus>('/_desktop/api/autostart', {
    method: 'POST',
    body: JSON.stringify({ enabled }),
  })
}

export async function fetchWindowsNotifyStatus(): Promise<WindowsNotifyBridgeStatus | null> {
  try {
    const resp = await fetch('/_desktop/api/windows-notify', {
      cache: 'no-store',
      headers: { Accept: 'application/json' },
    })
    if (!resp.ok) {
      return null
    }
    return (await resp.json()) as WindowsNotifyBridgeStatus
  } catch {
    return null
  }
}

export async function updateWindowsNotifyConfig(
  cfg: WindowsNotifyBridgeConfig,
): Promise<WindowsNotifyBridgeStatus> {
  return requestJSON<WindowsNotifyBridgeStatus>('/_desktop/api/windows-notify/config', {
    method: 'PUT',
    body: JSON.stringify(cfg),
  })
}

export async function requestWindowsNotifyAccess(): Promise<
  WindowsNotifyBridgeStatus & { error?: string }
> {
  return requestJSON<WindowsNotifyBridgeStatus & { error?: string }>(
    '/_desktop/api/windows-notify/request-access',
    {
      method: 'POST',
      body: JSON.stringify({}),
    },
  )
}

export async function registerWindowsNotifyPackage(): Promise<{
  ok: boolean
  restart_required?: boolean
  need_developer_mode?: boolean
  package_full_name?: string
  error?: string
  status: WindowsNotifyBridgeStatus
}> {
  return requestJSON('/_desktop/api/windows-notify/register-package', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function unregisterWindowsNotifyPackage(): Promise<{
  ok: boolean
  restart_required?: boolean
  status: WindowsNotifyBridgeStatus
}> {
  return requestJSON('/_desktop/api/windows-notify/unregister-package', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function openWindowsNotifySettings(
  target: 'notifications' | 'developers' = 'notifications',
): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>('/_desktop/api/windows-notify/open-settings', {
    method: 'POST',
    body: JSON.stringify({ target }),
  })
}

export async function activateWindowsNotifyApp(
  appId?: string,
  appName?: string,
): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>('/_desktop/api/windows-notify/activate', {
    method: 'POST',
    body: JSON.stringify({ app_id: appId ?? '', app_name: appName ?? '' }),
  })
}

export async function restartDesktopApp(): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>('/_desktop/api/restart', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function testWindowsNotifyCapture(payload: {
  app_name: string
  title: string
  body?: string
}): Promise<{ record: WindowsNotifyRecentRecord; status: WindowsNotifyBridgeStatus }> {
  return requestJSON<{ record: WindowsNotifyRecentRecord; status: WindowsNotifyBridgeStatus }>(
    '/_desktop/api/windows-notify/test',
    {
      method: 'POST',
      body: JSON.stringify(payload),
    },
  )
}

export async function fetchMode(): Promise<ModeConfig> {
  return requestJSON<ModeConfig>('/api/mode')
}

export async function updateMode(mode: ModeConfig): Promise<ModeConfig> {
  return requestJSON<ModeConfig>('/api/mode', {
    method: 'PUT',
    body: JSON.stringify(mode),
  })
}

export async function fetchUserPreferences(): Promise<UserPreferencesRecord> {
  return requestJSON<UserPreferencesRecord>('/api/preferences')
}

export async function replaceUserPreferences(
  preferences: SyncedUserPreferences,
): Promise<UserPreferencesRecord> {
  return requestJSON<UserPreferencesRecord>('/api/preferences', {
    method: 'PUT',
    body: JSON.stringify({ preferences }),
  })
}

export async function patchUserPreferences(
  preferences: SyncedUserPreferences,
): Promise<UserPreferencesRecord> {
  return requestJSON<UserPreferencesRecord>('/api/preferences', {
    method: 'PATCH',
    body: JSON.stringify({ preferences }),
  })
}

export async function submitFeedback(itemId: string, feedback: Feedback): Promise<Item> {
  return requestJSON<Item>(`/api/items/${encodeURIComponent(itemId)}/feedback`, {
    method: 'POST',
    body: JSON.stringify(feedback),
  })
}

export async function pauseItemTimeout(itemId: string): Promise<Item> {
  return requestJSON<Item>(`/api/items/${encodeURIComponent(itemId)}/pause-timeout`, {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function saveItemDraft(itemId: string, draft: AskDraft): Promise<Item> {
  return requestJSON<Item>(`/api/items/${encodeURIComponent(itemId)}/draft`, {
    method: 'PUT',
    body: JSON.stringify(draft),
  })
}

export async function fetchWorkspaces(): Promise<WorkspaceSummary[]> {
  const data = await requestJSON<{ workspaces: WorkspaceSummary[] }>('/api/workspaces')
  return data.workspaces ?? []
}

export async function fetchWorkspaceMounts(): Promise<WorkspaceMountsResponse> {
  return requestJSON<WorkspaceMountsResponse>('/api/workspaces/mounts')
}

export async function updateWorkspaceMounts(
  mounts: WorkspaceMount[],
): Promise<UpdateWorkspaceMountsResponse> {
  return requestJSON<UpdateWorkspaceMountsResponse>('/api/workspaces/mounts', {
    method: 'PUT',
    body: JSON.stringify({ mounts }),
  })
}

export async function deleteObservedWorkspace(workspaceId: string): Promise<{
  deleted: boolean
  id: string
  workspaces: WorkspaceSummary[]
}> {
  return requestJSON<{
    deleted: boolean
    id: string
    workspaces: WorkspaceSummary[]
  }>(`/api/workspaces/${encodeURIComponent(workspaceId)}`, {
    method: 'DELETE',
  })
}

export interface WorkspaceSyncOptions {
  scope?: 'all' | 'local' | 'external'
  source_id?: string
  external_id?: string
  rel_dir?: string
  full?: boolean
  since?: string
  lookback_days?: number
}

export async function triggerWorkspaceSync(opts?: WorkspaceSyncOptions): Promise<{
  mode: string
  scope?: string
  source_id?: string
  external_id?: string
  full?: boolean
  since?: string
  result: WorkspaceSyncResult
  workspaces?: WorkspaceSummary[]
  edge_notified?: boolean
  edge_count?: number
}> {
  return requestJSON<{
    mode: string
    scope?: string
    source_id?: string
    external_id?: string
    full?: boolean
    since?: string
    result: WorkspaceSyncResult
    workspaces?: WorkspaceSummary[]
    edge_notified?: boolean
    edge_count?: number
  }>('/api/workspaces/sync', {
    method: 'POST',
    body: JSON.stringify(opts ?? {}),
  })
}

export async function fetchWorkspaceSyncProgress(): Promise<{
  items: SyncProgressEvent[]
  edge_hosts: string[]
}> {
  const data = await requestJSON<{
    items?: SyncProgressEvent[]
    edge_hosts?: string[]
  }>('/api/workspaces/sync/progress')
  return {
    items: data.items ?? [],
    edge_hosts: data.edge_hosts ?? [],
  }
}

export async function fetchWorkspaceOverview(
  workspaceId: string,
  days = 90,
): Promise<WorkspaceOverview> {
  const params = new URLSearchParams({ days: String(days) })
  return requestJSON<WorkspaceOverview>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/overview?${params.toString()}`,
  )
}

export async function fetchWorkspaceTasks(
  workspaceId: string,
  opts: {
    archived?: boolean
    month?: string
    status?: string
    statuses?: string[]
    sources?: string[]
    priorities?: string[]
    labels?: string[]
    assignees?: string[]
    repos?: string[]
    milestones?: string[]
    timeField?: string
    since?: string
    until?: string
    sort?: string
    query?: string
    limit?: number
    offset?: number
  } = {},
): Promise<WorkspaceTaskListResult> {
  const params = new URLSearchParams()
  if (opts.archived !== undefined) {
    params.set('archived', opts.archived ? '1' : '0')
  }
  if (opts.month && opts.month !== 'all') {
    params.set('month', opts.month)
  }
  if (opts.status && opts.status !== 'all') {
    params.set('status', opts.status)
  }
  if (opts.statuses && opts.statuses.length > 0) {
    params.set('statuses', opts.statuses.join(','))
  }
  if (opts.sources && opts.sources.length > 0) {
    params.set('sources', opts.sources.join(','))
  }
  if (opts.priorities && opts.priorities.length > 0) {
    params.set('priorities', opts.priorities.join(','))
  }
  if (opts.labels && opts.labels.length > 0) {
    params.set('labels', opts.labels.join(','))
  }
  if (opts.assignees && opts.assignees.length > 0) {
    params.set('assignees', opts.assignees.join(','))
  }
  if (opts.repos && opts.repos.length > 0) {
    params.set('repos', opts.repos.join(','))
  }
  if (opts.milestones && opts.milestones.length > 0) {
    params.set('milestones', opts.milestones.join(','))
  }
  if (opts.timeField && opts.timeField !== 'updated_at') {
    params.set('time_field', opts.timeField)
  }
  if (opts.since?.trim()) {
    params.set('since', opts.since.trim())
  }
  if (opts.until?.trim()) {
    params.set('until', opts.until.trim())
  }
  if (opts.sort && opts.sort !== 'default') {
    params.set('sort', opts.sort)
  }
  if (opts.query?.trim()) {
    params.set('q', opts.query.trim())
  }
  if (opts.limit) {
    params.set('limit', String(opts.limit))
  }
  if (opts.offset) {
    params.set('offset', String(opts.offset))
  }
  const data = await requestJSON<WorkspaceTaskListResult>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/tasks?${params.toString()}`,
  )
  return {
    tasks: data.tasks ?? [],
    months: data.months ?? [],
    total: data.total ?? 0,
    count: data.count ?? 0,
  }
}

export async function fetchWorkspaceEvents(
  workspaceId: string,
  opts: {
    days?: number
    action?: string
    onlyFail?: boolean
    query?: string
    limit?: number
    offset?: number
  } = {},
): Promise<{ events: WorkspaceTelemetryEvent[]; total: number }> {
  const params = new URLSearchParams()
  if (opts.days !== undefined) {
    params.set('days', String(opts.days))
  }
  if (opts.action?.trim()) {
    params.set('action', opts.action.trim())
  }
  if (opts.onlyFail) {
    params.set('only_fail', '1')
  }
  if (opts.query?.trim()) {
    params.set('q', opts.query.trim())
  }
  if (opts.limit) {
    params.set('limit', String(opts.limit))
  }
  if (opts.offset && opts.offset > 0) {
    params.set('offset', String(opts.offset))
  }
  const data = await requestJSON<{ events: WorkspaceTelemetryEvent[]; total: number }>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/events?${params.toString()}`,
  )
  return { events: data.events ?? [], total: data.total ?? 0 }
}

export async function fetchWorkspaceRoadmaps(workspaceId: string): Promise<WorkspaceRoadmap[]> {
  const data = await requestJSON<{ roadmaps?: WorkspaceRoadmap[] }>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/roadmaps`,
  )
  return data.roadmaps ?? []
}

export async function fetchWorkspaceDoc(
  workspaceId: string,
  kind: 'task' | 'spec' | 'roadmap',
  relPath: string,
): Promise<WorkspaceDocResponse> {
  const params = new URLSearchParams({ kind, path: relPath })
  return requestJSON<WorkspaceDocResponse>(
    `/api/workspaces/${encodeURIComponent(workspaceId)}/doc?${params.toString()}`,
  )
}

// ---------------------------------------------------------------------------
// 内置原生可写任务 / 路线图 / 里程碑 / 多文档 API
// ---------------------------------------------------------------------------

export async function createBuiltinWorkspace(payload: {
  id: string
  name?: string
  description?: string
}): Promise<WorkspaceSummary> {
  const data = await requestJSON<{ workspace: WorkspaceSummary }>('/api/builtin/workspaces', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
  return data.workspace
}

export async function updateBuiltinWorkspace(
  workspaceId: string,
  payload: { name?: string; description?: string },
): Promise<WorkspaceSummary> {
  const data = await requestJSON<{ workspace: WorkspaceSummary }>(
    `/api/builtin/workspaces/${encodeURIComponent(workspaceId)}`,
    {
      method: 'PATCH',
      body: JSON.stringify(payload),
    },
  )
  return data.workspace
}

export async function deleteBuiltinWorkspace(workspaceId: string): Promise<void> {
  await requestJSON(`/api/builtin/workspaces/${encodeURIComponent(workspaceId)}`, {
    method: 'DELETE',
  })
}

export async function createBuiltinRoadmap(
  workspaceId: string,
  payload: {
    id: string
    title: string
    description?: string
    naming?: string
    checkpoint_policy?: string
    doc_markdown?: string
  },
): Promise<WorkspaceRoadmap> {
  const data = await requestJSON<{ roadmap: WorkspaceRoadmap }>(
    `/api/builtin/workspaces/${encodeURIComponent(workspaceId)}/roadmaps`,
    {
      method: 'POST',
      body: JSON.stringify(payload),
    },
  )
  return data.roadmap
}

export async function createBuiltinMilestone(
  workspaceId: string,
  roadmapId: string,
  payload: {
    id: string
    title: string
    target_version?: string
    due_date?: string
    description?: string
    acceptance?: string
    status?: string
    checkpoint?: string
    is_baseline?: boolean
  },
): Promise<WorkspaceRoadmap> {
  const data = await requestJSON<{ roadmap: WorkspaceRoadmap }>(
    `/api/builtin/workspaces/${encodeURIComponent(workspaceId)}/roadmaps/${encodeURIComponent(roadmapId)}/milestones`,
    {
      method: 'POST',
      body: JSON.stringify(payload),
    },
  )
  return data.roadmap
}

export async function createBuiltinTask(
  workspaceId: string,
  payload: {
    title: string
    description?: string
    status?: string
    priority?: string
    roadmap?: string
    milestone?: string
    parent?: string
    depends_on?: string[]
    checkpoint?: string
    labels?: string[]
    assignee?: string
    auto_create_workspace?: boolean
    docs?: Array<{ path: string; title?: string; content: string }>
  },
): Promise<BuiltinTaskDetail> {
  return requestJSON<BuiltinTaskDetail>(
    `/api/builtin/workspaces/${encodeURIComponent(workspaceId)}/tasks`,
    {
      method: 'POST',
      body: JSON.stringify(payload),
    },
  )
}

export async function updateBuiltinTask(
  taskId: string,
  payload: {
    title?: string
    description?: string
    status?: string
    priority?: string
    roadmap?: string
    milestone?: string
    checkpoint?: string
    labels?: string[]
    assignee?: string
    archived?: boolean
  },
): Promise<BuiltinTaskDetail> {
  return requestJSON<BuiltinTaskDetail>(`/api/builtin/tasks/${encodeURIComponent(taskId)}`, {
    method: 'PATCH',
    body: JSON.stringify(payload),
  })
}

export async function deleteBuiltinTask(taskId: string): Promise<void> {
  await requestJSON(`/api/builtin/tasks/${encodeURIComponent(taskId)}`, {
    method: 'DELETE',
  })
}

export async function listBuiltinTaskDocs(taskId: string): Promise<BuiltinTaskDoc[]> {
  const data = await requestJSON<{ docs?: BuiltinTaskDoc[] }>(
    `/api/builtin/tasks/${encodeURIComponent(taskId)}/docs`,
  )
  return data.docs ?? []
}

export async function putBuiltinTaskDoc(
  taskId: string,
  docPath: string,
  payload: { title?: string; content: string },
): Promise<BuiltinTaskDoc> {
  const data = await requestJSON<{ doc: BuiltinTaskDoc }>(
    `/api/builtin/tasks/${encodeURIComponent(taskId)}/docs/${docPath
      .split('/')
      .map((s) => encodeURIComponent(s))
      .join('/')}`,
    {
      method: 'PUT',
      body: JSON.stringify(payload),
    },
  )
  return data.doc
}

export async function deleteBuiltinTaskDoc(taskId: string, docPath: string): Promise<void> {
  await requestJSON(
    `/api/builtin/tasks/${encodeURIComponent(taskId)}/docs/${docPath
      .split('/')
      .map((s) => encodeURIComponent(s))
      .join('/')}`,
    {
      method: 'DELETE',
    },
  )
}

export async function fetchTaskSources(): Promise<TaskSourceListResponse> {
  const data = await requestJSON<TaskSourceListResponse>('/api/task-sources')
  return {
    sources: data.sources ?? [],
    supported_kinds: data.supported_kinds ?? [],
    default_mapping: data.default_mapping ?? {},
    configured: Boolean(data.configured),
  }
}

export async function createTaskSource(
  payload: TaskSourceUpsertPayload,
): Promise<TaskSourceSummary> {
  return requestJSON<TaskSourceSummary>('/api/task-sources', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function updateTaskSource(
  id: string,
  payload: TaskSourceUpsertPayload,
): Promise<TaskSourceSummary> {
  return requestJSON<TaskSourceSummary>(`/api/task-sources/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
}

export async function deleteTaskSource(id: string): Promise<void> {
  await requestJSON<{ deleted: boolean }>(`/api/task-sources/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
}

export async function testTaskSource(
  payload: TaskSourceUpsertPayload,
): Promise<TaskSourceTestResult> {
  return requestJSON<TaskSourceTestResult>('/api/task-sources/test', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function syncTaskSource(
  id: string,
  full = false,
  opts?: { since?: string; lookback_days?: number },
): Promise<TaskSourceSyncResult> {
  const params = new URLSearchParams()
  if (full) {
    params.set('full', '1')
  }
  if (opts?.since) {
    params.set('since', opts.since)
  }
  if (opts?.lookback_days && opts.lookback_days > 0) {
    params.set('lookback_days', String(opts.lookback_days))
  }
  const qs = params.toString() ? `?${params.toString()}` : ''
  return requestJSON<TaskSourceSyncResult>(
    `/api/task-sources/${encodeURIComponent(id)}/sync${qs}`,
    {
      method: 'POST',
      body: JSON.stringify({}),
    },
  )
}

export async function cleanTaskSource(
  id: string,
  opts: {
    mode: 'prune_closed' | 'clear_all'
    older_than_days?: number
    resync?: boolean
  },
): Promise<TaskSourceCleanResult> {
  return requestJSON<TaskSourceCleanResult>(`/api/task-sources/${encodeURIComponent(id)}/clean`, {
    method: 'POST',
    body: JSON.stringify(opts),
  })
}

export async function fetchAssetText(url: string): Promise<string> {
  const resp = await fetch(url, { credentials: 'same-origin' })
  if (!resp.ok) {
    throw new Error(t('api.loadTextAssetFailed', { status: resp.status }))
  }
  return resp.text()
}

/**
 * 上传用户选择的单文件（如自定义提示音效 MP3/WAV/OGG）到中心控制面 BlobStore（Local 或 RustFS S3）。
 */
export async function uploadBlobFile(file: File): Promise<UploadedBlobMeta> {
  const params = new URLSearchParams({
    kind: 'file',
    filename: file.name || 'sound.audio',
  })
  const resp = await fetch(`/api/blobs?${params.toString()}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: {
      'Content-Type': file.type || 'application/octet-stream',
    },
    body: file,
  })
  if (!resp.ok) {
    let message = t('api.uploadFailed', { status: resp.status })
    try {
      const payload = (await resp.json()) as { error?: string }
      if (payload.error) {
        message = payload.error
      }
    } catch {
      // ignore non-json error
    }
    throw new Error(message)
  }
  return (await resp.json()) as UploadedBlobMeta
}

function buildBlobPreviewUrl(rawRef: string): string {
  const trimmed = rawRef.trim()
  if (!trimmed) {
    return ''
  }
  const slashIdx = trimmed.indexOf('/')
  if (slashIdx > 0) {
    const id = trimmed.slice(0, slashIdx)
    const sub = trimmed
      .slice(slashIdx + 1)
      .split('/')
      .filter(Boolean)
      .map(encodeURIComponent)
      .join('/')
    if (sub) {
      return `/api/blobs/${encodeURIComponent(id)}/${sub}`
    }
    return `/api/blobs/${encodeURIComponent(id)}${id.startsWith('d-') ? '/' : ''}`
  }
  const suffix = trimmed.startsWith('d-') ? '/' : ''
  return `/api/blobs/${encodeURIComponent(trimmed)}${suffix}`
}

/**
 * 将候选资源转换为浏览器可安全加载的 URL（已上传 blob 走 /api/blobs，本地路径走受控只读代理，外部链接直连）。
 */
export function resolveCandidateUrl(itemId: string, candidate: Candidate): string {
  if (candidate.ref_type === 'blob') {
    const blobId = candidate.asset_id || candidate.ref
    return buildBlobPreviewUrl(blobId)
  }
  if (candidate.ref_type === 'url') {
    return candidate.ref
  }
  if (candidate.ref_type === 'path' && candidate.asset_id) {
    return `/api/assets/${encodeURIComponent(itemId)}/${encodeURIComponent(candidate.asset_id)}`
  }
  return ''
}

/**
 * 将统一异构媒体块（MediaAsset）解析为浏览器可安全加载的 URL（内联文本返回空字符串）。
 */
export function resolveMediaAssetUrl(itemId: string, asset: MediaAsset | null | undefined): string {
  if (!asset) {
    return ''
  }
  if (asset.ref_type === 'blob') {
    const blobId = asset.asset_id || asset.ref || ''
    return buildBlobPreviewUrl(blobId)
  }
  if (asset.ref_type === 'url') {
    return asset.ref ?? ''
  }
  if (asset.ref_type === 'path' && asset.asset_id) {
    return `/api/assets/${encodeURIComponent(itemId)}/${encodeURIComponent(asset.asset_id)}`
  }
  return ''
}

/**
 * 订阅服务端 SSE 实时事件流：
 * - 支持自动重连与主动重建看门狗（浏览器断开后 1.5s–5s 内自动重连，无需手动刷新）；
 * - 区分首次建连与断线重连（isReconnect），方便前端在重连后自动拉齐断线期间遗漏的推送；
 * - 监听 hello 握手帧以感知服务端重启或前端构建版本升级。
 */
export function subscribeEvents(
  onEvent: (ev: ServerEvent) => void,
  onStatus?: (connected: boolean, isReconnect: boolean) => void,
  onHello?: (hello: ServerHello) => void,
): () => void {
  let closed = false
  let hasConnectedOnce = false
  let retryDelay = 1500
  let retryTimer: number | null = null
  let es: EventSource | null = null

  const clearRetry = () => {
    if (retryTimer !== null) {
      window.clearTimeout(retryTimer)
      retryTimer = null
    }
  }

  const connect = () => {
    if (closed) {
      return
    }
    clearRetry()
    const current = new EventSource('/api/events', { withCredentials: true })
    es = current

    current.onopen = () => {
      if (closed || es !== current) {
        return
      }
      const isReconnect = hasConnectedOnce
      hasConnectedOnce = true
      retryDelay = 1500
      onStatus?.(true, isReconnect)
    }

    current.onerror = () => {
      if (closed || es !== current) {
        return
      }
      onStatus?.(false, false)
      // 若连接彻底进入 CLOSED 状态（例如服务重启或代理中断），主动按短退避重建。
      if (current.readyState === EventSource.CLOSED) {
        current.close()
        clearRetry()
        const waitMs = retryDelay
        retryDelay = Math.min(5000, Math.round(retryDelay * 1.5))
        retryTimer = window.setTimeout(connect, waitMs)
      }
    }

    const handleEvent = (raw: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(raw.data) as ServerEvent
        onEvent(parsed)
      } catch {
        // ignore malformed SSE frame
      }
    }

    const handleHello = (raw: MessageEvent<string>) => {
      try {
        const parsed = JSON.parse(raw.data) as ServerHello
        onHello?.(parsed)
      } catch {
        // ignore malformed hello frame
      }
    }

    current.addEventListener('hello', handleHello as EventListener)
    current.addEventListener('item.created', handleEvent as EventListener)
    current.addEventListener('item.updated', handleEvent as EventListener)
    current.addEventListener('mode.changed', handleEvent as EventListener)
    current.addEventListener('preferences.updated', handleEvent as EventListener)
    current.addEventListener('workspace.updated', handleEvent as EventListener)
    current.addEventListener('notice.created', handleEvent as EventListener)
    current.addEventListener('notice.updated', handleEvent as EventListener)
    current.addEventListener('notice.read', handleEvent as EventListener)
    current.addEventListener('notice.deleted', handleEvent as EventListener)
    current.addEventListener('task_source.sync_progress', handleEvent as EventListener)
    current.addEventListener('artifact.created', handleEvent as EventListener)
    current.addEventListener('artifact.updated', handleEvent as EventListener)
    current.addEventListener('artifact.deleted', handleEvent as EventListener)
  }

  connect()

  return () => {
    closed = true
    clearRetry()
    es?.close()
    es = null
  }
}

// --- 多用户认证、个人 PAT 与管理员成员管理 API ---

export async function fetchAuthStatus(): Promise<AuthStatusResponse> {
  return requestJSON<AuthStatusResponse>('/api/auth/status')
}

export async function initInstanceMode(payload: {
  mode: 'multi-user' | 'single'
  username?: string
  display_name?: string
  password?: string
  token?: string
}): Promise<AuthInitModeResponse> {
  return requestJSON<AuthInitModeResponse>('/api/auth/init-mode', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function probeDesktopRemote(server: string): Promise<DesktopRemoteProbeResult> {
  return requestJSON<DesktopRemoteProbeResult>('/_desktop/api/probe', {
    method: 'POST',
    body: JSON.stringify({ server }),
  })
}

export async function loginDesktopRemoteWithPassword(payload: {
  server: string
  username: string
  password: string
  profile_name?: string
  label?: string
  activate?: boolean
}): Promise<DesktopPasswordLoginResult> {
  return requestJSON<DesktopPasswordLoginResult>('/_desktop/api/auth/password-login', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function setupInitialAdmin(payload: {
  username: string
  display_name?: string
  password: string
}): Promise<{ user: UserSummary }> {
  return requestJSON<{ user: UserSummary }>('/api/auth/setup', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function loginWithPassword(payload: {
  username: string
  password: string
}): Promise<{ user: UserSummary }> {
  return requestJSON<{ user: UserSummary }>('/api/auth/login', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function logoutSession(): Promise<{ ok: boolean }> {
  return requestJSON<{ ok: boolean }>('/api/auth/logout', {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function fetchInviteInfo(code: string): Promise<InviteValidationResponse> {
  return requestJSON<InviteValidationResponse>(`/api/auth/invite/${encodeURIComponent(code)}`)
}

export async function registerWithInvite(payload: {
  invite_code: string
  username: string
  display_name?: string
  password: string
}): Promise<{ user: UserSummary }> {
  return requestJSON<{ user: UserSummary }>('/api/auth/register', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function fetchMeProfile(): Promise<MeProfileResponse> {
  return requestJSON<MeProfileResponse>('/api/me')
}

export async function updateMyProfile(payload: {
  display_name?: string
  avatar_url?: string
  current_password?: string
  new_password?: string
}): Promise<{ user: UserSummary }> {
  return requestJSON<{ user: UserSummary }>('/api/me', {
    method: 'PATCH',
    body: JSON.stringify(payload),
  })
}

export async function startMyDingTalkBind(next = '/profile'): Promise<{ authorize_url: string }> {
  return requestJSON<{ authorize_url: string }>('/api/me/dingtalk/bind', {
    method: 'POST',
    body: JSON.stringify({ next }),
  })
}

export async function unbindMyDingTalk(): Promise<{ user: UserSummary }> {
  return requestJSON<{ user: UserSummary }>('/api/me/dingtalk', {
    method: 'DELETE',
  })
}

export async function uploadMyAvatar(
  file: Blob,
  filename = 'avatar.png',
): Promise<{ user: UserSummary }> {
  const form = new FormData()
  form.append('file', file, filename)
  const resp = await fetch('/api/me/avatar', {
    method: 'POST',
    credentials: 'same-origin',
    body: form,
  })
  if (!resp.ok) {
    let message = t('api.uploadFailed', { status: resp.status })
    try {
      const payload = (await resp.json()) as { error?: string }
      if (payload.error) {
        message = payload.error
      }
    } catch {
      // ignore non-json error
    }
    throw new Error(message)
  }
  return (await resp.json()) as { user: UserSummary }
}

export async function fetchMySessions(): Promise<UserSession[]> {
  const data = await requestJSON<{ sessions?: UserSession[] }>('/api/me/sessions')
  return data.sessions ?? []
}

export async function revokeMySession(id: string): Promise<void> {
  await requestJSON(`/api/me/sessions/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export async function fetchOnlineDesktopDevices(): Promise<DesktopPopupRoutingSnapshot> {
  return requestJSON<DesktopPopupRoutingSnapshot>('/api/desktop/devices')
}

export async function fetchMyTokens(): Promise<PersonalAccessToken[]> {
  const data = await requestJSON<{ tokens: PersonalAccessToken[] }>('/api/me/tokens')
  return data.tokens ?? []
}

export async function createMyToken(payload: {
  name: string
  expires_in_days?: number
}): Promise<CreatedPersonalAccessToken> {
  return requestJSON<CreatedPersonalAccessToken>('/api/me/tokens', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function revokeMyToken(id: string): Promise<void> {
  await requestJSON(`/api/me/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export async function fetchAdminUsers(): Promise<UserSummary[]> {
  const data = await requestJSON<{ users: UserSummary[] }>('/api/admin/users')
  return data.users ?? []
}

export async function createAdminUser(payload: {
  username: string
  display_name?: string
  password?: string
  role?: UserRole
  dingtalk_union_id?: string
}): Promise<{ user: UserSummary }> {
  return requestJSON<{ user: UserSummary }>('/api/admin/users', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function updateAdminUser(
  id: string,
  payload: {
    display_name?: string
    role?: UserRole
    disabled?: boolean
    new_password?: string
  },
): Promise<{ user: UserSummary; revoked: boolean }> {
  return requestJSON<{ user: UserSummary; revoked: boolean }>(
    `/api/admin/users/${encodeURIComponent(id)}`,
    {
      method: 'PATCH',
      body: JSON.stringify(payload),
    },
  )
}

export async function revokeAdminUser(id: string): Promise<void> {
  await requestJSON(`/api/admin/users/${encodeURIComponent(id)}/revoke`, {
    method: 'POST',
    body: JSON.stringify({}),
  })
}

export async function importAdminUsers(payload: {
  users: ImportUserRecord[]
  update_existing?: boolean
}): Promise<ImportUsersResult> {
  return requestJSON<ImportUsersResult>('/api/admin/users/import', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function fetchAdminInvites(): Promise<UserInvite[]> {
  const data = await requestJSON<{ invites: UserInvite[] }>('/api/admin/invites')
  return data.invites ?? []
}

export async function createAdminInvite(payload: {
  role?: UserRole
  note?: string
  max_uses?: number
  expires_in_days?: number
}): Promise<{ invite: UserInvite }> {
  return requestJSON<{ invite: UserInvite }>('/api/admin/invites', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function revokeAdminInvite(id: string): Promise<void> {
  await requestJSON(`/api/admin/invites/${encodeURIComponent(id)}`, { method: 'DELETE' })
}

export interface ObservabilityTimeParams {
  days?: number
  from?: string
  to?: string
}

export interface TelemetryFilterParams extends ObservabilityTimeParams {
  entry?: string
  agent?: string
  command?: string
  error_code?: string
  user_id?: string
  device_id?: string
  fail_only?: boolean
  page?: number
  page_size?: number
}

export interface AuditFilterParams extends ObservabilityTimeParams {
  category?: string
  action?: string
  result?: string
  actor?: string
  target_type?: string
  q?: string
  page?: number
  page_size?: number
}

function appendObservabilityTime(qs: URLSearchParams, params: ObservabilityTimeParams): void {
  if (params.from?.trim()) {
    qs.set('from', params.from.trim())
  }
  if (params.to?.trim()) {
    qs.set('to', params.to.trim())
  }
  if (!params.from?.trim() && !params.to?.trim() && params.days && params.days > 0) {
    qs.set('days', String(params.days))
  }
}

function buildTelemetryQueryString(params: TelemetryFilterParams): string {
  const qs = new URLSearchParams()
  appendObservabilityTime(qs, params)
  if (params.entry?.trim()) qs.set('entry', params.entry.trim())
  if (params.agent?.trim()) qs.set('agent', params.agent.trim())
  if (params.command?.trim()) qs.set('command', params.command.trim())
  if (params.error_code?.trim()) qs.set('error_code', params.error_code.trim())
  if (params.user_id?.trim()) qs.set('user_id', params.user_id.trim())
  if (params.device_id?.trim()) qs.set('device_id', params.device_id.trim())
  if (params.fail_only) qs.set('fail_only', '1')
  if (params.page && params.page > 0) qs.set('page', String(params.page))
  if (params.page_size && params.page_size > 0) qs.set('page_size', String(params.page_size))
  return qs.toString()
}

function buildAuditQueryString(params: AuditFilterParams): string {
  const qs = new URLSearchParams()
  appendObservabilityTime(qs, params)
  if (params.category?.trim()) qs.set('category', params.category.trim())
  if (params.action?.trim()) qs.set('action', params.action.trim())
  if (params.result?.trim()) qs.set('result', params.result.trim())
  if (params.actor?.trim()) qs.set('actor', params.actor.trim())
  if (params.target_type?.trim()) qs.set('target_type', params.target_type.trim())
  if (params.q?.trim()) qs.set('q', params.q.trim())
  if (params.page && params.page > 0) qs.set('page', String(params.page))
  if (params.page_size && params.page_size > 0) qs.set('page_size', String(params.page_size))
  return qs.toString()
}

export async function fetchTelemetrySummary(
  params: TelemetryFilterParams = {},
): Promise<TelemetrySummaryResponse> {
  const q = buildTelemetryQueryString(params)
  return requestJSON<TelemetrySummaryResponse>(`/api/telemetry/summary${q ? `?${q}` : ''}`)
}

export async function fetchTelemetryEvents(
  params: TelemetryFilterParams = {},
): Promise<TelemetryEventsResponse> {
  const q = buildTelemetryQueryString(params)
  return requestJSON<TelemetryEventsResponse>(`/api/telemetry/events${q ? `?${q}` : ''}`)
}

export async function updateTelemetryConfig(payload: {
  enabled?: boolean
  retention_days?: number
}): Promise<{ config: TelemetryConfig; can_manage: boolean }> {
  return requestJSON<{ config: TelemetryConfig; can_manage: boolean }>('/api/telemetry/config', {
    method: 'PUT',
    body: JSON.stringify(payload),
  })
}

export async function fetchAuditLogs(params: AuditFilterParams = {}): Promise<AuditLogsResponse> {
  const q = buildAuditQueryString(params)
  return requestJSON<AuditLogsResponse>(`/api/audit-logs${q ? `?${q}` : ''}`)
}

export function buildAuditExportUrl(params: AuditFilterParams, format: 'jsonl' | 'csv'): string {
  const qs = new URLSearchParams(buildAuditQueryString(params))
  qs.delete('page')
  qs.delete('page_size')
  qs.set('format', format)
  return `/api/audit-logs/export?${qs.toString()}`
}
