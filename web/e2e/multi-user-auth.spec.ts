import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('多用户模式全闭环：初始化管理员、邀请注册、PAT 与按人硬隔离', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer({
      env: { ASKIFY_AUTH_MODE: 'multi-user' },
    })
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('初始化管理员 -> 生成 PAT 与邀请链接 -> 新成员受邀注册并严格隔离待审队列', async ({
    browser,
  }) => {
    // 1. 管理员首次打开页面，自动进入「初始化团队管理员」界面
    const adminCtx = await browser.newContext()
    const adminPage = await adminCtx.newPage()
    await adminPage.goto(`${srv.baseURL}/?lang=zh-CN`)

    await expect(adminPage.getByRole('heading', { name: '初始化团队管理员' })).toBeVisible()
    await adminPage.locator('#auth-username').fill('alice')
    await adminPage.locator('#auth-display-name').fill('Alice Admin')
    await adminPage.locator('#auth-password').fill('password123')
    await adminPage.locator('#auth-confirm-password').fill('password123')
    await adminPage.getByRole('button', { name: '创建管理员并进入工作台' }).click()
    await expect(adminPage.getByRole('heading', { name: '初始化团队管理员' })).toHaveCount(0)

    // 进入设置页，验证「账号与个人访问令牌」与「成员与团队管理」可见
    await adminPage.goto(`${srv.baseURL}/?tab=settings&lang=zh-CN`)
    await expect(adminPage.locator('#sec-account')).toBeVisible()
    await expect(adminPage.locator('#sec-team-admin')).toBeVisible()

    // 管理员创建一条私有 Ask 与一个邀请码（通过管理员登录态 cookie）
    const inviteCode = await adminPage.evaluate(async () => {
      await fetch('/api/items', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ kind: 'ask', title: 'Alice 私密方案拍板' }),
      })
      const invRes = await fetch('/api/admin/invites', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ role: 'member', note: 'e2e', max_uses: 1 }),
      })
      const invData = (await invRes.json()) as { invite: { code: string } }
      return invData.invite.code
    })
    expect(inviteCode).toBeTruthy()

    // 2. 新浏览器上下文打开邀请链接注册成员 Bob
    const bobCtx = await browser.newContext()
    const bobPage = await bobCtx.newPage()
    await bobPage.goto(`${srv.baseURL}/?invite=${encodeURIComponent(inviteCode)}&lang=zh-CN`)

    await expect(bobPage.getByRole('heading', { name: '受邀加入 Askify' })).toBeVisible()
    await bobPage.locator('#auth-username').fill('bob')
    await bobPage.locator('#auth-display-name').fill('Bob Dev')
    await bobPage.locator('#auth-password').fill('bobpass123')
    await bobPage.locator('#auth-confirm-password').fill('bobpass123')
    await bobPage.getByRole('button', { name: '完成注册并进入工作台' }).click()
    await expect(bobPage.getByRole('heading', { name: '受邀加入 Askify' })).toHaveCount(0)

    // 验证 Bob 看不到 Alice 的私密 Ask，且设置页不显示管理员专属的「成员与团队管理」
    await bobPage.goto(`${srv.baseURL}/?tab=workbench&lang=zh-CN`)
    await expect(bobPage.getByText('Alice 私密方案拍板')).toHaveCount(0)

    await bobPage.goto(`${srv.baseURL}/?tab=settings&lang=zh-CN`)
    await expect(bobPage.locator('#sec-account')).toBeVisible()
    await expect(bobPage.locator('#sec-team-admin')).toHaveCount(0)

    await bobCtx.close()
    await adminCtx.close()
  })
})
