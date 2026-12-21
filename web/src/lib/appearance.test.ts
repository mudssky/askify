import { describe, expect, it } from 'vitest'
import {
  buildAppearanceCssVars,
  DEFAULT_APPEARANCE_SETTINGS,
  DEFAULT_MONO_FONT_STACK,
  DEFAULT_UI_FONT_STACK,
  normalizeAppearanceSettings,
  resolveEffectiveTheme,
  resolveMonoFontFamily,
  resolveReducedMotion,
  resolveUiFontFamily,
  sanitizeCustomFontName,
} from './appearance'

describe('appearance preferences helpers', () => {
  it('migrates legacy theme key and sanitizes invalid persisted values', () => {
    const migrated = normalizeAppearanceSettings(null, 'darkroom')
    expect(migrated.themeMode).toBe('darkroom')
    expect(migrated.fontScale).toBe(100)
    expect(migrated.density).toBe('comfortable')

    const parsed = normalizeAppearanceSettings(
      {
        themeMode: 'system',
        systemLightTheme: 'sepia',
        accentPreset: 'moss',
        density: 'compact',
        motion: 'reduced',
        fontScale: 110,
        uiFontPreset: 'custom',
        customUiFont: '  LXGW WenKai; color:red "bad"  ',
        monoFontPreset: 'jetbrains',
        markdownFontSize: 16,
        markdownLineHeight: 'relaxed',
        markdownWidth: 'readable',
        markdownCodeWrap: true,
        defaultNavState: 'expanded',
        defaultCanvasTone: 'checker',
      },
      'sheet',
    )

    expect(parsed.themeMode).toBe('system')
    expect(parsed.systemLightTheme).toBe('sepia')
    expect(parsed.accentPreset).toBe('moss')
    expect(parsed.density).toBe('compact')
    expect(parsed.motion).toBe('reduced')
    expect(parsed.fontScale).toBe(110)
    expect(parsed.customUiFont).toBe('LXGW WenKai color:red bad')
    expect(parsed.markdownFontSize).toBe(16)
    expect(parsed.markdownLineHeight).toBe('relaxed')
    expect(parsed.markdownWidth).toBe('readable')
    expect(parsed.markdownCodeWrap).toBe(true)
    expect(parsed.defaultNavState).toBe('expanded')
    expect(parsed.defaultCanvasTone).toBe('checker')

    const fallback = normalizeAppearanceSettings({
      themeMode: 'invalid',
      fontScale: 999,
      markdownFontSize: 42,
      accentPreset: 'neon',
    })
    expect(fallback).toEqual(DEFAULT_APPEARANCE_SETTINGS)
  })

  it('resolves system theme following and respects explicit URL override', () => {
    expect(resolveEffectiveTheme({ themeMode: 'system', systemLightTheme: 'sheet' }, true)).toBe(
      'darkroom',
    )
    expect(resolveEffectiveTheme({ themeMode: 'system', systemLightTheme: 'sepia' }, false)).toBe(
      'sepia',
    )
    expect(
      resolveEffectiveTheme({ themeMode: 'system', systemLightTheme: 'sheet' }, true, 'sepia'),
    ).toBe('sepia')
    expect(resolveEffectiveTheme({ themeMode: 'darkroom', systemLightTheme: 'sheet' }, false)).toBe(
      'darkroom',
    )
  })

  it('resolves reduced motion preference cleanly', () => {
    expect(resolveReducedMotion('system', true)).toBe(true)
    expect(resolveReducedMotion('system', false)).toBe(false)
    expect(resolveReducedMotion('reduced', false)).toBe(true)
    expect(resolveReducedMotion('normal', true)).toBe(false)
  })

  it('sanitizes custom font names and builds safe font stacks & accent CSS vars', () => {
    expect(sanitizeCustomFontName('HarmonyOS Sans\n; } <script>')).toBe('HarmonyOS Sans script')
    expect(resolveUiFontFamily('kaiti', '')).toContain('Kaiti SC')
    expect(resolveMonoFontFamily('sfmono', '')).toContain('SF Mono')
    expect(resolveUiFontFamily('custom', 'LXGW WenKai')).toBe(
      `"LXGW WenKai", ${DEFAULT_UI_FONT_STACK}`,
    )
    expect(resolveUiFontFamily('custom', '   ')).toBe(DEFAULT_UI_FONT_STACK)
    expect(resolveMonoFontFamily('custom', 'Maple Mono')).toBe(
      `"Maple Mono", ${DEFAULT_MONO_FONT_STACK}`,
    )

    const defaultVars = buildAppearanceCssVars(DEFAULT_APPEARANCE_SETTINGS, 'sheet')
    expect(defaultVars['--askify-font-scale']).toBe('1')
    expect(defaultVars['--askify-md-font-size']).toBe('14px')
    expect(defaultVars['--askify-accent']).toBeNull()

    const customVars = buildAppearanceCssVars(
      {
        ...DEFAULT_APPEARANCE_SETTINGS,
        accentPreset: 'cobalt',
        fontScale: 120,
        markdownFontSize: 18,
        markdownLineHeight: 'relaxed',
      },
      'darkroom',
    )
    expect(customVars['--askify-font-scale']).toBe('1.2')
    expect(customVars['--askify-md-font-size']).toBe('18px')

    const xlParsed = normalizeAppearanceSettings({ fontScale: 130 })
    expect(xlParsed.fontScale).toBe(130)
    expect(buildAppearanceCssVars(xlParsed, 'sheet')['--askify-font-scale']).toBe('1.3')
    expect(customVars['--askify-md-line-height']).toBe('1.9')
    expect(customVars['--askify-accent']).toBe('#60a5fa')
    expect(customVars['--askify-accent-fg']).toBe('#08182e')
  })
})
