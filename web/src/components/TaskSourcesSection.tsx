import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  FolderGit2,
  GitBranch,
  Layers,
  Maximize2,
  Minimize2,
  Pencil,
  PlugZap,
  Plus,
  RefreshCw,
  Tag,
  Trash2,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import {
  cleanTaskSource,
  createTaskSource,
  deleteObservedWorkspace,
  deleteTaskSource,
  fetchTaskSources,
  fetchWorkspaceMounts,
  syncTaskSource,
  testTaskSource,
  triggerWorkspaceSync,
  updateTaskSource,
  updateWorkspaceMounts,
} from '../lib/api'
import { emitToast } from '../lib/clipboard'
import {
  applyDefaultMappingToDraft,
  buildTaskSourceUpsertPayload,
  createDefaultTaskSourceDraft,
  formatPollIntervalLabel,
  POLL_INTERVAL_PRESETS,
  summaryToTaskSourceDraft,
  type TaskSourceFormDraft,
  validateTaskSourceDraft,
} from '../lib/taskSources'
import type {
  TaskBoardMappingConfig,
  TaskSourceKind,
  TaskSourceSummary,
  TaskSourceTestResult,
  WorkspaceMount,
  WorkspaceSummary,
} from '../lib/types'
import { formatTaskTimestamp, getSourceDisplayLabel, partitionWorkspaces } from '../lib/workspace'

interface TaskSourcesSectionProps {
  workspaces?: WorkspaceSummary[]
  onWorkspacesChanged?: () => Promise<void>
  hidden?: boolean
}

const PLATFORM_OPTIONS = [
  {
    kind: 'gitlab' as TaskSourceKind,
    label: 'GitLab Issues',
    hintKey: 'taskSourcesView.platforms.gitlab.hint',
    namePlaceholderKey: 'taskSourcesView.platforms.gitlab.namePlaceholder',
    baseUrlPlaceholderKey: 'taskSourcesView.platforms.gitlab.baseUrlPlaceholder',
    tokenLabelKey: 'taskSourcesView.platforms.gitlab.tokenLabel',
    tokenPlaceholderKey: 'taskSourcesView.platforms.gitlab.tokenPlaceholder',
    projectPlaceholderKey: 'taskSourcesView.platforms.gitlab.projectPlaceholder',
    groupLabelKey: 'taskSourcesView.platforms.gitlab.groupLabel',
    groupPlaceholderKey: 'taskSourcesView.platforms.gitlab.groupPlaceholder',
  },
  {
    kind: 'gitea' as TaskSourceKind,
    label: 'Gitea / Forgejo Issues',
    hintKey: 'taskSourcesView.platforms.gitea.hint',
    namePlaceholderKey: 'taskSourcesView.platforms.gitea.namePlaceholder',
    baseUrlPlaceholderKey: 'taskSourcesView.platforms.gitea.baseUrlPlaceholder',
    tokenLabelKey: 'taskSourcesView.platforms.gitea.tokenLabel',
    tokenPlaceholderKey: 'taskSourcesView.platforms.gitea.tokenPlaceholder',
    projectPlaceholderKey: 'taskSourcesView.platforms.gitea.projectPlaceholder',
    groupLabelKey: 'taskSourcesView.platforms.gitea.groupLabel',
    groupPlaceholderKey: 'taskSourcesView.platforms.gitea.groupPlaceholder',
  },
  {
    kind: 'github' as TaskSourceKind,
    label: 'GitHub Issues',
    hintKey: 'taskSourcesView.platforms.github.hint',
    namePlaceholderKey: 'taskSourcesView.platforms.github.namePlaceholder',
    baseUrlPlaceholderKey: 'taskSourcesView.platforms.github.baseUrlPlaceholder',
    tokenLabelKey: 'taskSourcesView.platforms.github.tokenLabel',
    tokenPlaceholderKey: 'taskSourcesView.platforms.github.tokenPlaceholder',
    projectPlaceholderKey: 'taskSourcesView.platforms.github.projectPlaceholder',
    groupLabelKey: 'taskSourcesView.platforms.github.groupLabel',
    groupPlaceholderKey: 'taskSourcesView.platforms.github.groupPlaceholder',
  },
] as const

/**
 * 统一设置页「外部任务源（GitLab 等）」管理区块：
 * - 支持新增、编辑、启停、删除多实例外部只读任务源；
 * - 支持编辑每个源的「标签 → 看板状态/优先级」配置驱动映射；
 * - Token 仅在服务端持久化，对外列表仅展示脱敏状态（has_token）；
 * - 提供「测试连接」与「立即同步」即时诊断反馈。
 */
export function TaskSourcesSection({
  workspaces = [],
  onWorkspacesChanged,
  hidden = false,
}: TaskSourcesSectionProps) {
  const { t } = useTranslation()
  const [sources, setSources] = useState<TaskSourceSummary[]>([])
  const [supportedKinds, setSupportedKinds] = useState<TaskSourceKind[]>([
    'gitlab',
    'gitea',
    'github',
  ])
  const [defaultMapping, setDefaultMapping] = useState<TaskBoardMappingConfig>({})
  const [configured, setConfigured] = useState(true)
  const [loading, setLoading] = useState(true)

  // 本地工作区（FernFlow / Trellis）挂载状态
  const [mounts, setMounts] = useState<WorkspaceMount[]>([])
  const [mountsConfigured, setMountsConfigured] = useState(true)
  const [mountsEnvOverride, setMountsEnvOverride] = useState(false)
  const [mountFormOpen, setMountFormOpen] = useState(false)
  const [mountNameInput, setMountNameInput] = useState('')
  const [mountPathInput, setMountPathInput] = useState('')
  const [mountScanSub, setMountScanSub] = useState(true)
  const [mountBusy, setMountBusy] = useState(false)
  const [removingRemoteId, setRemovingRemoteId] = useState<string | null>(null)

  const { local: localWorkspaces } = useMemo(() => partitionWorkspaces(workspaces), [workspaces])
  const remoteLocalWorkspaces = useMemo(
    () => localWorkspaces.filter((w) => w.source_mode === 'remote'),
    [localWorkspaces],
  )
  const directLocalWorkspaces = useMemo(
    () => localWorkspaces.filter((w) => w.source_mode !== 'remote'),
    [localWorkspaces],
  )

  const [editing, setEditing] = useState(false)
  const [modalFullscreen, setModalFullscreen] = useState(false)
  const [draft, setDraft] = useState<TaskSourceFormDraft>(() => createDefaultTaskSourceDraft())
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [showMapping, setShowMapping] = useState(false)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<TaskSourceTestResult | null>(null)
  const [syncingId, setSyncingId] = useState<string | null>(null)
  const [busyId, setBusyId] = useState<string | null>(null)

  const loadSources = useCallback(async () => {
    setLoading(true)
    try {
      const [resp, mountsResp] = await Promise.all([
        fetchTaskSources(),
        fetchWorkspaceMounts().catch(() => null),
      ])
      setSources(resp.sources)
      setSupportedKinds(resp.supported_kinds.length > 0 ? resp.supported_kinds : ['gitlab'])
      setDefaultMapping(resp.default_mapping)
      setConfigured(resp.configured)
      if (mountsResp) {
        setMounts(mountsResp.mounts ?? [])
        setMountsConfigured(mountsResp.configured)
        setMountsEnvOverride(Boolean(mountsResp.env_override))
      }
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : i18nT('taskSourcesView.errLoadFailed'),
        'negative',
      )
    } finally {
      setLoading(false)
    }
  }, [])

  const handleAddMount = async () => {
    const trimmedPath = mountPathInput.trim()
    if (!trimmedPath) {
      emitToast(t('taskSourcesView.localMounts.errPathRequired'), 'negative')
      return
    }
    setMountBusy(true)
    try {
      const nextMounts: WorkspaceMount[] = [
        ...mounts,
        {
          name: mountNameInput.trim() || undefined,
          path: trimmedPath,
          scan_sub: mountScanSub,
        },
      ]
      const res = await updateWorkspaceMounts(nextMounts)
      setMounts(res.mounts ?? [])
      setMountNameInput('')
      setMountPathInput('')
      setMountScanSub(true)
      setMountFormOpen(false)
      await onWorkspacesChanged?.()
      emitToast(
        t('taskSourcesView.localMounts.addedToast', {
          count: res.result.workspaces_synced,
        }),
        'positive',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.localMounts.errSaveFailed'),
        'negative',
      )
    } finally {
      setMountBusy(false)
    }
  }

  const handleRemoveMount = async (pathToRemove: string) => {
    setMountBusy(true)
    try {
      const nextMounts = mounts.filter((m) => m.path !== pathToRemove)
      const res = await updateWorkspaceMounts(nextMounts)
      setMounts(res.mounts ?? [])
      await onWorkspacesChanged?.()
      emitToast(t('taskSourcesView.localMounts.removedToast'), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.localMounts.errSaveFailed'),
        'negative',
      )
    } finally {
      setMountBusy(false)
    }
  }

  const handleSyncLocalMounts = async () => {
    setMountBusy(true)
    try {
      const res = await triggerWorkspaceSync({ scope: 'local' })
      await onWorkspacesChanged?.()
      emitToast(
        t('taskSourcesView.localMounts.syncedToast', {
          count: res.result.workspaces_synced,
          ms: res.result.elapsed_ms,
        }),
        'positive',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.localMounts.errSyncFailed'),
        'negative',
      )
    } finally {
      setMountBusy(false)
    }
  }

  const handleRemoveRemoteWorkspace = async (ws: WorkspaceSummary) => {
    setRemovingRemoteId(ws.id)
    try {
      await deleteObservedWorkspace(ws.id)
      await onWorkspacesChanged?.()
      emitToast(t('taskSourcesView.localMounts.remoteRemovedToast', { name: ws.name }), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.localMounts.errSaveFailed'),
        'negative',
      )
    } finally {
      setRemovingRemoteId(null)
    }
  }

  useEffect(() => {
    void loadSources()
  }, [loadSources])

  const openCreateForm = () => {
    setDraft(createDefaultTaskSourceDraft())
    setTestResult(null)
    setShowAdvanced(false)
    setShowMapping(false)
    setModalFullscreen(false)
    setEditing(true)
  }

  const openEditForm = (item: TaskSourceSummary) => {
    setDraft(summaryToTaskSourceDraft(item))
    setTestResult(null)
    setShowAdvanced(
      Boolean(
        (item.project_ids?.length ?? 0) > 0 ||
          (item.group_ids?.length ?? 0) > 0 ||
          (item.filter_labels?.length ?? 0) > 0 ||
          item.include_system_notes,
      ),
    )
    const sl = item.mapping?.status_labels
    const pl = item.mapping?.priority_labels
    const hasCustomMap = Boolean(
      (sl?.todo?.length ?? 0) +
        (sl?.in_progress?.length ?? 0) +
        (sl?.blocked?.length ?? 0) +
        (sl?.completed?.length ?? 0) +
        (pl?.p0?.length ?? 0) +
        (pl?.p1?.length ?? 0) +
        (pl?.p2?.length ?? 0) +
        (pl?.p3?.length ?? 0) >
        0,
    )
    setShowMapping(hasCustomMap)
    setModalFullscreen(false)
    setEditing(true)
  }

  const closeForm = useCallback(() => {
    setEditing(false)
    setModalFullscreen(false)
    setTestResult(null)
  }, [])

  // Esc 快捷键：全屏时先退出全屏，非全屏时关闭弹窗（提交/测试中忽略以防误关）
  useEffect(() => {
    if (!editing) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || saving || testing) {
        return
      }
      e.preventDefault()
      if (modalFullscreen) {
        setModalFullscreen(false)
      } else {
        closeForm()
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [editing, saving, testing, modalFullscreen, closeForm])

  const handleTestConnection = async () => {
    const errMsg = validateTaskSourceDraft(draft, false)
    if (errMsg) {
      setTestResult({ ok: false, message: errMsg })
      return
    }
    setTesting(true)
    setTestResult(null)
    try {
      const payload = buildTaskSourceUpsertPayload(draft)
      const res = await testTaskSource(payload)
      setTestResult(res)
      if (res.ok) {
        emitToast(res.message || t('taskSourcesView.testSuccessDefault'), 'positive')
      } else {
        emitToast(res.message || t('taskSourcesView.errTestFailed'), 'negative')
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : t('taskSourcesView.errTestFailed')
      setTestResult({ ok: false, message: msg })
      emitToast(msg, 'negative')
    } finally {
      setTesting(false)
    }
  }

  const handleSave = async () => {
    const errMsg = validateTaskSourceDraft(draft, true)
    if (errMsg) {
      emitToast(errMsg, 'negative')
      return
    }
    setSaving(true)
    try {
      const payload = buildTaskSourceUpsertPayload(draft)
      const saved = draft.id
        ? await updateTaskSource(draft.id, payload)
        : await createTaskSource(payload)
      await loadSources()
      setEditing(false)
      setTestResult(null)
      emitToast(t('taskSourcesView.savedToast', { name: saved.name }), 'positive')
      if (saved.enabled) {
        // 保存后自动触发一次同步，让用户切回任务看板立刻看到 Issue
        void handleSyncOne(saved.id, true)
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : t('taskSourcesView.errSaveFailed'), 'negative')
    } finally {
      setSaving(false)
    }
  }

  const handleToggleEnabled = async (item: TaskSourceSummary) => {
    setBusyId(item.id)
    try {
      const nextDraft = summaryToTaskSourceDraft({ ...item, enabled: !item.enabled })
      await updateTaskSource(item.id, buildTaskSourceUpsertPayload(nextDraft))
      await loadSources()
      await onWorkspacesChanged?.()
      emitToast(
        item.enabled
          ? t('taskSourcesView.pausedToast', { name: item.name })
          : t('taskSourcesView.enabledToast', { name: item.name }),
        'positive',
      )
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.errUpdateStatusFailed'),
        'negative',
      )
    } finally {
      setBusyId(null)
    }
  }

  const handleSyncOne = async (id: string, full = false) => {
    setSyncingId(id)
    try {
      const res = await syncTaskSource(id, full)
      await loadSources()
      await onWorkspacesChanged?.()
      emitToast(
        t('taskSourcesView.syncDoneToast', {
          tasks: res.result.tasks_upserted,
          docs: res.result.docs_upserted,
          ms: res.result.elapsed_ms,
        }),
        'positive',
      )
    } catch (err: unknown) {
      await loadSources()
      emitToast(err instanceof Error ? err.message : t('taskSourcesView.errSyncFailed'), 'negative')
    } finally {
      setSyncingId(null)
    }
  }

  const handleClean = async (
    item: TaskSourceSummary,
    mode: 'prune_closed' | 'clear_all',
    resync = false,
  ) => {
    setBusyId(item.id)
    try {
      const res = await cleanTaskSource(item.id, { mode, resync })
      await loadSources()
      await onWorkspacesChanged?.()
      if (mode === 'clear_all' && resync) {
        emitToast(
          t('taskSourcesView.clearResyncToast', {
            name: item.name,
            count: res.sync_result?.result.tasks_upserted ?? 0,
          }),
          'positive',
        )
      } else {
        emitToast(
          t('taskSourcesView.pruneClosedToast', {
            name: item.name,
            count: res.tasks_deleted,
          }),
          'positive',
        )
      }
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.errCleanFailed'),
        'negative',
      )
    } finally {
      setBusyId(null)
    }
  }

  const handleDelete = async (item: TaskSourceSummary) => {
    setBusyId(item.id)
    try {
      await deleteTaskSource(item.id)
      await loadSources()
      await onWorkspacesChanged?.()
      if (draft.id === item.id) {
        setEditing(false)
      }
      emitToast(t('taskSourcesView.deletedToast', { name: item.name }), 'positive')
    } catch (err: unknown) {
      emitToast(
        err instanceof Error ? err.message : t('taskSourcesView.errDeleteFailed'),
        'negative',
      )
    } finally {
      setBusyId(null)
    }
  }

  const currentPlatform =
    PLATFORM_OPTIONS.find((opt) => opt.kind === draft.kind) ?? PLATFORM_OPTIONS[0]

  return (
    <section
      id="sec-task-sources"
      className={`scroll-mt-4 rounded-xl border p-4 ${hidden ? 'hidden' : ''}`}
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-sm font-semibold">
          <GitBranch className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
          <span>{t('taskSourcesView.sectionTitle')}</span>
          <span
            className="rounded-full px-2 py-0.5 text-[0.72rem] font-medium"
            style={{
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            {t('settingsView.scope.synced')}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={loading}
            onClick={() => void loadSources()}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-colors hover:opacity-85 disabled:opacity-50"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
            }}
          >
            <RefreshCw className={`h-3 w-3 ${loading ? 'animate-spin' : ''}`} />
            <span>{t('common.refresh')}</span>
          </button>
          {configured && !editing && (
            <button
              type="button"
              onClick={openCreateForm}
              className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium transition-opacity hover:opacity-90"
              style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
            >
              <Plus className="h-3.5 w-3.5" />
              <span>{t('taskSourcesView.addSource')}</span>
            </button>
          )}
        </div>
      </div>

      <p className="mb-3 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
        {t('taskSourcesView.sectionDesc')}
      </p>

      {/* 核心常驻提示：内置项目始终可用 */}
      <div
        className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        <div className="flex min-w-0 items-center gap-2">
          <Layers className="h-3.5 w-3.5 shrink-0" style={{ color: 'var(--askify-accent)' }} />
          <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
            {t('taskSourcesView.builtinCore.title')}
          </span>
          <span className="text-[0.78rem]" style={{ color: 'var(--askify-muted)' }}>
            {t('taskSourcesView.builtinCore.desc')}
          </span>
        </div>
        <span
          className="shrink-0 rounded-full px-2 py-0.5 text-[0.72rem] font-medium"
          style={{
            background: 'var(--askify-accent-soft)',
            color: 'var(--askify-accent)',
          }}
        >
          {t('taskSourcesView.builtinCore.badge')}
        </span>
      </div>

      {/* 可选来源 1：本地工作区（FernFlow / Trellis） */}
      {mountsConfigured && (
        <div
          className="mb-4 rounded-lg border p-3"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2 text-xs font-semibold">
              <FolderGit2 className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
              <span>{t('taskSourcesView.localMounts.title')}</span>
              <span
                className="font-mono-tabular rounded-full px-1.5 py-0.5 text-[0.72rem] font-normal"
                style={{
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                  border: '1px solid var(--askify-border)',
                }}
              >
                {localWorkspaces.length}
              </span>
            </div>
            <div className="flex items-center gap-1.5">
              {mounts.length > 0 && (
                <button
                  type="button"
                  disabled={mountBusy}
                  onClick={() => void handleSyncLocalMounts()}
                  className="inline-flex h-6.5 items-center gap-1 rounded-md border px-2 text-[0.78rem] transition-colors hover:opacity-85 disabled:opacity-50"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-muted)',
                  }}
                >
                  <RefreshCw className={`h-3 w-3 ${mountBusy ? 'animate-spin' : ''}`} />
                  <span>{t('taskSourcesView.localMounts.syncNow')}</span>
                </button>
              )}
              {!mountFormOpen && (
                <button
                  type="button"
                  disabled={mountBusy}
                  onClick={() => setMountFormOpen(true)}
                  className="inline-flex h-6.5 items-center gap-1 rounded-md border px-2 text-[0.78rem] font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                  style={{
                    borderColor: 'var(--askify-accent)',
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  <Plus className="h-3 w-3" />
                  <span>{t('taskSourcesView.localMounts.addBtn')}</span>
                </button>
              )}
            </div>
          </div>

          <p
            className="mb-2.5 text-[0.78rem] leading-relaxed"
            style={{ color: 'var(--askify-muted)' }}
          >
            {t('taskSourcesView.localMounts.desc')}
          </p>

          {mountsEnvOverride && (
            <div
              className="mb-2.5 rounded-md border px-2.5 py-1.5 text-[0.76rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              {t('taskSourcesView.localMounts.envOverrideHint')}
            </div>
          )}

          {mountFormOpen && (
            <div
              className="mb-2.5 space-y-2 rounded-lg border p-2.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="grid gap-2 sm:grid-cols-3">
                <label className="flex flex-col gap-1 sm:col-span-2">
                  <span className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('taskSourcesView.localMounts.pathLabel')}
                  </span>
                  <input
                    type="text"
                    value={mountPathInput}
                    onChange={(e) => setMountPathInput(e.target.value)}
                    placeholder={t('taskSourcesView.localMounts.pathPlaceholder')}
                    className="font-mono-tabular h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>
                <label className="flex flex-col gap-1">
                  <span className="text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                    {t('taskSourcesView.localMounts.nameLabel')}
                  </span>
                  <input
                    type="text"
                    value={mountNameInput}
                    onChange={(e) => setMountNameInput(e.target.value)}
                    placeholder={t('taskSourcesView.localMounts.namePlaceholder')}
                    className="h-8 rounded-md border px-2.5 text-xs outline-none"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </label>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <label className="inline-flex cursor-pointer items-center gap-1.5 text-[0.78rem]">
                  <input
                    type="checkbox"
                    checked={mountScanSub}
                    onChange={(e) => setMountScanSub(e.target.checked)}
                    className="h-3.5 w-3.5 accent-[var(--askify-accent)]"
                  />
                  <span style={{ color: 'var(--askify-muted)' }}>
                    {t('taskSourcesView.localMounts.scanSubLabel')}
                  </span>
                </label>
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={mountBusy}
                    onClick={() => {
                      setMountFormOpen(false)
                      setMountNameInput('')
                      setMountPathInput('')
                    }}
                    className="h-7 rounded-md border px-2.5 text-xs transition-colors hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    {t('common.cancel')}
                  </button>
                  <button
                    type="button"
                    disabled={mountBusy || !mountPathInput.trim()}
                    onClick={() => void handleAddMount()}
                    className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                    style={{
                      background: 'var(--askify-accent)',
                      color: 'var(--askify-accent-fg)',
                    }}
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    <span>{t('taskSourcesView.localMounts.saveBtn')}</span>
                  </button>
                </div>
              </div>
            </div>
          )}

          {mounts.length === 0 && remoteLocalWorkspaces.length === 0 ? (
            <div
              className="rounded-md border border-dashed px-3 py-3 text-center text-[0.78rem]"
              style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
            >
              {t('taskSourcesView.localMounts.emptyHint')}
            </div>
          ) : (
            <div className="space-y-1.5">
              {mounts.map((m) => (
                <div
                  key={m.path}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {m.name && (
                        <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                          {m.name}
                        </span>
                      )}
                      <code
                        className="font-mono-tabular truncate text-[0.78rem]"
                        style={{ color: m.name ? 'var(--askify-muted)' : 'var(--askify-text)' }}
                      >
                        {m.path}
                      </code>
                      {m.scan_sub !== false && (
                        <span
                          className="rounded-full px-1.5 py-0.5 text-[0.7rem]"
                          style={{
                            background: 'var(--askify-raised)',
                            color: 'var(--askify-muted)',
                            border: '1px solid var(--askify-border)',
                          }}
                        >
                          {t('taskSourcesView.localMounts.scanSubBadge')}
                        </span>
                      )}
                    </div>
                  </div>
                  <button
                    type="button"
                    disabled={mountBusy}
                    onClick={() => void handleRemoveMount(m.path)}
                    title={t('taskSourcesView.localMounts.removeTitle')}
                    aria-label={t('taskSourcesView.localMounts.removeTitle')}
                    className="inline-flex h-6.5 items-center gap-1 rounded-md border px-2 text-[0.75rem] transition-colors hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-negative)',
                    }}
                  >
                    <Trash2 className="h-3 w-3" />
                    <span>{t('common.delete')}</span>
                  </button>
                </div>
              ))}

              {directLocalWorkspaces.length > 0 && (
                <div
                  className="px-1 pt-0.5 text-[0.75rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('taskSourcesView.localMounts.discoveredCount', {
                    count: directLocalWorkspaces.length,
                  })}
                </div>
              )}

              {remoteLocalWorkspaces.map((ws) => (
                <div
                  key={ws.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border px-2.5 py-2 text-xs"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                    <span className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      {ws.name}
                    </span>
                    <span
                      className="rounded-full px-1.5 py-0.5 text-[0.7rem]"
                      style={{
                        background: 'var(--askify-raised)',
                        color: 'var(--askify-muted)',
                        border: '1px solid var(--askify-border)',
                      }}
                    >
                      {t('taskSourcesView.localMounts.remoteBadge', {
                        host: ws.source_host || 'CLI',
                      })}
                    </span>
                  </div>
                  <button
                    type="button"
                    disabled={removingRemoteId === ws.id}
                    onClick={() => void handleRemoveRemoteWorkspace(ws)}
                    className="inline-flex h-6.5 items-center gap-1 rounded-md border px-2 text-[0.75rem] transition-colors hover:opacity-85 disabled:opacity-50"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-negative)',
                    }}
                  >
                    <Trash2 className="h-3 w-3" />
                    <span>{t('common.delete')}</span>
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* 可选来源 2：外部 Issue 源（GitLab / Gitea / GitHub） */}
      <div className="mb-2 flex items-center gap-2 text-xs font-semibold">
        <GitBranch className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
        <span>{t('taskSourcesView.externalGroupTitle')}</span>
      </div>

      {!configured ? (
        <div
          className="rounded-lg border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          {t('taskSourcesView.unconfiguredPrefix')}
          <code className="font-mono-tabular">askify serve</code>
          {t('taskSourcesView.unconfiguredSuffix')}
        </div>
      ) : (
        <>
          {/* 已配置数据源列表 */}
          {sources.length === 0 && !editing ? (
            <div
              className="rounded-lg border border-dashed px-4 py-6 text-center text-xs"
              style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
            >
              <div>{t('taskSourcesView.emptyTitle')}</div>
              <div className="mt-1 text-[0.79rem]">{t('taskSourcesView.emptyDesc')}</div>
            </div>
          ) : (
            <div className="space-y-2.5">
              {sources.map((item) => {
                const isSyncing = item.syncing || syncingId === item.id
                const isBusy = busyId === item.id
                return (
                  <div
                    key={item.id}
                    className="rounded-lg border p-3 text-xs"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="min-w-0 flex-1 space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span
                            className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.75rem] font-semibold"
                            style={{
                              background: 'var(--askify-accent-soft)',
                              color: 'var(--askify-accent)',
                            }}
                          >
                            {getSourceDisplayLabel(item.kind)}
                          </span>
                          <span className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                            {item.name}
                          </span>
                          <span
                            className="rounded-full px-2 py-0.5 text-[0.75rem]"
                            style={{
                              background: item.enabled
                                ? 'var(--askify-positive-bg)'
                                : 'var(--askify-surface)',
                              color: item.enabled
                                ? 'var(--askify-positive)'
                                : 'var(--askify-muted)',
                            }}
                          >
                            {item.enabled
                              ? t('taskSourcesView.statusEnabled')
                              : t('taskSourcesView.statusPaused')}
                          </span>
                          {item.has_token && (
                            <span
                              className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              {t('taskSourcesView.tokenSaved')}
                            </span>
                          )}
                        </div>

                        <div
                          className="font-mono-tabular flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          <span className="truncate">{item.base_url}</span>
                          <span>
                            {t('taskSourcesView.metaScope', {
                              scope: item.scopes.includes('all')
                                ? t('taskSourcesView.scopeAllValue')
                                : item.scopes.join(' + '),
                            })}
                          </span>
                          {(item.project_ids?.length ?? 0) > 0 && (
                            <span>
                              {t('taskSourcesView.metaProjects', {
                                projects: (item.project_ids ?? []).join(', '),
                              })}
                            </span>
                          )}
                          {(item.group_ids?.length ?? 0) > 0 && (
                            <span>
                              {t('taskSourcesView.metaGroups', {
                                groups: (item.group_ids ?? []).join(', '),
                              })}
                            </span>
                          )}
                          <span>
                            {t('taskSourcesView.metaSyncedTasks', { count: item.synced_tasks })}
                          </span>
                          <span>
                            {t('taskSourcesView.metaPollInterval', {
                              interval: formatPollIntervalLabel(item.poll_interval_seconds),
                            })}
                          </span>
                          {item.last_synced_at && (
                            <span>
                              {t('taskSourcesView.metaLastSynced', {
                                time: formatTaskTimestamp(item.last_synced_at),
                              })}
                            </span>
                          )}
                        </div>

                        {item.last_error && (
                          <div
                            className="mt-1 flex items-center gap-1.5 rounded px-2 py-1 text-[0.79rem]"
                            style={{
                              background: 'var(--askify-negative-bg)',
                              color: 'var(--askify-negative)',
                            }}
                          >
                            <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                            <span className="break-all">{item.last_error}</span>
                          </div>
                        )}
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5">
                        <button
                          type="button"
                          disabled={isSyncing || isBusy}
                          onClick={() => void handleSyncOne(item.id, false)}
                          className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          <RefreshCw className={`h-3 w-3 ${isSyncing ? 'animate-spin' : ''}`} />
                          <span>
                            {isSyncing
                              ? t('taskSourcesView.syncing')
                              : t('taskSourcesView.syncNow')}
                          </span>
                        </button>
                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={() => void handleToggleEnabled(item)}
                          className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {item.enabled ? t('taskSourcesView.pause') : t('taskSourcesView.enable')}
                        </button>
                        <button
                          type="button"
                          disabled={isBusy || isSyncing}
                          onClick={() => void handleClean(item, 'prune_closed', false)}
                          title={t('taskSourcesView.pruneClosedTitle')}
                          className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {t('taskSourcesView.pruneClosed')}
                        </button>
                        <button
                          type="button"
                          disabled={isBusy || isSyncing}
                          onClick={() => void handleClean(item, 'clear_all', true)}
                          title={t('taskSourcesView.clearResyncTitle')}
                          className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {t('taskSourcesView.clearResync')}
                        </button>
                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={() => openEditForm(item)}
                          title={t('taskSourcesView.editSourceTitle')}
                          className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          <Pencil className="h-3 w-3" />
                          <span>{t('common.edit')}</span>
                        </button>
                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={() => void handleDelete(item)}
                          title={t('taskSourcesView.deleteSourceTitle')}
                          className="inline-flex h-7 items-center justify-center rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-negative)',
                            background: 'var(--askify-negative-bg)',
                            color: 'var(--askify-negative)',
                          }}
                        >
                          <Trash2 className="h-3 w-3" />
                        </button>
                      </div>
                    </div>
                  </div>
                )
              })}
            </div>
          )}

          {/* 新增 / 编辑数据源弹窗（居中 Portal，不走遮罩点击关闭防误触丢草稿，右上角支持全屏图标切换） */}
          {editing &&
            typeof document !== 'undefined' &&
            createPortal(
              <div
                className={`fixed inset-0 z-[70] flex items-center justify-center bg-black/45 backdrop-blur-[1.5px] ${
                  modalFullscreen ? 'p-0' : 'p-4'
                }`}
                role="dialog"
                aria-modal="true"
                aria-label={
                  draft.id ? t('taskSourcesView.formEditTitle') : t('taskSourcesView.formAddTitle')
                }
              >
                <div
                  className={`flex flex-col overflow-hidden border shadow-2xl ${
                    modalFullscreen
                      ? 'h-full w-full rounded-none'
                      : 'max-h-[86vh] w-full max-w-2xl rounded-2xl'
                  }`}
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {/* 吸顶头部 */}
                  <div
                    className="flex shrink-0 items-center justify-between gap-2 border-b px-5 py-3.5"
                    style={{
                      borderColor: 'var(--askify-rule)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    <div className="flex min-w-0 items-center gap-2 text-sm font-semibold">
                      <GitBranch
                        className="h-4 w-4 shrink-0"
                        style={{ color: 'var(--askify-accent)' }}
                      />
                      <span className="truncate">
                        {draft.id
                          ? t('taskSourcesView.formEditTitle')
                          : t('taskSourcesView.formAddTitle')}
                      </span>
                      {draft.id && (
                        <span
                          className="font-mono-tabular shrink-0 rounded-full border px-2 py-0.5 text-[0.72rem] font-normal"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          {draft.id}
                        </span>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => setModalFullscreen((v) => !v)}
                        title={
                          modalFullscreen
                            ? t('workspaceView.drawer.exitFullscreen')
                            : t('workspaceView.drawer.fullscreen')
                        }
                        aria-label={
                          modalFullscreen
                            ? t('workspaceView.drawer.exitFullscreen')
                            : t('workspaceView.drawer.fullscreen')
                        }
                        className="inline-flex h-7 w-7 items-center justify-center rounded-lg border transition-opacity hover:opacity-85"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        {modalFullscreen ? (
                          <Minimize2 className="h-3.5 w-3.5" />
                        ) : (
                          <Maximize2 className="h-3.5 w-3.5" />
                        )}
                      </button>
                      <button
                        type="button"
                        disabled={saving || testing}
                        onClick={closeForm}
                        aria-label={t('taskSourcesView.closeFormAria')}
                        className="inline-flex h-7 w-7 items-center justify-center rounded-lg border transition-opacity hover:opacity-85 disabled:opacity-40"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  {/* 可滚动表单主体 */}
                  <div className="min-h-0 flex-1 space-y-3.5 overflow-y-auto p-5 text-xs">
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div>
                        <label
                          htmlFor="ts-field-1"
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('taskSourcesView.fieldPlatform')}
                        </label>
                        <select
                          id="ts-field-1"
                          value={draft.kind}
                          disabled={Boolean(draft.id)}
                          onChange={(e) => {
                            const nextKind = e.target.value as TaskSourceKind
                            setDraft((d) => ({
                              ...d,
                              kind: nextKind,
                              baseUrl:
                                nextKind === 'github' && !d.baseUrl.trim()
                                  ? 'https://github.com'
                                  : d.kind === 'github' && d.baseUrl.trim() === 'https://github.com'
                                    ? ''
                                    : d.baseUrl,
                            }))
                          }}
                          className="h-8 w-full rounded-md border px-2 text-xs outline-none disabled:opacity-60"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {PLATFORM_OPTIONS.map((opt) => (
                            <option
                              key={opt.kind}
                              value={opt.kind}
                              disabled={!supportedKinds.includes(opt.kind)}
                            >
                              {opt.label}
                            </option>
                          ))}
                        </select>
                        <div
                          className="mt-1 text-[0.75rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t(currentPlatform.hintKey)}
                        </div>
                      </div>

                      <div>
                        <label
                          htmlFor="ts-field-2"
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('taskSourcesView.fieldDisplayName')}
                        </label>
                        <input
                          id="ts-field-2"
                          type="text"
                          value={draft.name}
                          onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value }))}
                          placeholder={t(currentPlatform.namePlaceholderKey)}
                          className="h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                      </div>

                      <div>
                        <label
                          htmlFor="ts-field-3"
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t('taskSourcesView.fieldBaseUrl')}
                        </label>
                        <input
                          id="ts-field-3"
                          type="url"
                          value={draft.baseUrl}
                          onChange={(e) => setDraft((d) => ({ ...d, baseUrl: e.target.value }))}
                          placeholder={t(currentPlatform.baseUrlPlaceholderKey)}
                          className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                      </div>

                      <div>
                        <label
                          htmlFor="ts-field-4"
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {t(currentPlatform.tokenLabelKey)}
                        </label>
                        <input
                          id="ts-field-4"
                          type="password"
                          autoComplete="off"
                          value={draft.token}
                          onChange={(e) => setDraft((d) => ({ ...d, token: e.target.value }))}
                          placeholder={
                            draft.hasExistingToken
                              ? t('taskSourcesView.tokenKeepExistingPlaceholder')
                              : t(currentPlatform.tokenPlaceholderKey)
                          }
                          className="font-mono-tabular h-8 w-full rounded-md border px-2.5 text-xs outline-none"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        />
                      </div>
                    </div>

                    {/* 拉取范围 */}
                    <div className="space-y-1.5 pt-1">
                      <div className="flex flex-wrap items-center gap-4">
                        <span className="text-[0.79rem]" style={{ color: 'var(--askify-muted)' }}>
                          {t('taskSourcesView.fieldScopeLabel')}
                        </span>
                        <label className="inline-flex cursor-pointer items-center gap-1.5">
                          <input
                            type="checkbox"
                            checked={draft.scopeAll}
                            onChange={(e) => {
                              const checked = e.target.checked
                              setDraft((d) => ({
                                ...d,
                                scopeAll: checked,
                                scopeAssignedToMe: checked ? false : d.scopeAssignedToMe || true,
                                scopeCreatedByMe: checked ? false : d.scopeCreatedByMe,
                              }))
                              if (checked) {
                                setShowAdvanced(true)
                              }
                            }}
                          />
                          <span
                            style={{
                              color: draft.scopeAll ? 'var(--askify-accent)' : 'var(--askify-text)',
                              fontWeight: draft.scopeAll ? 600 : 400,
                            }}
                          >
                            {t('taskSourcesView.scopeAllOption')}
                          </span>
                        </label>
                        <label
                          className={`inline-flex items-center gap-1.5 ${draft.scopeAll ? 'opacity-45' : 'cursor-pointer'}`}
                        >
                          <input
                            type="checkbox"
                            disabled={draft.scopeAll}
                            checked={!draft.scopeAll && draft.scopeAssignedToMe}
                            onChange={(e) =>
                              setDraft((d) => ({ ...d, scopeAssignedToMe: e.target.checked }))
                            }
                          />
                          <span>{t('taskSourcesView.scopeAssignedOption')}</span>
                        </label>
                        <label
                          className={`inline-flex items-center gap-1.5 ${draft.scopeAll ? 'opacity-45' : 'cursor-pointer'}`}
                        >
                          <input
                            type="checkbox"
                            disabled={draft.scopeAll}
                            checked={!draft.scopeAll && draft.scopeCreatedByMe}
                            onChange={(e) =>
                              setDraft((d) => ({ ...d, scopeCreatedByMe: e.target.checked }))
                            }
                          />
                          <span>{t('taskSourcesView.scopeCreatedOption')}</span>
                        </label>
                        <label className="inline-flex cursor-pointer items-center gap-1.5">
                          <input
                            type="checkbox"
                            checked={draft.enabled}
                            onChange={(e) => setDraft((d) => ({ ...d, enabled: e.target.checked }))}
                          />
                          <span>{t('taskSourcesView.enableAutoSync')}</span>
                        </label>
                      </div>
                      {draft.scopeAll && (
                        <div className="text-[0.79rem]" style={{ color: 'var(--askify-accent)' }}>
                          {t('taskSourcesView.scopeAllHintPrefix')}
                          <code className="font-mono-tabular">team/app-a, team/app-b</code>
                          {t('taskSourcesView.scopeAllHintSuffix')}
                        </div>
                      )}
                    </div>

                    {/* 可折叠：高级范围与同步参数 */}
                    <div
                      className="rounded-md border"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      <button
                        type="button"
                        onClick={() => setShowAdvanced((v) => !v)}
                        className="flex w-full items-center justify-between px-3 py-2 text-left text-[0.82rem] font-medium"
                      >
                        <span>{t('taskSourcesView.advancedToggle')}</span>
                        {showAdvanced ? (
                          <ChevronUp className="h-3.5 w-3.5" />
                        ) : (
                          <ChevronDown className="h-3.5 w-3.5" />
                        )}
                      </button>
                      {showAdvanced && (
                        <div
                          className="grid grid-cols-1 gap-3 border-t p-3 sm:grid-cols-2"
                          style={{ borderColor: 'var(--askify-rule)' }}
                        >
                          <div>
                            <label
                              htmlFor="ts-field-5"
                              className="mb-1 block text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {t('taskSourcesView.fieldProjects')}
                            </label>
                            <input
                              id="ts-field-5"
                              type="text"
                              value={draft.projectIdsText}
                              onChange={(e) =>
                                setDraft((d) => ({ ...d, projectIdsText: e.target.value }))
                              }
                              placeholder={t(currentPlatform.projectPlaceholderKey)}
                              className="font-mono-tabular h-8 w-full rounded-md border px-2 text-xs outline-none"
                              style={{
                                borderColor: 'var(--askify-control)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-text)',
                              }}
                            />
                          </div>
                          <div>
                            <label
                              htmlFor="ts-field-6"
                              className="mb-1 block text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {t(currentPlatform.groupLabelKey)}
                            </label>
                            <input
                              id="ts-field-6"
                              type="text"
                              value={draft.groupIdsText}
                              onChange={(e) =>
                                setDraft((d) => ({ ...d, groupIdsText: e.target.value }))
                              }
                              placeholder={t(currentPlatform.groupPlaceholderKey)}
                              className="font-mono-tabular h-8 w-full rounded-md border px-2 text-xs outline-none"
                              style={{
                                borderColor: 'var(--askify-control)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-text)',
                              }}
                            />
                          </div>
                          <div>
                            <label
                              htmlFor="ts-field-7"
                              className="mb-1 block text-[0.79rem]"
                              style={{ color: 'var(--askify-muted)' }}
                            >
                              {t('taskSourcesView.fieldFilterLabels')}
                            </label>
                            <input
                              id="ts-field-7"
                              type="text"
                              value={draft.filterLabelsText}
                              onChange={(e) =>
                                setDraft((d) => ({ ...d, filterLabelsText: e.target.value }))
                              }
                              placeholder={t('taskSourcesView.filterLabelsPlaceholder')}
                              className="font-mono-tabular h-8 w-full rounded-md border px-2 text-xs outline-none"
                              style={{
                                borderColor: 'var(--askify-control)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-text)',
                              }}
                            />
                          </div>
                          <div className="grid grid-cols-2 gap-2">
                            <div>
                              <label
                                htmlFor="ts-field-8"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.fieldClosedDays')}
                              </label>
                              <input
                                id="ts-field-8"
                                type="number"
                                min={0}
                                max={365}
                                value={draft.includeClosedDays}
                                onChange={(e) =>
                                  setDraft((d) => ({
                                    ...d,
                                    includeClosedDays: Number(e.target.value) || 0,
                                  }))
                                }
                                className="font-mono-tabular h-8 w-full rounded-md border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-9"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.fieldPollInterval')}
                              </label>
                              <input
                                id="ts-field-9"
                                type="number"
                                min={0}
                                max={86400}
                                value={draft.pollIntervalSeconds}
                                onChange={(e) => {
                                  const raw = e.target.value.trim()
                                  setDraft((d) => ({
                                    ...d,
                                    pollIntervalSeconds:
                                      raw === '' ? 0 : Math.max(0, Number(raw) || 0),
                                  }))
                                }}
                                className="font-mono-tabular h-8 w-full rounded-md border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                              <div className="mt-1 flex flex-wrap gap-1">
                                {POLL_INTERVAL_PRESETS.map((preset) => {
                                  const active = draft.pollIntervalSeconds === preset.seconds
                                  return (
                                    <button
                                      key={preset.seconds}
                                      type="button"
                                      onClick={() =>
                                        setDraft((d) => ({
                                          ...d,
                                          pollIntervalSeconds: preset.seconds,
                                        }))
                                      }
                                      className="rounded border px-1.5 py-0.5 text-[0.72rem] transition-colors"
                                      style={{
                                        borderColor: active
                                          ? 'var(--askify-accent)'
                                          : 'var(--askify-border)',
                                        background: active
                                          ? 'var(--askify-accent-soft)'
                                          : 'var(--askify-surface)',
                                        color: active
                                          ? 'var(--askify-accent)'
                                          : 'var(--askify-muted)',
                                      }}
                                    >
                                      {preset.label}
                                    </button>
                                  )
                                })}
                              </div>
                            </div>
                          </div>
                          <label className="inline-flex cursor-pointer items-center gap-1.5 sm:col-span-2">
                            <input
                              type="checkbox"
                              checked={draft.includeSystemNotes}
                              onChange={(e) =>
                                setDraft((d) => ({ ...d, includeSystemNotes: e.target.checked }))
                              }
                            />
                            <span>{t('taskSourcesView.includeSystemNotes')}</span>
                          </label>
                        </div>
                      )}
                    </div>

                    {/* 可折叠：标签 → 看板状态/优先级映射规则 */}
                    <div
                      className="rounded-md border"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-surface)',
                      }}
                    >
                      <button
                        type="button"
                        onClick={() => setShowMapping((v) => !v)}
                        className="flex w-full items-center justify-between px-3 py-2 text-left text-[0.82rem] font-medium"
                      >
                        <span className="inline-flex items-center gap-1.5">
                          <Tag className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                          <span>{t('taskSourcesView.mappingToggle')}</span>
                        </span>
                        {showMapping ? (
                          <ChevronUp className="h-3.5 w-3.5" />
                        ) : (
                          <ChevronDown className="h-3.5 w-3.5" />
                        )}
                      </button>
                      {showMapping && (
                        <div
                          className="space-y-3 border-t p-3"
                          style={{ borderColor: 'var(--askify-rule)' }}
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2 text-[0.79rem]">
                            <span style={{ color: 'var(--askify-muted)' }}>
                              {t('taskSourcesView.mappingHintPrefix')}
                              <code className="font-mono-tabular">status::doing</code>
                              {t('taskSourcesView.mappingHintSuffix')}
                            </span>
                            <button
                              type="button"
                              onClick={() =>
                                setDraft((d) => applyDefaultMappingToDraft(d, defaultMapping))
                              }
                              className="rounded border px-2 py-0.5 text-[0.79rem] hover:opacity-85"
                              style={{
                                borderColor: 'var(--askify-border)',
                                background: 'var(--askify-raised)',
                                color: 'var(--askify-accent)',
                              }}
                            >
                              {t('taskSourcesView.fillDefaultMapping')}
                            </button>
                          </div>

                          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                            <div>
                              <label
                                htmlFor="ts-field-10"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapTodoLabel')}
                              </label>
                              <input
                                id="ts-field-10"
                                type="text"
                                value={draft.statusTodoText}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, statusTodoText: e.target.value }))
                                }
                                placeholder={t('taskSourcesView.mapTodoPlaceholder')}
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-11"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapInProgressLabel')}
                              </label>
                              <input
                                id="ts-field-11"
                                type="text"
                                value={draft.statusInProgressText}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, statusInProgressText: e.target.value }))
                                }
                                placeholder={t('taskSourcesView.mapInProgressPlaceholder')}
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-12"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapBlockedLabel')}
                              </label>
                              <input
                                id="ts-field-12"
                                type="text"
                                value={draft.statusBlockedText}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, statusBlockedText: e.target.value }))
                                }
                                placeholder={t('taskSourcesView.mapBlockedPlaceholder')}
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-13"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapCompletedLabel')}
                              </label>
                              <input
                                id="ts-field-13"
                                type="text"
                                value={draft.statusCompletedText}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, statusCompletedText: e.target.value }))
                                }
                                placeholder={t('taskSourcesView.mapCompletedPlaceholder')}
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                          </div>

                          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
                            <div>
                              <label
                                htmlFor="ts-field-14"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapP0Label')}
                              </label>
                              <input
                                id="ts-field-14"
                                type="text"
                                value={draft.priorityP0Text}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, priorityP0Text: e.target.value }))
                                }
                                placeholder="p0, urgent"
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-15"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapP1Label')}
                              </label>
                              <input
                                id="ts-field-15"
                                type="text"
                                value={draft.priorityP1Text}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, priorityP1Text: e.target.value }))
                                }
                                placeholder="p1, high"
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-16"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapP2Label')}
                              </label>
                              <input
                                id="ts-field-16"
                                type="text"
                                value={draft.priorityP2Text}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, priorityP2Text: e.target.value }))
                                }
                                placeholder="p2, medium"
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                            <div>
                              <label
                                htmlFor="ts-field-17"
                                className="mb-1 block text-[0.79rem]"
                                style={{ color: 'var(--askify-muted)' }}
                              >
                                {t('taskSourcesView.mapP3Label')}
                              </label>
                              <input
                                id="ts-field-17"
                                type="text"
                                value={draft.priorityP3Text}
                                onChange={(e) =>
                                  setDraft((d) => ({ ...d, priorityP3Text: e.target.value }))
                                }
                                placeholder="p3, low"
                                className="font-mono-tabular h-7 w-full rounded border px-2 text-xs outline-none"
                                style={{
                                  borderColor: 'var(--askify-control)',
                                  background: 'var(--askify-raised)',
                                  color: 'var(--askify-text)',
                                }}
                              />
                            </div>
                          </div>
                        </div>
                      )}
                    </div>
                  </div>

                  {/* 吸底操作栏（含连接测试反馈） */}
                  <div
                    className="shrink-0 space-y-2.5 border-t px-5 py-3"
                    style={{
                      borderColor: 'var(--askify-rule)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    {testResult && (
                      <div
                        className="flex items-center gap-2 rounded-md px-3 py-2 text-xs"
                        style={{
                          background: testResult.ok
                            ? 'var(--askify-positive-bg)'
                            : 'var(--askify-negative-bg)',
                          color: testResult.ok
                            ? 'var(--askify-positive)'
                            : 'var(--askify-negative)',
                        }}
                      >
                        {testResult.ok ? (
                          <CheckCircle2 className="h-4 w-4 shrink-0" />
                        ) : (
                          <AlertTriangle className="h-4 w-4 shrink-0" />
                        )}
                        <span>{testResult.message}</span>
                      </div>
                    )}

                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <button
                        type="button"
                        disabled={testing || saving}
                        onClick={() => void handleTestConnection()}
                        className="inline-flex h-8 items-center gap-1.5 rounded-md border px-3 text-xs font-medium transition-colors hover:opacity-85 disabled:opacity-50"
                        style={{
                          borderColor: 'var(--askify-control)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      >
                        <PlugZap
                          className="h-3.5 w-3.5"
                          style={{ color: 'var(--askify-accent)' }}
                        />
                        <span>
                          {testing
                            ? t('taskSourcesView.testing')
                            : t('taskSourcesView.testConnection')}
                        </span>
                      </button>

                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          disabled={saving || testing}
                          onClick={closeForm}
                          className="h-8 rounded-md border px-3 text-xs disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-control)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          {t('common.cancel')}
                        </button>
                        <button
                          type="button"
                          disabled={saving || testing}
                          onClick={() => void handleSave()}
                          className="h-8 rounded-md px-3.5 text-xs font-medium transition-opacity disabled:opacity-50"
                          style={{
                            background: 'var(--askify-accent)',
                            color: 'var(--askify-accent-fg)',
                          }}
                        >
                          {saving ? t('common.saving') : t('taskSourcesView.saveSource')}
                        </button>
                      </div>
                    </div>
                  </div>
                </div>
              </div>,
              document.body,
            )}
        </>
      )}
    </section>
  )
}
