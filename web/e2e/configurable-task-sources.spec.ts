import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('任务页来源按需可配置化（内置常驻 + 扩展配置后展示）', () => {
  let srv: EphemeralAskifyServer
  let localRepoDir: string

  test.beforeAll(async () => {
    srv = await startEphemeralServer()
    localRepoDir = mkdtempSync(join(tmpdir(), 'askify-e2e-local-ws-'))
    const taskDir = join(localRepoDir, '.fernflow', 'tasks', '12-22-e2e-local-task')
    mkdirSync(taskDir, { recursive: true })
    writeFileSync(
      join(taskDir, 'task.json'),
      JSON.stringify({
        id: '12-22-e2e-local-task',
        title: 'E2E 本地按需工作区任务',
        status: 'in_progress',
        priority: 'P1',
      }),
    )
    writeFileSync(join(taskDir, 'prd.md'), '# E2E Local Task\n\nVerify opt-in visibility.\n')
  })

  test.afterAll(async () => {
    await srv.stop()
    rmSync(localRepoDir, { recursive: true, force: true })
  })

  test('零配置默认仅展示内置任务；配置本地工作区后出现分区，移除后自动隐藏回退', async ({
    page,
  }) => {
    // 1. 零配置进入首页，左侧导航仍可见「任务」入口
    await page.goto(`${srv.baseURL}/?lang=zh-CN`)
    const tasksNavBtn = page.getByRole('button', { name: /任务/ }).first()
    await expect(tasksNavBtn).toBeVisible()
    await tasksNavBtn.click()

    // 2. 任务页聚焦内置项目：分区切换胶囊、本地工作区、外部 Issues、Spec 体检、调用统计均不可见
    await expect(page.getByRole('button', { name: '创建第一个内置项目' })).toBeVisible()
    await expect(page.getByRole('tablist', { name: '切换任务来源分区' })).toHaveCount(0)
    await expect(page.getByRole('tab', { name: /本地工作区/ })).toHaveCount(0)
    await expect(page.getByRole('tab', { name: /外部 Issues/ })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /Spec 体检/ })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /调用统计/ })).toHaveCount(0)

    // 3. 点击「配置更多任务源」直达设置页任务来源管理区，添加本地工作区目录
    await page.getByRole('button', { name: '配置更多任务源' }).click()
    const taskSourcesSection = page.locator('#sec-task-sources')
    await expect(taskSourcesSection).toBeVisible()
    await expect(taskSourcesSection.getByText('内置项目（核心）')).toBeVisible()

    await taskSourcesSection.getByRole('button', { name: '添加目录' }).click()
    await taskSourcesSection
      .getByPlaceholder('例如 /home/user/projects/my-workspace')
      .fill(localRepoDir)
    await taskSourcesSection.getByPlaceholder('留空自动取目录名').fill('E2E 本地仓')
    await taskSourcesSection.getByRole('button', { name: '添加并扫描' }).click()
    await expect(taskSourcesSection.getByText(localRepoDir)).toBeVisible()

    // 4. 切回「任务」页：分区切换条出现，切到「本地工作区」可见同步出来的任务与 Spec 体检页签
    await page.getByRole('button', { name: /任务/ }).first().click()
    const switcher = page.getByRole('tablist', { name: '切换任务来源分区' })
    await expect(switcher).toBeVisible()
    const localTab = switcher.getByRole('tab', { name: /本地工作区/ })
    await expect(localTab).toBeVisible()
    await localTab.click()

    await expect(page.getByText('E2E 本地按需工作区任务')).toBeVisible()
    await expect(page.getByRole('button', { name: /Spec 体检/ })).toBeVisible()

    // 5. 从任务页顶栏「任务来源」快捷入口回到设置并移除本地挂载，切回任务页后自动隐藏并回退至内置项目
    await page.getByRole('button', { name: '任务来源' }).click()
    await expect(taskSourcesSection).toBeVisible()
    await taskSourcesSection.getByRole('button', { name: '移除本地工作区挂载' }).click()
    await expect(taskSourcesSection.getByText(localRepoDir)).toHaveCount(0)

    await page.getByRole('button', { name: /任务/ }).first().click()
    await expect(page.getByRole('tablist', { name: '切换任务来源分区' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: '创建第一个内置项目' })).toBeVisible()
  })
})
