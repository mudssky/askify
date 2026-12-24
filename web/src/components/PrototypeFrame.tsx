import {
  BookmarkPlus,
  Code2,
  ExternalLink,
  Eye,
  FileCode2,
  FileText,
  Maximize2,
  Monitor,
  Pencil,
  Smartphone,
  Tablet,
} from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import { fetchAssetText, resolveCandidateUrl } from '../lib/api'
import { emitToast } from '../lib/clipboard'
import {
  collectHostThemeSnapshot,
  generateBridgeNonce,
  type InteractiveBridgeSubmission,
  isBridgeReadyMessage,
  parseBridgeSubmitMessage,
  postBridgeAck,
  postBridgeInit,
  postBridgeTheme,
  syncSameOriginBridgeHelper,
} from '../lib/interactiveBridge'
import { canToggleSourceView, inferSourceViewerFilename } from '../lib/sourcePreview'
import type { Candidate, CanvasWellTone, ImageAnnotation, Item, ViewportPreset } from '../lib/types'
import { inferCandidateMediaKind } from '../lib/workbench'
import { AnnotationOverlayBoxes } from './ImageAnnotatorModal'
import { ImageLightboxModal } from './ImageLightboxModal'
import { MarkdownView } from './MarkdownView'

const LazyCodeViewer = lazy(() =>
  import('./viewers/CodeViewer').then((m) => ({ default: m.CodeViewer })),
)

/**
 * 统一的「渲染 ↔ 源码」分段切换控件，供审阅画布与异构媒体查看器共用。
 */
export function RenderedSourceToggle({
  showSource,
  onChange,
}: {
  showSource: boolean
  onChange: (next: boolean) => void
}) {
  const { t } = useTranslation()
  return (
    <div
      className="inline-flex items-center rounded border p-0.5 text-[0.79rem]"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      <button
        type="button"
        onClick={() => onChange(false)}
        className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors"
        style={{
          background: !showSource ? 'var(--askify-accent-soft)' : 'transparent',
          color: !showSource ? 'var(--askify-accent)' : 'var(--askify-muted)',
          fontWeight: !showSource ? 600 : 400,
        }}
      >
        <Eye className="h-3 w-3" />
        <span>{t('prototype.rendered')}</span>
      </button>
      <button
        type="button"
        onClick={() => onChange(true)}
        className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors"
        style={{
          background: showSource ? 'var(--askify-accent-soft)' : 'transparent',
          color: showSource ? 'var(--askify-accent)' : 'var(--askify-muted)',
          fontWeight: showSource ? 600 : 400,
        }}
      >
        <Code2 className="h-3 w-3" />
        <span>{t('prototype.source')}</span>
      </button>
    </div>
  )
}

/**
 * 统一的 HTML 原型视口宽度分段控件（铺满 / 1280 / 820 / 390），供 PrototypeFrame 与 MediaAssetRenderer 单行顶栏共用。
 */
export function ViewportPresetBar({
  viewport,
  onChange,
}: {
  viewport: ViewportPreset
  onChange: (next: ViewportPreset) => void
}) {
  const { t } = useTranslation()
  return (
    <div className="inline-flex items-center gap-0.5">
      {(
        [
          ['full', t('prototype.viewportFull'), Monitor],
          ['desktop', '1280', Monitor],
          ['tablet', '820', Tablet],
          ['mobile', '390', Smartphone],
        ] as const
      ).map(([key, label, Icon]) => {
        const active = viewport === key
        return (
          <button
            key={key}
            type="button"
            onClick={() => onChange(key)}
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[0.76rem] transition-colors"
            style={{
              background: active ? 'var(--askify-accent-soft)' : 'transparent',
              color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
              fontWeight: active ? 600 : 400,
            }}
          >
            <Icon className="h-3 w-3" />
            <span>{label}</span>
          </button>
        )
      })}
    </div>
  )
}

interface PrototypeFrameProps {
  item: Item
  candidate: Candidate
  canvasTone?: CanvasWellTone
  compact?: boolean
  /** 是否允许 iframe 内部交互与滚动；仅多方案网格缩略图卡片传 false 防吞点击 */
  interactive?: boolean
  /** 由外层容器（如 MediaAssetRenderer）统一承载「渲染/源码」切换时设为 true */
  hideSourceToggle?: boolean
  showViewportBar?: boolean
  /** 可选受控视口宽度：当外层顶栏合并承载视口切换时传入，避免双层顶栏 */
  viewport?: ViewportPreset
  onViewportChange?: (next: ViewportPreset) => void
  zoom?: number
  annotations?: ImageAnnotation[]
  readOnlyAnnotations?: boolean
  onAnnotate?: () => void
  /** 微应用双向桥接回调（仅 pending 工作台条目传入，非 pending / 产物库 / 公开分享自动降级只读） */
  onBridgeSubmit?: (submission: InteractiveBridgeSubmission) => Promise<void>
  /** 可选：将当前微应用/原型一键收藏到产物库 */
  onSaveToArtifacts?: () => Promise<void>
}

const VIEWPORT_WIDTHS: Record<ViewportPreset, string> = {
  full: '100%',
  desktop: '1280px',
  tablet: '820px',
  mobile: '390px',
}

export function PrototypeFrame({
  item,
  candidate,
  canvasTone = 'auto',
  compact = false,
  interactive = true,
  hideSourceToggle = false,
  showViewportBar = false,
  viewport: controlledViewport,
  onViewportChange,
  zoom = 1,
  annotations,
  readOnlyAnnotations = false,
  onAnnotate,
  onBridgeSubmit,
  onSaveToArtifacts,
}: PrototypeFrameProps) {
  const { t } = useTranslation()
  const mediaKind = inferCandidateMediaKind(item, candidate)
  const assetUrl = resolveCandidateUrl(item.id, candidate)
  const [localViewport, setLocalViewport] = useState<ViewportPreset>('full')
  const viewport = controlledViewport ?? localViewport
  const setViewport = useCallback(
    (next: ViewportPreset) => {
      if (controlledViewport === undefined) {
        setLocalViewport(next)
      }
      onViewportChange?.(next)
    },
    [controlledViewport, onViewportChange],
  )
  const [showSource, setShowSource] = useState(false)
  const [lightboxOpen, setLightboxOpen] = useState(false)
  const [savingArtifact, setSavingArtifact] = useState(false)
  const iframeRef = useRef<HTMLIFrameElement | null>(null)
  const bridgeNonceRef = useRef<string>(generateBridgeNonce())
  const bridgeSubmittingRef = useRef(false)
  const onBridgeSubmitRef = useRef(onBridgeSubmit)
  onBridgeSubmitRef.current = onBridgeSubmit
  const bridgeReadonly = item.status !== 'pending' || !onBridgeSubmit
  const bridgeReadonlyRef = useRef(bridgeReadonly)
  bridgeReadonlyRef.current = bridgeReadonly
  const [textContent, setTextContent] = useState<string>(
    candidate.ref_type === 'inline' ? candidate.ref : '',
  )
  const [loadingText, setLoadingText] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)

  const canViewSource =
    interactive &&
    !hideSourceToggle &&
    canToggleSourceView({
      kind: mediaKind,
      refType: candidate.ref_type,
      url: assetUrl || undefined,
      filename: candidate.label,
      note: candidate.note,
      ref: candidate.ref,
    })

  const sourceFilename = inferSourceViewerFilename({
    kind: mediaKind,
    refType: candidate.ref_type,
    url: assetUrl || undefined,
    filename: candidate.label,
    note: candidate.note,
    ref: candidate.ref,
  })

  // 切换条目或候选时重置为默认渲染视图与新的桥接 nonce，避免跨条目停留在源码态或复用旧会话凭证
  useEffect(() => {
    void item.id
    void candidate.id
    void assetUrl
    setShowSource(false)
    bridgeNonceRef.current = generateBridgeNonce()
    bridgeSubmittingRef.current = false
  }, [item.id, candidate.id, assetUrl])

  const bridgeEnabled = interactive && !showSource && Boolean(assetUrl) && mediaKind === 'iframe'

  const syncBridgeToIframe = useCallback(() => {
    const win = iframeRef.current?.contentWindow
    if (!win) {
      return
    }
    const snapshot = collectHostThemeSnapshot()
    const ctx = {
      nonce: bridgeNonceRef.current,
      itemId: item.id,
      candidateId: candidate.id,
      readonly: bridgeReadonlyRef.current,
      snapshot,
    }
    syncSameOriginBridgeHelper(win, ctx)
    postBridgeInit(win, ctx)
  }, [item.id, candidate.id])

  // 监听微应用 postMessage（askify:ready / askify:submit）并实时同步宿主 --askify-* 主题变量
  useEffect(() => {
    if (!bridgeEnabled) {
      return
    }
    const handleMessage = (event: MessageEvent) => {
      const iframeWin = iframeRef.current?.contentWindow
      if (!iframeWin || event.source !== iframeWin) {
        return
      }
      if (isBridgeReadyMessage(event.data)) {
        syncBridgeToIframe()
        return
      }
      const parsed = parseBridgeSubmitMessage(event.data, bridgeNonceRef.current)
      if (!parsed) {
        return
      }
      if (!parsed.ok) {
        postBridgeAck(iframeWin, bridgeNonceRef.current, {
          ok: false,
          error: parsed.error,
          requestId: parsed.requestId,
        })
        return
      }
      if (bridgeReadonlyRef.current || !onBridgeSubmitRef.current) {
        postBridgeAck(iframeWin, bridgeNonceRef.current, {
          ok: false,
          error: 'readonly',
          requestId: parsed.submission.requestId,
        })
        return
      }
      if (bridgeSubmittingRef.current) {
        postBridgeAck(iframeWin, bridgeNonceRef.current, {
          ok: false,
          error: 'already_submitting',
          requestId: parsed.submission.requestId,
        })
        return
      }
      bridgeSubmittingRef.current = true
      void onBridgeSubmitRef
        .current(parsed.submission)
        .then(() => {
          postBridgeAck(iframeWin, bridgeNonceRef.current, {
            ok: true,
            requestId: parsed.submission.requestId,
          })
          emitToast(i18nT('prototype.bridgeSubmittedToast'), 'positive')
        })
        .catch((err: unknown) => {
          const msg = err instanceof Error ? err.message : i18nT('prototype.bridgeSubmitFailed')
          postBridgeAck(iframeWin, bridgeNonceRef.current, {
            ok: false,
            error: msg,
            requestId: parsed.submission.requestId,
          })
          emitToast(msg, 'negative')
        })
        .finally(() => {
          bridgeSubmittingRef.current = false
        })
    }

    window.addEventListener('message', handleMessage)

    const rootEl = document.documentElement
    const observer = new MutationObserver(() => {
      const iframeWin = iframeRef.current?.contentWindow
      if (!iframeWin) {
        return
      }
      const snapshot = collectHostThemeSnapshot(rootEl)
      syncSameOriginBridgeHelper(iframeWin, {
        nonce: bridgeNonceRef.current,
        itemId: item.id,
        candidateId: candidate.id,
        readonly: bridgeReadonlyRef.current,
        snapshot,
      })
      postBridgeTheme(iframeWin, bridgeNonceRef.current, snapshot)
    })
    observer.observe(rootEl, {
      attributes: true,
      attributeFilter: ['data-theme', 'class', 'style'],
    })

    return () => {
      window.removeEventListener('message', handleMessage)
      observer.disconnect()
    }
  }, [bridgeEnabled, item.id, candidate.id, syncBridgeToIframe])

  // 当条目从 pending 转为终态时同步更新微应用只读状态
  useEffect(() => {
    void bridgeReadonly
    if (bridgeEnabled) {
      syncBridgeToIframe()
    }
  }, [bridgeEnabled, bridgeReadonly, syncBridgeToIframe])

  // Markdown 与 Code 总是拉取正文；HTML 原型与 SVG 仅在用户主动切换「源码」时按需拉取
  const needsTextFetch =
    mediaKind === 'markdown' || mediaKind === 'code' || (showSource && canViewSource)

  useEffect(() => {
    if (!needsTextFetch) {
      return
    }
    if (candidate.ref_type === 'inline') {
      setTextContent(candidate.ref)
      setLoadError(null)
      setLoadingText(false)
      return
    }
    if (!assetUrl) {
      return
    }
    let cancelled = false
    setLoadingText(true)
    setLoadError(null)
    fetchAssetText(assetUrl)
      .then((txt) => {
        if (!cancelled) {
          setTextContent(txt)
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setLoadError(err instanceof Error ? err.message : i18nT('prototype.loadTextFailed'))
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
  }, [needsTextFetch, candidate.ref_type, candidate.ref, assetUrl])

  const renderCodeSourcePane = (fillHeight: boolean) => {
    if (loadingText) {
      return (
        <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
          {t('prototype.readingContent')}
        </div>
      )
    }
    if (loadError) {
      return (
        <div className="p-4 text-xs" style={{ color: 'var(--askify-negative)' }}>
          {loadError}
        </div>
      )
    }
    return (
      <Suspense
        fallback={
          <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
            {t('media.loadingHighlight')}
          </div>
        }
      >
        <LazyCodeViewer
          content={textContent || t('prototype.emptyContent')}
          filename={sourceFilename}
          compact={compact}
          fillHeight={fillHeight}
        />
      </Suspense>
    )
  }

  const canvasClass = `canvas-bg-${canvasTone}`

  if (mediaKind === 'code') {
    return (
      <div
        className="flex h-full w-full flex-col overflow-hidden"
        style={{ background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <span
            className="flex min-w-0 items-center gap-1.5 font-medium"
            style={{ color: 'var(--askify-text)' }}
          >
            <FileCode2 className="h-3.5 w-3.5 shrink-0" style={{ color: 'var(--askify-accent)' }} />
            <span className="truncate">{candidate.label}</span>
          </span>
          <span
            className="font-mono-tabular hidden max-w-[220px] truncate text-[0.79rem] sm:inline"
            style={{ color: 'var(--askify-muted)' }}
          >
            {candidate.note || candidate.ref}
          </span>
        </div>
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {renderCodeSourcePane(true)}
        </div>
      </div>
    )
  }

  if (mediaKind === 'image') {
    if (showSource && canViewSource) {
      return (
        <div
          className="flex h-full w-full flex-col overflow-hidden"
          style={{ background: 'var(--askify-surface)' }}
        >
          <div
            className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <span
              className="flex min-w-0 items-center gap-1.5 font-medium"
              style={{ color: 'var(--askify-text)' }}
            >
              <Code2 className="h-3.5 w-3.5 shrink-0" style={{ color: 'var(--askify-accent)' }} />
              <span className="truncate">{candidate.label}</span>
            </span>
            <RenderedSourceToggle showSource={showSource} onChange={setShowSource} />
          </div>
          <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
            {renderCodeSourcePane(true)}
          </div>
        </div>
      )
    }

    const annCount = annotations?.length ?? 0
    return (
      <>
        <div
          className={`group relative flex h-full w-full items-center justify-center overflow-auto ${canvasClass}`}
        >
          {assetUrl ? (
            <>
              <div
                className="relative inline-block max-h-full max-w-full leading-none transition-transform duration-150"
                style={
                  zoom !== 1
                    ? { transform: `scale(${zoom})`, transformOrigin: 'center' }
                    : undefined
                }
              >
                <img
                  src={assetUrl}
                  alt={candidate.label}
                  className="block max-h-full max-w-full object-contain"
                  draggable={false}
                />
                {annCount > 0 && annotations && (
                  <AnnotationOverlayBoxes annotations={annotations} compact={compact} />
                )}
              </div>
              <div className="absolute right-2.5 top-2.5 flex items-center gap-1.5">
                {canViewSource && (
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      setShowSource(true)
                    }}
                    className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs opacity-0 shadow-sm transition-opacity hover:opacity-100 group-hover:opacity-90"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    <Code2 className="h-3.5 w-3.5" />
                    <span>{t('prototype.source')}</span>
                  </button>
                )}
                {onAnnotate && (!readOnlyAnnotations || annCount > 0) && (
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      onAnnotate()
                    }}
                    className={`inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs font-medium shadow-sm transition-opacity ${
                      annCount > 0
                        ? 'opacity-95 hover:opacity-100'
                        : 'opacity-0 hover:opacity-100 group-hover:opacity-90'
                    }`}
                    style={{
                      borderColor: 'var(--askify-accent)',
                      background: 'var(--askify-surface)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    <Pencil className="h-3.5 w-3.5" />
                    {!compact && (
                      <span>
                        {readOnlyAnnotations
                          ? t('imageAnnotator.viewBtnCount', { count: annCount })
                          : annCount > 0
                            ? t('imageAnnotator.annotateBtnCount', { count: annCount })
                            : t('imageAnnotator.annotateBtn')}
                      </span>
                    )}
                    {compact && annCount > 0 && <span>{annCount}</span>}
                  </button>
                )}
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    setLightboxOpen(true)
                  }}
                  aria-label={t('prototype.zoomAria', { label: candidate.label })}
                  title={t('prototype.openLightboxTitle')}
                  className="inline-flex h-7 items-center gap-1 rounded-md border px-2 text-xs opacity-0 shadow-sm transition-opacity hover:opacity-100 group-hover:opacity-90"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  <Maximize2 className="h-3.5 w-3.5" />
                  {!compact && <span>{t('prototype.viewFull')}</span>}
                </button>
              </div>
            </>
          ) : (
            <span className="text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('prototype.invalidImageRef', { ref: candidate.ref })}
            </span>
          )}
        </div>
        {lightboxOpen && assetUrl && (
          <ImageLightboxModal
            url={assetUrl}
            label={candidate.label || candidate.ref}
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

  if (mediaKind === 'markdown') {
    return (
      <div
        className="flex h-full w-full flex-col overflow-hidden"
        style={{ background: 'var(--askify-surface)' }}
      >
        <div
          className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
        >
          <span
            className="flex min-w-0 items-center gap-1.5 font-medium"
            style={{ color: 'var(--askify-text)' }}
          >
            <FileText className="h-3.5 w-3.5 shrink-0" style={{ color: 'var(--askify-accent)' }} />
            <span className="truncate">{candidate.label}</span>
          </span>
          <div className="flex shrink-0 items-center gap-2">
            {canViewSource && (
              <RenderedSourceToggle showSource={showSource} onChange={setShowSource} />
            )}
            <span
              className="font-mono-tabular hidden max-w-[200px] truncate text-[0.79rem] sm:inline"
              style={{ color: 'var(--askify-muted)' }}
            >
              {candidate.ref_type === 'inline'
                ? 'inline markdown'
                : candidate.note || candidate.ref}
            </span>
          </div>
        </div>
        {showSource ? (
          <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
            {renderCodeSourcePane(true)}
          </div>
        ) : (
          <div className="flex-1 overflow-y-auto px-5 py-5 sm:px-8">
            {loadingText ? (
              <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                {t('prototype.readingContent')}
              </p>
            ) : loadError ? (
              <p className="text-xs" style={{ color: 'var(--askify-negative)' }}>
                {loadError}
              </p>
            ) : (
              <MarkdownView
                content={textContent || t('prototype.emptyContent')}
                className="mx-auto max-w-3xl"
              />
            )}
          </div>
        )}
      </div>
    )
  }

  const showHtmlBar = interactive && ((!compact && showViewportBar) || canViewSource)

  return (
    <div className={`flex h-full w-full flex-col overflow-hidden ${canvasClass}`}>
      {showHtmlBar && (
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <div className="inline-flex items-center gap-1">
            {showViewportBar && !compact && !showSource && (
              <ViewportPresetBar viewport={viewport} onChange={setViewport} />
            )}
            {showSource && (
              <span
                className="font-mono-tabular inline-flex items-center gap-1.5 text-[0.79rem]"
                style={{ color: 'var(--askify-muted)' }}
              >
                <Code2 className="h-3.5 w-3.5" style={{ color: 'var(--askify-accent)' }} />
                <span>{sourceFilename}</span>
              </span>
            )}
          </div>
          <div className="flex items-center gap-2.5">
            {canViewSource && (
              <RenderedSourceToggle showSource={showSource} onChange={setShowSource} />
            )}
            {onSaveToArtifacts && !compact && (
              <button
                type="button"
                disabled={savingArtifact}
                onClick={() => {
                  if (savingArtifact) {
                    return
                  }
                  setSavingArtifact(true)
                  void onSaveToArtifacts().finally(() => setSavingArtifact(false))
                }}
                className="font-mono-tabular inline-flex items-center gap-1 rounded border px-2 py-0.5 text-[0.79rem] transition-opacity hover:opacity-85 disabled:opacity-50"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                  color: 'var(--askify-text)',
                }}
              >
                <BookmarkPlus className="h-3 w-3" style={{ color: 'var(--askify-accent)' }} />
                <span>{t('prototype.saveToArtifacts')}</span>
              </button>
            )}
            {showViewportBar && !compact && assetUrl && (
              <a
                href={assetUrl}
                target="_blank"
                rel="noreferrer"
                className="font-mono-tabular inline-flex items-center gap-1 text-[0.79rem] hover:underline"
                style={{ color: 'var(--askify-muted)' }}
              >
                <span>{t('prototype.openNewTab')}</span>
                <ExternalLink className="h-3 w-3" />
              </a>
            )}
          </div>
        </div>
      )}
      {showSource && canViewSource ? (
        <div
          className="flex min-h-0 flex-1 flex-col overflow-hidden"
          style={{ background: 'var(--askify-surface)' }}
        >
          {renderCodeSourcePane(true)}
        </div>
      ) : (
        <div className="flex flex-1 items-stretch justify-center overflow-auto p-0">
          {assetUrl ? (
            <iframe
              ref={iframeRef}
              title={candidate.label}
              src={assetUrl}
              onLoad={bridgeEnabled ? syncBridgeToIframe : undefined}
              sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
              className="h-full border-0 bg-white transition-[width] duration-150"
              style={{
                width: compact ? '100%' : VIEWPORT_WIDTHS[viewport],
                maxWidth: '100%',
                pointerEvents: interactive ? 'auto' : 'none',
              }}
            />
          ) : (
            <div
              className="flex items-center justify-center p-4 text-xs"
              style={{ color: 'var(--askify-muted)' }}
            >
              {t('prototype.invalidWebRef', { ref: candidate.ref })}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
