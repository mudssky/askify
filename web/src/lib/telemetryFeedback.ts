import type {
  WorkspaceTelemetryEvent,
  WorkspaceTelemetryFeedbackItem,
  WorkspaceTelemetryFeedbackStatus,
} from './types'

export type FeedbackStatusFilter = 'all' | 'open' | 'done'

export type ParsedFeedbackEvent =
  | {
      kind: 'add'
      category: string
      severity: string
      summary: string
      cmd?: string
      suggestion?: string
    }
  | {
      kind: 'resolve'
      targetEventId: string
      status: WorkspaceTelemetryFeedbackStatus
      note?: string
    }

/** 规范化 Agent 反馈处理状态，未知或空值一律回落为 open。 */
export function normalizeFeedbackStatus(raw?: string): WorkspaceTelemetryFeedbackStatus {
  const norm = (raw ?? '').trim().toLowerCase()
  if (norm === 'resolved') return 'resolved'
  if (norm === 'wontfix') return 'wontfix'
  return 'open'
}

/** 判断反馈条目是否处于已处理终态（resolved 或 wontfix）。 */
export function isFeedbackDone(status?: string): boolean {
  return normalizeFeedbackStatus(status) !== 'open'
}

/**
 * 对遥测反馈按“未处理优先 + 同组时间倒序”排序并按筛选条件过滤。
 * 后端已保证未处理优先，前端再次稳定兜底以兼容旧接口数据。
 */
export function filterAndSortTelemetryFeedbacks(
  items: readonly WorkspaceTelemetryFeedbackItem[],
  filter: FeedbackStatusFilter,
): WorkspaceTelemetryFeedbackItem[] {
  const filtered = items.filter((item) => {
    const done = isFeedbackDone(item.status)
    if (filter === 'open') return !done
    if (filter === 'done') return done
    return true
  })

  return [...filtered].sort((a, b) => {
    const openA = !isFeedbackDone(a.status)
    const openB = !isFeedbackDone(b.status)
    if (openA !== openB) return openA ? -1 : 1
    if (a.ts !== b.ts) return a.ts > b.ts ? -1 : 1
    return (b.event_id ?? '').localeCompare(a.event_id ?? '')
  })
}

/** 汇总反馈总数、待处理数与已处理数（优先使用后端精确计数，缺失时按列表推导）。 */
export function summarizeTelemetryFeedbackCounts(
  items: readonly WorkspaceTelemetryFeedbackItem[],
  reportedTotal?: number,
  reportedOpen?: number,
): { total: number; open: number; done: number } {
  const total = typeof reportedTotal === 'number' ? reportedTotal : items.length
  const open =
    typeof reportedOpen === 'number'
      ? Math.max(0, Math.min(reportedOpen, total))
      : items.filter((item) => !isFeedbackDone(item.status)).length
  const done = Math.max(0, total - open)
  return { total, open, done }
}

/** 解析原始调用事件中的 feedback add / feedback resolve 载荷，供事件流下钻展示。 */
export function parseTelemetryFeedbackEvent(
  ev: WorkspaceTelemetryEvent,
): ParsedFeedbackEvent | null {
  if (ev.action !== 'feedback' || !ev.payload) {
    return null
  }
  if (ev.subaction === 'add') {
    const summary = typeof ev.payload.summary === 'string' ? ev.payload.summary.trim() : ''
    if (!summary) return null
    const category =
      typeof ev.payload.category === 'string' && ev.payload.category.trim()
        ? ev.payload.category.trim()
        : 'workflow'
    const severity =
      typeof ev.payload.severity === 'string' && ev.payload.severity.trim()
        ? ev.payload.severity.trim()
        : 'medium'
    const cmd =
      typeof ev.payload.cmd === 'string' && ev.payload.cmd.trim()
        ? ev.payload.cmd.trim()
        : undefined
    const suggestion =
      typeof ev.payload.suggestion === 'string' && ev.payload.suggestion.trim()
        ? ev.payload.suggestion.trim()
        : undefined
    return { kind: 'add', category, severity, summary, cmd, suggestion }
  }
  if (ev.subaction === 'resolve') {
    const targetEventId =
      typeof ev.payload.target_event_id === 'string' ? ev.payload.target_event_id.trim() : ''
    if (!targetEventId) return null
    const status = normalizeFeedbackStatus(
      typeof ev.payload.status === 'string' ? ev.payload.status : undefined,
    )
    const note =
      typeof ev.payload.note === 'string' && ev.payload.note.trim()
        ? ev.payload.note.trim()
        : undefined
    return { kind: 'resolve', targetEventId, status, note }
  }
  return null
}
