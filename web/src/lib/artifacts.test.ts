import { describe, expect, it } from 'vitest'
import {
  ARTIFACT_CATEGORY_CHIPS,
  buildCrossArtifactCompareItem,
  buildPaginationTokens,
  countCategoryChip,
  detectOfficeSubkind,
  detectTableSubkind,
  filterAndSortTableRows,
  formatBytes,
  parseDelimitedText,
} from './artifacts'
import type { ArtifactEntry, ArtifactFacets } from './types'

describe('artifact helpers & pure-JS CSV/TSV parser', () => {
  it('parses RFC-4180 CSV with BOM, quoted commas, escaped quotes, and multiline cells', () => {
    const csv =
      '﻿"Name","Score","Note"\r\n' +
      'Alice,98.5,"Hello, ""World"""\r\n' +
      'Bob,100,"Line 1\nLine 2"\r\n'
    const parsed = parseDelimitedText(csv, 'scores.csv')
    expect(parsed.delimiter).toBe(',')
    expect(parsed.headers).toEqual(['Name', 'Score', 'Note'])
    expect(parsed.rows).toEqual([
      ['Alice', '98.5', 'Hello, "World"'],
      ['Bob', '100', 'Line 1\nLine 2'],
    ])
  })

  it('auto-detects TSV delimiter even without filename hint', () => {
    const tsv = 'col_a\tcol_b\tcol_c\n1\tfoo\tbar\n2\tbaz\tqux\n'
    const parsed = parseDelimitedText(tsv)
    expect(parsed.delimiter).toBe('\t')
    expect(parsed.headers).toEqual(['col_a', 'col_b', 'col_c'])
    expect(parsed.rows).toHaveLength(2)
  })

  it('filters and sorts table rows with numeric-aware ordering', () => {
    const rows = [
      ['item-10', '100', 'alpha'],
      ['item-2', '25', 'beta'],
      ['item-1', '1,200', 'alpha beta'],
    ]
    expect(filterAndSortTableRows(rows, 'alpha', 1, 'asc')).toEqual([
      ['item-10', '100', 'alpha'],
      ['item-1', '1,200', 'alpha beta'],
    ])
    expect(filterAndSortTableRows(rows, '', 1, 'desc').map((r) => r[0])).toEqual([
      'item-1',
      'item-10',
      'item-2',
    ])
  })

  it('detects table & office subkinds accurately', () => {
    expect(detectTableSubkind('report.xlsx')).toBe('xlsx')
    expect(detectTableSubkind('legacy.xls')).toBe('xls')
    expect(detectTableSubkind('metrics.tsv')).toBe('tsv')
    expect(detectTableSubkind('export.csv')).toBe('csv')
    expect(detectOfficeSubkind('spec.docx')).toBe('docx')
    expect(detectOfficeSubkind('deck.pptx')).toBe('pptx')
    expect(detectOfficeSubkind('old.doc')).toBe('legacy')
  })

  it('computes category chip counts and builds cross-artifact compare item', () => {
    const facets: ArtifactFacets = {
      total_all: 9,
      total_bytes: 2048,
      by_kind: { html: 2, url: 1, image: 3, table: 2, office: 1 },
      by_source_group: {},
      by_adopted: {},
      projects: [],
      tags: [],
    }
    const htmlChip = ARTIFACT_CATEGORY_CHIPS.find((c) => c.id === 'html')
    const allChip = ARTIFACT_CATEGORY_CHIPS.find((c) => c.id === 'all')
    if (!htmlChip || !allChip) {
      throw new Error('expected html and all category chips')
    }
    expect(countCategoryChip(htmlChip, facets)).toBe(3)
    expect(countCategoryChip(allChip, facets)).toBe(9)
    expect(formatBytes(1536)).toBe('1.5 KB')

    const entries: ArtifactEntry[] = [
      {
        id: 'art-1',
        dedup_key: 'blob:f-1',
        kind: 'image',
        title: '改前截图',
        ref_type: 'blob',
        ref: 'f-1',
        blob_id: 'f-1',
        source_group: 'review',
        source_role: 'ask_compare_before',
        adopted: 'adopted',
        reference_count: 1,
        references: [],
        created_at: '2026-12-21T10:00:00Z',
        updated_at: '2026-12-21T10:00:00Z',
      },
      {
        id: 'art-2',
        dedup_key: 'blob:f-2',
        kind: 'image',
        title: '改后截图',
        ref_type: 'blob',
        ref: 'f-2',
        blob_id: 'f-2',
        source_group: 'standalone',
        source_role: 'standalone',
        adopted: 'standalone',
        reference_count: 1,
        references: [],
        created_at: '2026-12-21T10:05:00Z',
        updated_at: '2026-12-21T10:05:00Z',
      },
    ]
    const synthetic = buildCrossArtifactCompareItem(entries)
    expect(synthetic.kind).toBe('visual')
    expect(synthetic.candidates).toHaveLength(2)
    expect(synthetic.candidates?.[0].asset_id).toBe('f-1')
  })

  it('builds compact pagination tokens with ellipsis for large page counts', () => {
    expect(buildPaginationTokens(1, 1)).toEqual([1])
    expect(buildPaginationTokens(3, 5)).toEqual([1, 2, 3, 4, 5])
    expect(buildPaginationTokens(1, 10)).toEqual([1, 2, 'ellipsis-right', 10])
    expect(buildPaginationTokens(5, 10)).toEqual([
      1,
      'ellipsis-left',
      4,
      5,
      6,
      'ellipsis-right',
      10,
    ])
    expect(buildPaginationTokens(10, 10)).toEqual([1, 'ellipsis-left', 9, 10])
  })
})
