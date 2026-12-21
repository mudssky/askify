/**
 * 前端品牌、本地存储与 CSS 变量前缀真源常量。
 * 统一派生 localStorage 键名、回执文本前缀与主题变量名，避免字面量散落在各模块中漂移。
 */
export const APP_NAME = 'askify'
export const APP_DISPLAY_NAME = 'Askify'
export const ITEM_ID_PREFIX = 'ask'
export const STORAGE_PREFIX = `${APP_NAME}:`
export const CSS_VAR_PREFIX = `--${APP_NAME}-`

/** 拼接统一命名空间的 localStorage 键名（如 storageKey('appearance') -> 'askify:appearance'） */
export function storageKey(name: string): string {
  return `${STORAGE_PREFIX}${name}`
}

/** 拼接统一命名空间的 CSS 主题变量名（如 cssVar('accent') -> '--askify-accent'） */
export function cssVar(name: string): `--${string}` {
  return `${CSS_VAR_PREFIX}${name}` as `--${string}`
}
