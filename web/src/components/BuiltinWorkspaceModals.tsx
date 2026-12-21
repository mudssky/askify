import { Archive, ArchiveRestore, Check, FilePlus2, Pencil, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'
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
  { value: 'planning', label: '规划中 (planning)' },
  { value: 'in_progress', label: '进行中 (in_progress)' },
  { value: 'review', label: '待审阅 (review)' },
  { value: 'blocked', label: '阻塞 (blocked)' },
  { value: 'completed', label: '已完成 (completed)' },
  { value: 'cancelled', label: '已取消 (cancelled)' },
] as const

const PRIORITY_OPTIONS = ['P0', 'P1', 'P2', 'P3'] as const

const CHECKPOINT_OVERRIDE_OPTIONS = [
  { value: 'inherit', label: '继承策略 (inherit)' },
  { value: 'required', label: '必须人工验收 (required)' },
  { value: 'skip', label: '跳过验收 (skip)' },
] as const

const CHECKPOINT_POLICY_OPTIONS = [
  { value: 'milestone', label: '按里程碑验收 (milestone · 推荐)' },
  { value: 'task', label: '按单任务验收 (task)' },
  { value: 'release', label: '按大版本/发布验收 (release)' },
  { value: 'manual', label: '仅显式标记时验收 (manual)' },
] as const

export function BuiltinCreateModal({
  mode,
  builtinWorkspaces,
  defaultWorkspaceId,
  roadmaps = [],
  onClose,
  onCreated,
}: BuiltinCreateModalProps) {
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
      ? '新建内置项目（原生可写工作区）'
      : mode === 'roadmap'
        ? '新建内置路线图 (Roadmap)'
        : mode === 'milestone'
          ? '新建里程碑 (Milestone)'
          : '新建内置任务 (Task)'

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
          throw new Error('请先选择目标内置项目')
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
          throw new Error('请先选择目标项目与路线图')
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
          throw new Error('请先创建并选择目标内置项目')
        }
        const labels = labelsRaw
          .split(/[,，]/)
          .map((s) => s.trim())
          .filter(Boolean)
        const docs = prdContent.trim()
          ? [{ path: 'prd.md', title: '需求文档 (PRD)', content: prdContent }]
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
      setError(err instanceof Error ? err.message : '操作失败')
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
            aria-label="关闭弹窗"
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
                所属内置项目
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
                <option value="">请选择内置项目…</option>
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
                Slug ID（小写字母、数字、`-` / `_`）
              </div>
              <input
                type="text"
                required
                value={slugId}
                onChange={(e) => setSlugId(e.target.value)}
                placeholder={
                  mode === 'workspace'
                    ? '例如：my-side-project'
                    : mode === 'roadmap'
                      ? '例如：v1-launch'
                      : '例如：m1-mvp'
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
                所属路线图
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
                <option value="">请选择路线图…</option>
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
              {mode === 'workspace' ? '显示名称（可选，默认同 ID）' : '标题'}
            </div>
            <input
              type="text"
              required={mode !== 'workspace'}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={
                mode === 'workspace'
                  ? '例如：个人效率中台'
                  : mode === 'roadmap'
                    ? '例如：v1.0 核心能力路线图'
                    : mode === 'milestone'
                      ? '例如：M1 最小可用版本'
                      : '例如：实现统一身份鉴权中间件'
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
                  默认检查点策略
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
                      {opt.label}
                    </option>
                  ))}
                </select>
              </div>
              <div className="space-y-1">
                <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  命名维度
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
                  <option value="version">版本号 (version)</option>
                  <option value="phase">阶段 (phase)</option>
                  <option value="custom">自定义 (custom)</option>
                </select>
              </div>
            </div>
          )}

          {mode === 'milestone' && (
            <>
              <div className="grid grid-cols-3 gap-2">
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    目标版本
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
                    目标日期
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
                    检查点覆盖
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
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div className="space-y-1">
                <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                  验收标准（可选）
                </div>
                <input
                  type="text"
                  value={acceptance}
                  onChange={(e) => setAcceptance(e.target.value)}
                  placeholder="例如：核心流程 E2E 通过且线上无 P0 告警"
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
                    状态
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
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="space-y-1">
                  <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                    优先级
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
                    检查点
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
                        {opt.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>

              {wsRoadmaps.length > 0 && (
                <div className="grid grid-cols-2 gap-2">
                  <div className="space-y-1">
                    <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      关联路线图（可选）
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
                      <option value="">不关联路线图</option>
                      {wsRoadmaps.map((rm) => (
                        <option key={rm.id} value={rm.id}>
                          {rm.title} ({rm.id})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="space-y-1">
                    <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
                      关联里程碑（可选）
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
                      <option value="">不关联里程碑</option>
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
                  标签（逗号分隔，可选）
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
              简介（可选）
            </div>
            <textarea
              rows={2}
              value={desc}
              onChange={(e) => setDesc(e.target.value)}
              placeholder="简要说明背景与目标…"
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
                初始 PRD 文档（可选，保存为 prd.md；后续可继续增补 design.md 等多文档）
              </div>
              <textarea
                rows={4}
                value={prdContent}
                onChange={(e) => setPrdContent(e.target.value)}
                placeholder={'# 需求目标\n\n- [ ] 验收项 1'}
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
              取消
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="rounded-md px-3.5 py-1.5 text-xs font-medium text-white transition-opacity hover:opacity-90 disabled:opacity-50"
              style={{ background: 'var(--askify-accent)' }}
            >
              {submitting ? '保存中…' : '创建'}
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
      setErr(e instanceof Error ? e.message : '更新失败')
    } finally {
      setBusy(false)
    }
  }

  const handleSaveDoc = async () => {
    const targetName = editingDocMode === 'edit' ? (activeDocName ?? '') : docNameDraft.trim()
    if (!targetName) {
      setErr('请输入文档名，例如 prd.md 或 design.md')
      return
    }
    setBusy(true)
    setErr(null)
    try {
      const saved = await putBuiltinTaskDoc(task.id, targetName, { content: docContentDraft })
      setEditingDocMode('none')
      onDocSaved(saved.path, saved.content)
    } catch (e) {
      setErr(e instanceof Error ? e.message : '保存文档失败')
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
      setErr(e instanceof Error ? e.message : '删除文档失败')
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
      setErr(e instanceof Error ? e.message : '删除任务失败')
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
            aria-label="切换内置任务状态"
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
                {opt.label}
              </option>
            ))}
          </select>

          <select
            aria-label="切换内置任务优先级"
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
            aria-label="切换内置任务检查点"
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
                {opt.label}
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
              setDocContentDraft('# 文档标题\n\n')
            }}
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-text)',
            }}
          >
            <FilePlus2 className="h-3.5 w-3.5" />
            <span>新建文档</span>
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
              <span>编辑文档</span>
            </button>
          )}

          {activeDocName && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void handleDeleteCurrentDoc()}
              title={`删除文档 ${activeDocName}`}
              className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-surface)',
                color: 'var(--askify-muted)',
              }}
            >
              <Trash2 className="h-3 w-3" />
              <span>删文档</span>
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
            <span>{task.archived ? '恢复' : '归档'}</span>
          </button>

          <button
            type="button"
            disabled={busy}
            onClick={() => void handleDeleteTask()}
            title="删除此内置任务"
            className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-negative)',
              background: 'var(--askify-negative-bg)',
              color: 'var(--askify-negative)',
            }}
          >
            <Trash2 className="h-3 w-3" />
            <span>删除</span>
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
                placeholder="例如：design.md 或 research/notes.md"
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
                编辑 {activeDocName}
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
                取消
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void handleSaveDoc()}
                className="inline-flex items-center gap-1 rounded px-2.5 py-1 text-xs font-medium text-white disabled:opacity-50"
                style={{ background: 'var(--askify-accent)' }}
              >
                <Check className="h-3 w-3" />
                <span>保存文档</span>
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
