import { Globe, Play } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { formatBytes } from '../../lib/artifacts'
import {
  type ArtifactThumbSource,
  buildExcerptCacheKey,
  buildVideoPosterSrc,
  extractCodePreviewLines,
  extractFormatBadge,
  extractMarkdownPreview,
  extractTablePreview,
  fetchArtifactTextExcerpt,
  getCachedArtifactExcerpt,
  needsExcerptFetch,
  parseUrlPreviewMeta,
  resolveArtifactThumbMode,
} from '../../lib/artifactThumb'
import { mediaKindBadgeLabel } from '../../lib/ask'
import { renderKindIcon } from './artifactHelpers'

export interface ArtifactThumbnailProps {
  artifact: ArtifactThumbSource
  /** 可选静态封面图覆盖（优先级高于 artifact.thumbnail_url，预留后续服务端/客户端封面生成槽位） */
  thumbnailUrl?: string
  /** 视觉尺寸档位：card 用于产物网格卡片（默认），compact 用于紧凑小预览框 */
  variant?: 'card' | 'compact'
  className?: string
}

function withStableKeys<T>(
  items: readonly T[],
  toBase: (item: T) => string,
): Array<{ key: string; item: T; lineNo: number }> {
  const seen = new Map<string, number>()
  return items.map((item, pos) => {
    const base = toBase(item)
    const count = (seen.get(base) ?? 0) + 1
    seen.set(base, count)
    return { key: `${base}#${count}`, item, lineNo: pos + 1 }
  })
}

/**
 * 通用产物缩略图预览组件（第一档 + 第二档轻量渲染）：
 * - 静态封面 / 图片：使用 object-contain + 对比底纹与细边，避免细长或白底截图居中裁切隐身；
 * - 视频：进入视口后懒加载 metadata 首帧（#t=0.1 避开黑帧）；
 * - Markdown / 代码 / CSV·TSV：纯 DOM 迷你排版/代码块/3×4 表格（内联直接展示，文件型视口懒拉前 4KB + 并发限流 + LRU 缓存）；
 * - URL：纯前端解析域名与路径摘要，零外站请求；
 * - 其他重格式（HTML/PDF/Office/Excel/Audio/3D 等）：图标 + 格式徽标 + 体积 + 最多 2 行描述摘要兜底。
 */
export function ArtifactThumbnail({
  artifact,
  thumbnailUrl,
  variant = 'card',
  className = '',
}: ArtifactThumbnailProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const resolvedMode = useMemo(
    () => resolveArtifactThumbMode(artifact, thumbnailUrl),
    [artifact, thumbnailUrl],
  )
  const needsFetch = useMemo(
    () => needsExcerptFetch(artifact, resolvedMode),
    [artifact, resolvedMode],
  )
  const cacheKey = useMemo(() => buildExcerptCacheKey(artifact), [artifact])
  const needsViewportObserver = needsFetch || resolvedMode === 'video'

  const [inView, setInView] = useState(!needsViewportObserver)
  const [mediaBroken, setMediaBroken] = useState(false)
  const [excerptText, setExcerptText] = useState<string>(() => {
    if (artifact.content && artifact.content.trim() !== '') {
      return artifact.content
    }
    return needsFetch ? (getCachedArtifactExcerpt(cacheKey) ?? '') : ''
  })
  const [excerptLoading, setExcerptLoading] = useState<boolean>(
    () => needsFetch && getCachedArtifactExcerpt(cacheKey) === undefined,
  )

  // 切换产物或原地重推更新 preview_url / updated_at 时重置故障态与摘录缓存状态
  useEffect(() => {
    setMediaBroken(false)
    if (artifact.content && artifact.content.trim() !== '') {
      setExcerptText(artifact.content)
      setExcerptLoading(false)
      return
    }
    if (!needsFetch) {
      setExcerptText('')
      setExcerptLoading(false)
      return
    }
    const cached = getCachedArtifactExcerpt(cacheKey)
    if (cached !== undefined) {
      setExcerptText(cached)
      setExcerptLoading(false)
    } else {
      setExcerptText('')
      setExcerptLoading(true)
    }
  }, [artifact.content, cacheKey, needsFetch])

  // 仅对进入或临近视口的卡片触发视频 metadata 或 4KB 文本摘录拉取
  useEffect(() => {
    if (!needsViewportObserver) {
      setInView(true)
      return
    }
    const el = containerRef.current
    if (!el || typeof IntersectionObserver === 'undefined') {
      setInView(true)
      return
    }
    let active = true
    const observer = new IntersectionObserver(
      (entries) => {
        if (!active) return
        if (entries.some((e) => e.isIntersecting)) {
          setInView(true)
          observer.disconnect()
        }
      },
      { rootMargin: '160px 0px' },
    )
    observer.observe(el)
    return () => {
      active = false
      observer.disconnect()
    }
  }, [needsViewportObserver])

  // 按需拉取前 4KB 文本摘录
  useEffect(() => {
    if (!needsFetch || !inView) {
      return
    }
    const url = artifact.preview_url?.trim()
    if (!url) {
      setExcerptLoading(false)
      return
    }
    const cached = getCachedArtifactExcerpt(cacheKey)
    if (cached !== undefined) {
      setExcerptText(cached)
      setExcerptLoading(false)
      return
    }
    let cancelled = false
    setExcerptLoading(true)
    void fetchArtifactTextExcerpt(url, cacheKey)
      .then((text) => {
        if (!cancelled) {
          setExcerptText(text)
        }
      })
      .finally(() => {
        if (!cancelled) {
          setExcerptLoading(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [artifact.preview_url, cacheKey, inView, needsFetch])

  const formatBadge = useMemo(() => extractFormatBadge(artifact), [artifact])
  const sizeText = formatBytes(artifact.size)
  const isCompact = variant === 'compact'
  const effectiveMode = mediaBroken ? 'fallback' : resolvedMode

  const renderFallback = () => {
    const desc = artifact.description?.trim() || ''
    const subtitle = artifact.filename || mediaKindBadgeLabel(artifact.kind)
    return (
      <div
        className={`flex h-full w-full flex-col justify-center gap-1.5 ${
          isCompact ? 'px-2.5 py-2' : 'px-3.5 py-2.5'
        }`}
        style={{ background: 'var(--askify-raised)' }}
      >
        <div className="flex items-center justify-center gap-2">
          <div
            className={`flex shrink-0 items-center justify-center rounded-lg border ${
              isCompact ? 'h-7 w-7' : 'h-8 w-8'
            }`}
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
              color: 'var(--askify-accent)',
            }}
          >
            {renderKindIcon(artifact.kind, isCompact ? 'h-3.5 w-3.5' : 'h-4 w-4')}
          </div>
          <div className="min-w-0 text-left">
            <div className="flex items-center gap-1.5">
              <span
                className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.65rem] font-semibold tracking-wide"
                style={{
                  background: 'var(--askify-accent-soft)',
                  color: 'var(--askify-accent)',
                }}
              >
                {formatBadge}
              </span>
              {sizeText && (
                <span
                  className="font-mono-tabular truncate text-[0.68rem]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {sizeText}
                </span>
              )}
            </div>
            <div
              className="font-mono-tabular mt-0.5 max-w-[160px] truncate text-[0.69rem]"
              style={{ color: 'var(--askify-muted)' }}
              title={subtitle}
            >
              {subtitle}
            </div>
          </div>
        </div>
        {desc && !isCompact && (
          <p
            className="mx-auto line-clamp-2 max-w-[260px] text-center text-[0.71rem] leading-snug"
            style={{ color: 'var(--askify-muted)' }}
            title={desc}
          >
            {desc}
          </p>
        )}
      </div>
    )
  }

  const renderSkeleton = () => (
    <div
      className="flex h-full w-full flex-col justify-center gap-2 px-4 py-3"
      style={{ background: 'var(--askify-canvas-well)' }}
    >
      <div
        className="h-2.5 w-2/5 animate-pulse rounded"
        style={{ background: 'var(--askify-border)' }}
      />
      <div
        className="h-2 w-full animate-pulse rounded"
        style={{ background: 'var(--askify-border)', opacity: 0.7 }}
      />
      <div
        className="h-2 w-4/5 animate-pulse rounded"
        style={{ background: 'var(--askify-border)', opacity: 0.55 }}
      />
      <div
        className="h-2 w-3/5 animate-pulse rounded"
        style={{ background: 'var(--askify-border)', opacity: 0.4 }}
      />
    </div>
  )

  const renderBody = () => {
    if (effectiveMode === 'cover' || effectiveMode === 'image') {
      const imgSrc =
        effectiveMode === 'cover'
          ? (thumbnailUrl ?? artifact.thumbnail_url ?? '')
          : (artifact.preview_url ?? '')
      if (!imgSrc) {
        return renderFallback()
      }
      return (
        <div
          className={`canvas-bg-checker flex h-full w-full items-center justify-center overflow-hidden ${
            isCompact ? 'p-1' : 'p-2'
          }`}
        >
          <img
            src={imgSrc}
            alt={artifact.title || artifact.filename || artifact.kind}
            loading="lazy"
            onError={() => setMediaBroken(true)}
            className="max-h-full max-w-full rounded-[4px] border object-contain shadow-[0_1px_2px_rgba(0,0,0,0.08)] transition-transform duration-200 group-hover:scale-[1.02]"
            style={{ borderColor: 'var(--askify-border)' }}
          />
        </div>
      )
    }

    if (effectiveMode === 'video') {
      const videoUrl = artifact.preview_url?.trim() ?? ''
      if (!videoUrl) {
        return renderFallback()
      }
      return (
        <div
          className="relative flex h-full w-full items-center justify-center overflow-hidden"
          style={{ background: '#0b0d10' }}
        >
          {inView ? (
            <video
              src={buildVideoPosterSrc(videoUrl)}
              preload="metadata"
              muted
              playsInline
              onError={() => setMediaBroken(true)}
              className="pointer-events-none h-full w-full object-contain"
            />
          ) : (
            renderFallback()
          )}
          <span
            aria-hidden="true"
            className="pointer-events-none absolute bottom-2 right-2 inline-flex h-6 w-6 items-center justify-center rounded-full border shadow-sm"
            style={{
              borderColor: 'rgba(255,255,255,0.22)',
              background: 'rgba(14,16,19,0.72)',
              color: '#eef1f5',
            }}
          >
            <Play className="h-3 w-3 translate-x-[0.5px] fill-current" />
          </span>
        </div>
      )
    }

    if (effectiveMode === 'markdown') {
      if (excerptLoading) {
        return renderSkeleton()
      }
      const preview = extractMarkdownPreview(excerptText, isCompact ? 3 : 4)
      if (!preview.heading && preview.lines.length === 0) {
        return renderFallback()
      }
      return (
        <div
          className="relative h-full w-full overflow-hidden p-2"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <div
            className="relative h-full w-full overflow-hidden rounded-md border px-2.5 py-2 text-left"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            {preview.heading && (
              <div
                className="mb-1 truncate text-[0.73rem] font-semibold leading-snug"
                style={{ color: 'var(--askify-text)' }}
              >
                {preview.heading}
              </div>
            )}
            <div className="space-y-0.5">
              {withStableKeys(preview.lines, (l) => l.slice(0, 24)).map(({ key, item: line }) => (
                <div
                  key={key}
                  className="truncate text-[0.66rem] leading-[1.42]"
                  style={{ color: 'var(--askify-muted)' }}
                >
                  {line}
                </div>
              ))}
            </div>
            <div
              className="pointer-events-none absolute inset-x-0 bottom-0 h-5"
              style={{
                background: 'linear-gradient(to bottom, transparent, var(--askify-surface))',
              }}
            />
          </div>
        </div>
      )
    }

    if (effectiveMode === 'code') {
      if (excerptLoading) {
        return renderSkeleton()
      }
      const lines = extractCodePreviewLines(excerptText, isCompact ? 4 : 6)
      if (lines.length === 0) {
        return renderFallback()
      }
      return (
        <div
          className="relative h-full w-full overflow-hidden p-2"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <div
            className="relative flex h-full w-full flex-col overflow-hidden rounded-md border"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <div
              className="font-mono-tabular flex items-center justify-between gap-2 border-b px-2 py-0.5 text-[0.62rem]"
              style={{
                borderColor: 'var(--askify-rule)',
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              <span className="truncate">{artifact.filename || artifact.title}</span>
              <span className="shrink-0 font-semibold" style={{ color: 'var(--askify-accent)' }}>
                {formatBadge}
              </span>
            </div>
            <div className="font-mono-tabular flex-1 overflow-hidden px-2 py-1 text-left text-[0.64rem] leading-[1.38]">
              {withStableKeys(lines, (l) => l.slice(0, 20)).map(({ key, item: line, lineNo }) => (
                <div key={key} className="flex gap-1.5">
                  <span
                    className="w-3 shrink-0 select-none text-right opacity-45"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {lineNo}
                  </span>
                  <span className="truncate whitespace-pre" style={{ color: 'var(--askify-text)' }}>
                    {line || ' '}
                  </span>
                </div>
              ))}
            </div>
            <div
              className="pointer-events-none absolute inset-x-0 bottom-0 h-4"
              style={{
                background: 'linear-gradient(to bottom, transparent, var(--askify-surface))',
              }}
            />
          </div>
        </div>
      )
    }

    if (effectiveMode === 'table') {
      if (excerptLoading) {
        return renderSkeleton()
      }
      const table = extractTablePreview(excerptText, artifact.filename || artifact.title, 3, 3)
      if (table.headers.length === 0) {
        return renderFallback()
      }
      const keyedHeaders = withStableKeys(table.headers, (h) => h)
      const keyedRows = withStableKeys(table.rows, (r) => r.join('|').slice(0, 32))
      return (
        <div
          className="relative h-full w-full overflow-hidden p-2"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <div
            className="relative h-full w-full overflow-hidden rounded-md border"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <table className="w-full table-fixed border-collapse text-left text-[0.63rem]">
              <thead>
                <tr
                  className="border-b"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-raised)',
                  }}
                >
                  {keyedHeaders.map(({ key, item: h }) => (
                    <th
                      key={key}
                      className="truncate border-r px-1.5 py-1 font-semibold last:border-r-0"
                      style={{
                        borderColor: 'var(--askify-rule)',
                        color: 'var(--askify-text)',
                      }}
                    >
                      {h}
                    </th>
                  ))}
                  {table.truncatedCols > 0 && (
                    <th
                      className="font-mono-tabular w-7 px-1 py-1 text-center font-semibold"
                      style={{ color: 'var(--askify-accent)' }}
                    >
                      +{table.truncatedCols}
                    </th>
                  )}
                </tr>
              </thead>
              <tbody>
                {keyedRows.map(({ key: rowKey, item: row }) => (
                  <tr
                    key={rowKey}
                    className="border-b last:border-b-0"
                    style={{ borderColor: 'var(--askify-rule)' }}
                  >
                    {keyedHeaders.map(({ key: colKey, lineNo }) => (
                      <td
                        key={`${rowKey}:${colKey}`}
                        className="font-mono-tabular truncate border-r px-1.5 py-0.5 last:border-r-0"
                        style={{
                          borderColor: 'var(--askify-rule)',
                          color: 'var(--askify-muted)',
                        }}
                      >
                        {row[lineNo - 1] ?? ''}
                      </td>
                    ))}
                    {table.truncatedCols > 0 && (
                      <td
                        className="px-1 py-0.5 text-center"
                        style={{ color: 'var(--askify-muted)' }}
                      >
                        …
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
            <div
              className="pointer-events-none absolute inset-x-0 bottom-0 h-4"
              style={{
                background: 'linear-gradient(to bottom, transparent, var(--askify-surface))',
              }}
            />
          </div>
        </div>
      )
    }

    if (effectiveMode === 'url') {
      const rawUrl = artifact.preview_url || artifact.ref || ''
      const meta = parseUrlPreviewMeta(rawUrl)
      if (!meta.host) {
        return renderFallback()
      }
      const desc = artifact.description?.trim() || ''
      return (
        <div
          className="flex h-full w-full items-center justify-center p-2.5"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <div
            className="flex h-full w-full flex-col justify-center gap-1 rounded-lg border px-3 py-2 text-left"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-surface)',
            }}
          >
            <div className="flex items-center gap-1.5">
              <Globe className="h-3.5 w-3.5 shrink-0" style={{ color: 'var(--askify-accent)' }} />
              <span
                className="truncate text-[0.74rem] font-semibold"
                style={{ color: 'var(--askify-text)' }}
                title={meta.host}
              >
                {meta.host}
              </span>
              {meta.protocol && (
                <span
                  className="font-mono-tabular ml-auto shrink-0 rounded px-1 py-0.5 text-[0.6rem] font-semibold"
                  style={{
                    background: 'var(--askify-accent-soft)',
                    color: 'var(--askify-accent)',
                  }}
                >
                  {meta.protocol}
                </span>
              )}
            </div>
            {meta.path && (
              <div
                className="font-mono-tabular truncate text-[0.67rem]"
                style={{ color: 'var(--askify-muted)' }}
                title={rawUrl}
              >
                {meta.path}
              </div>
            )}
            {desc && !isCompact && (
              <p
                className="line-clamp-2 text-[0.69rem] leading-snug"
                style={{ color: 'var(--askify-muted)' }}
                title={desc}
              >
                {desc}
              </p>
            )}
          </div>
        </div>
      )
    }

    return renderFallback()
  }

  return (
    <div ref={containerRef} className={`h-full w-full overflow-hidden ${className}`}>
      {renderBody()}
    </div>
  )
}
