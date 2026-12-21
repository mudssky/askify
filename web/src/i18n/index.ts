import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { storageKey } from '../lib/brand'
import en from './locales/en.json'
import zhCN from './locales/zh-CN.json'

export type AppLocale = 'zh-CN' | 'en'

export const SUPPORTED_LOCALES: readonly AppLocale[] = ['zh-CN', 'en'] as const
export const FALLBACK_LOCALE: AppLocale = 'en'
export const LANGUAGE_STORAGE_KEY = storageKey('language')

export const LOCALE_OPTIONS: readonly { value: AppLocale; label: string; shortLabel: string }[] = [
  { value: 'zh-CN', label: '简体中文', shortLabel: '中文' },
  { value: 'en', label: 'English', shortLabel: 'EN' },
]

/**
 * 将任意语言标签（如 zh、zh-Hans、zh_CN、en-US）归一化为受支持的 AppLocale；
 * 无法识别时返回 null。
 */
export function normalizeLocale(raw: unknown): AppLocale | null {
  if (typeof raw !== 'string') {
    return null
  }
  const normalized = raw.trim().toLowerCase().replace('_', '-')
  if (!normalized) {
    return null
  }
  if (normalized === 'zh' || normalized.startsWith('zh-')) {
    return 'zh-CN'
  }
  if (normalized === 'en' || normalized.startsWith('en-')) {
    return 'en'
  }
  return null
}

/**
 * 按优先级推导初始界面语言：
 * 1. URL 参数 `?lang=...`（适配嵌入宿主与深链显式覆盖）；
 * 2. 本机 `localStorage` 持久化偏好；
 * 3. 浏览器/系统语言 `navigator.language`（命中 `zh*` 使用 `zh-CN`，其余默认 `en`）；
 * 4. 兜底回退至 `en`。
 */
export function resolveInitialLocale(options?: {
  search?: string
  stored?: string | null
  navigatorLanguage?: string | null
}): AppLocale {
  const searchStr =
    options?.search !== undefined
      ? options.search
      : typeof window !== 'undefined'
        ? window.location.search
        : ''
  if (searchStr) {
    try {
      const params = new URLSearchParams(searchStr)
      const fromUrl = normalizeLocale(params.get('lang'))
      if (fromUrl) {
        return fromUrl
      }
    } catch {
      // ignore invalid query strings
    }
  }

  let storedVal = options?.stored
  if (storedVal === undefined && typeof window !== 'undefined' && window.localStorage) {
    try {
      storedVal = window.localStorage.getItem(LANGUAGE_STORAGE_KEY)
    } catch {
      storedVal = null
    }
  }
  const fromStorage = normalizeLocale(storedVal)
  if (fromStorage) {
    return fromStorage
  }

  const navLang =
    options?.navigatorLanguage !== undefined
      ? options.navigatorLanguage
      : typeof navigator !== 'undefined'
        ? (navigator.language ?? navigator.languages?.[0] ?? null)
        : null
  const fromNav = normalizeLocale(navLang)
  if (fromNav) {
    return fromNav
  }

  return FALLBACK_LOCALE
}

export function applyDocumentLang(locale: AppLocale): void {
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.lang = locale
  }
}

const initialLocale = resolveInitialLocale()

void i18next.use(initReactI18next).init({
  resources: {
    en: { translation: en },
    'zh-CN': { translation: zhCN },
  },
  lng: initialLocale,
  fallbackLng: FALLBACK_LOCALE,
  supportedLngs: [...SUPPORTED_LOCALES],
  load: 'currentOnly',
  interpolation: {
    escapeValue: false,
  },
  returnNull: false,
})

applyDocumentLang(initialLocale)

i18next.on('languageChanged', (lng) => {
  const norm = normalizeLocale(lng) ?? FALLBACK_LOCALE
  applyDocumentLang(norm)
})

// 监听同源其他窗口（主窗 ↔ 置顶弹窗）对语言偏好的修改，实时同步无需刷新
if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
  window.addEventListener('storage', (event) => {
    if (event.key !== LANGUAGE_STORAGE_KEY) {
      return
    }
    const next = normalizeLocale(event.newValue)
    if (next && next !== getAppLocale()) {
      void i18next.changeLanguage(next)
    }
  })
}

/** 读取当前生效的界面语言 */
export function getAppLocale(): AppLocale {
  return normalizeLocale(i18next.language) ?? FALLBACK_LOCALE
}

/** 切换界面语言，默认同步持久化到 localStorage 并更新 <html lang> */
export function setAppLocale(locale: AppLocale, options?: { persist?: boolean }): AppLocale {
  const next = normalizeLocale(locale) ?? FALLBACK_LOCALE
  if (options?.persist !== false && typeof window !== 'undefined' && window.localStorage) {
    try {
      window.localStorage.setItem(LANGUAGE_STORAGE_KEY, next)
    } catch {
      // ignore quota/private mode errors
    }
  }
  applyDocumentLang(next)
  if (getAppLocale() !== next) {
    void i18next.changeLanguage(next)
  }
  return next
}

/** 读取当前语言下的 Intl locale 标识符，用于日期/数字格式化 */
export function getIntlLocale(): string {
  return getAppLocale() === 'zh-CN' ? 'zh-CN' : 'en-US'
}

export const i18n = i18next
export const t = i18next.t.bind(i18next)
export default i18next
