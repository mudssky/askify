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
  formatMultiSelectTriggerLabel,
  type SearchableSelectOption,
  selectAllVisibleValues,
  stepEnabledOptionIndex,
  toggleMultiSelectValue,
} from '../lib/select'
import { MOTION_EXIT_FAST_MS, useAnimatedPresence } from './ui'

interface SearchableMultiSelectProps {
  /** 筛选维度标题（如「来源」「标签」「状态」） */
  label: string
  options: SearchableSelectOption[]
  values: string[]
  onChange: (nextValues: string[]) => void
  searchPlaceholder?: string
  emptyText?: string
  ariaLabel?: string
  disabled?: boolean
  leadingIcon?: ReactNode
  triggerClassName?: string
  popoverClassName?: string
  align?: 'left' | 'right'
}

/**
 * 轻量可搜索多选下拉组件（与 SearchableSelect 共享 `--askify-*` 视觉体系）：
 * - 打开自动聚焦搜索框，支持空格分词多条件过滤；
 * - 支持键盘上下导航、Enter/Space 切换勾选与 Esc 收起；
 * - 顶部附带「全选匹配 / 清空」快捷操作，勾选状态不关闭弹层便于连续多选。
 */
export function SearchableMultiSelect({
  label,
  options,
  values,
  onChange,
  searchPlaceholder,
  emptyText,
  ariaLabel,
  disabled = false,
  leadingIcon,
  triggerClassName = 'h-7 max-w-[200px]',
  popoverClassName = 'w-[min(92vw,280px)]',
  align = 'left',
}: SearchableMultiSelectProps) {
  const { t } = useTranslation()
  const resolvedSearchPlaceholder = searchPlaceholder ?? t('select.multiSearchPlaceholder')
  const resolvedEmptyText = emptyText ?? t('select.multiEmptyText')
  const [open, setOpen] = useState(false)
  const popoverPresence = useAnimatedPresence(open, MOTION_EXIT_FAST_MS)
  const [query, setQuery] = useState('')
  const [highlightIdx, setHighlightIdx] = useState(-1)

  const containerRef = useRef<HTMLDivElement | null>(null)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const searchInputRef = useRef<HTMLInputElement | null>(null)
  const optionRefs = useRef<Array<HTMLButtonElement | null>>([])
  const listboxId = useId()

  const selectedSet = useMemo(() => new Set(values), [values])

  const filteredOptions = useMemo(() => filterSelectOptions(options, query), [options, query])

  useEffect(() => {
    if (!open) {
      setQuery('')
      setHighlightIdx(-1)
      return
    }
    setHighlightIdx(stepEnabledOptionIndex(filteredOptions, -1, 1))
    const timer = window.setTimeout(() => {
      searchInputRef.current?.focus()
    }, 0)
    return () => window.clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  useEffect(() => {
    if (!open) {
      return
    }
    setHighlightIdx(stepEnabledOptionIndex(filteredOptions, -1, 1))
  }, [query, filteredOptions, open])

  useEffect(() => {
    if (!open || highlightIdx < 0) {
      return
    }
    optionRefs.current[highlightIdx]?.scrollIntoView({ block: 'nearest' })
  }, [open, highlightIdx])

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

  const toggleOption = (opt: SearchableSelectOption) => {
    if (opt.disabled) {
      return
    }
    onChange(toggleMultiSelectValue(values, opt.value))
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
          toggleOption(active)
        }
        break
      }
      default:
        break
    }
  }

  const hasSelection = values.length > 0
  const triggerText = formatMultiSelectTriggerLabel(label, values, options)

  return (
    <div ref={containerRef} className="relative inline-flex max-w-full" onKeyDown={handleKeyDown}>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-label={ariaLabel ?? t('select.multiFilterAria', { label })}
        aria-expanded={open}
        aria-haspopup="listbox"
        aria-controls={listboxId}
        disabled={disabled}
        onClick={() => !disabled && setOpen((v) => !v)}
        className={`font-mono-tabular inline-flex items-center justify-between gap-1.5 rounded-md border px-2 text-left text-xs transition-colors disabled:opacity-50 ${triggerClassName}`}
        style={{
          borderColor: open || hasSelection ? 'var(--askify-accent)' : 'var(--askify-control)',
          background: hasSelection ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
          color: hasSelection ? 'var(--askify-accent)' : 'var(--askify-text)',
          fontWeight: hasSelection ? 600 : 400,
        }}
      >
        <span className="flex min-w-0 items-center gap-1.5">
          {leadingIcon && <span className="shrink-0">{leadingIcon}</span>}
          <span className="truncate">{triggerText}</span>
        </span>
        <ChevronDown
          className={`h-3.5 w-3.5 shrink-0 transition-transform duration-150 ${open ? 'rotate-180' : ''}`}
          style={{ color: hasSelection ? 'var(--askify-accent)' : 'var(--askify-muted)' }}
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
                className="inline-flex h-4 w-4 items-center justify-center rounded hover:opacity-80"
                style={{ color: 'var(--askify-muted)' }}
              >
                <X className="h-3 w-3" />
              </button>
            )}
          </div>

          {/* 快捷多选操作条 */}
          <div
            className="flex items-center justify-between border-b px-2.5 py-1 text-[0.79rem]"
            style={{ borderColor: 'var(--askify-rule)', color: 'var(--askify-muted)' }}
          >
            <span className="font-mono-tabular">
              {t('select.selectedCount', { selected: values.length, total: options.length })}
            </span>
            <div className="flex items-center gap-2">
              {filteredOptions.length > 0 && (
                <button
                  type="button"
                  onClick={() => onChange(selectAllVisibleValues(values, filteredOptions))}
                  className="hover:underline"
                  style={{ color: 'var(--askify-accent)' }}
                >
                  {t('select.selectAll')}
                </button>
              )}
              {values.length > 0 && (
                <button
                  type="button"
                  onClick={() => onChange([])}
                  className="hover:underline"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {t('common.clear')}
                </button>
              )}
            </div>
          </div>

          <div
            id={listboxId}
            role="listbox"
            aria-multiselectable="true"
            className="max-h-64 overflow-y-auto py-1"
          >
            {filteredOptions.length === 0 ? (
              <div
                className="px-4 py-5 text-center text-xs"
                style={{ color: 'var(--askify-muted)' }}
              >
                {resolvedEmptyText}
              </div>
            ) : (
              filteredOptions.map((opt, idx) => {
                const isSelected = selectedSet.has(opt.value)
                const isHighlighted = idx === highlightIdx
                return (
                  <button
                    key={opt.value}
                    ref={(el) => {
                      optionRefs.current[idx] = el
                    }}
                    type="button"
                    role="option"
                    aria-selected={isSelected}
                    disabled={opt.disabled}
                    onMouseEnter={() => setHighlightIdx(idx)}
                    onClick={() => toggleOption(opt)}
                    className="flex w-full items-center justify-between gap-2 px-2.5 py-1.5 text-left text-xs transition-colors disabled:opacity-45"
                    style={{
                      background: isSelected
                        ? 'var(--askify-accent-soft)'
                        : isHighlighted
                          ? 'var(--askify-raised)'
                          : 'transparent',
                    }}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <span
                        className="inline-flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded border"
                        style={{
                          borderColor: isSelected
                            ? 'var(--askify-accent)'
                            : 'var(--askify-control)',
                          background: isSelected ? 'var(--askify-accent)' : 'transparent',
                          color: isSelected ? 'var(--askify-accent-fg)' : 'transparent',
                        }}
                      >
                        {isSelected && <Check className="h-2.5 w-2.5" />}
                      </span>
                      <span
                        className="truncate"
                        style={{
                          color: isSelected ? 'var(--askify-accent)' : 'var(--askify-text)',
                          fontWeight: isSelected ? 500 : 400,
                        }}
                      >
                        {opt.label}
                      </span>
                    </span>
                    {opt.meta && (
                      <span
                        className="font-mono-tabular shrink-0 text-[0.75rem]"
                        style={{
                          color: isSelected ? 'var(--askify-accent)' : 'var(--askify-muted)',
                        }}
                      >
                        {opt.meta}
                      </span>
                    )}
                  </button>
                )
              })
            )}
          </div>
        </div>
      )}
    </div>
  )
}
