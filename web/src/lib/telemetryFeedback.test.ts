import { describe, expect, it } from 'vitest'
import {
  filterAndSortTelemetryFeedbacks,
  isFeedbackDone,
  normalizeFeedbackStatus,
  parseTelemetryFeedbackEvent,
  summarizeTelemetryFeedbackCounts,
} from './telemetryFeedback'
import type { WorkspaceTelemetryEvent, WorkspaceTelemetryFeedbackItem } from './types'

describe('telemetryFeedback helpers', () => {
  it('normalizes feedback statuses and identifies done states', () => {
    expect(normalizeFeedbackStatus(undefined)).toBe('open')
    expect(normalizeFeedbackStatus('')).toBe('open')
    expect(normalizeFeedbackStatus('OPEN')).toBe('open')
    expect(normalizeFeedbackStatus('resolved')).toBe('resolved')
    expect(normalizeFeedbackStatus('wontfix')).toBe('wontfix')
    expect(normalizeFeedbackStatus('unknown')).toBe('open')

    expect(isFeedbackDone('open')).toBe(false)
    expect(isFeedbackDone(undefined)).toBe(false)
    expect(isFeedbackDone('resolved')).toBe(true)
    expect(isFeedbackDone('wontfix')).toBe(true)
  })

  it('sorts open feedbacks before resolved/wontfix and filters cleanly', () => {
    const items: WorkspaceTelemetryFeedbackItem[] = [
      {
        event_id: 'done-new',
        ts: '2026-12-26T10:00:00Z',
        category: 'cli',
        severity: 'high',
        status: 'resolved',
        summary: '最新但已处理',
      },
      {
        event_id: 'open-old',
        ts: '2026-12-25T08:00:00Z',
        category: 'doc',
        severity: 'low',
        status: 'open',
        summary: '较早但未处理',
      },
      {
        event_id: 'wontfix-mid',
        ts: '2026-12-26T09:00:00Z',
        category: 'idea',
        severity: 'low',
        status: 'wontfix',
        summary: '已忽略',
      },
      {
        event_id: 'open-legacy',
        ts: '2026-12-26T07:00:00Z',
        category: 'bug',
        severity: 'medium',
        summary: '缺省 status 视作 open',
      },
    ]

    const all = filterAndSortTelemetryFeedbacks(items, 'all')
    expect(all.map((x) => x.event_id)).toEqual([
      'open-legacy',
      'open-old',
      'done-new',
      'wontfix-mid',
    ])

    expect(filterAndSortTelemetryFeedbacks(items, 'open').map((x) => x.event_id)).toEqual([
      'open-legacy',
      'open-old',
    ])
    expect(filterAndSortTelemetryFeedbacks(items, 'done').map((x) => x.event_id)).toEqual([
      'done-new',
      'wontfix-mid',
    ])

    expect(summarizeTelemetryFeedbackCounts(items)).toEqual({ total: 4, open: 2, done: 2 })
    expect(summarizeTelemetryFeedbackCounts(items, 10, 3)).toEqual({ total: 10, open: 3, done: 7 })
  })

  it('parses both feedback add and feedback resolve raw telemetry events', () => {
    const addEv: WorkspaceTelemetryEvent = {
      schema_version: 1,
      event_id: 'ev-1',
      ts: '2026-12-26T08:00:00Z',
      action: 'feedback',
      subaction: 'add',
      duration_ms: 12,
      ok: true,
      exit_code: 0,
      payload: {
        category: 'cli',
        severity: 'high',
        summary: '归档被误拦',
        suggestion: '放宽 planning 检查',
      },
    }
    expect(parseTelemetryFeedbackEvent(addEv)).toEqual({
      kind: 'add',
      category: 'cli',
      severity: 'high',
      summary: '归档被误拦',
      cmd: undefined,
      suggestion: '放宽 planning 检查',
    })

    const resolveEv: WorkspaceTelemetryEvent = {
      schema_version: 1,
      event_id: 'ev-2',
      ts: '2026-12-26T09:00:00Z',
      action: 'feedback',
      subaction: 'resolve',
      duration_ms: 8,
      ok: true,
      exit_code: 0,
      payload: {
        target_event_id: '1b9cbabc11454a23a7bdc07e22e73a8c',
        status: 'resolved',
        note: '已在 fern-flow 修复',
      },
    }
    expect(parseTelemetryFeedbackEvent(resolveEv)).toEqual({
      kind: 'resolve',
      targetEventId: '1b9cbabc11454a23a7bdc07e22e73a8c',
      status: 'resolved',
      note: '已在 fern-flow 修复',
    })
  })
})
