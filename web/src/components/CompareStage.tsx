import {
  ArrowLeft,
  ArrowRight,
  Check,
  Columns2,
  EyeOff,
  GalleryHorizontal,
  Grid2x2,
  Maximize2,
  MoveVertical,
  Pencil,
  SlidersHorizontal,
  Star,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { filterAnnotationsForAsset, resolveCandidateAnnotationRef } from '../lib/annotations'
import { resolveCandidateUrl } from '../lib/api'
import type { FullscreenSwitchSlide } from '../lib/fullscreenHud'
import type { InteractiveBridgeSubmission } from '../lib/interactiveBridge'
import type {
  Candidate,
  CanvasWellTone,
  CompareViewMode,
  ImageAnnotation,
  Item,
} from '../lib/types'
import {
  defaultCompareViewForItem,
  detectStageMode,
  inferCandidateMediaKind,
} from '../lib/workbench'
import { FullscreenHud } from './FullscreenHud'
import { MarkdownView } from './MarkdownView'
import { PrototypeFrame } from './PrototypeFrame'
import { SearchableSelect } from './SearchableSelect'
import { SessionContextPanel } from './SessionContextPanel'

interface CompareStageProps {
  item: Item
  winnerId: string
  starredIds: string[]
  eliminatedIds: string[]
  canvasTone: CanvasWellTone
  immersive: boolean
  embed: boolean
  annotations?: ImageAnnotation[]
  readOnlyAnnotations?: boolean
  onAnnotateCandidate?: (candidate: Candidate, imageUrl: string, assetRef: string) => void
  onSelectWinner: (candidateId: string) => void
  onToggleStar: (candidateId: string) => void
  onToggleEliminate: (candidateId: string) => void
  onCanvasToneChange: (tone: CanvasWellTone) => void
  onToggleImmersive: () => void
  onInteractiveSubmit?: (
    submission: InteractiveBridgeSubmission,
    candidate: Candidate,
  ) => Promise<void>
  onSaveCandidateToArtifacts?: (candidate: Candidate) => Promise<void>
}

export function CompareStage({
  item,
  winnerId,
  starredIds,
  eliminatedIds,
  canvasTone,
  immersive,
  embed,
  annotations,
  readOnlyAnnotations = false,
  onAnnotateCandidate,
  onSelectWinner,
  onToggleStar,
  onToggleEliminate,
  onCanvasToneChange,
  onToggleImmersive,
  onInteractiveSubmit,
  onSaveCandidateToArtifacts,
}: CompareStageProps) {
  const { t } = useTranslation()
  const candidates = item.candidates ?? []
  const stageMode = detectStageMode(item)

  const [viewMode, setViewMode] = useState<CompareViewMode>(() => defaultCompareViewForItem(item))
  const [flipIndex, setFlipIndex] = useState(0)
  const [pkLeftId, setPkLeftId] = useState('')
  const [pkRightId, setPkRightId] = useState('')
  const [pkStyle, setPkStyle] = useState<'side' | 'wipe'>('side')
  const [wipePercent, setWipePercent] = useState(50)
  const [gridCols, setGridCols] = useState<2 | 3>(2)
  const [zoom, setZoom] = useState(1)
  const [draggingWipe, setDraggingWipe] = useState(false)
  const wipeRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    setViewMode(defaultCompareViewForItem(item))
    setFlipIndex(0)
    setZoom(1)
    setWipePercent(50)
    setPkLeftId(candidates[0]?.id ?? '')
    setPkRightId(candidates[1]?.id ?? candidates[0]?.id ?? '')
  }, [item.id])

  // 键盘快捷键：← / → 翻页，1-5 切换视图（输入框聚焦时不拦截）
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      if (
        target &&
        (target.tagName === 'INPUT' ||
          target.tagName === 'TEXTAREA' ||
          target.tagName === 'SELECT' ||
          target.isContentEditable)
      ) {
        return
      }
      if (stageMode === 'multi') {
        const keyToView: Record<string, CompareViewMode> = {
          '1': 'grid',
          '2': 'flip',
          '3': 'vsnap',
          '4': 'hsnap',
          '5': 'pk',
        }
        if (keyToView[e.key]) {
          setViewMode(keyToView[e.key])
          return
        }
      }
      if ((viewMode === 'flip' || stageMode === 'pair') && candidates.length > 1) {
        if (e.key === 'ArrowLeft') {
          e.preventDefault()
          setFlipIndex((idx) => (idx - 1 + candidates.length) % candidates.length)
        } else if (e.key === 'ArrowRight') {
          e.preventDefault()
          setFlipIndex((idx) => (idx + 1) % candidates.length)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [stageMode, viewMode, candidates.length])

  const pkLeft = useMemo(
    () => candidates.find((c) => c.id === pkLeftId) ?? candidates[0],
    [candidates, pkLeftId],
  )
  const pkRight = useMemo(
    () => candidates.find((c) => c.id === pkRightId) ?? candidates[1] ?? candidates[0],
    [candidates, pkRightId],
  )

  const canWipeCompare =
    Boolean(pkLeft && pkRight) &&
    inferCandidateMediaKind(item, pkLeft) === 'image' &&
    inferCandidateMediaKind(item, pkRight) === 'image'

  const effectivePkStyle = canWipeCompare ? pkStyle : 'side'

  const updateWipeFromClientX = (clientX: number) => {
    const el = wipeRef.current
    if (!el) {
      return
    }
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0) {
      return
    }
    const pct = Math.max(0, Math.min(100, ((clientX - rect.left) / rect.width) * 100))
    setWipePercent(Math.round(pct))
  }

  const currentFlipCandidate = candidates[flipIndex] ?? candidates[0]

  const getCandidateAnnotations = (cand: Candidate) =>
    filterAnnotationsForAsset(
      annotations,
      resolveCandidateAnnotationRef(cand, resolveCandidateUrl(item.id, cand)),
    )

  const getCandidateAnnotateHandler = (cand: Candidate) => {
    if (!onAnnotateCandidate || inferCandidateMediaKind(item, cand) !== 'image') {
      return undefined
    }
    const url = resolveCandidateUrl(item.id, cand)
    if (!url) {
      return undefined
    }
    const assetRef = resolveCandidateAnnotationRef(cand, url)
    return () => onAnnotateCandidate(cand, url, assetRef)
  }

  const renderAnnotateButton = (cand: Candidate, compactButtons = false) => {
    const handler = getCandidateAnnotateHandler(cand)
    if (!handler) {
      return null
    }
    const count = getCandidateAnnotations(cand).length
    if (readOnlyAnnotations && count === 0) {
      return null
    }
    const btnLabel = readOnlyAnnotations
      ? t('imageAnnotator.viewBtnCount', { count })
      : count > 0
        ? t('imageAnnotator.annotateBtnCount', { count })
        : t('imageAnnotator.annotateBtn')
    return (
      <button
        type="button"
        onClick={handler}
        title={btnLabel}
        aria-label={btnLabel}
        className="inline-flex h-7 items-center gap-1 rounded border px-2 text-xs font-medium transition-colors hover:opacity-90"
        style={{
          borderColor: count > 0 ? 'var(--askify-accent)' : 'var(--askify-border)',
          background: count > 0 ? 'var(--askify-accent-soft)' : 'var(--askify-surface)',
          color: count > 0 ? 'var(--askify-accent)' : 'var(--askify-text)',
        }}
      >
        <Pencil className="h-3 w-3" />
        {!compactButtons ? <span>{btnLabel}</span> : count > 0 && <span>{count}</span>}
      </button>
    )
  }

  const renderCandidateActions = (cand: Candidate, compactButtons = false) => {
    const picked = winnerId === cand.id
    const starred = starredIds.includes(cand.id)
    const dropped = eliminatedIds.includes(cand.id)

    return (
      <div className="flex items-center gap-1">
        {renderAnnotateButton(cand, compactButtons)}
        <button
          type="button"
          title={t('compare.starTitle')}
          onClick={() => onToggleStar(cand.id)}
          className="inline-flex h-7 items-center gap-1 rounded border px-2 text-xs transition-colors"
          style={{
            borderColor: starred ? 'var(--askify-warning)' : 'var(--askify-border)',
            background: starred ? 'var(--askify-warning-bg)' : 'var(--askify-surface)',
            color: starred ? 'var(--askify-warning)' : 'var(--askify-muted)',
          }}
        >
          <Star className="h-3 w-3" />
          {!compactButtons && <span>{starred ? t('compare.starred') : t('compare.star')}</span>}
        </button>

        <button
          type="button"
          title={t('compare.eliminateTitle')}
          onClick={() => onToggleEliminate(cand.id)}
          className="inline-flex h-7 items-center gap-1 rounded border px-2 text-xs transition-colors"
          style={{
            borderColor: dropped ? 'var(--askify-negative)' : 'var(--askify-border)',
            background: dropped ? 'var(--askify-negative-bg)' : 'var(--askify-surface)',
            color: dropped ? 'var(--askify-negative)' : 'var(--askify-muted)',
          }}
        >
          <EyeOff className="h-3 w-3" />
          {!compactButtons && (
            <span>{dropped ? t('compare.restore') : t('compare.eliminate')}</span>
          )}
        </button>

        <button
          type="button"
          onClick={() => onSelectWinner(cand.id)}
          className="inline-flex h-7 items-center gap-1 rounded px-2.5 text-xs font-medium transition-colors"
          style={{
            background: picked ? 'var(--askify-accent)' : 'var(--askify-raised)',
            color: picked ? 'var(--askify-accent-fg)' : 'var(--askify-text)',
            border: `1px solid ${picked ? 'var(--askify-accent)' : 'var(--askify-border)'}`,
          }}
        >
          <Check className="h-3 w-3" />
          <span>{picked ? t('compare.selected') : t('compare.pick')}</span>
        </button>
      </div>
    )
  }

  const renderCanvasToneButtons = () => (
    <div
      className="inline-flex items-center rounded-md border p-0.5 text-[0.82rem]"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      title={t('compare.canvasToneTitle')}
    >
      {(
        [
          ['auto', t('compare.canvasTone.auto')],
          ['light', t('compare.canvasTone.light')],
          ['dark', t('compare.canvasTone.dark')],
          ['checker', t('compare.canvasTone.checker')],
        ] as const
      ).map(([tone, label]) => {
        const active = canvasTone === tone
        return (
          <button
            key={tone}
            type="button"
            onClick={() => onCanvasToneChange(tone)}
            className="rounded px-2 py-0.5 transition-colors"
            style={{
              background: active ? 'var(--askify-surface)' : 'transparent',
              color: active ? 'var(--askify-text)' : 'var(--askify-muted)',
              fontWeight: active ? 600 : 400,
            }}
          >
            {label}
          </button>
        )
      })}
    </div>
  )

  const immersiveSlides = useMemo<FullscreenSwitchSlide[]>(
    () =>
      candidates.map((cand, idx) => ({
        id: cand.id || `cand-${idx}`,
        label: cand.label || cand.id || `#${idx + 1}`,
        badge: starredIds.includes(cand.id) ? '★' : undefined,
        selected: winnerId === cand.id,
      })),
    [candidates, starredIds, winnerId],
  )

  return (
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* 漫画沉浸全屏浮动控制条（复用方案 C 顶部居中自动收起 + 可拖拽吸附 + 候选无缝切换） */}
      {immersive && (
        <FullscreenHud
          title={item.title}
          items={stageMode === 'multi' && immersiveSlides.length > 1 ? immersiveSlides : undefined}
          activeIndex={flipIndex}
          onSelectIndex={(nextIdx) => {
            if (viewMode !== 'flip') {
              setViewMode('flip')
            }
            setFlipIndex(nextIdx)
          }}
          onPickCurrent={
            stageMode === 'multi' && candidates[flipIndex]
              ? () => onSelectWinner(candidates[flipIndex].id)
              : undefined
          }
          currentPicked={Boolean(candidates[flipIndex] && winnerId === candidates[flipIndex].id)}
          onClose={onToggleImmersive}
          closeLabel={t('compare.exitImmersive')}
          enableKeyboardNav={false}
        />
      )}

      {/* 常态画布顶栏：按 N==1 / N==2 / N>=3 动态精简，不堆砌多余控件 */}
      {!immersive && (
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2"
          style={{
            borderColor: 'var(--askify-border)',
            background: 'var(--askify-surface)',
          }}
        >
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <h1
                className="truncate text-[1.07rem] font-semibold"
                style={{ color: 'var(--askify-text)' }}
              >
                {item.title}
              </h1>
              <span
                className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.79rem]"
                style={{ background: 'var(--askify-raised)', color: 'var(--askify-muted)' }}
              >
                {item.id}
              </span>
              {item.project && (
                <span
                  className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.79rem]"
                  style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
                >
                  {item.project}
                </span>
              )}
              {item.escalated && (
                <span
                  className="rounded-full px-2 py-0.5 text-[0.79rem] font-medium"
                  style={{ background: 'var(--askify-warning-bg)', color: 'var(--askify-warning)' }}
                >
                  {t('compare.escalatedBadge')}
                </span>
              )}
            </div>
            {item.summary && !embed && (
              <p className="mt-0.5 truncate text-xs" style={{ color: 'var(--askify-muted)' }}>
                {item.summary}
              </p>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {/* N >= 3 多方案 5 视图切换 */}
            {stageMode === 'multi' && (
              <div
                className="inline-flex items-center rounded-md border p-0.5 text-xs"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                {(
                  [
                    ['grid', t('compare.viewMode.grid'), Grid2x2, '1'],
                    ['flip', t('compare.viewMode.flip'), ArrowRight, '2'],
                    ['vsnap', t('compare.viewMode.vsnap'), MoveVertical, '3'],
                    ['hsnap', t('compare.viewMode.hsnap'), GalleryHorizontal, '4'],
                    ['pk', t('compare.viewMode.pk'), Columns2, '5'],
                  ] as const
                ).map(([modeKey, label, Icon, hotkey]) => {
                  const active = viewMode === modeKey
                  return (
                    <button
                      key={modeKey}
                      type="button"
                      title={t('compare.viewModeTitle', { label, hotkey })}
                      onClick={() => setViewMode(modeKey)}
                      className="inline-flex items-center gap-1 rounded px-2 py-1 transition-colors"
                      style={{
                        background: active ? 'var(--askify-surface)' : 'transparent',
                        color: active ? 'var(--askify-text)' : 'var(--askify-muted)',
                        fontWeight: active ? 600 : 400,
                      }}
                    >
                      <Icon className="h-3.5 w-3.5" />
                      {!embed && <span>{label}</span>}
                      {!embed && (
                        <kbd className="font-mono-tabular hidden text-[0.72rem] opacity-55 md:inline">
                          {hotkey}
                        </kbd>
                      )}
                    </button>
                  )
                })}
              </div>
            )}

            {/* N == 2 双项对照并排 / 卷帘切换 */}
            {stageMode === 'pair' && canWipeCompare && (
              <div
                className="inline-flex items-center rounded-md border p-0.5 text-xs"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
              >
                <button
                  type="button"
                  onClick={() => setPkStyle('side')}
                  className="inline-flex items-center gap-1 rounded px-2 py-1"
                  style={{
                    background:
                      effectivePkStyle === 'side' ? 'var(--askify-surface)' : 'transparent',
                    color:
                      effectivePkStyle === 'side' ? 'var(--askify-text)' : 'var(--askify-muted)',
                    fontWeight: effectivePkStyle === 'side' ? 600 : 400,
                  }}
                >
                  <Columns2 className="h-3.5 w-3.5" />
                  <span>{t('compare.pkSide')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => setPkStyle('wipe')}
                  className="inline-flex items-center gap-1 rounded px-2 py-1"
                  style={{
                    background:
                      effectivePkStyle === 'wipe' ? 'var(--askify-surface)' : 'transparent',
                    color:
                      effectivePkStyle === 'wipe' ? 'var(--askify-text)' : 'var(--askify-muted)',
                    fontWeight: effectivePkStyle === 'wipe' ? 600 : 400,
                  }}
                >
                  <SlidersHorizontal className="h-3.5 w-3.5" />
                  <span>{t('compare.pkWipe')}</span>
                </button>
              </div>
            )}

            {/* 单图缩放控制 */}
            {stageMode === 'single' &&
              candidates[0] &&
              inferCandidateMediaKind(item, candidates[0]) === 'image' && (
                <div className="inline-flex items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setZoom((z) => Math.max(0.5, Number((z - 0.25).toFixed(2))))}
                    className="inline-flex h-7 w-7 items-center justify-center rounded border"
                    style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
                    title={t('compare.zoomOut')}
                  >
                    <ZoomOut className="h-3.5 w-3.5" />
                  </button>
                  <span
                    className="font-mono-tabular min-w-[40px] text-center text-xs"
                    style={{ color: 'var(--askify-muted)' }}
                  >
                    {Math.round(zoom * 100)}%
                  </span>
                  <button
                    type="button"
                    onClick={() => setZoom((z) => Math.min(3, Number((z + 0.25).toFixed(2))))}
                    className="inline-flex h-7 w-7 items-center justify-center rounded border"
                    style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
                    title={t('compare.zoomIn')}
                  >
                    <ZoomIn className="h-3.5 w-3.5" />
                  </button>
                  {renderAnnotateButton(candidates[0], embed)}
                </div>
              )}

            {/* 网格 2/3 列切换 */}
            {stageMode === 'multi' && viewMode === 'grid' && !embed && (
              <button
                type="button"
                onClick={() => setGridCols((c) => (c === 2 ? 3 : 2))}
                className="font-mono-tabular h-7 rounded-md border px-2 text-xs"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-muted)',
                }}
              >
                {t('compare.gridCols', { count: gridCols })}
              </button>
            )}

            {!embed && renderCanvasToneButtons()}

            {!embed && (
              <button
                type="button"
                onClick={onToggleImmersive}
                className="inline-flex h-7 items-center gap-1 rounded-md border px-2.5 text-xs transition-colors"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-surface)',
                  color: 'var(--askify-text)',
                }}
                title={t('compare.immersiveTitle')}
              >
                <Maximize2 className="h-3.5 w-3.5" />
                <span>{t('compare.immersiveBtn')}</span>
              </button>
            )}
          </div>
        </div>
      )}

      {/* 可折叠 Agent 会话上下文（如该条目附带了 session 快照） */}
      {!immersive && item.session && item.session.turns && item.session.turns.length > 0 && (
        <div
          className="border-b px-4 py-2"
          style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
        >
          <SessionContextPanel session={item.session} defaultOpen={false} />
        </div>
      )}

      {/* 主画布内容区 */}
      <div
        className="relative min-h-0 flex-1 overflow-hidden"
        style={{ background: 'var(--askify-canvas-well)' }}
      >
        {/* 1. 无候选物（纯摘要/说明报告） */}
        {candidates.length === 0 && (
          <div className="h-full overflow-y-auto p-6">
            <div
              className="mx-auto max-w-2xl rounded-xl border p-5"
              style={{ background: 'var(--askify-surface)', borderColor: 'var(--askify-border)' }}
            >
              <MarkdownView content={item.summary || t('compare.noCandidatesFallback')} />
            </div>
          </div>
        )}

        {/* 2. 单产物展示（N == 1）：全幅清爽呈现 */}
        {stageMode === 'single' && candidates.length === 1 && (
          <div className="flex h-full flex-col p-3 sm:p-4">
            <div
              className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border"
              style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
            >
              <div className="min-h-0 flex-1">
                <PrototypeFrame
                  item={item}
                  candidate={candidates[0]}
                  canvasTone={canvasTone}
                  showViewportBar={true}
                  zoom={zoom}
                  annotations={getCandidateAnnotations(candidates[0])}
                  readOnlyAnnotations={readOnlyAnnotations}
                  onAnnotate={getCandidateAnnotateHandler(candidates[0])}
                  onBridgeSubmit={
                    onInteractiveSubmit
                      ? (sub) => onInteractiveSubmit(sub, candidates[0])
                      : undefined
                  }
                  onSaveToArtifacts={
                    onSaveCandidateToArtifacts && candidates[0].ref_type === 'blob'
                      ? () => onSaveCandidateToArtifacts(candidates[0])
                      : undefined
                  }
                />
              </div>
              {candidates[0].note && (
                <div
                  className="border-t px-3.5 py-2 text-xs"
                  style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-muted)' }}
                >
                  {candidates[0].note}
                </div>
              )}
            </div>
          </div>
        )}

        {/* 3. 多方案网格海选（N >= 3 且 viewMode == 'grid'） */}
        {stageMode === 'multi' && viewMode === 'grid' && (
          <div className="h-full overflow-y-auto p-4 sm:p-5">
            <div
              className={`mx-auto grid max-w-7xl gap-4 ${
                embed
                  ? 'grid-cols-1 sm:grid-cols-2'
                  : gridCols === 3
                    ? 'grid-cols-1 md:grid-cols-2 xl:grid-cols-3'
                    : 'grid-cols-1 lg:grid-cols-2'
              }`}
            >
              {candidates.map((cand, idx) => {
                const picked = winnerId === cand.id
                const dropped = eliminatedIds.includes(cand.id)
                return (
                  <article
                    key={cand.id}
                    className="flex flex-col overflow-hidden rounded-xl border transition-opacity"
                    style={{
                      background: 'var(--askify-surface)',
                      borderColor: picked ? 'var(--askify-accent)' : 'var(--askify-border)',
                      boxShadow: picked ? 'inset 0 0 0 1px var(--askify-accent)' : 'none',
                      opacity: dropped ? 0.38 : 1,
                    }}
                  >
                    <div
                      role="button"
                      tabIndex={0}
                      onClick={() => {
                        setFlipIndex(idx)
                        setViewMode('flip')
                      }}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          setFlipIndex(idx)
                          setViewMode('flip')
                        }
                      }}
                      className="aspect-[16/10] w-full cursor-pointer overflow-hidden border-b"
                      style={{ borderColor: 'var(--askify-border)' }}
                      title={t('compare.clickToFlipTitle')}
                    >
                      <PrototypeFrame
                        item={item}
                        candidate={cand}
                        canvasTone={canvasTone}
                        compact={true}
                        interactive={false}
                        annotations={getCandidateAnnotations(cand)}
                        readOnlyAnnotations={readOnlyAnnotations}
                        onAnnotate={getCandidateAnnotateHandler(cand)}
                      />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                      <div className="min-w-0">
                        <div className="flex items-center gap-1.5">
                          <span
                            className="font-mono-tabular text-[0.79rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            #{idx + 1}
                          </span>
                          <span
                            className="truncate text-[0.93rem] font-medium"
                            style={{ color: 'var(--askify-text)' }}
                          >
                            {cand.label}
                          </span>
                        </div>
                        {cand.note && (
                          <p
                            className="truncate text-[0.82rem]"
                            style={{ color: 'var(--askify-muted)' }}
                          >
                            {cand.note}
                          </p>
                        )}
                      </div>
                      {renderCandidateActions(cand, embed)}
                    </div>
                  </article>
                )
              })}
            </div>
          </div>
        )}

        {/* 4. 漫画翻页模式（点左右边缘 + 键盘 ←/→） */}
        {stageMode === 'multi' && viewMode === 'flip' && currentFlipCandidate && (
          <div className="relative flex h-full items-center justify-center px-4 py-3 sm:px-14">
            <button
              type="button"
              aria-label={t('compare.prevCandidate')}
              onClick={() =>
                setFlipIndex((idx) => (idx - 1 + candidates.length) % candidates.length)
              }
              className="group absolute bottom-0 left-0 top-0 z-10 flex w-12 items-center justify-start pl-3 opacity-35 transition-opacity hover:opacity-100 sm:w-16"
            >
              <span
                className="flex h-9 w-9 items-center justify-center rounded-full border"
                style={{ background: 'var(--askify-surface)', borderColor: 'var(--askify-border)' }}
              >
                <ArrowLeft className="h-4 w-4" />
              </span>
            </button>

            <div className="flex h-full w-full max-w-6xl flex-col gap-2.5">
              <div
                className="min-h-0 flex-1 overflow-hidden rounded-xl border"
                style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
              >
                <PrototypeFrame
                  item={item}
                  candidate={currentFlipCandidate}
                  canvasTone={canvasTone}
                  showViewportBar={true}
                  annotations={getCandidateAnnotations(currentFlipCandidate)}
                  readOnlyAnnotations={readOnlyAnnotations}
                  onAnnotate={getCandidateAnnotateHandler(currentFlipCandidate)}
                  onBridgeSubmit={
                    onInteractiveSubmit
                      ? (sub) => onInteractiveSubmit(sub, currentFlipCandidate)
                      : undefined
                  }
                />
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2 px-1">
                <div className="flex items-center gap-2 text-xs">
                  <span
                    className="font-mono-tabular rounded px-1.5 py-0.5 font-medium"
                    style={{
                      background: 'var(--askify-surface)',
                      border: '1px solid var(--askify-border)',
                    }}
                  >
                    {flipIndex + 1} / {candidates.length}
                  </span>
                  <strong className="text-[0.96rem]" style={{ color: 'var(--askify-text)' }}>
                    {currentFlipCandidate.label}
                  </strong>
                  {currentFlipCandidate.note && (
                    <span className="hidden sm:inline" style={{ color: 'var(--askify-muted)' }}>
                      · {currentFlipCandidate.note}
                    </span>
                  )}
                </div>
                {renderCandidateActions(currentFlipCandidate)}
              </div>
            </div>

            <button
              type="button"
              aria-label={t('compare.nextCandidate')}
              onClick={() => setFlipIndex((idx) => (idx + 1) % candidates.length)}
              className="group absolute bottom-0 right-0 top-0 z-10 flex w-12 items-center justify-end pr-3 opacity-35 transition-opacity hover:opacity-100 sm:w-16"
            >
              <span
                className="flex h-9 w-9 items-center justify-center rounded-full border"
                style={{ background: 'var(--askify-surface)', borderColor: 'var(--askify-border)' }}
              >
                <ArrowRight className="h-4 w-4" />
              </span>
            </button>
          </div>
        )}

        {/* 5. 竖向一滚一屏（Vertical Snap） */}
        {stageMode === 'multi' && viewMode === 'vsnap' && (
          <div className="snap-y-stage h-full overflow-y-auto px-4 sm:px-8">
            {candidates.map((cand, idx) => (
              <section
                key={cand.id}
                className="snap-y-slide mx-auto flex h-full max-w-6xl flex-col gap-2.5 py-4"
              >
                <div
                  className="min-h-0 flex-1 overflow-hidden rounded-xl border"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <PrototypeFrame
                    item={item}
                    candidate={cand}
                    canvasTone={canvasTone}
                    showViewportBar={true}
                    annotations={getCandidateAnnotations(cand)}
                    readOnlyAnnotations={readOnlyAnnotations}
                    onAnnotate={getCandidateAnnotateHandler(cand)}
                    onBridgeSubmit={
                      onInteractiveSubmit ? (sub) => onInteractiveSubmit(sub, cand) : undefined
                    }
                  />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-xs">
                    <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
                      {idx + 1} / {candidates.length}
                    </span>
                    <strong className="text-sm">{cand.label}</strong>
                  </div>
                  {renderCandidateActions(cand)}
                </div>
              </section>
            ))}
          </div>
        )}

        {/* 6. 横向画廊滚（Horizontal Snap） */}
        {stageMode === 'multi' && viewMode === 'hsnap' && (
          <div className="snap-x-stage flex h-full gap-5 overflow-x-auto overflow-y-hidden px-6 py-4 sm:px-12">
            {candidates.map((cand, idx) => (
              <section
                key={cand.id}
                className="snap-x-slide flex h-full w-[84%] max-w-4xl shrink-0 flex-col gap-2.5"
              >
                <div
                  className="min-h-0 flex-1 overflow-hidden rounded-xl border"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-surface)',
                  }}
                >
                  <PrototypeFrame
                    item={item}
                    candidate={cand}
                    canvasTone={canvasTone}
                    showViewportBar={true}
                    annotations={getCandidateAnnotations(cand)}
                    readOnlyAnnotations={readOnlyAnnotations}
                    onAnnotate={getCandidateAnnotateHandler(cand)}
                    onBridgeSubmit={
                      onInteractiveSubmit ? (sub) => onInteractiveSubmit(sub, cand) : undefined
                    }
                  />
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2 text-xs">
                    <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
                      {idx + 1} / {candidates.length}
                    </span>
                    <strong className="text-sm">{cand.label}</strong>
                  </div>
                  {renderCandidateActions(cand)}
                </div>
              </section>
            ))}
          </div>
        )}

        {/* 7. 双项对照 / 任选两项 PK 与卷帘滑块 */}
        {(stageMode === 'pair' || (stageMode === 'multi' && viewMode === 'pk')) &&
          pkLeft &&
          pkRight && (
            <div className="flex h-full flex-col gap-2.5 p-3 sm:p-4">
              {stageMode === 'multi' && (
                <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex flex-wrap items-center gap-2">
                    <span style={{ color: 'var(--askify-muted)' }}>
                      {t('compare.leftCandidate')}
                    </span>
                    <SearchableSelect
                      ariaLabel={t('compare.selectLeftAria')}
                      value={pkLeft.id}
                      onChange={setPkLeftId}
                      searchPlaceholder={t('compare.searchCandidatePlaceholder')}
                      emptyText={t('compare.noMatchingCandidate')}
                      options={candidates.map((c) => ({
                        value: c.id,
                        label: c.label,
                        description: c.note,
                        keywords: [c.id, c.ref],
                      }))}
                      triggerClassName="h-7 max-w-[220px]"
                      popoverClassName="w-[280px]"
                    />
                    <span style={{ color: 'var(--askify-muted)' }}>{t('compare.vsRight')}</span>
                    <SearchableSelect
                      ariaLabel={t('compare.selectRightAria')}
                      value={pkRight.id}
                      onChange={setPkRightId}
                      searchPlaceholder={t('compare.searchCandidatePlaceholder')}
                      emptyText={t('compare.noMatchingCandidate')}
                      options={candidates.map((c) => ({
                        value: c.id,
                        label: c.label,
                        description: c.note,
                        keywords: [c.id, c.ref],
                      }))}
                      triggerClassName="h-7 max-w-[220px]"
                      popoverClassName="w-[280px]"
                    />
                  </div>

                  {canWipeCompare && (
                    <div
                      className="inline-flex items-center rounded-md border p-0.5"
                      style={{
                        borderColor: 'var(--askify-border)',
                        background: 'var(--askify-raised)',
                      }}
                    >
                      <button
                        type="button"
                        onClick={() => setPkStyle('side')}
                        className="rounded px-2 py-0.5"
                        style={{
                          background:
                            effectivePkStyle === 'side' ? 'var(--askify-surface)' : 'transparent',
                          color:
                            effectivePkStyle === 'side'
                              ? 'var(--askify-text)'
                              : 'var(--askify-muted)',
                        }}
                      >
                        {t('compare.pkSide')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setPkStyle('wipe')}
                        className="rounded px-2 py-0.5"
                        style={{
                          background:
                            effectivePkStyle === 'wipe' ? 'var(--askify-surface)' : 'transparent',
                          color:
                            effectivePkStyle === 'wipe'
                              ? 'var(--askify-text)'
                              : 'var(--askify-muted)',
                        }}
                      >
                        {t('compare.pkWipe')}
                      </button>
                    </div>
                  )}
                </div>
              )}

              {effectivePkStyle === 'wipe' && canWipeCompare ? (
                <div className="flex min-h-0 flex-1 flex-col items-center justify-center gap-2">
                  <div
                    ref={wipeRef}
                    onPointerDown={(e) => {
                      setDraggingWipe(true)
                      e.currentTarget.setPointerCapture(e.pointerId)
                      updateWipeFromClientX(e.clientX)
                    }}
                    onPointerMove={(e) => {
                      if (draggingWipe) {
                        updateWipeFromClientX(e.clientX)
                      }
                    }}
                    onPointerUp={(e) => {
                      setDraggingWipe(false)
                      e.currentTarget.releasePointerCapture(e.pointerId)
                    }}
                    className={`relative min-h-[300px] h-full max-h-[680px] w-full max-w-5xl cursor-ew-resize select-none overflow-hidden rounded-xl border canvas-bg-${canvasTone}`}
                    style={{ borderColor: 'var(--askify-border)' }}
                  >
                    <img
                      src={resolveCandidateUrl(item.id, pkRight)}
                      alt={pkRight.label}
                      className="pointer-events-none absolute inset-0 h-full w-full object-contain"
                      draggable={false}
                    />
                    <div
                      className="pointer-events-none absolute inset-0 overflow-hidden"
                      style={{ clipPath: `inset(0 ${100 - wipePercent}% 0 0)` }}
                    >
                      <img
                        src={resolveCandidateUrl(item.id, pkLeft)}
                        alt={pkLeft.label}
                        className="h-full w-full object-contain"
                        draggable={false}
                      />
                    </div>
                    <div
                      className="pointer-events-none absolute bottom-0 top-0 w-0.5"
                      style={{ left: `${wipePercent}%`, background: 'var(--askify-accent)' }}
                    />
                    <div
                      className="pointer-events-none absolute top-1/2 flex h-7 w-7 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full border-2 border-white text-[0.79rem] font-bold"
                      style={{
                        left: `${wipePercent}%`,
                        background: 'var(--askify-accent)',
                        color: 'var(--askify-accent-fg)',
                      }}
                    >
                      ↔
                    </div>
                    <span
                      className="pointer-events-none absolute left-3 top-3 rounded px-2 py-0.5 text-xs font-medium"
                      style={{
                        background: 'var(--askify-surface)',
                        border: '1px solid var(--askify-border)',
                      }}
                    >
                      {pkLeft.label}
                    </span>
                    <span
                      className="pointer-events-none absolute right-3 top-3 rounded px-2 py-0.5 text-xs font-medium"
                      style={{
                        background: 'var(--askify-surface)',
                        border: '1px solid var(--askify-border)',
                      }}
                    >
                      {pkRight.label}
                    </span>
                  </div>
                  <div className="flex w-full max-w-5xl flex-wrap items-center justify-between gap-2 text-xs">
                    <div className="flex items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => onSelectWinner(pkLeft.id)}
                        className="rounded-md border px-3 py-1 font-medium"
                        style={{
                          borderColor:
                            winnerId === pkLeft.id
                              ? 'var(--askify-accent)'
                              : 'var(--askify-border)',
                          background:
                            winnerId === pkLeft.id
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-surface)',
                          color:
                            winnerId === pkLeft.id ? 'var(--askify-accent)' : 'var(--askify-text)',
                        }}
                      >
                        {t('compare.pickLeft', { label: pkLeft.label })}
                      </button>
                      {renderAnnotateButton(pkLeft, true)}
                    </div>
                    <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
                      {t('compare.wipePosition', { percent: wipePercent })}
                    </span>
                    <div className="flex items-center gap-1.5">
                      {renderAnnotateButton(pkRight, true)}
                      <button
                        type="button"
                        onClick={() => onSelectWinner(pkRight.id)}
                        className="rounded-md border px-3 py-1 font-medium"
                        style={{
                          borderColor:
                            winnerId === pkRight.id
                              ? 'var(--askify-accent)'
                              : 'var(--askify-border)',
                          background:
                            winnerId === pkRight.id
                              ? 'var(--askify-accent-soft)'
                              : 'var(--askify-surface)',
                          color:
                            winnerId === pkRight.id ? 'var(--askify-accent)' : 'var(--askify-text)',
                        }}
                      >
                        {t('compare.pickRight', { label: pkRight.label })}
                      </button>
                    </div>
                  </div>
                </div>
              ) : (
                <div className="grid min-h-0 flex-1 grid-cols-1 gap-3 md:grid-cols-2">
                  {[pkLeft, pkRight].map((cand) => {
                    const picked = winnerId === cand.id
                    return (
                      <div
                        key={cand.id}
                        className="flex min-h-0 flex-col overflow-hidden rounded-xl border"
                        style={{
                          background: 'var(--askify-surface)',
                          borderColor: picked ? 'var(--askify-accent)' : 'var(--askify-border)',
                        }}
                      >
                        <div
                          className="flex items-center justify-between gap-2 border-b px-3 py-2 text-xs"
                          style={{ borderColor: 'var(--askify-border)' }}
                        >
                          <strong className="truncate">{cand.label}</strong>
                          <div className="flex shrink-0 items-center gap-1.5">
                            {renderAnnotateButton(cand, embed)}
                            <button
                              type="button"
                              onClick={() => onSelectWinner(cand.id)}
                              className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium"
                              style={{
                                background: picked
                                  ? 'var(--askify-accent)'
                                  : 'var(--askify-raised)',
                                color: picked ? 'var(--askify-accent-fg)' : 'var(--askify-text)',
                              }}
                            >
                              <Check className="h-3 w-3" />
                              <span>{picked ? t('compare.selected') : t('compare.pickThis')}</span>
                            </button>
                          </div>
                        </div>
                        <div className="min-h-0 flex-1">
                          <PrototypeFrame
                            item={item}
                            candidate={cand}
                            canvasTone={canvasTone}
                            showViewportBar={false}
                            annotations={getCandidateAnnotations(cand)}
                            readOnlyAnnotations={readOnlyAnnotations}
                            onAnnotate={getCandidateAnnotateHandler(cand)}
                            onBridgeSubmit={
                              onInteractiveSubmit
                                ? (sub) => onInteractiveSubmit(sub, cand)
                                : undefined
                            }
                          />
                        </div>
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          )}
      </div>
    </div>
  )
}
