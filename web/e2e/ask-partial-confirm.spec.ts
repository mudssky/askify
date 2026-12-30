import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('多题 Ask 手动提交校验', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer()
  })
  test.afterAll(async () => {
    await srv.stop()
  })

  for (const popup of [false, true]) {
    test(`${popup ? '桌面弹窗' : '主窗口'}：选择后漏答多选题，回车确认不影响讨论或跳过`, async ({
      page,
    }) => {
      const { id } = await srv.apiJSON<{ id: string }>('/api/items', {
        method: 'POST',
        body: JSON.stringify({
          kind: 'ask',
          title: '选择发布范围',
          ask: {
            questions: [
              { id: 'date', question: '选择日期', options: [{ key: 'now', label: '今天' }] },
              {
                id: 'target',
                question: '选择平台',
                multi_select: true,
                options: [{ key: 'web', label: '浏览器' }],
              },
            ],
          },
        }),
      })
      await page.goto(
        srv.baseURL +
          (popup ? `/popup.html?kind=item&id=${id}&lang=zh-CN` : `/asks/${id}?lang=zh-CN`),
      )
      await page.getByRole('button', { name: /今天/ }).click()
      await expect(page.getByText('选择平台', { exact: true })).toBeVisible()
      await page.keyboard.press('Enter')
      const dialog = page.getByRole('dialog')
      await expect(dialog).toContainText('第 2 题：选择平台')
      await page.keyboard.press('c')
      await expect(dialog).toBeVisible()
      await dialog.getByRole('button', { name: '返回作答' }).click()
      const feedback = page.waitForRequest((req) => req.url().endsWith(`/api/items/${id}/feedback`))
      await page.getByRole('button', { name: popup ? /回对话聊聊/ : '跳过', exact: true }).click()
      expect((await feedback).postDataJSON().decision).toBe(popup ? 'discuss' : 'dismissed')
    })

    test(`${popup ? '桌面弹窗' : '主窗口'}：空答拦截、漏答返回与明确提交`, async ({ page }) => {
      const item = await srv.apiJSON<{ id: string }>('/api/items', {
        method: 'POST',
        body: JSON.stringify({
          kind: 'ask',
          title: '发布计划',
          ask: {
            questions: [
              { id: 'date', header: '日期', question: '什么时候发布？', allow_free_text: true },
              { id: 'target', header: '平台', question: '发布到哪些平台？', allow_free_text: true },
            ],
          },
        }),
      })
      const path = popup
        ? `/popup.html?kind=item&id=${item.id}&lang=zh-CN`
        : `/asks/${item.id}?lang=zh-CN`
      const feedbackPath = `/api/items/${item.id}/feedback`
      const sent: unknown[] = []
      page.on('request', (req) => {
        if (req.url().endsWith(feedbackPath) && req.method() === 'POST') {
          sent.push(req.postDataJSON())
        }
      })
      if (popup) {
        await page.setViewportSize({ width: 620, height: 420 })
      }
      await page.goto(srv.baseURL + path)
      const input = page.locator('textarea:visible').first()
      const dialog = page.getByRole('dialog')
      await input.fill('   ')
      await input.press('Control+Enter')
      await expect(page.getByRole('button', { name: '请至少回答一道题' })).toBeDisabled()
      await input.fill('下周')
      await input.press('Control+Enter')
      await expect(dialog).toContainText('第 2 题：发布到哪些平台？')
      await expect(dialog.getByRole('button', { name: '返回作答' })).toBeFocused()
      await page.keyboard.press('Enter')
      await expect(dialog).toHaveCount(0)
      await expect(page.getByText('发布到哪些平台？', { exact: true })).toBeVisible()
      await expect(input).toHaveValue('')
      const partial = page.getByRole('button', { name: '提交回复 (1/2)' })
      await partial.click()
      await expect(dialog).toBeVisible()
      await page.keyboard.press('Escape')
      await expect(dialog).toHaveCount(0)
      expect(sent).toHaveLength(0)
      const response = page.waitForResponse((res) => res.url().endsWith(feedbackPath))
      if (popup) {
        await partial.click()
        await dialog.getByRole('button', { name: '仍然提交' }).click()
      } else {
        await input.fill('桌面端')
        await page.getByRole('button', { name: '提交回复 (2/2)' }).click()
      }
      expect((await response).ok()).toBe(true)
      expect(sent).toEqual([
        expect.objectContaining({
          decision: 'answered',
          answers: { date: { note: '下周' }, target: popup ? {} : { note: '桌面端' } },
        }),
      ])
    })
  }
})
