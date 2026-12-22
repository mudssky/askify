import { existsSync, readFileSync, rmSync } from 'node:fs'
import { E2E_STATE_FILE } from './global-setup'

export default async function globalTeardown(): Promise<void> {
  if (!existsSync(E2E_STATE_FILE)) {
    return
  }
  try {
    const raw = JSON.parse(readFileSync(E2E_STATE_FILE, 'utf8')) as { buildDir?: string }
    if (raw.buildDir && existsSync(raw.buildDir)) {
      rmSync(raw.buildDir, { recursive: true, force: true })
    }
  } finally {
    rmSync(E2E_STATE_FILE, { force: true })
  }
}
