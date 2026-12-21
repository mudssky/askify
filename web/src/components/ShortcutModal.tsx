import { Keyboard, X } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import type { SubmitShortcut } from '../lib/types'

interface ShortcutModalProps {
  open: boolean
  submitShortcut: SubmitShortcut
  onClose: () => void
  onSubmitShortcutChange: (next: SubmitShortcut) => void
}

interface ShortcutItem {
  keys: string[]
  label: string
}

export function ShortcutModal({
  open,
  submitShortcut,
  onClose,
  onSubmitShortcutChange,
}: ShortcutModalProps) {
  const { t } = useTranslation()

  useEffect(() => {
    if (!open) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [open, onClose])

  if (!open) {
    return null
  }

  const orToken = t('shortcuts.or')
  const sections: { title: string; items: ShortcutItem[] }[] = [
    {
      title: t('shortcuts.sections.reviewSubmit'),
      items:
        submitShortcut === 'enter'
          ? [
              { keys: ['Enter'], label: t('shortcuts.sections.quickApprove') },
              { keys: ['Shift', 'Enter'], label: t('shortcuts.sections.newline') },
              {
                keys: ['Ctrl / ⌘', 'Shift', 'Enter'],
                label: t('shortcuts.sections.rejectWithNote'),
              },
            ]
          : [
              { keys: ['Ctrl / ⌘', 'Enter'], label: t('shortcuts.sections.quickApprove') },
              { keys: ['Enter'], label: t('shortcuts.sections.newline') },
              {
                keys: ['Ctrl / ⌘', 'Shift', 'Enter'],
                label: t('shortcuts.sections.rejectWithNote'),
              },
            ],
    },
    {
      title: t('shortcuts.sections.navGlobal'),
      items: [
        { keys: ['Ctrl / ⌘', 'K'], label: t('shortcuts.sections.openPalette') },
        { keys: ['Ctrl / ⌘', 'L'], label: t('shortcuts.sections.copyWebLink') },
        { keys: ['Alt', '← / →'], label: t('shortcuts.sections.historyBackForward') },
        { keys: ['?'], label: t('shortcuts.sections.toggleShortcuts') },
      ],
    },
    {
      title: t('shortcuts.sections.quickReview'),
      items: [
        { keys: ['1', '–', '9'], label: t('shortcuts.sections.askQuickOption') },
        { keys: ['A'], label: t('shortcuts.sections.approveOneKey') },
        { keys: ['C', orToken, 'R'], label: t('shortcuts.sections.focusComment') },
        { keys: ['Q'], label: t('shortcuts.sections.toggleQueue') },
      ],
    },
    {
      title: t('shortcuts.sections.multiCompare'),
      items: [
        { keys: ['F'], label: t('shortcuts.sections.toggleImmersive') },
        { keys: ['Esc'], label: t('shortcuts.sections.exitImmersiveOrModal') },
        { keys: ['1', '–', '5'], label: t('shortcuts.sections.switchCompareView') },
        { keys: ['←', '→'], label: t('shortcuts.sections.flipPrevNext') },
      ],
    },
  ]

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center p-4"
      style={{ background: 'rgba(10, 12, 16, 0.45)' }}
      onClick={onClose}
    >
      <div
        className="w-full max-w-lg overflow-hidden rounded-2xl border shadow-lg"
        style={{ background: 'var(--askify-surface)', borderColor: 'var(--askify-border)' }}
        onClick={(e) => e.stopPropagation()}
      >
        <div
          className="flex items-center justify-between border-b px-5 py-3.5"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <div
            className="flex items-center gap-2 text-sm font-semibold"
            style={{ color: 'var(--askify-text)' }}
          >
            <Keyboard className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('shortcuts.title')}</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('shortcuts.closeAria')}
            className="flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
            style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>

        <div className="space-y-4 px-5 py-4">
          <div
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <span style={{ color: 'var(--askify-muted)' }}>{t('shortcuts.submitHabit')}</span>
            <div
              className="inline-flex rounded-md border p-0.5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              {(
                [
                  ['ctrl_enter', t('shortcuts.ctrlEnterOption')],
                  ['enter', t('shortcuts.enterOption')],
                ] as const
              ).map(([key, label]) => {
                const active = submitShortcut === key
                return (
                  <button
                    key={key}
                    type="button"
                    onClick={() => onSubmitShortcutChange(key)}
                    className="rounded px-2 py-0.5 text-[0.82rem] transition-colors"
                    style={{
                      background: active ? 'var(--askify-accent-soft)' : 'transparent',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                      fontWeight: active ? 600 : 400,
                    }}
                  >
                    {label}
                  </button>
                )
              })}
            </div>
          </div>

          {sections.map((sec) => (
            <div key={sec.title} className="space-y-1.5">
              <div
                className="text-[0.82rem] font-semibold"
                style={{ color: 'var(--askify-muted)' }}
              >
                {sec.title}
              </div>
              <div
                className="divide-y rounded-lg border"
                style={{ borderColor: 'var(--askify-border)' }}
              >
                {sec.items.map((item) => (
                  <div
                    key={item.label}
                    className="flex items-center justify-between gap-3 px-3 py-2 text-xs"
                    style={{ borderColor: 'var(--askify-rule)' }}
                  >
                    <span style={{ color: 'var(--askify-text)' }}>{item.label}</span>
                    <span className="flex shrink-0 items-center gap-1">
                      {item.keys.map((k, idx) =>
                        k === orToken || k === '–' ? (
                          <span
                            key={`${k}-${idx}`}
                            className="text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {k}
                          </span>
                        ) : (
                          <kbd
                            key={`${k}-${idx}`}
                            className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.79rem] font-medium"
                            style={{
                              borderColor: 'var(--askify-control)',
                              background: 'var(--askify-raised)',
                              color: 'var(--askify-text)',
                            }}
                          >
                            {k}
                          </kbd>
                        ),
                      )}
                    </span>
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
