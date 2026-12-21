import { Archive, ArchiveRestore, Check, FilePlus2, Pencil, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  createBuiltinMilestone,
  createBuiltinRoadmap,
  createBuiltinTask,
  createBuiltinWorkspace,
  deleteBuiltinTask,
  deleteBuiltinTaskDoc,
  putBuiltinTaskDoc,
  updateBuiltinTask,
} from '../lib/api'
import type {
  BuiltinTaskDetail,
  WorkspaceRoadmap,
  WorkspaceSummary,
  WorkspaceTaskNode,
} from '../lib/types'

export type BuiltinModalMode = 'workspace' | 'roadmap' | 'milestone' | 'task' | null

interface BuiltinCreateModalProps {
  mode: BuiltinModalMode
  builtinWorkspaces: WorkspaceSummary[]
  defaultWorkspaceId?: string
  roadmaps?: WorkspaceRoadmap[]
  onClose: () => void
  onCreated: (result: { workspaceId: string; taskDetail?: BuiltinTaskDetail }) => void
}

const BUILTIN_STATUS_OPTIONS = [
  { value: 'planning', labelKey: 'builtinModals.status.planning' },
  { value: 'in_progress', labelKey: 'builtinModals.status.in_progress' },
  { value: 'review', labelKey: 'builtinModals.status.review' },
  { value: 'blocked', labelKey: 'builtinModals.status.blocked' },
  { value: 'completed', labelKey: 'builtinModals.status.completed' },
  { value: 'cancelled', labelKey: 'builtinModals.status.cancelled' },
] as const

const PRIORITY_OPTIONS = ['P0', 'P1', 'P2', 'P3'] as const

const CHECKPOINT_OVERRIDE_OPTIONS = [
  { value: 'inherit', labelKey: 'builtinModals.checkpointOverride.inherit' },
  { value: 'required', labelKey: 'builtinModals.checkpointOverride.required' },
  { value: 'skip', labelKey: 'builtinModals.checkpointOverride.skip' },
] as const

const CHECKPOINT_POLICY_OPTIONS = [
  { value: 'milestone', labelKey: 'builtinModals.checkpointPolicy.milestone' },
  { value: 'task', labelKey: 'builtinModals.checkpointPolicy.task' },
  { value: 'release', labelKey: 'builtinModals.checkpointPolicy.release' },
  { value: 'manual', labelKey: 'builtinModals.checkpointPolicy.manual' },
] as const

export function BuiltinCreateModal({
  mode,
  builtinWorkspaces,
  defaultWorkspaceId,
  roadmaps = [],
  onClose,
  onCreated,
}: BuiltinCreateModalProps) {
  const { t } = useTranslation()
  const fallbackWs =
    (defaultWorkspaceId && builtinWorkspaces.some((w) => w.id === defaultWorkspaceId)
      ? defaultWorkspaceId
      : builtinWorkspaces[0]?.id) ?? ''

  const [wsId, setWsId] = useState(fallbackWs)
  const [slugId, setSlugId] = useState('')
  const [title, setTitle] = useState('')
  const [desc, setDesc] = useState('')
  const [policy, setPolicy] = useState('milestone')
  const [naming, setNaming] = useState('version')
  const [roadmapId, setRoadmapId] = useState('')
  const [milestoneId, setMilestoneId] = useState('')
  const [targetVersion, setTargetVersion] = useState('')
  const [dueDate, setDueDate] = useState('')
  const [acceptance, setAcceptance] = useState('')
  const [status, setStatus] = useState('planning')
  const [priority, setPriority] = useState('P2')
  const [checkpoint, setCheckpoint] = useState('inherit')
  const [labelsRaw, setLabelsRaw] = useState('')
  const [prdContent, setPrdContent] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!mode) {
      return
    }
    setWsId(fallbackWs)
    setSlugId('')
    setTitle('')
    setDesc('')
    setPolicy('milestone')
    setNaming('version')
    const wsRoadmaps = roadmaps.filter((r) => !fallbackWs || r.workspace_id === fallbackWs)
    setRoadmapId(mode === 'milestone' ? (wsRoadmaps[0]?.id ?? '') : '')
    setMilestoneId('')
    setTargetVersion('')
    setDueDate('')
    setAcceptance('')
    setStatus('planning')
    setPriority('P2')
    setCheckpoint('inherit')
    setLabelsRaw('')
    setPrdContent('')
    setError(null)
  }, [mode, fallbackWs, roadmaps])

  if (!mode) {
    return null
  }

  const wsRoadmaps = roadmaps.filter((r) => !wsId || r.workspace_id === wsId)
  const activeRoadmap = wsRoadmaps.find((r) => r.id === roadmapId)
  const availableMilestones = activeRoadmap?.milestones ?? []

  const modalTitle =
    mode === 'workspace'
      ? t('builtinModals.title.workspace')
      : mode === 'roadmap'
        ? t('builtinModals.title.roadmap')
        : mode === 'milestone'
          ? t('builtinModals.title.milestone')
          : t('builtinModals.title.task')

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    setSubmitting(true)
    try {
      if (mode === 'workspace') {
        const created = await createBuiltinWorkspace({
          id: slugId.trim(),
          name: title.trim() || undefined,
          description: desc.trim() || undefined,
        })
        onCreated({ workspaceId: created.id })
        onClose()
      } else if (mode === 'roadmap') {
        if (!wsId) {
          throw new Error(t('builtinModals.errSelectWorkspace'))
        }
        await createBuiltinRoadmap(wsId, {
          id: slugId.trim(),
          title: title.trim(),
          description: desc.trim() || undefined,
          naming,
          checkpoint_policy: policy,
        })
        onCreated({ workspaceId: wsId })
        onClose()
      } else if (mode === 'milestone') {
        if (!wsId || !roadmapId) {
          throw new Error(t('builtinModals.errSelectWorkspaceAndRoadmap'))
        }
        await createBuiltinMilestone(wsId, roadmapId, {
          id: slugId.trim(),
          title: title.trim(),
          target_version: targetVersion.trim() || undefined,
          due_date: dueDate.trim() || undefined,
          description: desc.trim() || undefined,
          acceptance: acceptance.trim() || undefined,
          checkpoint,
        })
        onCreated({ workspaceId: wsId })
        onClose()
      } else {
        if (!wsId) {
          throw new Error(t('builtinModals.errCreateSelectWorkspace'))
        }
        const labels = labelsRaw
          .split(/[,，]/)
          .map((s) => s.trim())
          .filter(Boolean)
        const docs = prdContent.trim()
          ? [{ path: 'prd.md', title: t('builtinModals.prdDocTitle'), content: prdContent }]
          : undefined
        const detail = await createBuiltinTask(wsId, {
          title: title.trim(),
          description: desc.trim() || undefined,
          status,
          priority,
          roadmap: roadmapId || undefined,
          milestone: milestoneId || undefined,
          checkpoint,
          labels: labels.length > 0 ? labels : undefined,
          docs,
        })
        onCreated({ workspaceId: wsId, taskDetail: detail })
        onClose()
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : t('builtinModals.errOperationFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      style={{ background: 'rgba(10, 12, 16, 0.52)' }}
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg overflow-hidden rounded-xl border shadow-2xl"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div
          className="flex items-center justify-between border-b px-4 py-3"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <h3 className="text-sm font-semibold" style={{ color: 'var(--askify-text)' }}>
            {modalTitle}
          </h3>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('builtinModals.closeModalAria')}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-muted)',
            }}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form
          onSubmit={handleSubmit}
          className="max-h-[78vh] space-y-3 overflow-y-auto p-4 text-xs"
        >
          {mode !== 'workspace' && (
            <div className="space-y-1">
              <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                {t('builtinModals.fieldWorkspace')}
              </div>
              <select
                value={wsId}
                onChange={(e) => {
                  setWsId(e.target.value)
                  setRoadmapId('')
                  setMilestoneId('')
                }}
                required
                className="w-full rounded-md border px-2.5 py-1.5 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                <option value="">{t('builtinModals.selectWorkspacePlaceholder')}</option>
                {builtinWorkspaces.map((w) => (
                  <option key={w.id} value={w.id}>
                    {w.name} ({w.id})
                  </option>
                ))}
              </select>
            </div>
          )}

          {(mode === 'workspace' || mode === 'roadmap' || mode === 'milestone') && (
            <div className="space-y-1">
              <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                {t('builtinModals.fieldSlugId')}
              </div>
              <input
                type="text"
                required
                value={slugId}
                onChange={(e) => setSlugId(e.target.value)}
                placeholder={
                  mode === 'workspace'
                    ? t('builtinModals.slugPlaceholderWorkspace')
                    : mode === 'roadmap'
                      ? t('builtinModals.slugPlaceholderRoadmap')
                      : t('builtinModals.slugPlaceholderMilestone')
                }
                className="font-mono-tabular w-full rounded-md border px-2.5 py-1.5 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          )}

          {mode === 'milestone' && (
            <div className="space-y-1">
              <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                {t('builtinModals.fieldRoadmap')}
              </div>
              <select
                value={roadmapId}
                onChange={(e) => setRoadmapId(e.target.value)}
                required
                className="w-full rounded-md border px-2.5 py-1.5 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              >
                <option value="">{t('builtinModals.selectRoadmapPlaceholder')}</option>
                {wsRoadmaps.map((rm) => (
                  <option key={rm.id} value={rm.id}>
                    {rm.title} ({rm.id})
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="space-y-1">
            <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
              {mode === 'workspace'
                ? t('builtinModals.fieldDisplayNameOptional')
                : t('builtinModals.fieldTitle')}
            </div>
            <input
              type="text"
              required={mode !== 'workspace'}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={
                mode === 'workspace'
                  ? t('builtinModals.titlePlaceholderWorkspace')
                  : mode === 'roadmap'
                    ? t('builtinModals.titlePlaceholderRoadmap')
                    : mode === 'milestone'
                      ? t('builtinModals.titlePlaceholderMilestone')
                      : t('builtinModals.titlePlaceholderTask')
              }
              className="w-full rounded-md border px-2.5 py-1.5 text-xs"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          {mode === 'roadmap' && (
            <div className="grid grid-cols-2 gap-2.5">
              <div className="space-y-1">
                <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  {t('builtinModals.fieldCheckpointPolicy')}
                </div>
                <select
                  value={policy}
                  onChange={(e) => setPolicy(e.target.value)}
                  className="w-full rounded-md border px-2 py-1.5 text-xs"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {CHECKPOINT_POLICY_OPTIONS.map((opt) => (
                    <option key={opt.value} value={opt.value}>
                      {t(opt.labelKey)}
                    </option>
                  ))}
                </select>
              </div>
              <div className="space-y-1">
                <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  {t('builtinModals.fieldNaming')}
                </div>
                <select
                  value={naming}
                  onChange={(e) => setNaming(e.target.value)}
                  className="w-full rounded-md border px-2 py-1.5 text-xs"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <option value="version">{t('builtinModals.naming.version')}</option>
                  <option value="phase">{t('builtinModals.naming.phase')}</option>
                  <option value="custom">{t('builtinModals.naming.custom')}</option>
                </select>
              </div>
            </div>
          )}

          {mode === 'milestone' && (
            <>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('builtinModals.fieldTargetVersion')}
                  </div>
                  <input
                    type="text"
                    value={targetVersion}
                    onChange={(e) => setTargetVersion(e.target.value)}
                    placeholder="v0.1.0"
                    className="font-mono-tabular w-full rounded-md border px-2 py-1.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('builtinModals.fieldDueDate')}
                  </div>
                  <input
                    type="date"
                    value={dueDate}
                    onChange={(e) => setDueDate(e.target.value)}
                    className="font-mono-tabular w-full rounded-md border px-2 py-1.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  />
                </div>
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('builtinModals.fieldCheckpointOverride')}
                  </div>
                  <select
                    value={checkpoint}
                    onChange={(e) => setCheckpoint(e.target.value)}
                    className="w-full rounded-md border px-2 py-1.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {CHECKPOINT_OVERRIDE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {t(opt.labelKey)}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="space-y-1">
                <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  {t('builtinModals.fieldAcceptanceOptional')}
                </div>
                <input
                  type="text"
                  value={acceptance}
                  onChange={(e) => setAcceptance(e.target.value)}
                  placeholder={t('builtinModals.acceptancePlaceholder')}
                  className="w-full rounded-md border px-2.5 py-1.5 text-xs"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>
            </>
          )}

          {mode === 'task' && (
            <>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('builtinModals.fieldStatus')}
                  </div>
                  <select
                    value={status}
                    onChange={(e) => setStatus(e.target.value)}
                    className="w-full rounded-md border px-2 py-1.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {BUILTIN_STATUS_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {t(opt.labelKey)}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('builtinModals.fieldPriority')}
                  </div>
                  <select
                    value={priority}
                    onChange={(e) => setPriority(e.target.value)}
                    className="w-full rounded-md border px-2 py-1.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {PRIORITY_OPTIONS.map((p) => (
                      <option key={p} value={p}>
                        {p}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    {t('builtinModals.fieldCheckpoint')}
                  </div>
                  <select
                    value={checkpoint}
                    onChange={(e) => setCheckpoint(e.target.value)}
                    className="w-full rounded-md border px-2 py-1.5 text-xs"
                    style={{
                      borderColor: 'var(--askify-control)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {CHECKPOINT_OVERRIDE_OPTIONS.map((opt) => (
                      <option key={opt.value} value={opt.value}>
                        {t(opt.labelKey)}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {wsRoadmaps.length > 0 && (
                <div className="grid grid-cols-2 gap-2">
                  <div className="space-y-1">
                    <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      {t('builtinModals.fieldLinkRoadmapOptional')}
                    </div>
                    <select
                      value={roadmapId}
                      onChange={(e) => {
                        setRoadmapId(e.target.value)
                        setMilestoneId('')
                      }}
                      className="w-full rounded-md border px-2 py-1.5 text-xs"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <option value="">{t('builtinModals.noLinkRoadmap')}</option>
                      {wsRoadmaps.map((rm) => (
                        <option key={rm.id} value={rm.id}>
                          {rm.title} ({rm.id})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="space-y-1">
                    <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      {t('builtinModals.fieldLinkMilestoneOptional')}
                    </div>
                    <select
                      value={milestoneId}
                      onChange={(e) => setMilestoneId(e.target.value)}
                      disabled={!roadmapId}
                      className="w-full rounded-md border px-2 py-1.5 text-xs disabled:opacity-50"
                      style={{
                        borderColor: 'var(--askify-control)',
                        background: 'var(--askify-surface)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      <option value="">{t('builtinModals.noLinkMilestone')}</option>
                      {availableMilestones.map((ms) => (
                        <option key={ms.id} value={ms.id}>
                          {ms.title} ({ms.id})
                        </option>
                      ))}
                    </select>
                  </div>
                </div>
              )}

              <div className="space-y-1">
                <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  {t('builtinModals.fieldLabelsOptional')}
                </div>
                <input
                  type="text"
                  value={labelsRaw}
                  onChange={(e) => setLabelsRaw(e.target.value)}
                  placeholder="backend, api, mvp"
                  className="w-full rounded-md border px-2.5 py-1.5 text-xs"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                />
              </div>
            </>
          )}

          <div className="space-y-1">
            <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
              {t('builtinModals.fieldDescriptionOptional')}
            </div>
            <textarea
              rows={2}
              value={desc}
              onChange={(e) => setDesc(e.target.value)}
              placeholder={t('builtinModals.descriptionPlaceholder')}
              className="w-full rounded-md border px-2.5 py-1.5 text-xs"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            />
          </div>

          {mode === 'task' && (
            <div className="space-y-1">
              <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                {t('builtinModals.fieldInitialPrd')}
              </div>
              <textarea
                rows={4}
                value={prdContent}
                onChange={(e) => setPrdContent(e.target.value)}
                placeholder={t('builtinModals.prdPlaceholder')}
                className="font-mono-tabular w-full rounded-md border px-2.5 py-1.5 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
              />
            </div>
          )}

          {error && (
            <div
              className="rounded-md border px-3 py-2 text-xs"
              style={{
                borderColor: 'var(--askify-negative)',
                background: 'var(--askify-negative-bg)',
                color: 'var(--askify-negative)',
              }}
            >
              {error}
            </div>
          )}

          <div className="flex items-center justify-end gap-2 pt-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-md border px-3 py-1.5 text-xs"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              {t('common.cancel')}
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="rounded-md px-3.5 py-1.5 text-xs font-medium text-white transition-opacity hover:opacity-90 disabled:opacity-50"
              style={{ background: 'var(--askify-accent)' }}
            >
              {submitting ? t('common.saving') : t('common.create')}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}

interface BuiltinTaskDrawerControlsProps {
  task: WorkspaceTaskNode
  activeDocName: string | null
  activeDocContent: string
  onTaskUpdated: (detail: BuiltinTaskDetail) => void
  onTaskDeleted: () => void
  onDocSaved: (docName: string, content: string) => void
  onDocDeleted: (docName: string) => void
}

export function BuiltinTaskDrawerControls({
  task,
  activeDocName,
  activeDocContent,
  onTaskUpdated,
  onTaskDeleted,
  onDocSaved,
  onDocDeleted,
}: BuiltinTaskDrawerControlsProps) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<string | null>(null)
  const [editingDocMode, setEditingDocMode] = useState<'none' | 'edit' | 'new'>('none')
  const [docNameDraft, setDocNameDraft] = useState('')
  const [docContentDraft, setDocContentDraft] = useState('')

  useEffect(() => {
    setEditingDocMode('none')
    setErr(null)
  }, [task.id, activeDocName])

  const patchTask = async (patch: Parameters<typeof updateBuiltinTask>[1]) => {
    setBusy(true)
    setErr(null)
    try {
      const detail = await updateBuiltinTask(task.id, patch)
      onTaskUpdated(detail)
    } catch (e) {
      setErr(e instanceof Error ? e.message : t('builtinModals.errUpdateFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleSaveDoc = async () => {
    const targetName = editingDocMode === 'edit' ? (activeDocName ?? '') : docNameDraft.trim()
    if (!targetName) {
      setErr(t('builtinModals.errDocNameRequired'))
      return
    }
    setBusy(true)
    setErr(null)
    try {
      const saved = await putBuiltinTaskDoc(task.id, targetName, { content: docContentDraft })
      setEditingDocMode('none')
      onDocSaved(saved.path, saved.content)
    } catch (e) {
      setErr(e instanceof Error ? e.message : t('builtinModals.errSaveDocFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleDeleteCurrentDoc = async () => {
    if (!activeDocName) {
      return
    }
    setBusy(true)
    setErr(null)
    try {
      await deleteBuiltinTaskDoc(task.id, activeDocName)
      onDocDeleted(activeDocName)
    } catch (e) {
      setErr(e instanceof Error ? e.message : t('builtinModals.errDeleteDocFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleDeleteTask = async () => {
    setBusy(true)
    setErr(null)
    try {
      await deleteBuiltinTask(task.id)
      onTaskDeleted()
    } catch (e) {
      setErr(e instanceof Error ? e.message : t('builtinModals.errDeleteTaskFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div
      className="shrink-0 space-y-2 border-b px-5 py-2.5 text-xs"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <select
            aria-label={t('builtinModals.ariaSwitchStatus')}
            disabled={busy}
            value={task.status}
            onChange={(e) => void patchTask({ status: e.target.value })}
            className="h-7 rounded-md border px-2 text-xs"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            {BUILTIN_STATUS_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {t(opt.labelKey)}
              </option>
            ))}
          </select>

          <select
            aria-label={t('builtinModals.ariaSwitchPriority')}
            disabled={busy}
            value={task.priority || 'P2'}
            onChange={(e) => void patchTask({ priority: e.target.value })}
            className="font-mono-tabular h-7 rounded-md border px-2 text-xs"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            {PRIORITY_OPTIONS.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>

          <select
            aria-label={t('builtinModals.ariaSwitchCheckpoint')}
            disabled={busy}
            value={task.checkpoint || 'inherit'}
            onChange={(e) => void patchTask({ checkpoint: e.target.value })}
            className="h-7 rounded-md border px-2 text-xs"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            {CHECKPOINT_OVERRIDE_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {t(opt.labelKey)}
              </option>
            ))}
          </select>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setEditingDocMode('new')
              setDocNameDraft('notes.md')
              setDocContentDraft(t('builtinModals.newDocTemplate'))
            }}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            <FilePlus2 className="h-3.5 w-3.5" />
            <span>{t('builtinModals.newDoc')}</span>
          </button>

          {activeDocName && (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                setEditingDocMode('edit')
                setDocNameDraft(activeDocName)
                setDocContentDraft(activeDocContent)
              }}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-text)',
              }}
            >
              <Pencil className="h-3 w-3" />
              <span>{t('builtinModals.editDoc')}</span>
            </button>
          )}

          {activeDocName && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void handleDeleteCurrentDoc()}
              title={t('builtinModals.deleteDocTitle', { name: activeDocName })}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              <Trash2 className="h-3 w-3" />
              <span>{t('builtinModals.deleteDocShort')}</span>
            </button>
          )}

          <button
            type="button"
            disabled={busy}
            onClick={() => void patchTask({ archived: !task.archived })}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            {task.archived ? (
              <ArchiveRestore className="h-3.5 w-3.5" />
            ) : (
              <Archive className="h-3.5 w-3.5" />
            )}
            <span>{task.archived ? t('builtinModals.restore') : t('builtinModals.archive')}</span>
          </button>

          <button
            type="button"
            disabled={busy}
            onClick={() => void handleDeleteTask()}
            title={t('builtinModals.deleteTaskTitle')}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-negative)',
              background: 'var(--askify-negative-bg)',
              color: 'var(--askify-negative)',
            }}
          >
            <Trash2 className="h-3 w-3" />
            <span>{t('common.delete')}</span>
          </button>
        </div>
      </div>

      {editingDocMode !== 'none' && (
        <div
          className="space-y-2 rounded-lg border p-2.5"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <div className="flex items-center justify-between gap-2">
            {editingDocMode === 'new' ? (
              <input
                type="text"
                value={docNameDraft}
                onChange={(e) => setDocNameDraft(e.target.value)}
                placeholder={t('builtinModals.docNamePlaceholder')}
                className="font-mono-tabular flex-1 rounded border px-2 py-1 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              />
            ) : (
              <span
                className="font-mono-tabular text-xs font-medium"
                style={{ color: 'var(--askify-text)' }}
              >
                {t('builtinModals.editingDoc', { name: activeDocName })}
              </span>
            )}
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                onClick={() => setEditingDocMode('none')}
                className="rounded border px-2 py-1 text-xs"
                style={{
                  borderColor: 'var(--askify-control)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                {t('common.cancel')}
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleSaveDoc()}
                className="inline-flex items-center gap-1 rounded px-2.5 py-1 text-xs font-medium text-white disabled:opacity-50"
                style={{ background: 'var(--askify-accent)' }}
              >
                <Check className="h-3 w-3" />
                <span>{t('builtinModals.saveDoc')}</span>
              </button>
            </div>
          </div>
          <textarea
            rows={8}
            value={docContentDraft}
            onChange={(e) => setDocContentDraft(e.target.value)}
            className="font-mono-tabular w-full rounded border p-2 text-xs leading-relaxed"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          />
        </div>
      )}

      {err && (
        <div
          className="rounded border px-2.5 py-1.5 text-xs"
          style={{
            borderColor: 'var(--askify-negative)',
            background: 'var(--askify-negative-bg)',
            color: 'var(--askify-negative)',
          }}
        >
          {err}
        </div>
      )}
    </div>
  )
}
