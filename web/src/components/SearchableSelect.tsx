import { Check, ChevronDown, Search, X } from 'lucide-react'
import {
  type KeyboardEvent,
  type ReactNode,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from 'react'
import { useTranslation } from 'react-i18next'
import {
  filterSelectOptions,
  type SearchableSelectOption,
  stepEnabledOptionIndex,
} from '../lib/select'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

export type { SearchableSelectOption }

interface SearchableSelectProps {
  options: SearchableSelectOption[]
  value: string
  onChange: (value: string) => void
  placeholder?: string
  searchPlaceholder?: string
  emptyText?: string
  ariaLabel?: string
  disabled?: boolean
  /** 触发器前置图标（可选） */
  leadingIcon?: ReactNode
  /** 触发器自定义展示文本；未传时默认显示当前选中项的 label + meta */
  triggerLabel?: string
  /** 触发器额外样式类（如高度、最大宽度） */
  triggerClassName?: string
  /** 弹层额外样式类（如最小/最大宽度） */
  popoverClassName?: string
  /** 弹层对齐方向，默认左对齐 */
  align?: 'left' | 'right'
  /** 弹层列表底部可选扩展区 */
  footer?: ReactNode
}

/**
 * 轻量无框架依赖的带搜索下拉选择组件（遵循 DESIGN.md `--askify-*` 语义皮肤变量）：
 * - 打开自动聚焦搜索框，支持空格分词多条件实时过滤；
 * - 完整键盘导航（↑ / ↓ / Home / End / Enter / Esc）与点击外部自动收起；
 * - 支持置顶项（pinned，例如「全部工作区」全局视角）与普通选项分隔展示。
 */
export function SearchableSelect({
  options,
  value,
  onChange,
  placeholder,
  searchPlaceholder,
  emptyText,
  ariaLabel,
  disabled = false,
  leadingIcon,
  triggerLabel,
  triggerClassName = 'h-7 max-w-[340px]',
  popoverClassName = 'w-[min(92vw,380px)]',
  align = 'left',
  footer,
}: SearchableSelectProps) {
  const { t } = useTranslation()
  const resolvedPlaceholder = placeholder ?? t('select.placeholder')
  const resolvedSearchPlaceholder = searchPlaceholder ?? t('select.searchPlaceholder')
  const resolvedEmptyText = emptyText ?? t('select.emptyText')
  const [open, setOpen] = useState(false)
  const popoverPresence = useAnimatedPresence(open, MOTION_EXIT_FAST_MS)
  const [query, setQuery] = useState('')
  const [highlightIdx, setHighlightIdx] = useState(-1)

  const containerRef = useRef<HTMLDivElement | null>(null)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const searchInputRef = useRef<HTMLInputElement | null>(null)
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([])
  const listboxId = useId()

  const selectedOption = useMemo(
    () => options.find((opt) => opt.value === value) ?? null,
    [options, value],
  )

  const filteredOptions = useMemo(() => filterSelectOptions(options, query), [options, query])

  const pinnedCount = useMemo(() => {
    if (query.trim()) {
      return 0
    }
    return filteredOptions.filter((opt) => opt.pinned).length
  }, [filteredOptions, query])

  // 打开时聚焦搜索框，并将高亮定位到当前选中项（或首项）
  useEffect(() => {
    if (!open) {
      setQuery('')
      setHighlightIdx(-1)
      return
    }
    const idx = filteredOptions.findIndex((opt) => opt.value === value && !opt.disabled)
    setHighlightIdx(idx >= 0 ? idx : stepEnabledOptionIndex(filteredOptions, -1, 1))
    const timer = window.setTimeout(() => {
      searchInputRef.current?.focus()
    }, 0)
    return () => window.clearTimeout(timer)
    // 仅在弹窗开合时初始化焦点与选中位置
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  // 搜索词变化后修正高亮索引
  useEffect(() => {
    if (!open) {
      return
    }
    const idx = filteredOptions.findIndex((opt) => opt.value === value && !opt.disabled)
    setHighlightIdx(idx >= 0 ? idx : stepEnabledOptionIndex(filteredOptions, -1, 1))
  }, [query, filteredOptions, open, value])

  // 键盘移动高亮项时确保滚动进入视口
  useEffect(() => {
    if (!open || highlightIdx < 0) {
      return
    }
    optionRefs.current[highlightIdx]?.scrollIntoView({ block: 'nearest' })
  }, [open, highlightIdx])

  // 点击外部或窗口失焦时收起弹层
  useEffect(() => {
    if (!open) {
      return
    }
    const handlePointerDown = (e: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', handlePointerDown)
    return () => document.removeEventListener('mousedown', handlePointerDown)
  }, [open])

  const commitSelect = (opt: SearchableSelectOption) => {
    if (opt.disabled) {
      return
    }
    onChange(opt.value)
    setOpen(false)
    triggerRef.current?.focus()
  }

  const handleKeyDown = (e: KeyboardEvent) => {
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter' || e.key === ' ') {
        e.preventDefault()
        if (!disabled) {
          setOpen(true)
        }
      }
      return
    }

    switch (e.key) {
      case 'Escape':
        e.preventDefault()
        e.stopPropagation()
        setOpen(false)
        triggerRef.current?.focus()
        break
      case 'ArrowDown':
        e.preventDefault()
        setHighlightIdx((prev) => stepEnabledOptionIndex(filteredOptions, prev, 1))
        break
      case 'ArrowUp':
        e.preventDefault()
        setHighlightIdx((prev) => stepEnabledOptionIndex(filteredOptions, prev, -1))
        break
      case 'Home':
        e.preventDefault()
        setHighlightIdx(stepEnabledOptionIndex(filteredOptions, -1, 1))
        break
      case 'End':
        e.preventDefault()
        setHighlightIdx(stepEnabledOptionIndex(filteredOptions, 0, -1))
        break
      case 'Enter': {
        e.preventDefault()
        const active = filteredOptions[highlightIdx]
        if (active && !active.disabled) {
          commitSelect(active)
        }
        break
      }
      default:
        break
    }
  }

  const displayLabel =
    triggerLabel ??
    (selectedOption
      ? selectedOption.meta
        ? `${selectedOption.label} (${selectedOption.meta})`
        : selectedOption.label
      : resolvedPlaceholder)

  return (
    <div ref={containerRef} className="relative inline-flex max-w-full" onKeyDown={handleKeyDown}>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-label={ariaLabel}
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-controls={listboxId}
        disabled={disabled}
        onClick={() => !disabled && setOpen((v) => !v)}
        className={`font-mono-tabular inline-flex items-center justify-between gap-2 rounded-md border px-2.5 text-left text-xs font-medium outline-none transition-colors disabled:opacity-50 ${triggerClassName}`}
        style={{
          borderColor: open ? 'var(--askify-accent)' : 'var(--askify-control)',
          background: 'var(--askify-surface)',
          color: selectedOption ? 'var(--askify-text)' : 'var(--askify-muted)',
        }}
      >
        <span className="flex min-w-0 items-center gap-1.5">
          {leadingIcon && <span className="shrink-0">{leadingIcon}</span>}
          {selectedOption?.badge && (
            <span
              className="shrink-0 rounded px-1.5 py-0.5 text-[0.72rem] font-semibold"
              style={{
                background: 'var(--askify-accent-soft)',
                color: 'var(--askify-accent)',
              }}
            >
              {selectedOption.badge}
            </span>
          )}
          <span className="truncate">{displayLabel}</span>
        </span>
        <ChevronDown
          className={`h-3.5 w-3.5 shrink-0 transition-transform duration-150 ${open ? 'rotate-180' : ''}`}
          style={{ color: 'var(--askify-muted)' }}
        />
      </button>

      {popoverPresence.mounted && (
        <div
          data-motion-surface="popover-panel"
          data-motion-state={popoverPresence.state}
          data-popover-origin={align === 'right' ? 'top-right' : 'top-left'}
          className={`absolute top-full z-40 mt-1.5 flex flex-col overflow-hidden rounded-lg border shadow-md ${popoverClassName} ${
            align === 'right' ? 'right-0' : 'left-0'
          }`}
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-text)',
          }}
        >
          {/* 顶部吸顶搜索栏 */}
          <div
            className="flex items-center gap-1.5 border-b px-2.5 py-2"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <Search className="h-3.5 w-3.5 shrink-0" style={{ color: 'var(--askify-muted)' }} />
            <input
              ref={searchInputRef}
              type="text"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={resolvedSearchPlaceholder}
              aria-label={resolvedSearchPlaceholder}
              className="min-w-0 flex-1 bg-transparent text-xs outline-none"
              style={{ color: 'var(--askify-text)' }}
            />
            {query && (
              <button
                type="button"
                onClick={() => {
                  setQuery('')
                  searchInputRef.current?.focus()
                }}
                aria-label={t('select.clearSearchAria')}
                className="inline-flex h-4 w-4 items-center justify-center rounded transition-opacity hover:opacity-80"
                style={{ color: 'var(--askify-muted)' }}
              >
                <X className="h-3 w-3" />
              </button>
            )}
            <span
              className="font-mono-tabular shrink-0 text-[0.75rem]"
              style={{ color: 'var(--askify-muted)' }}
            >
              {query.trim()
                ? `${filteredOptions.length}/${options.length}`
                : t('common.items', { count: options.length })}
            </span>
          </div>

          {/* 选项滚动列表 */}
          <div id={listboxId} role="listbox" className="max-h-72 overflow-y-auto py-1">
            {filteredOptions.length === 0 ? (
              <div className="flex flex-col items-center justify-center gap-1.5 px-4 py-6 text-center text-xs">
                <span style={{ color: 'var(--askify-muted)' }}>{resolvedEmptyText}</span>
                {query.trim() && (
                  <button
                    type="button"
                    onClick={() => {
                      setQuery('')
                      searchInputRef.current?.focus()
                    }}
                    className="rounded border px-2 py-0.5 text-[0.79rem] transition-colors"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-raised)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    {t('select.clearSearchBtn')}
                  </button>
                )}
              </div>
            ) : (
              filteredOptions.map((opt, idx) => {
                const isSelected = opt.value === value
                const isHighlighted = idx === highlightIdx
                const showPinnedDivider =
                  pinnedCount > 0 && idx === pinnedCount - 1 && idx < filteredOptions.length - 1
                return (
                  <div key={opt.value}>
                    <button
                      ref={(el) => {
                        optionRefs.current[idx] = el
                      }}
                      type="button"
                      role="option"
                      aria-selected={isSelected}
                      disabled={opt.disabled}
                      onMouseEnter={() => setHighlightIdx(idx)}
                      onClick={() => commitSelect(opt)}
                      className="flex w-full items-start justify-between gap-2.5 px-3 py-2 text-left text-xs transition-colors disabled:opacity-45"
                      style={{
                        background: isSelected
                          ? 'var(--askify-accent-soft)'
                          : isHighlighted
                            ? 'var(--askify-raised)'
                            : 'transparent',
                      }}
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-1.5">
                          <span
                            className="truncate font-medium"
                            style={{
                              color: isSelected ? 'var(--askify-accent)' : 'var(--askify-text)',
                            }}
                          >
                            {opt.label}
                          </span>
                          {opt.badge && (
                            <span
                              className="shrink-0 rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
                              style={{
                                background: isSelected
                                  ? 'var(--askify-surface)'
                                  : 'var(--askify-raised)',
                                color: isSelected ? 'var(--askify-accent)' : 'var(--askify-muted)',
                              }}
                            >
                              {opt.badge}
                            </span>
                          )}
                        </div>
                        {opt.description && (
                          <div
                            className="font-mono-tabular mt-0.5 truncate text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {opt.description}
                          </div>
                        )}
                      </div>

                      <div className="flex shrink-0 items-center gap-1.5 pt-0.5">
                        {opt.meta && (
                          <span
                            className="font-mono-tabular text-[0.75rem]"
                            style={{
                              color: isSelected ? 'var(--askify-accent)' : 'var(--askify-muted)',
                            }}
                          >
                            {opt.meta}
                          </span>
                        )}
                        <span className="inline-flex h-3.5 w-3.5 items-center justify-center">
                          {isSelected && (
                            <Check
                              className="h-3.5 w-3.5"
                              style={{ color: 'var(--askify-accent)' }}
                            />
                          )}
                        </span>
                      </div>
                    </button>
                    {showPinnedDivider && (
                      <div
                        className="my-1 border-t"
                        style={{ borderColor: 'var(--askify-rule)' }}
                      />
                    )}
                  </div>
                )
              })
            )}
          </div>

          {footer && (
            <div
              className="border-t px-3 py-1.5 text-[0.79rem]"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              {footer}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
