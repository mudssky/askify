import { t } from '../i18n'
import type { ArtifactEntry, ArtifactFacets, Candidate, Item, MediaAsset } from './types'

export interface ArtifactCategoryChip {
  id: string
  label: string
  kinds: string[]
}

export const ARTIFACT_CATEGORY_CHIPS: readonly ArtifactCategoryChip[] = [
  {
    id: 'all',
    get label() {
      return t('artifacts.category.all')
    },
    kinds: [],
  },
  {
    id: 'html',
    get label() {
      return t('artifacts.category.html')
    },
    kinds: ['html', 'url'],
  },
  {
    id: 'image',
    get label() {
      return t('artifacts.category.image')
    },
    kinds: ['image'],
  },
  { id: 'markdown', label: 'Markdown', kinds: ['markdown'] },
  {
    id: 'table',
    get label() {
      return t('artifacts.category.table')
    },
    kinds: ['table'],
  },
  {
    id: 'office',
    get label() {
      return t('artifacts.category.office')
    },
    kinds: ['office'],
  },
  { id: 'pdf', label: 'PDF', kinds: ['pdf'] },
  {
    id: 'code',
    get label() {
      return t('artifacts.category.code')
    },
    kinds: ['code'],
  },
  {
    id: 'media',
    get label() {
      return t('artifacts.category.media')
    },
    kinds: ['video', 'audio'],
  },
  {
    id: 'other',
    get label() {
      return t('artifacts.category.other')
    },
    kinds: ['model', 'file'],
  },
]

export function countCategoryChip(chip: ArtifactCategoryChip, facets: ArtifactFacets): number {
  if (chip.kinds.length === 0) {
    return facets.total_all
  }
  return chip.kinds.reduce((sum, k) => sum + (facets.by_kind[k] ?? 0), 0)
}

export const ARTIFACT_SOURCE_GROUP_LABEL: Record<string, string> = {
  get standalone() {
    return t('artifacts.sourceGroup.standalone')
  },
  get review() {
    return t('artifacts.sourceGroup.review')
  },
  get note() {
    return t('artifacts.sourceGroup.note')
  },
}

export const ARTIFACT_SOURCE_ROLE_LABEL: Record<string, string> = {
  get standalone() {
    return t('artifacts.sourceRole.standalone')
  },
  get push_candidate() {
    return t('artifacts.sourceRole.push_candidate')
  },
  get ask_attachment() {
    return t('artifacts.sourceRole.ask_attachment')
  },
  get ask_compare_before() {
    return t('artifacts.sourceRole.ask_compare_before')
  },
  get ask_compare_after() {
    return t('artifacts.sourceRole.ask_compare_after')
  },
  get ask_question_attachment() {
    return t('artifacts.sourceRole.ask_question_attachment')
  },
  get ask_option_preview() {
    return t('artifacts.sourceRole.ask_option_preview')
  },
  get note_attachment() {
    return t('artifacts.sourceRole.note_attachment')
  },
}

export function artifactAdoptionMeta(adopted?: string): {
  label: string
  bg: string
  fg: string
} {
  switch ((adopted ?? '').toLowerCase()) {
    case 'adopted':
      return {
        label: t('artifacts.adoption.adopted'),
        bg: 'var(--askify-positive-bg)',
        fg: 'var(--askify-positive)',
      }
    case 'rejected':
      return {
        label: t('artifacts.adoption.rejected'),
        bg: 'var(--askify-negative-bg)',
        fg: 'var(--askify-negative)',
      }
    case 'pending':
      return {
        label: t('artifacts.adoption.pending'),
        bg: 'var(--askify-warning-bg)',
        fg: 'var(--askify-warning)',
      }
    default:
      return {
        label: t('artifacts.adoption.standalone'),
        bg: 'var(--askify-accent-soft)',
        fg: 'var(--askify-accent)',
      }
  }
}

export function formatBytes(bytes?: number): string {
  if (!bytes || bytes <= 0) {
    return '—'
  }
  const units = ['B', 'KB', 'MB', 'GB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx += 1
  }
  return idx === 0 ? `${Math.round(val)} B` : `${val.toFixed(val >= 100 ? 0 : 1)} ${units[idx]}`
}

export function formatArtifactTime(iso?: string): string {
  if (!iso) {
    return '—'
  }
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) {
    return iso
  }
  const now = Date.now()
  const diffMs = now - d.getTime()
  const diffMin = Math.floor(diffMs / 60_000)
  if (diffMin >= 0 && diffMin < 1) {
    return t('artifacts.time.justNow')
  }
  if (diffMin >= 1 && diffMin < 60) {
    return t('artifacts.time.minutesAgo', { count: diffMin })
  }
  const diffHr = Math.floor(diffMin / 60)
  if (diffHr >= 1 && diffHr < 24) {
    return t('artifacts.time.hoursAgo', { count: diffHr })
  }
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  const hh = String(d.getHours()).padStart(2, '0')
  const mm = String(d.getMinutes()).padStart(2, '0')
  const sameYear = y === new Date(now).getFullYear()
  return sameYear ? `${m}-${day} ${hh}:${mm}` : `${y}-${m}-${day}`
}

export function extractFileExtension(nameOrRef?: string): string {
  const raw = (nameOrRef ?? '').trim()
  if (!raw) {
    return ''
  }
  const clean = raw.split(/[?#]/)[0]
  const slashIdx = Math.max(clean.lastIndexOf('/'), clean.lastIndexOf('\\'))
  const base = slashIdx >= 0 ? clean.slice(slashIdx + 1) : clean
  const dotIdx = base.lastIndexOf('.')
  if (dotIdx <= 0 || dotIdx === base.length - 1) {
    return ''
  }
  return base.slice(dotIdx).toLowerCase()
}

export type TableSubkind = 'csv' | 'tsv' | 'xlsx' | 'xls'

export function detectTableSubkind(filenameOrLabel?: string, mime?: string): TableSubkind {
  const ext = extractFileExtension(filenameOrLabel)
  const lowerMime = (mime ?? '').toLowerCase()
  if (ext === '.xlsx' || lowerMime.includes('spreadsheetml')) {
    return 'xlsx'
  }
  if (ext === '.xls' || lowerMime.includes('ms-excel')) {
    return 'xls'
  }
  if (ext === '.tsv' || lowerMime === 'text/tab-separated-values') {
    return 'tsv'
  }
  return 'csv'
}

export type OfficeSubkind = 'docx' | 'pptx' | 'legacy'

export function detectOfficeSubkind(filenameOrLabel?: string, mime?: string): OfficeSubkind {
  const ext = extractFileExtension(filenameOrLabel)
  const lowerMime = (mime ?? '').toLowerCase()
  if (ext === '.docx' || lowerMime.includes('wordprocessingml')) {
    return 'docx'
  }
  if (ext === '.pptx' || lowerMime.includes('presentationml')) {
    return 'pptx'
  }
  return 'legacy'
}

export interface ParsedDelimitedTable {
  delimiter: ',' | '\t'
  headers: string[]
  rows: string[][]
}

/**
 * 纯 JS RFC-4180 CSV / TSV 解析器（支持 BOM、引号转义 `""`、单元格内换行与逗号/制表符自动探测）。
 * 零第三方依赖，保证点击普通 CSV/TSV 时不触发 Excel 解析块加载。
 */
export function parseDelimitedText(rawInput: string, hintFilename?: string): ParsedDelimitedTable {
  const text = rawInput.replace(/^﻿/, '')
  const ext = extractFileExtension(hintFilename)

  let delimiter: ',' | '\t' = ext === '.tsv' ? '\t' : ','
  if (ext !== '.tsv' && ext !== '.csv') {
    const firstLine = text.split(/\r?\n/, 1)[0] ?? ''
    const tabCount = (firstLine.match(/\t/g) ?? []).length
    const commaCount = (firstLine.match(/,/g) ?? []).length
    if (tabCount > 0 && tabCount >= commaCount) {
      delimiter = '\t'
    }
  }

  const parsedRows: string[][] = []
  let row: string[] = []
  let cell = ''
  let inQuotes = false

  for (let i = 0; i < text.length; i += 1) {
    const ch = text[i]
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          cell += '"'
          i += 1
        } else {
          inQuotes = false
        }
      } else {
        cell += ch
      }
      continue
    }

    if (ch === '"' && cell.length === 0) {
      inQuotes = true
    } else if (ch === delimiter) {
      row.push(cell)
      cell = ''
    } else if (ch === '\r') {
      row.push(cell)
      cell = ''
      parsedRows.push(row)
      row = []
      if (text[i + 1] === '\n') {
        i += 1
      }
    } else if (ch === '\n') {
      row.push(cell)
      cell = ''
      parsedRows.push(row)
      row = []
    } else {
      cell += ch
    }
  }

  if (cell.length > 0 || row.length > 0) {
    row.push(cell)
    parsedRows.push(row)
  }

  const nonEmpty = parsedRows.filter((r) => r.some((c) => c.trim() !== ''))
  if (nonEmpty.length === 0) {
    return { delimiter, headers: [], rows: [] }
  }

  const colCount = nonEmpty.reduce((max, r) => Math.max(max, r.length), 0)
  const normalize = (r: string[]) => {
    const out = r.slice()
    while (out.length < colCount) {
      out.push('')
    }
    return out
  }

  const rawHeaders = normalize(nonEmpty[0])
  const headers = rawHeaders.map((h, idx) =>
    h.trim() ? h.trim() : t('artifacts.columnIndex', { index: idx + 1 }),
  )
  const rows = nonEmpty.slice(1).map(normalize)

  return { delimiter, headers, rows }
}

export type TableSortDirection = 'asc' | 'desc' | null

function parseFiniteNumericCell(raw: string): number | null {
  const cleaned = raw.trim().replace(/,/g, '').replace(/%$/, '')
  if (!cleaned) {
    return null
  }
  const n = Number(cleaned)
  return Number.isFinite(n) ? n : null
}

export function filterAndSortTableRows(
  rows: string[][],
  query: string,
  sortCol: number | null,
  sortDir: TableSortDirection,
): string[][] {
  const q = query.trim().toLowerCase()
  const filtered = q
    ? rows.filter((r) => r.some((cell) => cell.toLowerCase().includes(q)))
    : rows.slice()

  if (sortCol === null || !sortDir) {
    return filtered
  }

  const factor = sortDir === 'asc' ? 1 : -1
  return filtered.sort((a, b) => {
    const va = (a[sortCol] ?? '').trim()
    const vb = (b[sortCol] ?? '').trim()
    if (va === vb) {
      return 0
    }
    if (!va) {
      return 1
    }
    if (!vb) {
      return -1
    }
    const na = parseFiniteNumericCell(va)
    const nb = parseFiniteNumericCell(vb)
    if (na !== null && nb !== null) {
      return (na - nb) * factor
    }
    return va.localeCompare(vb, undefined, { numeric: true, sensitivity: 'base' }) * factor
  })
}

export function artifactEntryToMediaAsset(entry: ArtifactEntry): MediaAsset {
  return {
    kind: entry.kind,
    label: entry.filename || entry.title,
    ref_type: entry.ref_type,
    ref: entry.ref_type === 'blob' ? entry.blob_id || entry.ref : entry.ref,
    asset_id: entry.asset_id || entry.blob_id || undefined,
    content: entry.content,
    mime: entry.mime,
  }
}

export function artifactEntryToSyntheticItem(entry: ArtifactEntry): Item {
  return {
    id: entry.primary_item_id || entry.id,
    kind:
      entry.kind === 'html' || entry.kind === 'url'
        ? 'prototype'
        : entry.kind === 'markdown'
          ? 'markdown'
          : 'visual',
    title: entry.title,
    project: entry.project,
    host: entry.host,
    source: entry.source,
    status: 'approved',
    created_at: entry.created_at,
    updated_at: entry.updated_at,
  }
}

export function artifactEntryToCompareCandidate(entry: ArtifactEntry): Candidate {
  const isBlob = entry.ref_type === 'blob'
  const isInline = entry.ref_type === 'inline'
  const ref = isInline
    ? (entry.content ?? '')
    : isBlob
      ? entry.blob_id || entry.ref || ''
      : entry.ref || entry.preview_url || ''
  return {
    id: entry.id,
    label: entry.title || entry.filename || entry.id,
    ref_type: entry.ref_type,
    ref,
    asset_id: isBlob ? entry.blob_id || entry.ref : entry.asset_id,
    note: [entry.project, entry.filename, formatBytes(entry.size)].filter(Boolean).join(' · '),
  }
}

export function buildCrossArtifactCompareItem(entries: ArtifactEntry[]): Item {
  const allHtml = entries.every((e) => e.kind === 'html' || e.kind === 'url')
  const allMd = entries.every((e) => e.kind === 'markdown')
  return {
    id: `artifact-compare-${entries.map((e) => e.id).join('_')}`,
    kind: allHtml ? 'prototype' : allMd ? 'markdown' : 'visual',
    title: t('artifacts.crossCompareTitle', { count: entries.length }),
    summary: entries.map((e) => e.title).join(' vs '),
    status: 'approved',
    candidates: entries.map(artifactEntryToCompareCandidate),
    created_at: new Date().toISOString(),
  }
}

/**
 * 判断某条产物是否适合进入 CompareStage 视觉/原型/Markdown 对比台。
 */
export function isArtifactComparable(entry: ArtifactEntry): boolean {
  const k = (entry.kind ?? '').toLowerCase()
  return k === 'image' || k === 'html' || k === 'url' || k === 'markdown'
}

export const ARTIFACT_PAGE_SIZES = [12, 24, 48, 100] as const

export type PaginationToken = number | 'ellipsis-left' | 'ellipsis-right'

/**
 * 生成紧凑分页页码序列（始终包含首页、末页及当前页左右邻页，中间用省略号折叠）。
 */
export function buildPaginationTokens(currentPage: number, totalPages: number): PaginationToken[] {
  const safeTotal = Math.max(1, Math.floor(totalPages))
  const safeCurrent = Math.min(safeTotal, Math.max(1, Math.floor(currentPage)))
  if (safeTotal <= 7) {
    return Array.from({ length: safeTotal }, (_, i) => i + 1)
  }

  const tokens: PaginationToken[] = [1]
  const start = Math.max(2, safeCurrent - 1)
  const end = Math.min(safeTotal - 1, safeCurrent + 1)

  if (start > 2) {
    tokens.push('ellipsis-left')
  }
  for (let p = start; p <= end; p += 1) {
    tokens.push(p)
  }
  if (end < safeTotal - 1) {
    tokens.push('ellipsis-right')
  }
  tokens.push(safeTotal)
  return tokens
}
