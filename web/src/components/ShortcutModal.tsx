import { Keyboard, X } from 'lucide-react'
import { useEffect } from 'react'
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

  const sections: { title: string; items: ShortcutItem[] }[] = [
    {
      title: '审阅与提交（输入框聚焦时）',
      items:
        submitShortcut === 'enter'
          ? [
              { keys: ['Enter'], label: '快速通过 / 提交答复' },
              { keys: ['Shift', 'Enter'], label: '批注输入框换行' },
              { keys: ['Ctrl / ⌘', 'Shift', 'Enter'], label: '打回修改并附带批注' },
            ]
          : [
              { keys: ['Ctrl / ⌘', 'Enter'], label: '快速通过 / 提交答复' },
              { keys: ['Enter'], label: '批注输入框换行' },
              { keys: ['Ctrl / ⌘', 'Shift', 'Enter'], label: '打回修改并附带批注' },
            ],
    },
    {
      title: '导航与全局命令',
      items: [
        { keys: ['Ctrl / ⌘', 'K'], label: '打开快捷跳转与命令面板' },
        { keys: ['Ctrl / ⌘', 'L'], label: '复制当前页面 Web 链接' },
        { keys: ['Alt', '← / →'], label: '全局历史后退 / 前进（支持鼠标侧键）' },
        { keys: ['?'], label: '打开 / 关闭此快捷键面板' },
      ],
    },
    {
      title: '快捷审阅（非输入状态）',
      items: [
        { keys: ['1', '–', '9'], label: '提问卡快速选中 / 切换对应选项' },
        { keys: ['A'], label: '一键通过当前条目' },
        { keys: ['C', '或', 'R'], label: '立刻聚焦底部批注框' },
        { keys: ['Q'], label: '展开 / 收起左侧推送队列' },
      ],
    },
    {
      title: '多方案画布与漫画沉浸',
      items: [
        { keys: ['F'], label: '切换漫画沉浸全屏模式' },
        { keys: ['Esc'], label: '退出沉浸模式或关闭弹窗' },
        { keys: ['1', '–', '5'], label: '切换网格 / 翻页 / 一滚一屏 / 横滚 / 卷帘 PK' },
        { keys: ['←', '→'], label: '翻页模式切换上一项 / 下一项' },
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
            <span>快捷键速查</span>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭快捷键面板"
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
            <span style={{ color: 'var(--askify-muted)' }}>输入框提交习惯</span>
            <div
              className="inline-flex rounded-md border p-0.5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              {(
                [
                  ['ctrl_enter', 'Ctrl/⌘ + ↵（防误触）'],
                  ['enter', '↵ 直接提交'],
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
                        k === '或' || k === '–' ? (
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
