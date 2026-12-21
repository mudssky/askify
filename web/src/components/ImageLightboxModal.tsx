import { useEffect } from 'react'
import { Download, X } from 'lucide-react'

interface ImageLightboxModalProps {
  url: string
  label: string
  onClose: () => void
}

/**
 * 应用内图片灯箱预览弹窗：
 * 替代 <a target="_blank"> 外跳系统浏览器，让桌面端与 Web 端点击 Note 贴图或预览图时
 * 直接在当前窗口内高清看图，按 Esc 或右上角按钮关闭，支持一键无外跳下载。
 */
export function ImageLightboxModal({ url, label, onClose }: ImageLightboxModalProps) {
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [onClose])

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={`图片预览：${label}`}
      className="fixed inset-0 z-50 flex items-center justify-center p-4 sm:p-6"
      style={{ background: 'rgba(10, 12, 16, 0.72)', backdropFilter: 'blur(3px)' }}
    >
      <div
        className="flex max-h-[90vh] max-w-[92vw] flex-col overflow-hidden rounded-xl border shadow-2xl"
        style={{
          borderColor: 'var(--ab-border)',
          background: 'var(--ab-surface)',
          color: 'var(--ab-text)',
        }}
      >
        <div
          className="flex items-center justify-between gap-4 border-b px-4 py-2.5 text-xs"
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
        >
          <span className="min-w-0 truncate font-medium" title={label}>
            {label}
          </span>
          <div className="flex shrink-0 items-center gap-2">
            <a
              href={url}
              download={label || 'image'}
              className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 text-xs font-medium transition-opacity hover:opacity-85"
              style={{
                borderColor: 'var(--ab-control)',
                background: 'var(--ab-surface)',
                color: 'var(--ab-text)',
              }}
            >
              <Download className="h-3.5 w-3.5" />
              <span>下载</span>
            </a>
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭预览"
              title="关闭预览（Esc）"
              className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-80"
              style={{
                borderColor: 'var(--ab-border)',
                background: 'var(--ab-surface)',
                color: 'var(--ab-muted)',
              }}
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>
        <div
          className="flex min-h-[240px] flex-1 items-center justify-center overflow-auto p-4"
          style={{ background: 'var(--ab-canvas-well)' }}
        >
          <img
            src={url}
            alt={label}
            className="max-h-[78vh] max-w-[86vw] rounded object-contain"
          />
        </div>
      </div>
    </div>
  )
}
