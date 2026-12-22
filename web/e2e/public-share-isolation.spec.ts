import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('公开分享域硬隔离与投票闭环 (/s/{code})', () => {
  const MASTER_TOKEN = 'e2e-master-token-secret-2026'
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer({ token: MASTER_TOKEN })
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('未登录 401 硬隔离、#code= 静默解锁抹除、投票改票覆盖、一次性拍板锁定与设备别名持久化', async ({
    browser,
    request,
  }) => {
    // 1. 硬隔离校验：未带主 Token 访问 `/` 与 `/api/items` 均返回 401
    const unauthRoot = await request.get(`${srv.baseURL}/`)
    expect(unauthRoot.status()).toBe(401)
    const unauthItems = await request.get(`${srv.baseURL}/api/items`)
    expect(unauthItems.status()).toBe(401)

    // 2. 通过主 Token 造一条多选项 Ask，并分别签发：
    //    - 带提取码的 vote 分享链接（先投后揭晓 + 允许改票覆盖）
    //    - 一次性拍板 signoff 分享链接（提交后自动锁定）
    const item = await srv.apiJSON<{ id: string }>('/api/items', {
      method: 'POST',
      body: JSON.stringify({
        kind: 'ask',
        title: '公开分享隔离与投票回归测试 Ask',
        summary: '验证公开短链、提取码直达解锁、杂志进度条改票与一次性拍板锁。',
        project: 'askify-e2e',
        ask: {
          allow_free_text: true,
          options: [
            {
              key: 'rustfs',
              label: 'RustFS 预签名直传',
              desc: '零中转高效上传',
              recommended: true,
            },
            { key: 'local', label: '本地 SQLite + Blob', desc: '零外部依赖单机存储' },
          ],
        },
      }),
    })

    const voteShare = await srv.apiJSON<{
      short_code: string
      passcode?: string
      direct_url?: string
    }>('/api/shares', {
      method: 'POST',
      body: JSON.stringify({
        target_kind: 'ask',
        target_id: item.id,
        mode: 'vote',
        passcode: '2468',
        allow_revote: true,
        show_results_before_vote: false,
      }),
    })

    const signoffShare = await srv.apiJSON<{
      short_code: string
    }>('/api/shares', {
      method: 'POST',
      body: JSON.stringify({
        target_kind: 'ask',
        target_id: item.id,
        mode: 'signoff',
        signoff_label: '架构终审',
        one_time_lock: true,
      }),
    })

    // 3. 访客隔离浏览器上下文（零主 Token Cookie）：打开 #code=2468 免输直达链接
    const guestCtx = await browser.newContext({ locale: 'zh-CN' })
    const guestPage = await guestCtx.newPage()

    await guestPage.goto(`${srv.baseURL}/s/${voteShare.short_code}#code=2468`)
    await expect(
      guestPage.getByText('已通过直达链接自动静默解锁，并已清除地址栏提取码'),
    ).toBeVisible()
    await expect(
      guestPage.getByRole('heading', { name: '公开分享隔离与投票回归测试 Ask' }),
    ).toBeVisible()
    // 验证地址栏 hash 提取码已被抹除
    const hashAfterUnlock = await guestPage.evaluate(() => window.location.hash)
    expect(hashAfterUnlock).toBe('')

    // 4. 访客首次投票 -> 杂志进度条揭晓（1 票，100%）
    await guestPage.getByRole('button', { name: /RustFS 预签名直传/ }).click()
    await guestPage.locator('#share-guest-nickname').fill('访客小陈')
    await guestPage.locator('#share-guest-note').fill('首轮倾向 RustFS')
    await guestPage.getByRole('button', { name: '提交选择并查看比例' }).click()

    await expect(guestPage.getByText('100%').first()).toBeVisible()
    await expect(guestPage.getByText(/1/).first()).toBeVisible()
    await expect(guestPage.getByRole('button', { name: '更新我的选择' })).toBeVisible()

    // 5. 访客改票至第二项 -> 覆盖旧票不重复计数（总票数仍为 1）
    await guestPage.getByRole('button', { name: /本地 SQLite \+ Blob/ }).click()
    await guestPage.locator('#share-guest-note').fill('改票选单机方案')
    await guestPage.getByRole('button', { name: '更新我的选择' }).click()

    const summaryAfterRevote = await srv.apiJSON<{
      total_votes: number
      questions: Array<{ options: Array<{ key: string; count: number; percent: number }> }>
    }>(`/api/items/${item.id}/share-summary`)
    expect(summaryAfterRevote.total_votes).toBe(1)
    const opts = summaryAfterRevote.questions[0]?.options ?? []
    expect(opts.find((o) => o.key === 'rustfs')?.count).toBe(0)
    expect(opts.find((o) => o.key === 'local')?.count).toBe(1)

    // 6. 另一位访客（独立设备视口，匿名不填称呼）走一次性拍板链接 -> 提交后自动锁定
    const signoffCtx = await browser.newContext({
      locale: 'zh-CN',
      viewport: { width: 1280, height: 800 },
      userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AskifySignoffE2E/1.0',
    })
    const signoffPage = await signoffCtx.newPage()
    await signoffPage.goto(`${srv.baseURL}/s/${signoffShare.short_code}`)
    await expect(signoffPage.getByText('架构终审').first()).toBeVisible()
    await signoffPage.getByRole('button', { name: /RustFS 预签名直传/ }).click()
    await signoffPage.getByRole('button', { name: '确认拍板并盖章' }).click()

    await expect(signoffPage.getByText('已完成拍板确认')).toBeVisible()
    await expect(
      signoffPage.getByText('此一次性拍板链接已完成并自动锁定，无法二次修改。'),
    ).toBeVisible()
    await expect(signoffPage.getByRole('button', { name: '确认拍板并盖章' })).toBeHidden()

    // 刷新页面仍处于锁定只读态
    await signoffPage.reload()
    await expect(signoffPage.getByText('已完成拍板确认')).toBeVisible()
    await expect(signoffPage.getByRole('button', { name: '确认拍板并盖章' })).toBeHidden()

    await guestCtx.close()
    await signoffCtx.close()

    // 7. 所有者端持主 Token 登录，打开全员明细、行内标记匿名设备别名并刷新验证持久化
    const ownerCtx = await browser.newContext({ locale: 'zh-CN' })
    const ownerPage = await ownerCtx.newPage()
    await ownerPage.goto(`${srv.baseURL}/asks/${item.id}?token=${MASTER_TOKEN}&lang=zh-CN`)

    const detailsBtn = ownerPage.getByRole('button', { name: /查看全员明细 \(2\)/ })
    await expect(detailsBtn).toBeVisible()
    await detailsBtn.click()

    const dialog = ownerPage.getByRole('dialog', { name: '全员投票与设备明细' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByText('访客小陈')).toBeVisible()

    // 行内标记第一条设备别名
    await dialog.getByRole('button', { name: '+ 标记设备' }).first().click()
    await dialog.locator('input[type="text"]').last().fill('设计总监-Alice')
    await dialog.getByRole('button', { name: '保存' }).first().click()
    await expect(dialog.getByText('设计总监-Alice').first()).toBeVisible()

    // 刷新整个工作台后重新打开全员明细，验证别名已持久化到 SQLite
    await ownerPage.reload()
    await ownerPage.getByRole('button', { name: /查看全员明细 \(2\)/ }).click()
    const reloadedDialog = ownerPage.getByRole('dialog', { name: '全员投票与设备明细' })
    await expect(reloadedDialog).toBeVisible()
    await expect(reloadedDialog.getByText('设计总监-Alice').first()).toBeVisible()

    await ownerCtx.close()
  })
})
