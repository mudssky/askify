import {
  Box,
  Download,
  ExternalLink,
  FileCode2,
  FileText,
  Film,
  Maximize2,
  Minimize2,
  Music,
  Pencil,
  X,
} from 'lucide-react'
import { lazy, type ReactNode, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import { fetchAssetText, resolveMediaAssetUrl } from '../lib/api'
import { detectOfficeSubkind } from '../lib/artifacts'
import { mediaAssetToCandidate, mediaKindBadgeLabel } from '../lib/ask'
import type { ImageViewerItem } from '../lib/imageViewer'
import type { CanvasWellTone, ImageAnnotation, Item, MediaAsset } from '../lib/types'
import { AnnotationOverlayBoxes } from './ImageAnnotatorModal'
import { ImageLightboxModal } from './ImageLightboxModal'
import { MarkdownView } from './MarkdownView'
import { PrototypeFrame } from './PrototypeFrame'

const LazyCodeViewer = lazy(() =>
  import('./viewers/CodeViewer').then((m) => ({ default: m.CodeViewer })),
)
const LazyTableViewer = lazy(() =>
  import('./viewers/TableViewer').then((m) => ({ default: m.TableViewer })),
)
const LazyDocxViewer = lazy(() =>
  import('./viewers/DocxViewer').then((m) => ({ default: m.DocxViewer })),
)
const LazyPptxViewer = lazy(() =>
  import('./viewers/PptxViewer').then((m) => ({ default: m.PptxViewer })),
)

function ViewerLoadingFallback({ label }: { label: string }) {
  return (
    <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
      {label}
    </div>
  )
}

interface MediaAssetRendererProps {
  item: Item
  asset: MediaAsset
  canvasTone?: CanvasWellTone
  compact?: boolean
  /** 在桌面全屏双栏单主预览态下自动撑满父容器剩余高度，避免外层产生滚动条 */
  fillHeight?: boolean
  /** 隐藏外层标题条（例如已在检查器顶部展示元信息与操作条时） */
  hideHeader?: boolean
  /** 可选：所属图片组画廊列表（传入后灯箱支持左右连续翻看同组图片） */
  galleryImages?: ImageViewerItem[]
  /** 可选：当前图片在画廊列表中的索引 */
  galleryIndex?: number
  /** 可选：该图片已有的画框批注列表 */
  annotations?: ImageAnnotation[]
  /** 可选：点击画框批注按钮回调 */
  onAnnotate?: () => void
  /** 可选：是否为只读历史回看态 */
  readOnlyAnnotations?: boolean
}

/**
 * 可扩展异构媒体渲染器注册表（Renderer Registry）：
 * 按 MediaAsset.kind 分发到对应查看器（图片 / HTML 多视口沙箱 / Markdown / 代码高亮 /
 * PDF 原生预览 / CSV·TSV·Excel 表格 / Word·PPT Office 文档 / 视频 / 音频 / 3D 模型或文件降级卡）。
 * 重型查看器严格按格式 `React.lazy` 独立分块，点击预览对应格式文件时才动态加载，零首屏开销。
 */
export function MediaAssetRenderer({
  item,
  asset,
  canvasTone = 'auto',
  compact = false,
  fillHeight = false,
  hideHeader = false,
  galleryImages,
  galleryIndex = 0,
  annotations,
  onAnnotate,
  readOnlyAnnotations = false,
}: MediaAssetRendererProps) {
  const { t } = useTranslation()
  const kind = (asset.kind ?? 'file').toLowerCase()
  const url = resolveMediaAssetUrl(item.id, asset)
  const label = asset.label || mediaKindBadgeLabel(kind)
  const [textContent, setTextContent] = useState<string>(
    asset.ref_type === 'inline' ? (asset.content ?? '') : '',
  )
  const [loadingText, setLoadingText] = useState(false)
  const [textError, setTextError] = useState<string | null>(null)
  const [lightboxOpen, setLightboxOpen] = useState(false)
  const [fullscreenOpen, setFullscreenOpen] = useState(false)
  const [nativeFullscreen, setNativeFullscreen] = useState(false)
  const fullscreenContainerRef = useRef<HTMLDivElement | null>(null)

  const closeFullscreen = useCallback(() => {
    if (
      document.fullscreenElement &&
      document.fullscreenElement === fullscreenContainerRef.current
    ) {
      void document.exitFullscreen().catch(() => {})
    }
    setFullscreenOpen(false)
  }, [])

  const toggleNativeFullscreen = useCallback(() => {
    const el = fullscreenContainerRef.current
    if (!el) {
      return
    }
    if (document.fullscreenElement) {
      void document.exitFullscreen().catch(() => {})
    } else if (typeof el.requestFullscreen === 'function') {
      void el.requestFullscreen().catch(() => {})
    }
  }, [])

  useEffect(() => {
    if (!fullscreenOpen) {
      setNativeFullscreen(false)
      return
    }
    const onFsChange = () => {
      setNativeFullscreen(
        Boolean(
          document.fullscreenElement &&
            document.fullscreenElement === fullscreenContainerRef.current,
        ),
      )
    }
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !document.fullscreenElement) {
        e.preventDefault()
        closeFullscreen()
      }
    }
    document.addEventListener('fullscreenchange', onFsChange)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('fullscreenchange', onFsChange)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [fullscreenOpen, closeFullscreen])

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
          setTextError(err instanceof Error ? err.message : i18nT('prototype.loadTextFailed'))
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

  const canFullscreen =
    kind === 'html' ||
    kind === 'url' ||
    kind === 'pdf' ||
    kind === 'table' ||
    kind === 'office' ||
    kind === 'code' ||
    kind === 'markdown'

  const headerBar = hideHeader ? null : (
    <div
      className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
    >
      <span className="min-w-0 truncate font-medium" style={{ color: 'var(--askify-text)' }}>
        {label}
      </span>
      <div className="flex items-center gap-2">
        <span
          className="font-mono-tabular rounded border px-1.5 py-0.5 text-[0.72rem]"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
            color: 'var(--askify-muted)',
          }}
        >
          {mediaKindBadgeLabel(kind)}
        </span>
        {kind === 'image' && url ? (
          <div className="flex items-center gap-2">
            {onAnnotate && (!readOnlyAnnotations || (annotations?.length ?? 0) > 0) && (
              <button
                type="button"
                onClick={onAnnotate}
                className="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.74rem] font-medium hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-accent)',
                }}
              >
                <Pencil className="h-3 w-3" />
                {readOnlyAnnotations
                  ? t('imageAnnotator.viewBtnCount', { count: annotations?.length ?? 0 })
                  : (annotations?.length ?? 0) > 0
                    ? t('imageAnnotator.annotateBtnCount', { count: annotations?.length ?? 0 })
                    : t('imageAnnotator.annotateBtn')}
              </button>
            )}
            <button
              type="button"
              onClick={() => setLightboxOpen(true)}
              className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
              style={{ color: 'var(--askify-accent)' }}
            >
              <Maximize2 className="h-3 w-3" />
              {t('media.zoomPreview')}
            </button>
          </div>
        ) : (
          <>
            {canFullscreen && (url || asset.ref_type === 'inline') && (
              <button
                type="button"
                onClick={() => setFullscreenOpen(true)}
                className="inline-flex items-center gap-1 rounded border px-1.5 py-0.5 text-[0.74rem] font-medium hover:opacity-85"
                style={{
                  borderColor: 'var(--askify-accent)',
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-accent)',
                }}
              >
                <Maximize2 className="h-3 w-3" />
                {t('media.fullscreenPreview')}
              </button>
            )}
            {url && (
              <a
                href={url}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
                style={{ color: 'var(--askify-accent)' }}
              >
                <ExternalLink className="h-3 w-3" />
                {kind === 'html' || kind === 'url' ? t('media.newTab') : t('common.open')}
              </a>
            )}
          </>
        )}
      </div>
    </div>
  )

  const renderFullscreenDialog = (body: ReactNode) => {
    if (!fullscreenOpen) {
      return null
    }
    const supportsNativeFs =
      typeof document !== 'undefined' &&
      typeof document.documentElement?.requestFullscreen === 'function'
    return (
      <div
        ref={fullscreenContainerRef}
        role="dialog"
        aria-modal="true"
        aria-label={label}
        className="fixed inset-0 z-50 flex h-screen w-screen flex-col overflow-hidden"
        style={{ background: 'var(--askify-surface)' }}
      >
        {/* 方案 A：右上角半透明悬浮小胶囊（零顶栏占高，悬停变实心，不抢画面） */}
        <div
          className="fixed right-3 top-3 z-[60] inline-flex max-w-[calc(100vw-24px)] items-center gap-1 rounded-full border px-2 py-1 text-xs shadow-lg backdrop-blur-md opacity-40 transition-opacity duration-150 hover:opacity-100 focus-within:opacity-100"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'color-mix(in srgb, var(--askify-surface) 88%, transparent)',
            color: 'var(--askify-text)',
          }}
        >
          <span
            className="hidden max-w-[180px] truncate px-1.5 text-[0.74rem] font-medium sm:inline"
            style={{ color: 'var(--askify-muted)' }}
            title={label}
          >
            {label}
          </span>
          {supportsNativeFs && (
            <button
              type="button"
              onClick={toggleNativeFullscreen}
              title={
                nativeFullscreen
                  ? t('media.exitNativeFullscreen')
                  : t('media.enterNativeFullscreen')
              }
              aria-label={
                nativeFullscreen
                  ? t('media.exitNativeFullscreen')
                  : t('media.enterNativeFullscreen')
              }
              className="inline-flex h-6 items-center gap-1 rounded-full px-2 text-[0.74rem] transition-colors hover:opacity-85"
              style={{
                background: nativeFullscreen ? 'var(--askify-accent-soft)' : 'transparent',
                color: nativeFullscreen ? 'var(--askify-accent)' : 'var(--askify-text)',
              }}
            >
              {nativeFullscreen ? (
                <Minimize2 className="h-3.5 w-3.5" />
              ) : (
                <Maximize2 className="h-3.5 w-3.5" />
              )}
              <span className="hidden md:inline">
                {nativeFullscreen
                  ? t('media.exitNativeFullscreen')
                  : t('media.enterNativeFullscreen')}
              </span>
            </button>
          )}
          {url && (
            <a
              href={url}
              target="_blank"
              rel="noopener noreferrer"
              title={t('prototype.openNewTab')}
              className="inline-flex h-6 items-center gap-1 rounded-full px-2 text-[0.74rem] transition-colors hover:opacity-85"
              style={{ color: 'var(--askify-accent)' }}
            >
              <ExternalLink className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">{t('media.newTab')}</span>
            </a>
          )}
          <button
            type="button"
            onClick={closeFullscreen}
            title={t('media.exitFullscreenEsc')}
            aria-label={t('media.exitFullscreenEsc')}
            className="inline-flex h-6 items-center gap-1 rounded-full border px-2 text-[0.74rem] font-medium transition-opacity hover:opacity-85"
            style={{
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          >
            <X className="h-3.5 w-3.5" />
            <span>{t('media.exitFullscreenEsc')}</span>
          </button>
        </div>

        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">{body}</div>
      </div>
    )
  }

  if (kind === 'image') {
    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[360px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          {headerBar}
          <div
            className={
              fillHeight
                ? 'flex min-h-0 flex-1 items-center justify-center overflow-hidden p-3'
                : 'flex items-center justify-center p-3'
            }
            style={{ background: 'var(--askify-canvas-well)' }}
          >
            {url ? (
              <div className="relative inline-block leading-none">
                <img
                  src={url}
                  alt={label}
                  onClick={() => setLightboxOpen(true)}
                  title={t('media.clickToZoom')}
                  className={
                    compact
                      ? 'block max-h-60 cursor-zoom-in rounded object-contain'
                      : fillHeight
                        ? 'block max-h-full max-w-full cursor-zoom-in rounded object-contain'
                        : 'block max-h-[460px] cursor-zoom-in rounded object-contain'
                  }
                />
                {annotations && annotations.length > 0 && (
                  <AnnotationOverlayBoxes annotations={annotations} compact={compact} />
                )}
              </div>
            ) : (
              <div className="py-6 text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('media.imageUnavailable')}
              </div>
            )}
          </div>
        </div>
        {lightboxOpen && url && (
          <ImageLightboxModal
            url={url}
            label={label}
            images={galleryImages}
            initialIndex={galleryIndex}
            initialBackdrop={canvasTone}
            annotations={annotations}
            readOnlyAnnotations={readOnlyAnnotations}
            onOpenAnnotator={onAnnotate ? () => onAnnotate() : undefined}
            onClose={() => setLightboxOpen(false)}
          />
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
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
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
        {renderFullscreenDialog(
          <PrototypeFrame
            item={syntheticItem}
            candidate={syntheticCand}
            canvasTone={canvasTone}
            compact={false}
            showViewportBar={false}
          />,
        )}
      </>
    )
  }

  if (kind === 'markdown') {
    const mdBody = loadingText ? (
      <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
        {t('media.loadingMarkdown')}
      </div>
    ) : textError ? (
      <div className="text-xs" style={{ color: 'var(--askify-negative)' }}>
        {textError}
      </div>
    ) : (
      <MarkdownView content={textContent} />
    )
    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[320px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          {headerBar}
          <div
            className={
              fillHeight ? 'min-h-0 flex-1 overflow-auto p-4' : 'max-h-[540px] overflow-auto p-4'
            }
          >
            {mdBody}
          </div>
        </div>
        {renderFullscreenDialog(<div className="min-h-0 flex-1 overflow-auto p-6">{mdBody}</div>)}
      </>
    )
  }

  if (kind === 'code') {
    const filenameHint = asset.label || asset.ref
    const renderCodeBody = (isFull: boolean) =>
      loadingText ? (
        <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
          {t('media.loadingCode')}
        </div>
      ) : textError ? (
        <div className="p-4 text-xs" style={{ color: 'var(--askify-negative)' }}>
          {textError}
        </div>
      ) : (
        <Suspense fallback={<ViewerLoadingFallback label={t('media.loadingHighlight')} />}>
          <LazyCodeViewer
            content={textContent}
            filename={filenameHint}
            mime={asset.mime}
            compact={isFull ? false : compact}
            fillHeight={isFull || fillHeight}
          />
        </Suspense>
      )

    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[320px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          {headerBar}
          <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
            {renderCodeBody(false)}
          </div>
        </div>
        {renderFullscreenDialog(renderCodeBody(true))}
      </>
    )
  }

  if (kind === 'pdf') {
    const renderPdfBody = (isFull: boolean) =>
      url ? (
        <iframe
          src={url}
          title={label}
          className={
            isFull || fillHeight
              ? 'h-full min-h-[420px] w-full flex-1 border-0'
              : compact
                ? 'h-[300px] w-full border-0'
                : 'h-[560px] w-full border-0'
          }
          style={{ background: '#ffffff' }}
        />
      ) : (
        <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
          {t('media.pdfUnavailable')}
        </div>
      )

    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[380px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          {headerBar}
          <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
            {renderPdfBody(false)}
          </div>
        </div>
        {renderFullscreenDialog(renderPdfBody(true))}
      </>
    )
  }

  if (kind === 'table') {
    const filenameHint = asset.label || asset.ref
    const inlineContent = asset.ref_type === 'inline' ? asset.content : undefined
    const renderTableBody = (isFull: boolean) => (
      <Suspense fallback={<ViewerLoadingFallback label={t('media.loadingTable')} />}>
        <LazyTableViewer
          url={url}
          filename={filenameHint}
          mime={asset.mime}
          inlineContent={inlineContent}
          compact={isFull ? false : compact}
          fillHeight={isFull || fillHeight}
        />
      </Suspense>
    )

    return (
      <>
        <div
          className={
            fillHeight
              ? 'flex min-h-[340px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
              : 'overflow-hidden rounded-xl border'
          }
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          {headerBar}
          <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
            {renderTableBody(false)}
          </div>
        </div>
        {renderFullscreenDialog(renderTableBody(true))}
      </>
    )
  }

  if (kind === 'office') {
    const filenameHint = asset.label || asset.ref
    const subkind = detectOfficeSubkind(filenameHint, asset.mime)
    if (subkind === 'docx' && url) {
      const renderDocx = (isFull: boolean) => (
        <Suspense fallback={<ViewerLoadingFallback label={t('media.loadingDocx')} />}>
          <LazyDocxViewer
            url={url}
            compact={isFull ? false : compact}
            fillHeight={isFull || fillHeight}
          />
        </Suspense>
      )
      return (
        <>
          <div
            className={
              fillHeight
                ? 'flex min-h-[360px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
                : 'overflow-hidden rounded-xl border'
            }
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {headerBar}
            <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
              {renderDocx(false)}
            </div>
          </div>
          {renderFullscreenDialog(renderDocx(true))}
        </>
      )
    }

    if (subkind === 'pptx' && url) {
      const renderPptx = (isFull: boolean) => (
        <Suspense fallback={<ViewerLoadingFallback label={t('media.loadingPptx')} />}>
          <LazyPptxViewer
            url={url}
            compact={isFull ? false : compact}
            fillHeight={isFull || fillHeight}
          />
        </Suspense>
      )
      return (
        <>
          <div
            className={
              fillHeight
                ? 'flex min-h-[360px] flex-1 flex-col overflow-hidden rounded-xl border lg:min-h-0'
                : 'overflow-hidden rounded-xl border'
            }
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
          >
            {headerBar}
            <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
              {renderPptx(false)}
            </div>
          </div>
          {renderFullscreenDialog(renderPptx(true))}
        </>
      )
    }

    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {headerBar}
        <div className="flex flex-wrap items-center justify-between gap-3 p-4">
          <div className="flex min-w-0 items-center gap-3">
            <div
              className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-accent)',
              }}
            >
              <FileText className="h-5 w-5" />
            </div>
            <div className="min-w-0">
              <div className="truncate text-sm font-medium" style={{ color: 'var(--askify-text)' }}>
                {label}
              </div>
              <div className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('media.legacyOfficeHint')}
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
                borderColor: 'var(--askify-control)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-text)',
              }}
            >
              <Download className="h-3.5 w-3.5" />
              {t('viewers.table.downloadFile')}
            </a>
          )}
        </div>
      </div>
    )
  }

  if (kind === 'video') {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {headerBar}
        <div className="p-3" style={{ background: 'var(--askify-canvas-well)' }}>
          {url ? (
            <video
              controls
              preload="metadata"
              src={url}
              className="mx-auto max-h-[420px] w-full rounded"
            />
          ) : (
            <div
              className="flex items-center gap-2 py-4 text-xs"
              style={{ color: 'var(--askify-muted)' }}
            >
              <Film className="h-4 w-4" />
              {t('media.videoUnavailable')}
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
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        {headerBar}
        <div className="p-4">
          {url ? (
            <audio controls preload="metadata" src={url} className="w-full" />
          ) : (
            <div
              className="flex items-center gap-2 text-xs"
              style={{ color: 'var(--askify-muted)' }}
            >
              <Music className="h-4 w-4" />
              {t('media.audioUnavailable')}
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
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      {headerBar}
      <div className="flex flex-wrap items-center justify-between gap-3 p-4">
        <div className="flex min-w-0 items-center gap-3">
          <div
            className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-accent)',
            }}
          >
            <FallbackIcon className="h-5 w-5" />
          </div>
          <div className="min-w-0">
            <div className="truncate text-sm font-medium" style={{ color: 'var(--askify-text)' }}>
              {label}
            </div>
            <div className="font-mono-tabular text-xs" style={{ color: 'var(--askify-muted)' }}>
              {asset.mime ||
                (kind === 'model' ? t('media.modelAssetHint') : t('media.binaryAttachmentHint'))}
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
              borderColor: 'var(--askify-control)',
              background: 'var(--askify-raised)',
              color: 'var(--askify-text)',
            }}
          >
            <Download className="h-3.5 w-3.5" />
            {t('media.downloadOrView')}
          </a>
        )}
      </div>
    </div>
  )
}
