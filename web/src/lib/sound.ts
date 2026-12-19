export interface SoundSettings {
  enabled: boolean
  volume: number
  onIncoming: boolean
  onStepDone: boolean
  onAllClear: boolean
}

export type SoundCue = 'incoming' | 'incoming_urgent' | 'step' | 'clear'

export const DEFAULT_SOUND_SETTINGS: SoundSettings = {
  enabled: true,
  volume: 0.55,
  onIncoming: true,
  onStepDone: true,
  onAllClear: true,
}

const SOUND_STORAGE_KEY = 'agent-bench:sound-settings'

/**
 * 规范化音效设置，保证音量处于 [0, 1] 区间。
 */
export function normalizeSoundSettings(raw: Partial<SoundSettings> | null | undefined): SoundSettings {
  const base = DEFAULT_SOUND_SETTINGS
  if (!raw || typeof raw !== 'object') {
    return { ...base }
  }
  const vol = typeof raw.volume === 'number' && Number.isFinite(raw.volume)
    ? Math.max(0, Math.min(1, Number(raw.volume.toFixed(2))))
    : base.volume
  return {
    enabled: typeof raw.enabled === 'boolean' ? raw.enabled : base.enabled,
    volume: vol,
    onIncoming: typeof raw.onIncoming === 'boolean' ? raw.onIncoming : base.onIncoming,
    onStepDone: typeof raw.onStepDone === 'boolean' ? raw.onStepDone : base.onStepDone,
    onAllClear: typeof raw.onAllClear === 'boolean' ? raw.onAllClear : base.onAllClear,
  }
}

export function loadSoundSettings(): SoundSettings {
  if (typeof window === 'undefined') {
    return { ...DEFAULT_SOUND_SETTINGS }
  }
  try {
    const raw = window.localStorage.getItem(SOUND_STORAGE_KEY)
    if (!raw) {
      return { ...DEFAULT_SOUND_SETTINGS }
    }
    return normalizeSoundSettings(JSON.parse(raw) as Partial<SoundSettings>)
  } catch {
    return { ...DEFAULT_SOUND_SETTINGS }
  }
}

export function saveSoundSettings(settings: SoundSettings): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.setItem(SOUND_STORAGE_KEY, JSON.stringify(normalizeSoundSettings(settings)))
  } catch {
    // ignore storage restriction
  }
}

/**
 * 判断某个场景音效在当前设置下是否应当播放。
 */
export function shouldPlaySoundCue(
  cue: SoundCue,
  settings: SoundSettings,
  force = false,
): boolean {
  if (force) {
    return settings.volume > 0
  }
  if (!settings.enabled || settings.volume <= 0) {
    return false
  }
  switch (cue) {
    case 'incoming':
    case 'incoming_urgent':
      return settings.onIncoming
    case 'step':
      return settings.onStepDone
    case 'clear':
      return settings.onAllClear
  }
}

let sharedAudioCtx: AudioContext | null = null

function getAudioContext(): AudioContext | null {
  if (typeof window === 'undefined') {
    return null
  }
  const Ctor =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
  if (!Ctor) {
    return null
  }
  if (!sharedAudioCtx) {
    sharedAudioCtx = new Ctor()
  }
  if (sharedAudioCtx.state === 'suspended') {
    void sharedAudioCtx.resume().catch(() => {
      // autoplay blocked until next user gesture
    })
  }
  return sharedAudioCtx
}

/**
 * 在用户首次点击或按键交互时解锁浏览器 AudioContext，确保后续 SSE 来任务时能顺利发声。
 */
export function unlockAudioContext(): void {
  void getAudioContext()
}

interface ToneSpec {
  freq: number
  endFreq?: number
  delay: number
  duration: number
  gain: number
  type: OscillatorType
}

function scheduleTones(ctx: AudioContext, tones: ToneSpec[], masterVolume: number): void {
  const now = ctx.currentTime + 0.008
  const master = Math.max(0.01, Math.min(1, masterVolume)) * 0.28

  for (const t of tones) {
    const osc = ctx.createOscillator()
    const amp = ctx.createGain()
    osc.type = t.type
    osc.frequency.setValueAtTime(t.freq, now + t.delay)
    if (t.endFreq && t.endFreq !== t.freq) {
      osc.frequency.exponentialRampToValueAtTime(t.endFreq, now + t.delay + t.duration)
    }

    const peak = Math.max(0.0005, master * t.gain)
    amp.gain.setValueAtTime(0.0001, now + t.delay)
    amp.gain.linearRampToValueAtTime(peak, now + t.delay + 0.012)
    amp.gain.exponentialRampToValueAtTime(0.0001, now + t.delay + t.duration)

    osc.connect(amp)
    amp.connect(ctx.destination)
    osc.start(now + t.delay)
    osc.stop(now + t.delay + t.duration + 0.02)
  }
}

/**
 * 播放零依赖 Web Audio 程序化合成音效：
 * - incoming：清脆柔和双音风铃（E5 -> A5）
 * - incoming_urgent：紧急/转人工三音上扬提示（E5 -> G#5 -> B5）
 * - step：完成单条时的极轻短促落子触觉音（~60ms），连审顺滑不吵耳
 * - clear：全部任务清零时的温暖上行大三和弦琶音（C5 -> E5 -> G5 -> C6）
 */
export function playSoundCue(
  cue: SoundCue,
  settings: SoundSettings,
  force = false,
): boolean {
  if (!shouldPlaySoundCue(cue, settings, force)) {
    return false
  }
  const ctx = getAudioContext()
  if (!ctx) {
    return false
  }

  const vol = force && settings.volume <= 0 ? 0.55 : settings.volume

  switch (cue) {
    case 'incoming':
      scheduleTones(
        ctx,
        [
          { freq: 659.25, delay: 0, duration: 0.22, gain: 0.8, type: 'sine' },
          { freq: 880.0, delay: 0.11, duration: 0.34, gain: 0.9, type: 'triangle' },
        ],
        vol,
      )
      break

    case 'incoming_urgent':
      scheduleTones(
        ctx,
        [
          { freq: 659.25, delay: 0, duration: 0.16, gain: 0.85, type: 'triangle' },
          { freq: 830.61, delay: 0.09, duration: 0.18, gain: 0.9, type: 'triangle' },
          { freq: 987.77, delay: 0.18, duration: 0.34, gain: 0.95, type: 'sine' },
        ],
        vol,
      )
      break

    case 'step':
      scheduleTones(
        ctx,
        [
          { freq: 520, endFreq: 690, delay: 0, duration: 0.065, gain: 0.55, type: 'triangle' },
        ],
        vol,
      )
      break

    case 'clear':
      scheduleTones(
        ctx,
        [
          { freq: 523.25, delay: 0, duration: 0.24, gain: 0.72, type: 'sine' },
          { freq: 659.25, delay: 0.075, duration: 0.26, gain: 0.78, type: 'sine' },
          { freq: 783.99, delay: 0.15, duration: 0.3, gain: 0.84, type: 'triangle' },
          { freq: 1046.5, delay: 0.23, duration: 0.52, gain: 0.92, type: 'sine' },
          { freq: 783.99, delay: 0.23, duration: 0.45, gain: 0.36, type: 'sine' },
        ],
        vol,
      )
      break
  }

  return true
}
