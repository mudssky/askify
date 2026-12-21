import {
  APPEARANCE_STORAGE_KEY,
  LEGACY_THEME_STORAGE_KEY,
  normalizeAppearanceSettings,
} from './appearance'
import { storageKey } from './brand'
import { normalizeSoundSettings, type SoundSettings } from './sound'
import type {
  AppearanceSettings,
  AppLocale,
  SubmitShortcut,
  SyncedSoundPreferences,
  SyncedUserPreferences,
} from './types'

export const SHORTCUT_STORAGE_KEY = storageKey('submit-shortcut')
const SOUND_STORAGE_KEY = storageKey('sound-settings')
const LANGUAGE_KEY = storageKey('language')

export function normalizeSyncedLocale(raw: unknown, fallback?: AppLocale): AppLocale | undefined {
  if (raw === 'zh-CN' || raw === 'en') {
    return raw
  }
  return fallback
}

/**
 * 从完整音效设置中提取跨端同步的云端字段（刻意剥离本机静音开关 enabled，
 * 让工位机与家里电脑可以独立静音而共享默认音量与触发时机）。
 */
export function extractSyncedSoundPreferences(settings: SoundSettings): SyncedSoundPreferences {
  const norm = normalizeSoundSettings(settings)
  return {
    volume: norm.volume,
    onIncoming: norm.onIncoming,
    onStepDone: norm.onStepDone,
    onAllClear: norm.onAllClear,
  }
}

/**
 * 将服务端同步回来的音效偏好与当前设备本机状态合并：
 * 始终保留当前设备的本机静音开关 enabled，更新默认音量与场景触发开关。
 */
export function mergeSyncedSoundWithLocal(
  remote: Partial<SyncedSoundPreferences> | null | undefined,
  local: SoundSettings,
): SoundSettings {
  const base = normalizeSoundSettings(local)
  if (!remote || typeof remote !== 'object') {
    return base
  }
  const merged = normalizeSoundSettings({
    enabled: base.enabled,
    volume: typeof remote.volume === 'number' ? remote.volume : base.volume,
    onIncoming: typeof remote.onIncoming === 'boolean' ? remote.onIncoming : base.onIncoming,
    onStepDone: typeof remote.onStepDone === 'boolean' ? remote.onStepDone : base.onStepDone,
    onAllClear: typeof remote.onAllClear === 'boolean' ? remote.onAllClear : base.onAllClear,
  })
  return merged
}

export function normalizeSubmitShortcut(
  raw: unknown,
  fallback: SubmitShortcut = 'ctrl_enter',
): SubmitShortcut {
  return raw === 'enter' || raw === 'ctrl_enter' ? raw : fallback
}

export interface SyncedPreferencesSnapshot {
  appearance: AppearanceSettings
  sound: SyncedSoundPreferences
  submitShortcut: SubmitShortcut
  language?: AppLocale
}

/**
 * 构建当前应上报到服务端持久化的完整跨端用户偏好快照。
 */
export function buildSyncedPreferencesSnapshot(
  appearance: AppearanceSettings,
  sound: SoundSettings,
  submitShortcut: SubmitShortcut,
  language?: AppLocale,
): SyncedPreferencesSnapshot {
  const snap: SyncedPreferencesSnapshot = {
    appearance: normalizeAppearanceSettings(appearance),
    sound: extractSyncedSoundPreferences(sound),
    submitShortcut: normalizeSubmitShortcut(submitShortcut),
  }
  if (language === 'zh-CN' || language === 'en') {
    snap.language = language
  }
  return snap
}

/**
 * 将服务端下发的偏好快照应用到当前本地状态（字段缺失时回退到本地当前值，
 * 且严格保留本机静音开关 enabled）。
 */
export function applyRemotePreferences<
  T extends {
    appearance: AppearanceSettings
    sound: SoundSettings
    submitShortcut: SubmitShortcut
    language?: AppLocale
  },
>(remote: SyncedUserPreferences | null | undefined, current: T): T {
  if (!remote || typeof remote !== 'object') {
    return current
  }
  const nextAppearance = remote.appearance
    ? normalizeAppearanceSettings({ ...current.appearance, ...remote.appearance })
    : current.appearance
  const nextSound = mergeSyncedSoundWithLocal(remote.sound, current.sound)
  const nextShortcut =
    remote.submitShortcut !== undefined
      ? normalizeSubmitShortcut(remote.submitShortcut, current.submitShortcut)
      : current.submitShortcut
  const nextLanguage =
    remote.language !== undefined
      ? normalizeSyncedLocale(remote.language, current.language)
      : current.language
  return {
    ...current,
    appearance: nextAppearance,
    sound: nextSound,
    submitShortcut: nextShortcut,
    ...(nextLanguage !== undefined ? { language: nextLanguage } : {}),
  }
}

/**
 * 判断两份同步偏好快照是否语义一致（用于跳过无意义的重复上报或 SSE 回声）。
 */
export function areSyncedPreferencesEqual(
  a: SyncedPreferencesSnapshot,
  b: SyncedPreferencesSnapshot,
): boolean {
  return JSON.stringify(a) === JSON.stringify(b)
}

/**
 * 检测本机 localStorage 是否存在老用户已经修改并落盘过的偏好配置，
 * 以便服务端首次为空（exists=false）时执行一次无感自动迁移。
 */
export function hasLocalBootstrapPreferences(): boolean {
  if (typeof window === 'undefined' || !window.localStorage) {
    return false
  }
  try {
    return Boolean(
      window.localStorage.getItem(APPEARANCE_STORAGE_KEY) ||
        window.localStorage.getItem(LEGACY_THEME_STORAGE_KEY) ||
        window.localStorage.getItem(SOUND_STORAGE_KEY) ||
        window.localStorage.getItem(SHORTCUT_STORAGE_KEY) ||
        window.localStorage.getItem(LANGUAGE_KEY),
    )
  } catch {
    return false
  }
}
