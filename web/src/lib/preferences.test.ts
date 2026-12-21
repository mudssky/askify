import { describe, expect, it } from 'vitest'
import { DEFAULT_APPEARANCE_SETTINGS } from './appearance'
import {
  applyRemotePreferences,
  areSyncedPreferencesEqual,
  buildSyncedPreferencesSnapshot,
  extractSyncedSoundPreferences,
  mergeSyncedSoundWithLocal,
} from './preferences'
import { DEFAULT_SOUND_SETTINGS } from './sound'

describe('user preferences sync helpers', () => {
  it('strips device-local mute flag when extracting synced sound preferences', () => {
    const synced = extractSyncedSoundPreferences({
      ...DEFAULT_SOUND_SETTINGS,
      enabled: false,
      volume: 0.85,
      onStepDone: false,
    })
    expect(synced).toEqual({
      volume: 0.85,
      onIncoming: true,
      onStepDone: false,
      onAllClear: true,
    })
    expect('enabled' in synced).toBe(false)
  })

  it('preserves local device mute state when merging remote sound preferences', () => {
    const merged = mergeSyncedSoundWithLocal(
      { volume: 0.9, onIncoming: false },
      { ...DEFAULT_SOUND_SETTINGS, enabled: false, volume: 0.4, onIncoming: true },
    )
    expect(merged.enabled).toBe(false)
    expect(merged.volume).toBe(0.9)
    expect(merged.onIncoming).toBe(false)
    expect(merged.onAllClear).toBe(true)
  })

  it('applies partial remote preferences without clobbering unspecified fields or local mute', () => {
    const current = {
      appearance: {
        ...DEFAULT_APPEARANCE_SETTINGS,
        themeMode: 'sheet' as const,
        fontScale: 100 as const,
      },
      sound: { ...DEFAULT_SOUND_SETTINGS, enabled: false, volume: 0.5 },
      submitShortcut: 'ctrl_enter' as const,
    }
    const next = applyRemotePreferences(
      {
        appearance: { themeMode: 'sepia', fontScale: 120 },
        sound: { volume: 0.85 },
        submitShortcut: 'enter',
      },
      current,
    )
    expect(next.appearance.themeMode).toBe('sepia')
    expect(next.appearance.fontScale).toBe(120)
    expect(next.sound.enabled).toBe(false)
    expect(next.sound.volume).toBe(0.85)
    expect(next.submitShortcut).toBe('enter')
  })

  it('compares synced snapshots ignoring device-only sound.enabled changes', () => {
    const a = buildSyncedPreferencesSnapshot(
      DEFAULT_APPEARANCE_SETTINGS,
      { ...DEFAULT_SOUND_SETTINGS, enabled: true },
      'ctrl_enter',
    )
    const b = buildSyncedPreferencesSnapshot(
      DEFAULT_APPEARANCE_SETTINGS,
      { ...DEFAULT_SOUND_SETTINGS, enabled: false },
      'ctrl_enter',
    )
    expect(areSyncedPreferencesEqual(a, b)).toBe(true)

    const c = buildSyncedPreferencesSnapshot(
      { ...DEFAULT_APPEARANCE_SETTINGS, themeMode: 'sepia' },
      DEFAULT_SOUND_SETTINGS,
      'ctrl_enter',
    )
    expect(areSyncedPreferencesEqual(a, c)).toBe(false)
  })
})
