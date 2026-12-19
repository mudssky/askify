import { useState } from 'react'
import { Check, CheckCircle2, Copy, RotateCcw, Star, XCircle } from 'lucide-react'
import { buildCopyableDirective } from '../lib/workbench'
import type { Feedback, Item } from '../lib/types'

interface DecisionBarProps {
  item: Item
  winnerId: string
  starredIds: string[]
  eliminatedIds: string[]
  comment: string
  submitting: boolean
  immersive?: boolean
  embed?: boolean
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
  immersive = false,
  embed = false,
  onCommentChange,
  onSubmit,
}: DecisionBarProps) {
  const [copied, setCopied] = useState(false)
  const isTerminal = item.status !== 'pending'
  const winnerCandidate = item.candidates?.find((c) => c.id === winnerId)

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
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1800)
    } catch {
      // clipboard unavailable in insecure context
    }
  }

  if (isTerminal && item.feedback) {
    return (
      <footer
        className={`flex flex-wrap items-center justify-between gap-2 border-t px-4 py-2.5 text-xs ${
          immersive ? 'immersive-hud' : ''
        }`}
        style={{
          borderColor: 'var(--ab-border)',
          background: 'var(--ab-surface)',
        }}
      >
        <div className="flex flex-wrap items-center gap-2">
          <span
            className="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 font-medium"
            style={{
              background:
                item.feedback.decision === 'changes_requested'
                  ? 'var(--ab-negative-bg)'
                  : 'var(--ab-positive-bg)',
              color:
                item.feedback.decision === 'changes_requested'
                  ? 'var(--ab-negative)'
                  : 'var(--ab-positive)',
            }}
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
            {item.feedback.decision}
          </span>
          {item.feedback.answered_by && (
            <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
              by {item.feedback.answered_by}
            </span>
          )}
          {item.feedback.winner && (
            <span className="font-mono-tabular" style={{ color: 'var(--ab-accent)' }}>
              胜出: {item.feedback.winner}
            </span>
          )}
          {item.feedback.comment && (
            <span className="max-w-md truncate" style={{ color: 'var(--ab-text)' }}>
              “{item.feedback.comment}”
            </span>
          )}
        </div>

        <button
          type="button"
          onClick={() => void handleCopy()}
          className="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors"
          style={{
            borderColor: 'var(--ab-control)',
            background: 'var(--ab-surface)',
            color: 'var(--ab-text)',
          }}
        >
          {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
          <span>{copied ? '已复制回执' : '复制指令'}</span>
        </button>
      </footer>
    )
  }

  return (
    <footer
      className={`flex flex-wrap items-center gap-2 border-t px-3 py-2.5 sm:px-4 ${
        immersive ? 'immersive-hud' : ''
      }`}
      style={{
        borderColor: 'var(--ab-border)',
        background: 'var(--ab-surface)',
      }}
    >
      {!embed && (
        <div className="flex items-center gap-1.5 text-xs">
          {winnerCandidate && (
            <span
              className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-medium"
              style={{
                background: 'var(--ab-accent-soft)',
                color: 'var(--ab-accent)',
              }}
            >
              <Check className="h-3 w-3" />
              {winnerCandidate.label}
            </span>
          )}
          {starredIds.length > 0 && (
            <span
              className="font-mono-tabular inline-flex items-center gap-0.5 rounded-full px-2 py-0.5"
              style={{ background: 'var(--ab-raised)', color: 'var(--ab-muted)' }}
            >
              <Star className="h-3 w-3" />
              {starredIds.length}
            </span>
          )}
          {eliminatedIds.length > 0 && (
            <span
              className="font-mono-tabular inline-flex items-center gap-0.5 rounded-full px-2 py-0.5"
              style={{ background: 'var(--ab-raised)', color: 'var(--ab-muted)' }}
            >
              <XCircle className="h-3 w-3" />
              已排除 {eliminatedIds.length}
            </span>
          )}
        </div>
      )}

      <input
        type="text"
        value={comment}
        onChange={(e) => onCommentChange(e.target.value)}
        onKeyDown={(e) => {
          if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
            e.preventDefault()
            void handleAction('approved')
          }
        }}
        placeholder={
          embed
            ? '写下批注或直接拍板…'
            : '写下审阅批注、调整要求或采纳意见（Ctrl/⌘ + Enter 快速通过）…'
        }
        className="h-8 min-w-[140px] flex-1 rounded-md border px-2.5 text-[13px] outline-none"
        style={{
          borderColor: 'var(--ab-control)',
          background: 'var(--ab-surface)',
          color: 'var(--ab-text)',
        }}
      />

      <div className="flex items-center gap-1.5">
        <button
          type="button"
          disabled={submitting}
          onClick={() => void handleAction('changes_requested')}
          className="inline-flex h-8 items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity disabled:opacity-50"
          style={{
            borderColor: 'var(--ab-negative-bg)',
            background: 'var(--ab-negative-bg)',
            color: 'var(--ab-negative)',
          }}
        >
          <RotateCcw className="h-3.5 w-3.5" />
          <span>打回修改</span>
        </button>

        <button
          type="button"
          disabled={submitting}
          onClick={() => void handleAction('approved')}
          className="inline-flex h-8 items-center gap-1 rounded-md px-3 text-xs font-semibold transition-opacity disabled:opacity-50"
          style={{
            background: 'var(--ab-accent)',
            color: 'var(--ab-accent-fg)',
          }}
        >
          <Check className="h-3.5 w-3.5" />
          <span>{winnerCandidate ? '采纳选中并继续' : '通过 / 已阅'}</span>
        </button>
      </div>
    </footer>
  )
}
