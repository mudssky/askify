import { describe, expect, it } from 'vitest'
import {
  composeTtlSeconds,
  DAY_SECONDS,
  DEFAULT_SHARE_DEFAULTS,
  decomposeTtlSeconds,
  HOUR_SECONDS,
  matchShareDefaultsPreset,
  normalizeShareDefaults,
  resolveShareLimitsForMode,
  SHARE_DEFAULTS_PRESETS,
  YEAR_SECONDS,
} from './shareDefaults'

describe('shareDefaults presets & normalization', () => {
  it('defaults to lan_relaxed with unlimited visits and 1-year readonly TTL', () => {
    const cfg = normalizeShareDefaults(undefined)
    expect(cfg).toEqual(DEFAULT_SHARE_DEFAULTS)
    expect(cfg.readonly_max_visits).toBe(0)
    expect(cfg.readonly_ttl_seconds).toBe(YEAR_SECONDS)
    expect(cfg.interactive_max_visits).toBe(0)
    expect(cfg.interactive_ttl_seconds).toBe(7 * DAY_SECONDS)
    expect(matchShareDefaultsPreset(cfg)).toBe('lan_relaxed')
  })

  it('matches each built-in preset and falls back to custom on manual tweak', () => {
    for (const preset of SHARE_DEFAULTS_PRESETS) {
      expect(matchShareDefaultsPreset(preset.config)).toBe(preset.id)
    }
    expect(
      matchShareDefaultsPreset({
        ...DEFAULT_SHARE_DEFAULTS,
        readonly_ttl_seconds: 14 * DAY_SECONDS,
      }),
    ).toBe('custom')
    expect(
      matchShareDefaultsPreset({
        ...DEFAULT_SHARE_DEFAULTS,
        interactive_max_visits: 25,
      }),
    ).toBe('custom')
  })

  it('preserves explicit zero (forever / unlimited) and clamps negative values', () => {
    const cfg = normalizeShareDefaults({
      readonly_ttl_seconds: 0,
      readonly_max_visits: -10,
      interactive_ttl_seconds: -1,
      interactive_max_visits: 0,
      one_time_lock: false,
      include_decision: false,
    })
    expect(cfg.readonly_ttl_seconds).toBe(0)
    expect(cfg.readonly_max_visits).toBe(0)
    expect(cfg.interactive_ttl_seconds).toBe(0)
    expect(cfg.interactive_max_visits).toBe(0)
    expect(cfg.one_time_lock).toBe(false)
    expect(cfg.include_decision).toBe(false)
  })

  it('resolves distinct limits for readonly vs interactive share modes', () => {
    const cfg = normalizeShareDefaults({
      interactive_ttl_seconds: DAY_SECONDS,
      interactive_max_visits: 15,
      readonly_ttl_seconds: YEAR_SECONDS,
      readonly_max_visits: 0,
    })
    expect(resolveShareLimitsForMode('view', cfg)).toEqual({
      ttlSeconds: YEAR_SECONDS,
      maxVisits: 0,
    })
    expect(resolveShareLimitsForMode('vote', cfg)).toEqual({
      ttlSeconds: DAY_SECONDS,
      maxVisits: 15,
    })
    expect(resolveShareLimitsForMode('signoff', cfg)).toEqual({
      ttlSeconds: DAY_SECONDS,
      maxVisits: 15,
    })
  })

  it('decomposes and composes custom TTL durations across hours, days, and years', () => {
    expect(decomposeTtlSeconds(3 * HOUR_SECONDS)).toEqual({ amount: 3, unit: 'hours' })
    expect(decomposeTtlSeconds(14 * DAY_SECONDS)).toEqual({ amount: 14, unit: 'days' })
    expect(decomposeTtlSeconds(2 * YEAR_SECONDS)).toEqual({ amount: 2, unit: 'years' })
    expect(composeTtlSeconds(12, 'hours')).toBe(12 * HOUR_SECONDS)
    expect(composeTtlSeconds(90, 'days')).toBe(90 * DAY_SECONDS)
    expect(composeTtlSeconds(1, 'years')).toBe(YEAR_SECONDS)
    expect(composeTtlSeconds(0, 'days')).toBe(0)
  })
})
