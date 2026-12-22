import { Check, CheckCircle2, Copy, RotateCcw, Star, XCircle } from 'lucide-react'
import { type RefObject, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { copyToClipboard } from '../lib/clipboard'
import type { Feedback, Item, SubmitShortcut } from '../lib/types'
import { buildCopyableDirective, matchSubmitShortcut } from '../lib/workbench'

interface DecisionBarProps {
  item: Item
  winnerId: string
  starredIds: string[]
  eliminatedIds: string[]
  comment: string
  submitting: boolean
  submitShortcut: SubmitShortcut
  immersive?: boolean
  embed?: boolean
  inputRef?: RefObject<HTMLTextAreaElement | null>
  onCommentChange: (value: string) => void
  onSubmit: (feedback: Feedback) => Promise<void>
}

export function DecisionBar({
  item,
  winnerId,
  starredIds,
  eliminatedIds,
  comment,
  submitting,
  submitShortcut,
  immersive = false,
  embed = false,
  inputRef,
  onCommentChange,
  onSubmit,
}: DecisionBarProps) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const localRef = useRef<HTMLTextAreaElement | null>(null)
  const textareaRef = inputRef ?? localRef
  const isTerminal = item.status !== 'pending'
  const winnerCandidate = item.candidates?.find((c) => c.id === winnerId)

  // 根据输入内容自动调整多行输入框高度（默认 1 行紧凑，溢出或换行平滑增高至 120px 后内部滚动）
  useEffect(() => {
    void comment
    void item.id
    const el = textareaRef.current
    if (!el) {
      return
    }
    el.style.height = 'auto'
    const nextHeight = Math.min(120, Math.max(34, el.scrollHeight))
    el.style.height = `${nextHeight}px`
  }, [comment, item.id, textareaRef])

  const handleAction = async (decision: 'approved' | 'changes_requested' | 'dismissed') => {
    if (isTerminal || submitting) {
      return
    }
    await onSubmit({
      decision,
      answered_by: 'human',
      winner: winnerId || undefined,
      starred: starredIds.length > 0 ? starredIds : undefined,
      eliminated: eliminatedIds.length > 0 ? eliminatedIds : undefined,
      comment: comment.trim() || undefined,
    })
  }

  const handleCopy = async () => {
    const text = buildCopyableDirective(item)
    const ok = await copyToClipboard(text, t('decisionBar.copiedDirectiveToast'))
    if (ok) {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    }
  }

  if (isTerminal && item.feedback) {
    return (
      <footer
        className={`flex flex-wrap items-center justify-between gap-2 border-t px-4 py-2.5 text-xs ${
          immersive ? 'immersive-hud' : ''
        }`}
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-surface)',
        }}
      >
        <div className="flex flex-wrap items-center gap-2">
          <span
            className="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 font-medium"
            style={{
              background:
                item.feedback.decision === 'changes_requested'
                  ? 'var(--askify-negative-bg)'
                  : 'var(--askify-positive-bg)',
              color:
                item.feedback.decision === 'changes_requested'
                  ? 'var(--askify-negative)'
                  : 'var(--askify-positive)',
            }}
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
            {item.feedback.decision}
          </span>
          {item.feedback.answered_by && (
            <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
              by {item.feedback.answered_by}
            </span>
          )}
          {item.feedback.winner && (
            <span className="font-mono-tabular" style={{ color: 'var(--askify-accent)' }}>
              {t('decisionBar.winner', { winner: item.feedback.winner })}
            </span>
          )}
          {item.feedback.comment && (
            <span className="max-w-md truncate" style={{ color: 'var(--askify-text)' }}>
              “{item.feedback.comment}”
            </span>
          )}
          {item.feedback.data && Object.keys(item.feedback.data).length > 0 && (
            <span
              className="font-mono-tabular rounded border px-2 py-0.5 text-[0.75rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-accent)',
              }}
              title={JSON.stringify(item.feedback.data, null, 2)}
            >
              {t('decisionBar.structuredDataBadge', {
                count: Object.keys(item.feedback.data).length,
              })}
            </span>
          )}
        </div>

        <button
          type="button"
          onClick={() => void handleCopy()}
          className="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors"
          style={{
            borderColor: copied ? 'var(--askify-positive)' : 'var(--askify-control)',
            background: copied ? 'var(--askify-positive-bg)' : 'var(--askify-surface)',
            color: copied ? 'var(--askify-positive)' : 'var(--askify-text)',
          }}
        >
          {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
          <span>{copied ? t('decisionBar.copiedReceipt') : t('decisionBar.copyDirective')}</span>
        </button>
      </footer>
    )
  }

  const approveHint = submitShortcut === 'enter' ? '↵' : 'Ctrl+↵'
  const placeholderText = embed
    ? t('decisionBar.placeholderEmbed')
    : submitShortcut === 'enter'
      ? t('decisionBar.placeholderEnter')
      : t('decisionBar.placeholderCtrlEnter')

  return (
    <footer
      className={`flex flex-wrap items-end gap-2 border-t px-3 py-2.5 sm:px-4 ${
        immersive ? 'immersive-hud' : ''
      }`}
      style={{
        borderColor: 'var(--askify-border)',
        background: 'var(--askify-surface)',
      }}
    >
      {!embed && (winnerCandidate || starredIds.length > 0 || eliminatedIds.length > 0) && (
        <div className="flex items-center gap-1.5 self-center text-xs">
          {winnerCandidate && (
            <span
              className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-medium"
              style={{
                background: 'var(--askify-accent-soft)',
                color: 'var(--askify-accent)',
              }}
            >
              <Check className="h-3 w-3" />
              {winnerCandidate.label}
            </span>
          )}
          {starredIds.length > 0 && (
            <span
              className="font-mono-tabular inline-flex items-center gap-0.5 rounded-full px-2 py-0.5"
              style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
            >
              <Star className="h-3 w-3" />
              {starredIds.length}
            </span>
          )}
          {eliminatedIds.length > 0 && (
            <span
              className="font-mono-tabular inline-flex items-center gap-0.5 rounded-full px-2 py-0.5"
              style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
            >
              <XCircle className="h-3 w-3" />
              {t('decisionBar.eliminatedCount', { count: eliminatedIds.length })}
            </span>
          )}
        </div>
      )}

      <textarea
        ref={textareaRef}
        rows={1}
        value={comment}
        onChange={(e) => onCommentChange(e.target.value)}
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
            void handleAction('approved')
          } else if (action === 'reject') {
            e.preventDefault()
            void handleAction('changes_requested')
          }
        }}
        placeholder={placeholderText}
        className="max-h-[120px] min-h-[34px] min-w-[160px] flex-1 resize-none overflow-y-auto rounded-md border px-2.5 py-1.5 text-[0.93rem] leading-[1.45] outline-none"
        style={{
          borderColor: 'var(--askify-control)',
          background: 'var(--askify-surface)',
          color: 'var(--askify-text)',
        }}
      />

      <div className="flex items-center gap-1.5">
        <button
          type="button"
          disabled={submitting}
          onClick={() => void handleAction('changes_requested')}
          title={t('decisionBar.requestChangesTitle')}
          className="inline-flex h-[34px] items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity disabled:opacity-50"
          style={{
            borderColor: 'var(--askify-negative-bg)',
            background: 'var(--askify-negative-bg)',
            color: 'var(--askify-negative)',
          }}
        >
          <RotateCcw className="h-3.5 w-3.5" />
          <span>{t('decisionBar.requestChanges')}</span>
        </button>

        <button
          type="button"
          disabled={submitting}
          onClick={() => void handleAction('approved')}
          title={t('decisionBar.approveTitle', { hint: approveHint })}
          className="inline-flex h-[34px] items-center gap-1.5 rounded-md px-3 text-xs font-semibold transition-opacity disabled:opacity-50"
          style={{
            background: 'var(--askify-accent)',
            color: 'var(--askify-accent-fg)',
          }}
        >
          <Check className="h-3.5 w-3.5" />
          <span>
            {winnerCandidate ? t('decisionBar.adoptAndContinue') : t('decisionBar.approve')}
          </span>
          <kbd
            className="font-mono-tabular hidden rounded px-1 py-0 text-[0.72rem] opacity-85 sm:inline"
            style={{ background: 'rgba(255,255,255,0.18)' }}
          >
            {approveHint}
          </kbd>
        </button>
      </div>
    </footer>
  )
}
