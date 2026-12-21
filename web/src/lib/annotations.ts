import type {
  AnnotationPixelRect,
  AnnotationRect,
  Candidate,
  ImageAnnotation,
  MediaAsset,
} from './types'

export const ANNOTATION_COLORS = ['#e53935', '#d97706', '#0f766e'] as const
export const DEFAULT_ANNOTATION_COLOR = ANNOTATION_COLORS[0]

export function resolveMediaAssetAnnotationRef(asset: MediaAsset, fallbackUrl?: string): string {
  return (asset.ref || asset.asset_id || asset.label || fallbackUrl || '').trim()
}

export function resolveCandidateAnnotationRef(candidate: Candidate, fallbackUrl?: string): string {
  return (candidate.ref || candidate.asset_id || candidate.id || fallbackUrl || '').trim()
}

export function clamp01(value: number): number {
  if (!Number.isFinite(value) || value < 0) {
    return 0
  }
  if (value > 1) {
    return 1
  }
  return Math.round(value * 10000) / 10000
}

export function clampAnnotationRect(rect: AnnotationRect): AnnotationRect {
  const x = clamp01(rect.x)
  const y = clamp01(rect.y)
  const w = clamp01(Math.min(rect.w, 1 - x))
  const h = clamp01(Math.min(rect.h, 1 - y))
  return { x, y, w, h }
}

export function rectFromDragPoints(
  start: { x: number; y: number },
  end: { x: number; y: number },
): AnnotationRect {
  const sx = clamp01(start.x)
  const sy = clamp01(start.y)
  const ex = clamp01(end.x)
  const ey = clamp01(end.y)
  return clampAnnotationRect({
    x: Math.min(sx, ex),
    y: Math.min(sy, ey),
    w: Math.abs(ex - sx),
    h: Math.abs(ey - sy),
  })
}

export function moveAnnotationRect(rect: AnnotationRect, dx: number, dy: number): AnnotationRect {
  const w = clamp01(rect.w)
  const h = clamp01(rect.h)
  const x = clamp01(Math.min(1 - w, Math.max(0, rect.x + dx)))
  const y = clamp01(Math.min(1 - h, Math.max(0, rect.y + dy)))
  return { x, y, w, h }
}

export function resizeAnnotationRect(
  rect: AnnotationRect,
  dx: number,
  dy: number,
  minSize = 0.02,
): AnnotationRect {
  const x = clamp01(rect.x)
  const y = clamp01(rect.y)
  const w = clamp01(Math.max(minSize, Math.min(1 - x, rect.w + dx)))
  const h = clamp01(Math.max(minSize, Math.min(1 - y, rect.h + dy)))
  return { x, y, w, h }
}

export function toAnnotationPixelRect(
  rect: AnnotationRect,
  naturalWidth: number,
  naturalHeight: number,
): AnnotationPixelRect | undefined {
  if (naturalWidth <= 0 || naturalHeight <= 0) {
    return undefined
  }
  return {
    x: Math.round(rect.x * naturalWidth),
    y: Math.round(rect.y * naturalHeight),
    w: Math.round(rect.w * naturalWidth),
    h: Math.round(rect.h * naturalHeight),
    image_width: Math.round(naturalWidth),
    image_height: Math.round(naturalHeight),
  }
}

/**
 * Re-assign 1-based indices independently per image asset_ref.
 */
export function reindexAnnotationsByAsset(list: readonly ImageAnnotation[]): ImageAnnotation[] {
  const counts = new Map<string, number>()
  return list.map((item) => {
    const key = item.asset_ref.trim().toLowerCase()
    const nextIdx = (counts.get(key) ?? 0) + 1
    counts.set(key, nextIdx)
    return {
      ...item,
      index: nextIdx,
      rect: clampAnnotationRect(item.rect),
      color: item.color || DEFAULT_ANNOTATION_COLOR,
    }
  })
}

export function replaceAssetAnnotations(
  all: readonly ImageAnnotation[],
  assetRef: string,
  nextForAsset: readonly ImageAnnotation[],
): ImageAnnotation[] {
  const key = assetRef.trim().toLowerCase()
  const others = all.filter((a) => a.asset_ref.trim().toLowerCase() !== key)
  return reindexAnnotationsByAsset([...others, ...nextForAsset])
}

export function filterAnnotationsForAsset(
  all: readonly ImageAnnotation[] | undefined,
  assetRef: string,
): ImageAnnotation[] {
  if (!all || all.length === 0) {
    return []
  }
  const key = assetRef.trim().toLowerCase()
  if (!key) {
    return []
  }
  return reindexAnnotationsByAsset(all.filter((a) => a.asset_ref.trim().toLowerCase() === key))
}

export function formatPixelCoords(box: ImageAnnotation): string {
  if (box.pixel_rect && box.pixel_rect.image_width && box.pixel_rect.image_height) {
    return `${box.pixel_rect.x},${box.pixel_rect.y} · ${box.pixel_rect.w}×${box.pixel_rect.h}px`
  }
  return `${Math.round(box.rect.x * 100)}%,${Math.round(box.rect.y * 100)}% · ${Math.round(box.rect.w * 100)}×${Math.round(box.rect.h * 100)}%`
}

/**
 * Synthesize an annotated PNG File using an offscreen HTML5 Canvas so multimodal agents
 * can directly inspect the numbered red/amber/teal boxes alongside structured JSON coordinates.
 */
export async function synthesizeAnnotatedImageFile(
  imageUrl: string,
  boxes: readonly ImageAnnotation[],
  filenameHint = 'annotated.png',
): Promise<File | null> {
  if (typeof document === 'undefined' || !imageUrl || boxes.length === 0) {
    return null
  }
  const img = await new Promise<HTMLImageElement | null>((resolve) => {
    const el = new Image()
    el.crossOrigin = 'anonymous'
    el.onload = () => resolve(el)
    el.onerror = () => resolve(null)
    el.src = imageUrl
  })
  if (!img || img.naturalWidth <= 0 || img.naturalHeight <= 0) {
    return null
  }

  const width = img.naturalWidth
  const height = img.naturalHeight
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    return null
  }

  ctx.drawImage(img, 0, 0, width, height)
  const scale = Math.max(1, Math.min(width, height) / 600)
  const lineWidth = Math.max(2.5, Math.round(3 * scale))
  const badgeRadius = Math.max(13, Math.round(14 * scale))
  const fontSize = Math.max(13, Math.round(14 * scale))

  const indexed = reindexAnnotationsByAsset(boxes)
  for (const box of indexed) {
    const color = box.color || DEFAULT_ANNOTATION_COLOR
    const x = box.rect.x * width
    const y = box.rect.y * height
    const w = box.rect.w * width
    const h = box.rect.h * height

    ctx.fillStyle = `${color}22`
    ctx.fillRect(x, y, w, h)
    ctx.strokeStyle = color
    ctx.lineWidth = lineWidth
    ctx.strokeRect(x, y, w, h)

    const cx = Math.max(badgeRadius + 2, Math.min(width - badgeRadius - 2, x))
    const cy = Math.max(badgeRadius + 2, Math.min(height - badgeRadius - 2, y))
    ctx.beginPath()
    ctx.arc(cx, cy, badgeRadius, 0, Math.PI * 2)
    ctx.fillStyle = color
    ctx.fill()
    ctx.lineWidth = Math.max(2, Math.round(2.5 * scale))
    ctx.strokeStyle = '#ffffff'
    ctx.stroke()

    ctx.fillStyle = '#ffffff'
    ctx.font = `700 ${fontSize}px -apple-system, BlinkMacSystemFont, sans-serif`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText(String(box.index), cx, cy + 1)
  }

  const blob = await new Promise<Blob | null>((resolve) => {
    try {
      canvas.toBlob((out) => resolve(out), 'image/png')
    } catch {
      resolve(null)
    }
  })
  if (!blob) {
    return null
  }
  const cleanBase = filenameHint
    .replace(/\.[^.]+$/, '')
    .replace(/[^a-zA-Z0-9._-]+/g, '-')
    .replace(/^-+|-+$/g, '')
  const outName = `annotated-${cleanBase || 'image'}.png`
  return new File([blob], outName, { type: 'image/png' })
}
