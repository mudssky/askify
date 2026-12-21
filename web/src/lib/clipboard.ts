import { t } from '../i18n'

export interface ToastMessage {
  id: number
  text: string
  tone: 'positive' | 'info' | 'negative'
}

type ToastListener = (toast: ToastMessage) => void

let toastSeq = 0
const listeners = new Set<ToastListener>()

/**
 * 订阅全局轻提示 Toast（用于复制成功、快捷键切换、清零提示等瞬时反馈）。
 */
export function subscribeToast(listener: ToastListener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/**
 * 发送一条全局轻提示 Toast。
 */
export function emitToast(text: string, tone: ToastMessage['tone'] = 'positive'): void {
  toastSeq += 1
  const msg: ToastMessage = { id: toastSeq, text, tone }
  for (const fn of listeners) {
    fn(msg)
  }
}

/**
 * 跨 HTTP / HTTPS 环境稳健复制文本到剪贴板：
 * 1. 安全上下文优先走 navigator.clipboard.writeText；
 * 2. Tailnet HTTP 等非安全上下文自动降级为隐藏 textarea + execCommand('copy')；
 * 3. 可选自动弹出全局 Toast 提示，避免静默无反馈。
 */
export async function copyToClipboard(text: string, toastSuccessText?: string): Promise<boolean> {
  let ok = false
  if (
    typeof navigator !== 'undefined' &&
    typeof window !== 'undefined' &&
    window.isSecureContext &&
    navigator.clipboard &&
    typeof navigator.clipboard.writeText === 'function'
  ) {
    try {
      await navigator.clipboard.writeText(text)
      ok = true
    } catch {
      ok = false
    }
  }

  if (!ok && typeof document !== 'undefined') {
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.setAttribute('readonly', '')
      ta.style.position = 'fixed'
      ta.style.top = '-9999px'
      ta.style.left = '-9999px'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.focus()
      ta.select()
      ta.setSelectionRange(0, ta.value.length)
      ok = document.execCommand('copy')
      document.body.removeChild(ta)
    } catch {
      ok = false
    }
  }

  if (ok) {
    if (toastSuccessText) {
      emitToast(toastSuccessText, 'positive')
    }
  } else {
    emitToast(t('clipboard.blockedFallback'), 'negative')
  }
  return ok
}
