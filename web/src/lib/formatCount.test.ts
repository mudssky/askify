import { describe, expect, it } from 'vitest'
import { formatCompactCount } from './formatCount'

describe('formatCompactCount', () => {
  it('keeps counts under 1,000 exact without abbreviation', () => {
    expect(formatCompactCount(0)).toEqual({ display: '0', full: '0', abbreviated: false })
    expect(formatCompactCount(41)).toEqual({ display: '41', full: '41', abbreviated: false })
    expect(formatCompactCount(999)).toEqual({ display: '999', full: '999', abbreviated: false })
  })

  it('abbreviates thousands, millions, and billions with clean rollovers and full hover text', () => {
    expect(formatCompactCount(1000)).toEqual({ display: '1k', full: '1,000', abbreviated: true })
    expect(formatCompactCount(1240)).toEqual({ display: '1.2k', full: '1,240', abbreviated: true })
    expect(formatCompactCount(9999)).toEqual({ display: '10k', full: '9,999', abbreviated: true })
    expect(formatCompactCount(12_345)).toEqual({
      display: '12k',
      full: '12,345',
      abbreviated: true,
    })
    expect(formatCompactCount(999_999)).toEqual({
      display: '1M',
      full: '999,999',
      abbreviated: true,
    })
    expect(formatCompactCount(1_520_000)).toEqual({
      display: '1.5M',
      full: '1,520,000',
      abbreviated: true,
    })
    expect(formatCompactCount(1_200_000_000)).toEqual({
      display: '1.2B',
      full: '1,200,000,000',
      abbreviated: true,
    })
  })

  it('normalizes negative and non-finite inputs safely to 0', () => {
    expect(formatCompactCount(-5)).toEqual({ display: '0', full: '0', abbreviated: false })
    expect(formatCompactCount(Number.NaN)).toEqual({ display: '0', full: '0', abbreviated: false })
  })
})
