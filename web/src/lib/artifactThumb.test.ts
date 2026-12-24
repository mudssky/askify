import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  buildExcerptCacheKey,
  buildVideoPosterSrc,
  clearArtifactExcerptCache,
  EXCERPT_MAX_BYTES,
  extractCodePreviewLines,
  extractFormatBadge,
  extractMarkdownPreview,
  extractTablePreview,
  fetchArtifactTextExcerpt,
  getCachedArtifactExcerpt,
  needsExcerptFetch,
  parseUrlPreviewMeta,
  resolveArtifactThumbMode,
} from './artifactThumb'

describe('artifactThumb', () => {
  afterEach(() => {
    clearArtifactExcerptCache()
    vi.restoreAllMocks()
  })

  it('resolves thumbnail mode across artifact kinds and prioritizes explicit cover url', () => {
    expect(
      resolveArtifactThumbMode(
        { kind: 'html', preview_url: '/api/blobs/f-1' },
        '/api/blobs/f-cover',
      ),
    ).toBe('cover')
    expect(
      resolveArtifactThumbMode({
        kind: 'pdf',
        thumbnail_url: '/api/blobs/f-thumb',
        preview_url: '/api/blobs/f-pdf',
      }),
    ).toBe('cover')
    expect(resolveArtifactThumbMode({ kind: 'image', preview_url: '/api/blobs/f-img' })).toBe(
      'image',
    )
    expect(resolveArtifactThumbMode({ kind: 'video', preview_url: '/api/blobs/f-vid' })).toBe(
      'video',
    )
    expect(resolveArtifactThumbMode({ kind: 'markdown', content: '# Note' })).toBe('markdown')
    expect(resolveArtifactThumbMode({ kind: 'code', preview_url: '/api/blobs/f-code' })).toBe(
      'code',
    )
    expect(
      resolveArtifactThumbMode({
        kind: 'table',
        filename: 'metrics.csv',
        preview_url: '/api/blobs/f-csv',
      }),
    ).toBe('table')
    // 二进制 Excel 不走文本摘录，落入 fallback 兜底卡
    expect(
      resolveArtifactThumbMode({
        kind: 'table',
        filename: 'report.xlsx',
        preview_url: '/api/blobs/f-xlsx',
      }),
    ).toBe('fallback')
    expect(
      resolveArtifactThumbMode({
        kind: 'url',
        ref_type: 'url',
        ref: 'https://example.com/docs/intro',
      }),
    ).toBe('url')
    expect(resolveArtifactThumbMode({ kind: 'html', preview_url: '/api/blobs/f-html' })).toBe(
      'fallback',
    )
  })

  it('detects when excerpt fetch is needed and includes updated_at in cache key', () => {
    const inlineMd = { kind: 'markdown', content: '# Inline', preview_url: '/api/blobs/f-1' }
    expect(needsExcerptFetch(inlineMd, 'markdown')).toBe(false)

    const fileCode = {
      kind: 'code',
      preview_url: '/api/blobs/f-code',
      updated_at: '2026-12-24T08:00:00Z',
    }
    expect(needsExcerptFetch(fileCode, 'code')).toBe(true)
    expect(needsExcerptFetch({ kind: 'image', preview_url: '/api/blobs/f-img' }, 'image')).toBe(
      false,
    )

    const k1 = buildExcerptCacheKey(fileCode)
    const k2 = buildExcerptCacheKey({ ...fileCode, updated_at: '2026-12-24T09:00:00Z' })
    expect(k1).not.toBe(k2)
  })

  it('extracts markdown heading and cleaned preview lines while skipping frontmatter and fences', () => {
    const md = [
      '---',
      'title: ignored',
      '---',
      '',
      '# **系统架构总览**',
      '---',
      '- 支持 `CSV` 与 [链接](https://example.com) 预览',
      '```ts',
      'const x = 1',
      '```',
      '> 第三行说明文字',
    ].join('\n')

    const preview = extractMarkdownPreview(md, 4)
    expect(preview.heading).toBe('系统架构总览')
    expect(preview.lines).toEqual(['• 支持 CSV 与 链接 预览', 'const x = 1', '第三行说明文字'])
  })

  it('extracts code lines skipping leading blank lines and expanding tabs', () => {
    const code = '\n\n\tfunction run() {\n\t\treturn 42\n\t}\n'
    expect(extractCodePreviewLines(code, 3)).toEqual(['  function run() {', '    return 42', '  }'])
  })

  it('extracts compact 3x3 table preview and tracks truncated column count', () => {
    const csv =
      'Name,Q1,Q2,Q3,Q4\nAlice,10,20,30,40\nBob,15,25,35,45\nCarol,18,28,38,48\nDave,1,2,3,4'
    const preview = extractTablePreview(csv, 'sales.csv', 3, 3)
    expect(preview.headers).toEqual(['Name', 'Q1', 'Q2'])
    expect(preview.rows).toEqual([
      ['Alice', '10', '20'],
      ['Bob', '15', '25'],
      ['Carol', '18', '28'],
    ])
    expect(preview.totalCols).toBe(5)
    expect(preview.truncatedCols).toBe(2)
  })

  it('builds video poster src, format badge, and parsed url metadata', () => {
    expect(buildVideoPosterSrc('/api/blobs/f-1')).toBe('/api/blobs/f-1#t=0.1')
    expect(buildVideoPosterSrc('/api/blobs/f-1#t=2')).toBe('/api/blobs/f-1#t=2')
    expect(extractFormatBadge({ kind: 'code', filename: 'server.tsx' })).toBe('TSX')
    expect(extractFormatBadge({ kind: 'office', filename: 'deck.pptx' })).toBe('PPTX')
    expect(parseUrlPreviewMeta('https://askify.example.com/docs/v1?tab=share')).toEqual({
      host: 'askify.example.com',
      path: '/docs/v1?tab=share',
      protocol: 'HTTPS',
    })
  })

  it('fetches bounded 4KB excerpt with Range header, caches result, and rejects binary NUL payloads', async () => {
    const encoder = new TextEncoder()
    const cancelSpy = vi.fn().mockResolvedValue(undefined)
    let readCount = 0
    const fakeStream = {
      getReader: () => ({
        read: async () => {
          readCount += 1
          if (readCount === 1) {
            return { done: false, value: encoder.encode('A'.repeat(3000)) }
          }
          if (readCount === 2) {
            return { done: false, value: encoder.encode('B'.repeat(3000)) }
          }
          return { done: true, value: undefined }
        },
        cancel: cancelSpy,
      }),
    }

    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce({
      ok: true,
      status: 206,
      body: fakeStream,
    } as unknown as Response)

    const text = await fetchArtifactTextExcerpt('/api/blobs/f-doc', 'k-doc')
    expect(text.length).toBe(EXCERPT_MAX_BYTES)
    expect(text.startsWith('A'.repeat(3000))).toBe(true)
    expect(cancelSpy).toHaveBeenCalledTimes(1)
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/blobs/f-doc',
      expect.objectContaining({
        credentials: 'same-origin',
        headers: { Range: `bytes=0-${EXCERPT_MAX_BYTES - 1}` },
      }),
    )

    // 二次读取命中内存缓存，不再发请求
    expect(getCachedArtifactExcerpt('k-doc')).toBe(text)
    const cachedAgain = await fetchArtifactTextExcerpt('/api/blobs/f-doc', 'k-doc')
    expect(cachedAgain).toBe(text)
    expect(fetchSpy).toHaveBeenCalledTimes(1)

    // 含 NUL 字节的二进制载荷返回空字符串
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      text: async () => 'PNG\u0000binary',
    } as unknown as Response)
    const binResult = await fetchArtifactTextExcerpt('/api/blobs/f-bin', 'k-bin')
    expect(binResult).toBe('')
  })
})
