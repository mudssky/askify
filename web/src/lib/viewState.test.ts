import { describe, expect, it } from 'vitest'
import { resolveDesktopSoftEvent, resolveInitialMainTab } from './viewState'

describe('desktop view state & soft navigation helpers', () => {
  it('prioritizes explicit URL item or tab over persisted view state', () => {
    expect(resolveInitialMainTab(null, 'ask-123', { activeTab: 'workspaces' })).toBe('workbench')
    expect(resolveInitialMainTab('settings', null, { activeTab: 'workspaces' })).toBe('settings')
    expect(resolveInitialMainTab('artifacts', null, { activeTab: 'workspaces' })).toBe('artifacts')
    expect(resolveInitialMainTab(null, null, { activeTab: 'workspaces' })).toBe('workspaces')
    expect(resolveInitialMainTab(null, null, { activeTab: 'history' })).toBe('history')
  })

  it('resolves desktop soft navigation events cleanly without full reload', () => {
    expect(
      resolveDesktopSoftEvent({
        type: 'desktop.focus_item',
        item_id: ' ask-999 ',
      }),
    ).toEqual({
      nextTab: 'workbench',
      focusItemId: 'ask-999',
    })

    expect(
      resolveDesktopSoftEvent({
        type: 'desktop.focus_item',
        item_id: '',
      }),
    ).toEqual({
      nextTab: 'workbench',
    })

    expect(
      resolveDesktopSoftEvent({
        type: 'desktop.navigate_tab',
        tab: 'settings',
      }),
    ).toEqual({
      nextTab: 'settings',
    })

    expect(
      resolveDesktopSoftEvent({
        type: 'desktop.navigate_tab',
        tab: 'unknown',
      }),
    ).toBeNull()
  })
})
