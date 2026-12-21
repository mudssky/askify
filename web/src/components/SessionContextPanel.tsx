import { useState } from 'react'
import { ChevronDown, ChevronRight, MessageSquareText, Terminal } from 'lucide-react'
import type { SessionContext } from '../lib/types'

interface SessionContextPanelProps {
  session?: SessionContext
  defaultOpen?: boolean
}

export function SessionContextPanel({
  session,
  defaultOpen = false,
}: SessionContextPanelProps) {
  const [open, setOpen] = useState(defaultOpen)

  if (!session || !session.turns || session.turns.length === 0) {
    return null
  }

  return (
    <section
      className="rounded-lg border"
      style={{
        background: 'var(--ab-raised)',
        borderColor: 'var(--ab-border)',
      }}
    >
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs transition-colors hover:opacity-90"
        style={{ color: 'var(--ab-text)' }}
      >
        <span className="flex items-center gap-2 font-medium">
          {open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
          <MessageSquareText className="h-3.5 w-3.5" style={{ color: 'var(--ab-accent)' }} />
          <span>Agent 会话上下文</span>
          <span
            className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.79rem]"
            style={{
              background: 'var(--ab-surface)',
              color: 'var(--ab-muted)',
              border: '1px solid var(--ab-border)',
            }}
          >
            {session.agent} · 最近 {session.turns.length} 轮
          </span>
        </span>
        {session.matched_by && (
          <span className="font-mono-tabular hidden text-[0.79rem] sm:inline" style={{ color: 'var(--ab-muted)' }}>
            {session.matched_by}
          </span>
        )}
      </button>

      {open && (
        <div
          className="space-y-2 border-t px-3 py-2.5 text-xs"
          style={{ borderColor: 'var(--ab-border)' }}
        >
          {(session.cwd || session.session_id) && (
            <div
              className="font-mono-tabular flex flex-wrap items-center gap-3 text-[0.79rem]"
              style={{ color: 'var(--ab-muted)' }}
            >
              {session.session_id && (
                <span className="inline-flex items-center gap-1">
                  <Terminal className="h-3 w-3" />
                  {session.session_id.slice(0, 18)}
                </span>
              )}
              {session.cwd && <span className="truncate">{session.cwd}</span>}
            </div>
          )}

          <div className="max-h-72 space-y-2 overflow-y-auto pr-1">
            {session.turns.map((turn, idx) => {
              const isUser = turn.role === 'user'
              return (
                <div
                  key={`${idx}-${turn.role}`}
                  className="rounded-md border px-2.5 py-2"
                  style={{
                    background: isUser ? 'var(--ab-surface)' : 'var(--ab-ground)',
                    borderColor: 'var(--ab-border)',
                  }}
                >
                  <div className="mb-1 flex items-center justify-between text-[0.79rem]">
                    <span
                      className="font-mono-tabular font-medium"
                      style={{ color: isUser ? 'var(--ab-accent)' : 'var(--ab-muted)' }}
                    >
                      {isUser ? 'user' : turn.role}
                    </span>
                    {turn.timestamp && (
                      <span className="font-mono-tabular" style={{ color: 'var(--ab-muted)' }}>
                        {turn.timestamp.replace('T', ' ').slice(0, 19)}
                      </span>
                    )}
                  </div>
                  <p
                    className="whitespace-pre-wrap break-words text-[0.89rem] leading-relaxed"
                    style={{ color: 'var(--ab-text)' }}
                  >
                    {turn.text}
                  </p>
                </div>
              )
            })}
          </div>
        </div>
      )}
    </section>
  )
}
