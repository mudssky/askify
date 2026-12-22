import { describe, expect, it } from 'vitest'
import {
  isQuietHoursActiveAt,
  markAllNoticesReadInList,
  removeNoticeInList,
  updateNoticeReadInList,
  upsertNoticeInList,
} from './notices'
import type { Notice } from './types'

describe('notices helpers', () => {
  it('evaluates overnight and daytime quiet hours accurately', () => {
    const overnight = {
      enabled: true,
      start: '23:00',
      end: '08:00',
      timezone: 'UTC',
      allow_urgent: true,
      summary_on_end: true,
    }
    expect(isQuietHoursActiveAt(overnight, new Date('2026-12-22T23:15:00Z'))).toBe(true)
    expect(isQuietHoursActiveAt(overnight, new Date('2026-12-23T07:59:00Z'))).toBe(true)
    expect(isQuietHoursActiveAt(overnight, new Date('2026-12-23T08:00:00Z'))).toBe(false)
    expect(isQuietHoursActiveAt(overnight, new Date('2026-12-22T15:00:00Z'))).toBe(false)

    const daytime = { ...overnight, start: '12:00', end: '14:00' }
    expect(isQuietHoursActiveAt(daytime, new Date('2026-12-22T12:30:00Z'))).toBe(true)
    expect(isQuietHoursActiveAt(daytime, new Date('2026-12-22T14:00:00Z'))).toBe(false)

    expect(
      isQuietHoursActiveAt({ ...overnight, enabled: false }, new Date('2026-12-22T23:30:00Z')),
    ).toBe(false)
  })

  it('upserts, marks read, and removes notices cleanly', () => {
    const n1: Notice = {
      id: 'nt-1',
      title: 'First',
      level: 'info',
      occurrence_count: 1,
      read: false,
      created_at: '2026-12-22T10:00:00Z',
    }
    const n2: Notice = {
      id: 'nt-2',
      title: 'Second',
      level: 'warn',
      occurrence_count: 1,
      read: false,
      created_at: '2026-12-22T10:01:00Z',
    }
    let list = upsertNoticeInList([n1], n2)
    expect(list.map((n) => n.id)).toEqual(['nt-2', 'nt-1'])

    // 折叠更新旧通知应移至顶部
    list = upsertNoticeInList(list, { ...n1, occurrence_count: 2, body: 'updated' })
    expect(list.map((n) => n.id)).toEqual(['nt-1', 'nt-2'])
    expect(list[0].occurrence_count).toBe(2)

    list = updateNoticeReadInList(list, 'nt-1', true)
    expect(list[0].read).toBe(true)
    expect(list[1].read).toBe(false)

    list = markAllNoticesReadInList(list)
    expect(list.every((n) => n.read)).toBe(true)

    list = removeNoticeInList(list, 'nt-1')
    expect(list.map((n) => n.id)).toEqual(['nt-2'])
  })
})
