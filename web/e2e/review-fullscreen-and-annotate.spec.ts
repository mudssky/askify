import { expect, test } from '@playwright/test'
import { type EphemeralAskifyServer, startEphemeralServer } from './helpers/server'

test.describe('审阅与全屏沉浸闭环', () => {
  let srv: EphemeralAskifyServer

  test.beforeAll(async () => {
    srv = await startEphemeralServer()
  })

  test.afterAll(async () => {
    await srv.stop()
  })

  test('多方案 Ask 全屏 HUD 自动收起、展开切方案、拖拽停靠记忆与退出聚焦同步', async ({ page }) => {
    const created = await srv.apiJSON<{ id: string }>('/api/items', {
      method: 'POST',
      body: JSON.stringify({
        kind: 'ask',
        title: '视觉风格方向拍板（全屏 HUD E2E）',
        summary: '请在全屏沉浸模式下对比三套视觉方案并切换确认。',
        project: 'askify-e2e',
        ask: {
          allow_free_text: true,
          options: [
            {
              key: 'opt-a',
              label: '方案 A · 暖纸护眼',
              desc: '低眩光暖纸底色搭配苔绿强调色',
              recommended: true,
              previews: [
                {
                  kind: 'markdown',
                  ref_type: 'inline',
                  label: '方案 A 规格说明',
                  content: '# 方案 A · 暖纸护眼\n\n采用柔和暖纸色板，适合长时间技术方案审阅。',
                },
              ],
            },
            {
              key: 'opt-b',
              label: '方案 B · 暗房高对比',
              desc: '暗房底色搭配高对比标注',
              previews: [
                {
                  kind: 'markdown',
                  ref_type: 'inline',
                  label: '方案 B 规格说明',
                  content: '# 方案 B · 暗房高对比\n\n适合夜间与视觉资产对比审阅场景。',
                },
              ],
            },
            {
              key: 'opt-c',
              label: '方案 C · 清爽浅纸',
              desc: '纯白高亮工作台风格',
              previews: [
                {
                  kind: 'markdown',
                  ref_type: 'inline',
                  label: '方案 C 规格说明',
                  content: '# 方案 C · 清爽浅纸\n\n适合日间文档与多表格高信息密度展示。',
                },
              ],
            },
          ],
        },
      }),
    })

    await page.goto(`${srv.baseURL}/asks/${created.id}?lang=zh-CN`)
    await expect(page.getByText('视觉风格方向拍板（全屏 HUD E2E）').first()).toBeVisible()

    // 进入选项富媒体真全屏预览
    const enterFsBtn = page.getByRole('button', { name: '全屏预览' }).first()
    await expect(enterFsBtn).toBeVisible()
    await enterFsBtn.click()

    // 1. 刚进入全屏时 HUD 顶部居中展开
    const toolbar = page.getByRole('toolbar')
    await expect(toolbar).toBeVisible()
    const initialBox = await toolbar.boundingBox()
    expect(initialBox).not.toBeNull()
    if (initialBox) {
      expect(initialBox.y).toBeLessThan(80)
      const centerX = initialBox.x + initialBox.width / 2
      expect(Math.abs(centerX - 720)).toBeLessThan(120)
    }

    // 2. 1.6s 后自动收起为贴边半透明拉条
    await page.mouse.move(720, 450)
    const expandPill = page.getByRole('button', { name: '展开全屏控制条（悬停或点击）' })
    await expect(expandPill).toBeVisible({ timeout: 5_000 })
    await expect(expandPill).toContainText('1/3')

    // 3. 点击展开并切换同组方案至方案 B（2/3）
    await expandPill.click()
    const nextBtn = page.getByRole('button', { name: '下一个方案 (→)' })
    await expect(nextBtn).toBeVisible()
    await nextBtn.click()
    await expect(toolbar).toContainText('2/3')
    await expect(toolbar).toContainText('方案 B · 暗房高对比')

    // 4. 拖拽 HUD 停靠把手至右下角并验证吸附 + localStorage 持久化
    const dragHandle = page.getByRole('button', { name: '拖拽调整停靠位置（松手自动贴边）' })
    const handleBox = await dragHandle.boundingBox()
    expect(handleBox).not.toBeNull()
    if (handleBox) {
      const startX = handleBox.x + handleBox.width / 2
      const startY = handleBox.y + handleBox.height / 2
      await page.mouse.move(startX, startY)
      await page.mouse.down()
      await page.mouse.move(1280, 830, { steps: 10 })
      await page.mouse.up()
    }

    const savedPrefs = await page.evaluate(() => localStorage.getItem('askify:fullscreen-hud:v1'))
    expect(savedPrefs).not.toBeNull()
    expect(JSON.parse(savedPrefs ?? '{}').dock).toBe('bottom-right')

    const dockedBox = await toolbar.boundingBox()
    expect(dockedBox).not.toBeNull()
    if (dockedBox) {
      expect(dockedBox.y).toBeGreaterThan(700)
      expect(dockedBox.x).toBeGreaterThan(600)
    }

    // 5. 退出全屏后：验证聚焦方案同步为方案 B，再次进入仍记住右下角停靠位
    await page.keyboard.press('Escape')
    await expect(toolbar).toBeHidden()
    await expect(page.getByText('方案 B 规格说明').first()).toBeVisible()

    await page.getByRole('button', { name: '全屏预览' }).first().click()
    await expect(toolbar).toBeVisible()
    const reopenedBox = await toolbar.boundingBox()
    expect(reopenedBox).not.toBeNull()
    if (reopenedBox) {
      expect(reopenedBox.y).toBeGreaterThan(700)
      expect(reopenedBox.x).toBeGreaterThan(600)
    }
  })

  test('改前/改后卷帘拖拽对比与截图画框批注（1/2 坐标回传持久化）', async ({ page }) => {
    const beforeBlob = await srv.uploadPngBlob('before.png', 400, 240, [45, 95, 130])
    const afterBlob = await srv.uploadPngBlob('after.png', 400, 240, [68, 148, 122])

    const created = await srv.apiJSON<{ id: string }>('/api/items', {
      method: 'POST',
      body: JSON.stringify({
        kind: 'visual',
        title: '首页顶栏改前/改后对比（卷帘与画框 E2E）',
        summary: '请使用卷帘对比细节并画框标出需要调整的区域。',
        project: 'askify-e2e',
        candidates: [
          {
            id: 'before',
            label: '改前 (Before)',
            ref_type: 'blob',
            ref: beforeBlob.id,
            mime: 'image/png',
          },
          {
            id: 'after',
            label: '改后 (After)',
            ref_type: 'blob',
            ref: afterBlob.id,
            mime: 'image/png',
          },
        ],
      }),
    })

    await page.goto(`${srv.baseURL}/asks/${created.id}?lang=zh-CN`)
    await expect(page.getByText('首页顶栏改前/改后对比（卷帘与画框 E2E）').first()).toBeVisible()

    // 1. 切到 1v1 PK 并启用卷帘对比，拖拽分割线验证百分比实时变化
    const pkBtn = page.getByRole('button', { name: /1v1 PK/ }).first()
    if (await pkBtn.isVisible()) {
      await pkBtn.click()
    }
    const wipeBtn = page.getByRole('button', { name: '卷帘' }).first()
    await expect(wipeBtn).toBeVisible()
    await wipeBtn.click()
    await expect(page.getByText('卷帘位置 50%')).toBeVisible()

    // 找到卷帘对比主画布上的图片容器并拖到左侧 ~25% 位置
    const wipeImg = page.locator('img[alt="改后 (After)"]').first()
    await expect(wipeImg).toBeVisible()
    const wipeBox = await wipeImg.boundingBox()
    expect(wipeBox).not.toBeNull()
    if (wipeBox) {
      const midX = wipeBox.x + wipeBox.width * 0.5
      const midY = wipeBox.y + wipeBox.height * 0.5
      const targetX = wipeBox.x + wipeBox.width * 0.24
      await page.mouse.move(midX, midY)
      await page.mouse.down()
      await page.mouse.move(targetX, midY, { steps: 8 })
      await page.mouse.up()
    }
    await expect(page.getByText('卷帘位置 50%')).toBeHidden()
    await expect(page.getByText(/卷帘位置 (1\d|2\d|3\d)%/)).toBeVisible()

    // 2. 打开画框批注弹窗，画出 #1 / #2 两个矩形批注框并填写修改意见
    await page.getByRole('button', { name: '画框批注' }).first().click()
    await expect(page.getByText('图片画框批注')).toBeVisible()

    const stageImg = page.locator('img[draggable="false"]').last()
    await expect(stageImg).toBeVisible()
    await expect.poll(() => stageImg.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(400)

    const imgBox = await stageImg.boundingBox()
    expect(imgBox).not.toBeNull()
    if (imgBox) {
      // 画框 #1
      await page.mouse.move(imgBox.x + imgBox.width * 0.12, imgBox.y + imgBox.height * 0.15)
      await page.mouse.down()
      await page.mouse.move(imgBox.x + imgBox.width * 0.42, imgBox.y + imgBox.height * 0.45, {
        steps: 6,
      })
      await page.mouse.up()

      await page
        .getByPlaceholder('填写 #1 区域的修改意见…')
        .fill('左上角按钮间距偏紧，建议增加 4px')

      // 画框 #2
      await page.mouse.move(imgBox.x + imgBox.width * 0.55, imgBox.y + imgBox.height * 0.52)
      await page.mouse.down()
      await page.mouse.move(imgBox.x + imgBox.width * 0.86, imgBox.y + imgBox.height * 0.85, {
        steps: 6,
      })
      await page.mouse.up()

      await page.getByPlaceholder('填写 #2 区域的修改意见…').fill('右下角对比度偏低，请加深文字色')
    }

    await expect(page.getByText('2 处')).toBeVisible()
    await page.getByRole('button', { name: '保存批注' }).click()
    await expect(page.getByText('图片画框批注')).toBeHidden()
    await expect(page.getByRole('button', { name: '画框批注 (2)' }).first()).toBeVisible()

    // 3. 提交需修改决策，验证服务端持久化回执中包含 1/2 两处结构化坐标与意见
    const requestChangesBtn = page.getByRole('button', { name: /需修改|打回|要求修改/ }).first()
    await expect(requestChangesBtn).toBeVisible()
    await requestChangesBtn.click()

    await expect
      .poll(async () => {
        const detail = await srv.apiJSON<{
          status: string
          feedback?: {
            annotations?: Array<{
              index: number
              comment?: string
              rect: { x: number; y: number; w: number; h: number }
              pixel_rect?: { x: number; y: number; w: number; h: number }
            }>
          }
        }>(`/api/items/${created.id}`)
        return detail.feedback?.annotations?.length ?? 0
      })
      .toBe(2)

    const finalItem = await srv.apiJSON<{
      feedback?: {
        annotations?: Array<{
          index: number
          comment?: string
          rect: { x: number; y: number; w: number; h: number }
          pixel_rect?: { x: number; y: number; w: number; h: number }
        }>
      }
    }>(`/api/items/${created.id}`)

    const anns = finalItem.feedback?.annotations ?? []
    expect(anns.map((a) => a.index)).toEqual([1, 2])
    expect(anns[0].comment).toBe('左上角按钮间距偏紧，建议增加 4px')
    expect(anns[1].comment).toBe('右下角对比度偏低，请加深文字色')
    expect(anns[0].rect.w).toBeGreaterThan(0.15)
    expect(anns[0].pixel_rect?.w).toBeGreaterThan(50)
  })
})
