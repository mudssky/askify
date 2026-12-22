import type { DesktopStatus } from './types'

export type AppTab = 'workbench' | 'history' | 'artifacts' | 'workspaces' | 'shares' | 'settings'
export type WorkspaceSubTab = 'tasks' | 'roadmaps' | 'specs' | 'telemetry'

export interface AppRoute {
  tab: AppTab
  itemId?: string | null
  artifactId?: string | null
  wsId?: string
  wsSub?: WorkspaceSubTab
}

export interface NavHistoryState {
  entries: AppRoute[]
  index: number
}

const VALID_TABS: readonly AppTab[] = [
  'workbench',
  'history',
  'artifacts',
  'workspaces',
  'shares',
  'settings',
]
const VALID_WS_SUBS: readonly WorkspaceSubTab[] = ['tasks', 'roadmaps', 'specs', 'telemetry']

export function isValidAppTab(raw: string | null | undefined): raw is AppTab {
  return Boolean(raw && VALID_TABS.includes(raw as AppTab))
}

export function isValidWorkspaceSubTab(raw: string | null | undefined): raw is WorkspaceSubTab {
  return Boolean(raw && VALID_WS_SUBS.includes(raw as WorkspaceSubTab))
}

/**
 * 规范化应用路由，剔除与当前 Tab 无关的字段，确保路由比较与历史去重稳定可靠。
 */
export function normalizeAppRoute(route: AppRoute): AppRoute {
  if (route.tab === 'workbench') {
    const itemId = route.itemId?.trim() || null
    return itemId ? { tab: 'workbench', itemId } : { tab: 'workbench', itemId: null }
  }
  if (route.tab === 'artifacts') {
    const artifactId = route.artifactId?.trim() || null
    return artifactId ? { tab: 'artifacts', artifactId } : { tab: 'artifacts', artifactId: null }
  }
  if (route.tab === 'workspaces') {
    const wsId = route.wsId?.trim() || undefined
    const wsSub: WorkspaceSubTab = isValidWorkspaceSubTab(route.wsSub) ? route.wsSub : 'tasks'
    return wsId ? { tab: 'workspaces', wsId, wsSub } : { tab: 'workspaces', wsSub }
  }
  return { tab: route.tab }
}

export function routesEqual(
  a: AppRoute | null | undefined,
  b: AppRoute | null | undefined,
): boolean {
  if (!a || !b) {
    return false
  }
  const na = normalizeAppRoute(a)
  const nb = normalizeAppRoute(b)
  if (na.tab !== nb.tab) {
    return false
  }
  if (na.tab === 'workbench') {
    return (na.itemId ?? null) === (nb.itemId ?? null)
  }
  if (na.tab === 'artifacts') {
    return (na.artifactId ?? null) === (nb.artifactId ?? null)
  }
  if (na.tab === 'workspaces') {
    return (na.wsId ?? '') === (nb.wsId ?? '') && (na.wsSub ?? 'tasks') === (nb.wsSub ?? 'tasks')
  }
  return true
}

/**
 * 从 URL 查询串解析当前主视图路由（支持 ?tab=、?item=、?artifact=、?ws=、?sub= 深链）。
 */
export function parseAppRouteFromSearch(search: string): AppRoute {
  const params = new URLSearchParams(search)
  const tabRaw = (params.get('tab') ?? '').trim().toLowerCase()
  const itemRaw = params.get('item')?.trim() || null
  const artifactRaw = params.get('artifact')?.trim() || null
  const wsRaw = params.get('ws')?.trim() || undefined
  const subRaw = (params.get('sub') ?? '').trim().toLowerCase()

  let tab: AppTab = 'workbench'
  if (isValidAppTab(tabRaw)) {
    tab = tabRaw
  } else if (artifactRaw && !itemRaw) {
    tab = 'artifacts'
  } else if (wsRaw && !itemRaw) {
    tab = 'workspaces'
  }

  return normalizeAppRoute({
    tab,
    itemId: tab === 'workbench' ? itemRaw : null,
    artifactId: tab === 'artifacts' ? artifactRaw : null,
    wsId: tab === 'workspaces' ? wsRaw : undefined,
    wsSub: tab === 'workspaces' && isValidWorkspaceSubTab(subRaw) ? subRaw : undefined,
  })
}

/**
 * 将应用路由序列化为干净的 URL 查询串（如 ?item=ask-1、?tab=artifacts&artifact=art-1、?tab=workspaces&ws=demo&sub=roadmaps）。
 * 传入 preserveSearch 时会保留 embed/theme 等非路由环境参数；公开分享链接不传 preserveSearch。
 */
export function buildAppRouteSearch(route: AppRoute, preserveSearch?: string): string {
  const norm = normalizeAppRoute(route)
  const params = new URLSearchParams()

  if (preserveSearch) {
    const existing = new URLSearchParams(preserveSearch)
    for (const keepKey of ['embed', 'theme']) {
      const v = existing.get(keepKey)
      if (v) {
        params.set(keepKey, v)
      }
    }
  }

  if (norm.tab !== 'workbench') {
    params.set('tab', norm.tab)
  }
  if (norm.tab === 'workbench' && norm.itemId) {
    params.set('item', norm.itemId)
  }
  if (norm.tab === 'artifacts' && norm.artifactId) {
    params.set('artifact', norm.artifactId)
  }
  if (norm.tab === 'workspaces') {
    if (norm.wsId) {
      params.set('ws', norm.wsId)
    }
    if (norm.wsSub && norm.wsSub !== 'tasks') {
      params.set('sub', norm.wsSub)
    }
  }

  const qs = params.toString()
  return qs ? `?${qs}` : ''
}

export function createNavHistory(initial: AppRoute): NavHistoryState {
  return {
    entries: [normalizeAppRoute(initial)],
    index: 0,
  }
}

export function pushNavHistory(
  state: NavHistoryState,
  next: AppRoute,
  maxEntries = 50,
): NavHistoryState {
  const norm = normalizeAppRoute(next)
  const current = state.entries[state.index]
  if (current && routesEqual(current, norm)) {
    return state
  }
  const head = state.entries.slice(0, state.index + 1)
  head.push(norm)
  const trimmed = head.length > maxEntries ? head.slice(head.length - maxEntries) : head
  return {
    entries: trimmed,
    index: trimmed.length - 1,
  }
}

export function replaceNavHistory(state: NavHistoryState, next: AppRoute): NavHistoryState {
  const norm = normalizeAppRoute(next)
  if (state.entries.length === 0) {
    return { entries: [norm], index: 0 }
  }
  const current = state.entries[state.index]
  if (current && routesEqual(current, norm)) {
    return state
  }
  const nextEntries = state.entries.slice()
  nextEntries[state.index] = norm
  return {
    entries: nextEntries,
    index: state.index,
  }
}

export function stepNavHistory(
  state: NavHistoryState,
  delta: -1 | 1,
): { state: NavHistoryState; route: AppRoute } | null {
  const targetIndex = state.index + delta
  if (targetIndex < 0 || targetIndex >= state.entries.length) {
    return null
  }
  return {
    state: {
      entries: state.entries,
      index: targetIndex,
    },
    route: state.entries[targetIndex],
  }
}

function isLoopbackHost(hostname: string): boolean {
  const lower = hostname.trim().toLowerCase()
  return lower === 'localhost' || lower === '127.0.0.1' || lower === '::1' || lower === '[::1]'
}

function parseHttpBase(raw?: string | null): URL | null {
  const trimmed = (raw ?? '').trim()
  if (!trimmed) {
    return null
  }
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return null
    }
    return parsed
  } catch {
    return null
  }
}

export interface ResolvedWebLink {
  url: string
  mappedToRemote: boolean
  isLocalOnly: boolean
}

/**
 * 解析当前页面对应的可分享/浏览器打开 Web 链接：
 * - 桌面壳连接远端控制面时，自动将本地回环网关地址映射为真实服务端地址（target_url / remote_url）；
 * - 桌面壳处于纯本机模式时，优先映射到固定本机服务地址（如 127.0.0.1:4173）并标记 isLocalOnly；
 * - 浏览器访问时直接使用当前 origin + 干净深链。
 */
export function resolvePublicWebUrl(
  route: AppRoute,
  opts: {
    origin: string
    isDesktopShell: boolean
    desktopStatus?: DesktopStatus | null
  },
): ResolvedWebLink {
  const search = buildAppRouteSearch(route)
  const fallbackBase = parseHttpBase(opts.origin)

  let chosenBase = fallbackBase
  let mappedToRemote = false

  if (opts.isDesktopShell && opts.desktopStatus) {
    const target = parseHttpBase(opts.desktopStatus.target_url)
    const remote = parseHttpBase(opts.desktopStatus.remote_url)
    if (opts.desktopStatus.mode === 'remote') {
      if (target && !isLoopbackHost(target.hostname)) {
        chosenBase = target
        mappedToRemote = true
      } else if (remote && !isLoopbackHost(remote.hostname)) {
        chosenBase = remote
        mappedToRemote = true
      } else if (target) {
        chosenBase = target
        mappedToRemote = fallbackBase ? target.origin !== fallbackBase.origin : false
      } else if (remote) {
        chosenBase = remote
        mappedToRemote = fallbackBase ? remote.origin !== fallbackBase.origin : false
      }
    } else if (target) {
      chosenBase = target
    }
  }

  if (!chosenBase) {
    return {
      url: `/${search}`,
      mappedToRemote: false,
      isLocalOnly: true,
    }
  }

  const basePath = chosenBase.pathname.replace(/\/+$/, '')
  const finalUrl = `${chosenBase.origin}${basePath}/${search}`
  return {
    url: finalUrl,
    mappedToRemote,
    isLocalOnly: isLoopbackHost(chosenBase.hostname),
  }
}
