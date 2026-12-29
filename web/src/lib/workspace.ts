import { t } from '../i18n'
import { storageKey } from './brand'
import type {
  KanbanGroupMode,
  RoadmapLayoutMode,
  SyncProgressEvent,
  TaskSortOrder,
  TaskTimeField,
  TaskTimePreset,
  WorkspaceRoadmap,
  WorkspaceRoadmapMilestone,
  WorkspaceSpecDoc,
  WorkspaceSpecReport,
  WorkspaceSummary,
  WorkspaceTaskNode,
} from './types'

/**
 * 跨全部已同步工作区的全局聚合视角虚拟 ID（与后端 workspace.AllWorkspacesID 保持一致）。
 */
export const ALL_WORKSPACES_ID = '__all__'

/**
 * 仅聚合内置原生可写工作区（askify builtin）的虚拟 ID。
 */
export const BUILTIN_WORKSPACES_ID = '__builtin__'

/**
 * 仅聚合本地与跨机同步的 FernFlow/Trellis 仓库（不含内置与外部 Issue 源）的虚拟 ID。
 */
export const LOCAL_WORKSPACES_ID = '__local__'

/**
 * 仅聚合外部 Issue 任务源（GitLab / Gitea / GitHub，自动按 external_id 跨规则去重）的虚拟 ID。
 */
export const EXTERNAL_WORKSPACES_ID = '__external__'

export type WorkspacePartition = 'builtin' | 'local' | 'external'

export const WORKSPACE_FILTER_STORAGE_KEY = storageKey('workspace-view-filters')

/**
 * 筛选「未指派负责人」任务的特殊哨兵值（与后端 workspace.UnassignedFilterValue 一致）。
 */
export const UNASSIGNED_FILTER_VALUE = '__unassigned__'

export const TASK_BOARD_PREFS_STORAGE_KEY = storageKey('task-board-prefs')

export type SpecFilterTab = 'all' | 'issues' | 'legacy' | 'zombie' | 'fragile' | 'hot'

export type KanbanColumnKey = 'todo' | 'in_progress' | 'blocked' | 'completed'

export interface FlattenedTaskRow {
  node: WorkspaceTaskNode
  depth: number
}

export interface KanbanColumn {
  key: KanbanColumnKey
  label: string
  items: WorkspaceTaskNode[]
}

export interface LabelKanbanColumn {
  key: string
  label: string
  isOther?: boolean
  items: WorkspaceTaskNode[]
}

export interface TaskFilterState {
  query: string
  sources: string[]
  repos: string[]
  statuses: string[]
  priorities: string[]
  labels: string[]
  assignees: string[]
  milestones: string[]
  timeField: TaskTimeField
  timePreset: TaskTimePreset
  since: string
  until: string
  sort: TaskSortOrder
}

export const DEFAULT_TASK_FILTER: TaskFilterState = {
  query: '',
  sources: [],
  repos: [],
  statuses: [],
  priorities: [],
  labels: [],
  assignees: [],
  milestones: [],
  timeField: 'updated_at',
  timePreset: 'all',
  since: '',
  until: '',
  sort: 'default',
}

export interface TaskBoardPrefs {
  groupMode: KanbanGroupMode
  customLabelColumns: string[]
}

export const DEFAULT_TASK_BOARD_PREFS: TaskBoardPrefs = {
  groupMode: 'status',
  customLabelColumns: ['bug', 'feat', 'ops'],
}

export interface TaskFacetItem {
  value: string
  label: string
  count: number
}

export interface TaskFilterFacets {
  sources: TaskFacetItem[]
  repos: TaskFacetItem[]
  statuses: TaskFacetItem[]
  priorities: TaskFacetItem[]
  labels: TaskFacetItem[]
  assignees: TaskFacetItem[]
  milestones: TaskFacetItem[]
}

export interface ActiveFilterChip {
  key: string
  dimension:
    | 'source'
    | 'repo'
    | 'status'
    | 'priority'
    | 'label'
    | 'assignee'
    | 'milestone'
    | 'time'
    | 'query'
    | 'sort'
  value: string
  text: string
}

export const TASK_SOURCE_LABEL: Record<string, string> = {
  get builtin() {
    return t('workspace.source.builtin')
  },
  fernflow: 'FernFlow',
  trellis: 'Trellis',
  hybrid: 'FernFlow + Trellis',
  gitlab: 'GitLab',
  gitea: 'Gitea',
  github: 'GitHub',
  get local() {
    return t('workspace.source.local')
  },
}

export const TASK_STATUS_LABEL_MAP: Record<string, string> = {
  get in_progress() {
    return t('workspace.status.in_progress')
  },
  get doing() {
    return t('workspace.status.in_progress')
  },
  get planning() {
    return t('workspace.status.planning')
  },
  get todo() {
    return t('workspace.status.todo')
  },
  get blocked() {
    return t('workspace.status.blocked')
  },
  get review() {
    return t('workspace.status.review')
  },
  get completed() {
    return t('workspace.status.completed')
  },
  get done() {
    return t('workspace.status.completed')
  },
  get cancelled() {
    return t('workspace.status.cancelled')
  },
  get deferred() {
    return t('workspace.status.deferred')
  },
  get superseded() {
    return t('workspace.status.superseded')
  },
}

export const TASK_TIME_FIELD_LABEL: Record<TaskTimeField, string> = {
  get updated_at() {
    return t('workspace.timeField.updated_at')
  },
  get created_at() {
    return t('workspace.timeField.created_at')
  },
  get completed_at() {
    return t('workspace.timeField.completed_at')
  },
}

export const TASK_TIME_PRESET_LABEL: Record<TaskTimePreset, string> = {
  get all() {
    return t('workspace.timePreset.all')
  },
  get today() {
    return t('workspace.timePreset.today')
  },
  get '7d'() {
    return t('workspace.timePreset.7d')
  },
  get '30d'() {
    return t('workspace.timePreset.30d')
  },
  get month() {
    return t('workspace.timePreset.month')
  },
  get '90d'() {
    return t('workspace.timePreset.90d')
  },
  get '1y'() {
    return t('workspace.timePreset.1y')
  },
  get custom() {
    return t('workspace.timePreset.custom')
  },
}

export const TASK_SORT_LABEL: Record<TaskSortOrder, string> = {
  get default() {
    return t('workspace.sort.default')
  },
  get updated_desc() {
    return t('workspace.sort.updated_desc')
  },
  get created_desc() {
    return t('workspace.sort.created_desc')
  },
  get priority() {
    return t('workspace.sort.priority')
  },
}

/**
 * 判断当前是否处于「全部工作区」全局聚合视角。
 */
export function isAllWorkspaces(workspaceId: string): boolean {
  return workspaceId.trim() === ALL_WORKSPACES_ID
}

/**
 * 判断当前是否处于虚拟聚合视角（__all__ / __builtin__ / __local__ / __external__）。
 */
export function isAggregateWorkspace(workspaceId: string): boolean {
  const id = workspaceId.trim()
  return (
    id === ALL_WORKSPACES_ID ||
    id === BUILTIN_WORKSPACES_ID ||
    id === LOCAL_WORKSPACES_ID ||
    id === EXTERNAL_WORKSPACES_ID
  )
}

/**
 * 判断某个工作区摘要是否属于内置原生可写工作区（builtin）。
 */
export function isBuiltinWorkspace(ws: Pick<WorkspaceSummary, 'kind' | 'source_mode'>): boolean {
  const mode = (ws.source_mode ?? '').trim().toLowerCase()
  if (mode === 'builtin') {
    return true
  }
  return (ws.kind ?? '').trim().toLowerCase() === 'builtin'
}

/**
 * 判断某个工作区摘要是否属于外部 Issue 任务源（GitLab / Gitea / GitHub）。
 */
export function isExternalWorkspace(ws: Pick<WorkspaceSummary, 'kind' | 'source_mode'>): boolean {
  const mode = (ws.source_mode ?? '').trim().toLowerCase()
  if (mode === 'external') {
    return true
  }
  const kind = (ws.kind ?? '').trim().toLowerCase()
  return kind === 'gitlab' || kind === 'gitea' || kind === 'github'
}

const EXTERNAL_SOURCE_KINDS = new Set(['gitlab', 'gitea', 'github'])

function cleanRelativeSegment(raw?: string): string {
  const normalized = (raw ?? '')
    .trim()
    .replaceAll('\\', '/')
    .replace(/^\/+|\/+$/g, '')
  if (!normalized || normalized === '.') {
    return ''
  }
  return normalized
}

/**
 * 为本地/远端同步工作区中的任务、规范或路线图拼接带项目前缀的相对路径，
 * 例如 `agents/askify/.fernflow/tasks/12-23-foo` 或 `agents/askify/.fernflow/tasks/12-23-foo/prd.md`。
 * 外部 Issue 源（GitLab / Gitea / GitHub）与内置项目（builtin）无本地文件系统目录，返回空字符串。
 */
export function buildWorkspaceRelativePath(params: {
  kind: 'task' | 'spec' | 'roadmap'
  workspace?: Pick<WorkspaceSummary, 'kind' | 'source_mode' | 'rel_path' | 'data_dir_name'> | null
  task?: Pick<WorkspaceTaskNode, 'source_kind' | 'rel_dir' | 'dir_name'> | null
  docPath?: string
}): string {
  const { kind, workspace, task, docPath } = params
  if (workspace && (isBuiltinWorkspace(workspace) || isExternalWorkspace(workspace))) {
    return ''
  }
  const taskSource = (task?.source_kind ?? '').trim().toLowerCase()
  if (taskSource === 'builtin' || EXTERNAL_SOURCE_KINDS.has(taskSource)) {
    return ''
  }

  let dataDir = cleanRelativeSegment(workspace?.data_dir_name)
  if (!dataDir) {
    if (taskSource === 'fernflow' || workspace?.kind === 'fernflow') {
      dataDir = '.fernflow'
    } else if (taskSource === 'trellis' || workspace?.kind === 'trellis') {
      dataDir = '.trellis'
    }
  }
  if (!dataDir) {
    return ''
  }

  const subRoot = kind === 'task' ? 'tasks' : kind === 'spec' ? 'spec' : 'roadmaps'
  const leaf =
    cleanRelativeSegment(docPath) ||
    (kind === 'task' ? cleanRelativeSegment(task?.rel_dir || task?.dir_name) : '')
  if (!leaf) {
    return ''
  }

  const wsPrefix = cleanRelativeSegment(workspace?.rel_path)
  return [wsPrefix, dataDir, subRoot, leaf].filter(Boolean).join('/')
}

/**
 * 按任务形态将工作区列表拆分为「内置项目」「本地工作区」「外部 Issues」三个独立分区。
 */
export function partitionWorkspaces(workspaces: readonly WorkspaceSummary[]): {
  builtin: WorkspaceSummary[]
  local: WorkspaceSummary[]
  external: WorkspaceSummary[]
} {
  const builtin: WorkspaceSummary[] = []
  const local: WorkspaceSummary[] = []
  const external: WorkspaceSummary[] = []
  for (const ws of workspaces) {
    if (isBuiltinWorkspace(ws)) {
      builtin.push(ws)
    } else if (isExternalWorkspace(ws)) {
      external.push(ws)
    } else {
      local.push(ws)
    }
  }
  return { builtin, local, external }
}

/**
 * 计算任务页当前应展示的可见分区列表（类 Orca 按需显隐）：
 * - 内置项目（builtin）始终可见并位于首位；
 * - 本地工作区（local）与外部 Issues（external）仅在配置并存在可见成员时才展示。
 */
export function resolveVisiblePartitions(
  workspaces: readonly WorkspaceSummary[],
): WorkspacePartition[] {
  const { local, external } = partitionWorkspaces(workspaces)
  const visible: WorkspacePartition[] = ['builtin']
  if (local.length > 0) {
    visible.push('local')
  }
  if (external.length > 0) {
    visible.push('external')
  }
  return visible
}

/**
 * 计算当前实际生效的任务分区：
 * - 若请求的分区仍可用（builtin 恒可用；local / external 需存在成员），保持原分区；
 * - 否则安全回退到 builtin（不出现空分区或卡死）。
 */
export function resolveEffectivePartition(
  requested: WorkspacePartition,
  workspaces: readonly WorkspaceSummary[],
): WorkspacePartition {
  const { local, external } = partitionWorkspaces(workspaces)
  if (requested === 'local') {
    return local.length > 0 ? 'local' : 'builtin'
  }
  if (requested === 'external') {
    return external.length > 0 ? 'external' : 'builtin'
  }
  return 'builtin'
}

/**
 * 计算某个分区（builtin / local / external）下的默认或回退选中工作区 ID：
 * - 分区为空时返回空串；
 * - 已有合法选中值（具体成员或对应分区聚合 ID）时保持不变；
 * - 存在多个成员时默认进入该分区聚合视角（__builtin__ / __local__ / __external__），单成员则直接选中该成员。
 */
export function resolvePartitionWorkspaceId(
  partition: WorkspacePartition,
  workspaces: readonly WorkspaceSummary[],
  currentId = '',
): string {
  const { builtin, local, external } = partitionWorkspaces(workspaces)
  const slice = partition === 'builtin' ? builtin : partition === 'external' ? external : local
  const aggregateId =
    partition === 'builtin'
      ? BUILTIN_WORKSPACES_ID
      : partition === 'external'
        ? EXTERNAL_WORKSPACES_ID
        : LOCAL_WORKSPACES_ID
  if (slice.length === 0) {
    return ''
  }
  const trimmed = currentId.trim()
  if (trimmed === aggregateId) {
    return slice.length > 1 ? aggregateId : slice[0].id
  }
  if (trimmed && slice.some((w) => w.id === trimmed)) {
    return trimmed
  }
  return slice.length > 1 ? aggregateId : slice[0].id
}

/**
 * 计算工作区观测台的默认/回退选中工作区：
 * - 无工作区时返回空串；
 * - 已有合法选中值（具体工作区或全局 __all__）时保持不变；
 * - 存在多个工作区且未选中/失效时默认进入「全部工作区」全局视角，仅单仓时直接进入该仓库。
 */
export function resolveDefaultWorkspaceId(
  workspaces: readonly WorkspaceSummary[],
  currentId = '',
): string {
  if (workspaces.length === 0) {
    return ''
  }
  const trimmed = currentId.trim()
  if (trimmed === ALL_WORKSPACES_ID) {
    return workspaces.length > 1 ? ALL_WORKSPACES_ID : workspaces[0].id
  }
  if (trimmed && workspaces.some((w) => w.id === trimmed)) {
    return trimmed
  }
  return workspaces.length > 1 ? ALL_WORKSPACES_ID : workspaces[0].id
}

/**
 * 生成跨仓全局视角下唯一稳定的任务键，避免不同仓库存在同名任务目录时发生 key 碰撞。
 */
export function getTaskUniqueKey(
  task: Pick<WorkspaceTaskNode, 'workspace_id' | 'rel_dir' | 'dir_name'>,
): string {
  return `${task.workspace_id ?? ''}:${task.rel_dir || task.dir_name}`
}

/**
 * 生成跨仓全局视角下唯一稳定的 Spec 键。
 */
export function getSpecUniqueKey(doc: Pick<WorkspaceSpecDoc, 'workspace_id' | 'rel_path'>): string {
  return `${doc.workspace_id ?? ''}:${doc.rel_path}`
}

/**
 * 格式化字节大小为紧凑易读字符串（KB / MB）。
 */
export function formatBytesCompact(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B'
  }
  if (bytes < 1024) {
    return `${Math.round(bytes)} B`
  }
  if (bytes < 1024 * 1024) {
    return `${(bytes / 1024).toFixed(1)} KB`
  }
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

/**
 * 安全校验外部任务跳转链接，仅允许 http/https 协议，拦截 javascript: 等危险 URL。
 */
export function isSafeExternalUrl(raw?: string): boolean {
  if (!raw?.trim()) {
    return false
  }
  try {
    const parsed = new URL(raw.trim())
    return parsed.protocol === 'http:' || parsed.protocol === 'https:'
  } catch {
    return false
  }
}

/**
 * 返回任务来源类型标识（小写归一化，缺省回退 local）。
 */
export function getEffectiveTaskSource(task: Pick<WorkspaceTaskNode, 'source_kind'>): string {
  const s = (task.source_kind ?? '').trim().toLowerCase()
  return s || 'local'
}

/**
 * 返回任务来源的可读中文/品牌显示名称。
 */
export function getSourceDisplayLabel(sourceKind?: string): string {
  const key = (sourceKind ?? '').trim().toLowerCase()
  if (!key) {
    return t('workspace.source.localShort')
  }
  return TASK_SOURCE_LABEL[key] ?? sourceKind ?? key
}

/**
 * 将 ISO 时间戳或日期串格式化为卡片紧凑展示（如 2026-12-20 14:30 或 2026-12-20）。
 */
export function formatTaskTimestamp(raw?: string): string {
  const s = (raw ?? '').trim()
  if (!s) {
    return ''
  }
  if (/^\d{4}-\d{2}-\d{2}$/.test(s)) {
    return s
  }
  const d = new Date(s)
  if (Number.isNaN(d.getTime())) {
    return s.slice(0, 16).replace('T', ' ')
  }
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  const hh = String(d.getHours()).padStart(2, '0')
  const mi = String(d.getMinutes()).padStart(2, '0')
  return `${yyyy}-${mm}-${dd} ${hh}:${mi}`
}

function formatLocalDate(d: Date): string {
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  const dd = String(d.getDate()).padStart(2, '0')
  return `${yyyy}-${mm}-${dd}`
}

function normalizeDateInput(raw: string): string {
  const trimmed = raw.trim()
  if (/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) {
    return trimmed
  }
  return ''
}

/**
 * 将时间快捷预设或自定义日期解析为闭区间边界 [sinceDate, untilDate]（YYYY-MM-DD）。
 * 与后端 SQLite substr(col, 1, 10) 日期过滤口径保持 100% 一致。
 */
export function resolveTimeRangeBounds(
  preset: TaskTimePreset,
  since = '',
  until = '',
  now: Date = new Date(),
): { sinceDate: string; untilDate: string } {
  const today = formatLocalDate(now)
  switch (preset) {
    case 'today':
      return { sinceDate: today, untilDate: today }
    case '7d': {
      const start = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 6)
      return { sinceDate: formatLocalDate(start), untilDate: today }
    }
    case '30d': {
      const start = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 29)
      return { sinceDate: formatLocalDate(start), untilDate: today }
    }
    case 'month': {
      const start = new Date(now.getFullYear(), now.getMonth(), 1)
      return { sinceDate: formatLocalDate(start), untilDate: today }
    }
    case '90d': {
      const start = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 89)
      return { sinceDate: formatLocalDate(start), untilDate: today }
    }
    case '1y': {
      const start = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 364)
      return { sinceDate: formatLocalDate(start), untilDate: today }
    }
    case 'custom': {
      let s = normalizeDateInput(since)
      let u = normalizeDateInput(until)
      if (s && u && s > u) {
        const tmp = s
        s = u
        u = tmp
      }
      return { sinceDate: s, untilDate: u }
    }
    default:
      return { sinceDate: '', untilDate: '' }
  }
}

/**
 * 提取任务在指定时间维度下的可比较日期键（YYYY-MM-DD）。
 */
export function extractTaskDateKey(
  task: Pick<WorkspaceTaskNode, 'updated_at' | 'created_at' | 'completed_at'>,
  timeField: TaskTimeField = 'updated_at',
): string {
  let raw = ''
  if (timeField === 'created_at') {
    raw = task.created_at ?? ''
  } else if (timeField === 'completed_at') {
    raw = task.completed_at ?? ''
  } else {
    raw = task.updated_at || task.completed_at || task.created_at || ''
  }
  const trimmed = raw.trim()
  if (trimmed.length < 10) {
    return ''
  }
  const head = trimmed.slice(0, 10)
  return /^\d{4}-\d{2}-\d{2}$/.test(head) ? head : ''
}

function buildTaskSearchHaystack(task: WorkspaceTaskNode): string {
  return [
    task.workspace_name ?? '',
    task.workspace_id ?? '',
    task.source_kind ?? '',
    task.external_id ?? '',
    task.id,
    task.dir_name,
    task.rel_dir ?? '',
    task.title,
    task.description ?? '',
    task.scope ?? '',
    task.priority ?? '',
    task.author ?? '',
    task.assignee ?? '',
    task.milestone ?? '',
    ...(task.labels ?? []),
    ...(task.repos ?? []),
  ]
    .join(' ')
    .toLowerCase()
}

/**
 * 提取任务所属的仓库路径列表（大小写去重）：
 * - 优先纳入任务自身的 repos 字段（本地多仓 meta.fernflow.repos 或已投影仓库路径）；
 * - 若存在带项目前缀的 external_id（如 group/repo#123），自动提取 # 之前的仓库路径；
 * - 若以上均为空且为本地任务，则自动回退到所属本地工作区名称（如 apps/xdl、dev-workspace），使单仓工作区任务也能按仓库筛选。
 */
export function extractTaskRepos(
  task: Pick<WorkspaceTaskNode, 'repos' | 'external_id' | 'source_kind' | 'workspace_name'>,
): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  const push = (raw?: string) => {
    const trimmed = (raw ?? '').trim()
    if (!trimmed) {
      return
    }
    const key = trimmed.toLowerCase()
    if (seen.has(key)) {
      return
    }
    seen.add(key)
    out.push(trimmed)
  }
  for (const r of task.repos ?? []) {
    push(r)
  }
  const eid = (task.external_id ?? '').trim()
  const hashIdx = eid.indexOf('#')
  if (hashIdx > 0) {
    push(eid.slice(0, hashIdx))
  }
  if (out.length === 0) {
    const src = (task.source_kind ?? '').trim().toLowerCase()
    const isExternal = src === 'gitlab' || src === 'gitea' || src === 'github'
    if (!isExternal && task.workspace_name) {
      push(task.workspace_name)
    }
  }
  return out
}

/**
 * 判断单条任务是否满足多维多选筛选与时间范围条件。
 */
export function matchesTaskFilter(
  task: WorkspaceTaskNode,
  filter: TaskFilterState,
  now: Date = new Date(),
): boolean {
  if (filter.sources.length > 0) {
    const src = getEffectiveTaskSource(task)
    if (!filter.sources.some((s) => s.toLowerCase() === src)) {
      return false
    }
  }

  if (filter.repos.length > 0) {
    const taskRepos = extractTaskRepos(task).map((r) => r.toLowerCase())
    if (!filter.repos.some((selected) => taskRepos.includes(selected.trim().toLowerCase()))) {
      return false
    }
  }

  if (filter.statuses.length > 0) {
    const st = (task.status ?? '').trim().toLowerCase()
    if (!filter.statuses.some((s) => s.toLowerCase() === st)) {
      return false
    }
  }

  if (filter.priorities.length > 0) {
    const prio = (task.priority ?? '').trim().toUpperCase() || 'NONE'
    if (!filter.priorities.some((p) => p.toUpperCase() === prio)) {
      return false
    }
  }

  if (filter.labels.length > 0) {
    const taskLabels = (task.labels ?? []).map((l) => l.trim().toLowerCase())
    if (!filter.labels.some((selected) => taskLabels.includes(selected.trim().toLowerCase()))) {
      return false
    }
  }

  if (filter.assignees.length > 0) {
    const assignee = (task.assignee ?? '').trim().toLowerCase()
    const matched = filter.assignees.some((selected) => {
      if (selected === UNASSIGNED_FILTER_VALUE) {
        return assignee === ''
      }
      return assignee !== '' && assignee === selected.trim().toLowerCase()
    })
    if (!matched) {
      return false
    }
  }

  if (filter.milestones.length > 0) {
    const ms = (task.milestone ?? '').trim().toLowerCase()
    if (!ms || !filter.milestones.some((selected) => selected.trim().toLowerCase() === ms)) {
      return false
    }
  }

  const { sinceDate, untilDate } = resolveTimeRangeBounds(
    filter.timePreset,
    filter.since,
    filter.until,
    now,
  )
  if (sinceDate || untilDate) {
    const dateKey = extractTaskDateKey(task, filter.timeField)
    if (!dateKey) {
      return false
    }
    if (sinceDate && dateKey < sinceDate) {
      return false
    }
    if (untilDate && dateKey > untilDate) {
      return false
    }
  }

  const q = filter.query.trim().toLowerCase()
  if (q && !buildTaskSearchHaystack(task).includes(q)) {
    return false
  }

  return true
}

function priorityRank(priority?: string): number {
  switch ((priority ?? '').trim().toUpperCase()) {
    case 'P0':
      return 0
    case 'P1':
      return 1
    case 'P2':
      return 2
    case 'P3':
      return 3
    default:
      return 4
  }
}

function effectiveUpdatedString(task: WorkspaceTaskNode): string {
  return (task.updated_at || task.completed_at || task.created_at || '').trim()
}

/**
 * 按选定排序规则对任务列表返回排序后的新切片（不修改入参）。
 */
export function sortTasks(
  tasks: readonly WorkspaceTaskNode[],
  sort: TaskSortOrder,
): WorkspaceTaskNode[] {
  const list = [...tasks]
  if (sort === 'default') {
    return list
  }
  list.sort((a, b) => {
    if (sort === 'priority') {
      const diff = priorityRank(a.priority) - priorityRank(b.priority)
      if (diff !== 0) {
        return diff
      }
      return effectiveUpdatedString(b).localeCompare(effectiveUpdatedString(a))
    }
    if (sort === 'created_desc') {
      const diff = (b.created_at ?? '').localeCompare(a.created_at ?? '')
      if (diff !== 0) {
        return diff
      }
      return (b.dir_name ?? '').localeCompare(a.dir_name ?? '')
    }
    // updated_desc
    const diff = effectiveUpdatedString(b).localeCompare(effectiveUpdatedString(a))
    if (diff !== 0) {
      return diff
    }
    return (b.dir_name ?? '').localeCompare(a.dir_name ?? '')
  })
  return list
}

/**
 * 对扁平任务列表执行多维多选筛选与排序。
 */
export function filterTasksMulti(
  tasks: readonly WorkspaceTaskNode[],
  filter: TaskFilterState,
  now: Date = new Date(),
): WorkspaceTaskNode[] {
  const matched = (tasks ?? []).filter((t) => matchesTaskFilter(t, filter, now))
  return sortTasks(matched, filter.sort)
}

/**
 * 按多维多选筛选条件递归过滤任务树：若子任务命中，自动保留父节点以维持层级上下文。
 */
export function filterTaskTreeMulti(
  nodes: readonly WorkspaceTaskNode[],
  filter: TaskFilterState,
  now: Date = new Date(),
): WorkspaceTaskNode[] {
  const visit = (node: WorkspaceTaskNode): WorkspaceTaskNode | null => {
    const filteredChildren = (node.children ?? [])
      .map(visit)
      .filter((n): n is WorkspaceTaskNode => n !== null)

    const selfMatched = matchesTaskFilter(node, filter, now)
    if (!selfMatched && filteredChildren.length === 0) {
      return null
    }
    return {
      ...node,
      children: sortTasks(filteredChildren, filter.sort),
    }
  }

  const roots = (nodes ?? []).map(visit).filter((n): n is WorkspaceTaskNode => n !== null)
  return sortTasks(roots, filter.sort)
}

/**
 * 判断当前是否激活了任意筛选或非默认排序条件。
 */
export function hasActiveTaskFilters(filter: TaskFilterState): boolean {
  return (
    filter.query.trim() !== '' ||
    filter.sources.length > 0 ||
    filter.repos.length > 0 ||
    filter.statuses.length > 0 ||
    filter.priorities.length > 0 ||
    filter.labels.length > 0 ||
    filter.assignees.length > 0 ||
    filter.milestones.length > 0 ||
    filter.timePreset !== 'all' ||
    filter.sort !== 'default'
  )
}

/**
 * 生成筛选栏独立次行展示的可点删已选条件芯片列表。
 */
export function buildActiveFilterChips(filter: TaskFilterState): ActiveFilterChip[] {
  const chips: ActiveFilterChip[] = []

  if (filter.timePreset !== 'all') {
    const fieldLabel = TASK_TIME_FIELD_LABEL[filter.timeField]
    if (filter.timePreset === 'custom') {
      const range =
        filter.since && filter.until
          ? filter.since === filter.until
            ? filter.since
            : `${filter.since} ~ ${filter.until}`
          : filter.since
            ? t('workspace.dateFrom', { date: filter.since })
            : filter.until
              ? t('workspace.dateUntil', { date: filter.until })
              : t('workspace.dateUnselected')
      chips.push({
        key: 'time',
        dimension: 'time',
        value: 'custom',
        text: `${fieldLabel}: ${range}`,
      })
    } else {
      chips.push({
        key: 'time',
        dimension: 'time',
        value: filter.timePreset,
        text: `${fieldLabel}: ${TASK_TIME_PRESET_LABEL[filter.timePreset]}`,
      })
    }
  }

  for (const s of filter.sources) {
    chips.push({
      key: `source:${s}`,
      dimension: 'source',
      value: s,
      text: t('workspace.chip.source', { value: getSourceDisplayLabel(s) }),
    })
  }
  for (const r of filter.repos) {
    chips.push({
      key: `repo:${r}`,
      dimension: 'repo',
      value: r,
      text: t('workspace.chip.repo', { value: r }),
    })
  }
  for (const st of filter.statuses) {
    chips.push({
      key: `status:${st}`,
      dimension: 'status',
      value: st,
      text: t('workspace.chip.status', {
        value: TASK_STATUS_LABEL_MAP[st.toLowerCase()] ?? st,
      }),
    })
  }
  for (const p of filter.priorities) {
    chips.push({
      key: `priority:${p}`,
      dimension: 'priority',
      value: p,
      text: t('workspace.chip.priority', {
        value: p === 'NONE' ? t('workspace.noPriority') : p,
      }),
    })
  }
  for (const l of filter.labels) {
    chips.push({
      key: `label:${l}`,
      dimension: 'label',
      value: l,
      text: t('workspace.chip.label', { value: l }),
    })
  }
  for (const a of filter.assignees) {
    chips.push({
      key: `assignee:${a}`,
      dimension: 'assignee',
      value: a,
      text: t('workspace.chip.assignee', {
        value: a === UNASSIGNED_FILTER_VALUE ? t('workspace.unassigned') : a,
      }),
    })
  }
  for (const m of filter.milestones) {
    chips.push({
      key: `milestone:${m}`,
      dimension: 'milestone',
      value: m,
      text: t('workspace.chip.milestone', { value: m }),
    })
  }
  if (filter.sort !== 'default') {
    chips.push({
      key: `sort:${filter.sort}`,
      dimension: 'sort',
      value: filter.sort,
      text: t('workspace.chip.sort', { value: TASK_SORT_LABEL[filter.sort] }),
    })
  }
  if (filter.query.trim()) {
    chips.push({
      key: 'query',
      dimension: 'query',
      value: filter.query.trim(),
      text: t('workspace.chip.query', { value: filter.query.trim() }),
    })
  }
  return chips
}

/**
 * 从当前任务集合自动聚合全部可用筛选维度选项（按频次/稳定序排序）。
 */
export function collectTaskFilterFacets(tasks: readonly WorkspaceTaskNode[]): TaskFilterFacets {
  const sourceCounts = new Map<string, number>()
  const repoCounts = new Map<string, { display: string; count: number }>()
  const statusCounts = new Map<string, number>()
  const priorityCounts = new Map<string, number>()
  const labelCounts = new Map<string, { display: string; count: number }>()
  const assigneeCounts = new Map<string, { display: string; count: number }>()
  const milestoneCounts = new Map<string, { display: string; count: number }>()
  let unassignedCount = 0

  for (const task of tasks ?? []) {
    const src = getEffectiveTaskSource(task)
    sourceCounts.set(src, (sourceCounts.get(src) ?? 0) + 1)

    for (const repo of extractTaskRepos(task)) {
      const key = repo.toLowerCase()
      const existing = repoCounts.get(key)
      if (existing) {
        existing.count++
      } else {
        repoCounts.set(key, { display: repo, count: 1 })
      }
    }

    const st = (task.status ?? '').trim().toLowerCase()
    if (st) {
      statusCounts.set(st, (statusCounts.get(st) ?? 0) + 1)
    }

    const prio = (task.priority ?? '').trim().toUpperCase() || 'NONE'
    priorityCounts.set(prio, (priorityCounts.get(prio) ?? 0) + 1)

    for (const rawLabel of task.labels ?? []) {
      const trimmed = rawLabel.trim()
      if (!trimmed) {
        continue
      }
      const key = trimmed.toLowerCase()
      const existing = labelCounts.get(key)
      if (existing) {
        existing.count++
      } else {
        labelCounts.set(key, { display: trimmed, count: 1 })
      }
    }

    const assignee = (task.assignee ?? '').trim()
    if (!assignee) {
      unassignedCount++
    } else {
      const key = assignee.toLowerCase()
      const existing = assigneeCounts.get(key)
      if (existing) {
        existing.count++
      } else {
        assigneeCounts.set(key, { display: assignee, count: 1 })
      }
    }

    const milestone = (task.milestone ?? '').trim()
    if (milestone) {
      const key = milestone.toLowerCase()
      const existing = milestoneCounts.get(key)
      if (existing) {
        existing.count++
      } else {
        milestoneCounts.set(key, { display: milestone, count: 1 })
      }
    }
  }

  const sources: TaskFacetItem[] = Array.from(sourceCounts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([value, count]) => ({ value, label: getSourceDisplayLabel(value), count }))

  const repos: TaskFacetItem[] = Array.from(repoCounts.values())
    .sort((a, b) => b.count - a.count || a.display.localeCompare(b.display))
    .map(({ display, count }) => ({ value: display, label: display, count }))

  const statusOrder = [
    'in_progress',
    'planning',
    'todo',
    'blocked',
    'review',
    'completed',
    'done',
    'deferred',
    'cancelled',
    'superseded',
  ]
  const statuses: TaskFacetItem[] = Array.from(statusCounts.entries())
    .sort((a, b) => {
      const ia = statusOrder.indexOf(a[0])
      const ib = statusOrder.indexOf(b[0])
      if (ia !== -1 || ib !== -1) {
        return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib)
      }
      return b[1] - a[1]
    })
    .map(([value, count]) => ({ value, label: TASK_STATUS_LABEL_MAP[value] ?? value, count }))

  const prioOrder = ['P0', 'P1', 'P2', 'P3', 'NONE']
  const priorities: TaskFacetItem[] = Array.from(priorityCounts.entries())
    .sort((a, b) => prioOrder.indexOf(a[0]) - prioOrder.indexOf(b[0]))
    .map(([value, count]) => ({
      value,
      label: value === 'NONE' ? t('workspace.noPriority') : value,
      count,
    }))

  const labels: TaskFacetItem[] = Array.from(labelCounts.values())
    .sort((a, b) => b.count - a.count || a.display.localeCompare(b.display))
    .map(({ display, count }) => ({ value: display, label: display, count }))

  const assignees: TaskFacetItem[] = Array.from(assigneeCounts.values())
    .sort((a, b) => b.count - a.count || a.display.localeCompare(b.display))
    .map(({ display, count }) => ({ value: display, label: display, count }))

  if (unassignedCount > 0) {
    assignees.push({
      value: UNASSIGNED_FILTER_VALUE,
      label: t('workspace.unassigned'),
      count: unassignedCount,
    })
  }

  const milestones: TaskFacetItem[] = Array.from(milestoneCounts.values())
    .sort((a, b) => b.count - a.count || a.display.localeCompare(b.display))
    .map(({ display, count }) => ({ value: display, label: display, count }))

  return { sources, repos, statuses, priorities, labels, assignees, milestones }
}

/**
 * 将层级任务树展平为带深度标记的列表，便于渲染并保留父子缩进。
 */
export function flattenTaskTree(nodes: WorkspaceTaskNode[], depth = 0): FlattenedTaskRow[] {
  const rows: FlattenedTaskRow[] = []
  for (const node of nodes ?? []) {
    rows.push({ node, depth })
    if (node.children && node.children.length > 0) {
      rows.push(...flattenTaskTree(node.children, depth + 1))
    }
  }
  return rows
}

/**
 * 将任务状态归一到 4 个标准看板列（兼容 FernFlow 与 Trellis 状态命名）。
 */
export function mapStatusToKanbanColumn(status: string): KanbanColumnKey {
  switch (status.trim().toLowerCase()) {
    case 'in_progress':
    case 'doing':
      return 'in_progress'
    case 'blocked':
    case 'review':
      return 'blocked'
    case 'completed':
    case 'done':
    case 'cancelled':
    case 'deferred':
    case 'superseded':
      return 'completed'
    default:
      return 'todo'
  }
}

/**
 * 将任务列表分组为 4 列状态看板（待办 / 进行中 / 阻塞与待审 / 已完成），支持字符串关键词或完整多维筛选。
 */
export function groupTasksIntoKanbanColumns(
  tasks: WorkspaceTaskNode[],
  filterOrQuery: string | TaskFilterState = '',
  now: Date = new Date(),
): KanbanColumn[] {
  const filter: TaskFilterState =
    typeof filterOrQuery === 'string'
      ? { ...DEFAULT_TASK_FILTER, query: filterOrQuery }
      : filterOrQuery

  const filtered = filterTasksMulti(tasks, filter, now)
  const cols: Record<KanbanColumnKey, WorkspaceTaskNode[]> = {
    todo: [],
    in_progress: [],
    blocked: [],
    completed: [],
  }

  for (const task of filtered) {
    cols[mapStatusToKanbanColumn(task.status)].push(task)
  }

  return [
    { key: 'todo', label: t('workspace.kanban.todo'), items: cols.todo },
    { key: 'in_progress', label: t('workspace.kanban.in_progress'), items: cols.in_progress },
    { key: 'blocked', label: t('workspace.kanban.blocked'), items: cols.blocked },
    { key: 'completed', label: t('workspace.kanban.completed'), items: cols.completed },
  ]
}

function labelMatchesColumn(taskLabel: string, colLabel: string): boolean {
  const a = taskLabel.trim().toLowerCase()
  const b = colLabel.trim().toLowerCase()
  if (!a || !b) {
    return false
  }
  if (a === b) {
    return true
  }
  // 兼容 GitLab Scoped Label（如 type::bug 匹配 bug 列）
  const scopedIdx = a.lastIndexOf('::')
  if (scopedIdx >= 0 && a.slice(scopedIdx + 2).trim() === b) {
    return true
  }
  return false
}

/**
 * 解析逗号/换行分隔的自定义标签列文本，去重并保留顺序。
 */
export function parseCustomLabelList(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[,，;\n]+/)) {
    const cleaned = part.trim()
    if (!cleaned) {
      continue
    }
    const key = cleaned.toLowerCase()
    if (seen.has(key)) {
      continue
    }
    seen.add(key)
    out.push(cleaned)
  }
  return out
}

/**
 * 按用户配置的标签列横向分组看板，未命中任何配置标签的任务统一归入「其他」列。
 * 每条任务按配置列顺序落入首个匹配列，保证计数清晰不重复。
 */
export function groupTasksIntoLabelColumns(
  tasks: readonly WorkspaceTaskNode[],
  customLabels: readonly string[],
): LabelKanbanColumn[] {
  const normalizedCols: string[] = []
  const seen = new Set<string>()
  for (const raw of customLabels) {
    const trimmed = raw.trim()
    if (!trimmed) {
      continue
    }
    const key = trimmed.toLowerCase()
    if (seen.has(key)) {
      continue
    }
    seen.add(key)
    normalizedCols.push(trimmed)
  }

  const buckets: LabelKanbanColumn[] = normalizedCols.map((label) => ({
    key: `label:${label.toLowerCase()}`,
    label,
    items: [],
  }))
  const otherBucket: LabelKanbanColumn = {
    key: 'other',
    label: t('workspace.otherColumn'),
    isOther: true,
    items: [],
  }

  for (const task of tasks ?? []) {
    const taskLabels = task.labels ?? []
    let matchedCol: LabelKanbanColumn | undefined
    for (const col of buckets) {
      if (taskLabels.some((tl) => labelMatchesColumn(tl, col.label))) {
        matchedCol = col
        break
      }
    }
    if (matchedCol) {
      matchedCol.items.push(task)
    } else {
      otherBucket.items.push(task)
    }
  }

  return [...buckets, otherBucket]
}

/**
 * 读取本地持久化的任务看板偏好（分组模式与自定义标签列）。
 */
export function loadTaskBoardPrefs(): TaskBoardPrefs {
  if (typeof window === 'undefined') {
    return { ...DEFAULT_TASK_BOARD_PREFS }
  }
  try {
    const raw = window.localStorage.getItem(TASK_BOARD_PREFS_STORAGE_KEY)
    if (!raw) {
      return { ...DEFAULT_TASK_BOARD_PREFS }
    }
    const parsed = JSON.parse(raw) as Partial<TaskBoardPrefs>
    const groupMode: KanbanGroupMode = parsed.groupMode === 'label' ? 'label' : 'status'
    const cols = Array.isArray(parsed.customLabelColumns)
      ? parseCustomLabelList(
          parsed.customLabelColumns.filter((v): v is string => typeof v === 'string').join(','),
        )
      : DEFAULT_TASK_BOARD_PREFS.customLabelColumns
    return {
      groupMode,
      customLabelColumns: cols.length > 0 ? cols : [...DEFAULT_TASK_BOARD_PREFS.customLabelColumns],
    }
  } catch {
    return { ...DEFAULT_TASK_BOARD_PREFS }
  }
}

/**
 * 持久化任务看板偏好到 localStorage。
 */
export function saveTaskBoardPrefs(prefs: TaskBoardPrefs): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.setItem(TASK_BOARD_PREFS_STORAGE_KEY, JSON.stringify(prefs))
  } catch {
    // ignore storage restriction
  }
}

/**
 * 按体检分榜（全部 / 待清洗 / 老格式 / 僵尸榜 / 易碎榜 / 热门榜）与搜索词筛选 Spec 列表。
 */
export function selectSpecDocs(
  report: WorkspaceSpecReport,
  tab: SpecFilterTab,
  query: string,
): WorkspaceSpecDoc[] {
  const allDocs = report?.docs ?? []
  let base: WorkspaceSpecDoc[]
  switch (tab) {
    case 'issues':
      base = allDocs.filter((d) => (d.issues?.length ?? 0) > 0)
      break
    case 'legacy':
      base = allDocs.filter((d) => Boolean(d.legacy_format))
      break
    case 'zombie':
      base = report?.zombie_specs ?? []
      break
    case 'fragile':
      base = report?.fragile_specs ?? []
      break
    case 'hot':
      base = report?.hot_specs ?? []
      break
    default:
      base = allDocs
      break
  }

  const q = query.trim().toLowerCase()
  if (!q) {
    return base
  }
  return base.filter((doc) => {
    const haystack = [
      doc.workspace_name ?? '',
      doc.workspace_id ?? '',
      doc.rel_path,
      doc.title,
      doc.status,
      doc.scope ?? '',
      ...(doc.repos ?? []),
      ...(doc.issues ?? []),
    ]
      .join(' ')
      .toLowerCase()
    return haystack.includes(q)
  })
}

/**
 * 判断一次 workspace.updated 增量通知是否影响当前正在查看的工作区：
 * - 当前处于「全部工作区」全局视角时，任意工作区变动均触发静默刷新；
 * - changedIds 为空/未指定时视为通配刷新（如重连补齐或后台批量同步）；
 * - 否则仅在包含 selectedWsId 时触发当前视图静默刷新。
 */
export function shouldRefreshWorkspace(
  selectedWsId: string,
  changedIds?: readonly string[],
): boolean {
  const id = selectedWsId.trim()
  if (!id) {
    return false
  }
  if (isAggregateWorkspace(id)) {
    return true
  }
  if (!changedIds || changedIds.length === 0) {
    return true
  }
  return changedIds.includes(id)
}

export interface PartitionViewState {
  selectedWorkspaceId: string
  taskScope: 'active' | 'archived'
  taskLayout: 'list' | 'kanban'
  taskFilter: TaskFilterState
  archiveMonth: string
}

export interface PersistedWorkspaceFilters {
  activePartition: WorkspacePartition
  subTab: 'tasks' | 'roadmaps' | 'specs' | 'telemetry'
  roadmapLayout: RoadmapLayoutMode
  specTab: SpecFilterTab
  specQuery: string
  partitions: Record<WorkspacePartition, PartitionViewState>
}

export function createDefaultPartitionViewState(): PartitionViewState {
  return {
    selectedWorkspaceId: '',
    taskScope: 'active',
    taskLayout: 'kanban',
    taskFilter: { ...DEFAULT_TASK_FILTER },
    archiveMonth: 'all',
  }
}

export const DEFAULT_PERSISTED_WORKSPACE_FILTERS: PersistedWorkspaceFilters = {
  activePartition: 'builtin',
  subTab: 'tasks',
  roadmapLayout: 'split',
  specTab: 'all',
  specQuery: '',
  partitions: {
    builtin: createDefaultPartitionViewState(),
    local: createDefaultPartitionViewState(),
    external: createDefaultPartitionViewState(),
  },
}

function sanitizeStringArray(raw: unknown): string[] {
  if (!Array.isArray(raw)) {
    return []
  }
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of raw) {
    if (typeof item !== 'string') {
      continue
    }
    const trimmed = item.trim()
    if (!trimmed || seen.has(trimmed)) {
      continue
    }
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

function normalizeTaskFilterState(raw: unknown): TaskFilterState {
  const tf = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const timeField: TaskTimeField =
    tf.timeField === 'created_at' || tf.timeField === 'completed_at' ? tf.timeField : 'updated_at'
  const timePreset: TaskTimePreset =
    tf.timePreset === 'today' ||
    tf.timePreset === '7d' ||
    tf.timePreset === '30d' ||
    tf.timePreset === 'month' ||
    tf.timePreset === '90d' ||
    tf.timePreset === '1y' ||
    tf.timePreset === 'custom'
      ? tf.timePreset
      : 'all'
  const sort: TaskSortOrder =
    tf.sort === 'updated_desc' || tf.sort === 'created_desc' || tf.sort === 'priority'
      ? tf.sort
      : 'default'
  return {
    query: typeof tf.query === 'string' ? tf.query : '',
    sources: sanitizeStringArray(tf.sources),
    repos: sanitizeStringArray(tf.repos),
    statuses: sanitizeStringArray(tf.statuses),
    priorities: sanitizeStringArray(tf.priorities),
    labels: sanitizeStringArray(tf.labels),
    assignees: sanitizeStringArray(tf.assignees),
    milestones: sanitizeStringArray(tf.milestones),
    timeField,
    timePreset,
    since: typeof tf.since === 'string' ? tf.since : '',
    until: typeof tf.until === 'string' ? tf.until : '',
    sort,
  }
}

function normalizePartitionViewState(raw: unknown): PartitionViewState {
  if (!raw || typeof raw !== 'object') {
    return createDefaultPartitionViewState()
  }
  const obj = raw as Record<string, unknown>
  return {
    selectedWorkspaceId:
      typeof obj.selectedWorkspaceId === 'string' ? obj.selectedWorkspaceId.trim() : '',
    taskScope: obj.taskScope === 'archived' ? 'archived' : 'active',
    taskLayout: obj.taskLayout === 'list' ? 'list' : 'kanban',
    archiveMonth:
      typeof obj.archiveMonth === 'string' && obj.archiveMonth.trim()
        ? obj.archiveMonth.trim()
        : 'all',
    taskFilter: normalizeTaskFilterState(obj.taskFilter),
  }
}

/**
 * 规范化工作区观测台持久化筛选状态：
 * 按「内置 / 本地工作区 / 外部 Issues」分区独立持久化选中源与筛选条件，切分区或切主 Tab 均零丢失、互不串台。
 */
export function normalizePersistedWorkspaceFilters(raw: unknown): PersistedWorkspaceFilters {
  const defaults: PersistedWorkspaceFilters = {
    activePartition: 'builtin',
    subTab: 'tasks',
    roadmapLayout: 'split',
    specTab: 'all',
    specQuery: '',
    partitions: {
      builtin: createDefaultPartitionViewState(),
      local: createDefaultPartitionViewState(),
      external: createDefaultPartitionViewState(),
    },
  }
  if (!raw || typeof raw !== 'object') {
    return defaults
  }
  const obj = raw as Record<string, unknown>
  const activePartition: WorkspacePartition =
    obj.activePartition === 'local'
      ? 'local'
      : obj.activePartition === 'external'
        ? 'external'
        : 'builtin'
  const subTab: PersistedWorkspaceFilters['subTab'] =
    obj.subTab === 'roadmaps' || obj.subTab === 'specs' || obj.subTab === 'telemetry'
      ? obj.subTab
      : 'tasks'
  const roadmapLayout: RoadmapLayoutMode = obj.roadmapLayout === 'board' ? 'board' : 'split'
  const specTab: SpecFilterTab =
    obj.specTab === 'issues' ||
    obj.specTab === 'legacy' ||
    obj.specTab === 'zombie' ||
    obj.specTab === 'fragile' ||
    obj.specTab === 'hot'
      ? obj.specTab
      : 'all'
  const specQuery = typeof obj.specQuery === 'string' ? obj.specQuery : ''

  const rawPartitions =
    obj.partitions && typeof obj.partitions === 'object'
      ? (obj.partitions as Record<string, unknown>)
      : null

  return {
    activePartition,
    subTab,
    roadmapLayout,
    specTab,
    specQuery,
    partitions: rawPartitions
      ? {
          builtin: normalizePartitionViewState(rawPartitions.builtin),
          local: normalizePartitionViewState(rawPartitions.local),
          external: normalizePartitionViewState(rawPartitions.external),
        }
      : defaults.partitions,
  }
}

/**
 * 读取本地持久化的工作区视图与筛选状态，解决切换主 Tab（待审/历史/设置）再切回时筛选丢失问题。
 */
export function loadPersistedWorkspaceFilters(): PersistedWorkspaceFilters {
  if (typeof window === 'undefined') {
    return normalizePersistedWorkspaceFilters(null)
  }
  try {
    const raw = window.localStorage.getItem(WORKSPACE_FILTER_STORAGE_KEY)
    if (!raw) {
      return normalizePersistedWorkspaceFilters(null)
    }
    return normalizePersistedWorkspaceFilters(JSON.parse(raw))
  } catch {
    return normalizePersistedWorkspaceFilters(null)
  }
}

/**
 * 保存工作区视图与筛选状态到 localStorage。
 */
export function savePersistedWorkspaceFilters(state: PersistedWorkspaceFilters): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.setItem(WORKSPACE_FILTER_STORAGE_KEY, JSON.stringify(state))
  } catch {
    // ignore storage restriction
  }
}

/**
 * 判断一条同步进度事件是否仍处于进行中（未进入 done / error 终态）。
 */
export function isSyncProgressRunning(ev: Pick<SyncProgressEvent, 'phase'>): boolean {
  return ev.phase !== 'done' && ev.phase !== 'error'
}

/**
 * 合并一条新的 SSE 同步进度事件到进度列表：
 * - 按 source_id 原地更新或插入头部；
 * - 当真实数据源开始执行（非 queued）时自动清除占位 __edge_wakeup__ 提示。
 */
export function upsertSyncProgressEvent(
  prev: readonly SyncProgressEvent[],
  incoming: SyncProgressEvent,
): SyncProgressEvent[] {
  const sourceId = (incoming.source_id || '').trim()
  if (!sourceId) {
    return [...prev]
  }
  const filtered = prev.filter((item) => {
    if (item.source_id === sourceId) {
      return false
    }
    if (
      sourceId !== '__edge_wakeup__' &&
      incoming.phase !== 'queued' &&
      item.source_id === '__edge_wakeup__'
    ) {
      return false
    }
    return true
  })
  return [incoming, ...filtered].slice(0, 8)
}

export interface RoadmapFilterOptions {
  source?: string
  showBaseline?: boolean
  hideCompleted?: boolean
  query?: string
}

export interface RoadmapStatusMeta {
  label: string
  bg: string
  fg: string
}

/**
 * 将路线图 / 里程碑状态映射为可读中文与主题语义色变量。
 */
export function getRoadmapStatusMeta(status?: string): RoadmapStatusMeta {
  switch ((status ?? '').trim().toLowerCase()) {
    case 'completed':
    case 'done':
      return {
        label: t('workspace.status.completed'),
        bg: 'var(--askify-positive-bg)',
        fg: 'var(--askify-positive)',
      }
    case 'active':
    case 'in_progress':
    case 'doing':
      return {
        label: t('workspace.status.in_progress'),
        bg: 'var(--askify-accent-soft)',
        fg: 'var(--askify-accent)',
      }
    case 'blocked':
      return {
        label: t('workspace.status.blocked'),
        bg: 'var(--askify-negative-bg)',
        fg: 'var(--askify-negative)',
      }
    case 'paused':
    case 'archived':
      return {
        label: t('workspace.status.archived'),
        bg: 'var(--askify-raised)',
        fg: 'var(--askify-muted)',
      }
    default:
      return {
        label: t('workspace.status.planning'),
        bg: 'var(--askify-warning-bg)',
        fg: 'var(--askify-warning)',
      }
  }
}

/**
 * 统计路线图集合中所有里程碑总数。
 */
export function countRoadmapMilestones(roadmaps?: readonly WorkspaceRoadmap[]): number {
  let total = 0
  for (const rm of roadmaps ?? []) {
    total += rm.milestones?.length ?? rm.milestone_count ?? 0
  }
  return total
}

/**
 * 生成跨仓全局视角下唯一稳定的路线图键。
 */
export function getRoadmapUniqueKey(rm: Pick<WorkspaceRoadmap, 'workspace_id' | 'id'>): string {
  return `${rm.workspace_id ?? ''}:${rm.id}`
}

/**
 * 判断单个里程碑是否已全部完成：
 * - 状态显式为 completed / done / archived，或
 * - 至少挂载了 1 个任务且已完成数达到总数，且无进行中任务（空里程碑不视为已完成）。
 */
export function isMilestoneCompleted(ms: WorkspaceRoadmapMilestone): boolean {
  const status = (ms.status ?? '').trim().toLowerCase()
  if (status === 'completed' || status === 'done' || status === 'archived') {
    return true
  }
  const total = ms.total_tasks ?? 0
  const completed = ms.completed_tasks ?? 0
  const inProgress = ms.in_progress_tasks ?? 0
  return total > 0 && completed >= total && inProgress === 0
}

/**
 * 判断整条路线图是否已全部完成：
 * - 状态显式为 completed / done / archived，或
 * - 至少挂载了 1 个任务且已完成数达到总数，且不存在仍有进行中任务的里程碑
 *   （刚建好尚未挂任务的空路线图不算已完成，避免新建即被隐藏或沉底）。
 */
export function isRoadmapCompleted(rm: WorkspaceRoadmap): boolean {
  const status = (rm.status ?? '').trim().toLowerCase()
  if (status === 'completed' || status === 'done' || status === 'archived') {
    return true
  }
  const total = rm.total_tasks ?? 0
  const completed = rm.completed_tasks ?? 0
  const hasInProgress = (rm.milestones ?? []).some((ms) => (ms.in_progress_tasks ?? 0) > 0)
  return total > 0 && completed >= total && !hasInProgress
}

/**
 * 计算路线图的活跃优先排序分桶权重：
 * - 0：进行中（未完成且含进行中任务/活跃里程碑/已有推进进度）
 * - 1：规划中或待开工（未完成的其他路线图）
 * - 2：已全部完成（自然沉底）
 */
export function getRoadmapSortBucket(rm: WorkspaceRoadmap): number {
  if (isRoadmapCompleted(rm)) {
    return 2
  }
  const hasActiveMilestone = (rm.milestones ?? []).some((ms) => {
    const st = (ms.status ?? '').trim().toLowerCase()
    return (ms.in_progress_tasks ?? 0) > 0 || st === 'in_progress' || st === 'active'
  })
  const status = (rm.status ?? '').trim().toLowerCase()
  if (hasActiveMilestone || status === 'in_progress' || (rm.completed_tasks ?? 0) > 0) {
    return 0
  }
  return 1
}

/**
 * 按「进行中 > 规划中 > 已全部完成」稳定排序路线图，同桶内保留原顺序，绝不打乱里程碑版本顺序。
 */
export function sortRoadmapsActiveFirst(roadmaps: readonly WorkspaceRoadmap[]): WorkspaceRoadmap[] {
  return [...roadmaps].sort((a, b) => getRoadmapSortBucket(a) - getRoadmapSortBucket(b))
}

/**
 * 按来源、基线开关、已完成开关与关键词过滤路线图及其里程碑/任务列表，
 * 并默认按「活跃优先、已全部完成沉底」稳定排序（各路线图内部里程碑严格保持原版本顺序）。
 */
export function filterRoadmaps(
  roadmaps: readonly WorkspaceRoadmap[],
  opts: RoadmapFilterOptions = {},
): WorkspaceRoadmap[] {
  const sourceFilter = (opts.source ?? 'all').trim().toLowerCase()
  const showBaseline = opts.showBaseline ?? true
  const hideCompleted = opts.hideCompleted ?? false
  const query = (opts.query ?? '').trim().toLowerCase()

  const out: WorkspaceRoadmap[] = []
  for (const rm of roadmaps ?? []) {
    const rmSource = (rm.source_kind ?? (rm.projected ? 'external' : 'fernflow'))
      .trim()
      .toLowerCase()
    if (sourceFilter && sourceFilter !== 'all' && rmSource !== sourceFilter) {
      continue
    }
    if (hideCompleted && isRoadmapCompleted(rm)) {
      continue
    }

    const roadmapMetaHit =
      !query ||
      [
        rm.workspace_name ?? '',
        rm.id,
        rm.slug ?? '',
        rm.title,
        rm.description ?? '',
        rm.scope ?? '',
        rm.naming ?? '',
        rmSource,
      ]
        .join(' ')
        .toLowerCase()
        .includes(query)

    const filteredMilestones = []
    for (const ms of rm.milestones ?? []) {
      if (!showBaseline && ms.is_baseline) {
        continue
      }
      if (hideCompleted && isMilestoneCompleted(ms)) {
        continue
      }
      if (!query) {
        filteredMilestones.push(ms)
        continue
      }
      const msMetaHit = [
        ms.id,
        ms.title,
        ms.target_version ?? '',
        ms.due_date ?? '',
        ms.acceptance ?? '',
        ms.description ?? '',
        ms.doc_section ?? '',
      ]
        .join(' ')
        .toLowerCase()
        .includes(query)

      if (msMetaHit || roadmapMetaHit) {
        filteredMilestones.push(ms)
        continue
      }

      const matchedTasks = (ms.resolved_tasks ?? []).filter((t) =>
        buildTaskSearchHaystack(t).includes(query),
      )
      if (matchedTasks.length > 0) {
        filteredMilestones.push({
          ...ms,
          resolved_tasks: matchedTasks,
        })
      }
    }

    if (filteredMilestones.length === 0) {
      continue
    }

    out.push({
      ...rm,
      milestones: filteredMilestones,
      milestone_count: filteredMilestones.length,
    })
  }

  return sortRoadmapsActiveFirst(out)
}
