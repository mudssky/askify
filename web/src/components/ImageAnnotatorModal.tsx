import { Check, Pencil, Trash2, Undo2, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import {
  ANNOTATION_COLORS,
  clamp01,
  DEFAULT_ANNOTATION_COLOR,
  formatPixelCoords,
  moveAnnotationRect,
  rectFromDragPoints,
  reindexAnnotationsByAsset,
  resizeAnnotationRect,
  toAnnotationPixelRect,
} from '../lib/annotations'
import type { AnnotationRect, ImageAnnotation } from '../lib/types'

interface AnnotationOverlayBoxesProps {
  annotations: readonly ImageAnnotation[]
  compact?: boolean
}

/**
 * Lightweight read-only numbered box overlay rendered over any `<img>` wrapped in a
 * `relative inline-block` container whose dimensions match the rendered image pixels.
 */
export function AnnotationOverlayBoxes({
  annotations,
  compact = false,
}: AnnotationOverlayBoxesProps) {
  if (!annotations || annotations.length === 0) {
    return null
  }
  const indexed = reindexAnnotationsByAsset(annotations)
  return (
    <div className="pointer-events-none absolute inset-0 overflow-hidden">
      {indexed.map((box) => {
        const color = box.color || DEFAULT_ANNOTATION_COLOR
        return (
          <div
            key={box.id ?? `${box.asset_ref}-${box.index}`}
            style={{
              position: 'absolute',
              left: `${box.rect.x * 100}%`,
              top: `${box.rect.y * 100}%`,
              width: `${box.rect.w * 100}%`,
              height: `${box.rect.h * 100}%`,
              border: `${compact ? 1.5 : 2}px solid ${color}`,
              background: `${color}1f`,
              borderRadius: 3,
              boxSizing: 'border-box',
            }}
          >
            <span
              style={{
                position: 'absolute',
                left: compact ? -7 : -9,
                top: compact ? -7 : -9,
                width: compact ? 16 : 20,
                height: compact ? 16 : 20,
                borderRadius: '9999px',
                background: color,
                color: '#ffffff',
                border: '1.5px solid #ffffff',
                fontSize: compact ? 10 : 11,
                fontWeight: 700,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
                lineHeight: 1,
                boxShadow: '0 1px 3px rgba(0,0,0,0.35)',
              }}
            >
              {box.index}
            </span>
          </div>
        )
      })}
    </div>
  )
}

interface ImageAnnotatorModalProps {
  url: string
  label: string
  assetRef: string
  initialAnnotations: ImageAnnotation[]
  attachSynthesized?: boolean
  onAttachSynthesizedChange?: (next: boolean) => void
  readOnly?: boolean
  onSave?: (boxes: ImageAnnotation[], attachSynthesized: boolean) => void
  onClose: () => void
}

interface DragSession {
  mode: 'draw' | 'move' | 'resize'
  pointerId: number
  boxId?: string
  startNormX: number
  startNormY: number
  origRect?: AnnotationRect
  currentRect: AnnotationRect
  boxEl?: HTMLDivElement | null
  moved: boolean
}

type EditableAnnotation = ImageAnnotation & { id: string }

function makeBoxId(): string {
  return `ann-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`
}

function ensureEditableBoxes(list: readonly ImageAnnotation[]): EditableAnnotation[] {
  return reindexAnnotationsByAsset(list).map((b) => ({
    ...b,
    id: b.id || makeBoxId(),
  }))
}

function rectsEqual(a: AnnotationRect, b: AnnotationRect): boolean {
  return (
    Math.abs(a.x - b.x) < 0.0005 &&
    Math.abs(a.y - b.y) < 0.0005 &&
    Math.abs(a.w - b.w) < 0.0005 &&
    Math.abs(a.h - b.h) < 0.0005
  )
}

export function ImageAnnotatorModal({
  url,
  label,
  assetRef,
  initialAnnotations,
  attachSynthesized: attachSynthesizedProp = true,
  onAttachSynthesizedChange,
  readOnly = false,
  onSave,
  onClose,
}: ImageAnnotatorModalProps) {
  const { t } = useTranslation()
  const [boxes, setBoxes] = useState<EditableAnnotation[]>(() =>
    ensureEditableBoxes(initialAnnotations),
  )
  const [selectedId, setSelectedId] = useState<string | null>(() => boxes[0]?.id ?? null)
  const [drawMode, setDrawMode] = useState<boolean>(!readOnly)
  const [activeColor, setActiveColor] = useState<string>(DEFAULT_ANNOTATION_COLOR)
  const [attachSynthesized, setAttachSynthesized] = useState<boolean>(attachSynthesizedProp)
  const [naturalSize, setNaturalSize] = useState<{ w: number; h: number }>({ w: 0, h: 0 })
  const [undoDepth, setUndoDepth] = useState(0)

  const undoStackRef = useRef<EditableAnnotation[][]>([])
  const stageRef = useRef<HTMLDivElement | null>(null)
  const draftBoxRef = useRef<HTMLDivElement | null>(null)
  const boxElMapRef = useRef<Map<string, HTMLDivElement>>(new Map())
  const commentElMapRef = useRef<Map<string, HTMLTextAreaElement>>(new Map())
  const cardElMapRef = useRef<Map<string, HTMLDivElement>>(new Map())
  const dragRef = useRef<DragSession | null>(null)
  const pendingFocusIdRef = useRef<string | null>(null)

  const pushUndoSnapshot = useCallback((snapshot: EditableAnnotation[]) => {
    undoStackRef.current.push(snapshot.map((b) => ({ ...b, rect: { ...b.rect } })))
    if (undoStackRef.current.length > 40) {
      undoStackRef.current.shift()
    }
    setUndoDepth(undoStackRef.current.length)
  }, [])

  const handleUndo = useCallback(() => {
    if (readOnly) {
      return
    }
    const prev = undoStackRef.current.pop()
    setUndoDepth(undoStackRef.current.length)
    if (prev) {
      const normalized = ensureEditableBoxes(prev)
      setBoxes(normalized)
      setSelectedId((cur) =>
        cur && normalized.some((b) => b.id === cur)
          ? cur
          : (normalized[normalized.length - 1]?.id ?? null),
      )
    }
  }, [readOnly])

  const handleDeleteBox = useCallback(
    (id: string) => {
      if (readOnly) {
        return
      }
      setBoxes((prev) => {
        if (!prev.some((b) => b.id === id)) {
          return prev
        }
        pushUndoSnapshot(prev)
        const next = ensureEditableBoxes(prev.filter((b) => b.id !== id))
        setSelectedId((cur) => (cur === id ? (next[next.length - 1]?.id ?? null) : cur))
        return next
      })
    },
    [pushUndoSnapshot, readOnly],
  )

  const handleClearAll = useCallback(() => {
    if (readOnly || boxes.length === 0) {
      return
    }
    pushUndoSnapshot(boxes)
    setBoxes([])
    setSelectedId(null)
  }, [boxes, pushUndoSnapshot, readOnly])

  // Auto-focus newly created box's comment textarea in the right sidebar
  useEffect(() => {
    const focusId = pendingFocusIdRef.current
    if (!focusId) {
      return
    }
    const el = commentElMapRef.current.get(focusId)
    if (el) {
      pendingFocusIdRef.current = null
      el.focus()
      el.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    }
  }, [boxes])

  // Scroll selected sidebar card into view when clicking a box on the canvas
  useEffect(() => {
    if (!selectedId) {
      return
    }
    const card = cardElMapRef.current.get(selectedId)
    if (card) {
      card.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
    }
  }, [selectedId])

  // Keyboard shortcuts: Esc to close, Ctrl/Cmd+Z to undo, Delete/Backspace to remove selected box
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const target = e.target as HTMLElement | null
      const inInput =
        target &&
        (target.tagName === 'TEXTAREA' || target.tagName === 'INPUT' || target.isContentEditable)

      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        if (inInput) {
          target.blur()
          return
        }
        onClose()
        return
      }

      if (readOnly || inInput) {
        return
      }

      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'z' && !e.shiftKey) {
        e.preventDefault()
        e.stopPropagation()
        handleUndo()
        return
      }

      if ((e.key === 'Delete' || e.key === 'Backspace') && selectedId) {
        e.preventDefault()
        e.stopPropagation()
        handleDeleteBox(selectedId)
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [handleDeleteBox, handleUndo, onClose, readOnly, selectedId])

  // Backfill pixel_rect once image natural dimensions load
  const handleImageLoad = (e: React.SyntheticEvent<HTMLImageElement>) => {
    const img = e.currentTarget
    const nw = img.naturalWidth
    const nh = img.naturalHeight
    if (nw > 0 && nh > 0) {
      setNaturalSize({ w: nw, h: nh })
      setBoxes((prev) =>
        prev.map((b) =>
          b.pixel_rect?.image_width
            ? b
            : { ...b, pixel_rect: toAnnotationPixelRect(b.rect, nw, nh) },
        ),
      )
    }
  }

  const getNormPoint = (clientX: number, clientY: number): { x: number; y: number } | null => {
    const stage = stageRef.current
    if (!stage) {
      return null
    }
    const r = stage.getBoundingClientRect()
    if (r.width <= 0 || r.height <= 0) {
      return null
    }
    return {
      x: clamp01((clientX - r.left) / r.width),
      y: clamp01((clientY - r.top) / r.height),
    }
  }

  const handleStagePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 && e.pointerType === 'mouse') {
      return
    }
    const target = e.target as HTMLElement | null
    const resizeId = target?.closest<HTMLElement>('[data-resize-id]')?.dataset.resizeId
    const boxId = target?.closest<HTMLElement>('[data-box-id]')?.dataset.boxId

    if (readOnly) {
      if (boxId) {
        setSelectedId(boxId)
      }
      return
    }

    const pt = getNormPoint(e.clientX, e.clientY)
    if (!pt) {
      return
    }

    const stage = stageRef.current
    if (!stage) {
      return
    }

    if (resizeId) {
      const box = boxes.find((b) => b.id === resizeId)
      if (!box) {
        return
      }
      e.preventDefault()
      e.stopPropagation()
      setSelectedId(resizeId)
      try {
        stage.setPointerCapture(e.pointerId)
      } catch {
        // ignore synthetic events
      }
      dragRef.current = {
        mode: 'resize',
        pointerId: e.pointerId,
        boxId: resizeId,
        startNormX: pt.x,
        startNormY: pt.y,
        origRect: { ...box.rect },
        currentRect: { ...box.rect },
        boxEl: boxElMapRef.current.get(resizeId) ?? null,
        moved: false,
      }
      return
    }

    if (boxId) {
      const box = boxes.find((b) => b.id === boxId)
      if (!box) {
        return
      }
      e.preventDefault()
      e.stopPropagation()
      setSelectedId(boxId)
      try {
        stage.setPointerCapture(e.pointerId)
      } catch {
        // ignore synthetic events
      }
      dragRef.current = {
        mode: 'move',
        pointerId: e.pointerId,
        boxId,
        startNormX: pt.x,
        startNormY: pt.y,
        origRect: { ...box.rect },
        currentRect: { ...box.rect },
        boxEl: boxElMapRef.current.get(boxId) ?? null,
        moved: false,
      }
      return
    }

    if (!drawMode) {
      return
    }

    e.preventDefault()
    try {
      stage.setPointerCapture(e.pointerId)
    } catch {
      // ignore synthetic events
    }
    const initRect: AnnotationRect = { x: pt.x, y: pt.y, w: 0, h: 0 }
    dragRef.current = {
      mode: 'draw',
      pointerId: e.pointerId,
      startNormX: pt.x,
      startNormY: pt.y,
      currentRect: initRect,
      moved: false,
    }
    if (draftBoxRef.current) {
      draftBoxRef.current.style.display = 'block'
      draftBoxRef.current.style.left = `${pt.x * 100}%`
      draftBoxRef.current.style.top = `${pt.y * 100}%`
      draftBoxRef.current.style.width = '0%'
      draftBoxRef.current.style.height = '0%'
      draftBoxRef.current.style.borderColor = activeColor
      draftBoxRef.current.style.background = `${activeColor}22`
    }
  }

  const handleStagePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== e.pointerId) {
      return
    }
    e.preventDefault()
    const pt = getNormPoint(e.clientX, e.clientY)
    if (!pt) {
      return
    }

    if (drag.mode === 'draw') {
      const nextRect = rectFromDragPoints({ x: drag.startNormX, y: drag.startNormY }, pt)
      drag.currentRect = nextRect
      drag.moved = true
      if (draftBoxRef.current) {
        draftBoxRef.current.style.left = `${nextRect.x * 100}%`
        draftBoxRef.current.style.top = `${nextRect.y * 100}%`
        draftBoxRef.current.style.width = `${nextRect.w * 100}%`
        draftBoxRef.current.style.height = `${nextRect.h * 100}%`
      }
      return
    }

    if (!drag.origRect) {
      return
    }
    const dx = pt.x - drag.startNormX
    const dy = pt.y - drag.startNormY
    const nextRect =
      drag.mode === 'move'
        ? moveAnnotationRect(drag.origRect, dx, dy)
        : resizeAnnotationRect(drag.origRect, dx, dy, 0.02)
    drag.currentRect = nextRect
    drag.moved = !rectsEqual(drag.origRect, nextRect)

    if (drag.boxEl) {
      drag.boxEl.style.left = `${nextRect.x * 100}%`
      drag.boxEl.style.top = `${nextRect.y * 100}%`
      drag.boxEl.style.width = `${nextRect.w * 100}%`
      drag.boxEl.style.height = `${nextRect.h * 100}%`
    }
  }

  const finishDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== e.pointerId) {
      return
    }
    dragRef.current = null
    try {
      stageRef.current?.releasePointerCapture(e.pointerId)
    } catch {
      // ignore if already released
    }

    if (draftBoxRef.current) {
      draftBoxRef.current.style.display = 'none'
    }

    if (drag.mode === 'draw') {
      const r = drag.currentRect
      if (r.w < 0.015 || r.h < 0.015) {
        return
      }
      const newId = makeBoxId()
      const newBox: EditableAnnotation = {
        id: newId,
        index: boxes.length + 1,
        asset_ref: assetRef,
        asset_name: label,
        color: activeColor,
        rect: r,
        pixel_rect: toAnnotationPixelRect(r, naturalSize.w, naturalSize.h),
        comment: '',
      }
      pushUndoSnapshot(boxes)
      const next = ensureEditableBoxes([...boxes, newBox])
      pendingFocusIdRef.current = newId
      setBoxes(next)
      setSelectedId(newId)
      return
    }

    if (drag.boxId && drag.moved) {
      const targetId = drag.boxId
      const finalRect = drag.currentRect
      pushUndoSnapshot(boxes)
      setBoxes((prev) =>
        prev.map((b) =>
          b.id === targetId
            ? {
                ...b,
                rect: finalRect,
                pixel_rect: toAnnotationPixelRect(finalRect, naturalSize.w, naturalSize.h),
              }
            : b,
        ),
      )
    }
  }

  const handleCommentChange = (id: string, value: string) => {
    setBoxes((prev) => prev.map((b) => (b.id === id ? { ...b, comment: value } : b)))
  }

  const handleBoxColorChange = (id: string, color: string) => {
    if (readOnly) {
      return
    }
    setBoxes((prev) => prev.map((b) => (b.id === id ? { ...b, color } : b)))
  }

  const handleToggleAttachSynthesized = (checked: boolean) => {
    setAttachSynthesized(checked)
    onAttachSynthesizedChange?.(checked)
  }

  const handleApply = () => {
    const normalized = reindexAnnotationsByAsset(
      boxes.map((b) => ({
        ...b,
        asset_ref: b.asset_ref || assetRef,
        asset_name: b.asset_name || label,
        pixel_rect: b.pixel_rect ?? toAnnotationPixelRect(b.rect, naturalSize.w, naturalSize.h),
      })),
    )
    onSave?.(normalized, attachSynthesized)
    onClose()
  }

  const modal = (
    <div
      data-motion-surface="modal-fullscreen"
      className="fixed inset-0 z-50 flex flex-col"
      style={{ background: 'rgba(12, 16, 22, 0.82)', backdropFilter: 'blur(4px)' }}
      onClick={(e) => {
        if (e.target === e.currentTarget) {
          onClose()
        }
      }}
    >
      {/* Top Toolbar */}
      <div
        className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5"
        style={{
          background: 'var(--askify-surface)',
          borderColor: 'var(--askify-border)',
        }}
      >
        <div className="flex min-w-0 items-center gap-2.5">
          <span
            className="inline-flex items-center gap-1.5 rounded-md px-2 py-0.5 text-xs font-semibold"
            style={{
              background: 'var(--askify-accent-soft)',
              color: 'var(--askify-accent)',
            }}
          >
            <Pencil className="h-3.5 w-3.5" />
            {readOnly ? t('imageAnnotator.readOnlyTitle') : t('imageAnnotator.modalTitle')}
          </span>
          <span
            className="truncate text-sm font-medium"
            style={{ color: 'var(--askify-text)', maxWidth: 280 }}
            title={label}
          >
            {label}
          </span>
          {naturalSize.w > 0 && naturalSize.h > 0 && (
            <span
              className="font-mono-tabular shrink-0 rounded px-1.5 py-0.5 text-[11px]"
              style={{
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              {naturalSize.w} × {naturalSize.h}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {!readOnly && (
            <>
              <button
                type="button"
                onClick={() => setDrawMode((v) => !v)}
                className="inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium transition-colors"
                style={{
                  borderColor: drawMode ? 'var(--askify-accent)' : 'var(--askify-border)',
                  background: drawMode ? 'var(--askify-accent-soft)' : 'var(--askify-control)',
                  color: drawMode ? 'var(--askify-accent)' : 'var(--askify-text)',
                }}
              >
                <Pencil className="h-3.5 w-3.5" />
                <span>
                  {drawMode ? t('imageAnnotator.drawModeOn') : t('imageAnnotator.drawModeOff')}
                </span>
              </button>

              <div
                className="inline-flex items-center gap-1.5 rounded-md border px-2 py-1"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-raised)',
                }}
                title={t('imageAnnotator.colorPickerTitle')}
              >
                {ANNOTATION_COLORS.map((color) => {
                  const active = activeColor === color
                  return (
                    <button
                      key={color}
                      type="button"
                      onClick={() => {
                        setActiveColor(color)
                        if (selectedId) {
                          handleBoxColorChange(selectedId, color)
                        }
                      }}
                      aria-label={color}
                      className="h-4 w-4 rounded-full transition-transform"
                      style={{
                        background: color,
                        transform: active ? 'scale(1.18)' : 'scale(1)',
                        boxShadow: active
                          ? '0 0 0 2px var(--askify-surface), 0 0 0 3.5px var(--askify-accent)'
                          : 'none',
                      }}
                    />
                  )
                })}
              </div>

              <button
                type="button"
                onClick={handleUndo}
                disabled={undoDepth === 0}
                className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors disabled:opacity-40"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-control)',
                  color: 'var(--askify-text)',
                }}
              >
                <Undo2 className="h-3.5 w-3.5" />
                <span>{t('imageAnnotator.undo')}</span>
              </button>

              <button
                type="button"
                onClick={handleClearAll}
                disabled={boxes.length === 0}
                className="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors disabled:opacity-40"
                style={{
                  borderColor: 'var(--askify-border)',
                  background: 'var(--askify-control)',
                  color: 'var(--askify-negative)',
                }}
              >
                <Trash2 className="h-3.5 w-3.5" />
                <span>{t('imageAnnotator.clearAll')}</span>
              </button>
            </>
          )}

          <button
            type="button"
            onClick={onClose}
            aria-label={t('imageAnnotator.close')}
            className="inline-flex h-7 w-7 items-center justify-center rounded-md border transition-colors"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-control)',
              color: 'var(--askify-muted)',
            }}
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Main Split Workspace: Canvas Left + Persistent Sidebar Right (Scheme A) */}
      <div className="flex min-h-0 flex-1 flex-col md:flex-row">
        {/* Left Image Canvas */}
        <div
          className="flex min-h-0 flex-1 items-center justify-center overflow-auto p-5"
          style={{ background: 'var(--askify-canvas-well, #14171d)' }}
        >
          <div
            ref={stageRef}
            onPointerDown={handleStagePointerDown}
            onPointerMove={handleStagePointerMove}
            onPointerUp={finishDrag}
            onPointerCancel={finishDrag}
            className="relative inline-block select-none leading-none shadow-2xl"
            style={{
              touchAction: 'none',
              cursor: readOnly ? 'default' : drawMode ? 'crosshair' : 'default',
            }}
          >
            <img
              src={url}
              alt={label}
              draggable={false}
              onDragStart={(e) => e.preventDefault()}
              onLoad={handleImageLoad}
              className="block max-h-[calc(100vh-148px)] max-w-full select-none rounded-sm"
              style={{ userSelect: 'none', WebkitUserSelect: 'none' }}
            />

            {/* Existing Boxes */}
            {boxes.map((box) => {
              const color = box.color || DEFAULT_ANNOTATION_COLOR
              const active = box.id === selectedId
              return (
                <div
                  key={box.id}
                  ref={(el) => {
                    if (el) {
                      boxElMapRef.current.set(box.id, el)
                    } else {
                      boxElMapRef.current.delete(box.id)
                    }
                  }}
                  data-box-id={box.id}
                  style={{
                    position: 'absolute',
                    left: `${box.rect.x * 100}%`,
                    top: `${box.rect.y * 100}%`,
                    width: `${box.rect.w * 100}%`,
                    height: `${box.rect.h * 100}%`,
                    border: `${active ? 2.5 : 2}px solid ${color}`,
                    background: active ? `${color}28` : `${color}16`,
                    borderRadius: 4,
                    boxSizing: 'border-box',
                    cursor: readOnly ? 'pointer' : 'move',
                    touchAction: 'none',
                    boxShadow: active ? '0 0 0 2px rgba(255,255,255,0.85)' : 'none',
                    zIndex: active ? 20 : 10,
                  }}
                >
                  {/* Numbered Badge */}
                  <span
                    style={{
                      position: 'absolute',
                      left: -11,
                      top: -11,
                      width: 22,
                      height: 22,
                      borderRadius: '9999px',
                      background: color,
                      color: '#ffffff',
                      border: '2px solid #ffffff',
                      fontSize: 12,
                      fontWeight: 700,
                      display: 'flex',
                      alignItems: 'center',
                      justifyContent: 'center',
                      lineHeight: 1,
                      boxShadow: '0 2px 5px rgba(0,0,0,0.35)',
                      pointerEvents: 'none',
                    }}
                  >
                    {box.index}
                  </span>

                  {/* Bottom-Right Resize Handle */}
                  {!readOnly && (
                    <div
                      data-resize-id={box.id}
                      style={{
                        position: 'absolute',
                        right: -7,
                        bottom: -7,
                        width: 15,
                        height: 15,
                        borderRadius: 3,
                        background: '#ffffff',
                        border: `2px solid ${color}`,
                        cursor: 'nwse-resize',
                        touchAction: 'none',
                        boxShadow: '0 1px 3px rgba(0,0,0,0.35)',
                      }}
                    />
                  )}
                </div>
              )
            })}

            {/* Live Drawing Preview Box (direct DOM style mutation for 60fps drag) */}
            <div
              ref={draftBoxRef}
              style={{
                display: 'none',
                position: 'absolute',
                border: `2px dashed ${activeColor}`,
                background: `${activeColor}22`,
                borderRadius: 4,
                pointerEvents: 'none',
                boxSizing: 'border-box',
                zIndex: 30,
              }}
            />
          </div>
        </div>

        {/* Right Persistent Annotation Sidebar */}
        <aside
          className="flex w-full shrink-0 flex-col border-t md:w-[340px] md:border-t-0 md:border-l"
          style={{
            background: 'var(--askify-surface)',
            borderColor: 'var(--askify-border)',
          }}
        >
          <div
            className="flex items-center justify-between border-b px-4 py-2.5"
            style={{ borderColor: 'var(--askify-border)' }}
          >
            <span className="text-xs font-semibold" style={{ color: 'var(--askify-text)' }}>
              {t('imageAnnotator.sidebarTitle')}
            </span>
            <span
              className="font-mono-tabular rounded-full px-2 py-0.5 text-[11px] font-medium"
              style={{
                background: 'var(--askify-raised)',
                color: 'var(--askify-muted)',
              }}
            >
              {t('imageAnnotator.boxCount', { count: boxes.length })}
            </span>
          </div>

          <div className="min-h-0 flex-1 space-y-2.5 overflow-y-auto p-3">
            {boxes.length === 0 ? (
              <div
                className="rounded-lg border border-dashed p-4 text-xs leading-relaxed"
                style={{
                  borderColor: 'var(--askify-border)',
                  color: 'var(--askify-muted)',
                  background: 'var(--askify-raised)',
                }}
              >
                {t('imageAnnotator.emptyHint')}
              </div>
            ) : (
              boxes.map((box) => {
                const color = box.color || DEFAULT_ANNOTATION_COLOR
                const active = box.id === selectedId
                return (
                  <div
                    key={box.id}
                    ref={(el) => {
                      if (el) {
                        cardElMapRef.current.set(box.id, el)
                      } else {
                        cardElMapRef.current.delete(box.id)
                      }
                    }}
                    onClick={() => setSelectedId(box.id)}
                    className="rounded-lg border p-2.5 transition-colors"
                    style={{
                      borderColor: active ? color : 'var(--askify-border)',
                      background: active ? 'var(--askify-raised)' : 'var(--askify-surface)',
                    }}
                  >
                    <div className="mb-1.5 flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span
                          className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[11px] font-bold text-white"
                          style={{ background: color }}
                        >
                          {box.index}
                        </span>
                        <span
                          className="font-mono-tabular truncate text-[11px]"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          {formatPixelCoords(box)}
                        </span>
                      </div>

                      {!readOnly && (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation()
                            handleDeleteBox(box.id)
                          }}
                          title={t('imageAnnotator.deleteBox')}
                          aria-label={t('imageAnnotator.deleteBox')}
                          className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded transition-colors hover:opacity-80"
                          style={{ color: 'var(--askify-muted)' }}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>

                    {readOnly ? (
                      <p
                        className="whitespace-pre-wrap text-xs leading-relaxed"
                        style={{
                          color: box.comment?.trim() ? 'var(--askify-text)' : 'var(--askify-muted)',
                        }}
                      >
                        {box.comment?.trim() || t('imageAnnotator.noComment')}
                      </p>
                    ) : (
                      <textarea
                        ref={(el) => {
                          if (el) {
                            commentElMapRef.current.set(box.id, el)
                          } else {
                            commentElMapRef.current.delete(box.id)
                          }
                        }}
                        rows={2}
                        value={box.comment ?? ''}
                        onFocus={() => setSelectedId(box.id)}
                        onChange={(e) => handleCommentChange(box.id, e.target.value)}
                        placeholder={t('imageAnnotator.commentPlaceholder', { index: box.index })}
                        className="w-full resize-y rounded border px-2 py-1.5 text-xs outline-none transition-colors"
                        style={{
                          borderColor: 'var(--askify-border)',
                          background: 'var(--askify-surface)',
                          color: 'var(--askify-text)',
                        }}
                      />
                    )}
                  </div>
                )
              })
            )}
          </div>

          {/* Sidebar Footer */}
          <div
            className="shrink-0 space-y-2.5 border-t px-4 py-3"
            style={{
              borderColor: 'var(--askify-border)',
              background: 'var(--askify-raised)',
            }}
          >
            {!readOnly && (
              <label
                className="flex cursor-pointer items-start gap-2 text-[11px] leading-snug"
                style={{ color: 'var(--askify-muted)' }}
              >
                <input
                  type="checkbox"
                  checked={attachSynthesized}
                  onChange={(e) => handleToggleAttachSynthesized(e.target.checked)}
                  className="mt-0.5 shrink-0"
                  style={{ accentColor: 'var(--askify-accent)' }}
                />
                <span>{t('imageAnnotator.attachSynthesizedLabel')}</span>
              </label>
            )}

            <div className="flex items-center justify-end gap-2">
              {readOnly ? (
                <button
                  type="button"
                  onClick={onClose}
                  className="inline-flex items-center gap-1 rounded-md border px-3 py-1.5 text-xs font-medium"
                  style={{
                    borderColor: 'var(--askify-border)',
                    background: 'var(--askify-control)',
                    color: 'var(--askify-text)',
                  }}
                >
                  {t('imageAnnotator.close')}
                </button>
              ) : (
                <>
                  <button
                    type="button"
                    onClick={onClose}
                    className="inline-flex items-center gap-1 rounded-md border px-3 py-1.5 text-xs font-medium"
                    style={{
                      borderColor: 'var(--askify-border)',
                      background: 'var(--askify-control)',
                      color: 'var(--askify-text)',
                    }}
                  >
                    {t('imageAnnotator.cancel')}
                  </button>
                  <button
                    type="button"
                    onClick={handleApply}
                    className="inline-flex items-center gap-1.5 rounded-md px-3.5 py-1.5 text-xs font-semibold text-white transition-opacity hover:opacity-95"
                    style={{ background: 'var(--askify-accent)' }}
                  >
                    <Check className="h-3.5 w-3.5" />
                    <span>{t('imageAnnotator.apply')}</span>
                  </button>
                </>
              )}
            </div>
          </div>
        </aside>
      </div>
    </div>
  )

  return createPortal(modal, document.body)
}
