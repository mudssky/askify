import { describe, expect, it } from 'vitest'
import {
  FALLBACK_LOCALE,
  getAppLocale,
  i18n,
  normalizeLocale,
  resolveInitialLocale,
  setAppLocale,
} from './index'
import en from './locales/en.json'
import zhCN from './locales/zh-CN.json'

type LocaleTree = Record<string, unknown>

function flattenKeys(obj: LocaleTree, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      Object.assign(out, flattenKeys(v as LocaleTree, full))
    } else if (typeof v === 'string') {
      out[full] = v
    }
  }
  return out
}

function extractPlaceholders(text: string): string[] {
  const matches = text.match(/\{\{\s*([a-zA-Z0-9_]+)\s*\}\}/g) ?? []
  return [...new Set(matches.map((m) => m.replace(/^\{\{\s*|\s*\}\}$/g, '')))].sort()
}

describe('i18n resources and runtime', () => {
  it('keeps en and zh-CN keys 100% aligned', () => {
    const enFlat = flattenKeys(en as LocaleTree)
    const zhFlat = flattenKeys(zhCN as LocaleTree)
    const enKeys = Object.keys(enFlat).sort()
    const zhKeys = Object.keys(zhFlat).sort()

    const missingInZh = enKeys.filter((k) => !(k in zhFlat))
    const missingInEn = zhKeys.filter((k) => !(k in enFlat))

    expect(missingInZh).toEqual([])
    expect(missingInEn).toEqual([])
  })

  it('keeps interpolation placeholders identical between en and zh-CN', () => {
    const enFlat = flattenKeys(en as LocaleTree)
    const zhFlat = flattenKeys(zhCN as LocaleTree)
    const mismatches: Array<{ key: string; en: string[]; zh: string[] }> = []

    for (const key of Object.keys(enFlat)) {
      if (!(key in zhFlat)) continue
      const enVars = extractPlaceholders(enFlat[key])
      const zhVars = extractPlaceholders(zhFlat[key])
      if (JSON.stringify(enVars) !== JSON.stringify(zhVars)) {
        mismatches.push({ key, en: enVars, zh: zhVars })
      }
    }

    expect(mismatches).toEqual([])
  })

  it('normalizes and resolves locale priority cleanly with en fallback', () => {
    expect(normalizeLocale('zh-CN')).toBe('zh-CN')
    expect(normalizeLocale('zh-Hans')).toBe('zh-CN')
    expect(normalizeLocale('zh_TW')).toBe('zh-CN')
    expect(normalizeLocale('en-US')).toBe('en')
    expect(normalizeLocale('fr-FR')).toBeNull()

    expect(
      resolveInitialLocale({
        search: '?lang=zh-CN',
        stored: 'en',
        navigatorLanguage: 'en-US',
      }),
    ).toBe('zh-CN')

    expect(
      resolveInitialLocale({
        search: '',
        stored: 'en',
        navigatorLanguage: 'zh-CN',
      }),
    ).toBe('en')

    expect(
      resolveInitialLocale({
        search: '',
        stored: null,
        navigatorLanguage: 'zh-CN',
      }),
    ).toBe('zh-CN')

    expect(
      resolveInitialLocale({
        search: '',
        stored: null,
        navigatorLanguage: 'ja-JP',
      }),
    ).toBe(FALLBACK_LOCALE)
  })

  it('switches languages, formats plurals, and falls back gracefully', () => {
    const prev = getAppLocale()
    try {
      setAppLocale('en', { persist: false })
      expect(getAppLocale()).toBe('en')
      expect(i18n.t('common.items', { count: 1 })).toBe('1 item')
      expect(i18n.t('common.items', { count: 3 })).toBe('3 items')

      setAppLocale('zh-CN', { persist: false })
      expect(getAppLocale()).toBe('zh-CN')
      expect(i18n.t('common.items', { count: 3 })).toBe('3 项')
    } finally {
      setAppLocale(prev, { persist: false })
    }
  })
})
