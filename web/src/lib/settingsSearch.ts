import { i18n, t } from '../i18n'

export type SettingsSectionId =
  | 'sec-overview'
  | 'sec-onboarding'
  | 'sec-desktop-conn'
  | 'sec-desktop-popup'
  | 'sec-desktop-win-notify'
  | 'sec-desktop-memory'
  | 'sec-theme'
  | 'sec-typography'
  | 'sec-shortcuts'
  | 'sec-sounds'
  | 'sec-quiet-hours'
  | 'sec-notifications'
  | 'sec-routing'
  | 'sec-queue'
  | 'sec-share-defaults'
  | 'sec-prompt'
  | 'sec-task-sources'

export type SettingsSectionGroup = 'overview' | 'desktop' | 'general' | 'review' | 'data'

export type SettingsSectionScope = 'synced' | 'local' | 'readonly'

export interface SettingsSectionMeta {
  id: SettingsSectionId
  group: SettingsSectionGroup
  scope: SettingsSectionScope
  label: string
  desktopOnly?: boolean
  windowsOnly?: boolean
  keywords: readonly string[]
}

export interface SettingsSectionGroupBucket {
  group: SettingsSectionGroup
  label: string
  sections: SettingsSectionMeta[]
}

const GROUP_ORDER: readonly SettingsSectionGroup[] = [
  'overview',
  'desktop',
  'general',
  'review',
  'data',
]

function buildSectionKeywords(id: SettingsSectionId): string[] {
  const enLabel = i18n.t(`settingsSearch.${id}.label`, { lng: 'en' })
  const zhLabel = i18n.t(`settingsSearch.${id}.label`, { lng: 'zh-CN' })
  const enKw = i18n.t(`settingsSearch.${id}.keywords`, { lng: 'en' })
  const zhKw = i18n.t(`settingsSearch.${id}.keywords`, { lng: 'zh-CN' })
  return `${enLabel} ${zhLabel} ${enKw} ${zhKw}`.trim().split(/\s+/).filter(Boolean)
}

function makeSection(
  id: SettingsSectionId,
  group: SettingsSectionGroup,
  scope: SettingsSectionScope,
  desktopOnly?: boolean,
  windowsOnly?: boolean,
): SettingsSectionMeta {
  return {
    id,
    group,
    scope,
    ...(desktopOnly ? { desktopOnly: true } : {}),
    ...(windowsOnly ? { windowsOnly: true } : {}),
    get label() {
      return t(`settingsSearch.${id}.label`)
    },
    get keywords() {
      return buildSectionKeywords(id)
    },
  }
}

/**
 * 统一设置页全部区块的目录与检索索引（按 4 大分组 + 顶部概览与页面滚动顺序一致，支持中英文跨语言检索与旧术语别名）。
 */
export const SETTINGS_SECTIONS_CATALOG: readonly SettingsSectionMeta[] = [
  makeSection('sec-overview', 'overview', 'readonly'),
  makeSection('sec-onboarding', 'overview', 'local'),
  makeSection('sec-desktop-conn', 'desktop', 'local', true),
  makeSection('sec-desktop-popup', 'desktop', 'local', true),
  makeSection('sec-desktop-win-notify', 'desktop', 'local', true, true),
  makeSection('sec-desktop-memory', 'desktop', 'local', true),
  makeSection('sec-theme', 'general', 'synced'),
  makeSection('sec-typography', 'general', 'synced'),
  makeSection('sec-shortcuts', 'general', 'local'),
  makeSection('sec-sounds', 'general', 'synced'),
  makeSection('sec-quiet-hours', 'general', 'synced'),
  makeSection('sec-notifications', 'general', 'synced'),
  makeSection('sec-routing', 'review', 'synced'),
  makeSection('sec-queue', 'review', 'synced'),
  makeSection('sec-share-defaults', 'review', 'synced'),
  makeSection('sec-prompt', 'review', 'readonly'),
  makeSection('sec-task-sources', 'data', 'synced'),
]

/**
 * 返回当前环境（桌面壳 vs 浏览器，以及操作系统平台）下可见的设置区块列表。
 */
export function getAvailableSettingsSections(
  isDesktop: boolean,
  platform?: string,
): SettingsSectionMeta[] {
  return SETTINGS_SECTIONS_CATALOG.filter((sec) => {
    if (sec.desktopOnly && !isDesktop) {
      return false
    }
    if (sec.windowsOnly && platform !== 'windows') {
      return false
    }
    return true
  })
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

/**
 * 按固定分组顺序把过滤后的设置区块折叠成右侧目录分组桶（自动跳过空分组）。
 */
export function groupSettingsSections(
  sections: readonly SettingsSectionMeta[],
): SettingsSectionGroupBucket[] {
  const buckets: SettingsSectionGroupBucket[] = []
  for (const group of GROUP_ORDER) {
    const matched = sections.filter((sec) => sec.group === group)
    if (matched.length === 0) {
      continue
    }
    buckets.push({
      group,
      label: t(`settingsView.toc.groups.${group}`),
      sections: matched,
    })
  }
  return buckets
}
