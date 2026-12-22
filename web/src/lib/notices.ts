import { t } from '../i18n'
import type { Notice, QuietHoursConfig } from './types'

export const DEFAULT_QUIET_HOURS: QuietHoursConfig = {
  enabled: false,
  start: '23:00',
  end: '08:00',
  timezone: '',
  allow_urgent: true,
  summary_on_end: true,
}

export function normalizeQuietHours(cfg?: QuietHoursConfig | null): QuietHoursConfig {
  if (!cfg) {
    return { ...DEFAULT_QUIET_HOURS }
  }
  return {
    enabled: Boolean(cfg.enabled),
    start: cfg.start?.trim() || DEFAULT_QUIET_HOURS.start,
    end: cfg.end?.trim() || DEFAULT_QUIET_HOURS.end,
    timezone: cfg.timezone?.trim() || '',
    allow_urgent: cfg.allow_urgent ?? true,
    summary_on_end: cfg.summary_on_end ?? true,
  }
}

function parseClockMinutes(raw: string | undefined): number | null {
  if (!raw) return null
  const m = /^(\d{2}):(\d{2})$/.exec(raw.trim())
  if (!m) return null
  const h = Number(m[1])
  const min = Number(m[2])
  if (h < 0 || h > 23 || min < 0 || min > 59) return null
  return h * 60 + min
}

/**
 * 判断给定时刻是否处于免打扰时段内（与服务端 Go 逻辑对齐，支持跨午夜区间与 IANA 时区）。
 */
export function isQuietHoursActiveAt(
  cfg: QuietHoursConfig | undefined | null,
  now: Date = new Date(),
): boolean {
  const norm = normalizeQuietHours(cfg)
  if (!norm.enabled) return false
  const startMin = parseClockMinutes(norm.start)
  const endMin = parseClockMinutes(norm.end)
  if (startMin === null || endMin === null || startMin === endMin) {
    return false
  }

  let hour = now.getHours()
  let minute = now.getMinutes()
  if (norm.timezone) {
    try {
      const parts = new Intl.DateTimeFormat('en-GB', {
        timeZone: norm.timezone,
        hour: '2-digit',
        minute: '2-digit',
        hourCycle: 'h23',
      }).formatToParts(now)
      const hPart = parts.find((p) => p.type === 'hour')?.value
      const mPart = parts.find((p) => p.type === 'minute')?.value
      if (hPart !== undefined && mPart !== undefined) {
        hour = Number(hPart)
        minute = Number(mPart)
      }
    } catch {
      // 无效时区回退本机时区
    }
  }

  const curMin = hour * 60 + minute
  if (startMin < endMin) {
    return curMin >= startMin && curMin < endMin
  }
  return curMin >= startMin || curMin < endMin
}

/**
 * 将新到达或折叠更新的通知插入列表顶部并去重，保持按最近活跃时间倒序。
 */
export function upsertNoticeInList(list: Notice[], incoming: Notice, maxItems = 50): Notice[] {
  const rest = list.filter((n) => n.id !== incoming.id)
  return [incoming, ...rest].slice(0, maxItems)
}

export function updateNoticeReadInList(list: Notice[], id: string, read: boolean): Notice[] {
  return list.map((n) => (n.id === id ? { ...n, read } : n))
}

export function markAllNoticesReadInList(list: Notice[]): Notice[] {
  return list.map((n) => (n.read ? n : { ...n, read: true }))
}

export function removeNoticeInList(list: Notice[], id: string): Notice[] {
  return list.filter((n) => n.id !== id)
}

export function noticeTimestamp(n: Notice): string {
  return n.last_seen_at || n.created_at
}

export function formatNoticeAbsoluteTime(iso: string | undefined, locale: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(locale.startsWith('zh') ? 'zh-CN' : 'en-US', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

export function formatNoticeRelativeTime(
  iso: string | undefined,
  locale: string,
  nowMs: number = Date.now(),
): string {
  if (!iso) return ''
  const ts = new Date(iso).getTime()
  if (Number.isNaN(ts)) return iso
  const diffSec = Math.max(0, Math.floor((nowMs - ts) / 1000))
  const zh = locale.startsWith('zh')
  if (diffSec < 45) return t('noticeCenter.timeJustNow')
  const diffMin = Math.floor(diffSec / 60)
  if (diffMin < 60) return t('noticeCenter.timeMinutesAgo', { count: diffMin })
  const diffHr = Math.floor(diffMin / 60)
  if (diffHr < 24) return t('noticeCenter.timeHoursAgo', { count: diffHr })
  const diffDay = Math.floor(diffHr / 24)
  if (diffDay < 14) return t('noticeCenter.timeDaysAgo', { count: diffDay })
  const d = new Date(ts)
  return d.toLocaleDateString(zh ? 'zh-CN' : 'en-US', { month: 'short', day: 'numeric' })
}
