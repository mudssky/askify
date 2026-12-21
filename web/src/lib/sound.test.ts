import { describe, expect, it } from 'vitest'
import {
  computeSynthMasterGain,
  DEFAULT_SOUND_SETTINGS,
  normalizeSoundSettings,
  shouldPlaySoundCue,
} from './sound'

describe('sound volume curve and settings helpers', () => {
  it('maps volume slider to a strictly increasing perceptual gain with adequate headroom', () => {
    expect(computeSynthMasterGain(0)).toBe(0)
    expect(computeSynthMasterGain(-0.2)).toBe(0)

    const low = computeSynthMasterGain(0.2)
    const mid = computeSynthMasterGain(0.55)
    const high = computeSynthMasterGain(1)

    expect(low).toBeGreaterThan(0)
    expect(mid).toBeGreaterThan(low * 3)
    expect(high).toBeGreaterThan(mid * 2)
    expect(high).toBeCloseTo(0.82, 2)
    // 超出范围自动夹紧到 100%
    expect(computeSynthMasterGain(1.8)).toBe(high)
  })

  it('normalizes partial and out-of-range sound settings safely', () => {
    expect(normalizeSoundSettings(null)).toEqual(DEFAULT_SOUND_SETTINGS)
    expect(normalizeSoundSettings({ volume: 2, enabled: false })).toEqual({
      ...DEFAULT_SOUND_SETTINGS,
      enabled: false,
      volume: 1,
    })
    expect(normalizeSoundSettings({ volume: -0.5 })).toEqual({
      ...DEFAULT_SOUND_SETTINGS,
      volume: 0,
    })
  })

  it('respects mute, zero volume, cue switches, and force preview', () => {
    expect(shouldPlaySoundCue('step', { ...DEFAULT_SOUND_SETTINGS, enabled: false })).toBe(false)
    expect(shouldPlaySoundCue('step', { ...DEFAULT_SOUND_SETTINGS, volume: 0 })).toBe(false)
    expect(shouldPlaySoundCue('step', { ...DEFAULT_SOUND_SETTINGS, onStepDone: false })).toBe(false)
    expect(shouldPlaySoundCue('step', { ...DEFAULT_SOUND_SETTINGS, enabled: false }, true)).toBe(
      true,
    )
    expect(shouldPlaySoundCue('incoming', DEFAULT_SOUND_SETTINGS)).toBe(true)
  })
})
