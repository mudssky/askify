import { Check, ExternalLink, Link2, Unlink, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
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
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  const label = formatTaskRefLabel(taskRef)
  const hasRef = Boolean(label)

  useEffect(() => {
    if (!editing) {
      return
    }
    const timer = window.setTimeout(() => {
      inputRef.current?.focus()
      inputRef.current?.select()
    }, 20)
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) {
        e.preventDefault()
        setEditing(false)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [editing, busy])

  const startEdit = () => {
    setDraft(taskRef?.task_id || taskRef?.external_ref || taskRef?.url || '')
    setErrorMsg(null)
    setEditing(true)
  }

  const handleSave = async () => {
    if (!onSaveTaskRef || busy) {
      return
    }
    const trimmed = draft.trim()
    setBusy(true)
    setErrorMsg(null)
    try {
      await onSaveTaskRef(trimmed || null)
      setEditing(false)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const handleUnbind = async () => {
    if (!onSaveTaskRef || busy) {
      return
    }
    setBusy(true)
    setErrorMsg(null)
    try {
      await onSaveTaskRef(null)
      setEditing(false)
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const modal =
    editing && typeof document !== 'undefined'
      ? createPortal(
          <div
            className="fixed inset-0 z-[70] flex items-center justify-center bg-black/45 p-4 backdrop-blur-[1.5px]"
            role="dialog"
            aria-modal="true"
            aria-label={hasRef ? t('taskLinks.changeTask') : t('taskLinks.bindTask')}
          >
            <div
              className="w-full max-w-md overflow-hidden rounded-2xl border shadow-2xl"
              style={{
                background: 'var(--askify-surface)',
                borderColor: 'var(--askify-border)',
                color: 'var(--askify-text)',
              }}
            >
              {/* 弹窗头部（不走遮罩点击关闭，避免输入中途误触丢失草稿） */}
              <div
                className="flex items-center justify-between border-b px-4 py-3"
                style={{
                  borderColor: 'var(--askify-rule)',
                  background: 'var(--askify-raised)',
                }}
              >
                <div className="flex items-center gap-2 text-sm font-semibold">
                  <Link2 className="h-4 w-4 shrink-0" style={{ color: 'var(--askify-accent)' }} />
                  <span>{hasRef ? t('taskLinks.changeTask') : t('taskLinks.bindTask')}</span>
                </div>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setEditing(false)}
                  aria-label={t('taskLinks.cancel')}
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

              {/* 弹窗内容区 */}
              <div className="space-y-3 p-4">
                {hasRef && (
                  <div
                    className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                    }}
                  >
                    <span
                      className="font-mono-tabular min-w-0 truncate font-medium"
                      style={{ color: 'var(--askify-accent)' }}
                      title={label}
                    >
                      {label}
                    </span>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleUnbind()}
                      className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border px-2 py-1 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                      style={{
                        borderColor: 'var(--askify-negative)',
                        background: 'var(--askify-negative-bg)',
                        color: 'var(--askify-negative)',
                      }}
                    >
                      <Unlink className="h-3 w-3 shrink-0" />
                      <span>{t('taskLinks.unbindTask')}</span>
                    </button>
                  </div>
                )}

                <input
                  ref={inputRef}
                  type="text"
                  value={draft}
                  disabled={busy}
                  onChange={(e) => setDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      void handleSave()
                    }
                  }}
                  placeholder={t('taskLinks.bindPlaceholder')}
                  className="font-mono-tabular w-full rounded-lg border px-3 py-2 text-xs outline-none transition-colors focus:ring-2"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-raised)',
                    color: 'var(--askify-text)',
                  }}
                />

                {errorMsg && (
                  <div
                    className="rounded-lg border px-3 py-2 text-xs"
                    style={{
                      borderColor: 'var(--askify-negative)',
                      background: 'var(--askify-negative-bg)',
                      color: 'var(--askify-negative)',
                    }}
                  >
                    {errorMsg}
                  </div>
                )}
              </div>

              {/* 弹窗底部操作栏 */}
              <div
                className="flex items-center justify-end gap-2 border-t px-4 py-3"
                style={{
                  borderColor: 'var(--askify-rule)',
                  background: 'var(--askify-raised)',
                }}
              >
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setEditing(false)}
                  className="inline-flex h-8 items-center rounded-lg border px-3 text-xs font-medium transition-opacity hover:opacity-85 disabled:opacity-50"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {t('taskLinks.cancel')}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleSave()}
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg px-3.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-50"
                  style={{
                    background: 'var(--askify-accent)',
                    color: 'var(--askify-accent-fg)',
                  }}
                >
                  <Check className="h-3.5 w-3.5 shrink-0" />
                  <span>{t('taskLinks.saveBind')}</span>
                </button>
              </div>
            </div>
          </div>,
          document.body,
        )
      : null

  return (
    <>
      <div className="inline-flex min-w-0 shrink-0 items-center gap-1 whitespace-nowrap">
        {hasRef && taskRef && (
          <button
            type="button"
            onClick={() => onJumpToTask?.(taskRef)}
            title={t('taskLinks.jumpToTask')}
            className={`font-mono-tabular inline-flex max-w-[260px] shrink-0 items-center gap-1 whitespace-nowrap rounded-full border transition-opacity hover:opacity-85 ${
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
            className={`inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-full border transition-opacity hover:opacity-85 ${
              compact ? 'px-2 py-0.5 text-[0.72rem]' : 'px-2.5 py-0.5 text-xs'
            }`}
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-muted)',
            }}
          >
            <Link2 className="h-3 w-3 shrink-0" />
            <span>{hasRef ? t('taskLinks.changeTask') : t('taskLinks.bindTask')}</span>
          </button>
        )}
      </div>
      {modal}
    </>
  )
}
