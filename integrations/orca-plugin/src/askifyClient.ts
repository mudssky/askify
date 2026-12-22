import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import type {
  AskifyMilestoneSummary,
  AskifyProfileOption,
  AskifyRoadmapSummary,
  AskifySnapshot,
  AskifyTaskItem,
  AskifyWorkspaceSummary,
} from './protocol'

interface RawProfile {
  label?: string
  server?: string
  token?: string
}

interface RawAskifyConfig {
  server?: string
  listen?: string
  token?: string
  active_profile?: string
  profiles?: Record<string, RawProfile>
}

export interface ResolvedConnection {
  serverUrl: string
  token: string
  profileName: string
  profiles: AskifyProfileOption[]
}

export function resolveConfigPath(env: Record<string, string | undefined> = process.env): string {
  const explicitDir = env.ASKIFY_CONFIG_DIR?.trim()
  if (explicitDir) {
    return path.join(explicitDir, 'config.json')
  }
  const xdg = env.XDG_CONFIG_HOME?.trim()
  if (xdg) {
    return path.join(xdg, 'askify', 'config.json')
  }
  return path.join(os.homedir(), '.config', 'askify', 'config.json')
}

export function normalizeBaseUrl(raw?: string): string {
  const trimmed = (raw ?? '').trim()
  if (!trimmed) {
    return 'http://127.0.0.1:4173'
  }
  if (/^https?:\/\//i.test(trimmed)) {
    return trimmed.replace(/\/+$/, '')
  }
  return `http://${trimmed.replace(/\/+$/, '')}`
}

export function loadAskifyConnection(options: {
  profile?: string
  serverOverride?: string
  configPath?: string
  readFile?: (filePath: string) => string
}): ResolvedConnection {
  const cfgPath = options.configPath || resolveConfigPath()
  let cfg: RawAskifyConfig = {}
  try {
    const rawText = options.readFile
      ? options.readFile(cfgPath)
      : fs.readFileSync(cfgPath, 'utf8')
    const parsed = JSON.parse(rawText) as RawAskifyConfig
    if (parsed && typeof parsed === 'object') {
      cfg = parsed
    }
  } catch {
    // 配置文件不存在或无法读取时回落默认本地地址
  }

  const profileMap = cfg.profiles ?? {}
  const activeKey = (cfg.active_profile ?? '').trim()
  const profiles: AskifyProfileOption[] = Object.keys(profileMap)
    .sort()
    .map((key) => {
      const p = profileMap[key] ?? {}
      return {
        name: key,
        label: (p.label ?? '').trim() || key,
        server: normalizeBaseUrl(p.server),
        active: key.toLowerCase() === activeKey.toLowerCase(),
      }
    })

  const wanted = (options.profile ?? '').trim()
  let matchedKey = ''
  let matchedProfile: RawProfile | undefined
  if (wanted) {
    for (const key of Object.keys(profileMap)) {
      const p = profileMap[key]
      if (
        key.toLowerCase() === wanted.toLowerCase() ||
        (p?.label ?? '').trim().toLowerCase() === wanted.toLowerCase()
      ) {
        matchedKey = key
        matchedProfile = p
        break
      }
    }
  } else if (activeKey && profileMap[activeKey]) {
    matchedKey = activeKey
    matchedProfile = profileMap[activeKey]
  }

  const serverOverride = (options.serverOverride ?? '').trim()
  if (serverOverride) {
    return {
      serverUrl: normalizeBaseUrl(serverOverride),
      token: '',
      profileName: matchedKey,
      profiles,
    }
  }

  if (matchedProfile?.server) {
    return {
      serverUrl: normalizeBaseUrl(matchedProfile.server),
      token: (matchedProfile.token ?? '').trim(),
      profileName: matchedKey,
      profiles,
    }
  }

  return {
    serverUrl: normalizeBaseUrl(cfg.server || cfg.listen),
    token: (cfg.token ?? '').trim(),
    profileName: matchedKey,
    profiles,
  }
}

export function parseAllowlist(raw: string): string[] {
  return raw
    .split(',')
    .map((part) => part.trim())
    .filter(Boolean)
}

export function filterWorkspacesBySource(
  workspaces: AskifyWorkspaceSummary[],
  sourceFilter: string,
  allowlistRaw = '',
): AskifyWorkspaceSummary[] {
  const allowlist = parseAllowlist(allowlistRaw).map((id) => id.toLowerCase())
  const normFilter = (sourceFilter || 'all').trim().toLowerCase()

  return workspaces.filter((ws) => {
    if (allowlist.length > 0 && !allowlist.includes(ws.id.toLowerCase())) {
      return false
    }
    if (!normFilter || normFilter === 'all') {
      return true
    }
    const mode = (ws.source_mode ?? '').toLowerCase()
    const kind = (ws.kind ?? '').toLowerCase()
    if (normFilter === 'builtin' || normFilter === 'local' || normFilter === 'external') {
      return mode === normFilter || kind === normFilter
    }
    return kind === normFilter
  })
}

export function filterTasksByStatus(
  tasks: AskifyTaskItem[],
  statusFilter: string,
): AskifyTaskItem[] {
  const norm = (statusFilter || 'active').trim().toLowerCase()
  return tasks.filter((task) => {
    const st = (task.status ?? '').toLowerCase()
    if (task.archived && norm !== 'completed' && norm !== 'all') {
      return false
    }
    switch (norm) {
      case 'all':
        return true
      case 'active':
        return st === 'in_progress' || st === 'planning' || st === 'open' || st === 'todo'
      case 'in_progress':
        return st === 'in_progress'
      case 'planning':
        return st === 'planning' || st === 'open' || st === 'todo'
      case 'completed':
        return st === 'completed' || st === 'closed' || st === 'done'
      default:
        return st === norm
    }
  })
}

export function buildDispatchPrompt(
  workspace: AskifyWorkspaceSummary | undefined,
  task: AskifyTaskItem,
): string {
  const lines = [
    `请推进 Askify 任务：${task.title}`,
    `- 任务标识：${task.dir_name || task.id}`,
  ]
  if (workspace) {
    lines.push(`- 来源工作区：${workspace.name} (${workspace.id} / ${workspace.kind})`)
  }
  if (task.priority) {
    lines.push(`- 优先级：${task.priority}`)
  }
  if (task.milestone) {
    lines.push(`- 所属里程碑：${task.milestone}`)
  }
  if (task.external_ref) {
    lines.push(`- 外部引用：${task.external_ref}`)
  }
  if (task.url) {
    lines.push(`- 详情链接：${task.url}`)
  }
  lines.push(
    '',
    '请先核对任务详情与代码现状再实施；调用 askify ask / artifact push 时顺手附带对应 --task 或 --issue 参数。',
  )
  return lines.join('\n')
}

type FetchLike = (url: string, init?: { headers?: Record<string, string> }) => Promise<{
  ok: boolean
  status: number
  json: () => Promise<unknown>
}>

async function fetchJSON(
  fetchImpl: FetchLike,
  url: string,
  token: string,
): Promise<unknown> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (token) {
    headers.Authorization = `Bearer ${token}`
  }
  const resp = await fetchImpl(url, { headers })
  if (!resp.ok) {
    throw new Error(`Askify HTTP ${resp.status} for ${url}`)
  }
  return resp.json()
}

function normalizeRoadmaps(raw: unknown): AskifyRoadmapSummary[] {
  const list = Array.isArray(raw)
    ? raw
    : raw && typeof raw === 'object' && Array.isArray((raw as { roadmaps?: unknown[] }).roadmaps)
      ? (raw as { roadmaps: unknown[] }).roadmaps
      : []

  return list.map((entry) => {
    const r = (entry ?? {}) as Record<string, unknown>
    const rawMilestones = Array.isArray(r.milestones) ? r.milestones : []
    const milestones: AskifyMilestoneSummary[] = rawMilestones.map((ms) => {
      const m = (ms ?? {}) as Record<string, unknown>
      const prog = Array.isArray(m.progress) ? m.progress : null
      const done =
        typeof m.done_tasks === 'number'
          ? m.done_tasks
          : prog && typeof prog[0] === 'number'
            ? prog[0]
            : 0
      const total =
        typeof m.total_tasks === 'number'
          ? m.total_tasks
          : prog && typeof prog[1] === 'number'
            ? prog[1]
            : 0
      return {
        id: String(m.id ?? ''),
        title: String(m.title ?? m.id ?? ''),
        status: String(m.status ?? 'planning'),
        target_version: typeof m.target_version === 'string' ? m.target_version : undefined,
        done,
        total,
      }
    })
    return {
      id: String(r.id ?? ''),
      title: String(r.title ?? r.id ?? ''),
      milestones,
    }
  })
}

export async function fetchAskifySnapshot(options: {
  conn: ResolvedConnection
  sourceFilter: string
  allowlistRaw: string
  requestedWorkspaceId: string
  statusFilter: string
  defaultAgent: string
  fetchImpl?: FetchLike
}): Promise<AskifySnapshot> {
  const fetchImpl = options.fetchImpl ?? (globalThis.fetch as unknown as FetchLike)
  const base = options.conn.serverUrl

  try {
    const [pendingRaw, wsRaw] = await Promise.all([
      fetchJSON(fetchImpl, `${base}/api/items?status=pending`, options.conn.token),
      fetchJSON(fetchImpl, `${base}/api/workspaces`, options.conn.token),
    ])

    const pendingItems = Array.isArray(pendingRaw)
      ? pendingRaw
      : pendingRaw &&
          typeof pendingRaw === 'object' &&
          Array.isArray((pendingRaw as { items?: unknown[] }).items)
        ? (pendingRaw as { items: unknown[] }).items
        : []

    const allWorkspaces: AskifyWorkspaceSummary[] = Array.isArray(wsRaw)
      ? (wsRaw as AskifyWorkspaceSummary[])
      : wsRaw &&
          typeof wsRaw === 'object' &&
          Array.isArray((wsRaw as { workspaces?: AskifyWorkspaceSummary[] }).workspaces)
        ? (wsRaw as { workspaces: AskifyWorkspaceSummary[] }).workspaces
        : []

    const workspaces = filterWorkspacesBySource(
      allWorkspaces,
      options.sourceFilter,
      options.allowlistRaw,
    )

    let selectedWorkspaceId = options.requestedWorkspaceId
    if (!workspaces.some((w) => w.id === selectedWorkspaceId)) {
      selectedWorkspaceId = workspaces[0]?.id ?? ''
    }

    let tasks: AskifyTaskItem[] = []
    let roadmaps: AskifyRoadmapSummary[] = []
    if (selectedWorkspaceId) {
      const encodedId = encodeURIComponent(selectedWorkspaceId)
      const [tasksRaw, roadmapsRaw] = await Promise.all([
        fetchJSON(fetchImpl, `${base}/api/workspaces/${encodedId}/tasks`, options.conn.token),
        fetchJSON(
          fetchImpl,
          `${base}/api/workspaces/${encodedId}/roadmaps`,
          options.conn.token,
        ).catch(() => ({ roadmaps: [] })),
      ])
      const allTasks: AskifyTaskItem[] = Array.isArray(tasksRaw)
        ? (tasksRaw as AskifyTaskItem[])
        : tasksRaw &&
            typeof tasksRaw === 'object' &&
            Array.isArray((tasksRaw as { tasks?: AskifyTaskItem[] }).tasks)
          ? (tasksRaw as { tasks: AskifyTaskItem[] }).tasks
          : []
      tasks = filterTasksByStatus(allTasks, options.statusFilter)
      roadmaps = normalizeRoadmaps(roadmapsRaw)
    }

    return {
      connected: true,
      serverUrl: base,
      profileName: options.conn.profileName,
      profiles: options.conn.profiles,
      sourceFilter: options.sourceFilter,
      statusFilter: options.statusFilter,
      selectedWorkspaceId,
      pendingAskCount: pendingItems.length,
      workspaces,
      tasks,
      roadmaps,
      defaultAgent: options.defaultAgent,
      updatedAt: new Date().toISOString(),
    }
  } catch (err: unknown) {
    return {
      connected: false,
      error: err instanceof Error ? err.message : String(err),
      serverUrl: base,
      profileName: options.conn.profileName,
      profiles: options.conn.profiles,
      sourceFilter: options.sourceFilter,
      statusFilter: options.statusFilter,
      selectedWorkspaceId: options.requestedWorkspaceId,
      pendingAskCount: 0,
      workspaces: [],
      tasks: [],
      roadmaps: [],
      defaultAgent: options.defaultAgent,
      updatedAt: new Date().toISOString(),
    }
  }
}
