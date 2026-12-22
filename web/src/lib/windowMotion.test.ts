import { describe, expect, it } from 'vitest'
import {
  evaluateWindowRoutingPreview,
  matchWindowRoutingPreset,
  resolveWindowEntranceClass,
  resolveWindowExitClass,
  WINDOW_ROUTING_PRESETS,
} from './windowMotion'

describe('windowMotion & routing presets', () => {
  it('maps tray motion to platform-specific tray corner animation', () => {
    expect(resolveWindowEntranceClass('tray', 'windows')).toBe('askify-win-enter-tray-win')
    expect(resolveWindowEntranceClass('tray', 'darwin')).toBe('askify-win-enter-tray-mac')
    expect(resolveWindowEntranceClass(undefined, 'macos')).toBe('askify-win-enter-tray-mac')
    expect(resolveWindowEntranceClass('tray', 'linux')).toBe('askify-win-enter-tray-win')
  })

  it('supports center motion and disabled motion', () => {
    expect(resolveWindowEntranceClass('center', 'windows')).toBe('askify-win-enter-center')
    expect(resolveWindowEntranceClass('none', 'darwin')).toBe('')
  })

  it('maps exit motion symmetrically for tray, center, and disabled modes', () => {
    expect(resolveWindowExitClass('tray', 'windows')).toBe('askify-win-exit-tray-win')
    expect(resolveWindowExitClass('tray', 'darwin')).toBe('askify-win-exit-tray-mac')
    expect(resolveWindowExitClass(undefined, 'macos')).toBe('askify-win-exit-tray-mac')
    expect(resolveWindowExitClass('center', 'windows')).toBe('askify-win-exit-center')
    expect(resolveWindowExitClass('none', 'darwin')).toBe('')
    expect(resolveWindowExitClass('off', 'windows')).toBe('')
  })

  it('matches built-in presets and falls back to custom when tweaked', () => {
    for (const preset of WINDOW_ROUTING_PRESETS) {
      expect(matchWindowRoutingPreset(preset.patch)).toBe(preset.id)
    }
    expect(matchWindowRoutingPreset(undefined)).toBe('balanced')
    expect(
      matchWindowRoutingPreset({
        large_window_target: 'desktop_normal',
        window_split_policy: 'smart',
        window_interrupt_mode: 'direct',
        window_motion_style: 'tray',
      }),
    ).toBe('custom')
  })

  it('evaluates simple vs rich routing previews accurately', () => {
    const simpleBalanced = evaluateWindowRoutingPreview(undefined, false)
    const richBalanced = evaluateWindowRoutingPreview(undefined, true)
    expect(simpleBalanced).toEqual({
      disabled: false,
      toastFirst: false,
      urgentOnlyDirect: false,
      target: 'popup',
      motion: 'tray',
    })
    expect(richBalanced.target).toBe('desktop_max')

    const browserPreset = WINDOW_ROUTING_PRESETS.find((p) => p.id === 'browser_full')
    expect(evaluateWindowRoutingPreview(browserPreset?.patch, false).target).toBe('browser')
    expect(evaluateWindowRoutingPreview({ popup_mode: 'off' }, true).disabled).toBe(true)
  })
})
