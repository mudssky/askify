import { describe, expect, it } from 'vitest'
import { getAppLocale, setAppLocale } from '../i18n'
import {
  buildCalendarMonthGrid,
  buildSyncLookbackParams,
  DEFAULT_SYNC_LOOKBACK,
  describeSyncLookbackHint,
  formatSyncLookbackLabel,
  normalizeSyncLookback,
} from './syncLookback'

describe('syncLookback helpers', () => {
  it('normalizes persisted values and falls back to 7d default', () => {
    expect(normalizeSyncLookback(null)).toEqual(DEFAULT_SYNC_LOOKBACK)
    expect(normalizeSyncLookback({ mode: 'relative', preset: '90d' })).toEqual({
      mode: 'relative',
      preset: '90d',
    })
    expect(normalizeSyncLookback({ mode: 'relative', preset: 'invalid' })).toEqual(
      DEFAULT_SYNC_LOOKBACK,
    )
    expect(normalizeSyncLookback({ mode: 'date', date: '2026-12-01' })).toEqual({
      mode: 'date',
      preset: '7d',
      date: '2026-12-01',
    })
    expect(normalizeSyncLookback({ mode: 'date', date: '2026-02-31' })).toEqual(
      DEFAULT_SYNC_LOOKBACK,
    )
    expect(normalizeSyncLookback({ mode: 'days', days: 14 })).toEqual({
      mode: 'days',
      preset: '7d',
      days: 14,
    })
    expect(normalizeSyncLookback({ mode: 'days', days: 99999 })).toEqual({
      mode: 'days',
      preset: '7d',
      days: 3650,
    })
  })

  it('builds API params and display labels cleanly across modes', () => {
    expect(buildSyncLookbackParams({ mode: 'relative', preset: '7d' })).toEqual({
      lookback_days: 7,
    })
    expect(buildSyncLookbackParams({ mode: 'relative', preset: '1y' })).toEqual({
      lookback_days: 365,
    })
    expect(buildSyncLookbackParams({ mode: 'relative', preset: 'all' })).toEqual({
      full: true,
    })
    expect(buildSyncLookbackParams({ mode: 'days', preset: '7d', days: 21 })).toEqual({
      lookback_days: 21,
    })

    const dateParams = buildSyncLookbackParams({
      mode: 'date',
      preset: '7d',
      date: '2026-12-10',
    })
    expect(dateParams.since).toBeDefined()
    expect(Number.isNaN(Date.parse(dateParams.since ?? ''))).toBe(false)

    const prevLocale = getAppLocale()
    try {
      setAppLocale('zh-CN', { persist: false })
      expect(formatSyncLookbackLabel({ mode: 'relative', preset: '7d' })).toBe('最近 7 天')
      expect(formatSyncLookbackLabel({ mode: 'relative', preset: 'all' })).toBe('全部历史')
      expect(formatSyncLookbackLabel({ mode: 'date', preset: '7d', date: '2026-12-10' })).toBe(
        '2026-12-10 起',
      )
      expect(formatSyncLookbackLabel({ mode: 'days', preset: '7d', days: 14 })).toBe('最近 14 天')

      setAppLocale('en', { persist: false })
      expect(formatSyncLookbackLabel({ mode: 'relative', preset: '7d' })).toBe('Last 7 days')
      expect(formatSyncLookbackLabel({ mode: 'relative', preset: 'all' })).toBe('All history')
      expect(formatSyncLookbackLabel({ mode: 'date', preset: '7d', date: '2026-12-10' })).toBe(
        'Since 2026-12-10',
      )
      expect(formatSyncLookbackLabel({ mode: 'days', preset: '7d', days: 14 })).toBe('Last 14 days')
    } finally {
      setAppLocale(prevLocale, { persist: false })
    }

    const hint = describeSyncLookbackHint(
      { mode: 'relative', preset: '7d' },
      new Date(2026, 11, 21, 12, 0, 0),
    )
    expect(hint).toContain('2026-12-14')
  })

  it('builds a 42-cell Monday-first calendar grid and marks today/future accurately', () => {
    const today = new Date(2026, 11, 21) // 2026-12-21
    const cells = buildCalendarMonthGrid(2026, 11, today)
    expect(cells).toHaveLength(42)
    const dec21 = cells.find((c) => c.dateStr === '2026-12-21')
    const dec22 = cells.find((c) => c.dateStr === '2026-12-22')
    const dec01 = cells.find((c) => c.dateStr === '2026-12-01')
    expect(dec21?.isToday).toBe(true)
    expect(dec21?.isFuture).toBe(false)
    expect(dec22?.isFuture).toBe(true)
    expect(dec01?.inCurrentMonth).toBe(true)
  })
})
