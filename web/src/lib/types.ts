export type ItemKind = 'visual' | 'prototype' | 'markdown' | 'ask'

export type ItemStatus =
  | 'pending'
  | 'approved'
  | 'changes_requested'
  | 'answered'
  | 'dismissed'
  | 'discuss'
  | 'timeout_auto'

export type RefType = 'blob' | 'path' | 'url' | 'inline'

export type RoutingMode = 'manual' | 'auto' | 'supervisor'

export type ItemPriority = 'urgent' | 'high' | 'normal' | 'low'

export type QueueOrder = 'priority_fifo' | 'priority_lifo' | 'fifo' | 'lifo'

export type ThemeName = 'sheet' | 'sepia' | 'darkroom'

export type ThemeMode = ThemeName | 'system'

export type LightThemeVariant = 'sheet' | 'sepia'

export type AccentPreset = 'default' | 'moss' | 'cobalt' | 'amber'

export type UiDensity = 'comfortable' | 'compact'

export type MotionPreference = 'system' | 'normal' | 'reduced'

export type UiFontPreset = 'default' | 'system' | 'reading' | 'kaiti' | 'custom'

export type MonoFontPreset =
  'default' | 'sfmono' | 'jetbrains' | 'cascadia' | 'fira' | 'system' | 'custom'

export type MarkdownLineHeight = 'compact' | 'normal' | 'relaxed'

export type MarkdownWidthMode = 'readable' | 'full'

export type UiFontScale = 90 | 100 | 110 | 120 | 130

export type MarkdownFontSize = 13 | 14 | 15 | 16 | 18

export interface AppearanceSettings {
  themeMode: ThemeMode
  systemLightTheme: LightThemeVariant
  accentPreset: AccentPreset
  density: UiDensity
  motion: MotionPreference
  fontScale: UiFontScale
  uiFontPreset: UiFontPreset
  customUiFont: string
  monoFontPreset: MonoFontPreset
  customMonoFont: string
  markdownFontSize: MarkdownFontSize
  markdownLineHeight: MarkdownLineHeight
  markdownWidth: MarkdownWidthMode
  markdownCodeWrap: boolean
  defaultNavState: NavRailState
  defaultCanvasTone: CanvasWellTone
}

export type SubmitShortcut = 'ctrl_enter' | 'enter'

export type NavRailState = 'rail' | 'expanded' | 'hidden'

export type CompareViewMode = 'grid' | 'flip' | 'vsnap' | 'hsnap' | 'pk'

export type CanvasWellTone = 'auto' | 'light' | 'dark' | 'checker'

export type ViewportPreset = 'full' | 'desktop' | 'tablet' | 'mobile'

export interface Candidate {
  id: string
  label: string
  ref_type: RefType
  ref: string
  asset_id?: string
  note?: string
}

export type MediaKind =
  | 'image'
  | 'html'
  | 'markdown'
  | 'code'
  | 'pdf'
  | 'table'
  | 'office'
  | 'video'
  | 'audio'
  | 'model'
  | 'url'
  | 'file'

export interface MediaAsset {
  kind?: MediaKind | string
  label?: string
  ref_type?: RefType
  ref?: string
  asset_id?: string
  content?: string
  mime?: string
  meta?: Record<string, string>
}

export interface AskCompare {
  before?: MediaAsset
  after?: MediaAsset
}

export interface AskOption {
  key: string
  label: string
  desc?: string
  recommended?: boolean
  preview?: MediaAsset
  previews?: MediaAsset[]
}

export interface AskQuestion {
  id: string
  header?: string
  question: string
  options?: AskOption[]
  multi_select?: boolean
  allow_free_text?: boolean
  compare?: AskCompare
  attachments?: MediaAsset[]
}

export type AskTimeoutPolicy = '' | 'wait' | 'auto_recommended' | 'auto_first'

export interface AskSpec {
  options?: AskOption[]
  multi_select?: boolean
  allow_free_text?: boolean
  questions?: AskQuestion[]
  attachments?: MediaAsset[]
  compare?: AskCompare
  timeout_seconds?: number
  on_timeout?: AskTimeoutPolicy | string
  auto_decide_at?: string
  timeout_paused?: boolean
}

export interface AnnotationRect {
  x: number
  y: number
  w: number
  h: number
}

export interface AnnotationPixelRect {
  x: number
  y: number
  w: number
  h: number
  image_width?: number
  image_height?: number
}

export interface ImageAnnotation {
  id?: string
  asset_ref: string
  asset_name?: string
  index: number
  rect: AnnotationRect
  pixel_rect?: AnnotationPixelRect
  color?: string
  comment?: string
}

export interface QuestionAnswer {
  selected?: string[]
  note?: string
  attachments?: MediaAsset[]
  annotations?: ImageAnnotation[]
}

export interface AskDraft {
  answers?: Record<string, QuestionAnswer>
  annotations?: ImageAnnotation[]
  current_index?: number
  comment?: string
  updated_at?: string
}

export interface SessionTurn {
  role: 'user' | 'assistant' | string
  text: string
  timestamp?: string
}

export interface SessionContext {
  agent: string
  session_id?: string
  cwd?: string
  source_path?: string
  matched_by?: string
  turns?: SessionTurn[]
}

export interface Feedback {
  decision: Exclude<ItemStatus, 'pending'>
  answered_by?: string
  winner?: string
  answers?: Record<string, QuestionAnswer>
  attachments?: MediaAsset[]
  annotations?: ImageAnnotation[]
  starred?: string[]
  eliminated?: string[]
  comment?: string
  data?: Record<string, unknown>
  decided_at?: string
}

export type TaskRefKind = 'builtin' | 'fernflow' | 'github' | 'gitlab' | 'gitea' | 'custom' | string

export interface TaskRef {
  kind?: TaskRefKind
  workspace_id?: string
  task_id?: string
  external_ref?: string
  url?: string
  title?: string
}

export interface TaskLinksResult {
  task_ref?: TaskRef
  items: Item[]
  artifacts: ArtifactEntry[]
}

export interface Item {
  id: string
  kind: ItemKind
  title: string
  summary?: string
  project?: string
  host?: string
  source?: string
  status: ItemStatus
  priority?: ItemPriority
  require_human?: boolean
  escalated?: boolean
  escalate_note?: string
  candidates?: Candidate[]
  ask?: AskSpec
  draft?: AskDraft
  session?: SessionContext
  task_ref?: TaskRef
  feedback?: Feedback
  created_at: string
  updated_at?: string
}

export interface QueueConfig {
  order: QueueOrder
  auto_advance: boolean
  boost_escalated: boolean
  boost_ask: boolean
  project_priorities?: Record<string, ItemPriority>
}

export type BuiltinSoundPreset = 'chime' | 'wood' | 'arcade' | 'soft'

export interface SoundAsset {
  source: 'builtin' | 'blob' | 'url'
  preset?: BuiltinSoundPreset
  blob_id?: string
  url?: string
  filename?: string
}

export interface UploadedBlobMeta {
  id: string
  kind: 'file' | 'archive'
  filename?: string
  content_type?: string
  size: number
}

export interface QuietHoursConfig {
  enabled: boolean
  start?: string
  end?: string
  timezone?: string
  allow_urgent: boolean
  summary_on_end: boolean
}

export interface ShareDefaultsConfig {
  use_passcode: boolean
  interactive_ttl_seconds: number
  interactive_max_visits: number
  readonly_ttl_seconds: number
  readonly_max_visits: number
  one_time_lock: boolean
  delegate_decision: boolean
  show_results_before_vote: boolean
  include_decision: boolean
  signoff_label?: string
}

export interface MCPToolGroupsConfig {
  core: boolean
  artifacts: boolean
  tasks: boolean
}

export interface ModeConfig {
  default_mode: RoutingMode
  project_modes?: Record<string, RoutingMode>
  auto_reply: string
  auto_pick_recommended: boolean
  auto_snapshot_local_files?: boolean
  queue: QueueConfig
  sounds?: Record<string, SoundAsset>
  quiet_hours?: QuietHoursConfig
  share_defaults?: ShareDefaultsConfig
  mcp_tool_groups?: MCPToolGroupsConfig
}

export interface HealthStatus {
  ok: boolean
  version: string
  boot_id?: string
  ui_hash?: string
  mode: RoutingMode
  queue_order: QueueOrder
  pending_count: number
  unread_notice_count?: number
  auth_required: boolean
  db_driver?: string
  blob_driver?: string
  direct_upload?: boolean
  workspace_count?: number
}

export type WorkspaceFrameworkKind =
  'builtin' | 'fernflow' | 'trellis' | 'hybrid' | 'gitlab' | 'gitea' | 'github'

export type TaskTimeField = 'updated_at' | 'created_at' | 'completed_at'

export type TaskTimePreset = 'all' | 'today' | '7d' | '30d' | 'month' | '90d' | '1y' | 'custom'

export type TaskSortOrder = 'default' | 'updated_desc' | 'created_desc' | 'priority'

export type KanbanGroupMode = 'status' | 'label'

export type RoadmapLayoutMode = 'split' | 'board'

export interface WorkspaceSummary {
  id: string
  name: string
  description?: string
  rel_path?: string
  repo_key?: string
  kind: WorkspaceFrameworkKind
  data_dir_name: string
  source_host?: string
  source_mode?: 'builtin' | 'local' | 'remote' | 'external' | 'aggregate' | string
  last_synced_at?: string
  created_at?: string
  updated_at?: string
  has_tasks: boolean
  has_specs: boolean
  has_telemetry: boolean
  has_roadmaps?: boolean
  active_tasks: number
  archived_tasks: number
  spec_count: number
  event_count: number
  roadmap_count?: number
}

export interface WorkspaceMount {
  id?: string
  name?: string
  path: string
  scan_sub?: boolean
}

export interface WorkspaceMountsResponse {
  mounts: WorkspaceMount[]
  configured: boolean
  editable: boolean
  env_override: boolean
}

export interface UpdateWorkspaceMountsResponse {
  mounts: WorkspaceMount[]
  result: WorkspaceSyncResult
  workspaces: WorkspaceSummary[]
}

export interface WorkspaceTaskNode {
  workspace_id?: string
  workspace_name?: string
  source_kind?: WorkspaceFrameworkKind | string
  external_id?: string
  external_url?: string
  external_ref?: WorkspaceRoadmapExternalRef
  dir_name: string
  rel_dir?: string
  archive_month?: string
  id: string
  name: string
  title: string
  description?: string
  status: string
  priority?: string
  scope?: string
  author?: string
  assignee?: string
  roadmap?: string
  milestone?: string
  checkpoint?: string
  effective_checkpoint?: 'required' | 'none' | string
  labels?: string[]
  parent?: string
  depends_on?: string[]
  repos?: string[]
  branch?: string
  source_host?: string
  created_at?: string
  updated_at?: string
  completed_at?: string
  docs?: string[]
  archived?: boolean
  children?: WorkspaceTaskNode[]
}

export interface WorkspaceArchiveMonthStat {
  month: string
  count: number
}

export interface WorkspaceTaskStats {
  total: number
  active: number
  archived: number
  by_status: Record<string, number>
  by_priority: Record<string, number>
  by_source?: Record<string, number>
  archive_months?: WorkspaceArchiveMonthStat[]
}

export interface WorkspaceTaskListResult {
  tasks: WorkspaceTaskNode[]
  months: WorkspaceArchiveMonthStat[]
  total: number
  count: number
}

export interface WorkspaceSpecDoc {
  workspace_id?: string
  workspace_name?: string
  rel_path: string
  title: string
  status: string
  scope?: string
  repos?: string[]
  last_verified?: string
  has_frontmatter?: boolean
  legacy_format?: boolean
  size_bytes: number
  line_count: number
  oversized?: boolean
  template_stub?: boolean
  unverified?: boolean
  stale?: boolean
  issues?: string[]
  hit_count?: number
  stale_hits?: number
}

export interface WorkspaceSpecSummary {
  total: number
  active: number
  deprecated: number
  superseded: number
  archived: number
  legacy_count?: number
  total_bytes: number
  total_lines: number
  oversized_count: number
  stub_count: number
  unverified_count: number
  stale_count: number
  zombie_count: number
  fragile_count: number
}

export interface WorkspaceSpecReport {
  summary: WorkspaceSpecSummary
  docs: WorkspaceSpecDoc[]
  oversized_docs?: WorkspaceSpecDoc[]
  template_stubs?: WorkspaceSpecDoc[]
  zombie_specs?: WorkspaceSpecDoc[]
  hot_specs?: WorkspaceSpecDoc[]
  fragile_specs?: WorkspaceSpecDoc[]
  has_telemetry: boolean
}

export interface WorkspaceTelemetryEvent {
  workspace_id?: string
  workspace_name?: string
  schema_version: number
  event_id: string
  ts: string
  action: string
  subaction?: string
  duration_ms: number
  ok: boolean
  exit_code: number
  error_type?: string
  error_code?: string
  host?: string
  cwd_rel?: string
  scope?: string
  repos?: string[]
  task_id?: string
  args_summary?: string[]
  payload?: Record<string, unknown>
}

export interface WorkspaceDailyPoint {
  date: string
  total: number
  errors: number
}

export interface WorkspaceActionStat {
  key: string
  count: number
  errors: number
  avg_ms: number
}

export interface WorkspaceNamedCount {
  name: string
  count: number
  errors?: number
}

export type WorkspaceTelemetryFeedbackStatus = 'open' | 'resolved' | 'wontfix'

export interface WorkspaceTelemetryFeedbackItem {
  event_id: string
  ts: string
  workspace_id?: string
  workspace_name?: string
  task_id?: string
  host?: string
  category: string
  severity: string
  status?: WorkspaceTelemetryFeedbackStatus | string
  resolved_at?: string
  resolution_note?: string
  summary: string
  cmd?: string
  suggestion?: string
}

export interface WorkspaceTelemetryReport {
  days: number
  total_events: number
  success_events: number
  error_events: number
  success_rate: number
  avg_duration_ms: number
  p95_duration_ms: number
  truncated_count: number
  zero_hit_count: number
  feedback_count?: number
  feedback_open_count?: number
  daily_trend: WorkspaceDailyPoint[]
  by_action: WorkspaceActionStat[]
  by_host: WorkspaceNamedCount[]
  by_task: WorkspaceNamedCount[]
  by_error: WorkspaceNamedCount[]
  zero_hit_dirs?: WorkspaceNamedCount[]
  feedbacks?: WorkspaceTelemetryFeedbackItem[]
}

export interface WorkspaceRoadmapExternalRef {
  kind?: string
  ref?: string
  url?: string
  close_on_merge?: boolean
}

export interface WorkspaceRoadmapMilestone {
  id: string
  title: string
  target_version?: string
  due_date?: string
  description?: string
  acceptance?: string
  checkpoint?: string
  effective_checkpoint?: 'required' | 'none' | string
  external_ref?: WorkspaceRoadmapExternalRef
  tasks?: string[]
  doc_section?: string
  status?: string
  is_baseline?: boolean
  sort_order?: number
  total_tasks: number
  completed_tasks: number
  in_progress_tasks: number
  archived_tasks: number
  missing_tasks?: string[]
  resolved_tasks?: WorkspaceTaskNode[]
}

export interface BuiltinTaskDoc {
  workspace_id: string
  task_id: string
  path: string
  rel_path: string
  title: string
  content: string
  size_bytes: number
  updated_at?: string
}

export interface BuiltinTaskDetail {
  task: WorkspaceTaskNode
  docs: BuiltinTaskDoc[]
}

export interface WorkspaceRoadmap {
  workspace_id?: string
  workspace_name?: string
  source_kind?: WorkspaceFrameworkKind | string
  projected?: boolean
  schema?: number
  id: string
  slug?: string
  title: string
  description?: string
  status?: string
  scope?: string
  naming?: string
  checkpoint_policy?: string
  created_at?: string
  external_ref?: WorkspaceRoadmapExternalRef
  doc_path?: string
  doc_summary?: string
  milestones: WorkspaceRoadmapMilestone[]
  milestone_count: number
  total_tasks: number
  completed_tasks: number
  archived_tasks: number
}

export interface WorkspaceOverview {
  workspace: WorkspaceSummary
  task_stats: WorkspaceTaskStats
  task_tree: WorkspaceTaskNode[]
  tasks: WorkspaceTaskNode[]
  roadmaps?: WorkspaceRoadmap[]
  specs: WorkspaceSpecReport
  telemetry: WorkspaceTelemetryReport
}

export interface WorkspaceDocResponse {
  workspace_id: string
  kind: 'task' | 'spec' | 'roadmap' | string
  rel_path: string
  title: string
  content: string
  size_bytes: number
}

export interface WorkspaceSyncResult {
  workspaces_synced: number
  tasks_upserted: number
  tasks_deleted: number
  specs_upserted: number
  specs_deleted: number
  roadmaps_upserted?: number
  roadmaps_deleted?: number
  docs_upserted: number
  docs_deleted: number
  events_inserted: number
  elapsed_ms: number
}

export interface WorkspaceUpdatePayload {
  workspace_ids?: string[]
  source_mode?: string
  source_host?: string
  workspaces_synced?: number
  tasks_upserted?: number
  tasks_deleted?: number
  specs_upserted?: number
  specs_deleted?: number
  roadmaps_upserted?: number
  roadmaps_deleted?: number
  docs_upserted?: number
  docs_deleted?: number
  events_inserted?: number
}

export type TaskSourceKind = 'gitlab' | 'gitea' | 'github'

export type TaskSourceScope = 'assigned_to_me' | 'created_by_me' | 'all'

export interface TaskStatusLabelMap {
  todo?: string[]
  in_progress?: string[]
  blocked?: string[]
  completed?: string[]
}

export interface TaskPriorityLabelMap {
  p0?: string[]
  p1?: string[]
  p2?: string[]
  p3?: string[]
}

export interface TaskBoardMappingConfig {
  status_labels?: TaskStatusLabelMap
  priority_labels?: TaskPriorityLabelMap
  custom_columns?: string[]
}

export interface TaskSourceSummary {
  id: string
  name: string
  kind: TaskSourceKind
  enabled: boolean
  base_url: string
  has_token: boolean
  scopes: string[]
  project_ids?: string[]
  group_ids?: string[]
  filter_labels?: string[]
  include_closed_days: number
  include_system_notes: boolean
  poll_interval_seconds: number
  mapping: TaskBoardMappingConfig
  workspace_id: string
  last_synced_at?: string
  last_error?: string
  synced_tasks: number
  syncing: boolean
}

export interface TaskSourceUpsertPayload {
  id?: string
  name: string
  kind: TaskSourceKind
  enabled?: boolean
  base_url: string
  token?: string
  clear_token?: boolean
  scopes?: string[]
  project_ids?: string[]
  group_ids?: string[]
  filter_labels?: string[]
  include_closed_days?: number
  include_system_notes?: boolean
  poll_interval_seconds?: number
  mapping?: TaskBoardMappingConfig
}

export interface TaskSourceListResponse {
  sources: TaskSourceSummary[]
  supported_kinds: TaskSourceKind[]
  default_mapping: TaskBoardMappingConfig
  configured: boolean
}

export interface TaskSourceTestResult {
  ok: boolean
  username?: string
  message?: string
  preview_count?: number
}

export interface TaskSourceSyncResult {
  source_id: string
  result: WorkspaceSyncResult
  summary: TaskSourceSummary
  error?: string
}

export interface TaskSourceCleanResult {
  source_id: string
  mode: 'prune_closed' | 'clear_all' | string
  tasks_deleted: number
  docs_deleted: number
  summary: TaskSourceSummary
  sync_result?: TaskSourceSyncResult
}

export type NoticeLevel = 'info' | 'success' | 'warn' | 'error'

export interface Notice {
  id: string
  title: string
  body?: string
  level: NoticeLevel
  project?: string
  host?: string
  source?: string
  url?: string
  dedupe_key?: string
  group_key?: string
  occurrence_count?: number
  read?: boolean
  read_at?: string
  deferred?: boolean
  created_at: string
  last_seen_at?: string
  last_alert_at?: string
}

export interface NoticeListResult {
  notices: Notice[]
  total: number
  unread_count: number
  count: number
  limit: number
  offset: number
}

export type DeliveryPolicy = 'smart_single' | 'external_only' | 'broadcast'

export type InboundWebhookFormat =
  'auto' | 'json' | 'ntfy' | 'github' | 'gitea' | 'gatus' | 'alertmanager'

export interface InboundWebhookTokenView {
  id: string
  name: string
  enabled: boolean
  has_token: boolean
  token_preview?: string
  default_source?: string
  default_project?: string
  default_format: InboundWebhookFormat
  created_at?: string
  updated_at?: string
  last_used_at?: string
}

export type OutboundChannelType = 'dingtalk' | 'webhook' | 'ntfy'

export interface OutboundChannelView {
  id: string
  name: string
  type: OutboundChannelType
  enabled: boolean
  url: string
  has_secret: boolean
  headers?: Record<string, string>
  events: string[]
  levels?: NoticeLevel[]
  projects?: string[]
  created_at?: string
  updated_at?: string
}

export interface NotificationRoutingStatus {
  delivery_policy: DeliveryPolicy
  active_desktop_count: number
  enabled_outbound_count: number
  effective_target: 'desktop' | 'external' | 'both'
  public_url?: string
}

export interface NotificationConfigResponse {
  delivery_policy: DeliveryPolicy
  routing: NotificationRoutingStatus
  inbound_tokens: InboundWebhookTokenView[]
  outbound: OutboundChannelView[]
}

export type WindowsNotifyFilterMode = 'whitelist' | 'blacklist'

export type WindowsNotifyAccessStatus =
  'unsupported' | 'unpackaged' | 'unspecified' | 'allowed' | 'denied'

export interface WindowsNotifyBridgeConfig {
  enabled: boolean
  mode: WindowsNotifyFilterMode
  allowed_apps?: string[]
  blocked_apps?: string[]
  sync_to_notice_center?: boolean
  forward_to_hub_apps?: string[]
  remove_from_action_center?: boolean
  redact_sensitive?: boolean
  custom_redact_keywords?: string[]
  dedupe_window_seconds?: number
}

export interface WindowsNotifyDiscoveredApp {
  app_id?: string
  app_name: string
  seen_count: number
  taken_over_count: number
  skipped_count: number
  last_seen_at: string
}

export interface WindowsNotifyRecentRecord {
  id: number
  app_id?: string
  app_name: string
  title: string
  body?: string
  taken_over: boolean
  forwarded: boolean
  redacted: boolean
  deduped?: boolean
  skip_reason?: string
  captured_at: string
}

export interface WindowsNotifyBridgeStats {
  captured_total: number
  taken_over_total: number
  forwarded_total: number
  redacted_total: number
  deduped_total: number
  skipped_total: number
}

export interface WindowsNotifyBridgeStatus {
  supported: boolean
  packaged: boolean
  package_full_name?: string
  access_status: WindowsNotifyAccessStatus
  running: boolean
  listen_mode?: 'event' | 'poll' | string
  last_error?: string
  config: WindowsNotifyBridgeConfig
  discovered_apps: WindowsNotifyDiscoveredApp[]
  recent: WindowsNotifyRecentRecord[]
  stats: WindowsNotifyBridgeStats
}

export interface OutboundDeliveryResult {
  ok: boolean
  status_code?: number
  latency_ms: number
  error?: string
}

export type DesktopPopupMode = 'background' | 'always' | 'off'

export type DesktopPopupPosition =
  | 'top-left'
  | 'top-center'
  | 'top-right'
  | 'center-left'
  | 'center'
  | 'center-right'
  | 'bottom-left'
  | 'bottom-center'
  | 'bottom-right'

export type DesktopPopupKind = 'item' | 'notice' | 'test'

export type DesktopBackgroundMemoryMode = 'keep' | 'idle' | 'aggressive' | 'browser_only'
export type DesktopNoticeChannel = 'native' | 'custom' | 'both' | 'off'

export type DesktopWindowLifecycleState = 'active' | 'hidden' | 'released'

export type DesktopPopupRoutingMode = 'follow_active' | 'single_device' | 'mute_all' | 'all_devices'

export interface DesktopDeviceInfo {
  device_id: string
  name: string
  os?: string
  arch?: string
  last_seen_at?: string
  last_active_at?: string
  dnd_active: boolean
  dnd_until?: string
  locked: boolean
  online: boolean
}

export interface DesktopPopupRoutingSnapshot {
  mode: DesktopPopupRoutingMode
  active_device_id?: string
  active_device_name?: string
  effective_device_id?: string
  effective_device_name?: string
  devices: DesktopDeviceInfo[]
  updated_at?: string
}

export type DesktopLargeWindowTarget = 'desktop_max' | 'desktop_normal' | 'browser'
export type DesktopWindowSplitPolicy = 'smart' | 'always_large' | 'always_small'
export type DesktopWindowInterruptMode = 'direct' | 'toast_first' | 'urgent_only'
export type DesktopWindowMotionStyle = 'tray' | 'center' | 'none'

export interface DesktopClientEvent {
  type:
    | 'desktop.focus_item'
    | 'desktop.navigate_tab'
    | 'desktop.window_state'
    | 'desktop.auth_updated'
    | string
  item_id?: string
  tab?: string
  maximised?: boolean
  motion_style?: DesktopWindowMotionStyle
  platform?: string
  timestamp?: string
}

export interface DesktopCacheStats {
  dir: string
  entry_count: number
  total_bytes: number
  max_bytes: number
  hits: number
  misses: number
}

export type DesktopUpdateStatus =
  | 'idle'
  | 'checking'
  | 'available'
  | 'downloading'
  | 'applying'
  | 'up_to_date'
  | 'unavailable'
  | 'error'

export type DesktopUpdateSource = 'auto' | 'github' | 'server'

export interface DesktopUpdateState {
  status: DesktopUpdateStatus
  source?: 'server' | 'github' | string
  current_version: string
  current_sha256?: string
  latest_version?: string
  latest_sha256?: string
  filename?: string
  size?: number
  downloaded_bytes?: number
  progress?: number
  published_at?: string
  notes?: string
  error?: string
  last_checked_at?: string
}

export interface DesktopProfileSummary {
  name: string
  label?: string
  server: string
  has_token: boolean
  active: boolean
}

export interface DesktopStatus {
  mode: 'remote' | 'local' | string
  configured_mode: 'remote' | 'local' | string
  device_id?: string
  device_name?: string
  dnd_active?: boolean
  dnd_until?: string
  screen_locked?: boolean
  is_popup_owner?: boolean
  popup_routing?: DesktopPopupRoutingSnapshot
  local_kind?: string
  state: string
  target_url?: string
  remote_url?: string
  active_profile?: string
  profiles?: DesktopProfileSummary[]
  has_token: boolean
  gateway_url?: string
  pending_count: number
  last_error?: string
  notify_enabled: boolean
  notice_channel?: DesktopNoticeChannel
  close_to_tray: boolean
  popup_mode: DesktopPopupMode
  ask_popup_position?: DesktopPopupPosition
  notify_popup_position?: DesktopPopupPosition
  large_window_target?: DesktopLargeWindowTarget
  window_split_policy?: DesktopWindowSplitPolicy
  window_interrupt_mode?: DesktopWindowInterruptMode
  window_motion_style?: DesktopWindowMotionStyle
  theme?: ThemeName
  background_memory_mode?: DesktopBackgroundMemoryMode
  idle_release_minutes?: number
  popup_idle_release?: boolean
  main_window_state?: DesktopWindowLifecycleState
  popup_window_state?: DesktopWindowLifecycleState
  cache_max_mb?: number
  cache?: DesktopCacheStats
  local_listen?: string
  blob_driver?: string
  desktop_version?: string
  desktop_sha256?: string
  platform?: string
  frameless_main?: boolean
  main_window_maximised?: boolean
  update_source?: DesktopUpdateSource
  update?: DesktopUpdateState
  auto_start?: DesktopAutoStartStatus
}

export interface DesktopAutoStartStatus {
  supported: boolean
  enabled: boolean
  command?: string
  path_stale?: boolean
  error?: string
}

export interface DesktopPopupEvent {
  kind: DesktopPopupKind
  id: string
  item_id?: string
  item_kind?: ItemKind
  title: string
  body?: string
  level?: NoticeLevel
  project?: string
  priority?: ItemPriority
  url?: string
  source_app_id?: string
  source_app_name?: string
  options?: AskOption[]
  force?: boolean
  toast_mode?: boolean
  expand_action?: 'none' | 'popup' | 'toast_notice' | 'open_main' | 'open_browser' | string
  large_target?: DesktopLargeWindowTarget
  motion_style?: DesktopWindowMotionStyle
  platform?: string
  created_at: string
}

export type SyncProgressPhase = 'queued' | 'fetching' | 'comments' | 'pushing' | 'done' | 'error'

export interface SyncProgressEvent {
  run_id?: string
  source_id: string
  source_name?: string
  workspace_id?: string
  host?: string
  phase: SyncProgressPhase | string
  message?: string
  current?: number
  total?: number
  tasks_upserted?: number
  docs_upserted?: number
  error?: string
  updated_at?: string
}

export interface ServerHello {
  boot_id?: string
  ui_hash?: string
}

export interface SyncedSoundPreferences {
  volume: number
  onIncoming: boolean
  onStepDone: boolean
  onAllClear: boolean
}

export type AppLocale = 'zh-CN' | 'en'

export interface SyncedUserPreferences {
  appearance?: Partial<AppearanceSettings>
  sound?: Partial<SyncedSoundPreferences>
  submitShortcut?: SubmitShortcut
  language?: AppLocale
}

export interface UserPreferencesRecord {
  user_id: string
  exists: boolean
  version: number
  preferences?: SyncedUserPreferences | null
  updated_at?: string
}

export type ArtifactSourceGroup = 'standalone' | 'review' | 'note'

export type ArtifactAdoptionStatus = 'adopted' | 'rejected' | 'pending' | 'standalone'

export type ArtifactSortOrder = 'newest' | 'oldest' | 'size_desc' | 'refs_desc'

export interface ArtifactFolder {
  path: string
  created_at: string
  updated_at: string
}

export interface StandaloneArtifact {
  id: string
  title: string
  description?: string
  kind: MediaKind | string
  ref_type: RefType
  ref?: string
  content?: string
  filename?: string
  mime?: string
  size?: number
  project?: string
  folder_path?: string
  host?: string
  source?: string
  tags?: string[]
  pinned?: boolean
  final?: boolean
  revision?: number
  task_ref?: TaskRef
  meta?: Record<string, string>
  created_at: string
  updated_at: string
  preview_url?: string
  thumbnail_url?: string
  workbench_url?: string
}

export interface CreateArtifactPayload {
  title: string
  description?: string
  kind?: MediaKind | string
  ref_type?: RefType
  ref?: string
  content?: string
  filename?: string
  mime?: string
  size?: number
  project?: string
  folder_path?: string
  host?: string
  source?: string
  tags?: string[]
  pinned?: boolean
  final?: boolean
  revision?: number
  task_ref?: TaskRef
  meta?: Record<string, string>
}

export interface UpdateArtifactPayload {
  title?: string
  description?: string
  tags?: string[]
  pinned?: boolean
  final?: boolean
  project?: string
  folder_path?: string
  task_ref?: TaskRef
  clear_task_ref?: boolean
}

export interface ReplaceArtifactContentPayload {
  ref_type?: RefType
  ref?: string
  content?: string
  filename?: string
  mime?: string
  size?: number
  kind?: MediaKind | string
  title?: string
  description?: string
}

export interface ArtifactReference {
  occurrence_id: string
  source_group: ArtifactSourceGroup | string
  source_role: string
  standalone_id?: string
  item_id?: string
  item_title?: string
  item_kind?: ItemKind
  item_status?: ItemStatus
  question_id?: string
  option_key?: string
  decision?: ItemStatus
  adopted: ArtifactAdoptionStatus | string
  project?: string
  host?: string
  task_ref?: TaskRef
  created_at: string
}

export interface ArtifactEntry {
  id: string
  dedup_key: string
  standalone_id?: string
  kind: MediaKind | string
  title: string
  description?: string
  ref_type: RefType
  ref?: string
  asset_id?: string
  blob_id?: string
  content?: string
  filename?: string
  mime?: string
  size?: number
  preview_url?: string
  thumbnail_url?: string
  project?: string
  folder_path?: string
  host?: string
  source?: string
  source_group: ArtifactSourceGroup | string
  source_role: string
  adopted: ArtifactAdoptionStatus | string
  tags?: string[]
  pinned?: boolean
  final?: boolean
  revision?: number
  task_ref?: TaskRef
  roadmap?: string
  milestone?: string
  primary_item_id?: string
  primary_item_title?: string
  question_id?: string
  option_key?: string
  reference_count: number
  references: ArtifactReference[]
  created_at: string
  updated_at: string
}

export interface ArtifactFacetCount {
  name: string
  count: number
}

export interface ArtifactFacets {
  total_all: number
  total_bytes: number
  by_kind: Record<string, number>
  by_source_group: Record<string, number>
  by_adopted: Record<string, number>
  projects: ArtifactFacetCount[]
  tags: ArtifactFacetCount[]
  roadmaps?: ArtifactFacetCount[]
  milestones?: ArtifactFacetCount[]
  folders?: ArtifactFacetCount[]
  unfiled_count?: number
  review_projects?: ArtifactFacetCount[]
}

export interface ArtifactListResult {
  artifacts: ArtifactEntry[]
  total: number
  dedup: boolean
  facets: ArtifactFacets
}

export interface ServerEvent {
  type:
    | 'item.created'
    | 'item.updated'
    | 'mode.changed'
    | 'preferences.updated'
    | 'workspace.updated'
    | 'notice.created'
    | 'notice.updated'
    | 'notice.read'
    | 'notice.deleted'
    | 'task_source.sync_progress'
    | 'artifact.created'
    | 'artifact.updated'
    | 'artifact.deleted'
    | 'share.updated'
  item?: Item
  mode?: ModeConfig
  preferences?: UserPreferencesRecord
  workspace?: WorkspaceUpdatePayload
  notice?: Notice
  notice_id?: string
  notice_unread_count?: number
  suppress_alert?: boolean
  sync_progress?: SyncProgressEvent
  artifact?: StandaloneArtifact
  artifact_id?: string
  share_item_id?: string
  timestamp: string
}

export interface DesktopCLIInstallStatus {
  installed: boolean
  path?: string
  version?: string
  in_path: boolean
  install_dir: string
}

export interface DesktopMCPClientStatus {
  id: 'claude_desktop' | 'cursor' | 'claude_code' | string
  name: string
  config_path: string
  file_exists: boolean
  configured: boolean
  supported: boolean
}

export interface DesktopOnboardingStatus {
  server_url: string
  mcp_url: string
  mode: string
  has_token: boolean
  cli: DesktopCLIInstallStatus
  clients: DesktopMCPClientStatus[]
}

export interface DesktopMCPWriteResult {
  ok: boolean
  client: string
  config_path: string
  backup_path?: string
  transport: string
}

export interface DesktopMCPTestResult {
  ok: boolean
  server_url: string
  mcp_url: string
  latency_ms: number
  tool_count?: number
  protocol_version?: string
  error?: string
}

export interface DesktopCLIInstallResult {
  ok: boolean
  installed_path?: string
  version?: string
  in_path: boolean
  source?: string
  install_dir?: string
  error?: string
}

export type AuthMode = 'none' | 'token' | 'multi-user' | 'setup' | string
export type UserRole = 'admin' | 'member'

export interface UserSummary {
  id: string
  username: string
  display_name: string
  avatar_url?: string
  role: UserRole
  has_password: boolean
  dingtalk_bound: boolean
  disabled: boolean
  active_token_count: number
  created_at: string
  updated_at: string
  last_login_at?: string
}

export interface AuthStatusResponse {
  auth_mode: AuthMode
  auth_providers?: string[]
  needs_setup: boolean
  needs_mode_choice?: boolean
  dingtalk_enabled: boolean
  dingtalk_redirect_url?: string
  authenticated: boolean
  user?: UserSummary
}

export interface AuthInitModeResponse {
  auth_mode: AuthMode
  user?: UserSummary
  token?: string
}

export interface DesktopRemoteProbeResult {
  reachable: boolean
  server: string
  version?: string
  auth_mode?: AuthMode
  needs_setup?: boolean
  needs_mode_choice?: boolean
  dingtalk_enabled?: boolean
  error?: string
}

export interface DesktopPasswordLoginResult {
  status: DesktopStatus
  user?: UserSummary
  profile_name?: string
}

export interface PersonalAccessToken {
  id: string
  user_id: string
  name: string
  prefix: string
  last_used_at?: string
  expires_at?: string
  revoked_at?: string
  created_at: string
}

export interface CreatedPersonalAccessToken {
  token: PersonalAccessToken
  plaintext: string
}

export interface UserSession {
  id: string
  user_id: string
  user_agent?: string
  expires_at: string
  created_at: string
  last_seen_at?: string
  current?: boolean
}

export interface MeProfileStats {
  pending_items: number
  reviewed_items: number
  active_tokens: number
  active_sessions: number
  online_devices: number
}

export interface MeProfileResponse {
  auth_mode: AuthMode
  auth_source?: string
  user: UserSummary | null
  stats?: MeProfileStats
}

export interface UserInvite {
  id: string
  code: string
  role: UserRole
  note?: string
  max_uses: number
  used_count: number
  created_by_user_id: string
  expires_at?: string
  revoked_at?: string
  created_at: string
}

export interface InviteValidationResponse {
  valid: boolean
  role?: UserRole
  note?: string
  expires_at?: string
}

export interface ImportUserRecord {
  username: string
  display_name?: string
  role?: UserRole
  password?: string
  dingtalk_union_id?: string
  disabled?: boolean
}

export interface ImportUsersResult {
  created: number
  updated: number
  skipped: number
  errors?: string[]
}

export type ObservabilityScope = 'local' | 'global' | 'self'

export interface TelemetryConfig {
  enabled: boolean
  retention_days: number
  env_disabled?: boolean
}

export interface TelemetryEventRecord {
  id: string
  created_at: string
  entry: string
  agent: string
  command: string
  ok: boolean
  exit_code: number
  error_code?: string
  duration_ms: number
  human_wait_ms?: number
  auto_released?: boolean
  asset_kind?: string
  user_id?: string
  username?: string
  auth_source?: string
  token_id?: string
  device_id?: string
  device_name?: string
  device_fp_hash?: string
  host?: string
  os?: string
  arch?: string
  client_version?: string
  meta?: Record<string, unknown>
}

export interface TelemetryDailyPoint {
  date: string
  total: number
  success: number
  failed: number
}

export interface TelemetryBucket {
  key: string
  count: number
  failed: number
  avg_ms?: number
}

export interface TelemetryDeviceBucket {
  device_id: string
  device_name?: string
  host?: string
  os?: string
  arch?: string
  count: number
  failed: number
  last_seen_at: string
}

export interface TelemetryUserBucket {
  user_id: string
  username?: string
  count: number
  failed: number
  last_seen_at: string
}

export interface TelemetrySummary {
  from: string
  to: string
  total_calls: number
  success_calls: number
  failed_calls: number
  success_rate: number
  avg_duration_ms: number
  avg_human_wait_ms: number
  human_wait_samples: number
  auto_released_count: number
  auto_release_rate: number
  unique_users: number
  unique_devices: number
  daily: TelemetryDailyPoint[]
  top_errors: TelemetryBucket[]
  by_agent: TelemetryBucket[]
  by_entry: TelemetryBucket[]
  by_command: TelemetryBucket[]
  by_asset_kind: TelemetryBucket[]
  by_device: TelemetryDeviceBucket[]
  by_user: TelemetryUserBucket[]
}

export interface TelemetrySummaryResponse {
  scope: ObservabilityScope
  can_manage: boolean
  config: TelemetryConfig
  summary: TelemetrySummary
}

export interface TelemetryEventsResponse {
  scope: ObservabilityScope
  events: TelemetryEventRecord[]
  total: number
  page: number
  page_size: number
}

export type AuditCategory = 'auth' | 'share' | 'security' | 'destructive' | 'system'
export type AuditResult = 'success' | 'denied' | 'failed'

export interface AuditLogEntry {
  id: string
  created_at: string
  category: AuditCategory
  action: string
  result: AuditResult
  actor_user_id?: string
  actor_username?: string
  actor_role?: string
  auth_source?: string
  token_id?: string
  device_id?: string
  device_name?: string
  device_fp_hash?: string
  client_ip_hash?: string
  user_agent?: string
  target_type?: string
  target_id?: string
  summary?: string
  meta?: Record<string, unknown>
}

export interface AuditLogsResponse {
  scope: ObservabilityScope
  can_manage: boolean
  entries: AuditLogEntry[]
  total: number
  page: number
  page_size: number
  category_counts?: Record<string, number>
}
