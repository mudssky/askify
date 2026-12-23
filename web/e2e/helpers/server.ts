import { type ChildProcess, spawn } from 'node:child_process'
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { deflateSync } from 'node:zlib'
import { E2E_STATE_FILE } from '../global-setup'

export interface EphemeralServerOptions {
  token?: string
  listenHost?: string
  env?: Record<string, string>
}

export interface EphemeralAskifyServer {
  baseURL: string
  port: number
  token?: string
  dataDir: string
  apiFetch: (path: string, init?: RequestInit) => Promise<Response>
  apiJSON: <T>(path: string, init?: RequestInit) => Promise<T>
  uploadPngBlob: (
    filename: string,
    width: number,
    height: number,
    rgb: [number, number, number],
  ) => Promise<{ id: string; filename: string; content_type: string; size: number }>
  stop: () => Promise<void>
}

export function getAskifyBin(): string {
  if (process.env.ASKIFY_E2E_BIN && existsSync(process.env.ASKIFY_E2E_BIN)) {
    return process.env.ASKIFY_E2E_BIN
  }
  if (existsSync(E2E_STATE_FILE)) {
    const state = JSON.parse(readFileSync(E2E_STATE_FILE, 'utf8')) as { binPath?: string }
    if (state.binPath && existsSync(state.binPath)) {
      return state.binPath
    }
  }
  throw new Error('ASKIFY_E2E_BIN not found; did Playwright globalSetup run?')
}

export async function getFreePort(): Promise<number> {
  return await new Promise<number>((resolve, reject) => {
    const srv = createServer()
    srv.unref()
    srv.on('error', reject)
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address()
      if (!addr || typeof addr === 'string') {
        srv.close(() => reject(new Error('failed to allocate free TCP port')))
        return
      }
      const port = addr.port
      srv.close(() => resolve(port))
    })
  })
}

/**
 * Pure Node.js PNG encoder (zero external image dependencies) producing a valid
 * RGBA PNG buffer with real pixel dimensions for comparison & annotation E2E tests.
 */
export function makeSolidPngBuffer(
  width: number,
  height: number,
  rgb: [number, number, number],
): Buffer {
  const [r, g, b] = rgb
  const stride = 1 + width * 4
  const raw = Buffer.alloc(stride * height)
  for (let y = 0; y < height; y++) {
    const rowOff = y * stride
    raw[rowOff] = 0 // filter type None
    for (let x = 0; x < width; x++) {
      const pxOff = rowOff + 1 + x * 4
      const stripe = ((x >> 4) + (y >> 4)) % 2 === 0 ? 0 : 18
      raw[pxOff] = Math.min(255, r + stripe)
      raw[pxOff + 1] = Math.min(255, g + stripe)
      raw[pxOff + 2] = Math.min(255, b + stripe)
      raw[pxOff + 3] = 255
    }
  }

  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr[8] = 8 // bit depth
  ihdr[9] = 6 // RGBA
  ihdr[10] = 0
  ihdr[11] = 0
  ihdr[12] = 0

  const idat = deflateSync(raw)
  const signature = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10])
  return Buffer.concat([
    signature,
    pngChunk('IHDR', ihdr),
    pngChunk('IDAT', idat),
    pngChunk('IEND', Buffer.alloc(0)),
  ])
}

const CRC_TABLE = (() => {
  const table = new Uint32Array(256)
  for (let n = 0; n < 256; n++) {
    let c = n
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    }
    table[n] = c >>> 0
  }
  return table
})()

function crc32(buf: Buffer): number {
  let crc = 0xffffffff
  for (let i = 0; i < buf.length; i++) {
    crc = CRC_TABLE[(crc ^ buf[i]) & 0xff] ^ (crc >>> 8)
  }
  return (crc ^ 0xffffffff) >>> 0
}

function pngChunk(type: string, data: Buffer): Buffer {
  const typeBuf = Buffer.from(type, 'ascii')
  const lenBuf = Buffer.alloc(4)
  lenBuf.writeUInt32BE(data.length, 0)
  const crcBuf = Buffer.alloc(4)
  crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0)
  return Buffer.concat([lenBuf, typeBuf, data, crcBuf])
}

export async function startEphemeralServer(
  options: EphemeralServerOptions = {},
): Promise<EphemeralAskifyServer> {
  const binPath = getAskifyBin()
  const port = await getFreePort()
  const tmpDir = mkdtempSync(join(tmpdir(), 'askify-e2e-srv-'))
  const dataDir = join(tmpDir, 'data')
  const configPath = join(tmpDir, 'config.json')
  const baseURL = `http://127.0.0.1:${port}`

  const listenHost = options.listenHost || '127.0.0.1'
  const args = [
    'serve',
    '--listen',
    `${listenHost}:${port}`,
    '--data-dir',
    dataDir,
    '--config',
    configPath,
  ]
  if (options.token) {
    args.push('--token', options.token)
  }

  let logs = ''
  const proc: ChildProcess = spawn(binPath, args, {
    stdio: ['ignore', 'pipe', 'pipe'],
    env: {
      ...process.env,
      ASKIFY_TOKEN: '',
      ...(options.env ?? {}),
    },
  })
  proc.stdout?.on('data', (chunk) => {
    logs += String(chunk)
  })
  proc.stderr?.on('data', (chunk) => {
    logs += String(chunk)
  })

  const deadline = Date.now() + 15_000
  let ready = false
  while (Date.now() < deadline) {
    if (proc.exitCode !== null) {
      throw new Error(`askify serve exited early (code=${proc.exitCode}):\n${logs}`)
    }
    try {
      const res = await fetch(`${baseURL}/api/health`)
      if (res.ok) {
        ready = true
        break
      }
    } catch {
      // retry until server listens
    }
    await new Promise((r) => setTimeout(r, 100))
  }
  if (!ready) {
    proc.kill('SIGKILL')
    rmSync(tmpDir, { recursive: true, force: true })
    throw new Error(`askify serve did not become healthy in time:\n${logs}`)
  }

  const apiFetch = async (path: string, init: RequestInit = {}): Promise<Response> => {
    const headers = new Headers(init.headers)
    if (options.token && !headers.has('Authorization')) {
      headers.set('Authorization', `Bearer ${options.token}`)
    }
    return await fetch(`${baseURL}${path}`, { ...init, headers })
  }

  const apiJSON = async <T>(path: string, init: RequestInit = {}): Promise<T> => {
    const headers = new Headers(init.headers)
    if (init.body && !headers.has('Content-Type')) {
      headers.set('Content-Type', 'application/json')
    }
    const res = await apiFetch(path, { ...init, headers })
    if (!res.ok) {
      const text = await res.text()
      throw new Error(`API ${init.method ?? 'GET'} ${path} failed (${res.status}): ${text}`)
    }
    return (await res.json()) as T
  }

  const uploadPngBlob = async (
    filename: string,
    width: number,
    height: number,
    rgb: [number, number, number],
  ) => {
    const png = makeSolidPngBuffer(width, height, rgb)
    const res = await apiFetch(`/api/blobs?kind=file&filename=${encodeURIComponent(filename)}`, {
      method: 'POST',
      headers: { 'Content-Type': 'image/png' },
      body: new Uint8Array(png),
    })
    if (!res.ok) {
      throw new Error(`uploadPngBlob failed (${res.status}): ${await res.text()}`)
    }
    return (await res.json()) as {
      id: string
      filename: string
      content_type: string
      size: number
    }
  }

  const stop = async () => {
    if (proc.exitCode === null) {
      proc.kill('SIGTERM')
      await new Promise<void>((resolve) => {
        const timer = setTimeout(() => {
          proc.kill('SIGKILL')
          resolve()
        }, 3000)
        proc.once('exit', () => {
          clearTimeout(timer)
          resolve()
        })
      })
    }
    rmSync(tmpDir, { recursive: true, force: true })
  }

  return {
    baseURL,
    port,
    token: options.token,
    dataDir,
    apiFetch,
    apiJSON,
    uploadPngBlob,
    stop,
  }
}
