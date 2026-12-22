import { keepPreviousData, useQuery } from '@tanstack/react-query'
import {
  type ArtifactQueryParams,
  fetchArtifacts,
  fetchHealth,
  fetchItems,
  fetchMode,
  fetchNoticeList,
  fetchWorkspaceOverview,
  fetchWorkspaces,
  type NoticeQueryParams,
} from './api'
import { queryKeys, type ShareListQueryParams } from './queryClient'
import { fetchAllShares, fetchItemShareSummary } from './share'

export function useHealthQuery() {
  return useQuery({
    queryKey: queryKeys.health(),
    queryFn: fetchHealth,
  })
}

export function useModeQuery() {
  return useQuery({
    queryKey: queryKeys.mode(),
    queryFn: fetchMode,
  })
}

export function useItemsQuery(status = 'all') {
  return useQuery({
    queryKey: queryKeys.items.list(status),
    queryFn: () => fetchItems(status),
  })
}

export function useWorkspacesQuery() {
  return useQuery({
    queryKey: queryKeys.workspaces.list(),
    queryFn: fetchWorkspaces,
  })
}

export function useWorkspaceOverviewQuery(wsId: string, days: number, enabled = true) {
  return useQuery({
    queryKey: queryKeys.workspaces.overview(wsId, days),
    queryFn: () => fetchWorkspaceOverview(wsId, days),
    enabled: enabled && Boolean(wsId),
    placeholderData: keepPreviousData,
  })
}

export function useArtifactsQuery(params: ArtifactQueryParams, enabled = true) {
  return useQuery({
    queryKey: queryKeys.artifacts.list(params),
    queryFn: () => fetchArtifacts(params),
    enabled,
    placeholderData: keepPreviousData,
  })
}

export function useNoticeListQuery(params: NoticeQueryParams, enabled = true) {
  return useQuery({
    queryKey: queryKeys.notices.list(params),
    queryFn: () => fetchNoticeList(params),
    enabled,
    placeholderData: keepPreviousData,
  })
}

export function useItemShareSummaryQuery(itemId: string) {
  return useQuery({
    queryKey: queryKeys.shares.itemSummary(itemId),
    queryFn: () => fetchItemShareSummary(itemId),
    enabled: Boolean(itemId),
  })
}

export function useShareListQuery(params: ShareListQueryParams) {
  return useQuery({
    queryKey: queryKeys.shares.list(params),
    queryFn: () => fetchAllShares(params),
    placeholderData: keepPreviousData,
  })
}
