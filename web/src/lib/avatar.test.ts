import { describe, expect, it } from 'vitest'
import {
  AVATAR_PRESET_STYLES,
  buildAvatarDataUri,
  buildAvatarSvgMarkup,
  computeUserInitials,
  formatPresetAvatarUrl,
  parseAvatarSource,
} from './avatar'

describe('avatar offline engine', () => {
  it('computes clean initials for CJK and Latin names', () => {
    expect(computeUserInitials('林清浅', 'lin')).toBe('林')
    expect(computeUserInitials('Alice Admin', 'alice')).toBe('AA')
    expect(computeUserInitials('mudssky')).toBe('MU')
    expect(computeUserInitials('', '')).toBe('?')
  })

  it('parses preset, uploaded, https, and empty avatar URLs deterministically', () => {
    expect(parseAvatarSource('', 'alice')).toEqual({
      kind: 'preset',
      style: 'monogram',
      seed: 'alice',
    })
    expect(parseAvatarSource('preset:bauhaus:seed-42', 'alice')).toEqual({
      kind: 'preset',
      style: 'bauhaus',
      seed: 'seed-42',
    })
    expect(parseAvatarSource('/api/users/u1/avatar?v=f-123', 'alice')).toEqual({
      kind: 'image',
      url: '/api/users/u1/avatar?v=f-123',
    })
    expect(parseAvatarSource('https://example.com/a.png', 'alice')).toEqual({
      kind: 'image',
      url: 'https://example.com/a.png',
    })
    expect(parseAvatarSource('javascript:alert(1)', 'alice')).toEqual({
      kind: 'preset',
      style: 'monogram',
      seed: 'alice',
    })
  })

  it('generates deterministic offline SVG markup for all 4 styles with zero external URLs', () => {
    for (const style of AVATAR_PRESET_STYLES) {
      const svgA = buildAvatarSvgMarkup({ style, seed: 'alice', initials: 'AA' })
      const svgB = buildAvatarSvgMarkup({ style, seed: 'alice', initials: 'AA' })
      expect(svgA).toBe(svgB)
      expect(svgA).toContain('<svg ')
      const withoutXmlns = svgA.replace('xmlns="http://www.w3.org/2000/svg"', '')
      expect(withoutXmlns).not.toContain('http://')
      expect(withoutXmlns).not.toContain('https://')
      const uri = buildAvatarDataUri({ style, seed: 'alice', initials: 'AA' })
      expect(uri.startsWith('data:image/svg+xml;utf8,')).toBe(true)
    }
    expect(formatPresetAvatarUrl('orbit', 'alice-1')).toBe('preset:orbit:alice-1')
  })
})
