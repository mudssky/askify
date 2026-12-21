import { describe, expect, it } from 'vitest'
import {
  clampAnnotationRect,
  filterAnnotationsForAsset,
  moveAnnotationRect,
  rectFromDragPoints,
  reindexAnnotationsByAsset,
  replaceAssetAnnotations,
  resizeAnnotationRect,
  toAnnotationPixelRect,
} from './annotations'
import type { ImageAnnotation } from './types'

describe('image annotation geometry and per-asset indexing', () => {
  it('clamps, moves, and resizes normalized rects inside [0, 1]', () => {
    expect(clampAnnotationRect({ x: -0.1, y: 0.9, w: 0.4, h: 0.3 })).toEqual({
      x: 0,
      y: 0.9,
      w: 0.4,
      h: 0.1,
    })

    const drawn = rectFromDragPoints({ x: 0.7, y: 0.6 }, { x: 0.2, y: 0.1 })
    expect(drawn).toEqual({ x: 0.2, y: 0.1, w: 0.5, h: 0.5 })

    const moved = moveAnnotationRect({ x: 0.7, y: 0.7, w: 0.2, h: 0.2 }, 0.5, -0.9)
    expect(moved).toEqual({ x: 0.8, y: 0, w: 0.2, h: 0.2 })

    const resized = resizeAnnotationRect({ x: 0.5, y: 0.5, w: 0.2, h: 0.2 }, 0.8, -0.5, 0.05)
    expect(resized).toEqual({ x: 0.5, y: 0.5, w: 0.5, h: 0.05 })
  })

  it('computes natural pixel coordinates and re-indexes independently per image asset', () => {
    const px = toAnnotationPixelRect({ x: 0.25, y: 0.5, w: 0.5, h: 0.25 }, 1000, 800)
    expect(px).toEqual({
      x: 250,
      y: 400,
      w: 500,
      h: 200,
      image_width: 1000,
      image_height: 800,
    })

    const input: ImageAnnotation[] = [
      { id: '1', asset_ref: 'img-a.png', index: 9, rect: { x: 0.1, y: 0.1, w: 0.2, h: 0.2 } },
      { id: '2', asset_ref: 'img-b.png', index: 5, rect: { x: 0.2, y: 0.2, w: 0.2, h: 0.2 } },
      { id: '3', asset_ref: 'img-a.png', index: 12, rect: { x: 0.4, y: 0.4, w: 0.2, h: 0.2 } },
    ]
    const indexed = reindexAnnotationsByAsset(input)
    expect(indexed.map((a) => `${a.asset_ref}#${a.index}`)).toEqual([
      'img-a.png#1',
      'img-b.png#1',
      'img-a.png#2',
    ])

    const filtered = filterAnnotationsForAsset(indexed, 'img-a.png')
    expect(filtered).toHaveLength(2)
    expect(filtered[1].index).toBe(2)

    const replaced = replaceAssetAnnotations(indexed, 'img-a.png', [
      { id: 'new', asset_ref: 'img-a.png', index: 0, rect: { x: 0.3, y: 0.3, w: 0.1, h: 0.1 } },
    ])
    expect(replaced.map((a) => `${a.asset_ref}#${a.index}`)).toEqual(['img-b.png#1', 'img-a.png#1'])
  })
})
