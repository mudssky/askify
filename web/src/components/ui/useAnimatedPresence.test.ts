import { describe, expect, it } from 'vitest'
import {
  MOTION_EXIT_FAST_MS,
  MOTION_EXIT_NORMAL_MS,
  resolvePresenceExitMs,
} from './useAnimatedPresence'

describe('useAnimatedPresence helpers', () => {
  it('returns configured exit duration when motion is normal', () => {
    expect(resolvePresenceExitMs(MOTION_EXIT_NORMAL_MS, false)).toBe(135)
    expect(resolvePresenceExitMs(MOTION_EXIT_FAST_MS, false)).toBe(110)
  })

  it('returns 0ms immediately when reduced motion is active or duration is non-positive', () => {
    expect(resolvePresenceExitMs(MOTION_EXIT_NORMAL_MS, true)).toBe(0)
    expect(resolvePresenceExitMs(MOTION_EXIT_FAST_MS, true)).toBe(0)
    expect(resolvePresenceExitMs(0, false)).toBe(0)
    expect(resolvePresenceExitMs(-20, false)).toBe(0)
  })
})
