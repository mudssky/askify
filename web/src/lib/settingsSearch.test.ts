import { describe, expect, it } from 'vitest'
import {
  filterSettingsSections,
  getAvailableSettingsSections,
  groupSettingsSections,
} from './settingsSearch'

describe('settings search helpers', () => {
  it('excludes desktop-only sections in browser mode and includes windows-only section only on Windows desktop', () => {
    const webSecs = getAvailableSettingsSections(false)
    const macSecs = getAvailableSettingsSections(true, 'darwin')
    const winSecs = getAvailableSettingsSections(true, 'windows')
    expect(webSecs.some((s) => s.id === 'sec-desktop-memory')).toBe(false)
    expect(macSecs.some((s) => s.id === 'sec-desktop-memory')).toBe(true)
    expect(macSecs.some((s) => s.id === 'sec-desktop-win-notify')).toBe(false)
    expect(winSecs.some((s) => s.id === 'sec-desktop-win-notify')).toBe(true)
    expect(winSecs.length).toBe(macSecs.length + 1)
    expect(filterSettingsSections(winSecs, 'sparse').map((s) => s.id)).toEqual([
      'sec-desktop-win-notify',
    ])
  })

  it('groups visible settings sections in page scroll order and omits empty groups', () => {
    const webGroups = groupSettingsSections(getAvailableSettingsSections(false))
    expect(webGroups.map((g) => g.group)).toEqual(['overview', 'general', 'review', 'data'])

    const desktopGroups = groupSettingsSections(getAvailableSettingsSections(true))
    expect(desktopGroups.map((g) => g.group)).toEqual([
      'overview',
      'desktop',
      'general',
      'review',
      'data',
    ])
  })

  it('matches settings sections by Chinese, English, legacy aliases, and multi-token queries', () => {
    const all = getAvailableSettingsSections(true)
    expect(filterSettingsSections(all, '')).toHaveLength(all.length)
    expect(filterSettingsSections(all, 'gitlab').map((s) => s.id)).toEqual(['sec-task-sources'])
    expect(filterSettingsSections(all, '路由').map((s) => s.id)).toContain('sec-routing')
    expect(filterSettingsSections(all, '回复模式').map((s) => s.id)).toEqual(['sec-routing'])
    expect(filterSettingsSections(all, '队列调度').map((s) => s.id)).toEqual(['sec-queue'])
    expect(filterSettingsSections(all, 'markdown 换行').map((s) => s.id)).toEqual([
      'sec-typography',
    ])
    expect(filterSettingsSections(all, 'webview 内存').map((s) => s.id)).toEqual([
      'sec-desktop-memory',
    ])
    expect(filterSettingsSections(all, '后台内存模式').map((s) => s.id)).toEqual([
      'sec-desktop-memory',
    ])
    expect(filterSettingsSections(all, '极简浏览器').map((s) => s.id)).toEqual([
      'sec-desktop-memory',
    ])
    expect(filterSettingsSections(all, '主题 强调色').map((s) => s.id)).toEqual(['sec-theme'])
    expect(filterSettingsSections(all, '勿扰 锁屏').map((s) => s.id)).toEqual(['sec-desktop-popup'])
    expect(filterSettingsSections(all, '不存在的配置项')).toEqual([])
  })
})
