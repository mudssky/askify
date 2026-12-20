import type {
  TaskBoardMappingConfig,
  TaskSourceKind,
  TaskSourceSummary,
  TaskSourceUpsertPayload,
} from './types'

export interface TaskSourceFormDraft {
  id?: string
  name: string
  kind: TaskSourceKind
  enabled: boolean
  baseUrl: string
  token: string
  hasExistingToken: boolean
  scopeAll: boolean
  scopeAssignedToMe: boolean
  scopeCreatedByMe: boolean
  projectIdsText: string
  groupIdsText: string
  filterLabelsText: string
  includeClosedDays: number
  includeSystemNotes: boolean
  pollIntervalSeconds: number
  statusTodoText: string
  statusInProgressText: string
  statusBlockedText: string
  statusCompletedText: string
  priorityP0Text: string
  priorityP1Text: string
  priorityP2Text: string
  priorityP3Text: string
}

/**
 * 解析逗号/中文逗号/分号/换行分隔的字符串列表，去重并保留顺序。
 */
export function parseCommaTokens(raw: string): string[] {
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
 * 将标签或 ID 列表格式化为易编辑的逗号分隔文本。
 */
export function formatCommaTokens(items?: readonly string[]): string {
  return (items ?? []).filter(Boolean).join(', ')
}

/**
 * 创建新增外部任务源时的默认表单草稿（默认勾选「指派给我 + 我创建的」）。
 */
export function createDefaultTaskSourceDraft(): TaskSourceFormDraft {
  return {
    name: '',
    kind: 'gitlab',
    enabled: true,
    baseUrl: '',
    token: '',
    hasExistingToken: false,
    scopeAll: false,
    scopeAssignedToMe: true,
    scopeCreatedByMe: true,
    projectIdsText: '',
    groupIdsText: '',
    filterLabelsText: '',
    includeClosedDays: 30,
    includeSystemNotes: false,
    pollIntervalSeconds: 180,
    statusTodoText: '',
    statusInProgressText: '',
    statusBlockedText: '',
    statusCompletedText: '',
    priorityP0Text: '',
    priorityP1Text: '',
    priorityP2Text: '',
    priorityP3Text: '',
  }
}

/**
 * 将服务端返回的脱敏数据源摘要转换为可编辑表单草稿（Token 留空并标记 hasExistingToken）。
 */
export function summaryToTaskSourceDraft(summary: TaskSourceSummary): TaskSourceFormDraft {
  const scopes = new Set((summary.scopes ?? []).map((s) => s.toLowerCase()))
  const isAll = scopes.has('all')
  const sl = summary.mapping?.status_labels
  const pl = summary.mapping?.priority_labels
  return {
    id: summary.id,
    name: summary.name,
    kind: summary.kind,
    enabled: summary.enabled,
    baseUrl: summary.base_url,
    token: '',
    hasExistingToken: summary.has_token,
    scopeAll: isAll,
    scopeAssignedToMe: !isAll && (scopes.size === 0 || scopes.has('assigned_to_me')),
    scopeCreatedByMe: !isAll && (scopes.size === 0 || scopes.has('created_by_me')),
    projectIdsText: formatCommaTokens(summary.project_ids),
    groupIdsText: formatCommaTokens(summary.group_ids),
    filterLabelsText: formatCommaTokens(summary.filter_labels),
    includeClosedDays: summary.include_closed_days ?? 30,
    includeSystemNotes: Boolean(summary.include_system_notes),
    pollIntervalSeconds: summary.poll_interval_seconds || 180,
    statusTodoText: formatCommaTokens(sl?.todo),
    statusInProgressText: formatCommaTokens(sl?.in_progress),
    statusBlockedText: formatCommaTokens(sl?.blocked),
    statusCompletedText: formatCommaTokens(sl?.completed),
    priorityP0Text: formatCommaTokens(pl?.p0),
    priorityP1Text: formatCommaTokens(pl?.p1),
    priorityP2Text: formatCommaTokens(pl?.p2),
    priorityP3Text: formatCommaTokens(pl?.p3),
  }
}

/**
 * 将服务端默认标签映射填入草稿的映射字段，方便用户在此基础上微调。
 */
export function applyDefaultMappingToDraft(
  draft: TaskSourceFormDraft,
  defaultMapping: TaskBoardMappingConfig,
): TaskSourceFormDraft {
  return {
    ...draft,
    statusTodoText: formatCommaTokens(defaultMapping.status_labels?.todo),
    statusInProgressText: formatCommaTokens(defaultMapping.status_labels?.in_progress),
    statusBlockedText: formatCommaTokens(defaultMapping.status_labels?.blocked),
    statusCompletedText: formatCommaTokens(defaultMapping.status_labels?.completed),
    priorityP0Text: formatCommaTokens(defaultMapping.priority_labels?.p0),
    priorityP1Text: formatCommaTokens(defaultMapping.priority_labels?.p1),
    priorityP2Text: formatCommaTokens(defaultMapping.priority_labels?.p2),
    priorityP3Text: formatCommaTokens(defaultMapping.priority_labels?.p3),
  }
}

/**
 * 校验外部任务源草稿表单（用于保存与测试连接前置校验）。
 */
export function validateTaskSourceDraft(
  draft: TaskSourceFormDraft,
  requireName = true,
): string | null {
  if (requireName && !draft.name.trim()) {
    return '请填写数据源名称'
  }
  const urlStr = draft.baseUrl.trim()
  if (!urlStr) {
    return '请填写实例地址（如 https://gitlab.example.com）'
  }
  try {
    const parsed = new URL(urlStr)
    if ((parsed.protocol !== 'http:' && parsed.protocol !== 'https:') || !parsed.host) {
      return '实例地址必须是以 http:// 或 https:// 开头的合法 URL'
    }
  } catch {
    return '实例地址格式无效，请检查 URL'
  }
  if (!draft.token.trim() && !draft.hasExistingToken) {
    return '请填写具有 read_api 权限的 Access Token'
  }
  if (
    draft.scopeAll &&
    parseCommaTokens(draft.projectIdsText).length === 0 &&
    parseCommaTokens(draft.groupIdsText).length === 0
  ) {
    return '勾选「项目/群组内全部 Issue」时，请至少指定一个项目或群组路径/ID'
  }
  return null
}

/**
 * 将表单草稿归一化为服务端 CRUD / 测试连接 API 载荷。
 */
export function buildTaskSourceUpsertPayload(
  draft: TaskSourceFormDraft,
): TaskSourceUpsertPayload {
  const scopes: string[] = []
  if (draft.scopeAll) {
    scopes.push('all')
  } else {
    if (draft.scopeAssignedToMe) {
      scopes.push('assigned_to_me')
    }
    if (draft.scopeCreatedByMe) {
      scopes.push('created_by_me')
    }
    if (scopes.length === 0) {
      scopes.push('assigned_to_me', 'created_by_me')
    }
  }

  const closedDays = Number.isFinite(draft.includeClosedDays)
    ? Math.max(0, Math.min(365, Math.round(draft.includeClosedDays)))
    : 30
  const pollSeconds = Number.isFinite(draft.pollIntervalSeconds)
    ? Math.max(30, Math.min(3600, Math.round(draft.pollIntervalSeconds)))
    : 180

  const mapping: TaskBoardMappingConfig = {
    status_labels: {
      todo: parseCommaTokens(draft.statusTodoText),
      in_progress: parseCommaTokens(draft.statusInProgressText),
      blocked: parseCommaTokens(draft.statusBlockedText),
      completed: parseCommaTokens(draft.statusCompletedText),
    },
    priority_labels: {
      p0: parseCommaTokens(draft.priorityP0Text),
      p1: parseCommaTokens(draft.priorityP1Text),
      p2: parseCommaTokens(draft.priorityP2Text),
      p3: parseCommaTokens(draft.priorityP3Text),
    },
  }

  return {
    id: draft.id,
    name: draft.name.trim(),
    kind: draft.kind,
    enabled: draft.enabled,
    base_url: draft.baseUrl.trim().replace(/\/+$/, ''),
    token: draft.token.trim() || undefined,
    scopes,
    project_ids: parseCommaTokens(draft.projectIdsText),
    group_ids: parseCommaTokens(draft.groupIdsText),
    filter_labels: parseCommaTokens(draft.filterLabelsText),
    include_closed_days: closedDays,
    include_system_notes: draft.includeSystemNotes,
    poll_interval_seconds: pollSeconds,
    mapping,
  }
}
