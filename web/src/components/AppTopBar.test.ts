import { afterEach, describe, expect, it } from 'vitest'
import { isInteractiveTarget } from './AppTopBar'

describe('isInteractiveTarget', () => {
  const origElement = globalThis.Element

  afterEach(() => {
    if (origElement === undefined) {
      // @ts-expect-error restore missing DOM global in node vitest environment
      delete globalThis.Element
    } else {
      globalThis.Element = origElement
    }
  })

  it('treats both HTMLElement and SVGElement children inside a button as interactive', () => {
    class MockElement {
      private match: boolean
      constructor(match: boolean) {
        this.match = match
      }
      closest() {
        return this.match ? this : null
      }
    }
    class MockSVGElement extends MockElement {}

    // @ts-expect-error mock Element hierarchy in node environment
    globalThis.Element = MockElement

    const svgIcon = new MockSVGElement(true)
    const emptyHeader = new MockElement(false)

    expect(isInteractiveTarget(svgIcon as unknown as EventTarget)).toBe(true)
    expect(isInteractiveTarget(emptyHeader as unknown as EventTarget)).toBe(false)
    expect(isInteractiveTarget(null)).toBe(false)
  })
})
