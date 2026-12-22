import { QueryClient } from '@tanstack/react-query'
import type { ArtifactQueryParams, NoticeQueryParams } from './api'
import type { ServerEvent } from './types'

export interface ShareListQueryParams {
  target_kind?: string
  status?: string
  q?: string
}

/**
 * 全站统一 TanStack Query Key 工厂：
 * 保证不同组件对同一资源的请求自动去重、缓存共享，且 SSE 推送事件可按领域前缀精准失效。
 */
export const queryKeys = {
  health: () => ['health'] as const,
  mode: () => ['mode'] as const,
  preferences: () => ['preferences'] as const,
  items: {
    all: () => ['items'] as const,
    list: (status = 'all') => ['items', status] as const,
  },
  notices: {
    all: () => ['notices'] as const,
    recent: (limit = 40) => ['notices', 'recent', limit] as const,
    list: (params: NoticeQueryParams) => ['notices', 'list', params] as const,
  },
  artifacts: {
    all: () => ['artifacts'] as const,
    list: (params: ArtifactQueryParams) => ['artifacts', 'list', params] as const,
  },
  workspaces: {
    all: () => ['workspaces'] as const,
    list: () => ['workspaces', 'list'] as const,
    overview: (wsId: string, days: number) => ['workspaces', 'overview', wsId, days] as const,
    tasks: (wsId: string, params: Record<string, unknown>) =>
      ['workspaces', 'tasks', wsId, params] as const,
    events: (wsId: string, params: Record<string, unknown>) =>
      ['workspaces', 'events', wsId, params] as const,
  },
  shares: {
    all: () => ['shares'] as const,
    list: (params: ShareListQueryParams) => ['shares', 'list', params] as const,
    itemSummary: (itemId: string) => ['shares', 'item-summary', itemId] as const,
  },
  desktop: {
    all: () => ['desktop'] as const,
    status: () => ['desktop', 'status'] as const,
    onboarding: () => ['desktop', 'onboarding'] as const,
  },
} as const

export function createAppQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        // 实时更新主要由 SSE 驱动失效，15s staleTime 让跨 Tab 切页秒开且不产生冗余拉取
        staleTime: 15_000,
        gcTime: 5 * 60_000,
        retry: 1,
        refetchOnWindowFocus: false,
      },
    },
  })
}

export const appQueryClient = createAppQueryClient()

/**
 * 将服务端 SSE 推送事件精准映射为 TanStack Query 缓存失效，
 * 避免全量刷新并让所有订阅同一领域数据的页面自动同步最新状态。
 */
export function invalidateQueriesForServerEvent(qc: QueryClient, ev: ServerEvent): void {
  switch (ev.type) {
    case 'item.created':
    case 'item.updated':
      void qc.invalidateQueries({ queryKey: queryKeys.items.all() })
      void qc.invalidateQueries({ queryKey: queryKeys.health() })
      void qc.invalidateQueries({ queryKey: queryKeys.artifacts.all() })
      return
    case 'artifact.created':
    case 'artifact.updated':
    case 'artifact.deleted':
      void qc.invalidateQueries({ queryKey: queryKeys.artifacts.all() })
      return
    case 'workspace.updated':
      void qc.invalidateQueries({ queryKey: queryKeys.workspaces.all() })
      return
    case 'notice.created':
    case 'notice.updated':
    case 'notice.read':
    case 'notice.deleted':
      void qc.invalidateQueries({ queryKey: queryKeys.notices.all() })
      return
    case 'share.updated':
      void qc.invalidateQueries({ queryKey: queryKeys.shares.all() })
      return
    case 'mode.changed':
      void qc.invalidateQueries({ queryKey: queryKeys.mode() })
      return
    case 'preferences.updated':
      void qc.invalidateQueries({ queryKey: queryKeys.preferences() })
      return
    default:
      return
  }
}
