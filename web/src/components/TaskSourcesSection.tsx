import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  GitBranch,
  Pencil,
  PlugZap,
  Plus,
  RefreshCw,
  Tag,
  Trash2,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import {
  cleanTaskSource,
  createTaskSource,
  deleteTaskSource,
  fetchTaskSources,
  syncTaskSource,
  testTaskSource,
  updateTaskSource,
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
} from '../lib/types'
import { formatTaskTimestamp, getSourceDisplayLabel } from '../lib/workspace'

interface TaskSourcesSectionProps {
  onWorkspacesChanged?: () => Promise<void>
  hidden?: boolean
}

const PLATFORM_OPTIONS: readonly {
  kind: TaskSourceKind
  label: string
  hint: string
  namePlaceholder: string
  baseUrlPlaceholder: string
  tokenLabel: string
  tokenPlaceholder: string
  projectPlaceholder: string
  groupLabel: string
  groupPlaceholder: string
}[] = [
  {
    kind: 'gitlab',
    label: 'GitLab Issues',
    hint: '兼容 gitlab.com 与自托管 GitLab REST API v4',
    namePlaceholder: '例如：My GitLab',
    baseUrlPlaceholder: 'https://gitlab.example.com',
    tokenLabel: 'Access Token（仅需只读 read_api 权限）',
    tokenPlaceholder: '输入 GitLab Personal Access Token',
    projectPlaceholder: '留空拉取全局，如：team/app, 1024',
    groupLabel: '限定群组 ID 或路径（可选，逗号分隔）',
    groupPlaceholder: '留空不限，如：platform-team',
  },
  {
    kind: 'gitea',
    label: 'Gitea / Forgejo Issues',
    hint: '兼容自托管 Gitea 与 Forgejo 实例（默认过滤 PR）',
    namePlaceholder: '例如：My Gitea',
    baseUrlPlaceholder: 'https://gitea.example.com',
    tokenLabel: 'Access Token（仅需只读 read:issue / read:user 权限）',
    tokenPlaceholder: '输入 Gitea / Forgejo Access Token',
    projectPlaceholder: '留空拉取全局，如：owner/repo-a, owner/repo-b',
    groupLabel: '限定组织 / Owner（可选，逗号分隔）',
    groupPlaceholder: '留空不限，如：my-org',
  },
  {
    kind: 'github',
    label: 'GitHub Issues',
    hint: '兼容 GitHub.com 与 GitHub Enterprise（自动过滤 Pull Request）',
    namePlaceholder: '例如：My GitHub',
    baseUrlPlaceholder: 'https://github.com（或 GHE 实例地址）',
    tokenLabel: 'Personal Access Token（仅需只读 Issues / Metadata 权限）',
    tokenPlaceholder: '输入 GitHub PAT（Fine-grained 或 Classic）',
    projectPlaceholder: '留空拉取全局，如：owner/repo-a, owner/repo-b',
    groupLabel: '限定组织 Org（可选，逗号分隔）',
    groupPlaceholder: '留空不限，如：my-org',
  },
]

/**
 * 统一设置页「外部任务源（GitLab 等）」管理区块：
 * - 支持新增、编辑、启停、删除多实例外部只读任务源；
 * - 支持编辑每个源的「标签 → 看板状态/优先级」配置驱动映射；
 * - Token 仅在服务端持久化，对外列表仅展示脱敏状态（has_token）；
 * - 提供「测试连接」与「立即同步」即时诊断反馈。
 */
export function TaskSourcesSection({
  onWorkspacesChanged,
  hidden = false,
}: TaskSourcesSectionProps) {
  const [sources, setSources] = useState<TaskSourceSummary[]>([])
  const [supportedKinds, setSupportedKinds] = useState<TaskSourceKind[]>([
    'gitlab',
    'gitea',
    'github',
  ])
  const [defaultMapping, setDefaultMapping] = useState<TaskBoardMappingConfig>({})
  const [configured, setConfigured] = useState(true)
  const [loading, setLoading] = useState(true)

  const [editing, setEditing] = useState(false)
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
      const resp = await fetchTaskSources()
      setSources(resp.sources)
      setSupportedKinds(resp.supported_kinds.length > 0 ? resp.supported_kinds : ['gitlab'])
      setDefaultMapping(resp.default_mapping)
      setConfigured(resp.configured)
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '加载外部任务源失败', 'negative')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void loadSources()
  }, [loadSources])

  const openCreateForm = () => {
    setDraft(createDefaultTaskSourceDraft())
    setTestResult(null)
    setShowAdvanced(false)
    setShowMapping(false)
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
    setEditing(true)
  }

  const closeForm = () => {
    setEditing(false)
    setTestResult(null)
  }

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
        emitToast(res.message || '外部任务源连接测试通过', 'positive')
      } else {
        emitToast(res.message || '连接测试失败', 'negative')
      }
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : '连接测试失败'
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
      emitToast(`已保存外部任务源「${saved.name}」`, 'positive')
      if (saved.enabled) {
        // 保存后自动触发一次同步，让用户切回任务看板立刻看到 Issue
        void handleSyncOne(saved.id, true)
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '保存数据源失败', 'negative')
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
      emitToast(item.enabled ? `已暂停同步「${item.name}」` : `已启用「${item.name}」`, 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '更新状态失败', 'negative')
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
        `同步完成：更新 ${res.result.tasks_upserted} 条任务 / ${res.result.docs_upserted} 篇文档（${res.result.elapsed_ms}ms）`,
        'positive',
      )
    } catch (err: unknown) {
      await loadSources()
      emitToast(err instanceof Error ? err.message : '外部任务源同步失败', 'negative')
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
          `已清空并重同步「${item.name}」：重建 ${res.sync_result?.result.tasks_upserted ?? 0} 条任务`,
          'positive',
        )
      } else {
        emitToast(`已清理「${item.name}」中 ${res.tasks_deleted} 条已关闭归档任务`, 'positive')
      }
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '清理任务源数据失败', 'negative')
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
      emitToast(`已删除任务源「${item.name}」并清理本地投影`, 'positive')
    } catch (err: unknown) {
      emitToast(err instanceof Error ? err.message : '删除数据源失败', 'negative')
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
          <span>外部任务源（GitLab / Gitea / GitHub）</span>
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
            <span>刷新</span>
          </button>
          {configured && !editing && (
            <button
              type="button"
              onClick={openCreateForm}
              className="inline-flex h-7 items-center gap-1 rounded-md px-2.5 text-xs font-medium transition-opacity hover:opacity-90"
              style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
            >
              <Plus className="h-3.5 w-3.5" />
              <span>新增任务源</span>
            </button>
          )}
        </div>
      </div>

      <p className="mb-3 text-xs leading-relaxed" style={{ color: 'var(--askify-muted)' }}>
        将外部只读 Issue 同步进全局任务看板与抽屉（默认合并拉取「指派给我 +
        我创建的」并去重，支持自定义标签→看板列映射与原链接跳转）。 Access Token
        仅保存在服务端配置文件中，状态接口绝不回传明文凭据。
      </p>

      {!configured ? (
        <div
          className="rounded-lg border p-3 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          当前服务端未启用外部任务源管理器（请确认使用新版{' '}
          <code className="font-mono-tabular">askify serve</code>）。
        </div>
      ) : (
        <>
          {/* 已配置数据源列表 */}
          {sources.length === 0 && !editing ? (
            <div
              className="rounded-lg border border-dashed px-4 py-6 text-center text-xs"
              style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
            >
              <div>尚未配置任何外部任务源</div>
              <div className="mt-1 text-[0.79rem]">
                点击右上角「新增任务源」接入 GitLab、Gitea / Forgejo 或 GitHub（仅需只读 Issue 权限
                Token）。
              </div>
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
                            {item.enabled ? '已启用' : '已暂停'}
                          </span>
                          {item.has_token && (
                            <span
                              className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
                              style={{
                                borderColor: 'var(--askify-border)',
                                color: 'var(--askify-muted)',
                              }}
                            >
                              Token 已保存
                            </span>
                          )}
                        </div>

                        <div
                          className="font-mono-tabular flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          <span className="truncate">{item.base_url}</span>
                          <span>
                            范围:{' '}
                            {item.scopes.includes('all')
                              ? '项目/群组全部 Issue (all)'
                              : item.scopes.join(' + ')}
                          </span>
                          {(item.project_ids?.length ?? 0) > 0 && (
                            <span>项目: {item.project_ids!.join(', ')}</span>
                          )}
                          {(item.group_ids?.length ?? 0) > 0 && (
                            <span>群组: {item.group_ids!.join(', ')}</span>
                          )}
                          <span>已同步 {item.synced_tasks} 条任务</span>
                          <span>
                            同步频率: {formatPollIntervalLabel(item.poll_interval_seconds)}
                          </span>
                          {item.last_synced_at && (
                            <span>最近同步: {formatTaskTimestamp(item.last_synced_at)}</span>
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
                          <span>{isSyncing ? '同步中…' : '立即同步'}</span>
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
                          {item.enabled ? '暂停' : '启用'}
                        </button>
                        <button
                          type="button"
                          disabled={isBusy || isSyncing}
                          onClick={() => void handleClean(item, 'prune_closed', false)}
                          title="清理该数据源在本地 SQLite 中已关闭/归档的历史 Issue（不影响远端平台）"
                          className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          清理已关闭
                        </button>
                        <button
                          type="button"
                          disabled={isBusy || isSyncing}
                          onClick={() => void handleClean(item, 'clear_all', true)}
                          title="清空该源本地缓存并按最新配置全量重同步"
                          className="h-7 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-muted)',
                          }}
                        >
                          清空重同步
                        </button>
                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={() => openEditForm(item)}
                          title="编辑数据源与标签映射"
                          className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[0.79rem] transition-colors hover:opacity-85 disabled:opacity-50"
                          style={{
                            borderColor: 'var(--askify-border)',
                            background: 'var(--askify-surface)',
                            color: 'var(--askify-text)',
                          }}
                        >
                          <Pencil className="h-3 w-3" />
                          <span>编辑</span>
                        </button>
                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={() => void handleDelete(item)}
                          title="删除数据源"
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

          {/* 新增 / 编辑数据源表单 */}
          {editing && (
            <div
              className="mt-3 space-y-3 rounded-lg border p-3.5 text-xs"
              style={{ borderColor: 'var(--askify-accent)', background: 'var(--askify-raised)' }}
            >
              <div className="flex items-center justify-between">
                <div className="font-semibold" style={{ color: 'var(--askify-text)' }}>
                  {draft.id ? '编辑外部任务源' : '新增外部任务源'}
                </div>
                <button
                  type="button"
                  onClick={closeForm}
                  aria-label="关闭表单"
                  className="inline-flex h-6 w-6 items-center justify-center rounded hover:opacity-80"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label
                    className="mb-1 block text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    平台类型
                  </label>
                  <select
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
                  <div className="mt-1 text-[0.75rem]" style={{ color: 'var(--askify-muted)' }}>
                    {currentPlatform.hint}
                  </div>
                </div>

                <div>
                  <label
                    className="mb-1 block text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    显示名称
                  </label>
                  <input
                    type="text"
                    value={draft.name}
                    onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value }))}
                    placeholder={currentPlatform.namePlaceholder}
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
                    className="mb-1 block text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    实例地址（Base URL）
                  </label>
                  <input
                    type="url"
                    value={draft.baseUrl}
                    onChange={(e) => setDraft((d) => ({ ...d, baseUrl: e.target.value }))}
                    placeholder={currentPlatform.baseUrlPlaceholder}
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
                    className="mb-1 block text-[0.79rem]"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {currentPlatform.tokenLabel}
                  </label>
                  <input
                    type="password"
                    autoComplete="off"
                    value={draft.token}
                    onChange={(e) => setDraft((d) => ({ ...d, token: e.target.value }))}
                    placeholder={
                      draft.hasExistingToken
                        ? '已保存凭据，留空保持不变'
                        : currentPlatform.tokenPlaceholder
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
                    拉取范围：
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
                      所选项目/群组内全部 Issue（适合多项目统计）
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
                    <span>指派给我（assigned_to_me）</span>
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
                    <span>我创建的（created_by_me）</span>
                  </label>
                  <label className="inline-flex cursor-pointer items-center gap-1.5">
                    <input
                      type="checkbox"
                      checked={draft.enabled}
                      onChange={(e) => setDraft((d) => ({ ...d, enabled: e.target.checked }))}
                    />
                    <span>启用后台自动同步</span>
                  </label>
                </div>
                {draft.scopeAll && (
                  <div className="text-[0.79rem]" style={{ color: 'var(--askify-accent)' }}>
                    已启用全项目拉取模式：请在下方「限定项目」或「限定群组」中填写一个或多个目标（逗号分隔，例如{' '}
                    <code className="font-mono-tabular">team/app-a, team/app-b</code>）。
                  </div>
                )}
              </div>

              {/* 可折叠：高级范围与同步参数 */}
              <div
                className="rounded-md border"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <button
                  type="button"
                  onClick={() => setShowAdvanced((v) => !v)}
                  className="flex w-full items-center justify-between px-3 py-2 text-left text-[0.82rem] font-medium"
                >
                  <span>高级范围与轮询设置（项目/群组/标签过滤、已关闭保留天数）</span>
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
                        className="mb-1 block text-[0.79rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        限定项目 / 仓库（可选，逗号分隔）
                      </label>
                      <input
                        type="text"
                        value={draft.projectIdsText}
                        onChange={(e) =>
                          setDraft((d) => ({ ...d, projectIdsText: e.target.value }))
                        }
                        placeholder={currentPlatform.projectPlaceholder}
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
                        className="mb-1 block text-[0.79rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        {currentPlatform.groupLabel}
                      </label>
                      <input
                        type="text"
                        value={draft.groupIdsText}
                        onChange={(e) => setDraft((d) => ({ ...d, groupIdsText: e.target.value }))}
                        placeholder={currentPlatform.groupPlaceholder}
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
                        className="mb-1 block text-[0.79rem]"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        限定标签过滤（可选，逗号分隔）
                      </label>
                      <input
                        type="text"
                        value={draft.filterLabelsText}
                        onChange={(e) =>
                          setDraft((d) => ({ ...d, filterLabelsText: e.target.value }))
                        }
                        placeholder="例如：bug, feat"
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          同步已关闭天数（0=仅打开）
                        </label>
                        <input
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          后台轮询间隔（秒，0=仅手动，默认 7200）
                        </label>
                        <input
                          type="number"
                          min={0}
                          max={86400}
                          value={draft.pollIntervalSeconds}
                          onChange={(e) => {
                            const raw = e.target.value.trim()
                            setDraft((d) => ({
                              ...d,
                              pollIntervalSeconds: raw === '' ? 0 : Math.max(0, Number(raw) || 0),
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
                                  setDraft((d) => ({ ...d, pollIntervalSeconds: preset.seconds }))
                                }
                                className="rounded border px-1.5 py-0.5 text-[0.72rem] transition-colors"
                                style={{
                                  borderColor: active
                                    ? 'var(--askify-accent)'
                                    : 'var(--askify-border)',
                                  background: active
                                    ? 'var(--askify-accent-soft)'
                                    : 'var(--askify-surface)',
                                  color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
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
                      <span>
                        评论流（comments.md）包含 GitLab 系统操作记录（默认仅保留人工讨论评论）
                      </span>
                    </label>
                  </div>
                )}
              </div>

              {/* 可折叠：标签 → 看板状态/优先级映射规则 */}
              <div
                className="rounded-md border"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <button
                  type="button"
                  onClick={() => setShowMapping((v) => !v)}
                  className="flex w-full items-center justify-between px-3 py-2 text-left text-[0.82rem] font-medium"
                >
                  <span className="inline-flex items-center gap-1.5">
                    <Tag className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                    <span>标签 → 看板状态与优先级映射规则（留空使用系统默认）</span>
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
                        逗号分隔标签名（大小写不敏感，自动兼容{' '}
                        <code className="font-mono-tabular">status::doing</code> 等 scoped label）。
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
                        填入默认规则参考
                      </button>
                    </div>

                    <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                      <div>
                        <label
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          待办 / 规划中（todo）
                        </label>
                        <input
                          type="text"
                          value={draft.statusTodoText}
                          onChange={(e) =>
                            setDraft((d) => ({ ...d, statusTodoText: e.target.value }))
                          }
                          placeholder="留空默认：todo, backlog, planned"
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          进行中（in_progress）
                        </label>
                        <input
                          type="text"
                          value={draft.statusInProgressText}
                          onChange={(e) =>
                            setDraft((d) => ({ ...d, statusInProgressText: e.target.value }))
                          }
                          placeholder="留空默认：doing, in progress, wip"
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          阻塞 / 待审（blocked）
                        </label>
                        <input
                          type="text"
                          value={draft.statusBlockedText}
                          onChange={(e) =>
                            setDraft((d) => ({ ...d, statusBlockedText: e.target.value }))
                          }
                          placeholder="留空默认：blocked, review, waiting"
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          已完成（completed）
                        </label>
                        <input
                          type="text"
                          value={draft.statusCompletedText}
                          onChange={(e) =>
                            setDraft((d) => ({ ...d, statusCompletedText: e.target.value }))
                          }
                          placeholder="留空默认：done, completed, resolved"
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          P0 紧急
                        </label>
                        <input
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          P1 高
                        </label>
                        <input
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          P2 中
                        </label>
                        <input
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
                          className="mb-1 block text-[0.79rem]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          P3 低
                        </label>
                        <input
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

              {/* 连接测试结果反馈条 */}
              {testResult && (
                <div
                  className="flex items-center gap-2 rounded-md px-3 py-2 text-xs"
                  style={{
                    background: testResult.ok
                      ? 'var(--askify-positive-bg)'
                      : 'var(--askify-negative-bg)',
                    color: testResult.ok ? 'var(--askify-positive)' : 'var(--askify-negative)',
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

              <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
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
                  <PlugZap className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                  <span>{testing ? '测试中…' : '测试连接'}</span>
                </button>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    disabled={saving}
                    onClick={closeForm}
                    className="h-8 rounded-md border px-3 text-xs"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-muted)',
                    }}
                  >
                    取消
                  </button>
                  <button
                    type="button"
                    disabled={saving || testing}
                    onClick={() => void handleSave()}
                    className="h-8 rounded-md px-3.5 text-xs font-medium transition-opacity disabled:opacity-50"
                    style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
                  >
                    {saving ? '保存中…' : '保存数据源'}
                  </button>
                </div>
              </div>
            </div>
          )}
        </>
      )}
    </section>
  )
}
