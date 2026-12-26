import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  computeSynthMasterGain,
  DEFAULT_SOUND_SETTINGS,
  normalizeSoundSettings,
  renderTonesToWavDataUrl,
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
    await Promise.resolve()

    expect(ctx.resume).toHaveBeenCalledTimes(1)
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
    await Promise.resolve()

    expect(stuck.close).toHaveBeenCalledTimes(1)
    expect(ctor).toHaveBeenCalledTimes(2)
    expect(fresh.oscillatorsStarted).toBeGreaterThan(0)
  })

  it('recreates AudioContext when resume hangs indefinitely or stays suspended', async () => {
    vi.useFakeTimers()
    try {
      vi.resetModules()
      const hung = createMockAudioContext('suspended', () => new Promise<void>(() => undefined))
      const fresh = createMockAudioContext('running')
      const ctor = vi
        .fn()
        .mockImplementationOnce(function firstAudioContext() {
          return hung
        })
        .mockImplementationOnce(function secondAudioContext() {
          return fresh
        })
      vi.stubGlobal('window', { location: { search: '' }, AudioContext: ctor })

      const { playSoundCue } = await import('./sound')
      expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, true, 'meteors')).toBe(true)
      await vi.advanceTimersByTimeAsync(400)

      expect(hung.close).toHaveBeenCalledTimes(1)
      expect(ctor).toHaveBeenCalledTimes(2)
      expect(fresh.oscillatorsStarted).toBeGreaterThan(0)
    } finally {
      vi.useRealTimers()
    }
  })

  it('recreates AudioContext when running state has a frozen currentTime clock', async () => {
    vi.useFakeTimers()
    try {
      vi.resetModules()
      const frozen = createMockAudioContext('running')
      const fresh = createMockAudioContext('running')
      const ctor = vi
        .fn()
        .mockImplementationOnce(function firstAudioContext() {
          return frozen
        })
        .mockImplementationOnce(function secondAudioContext() {
          return fresh
        })
      vi.stubGlobal('window', { location: { search: '' }, AudioContext: ctor })

      const { playSoundCue } = await import('./sound')
      expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, true, 'confetti')).toBe(true)
      expect(frozen.createDynamicsCompressor).toHaveBeenCalledTimes(1)

      // 经过 300ms 真实时间后 currentTime 仍停留在 1，判定为 WKWebView 僵死时钟并自动重建
      vi.advanceTimersByTime(300)
      expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, true, 'ripples')).toBe(true)

      expect(frozen.close).toHaveBeenCalledTimes(1)
      expect(ctor).toHaveBeenCalledTimes(2)
      expect(fresh.oscillatorsStarted).toBeGreaterThan(0)
    } finally {
      vi.useRealTimers()
    }
  })

  it('reuses a single DynamicsCompressorNode per healthy AudioContext', async () => {
    vi.resetModules()
    const ctx = createMockAudioContext('running')
    vi.stubGlobal('window', {
      location: { search: '' },
      AudioContext: vi.fn(function mockAudioContext() {
        return ctx
      }),
    })

    const { playSoundCue } = await import('./sound')
    expect(playSoundCue('step', DEFAULT_SOUND_SETTINGS)).toBe(true)
    ctx.currentTime += 0.5
    expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, true, 'firework')).toBe(true)

    expect(ctx.createDynamicsCompressor).toHaveBeenCalledTimes(1)
    expect(ctx.oscillatorsStarted).toBeGreaterThan(2)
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

describe('PCM WAV HTMLAudioElement playback and fallback', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.resetModules()
  })

  it('renders a valid non-silent RIFF WAVE data URL for synth tones', () => {
    const url = renderTonesToWavDataUrl([
      { freq: 523.25, delay: 0, duration: 0.12, gain: 0.8, type: 'sine' },
      { freq: 783.99, endFreq: 1046.5, delay: 0.05, duration: 0.15, gain: 0.85, type: 'triangle' },
    ])
    expect(url.startsWith('data:audio/wav;base64,')).toBe(true)
    const raw = atob(url.slice('data:audio/wav;base64,'.length))
    expect(raw.slice(0, 4)).toBe('RIFF')
    expect(raw.slice(8, 12)).toBe('WAVE')
    expect(raw.length).toBeGreaterThan(44 + 4000)

    let peakAbs = 0
    for (let i = 44; i + 1 < raw.length; i += 2) {
      const lo = raw.charCodeAt(i)
      const hi = raw.charCodeAt(i + 1)
      let sample = (hi << 8) | lo
      if (sample >= 0x8000) {
        sample -= 0x10000
      }
      peakAbs = Math.max(peakAbs, Math.abs(sample))
    }
    expect(peakAbs).toBeGreaterThan(3000)
  })

  it('plays distinct cached WAV data URLs per clear variant via Audio and falls back to WebAudio on rejection', async () => {
    vi.resetModules()
    const playedUrls: string[] = []
    const playedVolumes: number[] = []
    let rejectNextPlay = false
    const audioCtor = vi.fn(function mockAudio(src: string) {
      const listeners = new Map<string, () => void>()
      const instance = {
        src,
        volume: 1,
        addEventListener: vi.fn((event: string, cb: () => void) => {
          listeners.set(event, cb)
        }),
        play: vi.fn(() => {
          playedUrls.push(src)
          playedVolumes.push(instance.volume)
          if (rejectNextPlay) {
            return Promise.reject(new Error('NotAllowedError'))
          }
          listeners.get('ended')?.()
          return Promise.resolve()
        }),
      }
      return instance
    })
    const ctx = createMockAudioContext('running')
    vi.stubGlobal('Audio', audioCtor)
    vi.stubGlobal('window', {
      location: { search: '' },
      AudioContext: vi.fn(function mockAudioContext() {
        return ctx
      }),
    })

    const { playSoundCue } = await import('./sound')
    expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, true, 'firework')).toBe(true)
    expect(playSoundCue('clear', DEFAULT_SOUND_SETTINGS, undefined, true, 'ripples')).toBe(true)

    expect(playedUrls).toHaveLength(2)
    expect(playedUrls[0]).toMatch(/^data:audio\/wav;base64,/)
    expect(playedUrls[1]).toMatch(/^data:audio\/wav;base64,/)
    expect(playedUrls[0]).not.toBe(playedUrls[1])
    expect(playedVolumes[0]).toBeGreaterThan(0.2)
    expect(ctx.oscillatorsStarted).toBe(0)

    // 浏览器自动播放拦截 Audio.play() 时应无缝回退到 Web Audio
    rejectNextPlay = true
    expect(playSoundCue('incoming', DEFAULT_SOUND_SETTINGS)).toBe(true)
    await Promise.resolve()
    await Promise.resolve()
    expect(ctx.oscillatorsStarted).toBeGreaterThan(0)
  })
})
