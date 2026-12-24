import {
  Box,
  Download,
  ExternalLink,
  FileCode2,
  FileText,
  Film,
  Maximize2,
  Music,
  Pencil,
} from 'lucide-react'
import { lazy, type ReactNode, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import { fetchAssetText, resolveMediaAssetUrl } from '../lib/api'
import { detectOfficeSubkind } from '../lib/artifacts'
import { mediaAssetToCandidate, mediaKindBadgeLabel } from '../lib/ask'
import type { FullscreenSwitchSlide } from '../lib/fullscreenHud'
import type { ImageViewerItem } from '../lib/imageViewer'
import { canToggleSourceView, inferSourceViewerFilename } from '../lib/sourcePreview'
import type {
  CanvasWellTone,
  ImageAnnotation,
  Item,
  MediaAsset,
  ViewportPreset,
} from '../lib/types'
import { FullscreenHud } from './FullscreenHud'
import { AnnotationOverlayBoxes } from './ImageAnnotatorModal'
import { ImageLightboxModal } from './ImageLightboxModal'
import { MarkdownView } from './MarkdownView'
import { PrototypeFrame, RenderedSourceToggle, ViewportPresetBar } from './PrototypeFrame'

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

function buildMediaDownloadUrl(url: string): string {
  const rawMatch = /^\/api\/artifacts\/([^/]+)\/raw\/?$/.exec(url)
  if (rawMatch) {
    return `/api/artifacts/${rawMatch[1]}/download?format=zip`
  }
  if (url.startsWith('/api/blobs/')) {
    return url.includes('?') ? `${url}&download=1` : `${url}?download=1`
  }
  return url
}

function triggerInlineTextDownload(content: string, label: string, kind: string, mime?: string) {
  const isMarkdown = kind === 'markdown' || (mime ?? '').toLowerCase().includes('markdown')
  const ext = isMarkdown ? '.md' : '.txt'
  const safeBase = (label || 'artifact').replace(/[\\/:*?"<>|]/g, '-').trim() || 'artifact'
  const filename = /\.[a-z0-9]{1,8}$/i.test(safeBase) ? safeBase : `${safeBase}${ext}`
  const blob = new Blob([content], {
    type: mime || (isMarkdown ? 'text/markdown;charset=utf-8' : 'text/plain;charset=utf-8'),
  })
  const objectUrl = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = objectUrl
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
}

export interface MediaFullscreenSwitch {
  items: FullscreenSwitchSlide[]
  activeIndex: number
  onSelectIndex?: (index: number) => void
  onPickCurrent?: () => void
  currentPicked?: boolean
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
  /** 内部嵌套在全屏容器内渲染切换后的异构媒体正文时，不套外层边框与二级全屏弹层 */
  fullscreenBodyOnly?: boolean
  /** 全屏悬浮 HUD 统一接管「渲染 ↔ 源码」状态时传入 */
  controlledShowSource?: boolean
  /** 可选：全屏模式内可无缝切换的同组方案/附件/产物列表 */
  fullscreenSwitch?: MediaFullscreenSwitch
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
  fullscreenBodyOnly = false,
  controlledShowSource,
  fullscreenSwitch,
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
  const [showSource, setShowSource] = useState(false)
  const [htmlViewport, setHtmlViewport] = useState<ViewportPreset>('full')
  const [siblingShowSource, setSiblingShowSource] = useState(false)
  const [lightboxOpen, setLightboxOpen] = useState(false)
  const [fullscreenOpen, setFullscreenOpen] = useState(false)
  const [localFullscreenIdx, setLocalFullscreenIdx] = useState(0)
  const [nativeFullscreen, setNativeFullscreen] = useState(false)
  const fullscreenContainerRef = useRef<HTMLDivElement | null>(null)

  const openFullscreen = useCallback(() => {
    setLocalFullscreenIdx(fullscreenSwitch?.activeIndex ?? 0)
    setFullscreenOpen(true)
  }, [fullscreenSwitch?.activeIndex])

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

  // 统一承载 HTML / Markdown / 同源 SVG 的「渲染 ↔ 源码」切换（含产物库右侧紧凑检查器与全屏态）
  const canViewSource =
    (kind === 'html' || kind === 'markdown' || kind === 'image') &&
    canToggleSourceView({
      kind,
      refType: asset.ref_type,
      url: url || undefined,
      filename: asset.label,
      mime: asset.mime,
      ref: asset.ref,
    })

  const sourceFilename = inferSourceViewerFilename({
    kind,
    refType: asset.ref_type,
    url: url || undefined,
    filename: asset.label,
    mime: asset.mime,
    ref: asset.ref,
  })

  useEffect(() => {
    void kind
    void url
    void asset.ref
    setShowSource(false)
  }, [kind, url, asset.ref])

  const effectiveShowSource = controlledShowSource ?? showSource

  const needsTextFetch =
    (kind === 'markdown' ||
      kind === 'code' ||
      ((kind === 'html' || kind === 'image') && effectiveShowSource && canViewSource)) &&
    asset.ref_type !== 'inline'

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

  const canDownloadAsset = asset.ref_type !== 'url' && (Boolean(url) || asset.ref_type === 'inline')
  const downloadHref = url ? buildMediaDownloadUrl(url) : ''
  const downloadButton = !canDownloadAsset ? null : asset.ref_type === 'inline' ? (
    <button
      type="button"
      onClick={() => triggerInlineTextDownload(asset.content ?? '', label, kind, asset.mime)}
      className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
      style={{ color: 'var(--askify-muted)' }}
      title={t('media.download')}
    >
      <Download className="h-3 w-3" />
      <span>{t('media.download')}</span>
    </button>
  ) : (
    <a
      href={downloadHref}
      download={label}
      className="inline-flex items-center gap-1 text-[0.75rem] hover:underline"
      style={{ color: 'var(--askify-muted)' }}
      title={t('media.download')}
    >
      <Download className="h-3 w-3" />
      <span>{t('media.download')}</span>
    </a>
  )

  const showMergedHtmlViewportBar = (kind === 'html' || kind === 'url') && !compact && !showSource

  const headerBar = hideHeader ? null : (
    <div
      className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
    >
      <div className="flex min-w-0 items-center gap-2">
        <span className="min-w-0 truncate font-medium" style={{ color: 'var(--askify-text)' }}>
          {label}
        </span>
        {showMergedHtmlViewportBar && (
          <div
            className="hidden items-center border-l pl-2 sm:inline-flex"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <ViewportPresetBar viewport={htmlViewport} onChange={setHtmlViewport} />
          </div>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {canViewSource && <RenderedSourceToggle showSource={showSource} onChange={setShowSource} />}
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
            {downloadButton}
          </div>
        ) : (
          <>
            {canFullscreen && (url || asset.ref_type === 'inline') && (
              <button
                type="button"
                onClick={openFullscreen}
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
            {downloadButton}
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
    if (fullscreenBodyOnly || !fullscreenOpen) {
      return null
    }
    const supportsNativeFs =
      typeof document !== 'undefined' &&
      typeof document.documentElement?.requestFullscreen === 'function'
    const switchItems = fullscreenSwitch?.items ?? []
    const effectiveIdx =
      switchItems.length > 0 ? Math.min(Math.max(0, localFullscreenIdx), switchItems.length - 1) : 0
    const activeSlide = switchItems.length > 0 ? switchItems[effectiveIdx] : undefined
    const effectiveNewTabUrl = activeSlide?.asset
      ? resolveMediaAssetUrl((activeSlide.item ?? item).id, activeSlide.asset)
      : url
    const switchedToSibling = Boolean(activeSlide?.asset && activeSlide.asset !== asset)

    const handleSelectFullscreenIndex = (nextIdx: number) => {
      setLocalFullscreenIdx(nextIdx)
      setSiblingShowSource(false)
      fullscreenSwitch?.onSelectIndex?.(nextIdx)
    }

    const activeFsAsset = switchedToSibling && activeSlide?.asset ? activeSlide.asset : asset
    const activeFsKind = (activeFsAsset.kind ?? 'file').toLowerCase()
    const activeFsCanSource =
      (activeFsKind === 'html' || activeFsKind === 'markdown' || activeFsKind === 'image') &&
      canToggleSourceView({
        kind: activeFsKind,
        refType: activeFsAsset.ref_type,
        url: effectiveNewTabUrl || undefined,
        filename: activeFsAsset.label,
        mime: activeFsAsset.mime,
        ref: activeFsAsset.ref,
      })
    const activeFsShowSource = switchedToSibling ? siblingShowSource : showSource
    const handleToggleFsSource = activeFsCanSource
      ? () => {
          if (switchedToSibling) {
            setSiblingShowSource((prev) => !prev)
          } else {
            setShowSource((prev) => !prev)
          }
        }
      : undefined

    return (
      <div
        ref={fullscreenContainerRef}
        data-askify-fullscreen-dialog="true"
        data-motion-surface="modal-fullscreen"
        role="dialog"
        aria-modal="true"
        aria-label={activeSlide?.label ?? label}
        className="fixed inset-0 z-50 flex h-screen w-screen flex-col overflow-hidden"
        style={{ background: 'var(--askify-surface)' }}
      >
        <FullscreenHud
          title={label}
          items={switchItems.length > 1 ? switchItems : undefined}
          activeIndex={effectiveIdx}
          onSelectIndex={switchItems.length > 1 ? handleSelectFullscreenIndex : undefined}
          onPickCurrent={fullscreenSwitch?.onPickCurrent}
          currentPicked={fullscreenSwitch?.currentPicked}
          showSource={activeFsShowSource}
          onToggleSource={handleToggleFsSource}
          supportsNativeFullscreen={supportsNativeFs}
          nativeFullscreen={nativeFullscreen}
          onToggleNativeFullscreen={toggleNativeFullscreen}
          newTabUrl={effectiveNewTabUrl || undefined}
          onClose={closeFullscreen}
        />

        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {switchedToSibling && activeSlide?.asset ? (
            <MediaAssetRenderer
              key={activeSlide.id}
              item={activeSlide.item ?? item}
              asset={activeSlide.asset}
              canvasTone={canvasTone}
              fullscreenBodyOnly
              controlledShowSource={siblingShowSource}
            />
          ) : (
            body
          )}
        </div>
      </div>
    )
  }

  const renderSourceViewer = (isFull: boolean) =>
    loadingText ? (
      <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
        {t('prototype.readingContent')}
      </div>
    ) : textError ? (
      <div className="p-4 text-xs" style={{ color: 'var(--askify-negative)' }}>
        {textError}
      </div>
    ) : (
      <Suspense fallback={<ViewerLoadingFallback label={t('media.loadingHighlight')} />}>
        <LazyCodeViewer
          content={textContent}
          filename={sourceFilename}
          mime={asset.mime}
          compact={isFull ? false : compact}
          fillHeight={isFull || fillHeight}
        />
      </Suspense>
    )

  if (kind === 'image') {
    const imageFullBody =
      effectiveShowSource && canViewSource ? (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {renderSourceViewer(true)}
        </div>
      ) : (
        <div
          className="flex min-h-0 flex-1 items-center justify-center overflow-auto p-4"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          {url ? (
            <img src={url} alt={label} className="block max-h-full max-w-full object-contain" />
          ) : (
            <div className="py-6 text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('media.imageUnavailable')}
            </div>
          )}
        </div>
      )
    if (fullscreenBodyOnly) {
      return imageFullBody
    }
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
          {showSource && canViewSource ? (
            <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
              {renderSourceViewer(false)}
            </div>
          ) : (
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
          )}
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
        {renderFullscreenDialog(imageFullBody)}
      </>
    )
  }

  if (kind === 'html' || kind === 'url') {
    const syntheticCand = mediaAssetToCandidate(asset, `media-${label}`, label)
    const syntheticItem: Item = { ...item, kind: 'prototype', candidates: [syntheticCand] }
    const htmlFullBody =
      effectiveShowSource && canViewSource ? (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {renderSourceViewer(true)}
        </div>
      ) : (
        <PrototypeFrame
          key={url || label}
          item={syntheticItem}
          candidate={syntheticCand}
          canvasTone={canvasTone}
          compact={false}
          hideSourceToggle={canViewSource}
          showViewportBar={false}
        />
      )
    if (fullscreenBodyOnly) {
      return htmlFullBody
    }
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
          {showSource && canViewSource ? (
            <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
              {renderSourceViewer(false)}
            </div>
          ) : (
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
                key={url || label}
                item={syntheticItem}
                candidate={syntheticCand}
                canvasTone={canvasTone}
                compact={compact}
                hideSourceToggle={canViewSource}
                showViewportBar={hideHeader && !compact}
                viewport={hideHeader ? undefined : htmlViewport}
                onViewportChange={hideHeader ? undefined : setHtmlViewport}
              />
            </div>
          )}
        </div>
        {renderFullscreenDialog(htmlFullBody)}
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
    const mdFullBody =
      effectiveShowSource && canViewSource ? (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {renderSourceViewer(true)}
        </div>
      ) : (
        <div className="min-h-0 flex-1 overflow-auto p-6">{mdBody}</div>
      )
    if (fullscreenBodyOnly) {
      return mdFullBody
    }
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
          {showSource && canViewSource ? (
            <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
              {renderSourceViewer(false)}
            </div>
          ) : (
            <div
              className={
                fillHeight ? 'min-h-0 flex-1 overflow-auto p-4' : 'max-h-[540px] overflow-auto p-4'
              }
            >
              {mdBody}
            </div>
          )}
        </div>
        {renderFullscreenDialog(mdFullBody)}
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

    if (fullscreenBodyOnly) {
      return renderCodeBody(true)
    }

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

    if (fullscreenBodyOnly) {
      return renderPdfBody(true)
    }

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

    if (fullscreenBodyOnly) {
      return renderTableBody(true)
    }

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
      if (fullscreenBodyOnly) {
        return renderDocx(true)
      }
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
      if (fullscreenBodyOnly) {
        return renderPptx(true)
      }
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
