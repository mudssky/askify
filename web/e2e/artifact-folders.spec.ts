import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('产物中心虚拟目录与路径深链闭环', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer()
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('创建虚拟目录、按 folder_path 归类过滤与 ?folder= 深链持久化', async ({ page }) => {
    await srv.apiJSON('/api/artifact-folders', {
      method: 'POST',
      body: JSON.stringify({ path: 'prototypes/v0.5' }),
    })

    await srv.apiJSON('/api/artifacts', {
      method: 'POST',
      body: JSON.stringify({
        title: 'v0.5 路由架构说明',
        kind: 'markdown',
        ref_type: 'inline',
        content: '# v0.5 Router Spec\n\nTanStack Router + Query.',
        folder_path: 'prototypes/v0.5',
        project: 'askify',
      }),
    })

    await srv.apiJSON('/api/artifacts', {
      method: 'POST',
      body: JSON.stringify({
        title: '未归类根目录草稿',
        kind: 'markdown',
        ref_type: 'inline',
        content: '# Root Draft',
        project: 'askify',
      }),
    })

    // 通过语义路径 + ?folder= 深链直接定位到虚拟目录
    await page.goto(`${srv.baseURL}/artifacts?folder=prototypes/v0.5&lang=zh-CN`)
    await expect(page.getByText('v0.5 路由架构说明').first()).toBeVisible()
    await expect(page.getByText('未归类根目录草稿')).toBeHidden()

    // 切到「未归类」目录验证过滤互斥
    await page
      .getByRole('button', { name: /未归类/ })
      .first()
      .click()
    await expect(page).toHaveURL(/folder=__unfiled__/)
    await expect(page.getByText('未归类根目录草稿').first()).toBeVisible()
    await expect(page.getByText('v0.5 路由架构说明')).toBeHidden()

    // 刷新页面后仍停留在未归类目录
    await page.reload()
    await expect(page.getByText('未归类根目录草稿').first()).toBeVisible()
  })
})
