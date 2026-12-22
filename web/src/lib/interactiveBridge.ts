import type { ItemStatus } from './types'

export const ASKIFY_BRIDGE_PROTOCOL = 'askify.bridge.v1'
export const ASKIFY_BRIDGE_MAX_PAYLOAD_BYTES = 256 * 1024

export const ASKIFY_THEME_CSS_VARS = [
  '--askify-ground',
  '--askify-surface',
  '--askify-raised',
  '--askify-canvas-well',
  '--askify-text',
  '--askify-muted',
  '--askify-border',
  '--askify-rule',
  '--askify-control',
  '--askify-active',
  '--askify-accent',
  '--askify-accent-soft',
  '--askify-accent-fg',
  '--askify-positive',
  '--askify-positive-bg',
  '--askify-negative',
  '--askify-negative-bg',
  '--askify-warning',
  '--askify-warning-bg',
  '--askify-font-sans',
  '--askify-font-mono',
] as const

export interface HostThemeSnapshot {
  theme: string
  vars: Record<string, string>
}

export interface InteractiveBridgeSubmission {
  payload: Record<string, unknown>
  summary?: string
  decision: Exclude<ItemStatus, 'pending'>
  requestId?: string
}

export type BridgeSubmitParseResult =
  | { ok: true; submission: InteractiveBridgeSubmission }
  | { ok: false; error: string; requestId?: string }

const VALID_TERMINAL_DECISIONS = new Set<Exclude<ItemStatus, 'pending'>>([
  'approved',
  'changes_requested',
  'answered',
  'dismissed',
])

export function generateBridgeNonce(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `askify-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`
}

export function collectHostThemeSnapshot(rootEl?: HTMLElement | null): HostThemeSnapshot {
  const el = rootEl ?? (typeof document !== 'undefined' ? document.documentElement : null)
  const theme = el?.getAttribute('data-theme')?.trim() || 'sepia'
  const vars: Record<string, string> = {}
  if (!el || typeof window === 'undefined' || typeof window.getComputedStyle !== 'function') {
    return { theme, vars }
  }
  const computed = window.getComputedStyle(el)
  for (const name of ASKIFY_THEME_CSS_VARS) {
    const val = computed.getPropertyValue(name).trim()
    if (val) {
      vars[name] = val
    }
  }
  return { theme, vars }
}

export function applyThemeVarsToDocument(
  doc: Document | null | undefined,
  snapshot: HostThemeSnapshot,
): void {
  if (!doc?.documentElement) {
    return
  }
  doc.documentElement.setAttribute('data-askify-theme', snapshot.theme)
  for (const [name, value] of Object.entries(snapshot.vars)) {
    doc.documentElement.style.setProperty(name, value)
  }
}

export function normalizeBridgePayload(
  raw: unknown,
  maxBytes = ASKIFY_BRIDGE_MAX_PAYLOAD_BYTES,
): { ok: true; payload: Record<string, unknown> } | { ok: false; error: string } {
  if (raw === undefined || typeof raw === 'function' || typeof raw === 'symbol') {
    return { ok: false, error: 'payload is required and must be JSON-serializable' }
  }
  let serialized: string
  try {
    serialized = JSON.stringify(raw)
  } catch {
    return { ok: false, error: 'payload must be JSON-serializable' }
  }
  if (typeof serialized !== 'string') {
    return { ok: false, error: 'payload must be JSON-serializable' }
  }
  if (serialized.length > maxBytes) {
    return { ok: false, error: `payload exceeds ${Math.round(maxBytes / 1024)}KB limit` }
  }
  const parsed: unknown = JSON.parse(serialized)
  if (parsed !== null && typeof parsed === 'object' && !Array.isArray(parsed)) {
    return { ok: true, payload: parsed as Record<string, unknown> }
  }
  return { ok: true, payload: { value: parsed } }
}

export function isBridgeReadyMessage(data: unknown): boolean {
  return (
    typeof data === 'object' &&
    data !== null &&
    (data as { type?: unknown }).type === 'askify:ready'
  )
}

export function parseBridgeSubmitMessage(
  data: unknown,
  expectedNonce: string,
): BridgeSubmitParseResult | null {
  if (typeof data !== 'object' || data === null) {
    return null
  }
  const msg = data as Record<string, unknown>
  if (msg.type !== 'askify:submit') {
    return null
  }
  const requestId =
    typeof msg.requestId === 'string' && msg.requestId.trim() ? msg.requestId.trim() : undefined

  if (typeof msg.nonce !== 'string' || !expectedNonce || msg.nonce !== expectedNonce) {
    return { ok: false, error: 'invalid_nonce', requestId }
  }

  let decision: Exclude<ItemStatus, 'pending'> = 'approved'
  if (msg.decision !== undefined) {
    if (
      typeof msg.decision !== 'string' ||
      !VALID_TERMINAL_DECISIONS.has(msg.decision as Exclude<ItemStatus, 'pending'>)
    ) {
      return { ok: false, error: 'invalid_decision', requestId }
    }
    decision = msg.decision as Exclude<ItemStatus, 'pending'>
  }

  const normalized = normalizeBridgePayload(msg.payload)
  if (!normalized.ok) {
    return { ok: false, error: normalized.error, requestId }
  }

  const summary =
    typeof msg.summary === 'string' && msg.summary.trim()
      ? msg.summary.trim().slice(0, 500)
      : undefined

  return {
    ok: true,
    submission: {
      payload: normalized.payload,
      summary,
      decision,
      requestId,
    },
  }
}

export interface BridgeInitContext {
  nonce: string
  itemId: string
  candidateId: string
  readonly: boolean
  snapshot: HostThemeSnapshot
}

export function postBridgeInit(target: Window, ctx: BridgeInitContext): void {
  target.postMessage(
    {
      type: 'askify:init',
      protocol: ASKIFY_BRIDGE_PROTOCOL,
      nonce: ctx.nonce,
      itemId: ctx.itemId,
      candidateId: ctx.candidateId,
      readonly: ctx.readonly,
      theme: ctx.snapshot.theme,
      vars: ctx.snapshot.vars,
    },
    '*',
  )
}

export function postBridgeTheme(target: Window, nonce: string, snapshot: HostThemeSnapshot): void {
  target.postMessage(
    {
      type: 'askify:theme',
      protocol: ASKIFY_BRIDGE_PROTOCOL,
      nonce,
      theme: snapshot.theme,
      vars: snapshot.vars,
    },
    '*',
  )
}

export function postBridgeAck(
  target: Window,
  nonce: string,
  result: { ok: boolean; error?: string; requestId?: string },
): void {
  target.postMessage(
    {
      type: 'askify:ack',
      protocol: ASKIFY_BRIDGE_PROTOCOL,
      nonce,
      requestId: result.requestId,
      ok: result.ok,
      error: result.error,
    },
    '*',
  )
}

interface SameOriginBridgeWindow extends Window {
  askify?: {
    protocol: string
    itemId: string
    candidateId: string
    readonly: boolean
    theme: string
    vars: Record<string, string>
    submit: (
      payload: unknown,
      summary?: string,
      options?: { decision?: Exclude<ItemStatus, 'pending'> },
    ) => Promise<{ ok: boolean; error?: string }>
    onThemeChange: (cb: (snapshot: HostThemeSnapshot) => void) => () => void
    _notifyTheme?: (snapshot: HostThemeSnapshot) => void
  }
}

/**
 * 为同源沙箱微应用注入零样板的 `window.askify` 便捷对象（底层仍走带 nonce 校验的 postMessage，
 * 绝不暴露控制面鉴权 Token）；若 iframe 为跨源地址则自动静默跳过，页面可走纯 postMessage 协议。
 */
export function syncSameOriginBridgeHelper(iframeWin: Window, ctx: BridgeInitContext): void {
  try {
    const win = iframeWin as SameOriginBridgeWindow
    applyThemeVarsToDocument(win.document, ctx.snapshot)

    if (win.askify && typeof win.askify._notifyTheme === 'function') {
      win.askify.readonly = ctx.readonly
      win.askify.theme = ctx.snapshot.theme
      win.askify.vars = { ...ctx.snapshot.vars }
      win.askify._notifyTheme(ctx.snapshot)
      return
    }

    const listeners = new Set<(snapshot: HostThemeSnapshot) => void>()
    const pending = new Map<
      string,
      {
        resolve: (res: { ok: boolean; error?: string }) => void
        reject: (err: Error) => void
      }
    >()

    win.addEventListener('message', (event: MessageEvent) => {
      const msg = event.data as Record<string, unknown> | null
      if (!msg || typeof msg !== 'object') {
        return
      }
      if (msg.type === 'askify:ack' && msg.nonce === ctx.nonce) {
        const reqId = typeof msg.requestId === 'string' ? msg.requestId : ''
        const waiter = pending.get(reqId)
        if (!waiter) {
          return
        }
        pending.delete(reqId)
        if (msg.ok === true) {
          waiter.resolve({ ok: true })
        } else {
          waiter.reject(new Error(typeof msg.error === 'string' ? msg.error : 'submit_failed'))
        }
      }
    })

    let reqSeq = 0
    const api: NonNullable<SameOriginBridgeWindow['askify']> = {
      protocol: ASKIFY_BRIDGE_PROTOCOL,
      itemId: ctx.itemId,
      candidateId: ctx.candidateId,
      readonly: ctx.readonly,
      theme: ctx.snapshot.theme,
      vars: { ...ctx.snapshot.vars },
      submit(payload, summary, options) {
        reqSeq += 1
        const requestId = `req-${reqSeq}`
        return new Promise((resolve, reject) => {
          pending.set(requestId, { resolve, reject })
          win.parent.postMessage(
            {
              type: 'askify:submit',
              protocol: ASKIFY_BRIDGE_PROTOCOL,
              nonce: ctx.nonce,
              requestId,
              payload,
              summary,
              decision: options?.decision,
            },
            '*',
          )
        })
      },
      onThemeChange(cb) {
        listeners.add(cb)
        return () => {
          listeners.delete(cb)
        }
      },
      _notifyTheme(snapshot) {
        api.theme = snapshot.theme
        api.vars = { ...snapshot.vars }
        for (const cb of listeners) {
          try {
            cb(snapshot)
          } catch {
            // 隔离微应用回调异常，避免破坏宿主
          }
        }
      },
    }
    win.askify = api
  } catch {
    // 跨源 iframe 无法直接访问 contentWindow/contentDocument，回退纯 postMessage 协议
  }
}
