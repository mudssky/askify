import { Check, ExternalLink, Link2, Unlink, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { TaskRef } from '../lib/types'

interface TaskRefBadgeProps {
  taskRef?: TaskRef | null
  editable?: boolean
  compact?: boolean
  onJumpToTask?: (ref: TaskRef) => void
  onSaveTaskRef?: (rawInput: string | null) => Promise<void>
}

export function formatTaskRefLabel(ref?: TaskRef | null): string {
  if (!ref) {
    return ''
  }
  const idPart = ref.task_id || ref.external_ref || ref.url || ''
  if (!idPart) {
    return ''
  }
  if (ref.title && ref.title !== idPart) {
    const shortTitle = ref.title.length > 26 ? `${ref.title.slice(0, 26)}…` : ref.title
    return `${idPart} · ${shortTitle}`
  }
  return idPart
}

export function TaskRefBadge({
  taskRef,
  editable = false,
  compact = false,
  onJumpToTask,
  onSaveTaskRef,
}: TaskRefBadgeProps) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState('')
  const [busy, setBusy] = useState(false)

  const label = formatTaskRefLabel(taskRef)
  const hasRef = Boolean(label)

  const startEdit = () => {
    setDraft(taskRef?.task_id || taskRef?.external_ref || taskRef?.url || '')
    setEditing(true)
  }

  const handleSave = async () => {
    if (!onSaveTaskRef) {
      return
    }
    const trimmed = draft.trim()
    setBusy(true)
    try {
      await onSaveTaskRef(trimmed || null)
      setEditing(false)
    } finally {
      setBusy(false)
    }
  }

  const handleUnbind = async () => {
    if (!onSaveTaskRef) {
      return
    }
    setBusy(true)
    try {
      await onSaveTaskRef(null)
      setEditing(false)
    } finally {
      setBusy(false)
    }
  }

  if (editing) {
    return (
      <div
        className="inline-flex flex-wrap items-center gap-1 rounded-md border px-1.5 py-1 text-xs"
        style={{ borderColor: 'var(--askify-accent)', background: 'var(--askify-surface)' }}
      >
        <input
          type="text"
          value={draft}
          disabled={busy}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              void handleSave()
            } else if (e.key === 'Escape') {
              setEditing(false)
            }
          }}
          placeholder={t('taskLinks.bindPlaceholder')}
          className="font-mono-tabular w-56 rounded border px-2 py-0.5 text-xs outline-none"
          style={{
            borderColor: 'var(--askify-control)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-text)',
          }}
        />
        <button
          type="button"
          disabled={busy}
          onClick={() => void handleSave()}
          className="inline-flex h-6 items-center gap-1 rounded px-2 text-xs font-medium text-white disabled:opacity-50"
          style={{ background: 'var(--askify-accent)' }}
        >
          <Check className="h-3 w-3" />
          <span>{t('taskLinks.saveBind')}</span>
        </button>
        {hasRef && (
          <button
            type="button"
            disabled={busy}
            onClick={() => void handleUnbind()}
            title={t('taskLinks.unbindTask')}
            className="inline-flex h-6 items-center gap-1 rounded border px-1.5 text-xs disabled:opacity-50"
            style={{
              borderColor: 'var(--askify-negative)',
              background: 'var(--askify-negative-bg)',
              color: 'var(--askify-negative)',
            }}
          >
            <Unlink className="h-3 w-3" />
            <span>{t('taskLinks.unbindTask')}</span>
          </button>
        )}
        <button
          type="button"
          disabled={busy}
          onClick={() => setEditing(false)}
          aria-label={t('taskLinks.cancel')}
          className="inline-flex h-6 w-6 items-center justify-center rounded border"
          style={{
            borderColor: 'var(--askify-control)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-muted)',
          }}
        >
          <X className="h-3 w-3" />
        </button>
      </div>
    )
  }

  return (
    <div className="inline-flex flex-wrap items-center gap-1">
      {hasRef && taskRef && (
        <button
          type="button"
          onClick={() => onJumpToTask?.(taskRef)}
          title={t('taskLinks.jumpToTask')}
          className={`font-mono-tabular inline-flex max-w-[300px] items-center gap-1 rounded-full border transition-opacity hover:opacity-85 ${
            compact ? 'px-2 py-0.5 text-[0.72rem]' : 'px-2.5 py-0.5 text-xs'
          }`}
          style={{
            borderColor: 'var(--askify-accent)',
            background: 'var(--askify-accent-soft)',
            color: 'var(--askify-accent)',
          }}
        >
          <Link2 className="h-3 w-3 shrink-0" />
          <span className="truncate">{label}</span>
          {taskRef.url && !taskRef.workspace_id && (
            <ExternalLink className="h-2.5 w-2.5 shrink-0" />
          )}
        </button>
      )}
      {editable && onSaveTaskRef && (
        <button
          type="button"
          onClick={startEdit}
          className={`inline-flex items-center gap-1 rounded-full border transition-opacity hover:opacity-85 ${
            compact ? 'px-2 py-0.5 text-[0.72rem]' : 'px-2 py-0.5 text-xs'
          }`}
          style={{
            borderColor: 'var(--askify-control)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-muted)',
          }}
        >
          <Link2 className="h-3 w-3" />
          <span>{hasRef ? t('taskLinks.changeTask') : t('taskLinks.bindTask')}</span>
        </button>
      )}
    </div>
  )
}
