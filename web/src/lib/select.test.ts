import { describe, expect, it } from 'vitest'
import {
  filterSelectOptions,
  formatMultiSelectTriggerLabel,
  type SearchableSelectOption,
  selectAllVisibleValues,
  stepEnabledOptionIndex,
  toggleMultiSelectValue,
} from './select'

describe('searchable select helpers', () => {
  const options: SearchableSelectOption[] = [
    {
      value: 'ws-sitehub',
      label: 'sitehub',
      description: 'apps/sitehub · FernFlow',
      meta: '活跃 2 · 归档 4',
      keywords: ['frontend', 'web'],
    },
    {
      value: '__all__',
      label: '全部工作区',
      badge: '全局',
      description: '聚合 3 个工作区',
      pinned: true,
      keywords: ['all', 'global'],
    },
    {
      value: 'ws-bench',
      label: 'agent-bench',
      description: 'agents/agent-bench · @mac-mini',
      meta: '活跃 5 · 归档 13',
      keywords: ['hitl', 'go'],
    },
    {
      value: 'ws-disabled',
      label: 'disabled-repo',
      disabled: true,
    },
  ]

  it('orders pinned options first when query is empty', () => {
    const res = filterSelectOptions(options, '')
    expect(res.map((o) => o.value)).toEqual(['__all__', 'ws-sitehub', 'ws-bench', 'ws-disabled'])
  })

  it('matches multi-token queries across label, description, meta, badge, and keywords', () => {
    expect(filterSelectOptions(options, 'fern apps').map((o) => o.value)).toEqual(['ws-sitehub'])
    expect(filterSelectOptions(options, 'mac-mini hitl').map((o) => o.value)).toEqual(['ws-bench'])
    expect(filterSelectOptions(options, '全局').map((o) => o.value)).toEqual(['__all__'])
    expect(filterSelectOptions(options, 'no-such-repo')).toEqual([])
  })

  it('steps through enabled options cyclically while skipping disabled items', () => {
    const ordered = filterSelectOptions(options, '')
    expect(stepEnabledOptionIndex(ordered, -1, 1)).toBe(0)
    expect(stepEnabledOptionIndex(ordered, 2, 1)).toBe(0) // skips index 3 (disabled)
    expect(stepEnabledOptionIndex(ordered, 0, -1)).toBe(2) // wraps backwards skipping disabled
    expect(stepEnabledOptionIndex([{ value: 'x', label: 'x', disabled: true }], -1, 1)).toBe(-1)
  })

  it('toggles, selects all visible enabled options, and formats multi-select labels', () => {
    expect(toggleMultiSelectValue([], 'bug')).toEqual(['bug'])
    expect(toggleMultiSelectValue(['bug', 'feat'], 'bug')).toEqual(['feat'])
    expect(selectAllVisibleValues(['ops'], options)).toEqual([
      'ops',
      'ws-sitehub',
      '__all__',
      'ws-bench',
    ])
    expect(formatMultiSelectTriggerLabel('标签', [], options)).toBe('标签')
    expect(formatMultiSelectTriggerLabel('标签', ['ws-sitehub'], options)).toBe('标签: sitehub')
    expect(formatMultiSelectTriggerLabel('标签', ['ws-sitehub', 'ws-bench'], options)).toBe(
      '标签 (2)',
    )
  })
})
