import { useEffect, useRef, useState, type RefObject } from 'react'
import { Check, CheckCircle2, Copy, Keyboard, RotateCcw, Star, XCircle } from 'lucide-react'
import { copyToClipboard } from '../lib/clipboard'
import { buildCopyableDirective, matchSubmitShortcut } from '../lib/workbench'
import type { Feedback, Item, SubmitShortcut } from '../lib/types'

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
  onSubmitShortcutChange: (next: SubmitShortcut) => void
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
  onSubmitShortcutChange,
  onSubmit,
}: DecisionBarProps) {
  const [copied, setCopied] = useState(false)
  const localRef = useRef<HTMLTextAreaElement | null>(null)
  const textareaRef = inputRef ?? localRef
  const isTerminal = item.status !== 'pending'
  const winnerCandidate = item.candidates?.find((c) => c.id === winnerId)

  // 根据输入内容自动调整多行输入框高度（默认 1 行紧凑，溢出或换行平滑增高至 120px 后内部滚动）
  useEffect(() => {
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
    const ok = await copyToClipboard(text, '已复制结构化回执指令到剪贴板')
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
            borderColor: copied ? 'var(--ab-positive)' : 'var(--ab-control)',
            background: copied ? 'var(--ab-positive-bg)' : 'var(--ab-surface)',
            color: copied ? 'var(--ab-positive)' : 'var(--ab-text)',
          }}
        >
          {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
          <span>{copied ? '已复制回执' : '复制指令'}</span>
        </button>
      </footer>
    )
  }

  const approveHint = submitShortcut === 'enter' ? '↵' : 'Ctrl+↵'
  const placeholderText = embed
    ? '写下批注或直接拍板…'
    : submitShortcut === 'enter'
      ? '写下审阅批注（Enter 通过 · Shift+Enter 换行 · Ctrl+Shift+Enter 打回）…'
      : '写下审阅批注（Enter 换行 · Ctrl/⌘+Enter 通过 · Ctrl/⌘+Shift+Enter 打回）…'

  return (
    <footer
      className={`flex flex-wrap items-end gap-2 border-t px-3 py-2.5 sm:px-4 ${
        immersive ? 'immersive-hud' : ''
      }`}
      style={{
        borderColor: 'var(--ab-border)',
        background: 'var(--ab-surface)',
      }}
    >
      {!embed && (winnerCandidate || starredIds.length > 0 || eliminatedIds.length > 0) && (
        <div className="flex items-center gap-1.5 self-center text-xs">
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
        className="max-h-[120px] min-h-[34px] min-w-[160px] flex-1 resize-none overflow-y-auto rounded-md border px-2.5 py-1.5 text-[13px] leading-[1.45] outline-none"
        style={{
          borderColor: 'var(--ab-control)',
          background: 'var(--ab-surface)',
          color: 'var(--ab-text)',
        }}
      />

      <div className="flex items-center gap-1.5">
        {!embed && (
          <button
            type="button"
            onClick={() =>
              onSubmitShortcutChange(submitShortcut === 'ctrl_enter' ? 'enter' : 'ctrl_enter')
            }
            title="点击切换输入框提交快捷键（Ctrl+Enter 防误触 / Enter 极速提交）"
            className="font-mono-tabular hidden h-[34px] items-center gap-1 rounded-md border px-2 text-[11px] transition-colors sm:inline-flex"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-raised)',
              color: 'var(--ab-muted)',
            }}
          >
            <Keyboard className="h-3 w-3" />
            <span>{submitShortcut === 'enter' ? '↵ 提交' : 'Ctrl+↵'}</span>
          </button>
        )}

        <button
          type="button"
          disabled={submitting}
          onClick={() => void handleAction('changes_requested')}
          title="打回修改（输入框内按 Ctrl/⌘ + Shift + Enter）"
          className="inline-flex h-[34px] items-center gap-1 rounded-md border px-2.5 text-xs font-medium transition-opacity disabled:opacity-50"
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
          title={`通过 / 采纳（快捷键 ${approveHint}，非输入态按 A）`}
          className="inline-flex h-[34px] items-center gap-1.5 rounded-md px-3 text-xs font-semibold transition-opacity disabled:opacity-50"
          style={{
            background: 'var(--ab-accent)',
            color: 'var(--ab-accent-fg)',
          }}
        >
          <Check className="h-3.5 w-3.5" />
          <span>{winnerCandidate ? '采纳并继续' : '通过'}</span>
          <kbd
            className="font-mono-tabular hidden rounded px-1 py-0 text-[10px] opacity-85 sm:inline"
            style={{ background: 'rgba(255,255,255,0.18)' }}
          >
            {approveHint}
          </kbd>
        </button>
      </div>
    </footer>
  )
}
