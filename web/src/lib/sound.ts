import { t } from '../i18n'
import { storageKey } from './brand'
import type { BuiltinSoundPreset, SoundAsset } from './types'

export interface SoundSettings {
  enabled: boolean
  volume: number
  onIncoming: boolean
  onStepDone: boolean
  onAllClear: boolean
}

export type SoundCue = 'incoming' | 'incoming_urgent' | 'step' | 'clear'

export type ClearSoundVariant = 'confetti' | 'firework' | 'ripples' | 'meteors'

export const BUILTIN_SOUND_PRESETS: readonly {
  key: BuiltinSoundPreset
  label: string
  desc: string
}[] = [
  {
    key: 'chime',
    get label() {
      return t('sound.presets.chimeLabel')
    },
    get desc() {
      return t('sound.presets.chimeDesc')
    },
  },
  {
    key: 'wood',
    get label() {
      return t('sound.presets.woodLabel')
    },
    get desc() {
      return t('sound.presets.woodDesc')
    },
  },
  {
    key: 'arcade',
    get label() {
      return t('sound.presets.arcadeLabel')
    },
    get desc() {
      return t('sound.presets.arcadeDesc')
    },
  },
  {
    key: 'soft',
    get label() {
      return t('sound.presets.softLabel')
    },
    get desc() {
      return t('sound.presets.softDesc')
    },
  },
]

export const DEFAULT_SOUND_SETTINGS: SoundSettings = {
  enabled: true,
  volume: 0.55,
  onIncoming: true,
  onStepDone: true,
  onAllClear: true,
}

const SOUND_STORAGE_KEY = storageKey('sound-settings')
const SOUND_DEDUP_STORAGE_KEY = storageKey('last-sound-events')

/**
 * 跨窗口短时间窗口去重锁（基于同源 localStorage）：
 * 桌面主窗与独立置顶浮窗共享 127.0.0.1 网关源，同一条 item.created / notice.created
 * 事件在 windowMs（默认 5 秒）内只允许第一个抢占成功的窗口发声，避免双响回音。
 */
export function claimSoundEvent(eventKey: string, windowMs = 5000, now = Date.now()): boolean {
  const key = eventKey.trim()
  if (!key) {
    return true
  }
  if (typeof window === 'undefined' || !window.localStorage) {
    return true
  }
  try {
    const raw = window.localStorage.getItem(SOUND_DEDUP_STORAGE_KEY)
    const map: Record<string, number> = raw ? (JSON.parse(raw) as Record<string, number>) : {}
    const next: Record<string, number> = {}
    for (const [k, ts] of Object.entries(map)) {
      if (typeof ts === 'number' && now - ts < Math.max(windowMs, 10000)) {
        next[k] = ts
      }
    }
    const prevTs = next[key]
    if (typeof prevTs === 'number' && now - prevTs < windowMs) {
      return false
    }
    next[key] = now
    // 最多保留最近 24 个事件键，避免 localStorage 无限增长
    const entries = Object.entries(next)
      .sort((a, b) => b[1] - a[1])
      .slice(0, 24)
    window.localStorage.setItem(
      SOUND_DEDUP_STORAGE_KEY,
      JSON.stringify(Object.fromEntries(entries)),
    )
    return true
  } catch {
    return true
  }
}

/**
 * 规范化音效设置，保证音量处于 [0, 1] 区间。
 */
export function normalizeSoundSettings(
  raw: Partial<SoundSettings> | null | undefined,
): SoundSettings {
  const base = DEFAULT_SOUND_SETTINGS
  if (!raw || typeof raw !== 'object') {
    return { ...base }
  }
  const vol =
    typeof raw.volume === 'number' && Number.isFinite(raw.volume)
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
export function shouldPlaySoundCue(cue: SoundCue, settings: SoundSettings, force = false): boolean {
  if (force) {
    return true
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

/**
 * 解析自定义音效资产对应的浏览器可播放地址。
 */
export function resolveCustomSoundUrl(asset?: SoundAsset): string | null {
  if (!asset) {
    return null
  }
  if (asset.source === 'blob' && asset.blob_id) {
    return `/api/blobs/${encodeURIComponent(asset.blob_id)}`
  }
  if (asset.source === 'url' && asset.url && /^https?:\/\//i.test(asset.url)) {
    return asset.url
  }
  return null
}

type ExtendedAudioContextState = AudioContextState | 'interrupted'

const AUDIO_RESUME_TIMEOUT_MS = 350
const FROZEN_CLOCK_WINDOW_MS = 250
const ACTIVE_AUDIO_FALLBACK_CLEANUP_MS = 8000
const WAV_SAMPLE_RATE = 22050

let sharedAudioCtx: AudioContext | null = null
let lastScheduledClock: { ctx: AudioContext; time: number; wallMs: number } | null = null
const limiterByContext = new WeakMap<AudioContext, AudioNode>()
const activeAudioElements = new Set<HTMLAudioElement>()
const synthWavCache = new Map<string, string>()

function getAudioContextState(ctx: AudioContext): ExtendedAudioContextState {
  return ctx.state as ExtendedAudioContextState
}

function isAudioContextRunning(ctx: AudioContext): boolean {
  return getAudioContextState(ctx) === 'running'
}

function isAudioContextClosed(ctx: AudioContext): boolean {
  return getAudioContextState(ctx) === 'closed'
}

function discardAudioContext(ctx: AudioContext | null): void {
  if (!ctx) {
    return
  }
  if (sharedAudioCtx === ctx) {
    sharedAudioCtx = null
  }
  if (lastScheduledClock?.ctx === ctx) {
    lastScheduledClock = null
  }
  if (typeof ctx.close === 'function' && !isAudioContextClosed(ctx)) {
    void ctx.close().catch(() => undefined)
  }
}

function isAudioContextClockFrozen(ctx: AudioContext): boolean {
  if (!lastScheduledClock || lastScheduledClock.ctx !== ctx) {
    return false
  }
  const elapsedMs = Date.now() - lastScheduledClock.wallMs
  return elapsedMs >= FROZEN_CLOCK_WINDOW_MS && ctx.currentTime <= lastScheduledClock.time + 0.001
}

function createFreshAudioContext(): AudioContext | null {
  if (typeof window === 'undefined') {
    return null
  }
  const Ctor =
    window.AudioContext ||
    (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
  if (!Ctor) {
    return null
  }
  sharedAudioCtx = new Ctor()
  return sharedAudioCtx
}

function getAudioContext(autoResume = true): AudioContext | null {
  if (typeof window === 'undefined') {
    return null
  }
  if (
    sharedAudioCtx &&
    (isAudioContextClosed(sharedAudioCtx) || isAudioContextClockFrozen(sharedAudioCtx))
  ) {
    discardAudioContext(sharedAudioCtx)
  }
  if (!sharedAudioCtx) {
    if (!createFreshAudioContext()) {
      return null
    }
  }
  const ctx = sharedAudioCtx
  if (!ctx) {
    return null
  }
  if (autoResume && !isAudioContextRunning(ctx)) {
    void ctx.resume().catch(() => {
      // autoplay blocked until next user gesture
    })
  }
  return ctx
}

/**
 * 在用户点击、按键或页面回到前台时解锁/唤醒 AudioContext（兼容 macOS WebKit 的 suspended 与 interrupted 状态），
 * 确保后续异步提交回调与 SSE 来任务时都能顺利发声。
 */
export function unlockAudioContext(): void {
  if (
    sharedAudioCtx &&
    isAudioContextRunning(sharedAudioCtx) &&
    !isAudioContextClockFrozen(sharedAudioCtx)
  ) {
    return
  }
  void getAudioContext(true)
}

interface ToneSpec {
  freq: number
  endFreq?: number
  delay: number
  duration: number
  gain: number
  type: OscillatorType
}

/**
 * 将 [0, 1] 线性音量滑块映射为符合人耳听感层次的 Web Audio 合成增益。
 * 旧实现采用 vol * 0.28 导致即使 100% 音量也偏轻且 55%→100% 听感差异微弱；
 * 改为 1.6 幂次曲线并配合软限幅压缩器，保证低音量克制、高音量清晰且和弦不破音。
 */
export function computeSynthMasterGain(masterVolume: number): number {
  const clamped = Math.max(0, Math.min(1, Number.isFinite(masterVolume) ? masterVolume : 0))
  if (clamped <= 0) {
    return 0
  }
  return Math.max(0.02, clamped ** 1.6 * 0.82)
}

function getLimiterOutputNode(ctx: AudioContext, now: number): AudioNode {
  const cached = limiterByContext.get(ctx)
  if (cached) {
    return cached
  }
  // 每个 AudioContext 复用单个软限幅压缩器，避免每次播报持续泄漏常驻节点
  if (typeof ctx.createDynamicsCompressor === 'function') {
    const limiter = ctx.createDynamicsCompressor()
    limiter.threshold.setValueAtTime(-6, now)
    limiter.knee.setValueAtTime(12, now)
    limiter.ratio.setValueAtTime(8, now)
    limiter.attack.setValueAtTime(0.003, now)
    limiter.release.setValueAtTime(0.12, now)
    limiter.connect(ctx.destination)
    limiterByContext.set(ctx, limiter)
    return limiter
  }
  return ctx.destination
}

function scheduleTones(ctx: AudioContext, tones: ToneSpec[], masterVolume: number): void {
  const master = computeSynthMasterGain(masterVolume)
  if (master <= 0) {
    return
  }
  const now = ctx.currentTime + 0.008
  const outputNode = getLimiterOutputNode(ctx, now)

  for (const t of tones) {
    const osc = ctx.createOscillator()
    const amp = ctx.createGain()
    osc.type = t.type
    osc.frequency.setValueAtTime(t.freq, now + t.delay)
    if (t.endFreq && t.endFreq !== t.freq) {
      osc.frequency.exponentialRampToValueAtTime(t.endFreq, now + t.delay + t.duration)
    }

    const peak = Math.max(0.0005, Math.min(0.95, master * t.gain))
    amp.gain.setValueAtTime(0.0001, now + t.delay)
    amp.gain.linearRampToValueAtTime(peak, now + t.delay + 0.01)
    amp.gain.exponentialRampToValueAtTime(0.0001, now + t.delay + t.duration)

    osc.connect(amp)
    amp.connect(outputNode)
    osc.start(now + t.delay)
    osc.stop(now + t.delay + t.duration + 0.02)
  }

  lastScheduledClock = {
    ctx,
    time: ctx.currentTime,
    wallMs: Date.now(),
  }
}

function bytesToBase64(bytes: Uint8Array): string {
  const chunkSize = 0x8000
  const parts: string[] = []
  for (let i = 0; i < bytes.length; i += chunkSize) {
    const slice = bytes.subarray(i, i + chunkSize)
    parts.push(String.fromCharCode(...slice))
  }
  return btoa(parts.join(''))
}

function sampleOscillatorWave(type: OscillatorType, phase: number): number {
  if (type === 'triangle') {
    return (2 / Math.PI) * Math.asin(Math.sin(phase))
  }
  if (type === 'square') {
    // 有限次奇次谐波近似方波，保留街机质感同时降低 22kHz 下的混叠毛刺
    return (4 / Math.PI) * (Math.sin(phase) + Math.sin(3 * phase) / 3 + Math.sin(5 * phase) / 5)
  }
  return Math.sin(phase)
}

/**
 * 将一组 ToneSpec 离线合成为 16-bit 单声道 PCM WAV Data URL：
 * 在 macOS WKWebView 中，HTMLAudioElement 走 AVFoundation/CoreMedia 且直接受
 * EnableAutoplayWithoutUserAction 保护，可彻底规避长生命周期 Web Audio AudioContext
 * 在窗口隐藏、系统休眠或音频路由切换后出现 interrupted/resume 挂起/currentTime 冻结的问题。
 */
export function renderTonesToWavDataUrl(
  tones: readonly ToneSpec[],
  sampleRate = WAV_SAMPLE_RATE,
): string {
  let maxEndSec = 0
  for (const t of tones) {
    maxEndSec = Math.max(maxEndSec, t.delay + t.duration)
  }
  const totalSec = Math.max(0.05, maxEndSec + 0.04)
  const numSamples = Math.ceil(totalSec * sampleRate)
  const mix = new Float32Array(numSamples)

  for (const t of tones) {
    const startIdx = Math.max(0, Math.floor(t.delay * sampleRate))
    const lenSamples = Math.max(1, Math.floor(t.duration * sampleRate))
    const attackSamples = Math.max(1, Math.min(lenSamples, Math.floor(0.01 * sampleRate)))
    const decaySamples = Math.max(1, lenSamples - attackSamples)
    const hasSweep = Boolean(t.endFreq && t.endFreq !== t.freq)
    const freqRatio = hasSweep && t.endFreq ? t.endFreq / t.freq : 1
    let phase = 0

    for (let i = 0; i < lenSamples; i++) {
      const idx = startIdx + i
      if (idx >= numSamples) {
        break
      }
      const u = i / sampleRate
      const freq = hasSweep ? t.freq * freqRatio ** (u / t.duration) : t.freq
      phase += (2 * Math.PI * freq) / sampleRate
      const env =
        i < attackSamples
          ? 0.0001 + (1 - 0.0001) * (i / attackSamples)
          : 0.0001 ** ((i - attackSamples) / decaySamples)
      mix[idx] += sampleOscillatorWave(t.type, phase) * env * t.gain * 0.62
    }
  }

  const dataByteLen = numSamples * 2
  const buf = new ArrayBuffer(44 + dataByteLen)
  const view = new DataView(buf)
  const writeAscii = (offset: number, text: string) => {
    for (let i = 0; i < text.length; i++) {
      view.setUint8(offset + i, text.charCodeAt(i))
    }
  }

  writeAscii(0, 'RIFF')
  view.setUint32(4, 36 + dataByteLen, true)
  writeAscii(8, 'WAVE')
  writeAscii(12, 'fmt ')
  view.setUint32(16, 16, true) // PCM chunk size
  view.setUint16(20, 1, true) // PCM format
  view.setUint16(22, 1, true) // mono
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true) // byte rate
  view.setUint16(32, 2, true) // block align
  view.setUint16(34, 16, true) // bits per sample
  writeAscii(36, 'data')
  view.setUint32(40, dataByteLen, true)

  const normTanh = Math.tanh(1.15)
  for (let i = 0; i < numSamples; i++) {
    const softClipped = Math.tanh(mix[i] * 1.15) / normTanh
    const clamped = Math.max(-1, Math.min(1, softClipped))
    view.setInt16(44 + i * 2, Math.round(clamped * 32767), true)
  }

  return `data:audio/wav;base64,${bytesToBase64(new Uint8Array(buf))}`
}

function getCachedBuiltinWavUrl(
  cue: SoundCue,
  preset: BuiltinSoundPreset,
  clearVariant?: ClearSoundVariant,
): string {
  const key = `${preset}:${cue}:${cue === 'clear' && clearVariant ? clearVariant : 'default'}`
  const existing = synthWavCache.get(key)
  if (existing) {
    return existing
  }
  const tones =
    cue === 'clear' && clearVariant
      ? getClearVariantTones(preset, clearVariant)
      : getPresetTones(cue, preset)
  const url = renderTonesToWavDataUrl(tones)
  synthWavCache.set(key, url)
  return url
}

function playManagedAudioElement(url: string, volume: number, onFailure?: () => void): boolean {
  if (typeof Audio === 'undefined') {
    return false
  }
  const clampedVol = Math.max(0, Math.min(1, Number.isFinite(volume) ? volume : 0))
  if (clampedVol <= 0) {
    return false
  }
  try {
    const audio = new Audio(url)
    audio.volume = clampedVol
    // 强引用托管直到播放结束或报错，防止 WebKit 在短提示音播完前 GC 回收局部 Audio 实例
    activeAudioElements.add(audio)

    let settled = false
    let cleanupTimer: ReturnType<typeof setTimeout> | null = null
    const release = () => {
      activeAudioElements.delete(audio)
      if (cleanupTimer !== null) {
        clearTimeout(cleanupTimer)
        cleanupTimer = null
      }
    }
    const triggerFailure = () => {
      if (settled) {
        return
      }
      settled = true
      release()
      onFailure?.()
    }
    const triggerEnded = () => {
      if (settled) {
        return
      }
      settled = true
      release()
    }

    if (typeof audio.addEventListener === 'function') {
      audio.addEventListener('ended', triggerEnded, { once: true })
      audio.addEventListener('error', triggerFailure, { once: true })
    }
    cleanupTimer = setTimeout(release, ACTIVE_AUDIO_FALLBACK_CLEANUP_MS)

    const playResult = audio.play()
    if (playResult && typeof playResult.then === 'function') {
      void playResult.catch(() => {
        triggerFailure()
      })
    }
    return true
  } catch {
    return false
  }
}

function resumeContextWithTimeout(
  ctx: AudioContext,
  timeoutMs = AUDIO_RESUME_TIMEOUT_MS,
): Promise<boolean> {
  return new Promise((resolve) => {
    let done = false
    const finish = (ok: boolean) => {
      if (done) {
        return
      }
      done = true
      clearTimeout(timer)
      resolve(ok)
    }
    const timer = setTimeout(() => {
      finish(false)
    }, timeoutMs)

    void ctx
      .resume()
      .then(() => {
        finish(isAudioContextRunning(ctx))
      })
      .catch(() => {
        finish(false)
      })
  })
}

function getPresetTones(cue: SoundCue, preset: BuiltinSoundPreset): ToneSpec[] {
  if (preset === 'wood') {
    switch (cue) {
      case 'incoming':
        return [
          { freq: 440, endFreq: 420, delay: 0, duration: 0.09, gain: 0.85, type: 'triangle' },
          { freq: 587.33, endFreq: 560, delay: 0.09, duration: 0.12, gain: 0.9, type: 'triangle' },
        ]
      case 'incoming_urgent':
        return [
          { freq: 523.25, delay: 0, duration: 0.08, gain: 0.9, type: 'triangle' },
          { freq: 659.25, delay: 0.08, duration: 0.08, gain: 0.9, type: 'triangle' },
          { freq: 783.99, delay: 0.16, duration: 0.14, gain: 0.95, type: 'triangle' },
        ]
      case 'step':
        return [
          { freq: 392, endFreq: 480, delay: 0, duration: 0.085, gain: 0.78, type: 'triangle' },
        ]
      case 'clear':
        return [
          { freq: 440, delay: 0, duration: 0.11, gain: 0.78, type: 'triangle' },
          { freq: 554.37, delay: 0.07, duration: 0.12, gain: 0.82, type: 'triangle' },
          { freq: 659.25, delay: 0.14, duration: 0.15, gain: 0.86, type: 'triangle' },
          { freq: 880, delay: 0.21, duration: 0.26, gain: 0.9, type: 'sine' },
        ]
    }
  }

  if (preset === 'arcade') {
    switch (cue) {
      case 'incoming':
        return [
          { freq: 587.33, delay: 0, duration: 0.09, gain: 0.55, type: 'square' },
          { freq: 880, delay: 0.09, duration: 0.14, gain: 0.6, type: 'square' },
        ]
      case 'incoming_urgent':
        return [
          { freq: 659.25, delay: 0, duration: 0.07, gain: 0.58, type: 'square' },
          { freq: 880, delay: 0.07, duration: 0.07, gain: 0.58, type: 'square' },
          { freq: 1174.66, delay: 0.14, duration: 0.16, gain: 0.62, type: 'square' },
        ]
      case 'step':
        return [{ freq: 660, endFreq: 990, delay: 0, duration: 0.085, gain: 0.62, type: 'square' }]
      case 'clear':
        return [
          { freq: 523.25, delay: 0, duration: 0.09, gain: 0.55, type: 'square' },
          { freq: 659.25, delay: 0.08, duration: 0.09, gain: 0.55, type: 'square' },
          { freq: 783.99, delay: 0.16, duration: 0.09, gain: 0.58, type: 'square' },
          { freq: 1046.5, delay: 0.24, duration: 0.26, gain: 0.64, type: 'triangle' },
        ]
    }
  }

  if (preset === 'soft') {
    switch (cue) {
      case 'incoming':
        return [
          { freq: 493.88, delay: 0, duration: 0.28, gain: 0.72, type: 'sine' },
          { freq: 659.25, delay: 0.14, duration: 0.42, gain: 0.78, type: 'sine' },
        ]
      case 'incoming_urgent':
        return [
          { freq: 523.25, delay: 0, duration: 0.22, gain: 0.78, type: 'sine' },
          { freq: 659.25, delay: 0.11, duration: 0.22, gain: 0.82, type: 'sine' },
          { freq: 783.99, delay: 0.22, duration: 0.42, gain: 0.85, type: 'sine' },
        ]
      case 'step':
        return [{ freq: 440, endFreq: 520, delay: 0, duration: 0.11, gain: 0.68, type: 'sine' }]
      case 'clear':
        return [
          { freq: 392.0, delay: 0, duration: 0.34, gain: 0.65, type: 'sine' },
          { freq: 493.88, delay: 0.1, duration: 0.36, gain: 0.7, type: 'sine' },
          { freq: 587.33, delay: 0.2, duration: 0.42, gain: 0.74, type: 'sine' },
          { freq: 783.99, delay: 0.3, duration: 0.6, gain: 0.8, type: 'sine' },
        ]
    }
  }

  // 默认 chime（清脆风铃）
  switch (cue) {
    case 'incoming':
      return [
        { freq: 659.25, delay: 0, duration: 0.22, gain: 0.8, type: 'sine' },
        { freq: 880.0, delay: 0.11, duration: 0.34, gain: 0.9, type: 'triangle' },
      ]
    case 'incoming_urgent':
      return [
        { freq: 659.25, delay: 0, duration: 0.16, gain: 0.85, type: 'triangle' },
        { freq: 830.61, delay: 0.09, duration: 0.18, gain: 0.9, type: 'triangle' },
        { freq: 987.77, delay: 0.18, duration: 0.34, gain: 0.95, type: 'sine' },
      ]
    case 'step':
      return [{ freq: 520, endFreq: 690, delay: 0, duration: 0.095, gain: 0.74, type: 'triangle' }]
    case 'clear':
      return [
        { freq: 523.25, delay: 0, duration: 0.24, gain: 0.72, type: 'sine' },
        { freq: 659.25, delay: 0.075, duration: 0.26, gain: 0.78, type: 'sine' },
        { freq: 783.99, delay: 0.15, duration: 0.3, gain: 0.84, type: 'triangle' },
        { freq: 1046.5, delay: 0.23, duration: 0.52, gain: 0.92, type: 'sine' },
        { freq: 783.99, delay: 0.23, duration: 0.45, gain: 0.36, type: 'sine' },
      ]
  }
}

function getClearVariantTones(preset: BuiltinSoundPreset, variant: ClearSoundVariant): ToneSpec[] {
  const baseWave: OscillatorType =
    preset === 'arcade' ? 'square' : preset === 'wood' ? 'triangle' : 'sine'
  const gainScale = preset === 'arcade' ? 0.62 : preset === 'soft' ? 0.78 : 0.9

  switch (variant) {
    case 'firework':
      // 先短促升空音，再绽放明亮高音和弦
      return [
        { freq: 340, endFreq: 760, delay: 0, duration: 0.14, gain: 0.55 * gainScale, type: 'sine' },
        { freq: 880, delay: 0.16, duration: 0.24, gain: 0.85 * gainScale, type: baseWave },
        { freq: 1108.73, delay: 0.19, duration: 0.28, gain: 0.8 * gainScale, type: 'triangle' },
        { freq: 1318.51, delay: 0.23, duration: 0.42, gain: 0.9 * gainScale, type: 'sine' },
      ]
    case 'ripples':
      // 空灵柔和的五度水滴波纹滑音
      return [
        { freq: 587.33, delay: 0, duration: 0.34, gain: 0.72 * gainScale, type: 'sine' },
        { freq: 880.0, delay: 0.14, duration: 0.42, gain: 0.76 * gainScale, type: 'sine' },
        { freq: 1174.66, delay: 0.28, duration: 0.56, gain: 0.82 * gainScale, type: 'sine' },
      ]
    case 'meteors':
      // 星辉划空：轻盈快速上行四音
      return [
        { freq: 783.99, delay: 0, duration: 0.16, gain: 0.72 * gainScale, type: baseWave },
        { freq: 987.77, delay: 0.06, duration: 0.18, gain: 0.78 * gainScale, type: baseWave },
        { freq: 1174.66, delay: 0.12, duration: 0.22, gain: 0.82 * gainScale, type: 'triangle' },
        { freq: 1567.98, delay: 0.18, duration: 0.44, gain: 0.86 * gainScale, type: 'sine' },
      ]
    default:
      return getPresetTones('clear', preset)
  }
}

function playBuiltinWebAudio(
  cue: SoundCue,
  preset: BuiltinSoundPreset,
  volume: number,
  clearVariant?: ClearSoundVariant,
): boolean {
  const ctx = getAudioContext(false)
  if (!ctx) {
    return false
  }
  const tones =
    cue === 'clear' && clearVariant
      ? getClearVariantTones(preset, clearVariant)
      : getPresetTones(cue, preset)
  if (!isAudioContextRunning(ctx)) {
    void resumeContextWithTimeout(ctx).then((resumed) => {
      if (resumed && isAudioContextRunning(ctx)) {
        scheduleTones(ctx, tones, volume)
        return
      }
      // macOS WebKit 在休眠、隐藏或切换音频设备后偶发滞留 interrupted/suspended 或 resume 挂起，
      // 统一丢弃僵死实例并重建一次上下文兜底恢复。
      discardAudioContext(ctx)
      const fresh = createFreshAudioContext()
      if (!fresh) {
        return
      }
      if (isAudioContextRunning(fresh)) {
        scheduleTones(fresh, tones, volume)
        return
      }
      void resumeContextWithTimeout(fresh).then((freshResumed) => {
        if (freshResumed && isAudioContextRunning(fresh)) {
          scheduleTones(fresh, tones, volume)
        }
      })
    })
    return true
  }
  scheduleTones(ctx, tones, volume)
  return true
}

function playBuiltinSynth(
  cue: SoundCue,
  preset: BuiltinSoundPreset,
  volume: number,
  clearVariant?: ClearSoundVariant,
): boolean {
  const master = computeSynthMasterGain(volume)
  if (master <= 0) {
    return false
  }
  // 优先走内存 PCM WAV + HTMLAudioElement（绕过 WKWebView 长期 AudioContext 挂起/冻结缺陷）；
  // 若浏览器策略拦截或运行环境不支持 Audio，则自动无缝回退到加固后的 Web Audio 合成路径。
  if (typeof Audio !== 'undefined') {
    try {
      const wavUrl = getCachedBuiltinWavUrl(cue, preset, clearVariant)
      const elementVol = Math.max(0.02, Math.min(1, master / 0.82))
      const started = playManagedAudioElement(wavUrl, elementVol, () => {
        playBuiltinWebAudio(cue, preset, volume, clearVariant)
      })
      if (started) {
        return true
      }
    } catch {
      // 回退至 Web Audio
    }
  }
  return playBuiltinWebAudio(cue, preset, volume, clearVariant)
}

/**
 * 播放提示音效：
 * - 优先使用用户在服务端绑定的自定义上传音频（blob / url，跨设备同步）；
 * - 若未上传或自定义音频解码失败，自动无缝回退到所选内置合成预设（chime / wood / arcade / soft），
 *   清零场景还会随特效类型（彩带/烟花/水波/流星）自动变化音型。
 */
export function playSoundCue(
  cue: SoundCue,
  settings: SoundSettings,
  serverSounds?: Record<string, SoundAsset>,
  force = false,
  clearVariant?: ClearSoundVariant,
): boolean {
  if (!shouldPlaySoundCue(cue, settings, force)) {
    return false
  }

  const vol = force && settings.volume <= 0 ? 0.55 : settings.volume
  const asset = serverSounds?.[cue]
  const preset: BuiltinSoundPreset = asset?.preset ?? 'chime'
  const customUrl = resolveCustomSoundUrl(asset)

  if (customUrl && typeof Audio !== 'undefined') {
    const started = playManagedAudioElement(customUrl, vol, () => {
      // 自定义文件加载、鉴权或解码失败时自动回退内置音色，确保不错过提醒
      playBuiltinSynth(cue, preset, vol, clearVariant)
    })
    if (started) {
      return true
    }
  }

  return playBuiltinSynth(cue, preset, vol, clearVariant)
}
