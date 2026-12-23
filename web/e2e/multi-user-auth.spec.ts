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

    // 验证多用户模式下 /api/mode 按人隔离且普通成员不可修改实例级策略
    await adminPage.evaluate(async () => {
      await fetch('/api/mode', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          default_mode: 'manual',
          auto_snapshot_local_files: true,
        }),
      })
    })
    const bobSavedMode = await bobPage.evaluate(async () => {
      const r = await fetch('/api/mode', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          default_mode: 'auto',
          auto_snapshot_local_files: false,
        }),
      })
      return (await r.json()) as { default_mode: string; auto_snapshot_local_files: boolean }
    })
    expect(bobSavedMode.default_mode).toBe('auto')
    expect(bobSavedMode.auto_snapshot_local_files).toBe(true)

    const aliceModeAfterBob = await adminPage.evaluate(async () => {
      const r = await fetch('/api/mode')
      return (await r.json()) as { default_mode: string; auto_snapshot_local_files: boolean }
    })
    expect(aliceModeAfterBob.default_mode).toBe('manual')
    expect(aliceModeAfterBob.auto_snapshot_local_files).toBe(true)

    await bobCtx.close()
    await adminCtx.close()
  })
})

test.describe('全新自托管开局模式引导（无环境变量自动进入模式二选一）', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer({
      listenHost: '0.0.0.0',
    })
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('首次打开网页展示模式选择 -> 选多用户创建管理员 -> 进入工作台且不可重复初始化', async ({
    browser,
  }) => {
    const ctx = await browser.newContext()
    const page = await ctx.newPage()
    await page.goto(`${srv.baseURL}/?lang=zh-CN`)

    await expect(
      page.getByRole('heading', { name: '欢迎部署 Askify · 选择运行模式' }),
    ).toBeVisible()
    await page.getByRole('button', { name: '选择多用户模式并创建管理员' }).click()

    await expect(page.getByRole('heading', { name: '初始化团队管理员' })).toBeVisible()
    const initPwd = 'x'.repeat(10)
    await page.locator('#auth-username').fill('owner')
    await page.locator('#auth-display-name').fill('Team Owner')
    await page.locator('#auth-password').fill(initPwd)
    await page.locator('#auth-confirm-password').fill(initPwd)
    await page.getByRole('button', { name: '创建管理员并进入工作台' }).click()
    await expect(page.getByRole('heading', { name: '初始化团队管理员' })).toHaveCount(0)

    // 验证左侧栏左下角账号头像入口 -> 独立 /profile 资料页（切换离线头像风格 + 当前会话）
    const accountTrigger = page.getByRole('button', { name: /当前账号：Team Owner/ })
    await expect(accountTrigger).toBeVisible()
    await accountTrigger.click()
    await expect(page.getByRole('menuitem', { name: '个人资料与头像' })).toBeVisible()
    await expect(page.getByRole('menuitem', { name: '退出登录' })).toBeVisible()
    await page.getByRole('menuitem', { name: '个人资料与头像' }).click()
    await expect(page.getByRole('heading', { name: '个人资料与账号' })).toBeVisible()
    await expect(page.getByText('当前会话')).toBeVisible()

    // 切换离线生成头像风格为「纸艺几何」并验证持久化至 /api/me
    await page.getByRole('button', { name: '纸艺几何' }).click()
    await expect
      .poll(async () => {
        const me = await page.evaluate(async () => {
          const r = await fetch('/api/me')
          return (await r.json()) as { user?: { avatar_url?: string } }
        })
        return me.user?.avatar_url ?? ''
      })
      .toMatch(/^preset:bauhaus:/)

    // 从左下角账号菜单直达团队管理
    await accountTrigger.click()
    await page.getByRole('menuitem', { name: '团队与成员管理' }).click()
    await expect(page.locator('#sec-account')).toBeVisible()
    await expect(page.locator('#sec-team-admin')).toBeVisible()

    // 确认 init-mode 已被永久锁定
    const repeatStatus = await page.evaluate(async () => {
      const r = await fetch('/api/auth/init-mode', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mode: 'single' }),
      })
      return r.status
    })
    expect(repeatStatus).toBe(409)

    await ctx.close()
  })
})
