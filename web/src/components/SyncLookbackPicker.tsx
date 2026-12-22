import { Calendar, ChevronDown, ChevronLeft, ChevronRight } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  buildCalendarMonthGrid,
  describeSyncLookbackHint,
  formatLocalDateYMD,
  formatSyncLookbackLabel,
  isValidDateYMD,
  RELATIVE_LOOKBACK_OPTIONS,
  type RelativeLookbackPreset,
  type SyncLookbackSelection,
  type SyncLookbackTab,
} from '../lib/syncLookback'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

interface SyncLookbackPickerProps {
  value: SyncLookbackSelection
  onChange: (next: SyncLookbackSelection) => void
  disabled?: boolean
}

export function SyncLookbackPicker({ value, onChange, disabled }: SyncLookbackPickerProps) {
  const { t } = useTranslation()
  const weekdays = t('datePicker.weekdays', { returnObjects: true }) as string[]
  const [open, setOpen] = useState(false)
  const popoverPresence = useAnimatedPresence(open, MOTION_EXIT_FAST_MS)
  const [tab, setTab] = useState<SyncLookbackTab>(() =>
    value.mode === 'date' ? 'calendar' : value.mode === 'days' ? 'custom' : 'relative',
  )
  const containerRef = useRef<HTMLDivElement | null>(null)

  const today = useMemo(() => new Date(), [])
  const todayStr = useMemo(() => formatLocalDateYMD(today), [today])

  const [viewYear, setViewYear] = useState(() => {
    if (value.mode === 'date' && value.date && isValidDateYMD(value.date)) {
      return Number(value.date.slice(0, 4))
    }
    return today.getFullYear()
  })
  const [viewMonth, setViewMonth] = useState(() => {
    if (value.mode === 'date' && value.date && isValidDateYMD(value.date)) {
      return Number(value.date.slice(5, 7)) - 1
    }
    return today.getMonth()
  })
  const [customDaysInput, setCustomDaysInput] = useState(() =>
    String(value.mode === 'days' && value.days ? value.days : 14),
  )
  const [customDateInput, setCustomDateInput] = useState(() =>
    value.mode === 'date' && value.date ? value.date : todayStr,
  )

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

  const handleToggleOpen = () => {
    if (disabled) {
      return
    }
    setOpen((prev) => {
      const next = !prev
      if (next) {
        setTab(value.mode === 'date' ? 'calendar' : value.mode === 'days' ? 'custom' : 'relative')
        if (value.mode === 'date' && value.date && isValidDateYMD(value.date)) {
          setViewYear(Number(value.date.slice(0, 4)))
          setViewMonth(Number(value.date.slice(5, 7)) - 1)
          setCustomDateInput(value.date)
        }
        if (value.mode === 'days' && value.days) {
          setCustomDaysInput(String(value.days))
        }
      }
      return next
    })
  }

  const handleSelectRelative = (preset: RelativeLookbackPreset) => {
    onChange({ mode: 'relative', preset })
    setOpen(false)
  }

  const handleSelectCalendarDate = (dateStr: string) => {
    if (!isValidDateYMD(dateStr) || dateStr > todayStr) {
      return
    }
    onChange({ mode: 'date', preset: '7d', date: dateStr })
    setCustomDateInput(dateStr)
    setOpen(false)
  }

  const handleApplyCustomDays = () => {
    const parsed = Number.parseInt(customDaysInput, 10)
    if (!Number.isFinite(parsed) || parsed < 1) {
      return
    }
    const clamped = Math.max(1, Math.min(3650, parsed))
    setCustomDaysInput(String(clamped))
    onChange({ mode: 'days', preset: '7d', days: clamped })
    setOpen(false)
  }

  const handleApplyCustomDate = () => {
    if (!isValidDateYMD(customDateInput) || customDateInput > todayStr) {
      return
    }
    onChange({ mode: 'date', preset: '7d', date: customDateInput })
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

  const label = formatSyncLookbackLabel(value)
  const hint = describeSyncLookbackHint(value, today)

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        disabled={disabled}
        onClick={handleToggleOpen}
        title={t('datePicker.syncWindowTitle', { label, hint })}
        className="inline-flex h-7 items-center gap-1.5 rounded-md border px-2 text-xs transition-colors disabled:opacity-50"
        style={{
          borderColor: open ? 'var(--askify-accent)' : 'var(--askify-border)',
          background: open ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
          color: open ? 'var(--askify-accent)' : 'var(--askify-text)',
        }}
      >
        <Calendar className="h-3.5 w-3.5 shrink-0 opacity-80" />
        <span className="hidden text-[0.79rem] sm:inline" style={{ color: 'var(--askify-muted)' }}>
          {t('datePicker.lookbackShort')}
        </span>
        <span className="font-mono-tabular whitespace-nowrap">{label}</span>
        <ChevronDown
          className={`h-3 w-3 shrink-0 opacity-70 transition-transform ${open ? 'rotate-180' : ''}`}
        />
      </button>

      {popoverPresence.mounted && (
        <div
          data-motion-surface="popover-panel"
          data-motion-state={popoverPresence.state}
          data-popover-origin="top-right"
          className="absolute right-0 top-[calc(100%+6px)] z-40 w-[308px] rounded-xl border p-2.5 shadow-lg"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-text)',
          }}
        >
          {/* 顶部分段 Tab：相对 / 日历 / 自定义 */}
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
                className="grid grid-cols-5 rounded-lg border p-0.5 text-xs"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
              >
                {RELATIVE_LOOKBACK_OPTIONS.map((opt) => {
                  const active = value.mode === 'relative' && value.preset === opt.value
                  return (
                    <button
                      key={opt.value}
                      type="button"
                      onClick={() => handleSelectRelative(opt.value)}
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
                className="px-0.5 text-[0.79rem] leading-relaxed"
                style={{ color: 'var(--askify-muted)' }}
              >
                {hint}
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
                      handleSelectCalendarDate(todayStr)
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
                  const selected = value.mode === 'date' && value.date === cell.dateStr
                  return (
                    <button
                      key={cell.dateStr}
                      type="button"
                      disabled={cell.isFuture}
                      onClick={() => handleSelectCalendarDate(cell.dateStr)}
                      className="font-mono-tabular h-7 rounded-md text-[0.79rem] transition-colors disabled:cursor-not-allowed disabled:opacity-30"
                      style={{
                        background: selected ? 'var(--askify-accent)' : 'transparent',
                        color: selected
                          ? 'var(--askify-accent-fg)'
                          : cell.inCurrentMonth
                            ? 'var(--askify-text)'
                            : 'var(--askify-muted)',
                        border:
                          cell.isToday && !selected
                            ? '1px solid var(--askify-accent)'
                            : '1px solid transparent',
                        opacity: cell.inCurrentMonth || selected ? 1 : 0.45,
                      }}
                    >
                      {cell.day}
                    </button>
                  )
                })}
              </div>
              <div className="mt-2 px-0.5 text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                {t('datePicker.syncCalendarHint')}
              </div>
            </div>
          )}

          {tab === 'custom' && (
            <div className="mt-2.5 space-y-2.5 text-xs">
              <div className="space-y-1">
                <label
                  htmlFor="sync-lookback-custom-days"
                  className="block text-[0.79rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('datePicker.customRecentDaysLabel')}
                </label>
                <div className="flex items-center gap-1.5">
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('datePicker.recentPrefix')}
                  </span>
                  <input
                    id="sync-lookback-custom-days"
                    type="number"
                    min={1}
                    max={3650}
                    value={customDaysInput}
                    onChange={(e) => setCustomDaysInput(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        handleApplyCustomDays()
                      }
                    }}
                    className="font-mono-tabular h-7 w-20 rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                  <span style={{ color: 'var(--askify-muted)' }}>{t('datePicker.daysSuffix')}</span>
                  <button
                    type="button"
                    onClick={handleApplyCustomDays}
                    className="ml-auto h-7 rounded-md px-2.5 text-xs font-medium"
                    style={{
                      background: 'var(--askify-accent)',
                      color: 'var(--askify-accent-fg)',
                    }}
                  >
                    {t('datePicker.apply')}
                  </button>
                </div>
              </div>

              <div
                className="border-t pt-2.5 space-y-1"
                style={{ borderColor: 'var(--askify-rule)' }}
              >
                <label
                  htmlFor="sync-lookback-custom-date"
                  className="block text-[0.79rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('datePicker.customExactDateLabel')}
                </label>
                <div className="flex items-center gap-1.5">
                  <input
                    id="sync-lookback-custom-date"
                    type="date"
                    max={todayStr}
                    value={customDateInput}
                    onChange={(e) => setCustomDateInput(e.target.value)}
                    className="font-mono-tabular h-7 flex-1 rounded-md border px-2 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                  <button
                    type="button"
                    disabled={!isValidDateYMD(customDateInput) || customDateInput > todayStr}
                    onClick={handleApplyCustomDate}
                    className="h-7 rounded-md px-2.5 text-xs font-medium disabled:opacity-40"
                    style={{
                      background: 'var(--askify-accent)',
                      color: 'var(--askify-accent-fg)',
                    }}
                  >
                    {t('datePicker.apply')}
                  </button>
                </div>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
