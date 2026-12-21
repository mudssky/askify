import { describe, expect, it } from 'vitest'
import {
  buildImageTransformCss,
  clampOffset,
  clampScale,
  computeFitScale,
  computeWheelScale,
  INITIAL_IMAGE_TRANSFORM,
  isQuarterTurn,
  MAX_VIEWER_SCALE,
  MIN_VIEWER_SCALE,
  normalizeRotation,
  stepGalleryIndex,
  stepScale,
  toggleDoubleClickZoom,
  zoomAtPoint,
} from './imageViewer'

describe('imageViewer', () => {
  it('clamps scale into valid range and handles invalid values', () => {
    expect(clampScale(0.01)).toBe(MIN_VIEWER_SCALE)
    expect(clampScale(99)).toBe(MAX_VIEWER_SCALE)
    expect(clampScale(Number.NaN)).toBe(1)
    expect(clampScale(-2)).toBe(1)
    expect(clampScale(1.5)).toBe(1.5)
  })

  it('normalizes rotation and detects quarter turns', () => {
    expect(normalizeRotation(-90)).toBe(270)
    expect(normalizeRotation(450)).toBe(90)
    expect(isQuarterTurn(90)).toBe(true)
    expect(isQuarterTurn(-90)).toBe(true)
    expect(isQuarterTurn(180)).toBe(false)
    expect(isQuarterTurn(360)).toBe(false)
  })

  it('computes fit scale without upscaling small images and swaps axes on 90deg rotation', () => {
    // 大图按长边缩放到视口内（扣除 24*2 边距：952x552）
    const bigFit = computeFitScale({ width: 1904, height: 1104 }, { width: 1000, height: 600 })
    expect(bigFit).toBeCloseTo(0.5, 3)

    // 小图默认不强行放大超过 1:1
    const smallFit = computeFitScale({ width: 320, height: 240 }, { width: 1000, height: 600 })
    expect(smallFit).toBe(1)

    // 允许放大时可超过 1
    const smallUpscale = computeFitScale(
      { width: 200, height: 100 },
      { width: 848, height: 448 },
      0,
      { allowUpscale: true },
    )
    expect(smallUpscale).toBeCloseTo(4, 3)

    // 旋转 90° 后原本宽 1600 高 400 的图变为宽 400 高 1600，受视口高度约束
    const rotatedFit = computeFitScale(
      { width: 1600, height: 400 },
      { width: 1000, height: 848 },
      90,
    )
    expect(rotatedFit).toBeCloseTo(0.5, 3)
  })

  it('zooms around pointer position while keeping target pixel stationary', () => {
    const start = { ...INITIAL_IMAGE_TRANSFORM, scale: 1, x: 0, y: 0 }
    // 视口中心 (500, 400)，光标在 (600, 450)，即相对中心偏移 (+100, +50)
    const zoomed = zoomAtPoint(start, 2, 600, 450, 500, 400)
    expect(zoomed.scale).toBe(2)
    // 原来图片上 (+100, +50) 的点放大 2 倍后距图心 (+200, +100)，图心需左移 100 上移 50 才能重合光标
    expect(zoomed.x).toBe(-100)
    expect(zoomed.y).toBe(-50)

    // 再从同一光标缩回 1 倍应回到原点
    const back = zoomAtPoint(zoomed, 1, 600, 450, 500, 400)
    expect(back.scale).toBe(1)
    expect(back.x).toBe(0)
    expect(back.y).toBe(0)
  })

  it('computes wheel and pinch zoom smoothly with per-event clamp', () => {
    expect(computeWheelScale(1, -120, false)).toBeGreaterThan(1)
    expect(computeWheelScale(1, 120, false)).toBeLessThan(1)
    // 触控板 pinch (ctrlKey=true) 灵敏度更高
    expect(computeWheelScale(1, -20, true)).toBeGreaterThan(computeWheelScale(1, -20, false))
    // 极端 deltaY 不应一次跳飞超过单步上限
    expect(computeWheelScale(1, -5000, true)).toBeLessThanOrEqual(1.38)
    expect(computeWheelScale(1, 5000, true)).toBeGreaterThanOrEqual(0.72)
  })

  it('steps scale proportionally and clamps drag offset to viewport bounds', () => {
    const zoomedIn = stepScale(1, 'in')
    expect(zoomedIn).toBe(1.25)
    expect(stepScale(zoomedIn, 'out')).toBe(1)

    // 图片比视口小时，偏移回中为 0
    const centered = clampOffset(
      300,
      -200,
      0.5,
      { width: 800, height: 600 },
      { width: 1000, height: 800 },
    )
    expect(centered).toEqual({ x: 0, y: 0 })

    // 图片放大到 2000x1600 超出 1000x800 视口时，最大偏移 = (2000-1000)/2 + 48 = 548
    const bounded = clampOffset(
      9999,
      -9999,
      2,
      { width: 1000, height: 800 },
      { width: 1000, height: 800 },
      0,
      48,
    )
    expect(bounded).toEqual({ x: 548, y: -448 })
  })

  it('toggles double-click zoom between fit and 1:1 (or 2x for small images)', () => {
    const fitState = { ...INITIAL_IMAGE_TRANSFORM, scale: 0.5, x: 0, y: 0 }
    const toActual = toggleDoubleClickZoom(fitState, 0.5, 500, 400, 500, 400)
    expect(toActual.scale).toBe(1)
    expect(toActual.x).toBe(0)

    const backToFit = toggleDoubleClickZoom(toActual, 0.5, 500, 400, 500, 400)
    expect(backToFit.scale).toBe(0.5)
    expect(backToFit.x).toBe(0)

    // 小图（fitScale=1）双击放大到 2x
    const smallFitState = { ...INITIAL_IMAGE_TRANSFORM, scale: 1, x: 0, y: 0 }
    const smallZoomed = toggleDoubleClickZoom(smallFitState, 1, 500, 400, 500, 400)
    expect(smallZoomed.scale).toBe(2)
  })

  it('wraps gallery index cleanly and builds CSS transform', () => {
    expect(stepGalleryIndex(0, -1, 4)).toBe(3)
    expect(stepGalleryIndex(3, 1, 4)).toBe(0)
    expect(stepGalleryIndex(0, 1, 0)).toBe(0)

    expect(
      buildImageTransformCss({
        scale: 1.5,
        x: 12,
        y: -8,
        rotation: 90,
        flipX: true,
        flipY: false,
      }),
    ).toBe('translate(12px, -8px) scale(1.5) rotate(90deg) scale(-1, 1)')
  })
})
