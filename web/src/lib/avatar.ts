export type AvatarPresetStyle = 'monogram' | 'bauhaus' | 'orbit' | 'identicon'

export const AVATAR_PRESET_STYLES: readonly AvatarPresetStyle[] = [
  'monogram',
  'bauhaus',
  'orbit',
  'identicon',
]

export type ParsedAvatarSource =
  { kind: 'image'; url: string } | { kind: 'preset'; style: AvatarPresetStyle; seed: string }

interface AvatarPalette {
  bg1: string
  bg2: string
  fg: string
  accent1: string
  accent2: string
  accent3: string
}

const PALETTES: readonly AvatarPalette[] = [
  {
    bg1: '#2563eb',
    bg2: '#1d4ed8',
    fg: '#ffffff',
    accent1: '#93c5fd',
    accent2: '#fde68a',
    accent3: '#bfdbfe',
  },
  {
    bg1: '#0f766e',
    bg2: '#115e59',
    fg: '#ffffff',
    accent1: '#5eead4',
    accent2: '#fef08a',
    accent3: '#99f6e4',
  },
  {
    bg1: '#b45309',
    bg2: '#92400e',
    fg: '#fffbeb',
    accent1: '#fcd34d',
    accent2: '#fed7aa',
    accent3: '#fef3c7',
  },
  {
    bg1: '#7c3aed',
    bg2: '#5b21b6',
    fg: '#ffffff',
    accent1: '#c4b5fd',
    accent2: '#fbcfe8',
    accent3: '#ddd6fe',
  },
  {
    bg1: '#be123c',
    bg2: '#9f1239',
    fg: '#fff1f2',
    accent1: '#fda4af',
    accent2: '#fde68a',
    accent3: '#fecdd3',
  },
  {
    bg1: '#0369a1',
    bg2: '#075985',
    fg: '#f0f9ff',
    accent1: '#7dd3fc',
    accent2: '#a7f3d0',
    accent3: '#bae6fd',
  },
  {
    bg1: '#4d7c0f',
    bg2: '#3f6212',
    fg: '#f7fee7',
    accent1: '#bef264',
    accent2: '#fde047',
    accent3: '#d9f99d',
  },
  {
    bg1: '#334155',
    bg2: '#1e293b',
    fg: '#f8fafc',
    accent1: '#94a3b8',
    accent2: '#38bdf8',
    accent3: '#cbd5e1',
  },
]

function hashString(input: string): number {
  let h = 2166136261
  for (let i = 0; i < input.length; i++) {
    h ^= input.charCodeAt(i)
    h = Math.imul(h, 16777619)
  }
  return h >>> 0
}

function nextRand(state: { value: number }): number {
  state.value = (Math.imul(state.value, 1664525) + 1013904223) >>> 0
  return state.value / 0xffffffff
}

function escapeXml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

export function isAvatarPresetStyle(raw: string): raw is AvatarPresetStyle {
  return (AVATAR_PRESET_STYLES as readonly string[]).includes(raw)
}

export function computeUserInitials(displayName?: string, username?: string): string {
  const source = (displayName || username || '?').trim()
  if (!source) {
    return '?'
  }
  const chars = Array.from(source)
  if (chars.length === 1) {
    return chars[0].toUpperCase()
  }
  const first = chars[0]
  if (first.charCodeAt(0) > 0x7f) {
    return first
  }
  const words = source.split(/[\s._-]+/).filter(Boolean)
  if (words.length >= 2) {
    return (words[0][0] + words[1][0]).toUpperCase()
  }
  return source.slice(0, 2).toUpperCase()
}

export function formatPresetAvatarUrl(style: AvatarPresetStyle, seed: string): string {
  const cleanSeed = seed.trim() || 'askify'
  return `preset:${style}:${cleanSeed}`
}

export function parseAvatarSource(
  avatarUrl?: string | null,
  fallbackSeed = 'askify',
): ParsedAvatarSource {
  const trimmed = (avatarUrl ?? '').trim()
  if (trimmed.startsWith('preset:')) {
    const first = trimmed.indexOf(':')
    const second = trimmed.indexOf(':', first + 1)
    if (second > first + 1) {
      const style = trimmed.slice(first + 1, second)
      const seed = trimmed.slice(second + 1).trim()
      if (isAvatarPresetStyle(style) && seed) {
        return { kind: 'preset', style, seed }
      }
    }
  }
  if (
    trimmed.startsWith('/api/users/') ||
    trimmed.startsWith('https://') ||
    trimmed.startsWith('http://')
  ) {
    return { kind: 'image', url: trimmed }
  }
  return {
    kind: 'preset',
    style: 'monogram',
    seed: fallbackSeed.trim() || 'askify',
  }
}

export function generateRandomAvatarSeed(base = 'user'): string {
  const prefix =
    base
      .toLowerCase()
      .replace(/[^a-z0-9]/g, '')
      .slice(0, 12) || 'user'
  const rand = Math.floor(Math.random() * 0xffffff)
    .toString(36)
    .padStart(4, '0')
  return `${prefix}-${rand}`
}

export function buildAvatarSvgMarkup(opts: {
  style: AvatarPresetStyle
  seed: string
  initials: string
}): string {
  const seedKey = `${opts.style}:${opts.seed || 'askify'}`
  const h = hashString(seedKey)
  const palette = PALETTES[h % PALETTES.length]
  const rng = { value: h || 1337 }
  const gradId = `g${(h % 99991).toString(36)}`

  if (opts.style === 'monogram') {
    const safeInitials = escapeXml(opts.initials || '?')
    const fontSize = Array.from(opts.initials || '?').length > 1 ? 36 : 42
    const cx = Math.round(74 + nextRand(rng) * 18)
    const cy = Math.round(14 + nextRand(rng) * 18)
    return [
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100">`,
      `<defs><linearGradient id="${gradId}" x1="0%" y1="0%" x2="100%" y2="100%">`,
      `<stop offset="0%" stop-color="${palette.bg1}"/>`,
      `<stop offset="100%" stop-color="${palette.bg2}"/>`,
      `</linearGradient></defs>`,
      `<rect width="100" height="100" fill="url(#${gradId})"/>`,
      `<circle cx="${cx}" cy="${cy}" r="30" fill="${palette.accent1}" fill-opacity="0.22"/>`,
      `<circle cx="14" cy="90" r="24" fill="${palette.accent2}" fill-opacity="0.16"/>`,
      `<text x="50" y="52" text-anchor="middle" dominant-baseline="central" font-family="system-ui,-apple-system,sans-serif" font-weight="600" font-size="${fontSize}" fill="${palette.fg}">${safeInitials}</text>`,
      `</svg>`,
    ].join('')
  }

  if (opts.style === 'bauhaus') {
    const angle = Math.round(nextRand(rng) * 3) * 90
    const r1 = Math.round(22 + nextRand(rng) * 16)
    const cx1 = Math.round(24 + nextRand(rng) * 48)
    const cy1 = Math.round(24 + nextRand(rng) * 48)
    const sqSize = Math.round(26 + nextRand(rng) * 20)
    const sqX = Math.round(10 + nextRand(rng) * 44)
    const sqY = Math.round(10 + nextRand(rng) * 44)
    return [
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100">`,
      `<rect width="100" height="100" fill="${palette.bg1}"/>`,
      `<g transform="rotate(${angle} 50 50)">`,
      `<path d="M0 0 H100 V50 Q50 50 50 100 H0 Z" fill="${palette.bg2}" fill-opacity="0.72"/>`,
      `<rect x="${sqX}" y="${sqY}" width="${sqSize}" height="${sqSize}" rx="6" fill="${palette.accent1}" fill-opacity="0.88"/>`,
      `<circle cx="${cx1}" cy="${cy1}" r="${r1}" fill="${palette.accent2}" fill-opacity="0.92"/>`,
      `<polygon points="16,84 52,84 34,54" fill="${palette.accent3}" fill-opacity="0.85"/>`,
      `</g>`,
      `</svg>`,
    ].join('')
  }

  if (opts.style === 'orbit') {
    const rot = Math.round(nextRand(rng) * 180)
    const p1Angle = nextRand(rng) * Math.PI * 2
    const p2Angle = p1Angle + 1.8 + nextRand(rng) * 1.4
    const p1x = Math.round(50 + Math.cos(p1Angle) * 30)
    const p1y = Math.round(50 + Math.sin(p1Angle) * 18)
    const p2x = Math.round(50 + Math.cos(p2Angle) * 20)
    const p2y = Math.round(50 + Math.sin(p2Angle) * 32)
    return [
      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100">`,
      `<defs><radialGradient id="${gradId}" cx="35%" cy="30%" r="75%">`,
      `<stop offset="0%" stop-color="${palette.bg1}"/>`,
      `<stop offset="100%" stop-color="${palette.bg2}"/>`,
      `</radialGradient></defs>`,
      `<rect width="100" height="100" fill="url(#${gradId})"/>`,
      `<g transform="rotate(${rot} 50 50)">`,
      `<ellipse cx="50" cy="50" rx="36" ry="18" fill="none" stroke="${palette.accent1}" stroke-width="2.4" stroke-opacity="0.65"/>`,
      `<ellipse cx="50" cy="50" rx="22" ry="34" fill="none" stroke="${palette.accent3}" stroke-width="1.8" stroke-opacity="0.5"/>`,
      `<circle cx="50" cy="50" r="13" fill="${palette.accent2}"/>`,
      `<circle cx="${p1x}" cy="${p1y}" r="6.5" fill="${palette.fg}"/>`,
      `<circle cx="${p2x}" cy="${p2y}" r="5" fill="${palette.accent1}"/>`,
      `</g>`,
      `</svg>`,
    ].join('')
  }

  // identicon: symmetric 5x5 grid
  const cells: string[] = []
  const cellSize = 14
  const offset = 15
  for (let row = 0; row < 5; row++) {
    for (let col = 0; col < 3; col++) {
      const v = nextRand(rng)
      if (v > 0.42) {
        const fill = v > 0.78 ? palette.accent2 : palette.accent1
        const x1 = offset + col * cellSize
        const y = offset + row * cellSize
        cells.push(
          `<rect x="${x1}" y="${y}" width="${cellSize - 1.5}" height="${cellSize - 1.5}" rx="3" fill="${fill}"/>`,
        )
        if (col < 2) {
          const x2 = offset + (4 - col) * cellSize
          cells.push(
            `<rect x="${x2}" y="${y}" width="${cellSize - 1.5}" height="${cellSize - 1.5}" rx="3" fill="${fill}"/>`,
          )
        }
      }
    }
  }
  return [
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" width="100" height="100">`,
    `<rect width="100" height="100" fill="${palette.bg2}"/>`,
    ...cells,
    `</svg>`,
  ].join('')
}

export function buildAvatarDataUri(opts: {
  style: AvatarPresetStyle
  seed: string
  initials: string
}): string {
  return `data:image/svg+xml;utf8,${encodeURIComponent(buildAvatarSvgMarkup(opts))}`
}
