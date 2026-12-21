import {
  ArrowLeft,
  ArrowRight,
  Check,
  Columns2,
  EyeOff,
  GalleryHorizontal,
  Grid2x2,
  Maximize2,
  Minimize2,
  MoveVertical,
  SlidersHorizontal,
  Star,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { resolveCandidateUrl } from '../lib/api'
import type { Candidate, CanvasWellTone, CompareViewMode, Item } from '../lib/types'
import {
  defaultCompareViewForItem,
  detectStageMode,
  inferCandidateMediaKind,
} from '../lib/workbench'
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
  onSelectWinner: (candidateId: string) => void
  onToggleStar: (candidateId: string) => void
  onToggleEliminate: (candidateId: string) => void
  onCanvasToneChange: (tone: CanvasWellTone) => void
  onToggleImmersive: () => void
}

export function CompareStage({
  item,
  winnerId,
  starredIds,
  eliminatedIds,
  canvasTone,
  immersive,
  embed,
  onSelectWinner,
  onToggleStar,
  onToggleEliminate,
  onCanvasToneChange,
  onToggleImmersive,
}: CompareStageProps) {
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

  const renderCandidateActions = (cand: Candidate, compactButtons = false) => {
    const picked = winnerId === cand.id
    const starred = starredIds.includes(cand.id)
    const dropped = eliminatedIds.includes(cand.id)

    return (
      <div className="flex items-center gap-1">
        <button
          type="button"
          title="标星候选"
          onClick={() => onToggleStar(cand.id)}
          className="inline-flex h-7 items-center gap-1 rounded border px-2 text-xs transition-colors"
          style={{
            borderColor: starred ? 'var(--askify-warning)' : 'var(--askify-border)',
            background: starred ? 'var(--askify-warning-bg)' : 'var(--askify-surface)',
            color: starred ? 'var(--askify-warning)' : 'var(--askify-muted)',
          }}
        >
          <Star className="h-3 w-3" />
          {!compactButtons && <span>{starred ? '已标星' : '标星'}</span>}
        </button>

        <button
          type="button"
          title="排除此方案（变暗保留）"
          onClick={() => onToggleEliminate(cand.id)}
          className="inline-flex h-7 items-center gap-1 rounded border px-2 text-xs transition-colors"
          style={{
            borderColor: dropped ? 'var(--askify-negative)' : 'var(--askify-border)',
            background: dropped ? 'var(--askify-negative-bg)' : 'var(--askify-surface)',
            color: dropped ? 'var(--askify-negative)' : 'var(--askify-muted)',
          }}
        >
          <EyeOff className="h-3 w-3" />
          {!compactButtons && <span>{dropped ? '恢复' : '排除'}</span>}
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
          <span>{picked ? '已选定' : '选它'}</span>
        </button>
      </div>
    )
  }

  const renderCanvasToneButtons = () => (
    <div
      className="inline-flex items-center rounded-md border p-0.5 text-[0.82rem]"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-raised)' }}
      title="独立切换画布背景底色"
    >
      {(
        [
          ['auto', '自动'],
          ['light', '浅底'],
          ['dark', '深底'],
          ['checker', '棋盘'],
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

  return (
    <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* 漫画沉浸全屏浮动胶囊 HUD */}
      {immersive && (
        <div
          className="immersive-hud fixed left-1/2 top-3 z-40 flex -translate-x-1/2 items-center gap-2 rounded-full border px-3 py-1.5 text-xs"
          style={{
            background: 'var(--askify-surface)',
            borderColor: 'var(--askify-control)',
          }}
        >
          <span
            className="max-w-[220px] truncate font-medium"
            style={{ color: 'var(--askify-text)' }}
          >
            {item.title}
          </span>
          {stageMode === 'multi' && (
            <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
              {viewMode === 'flip'
                ? `${flipIndex + 1}/${candidates.length}`
                : `${candidates.length} 项`}
            </span>
          )}
          <button
            type="button"
            onClick={onToggleImmersive}
            className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 font-medium"
            style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
          >
            <Minimize2 className="h-3 w-3" />
            <span>退出沉浸 (Esc)</span>
          </button>
        </div>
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
                  主 Agent 转人工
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
                    ['grid', '网格', Grid2x2, '1'],
                    ['flip', '翻页', ArrowRight, '2'],
                    ['vsnap', '一滚一屏', MoveVertical, '3'],
                    ['hsnap', '横向画廊', GalleryHorizontal, '4'],
                    ['pk', '卷帘 PK', Columns2, '5'],
                  ] as const
                ).map(([modeKey, label, Icon, hotkey]) => {
                  const active = viewMode === modeKey
                  return (
                    <button
                      key={modeKey}
                      type="button"
                      title={`${label}（快捷键 ${hotkey}）`}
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
                  <span>并排</span>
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
                  <span>卷帘</span>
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
                    title="缩小"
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
                    title="放大"
                  >
                    <ZoomIn className="h-3.5 w-3.5" />
                  </button>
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
                {gridCols} 列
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
                title="漫画沉浸全屏模式（快捷键 F）"
              >
                <Maximize2 className="h-3.5 w-3.5" />
                <span>沉浸 (F)</span>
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
              <MarkdownView
                content={item.summary || '该条目未附带候选文件，可直接审阅后提交反馈。'}
              />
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
                      title="点击放大进入漫画翻页模式"
                    >
                      <PrototypeFrame
                        item={item}
                        candidate={cand}
                        canvasTone={canvasTone}
                        compact={true}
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
              aria-label="上一个方案"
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
              aria-label="下一个方案"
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
                    <span style={{ color: 'var(--askify-muted)' }}>左侧方案</span>
                    <SearchableSelect
                      ariaLabel="选择左侧对比方案"
                      value={pkLeft.id}
                      onChange={setPkLeftId}
                      searchPlaceholder="搜索候选方案名称或备注…"
                      emptyText="未找到匹配方案"
                      options={candidates.map((c) => ({
                        value: c.id,
                        label: c.label,
                        description: c.note,
                        keywords: [c.id, c.ref],
                      }))}
                      triggerClassName="h-7 max-w-[220px]"
                      popoverClassName="w-[280px]"
                    />
                    <span style={{ color: 'var(--askify-muted)' }}>VS 右侧</span>
                    <SearchableSelect
                      ariaLabel="选择右侧对比方案"
                      value={pkRight.id}
                      onChange={setPkRightId}
                      searchPlaceholder="搜索候选方案名称或备注…"
                      emptyText="未找到匹配方案"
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
                        并排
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
                        卷帘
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
                  <div className="flex w-full max-w-5xl items-center justify-between text-xs">
                    <button
                      type="button"
                      onClick={() => onSelectWinner(pkLeft.id)}
                      className="rounded-md border px-3 py-1 font-medium"
                      style={{
                        borderColor:
                          winnerId === pkLeft.id ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background:
                          winnerId === pkLeft.id
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-surface)',
                        color:
                          winnerId === pkLeft.id ? 'var(--askify-accent)' : 'var(--askify-text)',
                      }}
                    >
                      选左侧：{pkLeft.label}
                    </button>
                    <span className="font-mono-tabular" style={{ color: 'var(--askify-muted)' }}>
                      卷帘位置 {wipePercent}%
                    </span>
                    <button
                      type="button"
                      onClick={() => onSelectWinner(pkRight.id)}
                      className="rounded-md border px-3 py-1 font-medium"
                      style={{
                        borderColor:
                          winnerId === pkRight.id ? 'var(--askify-accent)' : 'var(--askify-border)',
                        background:
                          winnerId === pkRight.id
                            ? 'var(--askify-accent-soft)'
                            : 'var(--askify-surface)',
                        color:
                          winnerId === pkRight.id ? 'var(--askify-accent)' : 'var(--askify-text)',
                      }}
                    >
                      选右侧：{pkRight.label}
                    </button>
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
                          <button
                            type="button"
                            onClick={() => onSelectWinner(cand.id)}
                            className="inline-flex items-center gap-1 rounded px-2 py-0.5 text-xs font-medium"
                            style={{
                              background: picked ? 'var(--askify-accent)' : 'var(--askify-raised)',
                              color: picked ? 'var(--askify-accent-fg)' : 'var(--askify-text)',
                            }}
                          >
                            <Check className="h-3 w-3" />
                            <span>{picked ? '已选定' : '选此项'}</span>
                          </button>
                        </div>
                        <div className="min-h-0 flex-1">
                          <PrototypeFrame
                            item={item}
                            candidate={cand}
                            canvasTone={canvasTone}
                            showViewportBar={false}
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
