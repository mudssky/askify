import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('观测与审计中心闭环（Agent 遥测 + 敏感操作审计 + 浏览器指纹哈希）', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer()
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('遥测统计、时间筛选、Web 端指纹哈希审计留痕与窄屏自适应', async ({ page }) => {
    // 1. 写入两条 CLI 遥测事件（1 成功 + 1 参数报错）
    await srv.apiJSON('/api/telemetry/events', {
      method: 'POST',
      headers: {
        'X-Askify-Device-ID': 'dev-e2e-alpha',
        'X-Askify-Device-Name': 'E2E Laptop',
        'X-Askify-OS': 'linux',
        'X-Askify-Arch': 'amd64',
      },
      body: JSON.stringify({
        entry: 'cli',
        agent: 'claude',
        command: 'ask',
        ok: true,
        duration_ms: 320,
        human_wait_ms: 4500,
        asset_kind: 'html',
      }),
    })
    await srv.apiJSON('/api/telemetry/events', {
      method: 'POST',
      headers: {
        'X-Askify-Device-ID': 'dev-e2e-alpha',
        'X-Askify-Device-Name': 'E2E Laptop',
      },
      body: JSON.stringify({
        entry: 'cli',
        agent: 'codex',
        command: 'ask',
        ok: false,
        exit_code: 2,
        error_code: 'invalid_flag',
        duration_ms: 18,
        meta: { flags: ['--title'], prompt: 'SHOULD_NOT_APPEAR' },
      }),
    })

    // 等待服务端异步遥测队列落库
    await expect
      .poll(async () => {
        const res = (await srv.apiJSON('/api/telemetry/events?days=1')) as { total: number }
        return res.total
      })
      .toBeGreaterThanOrEqual(2)

    // 2. 验证主侧栏不暴露「观测与审计」，从「设置 → 观测与审计台」进入独立管理大视图
    await page.goto(`${srv.baseURL}/settings?lang=zh-CN`)
    await expect(
      page.locator('aside').first().getByRole('button', { name: '观测与审计' }),
    ).toHaveCount(0)
    await page.getByRole('button', { name: '打开观测与审计台' }).click()
    await expect(page).toHaveURL(/\/observability/)
    await expect(page.getByRole('heading', { name: '观测与审计' })).toBeVisible()
    await expect(page.getByText('invalid_flag').first()).toBeVisible()
    await expect(page.getByText('E2E Laptop').first()).toBeVisible()

    // 验证时间范围快捷切换（1天 / 30天 / 自定义）
    await page.getByRole('button', { name: '1天', exact: true }).click()
    await page.getByRole('button', { name: '自定义', exact: true }).click()
    await expect(page.getByText('自定义日期区间')).toBeVisible()
    await page.getByRole('button', { name: '应用', exact: true }).click()
    await expect(page.getByText('自定义日期区间')).toBeHidden()

    // 3. 在 WebUI 切换清理周期为「不清理（永久保留）」并切换一次本地遥测开关（自动携带 X-Askify-Device-FP 触发审计记录）
    await page.getByRole('combobox', { name: '自动清理' }).selectOption('0')
    await expect(page.getByText(/当前已设为永久保留，不自动清理/)).toBeVisible()
    await page.getByRole('button', { name: /本地遥测：已开启/ }).click()
    await expect(page.getByRole('button', { name: /本地遥测：已关闭/ })).toBeVisible()
    await page.getByRole('button', { name: /本地遥测：已关闭/ }).click()
    await expect(page.getByRole('button', { name: /本地遥测：已开启/ })).toBeVisible()

    // 4. 切换到「敏感操作审计」Tab，验证 security.telemetry.update 与加盐指纹哈希 fp:... 落库可见
    await page.getByRole('tab', { name: '敏感操作审计' }).click()
    const auditRow = page.getByText('security.telemetry.update').first()
    await expect(auditRow).toBeVisible()
    await expect(page.getByText(/fp:[0-9a-f]{8}/).first()).toBeVisible()

    // 打开详情抽屉，确认包含 device_fp_hash 且无正文泄漏
    await auditRow.click()
    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await expect(dialog).toContainText('"device_fp_hash"')
    await expect(dialog).not.toContainText('SHOULD_NOT_APPEAR')
    await dialog.getByRole('button', { name: '关闭' }).click()

    // 5. 窄屏下验证整页无横向溢出浪费空间
    await page.setViewportSize({ width: 420, height: 840 })
    await page.getByRole('tab', { name: 'Agent 遥测' }).click()
    await expect(page.getByRole('heading', { name: '观测与审计' })).toBeVisible()
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    )
    expect(overflow).toBeLessThanOrEqual(2)
  })
})
