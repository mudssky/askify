/// <reference types="vite/client" />
import ts from 'typescript'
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

const CJK_RE = /[一-鿿]/
const EN_LOCALE_CJK_ALLOWLIST = new Set(['common.switchToZh', 'topBar.localeShortZh'])

const RAW_SOURCE_MODULES = import.meta.glob<string>(
  ['../*.{ts,tsx}', '../components/**/*.{ts,tsx}', '../lib/**/*.{ts,tsx}'],
  {
    query: '?raw',
    import: 'default',
    eager: true,
  },
)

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

  it('prevents CJK leaks in en.json locale values', () => {
    const enFlat = flattenKeys(en as LocaleTree)
    const leaked = Object.entries(enFlat)
      .filter(([key, val]) => !EN_LOCALE_CJK_ALLOWLIST.has(key) && CJK_RE.test(val))
      .map(([key, val]) => `${key}: ${val}`)
    expect(leaked).toEqual([])
  })

  it('forbids hardcoded CJK UI literals in frontend source files (excluding comments)', () => {
    const entries = Object.entries(RAW_SOURCE_MODULES).filter(
      ([filePath]) => !filePath.endsWith('.test.ts') && !filePath.endsWith('.test.tsx'),
    )
    expect(entries.length).toBeGreaterThan(20)

    const violations: string[] = []
    for (const [filePath, code] of entries) {
      if (!CJK_RE.test(code)) {
        continue
      }
      const sf = ts.createSourceFile(
        filePath,
        code,
        ts.ScriptTarget.Latest,
        false,
        filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
      )
      const rel = filePath.replace(/^\.\.\//, 'src/')
      const visit = (node: ts.Node) => {
        if (
          ts.isStringLiteral(node) ||
          ts.isNoSubstitutionTemplateLiteral(node) ||
          ts.isTemplateHead(node) ||
          ts.isTemplateMiddle(node) ||
          ts.isTemplateTail(node) ||
          ts.isJsxText(node)
        ) {
          if (CJK_RE.test(node.text)) {
            const line = sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1
            violations.push(`${rel}:${line} -> ${JSON.stringify(node.text.trim())}`)
          }
        }
        ts.forEachChild(node, visit)
      }
      visit(sf)
    }

    expect(violations).toEqual([])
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
