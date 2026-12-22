import { describe, expect, it } from 'vitest'
import {
  canToggleSourceView,
  inferSourceViewerFilename,
  isCodeFileHint,
  isSvgSourceHint,
} from './sourcePreview'

describe('sourcePreview helpers', () => {
  it('enables source toggle for markdown, same-origin HTML, and same-origin SVG only', () => {
    expect(canToggleSourceView({ kind: 'markdown', refType: 'inline' })).toBe(true)
    expect(
      canToggleSourceView({
        kind: 'html',
        refType: 'blob',
        url: '/api/blobs/f-123',
        filename: 'demo.html',
      }),
    ).toBe(true)
    expect(
      canToggleSourceView({
        kind: 'iframe',
        refType: 'blob',
        url: '/api/blobs/d-123/',
        filename: 'dist-preview',
      }),
    ).toBe(true)
    // 外部跨域链接不强行开启源码拉取
    expect(
      canToggleSourceView({
        kind: 'html',
        refType: 'url',
        url: 'https://example.com/demo.html',
      }),
    ).toBe(false)
    expect(
      canToggleSourceView({
        kind: 'image',
        refType: 'blob',
        url: '/api/blobs/f-svg',
        filename: 'arch.svg',
      }),
    ).toBe(true)
    expect(
      canToggleSourceView({
        kind: 'image',
        refType: 'blob',
        url: '/api/blobs/f-png',
        filename: 'shot.png',
      }),
    ).toBe(false)
  })

  it('infers fallback filenames with syntax extensions for blob-backed previews', () => {
    expect(
      inferSourceViewerFilename({
        kind: 'iframe',
        refType: 'blob',
        ref: 'd-abcdef',
        filename: '架构图解',
      }),
    ).toBe('index.html')
    expect(
      inferSourceViewerFilename({
        kind: 'markdown',
        refType: 'inline',
        filename: '评审总结',
      }),
    ).toBe('document.md')
    expect(
      inferSourceViewerFilename({
        kind: 'image',
        refType: 'blob',
        mime: 'image/svg+xml',
        ref: 'f-svg123',
      }),
    ).toBe('graphic.svg')
    expect(
      inferSourceViewerFilename({
        kind: 'code',
        ref: 'f-go123',
        note: 'routes.go',
      }),
    ).toBe('routes.go')
  })

  it('detects common source code and svg hints accurately', () => {
    expect(isCodeFileHint('internal/server/routes.go')).toBe(true)
    expect(isCodeFileHint('config.json')).toBe(true)
    expect(isCodeFileHint('patch.diff')).toBe(true)
    expect(isCodeFileHint('readme.md')).toBe(false)
    expect(isCodeFileHint('preview.html')).toBe(false)
    expect(isSvgSourceHint('diagram.svg')).toBe(true)
    expect(isSvgSourceHint(undefined, 'image/svg+xml')).toBe(true)
    expect(isSvgSourceHint('photo.webp', 'image/webp')).toBe(false)
  })
})
