import { useEffect, useState } from 'react'
import { Box, Download, ExternalLink, FileCode2, FileText, Film, Maximize2, Music, X } from 'lucide-react'
import { fetchAssetText, resolveMediaAssetUrl } from '../lib/api'
import { mediaAssetToCandidate, mediaKindBadgeLabel } from '../lib/ask'
import type { CanvasWellTone, Item, MediaAsset } from '../lib/types'
import { ImageLightboxModal } from './ImageLightboxModal'
import { MarkdownView } from './MarkdownView'
import { PrototypeFrame } from './PrototypeFrame'

interface MediaAssetRendererProps {
  item: Item
  asset: MediaAsset
  canvasTone?: CanvasWellTone
  compact?: boolean
  /** 在桌面全屏双栏单主预览态下自动撑满父容器剩余高度，避免外层产生滚动条 */
  fillHeight?: boolean
}

/**
 * 可扩展异构媒体渲染器注册表（Renderer Registry）：
 * 按 MediaAsset.kind 分发到对应查看器（图片 / HTML 多视口沙箱 / Markdown / 代码 / 视频 / 音频 / 3D 模型或文件降级卡），
 * 遇到未来扩展的新格式或未启用 3D 查看器时自动优雅降级为信息卡 + 打开/下载，绝不白屏报错。
 */
export function MediaAssetRenderer({
  item,
  asset,
  canvasTone = 'auto',
  compact = false,
  fillHeight = false,
}: MediaAssetRendererProps) {
  const kind = (asset.kind ?? 'file').toLowerCase()
  const url = resolveMediaAssetUrl(item.id, asset)
  const label = asset.label || mediaKindBadgeLabel(kind)
  const [textContent, setTextContent] = useState<string>(
    asset.ref_type === 'inline' ? (asset.content ?? '') : '',
  )
  const [loadingText, setLoadingText] = useState(false)
  const [textError, setTextError] = useState<string | null>(null)
  const [lightboxOpen, setLightboxOpen] = useState(false)
  const [htmlExpanded, setHtmlExpanded] = useState(false)

  useEffect(() => {
    if (!htmlExpanded) {
      return
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        setHtmlExpanded(false)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [htmlExpanded])

  const needsTextFetch = (kind === 'markdown' || kind === 'code') && asset.ref_type !== 'inline'

  useEffect(() => {
    if (!needsTextFetch) {
      setTextContent(asset.ref_type === 'inline' ? (asset.content ?? '') : '')
      setTextError(null)
      setLoadingText(false)
      return
    }
    if (!url) {
      return
    }
    let cancelled = false
    setLoadingText(true)
    setTextError(null)
    void fetchAssetText(url)
      .then((raw) => {
        if (!cancelled) {
          setTextContent(raw)
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setTextError(err instanceof Error ? err.message : '加载文本失败')
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoadingText(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [asset.content, asset.ref_type, needsTextFetch, url])

  const headerBar = (
    <div
      className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs"
      style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
    >
      <span className="min-w-0 truncate font-medium" style={{ color: 'var(--ab-text)' }}>
        {label}
      </span>
      <div className="flex items-center gap-2">
        <span
          className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
          style={{
            borderColor: 'var(--ab-border)',
            background: 'var(--ab-surface)',
            color: 'var(--ab-muted)',
          }}
        >
          {mediaKindBadgeLabel(kind)}
        </span>
        {url &&
          (kind === 'image' ? (
            <button
              type="button"
              onClick={() => setLightboxOpen(true)}
              className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
              style={{ color: 'var(--ab-accent)' }}
            >
              <Maximize2 className="h-3 w-3" />
              放大预览
            </button>
          ) : kind === 'html' || kind === 'url' ? (
            <>
              <button
                type="button"
                onClick={() => setHtmlExpanded(true)}
                className="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.74rem] font-medium hover:opacity-85"
                style={{
                  borderColor: 'var(--ab-accent)',
                  background: 'var(--ab-accent-soft)',
                  color: 'var(--ab-accent)',
                }}
              >
                <Maximize2 className="h-3 w-3" />
                大屏预览
              </button>
              <a
                href={url}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
                style={{ color: 'var(--ab-accent)' }}
              >
                <ExternalLink className="h-3 w-3" />
                新标签
              </a>
            </>
          ) : (
            <a
              href={url}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
              style={{ color: 'var(--ab-accent)' }}
            >
              <ExternalLink className="h-3 w-3" />
              打开
            </a>
          ))}
      </div>
    </div>
  )

  if (kind === 'image') {
    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[360px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
        >
          {headerBar}
          <div
            className={
              fillHeight
                ? 'flex min-h-0 flex-1 items-center justify-center overflow-hidden p-3'
                : 'flex items-center justify-center p-3'
            }
            style={{ background: 'var(--ab-canvas-well)' }}
          >
            {url ? (
              <img
                src={url}
                alt={label}
                onClick={() => setLightboxOpen(true)}
                title="点击放大预览"
                className={
                  compact
                    ? 'max-h-60 cursor-zoom-in rounded object-contain'
                    : fillHeight
                      ? 'max-h-full max-w-full cursor-zoom-in rounded object-contain'
                      : 'max-h-[460px] cursor-zoom-in rounded object-contain'
                }
              />
            ) : (
              <div className="py-6 text-xs" style={{ color: 'var(--ab-muted)' }}>
                图片地址不可用
              </div>
            )}
          </div>
        </div>
        {lightboxOpen && url && (
          <ImageLightboxModal url={url} label={label} onClose={() => setLightboxOpen(false)} />
        )}
      </>
    )
  }

  if (kind === 'html' || kind === 'url') {
    const syntheticCand = mediaAssetToCandidate(asset, `media-${label}`, label)
    const syntheticItem: Item = { ...item, kind: 'prototype', candidates: [syntheticCand] }
    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[440px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
        >
          {headerBar}
          <div
            style={
              fillHeight
                ? undefined
                : compact
                  ? { height: '280px' }
                  : { height: 'calc(100vh - 208px)', minHeight: '540px' }
            }
            className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}
          >
            <PrototypeFrame
              item={syntheticItem}
              candidate={syntheticCand}
              canvasTone={canvasTone}
              compact={compact}
              showViewportBar={!compact}
            />
          </div>
        </div>
        {htmlExpanded && (
          <div
            role="dialog"
            aria-modal="true"
            aria-label={label}
            className="fixed inset-0 z-50 flex items-center justify-center p-3 sm:p-5"
            style={{ background: 'rgba(0, 0, 0, 0.56)' }}
            onClick={(e) => {
              if (e.target === e.currentTarget) {
                setHtmlExpanded(false)
              }
            }}
          >
            <div
              className="flex h-[92vh] w-[95vw] max-w-[1680px] flex-col overflow-hidden rounded-xl border shadow-2xl"
              style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
            >
              <div
                className="flex items-center justify-between gap-3 border-b px-4 py-2.5 text-xs"
                style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-raised)' }}
              >
                <div className="flex min-w-0 items-center gap-2">
                  <span className="truncate font-semibold" style={{ color: 'var(--ab-text)' }}>
                    {label}
                  </span>
                  <span
                    className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.7rem]"
                    style={{
                      borderColor: 'var(--ab-border)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-muted)',
                    }}
                  >
                    {mediaKindBadgeLabel(kind)}
                  </span>
                </div>
                <div className="flex shrink-0 items-center gap-3">
                  {url && (
                    <a
                      href={url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex items-center gap-1 hover:underline"
                      style={{ color: 'var(--ab-accent)' }}
                    >
                      <ExternalLink className="h-3.5 w-3.5" />
                      新标签打开
                    </a>
                  )}
                  <button
                    type="button"
                    onClick={() => setHtmlExpanded(false)}
                    className="inline-flex items-center gap-1 rounded-md border px-2.5 py-1 font-medium hover:opacity-85"
                    style={{
                      borderColor: 'var(--ab-control)',
                      background: 'var(--ab-surface)',
                      color: 'var(--ab-text)',
                    }}
                  >
                    <X className="h-3.5 w-3.5" />
                    关闭 (Esc)
                  </button>
                </div>
              </div>
              <div className="flex min-h-0 flex-1 flex-col">
                <PrototypeFrame
                  item={syntheticItem}
                  candidate={syntheticCand}
                  canvasTone={canvasTone}
                  compact={false}
                  showViewportBar={true}
                />
              </div>
            </div>
          </div>
        )}
      </>
    )
  }

  if (kind === 'markdown') {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
      >
        {headerBar}
        <div className="p-4">
          {loadingText ? (
            <div className="text-xs" style={{ color: 'var(--ab-muted)' }}>
              正在加载 Markdown 内容…
            </div>
          ) : textError ? (
            <div className="text-xs" style={{ color: 'var(--ab-negative)' }}>
              {textError}
            </div>
          ) : (
            <MarkdownView content={textContent} />
          )}
        </div>
      </div>
    )
  }

  if (kind === 'code') {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
      >
        {headerBar}
        <div className="p-3">
          {loadingText ? (
            <div className="text-xs" style={{ color: 'var(--ab-muted)' }}>
              正在加载代码片段…
            </div>
          ) : textError ? (
            <div className="text-xs" style={{ color: 'var(--ab-negative)' }}>
              {textError}
            </div>
          ) : (
            <pre
              className="font-mono-tabular max-h-80 overflow-auto rounded-lg border p-3 text-xs leading-relaxed"
              style={{
                borderColor: 'var(--ab-border)',
                background: 'var(--ab-raised)',
                color: 'var(--ab-text)',
              }}
            >
              <code>{textContent}</code>
            </pre>
          )}
        </div>
      </div>
    )
  }

  if (kind === 'video') {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
      >
        {headerBar}
        <div className="p-3" style={{ background: 'var(--ab-canvas-well)' }}>
          {url ? (
            <video
              controls
              preload="metadata"
              src={url}
              className="mx-auto max-h-[420px] w-full rounded"
            />
          ) : (
            <div className="flex items-center gap-2 py-4 text-xs" style={{ color: 'var(--ab-muted)' }}>
              <Film className="h-4 w-4" />
              视频地址不可用
            </div>
          )}
        </div>
      </div>
    )
  }

  if (kind === 'audio') {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
      >
        {headerBar}
        <div className="p-4">
          {url ? (
            <audio controls preload="metadata" src={url} className="w-full" />
          ) : (
            <div className="flex items-center gap-2 text-xs" style={{ color: 'var(--ab-muted)' }}>
              <Music className="h-4 w-4" />
              音频地址不可用
            </div>
          )}
        </div>
      </div>
    )
  }

  // 3D 模型（.glb/.gltf）与未知格式：展示清晰元信息卡 + 打开/下载，保持主包零重依赖
  const FallbackIcon = kind === 'model' ? Box : kind === 'file' ? FileText : FileCode2
  return (
    <div
      className="overflow-hidden rounded-xl border"
      style={{ borderColor: 'var(--ab-border)', background: 'var(--ab-surface)' }}
    >
      {headerBar}
      <div className="flex flex-wrap items-center justify-between gap-3 p-4">
        <div className="flex min-w-0 items-center gap-3">
          <div
            className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border"
            style={{
              borderColor: 'var(--ab-border)',
              background: 'var(--ab-raised)',
              color: 'var(--ab-accent)',
            }}
          >
            <FallbackIcon className="h-5 w-5" />
          </div>
          <div className="min-w-0">
            <div className="truncate text-sm font-medium" style={{ color: 'var(--ab-text)' }}>
              {label}
            </div>
            <div className="font-mono-tabular text-xs" style={{ color: 'var(--ab-muted)' }}>
              {asset.mime || (kind === 'model' ? '3D 模型资产（已支持本地 Range 缓存）' : '二进制 / 外部附件')}
            </div>
          </div>
        </div>
        {url && (
          <a
            href={url}
            download={label}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 rounded-md border px-3 py-1.5 text-xs font-medium transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--ab-control)',
              background: 'var(--ab-raised)',
              color: 'var(--ab-text)',
            }}
          >
            <Download className="h-3.5 w-3.5" />
            下载 / 查看文件
          </a>
        )}
      </div>
    </div>
  )
}
