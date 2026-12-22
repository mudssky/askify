import {
  Bell,
  Check,
  CheckCheck,
  ExternalLink,
  Moon,
  RefreshCw,
  Search,
  Trash2,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  clearNotices,
  deleteNotice,
  fetchNoticeList,
  markAllNoticesRead,
  markNoticeRead,
} from '../lib/api'
import { formatNoticeAbsoluteTime, formatNoticeRelativeTime, noticeTimestamp } from '../lib/notices'
import type { Notice, NoticeLevel } from '../lib/types'
import { NoticeLevelIcon, noticeLevelColor } from './NoticeCenterDrawer'
import { PaginationBar } from './PaginationBar'

export interface NoticeHistoryPanelProps {
  syncTick: number
  onUnreadCountChange: (unread: number) => void
  onToast?: (msg: string, tone?: 'info' | 'positive' | 'negative') => void
}

const NOTICE_PAGE_SIZES = [20, 50, 100] as const

export function NoticeHistoryPanel({
  syncTick,
  onUnreadCountChange,
  onToast,
}: NoticeHistoryPanelProps) {
  const { t, i18n } = useTranslation()
  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useState('')
  const [level, setLevel] = useState<NoticeLevel | ''>('')
  const [statusFilter, setStatusFilter] = useState<'all' | 'unread' | 'read'>('all')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(20)
  const [notices, setNotices] = useState<Notice[]>([])
  const [total, setTotal] = useState(0)
  const [unreadCount, setUnreadCount] = useState(0)
  const [loading, setLoading] = useState(false)
  const [busyAction, setBusyAction] = useState(false)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(query.trim())
      setPage(1)
    }, 220)
    return () => window.clearTimeout(timer)
  }, [query])

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await fetchNoticeList({
        q: debouncedQuery || undefined,
        level: level || undefined,
        unread: statusFilter === 'all' ? undefined : statusFilter === 'unread',
        limit: pageSize,
        offset: (page - 1) * pageSize,
      })
      setNotices(res.notices)
      setTotal(res.total)
      setUnreadCount(res.unread_count)
      onUnreadCountChange(res.unread_count)
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : t('common.loadFailed'), 'negative')
    } finally {
      setLoading(false)
    }
  }, [debouncedQuery, level, statusFilter, page, pageSize, onUnreadCountChange, onToast, t])

  useEffect(() => {
    void syncTick
    void load()
  }, [load, syncTick])

  const handleToggleRead = async (n: Notice) => {
    const nextRead = !n.read
    try {
      const res = await markNoticeRead(n.id, nextRead)
      setNotices((prev) => prev.map((item) => (item.id === n.id ? res.notice : item)))
      setUnreadCount(res.unread_count)
      onUnreadCountChange(res.unread_count)
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleMarkAllRead = async () => {
    if (busyAction || unreadCount === 0) return
    setBusyAction(true)
    try {
      const res = await markAllNoticesRead({ level: level || undefined })
      setUnreadCount(res.unread_count)
      onUnreadCountChange(res.unread_count)
      await load()
      if (res.updated > 0) {
        onToast?.(t('noticeCenter.markedAllReadToast', { count: res.updated }), 'positive')
      }
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    } finally {
      setBusyAction(false)
    }
  }

  const handleDeleteOne = async (id: string) => {
    try {
      const res = await deleteNotice(id)
      setUnreadCount(res.unread_count)
      onUnreadCountChange(res.unread_count)
      await load()
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    }
  }

  const handleClearRead = async () => {
    if (busyAction) return
    setBusyAction(true)
    try {
      const res = await clearNotices(true)
      setUnreadCount(res.unread_count)
      onUnreadCountChange(res.unread_count)
      setPage(1)
      await load()
      onToast?.(
        res.removed > 0
          ? t('noticeCenter.clearedReadToast', { count: res.removed })
          : t('noticeCenter.nothingToClear'),
        'info',
      )
    } catch (err) {
      onToast?.(err instanceof Error ? err.message : t('common.saveFailed'), 'negative')
    } finally {
      setBusyAction(false)
    }
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {/* Toolbar */}
      <div
        className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-4 py-3"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-surface)',
        }}
      >
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          <div className="relative min-w-[200px] max-w-sm flex-1">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2"
              style={{ color: 'var(--askify-muted)' }}
            />
            <input
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('noticeCenter.searchPlaceholder')}
              className="w-full rounded-lg border py-1.5 pl-8 pr-3 text-xs outline-none transition-colors"
              style={{
                background: 'var(--askify-raised)',
                borderColor: 'var(--askify-border)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          <select
            value={level}
            onChange={(e) => {
              setLevel(e.target.value as NoticeLevel | '')
              setPage(1)
            }}
            className="rounded-lg border px-2.5 py-1.5 text-xs outline-none"
            style={{
              background: 'var(--askify-raised)',
              borderColor: 'var(--askify-border)',
              color: 'var(--askify-text)',
            }}
            aria-label={t('noticeCenter.levelFilter')}
          >
            <option value="">{t('noticeCenter.levelAll')}</option>
            <option value="info">{t('noticeCenter.levelInfo')}</option>
            <option value="success">{t('noticeCenter.levelSuccess')}</option>
            <option value="warn">{t('noticeCenter.levelWarn')}</option>
            <option value="error">{t('noticeCenter.levelError')}</option>
          </select>

          <div
            className="inline-flex rounded-lg p-0.5 text-xs"
            style={{ background: 'var(--askify-raised)' }}
          >
            {(['all', 'unread', 'read'] as const).map((mode) => (
              <button
                key={mode}
                type="button"
                onClick={() => {
                  setStatusFilter(mode)
                  setPage(1)
                }}
                className="rounded-md px-2.5 py-1 font-medium transition-colors"
                style={
                  statusFilter === mode
                    ? { background: 'var(--askify-surface)', color: 'var(--askify-text)' }
                    : { color: 'var(--askify-muted)' }
                }
              >
                {mode === 'all'
                  ? t('noticeCenter.filterAll')
                  : mode === 'unread'
                    ? t('noticeCenter.filterUnread')
                    : t('noticeCenter.filterRead')}
              </button>
            ))}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            onClick={() => void load()}
            disabled={loading}
            className="inline-flex items-center gap-1 rounded-lg border px-2.5 py-1.5 text-xs transition-opacity hover:opacity-85 disabled:opacity-50"
            style={{
              borderColor: 'var(--askify-border)',
              color: 'var(--askify-muted)',
              background: 'var(--askify-raised)',
            }}
            title={t('common.refresh')}
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
          </button>
          <button
            type="button"
            onClick={() => void handleMarkAllRead()}
            disabled={busyAction || unreadCount === 0}
            className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-40"
            style={{
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            <CheckCheck className="h-3.5 w-3.5" />
            <span>{t('noticeCenter.markAllRead')}</span>
          </button>
          <button
            type="button"
            onClick={() => void handleClearRead()}
            disabled={busyAction || total === 0}
            className="inline-flex items-center gap-1 rounded-lg border px-2.5 py-1.5 text-xs transition-opacity hover:opacity-85 disabled:opacity-40"
            style={{
              borderColor: 'var(--askify-border)',
              color: 'var(--askify-muted)',
              background: 'var(--askify-raised)',
            }}
          >
            <Trash2 className="h-3.5 w-3.5" />
            <span>{t('noticeCenter.clearRead')}</span>
          </button>
        </div>
      </div>

      {/* Notice rows */}
      <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
        {loading && notices.length === 0 ? (
          <div className="py-16 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('common.loading')}
          </div>
        ) : notices.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 py-20 text-center">
            <Bell className="h-8 w-8 opacity-30" style={{ color: 'var(--askify-muted)' }} />
            <p className="text-sm font-medium" style={{ color: 'var(--askify-muted)' }}>
              {t('noticeCenter.emptyHistory')}
            </p>
            <p className="max-w-md text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('noticeCenter.emptyHistoryHint')}
            </p>
          </div>
        ) : (
          <div className="mx-auto flex max-w-4xl flex-col gap-2">
            {notices.map((n) => {
              const unread = !n.read
              const ts = noticeTimestamp(n)
              const count = n.occurrence_count && n.occurrence_count > 1 ? n.occurrence_count : 0
              const hasSafeURL = Boolean(n.url && /^https?:\/\//i.test(n.url))
              return (
                <div
                  key={n.id}
                  className="relative flex items-start gap-3 rounded-xl border px-3.5 py-3 transition-colors"
                  style={{
                    background: unread
                      ? 'color-mix(in srgb, var(--askify-accent) 4%, var(--askify-surface))'
                      : 'var(--askify-surface)',
                    borderColor: 'var(--askify-border)',
                  }}
                >
                  {unread && (
                    <span
                      className="absolute bottom-2.5 left-1 top-2.5 w-0.5 rounded-full"
                      style={{ background: noticeLevelColor(n.level) }}
                    />
                  )}
                  <div className="mt-0.5 shrink-0">
                    <NoticeLevelIcon level={n.level} className="h-4 w-4" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={`break-words text-sm leading-snug ${unread ? 'font-semibold' : 'font-medium opacity-85'}`}
                      >
                        {n.title}
                      </span>
                      {count > 0 && (
                        <span
                          className="inline-flex shrink-0 items-center rounded-full px-1.5 py-0.5 font-mono-tabular text-[11px] font-semibold"
                          style={{
                            background: 'var(--askify-raised)',
                            color: 'var(--askify-muted)',
                            border: '1px solid var(--askify-border)',
                          }}
                          title={t('noticeCenter.foldedCountTooltip', { count })}
                        >
                          ×{count}
                        </span>
                      )}
                      {n.deferred && (
                        <span
                          className="inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11px]"
                          style={{
                            background: 'var(--askify-raised)',
                            color: 'var(--askify-muted)',
                            border: '1px solid var(--askify-border)',
                          }}
                        >
                          <Moon className="h-3 w-3" />
                          {t('noticeCenter.deferredBadge')}
                        </span>
                      )}
                    </div>

                    {n.body && (
                      <p
                        className="mt-1 whitespace-pre-wrap break-words text-xs leading-relaxed"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {n.body}
                      </p>
                    )}

                    <div
                      className="mt-2 flex flex-wrap items-center gap-2 text-[11px]"
                      style={{ color: 'var(--askify-muted)' }}
                    >
                      {n.project && (
                        <span
                          className="rounded px-1.5 py-0.5 font-mono-tabular text-[10px]"
                          style={{
                            background: 'var(--askify-raised)',
                            border: '1px solid var(--askify-border)',
                          }}
                        >
                          {n.project}
                        </span>
                      )}
                      {n.source && <span>{n.source}</span>}
                      {n.host && <span className="font-mono-tabular opacity-75">@{n.host}</span>}
                      {n.dedupe_key && (
                        <span className="font-mono-tabular opacity-65">#{n.dedupe_key}</span>
                      )}
                      <span title={formatNoticeAbsoluteTime(ts, i18n.language)}>
                        {formatNoticeRelativeTime(ts, i18n.language)}
                      </span>
                    </div>
                  </div>

                  <div className="flex shrink-0 items-center gap-1">
                    {hasSafeURL && (
                      <a
                        href={n.url}
                        target="_blank"
                        rel="noopener noreferrer"
                        onClick={() => {
                          if (unread) void handleToggleRead(n)
                        }}
                        className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80"
                        style={{ color: 'var(--askify-accent)' }}
                        title={t('noticeCenter.openLink')}
                      >
                        <ExternalLink className="h-3.5 w-3.5" />
                      </a>
                    )}
                    <button
                      type="button"
                      onClick={() => void handleToggleRead(n)}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80"
                      style={{ color: unread ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
                      title={unread ? t('noticeCenter.markRead') : t('noticeCenter.markUnread')}
                    >
                      <Check className="h-3.5 w-3.5" />
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleDeleteOne(n.id)}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-opacity hover:opacity-80"
                      style={{ color: 'var(--askify-muted)' }}
                      title={t('noticeCenter.delete')}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>

      <PaginationBar
        page={page}
        pageSize={pageSize}
        total={total}
        currentCount={notices.length}
        loading={loading}
        pageSizes={NOTICE_PAGE_SIZES}
        onPageChange={setPage}
        onPageSizeChange={(next) => {
          setPageSize(next)
          setPage(1)
        }}
      />
    </div>
  )
}
