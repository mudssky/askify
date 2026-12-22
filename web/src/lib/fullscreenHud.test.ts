import { describe, expect, it } from 'vitest'
import {
  buildAskOptionFullscreenSlides,
  clampHudDragCoords,
  isTopHudDock,
  snapHudDock,
  stepFullscreenIndex,
} from './fullscreenHud'
import type { AskOption, Item } from './types'

describe('fullscreenHud', () => {
  it('wraps fullscreen slide index across bounds', () => {
    expect(stepFullscreenIndex(0, 1, 3)).toBe(1)
    expect(stepFullscreenIndex(2, 1, 3)).toBe(0)
    expect(stepFullscreenIndex(0, -1, 3)).toBe(2)
    expect(stepFullscreenIndex(0, -1, 1)).toBe(0)
    expect(stepFullscreenIndex(0, 1, 0)).toBe(0)
  })

  it('snaps dragged HUD center to 6 clean dock positions with wide center band', () => {
    expect(snapHudDock(720, 100, 1440, 900)).toBe('top-center')
    expect(snapHudDock(180, 100, 1440, 900)).toBe('top-left')
    expect(snapHudDock(1260, 100, 1440, 900)).toBe('top-right')
    expect(snapHudDock(720, 760, 1440, 900)).toBe('bottom-center')
    expect(snapHudDock(150, 760, 1440, 900)).toBe('bottom-left')
    expect(snapHudDock(1300, 760, 1440, 900)).toBe('bottom-right')
    expect(isTopHudDock('top-center')).toBe(true)
    expect(isTopHudDock('bottom-center')).toBe(false)
  })

  it('clamps drag coordinates inside viewport safely', () => {
    expect(clampHudDragCoords(-40, -10, 320, 36, 1280, 720, 8)).toEqual({ x: 8, y: 8 })
    expect(clampHudDragCoords(1200, 800, 320, 36, 1280, 720, 8)).toEqual({ x: 952, y: 676 })
  })

  it('builds switchable slides across heterogeneous Ask options and marks selected option', () => {
    const item = { id: 'ask-1', kind: 'ask', title: 'Site', status: 'pending' } as Item
    const options: AskOption[] = [
      {
        key: 's1',
        label: 'Scheme S1',
        recommended: true,
        preview: { kind: 'html', ref_type: 'blob', ref: 'b1', label: 's1.html' },
      },
      {
        key: 'text_only',
        label: 'No preview',
      },
      {
        key: 's2',
        label: 'Scheme S2',
        previews: [
          { kind: 'html', ref_type: 'blob', ref: 'b2', label: 's2.html' },
          { kind: 'image', ref_type: 'blob', ref: 'b3', label: 's2.png' },
        ],
      },
    ]

    const slides = buildAskOptionFullscreenSlides(item, options, ['s2'])
    expect(slides).toHaveLength(3)
    expect(slides[0]).toMatchObject({
      label: 'Scheme S1',
      badge: '★',
      selected: false,
      optionIndex: 0,
      optionKey: 's1',
      previewIndex: 0,
    })
    expect(slides[1]).toMatchObject({
      label: 'Scheme S2 (1/2)',
      selected: true,
      optionIndex: 2,
      optionKey: 's2',
      previewIndex: 0,
    })
    expect(slides[2]).toMatchObject({
      label: 'Scheme S2 (2/2)',
      selected: true,
      optionIndex: 2,
      optionKey: 's2',
      previewIndex: 1,
    })
  })
})
