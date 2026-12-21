import { renderAsync } from 'docx-preview'
import { FileText } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../../i18n'

interface DocxViewerProps {
  url: string
  compact?: boolean
  fillHeight?: boolean
}

/**
 * 独立懒加载 Word (.docx) 预览器：
 * 仅在点击预览 .docx 文件时才动态加载 docx-preview + jszip，不占用首屏体积与内存。
 * 渲染画布固定浅纸白底，确保深色主题（darkroom）下 Word 默认黑色正文始终清晰可读。
 */
export function DocxViewer({ url, compact = false, fillHeight = false }: DocxViewerProps) {
  const { t } = useTranslation()
  const containerRef = useRef<HTMLDivElement | null>(null)
  const styleRef = useRef<HTMLDivElement | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!url || !containerRef.current) {
      return
    }
    let cancelled = false
    setLoading(true)
    setError(null)

    const bodyEl = containerRef.current
    const styleEl = styleRef.current ?? undefined
    bodyEl.innerHTML = ''
    if (styleEl) {
      styleEl.innerHTML = ''
    }

    const load = async () => {
      const resp = await fetch(url, { credentials: 'same-origin' })
      if (!resp.ok) {
        throw new Error(i18nT('viewers.docx.loadFailed', { status: resp.status }))
      }
      const buf = await resp.arrayBuffer()
      if (cancelled || !containerRef.current) {
        return
      }
      await renderAsync(buf, containerRef.current, styleEl, {
        className: 'askify-docx',
        inWrapper: true,
        ignoreWidth: true,
        ignoreHeight: true,
        breakPages: true,
        renderHeaders: true,
        renderFooters: true,
        useBase64URL: true,
      })
    }

    void load()
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : i18nT('viewers.docx.parseFailed'))
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false)
        }
      })

    return () => {
      cancelled = true
    }
  }, [url])

  return (
    <div
      className={`relative overflow-auto ${
        fillHeight ? 'min-h-0 flex-1' : compact ? 'max-h-80' : 'max-h-[540px]'
      }`}
      style={{ background: 'var(--askify-canvas-well)' }}
    >
      <div ref={styleRef} />
      {loading && (
        <div
          className="flex items-center gap-2 p-4 text-xs"
          style={{ color: 'var(--askify-muted)' }}
        >
          <FileText className="h-4 w-4 animate-pulse" />
          <span>{t('viewers.docx.loading')}</span>
        </div>
      )}
      {error && (
        <div className="p-4 text-xs" style={{ color: 'var(--askify-negative)' }}>
          {error}
        </div>
      )}
      <div
        ref={containerRef}
        className="askify-docx-stage"
        style={{ display: loading || error ? 'none' : 'block' }}
      />
    </div>
  )
}
