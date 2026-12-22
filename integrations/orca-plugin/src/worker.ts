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
    // 测试或旧宿主未配置时回落默认值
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
    // 通知非核心路径，忽略失败
  }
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

    const snapshot = await fetchAskifySnapshot({
      conn,
      sourceFilter,
      allowlistRaw: settingAllowlist,
      requestedWorkspaceId: workspaceId,
      statusFilter,
      defaultAgent,
    })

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
        return { ok: false, error: `Task ${req.taskId} not found in current snapshot` }
      }
      const workspace = lastSnapshot?.workspaces.find((w) => w.id === req.workspaceId)
      const agent = (req.agent || lastSnapshot?.defaultAgent || 'claude').trim() || 'claude'
      const prompt = buildDispatchPrompt(workspace, task)

      if (!orca.host?.call) {
        return { ok: false, error: 'Orca host API unavailable for agent dispatch' }
      }

      try {
        const ctx = (await orca.host.call('workspace.readContext', {})) as {
          workspaceId?: string
          displayName?: string
        } | null
        if (!ctx?.workspaceId) {
          return {
            ok: false,
            error: 'Please focus an Orca workspace/worktree before dispatching a task',
          }
        }
        const launched = (await orca.host.call('agent.launch', {
          workspaceId: ctx.workspaceId,
          agent,
          prompt,
        })) as { terminalId?: string } | undefined

        await showNotice(
          orca,
          `Dispatched to ${agent}`,
          `${task.title} → ${ctx.displayName || ctx.workspaceId}`,
        )
        return {
          ok: true,
          targetWorkspace: ctx.displayName || ctx.workspaceId,
          terminalId: launched?.terminalId,
        }
      } catch (err: unknown) {
        const message = err instanceof Error ? err.message : String(err)
        await showNotice(orca, 'Askify dispatch failed', message)
        return { ok: false, error: message }
      }
    },
  )
}
