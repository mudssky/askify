import copy from 'copy-to-clipboard'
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
 * 跨 HTTP / HTTPS 环境稳健复制文本到剪贴板（基于 copy-to-clipboard）：
 * 1. 安全上下文优先走 navigator.clipboard.writeText；
 * 2. 局域网/Tailnet HTTP 等非安全上下文自动降级为 execCommand('copy')，并兼容弹窗/全屏容器与选区恢复；
 * 3. 可选自动弹出全局 Toast 提示，失败时明确提示而非静默假成功。
 */
export async function copyToClipboard(text: string, toastSuccessText?: string): Promise<boolean> {
  let ok = false
  if (typeof window !== 'undefined' && typeof document !== 'undefined') {
    try {
      ok = await copy(text, { fallbackToPrompt: false })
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
