import { useCallback, useEffect, useState } from 'react'
import { Check, CheckCircle2, ShieldAlert, Sparkles } from 'lucide-react'
import { matchSubmitShortcut, resolveNumericShortcutIndex } from '../lib/workbench'
import type { Feedback, Item, SubmitShortcut } from '../lib/types'
import { MarkdownView } from './MarkdownView'
import { SessionContextPanel } from './SessionContextPanel'

interface AskCardProps {
  item: Item
  submitting: boolean
  submitShortcut: SubmitShortcut
  onSubmit: (feedback: Feedback) => Promise<void>
  onComposingChange?: (composing: boolean) => void
}

export function AskCard({
  item,
  submitting,
  submitShortcut,
  onSubmit,
  onComposingChange,
}: AskCardProps) {
  const options = item.ask?.options ?? []
  const multiSelect = Boolean(item.ask?.multi_select)
  const allowFreeText = item.ask?.allow_free_text ?? true
  const isTerminal = item.status !== 'pending'

  const [selected, setSelected] = useState<string[]>([])
  const [comment, setComment] = useState('')

  useEffect(() => {
    if (item.feedback) {
      setSelected(item.feedback.selected_options ?? [])
      setComment(item.feedback.comment ?? '')
    } else {
      const rec = options.filter((o) => o.recommended).map((o) => o.key)
      setSelected(multiSelect ? rec : rec.slice(0, 1))
      setComment('')
    }
  }, [item.id, item.feedback, multiSelect])

  useEffect(() => {
    onComposingChange?.(comment.trim().length > 0)
  }, [comment, onComposingChange])

  const toggleOption = useCallback(
    (key: string) => {
      if (isTerminal) {
        return
      }
      if (multiSelect) {
        setSelected((prev) =>
          prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key],
        )
      } else {
        setSelected((prev) => (prev.includes(key) ? [] : [key]))
      }
    },
    [isTerminal, multiSelect],
  )

  // 非输入态下支持按数字键 1..9 快速选中/切换对应选项
  useEffect(() => {
    if (isTerminal || options.length === 0) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) {
        return
      }
      const target = e.target as HTMLElement | null
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return
      }
      const idx = resolveNumericShortcutIndex(e.key, options.length)
      if (idx < 0) {
        return
      }
      e.preventDefault()
      toggleOption(options[idx].key)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [isTerminal, options, toggleOption])

  const canSubmit = !isTerminal && !submitting && (selected.length > 0 || comment.trim().length > 0)

  const handleSubmit = async () => {
    if (!canSubmit) {
      return
    }
    await onSubmit({
      decision: 'answered',
      answered_by: 'human',
      selected_options: selected.length > 0 ? selected : undefined,
      comment: comment.trim() || undefined,
    })
  }

  const handleDismiss = async () => {
    if (isTerminal || submitting) {
      return
    }
    await onSubmit({
      decision: 'dismissed',
      answered_by: 'human',
      comment: comment.trim() || '跳过此问题',
    })
  }

  return (
    <div
      className="flex-1 overflow-y-auto px-4 py-5 sm:px-8"
      style={{ background: 'var(--ab-canvas-well)' }}
    >
      <div className="mx-auto flex max-w-2xl flex-col gap-4">
        <div
          className="rounded-xl border p-5"
          style={{
            background: 'var(--ab-surface)',
            borderColor: 'var(--ab-border)',
          }}
        >
          <div className="mb-3 flex flex-wrap items-center gap-2 text-xs">
            <span
              className="font-mono-tabular rounded-full px-2 py-0.5 font-medium"
              style={{
                background: 'var(--ab-accent-soft)',
                color: 'var(--ab-accent)',
              }}
            >
              ASK · {item.id}
            </span>
            {item.project && (
              <span
                className="font-mono-tabular rounded px-1.5 py-0.5"
                style={{ background: 'var(--ab-raised)', color: 'var(--ab-muted)' }}
              >
                {item.project}
              </span>
            )}
            {item.source && (
              <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                via {item.source}
              </span>
            )}
            {item.require_human && (
              <span
                className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-medium"
                style={{
                  background: 'var(--ab-warning-bg)',
                  color: 'var(--ab-warning)',
                }}
              >
                <ShieldAlert className="h-3 w-3" />
                需真人拍板
              </span>
            )}
          </div>

          <h1 className="text-lg font-semibold leading-snug" style={{ color: 'var(--ab-text)' }}>
            {item.title}
          </h1>

          {item.summary && (
            <div className="mt-2">
              <MarkdownView content={item.summary} />
            </div>
          )}

          {item.escalated && (
            <div
              className="mt-3 rounded-lg border px-3 py-2 text-xs"
              style={{
                background: 'var(--ab-warning-bg)',
                borderColor: 'var(--ab-warning)',
                color: 'var(--ab-warning)',
              }}
            >
              <strong>主 Agent 已升级转人工</strong>
              {item.escalate_note ? `：${item.escalate_note}` : ''}
            </div>
          )}

          {options.length > 0 && (
            <div className="mt-4 space-y-2">
              <div className="flex items-center justify-between text-xs" style={{ color: 'var(--ab-muted)' }}>
                <span>{multiSelect ? '可多选以下方案' : '请选择一个方案'}</span>
                <span className="font-mono-tabular">
                  {options.length} 个选项
                  {!isTerminal && ` · 数字键 1${options.length > 1 ? `–${Math.min(options.length, 9)}` : ''} 快选`}
                </span>
              </div>
              {options.map((opt, idx) => {
                const picked = selected.includes(opt.key)
                const shortcutNum = idx < 9 ? idx + 1 : null
                return (
                  <button
                    key={opt.key}
                    type="button"
                    disabled={isTerminal}
                    onClick={() => toggleOption(opt.key)}
                    title={shortcutNum && !isTerminal ? `快捷键 ${shortcutNum}` : undefined}
                    className="flex w-full items-start gap-3 rounded-lg border px-3.5 py-2.5 text-left transition-colors disabled:cursor-default"
                    style={{
                      background: picked ? 'var(--ab-accent-soft)' : 'var(--ab-surface)',
                      borderColor: picked ? 'var(--ab-accent)' : 'var(--ab-border)',
                    }}
                  >
                    <span
                      className="mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded border text-[0.72rem]"
                      style={{
                        borderRadius: multiSelect ? '4px' : '9999px',
                        borderColor: picked ? 'var(--ab-accent)' : 'var(--ab-control)',
                        background: picked ? 'var(--ab-accent)' : 'transparent',
                        color: 'var(--ab-accent-fg)',
                      }}
                    >
                      {picked && <Check className="h-3 w-3" />}
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium" style={{ color: 'var(--ab-text)' }}>
                          {opt.label}
                        </span>
                        <span
                          className="font-mono-tabular text-[0.79rem]"
                          style={{ color: 'var(--ab-muted)' }}
                        >
                          {opt.key}
                        </span>
                        {opt.recommended && (
                          <span
                            className="inline-flex items-center gap-0.5 rounded-full px-1.5 py-0.5 text-[0.79rem] font-medium"
                            style={{
                              background: 'var(--ab-positive-bg)',
                              color: 'var(--ab-positive)',
                            }}
                          >
                            <Sparkles className="h-2.5 w-2.5" />
                            推荐
                          </span>
                        )}
                      </div>
                      {opt.desc && (
                        <p className="mt-0.5 text-xs leading-relaxed" style={{ color: 'var(--ab-muted)' }}>
                          {opt.desc}
                        </p>
                      )}
                    </div>
                    {shortcutNum !== null && (
                      <kbd
                        className="font-mono-tabular mt-0.5 flex h-5 min-w-5 shrink-0 items-center justify-center rounded border px-1 text-[0.75rem] font-medium"
                        style={{
                          borderColor: picked ? 'var(--ab-accent)' : 'var(--ab-control)',
                          background: picked ? 'var(--ab-surface)' : 'var(--ab-raised)',
                          color: picked ? 'var(--ab-accent)' : 'var(--ab-muted)',
                        }}
                      >
                        {shortcutNum}
                      </kbd>
                    )}
                  </button>
                )
              })}
            </div>
          )}

          {allowFreeText && (
            <div className="mt-4">
              <label
                htmlFor="ask-free-text"
                className="mb-1.5 block text-xs font-medium"
                style={{ color: 'var(--ab-muted)' }}
              >
                {options.length > 0 ? '补充说明或自定义答复（可选）' : '回复给 Agent 的内容'}
              </label>
              <textarea
                id="ask-free-text"
                rows={3}
                disabled={isTerminal}
                value={comment}
                onChange={(e) => setComment(e.target.value)}
                onKeyDown={(e) => {
                  const action = matchSubmitShortcut(
                    {
                      key: e.key,
                      ctrlKey: e.ctrlKey,
                      metaKey: e.metaKey,
                      shiftKey: e.shiftKey,
                      altKey: e.altKey,
                      isComposing: e.nativeEvent.isComposing,
                    },
                    submitShortcut,
                  )
                  if (action === 'approve') {
                    e.preventDefault()
                    void handleSubmit()
                  }
                }}
                placeholder={
                  submitShortcut === 'enter'
                    ? '输入具体决策、限制条件或下一步指令（Enter 提交 · Shift+Enter 换行）…'
                    : '输入具体决策、限制条件或下一步指令（Enter 换行 · Ctrl/⌘ + Enter 提交）…'
                }
                className="w-full resize-y rounded-lg border px-3 py-2 text-[0.96rem] outline-none"
                style={{
                  background: isTerminal ? 'var(--ab-raised)' : 'var(--ab-surface)',
                  borderColor: 'var(--ab-control)',
                  color: 'var(--ab-text)',
                }}
              />
            </div>
          )}

          {isTerminal && item.feedback ? (
            <div
              className="mt-4 flex items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5 text-xs"
              style={{
                background: 'var(--ab-positive-bg)',
                borderColor: 'var(--ab-border)',
                color: 'var(--ab-positive)',
              }}
            >
              <span className="inline-flex items-center gap-1.5 font-medium">
                <CheckCircle2 className="h-4 w-4" />
                已完成回执：{item.feedback.decision}
                {item.feedback.answered_by ? `（${item.feedback.answered_by}）` : ''}
              </span>
              {item.feedback.decided_at && (
                <span className="font-mono-tabular">
                  {item.feedback.decided_at.replace('T', ' ').slice(0, 19)}
                </span>
              )}
            </div>
          ) : (
            <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
              <button
                type="button"
                disabled={submitting}
                onClick={() => void handleDismiss()}
                className="rounded-md border px-3 py-1.5 text-xs font-medium transition-colors"
                style={{
                  borderColor: 'var(--ab-control)',
                  background: 'var(--ab-surface)',
                  color: 'var(--ab-muted)',
                }}
              >
                跳过 / 忽略
              </button>
              <button
                type="button"
                disabled={!canSubmit}
                onClick={() => void handleSubmit()}
                className="rounded-md px-4 py-1.5 text-xs font-semibold transition-opacity disabled:opacity-45"
                style={{
                  background: 'var(--ab-accent)',
                  color: 'var(--ab-accent-fg)',
                }}
              >
                {submitting ? '提交中…' : '提交回复并唤醒 Agent'}
              </button>
            </div>
          )}
        </div>

        <SessionContextPanel session={item.session} defaultOpen={true} />
      </div>
    </div>
  )
}
