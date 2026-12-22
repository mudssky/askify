import { existsSync, mkdirSync, readdirSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { chromium } from '@playwright/test'

function resolveChromiumExecutablePath() {
  const explicit =
    process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH?.trim() || process.env.CHROME_BIN?.trim()
  if (explicit && existsSync(explicit)) {
    return explicit
  }

  const defaultPath = chromium.executablePath()
  if (defaultPath && existsSync(defaultPath)) {
    return undefined
  }

  const cacheRoot =
    process.env.PLAYWRIGHT_BROWSERS_PATH?.trim() || join(homedir(), '.cache', 'ms-playwright')
  if (existsSync(cacheRoot)) {
    const dirs = readdirSync(cacheRoot)
      .filter((name) => name.startsWith('chromium-'))
      .sort()
      .reverse()
    for (const dir of dirs) {
      for (const rel of ['chrome-linux64/chrome', 'chrome-linux/chrome']) {
        const candidate = join(cacheRoot, dir, rel)
        if (existsSync(candidate)) {
          return candidate
        }
      }
    }
  }

  for (const sysPath of [
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
  ]) {
    if (existsSync(sysPath)) {
      return sysPath
    }
  }

  return undefined
}

const { OUT_DIR, BASE_URL, COMPARE_ID, PROTO_ID } = process.env
if (!OUT_DIR || !BASE_URL) {
  throw new Error('OUT_DIR and BASE_URL environment variables are required')
}

mkdirSync(OUT_DIR, { recursive: true })

const shots = [
  {
    file: 'workbench-compare-sepia.png',
    url: `${BASE_URL}/?tab=workbench&item=${COMPARE_ID ?? ''}&theme=sepia&lang=zh-CN`,
    readyText: 'Before vs. After',
  },
  {
    file: 'workbench-compare-darkroom.png',
    url: `${BASE_URL}/?tab=workbench&item=${COMPARE_ID ?? ''}&theme=darkroom&lang=zh-CN`,
    readyText: 'Before vs. After',
  },
  {
    file: 'workbench-prototype-sepia.png',
    url: `${BASE_URL}/?tab=workbench&item=${PROTO_ID ?? ''}&theme=sepia&lang=zh-CN`,
    readyText: 'Prototype',
  },
  {
    file: 'artifacts-library-sepia.png',
    url: `${BASE_URL}/artifacts?theme=sepia&lang=zh-CN`,
    readyText: '产物',
  },
]

const executablePath = resolveChromiumExecutablePath()
const browser = await chromium.launch({
  headless: true,
  ...(executablePath ? { executablePath } : {}),
  args: ['--hide-scrollbars'],
})

try {
  const context = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 2,
    locale: 'zh-CN',
  })
  const page = await context.newPage()

  for (const shot of shots) {
    console.log(`==> Capturing ${shot.file} ...`)
    await page.goto(shot.url, { waitUntil: 'domcontentloaded' })
    await page.getByText(shot.readyText).first().waitFor({ state: 'visible', timeout: 15_000 })
    await page.evaluate(async () => {
      if (document.fonts?.ready) {
        await document.fonts.ready
      }
      const imgs = Array.from(document.querySelectorAll('img'))
      await Promise.all(
        imgs.map((img) =>
          img.complete
            ? Promise.resolve()
            : new Promise((resolve) => {
                img.addEventListener('load', resolve, { once: true })
                img.addEventListener('error', resolve, { once: true })
                setTimeout(resolve, 2000)
              }),
        ),
      )
    })
    await page.waitForTimeout(400)
    await page.screenshot({ path: join(OUT_DIR, shot.file), type: 'png' })
  }

  await context.close()
} finally {
  await browser.close()
}
