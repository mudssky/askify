import {
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  FlipHorizontal2,
  Maximize2,
  Pencil,
  RotateCcw,
  RotateCw,
  Scan,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react'
import {
  type CSSProperties,
  type PointerEvent as ReactPointerEvent,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../i18n'
import {
  buildImageTransformCss,
  clampOffset,
  computeFitScale,
  computeWheelScale,
  formatScalePercent,
  type ImageTransformState,
  type ImageViewerBackdrop,
  type ImageViewerItem,
  INITIAL_IMAGE_TRANSFORM,
  PIXELATED_SCALE_THRESHOLD,
  type Size2D,
  stepGalleryIndex,
  stepScale,
  toggleDoubleClickZoom,
  zoomAtPoint,
} from '../lib/imageViewer'
import type { ImageAnnotation } from '../lib/types'
import { AnnotationOverlayBoxes } from './ImageAnnotatorModal'

export interface ImageLightboxModalProps {
  /** 单图模式：图片地址（当传入非空 images 时优先使用 images） */
  url?: string
  /** 单图模式：图片标题与默认下载名 */
  label?: string
  /** 多图画廊模式：按顺序展示的图片集合 */
  images?: ImageViewerItem[]
  /** 多图模式初始索引（默认 0） */
  initialIndex?: number
  /** 初始画布底色（默认 'auto'） */
  initialBackdrop?: ImageViewerBackdrop
  /** 可选：当前单图已有的画框批注（缩放平移时随图贴合显示） */
  annotations?: ImageAnnotation[]
  /** 可选：只读历史回看模式 */
  readOnlyAnnotations?: boolean
  /** 可选：点击顶部「画框批注」按钮切入专业标注模态框 */
  onOpenAnnotator?: (currentUrl: string, currentLabel: string) => void
  /** 关闭灯箱回调 */
  onClose: () => void
}

const BACKDROP_IDS: readonly ImageViewerBackdrop[] = ['auto', 'checker', 'dark', 'light']

/**
 * 计算画布底色样式（内置棋盘格梯度，不依赖外部 CSS 类，方便跨项目直接复制复用）。
 */
function getBackdropStyle(backdrop: ImageViewerBackdrop): CSSProperties {
  if (backdrop === 'light') {
    return { backgroundColor: '#f8fafc' }
  }
  if (backdrop === 'dark') {
    return { backgroundColor: '#0b0d10' }
  }
  if (backdrop === 'checker') {
    return {
      backgroundColor: '#1e232a',
      backgroundImage:
        'linear-gradient(45deg, #2b323c 25%, transparent 25%), ' +
        'linear-gradient(-45deg, #2b323c 25%, transparent 25%), ' +
        'linear-gradient(45deg, transparent 75%, #2b323c 75%), ' +
        'linear-gradient(-45deg, transparent 75%, #2b323c 75%)',
      backgroundSize: '16px 16px',
      backgroundPosition: '0 0, 0 8px, 8px -8px, -8px 0',
    }
  }
  return { backgroundColor: 'var(--askify-canvas-well, #0e1014)' }
}

/**
 * 应用内专业图片灯箱预览组件（零业务耦合，可独立复制到任意 React + Tailwind + Lucide 项目）：
 * - 以光标为中心的滚轮缩放 & 触控板双指捏合缩放
 * - 鼠标左键拖拽平移（防拖出视口边界）与双击「适应窗口 ↔ 1:1 原图」智能切换
 * - 放大 / 缩小 / 适应窗口 / 1:1 原始像素 / 左右旋转 90° / 水平翻转 / 300%+ 像素锐化
 * - 画布底色切换（主题 / 透明棋盘格 / 深底 / 浅底）
 * - 多图画廊左右切换、底部缩略图条与循环键盘导航
 * - 一键复制图片到剪贴板、无外跳下载、原始分辨率展示与完整快捷键支持
 */
export function ImageLightboxModal({
  url,
  label,
  images,
  initialIndex = 0,
  initialBackdrop = 'auto',
  annotations,
  readOnlyAnnotations = false,
  onOpenAnnotator,
  onClose,
}: ImageLightboxModalProps) {
  const { t } = useTranslation()
  const gallery = useMemo<ImageViewerItem[]>(() => {
    if (images && images.length > 0) {
      return images
    }
    if (url) {
      return [
        {
          url,
          label: label || i18nT('lightbox.defaultLabel'),
          downloadName: label || 'image',
        },
      ]
    }
    return []
  }, [images, url, label])

  const clampedInitialIndex = useMemo(() => {
    if (gallery.length === 0) {
      return 0
    }
    return Math.max(0, Math.min(gallery.length - 1, initialIndex))
  }, [gallery.length, initialIndex])

  const [activeIndex, setActiveIndex] = useState(clampedInitialIndex)
  const [backdrop, setBackdrop] = useState<ImageViewerBackdrop>(initialBackdrop)
  const [naturalSize, setNaturalSize] = useState<Size2D>({ width: 0, height: 0 })
  const [loadState, setLoadState] = useState<'loading' | 'ready' | 'error'>('loading')
  const [transform, setTransform] = useState<ImageTransformState>(INITIAL_IMAGE_TRANSFORM)
  const [dragging, setDragging] = useState(false)
  const [animateTransform, setAnimateTransform] = useState(false)
  const [copyFeedback, setCopyFeedback] = useState<'idle' | 'copied' | 'failed'>('idle')

  const stageRef = useRef<HTMLDivElement | null>(null)
  const imgRef = useRef<HTMLImageElement | null>(null)
  const transformRef = useRef(transform)
  const naturalSizeRef = useRef(naturalSize)
  const isFitModeRef = useRef(true)
  const draggingRef = useRef(false)
  const didDragMoveRef = useRef(false)
  const dragOriginRef = useRef({ clientX: 0, clientY: 0, x: 0, y: 0 })
  const copyTimerRef = useRef<number | null>(null)

  transformRef.current = transform
  naturalSizeRef.current = naturalSize

  useEffect(() => {
    setActiveIndex(clampedInitialIndex)
  }, [clampedInitialIndex])

  const currentItem = gallery[activeIndex] ?? gallery[0] ?? null
  const currentUrl = currentItem?.url ?? ''
  const currentLabel = currentItem?.label || t('lightbox.defaultLabel')
  const currentDownloadName = currentItem?.downloadName || currentLabel || 'image'
  const hasMultiple = gallery.length > 1

  const getViewportSize = useCallback((): Size2D => {
    const rect = stageRef.current?.getBoundingClientRect()
    if (!rect) {
      return { width: 0, height: 0 }
    }
    return { width: rect.width, height: rect.height }
  }, [])

  const applyFittedView = useCallback(
    (
      nextNatural: Size2D,
      rotation: number = 0,
      flipX: boolean = false,
      flipY: boolean = false,
      smooth: boolean = false,
    ) => {
      const viewport = getViewportSize()
      const fit = computeFitScale(nextNatural, viewport, rotation)
      isFitModeRef.current = true
      setAnimateTransform(smooth)
      setTransform({
        scale: fit,
        x: 0,
        y: 0,
        rotation,
        flipX,
        flipY,
      })
    },
    [getViewportSize],
  )

  // 切换图片时重置状态并检测缓存图片是否已就绪
  useEffect(() => {
    setLoadState('loading')
    setNaturalSize({ width: 0, height: 0 })
    setCopyFeedback('idle')
    isFitModeRef.current = true
    setAnimateTransform(false)
    setTransform(INITIAL_IMAGE_TRANSFORM)

    const imgEl = imgRef.current
    if (imgEl && imgEl.complete && imgEl.naturalWidth > 0 && imgEl.naturalHeight > 0) {
      const nextNatural = { width: imgEl.naturalWidth, height: imgEl.naturalHeight }
      setNaturalSize(nextNatural)
      setLoadState('ready')
      applyFittedView(nextNatural, 0, false, false, false)
    }
  }, [currentUrl, applyFittedView])

  // 窗口/画布尺寸变化时，若当前处于适应窗口态则自动重新适配
  useEffect(() => {
    const stageEl = stageRef.current
    if (!stageEl || typeof ResizeObserver === 'undefined') {
      return
    }
    const observer = new ResizeObserver(() => {
      const nat = naturalSizeRef.current
      if (nat.width <= 0 || nat.height <= 0) {
        return
      }
      const cur = transformRef.current
      if (isFitModeRef.current) {
        applyFittedView(nat, cur.rotation, cur.flipX, cur.flipY, false)
      } else {
        const vp = getViewportSize()
        const clamped = clampOffset(cur.x, cur.y, cur.scale, nat, vp, cur.rotation)
        if (clamped.x !== cur.x || clamped.y !== cur.y) {
          setAnimateTransform(false)
          setTransform((prev) => ({ ...prev, x: clamped.x, y: clamped.y }))
        }
      }
    })
    observer.observe(stageEl)
    return () => observer.disconnect()
  }, [applyFittedView, getViewportSize])

  // 使用原生非 passive wheel 监听，确保可拦截浏览器的 Ctrl+Wheel 页面缩放并实现光标定点缩放
  useEffect(() => {
    const stageEl = stageRef.current
    if (!stageEl) {
      return
    }
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const nat = naturalSizeRef.current
      if (nat.width <= 0 || nat.height <= 0) {
        return
      }
      const rect = stageEl.getBoundingClientRect()
      const cur = transformRef.current
      const nextScale = computeWheelScale(cur.scale, e.deltaY, e.ctrlKey)
      if (nextScale === cur.scale) {
        return
      }
      const zoomed = zoomAtPoint(
        cur,
        nextScale,
        e.clientX,
        e.clientY,
        rect.left + rect.width / 2,
        rect.top + rect.height / 2,
      )
      const clamped = clampOffset(
        zoomed.x,
        zoomed.y,
        zoomed.scale,
        nat,
        { width: rect.width, height: rect.height },
        zoomed.rotation,
      )
      isFitModeRef.current = false
      setAnimateTransform(false)
      setTransform({ ...zoomed, x: clamped.x, y: clamped.y })
    }
    stageEl.addEventListener('wheel', onWheel, { passive: false })
    return () => stageEl.removeEventListener('wheel', onWheel)
  }, [])

  // 卸载时清理剪贴板提示定时器
  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current)
      }
    }
  }, [])

  const handleZoomStep = useCallback(
    (direction: 'in' | 'out') => {
      const nat = naturalSizeRef.current
      const vp = getViewportSize()
      isFitModeRef.current = false
      setAnimateTransform(true)
      setTransform((prev) => {
        const nextScale = stepScale(prev.scale, direction)
        const ratio = prev.scale > 0 ? nextScale / prev.scale : 1
        const nextX = prev.x * ratio
        const nextY = prev.y * ratio
        const clamped = clampOffset(nextX, nextY, nextScale, nat, vp, prev.rotation)
        return { ...prev, scale: nextScale, x: clamped.x, y: clamped.y }
      })
    },
    [getViewportSize],
  )

  const handleFitWindow = useCallback(() => {
    const nat = naturalSizeRef.current
    const cur = transformRef.current
    if (nat.width <= 0 || nat.height <= 0) {
      setAnimateTransform(true)
      setTransform((prev) => ({ ...prev, scale: 1, x: 0, y: 0 }))
      return
    }
    applyFittedView(nat, cur.rotation, cur.flipX, cur.flipY, true)
  }, [applyFittedView])

  const handleActualSize = useCallback(() => {
    const nat = naturalSizeRef.current
    const vp = getViewportSize()
    isFitModeRef.current = false
    setAnimateTransform(true)
    setTransform((prev) => {
      const clamped = clampOffset(0, 0, 1, nat, vp, prev.rotation)
      return { ...prev, scale: 1, x: clamped.x, y: clamped.y }
    })
  }, [getViewportSize])

  const handleRotate = useCallback(
    (deltaDeg: number) => {
      const nat = naturalSizeRef.current
      const vp = getViewportSize()
      setAnimateTransform(true)
      setTransform((prev) => {
        const nextRotation = prev.rotation + deltaDeg
        if (isFitModeRef.current && nat.width > 0 && nat.height > 0) {
          const fit = computeFitScale(nat, vp, nextRotation)
          return { ...prev, rotation: nextRotation, scale: fit, x: 0, y: 0 }
        }
        const clamped = clampOffset(prev.x, prev.y, prev.scale, nat, vp, nextRotation)
        return { ...prev, rotation: nextRotation, x: clamped.x, y: clamped.y }
      })
    },
    [getViewportSize],
  )

  const handleFlipX = useCallback(() => {
    setAnimateTransform(true)
    setTransform((prev) => ({ ...prev, flipX: !prev.flipX }))
  }, [])

  const handleStepImage = useCallback(
    (delta: number) => {
      if (gallery.length <= 1) {
        return
      }
      setActiveIndex((prev) => stepGalleryIndex(prev, delta, gallery.length))
    },
    [gallery.length],
  )

  const handleCopyImage = useCallback(async () => {
    if (!currentUrl) {
      return
    }
    const scheduleReset = (state: 'copied' | 'failed') => {
      setCopyFeedback(state)
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current)
      }
      copyTimerRef.current = window.setTimeout(() => {
        setCopyFeedback('idle')
      }, 1800)
    }

    try {
      if (
        typeof navigator === 'undefined' ||
        !navigator.clipboard?.write ||
        typeof ClipboardItem === 'undefined'
      ) {
        scheduleReset('failed')
        return
      }

      const resp = await fetch(currentUrl)
      if (!resp.ok) {
        throw new Error('fetch failed')
      }
      const rawBlob = await resp.blob()
      let pngBlob: Blob = rawBlob

      if (rawBlob.type !== 'image/png') {
        const imgEl = imgRef.current
        if (!imgEl || imgEl.naturalWidth <= 0 || imgEl.naturalHeight <= 0) {
          throw new Error('image not ready for canvas conversion')
        }
        const canvas = document.createElement('canvas')
        canvas.width = imgEl.naturalWidth
        canvas.height = imgEl.naturalHeight
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          throw new Error('canvas context unavailable')
        }
        ctx.drawImage(imgEl, 0, 0)
        pngBlob = await new Promise<Blob>((resolve, reject) => {
          canvas.toBlob((blob) => {
            if (blob) {
              resolve(blob)
            } else {
              reject(new Error('png encode failed'))
            }
          }, 'image/png')
        })
      }

      await navigator.clipboard.write([new ClipboardItem({ 'image/png': pngBlob })])
      scheduleReset('copied')
    } catch {
      scheduleReset('failed')
    }
  }, [currentUrl])

  // 捕获阶段监听键盘快捷键，避免穿透触发背景页面的 Esc / 方向键行为
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) {
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      } else if (e.key === '+' || e.key === '=') {
        e.preventDefault()
        e.stopPropagation()
        handleZoomStep('in')
      } else if (e.key === '-' || e.key === '_') {
        e.preventDefault()
        e.stopPropagation()
        handleZoomStep('out')
      } else if (e.key === '0') {
        e.preventDefault()
        e.stopPropagation()
        handleFitWindow()
      } else if (e.key === '1') {
        e.preventDefault()
        e.stopPropagation()
        handleActualSize()
      } else if (e.key === 'r') {
        e.preventDefault()
        e.stopPropagation()
        handleRotate(90)
      } else if (e.key === 'R') {
        e.preventDefault()
        e.stopPropagation()
        handleRotate(-90)
      } else if (e.key === 'h' || e.key === 'H') {
        e.preventDefault()
        e.stopPropagation()
        handleFlipX()
      } else if (e.key === 'ArrowLeft' && hasMultiple) {
        e.preventDefault()
        e.stopPropagation()
        handleStepImage(-1)
      } else if (e.key === 'ArrowRight' && hasMultiple) {
        e.preventDefault()
        e.stopPropagation()
        handleStepImage(1)
      }
    }
    window.addEventListener('keydown', onKeyDown, true)
    return () => window.removeEventListener('keydown', onKeyDown, true)
  }, [
    onClose,
    handleZoomStep,
    handleFitWindow,
    handleActualSize,
    handleRotate,
    handleFlipX,
    handleStepImage,
    hasMultiple,
  ])

  const handleImageLoad = (e: React.SyntheticEvent<HTMLImageElement>) => {
    const imgEl = e.currentTarget
    const nextNatural = { width: imgEl.naturalWidth, height: imgEl.naturalHeight }
    setNaturalSize(nextNatural)
    setLoadState('ready')
    applyFittedView(nextNatural, 0, false, false, false)
  }

  const handlePointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 || loadState !== 'ready') {
      return
    }
    if ((e.target as HTMLElement | null)?.closest('button')) {
      return
    }
    draggingRef.current = true
    didDragMoveRef.current = false
    setDragging(true)
    setAnimateTransform(false)
    e.currentTarget.setPointerCapture(e.pointerId)
    dragOriginRef.current = {
      clientX: e.clientX,
      clientY: e.clientY,
      x: transformRef.current.x,
      y: transformRef.current.y,
    }
  }

  const handlePointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!draggingRef.current) {
      return
    }
    const dx = e.clientX - dragOriginRef.current.clientX
    const dy = e.clientY - dragOriginRef.current.clientY
    if (Math.abs(dx) > 4 || Math.abs(dy) > 4) {
      didDragMoveRef.current = true
    }
    const cur = transformRef.current
    const nat = naturalSizeRef.current
    const vp = getViewportSize()
    const clamped = clampOffset(
      dragOriginRef.current.x + dx,
      dragOriginRef.current.y + dy,
      cur.scale,
      nat,
      vp,
      cur.rotation,
    )
    if (clamped.x !== cur.x || clamped.y !== cur.y) {
      isFitModeRef.current = false
      setTransform((prev) => ({ ...prev, x: clamped.x, y: clamped.y }))
    }
  }

  const handlePointerEnd = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (!draggingRef.current) {
      return
    }
    draggingRef.current = false
    setDragging(false)
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId)
    }
  }

  const handleStageClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if (didDragMoveRef.current) {
      didDragMoveRef.current = false
      return
    }
    // 仅点击空白背景时关闭，点击图片本身或按钮不误关
    if (e.target === stageRef.current) {
      onClose()
    }
  }

  const handleDoubleClick = (e: React.MouseEvent<HTMLDivElement>) => {
    if ((e.target as HTMLElement | null)?.closest('button')) {
      return
    }
    const nat = naturalSizeRef.current
    const stageEl = stageRef.current
    if (!stageEl || nat.width <= 0 || nat.height <= 0) {
      return
    }
    const rect = stageEl.getBoundingClientRect()
    const cur = transformRef.current
    const fit = computeFitScale(nat, { width: rect.width, height: rect.height }, cur.rotation)
    const next = toggleDoubleClickZoom(
      cur,
      fit,
      e.clientX,
      e.clientY,
      rect.left + rect.width / 2,
      rect.top + rect.height / 2,
    )
    const clamped = clampOffset(
      next.x,
      next.y,
      next.scale,
      nat,
      { width: rect.width, height: rect.height },
      next.rotation,
    )
    isFitModeRef.current =
      Math.abs(next.scale - fit) <= 0.02 && Math.abs(clamped.x) <= 2 && Math.abs(clamped.y) <= 2
    setAnimateTransform(true)
    setTransform({ ...next, x: clamped.x, y: clamped.y })
  }

  if (!currentItem) {
    return null
  }

  const toolBtnClass =
    'inline-flex h-7 items-center justify-center gap-1 rounded-md border px-2 text-xs transition-opacity hover:opacity-85'
  const toolIconBtnClass =
    'inline-flex h-7 w-7 items-center justify-center rounded-md border transition-opacity hover:opacity-85'
  const toolBtnStyle: CSSProperties = {
    borderColor: 'var(--askify-border, #e3e8ec)',
    background: 'var(--askify-surface, #ffffff)',
    color: 'var(--askify-text, #131518)',
  }

  const modalNode = (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('lightbox.dialogAria', { label: currentLabel })}
      data-motion-surface="modal-fullscreen"
      className="fixed inset-0 z-50 flex flex-col select-none"
      style={{
        background: 'rgba(10, 12, 16, 0.82)',
        backdropFilter: 'blur(4px)',
        color: 'var(--askify-text, #131518)',
      }}
    >
      {/* 顶部工具栏 */}
      <div
        className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b px-3.5 py-2 text-xs sm:px-4"
        style={{
          borderColor: 'var(--askify-border, #e3e8ec)',
          background: 'var(--askify-raised, #f7f9fb)',
          color: 'var(--askify-text, #131518)',
        }}
      >
        {/* 左侧标题 + 计数 + 分辨率 */}
        <div className="flex min-w-0 items-center gap-2">
          <span className="max-w-[36vw] truncate font-medium sm:max-w-[28vw]" title={currentLabel}>
            {currentLabel}
          </span>
          {hasMultiple && (
            <span
              className="shrink-0 rounded border px-1.5 py-0.5 text-[11px] tabular-nums"
              style={{
                borderColor: 'var(--askify-border, #e3e8ec)',
                background: 'var(--askify-surface, #ffffff)',
                color: 'var(--askify-muted, #5a626b)',
                fontFamily: 'var(--askify-font-mono, ui-monospace, monospace)',
              }}
            >
              {activeIndex + 1} / {gallery.length}
            </span>
          )}
          {naturalSize.width > 0 && naturalSize.height > 0 && (
            <span
              className="hidden shrink-0 text-[11px] tabular-nums md:inline"
              style={{
                color: 'var(--askify-muted, #5a626b)',
                fontFamily: 'var(--askify-font-mono, ui-monospace, monospace)',
              }}
            >
              {naturalSize.width} × {naturalSize.height}
            </span>
          )}
        </div>

        {/* 右侧控制分组 */}
        <div className="flex flex-wrap items-center gap-1.5">
          {/* 缩放组 */}
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => handleZoomStep('out')}
              aria-label={t('lightbox.zoomOut')}
              title={t('lightbox.zoomOutKey')}
              className={toolIconBtnClass}
              style={toolBtnStyle}
            >
              <ZoomOut className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={handleFitWindow}
              title={t('lightbox.clickFitKey')}
              className="inline-flex h-7 min-w-[52px] items-center justify-center rounded-md border px-1.5 text-[11px] font-medium tabular-nums transition-opacity hover:opacity-85"
              style={{
                ...toolBtnStyle,
                fontFamily: 'var(--askify-font-mono, ui-monospace, monospace)',
              }}
            >
              {formatScalePercent(transform.scale)}
            </button>
            <button
              type="button"
              onClick={() => handleZoomStep('in')}
              aria-label={t('lightbox.zoomIn')}
              title={t('lightbox.zoomInKey')}
              className={toolIconBtnClass}
              style={toolBtnStyle}
            >
              <ZoomIn className="h-3.5 w-3.5" />
            </button>
          </div>

          {/* 适应窗口 & 1:1 原始像素 */}
          <div className="hidden items-center gap-1 sm:flex">
            <button
              type="button"
              onClick={handleFitWindow}
              title={t('lightbox.fitWindowKey')}
              className={toolBtnClass}
              style={toolBtnStyle}
            >
              <Maximize2 className="h-3.5 w-3.5" />
              <span>{t('lightbox.fit')}</span>
            </button>
            <button
              type="button"
              onClick={handleActualSize}
              title={t('lightbox.actualSizeKey')}
              className={toolBtnClass}
              style={toolBtnStyle}
            >
              <Scan className="h-3.5 w-3.5" />
              <span>1:1</span>
            </button>
          </div>

          {/* 旋转与翻转 */}
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => handleRotate(-90)}
              aria-label={t('lightbox.rotateCcw')}
              title={t('lightbox.rotateCcwKey')}
              className={toolIconBtnClass}
              style={toolBtnStyle}
            >
              <RotateCcw className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={() => handleRotate(90)}
              aria-label={t('lightbox.rotateCw')}
              title={t('lightbox.rotateCwKey')}
              className={toolIconBtnClass}
              style={toolBtnStyle}
            >
              <RotateCw className="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              onClick={handleFlipX}
              aria-label={t('lightbox.flipHorizontal')}
              title={t('lightbox.flipHorizontalKey')}
              className={toolIconBtnClass}
              style={{
                ...toolBtnStyle,
                borderColor: transform.flipX
                  ? 'var(--askify-accent, #1b6c80)'
                  : 'var(--askify-border, #e3e8ec)',
                color: transform.flipX
                  ? 'var(--askify-accent, #1b6c80)'
                  : 'var(--askify-text, #131518)',
              }}
            >
              <FlipHorizontal2 className="h-3.5 w-3.5" />
            </button>
          </div>

          {/* 画布底色切换 */}
          <div
            className="hidden items-center overflow-hidden rounded-md border lg:flex"
            style={{
              borderColor: 'var(--askify-border, #e3e8ec)',
              background: 'var(--askify-surface, #ffffff)',
            }}
          >
            {BACKDROP_IDS.map((id) => {
              const active = backdrop === id
              return (
                <button
                  key={id}
                  type="button"
                  onClick={() => setBackdrop(id)}
                  title={t(`lightbox.backdrop.${id}Title`)}
                  className="h-7 px-2 text-[11px] font-medium transition-colors"
                  style={{
                    background: active
                      ? 'var(--askify-accent-soft, rgba(27, 108, 128, 0.12))'
                      : 'transparent',
                    color: active
                      ? 'var(--askify-accent, #1b6c80)'
                      : 'var(--askify-muted, #5a626b)',
                  }}
                >
                  {t(`lightbox.backdrop.${id}`)}
                </button>
              )
            })}
          </div>

          {/* 画框批注入口 */}
          {onOpenAnnotator && (!readOnlyAnnotations || (annotations?.length ?? 0) > 0) && (
            <button
              type="button"
              onClick={() => {
                onClose()
                onOpenAnnotator(currentUrl, currentLabel)
              }}
              className={toolBtnClass}
              style={{
                borderColor: 'var(--askify-accent, #1b6c80)',
                background: 'var(--askify-accent-soft, rgba(27, 108, 128, 0.12))',
                color: 'var(--askify-accent, #1b6c80)',
                fontWeight: 600,
              }}
            >
              <Pencil className="h-3.5 w-3.5" />
              <span>
                {readOnlyAnnotations
                  ? t('imageAnnotator.viewBtnCount', { count: annotations?.length ?? 0 })
                  : (annotations?.length ?? 0) > 0
                    ? t('imageAnnotator.annotateBtnCount', { count: annotations?.length ?? 0 })
                    : t('imageAnnotator.annotateBtn')}
              </span>
            </button>
          )}

          {/* 复制 & 下载 & 关闭 */}
          <button
            type="button"
            onClick={() => void handleCopyImage()}
            title={t('lightbox.copyImageTitle')}
            className={toolBtnClass}
            style={{
              ...toolBtnStyle,
              color:
                copyFeedback === 'copied'
                  ? 'var(--askify-positive, #1e7b4f)'
                  : copyFeedback === 'failed'
                    ? 'var(--askify-negative, #c4242a)'
                    : 'var(--askify-text, #131518)',
            }}
          >
            {copyFeedback === 'copied' ? (
              <Check className="h-3.5 w-3.5" />
            ) : (
              <Copy className="h-3.5 w-3.5" />
            )}
            <span className="hidden sm:inline">
              {copyFeedback === 'copied'
                ? t('common.copied')
                : copyFeedback === 'failed'
                  ? t('common.copyFailed')
                  : t('common.copy')}
            </span>
          </button>

          <a
            href={currentUrl}
            download={currentDownloadName}
            title={t('lightbox.downloadOriginalTitle')}
            className={toolBtnClass}
            style={toolBtnStyle}
          >
            <Download className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">{t('common.download')}</span>
          </a>

          <button
            type="button"
            onClick={onClose}
            aria-label={t('lightbox.closePreview')}
            title={t('lightbox.closePreviewKey')}
            className={toolIconBtnClass}
            style={{
              borderColor: 'var(--askify-border, #e3e8ec)',
              background: 'var(--askify-surface, #ffffff)',
              color: 'var(--askify-muted, #5a626b)',
            }}
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* 中间交互画布 */}
      <div
        ref={stageRef}
        className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden"
        style={{
          ...getBackdropStyle(backdrop),
          cursor: loadState === 'ready' ? (dragging ? 'grabbing' : 'grab') : 'default',
        }}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
        onClick={handleStageClick}
        onDoubleClick={handleDoubleClick}
      >
        {loadState === 'loading' && (
          <div
            className="pointer-events-none absolute rounded-md border px-3 py-1.5 text-xs"
            style={{
              borderColor: 'var(--askify-border, #e3e8ec)',
              background: 'var(--askify-surface, #ffffff)',
              color: 'var(--askify-muted, #5a626b)',
            }}
          >
            {t('lightbox.loadingImage')}
          </div>
        )}

        {loadState === 'error' ? (
          <div
            className="flex flex-col items-center gap-2 rounded-lg border px-5 py-4 text-xs"
            style={{
              borderColor: 'var(--askify-border, #e3e8ec)',
              background: 'var(--askify-surface, #ffffff)',
              color: 'var(--askify-muted, #5a626b)',
            }}
          >
            <span>{t('lightbox.loadFailed', { label: currentLabel })}</span>
            <a
              href={currentUrl}
              download={currentDownloadName}
              className="underline"
              style={{ color: 'var(--askify-accent, #1b6c80)' }}
            >
              {t('lightbox.tryDownload')}
            </a>
          </div>
        ) : (
          <div
            className="relative inline-block leading-none"
            style={{
              width: naturalSize.width > 0 ? `${naturalSize.width}px` : undefined,
              height: naturalSize.height > 0 ? `${naturalSize.height}px` : undefined,
              maxWidth: 'none',
              maxHeight: 'none',
              opacity: loadState === 'ready' ? 1 : 0,
              transform: buildImageTransformCss(transform),
              transformOrigin: 'center center',
              transition: animateTransform
                ? 'transform 140ms cubic-bezier(0.2, 0.8, 0.2, 1)'
                : 'none',
              willChange: 'transform',
            }}
          >
            <img
              ref={imgRef}
              src={currentUrl}
              alt={currentLabel}
              draggable={false}
              onLoad={handleImageLoad}
              onError={() => setLoadState('error')}
              style={{
                display: 'block',
                width: naturalSize.width > 0 ? `${naturalSize.width}px` : undefined,
                height: naturalSize.height > 0 ? `${naturalSize.height}px` : undefined,
                maxWidth: 'none',
                maxHeight: 'none',
                imageRendering: transform.scale >= PIXELATED_SCALE_THRESHOLD ? 'pixelated' : 'auto',
                pointerEvents: 'none',
              }}
            />
            {loadState === 'ready' &&
              annotations &&
              annotations.length > 0 &&
              (!hasMultiple || currentUrl === url) && (
                <AnnotationOverlayBoxes annotations={annotations} />
              )}
          </div>
        )}

        {/* 多图左右切换浮标 */}
        {hasMultiple && (
          <>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                handleStepImage(-1)
              }}
              aria-label={t('lightbox.prevImage')}
              title={t('lightbox.prevImageKey')}
              className="absolute left-3 top-1/2 flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full border shadow-sm transition-opacity hover:opacity-100"
              style={{
                borderColor: 'var(--askify-border, #e3e8ec)',
                background: 'var(--askify-surface, #ffffff)',
                color: 'var(--askify-text, #131518)',
                opacity: 0.86,
              }}
            >
              <ChevronLeft className="h-5 w-5" />
            </button>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                handleStepImage(1)
              }}
              aria-label={t('lightbox.nextImage')}
              title={t('lightbox.nextImageKey')}
              className="absolute right-3 top-1/2 flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-full border shadow-sm transition-opacity hover:opacity-100"
              style={{
                borderColor: 'var(--askify-border, #e3e8ec)',
                background: 'var(--askify-surface, #ffffff)',
                color: 'var(--askify-text, #131518)',
                opacity: 0.86,
              }}
            >
              <ChevronRight className="h-5 w-5" />
            </button>
          </>
        )}
      </div>

      {/* 底部多图缩略图条 + 快捷键提示 */}
      <div
        className="flex shrink-0 items-center justify-between gap-3 border-t px-4 py-1.5 text-[11px]"
        style={{
          borderColor: 'var(--askify-border, #e3e8ec)',
          background: 'var(--askify-raised, #f7f9fb)',
          color: 'var(--askify-muted, #5a626b)',
        }}
      >
        {hasMultiple ? (
          <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto py-0.5">
            {gallery.map((item, idx) => {
              const active = idx === activeIndex
              return (
                <button
                  key={`${item.url}-${idx}`}
                  type="button"
                  onClick={() => setActiveIndex(idx)}
                  title={item.label || t('lightbox.imageIndexTitle', { index: idx + 1 })}
                  className="h-9 w-12 shrink-0 overflow-hidden rounded border transition-all"
                  style={{
                    borderColor: active
                      ? 'var(--askify-accent, #1b6c80)'
                      : 'var(--askify-border, #e3e8ec)',
                    boxShadow: active ? '0 0 0 1px var(--askify-accent, #1b6c80)' : 'none',
                    opacity: active ? 1 : 0.65,
                  }}
                >
                  <img
                    src={item.url}
                    alt={item.label || t('lightbox.thumbnailAlt', { index: idx + 1 })}
                    className="h-full w-full object-cover"
                    draggable={false}
                  />
                </button>
              )
            })}
          </div>
        ) : (
          <span className="truncate">{t('lightbox.singleHint')}</span>
        )}

        <span
          className="hidden shrink-0 sm:inline"
          style={{ fontFamily: 'var(--askify-font-mono, ui-monospace, monospace)' }}
        >
          {hasMultiple ? t('lightbox.galleryPrefix') : ''}
          {t('lightbox.shortcutsHint')}
        </span>
      </div>
    </div>
  )

  if (typeof document !== 'undefined') {
    return createPortal(modalNode, document.body)
  }
  return modalNode
}
