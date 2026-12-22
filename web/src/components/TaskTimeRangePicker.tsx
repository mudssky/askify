import { Calendar, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import {
  buildCalendarMonthGrid,
  formatLocalDateYMD,
  isValidDateYMD,
  type SyncLookbackTab,
} from '../lib/syncLookback'
import type { TaskTimeField, TaskTimePreset } from '../lib/types'
import {
  resolveTimeRangeBounds,
  TASK_TIME_FIELD_LABEL,
  TASK_TIME_PRESET_LABEL,
} from '../lib/workspace'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

interface TaskTimeRangePickerProps {
  timeField: TaskTimeField
  timePreset: TaskTimePreset
  since: string
  until: string
  hideFieldSelector?: boolean
  fieldDisplayLabel?: string
  emptyScopeLabel?: string
  ariaLabel?: string
  onChange: (patch: {
    timeField?: TaskTimeField
    timePreset?: TaskTimePreset
    since?: string
    until?: string
  }) => void
}

function formatCompactTriggerRange(preset: TaskTimePreset, since: string, until: string): string {
  if (preset !== 'custom') {
    return TASK_TIME_PRESET_LABEL[preset] ?? i18nT('workspace.timePreset.all')
  }
  const short = (d: string) => (d.length === 10 ? d.slice(5) : d)
  if (since && until) {
    return since === until ? since : `${short(since)} ~ ${short(until)}`
  }
  if (since) {
    return i18nT('workspace.dateFrom', { date: since })
  }
  if (until) {
    return i18nT('workspace.dateUntil', { date: until })
  }
  return i18nT('workspace.timePreset.custom')
}

export function TaskTimeRangePicker({
  timeField,
  timePreset,
  since,
  until,
  hideFieldSelector = false,
  fieldDisplayLabel,
  emptyScopeLabel,
  ariaLabel,
  onChange,
}: TaskTimeRangePickerProps) {
  const { t } = useTranslation()
  const weekdays = t('datePicker.weekdays', { returnObjects: true }) as string[]
  const resolvedEmptyScopeLabel = emptyScopeLabel ?? t('datePicker.emptyScopeDefault')
  const resolvedAriaLabel = ariaLabel ?? t('datePicker.taskTimeAria')
  const relativeTimePresets: Array<{ value: TaskTimePreset; shortLabel: string }> = [
    { value: 'today', shortLabel: t('datePicker.today') },
    { value: '7d', shortLabel: '7d' },
    { value: '30d', shortLabel: '30d' },
    { value: 'month', shortLabel: t('datePicker.thisMonth') },
    { value: '90d', shortLabel: '90d' },
    { value: '1y', shortLabel: '1y' },
    { value: 'all', shortLabel: t('common.all') },
  ]
  const [open, setOpen] = useState(false)
  const popoverPresence = useAnimatedPresence(open, MOTION_EXIT_FAST_MS)
  const [tab, setTab] = useState<SyncLookbackTab>(() =>
    timePreset === 'custom' ? 'calendar' : 'relative',
  )
  const containerRef = useRef<HTMLDivElement | null>(null)

  const today = useMemo(() => new Date(), [])
  const todayStr = useMemo(() => formatLocalDateYMD(today), [today])

  const [viewYear, setViewYear] = useState(() => {
    const anchor = isValidDateYMD(since) ? since : isValidDateYMD(until) ? until : todayStr
    return Number(anchor.slice(0, 4))
  })
  const [viewMonth, setViewMonth] = useState(() => {
    const anchor = isValidDateYMD(since) ? since : isValidDateYMD(until) ? until : todayStr
    return Number(anchor.slice(5, 7)) - 1
  })

  // 日历交互草稿：点击第一天暂存 start，再点第二天确定闭区间 [min, max]
  const [draftStart, setDraftStart] = useState<string>('')
  const [customSinceInput, setCustomSinceInput] = useState(since)
  const [customUntilInput, setCustomUntilInput] = useState(until)

  useEffect(() => {
    if (!open) {
      return
    }
    const handlePointerDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    document.addEventListener('keydown', handleKeyDown)
    return () => {
      document.removeEventListener('mousedown', handlePointerDown)
      document.removeEventListener('keydown', handleKeyDown)
    }
  }, [open])

  const cells = useMemo(
    () => buildCalendarMonthGrid(viewYear, viewMonth, today),
    [viewYear, viewMonth, today],
  )

  const activeBounds = useMemo(
    () => resolveTimeRangeBounds(timePreset, since, until, today),
    [timePreset, since, until, today],
  )

  const handleToggleOpen = () => {
    setOpen((prev) => {
      const next = !prev
      if (next) {
        setTab(timePreset === 'custom' ? 'calendar' : 'relative')
        setDraftStart('')
        setCustomSinceInput(since)
        setCustomUntilInput(until)
        const anchor = isValidDateYMD(since) ? since : isValidDateYMD(until) ? until : todayStr
        setViewYear(Number(anchor.slice(0, 4)))
        setViewMonth(Number(anchor.slice(5, 7)) - 1)
      }
      return next
    })
  }

  const handleSelectPreset = (preset: TaskTimePreset) => {
    setDraftStart('')
    onChange({ timePreset: preset, since: '', until: '' })
    setOpen(false)
  }

  const handleSelectCalendarCell = (dateStr: string) => {
    if (!isValidDateYMD(dateStr) || dateStr > todayStr) {
      return
    }
    if (!draftStart) {
      setDraftStart(dateStr)
      setCustomSinceInput(dateStr)
      setCustomUntilInput(dateStr)
      return
    }
    const start = draftStart <= dateStr ? draftStart : dateStr
    const end = draftStart <= dateStr ? dateStr : draftStart
    setDraftStart('')
    setCustomSinceInput(start)
    setCustomUntilInput(end)
    onChange({ timePreset: 'custom', since: start, until: end })
    setOpen(false)
  }

  const handleApplyCustom = () => {
    let s = isValidDateYMD(customSinceInput) ? customSinceInput : ''
    let u = isValidDateYMD(customUntilInput) ? customUntilInput : ''
    if (!s && !u) {
      onChange({ timePreset: 'all', since: '', until: '' })
      setOpen(false)
      return
    }
    if (s && u && s > u) {
      const tmp = s
      s = u
      u = tmp
    }
    onChange({ timePreset: 'custom', since: s, until: u })
    setOpen(false)
  }

  const shiftMonth = (delta: number) => {
    const next = new Date(viewYear, viewMonth + delta, 1)
    setViewYear(next.getFullYear())
    setViewMonth(next.getMonth())
  }

  const canGoNextMonth =
    viewYear < today.getFullYear() ||
    (viewYear === today.getFullYear() && viewMonth < today.getMonth())

  const isFiltered = timePreset !== 'all'
  const fieldLabel = fieldDisplayLabel ?? TASK_TIME_FIELD_LABEL[timeField]
  const rangeLabel = formatCompactTriggerRange(timePreset, since, until)

  // 日历高亮区间：正在点选时显示 draftStart，否则显示当前生效的起止区间
  const highlightStart = draftStart || (timePreset === 'custom' ? activeBounds.sinceDate : '')
  const highlightEnd = draftStart || (timePreset === 'custom' ? activeBounds.untilDate : '')

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        onClick={handleToggleOpen}
        aria-label={resolvedAriaLabel}
        title={t('datePicker.filterByTitle', { field: fieldLabel, range: rangeLabel })}
        className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs transition-colors"
        style={{
          borderColor: open || isFiltered ? 'var(--askify-accent)' : 'var(--askify-control)',
          background: open || isFiltered ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
          color: open || isFiltered ? 'var(--askify-accent)' : 'var(--askify-text)',
          fontWeight: isFiltered ? 600 : 400,
        }}
      >
        <Calendar className="h-3.5 w-3.5 shrink-0 opacity-80" />
        <span
          style={{ color: open || isFiltered ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
        >
          {fieldLabel}
        </span>
        <span className="opacity-45">·</span>
        <span className="font-mono-tabular whitespace-nowrap">{rangeLabel}</span>
        <ChevronDown
          className={`h-3 w-3 shrink-0 opacity-70 transition-transform ${open ? 'rotate-180' : ''}`}
        />
      </button>

      {popoverPresence.mounted && (
        <div
          data-motion-surface="popover-panel"
          data-motion-state={popoverPresence.state}
          data-popover-origin="top-left"
          className="absolute left-0 top-[calc(100%+6px)] z-40 w-[324px] rounded-xl border p-2.5 shadow-lg"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-text)',
          }}
        >
          {/* 时间维度切换：更新时间 / 创建时间 / 完成时间 */}
          {!hideFieldSelector && (
            <div className="mb-2 flex items-center justify-between gap-2">
              <span className="text-[0.79rem] font-medium" style={{ color: 'var(--askify-muted)' }}>
                {t('datePicker.filterFieldLabel')}
              </span>
              <div
                className="inline-flex rounded-md p-0.5 text-[0.79rem]"
                style={{ background: 'var(--askify-raised)' }}
              >
                {(Object.keys(TASK_TIME_FIELD_LABEL) as TaskTimeField[]).map((k) => {
                  const active = timeField === k
                  return (
                    <button
                      key={k}
                      type="button"
                      onClick={() => onChange({ timeField: k })}
                      className="rounded px-2 py-0.5 transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                        boxShadow: active ? '0 1px 2px rgba(0, 0, 0, 0.06)' : 'none',
                      }}
                    >
                      {TASK_TIME_FIELD_LABEL[k]}
                    </button>
                  )
                })}
              </div>
            </div>
          )}

          {/* 3-tab 分段控制：相对 / 日历 / 自定义 */}
          <div
            className="grid grid-cols-3 rounded-lg p-0.5 text-xs"
            style={{ background: 'var(--askify-raised)' }}
          >
            {(
              [
                { id: 'relative', label: t('datePicker.tabRelative') },
                { id: 'calendar', label: t('datePicker.tabCalendar') },
                { id: 'custom', label: t('datePicker.tabCustom') },
              ] as const
            ).map((item) => {
              const active = tab === item.id
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setTab(item.id)}
                  className="rounded-md py-1.5 font-medium transition-colors"
                  style={{
                    background: active ? 'var(--askify-surface)' : 'transparent',
                    color: active ? 'var(--askify-text)' : 'var(--askify-muted)',
                    boxShadow: active ? '0 1px 2px rgba(0, 0, 0, 0.08)' : 'none',
                  }}
                >
                  {item.label}
                </button>
              )
            })}
          </div>

          {tab === 'relative' && (
            <div className="mt-2.5 space-y-2">
              <div
                className="grid grid-cols-7 rounded-lg border p-0.5 text-[0.82rem]"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {relativeTimePresets.map((opt) => {
                  const active = timePreset === opt.value
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      onClick={() => handleSelectPreset(opt.value)}
                      className="font-mono-tabular rounded-md py-1.5 font-medium transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        boxShadow: active ? '0 1px 2px rgba(0, 0, 0, 0.08)' : 'none',
                      }}
                    >
                      {opt.shortLabel}
                    </button>
                  )
                })}
              </div>
              <div
                className="font-mono-tabular px-0.5 text-[0.79rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                {activeBounds.sinceDate || activeBounds.untilDate
                  ? t('datePicker.currentRange', {
                      since: activeBounds.sinceDate || t('datePicker.unbounded'),
                      until: activeBounds.untilDate || t('datePicker.unbounded'),
                    })
                  : resolvedEmptyScopeLabel}
              </div>
            </div>
          )}

          {tab === 'calendar' && (
            <div className="mt-2.5">
              <div className="mb-2 flex items-center justify-between px-0.5">
                <button
                  type="button"
                  onClick={() => shiftMonth(-1)}
                  className="inline-flex h-6 w-6 items-center justify-center rounded border hover:opacity-80"
                  style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
                  title={t('datePicker.prevMonth')}
                >
                  <ChevronLeft className="h-3.5 w-3.5" />
                </button>
                <div className="flex items-center gap-2 text-xs font-semibold">
                  <span className="font-mono-tabular">
                    {t('datePicker.monthYear', { year: viewYear, month: viewMonth + 1 })}
                  </span>
                  <button
                    type="button"
                    onClick={() => {
                      setViewYear(today.getFullYear())
                      setViewMonth(today.getMonth())
                      handleSelectPreset('today')
                    }}
                    className="rounded px-1.5 py-0.5 text-[0.75rem] font-normal hover:underline"
                    style={{ color: 'var(--askify-accent)' }}
                  >
                    {t('datePicker.today')}
                  </button>
                </div>
                <button
                  type="button"
                  disabled={!canGoNextMonth}
                  onClick={() => shiftMonth(1)}
                  className="inline-flex h-6 w-6 items-center justify-center rounded border hover:opacity-80 disabled:opacity-35"
                  style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
                  title={t('datePicker.nextMonth')}
                >
                  <ChevronRight className="h-3.5 w-3.5" />
                </button>
              </div>

              <div className="grid grid-cols-7 gap-0.5 text-center text-[0.75rem]">
                {weekdays.map((w) => (
                  <div
                    key={w}
                    className="py-1 font-medium"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {w}
                  </div>
                ))}
                {cells.map((cell) => {
                  const isEdge =
                    (highlightStart && cell.dateStr === highlightStart) ||
                    (highlightEnd && cell.dateStr === highlightEnd)
                  const inBetween =
                    Boolean(highlightStart && highlightEnd) &&
                    cell.dateStr > highlightStart &&
                    cell.dateStr < highlightEnd
                  return (
                    <button
                      key={cell.dateStr}
                      type="button"
                      disabled={cell.isFuture}
                      onClick={() => handleSelectCalendarCell(cell.dateStr)}
                      className="font-mono-tabular h-7 rounded-md text-[0.79rem] transition-colors disabled:cursor-not-allowed disabled:opacity-30"
                      style={{
                        background: isEdge
                          ? 'var(--askify-accent)'
                          : inBetween
                            ? 'var(--askify-accent-soft)'
                            : 'transparent',
                        color: isEdge
                          ? 'var(--askify-accent-fg)'
                          : inBetween
                            ? 'var(--askify-accent)'
                            : cell.inCurrentMonth
                              ? 'var(--askify-text)'
                              : 'var(--askify-muted)',
                        border:
                          cell.isToday && !isEdge
                            ? '1px solid var(--askify-accent)'
                            : '1px solid transparent',
                        opacity: cell.inCurrentMonth || isEdge || inBetween ? 1 : 0.45,
                      }}
                    >
                      {cell.day}
                    </button>
                  )
                })}
              </div>

              <div className="mt-2 flex items-center justify-between gap-2 px-0.5 text-[0.79rem]">
                <span style={{ color: 'var(--askify-muted)' }}>
                  {draftStart
                    ? t('datePicker.draftStartHint', { date: draftStart })
                    : t('datePicker.pickRangeHint')}
                </span>
                {(draftStart || isFiltered) && (
                  <button
                    type="button"
                    onClick={() => handleSelectPreset('all')}
                    className="shrink-0 hover:underline"
                    style={{ color: 'var(--askify-accent)' }}
                  >
                    {t('common.clear')}
                  </button>
                )}
              </div>
            </div>
          )}

          {tab === 'custom' && (
            <div className="mt-2.5 space-y-2.5 text-xs">
              <div className="grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <label
                    htmlFor="task-time-range-since"
                    className="block text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('datePicker.startDate')}
                  </label>
                  <input
                    id="task-time-range-since"
                    type="date"
                    max={todayStr}
                    value={customSinceInput}
                    onChange={(e) => setCustomSinceInput(e.target.value)}
                    className="font-mono-tabular h-7 w-full rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <label
                    htmlFor="task-time-range-until"
                    className="block text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {t('datePicker.endDate')}
                  </label>
                  <input
                    id="task-time-range-until"
                    type="date"
                    max={todayStr}
                    value={customUntilInput}
                    onChange={(e) => setCustomUntilInput(e.target.value)}
                    className="font-mono-tabular h-7 w-full rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
              </div>
              <div className="flex items-center justify-between pt-0.5">
                <button
                  type="button"
                  onClick={() => handleSelectPreset('all')}
                  className="text-[0.79rem] hover:underline"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('datePicker.resetAllTime')}
                </button>
                <button
                  type="button"
                  onClick={handleApplyCustom}
                  className="h-7 rounded-md px-3 text-xs font-medium"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  {t('datePicker.applyRange')}
                </button>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
