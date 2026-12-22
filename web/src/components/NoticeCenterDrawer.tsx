import {
  AlertCircle,
  AlertTriangle,
  Bell,
  Check,
  CheckCheck,
  CheckCircle2,
  ExternalLink,
  Info,
  Moon,
  Trash2,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { formatCompactCount } from '../lib/formatCount'
import { formatNoticeAbsoluteTime, formatNoticeRelativeTime, noticeTimestamp } from '../lib/notices'
import type { Notice, NoticeLevel } from '../lib/types'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

export interface NoticeCenterDrawerProps {
  open: boolean
  notices: Notice[]
  unreadCount: number
  loading?: boolean
  quietHoursActive?: boolean
  onClose: () => void
  onMarkRead: (id: string, read: boolean) => void
  onMarkAllRead: () => void
  onDelete: (id: string) => void
  onOpenHistory: () => void
  onOpenQuietHoursSettings: () => void
}

export function NoticeLevelIcon({
  level,
  className = 'h-3.5 w-3.5',
}: {
  level: NoticeLevel
  className?: string
}) {
  switch (level) {
    case 'success':
      return <CheckCircle2 className={className} style={{ color: 'var(--askify-positive)' }} />
    case 'warn':
      return <AlertTriangle className={className} style={{ color: 'var(--askify-warning)' }} />
    case 'error':
      return <AlertCircle className={className} style={{ color: 'var(--askify-negative)' }} />
    default:
      return <Info className={className} style={{ color: 'var(--askify-accent)' }} />
  }
}

export function noticeLevelColor(level: NoticeLevel): string {
  switch (level) {
    case 'success':
      return 'var(--askify-positive)'
    case 'warn':
      return 'var(--askify-warning)'
    case 'error':
      return 'var(--askify-negative)'
    default:
      return 'var(--askify-accent)'
  }
}

export function NoticeCenterDrawer({
  open,
  notices,
  unreadCount,
  loading = false,
  quietHoursActive = false,
  onClose,
  onMarkRead,
  onMarkAllRead,
  onDelete,
  onOpenHistory,
  onOpenQuietHoursSettings,
}: NoticeCenterDrawerProps) {
  const { t, i18n } = useTranslation()
  const [filterMode, setFilterMode] = useState<'all' | 'unread'>('all')
  const panelRef = useRef<HTMLDivElement | null>(null)
  const { mounted, state: motionState } = useAnimatedPresence(open, MOTION_EXIT_FAST_MS)

  useEffect(() => {
    if (!open) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
      }
    }
    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node | null
      if (!target) return
      if (panelRef.current?.contains(target)) return
      const btn = (target as Element).closest?.('[data-notice-bell-trigger="true"]')
      if (btn) return
      onClose()
    }
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('mousedown', onMouseDown)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('mousedown', onMouseDown)
    }
  }, [open, onClose])

  const visibleNotices = useMemo(() => {
    if (filterMode === 'unread') {
      return notices.filter((n) => !n.read)
    }
    return notices
  }, [notices, filterMode])

  if (!mounted) return null

  const unreadFmt = formatCompactCount(unreadCount)

  return createPortal(
    <div
      ref={panelRef}
      role="dialog"
      aria-label={t('noticeCenter.title')}
      data-motion-surface="popover-panel"
      data-motion-state={motionState}
      data-popover-origin="top-right"
      className="fixed right-3 top-12 z-[65] flex max-h-[min(78vh,620px)] w-[min(92vw,410px)] flex-col overflow-hidden rounded-xl border shadow-2xl"
      style={{
        background: 'var(--askify-surface)',
        borderColor: 'var(--askify-border)',
        color: 'var(--askify-text)',
      }}
    >
      {/* Header */}
      <div
        className="flex shrink-0 items-center justify-between gap-2 border-b px-3.5 py-2.5"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <Bell className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
          <span className="truncate text-sm font-semibold">{t('noticeCenter.title')}</span>
          {unreadCount > 0 && (
            <span
              className="rounded-full px-1.5 py-0.5 font-mono-tabular text-[11px] font-medium"
              style={{
                background: 'var(--askify-accent-soft)',
                color: 'var(--askify-accent)',
              }}
              title={unreadFmt.full}
            >
              {unreadFmt.display}
            </span>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {unreadCount > 0 && (
            <button
              type="button"
              onClick={onMarkAllRead}
              className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors hover:opacity-85"
              style={{
                color: 'var(--askify-accent)',
                background: 'var(--askify-accent-soft)',
              }}
              title={t('noticeCenter.markAllRead')}
            >
              <CheckCheck className="h-3.5 w-3.5" />
              <span>{t('noticeCenter.markAllReadShort')}</span>
            </button>
          )}
          <button
            type="button"
            onClick={onClose}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md transition-colors hover:opacity-80"
            style={{ color: 'var(--askify-muted)' }}
            aria-label={t('common.close')}
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Filter bar + optional Quiet Hours pill */}
      <div
        className="flex shrink-0 items-center justify-between gap-2 border-b px-3.5 py-2"
        style={{ borderColor: 'var(--askify-border)' }}
      >
        <div
          className="inline-flex rounded-lg p-0.5 text-xs"
          style={{ background: 'var(--askify-raised)' }}
        >
          <button
            type="button"
            onClick={() => setFilterMode('all')}
            className="rounded-md px-2.5 py-1 font-medium transition-colors"
            style={
              filterMode === 'all'
                ? { background: 'var(--askify-surface)', color: 'var(--askify-text)' }
                : { color: 'var(--askify-muted)' }
            }
          >
            {t('noticeCenter.filterAll')}
          </button>
          <button
            type="button"
            onClick={() => setFilterMode('unread')}
            className="rounded-md px-2.5 py-1 font-medium transition-colors"
            style={
              filterMode === 'unread'
                ? { background: 'var(--askify-surface)', color: 'var(--askify-text)' }
                : { color: 'var(--askify-muted)' }
            }
          >
            {t('noticeCenter.filterUnread')}
            {unreadCount > 0 ? ` (${unreadFmt.display})` : ''}
          </button>
        </div>

        {quietHoursActive && (
          <button
            type="button"
            onClick={() => {
              onClose()
              onOpenQuietHoursSettings()
            }}
            className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium transition-opacity hover:opacity-85"
            style={{
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
              border: '1px solid var(--askify-border)',
            }}
            title={t('noticeCenter.quietHoursActiveHint')}
          >
            <Moon className="h-3 w-3" />
            <span>{t('noticeCenter.quietHoursBadge')}</span>
          </button>
        )}
      </div>

      {/* List body */}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {loading && notices.length === 0 ? (
          <div className="px-4 py-10 text-center text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('common.loading')}
          </div>
        ) : visibleNotices.length === 0 ? (
          <div className="flex flex-col items-center justify-center gap-2 px-6 py-12 text-center">
            <Bell className="h-7 w-7 opacity-30" style={{ color: 'var(--askify-muted)' }} />
            <p className="text-xs font-medium" style={{ color: 'var(--askify-muted)' }}>
              {filterMode === 'unread' ? t('noticeCenter.emptyUnread') : t('noticeCenter.emptyAll')}
            </p>
          </div>
        ) : (
          <ul className="divide-y" style={{ borderColor: 'var(--askify-border)' }}>
            {visibleNotices.map((n) => {
              const unread = !n.read
              const ts = noticeTimestamp(n)
              const count = n.occurrence_count && n.occurrence_count > 1 ? n.occurrence_count : 0
              const hasSafeURL = Boolean(n.url && /^https?:\/\//i.test(n.url))
              return (
                <li
                  key={n.id}
                  className="group relative px-3.5 py-2.5 transition-colors"
                  style={{
                    background: unread
                      ? 'color-mix(in srgb, var(--askify-accent) 4%, transparent)'
                      : 'transparent',
                    borderColor: 'var(--askify-border)',
                  }}
                >
                  {unread && (
                    <span
                      className="absolute bottom-2 left-1 top-2 w-0.5 rounded-full"
                      style={{ background: noticeLevelColor(n.level) }}
                    />
                  )}
                  <div className="flex items-start gap-2.5">
                    <div className="mt-0.5 shrink-0">
                      <NoticeLevelIcon level={n.level} />
                    </div>
                    <div className="min-w-0 flex-1">
                      <div className="flex items-start justify-between gap-2">
                        <button
                          type="button"
                          onClick={() => {
                            if (unread) onMarkRead(n.id, true)
                          }}
                          className="min-w-0 flex-1 text-left"
                        >
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span
                              className={`break-words text-xs leading-snug ${unread ? 'font-semibold' : 'font-medium opacity-80'}`}
                            >
                              {n.title}
                            </span>
                            {count > 0 && (
                              <span
                                className="inline-flex shrink-0 items-center rounded-full px-1.5 py-0.2 font-mono-tabular text-[10px] font-semibold"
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
                          </div>
                          {n.body && (
                            <p
                              className="mt-1 line-clamp-2 whitespace-pre-wrap break-words text-xs leading-relaxed"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {n.body}
                            </p>
                          )}
                        </button>
                      </div>

                      <div className="mt-1.5 flex flex-wrap items-center justify-between gap-2 text-[11px]">
                        <div
                          className="flex flex-wrap items-center gap-1.5"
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
                          {n.source && <span className="opacity-75">{n.source}</span>}
                          {n.deferred && (
                            <span
                              className="inline-flex items-center gap-0.5 rounded px-1 py-0.5 text-[10px]"
                              style={{
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-muted)',
                              }}
                              title={t('noticeCenter.deferredTooltip')}
                            >
                              <Moon className="h-2.5 w-2.5" />
                            </span>
                          )}
                          <span title={formatNoticeAbsoluteTime(ts, i18n.language)}>
                            {formatNoticeRelativeTime(ts, i18n.language)}
                          </span>
                        </div>

                        <div className="flex items-center gap-1 opacity-85 transition-opacity group-hover:opacity-100">
                          {hasSafeURL && (
                            <a
                              href={n.url}
                              target="_blank"
                              rel="noopener noreferrer"
                              onClick={() => {
                                if (unread) onMarkRead(n.id, true)
                              }}
                              className="inline-flex h-6 w-6 items-center justify-center rounded transition-colors hover:opacity-80"
                              style={{ color: 'var(--askify-accent)' }}
                              title={t('noticeCenter.openLink')}
                            >
                              <ExternalLink className="h-3.5 w-3.5" />
                            </a>
                          )}
                          <button
                            type="button"
                            onClick={() => onMarkRead(n.id, unread)}
                            className="inline-flex h-6 w-6 items-center justify-center rounded transition-colors hover:opacity-80"
                            style={{
                              color: unread ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            }}
                            title={
                              unread ? t('noticeCenter.markRead') : t('noticeCenter.markUnread')
                            }
                          >
                            <Check className="h-3.5 w-3.5" />
                          </button>
                          <button
                            type="button"
                            onClick={() => onDelete(n.id)}
                            className="inline-flex h-6 w-6 items-center justify-center rounded transition-colors hover:opacity-80"
                            style={{ color: 'var(--askify-muted)' }}
                            title={t('noticeCenter.delete')}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </div>
                    </div>
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </div>

      {/* Footer */}
      <div
        className="flex shrink-0 items-center justify-between gap-2 border-t px-3.5 py-2"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
        }}
      >
        <button
          type="button"
          onClick={() => {
            onClose()
            onOpenQuietHoursSettings()
          }}
          className="inline-flex items-center gap-1 text-xs transition-opacity hover:opacity-80"
          style={{ color: 'var(--askify-muted)' }}
        >
          <Moon className="h-3.5 w-3.5" />
          <span>{t('noticeCenter.quietHoursAction')}</span>
        </button>
        <button
          type="button"
          onClick={() => {
            onClose()
            onOpenHistory()
          }}
          className="text-xs font-medium transition-opacity hover:opacity-80"
          style={{ color: 'var(--askify-accent)' }}
        >
          {t('noticeCenter.viewAllHistory')} →
        </button>
      </div>
    </div>,
    document.body,
  )
}
