/**
 * 纯网页端浏览器桌面通知（Web Notification API）与 PWA 单窗复用（Launch Handler）。
 * - 不启动桌面壳时，浏览器标签页在后台收到 SSE 新待办即可弹出原生通知，点击 `window.focus()` 精准切回原标签页；
 * - 若用户已将 Askify 安装为 Chrome/Edge PWA（`launch_handler: focus-existing`），外部系统通知唤起 URL 时直接复用已有窗口并定位目标条目。
 */

export const WEB_NOTIFY_STORAGE_KEY = 'askify:web-notify:enabled'

export type WebNotifyCapability =
  | { status: 'supported'; permission: NotificationPermission }
  | { status: 'insecure-context' }
  | { status: 'unsupported' }

export interface LaunchQueueTarget {
  itemId?: string
  tab?: string
}

interface LaunchParamsLike {
  targetURL?: string
}

interface LaunchQueueLike {
  setConsumer: (consumer: (params: LaunchParamsLike) => void) => void
}

/** 探测当前浏览器的 Web Notification API 可用性与授权状态。 */
export function getWebNotifyCapability(
  win: Pick<Window, 'isSecureContext'> & { Notification?: typeof Notification } = window,
): WebNotifyCapability {
  if (typeof win === 'undefined' || typeof win.Notification === 'undefined') {
    return { status: 'unsupported' }
  }
  if (!win.isSecureContext) {
    return { status: 'insecure-context' }
  }
  return {
    status: 'supported',
    permission: win.Notification.permission,
  }
}

export function isWebNotifyEnabled(
  storage: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage,
): boolean {
  if (!storage) return false
  try {
    return storage.getItem(WEB_NOTIFY_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

export function setWebNotifyEnabled(
  enabled: boolean,
  storage: Pick<Storage, 'setItem'> | undefined = globalThis.localStorage,
): void {
  if (!storage) return
  try {
    storage.setItem(WEB_NOTIFY_STORAGE_KEY, enabled ? '1' : '0')
  } catch {
    // 忽略隐私模式或配额受限
  }
}

/** 请求浏览器通知权限，授权成功后自动持久化开启偏好。 */
export async function requestWebNotifyPermission(
  win: Pick<Window, 'isSecureContext'> & { Notification?: typeof Notification } = window,
): Promise<NotificationPermission | 'unsupported' | 'insecure-context'> {
  const cap = getWebNotifyCapability(win)
  if (cap.status !== 'supported') {
    return cap.status
  }
  if (!win.Notification) {
    return 'unsupported'
  }
  if (cap.permission === 'granted') {
    setWebNotifyEnabled(true)
    return 'granted'
  }
  const next = await win.Notification.requestPermission()
  setWebNotifyEnabled(next === 'granted')
  return next
}

export interface WebNotifyItemPayload {
  id: string
  title?: string
  summary?: string
  project?: string
}

/**
 * 在页面处于后台（或强制测试）时弹出浏览器原生通知；
 * 点击通知调用 `window.focus()` 精准切回当前原标签页并聚焦目标待办。
 */
export function dispatchWebItemNotification(
  item: WebNotifyItemPayload,
  onFocusItem?: (itemId: string) => void,
  options: {
    force?: boolean
    doc?: Pick<Document, 'hidden'>
    win?: Pick<Window, 'isSecureContext' | 'focus'> & {
      Notification?: typeof Notification
    }
    storage?: Pick<Storage, 'getItem'>
  } = {},
): boolean {
  const win = options.win ?? window
  const doc = options.doc ?? document
  const cap = getWebNotifyCapability(win)
  if (cap.status !== 'supported' || cap.permission !== 'granted' || !win.Notification) {
    return false
  }
  if (!options.force && !isWebNotifyEnabled(options.storage)) {
    return false
  }
  if (!options.force && !doc.hidden) {
    return false
  }

  const title = item.project
    ? `[${item.project}] ${item.title || 'Askify'}`
    : item.title || 'Askify'
  const body = (item.summary || '').trim().slice(0, 140)

  const notification = new win.Notification(title, {
    body,
    tag: `askify-item:${item.id}`,
    icon: '/apple-touch-icon.png',
  })
  notification.onclick = () => {
    try {
      win.focus()
    } catch {
      // 部分移动端浏览器忽略 focus 调用
    }
    if (item.id && onFocusItem) {
      onFocusItem(item.id)
    }
    notification.close()
  }
  return true
}

/** 从 PWA `launchParams.targetURL` 解析目标 `item` 或 `tab` 参数。 */
export function parseLaunchTargetURL(rawURL?: string): LaunchQueueTarget | null {
  if (!rawURL) return null
  try {
    const baseOrigin =
      typeof window !== 'undefined' && window.location?.origin
        ? window.location.origin
        : 'http://localhost'
    const parsed = new URL(rawURL, baseOrigin)
    const itemId = parsed.searchParams.get('item')?.trim() || undefined
    const tab = parsed.searchParams.get('tab')?.trim() || undefined
    if (!itemId && !tab) return null
    return {
      ...(itemId ? { itemId } : {}),
      ...(tab ? { tab } : {}),
    }
  } catch {
    return null
  }
}

/**
 * 注册 Chrome/Edge PWA `window.launchQueue` 消费者：
 * 当通过外部系统通知拉起同源 URL 且命中 `launch_handler: focus-existing` 时，原地切到目标条目。
 */
export function installLaunchQueueHandler(
  onTarget: (target: LaunchQueueTarget) => void,
  win: Record<string, unknown> = (typeof window !== 'undefined'
    ? window
    : globalThis) as unknown as Record<string, unknown>,
): boolean {
  const queue = win.launchQueue as LaunchQueueLike | undefined
  if (!queue || typeof queue.setConsumer !== 'function') {
    return false
  }
  queue.setConsumer((params) => {
    const target = parseLaunchTargetURL(params?.targetURL)
    if (target) {
      onTarget(target)
    }
  })
  return true
}
