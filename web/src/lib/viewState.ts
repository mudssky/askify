import { storageKey } from './brand'
import type { DesktopClientEvent } from './types'

export type MainViewTab = 'workbench' | 'history' | 'artifacts' | 'workspaces' | 'settings'

export const VIEW_STATE_STORAGE_KEY = storageKey('view-state')

export interface PersistedViewState {
  activeTab: MainViewTab
  selectedWorkspaceId?: string
}

export interface SoftNavResolution {
  nextTab?: MainViewTab
  focusItemId?: string
}

function isMainViewTab(v: unknown): v is MainViewTab {
  return (
    v === 'workbench' ||
    v === 'history' ||
    v === 'artifacts' ||
    v === 'workspaces' ||
    v === 'settings'
  )
}

/**
 * 读取上次离开时的视图现场（用于开启后台 WebView 释放策略后重新打开主窗时无缝恢复位置）。
 */
export function loadPersistedViewState(): PersistedViewState {
  if (typeof window === 'undefined') {
    return { activeTab: 'workbench' }
  }
  try {
    const raw = window.localStorage.getItem(VIEW_STATE_STORAGE_KEY)
    if (!raw) {
      return { activeTab: 'workbench' }
    }
    const parsed = JSON.parse(raw) as Record<string, unknown>
    return {
      activeTab: isMainViewTab(parsed.activeTab) ? parsed.activeTab : 'workbench',
      selectedWorkspaceId:
        typeof parsed.selectedWorkspaceId === 'string' && parsed.selectedWorkspaceId.trim()
          ? parsed.selectedWorkspaceId.trim()
          : undefined,
    }
  } catch {
    return { activeTab: 'workbench' }
  }
}

/**
 * 增量保存当前视图现场到 localStorage。
 */
export function savePersistedViewState(patch: Partial<PersistedViewState>): void {
  if (typeof window === 'undefined') {
    return
  }
  try {
    const current = loadPersistedViewState()
    const next: PersistedViewState = {
      ...current,
      ...patch,
    }
    window.localStorage.setItem(VIEW_STATE_STORAGE_KEY, JSON.stringify(next))
  } catch {
    // ignore storage restriction
  }
}

/**
 * 计算主工作台初始 Tab：URL 显式 ?item= 或 ?tab= 优先，其次恢复上次持久化的视图现场。
 */
export function resolveInitialMainTab(
  urlTab: MainViewTab | null,
  urlItemId: string | null,
  persisted: PersistedViewState,
): MainViewTab {
  if (urlItemId && urlItemId.trim()) {
    return 'workbench'
  }
  if (urlTab && isMainViewTab(urlTab)) {
    return urlTab
  }
  return persisted.activeTab
}

/**
 * 解析桌面回环 SSE 下发的软导航事件，返回需要切换的 Tab 与聚焦条目 ID（免整页重载）。
 */
export function resolveDesktopSoftEvent(ev: DesktopClientEvent): SoftNavResolution | null {
  if (!ev || typeof ev.type !== 'string') {
    return null
  }
  if (ev.type === 'desktop.focus_item') {
    const itemId = (ev.item_id ?? '').trim()
    if (!itemId) {
      return { nextTab: 'workbench' }
    }
    return {
      nextTab: 'workbench',
      focusItemId: itemId,
    }
  }
  if (ev.type === 'desktop.navigate_tab') {
    if (isMainViewTab(ev.tab)) {
      return { nextTab: ev.tab }
    }
    return null
  }
  return null
}
