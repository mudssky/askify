import { describe, expect, it, vi } from 'vitest'
import { createAppQueryClient, invalidateQueriesForServerEvent, queryKeys } from './queryClient'

describe('queryClient & SSE invalidation bridge', () => {
  it('invalidates only matching domain query prefixes for each SSE event type', () => {
    const qc = createAppQueryClient()
    const spy = vi.spyOn(qc, 'invalidateQueries')

    invalidateQueriesForServerEvent(qc, {
      type: 'artifact.created',
      timestamp: '2026-12-22T00:00:00Z',
    })
    expect(spy).toHaveBeenCalledTimes(1)
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.artifacts.all() })

    spy.mockClear()
    invalidateQueriesForServerEvent(qc, {
      type: 'share.updated',
      timestamp: '2026-12-22T00:00:00Z',
    })
    expect(spy).toHaveBeenCalledTimes(1)
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.shares.all() })

    spy.mockClear()
    invalidateQueriesForServerEvent(qc, {
      type: 'item.updated',
      timestamp: '2026-12-22T00:00:00Z',
    })
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.items.all() })
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.health() })
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.artifacts.all() })

    spy.mockClear()
    invalidateQueriesForServerEvent(qc, {
      type: 'workspace.updated',
      timestamp: '2026-12-22T00:00:00Z',
    })
    expect(spy).toHaveBeenCalledTimes(1)
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.workspaces.all() })

    spy.mockClear()
    invalidateQueriesForServerEvent(qc, {
      type: 'notice.read',
      timestamp: '2026-12-22T00:00:00Z',
    })
    expect(spy).toHaveBeenCalledTimes(1)
    expect(spy).toHaveBeenCalledWith({ queryKey: queryKeys.notices.all() })
  })

  it('produces stable hierarchical query keys', () => {
    expect(queryKeys.shares.itemSummary('ask-1')).toEqual(['shares', 'item-summary', 'ask-1'])
    expect(queryKeys.workspaces.overview('ws-1', 30)).toEqual([
      'workspaces',
      'overview',
      'ws-1',
      30,
    ])
  })
})
