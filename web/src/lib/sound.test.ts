import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  computeSynthMasterGain,
  DEFAULT_SOUND_SETTINGS,
  normalizeSoundSettings,
  shouldPlaySoundCue,
} from './sound'

interface MockAudioContextHandle {
  state: AudioContextState | 'interrupted'
  currentTime: number
  destination: object
  resume: ReturnType<typeof vi.fn>
  close: ReturnType<typeof vi.fn>
  createOscillator: ReturnType<typeof vi.fn>
  createGain: ReturnType<typeof vi.fn>
  createDynamicsCompressor: ReturnType<typeof vi.fn>
  oscillatorsStarted: number
}

function createMockAudioContext(
  initialState: AudioContextState | 'interrupted',
  onResume?: (ctx: MockAudioContextHandle) => Promise<void>,
): MockAudioContextHandle {
  const ctx: MockAudioContextHandle = {
    state: initialState,
    currentTime: 1,
    destination: {},
    oscillatorsStarted: 0,
    resume: vi.fn(),
    close: vi.fn().mockResolvedValue(undefined),
    createOscillator: vi.fn(() => ({
      type: 'sine',
      frequency: {
        setValueAtTime: vi.fn(),
        exponentialRampToValueAtTime: vi.fn(),
      },
      connect: vi.fn(),
      start: vi.fn(() => {
        ctx.oscillatorsStarted += 1
      }),
      stop: vi.fn(),
    })),
    createGain: vi.fn(() => ({
      gain: {
        setValueAtTime: vi.fn(),
        linearRampToValueAtTime: vi.fn(),
        exponentialRampToValueAtTime: vi.fn(),
      },
      connect: vi.fn(),
    })),
    createDynamicsCompressor: vi.fn(() => ({
      threshold: { setValueAtTime: vi.fn() },
      knee: { setValueAtTime: vi.fn() },
      ratio: { setValueAtTime: vi.fn() },
      attack: { setValueAtTime: vi.fn() },
      release: { setValueAtTime: vi.fn() },
      connect: vi.fn(),
    })),
  }
  ctx.resume.mockImplementation(() => {
    if (onResume) {
      return onResume(ctx)
    }
    ctx.state = 'running'
    return Promise.resolve()
  })
  return ctx
}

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

describe('macOS WebKit AudioContext recovery', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.resetModules()
  })

  it('resumes an interrupted AudioContext before scheduling clear tones', async () => {
    vi.resetModules()
    const ctx = createMockAudioContext('interrupted')
    vi.stubGlobal('window', {
      location: { search: '' },
      AudioContext: vi.fn(function mockAudioContext() {
        return ctx
      }),
    })

    const { playSoundCue } = await import('./sound')
    expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, false, 'firework')).toBe(true)
    await Promise.resolve()

    expect(ctx.resume).toHaveBeenCalled()
    expect(ctx.oscillatorsStarted).toBeGreaterThan(0)
  })

  it('recreates AudioContext when macOS WebKit remains stuck in interrupted state', async () => {
    vi.resetModules()
    const stuck = createMockAudioContext('interrupted', async () => {
      // 模拟 macOS 休眠/音频路由切换后 resume() 未能脱离 interrupted
    })
    const fresh = createMockAudioContext('running')
    const ctor = vi
      .fn()
      .mockImplementationOnce(function firstAudioContext() {
        return stuck
      })
      .mockImplementationOnce(function secondAudioContext() {
        return fresh
      })
    vi.stubGlobal('window', { location: { search: '' }, AudioContext: ctor })

    const { playSoundCue } = await import('./sound')
    expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, false, 'confetti')).toBe(true)
    await Promise.resolve()

    expect(stuck.close).toHaveBeenCalledTimes(1)
    expect(ctor).toHaveBeenCalledTimes(2)
    expect(fresh.oscillatorsStarted).toBeGreaterThan(0)
  })

  it('recreates AudioContext automatically if the shared instance is closed', async () => {
    vi.resetModules()
    const firstCtx = createMockAudioContext('running')
    const freshCtx = createMockAudioContext('running')
    const ctor = vi
      .fn()
      .mockImplementationOnce(function firstAudioContext() {
        return firstCtx
      })
      .mockImplementationOnce(function secondAudioContext() {
        return freshCtx
      })
    vi.stubGlobal('window', { location: { search: '' }, AudioContext: ctor })

    const { unlockAudioContext, playSoundCue } = await import('./sound')
    unlockAudioContext()
    firstCtx.state = 'closed'
    expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS)).toBe(true)

    expect(ctor).toHaveBeenCalledTimes(2)
    expect(freshCtx.oscillatorsStarted).toBeGreaterThan(0)
  })
})
