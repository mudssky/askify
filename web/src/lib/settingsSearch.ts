import { i18n, t } from '../i18n'

export type SettingsSectionId =
  | 'sec-overview'
  | 'sec-desktop-conn'
  | 'sec-desktop-popup'
  | 'sec-desktop-memory'
  | 'sec-theme'
  | 'sec-typography'
  | 'sec-shortcuts'
  | 'sec-sounds'
  | 'sec-task-sources'
  | 'sec-routing'
  | 'sec-queue'
  | 'sec-prompt'

export interface SettingsSectionMeta {
  id: SettingsSectionId
  label: string
  desktopOnly?: boolean
  keywords: readonly string[]
}

function buildSectionKeywords(id: SettingsSectionId): string[] {
  const enLabel = i18n.t(`settingsSearch.${id}.label`, { lng: 'en' })
  const zhLabel = i18n.t(`settingsSearch.${id}.label`, { lng: 'zh-CN' })
  const enKw = i18n.t(`settingsSearch.${id}.keywords`, { lng: 'en' })
  const zhKw = i18n.t(`settingsSearch.${id}.keywords`, { lng: 'zh-CN' })
  return `${enLabel} ${zhLabel} ${enKw} ${zhKw}`.trim().split(/\s+/).filter(Boolean)
}

function makeSection(id: SettingsSectionId, desktopOnly?: boolean): SettingsSectionMeta {
  return {
    id,
    ...(desktopOnly ? { desktopOnly: true } : {}),
    get label() {
      return t(`settingsSearch.${id}.label`)
    },
    get keywords() {
      return buildSectionKeywords(id)
    },
  }
}

/**
 * 统一设置页全部区块的目录与检索索引（支持中英文跨语言检索、功能别名与常见参数词）。
 */
export const SETTINGS_SECTIONS_CATALOG: readonly SettingsSectionMeta[] = [
  makeSection('sec-overview'),
  makeSection('sec-desktop-conn', true),
  makeSection('sec-desktop-popup', true),
  makeSection('sec-desktop-memory', true),
  makeSection('sec-theme'),
  makeSection('sec-typography'),
  makeSection('sec-shortcuts'),
  makeSection('sec-sounds'),
  makeSection('sec-task-sources'),
  makeSection('sec-routing'),
  makeSection('sec-queue'),
  makeSection('sec-prompt'),
]

/**
 * 返回当前环境（桌面壳 vs 浏览器）下可见的设置区块列表。
 */
export function getAvailableSettingsSections(isDesktop: boolean): SettingsSectionMeta[] {
  return SETTINGS_SECTIONS_CATALOG.filter((sec) => isDesktop || !sec.desktopOnly)
}

/**
 * 对设置区块列表执行空格分词多条件实时检索（大小写不敏感，跨中英文双语匹配）。
 */
export function filterSettingsSections(
  sections: readonly SettingsSectionMeta[],
  query: string,
): SettingsSectionMeta[] {
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean)
  if (tokens.length === 0) {
    return [...sections]
  }
  return sections.filter((sec) => {
    const haystack = [sec.id, sec.label, ...sec.keywords].join(' ').toLowerCase()
    return tokens.every((tk) => haystack.includes(tk))
  })
}
