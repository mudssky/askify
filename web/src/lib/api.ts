import type {
  Candidate,
  Feedback,
  HealthStatus,
  Item,
  ModeConfig,
  ServerEvent,
} from './types'

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(url, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...(init?.headers ?? {}),
    },
  })

  if (!resp.ok) {
    let message = `HTTP ${resp.status}`
    try {
      const payload = (await resp.json()) as { error?: string }
      if (payload.error) {
        message = payload.error
      }
    } catch {
      // ignore non-JSON error body
    }
    throw new Error(message)
  }

  return (await resp.json()) as T
}

export async function fetchHealth(): Promise<HealthStatus> {
  return requestJSON<HealthStatus>('/api/health')
}

export async function fetchItems(
  status: string = 'all',
  query?: string,
  host?: string,
): Promise<Item[]> {
  const params = new URLSearchParams()
  if (status) {
    params.set('status', status)
  }
  if (query && query.trim()) {
    params.set('q', query.trim())
  }
  if (host && host.trim()) {
    params.set('host', host.trim())
  }
  const data = await requestJSON<{ items: Item[] }>(`/api/items?${params.toString()}`)
  return data.items ?? []
}

export async function fetchMode(): Promise<ModeConfig> {
  return requestJSON<ModeConfig>('/api/mode')
}

export async function updateMode(mode: ModeConfig): Promise<ModeConfig> {
  return requestJSON<ModeConfig>('/api/mode', {
    method: 'PUT',
    body: JSON.stringify(mode),
  })
}

export async function submitFeedback(itemId: string, feedback: Feedback): Promise<Item> {
  return requestJSON<Item>(`/api/items/${encodeURIComponent(itemId)}/feedback`, {
    method: 'POST',
    body: JSON.stringify(feedback),
  })
}

export async function fetchAssetText(url: string): Promise<string> {
  const resp = await fetch(url, { credentials: 'same-origin' })
  if (!resp.ok) {
    throw new Error(`无法加载文本资产（HTTP ${resp.status}）`)
  }
  return resp.text()
}

/**
 * 将候选资源转换为浏览器可安全加载的 URL（已上传 blob 走 /api/blobs，本地路径走受控只读代理，外部链接直连）。
 */
export function resolveCandidateUrl(itemId: string, candidate: Candidate): string {
  if (candidate.ref_type === 'blob') {
    const blobId = candidate.asset_id || candidate.ref
    if (!blobId) {
      return ''
    }
    const suffix = blobId.startsWith('d-') ? '/' : ''
    return `/api/blobs/${encodeURIComponent(blobId)}${suffix}`
  }
  if (candidate.ref_type === 'url') {
    return candidate.ref
  }
  if (candidate.ref_type === 'path' && candidate.asset_id) {
    return `/api/assets/${encodeURIComponent(itemId)}/${encodeURIComponent(candidate.asset_id)}`
  }
  return ''
}

/**
 * 订阅服务端 SSE 事件流，自动重连并分发 item.created / item.updated / mode.changed。
 */
export function subscribeEvents(
  onEvent: (ev: ServerEvent) => void,
  onStatus?: (connected: boolean) => void,
): () => void {
  const es = new EventSource('/api/events', { withCredentials: true })

  es.onopen = () => {
    onStatus?.(true)
  }
  es.onerror = () => {
    onStatus?.(false)
  }

  const handle = (raw: MessageEvent<string>) => {
    try {
      const parsed = JSON.parse(raw.data) as ServerEvent
      onEvent(parsed)
    } catch {
      // ignore malformed SSE frame
    }
  }

  es.addEventListener('item.created', handle as EventListener)
  es.addEventListener('item.updated', handle as EventListener)
  es.addEventListener('mode.changed', handle as EventListener)

  return () => {
    es.close()
  }
}
