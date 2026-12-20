export interface SearchableSelectOption {
  value: string
  label: string
  /** 次级说明（如路径、框架、主机名等），同时参与搜索匹配 */
  description?: string
  /** 右侧紧凑元信息（如「活跃 5 · 归档 13」） */
  meta?: string
  /** 可选小型语义标签（如「全局」「FernFlow」） */
  badge?: string
  /** 额外参与搜索的关键字 */
  keywords?: string[]
  /** 置顶项：在无搜索词时置顶展示并与普通项用分隔线隔开 */
  pinned?: boolean
  disabled?: boolean
}

/**
 * 对可搜索下拉选项执行大小写不敏感的多词子串匹配。
 * - 空查询时保持置顶项在前的稳定顺序；
 * - 输入多词（空格分隔）时要求每个词均命中任意可搜索字段，便于快速定位。
 */
export function filterSelectOptions(
  options: readonly SearchableSelectOption[],
  query: string,
): SearchableSelectOption[] {
  const tokens = query
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)

  const ordered = [
    ...options.filter((opt) => opt.pinned),
    ...options.filter((opt) => !opt.pinned),
  ]

  if (tokens.length === 0) {
    return ordered
  }

  return ordered.filter((opt) => {
    const haystack = [
      opt.value,
      opt.label,
      opt.description ?? '',
      opt.meta ?? '',
      opt.badge ?? '',
      ...(opt.keywords ?? []),
    ]
      .join(' ')
      .toLowerCase()
    return tokens.every((tk) => haystack.includes(tk))
  })
}

/**
 * 在键盘上下导航时跳过 disabled 项并循环步进，返回下一个可高亮索引（无可用项时返回 -1）。
 */
export function stepEnabledOptionIndex(
  options: readonly SearchableSelectOption[],
  currentIndex: number,
  delta: 1 | -1,
): number {
  const len = options.length
  if (len === 0) {
    return -1
  }
  const start = currentIndex < 0 || currentIndex >= len ? (delta === 1 ? -1 : len) : currentIndex
  for (let step = 1; step <= len; step++) {
    const next = (start + delta * step + len) % len
    if (!options[next]?.disabled) {
      return next
    }
  }
  return -1
}

/**
 * 切换多选列表中的某一项：已选中则移除，未选中则追加（保持原序并自动去重）。
 */
export function toggleMultiSelectValue(selected: readonly string[], target: string): string[] {
  if (selected.includes(target)) {
    return selected.filter((v) => v !== target)
  }
  return [...selected, target]
}

/**
 * 批量全选当前可见且未禁用的候选项（保留既有选中的不可见项并去重）。
 */
export function selectAllVisibleValues(
  selected: readonly string[],
  visibleOptions: readonly SearchableSelectOption[],
): string[] {
  const next = new Set(selected)
  for (const opt of visibleOptions) {
    if (!opt.disabled) {
      next.add(opt.value)
    }
  }
  return Array.from(next)
}

/**
 * 格式化多选下拉按钮展示文案：未选显示标签名，单选显示对应项名，多选显示「前缀 · N 项」。
 */
export function formatMultiSelectTriggerLabel(
  prefix: string,
  selected: readonly string[],
  options: readonly SearchableSelectOption[],
): string {
  if (selected.length === 0) {
    return prefix
  }
  if (selected.length === 1) {
    const match = options.find((opt) => opt.value === selected[0])
    return `${prefix}: ${match?.label ?? selected[0]}`
  }
  return `${prefix} (${selected.length})`
}

