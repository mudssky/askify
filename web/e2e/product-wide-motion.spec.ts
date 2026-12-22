import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('全产品微动效体系与减弱动效降级闭环', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer()
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('动效 Tokens、模态框与浮层统一 Surface 挂载，以及减弱动效自动关闭动画', async ({ page }) => {
    await page.goto(`${srv.baseURL}/?lang=zh-CN`)
    await page.waitForLoadState('networkidle')

    // 1. 校验 :root 动效 Design Tokens 已注入（兼容 Vite CSS 压缩将 120ms 转为 .12s）
    const toMs = (raw: string): number => {
      if (raw.endsWith('ms')) return Number.parseFloat(raw)
      if (raw.endsWith('s')) return Math.round(Number.parseFloat(raw) * 1000)
      return Number.NaN
    }
    const tokens = await page.evaluate(() => {
      const cs = getComputedStyle(document.documentElement)
      return {
        fast: cs.getPropertyValue('--askify-motion-fast').trim(),
        normal: cs.getPropertyValue('--askify-motion-normal').trim(),
        panel: cs.getPropertyValue('--askify-motion-panel').trim(),
        easeOut: cs.getPropertyValue('--askify-ease-out').trim(),
      }
    })
    expect(toMs(tokens.fast)).toBe(120)
    expect(toMs(tokens.normal)).toBe(170)
    expect(toMs(tokens.panel)).toBe(210)
    expect(tokens.easeOut).toContain('cubic-bezier')

    // 2. 打开命令面板（ModalShell），确认 modal-panel 与 modal-backdrop 挂载并启用入场动画
    await page.keyboard.press('Control+k')
    const modalPanel = page.locator('[data-motion-surface="modal-panel"]').first()
    await expect(modalPanel).toBeVisible()
    await expect(modalPanel).toHaveAttribute('data-motion-state', 'open')
    const normalAnim = await modalPanel.evaluate((el) => getComputedStyle(el).animationName)
    expect(normalAnim).not.toBe('none')

    // Esc 关闭后顺利卸载
    await page.keyboard.press('Escape')
    await expect(modalPanel).toHaveCount(0)

    // 3. 打开顶栏通知中心浮层，确认 popover-panel + top-right 锚点挂载并可收起
    const bellBtn = page.locator('[data-notice-bell-trigger="true"]').first()
    await bellBtn.click()
    const noticePopover = page.locator('[data-motion-surface="popover-panel"]').first()
    await expect(noticePopover).toBeVisible()
    await expect(noticePopover).toHaveAttribute('data-popover-origin', 'top-right')
    await page.keyboard.press('Escape')
    await expect(noticePopover).toHaveCount(0)

    // 4. 开启应用内减弱动效（data-motion="reduced"），确认动画自动降级为 none 且无延迟关闭
    await page.evaluate(() => {
      document.documentElement.setAttribute('data-motion', 'reduced')
    })
    await page.keyboard.press('Control+k')
    await expect(modalPanel).toBeVisible()
    const reducedAnim = await modalPanel.evaluate((el) => getComputedStyle(el).animationName)
    expect(reducedAnim).toBe('none')
    await page.keyboard.press('Escape')
    await expect(modalPanel).toHaveCount(0)
  })
})
