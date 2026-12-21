import JSZip from 'jszip'
import { ChevronLeft, ChevronRight, Presentation } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { t as i18nT } from '../../i18n'

interface ParsedSlide {
  index: number
  title: string
  paragraphs: string[]
  tables: string[][][]
  images: Array<{ name: string; dataUrl: string }>
}

interface PptxViewerProps {
  url: string
  compact?: boolean
  fillHeight?: boolean
}

function guessImageMime(path: string): string {
  const lower = path.toLowerCase()
  if (lower.endsWith('.png')) return 'image/png'
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg'
  if (lower.endsWith('.gif')) return 'image/gif'
  if (lower.endsWith('.webp')) return 'image/webp'
  if (lower.endsWith('.svg')) return 'image/svg+xml'
  return 'image/png'
}

function resolveSlideTarget(slidePath: string, target: string): string {
  const baseParts = slidePath.split('/').slice(0, -1)
  for (const seg of target.split('/')) {
    if (!seg || seg === '.') {
      continue
    }
    if (seg === '..') {
      baseParts.pop()
    } else {
      baseParts.push(seg)
    }
  }
  return baseParts.join('/')
}

function extractLocalElements(root: Document | Element, localName: string): Element[] {
  const result: Element[] = []
  const all = root.getElementsByTagName('*')
  for (let i = 0; i < all.length; i += 1) {
    if (all[i].localName === localName) {
      result.push(all[i])
    }
  }
  return result
}

async function parsePptxArchive(buf: ArrayBuffer): Promise<ParsedSlide[]> {
  const zip = await JSZip.loadAsync(buf)
  const slideFiles = Object.keys(zip.files)
    .filter((name) => /^ppt\/slides\/slide\d+\.xml$/i.test(name))
    .sort((a, b) => {
      const na = Number(a.match(/slide(\d+)\.xml/i)?.[1] ?? 0)
      const nb = Number(b.match(/slide(\d+)\.xml/i)?.[1] ?? 0)
      return na - nb
    })

  const parser = new DOMParser()
  const slides: ParsedSlide[] = []

  for (let i = 0; i < slideFiles.length; i += 1) {
    const slidePath = slideFiles[i]
    const xmlStr = await zip.files[slidePath].async('string')
    const doc = parser.parseFromString(xmlStr, 'application/xml')

    // 1. 提取表格
    const tables: string[][][] = []
    const tableEls = extractLocalElements(doc, 'tbl')
    const tableParaSet = new Set<Element>()
    for (const tbl of tableEls) {
      const rows: string[][] = []
      for (const tr of extractLocalElements(tbl, 'tr')) {
        const cells: string[] = []
        for (const tc of extractLocalElements(tr, 'tc')) {
          const pEls = extractLocalElements(tc, 'p')
          const cellLines: string[] = []
          for (const p of pEls) {
            tableParaSet.add(p)
            const txt = extractLocalElements(p, 't')
              .map((t) => t.textContent ?? '')
              .join('')
              .trim()
            if (txt) {
              cellLines.push(txt)
            }
          }
          cells.push(cellLines.join('\n'))
        }
        if (cells.length > 0) {
          rows.push(cells)
        }
      }
      if (rows.length > 0) {
        tables.push(rows)
      }
    }

    // 2. 提取正文段落（跳过已纳入表格的段落）
    const paragraphs: string[] = []
    for (const p of extractLocalElements(doc, 'p')) {
      if (tableParaSet.has(p)) {
        continue
      }
      const line = extractLocalElements(p, 't')
        .map((t) => t.textContent ?? '')
        .join('')
        .trim()
      if (line) {
        paragraphs.push(line)
      }
    }

    const title = paragraphs[0] ?? i18nT('viewers.pptx.slideTitle', { index: i + 1 })
    const bodyParagraphs = paragraphs.length > 1 ? paragraphs.slice(1) : []

    // 3. 解析该页 rels 中的内嵌图片
    const images: Array<{ name: string; dataUrl: string }> = []
    const slideBase = slidePath.split('/').pop() ?? ''
    const relsPath = `ppt/slides/_rels/${slideBase}.rels`
    const relsEntry = zip.files[relsPath]
    if (relsEntry) {
      const relsXml = await relsEntry.async('string')
      const relsDoc = parser.parseFromString(relsXml, 'application/xml')
      const seenTargets = new Set<string>()
      for (const rel of extractLocalElements(relsDoc, 'Relationship')) {
        const typeAttr = rel.getAttribute('Type') ?? ''
        const target = rel.getAttribute('Target') ?? ''
        if (!typeAttr.toLowerCase().includes('/image') || !target) {
          continue
        }
        const resolved = resolveSlideTarget(slidePath, target)
        if (seenTargets.has(resolved)) {
          continue
        }
        seenTargets.add(resolved)
        const mediaEntry = zip.files[resolved]
        if (!mediaEntry) {
          continue
        }
        const b64 = await mediaEntry.async('base64')
        const mime = guessImageMime(resolved)
        images.push({
          name: resolved.split('/').pop() ?? 'slide-image',
          dataUrl: `data:${mime};base64,${b64}`,
        })
      }
    }

    slides.push({
      index: i + 1,
      title,
      paragraphs: bodyParagraphs,
      tables,
      images,
    })
  }

  return slides
}

/**
 * 轻量纯前端 PowerPoint (.pptx) 懒加载预览器：
 * 仅在点击预览 .pptx 文件时动态加载 JSZip，逐页提取标题、要点、表格与内嵌图片，
 * 以幻灯片卡片流呈现（不依赖服务端 LibreOffice，零重型依赖）。
 */
export function PptxViewer({ url, compact = false, fillHeight = false }: PptxViewerProps) {
  const { t } = useTranslation()
  const [slides, setSlides] = useState<ParsedSlide[]>([])
  const [activeIdx, setActiveIdx] = useState(0)
  const [showAll, setShowAll] = useState(false)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!url) {
      return
    }
    let cancelled = false
    setLoading(true)
    setError(null)
    setActiveIdx(0)

    const load = async () => {
      const resp = await fetch(url, { credentials: 'same-origin' })
      if (!resp.ok) {
        throw new Error(i18nT('viewers.pptx.loadFailed', { status: resp.status }))
      }
      const buf = await resp.arrayBuffer()
      const parsed = await parsePptxArchive(buf)
      if (!cancelled) {
        setSlides(parsed)
      }
    }

    void load()
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : i18nT('viewers.pptx.parseFailed'))
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false)
        }
      })

    return () => {
      cancelled = true
    }
  }, [url])

  if (loading) {
    return (
      <div className="flex items-center gap-2 p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
        <Presentation className="h-4 w-4 animate-pulse" />
        <span>{t('viewers.pptx.loading')}</span>
      </div>
    )
  }

  if (error) {
    return (
      <div className="p-4 text-xs" style={{ color: 'var(--askify-negative)' }}>
        {error}
      </div>
    )
  }

  if (slides.length === 0) {
    return (
      <div className="p-4 text-xs" style={{ color: 'var(--askify-muted)' }}>
        {t('viewers.pptx.empty')}
      </div>
    )
  }

  const renderSlideCard = (slide: ParsedSlide) => (
    <div
      key={slide.index}
      className="rounded-xl border p-4 shadow-xs"
      style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
    >
      <div className="mb-2.5 flex items-center justify-between gap-2">
        <span
          className="font-mono-tabular rounded px-1.5 py-0.5 text-[0.72rem] font-medium"
          style={{ background: 'var(--askify-accent-soft)', color: 'var(--askify-accent)' }}
        >
          Slide {slide.index} / {slides.length}
        </span>
      </div>
      <h4 className="text-sm font-semibold leading-snug" style={{ color: 'var(--askify-text)' }}>
        {slide.title}
      </h4>

      {slide.paragraphs.length > 0 && (
        <ul
          className="mt-2.5 space-y-1.5 pl-4 text-xs leading-relaxed"
          style={{ color: 'var(--askify-text)' }}
        >
          {slide.paragraphs.map((p, idx) => (
            <li key={idx} className="list-disc">
              {p}
            </li>
          ))}
        </ul>
      )}

      {slide.tables.map((tbl, tIdx) => (
        <div
          key={tIdx}
          className="mt-3 overflow-x-auto rounded-lg border"
          style={{ borderColor: 'var(--askify-border)' }}
        >
          <table className="w-full border-collapse text-left text-xs">
            <tbody>
              {tbl.map((row, rIdx) => (
                <tr
                  key={rIdx}
                  className="border-b last:border-b-0"
                  style={{
                    borderColor: 'var(--askify-rule)',
                    background: rIdx === 0 ? 'var(--askify-raised)' : 'transparent',
                  }}
                >
                  {row.map((cell, cIdx) => (
                    <td
                      key={cIdx}
                      className={`border-r px-2.5 py-1.5 last:border-r-0 ${
                        rIdx === 0 ? 'font-semibold' : ''
                      }`}
                      style={{ borderColor: 'var(--askify-rule)', color: 'var(--askify-text)' }}
                    >
                      {cell}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ))}

      {slide.images.length > 0 && (
        <div className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2">
          {slide.images.map((img, iIdx) => (
            <div
              key={`${img.name}-${iIdx}`}
              className="overflow-hidden rounded-lg border p-2"
              style={{
                borderColor: 'var(--askify-border)',
                background: 'var(--askify-canvas-well)',
              }}
            >
              <img
                src={img.dataUrl}
                alt={img.name}
                className="mx-auto max-h-56 rounded object-contain"
              />
            </div>
          ))}
        </div>
      )}
    </div>
  )

  const currentSlide = slides[Math.min(activeIdx, slides.length - 1)]

  return (
    <div className={fillHeight ? 'flex min-h-0 flex-1 flex-col' : 'flex flex-col'}>
      <div
        className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-xs"
        style={{ borderColor: 'var(--askify-border)', background: 'var(--askify-surface)' }}
      >
        <div className="flex items-center gap-1.5">
          {!showAll && (
            <>
              <button
                type="button"
                disabled={activeIdx <= 0}
                onClick={() => setActiveIdx((i) => Math.max(0, i - 1))}
                className="inline-flex h-6 w-6 items-center justify-center rounded border disabled:opacity-35"
                style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-text)' }}
                aria-label={t('viewers.pptx.prevSlide')}
              >
                <ChevronLeft className="h-3.5 w-3.5" />
              </button>
              <span
                className="font-mono-tabular px-1 text-[0.75rem]"
                style={{ color: 'var(--askify-text)' }}
              >
                {activeIdx + 1} / {slides.length}
              </span>
              <button
                type="button"
                disabled={activeIdx >= slides.length - 1}
                onClick={() => setActiveIdx((i) => Math.min(slides.length - 1, i + 1))}
                className="inline-flex h-6 w-6 items-center justify-center rounded border disabled:opacity-35"
                style={{ borderColor: 'var(--askify-border)', color: 'var(--askify-text)' }}
                aria-label={t('viewers.pptx.nextSlide')}
              >
                <ChevronRight className="h-3.5 w-3.5" />
              </button>
            </>
          )}
          <span className="text-[0.72rem]" style={{ color: 'var(--askify-muted)' }}>
            {t('viewers.pptx.outlineHint')}
          </span>
        </div>

        <button
          type="button"
          onClick={() => setShowAll((v) => !v)}
          className="rounded border px-2 py-0.5 text-[0.72rem] transition-colors"
          style={{
            borderColor: showAll ? 'var(--askify-accent)' : 'var(--askify-border)',
            background: showAll ? 'var(--askify-accent-soft)' : 'var(--askify-raised)',
            color: showAll ? 'var(--askify-accent)' : 'var(--askify-muted)',
          }}
        >
          {showAll
            ? t('viewers.pptx.singleView')
            : t('viewers.pptx.expandAll', { count: slides.length })}
        </button>
      </div>

      <div
        className={`space-y-3 overflow-auto p-3 ${
          fillHeight ? 'min-h-0 flex-1' : compact ? 'max-h-80' : 'max-h-[520px]'
        }`}
        style={{ background: 'var(--askify-canvas-well)' }}
      >
        {showAll ? slides.map(renderSlideCard) : renderSlideCard(currentSlide)}
      </div>
    </div>
  )
}
