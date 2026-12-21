import { describe, expect, it } from 'vitest'
import { filterSettingsSections, getAvailableSettingsSections } from './settingsSearch'

describe('settings search helpers', () => {
  it('excludes desktop-only sections in browser mode and includes them in desktop mode', () => {
    const webSecs = getAvailableSettingsSections(false)
    const desktopSecs = getAvailableSettingsSections(true)
    expect(webSecs.some((s) => s.id === 'sec-desktop-memory')).toBe(false)
    expect(desktopSecs.some((s) => s.id === 'sec-desktop-memory')).toBe(true)
    expect(desktopSecs.length).toBeGreaterThan(webSecs.length)
  })

  it('matches settings sections by Chinese, English, and multi-token queries', () => {
    const all = getAvailableSettingsSections(true)
    expect(filterSettingsSections(all, '')).toHaveLength(all.length)
    expect(filterSettingsSections(all, 'gitlab').map((s) => s.id)).toEqual(['sec-task-sources'])
    expect(filterSettingsSections(all, 'markdown 换行').map((s) => s.id)).toEqual([
      'sec-typography',
    ])
    expect(filterSettingsSections(all, 'webview 内存').map((s) => s.id)).toEqual([
      'sec-desktop-memory',
    ])
    expect(filterSettingsSections(all, '主题 强调色').map((s) => s.id)).toEqual(['sec-theme'])
    expect(filterSettingsSections(all, '勿扰 锁屏').map((s) => s.id)).toEqual(['sec-desktop-popup'])
    expect(filterSettingsSections(all, '不存在的配置项')).toEqual([])
  })
})
