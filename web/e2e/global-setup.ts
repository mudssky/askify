import { execFileSync } from 'node:child_process'
import { existsSync, mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const E2E_DIR = resolve(fileURLToPath(new URL('.', import.meta.url)))
const WEB_DIR = resolve(E2E_DIR, '..')
const REPO_ROOT = resolve(WEB_DIR, '..')

export const E2E_STATE_FILE = join(tmpdir(), 'askify-playwright-e2e-state.json')

export default async function globalSetup(): Promise<void> {
  if (process.env.ASKIFY_E2E_BIN && existsSync(process.env.ASKIFY_E2E_BIN)) {
    return
  }

  const distIndex = join(WEB_DIR, 'dist', 'index.html')
  if (!existsSync(distIndex) || process.env.ASKIFY_E2E_REBUILD_WEB === '1') {
    execFileSync('pnpm', ['build'], {
      cwd: WEB_DIR,
      stdio: 'inherit',
    })
  }

  const buildDir = mkdtempSync(join(tmpdir(), 'askify-e2e-bin-'))
  const binPath = join(buildDir, process.platform === 'win32' ? 'askify.exe' : 'askify')
  execFileSync(
    'go',
    [
      'build',
      '-trimpath',
      '-ldflags=-s -w -X main.version=0.5.0-e2e',
      '-o',
      binPath,
      './cmd/askify',
    ],
    {
      cwd: REPO_ROOT,
      env: { ...process.env, CGO_ENABLED: '0' },
      stdio: 'inherit',
    },
  )

  process.env.ASKIFY_E2E_BIN = binPath
  writeFileSync(E2E_STATE_FILE, JSON.stringify({ buildDir, binPath }), 'utf8')
}
