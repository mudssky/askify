import { storageKey } from './brand'

export type RelativeLookbackPreset = '7d' | '30d' | '90d' | '1y' | 'all'
export type SyncLookbackTab = 'relative' | 'calendar' | 'custom'

export interface SyncLookbackSelection {
  mode: 'relative' | 'date' | 'days'
  preset: RelativeLookbackPreset
  /** YYYY-MM-DD, used when mode === 'date' */
  date?: string
  /** Positive integer days (1..3650), used when mode === 'days' */
  days?: number
}

export interface RelativeLookbackOption {
  value: RelativeLookbackPreset
  shortLabel: string
  label: string
  days: number
}

export const RELATIVE_LOOKBACK_OPTIONS: RelativeLookbackOption[] = [
  { value: '7d', shortLabel: '7d', label: '最近 7 天', days: 7 },
  { value: '30d', shortLabel: '30d', label: '最近 30 天', days: 30 },
  { value: '90d', shortLabel: '90d', label: '最近 90 天', days: 90 },
  { value: '1y', shortLabel: '1y', label: '最近 1 年', days: 365 },
  { value: 'all', shortLabel: '全部', label: '全部历史', days: 0 },
]

export const DEFAULT_SYNC_LOOKBACK: SyncLookbackSelection = {
  mode: 'relative',
  preset: '7d',
}

export const SYNC_LOOKBACK_STORAGE_KEY = storageKey('workspace-sync-lookback-v1')

export function loadPersistedSyncLookback(): SyncLookbackSelection {
  if (typeof window === 'undefined') {
    return { ...DEFAULT_SYNC_LOOKBACK }
  }
  try {
    const raw = window.localStorage.getItem(SYNC_LOOKBACK_STORAGE_KEY)
    if (!raw) {
      return { ...DEFAULT_SYNC_LOOKBACK }
    }
    return normalizeSyncLookback(JSON.parse(raw))
  } catch {
    return { ...DEFAULT_SYNC_LOOKBACK }
  }
}

export function savePersistedSyncLookback(sel: SyncLookbackSelection): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.setItem(SYNC_LOOKBACK_STORAGE_KEY, JSON.stringify(sel))
  } catch {
    // 忽略隐私模式或配额不足导致的存储失败
  }
}

const DATE_PATTERN = /^\d{4}-\d{2}-\d{2}$/

export function formatLocalDateYMD(d: Date): string {
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

export function isValidDateYMD(raw?: string): boolean {
  if (!raw || !DATE_PATTERN.test(raw)) {
    return false
  }
  const [y, m, d] = raw.split('-').map(Number)
  const dt = new Date(y, m - 1, d)
  return dt.getFullYear() === y && dt.getMonth() === m - 1 && dt.getDate() === d
}

export function normalizeSyncLookback(raw: unknown): SyncLookbackSelection {
  if (!raw || typeof raw !== 'object') {
    return { ...DEFAULT_SYNC_LOOKBACK }
  }
  const obj = raw as Record<string, unknown>
  const mode = obj.mode
  if (mode === 'date' && typeof obj.date === 'string' && isValidDateYMD(obj.date)) {
    return {
      mode: 'date',
      preset: '7d',
      date: obj.date,
    }
  }
  if (mode === 'days' && typeof obj.days === 'number' && Number.isFinite(obj.days)) {
    const clamped = Math.max(1, Math.min(3650, Math.round(obj.days)))
    return {
      mode: 'days',
      preset: '7d',
      days: clamped,
    }
  }
  const preset = obj.preset
  if (
    preset === '7d' ||
    preset === '30d' ||
    preset === '90d' ||
    preset === '1y' ||
    preset === 'all'
  ) {
    return {
      mode: 'relative',
      preset,
    }
  }
  return { ...DEFAULT_SYNC_LOOKBACK }
}

export function formatSyncLookbackLabel(sel: SyncLookbackSelection): string {
  if (sel.mode === 'date' && sel.date && isValidDateYMD(sel.date)) {
    return `${sel.date} 起`
  }
  if (sel.mode === 'days' && sel.days && sel.days > 0) {
    return `最近 ${sel.days} 天`
  }
  const opt = RELATIVE_LOOKBACK_OPTIONS.find((item) => item.value === sel.preset)
  return opt?.label ?? '最近 7 天'
}

export function describeSyncLookbackHint(sel: SyncLookbackSelection, now = new Date()): string {
  if (sel.mode === 'relative' && sel.preset === 'all') {
    return '忽略游标做全量对账，未变动工单按哈希自动跳过'
  }
  if (sel.mode === 'date' && sel.date && isValidDateYMD(sel.date)) {
    return `从 ${sel.date} 00:00 起回看，未变动工单按哈希自动跳过`
  }
  const days =
    sel.mode === 'days'
      ? Math.max(1, Math.min(3650, Math.round(sel.days ?? 7)))
      : (RELATIVE_LOOKBACK_OPTIONS.find((item) => item.value === sel.preset)?.days ?? 7)
  const start = new Date(now.getTime() - days * 86_400_000)
  return `从 ${formatLocalDateYMD(start)} 起回看，未变动工单按哈希自动跳过`
}

export interface SyncLookbackAPIParams {
  full?: boolean
  since?: string
  lookback_days?: number
}

export function buildSyncLookbackParams(sel: SyncLookbackSelection): SyncLookbackAPIParams {
  if (sel.mode === 'date' && sel.date && isValidDateYMD(sel.date)) {
    const [y, m, d] = sel.date.split('-').map(Number)
    const localStart = new Date(y, m - 1, d, 0, 0, 0, 0)
    return { since: localStart.toISOString() }
  }
  if (sel.mode === 'days' && sel.days && sel.days > 0) {
    return { lookback_days: Math.max(1, Math.min(3650, Math.round(sel.days))) }
  }
  if (sel.preset === 'all') {
    return { full: true }
  }
  const opt = RELATIVE_LOOKBACK_OPTIONS.find((item) => item.value === sel.preset)
  return { lookback_days: opt?.days ?? 7 }
}

export interface CalendarCell {
  dateStr: string
  day: number
  inCurrentMonth: boolean
  isToday: boolean
  isFuture: boolean
}

/**
 * 构建周一至周日排列的 42 格（6 行 x 7 列）月历网格，用于同步起始日历选择。
 */
export function buildCalendarMonthGrid(
  year: number,
  monthIndex: number,
  today = new Date(),
): CalendarCell[] {
  const todayStr = formatLocalDateYMD(today)
  const firstOfMonth = new Date(year, monthIndex, 1)
  // 周一=0 .. 周日=6
  const startOffset = (firstOfMonth.getDay() + 6) % 7
  const gridStart = new Date(year, monthIndex, 1 - startOffset)
  const cells: CalendarCell[] = []
  for (let i = 0; i < 42; i++) {
    const dt = new Date(gridStart.getFullYear(), gridStart.getMonth(), gridStart.getDate() + i)
    const dateStr = formatLocalDateYMD(dt)
    cells.push({
      dateStr,
      day: dt.getDate(),
      inCurrentMonth: dt.getFullYear() === year && dt.getMonth() === monthIndex,
      isToday: dateStr === todayStr,
      isFuture: dateStr > todayStr,
    })
  }
  return cells
}
