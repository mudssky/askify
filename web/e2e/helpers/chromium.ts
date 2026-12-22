import { existsSync, readdirSync } from 'node:fs'
import { homedir } from 'node:os'
import { join } from 'node:path'
import { chromium } from '@playwright/test'

/**
 * Resolve a usable Chromium binary path:
 * 1. Explicit PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH / CHROME_BIN env var;
 * 2. Playwright's own bundled Chromium if installed (standard CI path);
 * 3. Newest cached Chromium under ~/.cache/ms-playwright/ (avoids redundant downloads locally);
 * 4. System chromium / google-chrome binaries as last resort.
 */
export function resolveChromiumExecutablePath(): string | undefined {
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
      const candidates = [
        join(cacheRoot, dir, 'chrome-linux64', 'chrome'),
        join(cacheRoot, dir, 'chrome-linux', 'chrome'),
      ]
      for (const candidate of candidates) {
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
