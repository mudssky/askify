import { describe, expect, it } from 'vitest'
import { resolveWindowEntranceClass } from './windowMotion'

describe('resolveWindowEntranceClass', () => {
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
})
