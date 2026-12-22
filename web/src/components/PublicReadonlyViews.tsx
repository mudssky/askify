import {
  CheckCircle2,
  Columns2,
  ExternalLink,
  FileText,
  Layers,
  MessageSquare,
  Monitor,
  SlidersHorizontal,
  Smartphone,
  Tablet,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  PublicDecisionRecap,
  PublicMediaAsset,
  PublicShareArtifact,
  PublicShareCompareBundle,
  PublicShareTask,
  PublicTaskAskNode,
  ShareVoteSummary,
} from '../lib/share'
import { MarkdownView } from './MarkdownView'

type HtmlViewport = 'full' | 1280 | 820 | 390

function formatFileSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return ''
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

/**
 * 公开只读富媒体渲染器（支持 HTML 交互原型多视口、高清图片、Markdown、PDF、音视频、代码/文本与下载）。
 */
export function PublicArtifactMediaRenderer({
  media,
  compact = false,
}: {
  media: PublicMediaAsset
  compact?: boolean
}) {
  const { t } = useTranslation()
  const kind = (media.kind || '').toLowerCase()
  const url = media.url || ''
  const [viewport, setViewport] = useState<HtmlViewport>('full')
  const [fetchedText, setFetchedText] = useState<string>(media.content ?? '')

  const needsTextFetch =
    !media.content &&
    Boolean(url) &&
    (kind === 'markdown' || kind === 'code' || (media.mime || '').startsWith('text/'))

  useEffect(() => {
    if (!needsTextFetch) {
      setFetchedText(media.content ?? '')
      return
    }
    let cancelled = false
    fetch(url, { credentials: 'same-origin' })
      .then((res) => (res.ok ? res.text() : ''))
      .then((txt) => {
        if (!cancelled) setFetchedText(txt)
      })
      .catch(() => {
        if (!cancelled) setFetchedText('')
      })
    return () => {
      cancelled = true
    }
  }, [media.content, needsTextFetch, url])

  if (kind === 'image' && url) {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-canvas-well)' }}
      >
        <div
          className="flex items-center justify-between border-b px-3 py-1.5 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          <span className="truncate font-medium">{media.label || media.asset_id}</span>
          <a
            href={url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex shrink-0 items-center gap-1 hover:underline"
            style={{ color: 'var(--askify-accent)' }}
          >
            <ExternalLink className="h-3 w-3" />
            <span>{t('share.publicOpenPreview')}</span>
          </a>
        </div>
        <div className="flex items-center justify-center p-3">
          <img
            src={url}
            alt={media.label || media.asset_id}
            className={`${compact ? 'max-h-[340px]' : 'max-h-[68vh]'} max-w-full rounded object-contain`}
          />
        </div>
      </div>
    )
  }

  if ((kind === 'html' || kind === 'url') && (url || media.content)) {
    const iframeWidth = viewport === 'full' ? '100%' : `${viewport}px`
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-raised)',
            color: 'var(--askify-muted)',
          }}
        >
          <div className="flex items-center gap-1">
            {(
              [
                ['full', t('share.publicViewportFull'), null],
                [1280, '1280', Monitor],
                [820, '820', Tablet],
                [390, '390', Smartphone],
              ] as const
            ).map(([vp, label, Icon]) => {
              const active = viewport === vp
              return (
                <button
                  key={String(vp)}
                  type="button"
                  onClick={() => setViewport(vp)}
                  className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-[0.72rem] transition-colors"
                  style={{
                    background: active ? 'var(--askify-accent-soft)' : 'transparent',
                    color: active ? 'var(--askify-accent)' : 'var(--askify-muted)',
                    fontWeight: active ? 600 : 400,
                  }}
                >
                  {Icon && <Icon className="h-3 w-3" />}
                  <span>{label}</span>
                </button>
              )
            })}
          </div>
          {url && (
            <a
              href={url}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 hover:underline"
              style={{ color: 'var(--askify-accent)' }}
            >
              <ExternalLink className="h-3 w-3" />
              <span>{t('share.publicOpenPreview')}</span>
            </a>
          )}
        </div>
        <div
          className="flex justify-center overflow-x-auto p-2"
          style={{ background: 'var(--askify-canvas-well)' }}
        >
          <iframe
            src={url || undefined}
            srcDoc={!url ? media.content : undefined}
            title={media.label || media.asset_id}
            sandbox="allow-scripts allow-forms allow-popups allow-same-origin"
            className={`${compact ? 'h-[420px]' : 'h-[72vh] min-h-[480px]'} rounded border-0 shadow-sm`}
            style={{ width: iframeWidth, maxWidth: '100%', background: '#ffffff' }}
          />
        </div>
      </div>
    )
  }

  if (kind === 'markdown' && fetchedText) {
    return (
      <div
        className="rounded-xl border p-4 sm:p-5"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <MarkdownView content={fetchedText} />
      </div>
    )
  }

  if (kind === 'pdf' && url) {
    return (
      <div
        className="overflow-hidden rounded-xl border"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <iframe
          src={url}
          title={media.label || media.asset_id}
          className={`${compact ? 'h-[420px]' : 'h-[72vh] min-h-[480px]'} w-full border-0`}
        />
      </div>
    )
  }

  if (kind === 'video' && url) {
    return (
      <div
        className="overflow-hidden rounded-xl border p-3"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-canvas-well)' }}
      >
        {/* biome-ignore lint/a11y/useMediaCaption: user-shared arbitrary video artifact */}
        <video controls src={url} className="mx-auto max-h-[68vh] max-w-full rounded" />
      </div>
    )
  }

  if (kind === 'audio' && url) {
    return (
      <div
        className="rounded-xl border p-4"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      >
        {/* biome-ignore lint/a11y/useMediaCaption: user-shared arbitrary audio artifact */}
        <audio controls src={url} className="w-full" />
      </div>
    )
  }

  if (fetchedText) {
    return (
      <pre
        className="max-h-[68vh] overflow-auto rounded-xl border p-4 text-xs leading-relaxed whitespace-pre-wrap"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
          color: 'var(--askify-text)',
        }}
      >
        {fetchedText}
      </pre>
    )
  }

  if (url) {
    return (
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        className="inline-flex items-center gap-1.5 rounded-lg border px-3 py-2 text-xs font-medium hover:opacity-85"
        style={{
          borderColor: 'var(--askify-border)',
          background: 'var(--askify-raised)',
          color: 'var(--askify-accent)',
        }}
      >
        <ExternalLink className="h-3.5 w-3.5" />
        <span>{media.label || t('share.publicOpenPreview')}</span>
      </a>
    )
  }
  return null
}

/**
 * 历史 Ask 结案结论 ADR 复盘卡片（脱敏展示最终结论、采纳方案与结论备注）。
 */
export function PublicDecisionRecapCard({ decision }: { decision: PublicDecisionRecap }) {
  const { t } = useTranslation()
  const selectedTags = useMemo(() => {
    if (!decision.answers) return []
    return Object.values(decision.answers).flatMap((ans) => ans.selected ?? [])
  }, [decision.answers])

  return (
    <div
      className="space-y-2 rounded-xl border p-4 text-xs"
      style={{
        borderColor: 'var(--askify-positive)',
        background: 'var(--askify-positive-bg)',
      }}
    >
      <div
        className="flex flex-wrap items-center justify-between gap-2 font-semibold"
        style={{ color: 'var(--askify-positive)' }}
      >
        <span className="inline-flex items-center gap-1.5">
          <CheckCircle2 className="h-4 w-4 shrink-0" />
          <span>{t('share.publicDecisionRecapHeading')}</span>
        </span>
        {decision.decided_at && (
          <span className="font-mono-tabular text-[0.72rem] opacity-85">
            {new Date(decision.decided_at).toLocaleString()}
          </span>
        )}
      </div>

      {(decision.winner_label || decision.winner) && (
        <div className="font-medium" style={{ color: 'var(--askify-text)' }}>
          {t('share.publicDecisionWinner', {
            winner: decision.winner_label || decision.winner,
          })}
        </div>
      )}

      {selectedTags.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {selectedTags.map((tag) => (
            <span
              key={tag}
              className="rounded-full px-2.5 py-0.5 text-[0.72rem] font-semibold"
              style={{ background: 'var(--askify-accent)', color: 'var(--askify-accent-fg)' }}
            >
              {tag}
            </span>
          ))}
        </div>
      )}

      {decision.comment && (
        <p
          className="whitespace-pre-wrap text-sm leading-relaxed"
          style={{ color: 'var(--askify-text)' }}
        >
          {decision.comment}
        </p>
      )}
    </div>
  )
}

/**
 * 单产物只读公开展示视图。
 */
export function PublicArtifactView({ artifact }: { artifact: PublicShareArtifact }) {
  const sizeText = formatFileSize(artifact.size)
  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-xl font-bold leading-snug">{artifact.title}</h1>
          <span
            className="rounded-full px-2 py-0.5 text-[0.7rem] font-semibold uppercase"
            style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
          >
            {artifact.kind}
          </span>
        </div>
        {artifact.description && (
          <p className="whitespace-pre-wrap text-sm" style={{ color: 'var(--askify-muted)' }}>
            {artifact.description}
          </p>
        )}
        <div
          className="flex flex-wrap items-center gap-2 text-xs"
          style={{ color: 'var(--askify-muted)' }}
        >
          {artifact.filename && <span className="font-mono-tabular">{artifact.filename}</span>}
          {sizeText && <span className="font-mono-tabular">{sizeText}</span>}
          {(artifact.tags ?? []).map((tag) => (
            <span
              key={tag}
              className="rounded-full border px-2 py-0.5 text-[0.7rem]"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              #{tag}
            </span>
          ))}
        </div>
      </div>

      <PublicArtifactMediaRenderer media={artifact.media} />
    </div>
  )
}

/**
 * 多方案对比快照公开视图（支持并排对比与两图卷帘滑块对比）。
 */
export function PublicCompareView({ bundle }: { bundle: PublicShareCompareBundle }) {
  const { t } = useTranslation()
  const items = bundle.items ?? []
  const imageItems = useMemo(
    () => items.filter((it) => it.kind.toLowerCase() === 'image' && Boolean(it.media.url)),
    [items],
  )
  const canWipe = imageItems.length >= 2
  const [layout, setLayout] = useState<'side' | 'wipe'>('side')
  const [leftIdx, setLeftIdx] = useState(0)
  const [rightIdx, setRightIdx] = useState(1)
  const [wipePct, setWipePct] = useState(50)

  if (items.length === 0) {
    return (
      <div className="py-8 text-center text-sm" style={{ color: 'var(--askify-muted)' }}>
        {t('share.publicCompareEmpty')}
      </div>
    )
  }

  const leftImg = imageItems[leftIdx] ?? imageItems[0]
  const rightImg = imageItems[rightIdx] ?? imageItems[1] ?? imageItems[0]

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-bold leading-snug">{bundle.title}</h1>
        {canWipe && (
          <div
            className="inline-flex rounded-lg border p-0.5 text-xs"
            style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
          >
            <button
              type="button"
              onClick={() => setLayout('side')}
              className="inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition-colors"
              style={{
                background: layout === 'side' ? 'var(--askify-accent)' : 'transparent',
                color: layout === 'side' ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
              }}
            >
              <Columns2 className="h-3.5 w-3.5" />
              <span>{t('share.publicCompareSideBySide')}</span>
            </button>
            <button
              type="button"
              onClick={() => setLayout('wipe')}
              className="inline-flex items-center gap-1 rounded-md px-2.5 py-1 font-medium transition-colors"
              style={{
                background: layout === 'wipe' ? 'var(--askify-accent)' : 'transparent',
                color: layout === 'wipe' ? 'var(--askify-accent-fg)' : 'var(--askify-muted)',
              }}
            >
              <SlidersHorizontal className="h-3.5 w-3.5" />
              <span>{t('share.publicCompareWipe')}</span>
            </button>
          </div>
        )}
      </div>

      {layout === 'wipe' && canWipe && leftImg && rightImg ? (
        <div className="space-y-3">
          {imageItems.length > 2 && (
            <div className="flex flex-wrap items-center gap-3 text-xs">
              <label className="flex items-center gap-1.5">
                <span style={{ color: 'var(--askify-muted)' }}>{t('share.publicCompareLeft')}</span>
                <select
                  value={leftIdx}
                  onChange={(e) => setLeftIdx(Number(e.target.value))}
                  className="h-7 rounded border px-2 text-xs"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {imageItems.map((img, i) => (
                    <option key={img.id} value={i}>
                      {img.title}
                    </option>
                  ))}
                </select>
              </label>
              <label className="flex items-center gap-1.5">
                <span style={{ color: 'var(--askify-muted)' }}>
                  {t('share.publicCompareRight')}
                </span>
                <select
                  value={rightIdx}
                  onChange={(e) => setRightIdx(Number(e.target.value))}
                  className="h-7 rounded border px-2 text-xs"
                  style={{
                    borderColor: 'var(--askify-control)',
                    background: 'var(--askify-surface)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {imageItems.map((img, i) => (
                    <option key={img.id} value={i}>
                      {img.title}
                    </option>
                  ))}
                </select>
              </label>
            </div>
          )}

          <div
            className="relative overflow-hidden rounded-xl border select-none"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-canvas-well)',
            }}
          >
            <img
              src={rightImg.media.url}
              alt={rightImg.title}
              className="block max-h-[68vh] w-full object-contain"
            />
            <div
              className="pointer-events-none absolute inset-0 overflow-hidden"
              style={{ clipPath: `inset(0 ${100 - wipePct}% 0 0)` }}
            >
              <img
                src={leftImg.media.url}
                alt={leftImg.title}
                className="block h-full w-full object-contain"
              />
            </div>
            <div
              className="pointer-events-none absolute inset-y-0 w-0.5"
              style={{ left: `${wipePct}%`, background: 'var(--askify-accent)' }}
            />
            <div className="pointer-events-none absolute left-3 top-3 rounded-full bg-black/65 px-2.5 py-0.5 text-xs font-medium text-white">
              {leftImg.title}
            </div>
            <div className="pointer-events-none absolute right-3 top-3 rounded-full bg-black/65 px-2.5 py-0.5 text-xs font-medium text-white">
              {rightImg.title}
            </div>
          </div>

          <input
            type="range"
            min={0}
            max={100}
            value={wipePct}
            onChange={(e) => setWipePct(Number(e.target.value))}
            aria-label={t('share.publicCompareWipe')}
            className="w-full accent-[var(--askify-accent)]"
          />
        </div>
      ) : (
        <div
          className={`grid gap-4 ${items.length >= 2 ? 'grid-cols-1 lg:grid-cols-2' : 'grid-cols-1'}`}
        >
          {items.map((art) => (
            <div
              key={art.id}
              className="space-y-2.5 rounded-xl border p-3.5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <div className="flex items-center justify-between gap-2">
                <div className="truncate text-sm font-semibold">{art.title}</div>
                <span
                  className="rounded-full px-2 py-0.5 text-[0.68rem] font-semibold uppercase"
                  style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
                >
                  {art.kind}
                </span>
              </div>
              {art.description && (
                <p className="text-xs" style={{ color: 'var(--askify-muted)' }}>
                  {art.description}
                </p>
              )}
              <PublicArtifactMediaRenderer media={art.media} compact />
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

/**
 * 任务与整章决策流公开视图（展示任务文档、产物版本链与关联 Ask 决策节点）。
 */
export function PublicTaskView({
  task,
  renderBars,
}: {
  task: PublicShareTask
  renderBars: (summary: ShareVoteSummary) => React.ReactNode
}) {
  const { t } = useTranslation()
  const docs = task.docs ?? []
  const artifacts = task.artifacts ?? []
  const asks = task.asks ?? []
  const [activeDocPath, setActiveDocPath] = useState(docs[0]?.path ?? '')

  const currentDoc = docs.find((d) => d.path === activeDocPath) ?? docs[0] ?? null
  const isEmpty = docs.length === 0 && artifacts.length === 0 && asks.length === 0

  return (
    <div className="space-y-6">
      {/* 任务头 */}
      <div className="space-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className="font-mono-tabular rounded-full px-2.5 py-0.5 text-xs font-semibold"
            style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
          >
            {task.status}
          </span>
          {task.priority && (
            <span
              className="rounded-full border px-2 py-0.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
            >
              {task.priority}
            </span>
          )}
          {task.milestone && (
            <span
              className="rounded-full border px-2 py-0.5 text-xs"
              style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
            >
              {task.milestone}
            </span>
          )}
        </div>
        <h1 className="text-xl font-bold leading-snug">{task.title}</h1>
        {task.description && (
          <p className="whitespace-pre-wrap text-sm" style={{ color: 'var(--askify-muted)' }}>
            {task.description}
          </p>
        )}
      </div>

      {isEmpty && (
        <div className="py-6 text-center text-sm" style={{ color: 'var(--askify-muted)' }}>
          {t('share.publicTaskEmpty')}
        </div>
      )}

      {/* 1. 任务文档 */}
      {docs.length > 0 && (
        <section className="space-y-2.5">
          <div className="flex items-center gap-1.5 text-sm font-semibold">
            <FileText className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('share.publicTaskDocsHeading', { count: docs.length })}</span>
          </div>
          {docs.length > 1 && (
            <div className="flex flex-wrap gap-1.5">
              {docs.map((d) => {
                const active = currentDoc?.path === d.path
                return (
                  <button
                    key={d.path}
                    type="button"
                    onClick={() => setActiveDocPath(d.path)}
                    className="rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors"
                    style={{
                      borderColor: active ? 'var(--askify-accent)' : 'var(--askify-border)',
                      background: active ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
                      color: active ? 'var(--askify-accent)' : 'var(--askify-text)',
                    }}
                  >
                    {d.title || d.path}
                  </button>
                )
              })}
            </div>
          )}
          {currentDoc && (
            <div
              className="rounded-xl border p-4 sm:p-5"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
            >
              <MarkdownView content={currentDoc.content} />
            </div>
          )}
        </section>
      )}

      {/* 2. 关联产物版本链 */}
      {artifacts.length > 0 && (
        <section className="space-y-3">
          <div className="flex items-center gap-1.5 text-sm font-semibold">
            <Layers className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('share.publicTaskArtifactsHeading', { count: artifacts.length })}</span>
          </div>
          <div className="space-y-3">
            {artifacts.map((art) => (
              <div
                key={art.id}
                className="space-y-2 rounded-xl border p-3.5"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-sm font-semibold">{art.title}</span>
                  <span
                    className="rounded-full px-2 py-0.5 text-[0.68rem] font-semibold uppercase"
                    style={{
                      background: 'var(--askify-accent-soft)',
                      color: 'var(--askify-accent)',
                    }}
                  >
                    {art.kind}
                  </span>
                </div>
                <PublicArtifactMediaRenderer media={art.media} compact />
              </div>
            ))}
          </div>
        </section>
      )}

      {/* 3. 串联 Ask 决策节点 */}
      {asks.length > 0 && (
        <section className="space-y-3">
          <div className="flex items-center gap-1.5 text-sm font-semibold">
            <MessageSquare className="h-4 w-4" style={{ color: 'var(--askify-accent)' }} />
            <span>{t('share.publicTaskAsksHeading', { count: asks.length })}</span>
          </div>
          <div className="space-y-3">
            {asks.map((node: PublicTaskAskNode) => (
              <div
                key={node.item.id}
                className="space-y-3 rounded-xl border p-4"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="text-sm font-semibold">{node.item.title}</div>
                  {node.item.status && (
                    <span
                      className="rounded-full px-2 py-0.5 text-[0.7rem] font-semibold"
                      style={{
                        background: 'var(--askify-accent-soft)',
                        color: 'var(--askify-accent)',
                      }}
                    >
                      {node.item.status}
                    </span>
                  )}
                </div>
                {node.item.summary && (
                  <p
                    className="whitespace-pre-wrap text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {node.item.summary}
                  </p>
                )}
                {node.item.decision && <PublicDecisionRecapCard decision={node.item.decision} />}
                {node.summary && node.summary.total_votes > 0 && (
                  <div className="pt-1">{renderBars(node.summary)}</div>
                )}
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}
