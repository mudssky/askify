import { t } from '../i18n'
import { storageKey } from './brand'
import type {
  AccentPreset,
  AppearanceSettings,
  CanvasWellTone,
  LightThemeVariant,
  MarkdownFontSize,
  MarkdownLineHeight,
  MarkdownWidthMode,
  MonoFontPreset,
  MotionPreference,
  NavRailState,
  ThemeMode,
  ThemeName,
  UiDensity,
  UiFontPreset,
  UiFontScale,
} from './types'

export const APPEARANCE_STORAGE_KEY = storageKey('appearance')
export const LEGACY_THEME_STORAGE_KEY = storageKey('theme')

export const DEFAULT_UI_FONT_STACK =
  '"IBM Plex Sans", "PingFang SC", "Microsoft YaHei", system-ui, -apple-system, sans-serif'

export const DEFAULT_MONO_FONT_STACK =
  '"IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'

export const UI_FONT_SCALE_OPTIONS: readonly { value: UiFontScale; label: string; desc: string }[] =
  [
    {
      value: 90,
      get label() {
        return t('appearance.fontScale.90Label')
      },
      get desc() {
        return t('appearance.fontScale.90Desc')
      },
    },
    {
      value: 100,
      get label() {
        return t('appearance.fontScale.100Label')
      },
      get desc() {
        return t('appearance.fontScale.100Desc')
      },
    },
    {
      value: 110,
      get label() {
        return t('appearance.fontScale.110Label')
      },
      get desc() {
        return t('appearance.fontScale.110Desc')
      },
    },
    {
      value: 120,
      get label() {
        return t('appearance.fontScale.120Label')
      },
      get desc() {
        return t('appearance.fontScale.120Desc')
      },
    },
    {
      value: 130,
      get label() {
        return t('appearance.fontScale.130Label')
      },
      get desc() {
        return t('appearance.fontScale.130Desc')
      },
    },
  ]

export const MARKDOWN_FONT_SIZE_OPTIONS: readonly MarkdownFontSize[] = [13, 14, 15, 16, 18]

export const MARKDOWN_LINE_HEIGHT_MAP: Record<MarkdownLineHeight, string> = {
  compact: '1.52',
  normal: '1.7',
  relaxed: '1.9',
}

export const UI_FONT_PRESETS: readonly {
  value: UiFontPreset
  label: string
  desc: string
  stack: string
}[] = [
  {
    value: 'default',
    get label() {
      return t('appearance.uiFont.defaultLabel')
    },
    get desc() {
      return t('appearance.uiFont.defaultDesc')
    },
    stack: DEFAULT_UI_FONT_STACK,
  },
  {
    value: 'system',
    get label() {
      return t('appearance.uiFont.systemLabel')
    },
    desc: '-apple-system / PingFang SC / Microsoft YaHei UI',
    stack:
      '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei UI", "Segoe UI", sans-serif',
  },
  {
    value: 'reading',
    get label() {
      return t('appearance.uiFont.readingLabel')
    },
    desc: 'Songti SC / Noto Serif SC / Georgia',
    stack:
      '"Songti SC", "STSong", "Noto Serif SC", "Source Han Serif SC", "SimSun", Georgia, serif',
  },
  {
    value: 'kaiti',
    get label() {
      return t('appearance.uiFont.kaitiLabel')
    },
    get desc() {
      return t('appearance.uiFont.kaitiDesc')
    },
    stack: '"LXGW WenKai", "Kaiti SC", "STKaiti", "KaiTi", "FangSong", serif',
  },
  {
    value: 'custom',
    get label() {
      return t('appearance.uiFont.customLabel')
    },
    get desc() {
      return t('appearance.uiFont.customDesc')
    },
    stack: DEFAULT_UI_FONT_STACK,
  },
]

export const CUSTOM_UI_FONT_SUGGESTIONS: readonly string[] = [
  'PingFang SC',
  'Hiragino Sans GB',
  'Songti SC',
  'Kaiti SC',
  'LXGW WenKai',
  'HarmonyOS Sans SC',
]

export const MONO_FONT_PRESETS: readonly {
  value: MonoFontPreset
  label: string
  stack: string
}[] = [
  {
    value: 'default',
    get label() {
      return t('appearance.monoFont.defaultLabel')
    },
    stack: DEFAULT_MONO_FONT_STACK,
  },
  {
    value: 'sfmono',
    get label() {
      return t('appearance.monoFont.sfmonoLabel')
    },
    stack: '"SF Mono", Menlo, Monaco, ui-monospace, monospace',
  },
  {
    value: 'jetbrains',
    label: 'JetBrains Mono',
    stack: `"JetBrains Mono", ${DEFAULT_MONO_FONT_STACK}`,
  },
  {
    value: 'cascadia',
    label: 'Cascadia Code',
    stack: `"Cascadia Code", "Cascadia Mono", ${DEFAULT_MONO_FONT_STACK}`,
  },
  {
    value: 'fira',
    label: 'Fira Code',
    stack: `"Fira Code", ${DEFAULT_MONO_FONT_STACK}`,
  },
  {
    value: 'system',
    get label() {
      return t('appearance.monoFont.systemLabel')
    },
    stack: '"Courier New", Consolas, Menlo, monospace',
  },
  {
    value: 'custom',
    get label() {
      return t('appearance.monoFont.customLabel')
    },
    stack: DEFAULT_MONO_FONT_STACK,
  },
]

export const CUSTOM_MONO_FONT_SUGGESTIONS: readonly string[] = [
  'SF Mono',
  'Menlo',
  'JetBrains Mono',
  'Maple Mono NF CN',
  'Fira Code',
]

export interface AccentSwatchToken {
  accent: string
  soft: string
  fg: string
}

export const ACCENT_PRESETS: readonly {
  value: AccentPreset
  label: string
  swatch: string
  tokens: Record<ThemeName, AccentSwatchToken> | null
}[] = [
  {
    value: 'default',
    get label() {
      return t('appearance.accent.default')
    },
    swatch: '#1b6c80',
    tokens: null,
  },
  {
    value: 'moss',
    get label() {
      return t('appearance.accent.moss')
    },
    swatch: '#236e53',
    tokens: {
      sheet: { accent: '#236e53', soft: '#e5f3ec', fg: '#ffffff' },
      sepia: { accent: '#236e53', soft: '#e2efe7', fg: '#fdfbf6' },
      darkroom: { accent: '#34d399', soft: 'rgba(52, 211, 153, 0.14)', fg: '#062117' },
    },
  },
  {
    value: 'cobalt',
    get label() {
      return t('appearance.accent.cobalt')
    },
    swatch: '#2a5ea8',
    tokens: {
      sheet: { accent: '#2a5ea8', soft: '#e8f0fb', fg: '#ffffff' },
      sepia: { accent: '#2d5c9e', soft: '#e7edf5', fg: '#fdfbf6' },
      darkroom: { accent: '#60a5fa', soft: 'rgba(96, 165, 250, 0.16)', fg: '#08182e' },
    },
  },
  {
    value: 'amber',
    get label() {
      return t('appearance.accent.amber')
    },
    swatch: '#a15816',
    tokens: {
      sheet: { accent: '#a15816', soft: '#fdf2e6', fg: '#ffffff' },
      sepia: { accent: '#9a5214', soft: '#f9ecd9', fg: '#fdfbf6' },
      darkroom: { accent: '#f59e0b', soft: 'rgba(245, 158, 11, 0.16)', fg: '#231402' },
    },
  },
]

export const THEME_GROUND_COLORS: Record<ThemeName, string> = {
  sheet: '#f3f6f8',
  sepia: '#f1ece2',
  darkroom: '#0e1013',
}

export const DEFAULT_APPEARANCE_SETTINGS: AppearanceSettings = {
  themeMode: 'sheet',
  systemLightTheme: 'sheet',
  accentPreset: 'default',
  density: 'comfortable',
  motion: 'system',
  fontScale: 100,
  uiFontPreset: 'default',
  customUiFont: '',
  monoFontPreset: 'default',
  customMonoFont: '',
  markdownFontSize: 14,
  markdownLineHeight: 'normal',
  markdownWidth: 'full',
  markdownCodeWrap: false,
  defaultNavState: 'rail',
  defaultCanvasTone: 'auto',
}

/**
 * 清洗用户输入的自定义本机字体名，移除可能破坏 CSS font-family 声明的危险字符。
 */
export function sanitizeCustomFontName(raw: string): string {
  const cleaned = raw
    .replace(/[\r\n\t;"'{}<>\\]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
  return cleaned.slice(0, 64)
}

function isThemeName(v: unknown): v is ThemeName {
  return v === 'sheet' || v === 'sepia' || v === 'darkroom'
}

function isThemeMode(v: unknown): v is ThemeMode {
  return isThemeName(v) || v === 'system'
}

function isLightThemeVariant(v: unknown): v is LightThemeVariant {
  return v === 'sheet' || v === 'sepia'
}

function isAccentPreset(v: unknown): v is AccentPreset {
  return v === 'default' || v === 'moss' || v === 'cobalt' || v === 'amber'
}

function isUiDensity(v: unknown): v is UiDensity {
  return v === 'comfortable' || v === 'compact'
}

function isMotionPreference(v: unknown): v is MotionPreference {
  return v === 'system' || v === 'normal' || v === 'reduced'
}

function isUiFontPreset(v: unknown): v is UiFontPreset {
  return v === 'default' || v === 'system' || v === 'reading' || v === 'kaiti' || v === 'custom'
}

function isMonoFontPreset(v: unknown): v is MonoFontPreset {
  return (
    v === 'default' ||
    v === 'sfmono' ||
    v === 'jetbrains' ||
    v === 'cascadia' ||
    v === 'fira' ||
    v === 'system' ||
    v === 'custom'
  )
}

function isUiFontScale(v: unknown): v is UiFontScale {
  return v === 90 || v === 100 || v === 110 || v === 120 || v === 130
}

function isMarkdownFontSize(v: unknown): v is MarkdownFontSize {
  return v === 13 || v === 14 || v === 15 || v === 16 || v === 18
}

function isMarkdownLineHeight(v: unknown): v is MarkdownLineHeight {
  return v === 'compact' || v === 'normal' || v === 'relaxed'
}

function isMarkdownWidthMode(v: unknown): v is MarkdownWidthMode {
  return v === 'readable' || v === 'full'
}

function isNavRailState(v: unknown): v is NavRailState {
  return v === 'rail' || v === 'expanded' || v === 'hidden'
}

function isCanvasWellTone(v: unknown): v is CanvasWellTone {
  return v === 'auto' || v === 'light' || v === 'dark' || v === 'checker'
}

/**
 * 归一化并补齐缺失/非法的外观偏好字段，兼容旧版 askify:theme 存储迁移。
 */
export function normalizeAppearanceSettings(
  raw: unknown,
  legacyTheme?: string | null,
): AppearanceSettings {
  const base: AppearanceSettings = { ...DEFAULT_APPEARANCE_SETTINGS }
  if (isThemeName(legacyTheme)) {
    base.themeMode = legacyTheme
  }
  if (!raw || typeof raw !== 'object') {
    return base
  }
  const obj = raw as Record<string, unknown>
  return {
    themeMode: isThemeMode(obj.themeMode) ? obj.themeMode : base.themeMode,
    systemLightTheme: isLightThemeVariant(obj.systemLightTheme)
      ? obj.systemLightTheme
      : base.systemLightTheme,
    accentPreset: isAccentPreset(obj.accentPreset) ? obj.accentPreset : base.accentPreset,
    density: isUiDensity(obj.density) ? obj.density : base.density,
    motion: isMotionPreference(obj.motion) ? obj.motion : base.motion,
    fontScale: isUiFontScale(obj.fontScale) ? obj.fontScale : base.fontScale,
    uiFontPreset: isUiFontPreset(obj.uiFontPreset) ? obj.uiFontPreset : base.uiFontPreset,
    customUiFont:
      typeof obj.customUiFont === 'string' ? sanitizeCustomFontName(obj.customUiFont) : '',
    monoFontPreset: isMonoFontPreset(obj.monoFontPreset) ? obj.monoFontPreset : base.monoFontPreset,
    customMonoFont:
      typeof obj.customMonoFont === 'string' ? sanitizeCustomFontName(obj.customMonoFont) : '',
    markdownFontSize: isMarkdownFontSize(obj.markdownFontSize)
      ? obj.markdownFontSize
      : base.markdownFontSize,
    markdownLineHeight: isMarkdownLineHeight(obj.markdownLineHeight)
      ? obj.markdownLineHeight
      : base.markdownLineHeight,
    markdownWidth: isMarkdownWidthMode(obj.markdownWidth) ? obj.markdownWidth : base.markdownWidth,
    markdownCodeWrap:
      typeof obj.markdownCodeWrap === 'boolean' ? obj.markdownCodeWrap : base.markdownCodeWrap,
    defaultNavState: isNavRailState(obj.defaultNavState)
      ? obj.defaultNavState
      : base.defaultNavState,
    defaultCanvasTone: isCanvasWellTone(obj.defaultCanvasTone)
      ? obj.defaultCanvasTone
      : base.defaultCanvasTone,
  }
}

/**
 * 解析最终生效皮肤：URL 显式 ?theme= 优先级最高，其次跟随系统或用户指定皮肤。
 */
export function resolveEffectiveTheme(
  settings: Pick<AppearanceSettings, 'themeMode' | 'systemLightTheme'>,
  prefersDark: boolean,
  urlThemeOverride?: ThemeName | null,
): ThemeName {
  if (urlThemeOverride && isThemeName(urlThemeOverride)) {
    return urlThemeOverride
  }
  if (settings.themeMode === 'system') {
    return prefersDark ? 'darkroom' : settings.systemLightTheme
  }
  return settings.themeMode
}

/**
 * 解析当前是否应启用减弱动效（关闭过渡动画与粒子特效）。
 */
export function resolveReducedMotion(
  motion: MotionPreference,
  prefersReducedMotion: boolean,
): boolean {
  if (motion === 'reduced') {
    return true
  }
  if (motion === 'normal') {
    return false
  }
  return prefersReducedMotion
}

/**
 * 构建正文字体 CSS 栈（支持本机自定义字体名安全回退）。
 */
export function resolveUiFontFamily(preset: UiFontPreset, customFont: string): string {
  if (preset === 'custom') {
    const clean = sanitizeCustomFontName(customFont)
    return clean ? `"${clean}", ${DEFAULT_UI_FONT_STACK}` : DEFAULT_UI_FONT_STACK
  }
  const found = UI_FONT_PRESETS.find((p) => p.value === preset)
  return found ? found.stack : DEFAULT_UI_FONT_STACK
}

/**
 * 构建等宽字体 CSS 栈（支持本机自定义字体名安全回退）。
 */
export function resolveMonoFontFamily(preset: MonoFontPreset, customFont: string): string {
  if (preset === 'custom') {
    const clean = sanitizeCustomFontName(customFont)
    return clean ? `"${clean}", ${DEFAULT_MONO_FONT_STACK}` : DEFAULT_MONO_FONT_STACK
  }
  const found = MONO_FONT_PRESETS.find((p) => p.value === preset)
  return found ? found.stack : DEFAULT_MONO_FONT_STACK
}

/**
 * 根据外观偏好与有效皮肤生成需要挂载到根节点的 CSS 变量映射；
 * 值为 null 表示应移除内联覆盖，交还 tokens.css 默认定义。
 */
export function buildAppearanceCssVars(
  settings: AppearanceSettings,
  effectiveTheme: ThemeName,
): Record<string, string | null> {
  const accentEntry = ACCENT_PRESETS.find((a) => a.value === settings.accentPreset)
  const accentTokens = accentEntry?.tokens ? accentEntry.tokens[effectiveTheme] : null

  return {
    '--askify-font-sans': resolveUiFontFamily(settings.uiFontPreset, settings.customUiFont),
    '--askify-font-mono': resolveMonoFontFamily(settings.monoFontPreset, settings.customMonoFont),
    '--askify-font-scale': String(settings.fontScale / 100),
    '--askify-md-font-size': `${settings.markdownFontSize}px`,
    '--askify-md-line-height': MARKDOWN_LINE_HEIGHT_MAP[settings.markdownLineHeight],
    '--askify-accent': accentTokens ? accentTokens.accent : null,
    '--askify-accent-soft': accentTokens ? accentTokens.soft : null,
    '--askify-accent-fg': accentTokens ? accentTokens.fg : null,
  }
}

export function getSystemPrefersDark(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) {
    return false
  }
  return window.matchMedia('(prefers-color-scheme: dark)').matches
}

export function getSystemPrefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) {
    return false
  }
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

/**
 * 从本机 localStorage 加载外观偏好，并兼容迁移旧版 askify:theme。
 */
export function loadAppearanceSettings(): AppearanceSettings {
  if (typeof window === 'undefined') {
    return { ...DEFAULT_APPEARANCE_SETTINGS }
  }
  try {
    const rawJson = window.localStorage.getItem(APPEARANCE_STORAGE_KEY)
    const legacyTheme = window.localStorage.getItem(LEGACY_THEME_STORAGE_KEY)
    if (rawJson) {
      return normalizeAppearanceSettings(JSON.parse(rawJson), legacyTheme)
    }
    return normalizeAppearanceSettings(null, legacyTheme)
  } catch {
    return { ...DEFAULT_APPEARANCE_SETTINGS }
  }
}

/**
 * 保存外观偏好到本机 localStorage，并同步更新旧版主题键以保证 popup 与旧脚本可读。
 */
export function saveAppearanceSettings(
  settings: AppearanceSettings,
  effectiveTheme: ThemeName,
): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    window.localStorage.setItem(APPEARANCE_STORAGE_KEY, JSON.stringify(settings))
    window.localStorage.setItem(LEGACY_THEME_STORAGE_KEY, effectiveTheme)
  } catch {
    // ignore storage restriction
  }
}

/**
 * 将外观偏好与有效皮肤一次性写入 DOM（html + body），支持主工作台、嵌入态与独立弹窗共享。
 */
export function applyAppearanceToDocument(
  settings: AppearanceSettings,
  options: {
    effectiveTheme: ThemeName
    reducedMotion: boolean
  },
): void {
  if (typeof document === 'undefined') {
    return
  }
  const { effectiveTheme, reducedMotion } = options
  const root = document.documentElement
  root.setAttribute('data-theme', effectiveTheme)
  root.setAttribute('data-density', settings.density)
  root.setAttribute('data-motion', reducedMotion ? 'reduced' : 'normal')
  root.setAttribute('data-md-width', settings.markdownWidth)
  root.setAttribute('data-md-code-wrap', settings.markdownCodeWrap ? 'true' : 'false')
  root.style.backgroundColor = THEME_GROUND_COLORS[effectiveTheme]
  root.style.colorScheme = effectiveTheme === 'darkroom' ? 'dark' : 'light'

  // 仅在 <html> 上维护 data-theme：若 <body> 同时带 data-theme，会命中 [data-theme="..."] 并将 <html> 的内联强调色/字体变量覆盖回默认值。
  if (document.body && document.body.hasAttribute('data-theme')) {
    document.body.removeAttribute('data-theme')
  }

  const vars = buildAppearanceCssVars(settings, effectiveTheme)
  for (const [k, v] of Object.entries(vars)) {
    if (v === null) {
      root.style.removeProperty(k)
    } else {
      root.style.setProperty(k, v)
    }
  }
}
