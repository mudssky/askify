import { ChevronDown, ChevronRight, MessageSquareText, Terminal } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { SessionContext } from '../lib/types'
import { MarkdownView } from './MarkdownView'

interface SessionContextPanelProps {
  session?: SessionContext
  defaultOpen?: boolean
  /** 嵌入右侧大面板 Tab 时无需外层折叠栏，直接占满可用高度 */
  embedded?: boolean
}

function formatTurnTime(raw?: string): { short: string; full: string } | null {
  if (!raw) {
    return null
  }
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) {
    return { short: raw.replace('T', ' ').slice(0, 16), full: raw }
  }
  const now = new Date()
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate()
  const pad = (n: number) => String(n).padStart(2, '0')
  const hhmm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  const full = `${d.getFullYear()}-${md} ${hhmm}:${pad(d.getSeconds())}`
  return {
    short: sameDay ? hhmm : `${md} ${hhmm}`,
    full,
  }
}

export function SessionContextPanel({
  session,
  defaultOpen = false,
  embedded = false,
}: SessionContextPanelProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(defaultOpen)

  if (!session?.turns || session.turns.length === 0) {
    return null
  }

  const turnsBody = (
    <div
      className={
        embedded
          ? 'flex flex-1 flex-col gap-3 overflow-hidden p-4'
          : 'space-y-2.5 border-t px-3.5 py-3 text-xs'
      }
      style={embedded ? undefined : { borderColor: 'var(--askify-border)' }}
    >
      {(session.cwd || session.session_id || session.matched_by) && (
        <div
          className="font-mono-tabular flex flex-wrap items-center gap-x-3 gap-y-1 text-[0.75rem]"
          style={{ color: 'var(--askify-muted)' }}
          title={
            session.matched_by
              ? t('sessionContext.matchedBy', { source: session.matched_by })
              : undefined
          }
        >
          {session.session_id && (
            <span className="inline-flex shrink-0 items-center gap-1">
              <Terminal className="h-3 w-3" />
              {session.session_id.slice(0, 14)}
            </span>
          )}
          {session.cwd && <span className="min-w-0 truncate">{session.cwd}</span>}
        </div>
      )}

      <div
        className={
          embedded
            ? 'flex-1 space-y-3 overflow-y-auto pr-1'
            : 'max-h-[420px] space-y-2.5 overflow-y-auto pr-1'
        }
      >
        {session.turns.map((turn) => {
          const isUser = turn.role === 'user'
          const timeInfo = formatTurnTime(turn.timestamp)
          return (
            <div
              key={`${turn.role}-${turn.timestamp ?? ''}-${turn.text.slice(0, 32)}`}
              className="rounded-lg border px-3 py-2.5"
              style={{
                background: isUser ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
                borderColor: isUser ? 'var(--askify-accent)' : 'var(--askify-border)',
              }}
            >
              <div className="mb-1.5 flex items-center justify-between gap-2 text-[0.75rem]">
                <span
                  className="inline-flex items-center gap-1.5 font-semibold"
                  style={{ color: isUser ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
                >
                  <span>{isUser ? t('sessionContext.you') : session.agent || turn.role}</span>
                  {!isUser && (
                    <span className="font-mono-tabular font-normal opacity-75">{turn.role}</span>
                  )}
                </span>
                {timeInfo && (
                  <span
                    className="font-mono-tabular shrink-0 text-[0.72rem]"
                    style={{ color: 'var(--askify-muted)' }}
                    title={timeInfo.full}
                  >
                    {timeInfo.short}
                  </span>
                )}
              </div>
              {isUser ? (
                <p
                  className="whitespace-pre-wrap break-words text-[0.88rem] leading-relaxed"
                  style={{ color: 'var(--askify-text)' }}
                >
                  {turn.text}
                </p>
              ) : (
                <MarkdownView
                  content={turn.text}
                  className="text-[0.86rem] leading-relaxed [&>*:first-child]:mt-0 [&>*:last-child]:mb-0"
                />
              )}
            </div>
          )
        })}
      </div>
    </div>
  )

  if (embedded) {
    return (
      <section
        className="flex min-h-[360px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0"
        style={{
          background: 'var(--askify-raised)',
          borderColor: 'var(--askify-border)',
        }}
      >
        {turnsBody}
      </section>
    )
  }

  return (
    <section
      className="rounded-xl border"
      style={{
        background: 'var(--askify-surface)',
        borderColor: 'var(--askify-border)',
      }}
    >
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        title={
          session.matched_by
            ? t('sessionContext.source', { source: session.matched_by })
            : undefined
        }
        className="flex w-full items-center justify-between gap-2 px-3.5 py-2.5 text-left text-xs transition-colors hover:opacity-90"
        style={{ color: 'var(--askify-text)' }}
      >
        <span className="flex min-w-0 items-center gap-2 font-medium">
          {open ? (
            <ChevronDown className="h-3.5 w-3.5 shrink-0" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5 shrink-0" />
          )}
          <MessageSquareText
            className="h-3.5 w-3.5 shrink-0"
            style={{ color: 'var(--askify-accent)' }}
          />
          <span className="truncate">{t('sessionContext.title')}</span>
          <span
            className="font-mono-tabular shrink-0 whitespace-nowrap rounded-full px-2 py-0.5 text-[0.74rem]"
            style={{
              background: 'var(--askify-raised)',
              color: 'var(--askify-muted)',
              border: '1px solid var(--askify-border)',
            }}
          >
            {session.agent} · {t('sessionContext.turns', { count: session.turns.length })}
          </span>
        </span>
        <span className="shrink-0 text-[0.74rem]" style={{ color: 'var(--askify-muted)' }}>
          {open ? t('common.collapse') : t('sessionContext.expandView')}
        </span>
      </button>

      {open && turnsBody}
    </section>
  )
}
