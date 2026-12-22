export interface FormattedCount {
  /** 紧凑展示文案，如 "0"、"25"、"1.2k"、"12k"、"1.5M" */
  display: string
  /** 完整千分位数字，如 "12,345"，用于 hover title 提示 */
  full: string
  /** 是否触发了单位缩略 */
  abbreviated: boolean
}

function trimTrailingZero(n: number): string {
  const s = n.toFixed(1)
  return s.endsWith('.0') ? s.slice(0, -2) : s
}

/**
 * 统一紧凑数字格式化：
 * - < 1,000：原样显示（如 0、25、999）
 * - 1,000 .. 9,999：1 位小数去零 + k（如 1k、1.2k；四舍五入进位至 10k 时平滑进档）
 * - 10,000 .. 999,999：整数 + k（如 12k、999k；进位至 1M 时平滑进档）
 * - 1,000,000 .. 999,999,999：M 单位（<10M 保留 1 位去零，否则取整）
 * - >= 1,000,000,000：B 单位
 */
export function formatCompactCount(raw: number): FormattedCount {
  const n = Number.isFinite(raw) ? Math.max(0, Math.floor(raw)) : 0
  const full = n.toLocaleString('en-US')

  if (n < 1000) {
    return { display: String(n), full, abbreviated: false }
  }

  if (n < 1_000_000) {
    if (n < 10_000) {
      const k = Math.round(n / 100) / 10
      if (k >= 10) {
        return { display: '10k', full, abbreviated: true }
      }
      return { display: `${trimTrailingZero(k)}k`, full, abbreviated: true }
    }
    const kInt = Math.round(n / 1000)
    if (kInt >= 1000) {
      return { display: '1M', full, abbreviated: true }
    }
    return { display: `${kInt}k`, full, abbreviated: true }
  }

  if (n < 1_000_000_000) {
    if (n < 10_000_000) {
      const m = Math.round(n / 100_000) / 10
      if (m >= 10) {
        return { display: '10M', full, abbreviated: true }
      }
      return { display: `${trimTrailingZero(m)}M`, full, abbreviated: true }
    }
    const mInt = Math.round(n / 1_000_000)
    if (mInt >= 1000) {
      return { display: '1B', full, abbreviated: true }
    }
    return { display: `${mInt}M`, full, abbreviated: true }
  }

  const b = Math.round(n / 100_000_000) / 10
  return {
    display: b >= 10 ? `${Math.round(b)}B` : `${trimTrailingZero(b)}B`,
    full,
    abbreviated: true,
  }
}
