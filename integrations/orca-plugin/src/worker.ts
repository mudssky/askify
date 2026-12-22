import type { OrcaWorkerApi } from 'orca/worker'
import {
  buildDispatchPrompt,
  fetchAskifySnapshot,
  loadAskifyConnection,
} from './askifyClient'
import type {
  AskifyDispatchRequest,
  AskifyDispatchResult,
  AskifySnapshot,
  AskifySnapshotRequest,
  OrcaFocusedWorkspace,
  OrcaProjectOption,
} from './protocol'

const STORAGE_STATE_KEY = 'askify.panelState'
const STORAGE_MOCK_SNAPSHOT_KEY = 'askify.mockSnapshot'

interface StoredPanelState {
  profile?: string
  sourceFilter?: string
  workspaceId?: string
  statusFilter?: string
}

interface WorkerHostLike {
  call?: (method: string, params?: Record<string, unknown>) => Promise<unknown>
  has?: (method: string) => boolean
}

interface ExtendedWorkerApi extends OrcaWorkerApi {
  host?: WorkerHostLike
  settings?: {
    get: (key: string) => Promise<unknown>
  }
  notifications?: {
    show: (params: { title: string; body?: string }) => Promise<unknown>
  }
}

async function readSettingString(orca: ExtendedWorkerApi, key: string, fallback = ''): Promise<string> {
  try {
    if (orca.settings && typeof orca.settings.get === 'function') {
      const val = await orca.settings.get(key)
      if (typeof val === 'string') {
        return val.trim()
      }
    } else if (orca.host?.call) {
      const res = (await orca.host.call('settings.get', { key })) as { value?: unknown } | undefined
      if (typeof res?.value === 'string') {
        return res.value.trim()
      }
    }
  } catch {
    // 忽略未配置或测试宿主差异
  }
  return fallback
}

async function showNotice(orca: ExtendedWorkerApi, title: string, body?: string): Promise<void> {
  try {
    if (orca.notifications && typeof orca.notifications.show === 'function') {
      await orca.notifications.show({ title, body })
    } else if (orca.host?.call) {
      await orca.host.call('notifications.show', { title, body })
    }
  } catch {
    // 通知失败不影响主流程
  }
}

async function readOrcaContext(orca: ExtendedWorkerApi): Promise<{
  focusedWorkspace: OrcaFocusedWorkspace | null
  orcaProjects: OrcaProjectOption[]
}> {
  if (!orca.host?.call) {
    return { focusedWorkspace: null, orcaProjects: [] }
  }
  let focusedWorkspace: OrcaFocusedWorkspace | null = null
  let orcaProjects: OrcaProjectOption[] = []

  try {
    const ctx = (await orca.host.call('workspace.readContext', {})) as {
      workspaceId?: string
      displayName?: string
      branch?: string
    } | null
    if (ctx?.workspaceId) {
      focusedWorkspace = {
        workspaceId: ctx.workspaceId,
        displayName: ctx.displayName || ctx.workspaceId,
        branch: ctx.branch,
      }
    }
  } catch {
    // ignore
  }

  try {
    const wsList = (await orca.host.call('workspace.list', {})) as {
      workspaces?: Array<{ id?: string; projectId?: string | null }>
    } | null
    if (focusedWorkspace && Array.isArray(wsList?.workspaces)) {
      const matched = wsList.workspaces.find((w) => w.id === focusedWorkspace?.workspaceId)
      if (matched?.projectId) {
        focusedWorkspace.projectId = matched.projectId
      }
    }
  } catch {
    // ignore
  }

  try {
    const projRes = (await orca.host.call('project.list', {})) as {
      projects?: Array<{ id?: string; name?: string; hostId?: string | null }>
    } | null
    if (Array.isArray(projRes?.projects)) {
      orcaProjects = projRes.projects
        .filter((p) => typeof p.id === 'string' && p.id)
        .map((p) => ({
          id: String(p.id),
          name: String(p.name || p.id),
          hostId: p.hostId ?? null,
        }))
    }
  } catch {
    // ignore
  }

  return { focusedWorkspace, orcaProjects }
}

function suggestWorktreeSlug(raw: string): string {
  const cleaned = raw
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 42)
  return cleaned || `task-${Date.now().toString(36)}`
}

export default function activate(orcaRaw: OrcaWorkerApi): void {
  const orca = orcaRaw as ExtendedWorkerApi
  let lastSnapshot: AskifySnapshot | null = null

  orca.panels.handle('askify.snapshot', async (req?: AskifySnapshotRequest): Promise<AskifySnapshot> => {
    const savedRaw = await orca.storage.get(STORAGE_STATE_KEY)
    const saved =
      savedRaw && typeof savedRaw === 'object' ? (savedRaw as StoredPanelState) : {}

    const settingProfile = await readSettingString(orca, 'profile', '')
    const settingServer = await readSettingString(orca, 'serverUrl', '')
    const settingSource = await readSettingString(orca, 'sourceFilter', 'all')
    const settingAllowlist = await readSettingString(orca, 'workspaceAllowlist', '')
    const defaultAgent = await readSettingString(orca, 'defaultAgent', 'claude')

    const profile = req?.profile !== undefined ? req.profile : (saved.profile ?? settingProfile)
    const sourceFilter =
      req?.sourceFilter !== undefined
        ? req.sourceFilter
        : (saved.sourceFilter ?? (settingSource || 'all'))
    const statusFilter =
      req?.statusFilter !== undefined ? req.statusFilter : (saved.statusFilter ?? 'active')
    const workspaceId =
      req?.workspaceId !== undefined ? req.workspaceId : (saved.workspaceId ?? '')

    const mockRaw = await orca.storage.get(STORAGE_MOCK_SNAPSHOT_KEY)
    if (mockRaw && typeof mockRaw === 'object') {
      const seeded = mockRaw as AskifySnapshot
      const next: AskifySnapshot = {
        ...seeded,
        sourceFilter,
        statusFilter,
        selectedWorkspaceId: workspaceId || seeded.selectedWorkspaceId,
      }
      lastSnapshot = next
      return next
    }

    const conn = loadAskifyConnection({
      profile,
      serverOverride: settingServer,
    })

    const [snapshot, orcaCtx] = await Promise.all([
      fetchAskifySnapshot({
        conn,
        sourceFilter,
        allowlistRaw: settingAllowlist,
        requestedWorkspaceId: workspaceId,
        statusFilter,
        defaultAgent,
      }),
      readOrcaContext(orca),
    ])

    snapshot.focusedWorkspace = orcaCtx.focusedWorkspace
    snapshot.orcaProjects = orcaCtx.orcaProjects

    await orca.storage.set(STORAGE_STATE_KEY, {
      profile,
      sourceFilter,
      workspaceId: snapshot.selectedWorkspaceId,
      statusFilter,
    })

    lastSnapshot = snapshot
    orca.panels.post('askify.updated', snapshot)
    return snapshot
  })

  orca.panels.handle(
    'askify.dispatch',
    async (req: AskifyDispatchRequest): Promise<AskifyDispatchResult> => {
      if (!lastSnapshot) {
        const mockRaw = await orca.storage.get(STORAGE_MOCK_SNAPSHOT_KEY)
        if (mockRaw && typeof mockRaw === 'object') {
          lastSnapshot = mockRaw as AskifySnapshot
        }
      }

      const task = lastSnapshot?.tasks.find(
        (t) => t.id === req.taskId || t.dir_name === req.taskId,
      )
      if (!task) {
        return { ok: false, error: `当前列表中未找到任务 ${req.taskId}` }
      }
      const workspace = lastSnapshot?.workspaces.find((w) => w.id === req.workspaceId)
      const agent = (req.agent || lastSnapshot?.defaultAgent || 'claude').trim() || 'claude'
      const prompt = buildDispatchPrompt(workspace, task)
      const mode = req.mode ?? 'new_worktree'

      if (!orca.host?.call) {
        return { ok: false, error: '当前 Orca 宿主未开放 Agent 派活接口' }
      }

      try {
        if (mode === 'new_worktree') {
          const orcaCtx = await readOrcaContext(orca)
          const targetProjectId =
            (req.projectId ?? '').trim() ||
            orcaCtx.focusedWorkspace?.projectId ||
            orcaCtx.orcaProjects[0]?.id ||
            ''
          if (!targetProjectId) {
            return {
              ok: false,
              error: '未检测到可用的 Orca 项目，请先打开一个 Git 项目或切换为「当前 Worktree 启动」',
            }
          }
          const wtName = (req.worktreeName ?? '').trim() || suggestWorktreeSlug(task.dir_name || task.id)
          const created = (await orca.host.call('workspace.create', {
            projectId: targetProjectId,
            name: wtName,
            agent,
            prompt,
            open: true,
          })) as { workspaceId?: string; terminalId?: string } | undefined

          await showNotice(
            orca,
            `已新建 Worktree 并启动 ${agent}`,
            `${task.title} → ${wtName}`,
          )
          return {
            ok: true,
            mode: 'new_worktree',
            targetWorkspace: wtName,
            terminalId: created?.terminalId,
          }
        }

        const ctx = (await orca.host.call('workspace.readContext', {})) as {
          workspaceId?: string
          displayName?: string
        } | null
        if (!ctx?.workspaceId) {
          return {
            ok: false,
            error: '请先在左侧聚焦一个 Orca 工作区 / worktree，或改用「新建 Worktree」',
          }
        }
        const launched = (await orca.host.call('agent.launch', {
          workspaceId: ctx.workspaceId,
          agent,
          prompt,
        })) as { terminalId?: string } | undefined

        await showNotice(
          orca,
          `已在当前工作区启动 ${agent}`,
          `${task.title} → ${ctx.displayName || ctx.workspaceId}`,
        )
        return {
          ok: true,
          mode: 'current_workspace',
          targetWorkspace: ctx.displayName || ctx.workspaceId,
          terminalId: launched?.terminalId,
        }
      } catch (err: unknown) {
        const message = err instanceof Error ? err.message : String(err)
        await showNotice(orca, 'Askify 派活失败', message)
        return { ok: false, error: message }
      }
    },
  )
}
