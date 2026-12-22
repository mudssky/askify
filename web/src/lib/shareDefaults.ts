import type { ShareMode } from './share'
import type { ShareDefaultsConfig } from './types'

export const HOUR_SECONDS = 3600
export const DAY_SECONDS = 24 * HOUR_SECONDS
export const YEAR_SECONDS = 365 * DAY_SECONDS

export type ShareTtlUnit = 'hours' | 'days' | 'years'

export type ShareTtlQuickLabelKey =
  | 'share.ttl1h'
  | 'share.ttl24h'
  | 'share.ttl7d'
  | 'share.ttl30d'
  | 'share.ttl1y'
  | 'share.ttlForever'

export interface ShareTtlQuickPreset {
  seconds: number
  labelKey: ShareTtlQuickLabelKey
}

/**
 * 常用有效期快捷选项（覆盖从 1 小时到 1 年与永久，支持自定义任意时长）。
 */
export const SHARE_TTL_QUICK_PRESETS: readonly ShareTtlQuickPreset[] = [
  { seconds: HOUR_SECONDS, labelKey: 'share.ttl1h' },
  { seconds: DAY_SECONDS, labelKey: 'share.ttl24h' },
  { seconds: 7 * DAY_SECONDS, labelKey: 'share.ttl7d' },
  { seconds: 30 * DAY_SECONDS, labelKey: 'share.ttl30d' },
  { seconds: YEAR_SECONDS, labelKey: 'share.ttl1y' },
  { seconds: 0, labelKey: 'share.ttlForever' },
] as const

/**
 * 常用访问次数上限快捷选项（0 表示不限，支持自定义任意正整数）。
 */
export const SHARE_MAX_VISITS_QUICK_PRESETS = [0, 5, 10, 50, 100] as const

export const DEFAULT_SHARE_DEFAULTS: ShareDefaultsConfig = {
  use_passcode: false,
  interactive_ttl_seconds: 7 * DAY_SECONDS,
  interactive_max_visits: 0,
  readonly_ttl_seconds: YEAR_SECONDS,
  readonly_max_visits: 0,
  one_time_lock: true,
  delegate_decision: false,
  show_results_before_vote: false,
  include_decision: true,
  signoff_label: '',
}

export type ShareDefaultsPresetId = 'lan_relaxed' | 'team_balanced' | 'public_strict'

export interface ShareDefaultsPreset {
  id: ShareDefaultsPresetId
  recommended?: boolean
  config: Omit<ShareDefaultsConfig, 'signoff_label'>
}

/**
 * 分享默认策略 3 套一键场景预设（切换预设自动同步下方详细配置；手动微调后自动识别为 custom）。
 */
export const SHARE_DEFAULTS_PRESETS: readonly ShareDefaultsPreset[] = [
  {
    id: 'lan_relaxed',
    recommended: true,
    config: {
      use_passcode: false,
      interactive_ttl_seconds: 7 * DAY_SECONDS,
      interactive_max_visits: 0,
      readonly_ttl_seconds: YEAR_SECONDS,
      readonly_max_visits: 0,
      one_time_lock: true,
      delegate_decision: false,
      show_results_before_vote: false,
      include_decision: true,
    },
  },
  {
    id: 'team_balanced',
    config: {
      use_passcode: false,
      interactive_ttl_seconds: DAY_SECONDS,
      interactive_max_visits: 50,
      readonly_ttl_seconds: 30 * DAY_SECONDS,
      readonly_max_visits: 0,
      one_time_lock: true,
      delegate_decision: false,
      show_results_before_vote: false,
      include_decision: true,
    },
  },
  {
    id: 'public_strict',
    config: {
      use_passcode: true,
      interactive_ttl_seconds: DAY_SECONDS,
      interactive_max_visits: 10,
      readonly_ttl_seconds: 7 * DAY_SECONDS,
      readonly_max_visits: 50,
      one_time_lock: true,
      delegate_decision: false,
      show_results_before_vote: false,
      include_decision: true,
    },
  },
] as const

export function normalizeShareDefaults(
  raw?: Partial<ShareDefaultsConfig> | null,
): ShareDefaultsConfig {
  if (!raw) {
    return { ...DEFAULT_SHARE_DEFAULTS }
  }
  const cleanNonNegativeInt = (v: number | undefined, fallback: number): number => {
    if (typeof v !== 'number' || !Number.isFinite(v)) {
      return fallback
    }
    return Math.max(0, Math.round(v))
  }
  return {
    use_passcode: raw.use_passcode ?? DEFAULT_SHARE_DEFAULTS.use_passcode,
    interactive_ttl_seconds: cleanNonNegativeInt(
      raw.interactive_ttl_seconds,
      DEFAULT_SHARE_DEFAULTS.interactive_ttl_seconds,
    ),
    interactive_max_visits: cleanNonNegativeInt(
      raw.interactive_max_visits,
      DEFAULT_SHARE_DEFAULTS.interactive_max_visits,
    ),
    readonly_ttl_seconds: cleanNonNegativeInt(
      raw.readonly_ttl_seconds,
      DEFAULT_SHARE_DEFAULTS.readonly_ttl_seconds,
    ),
    readonly_max_visits: cleanNonNegativeInt(
      raw.readonly_max_visits,
      DEFAULT_SHARE_DEFAULTS.readonly_max_visits,
    ),
    one_time_lock: raw.one_time_lock ?? DEFAULT_SHARE_DEFAULTS.one_time_lock,
    delegate_decision: raw.delegate_decision ?? DEFAULT_SHARE_DEFAULTS.delegate_decision,
    show_results_before_vote:
      raw.show_results_before_vote ?? DEFAULT_SHARE_DEFAULTS.show_results_before_vote,
    include_decision: raw.include_decision ?? DEFAULT_SHARE_DEFAULTS.include_decision,
    signoff_label: (raw.signoff_label ?? '').trim(),
  }
}

export function matchShareDefaultsPreset(
  raw?: Partial<ShareDefaultsConfig> | null,
): ShareDefaultsPresetId | 'custom' {
  const cfg = normalizeShareDefaults(raw)
  for (const preset of SHARE_DEFAULTS_PRESETS) {
    const p = preset.config
    if (
      cfg.use_passcode === p.use_passcode &&
      cfg.interactive_ttl_seconds === p.interactive_ttl_seconds &&
      cfg.interactive_max_visits === p.interactive_max_visits &&
      cfg.readonly_ttl_seconds === p.readonly_ttl_seconds &&
      cfg.readonly_max_visits === p.readonly_max_visits &&
      cfg.one_time_lock === p.one_time_lock &&
      cfg.delegate_decision === p.delegate_decision &&
      cfg.show_results_before_vote === p.show_results_before_vote &&
      cfg.include_decision === p.include_decision
    ) {
      return preset.id
    }
  }
  return 'custom'
}

export function resolveShareLimitsForMode(
  mode: ShareMode,
  defaults: ShareDefaultsConfig,
): { ttlSeconds: number; maxVisits: number } {
  if (mode === 'view') {
    return {
      ttlSeconds: defaults.readonly_ttl_seconds,
      maxVisits: defaults.readonly_max_visits,
    }
  }
  return {
    ttlSeconds: defaults.interactive_ttl_seconds,
    maxVisits: defaults.interactive_max_visits,
  }
}

export function isQuickTtlPreset(seconds: number): boolean {
  return SHARE_TTL_QUICK_PRESETS.some((p) => p.seconds === seconds)
}

export function isQuickMaxVisitsPreset(visits: number): boolean {
  return (SHARE_MAX_VISITS_QUICK_PRESETS as readonly number[]).includes(visits)
}

/**
 * 将秒数拆分为便于人类编辑的「数值 + 单位（小时 / 天 / 年）」。
 */
export function decomposeTtlSeconds(seconds: number): { amount: number; unit: ShareTtlUnit } {
  const safe = Math.max(0, Math.round(seconds))
  if (safe === 0) {
    return { amount: 1, unit: 'years' }
  }
  if (safe % YEAR_SECONDS === 0) {
    return { amount: safe / YEAR_SECONDS, unit: 'years' }
  }
  if (safe % DAY_SECONDS === 0) {
    return { amount: safe / DAY_SECONDS, unit: 'days' }
  }
  return { amount: Math.max(1, Math.round(safe / HOUR_SECONDS)), unit: 'hours' }
}

/**
 * 将「数值 + 单位」合成为秒数（上限保护 100 年，避免溢出）。
 */
export function composeTtlSeconds(amount: number, unit: ShareTtlUnit): number {
  if (!Number.isFinite(amount) || amount <= 0) {
    return 0
  }
  const clamped = Math.min(10000, Math.max(1, Math.round(amount)))
  switch (unit) {
    case 'years':
      return Math.min(100, clamped) * YEAR_SECONDS
    case 'days':
      return Math.min(36500, clamped) * DAY_SECONDS
    default:
      return Math.min(87600, clamped) * HOUR_SECONDS
  }
}

// 轻量模块级缓存：与 App.tsx 中的 mode.share_defaults 保持同步，使任意位置的分享弹窗实时感知设置页变更
let cachedShareDefaults: ShareDefaultsConfig = { ...DEFAULT_SHARE_DEFAULTS }
const listeners = new Set<(next: ShareDefaultsConfig) => void>()

export function getCachedShareDefaults(): ShareDefaultsConfig {
  return { ...cachedShareDefaults }
}

export function setCachedShareDefaults(raw?: Partial<ShareDefaultsConfig> | null): void {
  const next = normalizeShareDefaults(raw)
  cachedShareDefaults = next
  for (const fn of listeners) {
    fn({ ...next })
  }
}

export function subscribeShareDefaults(fn: (next: ShareDefaultsConfig) => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}
