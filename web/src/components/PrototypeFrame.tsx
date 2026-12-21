import {
  Code2,
  ExternalLink,
  Eye,
  FileText,
  Maximize2,
  Monitor,
  Pencil,
  Smartphone,
  Tablet,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import { fetchAssetText, resolveCandidateUrl } from '../lib/api'
import type { Candidate, CanvasWellTone, ImageAnnotation, Item, ViewportPreset } from '../lib/types'
import { inferCandidateMediaKind } from '../lib/workbench'
import { AnnotationOverlayBoxes } from './ImageAnnotatorModal'
import { ImageLightboxModal } from './ImageLightboxModal'
import { MarkdownView } from './MarkdownView'

interface PrototypeFrameProps {
  item: Item
  candidate: Candidate
  canvasTone?: CanvasWellTone
  compact?: boolean
  showViewportBar?: boolean
  zoom?: number
  annotations?: ImageAnnotation[]
  readOnlyAnnotations?: boolean
  onAnnotate?: () => void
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
  showViewportBar = false,
  zoom = 1,
  annotations,
  readOnlyAnnotations = false,
  onAnnotate,
}: PrototypeFrameProps) {
  const { t } = useTranslation()
  const mediaKind = inferCandidateMediaKind(item, candidate)
  const assetUrl = resolveCandidateUrl(item.id, candidate)
  const [viewport, setViewport] = useState<ViewportPreset>('full')
  const [showRawMarkdown, setShowRawMarkdown] = useState(false)
  const [lightboxOpen, setLightboxOpen] = useState(false)
  const [textContent, setTextContent] = useState<string>(
    candidate.ref_type === 'inline' ? candidate.ref : '',
  )
  const [loadingText, setLoadingText] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)

  useEffect(() => {
    if (mediaKind !== 'markdown') {
      return
    }
    if (candidate.ref_type === 'inline') {
      setTextContent(candidate.ref)
      setLoadError(null)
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
  }, [mediaKind, candidate.ref_type, candidate.ref, assetUrl])

  const canvasClass = `canvas-bg-${canvasTone}`

  if (mediaKind === 'image') {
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
            {!compact && (
              <div
                className="inline-flex items-center rounded border p-0.5 text-[0.79rem]"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <button
                  type="button"
                  onClick={() => setShowRawMarkdown(false)}
                  className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors"
                  style={{
                    background: !showRawMarkdown ? 'var(--askify-accent-soft)' : 'transparent',
                    color: !showRawMarkdown ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: !showRawMarkdown ? 600 : 400,
                  }}
                >
                  <Eye className="h-3 w-3" />
                  <span>{t('prototype.rendered')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setShowRawMarkdown(true)}
                  className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition-colors"
                  style={{
                    background: showRawMarkdown ? 'var(--askify-accent-soft)' : 'transparent',
                    color: showRawMarkdown ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: showRawMarkdown ? 600 : 400,
                  }}
                >
                  <Code2 className="h-3 w-3" />
                  <span>{t('prototype.source')}</span>
                </button>
              </div>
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
        <div className="flex-1 overflow-y-auto px-5 py-5 sm:px-8">
          {loadingText ? (
            <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
              {t('prototype.readingContent')}
            </p>
          ) : loadError ? (
            <p className="text-xs" style={{ color: 'var(--askify-negative)' }}>
              {loadError}
            </p>
          ) : showRawMarkdown ? (
            <pre
              className="font-mono-tabular mx-auto max-w-3xl whitespace-pre-wrap break-words text-[0.89rem] leading-relaxed"
              style={{ color: 'var(--askify-text)' }}
            >
              {textContent || t('prototype.emptyContent')}
            </pre>
          ) : (
            <MarkdownView
              content={textContent || t('prototype.emptyContent')}
              className="mx-auto max-w-3xl"
            />
          )}
        </div>
      </div>
    )
  }

  return (
    <div className={`flex h-full w-full flex-col overflow-hidden ${canvasClass}`}>
      {showViewportBar && !compact && (
        <div
          className="flex items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <div className="inline-flex items-center gap-1">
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
                  onClick={() => setViewport(key)}
                  className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-[0.82rem] transition-colors"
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
          {assetUrl && (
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
      )}
      <div className="flex flex-1 items-stretch justify-center overflow-auto p-0">
        {assetUrl ? (
          <iframe
            title={candidate.label}
            src={assetUrl}
            sandbox="allow-scripts allow-same-origin allow-forms allow-popups"
            className="h-full border-0 bg-white transition-[width] duration-150"
            style={{
              width: compact ? '100%' : VIEWPORT_WIDTHS[viewport],
              maxWidth: '100%',
              pointerEvents: compact ? 'none' : 'auto',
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
    </div>
  )
}
