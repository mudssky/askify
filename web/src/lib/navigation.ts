import type { DesktopStatus } from './types'

export type AppTab =
  | 'workbench'
  | 'history'
  | 'artifacts'
  | 'workspaces'
  | 'shares'
  | 'observability'
  | 'settings'
  | 'profile'
export type WorkspaceSubTab = 'tasks' | 'roadmaps' | 'specs' | 'telemetry'

export interface AppRoute {
  tab: AppTab
  itemId?: string | null
  artifactId?: string | null
  artifactFolder?: string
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
  'observability',
  'settings',
  'profile',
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
    const artifactFolder = route.artifactFolder?.trim() || undefined
    return artifactFolder
      ? { tab: 'artifacts', artifactId, artifactFolder }
      : { tab: 'artifacts', artifactId }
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
    return (
      (na.artifactId ?? null) === (nb.artifactId ?? null) &&
      (na.artifactFolder ?? '') === (nb.artifactFolder ?? '')
    )
  }
  if (na.tab === 'workspaces') {
    return (na.wsId ?? '') === (nb.wsId ?? '') && (na.wsSub ?? 'tasks') === (nb.wsSub ?? 'tasks')
  }
  return true
}

function safeDecodeSegment(seg: string): string {
  try {
    return decodeURIComponent(seg)
  } catch {
    return seg
  }
}

/**
 * 从语义化路径与查询串解析当前主视图路由：
 * - / 或 /asks/:itemId → workbench
 * - /artifacts 或 /artifacts/:artifactId → artifacts
 * - /workspaces、/workspaces/:wsId、/workspaces/:wsId/:wsSub → workspaces
 * - /history、/shares、/settings → 对应主视图
 */
export function parseAppRouteFromLocation(pathname: string, search = ''): AppRoute {
  const segs = pathname
    .split('/')
    .map((s) => s.trim())
    .filter(Boolean)
    .map(safeDecodeSegment)

  if (segs.length > 0) {
    const head = segs[0].toLowerCase()
    if (head === 'asks' && segs[1]) {
      return normalizeAppRoute({ tab: 'workbench', itemId: segs[1] })
    }
    if (head === 'workbench') {
      return normalizeAppRoute({ tab: 'workbench', itemId: segs[1] ?? null })
    }
    if (head === 'artifacts') {
      const folderRaw = search
        ? new URLSearchParams(search).get('folder')?.trim() || undefined
        : undefined
      return normalizeAppRoute({
        tab: 'artifacts',
        artifactId: segs[1] ?? null,
        artifactFolder: folderRaw,
      })
    }
    if (head === 'workspaces') {
      const wsId = segs[1] || undefined
      const wsSub = isValidWorkspaceSubTab(segs[2]?.toLowerCase())
        ? (segs[2].toLowerCase() as WorkspaceSubTab)
        : undefined
      return normalizeAppRoute({ tab: 'workspaces', wsId, wsSub })
    }
    if (
      head === 'history' ||
      head === 'shares' ||
      head === 'observability' ||
      head === 'settings' ||
      head === 'profile'
    ) {
      return { tab: head }
    }
  }

  return parseAppRouteFromSearch(search)
}

/**
 * 从 URL 查询串解析路由（用于根路径带 ?item= / ?tab= 参数场景）。
 */
export function parseAppRouteFromSearch(search: string): AppRoute {
  const params = new URLSearchParams(search)
  const tabRaw = (params.get('tab') ?? '').trim().toLowerCase()
  const itemRaw = params.get('item')?.trim() || null
  const artifactRaw = params.get('artifact')?.trim() || null
  const folderRaw = params.get('folder')?.trim() || undefined
  const wsRaw = params.get('ws')?.trim() || undefined
  const subRaw = (params.get('sub') ?? '').trim().toLowerCase()

  let tab: AppTab = 'workbench'
  if (isValidAppTab(tabRaw)) {
    tab = tabRaw
  } else if ((artifactRaw || folderRaw) && !itemRaw) {
    tab = 'artifacts'
  } else if (wsRaw && !itemRaw) {
    tab = 'workspaces'
  }

  return normalizeAppRoute({
    tab,
    itemId: tab === 'workbench' ? itemRaw : null,
    artifactId: tab === 'artifacts' ? artifactRaw : null,
    artifactFolder: tab === 'artifacts' ? folderRaw : undefined,
    wsId: tab === 'workspaces' ? wsRaw : undefined,
    wsSub: tab === 'workspaces' && isValidWorkspaceSubTab(subRaw) ? subRaw : undefined,
  })
}

/**
 * 将应用路由序列化为 TanStack Router 语义化路径（如 /asks/ask-1、/artifacts/art-1、/workspaces/demo/roadmaps）。
 * 传入 preserveSearch 时仅保留 embed / theme / lang 等环境参数，不泄漏无关路由查询串。
 */
export function buildAppRoutePath(route: AppRoute, preserveSearch?: string): string {
  const norm = normalizeAppRoute(route)
  let path = '/'

  switch (norm.tab) {
    case 'workbench':
      path = norm.itemId ? `/asks/${encodeURIComponent(norm.itemId)}` : '/'
      break
    case 'artifacts':
      path = norm.artifactId ? `/artifacts/${encodeURIComponent(norm.artifactId)}` : '/artifacts'
      break
    case 'workspaces':
      if (norm.wsId) {
        const wsSeg = encodeURIComponent(norm.wsId)
        path =
          norm.wsSub && norm.wsSub !== 'tasks'
            ? `/workspaces/${wsSeg}/${norm.wsSub}`
            : `/workspaces/${wsSeg}`
      } else {
        path = '/workspaces'
      }
      break
    case 'history':
      path = '/history'
      break
    case 'shares':
      path = '/shares'
      break
    case 'observability':
      path = '/observability'
      break
    case 'settings':
      path = '/settings'
      break
    case 'profile':
      path = '/profile'
      break
  }

  const kept = new URLSearchParams()
  if (preserveSearch) {
    const existing = new URLSearchParams(preserveSearch)
    for (const keepKey of ['embed', 'theme', 'lang']) {
      const v = existing.get(keepKey)
      if (v) {
        kept.set(keepKey, v)
      }
    }
  }
  if (norm.tab === 'artifacts' && norm.artifactFolder) {
    kept.set('folder', norm.artifactFolder)
  }
  const qs = kept.toString()
  return qs ? `${path}?${qs}` : path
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
 * 解析当前页面对应的可分享/浏览器打开 Web 链接（语义化路径）：
 * - 桌面壳连接远端控制面时，自动将本地回环网关地址映射为真实服务端地址（target_url / remote_url）；
 * - 桌面壳处于纯本机模式时，优先映射到固定本机服务地址（如 127.0.0.1:4173）并标记 isLocalOnly；
 * - 浏览器访问时直接使用当前 origin + 语义化路径。
 */
export function resolvePublicWebUrl(
  route: AppRoute,
  opts: {
    origin: string
    isDesktopShell: boolean
    desktopStatus?: DesktopStatus | null
  },
): ResolvedWebLink {
  const routePath = buildAppRoutePath(route)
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
      url: routePath,
      mappedToRemote: false,
      isLocalOnly: true,
    }
  }

  const basePath = chosenBase.pathname.replace(/\/+$/, '')
  const finalUrl = `${chosenBase.origin}${basePath}${routePath}`
  return {
    url: finalUrl,
    mappedToRemote,
    isLocalOnly: isLoopbackHost(chosenBase.hostname),
  }
}
