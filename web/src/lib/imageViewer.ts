/**
 * 图片预览交互引擎（纯 TypeScript，零框架与业务依赖）。
 *
 * 设计意图：
 * 1. 将以光标为中心缩放、滚轮/触控板捏合换算、拖拽防拖丢边界限制、适应窗口与 1:1 切换、
 *    旋转宽高交换及画廊循环索引等数学状态逻辑抽离为纯函数，既便于单元测试，
 *    也可同时被 React 灯箱组件、原生 DOM 桌面弹窗以及其他前端项目直接复用。
 * 2. 所有坐标系均以「画布视口中心」为原点，CSS 变换顺序约定为：
 *    `translate(x px, y px) scale(scale) rotate(rotation deg) scaleX(±1) scaleY(±1)`。
 *    由于 translate 位于 scale/rotate 之前，以光标为中心的缩放公式在任意旋转与翻转状态下均严格成立。
 */

export interface ImageViewerItem {
  url: string
  label?: string
  downloadName?: string
}

export type ImageViewerBackdrop = 'auto' | 'checker' | 'dark' | 'light'

export interface ImageTransformState {
  /** 相对于图片原始像素尺寸的倍率（1 = 100% 原始像素） */
  scale: number
  /** 相对视口中心的水平平移（px） */
  x: number
  /** 相对视口中心的垂直平移（px） */
  y: number
  /** 累积旋转角度（90° 的整数倍；保留累积值可避免 270° -> 0° 过渡倒转） */
  rotation: number
  flipX: boolean
  flipY: boolean
}

export interface Size2D {
  width: number
  height: number
}

export const MIN_VIEWER_SCALE = 0.1
export const MAX_VIEWER_SCALE = 12
export const DEFAULT_ZOOM_STEP_FACTOR = 1.25
export const PIXELATED_SCALE_THRESHOLD = 3

export const INITIAL_IMAGE_TRANSFORM: ImageTransformState = {
  scale: 1,
  x: 0,
  y: 0,
  rotation: 0,
  flipX: false,
  flipY: false,
}

/** 将缩放倍率钳制在安全范围内并保留 4 位小数避免浮点抖动 */
export function clampScale(
  scale: number,
  min: number = MIN_VIEWER_SCALE,
  max: number = MAX_VIEWER_SCALE,
): number {
  if (!Number.isFinite(scale) || scale <= 0) {
    return 1
  }
  const clamped = Math.max(min, Math.min(max, scale))
  return Number(clamped.toFixed(4))
}

/** 将任意角度归一化至 [0, 360) */
export function normalizeRotation(deg: number): number {
  const mod = deg % 360
  return mod < 0 ? mod + 360 : mod
}

/** 判断当前旋转角度是否导致图片宽高互换（90° 或 270°） */
export function isQuarterTurn(rotation: number): boolean {
  const norm = normalizeRotation(rotation)
  return norm === 90 || norm === 270
}

/** 计算图片旋转后的有效自然宽高 */
export function getRotatedSize(natural: Size2D, rotation: number): Size2D {
  if (isQuarterTurn(rotation)) {
    return { width: natural.height, height: natural.width }
  }
  return { width: natural.width, height: natural.height }
}

/**
 * 计算让图片完整适配视口的基准缩放倍率（相对于自然像素尺寸）。
 * 默认不将本身小于视口的小图强行放大模糊（allowUpscale = false）。
 */
export function computeFitScale(
  natural: Size2D,
  viewport: Size2D,
  rotation: number = 0,
  options?: {
    padding?: number
    allowUpscale?: boolean
    minScale?: number
    maxScale?: number
  },
): number {
  if (natural.width <= 0 || natural.height <= 0 || viewport.width <= 0 || viewport.height <= 0) {
    return 1
  }
  const padding = options?.padding ?? 24
  const allowUpscale = options?.allowUpscale ?? false
  const rotated = getRotatedSize(natural, rotation)
  const availW = Math.max(1, viewport.width - padding * 2)
  const availH = Math.max(1, viewport.height - padding * 2)
  const raw = Math.min(availW / rotated.width, availH / rotated.height)
  const fitted = allowUpscale ? raw : Math.min(1, raw)
  return clampScale(fitted, options?.minScale, options?.maxScale)
}

/**
 * 以指定屏幕坐标点为中心缩放图片，保持光标指向的图片像素位置在缩放前后不动。
 */
export function zoomAtPoint(
  state: ImageTransformState,
  targetScale: number,
  pointerX: number,
  pointerY: number,
  viewportCenterX: number,
  viewportCenterY: number,
  bounds?: { minScale?: number; maxScale?: number },
): ImageTransformState {
  const nextScale = clampScale(targetScale, bounds?.minScale, bounds?.maxScale)
  if (state.scale <= 0 || nextScale === state.scale) {
    return state
  }
  const px = pointerX - viewportCenterX
  const py = pointerY - viewportCenterY
  const ratio = nextScale / state.scale
  return {
    ...state,
    scale: nextScale,
    x: Number((px - (px - state.x) * ratio).toFixed(2)),
    y: Number((py - (py - state.y) * ratio).toFixed(2)),
  }
}

/**
 * 等比步进缩放（按钮或键盘 +/- 使用），在低倍率与高倍率下均保持均匀手感。
 */
export function stepScale(
  currentScale: number,
  direction: 'in' | 'out',
  factor: number = DEFAULT_ZOOM_STEP_FACTOR,
  bounds?: { minScale?: number; maxScale?: number },
): number {
  const next = direction === 'in' ? currentScale * factor : currentScale / factor
  return clampScale(next, bounds?.minScale, bounds?.maxScale)
}

/**
 * 根据 wheel 事件的 deltaY 与 ctrlKey（触控板双指捏合标记）计算目标缩放倍率。
 * 限制单次事件的最大缩放比例，避免高分辨率触控板或急速滚轮瞬间跳飞。
 */
export function computeWheelScale(
  currentScale: number,
  deltaY: number,
  ctrlKey: boolean,
  bounds?: { minScale?: number; maxScale?: number },
): number {
  if (!Number.isFinite(deltaY) || deltaY === 0) {
    return currentScale
  }
  const sensitivity = ctrlKey ? 0.01 : 0.0018
  const rawFactor = Math.exp(-deltaY * sensitivity)
  const clampedFactor = Math.max(0.72, Math.min(1.38, rawFactor))
  return clampScale(currentScale * clampedFactor, bounds?.minScale, bounds?.maxScale)
}

/**
 * 约束平移偏移量，防止图片被拖出视口范围之外。
 * - 当缩放后的图片尺寸小于等于视口时，该轴自动回中为 0；
 * - 当缩放后的图片超出视口时，允许拖动到边缘并额外留出少量 edgeMargin 以便查看贴边像素。
 */
export function clampOffset(
  x: number,
  y: number,
  scale: number,
  natural: Size2D,
  viewport: Size2D,
  rotation: number = 0,
  edgeMargin: number = 48,
): { x: number; y: number } {
  if (natural.width <= 0 || natural.height <= 0 || viewport.width <= 0 || viewport.height <= 0) {
    return { x, y }
  }
  const rotated = getRotatedSize(natural, rotation)
  const scaledW = rotated.width * scale
  const scaledH = rotated.height * scale

  const maxX = scaledW > viewport.width ? (scaledW - viewport.width) / 2 + edgeMargin : 0
  const maxY = scaledH > viewport.height ? (scaledH - viewport.height) / 2 + edgeMargin : 0

  return {
    x: Number(Math.max(-maxX, Math.min(maxX, x)).toFixed(2)),
    y: Number(Math.max(-maxY, Math.min(maxY, y)).toFixed(2)),
  }
}

/**
 * 双击画布智能切换：
 * - 当前处于适应窗口态（接近 fitScale）时，以双击点为中心放大到 1:1 原始像素（若原图本就小于视口则放大到 2x）；
 * - 其他任意缩放或偏移态下，一键复位至适应窗口并居中。
 */
export function toggleDoubleClickZoom(
  state: ImageTransformState,
  fitScale: number,
  pointerX: number,
  pointerY: number,
  viewportCenterX: number,
  viewportCenterY: number,
): ImageTransformState {
  const isNearFit =
    Math.abs(state.scale - fitScale) <= Math.max(0.02, fitScale * 0.04) &&
    Math.abs(state.x) <= 2 &&
    Math.abs(state.y) <= 2

  if (!isNearFit) {
    return {
      ...state,
      scale: clampScale(fitScale),
      x: 0,
      y: 0,
    }
  }

  const targetScale = fitScale < 0.95 ? 1 : clampScale(Math.max(2, fitScale * 2))
  return zoomAtPoint(state, targetScale, pointerX, pointerY, viewportCenterX, viewportCenterY)
}

/** 循环步进画廊图片索引 */
export function stepGalleryIndex(currentIndex: number, delta: number, total: number): number {
  if (total <= 0) {
    return 0
  }
  return (((currentIndex + delta) % total) + total) % total
}

/** 生成用于图片元素的 CSS transform 字符串 */
export function buildImageTransformCss(state: ImageTransformState): string {
  const sx = state.flipX ? -1 : 1
  const sy = state.flipY ? -1 : 1
  return `translate(${state.x}px, ${state.y}px) scale(${state.scale}) rotate(${state.rotation}deg) scale(${sx}, ${sy})`
}

/** 格式化缩放百分比显示文本 */
export function formatScalePercent(scale: number): string {
  return `${Math.round(scale * 100)}%`
}
